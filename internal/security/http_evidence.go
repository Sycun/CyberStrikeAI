package security

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
)

var (
	reHTTPStatusLine = regexp.MustCompile(`(?m)^HTTP/\d+(?:\.\d+)?\s+(\d{3})(?:\s+.*)?$`)
	reHTTPMetaCode   = regexp.MustCompile(`(?mi)^Http Code:\s*(\d{3})\b`)
)

// recordHTTPFrameworkEvidence bridges CSAI's existing http-framework-test YAML
// tool into the unified encrypted operation_evidence store so legacy roles,
// chat turns, batch tasks and deep assessments share one HTTP evidence chain.
func recordHTTPFrameworkEvidence(ctx context.Context, toolName string, args map[string]interface{}, output string, started time.Time) string {
	if toolName != "http-framework-test" {
		return output
	}
	store := evidence.Default()
	if !store.Enabled("http") {
		return output
	}
	rawURL, _ := args["url"].(string)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return output
	}
	method, _ := args["method"].(string)
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "GET"
	}
	reqHeaders := parseFrameworkHeaders(args["headers"])
	if cookies, _ := args["cookies"].(string); strings.TrimSpace(cookies) != "" && reqHeaders.Get("Cookie") == "" {
		reqHeaders.Set("Cookie", strings.TrimSpace(cookies))
	}
	reqBody := ""
	if data, _ := args["data"].(string); data != "" {
		reqBody = data
	} else if js, _ := args["json"].(string); js != "" {
		reqBody = js
		if reqHeaders.Get("Content-Type") == "" {
			reqHeaders.Set("Content-Type", "application/json")
		}
	}
	status, respHeaders, respBody := parseFrameworkResponse(output)
	p, _ := authctx.PrincipalFromContext(ctx)
	id := evidence.Identity{
		OwnerID:        p.UserID,
		ProjectID:      mcp.MCPProjectIDFromContext(ctx),
		ConversationID: mcp.MCPConversationIDFromContext(ctx),
		ExecutionID:    mcp.MCPExecutionIDFromContext(ctx),
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	evID, err := store.Save(saveCtx, evidence.Record{
		Identity:   id,
		Kind:       "http",
		Source:     "http-framework-test",
		Method:     method,
		URL:        rawURL,
		Status:     status,
		DurationMS: time.Since(started).Milliseconds(),
		Provenance: &evidence.Provenance{
			CaptureMode: evidence.CaptureModeStdoutBridge,
			Transforms:  []string{"stdout_parsed"},
		},
	}, evidence.Payload{
		RequestHeaders:  reqHeaders,
		Request:         []byte(reqBody),
		ResponseHeaders: respHeaders,
		Response:        []byte(respBody),
	})
	if err != nil || evID == "" {
		return output
	}
	return strings.TrimRight(output, "\n") + "\n[HTTP Evidence ID: " + evID + "]\n"
}

func parseFrameworkHeaders(raw interface{}) http.Header {
	h := make(http.Header)
	s, _ := raw.(string)
	s = strings.TrimSpace(s)
	if s == "" {
		return h
	}
	var obj map[string]interface{}
	if json.Unmarshal([]byte(s), &obj) == nil && obj != nil {
		for k, v := range obj {
			if k = strings.TrimSpace(k); k != "" && v != nil {
				h.Set(k, strings.TrimSpace(toString(v)))
			}
		}
		return h
	}
	for _, line := range strings.Split(strings.ReplaceAll(s, ";", "\n"), "\n") {
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		if k != "" {
			h.Add(k, v)
		}
	}
	return h
}

func toString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func parseFrameworkResponse(output string) (int, http.Header, string) {
	headers := make(http.Header)
	status := 0
	if m := reHTTPMetaCode.FindStringSubmatch(output); len(m) == 2 {
		status, _ = strconv.Atoi(m[1])
	}
	section := output
	if idx := strings.Index(section, "===== Response #1 ====="); idx >= 0 {
		section = strings.TrimPrefix(section[idx:], "===== Response #1 =====")
		section = strings.TrimLeft(section, "\r\n")
	}
	if idx := strings.Index(section, "\n----- Meta #1 -----"); idx >= 0 {
		section = section[:idx]
	}
	for strings.HasPrefix(section, "[proxy pool]") || strings.HasPrefix(section, "[saved response body") {
		if nl := strings.IndexByte(section, '\n'); nl >= 0 {
			section = section[nl+1:]
		} else {
			break
		}
	}
	if loc := reHTTPStatusLine.FindStringSubmatchIndex(section); len(loc) >= 4 && loc[0] == 0 {
		if code, err := strconv.Atoi(section[loc[2]:loc[3]]); err == nil && status == 0 {
			status = code
		}
		rest := strings.TrimPrefix(section[loc[1]:], "\r")
		rest = strings.TrimPrefix(rest, "\n")
		sep := strings.Index(rest, "\n\n")
		sepLen := 2
		if crlf := strings.Index(rest, "\r\n\r\n"); crlf >= 0 && (sep < 0 || crlf < sep) {
			sep = crlf
			sepLen = 4
		}
		if sep >= 0 {
			for _, line := range strings.Split(rest[:sep], "\n") {
				line = strings.TrimRight(line, "\r")
				if idx := strings.IndexByte(line, ':'); idx > 0 {
					headers.Add(strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]))
				}
			}
			section = rest[sep+sepLen:]
		}
	}
	return status, headers, strings.TrimSpace(section)
}
