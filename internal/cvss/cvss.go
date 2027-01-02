// Package cvss provides deterministic CVSS v3.1 vector parsing, score calculation,
// canonical CWE normalization, and evidence-grade ranking without relying on LLM math.
package cvss

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

type Result struct {
	Vector   string  `json:"vector"`
	Score    float64 `json:"score"`
	Severity string  `json:"severity"` // none | low | medium | high | critical
}

var cweDigitsRe = regexp.MustCompile(`(?i)\bCWE-(\d{1,5})\b`)

// Roundup implements the official FIRST CVSS v3.1 roundup function (smallest 0.1 >= x),
// using integer hundred-thousandths arithmetic to avoid IEEE-754 floating-point drift.
func Roundup(val float64) float64 {
	intInput := int64(math.Round(val * 100000))
	if intInput%10000 == 0 {
		return float64(intInput) / 100000.0
	}
	return (math.Floor(float64(intInput)/10000.0) + 1.0) / 10.0
}

// ParseAndScore validates a CVSS v3.1 (or v3.0) base vector string and computes
// its deterministic base score and qualitative severity rating.
func ParseAndScore(vector string) (Result, error) {
	v := strings.TrimSpace(strings.ToUpper(vector))
	if v == "" {
		return Result{}, fmt.Errorf("empty CVSS vector")
	}
	if !strings.HasPrefix(v, "CVSS:3.1/") && !strings.HasPrefix(v, "CVSS:3.0/") {
		return Result{}, fmt.Errorf("CVSS vector must start with CVSS:3.1/ or CVSS:3.0/")
	}
	parts := strings.Split(v, "/")
	metrics := make(map[string]string, 8)
	for _, p := range parts[1:] {
		k, val, ok := strings.Cut(p, ":")
		if !ok || k == "" || val == "" {
			return Result{}, fmt.Errorf("malformed CVSS metric %q", p)
		}
		metrics[k] = val
	}
	for _, req := range []string{"AV", "AC", "PR", "UI", "S", "C", "I", "A"} {
		if metrics[req] == "" {
			return Result{}, fmt.Errorf("missing required CVSS base metric %s", req)
		}
	}

	var av, ac, pr, ui, c, iVal, a float64
	switch metrics["AV"] {
	case "N":
		av = 0.85
	case "A":
		av = 0.62
	case "L":
		av = 0.55
	case "P":
		av = 0.20
	default:
		return Result{}, fmt.Errorf("invalid AV=%s", metrics["AV"])
	}
	switch metrics["AC"] {
	case "L":
		ac = 0.77
	case "H":
		ac = 0.44
	default:
		return Result{}, fmt.Errorf("invalid AC=%s", metrics["AC"])
	}
	scopeChanged := false
	switch metrics["S"] {
	case "U":
		scopeChanged = false
	case "C":
		scopeChanged = true
	default:
		return Result{}, fmt.Errorf("invalid S=%s", metrics["S"])
	}
	switch metrics["PR"] {
	case "N":
		pr = 0.85
	case "L":
		if scopeChanged {
			pr = 0.68
		} else {
			pr = 0.62
		}
	case "H":
		if scopeChanged {
			pr = 0.50
		} else {
			pr = 0.27
		}
	default:
		return Result{}, fmt.Errorf("invalid PR=%s", metrics["PR"])
	}
	switch metrics["UI"] {
	case "N":
		ui = 0.85
	case "R":
		ui = 0.62
	default:
		return Result{}, fmt.Errorf("invalid UI=%s", metrics["UI"])
	}
	ciaWeight := func(m string) (float64, error) {
		switch m {
		case "H":
			return 0.56, nil
		case "L":
			return 0.22, nil
		case "N":
			return 0.0, nil
		default:
			return 0, fmt.Errorf("invalid CIA metric %s", m)
		}
	}
	var err error
	if c, err = ciaWeight(metrics["C"]); err != nil {
		return Result{}, err
	}
	if iVal, err = ciaWeight(metrics["I"]); err != nil {
		return Result{}, err
	}
	if a, err = ciaWeight(metrics["A"]); err != nil {
		return Result{}, err
	}

	iscBase := 1.0 - ((1.0 - c) * (1.0 - iVal) * (1.0 - a))
	var impact float64
	if !scopeChanged {
		impact = 6.42 * iscBase
	} else {
		impact = 7.52*(iscBase-0.029) - 3.25*math.Pow(iscBase-0.02, 15)
	}

	var score float64
	if impact <= 0 {
		score = 0.0
	} else {
		exploitability := 8.22 * av * ac * pr * ui
		if !scopeChanged {
			score = Roundup(math.Min(impact+exploitability, 10.0))
		} else {
			score = Roundup(math.Min(1.08*(impact+exploitability), 10.0))
		}
	}

	canonical := fmt.Sprintf("CVSS:3.1/AV:%s/AC:%s/PR:%s/UI:%s/S:%s/C:%s/I:%s/A:%s",
		metrics["AV"], metrics["AC"], metrics["PR"], metrics["UI"], metrics["S"], metrics["C"], metrics["I"], metrics["A"])
	return Result{
		Vector:   canonical,
		Score:    score,
		Severity: SeverityFromScore(score),
	}, nil
}

