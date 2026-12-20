package asm

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cyberstrike-ai/internal/database"
	"go.uber.org/zap"
)

const (
	maxEcosystemImportItems = 20000
)

type projectScopeDoc struct {
	Targets     []string `json:"targets"`
	Exclude     []string `json:"exclude"`
	Constraints []struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	} `json:"constraints"`
}

// ValidateProjectTargetScope verifies that every target expression in rawTarget
// respects the bound project's scope_json exclusions, and (when explicit
// project targets are configured) stays within allowed domains, IPs, or CIDRs.
func ValidateProjectTargetScope(db *database.DB, projectID, rawTarget string) error {
	projectID = strings.TrimSpace(projectID)
	if db == nil || projectID == "" {
		return nil
	}
	proj, err := db.GetProject(projectID)
	if err != nil {
		return fmt.Errorf("failed to read project scope (%s): %w", projectID, err)
	}
	if proj.Status == database.ProjectStatusArchived {
		return fmt.Errorf("project %s is archived; new ASM scan tasks cannot be created", proj.Name)
	}
	rawScope := strings.TrimSpace(proj.ScopeJSON)
	if rawScope == "" {
		return nil
	}
	var doc projectScopeDoc
	if err := json.Unmarshal([]byte(rawScope), &doc); err != nil {
		return nil
	}

	candidates := splitTargetTokens(rawTarget)
	if len(candidates) == 0 {
		return nil
	}

	excludes := parseScopeMatchers(doc.Exclude)
	for _, c := range doc.Constraints {
		if strings.EqualFold(strings.TrimSpace(c.Kind), "deny") {
			excludes = append(excludes, parseScopeMatchers([]string{c.Text})...)
		}
	}
	allows := parseScopeMatchers(doc.Targets)

	for _, candidate := range candidates {
		candHost, candIP, candCIDR := normalizeScopeCandidate(candidate)
		if candHost == "" && candIP == nil && candCIDR == nil {
			continue
		}
		for _, ex := range excludes {
			if ex.matches(candHost, candIP, candCIDR) {
				return fmt.Errorf("target %q matches an exclusion boundary of project %q (%s); scanning is prohibited", candidate, proj.Name, ex.raw)
			}
		}
		if len(allows) > 0 {
			matched := false
			for _, al := range allows {
				if al.matches(candHost, candIP, candCIDR) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("target %q is not within the declared testing scope (targets) of project %q", candidate, proj.Name)
			}
		}
	}
	return nil
}

type scopeMatcher struct {
	raw    string
	domain string
	ip     net.IP
	cidr   *net.IPNet
}

func parseScopeMatchers(entries []string) []scopeMatcher {
	var out []scopeMatcher
	for _, entry := range entries {
		for _, tok := range splitTargetTokens(entry) {
			host, ip, cidr := normalizeScopeCandidate(tok)
			if host == "" && ip == nil && cidr == nil {
				continue
			}
			out = append(out, scopeMatcher{raw: tok, domain: host, ip: ip, cidr: cidr})
		}
	}
	return out
}

func (m scopeMatcher) matches(candDomain string, candIP net.IP, candCIDR *net.IPNet) bool {
	if m.cidr != nil {
		if candIP != nil && m.cidr.Contains(candIP) {
			return true
		}
		if candCIDR != nil && m.cidr.Contains(candCIDR.IP) {
			mOnes, mBits := m.cidr.Mask.Size()
			cOnes, cBits := candCIDR.Mask.Size()
			if mBits == cBits && cOnes >= mOnes {
				return true
			}
		}
	}
	if m.ip != nil {
		if candIP != nil && m.ip.Equal(candIP) {
			return true
		}
		if candCIDR != nil && candCIDR.Contains(m.ip) {
			return true
		}
	}
	if m.domain != "" && candDomain != "" {
		root := strings.TrimPrefix(m.domain, "*.")
		if candDomain == root || strings.HasSuffix(candDomain, "."+root) {
			return true
		}
	}
	return false
}

func splitTargetTokens(raw string) []string {
	// Accept full-width Chinese commas and semicolons alongside ASCII separators.
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == ',' || r == ';' || r == '\uff0c' || r == '\uff1b'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func normalizeScopeCandidate(raw string) (string, net.IP, *net.IPNet) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil, nil
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	}
	if strings.Contains(s, "/") && !strings.Contains(s, "://") {
		if _, network, err := net.ParseCIDR(s); err == nil {
			return "", nil, network
		}
		s = strings.SplitN(s, "/", 2)[0]
	}
	if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
		s = host
	}
	s = strings.Trim(strings.ToLower(strings.TrimSpace(s)), "[]")
	s = strings.TrimSuffix(s, ".")
	if ip := net.ParseIP(s); ip != nil {
		return "", ip, nil
	}
	return s, nil, nil
}

// ImportTaskAssetsRequest describes importing localized ASM task discoveries
// into the unified CyberStrikeAI Asset Library (and optional Project Collection).
type ImportTaskAssetsRequest struct {
	ResourceID       string   `json:"resource_id,omitempty"`
	TaskID           string   `json:"task_id"`
	ProjectID        string   `json:"project_id,omitempty"`
	CollectionName   string   `json:"collection_name,omitempty"`
	CreateCollection bool     `json:"create_collection,omitempty"`
	AssetTypes       []string `json:"asset_types,omitempty"`
	ItemKeys         []string `json:"item_keys,omitempty"`
	OwnerUserID      string   `json:"-"`
	AllowGlobal      bool     `json:"-"`
	SkipSyncTrigger  bool     `json:"-"`
	Automated        bool     `json:"-"`
}

type ImportTaskAssetsResult struct {
	TaskID           string                    `json:"task_id"`
	Provider         string                    `json:"provider"`
	ProjectID        string                    `json:"project_id,omitempty"`
	QueriedTypes     []string                  `json:"queried_types"`
	TotalCandidates  int                       `json:"total_candidates"`
	FilteredOutScope int                       `json:"filtered_out_scope,omitempty"`
	Created          int                       `json:"created"`
	Updated          int                       `json:"updated"`
	Skipped          int                       `json:"skipped"`
	ProjectConflicts int                       `json:"project_conflicts,omitempty"`
	AppliedIDs       []string                  `json:"applied_ids,omitempty"`
	Collection       *database.AssetCollection `json:"collection,omitempty"`
}

