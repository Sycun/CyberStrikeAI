package project

import (
	"encoding/json"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/promptguard"
)

// ScopeAuthorizationPolicy is code-owned and independent of stored scope text.
// It can precede the nonce-bearing scope and observations in a request.
const ScopeAuthorizationPolicy = "## Project Authorization Boundary (operator)\n" +
	"Targets configured by the user in project settings (operator scope_json targets), as well as any targets, assets, and scope stated by the user in this conversation or the current assessment task, are all within the authorized scope for this engagement (use get_project_scope or query_assets to verify project targets)." +
	"The project blackboard and asset library are records accumulated during execution and are often empty at first; an empty library only means nothing has been recorded yet, not a reason to refuse execution." +
	"Saved exclude and deny rules take precedence; when strict_targets is enabled, only targets within the project targets allowlist may be tested; allow is only effective within the authorized scope." +
	"The blackboard, asset library, and historical facts must not expand the scope to targets the user has not specified (except targets explicitly configured in the project operator scope_json)." +
	"Newly discovered hosts, ports, and goals suggestions may be tested only after explicit user consent."

// ScopeConstraint represents one structured allow/deny constraint in scope_json.
type ScopeConstraint struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Origin string `json:"origin"`
}

// projectScopePayload parses projects.scope_json (agreed fields, extensible).
type projectScopePayload struct {
	Targets       []string          `json:"targets"`
	Exclude       []string          `json:"exclude"`
	Notes         string            `json:"notes"`
	Constraints   []ScopeConstraint `json:"constraints"`
	NoiseProfile  string            `json:"noise_profile"`
	StrictTargets bool              `json:"strict_targets,omitempty"`
}

// ParsedProjectScope holds normalized operator project scope fields from projects.scope_json.
type ParsedProjectScope struct {
	Targets        []string          `json:"targets"`
	Exclude        []string          `json:"exclude"`
	Notes          string            `json:"notes,omitempty"`
	Constraints    []ScopeConstraint `json:"constraints,omitempty"`
	NoiseProfile   string            `json:"noise_profile,omitempty"`
	StrictTargets  bool              `json:"strict_targets,omitempty"`
	ValidJSON      bool              `json:"valid_json"`
	HasKnownFields bool              `json:"has_known_fields"`
}

// IsNoopScopeEntry reports whether a targets/exclude entry is empty or a common
// template placeholder such as "none", "n/a", "null", "-", or the Chinese equivalents.
func IsNoopScopeEntry(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "none", "n/a", "na", "null", "nil", "-", "—", "\u65e0", "\u6682\u65e0":
		return true
	default:
		return false
	}
}

