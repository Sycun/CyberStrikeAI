package handler

import (
	"strings"

	"cyberstrike-ai/internal/database"
)

// WebshellSkillHintDefault is the Skills guidance shared by the chat page / Agent single-agent mode, placed at the end of the webshell context
// for the AI to reference when choosing a skill loading entry point.
const WebshellSkillHintDefault = "For skill packs, progressively load them using the built-in `skill` tool in a \"Multi-Agent / Agent DeepAgent\" session."

// WebshellSkillHintMultiAgent is the Skills guidance used in the multi-agent / Agent multi-agent preparation stage
const WebshellSkillHintMultiAgent = "For skill packs, use the built-in `skill` tool of the Agent multi-agent mode."

// webshellAssistantToolList is the list of tools the AI assistant may use in the WebShell context (shown to the model).
// Note: this is only a display string; the actual permission restriction is enforced by the roleTools slice set by callers.
const webshellAssistantToolList = "webshell_exec, webshell_file_list, webshell_file_read, webshell_file_write, record_vulnerability, list_vulnerabilities, get_vulnerability, get_project_scope, upsert_project_fact, get_project_fact, list_project_facts, search_project_facts, deprecate_project_fact, restore_project_fact, list_knowledge_risk_types, search_knowledge_base"

// BuildWebshellAssistantContext assembles the AI assistant's context prompt from the connection info and the user's original message.
// The context includes: connection ID, remark, target OS (with recommended command set), response encoding, available tool list, Skills loading entry point,
// and the final user request. Callers only need to decide the skillHint text (defaulting to WebshellSkillHintDefault).
//
// This logic was extracted into a shared function to avoid copy-paste across agent.go / multi_agent_prepare.go and
// to ensure OS / Encoding prompt updates happen in one place, tested once, and take effect everywhere.
func BuildWebshellAssistantContext(conn *database.WebShellConnection, skillHint, userMsg string) string {
	if conn == nil {
		// Safeguard: callers already guarantee conn is non-nil; this is only a defensive return of the original message
		return userMsg
	}
	remark := conn.Remark
	if remark == "" {
		remark = conn.URL
	}

	targetOS := resolveWebshellOS(conn.OS, conn.Type) // Normalized to "linux" / "windows"
	encoding := normalizeWebshellEncoding(conn.Encoding)
	if skillHint == "" {
		skillHint = WebshellSkillHintDefault
	}

	var b strings.Builder
	b.Grow(512 + len(userMsg))

	b.WriteString("[WebShell Assistant Context] Connection ID: ")
	b.WriteString(conn.ID)
	b.WriteString(", remark: ")
	b.WriteString(remark)
	b.WriteByte('\n')

	// Target OS: explicitly tells the AI which command set is usable/unusable, avoiding ls/cat/rm against Windows
	b.WriteString("- Target OS: ")
	b.WriteString(describeTargetOSForPrompt(targetOS))
	b.WriteByte('\n')

	// Response encoding: only mention explicitly when not auto; auto mode adapts on the backend and should not distract the model
	if encHint := describeEncodingForPrompt(encoding); encHint != "" {
		b.WriteString("- Response encoding: ")
		b.WriteString(encHint)
		b.WriteByte('\n')
	}

	// Tool list & connection_id constraint: keep the familiar wording the AI already knows
	b.WriteString("Available tools (use only when operating on this connection; set connection_id to \"")
	b.WriteString(conn.ID)
	b.WriteString("\"): ")
	b.WriteString(webshellAssistantToolList)
	b.WriteString(". Record as you go: upsert_project_fact for every confirmed new finding, record_vulnerability for every verified vulnerability; do not wait until the session ends. ")
	b.WriteString(skillHint)
	b.WriteString("\n\nUser request: ")
	b.WriteString(userMsg)

	return b.String()
}

// describeTargetOSForPrompt returns the description + recommended command set + counterexamples for an OS,
// covering the six most common file-management actions (list/read/delete/rename/mkdir/find) so the AI can copy them directly.
func describeTargetOSForPrompt(targetOS string) string {
	switch targetOS {
	case "windows":
		return "Windows (recommended cmd/PowerShell: dir /a, type, del /q /f, move /y, md, ren; " +
			"for file search use `dir /s /b filter-term` or PowerShell `Get-ChildItem -Recurse`; " +
			"avoid Unix commands such as ls / cat / rm / mv / find, which return \"is not recognized as an internal or external command\")"
	case "linux":
		return "Linux/Unix (recommended sh/bash: ls -la, cat, rm -f, mv, mkdir -p; " +
			"for file search use `find /path -name '*pattern*'`; " +
			"avoid Windows commands such as dir, type, del, move)"
	default:
		// unreachable in practice; resolveWebshellOS already falls back
		return "Unknown (run `uname || ver` first to probe the OS before choosing the command set)"
	}
}

// describeEncodingForPrompt returns a human-readable description of the response encoding; auto returns an empty string to reduce tokens.
func describeEncodingForPrompt(encoding string) string {
	switch encoding {
	case "utf-8":
		return "UTF-8 (target is natively UTF-8; no extra decoding needed)"
	case "gbk":
		return "GBK (Chinese Windows; the backend already transcodes to UTF-8, if many \\uFFFD replacement characters still appear the command failed or encoding detection was wrong)"
	case "gb18030":
		return "GB18030 (the backend already transcoded to UTF-8)"
	default:
		return ""
	}
}
