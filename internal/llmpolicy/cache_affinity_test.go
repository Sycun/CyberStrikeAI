package llmpolicy

import (
	"testing"

	"cyberstrike-ai/internal/config"
)

func TestResolveProviderDefaultsAnd410001Rotation(t *testing.T) {
	url := "https://tokenhub.tencentmaas.com/v1"
	p1 := Resolve(url, "openai", "conv-alpha", config.CacheAffinityConfig{})
	if p1.Platform != "tencent_tokenhub" || p1.SessionHeaderName != "X-Session-ID" || !p1.SendPromptCacheKey || !p1.Allow410001Recovery {
		t.Fatalf("unexpected TokenHub policy: %+v", p1)
	}
	if p1.SessionHeaderValue == "" || p1.PromptCacheKey == "" {
		t.Fatal("expected non-empty session header digest and prompt_cache_key")
	}

	// Rotate sticky session binding after 410001 while keeping PromptCacheKey stable!
	rotated := RotateExpiredBinding(url, "conv-alpha")
	p2 := Resolve(url, "openai", "conv-alpha", config.CacheAffinityConfig{})
	if rotated == "" || p2.SessionHeaderValue == p1.SessionHeaderValue {
		t.Fatal("expected rotated X-Session-ID after RotateExpiredBinding")
	}
	if p2.PromptCacheKey != p1.PromptCacheKey {
		t.Fatal("PromptCacheKey must remain stable across sticky node rotation")
	}

	// Explicit off disables header and body key.
	offPol := Resolve("https://openrouter.ai/api/v1", "openai", "conv-beta", config.CacheAffinityConfig{
		SessionHeaderMode:  "off",
		PromptCacheKeyMode: "off",
	})
	if offPol.SessionHeaderName != "" || offPol.SendPromptCacheKey {
		t.Fatalf("expected disabled policy when modes=off, got %+v", offPol)
	}
}