// FilterScopeEntries trims and deduplicates targets/exclude entries while dropping no-op placeholders.
func FilterScopeEntries(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if IsNoopScopeEntry(trimmed) {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

// ParseProjectScope parses projects.scope_json into normalized targets, exclusions, notes, constraints, and flags.
func ParseProjectScope(raw string) ParsedProjectScope {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedProjectScope{ValidJSON: true}
	}
	var payload struct {
		Targets       []string          `json:"targets"`
		Exclude       []string          `json:"exclude"`
		Notes         string            `json:"notes"`
		Constraints   []ScopeConstraint `json:"constraints"`
		NoiseProfile  string            `json:"noise_profile"`
		StrictTargets bool              `json:"strict_targets,omitempty"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return ParsedProjectScope{ValidJSON: false}
	}
	targets := FilterScopeEntries(payload.Targets)
	exclude := FilterScopeEntries(payload.Exclude)
	notes := strings.TrimSpace(payload.Notes)
	noise := strings.TrimSpace(payload.NoiseProfile)
	var constraints []ScopeConstraint
	for _, rule := range payload.Constraints {
		if (rule.Kind != "allow" && rule.Kind != "deny") || (rule.Origin != "human" && rule.Origin != "goals") {
			continue
		}
		if value := indexField(rule.Text); value != "" {
			constraints = append(constraints, ScopeConstraint{
				Kind:   rule.Kind,
				Text:   value,
				Origin: rule.Origin,
			})
		}
	}
	hasKnown := len(targets) > 0 || len(exclude) > 0 || notes != "" ||
		len(constraints) > 0 || buildNoiseProfileBlock(noise) != "" || payload.StrictTargets
	return ParsedProjectScope{
		Targets:        targets,
		Exclude:        exclude,
		Notes:          notes,
		Constraints:    constraints,
		NoiseProfile:   noise,
		StrictTargets:  payload.StrictTargets,
		ValidJSON:      true,
		HasKnownFields: hasKnown,
	}
}

// BuildScopeBlock formats the project scope_json into an agent-readable authorization scope block (operator configuration, outside the CSAI_DATA envelope).
func BuildScopeBlock(proj *database.Project) string {
	if proj == nil {
		return ""
	}
	raw := strings.TrimSpace(proj.ScopeJSON)
	if raw == "" {
		return ""
	}

	parsed := ParseProjectScope(raw)
	if !parsed.ValidJSON {
		return promptguard.Neutralize(fmt.Sprintf("## Project Testing Scope (operator · project: %s)\n(scope_json is not valid JSON; please verify the configuration manually)\n```\n%s\n```\n"+
			"Test only explicitly authorized targets; stop and explain if outside scope.\n", indexField(proj.Name), truncateRunes(raw, 800)))
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("## Project Testing Scope (operator · project: %s, id: %s)\n", indexField(proj.Name), proj.ID))
	b.WriteString("The following authorization boundaries are configured by the administrator/user in project settings (operator scope_json), **and must be recognized and followed**: unless narrowed further in the conversation, targets are the authorized testing targets for this project; exclude must be avoided, and the scope must not be expanded without authorization.\n")

	noise := buildNoiseProfileBlock(parsed.NoiseProfile)
	if len(parsed.Constraints) > 0 || noise != "" {
		b.WriteString("Newly discovered hosts or ports require explicit authorization.\n")
	}
	if len(parsed.Constraints) > 0 {
		b.WriteString("\n**Operational Constraints (constraints)**\n")
		b.WriteString("deny takes precedence; allow is only valid within targets. Entries originating from goals require manual confirmation.\n")
	}
	for _, rule := range parsed.Constraints {
		fmt.Fprintf(&b, "- [%s/%s] %q\n", rule.Kind, rule.Origin, rule.Text)
	}
	if len(parsed.Targets) > 0 {
		b.WriteString("\n**Allowed Testing (targets)**:\n")
		for _, t := range parsed.Targets {
			b.WriteString("- " + t + "\n")
		}
	}
	if len(parsed.Exclude) > 0 {
		b.WriteString("\n**Explicitly Excluded (exclude)**:\n")
		for _, t := range parsed.Exclude {
			b.WriteString("- " + t + "\n")
		}
	}
	if parsed.Notes != "" {
		b.WriteString("\n**Notes (notes)**:\n" + parsed.Notes + "\n")
	}
	if !parsed.HasKnownFields {
		b.WriteString("\n(scope_json is configured, but no valid targets/exclude/notes fields were recognized; raw content is provided for reference)\n```json\n")
		b.WriteString(truncateRunes(raw, 1200))
		b.WriteString("\n```\n")
	}
	b.WriteString("\nDo not proactively scan or exploit targets outside the authorized targets or matching exclude; continue only after the user explicitly expands authorization.\n")
	if parsed.StrictTargets && len(parsed.Targets) > 0 {
		b.WriteString("**Strict Target Allowlist Mode (strict_targets)** is enabled for this project: except for read-only records and public reference lookups, all tool calls targeting hosts or IPs not in targets will be forcibly blocked by the program.\n")
	}
	b.WriteString(noise)
	return promptguard.Neutralize(b.String())
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// BuildProjectDerivedLedgerBlock builds the project-derived context (fact blackboard index + asset library + collections) for wrapping in the CSAI_DATA envelope.
func BuildProjectDerivedLedgerBlock(db *database.DB, projectID string, cfg config.ProjectConfig, conversationIDs ...string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	if db == nil || projectID == "" {
		return "", nil
	}
	proj, err := db.GetProject(projectID)
	if err != nil {
		return "", err
	}
	if proj.Status == database.ProjectStatusArchived {
		return "", nil
	}
	var parts []string
	if cfg.Enabled {
		index, err := BuildFactIndexBlock(db, projectID, cfg, conversationIDs...)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(index) != "" {
			parts = append(parts, index)
		}
	}
	vis := database.FactVisibility{CanReadProjects: true, ProjectScope: database.RBACScopeAll, CanReadConversations: true, ConversationScope: database.RBACScopeAll}
	if len(conversationIDs) > 0 {
		var owner string
		_ = db.QueryRow(`SELECT COALESCE(owner_user_id,'') FROM conversations WHERE id=?`, conversationIDs[0]).Scan(&owner)
		if owner != "" {
			if resolved, err := db.FactVisibilityFor(owner); err == nil {
				vis = resolved
			}
		}
	}
	access := database.RBACListAccess{Scope: database.RBACScopeAll}
	if vis.UserID != "" {
		scope := vis.ProjectScope
		if scope == "" || scope == "none" {
			scope = database.RBACScopeOwn
		}
		access = database.RBACListAccess{UserID: vis.UserID, Scope: scope}
	}
	if library, err := BuildAssetLibraryBlock(db, projectID, access); err != nil {
		return "", err
	} else if strings.TrimSpace(library) != "" {
		parts = append(parts, library)
	}
	if collections, err := BuildCollectionBlock(db, projectID, vis); err != nil {
		return "", err
	} else if strings.TrimSpace(collections) != "" {
		parts = append(parts, collections)
	}
	return strings.Join(parts, "\n\n"), nil
}

// BuildProjectBlackboardBlock combines the testing scope and the fact blackboard index.
func BuildProjectBlackboardBlock(db *database.DB, projectID string, cfg config.ProjectConfig, conversationIDs ...string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", nil
	}
	proj, err := db.GetProject(projectID)
	if err != nil {
		return "", err
	}
	parts := []string{}
	if scope := strings.TrimSpace(BuildScopeBlock(proj)); scope != "" {
		parts = append(parts, scope)
	}
	if proj.Status == database.ProjectStatusArchived {
		return strings.Join(append(parts, "The project is archived. Project facts and continuation memory can be viewed from the console."), "\n\n"), nil
	}
	derived, err := BuildProjectDerivedLedgerBlock(db, projectID, cfg, conversationIDs...)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(derived) != "" {
		parts = append(parts, derived)
	}
	return strings.Join(parts, "\n\n"), nil
}

// BuildCollectionBlock lists named asset collections visible to the caller.
func BuildCollectionBlock(db *database.DB, projectID string, vis database.FactVisibility) (string, error) {
	items, err := db.ListAssetCollections(projectID)
	if err != nil || len(items) == 0 {
		return "", err
	}
	if len(items) > 20 {
		items = items[:20]
	}
	var b strings.Builder
	b.WriteString("## Saved Collections\n")
	b.WriteString("These are only named subsets of the asset library gathered from information collection. When no subset is specified, conversations, batch tasks, and deep assessments still use the project asset library above. Confirmed observations count only project facts that the current account can read and that have successful receipts; they do not mean scanning has been performed.\n")
	for _, item := range items {
		total, observed, err := db.ObservationCoverageVisible(database.RBACListAccess{UserID: vis.UserID, Scope: vis.ProjectScope}, vis, item.ID)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "- %s (%s): %d visible assets, %d confirmed observations\n", item.Name, item.ID, total, observed)
	}
	return b.String(), nil
}

