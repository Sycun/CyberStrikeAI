package database

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/knowledge/taxonomy"
)

var lessonClassificationLabels = map[string]string{
	"access_control": "Access control", "broken_access_control": "Access control",
	"\u8bbf\u95ee\u63a7\u5236": "Access control", "\u8d8a\u6743": "Access control",
	"idor": "Object-level authorization", "bola": "Object-level authorization", "\u5bf9\u8c61\u7ea7\u8d8a\u6743": "Object-level authorization",
	"authentication": "Authentication", "\u8eab\u4efd\u8ba4\u8bc1": "Authentication",
	"authentication_bypass": "Authentication bypass", "\u8ba4\u8bc1\u7ed5\u8fc7": "Authentication bypass",
	"sql_injection": "SQL injection", "sqli": "SQL injection", "sql\u6ce8\u5165": "SQL injection", "sql_\u6ce8\u5165": "SQL injection",
	"cross_site_scripting": "Cross-site scripting", "xss": "Cross-site scripting",
	"cross_site_request_forgery": "Cross-site request forgery", "csrf": "Cross-site request forgery",
	"server_side_request_forgery": "Server-side request forgery", "ssrf": "Server-side request forgery",
	"path_traversal": "Path traversal", "\u8def\u5f84\u904d\u5386": "Path traversal",
	"command_injection": "Command injection", "\u547d\u4ee4\u6ce8\u5165": "Command injection",
	"remote_code_execution": "Remote code execution", "rce": "Remote code execution",
	"deserialization": "Unsafe deserialization", "\u53cd\u5e8f\u5217\u5316": "Unsafe deserialization",
	"information_disclosure": "Information disclosure", "\u4fe1\u606f\u6cc4\u9732": "Information disclosure",
	"security_misconfiguration": "Security misconfiguration", "\u5b89\u5168\u914d\u7f6e\u9519\u8bef": "Security misconfiguration",
	"weak_password": "Weak credentials", "\u5f31\u53e3\u4ee4": "Weak credentials",
}

// Only known classification and severity values contribute display text.
// The finding title, description, target and evidence fields are not used.
func projectLessonSummary(vulnerabilityType, severity, outcome string) (classification, summary string) {
	class := fingerprintClass(vulnerabilityType, "")
	classification = lessonClassificationLabels[class]
	if classification == "" {
		code := strings.ToUpper(class)
		if strings.HasPrefix(code, "CWE-") && len(code) <= len("CWE-9999") {
			if pack, err := taxonomy.Default(); err == nil {
				if entry, ok := pack.Lookup("cwe", code); ok {
					classification = entry.ID
				}
			}
		}
	}
	if classification == "" {
		return "", ""
	}
	outcomeLabel := map[string]string{
		"confirmed":      "Confirmed",
		"fixed":          "Fixed",
		"false_positive": "False positive",
		"ignored":        "Ignored",
		"inconclusive":   "Inconclusive",
	}[outcome]
	if outcomeLabel == "" {
		return "", ""
	}
	summary = outcomeLabel + " · " + classification
	switch level := strings.ToLower(strings.TrimSpace(severity)); level {
	case "critical", "high", "medium", "low":
		summary += " · " + level + " severity"
	case "info", "informational":
		summary += " · informational"
	}
	return classification, clipEvidenceText(summary, 320)
}

func projectLessonDedupeKey(projectID, kind, cue, action string) string {
	return fmt.Sprintf("v2:%x", sha256.Sum256([]byte(strings.Join([]string{projectID, kind, cue, action}, "\x00"))))
}
