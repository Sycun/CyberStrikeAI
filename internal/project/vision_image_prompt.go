package project

import "strings"

// VisionImageSectionMarker is the image analysis section heading (matches the section injected by AppendVisionImageAnalysisIfReady).
const VisionImageSectionMarker = "## Image Analysis"

// VisionImageAnalysisSection is the image analysis prompt shared by single- and multi-agent modes (analyze_image; only text summaries are kept in context).
func VisionImageAnalysisSection() string {
	var b strings.Builder
	b.WriteString(VisionImageSectionMarker)
	b.WriteString("\n\n")
	b.WriteString("- When encountering image files (screenshots, CAPTCHAs, login pages, report illustrations), if the analyze_image tool exists, pass the server-side file path to analyze_image for analysis.\n")
	b.WriteString("- Do not use read_file on binary images expecting it to understand the content; a user message like \"📎 xxx.png: /path\" is the path you can pass to analyze_image.\n")
	b.WriteString("- CAPTCHAs: if already saved as a local image from a page or API (e.g. captcha.png), use analyze_image with question explicitly stating \"output only the CAPTCHA characters\"; if recognition fails, refresh the CAPTCHA, save it again, and retry; do not expect complex slider/behavioral CAPTCHAs to succeed with a single image analysis.\n")
	b.WriteString("- When delegating to a sub-agent, if the subtask involves CAPTCHA/screenshot recognition, include the image path and expected output format in the task description.\n")
	return b.String()
}

// AppendVisionImageAnalysisIfReady appends the image analysis prompt only when vision.enabled is set and a model is configured.
func AppendVisionImageAnalysisIfReady(base string, visionReady bool) string {
	if !visionReady {
		return base
	}
	return AppendSystemPromptBlock(base, VisionImageAnalysisSection())
}