func SeverityFromScore(score float64) string {
	switch {
	case score <= 0:
		return "none"
	case score < 4.0:
		return "low"
	case score < 7.0:
		return "medium"
	case score < 9.0:
		return "high"
	default:
		return "critical"
	}
}

// NormalizeCWE extracts an explicit CWE-NNN identifier or deterministically maps
// common Chinese/English vulnerability classes to their canonical MITRE CWE ID.
func NormalizeCWE(vulnType, explicitCWE string) string {
	if m := cweDigitsRe.FindStringSubmatch(explicitCWE); len(m) == 2 {
		return "CWE-" + m[1]
	}
	if m := cweDigitsRe.FindStringSubmatch(vulnType); len(m) == 2 {
		return "CWE-" + m[1]
	}
	t := strings.ToLower(strings.TrimSpace(vulnType))
	switch {
	case strings.Contains(t, "sql"):
		return "CWE-89"
	case strings.Contains(t, "xss") || strings.Contains(t, "跨站脚本"):
		return "CWE-79"
	case strings.Contains(t, "ssrf") || strings.Contains(t, "服务端请求伪造"):
		return "CWE-918"
	case strings.Contains(t, "xxe") || strings.Contains(t, "外部实体"):
		return "CWE-611"
	case strings.Contains(t, "命令注入") || strings.Contains(t, "command injection") || strings.Contains(t, "rce") || strings.Contains(t, "远程代码执行"):
		return "CWE-78"
	case strings.Contains(t, "模板注入") || strings.Contains(t, "ssti"):
		return "CWE-1336"
	case strings.Contains(t, "路径遍历") || strings.Contains(t, "目录遍历") || strings.Contains(t, "任意文件读取") || strings.Contains(t, "path traversal") || strings.Contains(t, "lfi"):
		return "CWE-22"
	case strings.Contains(t, "任意文件上传") || strings.Contains(t, "文件上传") || strings.Contains(t, "file upload"):
		return "CWE-434"
	case strings.Contains(t, "反序列化") || strings.Contains(t, "deserializ"):
		return "CWE-502"
	case strings.Contains(t, "idor") || strings.Contains(t, "bola") || strings.Contains(t, "水平越权"):
		return "CWE-639"
	case strings.Contains(t, "垂直越权") || strings.Contains(t, "未授权") || strings.Contains(t, "越权") || strings.Contains(t, "broken access") || strings.Contains(t, "unauth"):
		return "CWE-862"
	case strings.Contains(t, "认证绕过") || strings.Contains(t, "auth bypass"):
		return "CWE-287"
	case strings.Contains(t, "jwt") || strings.Contains(t, "签名校验"):
		return "CWE-347"
	case strings.Contains(t, "csrf") || strings.Contains(t, "跨站请求伪造"):
		return "CWE-352"
	case strings.Contains(t, "竞态") || strings.Contains(t, "条件竞争") || strings.Contains(t, "race"):
		return "CWE-362"
	case strings.Contains(t, "走私") || strings.Contains(t, "desync") || strings.Contains(t, "smuggl"):
		return "CWE-444"
	case strings.Contains(t, "重定向") || strings.Contains(t, "open redirect"):
		return "CWE-601"
	case strings.Contains(t, "cors"):
		return "CWE-942"
	case strings.Contains(t, "信息泄露") || strings.Contains(t, "敏感信息") || strings.Contains(t, "information disclosure"):
		return "CWE-200"
	default:
		return ""
	}
}

const (
	GradeInference           = "inference"
	GradeToolStdout          = "tool_stdout"
	GradeHTTPProof           = "http_proof"
	GradeOOBOrReplayVerified = "oob_or_replay_confirmed"
)

func EvidenceGradeRank(grade string) int {
	switch strings.ToLower(strings.TrimSpace(grade)) {
	case GradeOOBOrReplayVerified:
		return 4
	case GradeHTTPProof:
		return 3
	case GradeToolStdout:
		return 2
	case GradeInference:
		return 1
	default:
		return 0
	}
}

func InferEvidenceGrade(evidenceText string, boundHTTPCount int, oobOrReplayConfirmed bool) string {
	if oobOrReplayConfirmed {
		return GradeOOBOrReplayVerified
	}
	if boundHTTPCount > 0 {
		return GradeHTTPProof
	}
	low := strings.ToLower(evidenceText)
	if strings.Contains(low, "http/1.") || strings.Contains(low, "http/2") || strings.Contains(low, "evidence_id=") {
		return GradeHTTPProof
	}
	if strings.Contains(low, "curl ") || strings.Contains(low, "status") || len(strings.TrimSpace(evidenceText)) >= 120 {
		return GradeToolStdout
	}
	return GradeInference
}