type asmImportScopeGuard struct {
	projExcludes       []scopeMatcher
	projAllows         []scopeMatcher
	taskAllows         []scopeMatcher
	resolvedInScopeIPs map[string]bool
}

func (s *Service) newASMImportScopeGuard(task *database.ASMTask, proj *database.Project) *asmImportScopeGuard {
	g := &asmImportScopeGuard{resolvedInScopeIPs: map[string]bool{}}
	if proj != nil {
		if rawScope := strings.TrimSpace(proj.ScopeJSON); rawScope != "" {
			var doc projectScopeDoc
			if json.Unmarshal([]byte(rawScope), &doc) == nil {
				g.projExcludes = parseScopeMatchers(doc.Exclude)
				for _, c := range doc.Constraints {
					if strings.EqualFold(strings.TrimSpace(c.Kind), "deny") {
						g.projExcludes = append(g.projExcludes, parseScopeMatchers([]string{c.Text})...)
					}
				}
				g.projAllows = parseScopeMatchers(doc.Targets)
			}
		}
		if len(g.projAllows) > 0 && s != nil && s.db != nil {
			if seeds, err := s.db.ListAssetScopeSeeds(5000, database.AssetListFilter{ProjectID: proj.ID}, database.RBACListAccess{Scope: database.RBACScopeAll}); err == nil {
				entries := make([]string, 0, len(seeds)*3)
				for _, seed := range seeds {
					if seed.Domain != "" {
						entries = append(entries, seed.Domain)
					}
					if seed.IP != "" {
						entries = append(entries, seed.IP)
					}
					if seed.Host != "" {
						entries = append(entries, seed.Host)
					}
				}
				g.projAllows = append(g.projAllows, parseScopeMatchers(entries)...)
			}
		}
	}
	if task != nil && strings.TrimSpace(task.Target) != "" {
		targetSource := ""
		if rawOpts := strings.TrimSpace(task.OptionsJSON); rawOpts != "" && strings.HasPrefix(rawOpts, "{") {
			var opts map[string]interface{}
			if json.Unmarshal([]byte(rawOpts), &opts) == nil {
				targetSource = strings.ToLower(strings.TrimSpace(meaningfulString(opts["target_source"])))
			}
		}
		if targetSource == "" || targetSource == "general" {
			for _, m := range parseScopeMatchers([]string{task.Target}) {
				if m.ip != nil || m.cidr != nil || strings.Contains(m.domain, ".") {
					g.taskAllows = append(g.taskAllows, m)
				}
			}
		}
	}
	return g
}

func (g *asmImportScopeGuard) active() bool {
	return g != nil && (len(g.projExcludes) > 0 || len(g.projAllows) > 0 || len(g.taskAllows) > 0)
}

func extractCandidateIdentity(domain, host, ip string) (string, net.IP) {
	candDomain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	var candIP net.IP
	if trimmedIP := strings.Trim(strings.TrimSpace(ip), "[]"); trimmedIP != "" {
		candIP = net.ParseIP(trimmedIP)
	}
	if candDomain == "" || candIP == nil {
		hDomain, hIP, _ := normalizeScopeCandidate(host)
		if candDomain == "" && hDomain != "" && strings.Contains(hDomain, ".") {
			candDomain = hDomain
		}
		if candIP == nil && hIP != nil {
			candIP = hIP
		}
	}
	return candDomain, candIP
}

func matchAnyScopeMatcher(matchers []scopeMatcher, candDomain string, candIP net.IP) bool {
	for _, m := range matchers {
		if m.matches(candDomain, candIP, nil) {
			return true
		}
	}
	return false
}

func (g *asmImportScopeGuard) registerResolvedIP(domain, host, ip string) {
	if !g.active() {
		return
	}
	candDomain, candIP := extractCandidateIdentity(domain, host, ip)
	if candDomain == "" || candIP == nil {
		return
	}
	if len(g.projExcludes) > 0 && matchAnyScopeMatcher(g.projExcludes, candDomain, candIP) {
		return
	}
	if len(g.taskAllows) > 0 && !matchAnyScopeMatcher(g.taskAllows, candDomain, candIP) {
		return
	}
	if len(g.projAllows) > 0 && !matchAnyScopeMatcher(g.projAllows, candDomain, candIP) {
		return
	}
	g.resolvedInScopeIPs[candIP.String()] = true
}

func (g *asmImportScopeGuard) allows(domain, host, ip string) bool {
	if !g.active() {
		return true
	}
	candDomain, candIP := extractCandidateIdentity(domain, host, ip)
	if candDomain == "" && candIP == nil {
		return len(g.projAllows) == 0 && len(g.taskAllows) == 0
	}
	if len(g.projExcludes) > 0 && matchAnyScopeMatcher(g.projExcludes, candDomain, candIP) {
		return false
	}
	resolvedIPAllowed := candDomain == "" && candIP != nil && g.resolvedInScopeIPs[candIP.String()]
	if len(g.taskAllows) > 0 && !matchAnyScopeMatcher(g.taskAllows, candDomain, candIP) && !resolvedIPAllowed {
		return false
	}
	if len(g.projAllows) > 0 && !matchAnyScopeMatcher(g.projAllows, candDomain, candIP) && !resolvedIPAllowed {
		return false
	}
	return true
}

func (s *Service) resolveLocalASMTask(resourceID, taskID string) (*database.ASMTask, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("task_id must not be empty")
	}
	if item, err := s.db.GetASMTask(taskID); err == nil && item != nil {
		return item, nil
	}
	if strings.TrimSpace(resourceID) != "" {
		if _, item, err := s.resolveProviderTaskID(resourceID, taskID); err == nil && item != nil {
			return item, nil
		}
	}
	return nil, fmt.Errorf("local ASM task record not found: %s", taskID)
}

