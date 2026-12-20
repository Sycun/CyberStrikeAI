package vision

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/multiagent"
)

// Client calls the dedicated Vision ChatModel (single Generate).
type Client struct {
	cfg     config.VisionConfig
	mainOA  config.OpenAIConfig
	runtime config.AgentRuntimeConfig
}

// NewClient constructs a vision client.
func NewClient(visionCfg config.VisionConfig, mainOpenAI config.OpenAIConfig, runtime config.AgentRuntimeConfig) *Client {
	return &Client{cfg: visionCfg, mainOA: mainOpenAI, runtime: runtime}
}

// Analyze sends image bytes to the VL model and returns a text description.
func (c *Client) Analyze(ctx context.Context, img ImagePayload, question string) (string, error) {
	if len(img.Bytes) == 0 {
		return "", fmt.Errorf("empty image payload")
	}
	mime := strings.TrimSpace(img.MIMEType)
	if mime == "" {
		mime = "image/jpeg"
	}
	oa := c.cfg.OpenAICfgEffective(c.mainOA)
	if strings.TrimSpace(oa.APIKey) == "" {
		return "", fmt.Errorf("vision API key is empty (set vision.api_key or openai.api_key)")
	}
	if strings.TrimSpace(oa.Model) == "" {
		return "", fmt.Errorf("vision model is empty")
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.cfg.TimeoutSecondsEffective())*time.Second)
	defer cancel()

	return multiagent.CompleteVisionWithRuntime(ctx, c.runtime, oa, multiagent.SingleShot{
		Message: buildVisionPrompt(question),
		Images:  []agentruntime.Image{{MIMEType: mime, Data: img.Bytes}},
	})
}

func buildVisionPrompt(question string) string {
	q := strings.TrimSpace(question)
	if q == "" {
		q = "Provide a general description of the image, focusing on authorized security testing contexts (visible text, forms, buttons, CAPTCHAs, error messages, and technology stack clues)."
	}
	extra := ""
	if looksLikeCaptchaQuestion(q) {
		extra = "\nIf this is a CAPTCHA: output only the character sequence you can identify, with no spaces, punctuation, or explanation; if it is illegible, state clearly that it cannot be recognized."
	}
	return `You are an authorized security testing assistant. Answer the user's question based on the image, describing only what you can confirm from the image and never fabricating details.
User question: ` + q + extra
}

func looksLikeCaptchaQuestion(q string) bool {
	s := strings.ToLower(q)
	for _, kw := range []string{"\u9a8c\u8bc1\u7801", "captcha", "verification code", "verify code", "vcode", "\u56fe\u5f62\u7801"} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return strings.Contains(s, "\u53ea\u8f93\u51fa") && (strings.Contains(s, "\u5b57\u7b26") || strings.Contains(s, "character"))
}
