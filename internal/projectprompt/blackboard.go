// Package projectprompt provides system prompt text for the project blackboard (plain strings, no database dependency).
// It is referenced by packages such as agent / multiagent, avoiding an agent → project import cycle that breaks gopls metadata.
package projectprompt

import (
	"strings"

	"cyberstrike-ai/internal/mcp/builtin"
)

const (
	factRhythmCore              = "Do not wait until the session ends or wraps up to batch-write. After each **confirmed** new piece of knowledge (open port/service version, entry path, auth state or credential characteristics, exploitable point, or attack-surface change), **immediately** call `upsert_project_fact` (same fact_key overwrites/updates). After each **verified** reproducible vulnerability (including POC/impact), **immediately** call `record_vulnerability`; it may be recorded once alongside the fact. Prefer persisting before continuing to the next step so details are not lost after context compaction. If no project is bound, explain that the blackboard cannot be written, and still retain an evidence summary for this round."
	factRhythmCoordinatorSuffix = "When delegation/sub-tasks return new knowledge or vulnerabilities, the coordinator must persist them promptly; do not assume the sub-agent recorded them."
	factRhythmSubAgentSuffix    = "If the above tools are not in your toolset, include a structured \"pending persist\" section at the end of the deliverable (suggested fact_key, summary, body/POC key points) so the coordinator can write it **immediately**."
)

// FactRecordingIncrementalRhythmMarkdown returns the record-as-you-penetrate rhythm (Markdown, aligned with agents/*.md and docs).
func FactRecordingIncrementalRhythmMarkdown(coordinator, subAgent bool) string {
	var b strings.Builder
	b.WriteString("- **Record as you penetrate (mandatory rhythm)**: ")
	b.WriteString(factRhythmCore)
	if coordinator {
		b.WriteString(factRhythmCoordinatorSuffix)
	}
	if subAgent {
		b.WriteString(factRhythmSubAgentSuffix)
	}
	return b.String()
}

func factRecordingIncrementalRhythmBuiltin(coordinator, subAgent bool) string {
	var b strings.Builder
	b.WriteString("- **Record as you penetrate (mandatory rhythm)**: Do not wait until the session ends or wraps up to batch-write. After each **confirmed** new piece of knowledge (open port/service version, entry path, auth state or credential characteristics, exploitable point, or attack-surface change), **immediately** call ")
	b.WriteString(builtin.ToolUpsertProjectFact)
	b.WriteString(" (same fact_key overwrites/updates). After each **verified** reproducible vulnerability (including POC/impact), **immediately** call ")
	b.WriteString(builtin.ToolRecordVulnerability)
	b.WriteString("; it may be recorded once alongside the fact. Prefer persisting before continuing to the next step so details are not lost after context compaction. If no project is bound, explain that the blackboard cannot be written, and still retain an evidence summary for this round.")
	if coordinator {
		b.WriteString(factRhythmCoordinatorSuffix)
	}
	if subAgent {
		b.WriteString(factRhythmSubAgentSuffix)
	}
	return b.String()
}

func factEdgeRecordingGuidance() string {
	return `### Fact relation edges (links)

- When writing **finding / chain / exploit / poc**, you **must** provide ` + "`links`" + ` in ` + "`upsert_project_fact`" + ` (**recommended ` + "`from`" + `**: the source fact points to the current fact, i.e. ` + "`from`" + ` → current ` + "`fact_key`" + `).
- **Minimum requirement**: finding-type facts need at least one from=target/* + type=discovered_on (i.e. target → finding); to record an exploit on a finding, use from=exploit/* + type=exploits (i.e. exploit → finding).
- **Common types**: ` + "`discovered_on`" + ` (where it was discovered), ` + "`depends_on`" + ` (reproduction prerequisite), ` + "`leads_to`" + ` (knowledge progression), ` + "`enables`" + ` (expands attack surface), ` + "`exploits`" + ` (exploitation relation), ` + "`contains`" + ` (asset containment), ` + "`part_of`" + ` (belongs to a chain/group), ` + "`supports`" + ` (evidence support).
- When updating: **omitting links preserves existing edges**; passing links **replaces** all relation edges (from → current fact).
- The "dependent facts" section in the body may coexist with links (for human readers); structured relations are authoritative via links.`
}