func (s *Service) loadLocalizedTaskItems(ctx context.Context, task *database.ASMTask, assetType string, allowedKeys map[string]bool, skipSyncTrigger bool) ([]map[string]interface{}, error) {
	if !skipSyncTrigger {
		_, _ = s.ListTaskHistoryResults(ctx, task.ID, AssetFilter{Type: assetType, Page: 1, PageSize: 100})
	}

	rows := make([]map[string]interface{}, 0)
	for page := 1; len(rows) < maxEcosystemImportItems; page++ {
		rawItems, total, err := s.db.ListASMResultItems(task.ID, assetType, "", page, 100)
		if err != nil {
			return nil, err
		}
		if len(rawItems) == 0 {
			break
		}
		for _, raw := range rawItems {
			var obj map[string]interface{}
			if json.Unmarshal([]byte(raw), &obj) != nil || len(obj) == 0 {
				continue
			}
			if len(allowedKeys) > 0 {
				pkey := resultProviderKey(obj)
				idKey := meaningfulString(obj["id"])
				hashKey := meaningfulString(obj["hash"])
				if !allowedKeys[pkey] && !allowedKeys[idKey] && !allowedKeys[hashKey] {
					continue
				}
			}
			rows = append(rows, obj)
			if len(rows) >= maxEcosystemImportItems {
				break
			}
		}
		if page*100 >= total {
			break
		}
	}
	return rows, nil
}

// ImportTaskAssets converts localized ASM site/service/ip/domain records into
// deduplicated Asset Library entries and optionally saves a Project Collection.
func (s *Service) ImportTaskAssets(ctx context.Context, req ImportTaskAssetsRequest) (ImportTaskAssetsResult, error) {
	task, err := s.resolveLocalASMTask(req.ResourceID, req.TaskID)
	if err != nil {
		return ImportTaskAssetsResult{}, err
	}
	projectID := strings.TrimSpace(req.ProjectID)
	var proj *database.Project
	if projectID != "" {
		var projErr error
		proj, projErr = s.db.GetProject(projectID)
		if projErr != nil {
			return ImportTaskAssetsResult{}, fmt.Errorf("target project does not exist: %w", projErr)
		}
		if proj.Status == database.ProjectStatusArchived {
			return ImportTaskAssetsResult{}, fmt.Errorf("project %s is archived; assets cannot be imported", proj.Name)
		}
	}
	scopeGuard := s.newASMImportScopeGuard(task, proj)

	types := normalizeImportAssetTypes(task.Provider, req.AssetTypes)
	if len(types) == 0 {
		return ImportTaskAssetsResult{}, fmt.Errorf("no importable asset types supported by the current platform were specified")
	}
	keySet := stringSliceSet(req.ItemKeys)

	sourceTag := "asm:" + normalizeProvider(task.Provider)
	sourceQuery := strings.TrimSpace(task.Name)
	if sourceQuery == "" {
		sourceQuery = strings.TrimSpace(task.Target)
	} else if strings.TrimSpace(task.Target) != "" && !strings.Contains(sourceQuery, task.Target) {
		sourceQuery = fmt.Sprintf("%s (%s)", sourceQuery, strings.TrimSpace(task.Target))
	}

	candidates := make([]*database.Asset, 0, 128)
	for _, assetType := range types {
		rows, loadErr := s.loadLocalizedTaskItems(ctx, task, assetType, keySet, req.SkipSyncTrigger)
		if loadErr != nil {
			return ImportTaskAssetsResult{}, loadErr
		}
		for _, row := range rows {
			mapped := mapASMRowToAssets(task.Provider, assetType, row, projectID, sourceTag, sourceQuery)
			candidates = append(candidates, mapped...)
			if len(candidates) >= maxEcosystemImportItems {
				break
			}
		}
	}

	filteredOutScope := 0
	if scopeGuard.active() && len(candidates) > 0 {
		for _, cand := range candidates {
			if cand != nil {
				scopeGuard.registerResolvedIP(cand.Domain, cand.Host, cand.IP)
			}
		}
		kept := make([]*database.Asset, 0, len(candidates))
		for _, cand := range candidates {
			if cand == nil {
				continue
			}
			if !scopeGuard.allows(cand.Domain, cand.Host, cand.IP) {
				filteredOutScope++
				continue
			}
			kept = append(kept, cand)
		}
		candidates = kept
	}

	out := ImportTaskAssetsResult{
		TaskID:           task.ID,
		Provider:         task.Provider,
		ProjectID:        projectID,
		QueriedTypes:     types,
		TotalCandidates:  len(candidates),
		FilteredOutScope: filteredOutScope,
	}
	if len(candidates) == 0 {
		return out, nil
	}

	var upsertRes database.AssetImportResult
	if req.Automated {
		if projectID != "" {
			upsertRes, err = s.db.UpsertAutomatedAssetsInProject(candidates, req.OwnerUserID, req.AllowGlobal, projectID)
		} else {
			upsertRes, err = s.db.UpsertAutomatedAssets(candidates, req.OwnerUserID, req.AllowGlobal)
		}
	} else {
		if projectID != "" {
			upsertRes, err = s.db.UpsertAssetsInProject(candidates, req.OwnerUserID, req.AllowGlobal, projectID)
		} else {
			upsertRes, err = s.db.UpsertAssets(candidates, req.OwnerUserID, req.AllowGlobal)
		}
	}
	if err != nil {
		return out, err
	}
	out.Created = upsertRes.Created
	out.Updated = upsertRes.Updated
	out.Skipped = upsertRes.Skipped
	out.ProjectConflicts = upsertRes.ProjectConflicts
	out.AppliedIDs = upsertRes.AppliedIDs

	scannedAt := time.Now().UTC()
	if task.LastSyncedAt != nil && !task.LastSyncedAt.IsZero() {
		scannedAt = *task.LastSyncedAt
	}
	if len(upsertRes.AppliedIDs) > 0 {
		_ = s.db.RecordASMTaskAssetScans(upsertRes.AppliedIDs, task.ID, task.ConversationID, scannedAt)
	}

	if projectID != "" && (req.CreateCollection || strings.TrimSpace(req.CollectionName) != "") && len(upsertRes.AppliedIDs) > 0 {
		if strings.TrimSpace(task.CollectionID) != "" && strings.TrimSpace(req.CollectionName) == "" {
			if existingCol, colGetErr := s.db.GetAssetCollection(task.CollectionID); colGetErr == nil && existingCol != nil && existingCol.ProjectID == projectID {
				out.Collection = existingCol
			}
		}
		if out.Collection == nil {
			colName := strings.TrimSpace(req.CollectionName)
			if colName == "" {
				title := strings.TrimSpace(task.Name)
				if title == "" {
					title = strings.TrimSpace(task.Target)
				}
				colName = fmt.Sprintf("ASM \u00b7 %s \u00b7 %s", providerDisplayName(task.Provider), title)
			}
			col, colErr := s.db.CreateAssetCollection(projectID, colName, sourceTag, sourceQuery, req.OwnerUserID, upsertRes.AppliedIDs)
			if colErr != nil {
				return out, fmt.Errorf("assets were saved, but creating the asset collection failed: %w", colErr)
			}
			out.Collection = col
		}
	}

	if len(upsertRes.AppliedIDs) > len(req.ItemKeys) {
		task.IngestedAssets = len(upsertRes.AppliedIDs)
		if projectID != "" && task.ProjectID == "" {
			task.ProjectID = projectID
		}
		if out.Collection != nil {
			task.CollectionID = out.Collection.ID
		}
		_ = s.db.UpdateASMTask(task)
	}
	return out, nil
}

