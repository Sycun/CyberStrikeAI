package handler

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"go.uber.org/zap"
)

// webshellOSProbeCommand is the probe command: it exploits the difference in `%OS%` expansion between Windows cmd and POSIX shell to detect the OS.
//   - Windows cmd: `%OS%` expands to `Windows_NT`, echoing `:OSPROBE_Windows_NT:END`
//   - POSIX sh/bash: `%OS%` is not variable syntax and stays literal, echoing `:OSPROBE_%OS%:END`
//
// A single command yields a clear, mutually exclusive signal, avoiding the cost of two probes.
// The colons wrap the marker so string matching remains reliable if a shell adds extra whitespace/BOM.
const webshellOSProbeCommand = "echo :OSPROBE_%OS%:END"

// probeWebshellOSViaExec infers the target OS from the output of a single command execution.
//
// Returns:
//   - "windows" / "linux": identified successfully
//   - "": indeterminate (callers should keep the existing fallback logic)
//
// The execFn argument is a closure that "sends a command and gets output", letting HTTP and MCP entry points share the same probe logic
// without caring how the underlying packets are sent.
func probeWebshellOSViaExec(execFn func(cmd string) (output string, ok bool)) string {
	if execFn == nil {
		return ""
	}
	out, ok := execFn(webshellOSProbeCommand)
	if !ok {
		return ""
	}
	return classifyWebshellOSProbeOutput(out)
}

// classifyWebshellOSProbeOutput is a pure function that determines the OS from the probe command output.
// Extracted so unit tests can cover all branches without real HTTP calls.
func classifyWebshellOSProbeOutput(out string) string {
	if out == "" {
		return ""
	}
	lower := strings.ToLower(out)

	// Strong Windows signal: cmd.exe successfully expanded the %OS% variable
	if strings.Contains(out, "Windows_NT") {
		return "windows"
	}
	// Fallback: some older Windows versions may expand `%OS%` to other text (very rare); also check secondary clues like PATH/OS
	if strings.Contains(lower, "microsoft windows") {
		return "windows"
	}

	// Strong Linux/Unix signal: `%OS%` was echoed literally, meaning the shell is not cmd.exe
	if strings.Contains(out, "%OS%") {
		return "linux"
	}

	// Secondary clues: some webshells on Linux may use other shells (e.g. zsh/ash),
	// but they also do not expand `%OS%`; if the OSPROBE header appears without the %OS% literal,
	// the output was truncated or filtered midway, so conservatively return empty to let callers fall back.
	return ""
}

// newHTTPExecFn builds a "send command and get output" closure for the HTTP FileOp path, reused by the probe.
// Parameters come from the HTTP request, reusing the existing buildExecURL / buildExecBody command builders,
// ensuring probe packets and real file operation packets use the exact same webshell protocol (GET/POST, parameter names, encoding).
func (h *WebShellHandler) newHTTPExecFn(targetURL, password, shellType, method, cmdParam, encoding string) func(string) (string, bool) {
	useGET := strings.ToUpper(strings.TrimSpace(method)) == "GET"
	if strings.TrimSpace(cmdParam) == "" {
		cmdParam = "cmd"
	}
	return func(cmd string) (string, bool) {
		var (
			httpReq *http.Request
			err     error
		)
		if useGET {
			u := h.buildExecURL(targetURL, shellType, password, cmdParam, cmd)
			httpReq, err = http.NewRequest(http.MethodGet, u, nil)
		} else {
			body := h.buildExecBody(shellType, password, cmdParam, cmd)
			httpReq, err = http.NewRequest(http.MethodPost, targetURL, bytes.NewReader(body))
			if err == nil {
				httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
		}
		if err != nil {
			return "", false
		}
		httpReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; CyberStrikeAI-WebShell/1.0)")
		resp, err := h.client.Do(httpReq)
		if err != nil {
			return "", false
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return decodeWebshellOutput(raw, encoding), resp.StatusCode == http.StatusOK
	}
}

// persistDetectedOS writes the probe result back to the connection table; failures are only logged and do not block the main flow.
// By design it only triggers an UPDATE and never creates records, so an unknown connectionID simply gives up silently.
func (h *WebShellHandler) persistDetectedOS(connectionID, detected string) {
	connectionID = strings.TrimSpace(connectionID)
	detected = normalizeWebshellOS(detected)
	if connectionID == "" || detected == "" || detected == "auto" {
		return
	}
	conn, err := h.db.GetWebshellConnection(connectionID)
	if err != nil || conn == nil {
		// Not all callers provide a valid ID (e.g. ad-hoc tests); return silently
		return
	}
	if normalizeWebshellOS(conn.OS) != "auto" {
		// The user explicitly selected an OS; respect that choice and do not overwrite automatically
		return
	}
	conn.OS = detected
	if err := h.db.UpdateWebshellConnection(conn); err != nil {
		h.logger.Warn("Failed to persist webshell probe result", zap.String("id", connectionID), zap.String("os", detected), zap.Error(err))
		return
	}
	h.logger.Info("webshell auto OS probe succeeded and was persisted", zap.String("id", connectionID), zap.String("os", detected))
}
