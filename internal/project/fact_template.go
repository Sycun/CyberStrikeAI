package project

import (
	"fmt"
	"strings"

	"cyberstrike-ai/internal/projectprompt"
)

// Fact category constants (written to the category field of upsert_project_fact).
const (
	FactCategoryTarget   = "target"
	FactCategoryAuth     = "auth"
	FactCategoryInfra    = "infra"
	FactCategoryBusiness = "business"
	FactCategoryFinding  = "finding"
	FactCategoryChain    = "chain"
	FactCategoryExploit  = "exploit"
	FactCategoryPOC      = "poc"
	FactCategoryNote     = "note"
)

// RequiresAttackChainBody reports whether the fact should carry a reproducible attack chain / exploit details (in body, not only summary).
func RequiresAttackChainBody(category, factKey string) bool {
	c := strings.ToLower(strings.TrimSpace(category))
	switch c {
	case FactCategoryFinding, FactCategoryChain, FactCategoryExploit, FactCategoryPOC, "vuln":
		return true
	}
	key := strings.ToLower(strings.TrimSpace(factKey))
	for _, prefix := range []string{"finding/", "chain/", "exploit/", "poc/"} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// IsSparseFactBody returns true when an attack-chain fact body is too short or lacks key sections (soft validation; does not block writes).
func IsSparseFactBody(category, factKey, body string) bool {
	if !RequiresAttackChainBody(category, factKey) {
		return false
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return true
	}
	lower := strings.ToLower(body)
	// It should include at least one reproducible clue: steps/request/command/code block.
	// Legacy Chinese markers are kept for facts written before the English-first migration.
	hasSteps := strings.Contains(lower, "attack chain") || strings.Contains(lower, "## attack") ||
		strings.Contains(lower, "\u653b\u51fb\u94fe") || strings.Contains(lower, "## \u653b\u51fb") ||
		strings.Contains(lower, "## exploit") || strings.Contains(lower, "## poc")
	hasHTTP := strings.Contains(lower, "```http") || strings.Contains(lower, "```bash") ||
		strings.Contains(lower, "curl ") || strings.Contains(lower, "get ") || strings.Contains(lower, "post ")
	hasReq := strings.Contains(lower, "request") || strings.Contains(lower, "response") || strings.Contains(lower, "payload") ||
		strings.Contains(lower, "\u8bf7\u6c42") || strings.Contains(lower, "\u54cd\u5e94")
	// Without structural clues such as an attack chain/POC/request, treat it as conclusion-only (regardless of length).
	return !(hasSteps || hasHTTP || hasReq)
}

// FactBodyTemplate returns the suggested body Markdown skeleton by category (for the agent to fill in real content).
func FactBodyTemplate(category, factKey string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(factKey)), "artifact/") {
		return artifactFactBodyTemplate
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(factKey)), "test/") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(factKey)), "negative/") {
		return testResultFactBodyTemplate
	}
	if RequiresAttackChainBody(category, factKey) {
		return attackChainFactBodyTemplate
	}
	return envFactBodyTemplate
}

const attackChainFactBodyTemplate = `## Conclusion (verifiable, one sentence)
<Do not write only "a vulnerability exists"; state type + location + trigger conditions>

## Target and Entry Point
- Target: <URL / IP:Port / hostname>
- Entry point: <path / endpoint / parameter>
- Preconditions: <anonymous / role / Cookie / other dependencies>

## Attack Chain (step-by-step reproducible)
1. <reconnaissance/discovery>
2. <exploitation/trigger>
3. <impact proof (file read, RCE output, unauthorized data access, etc.)>

## Exploit / POC
### Request
` + "```http\n<METHOD> <path> HTTP/1.1\nHost: ...\n...\n\n<body>\n```" + `

### Response / Observed Behavior
<key response snippets, status codes, differences>

### Commands / Scripts (if any)
` + "```bash\n<command>\n```" + `

## Key Evidence
- <tool output summary / screenshot path / conversation or message ID>

## Related
- related_vulnerability_id: <optional, corresponds to the id from record_vulnerability>
- links (upsert parameter): [{ "from": "<fact_key>", "type": "discovered_on|..." }] (from → current fact)
- Depends on (human-readable mirror in body): <fact_key, e.g. auth/session_cookie>

## Notes and Uncertainties
<pending hypotheses, environment differences, bypass attempt records>`

const envFactBodyTemplate = `## Summary
<core knowledge of this fact>

## Details
<ports/versions/paths/credential characteristics/business rules, etc.>

## Source and Evidence
<command output, response snippets, discovery time>

## Related
- Related fact_key: <optional>`

// FactRecordingGuidanceBlock is added to the system prompt: facts must capture attack-chain context, not only conclusions.
func FactRecordingGuidanceBlock() string {
	return projectprompt.FactRecordingGuidanceBlock()
}

// SparseBodyWarning is the tool response hint when an attack-chain fact body is insufficient (does not block saving).
func SparseBodyWarning(category, factKey string) string {
	if !IsSparseFactBody(category, factKey, "") {
		return ""
	}
	return fmt.Sprintf(
		"\n\n⚠ Note: category=%q / fact_key=%q is an attack-chain fact, but its body is empty or too brief. Please add the complete attack chain and POC (see template) for future audit reproduction.\nSuggested body skeleton:\n%s",
		category, factKey, FactBodyTemplate(category, factKey),
	)
}

// SparseBodyWarningIfNeeded decides whether to append the warning based on the actual body.
func SparseBodyWarningIfNeeded(category, factKey, body string) string {
	if !IsSparseFactBody(category, factKey, body) {
		return ""
	}
	return SparseBodyWarning(category, factKey)
}

const artifactFactBodyTemplate = `## Outcome and Verification Status
<Purpose, applicable target/entry point; verified success / failure / unverified>

## Files and Invocation
- Project working directory relative path: artifacts/<filename>
- Dependencies and versions: <dependency files, installation/runtime environment>
- Invocation and variable parameters: <command, input/output; reference credentials via auth/*>

## Verification Evidence
<verification time, raw command/output, applicable conditions; do not infer success from file existence>

## Related
<source conversation, dependent fact_key, related_vulnerability_id>`

const testResultFactBodyTemplate = `## Tested Conditions
<Target, entry point, parameters, identity/authentication, version, test time>

## Method and Evidence
<request/command, response differences, tool output; errors/timeouts must be noted separately>

## Conclusion and Boundaries
<success / not found under tested conditions / blocked / pending verification; do not extend to untested entry points>

## Retest Triggers
<Target/entry point/identity/version changes, insufficient original evidence, or user requests retest>

## Related
<source conversation, script artifact/*, related fact/vulnerability IDs>`