func normalizeImportAssetTypes(provider string, requested []string) []string {
	defaultTypes := []string{"site", "service", "ip", "domain"}
	src := requested
	if len(src) == 0 {
		src = defaultTypes
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(src))
	for _, t := range src {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] || !providerSupportsResultType(provider, t) {
			continue
		}
		switch t {
		case "site", "service", "ip", "domain", "npoc_service":
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func mapASMRowToAssets(provider, assetType string, row map[string]interface{}, projectID, source, sourceQuery string) []*database.Asset {
	baseTags := []string{"asm", "asm:" + normalizeProvider(provider)}
	for _, tag := range extractASMStringList(row["finger"], row["fingers"], row["technologies"], row["tech"], row["tags"], row["app"]) {
		if len(baseTags) < 12 {
			baseTags = appendUniqueString(baseTags, tag)
		}
	}

	newAsset := func() *database.Asset {
		return &database.Asset{
			ProjectID:   projectID,
			Source:      source,
			SourceQuery: sourceQuery,
			Status:      "active",
			Tags:        append([]string(nil), baseTags...),
		}
	}

	switch assetType {
	case "site":
		rawURL := firstNonEmpty(row, "site", "url", "host", "domain")
		host, ip, domain, port, proto := parseEndpointFields(rawURL)
		if p := firstPositiveInt(row, "port"); p > 0 {
			port = p
		}
		if pr := firstNonEmpty(row, "protocol", "scheme", "service"); pr != "" && proto == "" {
			proto = strings.ToLower(pr)
		}
		if explicitIP := firstValidIP(row, "ip", "host_ip"); explicitIP != "" && ip == "" {
			ip = explicitIP
		}
		if explicitDomain := firstValidDomain(row, "domain", "hostname"); explicitDomain != "" && domain == "" {
			domain = explicitDomain
		}
		if host == "" {
			host = firstNonEmptyStr(domain, ip)
		}
		if host == "" && ip == "" && domain == "" {
			return nil
		}
		a := newAsset()
		a.Host = host
		a.IP = ip
		a.Domain = domain
		a.Port = port
		a.Protocol = proto
		a.Title = truncateStr(firstNonEmpty(row, "title", "web_title", "page_title"), 300)
		a.Server = truncateStr(firstNonEmpty(row, "server", "webServer", "webserver", "banner", "headers_server"), 200)
		return []*database.Asset{a}

	case "service", "npoc_service":
		rawHost := firstNonEmpty(row, "ip", "host", "domain", "target")
		host, ip, domain, port, proto := parseEndpointFields(rawHost)
		if p := firstPositiveInt(row, "port", "port_id"); p > 0 {
			port = p
		}
		if explicitIP := firstValidIP(row, "ip"); explicitIP != "" {
			ip = explicitIP
		}
		if explicitDomain := firstValidDomain(row, "domain", "host"); explicitDomain != "" && domain == "" {
			domain = explicitDomain
		}
		svcProto := strings.ToLower(firstNonEmpty(row, "service_name", "service", "protocol", "scheme"))
		if svcProto != "" {
			proto = svcProto
		}
		if host == "" {
			host = firstNonEmptyStr(domain, ip)
		}
		if host == "" && ip == "" && domain == "" {
			return nil
		}
		a := newAsset()
		a.Host = host
		a.IP = ip
		a.Domain = domain
		a.Port = port
		a.Protocol = proto
		product := firstNonEmpty(row, "product", "server", "version", "banner")
		ver := firstNonEmpty(row, "version")
		if product != "" && ver != "" && !strings.Contains(product, ver) {
			product = product + " " + ver
		}
		a.Server = truncateStr(product, 200)
		a.Title = truncateStr(firstNonEmpty(row, "title"), 300)
		return []*database.Asset{a}

	case "ip":
		ip := firstValidIP(row, "ip", "host")
		if ip == "" {
			return nil
		}
		domains := extractASMStringList(row["domain"], row["domains"])
		primaryDomain := ""
		for _, d := range domains {
			if net.ParseIP(d) == nil && strings.Contains(d, ".") {
				primaryDomain = strings.ToLower(d)
				break
			}
		}
		country, region, city := extractGeoFields(row)

		// Expand ARL / ScopeSentry port_info or ports array when present.
		portItems := extractMapSlice(row["port_info"], row["ports"], row["services"])
		if len(portItems) > 0 {
			out := make([]*database.Asset, 0, len(portItems))
			for _, pi := range portItems {
				p := firstPositiveInt(pi, "port_id", "port")
				if p <= 0 {
					continue
				}
				a := newAsset()
				a.Host = ip
				a.IP = ip
				a.Domain = primaryDomain
				a.Port = p
				a.Protocol = strings.ToLower(firstNonEmpty(pi, "service_name", "service", "protocol"))
				prod := firstNonEmpty(pi, "product", "server", "banner")
				ver := firstNonEmpty(pi, "version")
				if prod != "" && ver != "" && !strings.Contains(prod, ver) {
					prod = prod + " " + ver
				}
				a.Server = truncateStr(prod, 200)
				a.Country, a.Province, a.City = country, region, city
				out = append(out, a)
			}
			if len(out) > 0 {
				return out
			}
		}

		a := newAsset()
		a.Host = ip
		a.IP = ip
		a.Domain = primaryDomain
		a.Port = firstPositiveInt(row, "port")
		a.Protocol = strings.ToLower(firstNonEmpty(row, "service", "service_name", "protocol"))
		a.Server = truncateStr(firstNonEmpty(row, "os_name", "server", "banner"), 200)
		a.Country, a.Province, a.City = country, region, city
		return []*database.Asset{a}

	case "domain":
		domain := firstValidDomain(row, "domain", "name", "host", "subdomain")
		if domain == "" {
			return nil
		}
		ip := firstValidIP(row, "ip")
		if ip == "" {
			for _, candidate := range extractASMStringList(row["ips"], row["record"], row["records"], row["value"]) {
				if parsed := net.ParseIP(strings.TrimSpace(candidate)); parsed != nil {
					ip = parsed.String()
					break
				}
			}
		}
		a := newAsset()
		a.Host = domain
		a.Domain = domain
		a.IP = ip
		return []*database.Asset{a}
	}
	return nil
}

// ImportTaskVulnerabilitiesRequest describes importing localized ASM security
// findings into CyberStrikeAI's Vulnerability Management table.
type ImportTaskVulnerabilitiesRequest struct {
	ResourceID       string   `json:"resource_id,omitempty"`
	TaskID           string   `json:"task_id"`
	ProjectID        string   `json:"project_id,omitempty"`
	ConversationID   string   `json:"conversation_id,omitempty"`
	ResultTypes      []string `json:"result_types,omitempty"`
	ItemKeys         []string `json:"item_keys,omitempty"`
	MinSeverity      string   `json:"min_severity,omitempty"`
	IncludeExposures bool     `json:"include_exposures,omitempty"`
	OwnerUserID      string   `json:"-"`
	SkipSyncTrigger  bool     `json:"-"`
}

type ImportTaskVulnerabilitiesResult struct {
	TaskID           string   `json:"task_id"`
	Provider         string   `json:"provider"`
	ProjectID        string   `json:"project_id,omitempty"`
	QueriedTypes     []string `json:"queried_types"`
	TotalCandidates  int      `json:"total_candidates"`
	Created          int      `json:"created"`
	SkippedDuplicate int      `json:"skipped_duplicate"`
	SkippedSeverity  int      `json:"skipped_severity"`
	CreatedIDs       []string `json:"created_ids,omitempty"`
}

func (s *Service) ImportTaskVulnerabilities(ctx context.Context, req ImportTaskVulnerabilitiesRequest) (ImportTaskVulnerabilitiesResult, error) {
	task, err := s.resolveLocalASMTask(req.ResourceID, req.TaskID)
	if err != nil {
		return ImportTaskVulnerabilitiesResult{}, err
	}
	projectID := strings.TrimSpace(req.ProjectID)
	var proj *database.Project
	if projectID != "" {
		var projErr error
		proj, projErr = s.db.GetProject(projectID)
		if projErr != nil {
			return ImportTaskVulnerabilitiesResult{}, fmt.Errorf("target project does not exist: %w", projErr)
		}
		if proj.Status == database.ProjectStatusArchived {
			return ImportTaskVulnerabilitiesResult{}, fmt.Errorf("project %s is archived; vulnerabilities cannot be imported", proj.Name)
		}
	}
	scopeGuard := s.newASMImportScopeGuard(task, proj)
	if scopeGuard.active() {
		for _, seedType := range []string{"site", "domain"} {
			if !providerSupportsResultType(task.Provider, seedType) {
				continue
			}
			seedRows, _ := s.loadLocalizedTaskItems(ctx, task, seedType, nil, true)
			for _, row := range seedRows {
				for _, cand := range mapASMRowToAssets(task.Provider, seedType, row, projectID, "", "") {
					if cand != nil {
						scopeGuard.registerResolvedIP(cand.Domain, cand.Host, cand.IP)
					}
				}
			}
		}
	}

	convID := strings.TrimSpace(req.ConversationID)
	if convID != "" {
		// Deep Assessment conversations require live exploit receipts for findings;
		// keep imported external ASM findings in the shared project vulnerability pool.
		if isAssess, checkErr := s.db.IsAssessmentConversation(convID); checkErr == nil && isAssess {
			convID = ""
		}
	}

	types := normalizeImportVulnerabilityTypes(task.Provider, req.ResultTypes, req.IncludeExposures)
	if len(types) == 0 {
		return ImportTaskVulnerabilitiesResult{}, fmt.Errorf("no importable risk/vulnerability types supported by the current platform were specified")
	}
	minRank := severityRank(req.MinSeverity)
	keySet := stringSliceSet(req.ItemKeys)

	existingFingerprints, err := s.loadExistingVulnerabilityFingerprints(projectID)
	if err != nil {
		return ImportTaskVulnerabilitiesResult{}, err
	}

	out := ImportTaskVulnerabilitiesResult{
		TaskID:       task.ID,
		Provider:     task.Provider,
		ProjectID:    projectID,
		QueriedTypes: types,
	}

	taskTag := fmt.Sprintf("ASM:%s:%s", providerDisplayName(task.Provider), firstNonEmptyStr(strings.TrimSpace(task.Name), task.ID))

	for _, rType := range types {
		rows, loadErr := s.loadLocalizedTaskItems(ctx, task, rType, keySet, req.SkipSyncTrigger)
		if loadErr != nil {
			return out, loadErr
		}
		for _, row := range rows {
			v := mapASMRowToVulnerability(task, rType, row, projectID, convID, taskTag)
			if v == nil {
				continue
			}
			if scopeGuard.active() && !scopeGuard.allows("", v.Target, "") {
				continue
			}
			out.TotalCandidates++
			if minRank > 0 && severityRank(v.Severity) < minRank {
				out.SkippedSeverity++
				continue
			}
			fp := database.VulnerabilityFingerprint(v.Type, v.Target, strings.Join([]string{v.Title, v.Description, v.Evidence}, "\n"), nil)
			v.Fingerprint = fp
			dedupKey := strings.ToLower(strings.TrimSpace(v.Target)) + "|" + strings.ToLower(strings.TrimSpace(v.Title))
			if existingFingerprints[fp] || existingFingerprints[dedupKey] {
				out.SkippedDuplicate++
				continue
			}
			created, createErr := s.db.CreateVulnerability(v)
			if createErr != nil {
				return out, createErr
			}
			if owner := strings.TrimSpace(req.OwnerUserID); owner != "" {
				_ = s.db.SetResourceOwner("vulnerability", created.ID, owner)
				_ = s.db.AssignResourceToUser(owner, "vulnerability", created.ID)
			}
			s.db.NotifyVulnerabilityCreated(created)
			existingFingerprints[fp] = true
			existingFingerprints[dedupKey] = true
			out.Created++
			out.CreatedIDs = append(out.CreatedIDs, created.ID)
		}
	}
	if out.Created > 0 {
		task.IngestedVulns += out.Created
		if projectID != "" && task.ProjectID == "" {
			task.ProjectID = projectID
		}
		_ = s.db.UpdateASMTask(task)
	}
	return out, nil
}

// autoIngestLocalizedTaskToEcosystem runs automatically once an ASM task finishes
// localizing its results so global Asset Library, Scan Coverage, Project Collections,
// Dashboard Vulnerability Stats, Asset Risk Levels, and Robot Alerts update seamlessly.
func (s *Service) autoIngestLocalizedTaskToEcosystem(ctx context.Context, item *database.ASMTask) {
	if s == nil || s.db == nil || item == nil {
		return
	}
	allowGlobal := true
	owner := strings.TrimSpace(item.OwnerUserID)
	if owner != "" {
		if access, err := s.db.ResolveRBACAccess(owner); err == nil {
			allowGlobal = access.Scope == database.RBACScopeAll
		}
	}
	projectID := strings.TrimSpace(item.ProjectID)
	if projectID == "" && strings.TrimSpace(item.ConversationID) != "" {
		if pid, err := s.db.GetConversationProjectID(item.ConversationID); err == nil {
			projectID = strings.TrimSpace(pid)
			if projectID != "" {
				item.ProjectID = projectID
				_ = s.db.UpdateASMTask(item)
			}
		}
	}
	if _, err := s.ImportTaskAssets(ctx, ImportTaskAssetsRequest{
		TaskID:           item.ID,
		ProjectID:        projectID,
		CreateCollection: projectID != "",
		OwnerUserID:      owner,
		AllowGlobal:      allowGlobal,
		SkipSyncTrigger:  true,
		Automated:        true,
	}); err != nil && s.logger != nil {
		s.logger.Warn("failed to automatically persist ASM completion into the unified asset library", zap.String("task_id", item.ID), zap.Error(err))
	}
	if _, err := s.ImportTaskVulnerabilities(ctx, ImportTaskVulnerabilitiesRequest{
		TaskID:          item.ID,
		ProjectID:       projectID,
		ConversationID:  item.ConversationID,
		MinSeverity:     "low",
		OwnerUserID:     owner,
		SkipSyncTrigger: true,
	}); err != nil && s.logger != nil {
		s.logger.Warn("failed to automatically persist ASM completion into the vulnerability database", zap.String("task_id", item.ID), zap.Error(err))
	}
}

func (s *Service) loadExistingVulnerabilityFingerprints(projectID string) (map[string]bool, error) {
	seen := make(map[string]bool)
	query := `SELECT COALESCE(fingerprint, ''), LOWER(TRIM(COALESCE(target, ''))), LOWER(TRIM(COALESCE(title, ''))) FROM vulnerabilities WHERE manually_archived = 0`
	args := []interface{}{}
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		query += ` AND project_id = ?`
		args = append(args, projectID)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return seen, nil
	}
	defer rows.Close()
	for rows.Next() {
		var fp, target, title string
		if rows.Scan(&fp, &target, &title) == nil {
			if fp != "" {
				seen[fp] = true
			}
			if target != "" || title != "" {
				seen[target+"|"+title] = true
			}
		}
	}
	return seen, nil
}

func normalizeImportVulnerabilityTypes(provider string, requested []string, includeExposures bool) []string {
	src := requested
	if len(src) == 0 {
		src = []string{"vulnerability", "nuclei_result", "takeover"}
		if includeExposures {
			src = append(src, "fileleak", "sensitive")
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(src))
	for _, t := range src {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] || !providerSupportsResultType(provider, t) {
			continue
		}
		switch t {
		case "vulnerability", "nuclei_result", "takeover", "fileleak", "sensitive":
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func mapASMRowToVulnerability(task *database.ASMTask, resultType string, row map[string]interface{}, projectID, convID, taskTag string) *database.Vulnerability {
	detailMap, _ := row["detail"].(map[string]interface{})
	if detailMap == nil {
		if pd, ok := row["provider_detail"].(map[string]interface{}); ok {
			if inner, hasData := pd["data"].(map[string]interface{}); hasData {
				detailMap = inner
			} else {
				detailMap = pd
			}
		}
	}

	target := firstNonEmpty(row, "vuln_url", "url", "target", "matched_at", "matched", "site", "domain", "host", "ip")
	if target == "" && detailMap != nil {
		target = firstNonEmpty(detailMap, "url", "target", "addr", "host")
	}
	title := firstNonEmpty(row, "vul_name", "vuln_name", "template_name", "name", "title", "vulnerability", "template_id", "plg_name")
	if title == "" && detailMap != nil {
		title = firstNonEmpty(detailMap, "vul_name", "name", "title")
	}

	switch resultType {
	case "takeover":
		if title == "" {
			cname := firstNonEmpty(row, "cname", "value", "service")
			if cname != "" {
				title = "Subdomain Takeover Risk (" + cname + ")"
			} else {
				title = "Subdomain Takeover Risk"
			}
		}
	case "fileleak":
		if title == "" {
			title = "Sensitive File/Directory Exposure: " + truncateStr(firstNonEmpty(row, "title", "url", "path"), 80)
		}
	case "sensitive":
		if title == "" {
			ruleName := firstNonEmpty(row, "name", "sid", "rule", "type", "color")
			if ruleName != "" {
				title = "Sensitive Page/API Information Exposure (" + ruleName + ")"
			} else {
				title = "Sensitive Page/API Information Exposure"
			}
		}
	}

	if target == "" && title == "" {
		return nil
	}
	if title == "" {
		title = fmt.Sprintf("[%s] %s risk finding", providerDisplayName(task.Provider), resultType)
	}
	if target == "" {
		target = task.Target
	}

	rawSev := firstNonEmpty(row, "severity", "level", "risk", "vuln_level", "color")
	if rawSev == "" && detailMap != nil {
		rawSev = firstNonEmpty(detailMap, "severity", "level")
	}
	severity := normalizeVulnSeverity(rawSev, resultType)

	vulnType := firstNonEmpty(row, "plg_type", "vuln_type", "type", "category", "template_id", "cve", "cwe")
	if vulnType == "" {
		switch resultType {
		case "takeover":
			vulnType = "Subdomain Takeover"
		case "fileleak":
			vulnType = "Sensitive File Exposure"
		case "sensitive":
			vulnType = "Information Disclosure"
		case "nuclei_result":
			vulnType = "Nuclei POC Match"
		default:
			vulnType = "ASM Scanner Finding"
		}
	}

	descParts := make([]string, 0, 4)
	for _, d := range []string{
		firstNonEmpty(row, "description", "desc", "summary", "info"),
		firstNonEmpty(detailMap, "description", "desc"),
	} {
		if d != "" {
			descParts = appendUniqueString(descParts, d)
		}
	}
	if len(descParts) == 0 {
		descParts = append(descParts, fmt.Sprintf("%s risk record detected by external ASM platform %s (task: %s).", vulnType, providerDisplayName(task.Provider), firstNonEmptyStr(task.Name, task.ID)))
	}

	evidenceParts := make([]string, 0, 6)
	for _, pair := range [][2]string{
		{"Template/Plugin", firstNonEmpty(row, "template_id", "plg_name", "plugin", "matcher_name", "matcher")},
		{"Matched", firstNonEmpty(row, "matched_at", "vuln_url", "extract", "extracted_results")},
		{"Verify/Payload", firstNonEmpty(row, "verify_data", "payload", "match", "content")},
		{"Request", firstNonEmptyStr(firstNonEmpty(row, "request", "req"), firstNonEmpty(detailMap, "request", "req", "raw_request"))},
		{"Response", truncateStr(firstNonEmptyStr(firstNonEmpty(row, "response", "resp"), firstNonEmpty(detailMap, "response", "resp", "raw_response")), 4000)},
	} {
		if strings.TrimSpace(pair[1]) != "" {
			evidenceParts = append(evidenceParts, pair[0]+":\n"+strings.TrimSpace(pair[1]))
		}
	}
	if len(evidenceParts) == 0 {
		rawBytes, _ := json.MarshalIndent(row, "", "  ")
		evidenceParts = append(evidenceParts, truncateStr(string(rawBytes), 4000))
	}

	curlCmd := firstNonEmpty(row, "curl_command", "curl")
	repro := fmt.Sprintf("1. Inspect the trigger point detected by ASM task `%s` (%s) for target `%s`.\n2. Perform safe, non-destructive verification using the request payloads/matching characteristics in the evidence.", firstNonEmptyStr(task.Name, task.ID), providerDisplayName(task.Provider), target)
	if curlCmd != "" {
		repro += "\n3. Reference reproduction command:\n```\n" + truncateStr(curlCmd, 1500) + "\n```"
	}

	remediation := firstNonEmptyStr(
		firstNonEmpty(row, "remediation", "solution", "suggestion", "reference"),
		firstNonEmpty(detailMap, "remediation", "solution", "suggestion"),
		"Remediate this security issue based on the specific component version, access controls, and input validation, then trigger a one-click retest in vulnerability management to confirm closure.",
	)

	return &database.Vulnerability{
		ConversationID:  convID,
		ProjectID:       projectID,
		ConversationTag: "ASM:" + providerDisplayName(task.Provider),
		TaskTag:         taskTag,
		Title:           truncateStr(title, 240),
		Description:     truncateStr(strings.Join(descParts, "\n\n"), 4000),
		Severity:        severity,
		Status:          "open",
		Type:            truncateStr(vulnType, 120),
		Target:          truncateStr(target, 500),
		Preconditions:   "Externally reachable (imported from ASM scan results; manual or Agent retest is recommended for confirmation)",
		ReproSteps:      repro,
		Evidence:        strings.Join(evidenceParts, "\n\n"),
		Impact:          fmt.Sprintf("Target `%s` has a potential security risk: %s (severity: %s).", target, title, severity),
		Recommendation:  truncateStr(remediation, 2000),
		RetestNotes:     "After remediation, open the vulnerability detail drawer and click \"One-click Retest\" to verify whether the same trigger path is blocked or fixed.",
	}
}

func normalizeVulnSeverity(raw, resultType string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	// Upstream ARL/ScopeSentry deployments may emit Chinese severity labels.
	switch s {
	case "critical", "crit", "\u4e25\u91cd", "\u7d27\u6025", "4", "5":
		return "critical"
	case "high", "\u9ad8", "\u9ad8\u5371", "red", "3":
		return "high"
	case "medium", "med", "moderate", "\u4e2d", "\u4e2d\u5371", "orange", "yellow", "2":
		return "medium"
	case "low", "\u4f4e", "\u4f4e\u5371", "blue", "1":
		return "low"
	case "info", "informational", "\u4fe1\u606f", "\u63d0\u793a", "green", "0":
		return "info"
	}
	switch {
	case strings.Contains(s, "crit") || strings.Contains(s, "\u4e25\u91cd"):
		return "critical"
	case strings.Contains(s, "high") || strings.Contains(s, "\u9ad8"):
		return "high"
	case strings.Contains(s, "med") || strings.Contains(s, "\u4e2d"):
		return "medium"
	case strings.Contains(s, "low") || strings.Contains(s, "\u4f4e"):
		return "low"
	case strings.Contains(s, "info") || strings.Contains(s, "\u4fe1\u606f"):
		return "info"
	}
	switch resultType {
	case "takeover":
		return "high"
	case "fileleak", "sensitive":
		return "medium"
	default:
		return "medium"
	}
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 5
	case "high":
		return 4
	case "medium":
		return 3
	case "low":
		return 2
	case "info":
		return 1
	default:
		return 0
	}
}

func stringSliceSet(items []string) map[string]bool {
	out := make(map[string]bool)
	for _, v := range items {
		if v = strings.TrimSpace(v); v != "" {
			out[v] = true
		}
	}
	return out
}

func parseEndpointFields(raw string) (host, ip, domain string, port int, proto string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", 0, ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			proto = strings.ToLower(u.Scheme)
			h := strings.Trim(strings.ToLower(u.Hostname()), "[]")
			if p, pErr := strconv.Atoi(u.Port()); pErr == nil && p > 0 {
				port = p
			} else if proto == "https" {
				port = 443
			} else if proto == "http" {
				port = 80
			}
			if parsedIP := net.ParseIP(h); parsedIP != nil {
				return parsedIP.String(), parsedIP.String(), "", port, proto
			}
			return h, "", h, port, proto
		}
	}
	if h, pStr, err := net.SplitHostPort(s); err == nil && h != "" {
		if p, pErr := strconv.Atoi(pStr); pErr == nil && p > 0 {
			port = p
		}
		h = strings.Trim(strings.ToLower(h), "[]")
		if parsedIP := net.ParseIP(h); parsedIP != nil {
			return parsedIP.String(), parsedIP.String(), "", port, proto
		}
		return h, "", h, port, proto
	}
	h := strings.Trim(strings.ToLower(s), "[]")
	if parsedIP := net.ParseIP(h); parsedIP != nil {
		return parsedIP.String(), parsedIP.String(), "", 0, ""
	}
	if strings.Contains(h, ".") && !strings.ContainsAny(h, " /\\") {
		return h, "", h, 0, ""
	}
	return "", "", "", 0, ""
}

func firstNonEmpty(row map[string]interface{}, keys ...string) string {
	if row == nil {
		return ""
	}
	for _, k := range keys {
		if v := meaningfulString(row[k]); v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstPositiveInt(row map[string]interface{}, keys ...string) int {
	if row == nil {
		return 0
	}
	for _, k := range keys {
		if raw, ok := row[k]; ok && raw != nil {
			if n := numberInt(raw); n > 0 && n <= 65535 {
				return n
			}
		}
	}
	return 0
}

func firstValidIP(row map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		raw := firstNonEmpty(row, k)
		if raw == "" {
			continue
		}
		if ip := net.ParseIP(strings.Trim(raw, "[]")); ip != nil {
			return ip.String()
		}
	}
	return ""
}

func firstValidDomain(row map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		raw := strings.ToLower(strings.TrimSuffix(firstNonEmpty(row, k), "."))
		if raw == "" || strings.Contains(raw, "://") {
			if strings.Contains(raw, "://") {
				if u, err := url.Parse(raw); err == nil {
					raw = strings.ToLower(u.Hostname())
				}
			}
		}
		if raw != "" && net.ParseIP(raw) == nil && strings.Contains(raw, ".") && !strings.ContainsAny(raw, " /:\\") {
			return raw
		}
	}
	return ""
}

func extractASMStringList(values ...interface{}) []string {
	var out []string
	for _, val := range values {
		switch typed := val.(type) {
		case string:
			for _, part := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
				if p := strings.TrimSpace(part); p != "" {
					out = appendUniqueString(out, p)
				}
			}
		case []string:
			for _, item := range typed {
				if p := strings.TrimSpace(item); p != "" {
					out = appendUniqueString(out, p)
				}
			}
		case []interface{}:
			for _, item := range typed {
				switch sub := item.(type) {
				case string:
					if p := strings.TrimSpace(sub); p != "" {
						out = appendUniqueString(out, p)
					}
				case map[string]interface{}:
					if p := firstNonEmpty(sub, "name", "finger", "app", "title", "value"); p != "" {
						out = appendUniqueString(out, p)
					}
				}
			}
		}
	}
	return out
}

