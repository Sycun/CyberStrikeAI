package projectprompt

// ShellExecExecuteGuidanceSection is appended to single-/multi-agent system prompts: division of labor between exec and execute (kept brief).
func ShellExecExecuteGuidanceSection() string {
	return `Shell (exec/execute): prefer dedicated MCP tools when available; use exec for system commands (pipes, workdir, background &); use execute for scripts under skills/ (with read_file and skill); split multi-step scans into separate calls and do not chain multiple scanners in one shell command. Long scripts, request bodies, or payloads must first be written to the session working directory with write_file, then run with short exec/execute commands; do not embed long content in command. Downloads and temporary files must be written to the "session working directory" named in the system prompt; do not use /tmp.`
}

// ShellExecExecuteGuidanceReconSuffix is an optional one-line addendum for recon sub-agents.
func ShellExecExecuteGuidanceReconSuffix() string {
	return `For enumeration, prefer dedicated MCP tools such as subfinder and amass; do not chain long commands with exec/execute.`
}