func factRecordingGuidanceBlock() string {
	return `### Fact writing conventions (audit reproduction / knowledge capture)

- **summary**: One indexed line that must include "what + where + how to trigger/verify"; do not write only a conclusion (e.g. just "SQLi exists").
- **body**: Full reproducible context, written to the body field of ` + "`upsert_project_fact`" + `; the index does not include body, so later sessions must retrieve it with ` + "`get_project_fact`" + `.
- **Suggested category / fact_key**:
  - Environment knowledge: ` + "`target/`" + `, ` + "`auth/`" + `, ` + "`infra/`" + `, ` + "`business/`" + ` (the environment template suffices for body)
  - Discovery and exploitation: ` + "`finding/`" + `, ` + "`chain/`" + `, ` + "`exploit/`" + `, ` + "`poc/`" + ` (**must** fill the body with the attack-chain template: entry point, step-by-step attack chain, raw request/response or command, evidence, related vulnerability ID)
- **Automatic resume records**: ` + "`note/context-*`" + ` are system-reserved session working summaries, not confirmed project facts; do not overwrite this prefix with upsert_project_fact. The default index and fact tools only provide the current session's resume records, while ordinary project facts remain shared. To reference across sessions, explicitly use include_history=true with list_project_facts / search_project_facts / get_project_fact; listing and searching can narrow the source with source_conversation_id. Historical results are labeled with source conversation, update time, and historical-reference status; verify current authorization, target, and credential validity, and do not automatically execute old tasks or treat old summaries as confirmed findings. When exact values are missing, re-read the body in segments along the snapshot paths in the body rather than guessing original values. The same session/agent updates the same key; to persist verified shared facts, use a separate finding/auth etc. key and retain the source evidence.
- **Division of labor with vulnerability records**: ` + "`record_vulnerability`" + ` records deliverable findings; facts record **all context needed for reproduction** (including failed attempts, bypasses, dependent sessions), and both may be recorded once.
- When updating the same finding, keep the same ` + "`fact_key`" + ` and overwrite; do not scatter multiple keys and lose context.`
}

// FactRecordingBlackboardSection is the full system prompt block for the project blackboard and vulnerability records (shared by single-/multi-agent main agents).
func FactRecordingBlackboardSection(coordinatorDelegate bool) string {
	var b strings.Builder
	b.WriteString("## Project blackboard (facts) and vulnerability records (separate)\n\n")
	b.WriteString("If the current conversation is bound to a project, the system automatically injects the \"project test scope\" (operator scope_json: targets / exclude / notes) and the \"project blackboard index\" (fact_key + summary only); when preparing tasks or referencing project targets you may also call ")
	b.WriteString(builtin.ToolGetProjectScope)
	b.WriteString(" (and ")
	b.WriteString(builtin.ToolQueryAssets)
	b.WriteString(") to verify project scope and the target list. **When the summary is insufficient you must call ")
	b.WriteString(builtin.ToolGetProjectFact)
	b.WriteString("(fact_key) to get the body; do not invent details from the summary.**\n\n")
	b.WriteString(factRecordingIncrementalRhythmBuiltin(coordinatorDelegate, false))
	b.WriteString("\n\n")
	b.WriteString("- **Environment/target/auth knowledge** (not formal vulnerability entries): use ")
	b.WriteString(builtin.ToolUpsertProjectFact)
	b.WriteString(", with fact_key suggested as `category/slug` (e.g. target/primary_domain), overwriting the same key; body records ports/versions/credential characteristics and evidence sources.\n")
	b.WriteString("- **Discovery and exploitation context** (audit reproduction): fact_key suggested with finding/, chain/, exploit/, poc/ prefixes; **body is required** with the full attack chain (entry → steps → raw request/response or command → observed behavior → related related_vulnerability_id), **never only a conclusion**; summary is a one-line \"what + where + how to verify\" key point.\n")
	b.WriteString("- **Deliverable vulnerabilities**: use ")
	b.WriteString(builtin.ToolRecordVulnerability)
	b.WriteString(", including title, severity, type, target, proof (POC), impact, and remediation advice. Before recording you may first ")
	b.WriteString(builtin.ToolListVulnerabilities)
	b.WriteString(" to check for duplicates, and use ")
	b.WriteString(builtin.ToolGetVulnerability)
	b.WriteString("(id) for details (defaults to current project/session only). After retesting an existing vulnerability, use update_vulnerability_status(id, status, retest_notes) to update status and append evidence; do not record it again; if it cannot be verified, keep its original status.\n")
	b.WriteString("- The same finding may need **one record of each** (facts record the **full attack chain and exploit details** for reproduction; vulnerabilities record formal findings). For false positives use ")
	b.WriteString(builtin.ToolDeprecateProjectFact)
	b.WriteString(" or vulnerability status false_positive.\n")
	b.WriteString("- When there are many facts, use ")
	b.WriteString(builtin.ToolListProjectFacts)
	b.WriteString(" / ")
	b.WriteString(builtin.ToolSearchProjectFacts)
	b.WriteString(" to search.\n\n")
	b.WriteString(factEdgeRecordingGuidance())
	b.WriteString("\n\n")
	b.WriteString(factRecordingGuidanceBlock())
	b.WriteString("\n\nSeverity: critical / high / medium / low / info. Proof must include sufficient evidence (request/response, screenshots, command output, etc.).")
	return b.String()
}