func extractMapSlice(values ...interface{}) []map[string]interface{} {
	var out []map[string]interface{}
	for _, val := range values {
		arr, ok := val.([]interface{})
		if !ok {
			continue
		}
		for _, item := range arr {
			if m, isMap := item.(map[string]interface{}); isMap {
				out = append(out, m)
			}
		}
	}
	return out
}

func extractGeoFields(row map[string]interface{}) (country, province, city string) {
	country = firstNonEmpty(row, "country", "country_name")
	province = firstNonEmpty(row, "region", "province", "region_name")
	city = firstNonEmpty(row, "city")
	if geo, ok := row["geo_city"].(map[string]interface{}); ok {
		if country == "" {
			country = firstNonEmpty(geo, "country_name", "country")
		}
		if province == "" {
			province = firstNonEmpty(geo, "region_name", "province")
		}
		if city == "" {
			city = firstNonEmpty(geo, "city")
		}
	}
	return truncateStr(country, 80), truncateStr(province, 80), truncateStr(city, 80)
}

func appendUniqueString(list []string, item string) []string {
	item = strings.TrimSpace(item)
	if item == "" {
		return list
	}
	for _, existing := range list {
		if strings.EqualFold(existing, item) {
			return list
		}
	}
	return append(list, item)
}

func truncateStr(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return s
}
