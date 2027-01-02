package evidence

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrReplayConflict  = errors.New("poc replay conflict")
	ErrReplayForbidden = errors.New("poc replay forbidden by scope policy")
)

type ReplayRequest struct {
	AllowMutating  bool              `json:"allow_mutating"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	BaseURL        string            `json:"base_url,omitempty"`
	InsecureTLS    bool              `json:"insecure_tls,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	Params         map[string]string `json:"params,omitempty"`
}

type ReplayStepVerdict struct {
	Index      int    `json:"index"`
	EvidenceID string `json:"evidence_id"`
	Role       string `json:"role"`
	Method     string `json:"method"`
	URL        string `json:"url"`
	Status     int    `json:"status"`
	Matched    bool   `json:"matched"`
	DurationMS int64  `json:"duration_ms"`
	Note       string `json:"note,omitempty"`
}

type ReplayResult struct {
	VulnerabilityID string              `json:"vulnerability_id"`
	Verdict         string              `json:"verdict"` // reproduced | not_reproduced | inconclusive
	Summary         string              `json:"summary"`
	VerifiedAt      string              `json:"verified_at"`
	DurationMS      int64               `json:"duration_ms"`
	Steps           []ReplayStepVerdict `json:"steps"`
}

type ScopeCheckFunc func(ctx context.Context, rawURL string) error

