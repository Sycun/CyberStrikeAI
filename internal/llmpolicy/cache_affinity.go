// Package llmpolicy resolves provider-specific Prompt Cache Affinity routing headers,
// request-level prompt_cache_key digests, and single-attempt TokenHub 410001 rotation.
package llmpolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	stdpath "path"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/config"
)

type ResolvedPolicy struct {
	Platform            string `json:"platform"`
	SessionHeaderName   string `json:"session_header_name,omitempty"`
	SessionHeaderValue  string `json:"-"` // never serialized to preview APIs
	SendPromptCacheKey  bool   `json:"send_prompt_cache_key"`
	PromptCacheKey      string `json:"-"` // SHA-256 digest of logical session ID
	Allow410001Recovery bool   `json:"allow_410001_recovery"`
	MatchedDefault      bool   `json:"matched_default"`
}

type rotatedEntry struct {
	rotatedSession string
	updatedAt      time.Time
}

var (
	rotMu      sync.Mutex
	rotatedMap = map[string]rotatedEntry{}
)

// Resolve computes the effective cache-affinity policy for an endpoint URL, wire format
// ("openai" / "claude"), logical conversation/session ID, and configured options.
func Resolve(rawBaseURL, provider, logicalSessionID string, opts config.CacheAffinityConfig) ResolvedPolicy {
	hdrMode := strings.ToLower(strings.TrimSpace(opts.SessionHeaderMode))
	recMode := strings.ToLower(strings.TrimSpace(opts.SessionRecoveryMode))
	keyMode := strings.ToLower(strings.TrimSpace(opts.PromptCacheKeyMode))
	customKey := strings.TrimSpace(opts.SessionHeaderKey)

	if hdrMode == "" && customKey != "" {
		hdrMode = "custom"
	}
	// Default to "auto" when unconfigured so known MaaS gateways get sticky cache routing automatically,
	// while explicit "off" disables it cleanly.
	if hdrMode == "" {
		hdrMode = "auto"
	}
	if recMode == "" {
		recMode = "auto"
	}
	if keyMode == "" {
		keyMode = "auto"
	}

	out := ResolvedPolicy{Platform: "generic"}
	u, err := url.Parse(strings.TrimSpace(rawBaseURL))
	isHTTPS := err == nil && strings.EqualFold(u.Scheme, "https") && u.User == nil && (u.Port() == "" || u.Port() == "443")
	host := ""
	cleanPath := "/"
	if err == nil {
		host = strings.ToLower(u.Hostname())
		cleanPath = stdpath.Clean(strings.ToLower(u.Path)) + "/"
	}
	isClaude := strings.EqualFold(strings.TrimSpace(provider), "claude")

	var autoHeader string
	autoBodyKey := false
	autoRecovery := false

	if isHTTPS {
		switch {
		case host == "tokenhub.tencentmaas.com" && strings.HasPrefix(cleanPath, "/v1/") && !isClaude:
			out.Platform = "tencent_tokenhub"
			autoHeader = "X-Session-ID"
			autoBodyKey = true
			autoRecovery = true
			out.MatchedDefault = true
		case host == "openrouter.ai" && strings.HasPrefix(cleanPath, "/api/"):
			out.Platform = "openrouter"
			autoHeader = "x-session-id"
			out.MatchedDefault = true
		case host == "api.fireworks.ai" && strings.HasPrefix(cleanPath, "/inference/v1/") && !isClaude:
			out.Platform = "fireworks"
			autoHeader = "x-session-affinity"
			out.MatchedDefault = true
		case host == "api.modelarts-maas.com" || host == "api-ap-southeast-1.modelarts-maas.com":
			out.Platform = "huawei_maas"
			autoHeader = "X-Session-ID"
			out.MatchedDefault = true
		case host == "opencode.ai" && (strings.HasPrefix(cleanPath, "/inference/go/") || strings.HasPrefix(cleanPath, "/zen/go/")):
			out.Platform = "opencode"
			autoHeader = "x-opencode-session"
			out.MatchedDefault = true
		case host == "ark.cn-beijing.volces.com" && strings.HasPrefix(cleanPath, "/api/v3/") && !isClaude:
			out.Platform = "volcengine_ark"
			autoBodyKey = true
			out.MatchedDefault = true
		case host == "qianfan.baidubce.com" && strings.HasPrefix(cleanPath, "/v2/") && !isClaude:
			out.Platform = "baidu_qianfan"
			autoBodyKey = true
			out.MatchedDefault = true
		case host == "dashscope.aliyuncs.com" && strings.HasPrefix(cleanPath, "/compatible-mode/") && !isClaude:
			out.Platform = "alibaba_dashscope"
			autoBodyKey = true
			out.MatchedDefault = true
		case host == "api.deepseek.com" && !isClaude:
			out.Platform = "deepseek"
			out.MatchedDefault = true
		case host == "api.openai.com" && strings.HasPrefix(cleanPath, "/v1/") && !isClaude:
			out.Platform = "openai"
		}
	}

	switch hdrMode {
	case "custom":
		out.SessionHeaderName = customKey
	case "auto":
		out.SessionHeaderName = autoHeader
	}

	if out.SessionHeaderName != "" && recMode == "auto" && autoRecovery {
		out.Allow410001Recovery = true
	}

	if !isClaude {
		switch keyMode {
		case "session":
			out.SendPromptCacheKey = true
		case "auto":
			out.SendPromptCacheKey = autoBodyKey
		}
	}

	sess := strings.TrimSpace(logicalSessionID)
	if sess != "" {
		sum := sha256.Sum256([]byte("csai-cache:" + sess))
		digest := hex.EncodeToString(sum[:])
		if out.SendPromptCacheKey {
			out.PromptCacheKey = digest
		}
		if out.SessionHeaderName != "" {
			out.SessionHeaderValue = lookupEffectiveSessionHeaderValue(host, sess)
		}
	}
	return out
}

func lookupEffectiveSessionHeaderValue(host, logicalSessionID string) string {
	key := host + "\x00" + logicalSessionID
	now := time.Now()
	rotMu.Lock()
	defer rotMu.Unlock()
	if ent, ok := rotatedMap[key]; ok {
		if now.Sub(ent.updatedAt) < 24*time.Hour {
			return ent.rotatedSession
		}
		delete(rotatedMap, key)
	}
	sum := sha256.Sum256([]byte("csai-sess-hdr:" + logicalSessionID))
	return hex.EncodeToString(sum[:16])
}

// RotateExpiredBinding rotates only the sticky session header value on HTTP 410 + code 410001,
// preserving the logical conversation and prompt_cache_key. Bounded to 4096 active bindings.
func RotateExpiredBinding(rawBaseURL, logicalSessionID string) string {
	u, err := url.Parse(strings.TrimSpace(rawBaseURL))
	if err != nil || strings.TrimSpace(logicalSessionID) == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	key := host + "\x00" + strings.TrimSpace(logicalSessionID)
	now := time.Now()
	sum := sha256.Sum256([]byte(logicalSessionID + ":" + now.Format(time.RFC3339Nano)))
	rotated := hex.EncodeToString(sum[:16])

	rotMu.Lock()
	if len(rotatedMap) >= 4096 {
		for k, v := range rotatedMap {
			if now.Sub(v.updatedAt) > time.Hour {
				delete(rotatedMap, k)
			}
			if len(rotatedMap) < 3500 {
				break
			}
		}
	}
	rotatedMap[key] = rotatedEntry{rotatedSession: rotated, updatedAt: now}
	rotMu.Unlock()
	return rotated
}