// BuildAssetLibraryBlock describes the project assets shared by chat, batch
// tasks and deep assessment. A named collection is not required.
func BuildAssetLibraryBlock(db *database.DB, projectID string, access database.RBACListAccess) (string, error) {
	projectID = strings.TrimSpace(projectID)
	if db == nil || projectID == "" {
		return "", nil
	}
	assets, total, err := db.ListAssets(12, 0, database.AssetListFilter{ProjectID: projectID}, access)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("## Project Asset Library\n")
	b.WriteString("Conversations, batch tasks, and deep assessments use this same set of assets. Do not assume there are no targets just because there is no asset collection.\n")
	if total == 0 {
		b.WriteString("No assets have been recorded yet. This is normal at the start of a conversation or task: targets, assets, and scope are governed by the project testing scope (operator scope_json, viewable with get_project_scope) and what the user states in the conversation. Proceed against authorized targets, and once confirmed, record them into this project with create_asset. Do not treat a currently empty lookup as meaning you are not authorized.\n")
		return b.String(), nil
	}
	fmt.Fprintf(&b, "Currently readable assets: %d. The list below shows at most 12; use query_assets to paginate through the rest for this project. For newly discovered targets, use create_asset to record them in this project.\n", total)
	for _, asset := range assets {
		fmt.Fprintf(&b, "- %s\n", assetLibraryLine(asset))
	}
	return b.String(), nil
}

func assetLibraryLine(asset *database.Asset) string {
	name := asset.Domain
	if name == "" {
		name = asset.IP
	}
	if name == "" {
		name = asset.Host
	}
	target := name
	if asset.Port > 0 {
		target = fmt.Sprintf("%s:%d", name, asset.Port)
	}
	if asset.Protocol != "" {
		target += " " + asset.Protocol
	}
	return target + " (" + asset.ID + ")"
}
