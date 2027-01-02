package handler

import (
	"net/http"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/llmpolicy"

	"github.com/gin-gonic/gin"
)

// PreviewCachePolicy resolves and previews the effective Prompt Cache Affinity policy
// (platform identification, sticky session header name, prompt_cache_key toggle, and
// 410001 recovery eligibility) without exposing any real session digest or API key.
func (h *ConfigHandler) PreviewCachePolicy(c *gin.Context) {
	var req struct {
		BaseURL       string                     `json:"base_url"`
		Provider      string                     `json:"provider"`
		CacheAffinity config.CacheAffinityConfig `json:"cache_affinity"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的预览参数: " + err.Error()})
		return
	}
	resolved := llmpolicy.Resolve(req.BaseURL, req.Provider, "preview-session", req.CacheAffinity)
	c.JSON(http.StatusOK, resolved)
}