// VerifyReplay executes a zero-LLM deterministic replay of a compiled PoCBundle.
// It fails closed (409 Conflict) before sending traffic when the bundle lacks proof steps,
// has truncated/non-replayable bodies, contains mutating methods without AllowMutating,
// or requires parameterized credentials that were not supplied.
func VerifyReplay(ctx context.Context, bundle PoCBundle, req ReplayRequest, scopeCheck ScopeCheckFunc, customTransport http.RoundTripper) (ReplayResult, error) {
	started := time.Now()
	out := ReplayResult{
		VulnerabilityID: bundle.VulnerabilityID,
		Verdict:         "inconclusive",
		VerifiedAt:      started.UTC().Format(time.RFC3339),
		Steps:           []ReplayStepVerdict{},
	}
	if bundle.Completeness == "narrative_only" || len(bundle.Steps) == 0 {
		return out, fmt.Errorf("%w: 漏洞未绑定可重放的 HTTP 证据（narrative_only）", ErrReplayConflict)
	}
	hasProof := false
	for _, st := range bundle.Steps {
		if st.Role == "proof" || st.Role == "verification" {
			hasProof = true
		}
		if st.NonReplayable {
			return out, fmt.Errorf("%w: 步骤 #%d 存在截断或不可重放载荷 (%s)", ErrReplayConflict, st.Index, strings.Join(st.Warnings, ","))
		}
		if st.Mutating && !req.AllowMutating {
			return out, fmt.Errorf("%w: 步骤 #%d 含非幂等请求 (%s)，需显式指定 allow_mutating=true", ErrReplayConflict, st.Index, st.Method)
		}
	}
	if !hasProof {
		return out, fmt.Errorf("%w: 仅含基线步骤，缺少证明步骤（proof）", ErrReplayConflict)
	}

	// Verify all required secret placeholders are supplied; never probe unauthenticated by accident.
	paramValues := map[string]string{}
	for k, v := range req.Params {
		paramValues[strings.TrimSpace(k)] = v
	}
	for _, p := range bundle.Parameters {
		if !p.Required {
			continue
		}
		val := paramValues[p.Name]
		if val == "" && (p.Kind == "header" || p.Kind == "cookie") {
			for hk, hv := range req.Headers {
				if strings.EqualFold(strings.TrimSpace(hk), p.Location) && strings.TrimSpace(hv) != "" {
					val = hv
					paramValues[p.Name] = val
					break
				}
			}
		}
		if strings.TrimSpace(val) == "" {
			return out, fmt.Errorf("%w: 缺少必需的参数化凭据 %s（对应 %s），拒绝无凭据盲放以免误判已修复", ErrReplayConflict, p.Name, p.Location)
		}
	}

	resolveStr := func(raw string) string {
		res := raw
		for _, p := range bundle.Parameters {
			ph := "{{" + p.Name + "}}"
			if !strings.Contains(res, ph) {
				continue
			}
			v := paramValues[p.Name]
			if p.Encoding == "url_query" {
				v = url.QueryEscape(v)
			}
			res = strings.ReplaceAll(res, ph, v)
		}
		return res
	}

	timeoutSec := req.TimeoutSeconds
	if timeoutSec <= 0 || timeoutSec > 60 {
		timeoutSec = 15
	}
	tr := customTransport
	if tr == nil {
		tr = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: req.InsecureTLS}, //nolint:gosec // operator opt-in for self-signed staging targets
		}
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   time.Duration(timeoutSec) * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Pre-flight scope check on every target URL before sending any packet.
	resolvedURLs := make([]string, len(bundle.Steps))
	for i, st := range bundle.Steps {
		uStr := resolveStr(st.URL)
		if strings.TrimSpace(req.BaseURL) != "" {
			if baseU, bErr := url.Parse(strings.TrimSpace(req.BaseURL)); bErr == nil && baseU.Scheme != "" && baseU.Host != "" {
				if origU, oErr := url.Parse(uStr); oErr == nil {
					origU.Scheme = baseU.Scheme
					origU.Host = baseU.Host
					uStr = origU.String()
				}
			}
		}
		if scopeCheck != nil {
			if err := scopeCheck(ctx, uStr); err != nil {
				return out, fmt.Errorf("%w: %v", ErrReplayForbidden, err)
			}
		}
		resolvedURLs[i] = uStr
	}

	proofTotal := 0
	proofMatches := 0

	for i, st := range bundle.Steps {
		stepStart := time.Now()
		uStr := resolvedURLs[i]
		var bodyReader io.Reader
		if st.Body != "" {
			bodyReader = strings.NewReader(resolveStr(st.Body))
		}
		httpReq, err := http.NewRequestWithContext(ctx, st.Method, uStr, bodyReader)
		if err != nil {
			out.Summary = fmt.Sprintf("构造步骤 #%d 请求失败: %v", st.Index, err)
			out.DurationMS = time.Since(started).Milliseconds()
			return out, nil
		}
		for hk, hv := range st.Headers {
			httpReq.Header.Set(hk, resolveStr(hv))
		}
		for hk, hv := range req.Headers {
			httpReq.Header.Set(hk, hv)
		}

		resp, doErr := client.Do(httpReq)
		dur := time.Since(stepStart).Milliseconds()
		if doErr != nil {
			out.Steps = append(out.Steps, ReplayStepVerdict{
				Index: st.Index, EvidenceID: st.EvidenceID, Role: st.Role, Method: st.Method,
				URL: SafeURL(uStr), DurationMS: dur, Note: "transport_error",
			})
			out.Summary = fmt.Sprintf("步骤 #%d 网络连接或超时异常，结论不确定", st.Index)
			out.DurationMS = time.Since(started).Milliseconds()
			return out, nil
		}
		rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		_ = resp.Body.Close()

		if (resp.StatusCode == 429 || resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504) && st.Expected.StatusCode != resp.StatusCode {
			out.Steps = append(out.Steps, ReplayStepVerdict{
				Index: st.Index, EvidenceID: st.EvidenceID, Role: st.Role, Method: st.Method,
				URL: SafeURL(uStr), Status: resp.StatusCode, DurationMS: dur, Note: "transient_gateway_or_ratelimit",
			})
			out.Summary = fmt.Sprintf("步骤 #%d 遇到网关或限流状态码 HTTP %d，结论不确定", st.Index, resp.StatusCode)
			out.DurationMS = time.Since(started).Milliseconds()
			return out, nil
		}

		matched := resp.StatusCode == st.Expected.StatusCode
		if matched && st.Expected.ContentType != "" {
			gotCT, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
			if !strings.EqualFold(strings.TrimSpace(gotCT), st.Expected.ContentType) {
				matched = false
			}
		}
		if matched && st.Expected.LocationPref != "" {
			if !strings.HasPrefix(resp.Header.Get("Location"), st.Expected.LocationPref) {
				matched = false
			}
		}
		bodyText := string(rawBody)
		if matched {
			for _, marker := range st.Expected.BodyContains {
				if !strings.Contains(bodyText, marker) {
					matched = false
					break
				}
			}
		}

		out.Steps = append(out.Steps, ReplayStepVerdict{
			Index: st.Index, EvidenceID: st.EvidenceID, Role: st.Role, Method: st.Method,
			URL: SafeURL(uStr), Status: resp.StatusCode, Matched: matched, DurationMS: dur,
		})
		if st.Role == "baseline" || st.Role == "control" {
			if !matched {
				out.Summary = fmt.Sprintf("基线对照步骤 #%d 发生漂移 (HTTP %d vs 预期 %d)，结论不确定", st.Index, resp.StatusCode, st.Expected.StatusCode)
				out.DurationMS = time.Since(started).Milliseconds()
				return out, nil
			}
		} else if st.Role == "proof" || st.Role == "verification" {
			proofTotal++
			if matched {
				proofMatches++
			}
		}
	}

	out.DurationMS = time.Since(started).Milliseconds()
	switch {
	case proofTotal == 0:
		out.Verdict = "inconclusive"
		out.Summary = "缺少可比对的证明步骤"
	case proofMatches == proofTotal:
		out.Verdict = "reproduced"
		out.Summary = fmt.Sprintf("基线通过且全部 %d 个证明步骤断言复现，漏洞仍存在", proofTotal)
	case proofMatches == 0:
		out.Verdict = "not_reproduced"
		out.Summary = fmt.Sprintf("基线对照正常且全部 %d 个证明步骤特征已消失，补丁修复已确认", proofTotal)
	default:
		out.Verdict = "inconclusive"
		out.Summary = fmt.Sprintf("仅部分证明步骤匹配 (%d/%d)，需进一步人工或洁净室复核", proofMatches, proofTotal)
	}
	return out, nil
}

// CanCleanRoomAutoReplay reports whether a bundle qualifies for zero-model clean-room
// HTTP replay before spawning an isolated blind verification LLM session.
func CanCleanRoomAutoReplay(bundle PoCBundle) bool {
	if bundle.Completeness != "executable" || len(bundle.Parameters) > 0 || len(bundle.Steps) == 0 {
		return false
	}
	hasProof := false
	for _, st := range bundle.Steps {
		if st.Mutating || st.NonReplayable || st.Body != "" {
			return false
		}
		if st.Method != http.MethodGet && st.Method != http.MethodHead {
			return false
		}
		if st.Role == "proof" && (len(st.Expected.BodyContains) > 0 || st.Expected.LocationPref != "") {
			hasProof = true
		}
	}
	return hasProof
}
