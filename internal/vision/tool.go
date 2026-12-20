package vision

import (
	"context"
	"fmt"
	"os"
	"strings"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"

	"go.uber.org/zap"
)

// RegisterAnalyzeImageTool registers the analyze_image MCP tool when vision.enabled is set and a valid vision model is configured.
func RegisterAnalyzeImageTool(mcpServer *mcp.Server, cfg *config.Config, logger *zap.Logger) {
	if mcpServer == nil || cfg == nil {
		return
	}
	baseOA, channelID, channelOK := cfg.VisionBaseOpenAI()
	if !cfg.VisionReady() {
		mcpServer.UnregisterTool(builtin.ToolAnalyzeImage)
		if cfg.Vision.Enabled && logger != nil {
			if !channelOK {
				logger.Warn("vision.channel_id refers to a model channel that does not exist; skipping analyze_image registration", zap.String("channel_id", cfg.Vision.ChannelID))
			} else {
				logger.Warn("vision.enabled is set but no valid vision model name was resolved; skipping analyze_image registration")
			}
		}
		return
	}

	cwd, err := os.Getwd()
	if err != nil {
		if logger != nil {
			logger.Warn("vision: getwd failed, skip analyze_image", zap.Error(err))
		}
		return
	}

	preOpt := PreprocessOptions{
		MaxImageBytes:            cfg.Vision.MaxImageBytesEffective(),
		MaxDimension:             cfg.Vision.MaxDimensionEffective(),
		JPEGQuality:              cfg.Vision.JPEGQualityEffective(),
		MaxPayloadBytes:          cfg.Vision.MaxPayloadBytesEffective(),
		SkipPreprocessBelowBytes: cfg.Vision.SkipPreprocessBelowBytesEffective(),
	}
	effOA := cfg.Vision.OpenAICfgEffective(baseOA)
	client := NewClient(cfg.Vision, baseOA, cfg.AgentRuntime)

	tool := mcp.Tool{
		Name: builtin.ToolAnalyzeImage,
		Description: "Analyze a local image on the server and return a text description (CAPTCHAs, UI elements, error messages, architecture diagram highlights, etc.)." +
			"Input is a file path (for example a user-uploaded chat_uploads path or a tool screenshot path)." +
			"Output is text only and contains no image data. Do not use read_file on binary images expecting to understand their content.",
		ShortDescription: "Analyze a local image and return a text description (CAPTCHA/UI/errors, etc.)",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Absolute path to a local image on the server or path relative to the process working directory; the filename must use the extension matching the actual image format, such as .png or .jpg",
				},
				"question": map[string]interface{}{
					"type":        "string",
					"description": "Optional: the question the model should focus on answering. For CAPTCHA images, suggested prompt: output only the CAPTCHA characters, with no spaces or explanation",
				},
			},
			"required": []string{"path"},
		},
	}

	handler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		path, _ := args["path"].(string)
		question, _ := args["question"].(string)

		abs, err := ResolveImagePath(path, cwd)
		if err != nil {
			return textResult(fmt.Sprintf("path validation failed: %v", err), true), nil
		}

		img, meta, err := PreprocessImageFile(abs, preOpt)
		if err != nil {
			return textResult(fmt.Sprintf("image preprocessing failed: %v", err), true), nil
		}

		summary, err := client.Analyze(ctx, img, question)
		if err != nil {
			return textResult(fmt.Sprintf("vision model call failed: %v", err), true), nil
		}

		body := formatAnalysisResult(abs, meta, summary)
		return textResult(body, false), nil
	}

	mcpServer.RegisterTool(tool, handler)
	if logger != nil {
		logger.Debug("vision: analyze_image tool registered", zap.String("model", effOA.Model), zap.String("channel_id", channelID))
	}
}

func textResult(text string, isError bool) *mcp.ToolResult {
	return &mcp.ToolResult{
		Content: []mcp.Content{{Type: "text", Text: text}},
		IsError: isError,
	}
}

func formatAnalysisResult(path string, meta PreprocessMeta, summary string) string {
	var b strings.Builder
	b.WriteString("## Image analysis\n")
	b.WriteString("- **path**: ")
	b.WriteString(path)
	b.WriteString("\n")
	switch meta.PreprocessMode {
	case "passthrough":
		b.WriteString(fmt.Sprintf("- **preprocess**: passthrough %dx%d, %s, %dKB (original %dKB)\n\n",
			meta.OutputWidth, meta.OutputHeight, meta.OutputMIMEType,
			(meta.OutputBytes+1023)/1024, (meta.OriginalBytes+1023)/1024))
	default:
		b.WriteString(fmt.Sprintf("- **preprocess**: %dx%d → %dx%d, jpeg q=%d, %dKB (original %dKB)\n\n",
			meta.OriginalWidth, meta.OriginalHeight,
			meta.OutputWidth, meta.OutputHeight,
			meta.JPEGQuality, (meta.OutputBytes+1023)/1024,
			(meta.OriginalBytes+1023)/1024))
	}
	b.WriteString("### Summary\n")
	b.WriteString(strings.TrimSpace(summary))
	b.WriteString("\n")
	return b.String()
}