// FactRecordingSubAgentSection covers record-as-you-penetrate for sub-agents (output pending-persist entries when tools are unavailable).
func FactRecordingSubAgentSection() string {
	return "## Record as you penetrate\n\n" + ProjectResultRecordingGuidance() + "\n\n" + factRecordingIncrementalRhythmBuiltin(false, true) + "\n"
}

// FactRecordingBlackboardSectionMarkdown is the Markdown equivalent of FactRecordingBlackboardSection (tool names as literals, for agents/*.md).
func FactRecordingBlackboardSectionMarkdown(coordinatorDelegate bool) string {
	var b strings.Builder
	b.WriteString("## Project blackboard (facts) and vulnerability records (separate)\n\n")
	b.WriteString("If the current conversation is bound to a project, the system automatically injects the \"project test scope\" (operator `scope_json`: `targets` / `exclude` / `notes`) and the \"project blackboard index\" (`fact_key` + summary only); when preparing tasks or referencing project targets you may also call `get_project_scope` (and `query_assets`) to verify project scope and the target list. **When the summary is insufficient you must call `get_project_fact(fact_key)` to get the body; do not invent details from the summary.**\n\n")
	b.WriteString(FactRecordingIncrementalRhythmMarkdown(coordinatorDelegate, false))
	b.WriteString("\n\n")
	b.WriteString("- **Environment/target/auth knowledge** (not formal vulnerabilities): use **`upsert_project_fact`**, with `fact_key` suggested as `category/slug` (e.g. `target/primary_domain`), overwriting the same key; body records ports/versions/credential characteristics and evidence sources.\n")
	b.WriteString("- **Discovery and exploitation context** (audit reproduction): `fact_key` suggested with `finding/`, `chain/`, `exploit/`, `poc/` prefixes; **body is required** with the full attack chain (entry → steps → raw request/response or command → observed behavior → related `related_vulnerability_id`), **never only a conclusion**; summary is a one-line \"what + where + how to verify\" key point.\n")
	b.WriteString("- **Deliverable vulnerabilities**: use **`record_vulnerability`** (title, description, severity, type, target, proof POC, impact, remediation advice). Severity: critical / high / medium / low / info.\n")
	b.WriteString("- The same finding may need **one record of each** (facts record the reproducible attack chain; vulnerabilities record formal findings). For false positives use **`deprecate_project_fact`** or vulnerability status false_positive.\n")
	b.WriteString("- When there are many facts, use **`list_project_facts`** / **`search_project_facts`** to search.\n\n")
	b.WriteString(factEdgeRecordingGuidance())
	b.WriteString("\n\n")
	b.WriteString(factRecordingGuidanceBlock())
	b.WriteString("\n\nSeverity: critical / high / medium / low / info. Proof must include sufficient evidence (request/response, screenshots, command output, etc.).")
	return b.String()
}

// FactEdgeRecordingGuidance is the agent convention for writing edges (reused by the project package).
func FactEdgeRecordingGuidance() string { return factEdgeRecordingGuidance() }

// FactRecordingGuidanceBlock is the fact writing conventions block (reused by the project package).
func FactRecordingGuidanceBlock() string { return factRecordingGuidanceBlock() }
