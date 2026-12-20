package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/openai"

	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

var imageProbeCode = regexp.MustCompile(`\b[2-9]{6}\b`)

const imageProbePrompt = "Read the six digits printed in the supplied image. Reply with only those digits. If there is no image, reply NO_IMAGE."

func generateProbeImagePNG() ([]byte, string, error) {
	var digits [6]byte
	_, _ = rand.Read(digits[:])
	for i := range digits {
		digits[i] = '2' + digits[i]%8
	}
	code := string(digits[:])
	small := image.NewRGBA(image.Rect(0, 0, 58, 24))
	draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	label := font.Drawer{Dst: small, Src: image.NewUniform(color.Black), Face: basicfont.Face7x13, Dot: fixed.P(8, 17)}
	label.DrawString(code)
	large := image.NewRGBA(image.Rect(0, 0, 464, 192))
	draw.NearestNeighbor.Scale(large, large.Bounds(), small, small.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, large); err != nil {
		return nil, "", err
	}
	return encoded.Bytes(), code, nil
}

func (h *ConfigHandler) testChannelImage(c *gin.Context, req TestOpenAIRequest, headers map[string]string) {
	h.mu.RLock()
	model, _, _ := h.config.ResolveAIChannel(req.ChannelID)
	runtime := h.config.AgentRuntime
	h.mu.RUnlock()
	model.Provider, model.BaseURL, model.Model = req.Provider, probeBaseURL(req.Provider, req.BaseURL), strings.TrimSpace(req.Model)
	model.APIKey, model.Headers, model.ContextProfile = req.APIKey, headers, req.ContextProfile

	pngBytes, code, err := generateProbeImagePNG()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate test image"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	started := time.Now()
	result, err := multiagent.ProbeImageInput(ctx, runtime, model, agentruntime.Image{MIMEType: "image/png", Data: pngBytes})
	response := gin.H{"success": false, "model": model.Model, "latency_ms": time.Since(started).Milliseconds()}
	switch {
	case err != nil || result == nil || result.Status != "completed":
		response["error"] = "Image request failed; verify that the current channel's model and API protocol support image input"
	case !matchesImageProbeCode(result.Response, code):
		response["error"] = "The model did not correctly read the characters in the test image"
	default:
		response["success"] = true
	}
	c.JSON(http.StatusOK, response)
}

func (h *ConfigHandler) runVisionImageProbe(c *gin.Context, runtime config.AgentRuntimeConfig, model config.OpenAIConfig, detail string) {
	pngBytes, code, err := generateProbeImagePNG()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate test image"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	started := time.Now()

	if _, workerErr := agentruntime.ResolveWorker(runtime.WorkerPath); workerErr == nil {
		result, probeErr := multiagent.ProbeImageInput(ctx, runtime, model, agentruntime.Image{MIMEType: "image/png", Data: pngBytes})
		response := gin.H{"success": false, "model": model.Model, "latency_ms": time.Since(started).Milliseconds()}
		switch {
		case probeErr != nil || result == nil || result.Status != "completed":
			msg := "Image request failed; verify that the selected model and API protocol support image input"
			if result != nil && strings.TrimSpace(result.Error) != "" {
				msg = fmt.Sprintf("%s (%s)", msg, strings.TrimSpace(result.Error))
			} else if probeErr != nil {
				msg = fmt.Sprintf("%s (%s)", msg, probeErr.Error())
			}
			response["error"] = msg
		case !matchesImageProbeCode(result.Response, code):
			response["error"] = "The model did not correctly read the characters in the test image; verify that the selected model supports image recognition (rather than being text-only)"
		default:
			response["success"] = true
		}
		c.JSON(http.StatusOK, response)
		return
	}

	baseURL := probeBaseURL(model.Provider, model.BaseURL)
	imageURL := map[string]interface{}{
		"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
	}
	if d := strings.TrimSpace(detail); d != "" {
		imageURL["detail"] = d
	}
	payload := map[string]interface{}{
		"model": model.Model,
		"messages": []map[string]interface{}{
			{
				"role": "user",
				"content": []map[string]interface{}{
					{"type": "text", "text": imageProbePrompt},
					{"type": "image_url", "image_url": imageURL},
				},
			},
		},
		model.OutputLimitField(): 64,
	}
	tmpCfg := model
	tmpCfg.BaseURL = baseURL
	tmpCfg.APIKey = strings.TrimSpace(model.APIKey)
	client := openai.NewClient(&tmpCfg, nil, h.logger)

	var chatResp struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	callErr := client.ChatCompletion(ctx, payload, &chatResp)
	latency := time.Since(started).Milliseconds()
	if callErr != nil {
		if apiErr, ok := callErr.(*openai.APIError); ok {
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"model":       model.Model,
				"latency_ms":  latency,
				"error":       fmt.Sprintf("API returned error (HTTP %d): %s", apiErr.StatusCode, apiErr.Body),
				"status_code": apiErr.StatusCode,
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success":    false,
			"model":      model.Model,
			"latency_ms": latency,
			"error":      "Image request failed: " + callErr.Error(),
		})
		return
	}
	if len(chatResp.Choices) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success":    false,
			"model":      model.Model,
			"latency_ms": latency,
			"error":      "API response is missing the choices field; check the Base URL and vision model name",
		})
		return
	}
	replyModel := strings.TrimSpace(chatResp.Model)
	if replyModel == "" {
		replyModel = model.Model
	}
	if !matchesImageProbeCode(chatResp.Choices[0].Message.Content, code) {
		c.JSON(http.StatusOK, gin.H{
			"success":    false,
			"model":      replyModel,
			"latency_ms": latency,
			"error":      "The model did not correctly read the characters in the test image; verify that the selected model supports image recognition (rather than being text-only)",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"model":      replyModel,
		"latency_ms": latency,
	})
}

func matchesImageProbeCode(response, expected string) bool {
	codes := imageProbeCode.FindAllString(response, 2)
	return len(codes) == 1 && codes[0] == expected
}
