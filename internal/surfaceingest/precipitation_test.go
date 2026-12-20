package surfaceingest

import "testing"

func TestExtractPrecipitatedTargetsFiltersNoiseAndKeepsProjectAssets(t *testing.T) {
	// The Chinese prose fixtures intentionally exercise target extraction from non-English text; they are test data, not UI strings.
	structured := []string{
		"\u4e3b\u57df\u540d cargosmart.com\uff0c\u53d1\u73b0\u5b50\u57df portal.cargosmart.com\u3001https://api.cargosmart.com:8443/v1/auth \u548c\u540e\u53f0 203.0.113.25:8080",
		"\u811a\u672c exploit.py \u8bfb\u53d6 config.json\u3001web.xml\u3001login.jsp\u3001spac.do\uff0c\u672c\u5730 127.0.0.1:4444\uff0c\u53c2\u8003 https://github.com/projectdiscovery/httpx \u4e0e xxx.dnslog.cn",
	}
	prose := []string{
		"subfinder \u7ed3\u679c\uff1aedi.cargosmart.com\nhttps://owasp.org/www-project-top-ten/\nhttp://169.254.169.254/latest/meta-data/\nhttps://admin.hxt.com.cn/console\n\u65e0\u5173\u88f8\u8bcd other-company.org",
	}
	excluded := []ScopeSeed{{Domain: "skip.cargosmart.com"}}

	hits := ExtractPrecipitatedTargets(structured, prose, nil, excluded)
	got := map[string]bool{}
	for _, hit := range hits {
		if hit.Domain != "" {
			got[hit.Domain] = true
		}
		if hit.IP != "" {
			got[hit.IP] = true
		}
	}

	for _, want := range []string{
		"cargosmart.com",
		"portal.cargosmart.com",
		"api.cargosmart.com",
		"edi.cargosmart.com",
		"admin.hxt.com.cn",
		"203.0.113.25",
	} {
		if !got[want] {
			t.Fatalf("missing expected precipitated target %s in %+v", want, hits)
		}
	}

	for _, unwanted := range []string{
		"exploit.py",
		"config.json",
		"web.xml",
		"login.jsp",
		"spac.do",
		"127.0.0.1",
		"169.254.169.254",
		"github.com",
		"xxx.dnslog.cn",
		"owasp.org",
		"other-company.org",
	} {
		if got[unwanted] {
			t.Fatalf("noise token %s leaked into precipitated targets: %+v", unwanted, hits)
		}
	}
}

func TestExtractPrecipitatedTargetsHandlesLargeSingleLineBatchDeterministically(t *testing.T) {
	targets := make([]string, 0, 45)
	for i := 1; i <= 45; i++ {
		targets = append(targets, "https://asset-"+itoaPort(i)+".alpha.example/login")
	}
	singleLineScopeJSON := `{"targets":["` + joinStrings(targets, `","`) + `"]}`

	first := ExtractPrecipitatedTargets([]string{singleLineScopeJSON}, nil, nil, nil)
	if len(first) != 45 {
		t.Fatalf("expected all 45 targets from single-line scope_json, got %d", len(first))
	}
	for attempt := 0; attempt < 10; attempt++ {
		again := ExtractPrecipitatedTargets([]string{singleLineScopeJSON}, nil, nil, nil)
		if len(again) != len(first) {
			t.Fatalf("attempt %d length drift: got %d want %d", attempt, len(again), len(first))
		}
		for i := range first {
			if again[i].key() != first[i].key() {
				t.Fatalf("attempt %d order drift at %d: got %s want %s", attempt, i, again[i].key(), first[i].key())
			}
		}
	}
}

func joinStrings(items []string, sep string) string {
	if len(items) == 0 {
		return ""
	}
	out := items[0]
	for _, s := range items[1:] {
		out += sep + s
	}
	return out
}
