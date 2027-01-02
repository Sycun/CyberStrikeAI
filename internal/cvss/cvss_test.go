package cvss

import "testing"

func TestParseAndScoreFIRSTVectors(t *testing.T) {
	cases := []struct {
		vector   string
		want     float64
		severity string
	}{
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", 9.8, "critical"},
		{"CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:C/C:H/I:L/A:N", 8.5, "high"},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N", 6.1, "medium"},
		{"CVSS:3.1/AV:N/AC:H/PR:L/UI:N/S:U/C:L/I:N/A:N", 3.1, "low"},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N", 0.0, "none"},
	}
	for _, tc := range cases {
		res, err := ParseAndScore(tc.vector)
		if err != nil {
			t.Fatalf("ParseAndScore(%q) unexpected error: %v", tc.vector, err)
		}
		if res.Score != tc.want || res.Severity != tc.severity {
			t.Fatalf("ParseAndScore(%q) = (%.1f, %s), want (%.1f, %s)", tc.vector, res.Score, res.Severity, tc.want, tc.severity)
		}
	}
	if _, err := ParseAndScore("AV:N/AC:L"); err == nil {
		t.Fatal("expected error for vector missing CVSS:3.1/ prefix")
	}
}

func TestNormalizeCWEAndEvidenceGradeRank(t *testing.T) {
	if got := NormalizeCWE("水平越权 IDOR", ""); got != "CWE-639" {
		t.Fatalf("NormalizeCWE IDOR = %q, want CWE-639", got)
	}
	if got := NormalizeCWE("custom", "cwe-918"); got != "CWE-918" {
		t.Fatalf("NormalizeCWE explicit = %q, want CWE-918", got)
	}
	if !(EvidenceGradeRank(GradeInference) < EvidenceGradeRank(GradeToolStdout) &&
		EvidenceGradeRank(GradeToolStdout) < EvidenceGradeRank(GradeHTTPProof) &&
		EvidenceGradeRank(GradeHTTPProof) < EvidenceGradeRank(GradeOOBOrReplayVerified)) {
		t.Fatal("evidence grade ranking must be strictly monotonic")
	}
}
