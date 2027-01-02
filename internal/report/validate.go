package report

import (
	"fmt"
	"regexp"
	"strings"

	"cyberstrike-ai/internal/cvss"
	"cyberstrike-ai/internal/database"
)

var externalMarkdownImgRe = regexp.MustCompile(`!\[[^\]]*\]\(\s*(https?://[^)\s]+)\s*\)`)

type ValidationIssue struct {
	VulnerabilityID string `json:"vulnerability_id"`
	Field           string `json:"field"`
	Message         string `json:"message"`
}

// SanitizeExternalMarkdownImages rewrites external Markdown image tags (![alt](https://...))
// into safe clickable links ([Image: alt](https://...)) so rendering reports never leaks
// operator IPs or triggers SSRF/tracking pixels. Same-origin /api/ and /uploads/ images stay intact.
func SanitizeExternalMarkdownImages(md string) string {
	return externalMarkdownImgRe.ReplaceAllStringFunc(md, func(match string) string {
		// Convert ![caption](https://ext/img.png) -> [External Image](https://ext/img.png)
		sub := externalMarkdownImgRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return "[External Image](" + sub[1] + ")"
	})
}

// ValidateFindingsForDelivery runs deterministic report finalization checks before export.
func ValidateFindingsForDelivery(findings []*database.Vulnerability) []ValidationIssue {
	var issues []ValidationIssue
	for _, f := range findings {
		if f == nil {
			continue
		}
		if strings.TrimSpace(f.Title) == "" {
			issues = append(issues, ValidationIssue{VulnerabilityID: f.ID, Field: "title", Message: "missing finding title"})
		}
		if strings.TrimSpace(f.Target) == "" {
			issues = append(issues, ValidationIssue{VulnerabilityID: f.ID, Field: "target", Message: "missing affected target"})
		}
		if strings.TrimSpace(f.Evidence) == "" {
			issues = append(issues, ValidationIssue{VulnerabilityID: f.ID, Field: "evidence", Message: "missing reproduction evidence"})
		}
		if strings.TrimSpace(f.Recommendation) == "" {
			issues = append(issues, ValidationIssue{VulnerabilityID: f.ID, Field: "recommendation", Message: "missing remediation guidance"})
		}
		if strings.TrimSpace(f.CVSSVector) != "" {
			if _, err := cvss.ParseAndScore(f.CVSSVector); err != nil {
				issues = append(issues, ValidationIssue{VulnerabilityID: f.ID, Field: "cvss_vector", Message: fmt.Sprintf("invalid CVSS 3.1 vector: %v", err)})
			}
		}
	}
	return issues
}
