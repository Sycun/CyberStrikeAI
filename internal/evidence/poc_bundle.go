package evidence

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const PoCBundleSchemaV1 = "csai.poc_bundle.v1"

type PoCParameter struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`     // header | cookie | query | body
	Location    string `json:"location"` // header name or parameter key
	Encoding    string `json:"encoding"` // literal | url_query | json_string | form
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
}

type PoCExpected struct {
	StatusCode    int      `json:"status_code"`
	ContentType   string   `json:"content_type,omitempty"`
	LocationPref  string   `json:"location_prefix,omitempty"`
	MinBodyBytes  int      `json:"min_body_bytes,omitempty"`
	BodyContains  []string `json:"body_contains,omitempty"`
	BodyExcludes  []string `json:"body_excludes,omitempty"`
}

type PoCStep struct {
	Index         int               `json:"index"`
	EvidenceID    string            `json:"evidence_id"`
	Role          string            `json:"role"` // baseline | proof | verification | supporting
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	Body          string            `json:"body,omitempty"`
	Mutating      bool              `json:"mutating"`
	NonReplayable bool              `json:"non_replayable,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
	Expected      PoCExpected       `json:"expected"`
}

type PoCBundle struct {
	Schema          string         `json:"schema"`
	VulnerabilityID string         `json:"vulnerability_id"`
	Title           string         `json:"title"`
	VulnClass       string         `json:"vuln_class,omitempty"`
	Severity        string         `json:"severity"`
	CWEID           string         `json:"cwe_id,omitempty"`
	CVSSVector      string         `json:"cvss_vector,omitempty"`
	CVSSScore       float64        `json:"cvss_score,omitempty"`
	TargetOrigin    string         `json:"target_origin,omitempty"`
	Completeness    string         `json:"completeness"` // executable | partial | narrative_only
	GeneratedAt     string         `json:"generated_at"`
	Parameters      []PoCParameter `json:"parameters,omitempty"`
	Steps           []PoCStep      `json:"steps"`
	Warnings        []string       `json:"warnings,omitempty"`
}

type PoCBundleMeta struct {
	VulnerabilityID string
	Title           string
	VulnClass       string
	Severity        string
	CWEID           string
	CVSSVector      string
	CVSSScore       float64
}

var (
	hopByHopHeaders = map[string]bool{
		"host":              true,
		"content-length":    true,
		"transfer-encoding": true,
		"connection":        true,
		"keep-alive":        true,
		"proxy-connection":  true,
		"accept-encoding":   true,
	}
	piiDynamicNoiseRe = regexp.MustCompile(`(?i)([a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}|eyJ[a-zA-Z0-9_\-]{10,}\.[a-zA-Z0-9_\-]{10,}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}|[0-9a-f]{32,64})`)
	inlineBearerRe    = regexp.MustCompile(`(?i)\b(Bearer\s+[A-Za-z0-9._\-~+/]+=*)`)
)

func roleSortRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "baseline", "control":
		return 0
	case "proof", "linked", "":
		return 1
	case "verification":
		return 2
	default:
		return 3
	}
}

func isIdempotentMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

// CompilePoCBundle compiles bound HTTP evidence records for a vulnerability into a
// secret-parameterized, deterministic proof-carrying PoC bundle.
func (s *Store) CompilePoCBundle(ctx context.Context, meta PoCBundleMeta) (PoCBundle, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	bundle := PoCBundle{
		Schema:          PoCBundleSchemaV1,
		VulnerabilityID: meta.VulnerabilityID,
		Title:           meta.Title,
		VulnClass:       meta.VulnClass,
		Severity:        meta.Severity,
		CWEID:           meta.CWEID,
		CVSSVector:      meta.CVSSVector,
		CVSSScore:       meta.CVSSScore,
		Completeness:    "narrative_only",
		GeneratedAt:     now,
		Steps:           []PoCStep{},
	}
	if s == nil || strings.TrimSpace(meta.VulnerabilityID) == "" {
		bundle.Warnings = append(bundle.Warnings, "no_bound_traffic")
		return bundle, nil
	}
	records, err := s.ListFiltered(ctx, ListFilter{Kind: "http", VulnerabilityID: meta.VulnerabilityID}, 16, 0)
	if err != nil {
		return bundle, err
	}
	if len(records) == 0 {
		bundle.Warnings = append(bundle.Warnings, "no_bound_traffic")
		return bundle, nil
	}

	type hydrated struct {
		rec  Record
		role string
	}
	items := make([]hydrated, 0, len(records))
	for _, r := range records {
		full, gErr := s.Get(ctx, r.ID, true)
		if gErr != nil || full.Payload == nil {
			continue
		}
		role := "proof"
		if len(r.Bindings) > 0 && strings.TrimSpace(r.Bindings[0].Role) != "" {
			role = strings.ToLower(strings.TrimSpace(r.Bindings[0].Role))
		}
		items = append(items, hydrated{rec: full, role: role})
	}
	if len(items) == 0 {
		bundle.Warnings = append(bundle.Warnings, "no_bound_traffic")
		return bundle, nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := roleSortRank(items[i].role), roleSortRank(items[j].role)
		if ri != rj {
			return ri < rj
		}
		return items[i].rec.CreatedAt < items[j].rec.CreatedAt
	})
	if len(items) > 16 {
		items = items[:16]
	}

	var baselineBodies []string
	for _, it := range items {
		if it.role == "baseline" || it.role == "control" {
			baselineBodies = append(baselineBodies, string(it.rec.Payload.Response))
		}
	}

	paramIndexByKey := map[string]string{}
	paramCounts := map[string]int{}
	var params []PoCParameter
	allocPlaceholder := func(kind, location, rawVal, encoding string) string {
		dedupKey := kind + "\x00" + strings.ToLower(location) + "\x00" + rawVal
		// Distinct steps carrying [REDACTED] reuse the primary credential placeholder
		// unless explicitly differentiated by header name.
		if name, ok := paramIndexByKey[dedupKey]; ok {
			return "{{" + name + "}}"
		}
		upperKind := strings.ToUpper(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(location, "_"))
		upperKind = strings.Trim(upperKind, "_")
		if upperKind == "" {
			upperKind = strings.ToUpper(kind)
		}
		paramCounts[upperKind]++
		name := fmt.Sprintf("CSAI_POC_%s_%d", upperKind, paramCounts[upperKind])
		paramIndexByKey[dedupKey] = name
		params = append(params, PoCParameter{
			Name:        name,
			Kind:        kind,
			Location:    location,
			Encoding:    encoding,
			Required:    true,
			Description: fmt.Sprintf("Credential or session value for %s (%s)", location, kind),
		})
		return "{{" + name + "}}"
	}

	hasProof := false
	hasPartialReason := false
	for idx, it := range items {
		rec := it.rec
		if bundle.TargetOrigin == "" {
			if u, uErr := url.Parse(rec.URL); uErr == nil && u.Scheme != "" && u.Host != "" {
				bundle.TargetOrigin = u.Scheme + "://" + u.Host
			}
		}
		stepURL := rec.URL
		if u, uErr := url.Parse(rec.URL); uErr == nil {
			if u.User != nil {
				u.User = nil
				hasPartialReason = true
			}
			q := u.Query()
			qChanged := false
			for k, vals := range q {
				if secretKey(k) && len(vals) > 0 {
					q.Set(k, allocPlaceholder("query", k, vals[0], "url_query"))
					qChanged = true
					hasPartialReason = true
				}
			}
			if qChanged {
				u.RawQuery = q.Encode()
			}
			stepURL = u.String()
		}

		headers := map[string]string{}
		for k, vals := range rec.Payload.RequestHeaders {
			lk := strings.ToLower(strings.TrimSpace(k))
			if hopByHopHeaders[lk] || strings.HasPrefix(lk, "proxy-") || len(vals) == 0 {
				continue
			}
			joined := strings.Join(vals, "; ")
			if joined == "[REDACTED]" || secretKey(k) || inlineBearerRe.MatchString(joined) {
				kind := "header"
				if lk == "cookie" {
					kind = "cookie"
				}
				headers[k] = allocPlaceholder(kind, k, joined, "literal")
				hasPartialReason = true
			} else {
				headers[k] = joined
			}
		}

		var stepWarnings []string
		nonReplayable := false
		bodyStr := ""
		if len(rec.Payload.Request) > 0 {
			if !utf8.Valid(rec.Payload.Request) {
				nonReplayable = true
				hasPartialReason = true
				stepWarnings = append(stepWarnings, "binary_body_withheld")
			} else {
				bodyStr = string(rec.Payload.Request)
				if inlineBearerRe.MatchString(bodyStr) {
					ph := allocPlaceholder("body", "BEARER_TOKEN", "body_bearer", "literal")
					bodyStr = inlineBearerRe.ReplaceAllString(bodyStr, ph)
					hasPartialReason = true
				}
			}
		}
		if rec.Truncated {
			nonReplayable = true
			hasPartialReason = true
			stepWarnings = append(stepWarnings, "request_or_response_truncated")
		}

		respStr := string(rec.Payload.Response)
		ct := ""
		if rawCT := rec.Payload.ResponseHeaders.Get("Content-Type"); rawCT != "" {
			ct, _, _ = strings.Cut(rawCT, ";")
			ct = strings.TrimSpace(ct)
		}
		locPref := ""
		if rec.Status >= 300 && rec.Status < 400 {
			if loc := rec.Payload.ResponseHeaders.Get("Location"); loc != "" {
				if lu, lErr := url.Parse(loc); lErr == nil && lu.Host != "" {
					locPref = lu.Scheme + "://" + lu.Host + lu.Path
				} else if idxQ := strings.Index(loc, "?"); idxQ > 0 {
					locPref = loc[:idxQ]
				} else {
					locPref = loc
				}
			}
		}
		minBytes := 0
		if len(rec.Payload.Response) > 32 {
			minBytes = len(rec.Payload.Response) / 4
		}
		markers := extractStructuralMarkers(respStr, baselineBodies, it.role)
		if it.role == "proof" || it.role == "verification" {
			hasProof = true
			if len(markers) == 0 && locPref == "" && rec.Status == 200 {
				hasPartialReason = true
			}
		}

		method := strings.ToUpper(strings.TrimSpace(rec.Method))
		if method == "" {
			method = http.MethodGet
		}
		bundle.Steps = append(bundle.Steps, PoCStep{
			Index:         idx + 1,
			EvidenceID:    rec.ID,
			Role:          it.role,
			Method:        method,
			URL:           stepURL,
			Headers:       headers,
			Body:          bodyStr,
			Mutating:      !isIdempotentMethod(method),
			NonReplayable: nonReplayable,
			Warnings:      stepWarnings,
			Expected: PoCExpected{
				StatusCode:   rec.Status,
				ContentType:  ct,
				LocationPref: locPref,
				MinBodyBytes: minBytes,
				BodyContains: markers,
			},
		})
	}

	bundle.Parameters = params
	if !hasProof {
		bundle.Completeness = "partial"
		bundle.Warnings = append(bundle.Warnings, "baseline_only_no_proof_step")
	} else if hasPartialReason || len(params) > 0 {
		bundle.Completeness = "partial"
	} else {
		bundle.Completeness = "executable"
	}
	return bundle, nil
}

func extractStructuralMarkers(respBody string, baselines []string, role string) []string {
	if strings.TrimSpace(respBody) == "" || !utf8.ValidString(respBody) {
		return nil
	}
	// Strip PII, JWTs, UUIDs, timestamps, and long hex digests before extracting structural anchors.
	cleaned := piiDynamicNoiseRe.ReplaceAllString(respBody, " ")
	lines := strings.Split(cleaned, "\n")
	var candidates []string
	seen := map[string]bool{}
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if len(line) < 6 || len(line) > 96 {
			continue
		}
		if strings.Contains(line, "[REDACTED]") || strings.Contains(line, "Date:") || strings.Contains(line, "Set-Cookie") {
			continue
		}
		if seen[line] {
			continue
		}
		inBaseline := false
		for _, base := range baselines {
			if strings.Contains(base, line) {
				inBaseline = true
				break
			}
		}
		if (role == "proof" || role == "verification") && len(baselines) > 0 && inBaseline {
			continue
		}
		seen[line] = true
		candidates = append(candidates, line)
		if len(candidates) >= 4 {
			break
		}
	}
	return candidates
}

// RenderReproPython generates a standalone, stdlib-only Python 3 reproduction script
// with base64-embedded JSON so untrusted HTTP payloads can never inject Python code.
func RenderReproPython(bundle PoCBundle) string {
	rawJSON, _ := json.Marshal(bundle)
	b64 := base64.StdEncoding.EncodeToString(rawJSON)
	return fmt.Sprintf(`#!/usr/bin/env python3
"""CyberStrikeAI Proof-Carrying PoC Reproduction Bundle (%s)
Exit codes: 0 = reproduced, 1 = not_reproduced (fix verified), 2 = inconclusive
"""
import argparse
import base64
import json
import os
import ssl
import sys
import urllib.error
import urllib.parse
import urllib.request

BUNDLE = json.loads(base64.b64decode("%s").decode("utf-8"))


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def resolve_placeholders(text: str, params_meta: list) -> str:
    out = text
    for p in params_meta:
        name = p["name"]
        token = "{{" + name + "}}"
        if token not in out:
            continue
        val = os.environ.get(name, "")
        if not val:
            raise KeyError(f"missing required credential environment variable: {name}")
        enc = p.get("encoding", "literal")
        if enc == "url_query":
            val = urllib.parse.quote_plus(val)
        elif enc == "json_string":
            val = json.dumps(val)[1:-1]
        out = out.replace(token, val)
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=BUNDLE.get("title", "CSAI PoC Replay"))
    ap.add_argument("--base-url", default="", help="Override target origin")
    ap.add_argument("--timeout", type=float, default=15.0, help="Per-step timeout seconds")
    ap.add_argument("--insecure", action="store_true", help="Disable TLS verification")
    ap.add_argument("--allow-mutating", "--yes", action="store_true", help="Allow POST/PUT/PATCH/DELETE steps")
    ap.add_argument("--header", action="append", default=[], help="Extra Header Name:Value")
    ap.add_argument("--json", action="store_true", help="Output structured JSON verdict")
    args = ap.parse_args()

    def finish(code: int, verdict: str, reason: str, steps_out: list) -> int:
        if args.json:
            print(json.dumps({"vulnerability_id": BUNDLE.get("vulnerability_id"), "verdict": verdict, "reason": reason, "steps": steps_out}, ensure_ascii=False))
        else:
            print(f"[{verdict.upper()}] {reason}")
        return code

    steps = BUNDLE.get("steps") or []
    if BUNDLE.get("completeness") == "narrative_only" or not steps:
        return finish(2, "inconclusive", "bundle has no replayable bound HTTP traffic", [])

    for st in steps:
        if st.get("non_replayable"):
            return finish(2, "inconclusive", f"step {st['index']} is non-replayable ({','.join(st.get('warnings') or [])})", [])
        if st.get("mutating") and not args.allow_mutating:
            return finish(2, "inconclusive", "bundle contains mutating HTTP methods; pass --allow-mutating to run", [])

    extra_headers = {}
    for raw_h in args.header:
        if ":" in raw_h:
            k, v = raw_h.split(":", 1)
            extra_headers[k.strip()] = v.strip()

    ctx = ssl.create_default_context()
    if args.insecure:
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx), NoRedirect())

    params_meta = BUNDLE.get("parameters") or []
    proof_matches = 0
    proof_total = 0
    step_reports = []

    for st in steps:
        try:
            url = resolve_placeholders(st["url"], params_meta)
            if args.base_url:
                p_old = urllib.parse.urlsplit(url)
                p_new = urllib.parse.urlsplit(args.base_url)
                url = urllib.parse.urlunsplit((p_new.scheme or p_old.scheme, p_new.netloc or p_old.netloc, p_old.path, p_old.query, ""))
            hdrs = {}
            for hk, hv in (st.get("headers") or {}).items():
                hdrs[hk] = resolve_placeholders(hv, params_meta)
            hdrs.update(extra_headers)
            body_bytes = None
            if st.get("body"):
                body_bytes = resolve_placeholders(st["body"], params_meta).encode("utf-8")
        except KeyError as exc:
            return finish(2, "inconclusive", str(exc), step_reports)

        req = urllib.request.Request(url=url, data=body_bytes, headers=hdrs, method=st["method"])
        try:
            resp = opener.open(req, timeout=args.timeout)
            status = resp.getcode()
            resp_headers = dict(resp.info())
            raw_body = resp.read(262144)
        except urllib.error.HTTPError as e:
            status = e.code
            resp_headers = dict(e.headers) if e.headers else {}
            raw_body = e.read(262144) if e.fp else b""
        except Exception as exc:
            return finish(2, "inconclusive", f"transport error on step {st['index']}: {exc}", step_reports)

        if status in (429, 502, 503, 504) and st.get("expected", {}).get("status_code") != status:
            return finish(2, "inconclusive", f"transient gateway/rate-limit HTTP {status} on step {st['index']}", step_reports)

        text_body = raw_body.decode("utf-8", errors="replace")
        exp = st.get("expected") or {}
        matched = (status == exp.get("status_code"))
        if matched and exp.get("location_prefix"):
            loc = resp_headers.get("Location") or resp_headers.get("location") or ""
            matched = loc.startswith(exp["location_prefix"])
        for marker in (exp.get("body_contains") or []):
            if marker not in text_body:
                matched = False
                break

        role = st.get("role", "proof")
        step_reports.append({"index": st["index"], "role": role, "status": status, "matched": matched})
        if role in ("baseline", "control"):
            if not matched:
                return finish(2, "inconclusive", f"baseline control step {st['index']} drifted (HTTP {status})", step_reports)
        elif role in ("proof", "verification"):
            proof_total += 1
            if matched:
                proof_matches += 1

    if proof_total == 0:
        return finish(2, "inconclusive", "no proof-bearing steps in bundle", step_reports)
    if proof_matches == proof_total:
        return finish(0, "reproduced", "all baseline controls and proof assertions matched", step_reports)
    if proof_matches == 0:
        return finish(1, "not_reproduced", "baseline controls passed and proof assertions no longer reproduce", step_reports)
    return finish(2, "inconclusive", f"partial proof match ({proof_matches}/{proof_total})", step_reports)


if __name__ == "__main__":
    sys.exit(main())
`, bundle.VulnerabilityID, b64)
}

func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RenderReproShell renders a strictly POSIX-quoted curl reproduction script.
// Steps with a HEAD method carrying a request body refuse execution cleanly and point to repro.py.
func RenderReproShell(bundle PoCBundle) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\n")
	b.WriteString(fmt.Sprintf("# CyberStrikeAI PoC Shell Bundle (%s)\n", strings.ReplaceAll(bundle.VulnerabilityID, "\n", "")))
	if bundle.Completeness == "narrative_only" || len(bundle.Steps) == 0 {
		b.WriteString("echo '[INCONCLUSIVE] bundle has no replayable bound HTTP traffic' >&2\nexit 2\n")
		return b.String()
	}
	for _, st := range bundle.Steps {
		if st.Method == http.MethodHead && st.Body != "" {
			b.WriteString("echo '[INCONCLUSIVE] curl cannot replay a HEAD request with a body; run repro.py instead' >&2\nexit 2\n")
			return b.String()
		}
		if st.NonReplayable {
			b.WriteString(fmt.Sprintf("echo %s >&2\nexit 2\n", posixSingleQuote(fmt.Sprintf("[INCONCLUSIVE] step %d is non-replayable", st.Index))))
			return b.String()
		}
	}
	for _, st := range bundle.Steps {
		if st.Mutating {
			b.WriteString("if [ \"${ALLOW_MUTATING:-0}\" != \"1\" ]; then\n  echo '[INCONCLUSIVE] set ALLOW_MUTATING=1 to execute mutating HTTP steps' >&2\n  exit 2\nfi\n")
			break
		}
	}
	for _, p := range bundle.Parameters {
		if p.Required {
			b.WriteString(fmt.Sprintf(": \"${%s:?set required credential variable %s}\"\n", p.Name, p.Name))
		}
	}
	b.WriteString("BASE_URL=\"${1:-${CSAI_BASE_URL:-}}\"\nPROOF_TOTAL=0\nPROOF_MATCH=0\n\n")
	expandShellVars := func(raw string) string {
		// Split around {{CSAI_POC_*}} so static fragments stay strictly single-quoted
		// while credential variables expand safely inside double quotes.
		out := posixSingleQuote(raw)
		for _, p := range bundle.Parameters {
			ph := "{{" + p.Name + "}}"
			if strings.Contains(raw, ph) {
				out = strings.ReplaceAll(out, ph, `'"${`+p.Name+`}"'`)
			}
		}
		return out
	}

	for _, st := range bundle.Steps {
		u, err := url.Parse(st.URL)
		pathAndQuery := st.URL
		origin := ""
		if err == nil && u.Scheme != "" && u.Host != "" {
			origin = u.Scheme + "://" + u.Host
			pathAndQuery = u.RequestURI()
		}
		b.WriteString(fmt.Sprintf("STEP_ORIGIN=%s\n", posixSingleQuote(origin)))
		b.WriteString("if [ -n \"$BASE_URL\" ]; then STEP_ORIGIN=\"${BASE_URL%/}\"; fi\n")
		b.WriteString(fmt.Sprintf("STEP_URL=\"${STEP_ORIGIN}\"%s\n", expandShellVars(pathAndQuery)))
		b.WriteString("TMP_BODY=$(mktemp)\n")
		var curlCmd strings.Builder
		curlCmd.WriteString(fmt.Sprintf("STATUS=$(curl -sS --path-as-is --globoff --max-time 15 -o \"$TMP_BODY\" -w '%%{http_code}' -X %s", posixSingleQuote(st.Method)))
		keys := make([]string, 0, len(st.Headers))
		for k := range st.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			curlCmd.WriteString(" -H " + expandShellVars(k+": "+st.Headers[k]))
		}
		if st.Body != "" {
			curlCmd.WriteString(" --data-binary @-")
		}
		curlCmd.WriteString(" \"$STEP_URL\")")
		if st.Body != "" {
			b.WriteString(fmt.Sprintf("printf '%%s' %s | %s || { rm -f \"$TMP_BODY\"; exit 2; }\n", expandShellVars(st.Body), curlCmd.String()))
		} else {
			b.WriteString(curlCmd.String() + " || { rm -f \"$TMP_BODY\"; exit 2; }\n")
		}
		b.WriteString(fmt.Sprintf("MATCH=0\nif [ \"$STATUS\" = \"%d\" ]; then MATCH=1; fi\n", st.Expected.StatusCode))
		for _, m := range st.Expected.BodyContains {
			b.WriteString(fmt.Sprintf("if [ \"$MATCH\" = \"1\" ] && ! grep -Fq -- %s \"$TMP_BODY\"; then MATCH=0; fi\n", posixSingleQuote(m)))
		}
		b.WriteString("rm -f \"$TMP_BODY\"\n")
		if st.Role == "baseline" || st.Role == "control" {
			b.WriteString("if [ \"$MATCH\" != \"1\" ]; then echo '[INCONCLUSIVE] baseline drifted' >&2; exit 2; fi\n")
		} else if st.Role == "proof" || st.Role == "verification" {
			b.WriteString("PROOF_TOTAL=$((PROOF_TOTAL + 1))\nif [ \"$MATCH\" = \"1\" ]; then PROOF_MATCH=$((PROOF_MATCH + 1)); fi\n")
		}
	}
	b.WriteString("if [ \"$PROOF_TOTAL\" -eq 0 ]; then exit 2; fi\n")
	b.WriteString("if [ \"$PROOF_MATCH\" -eq \"$PROOF_TOTAL\" ]; then echo '[REPRODUCED] vulnerability still reproduces'; exit 0; fi\n")
	b.WriteString("if [ \"$PROOF_MATCH\" -eq 0 ]; then echo '[NOT_REPRODUCED] fix verified'; exit 1; fi\n")
	b.WriteString("echo '[INCONCLUSIVE] partial match' >&2; exit 2\n")
	return b.String()
}

// BuildPoCBundleZIP packages finding.md, poc.json, repro.py, and repro.sh into an in-memory ZIP archive.
func BuildPoCBundleZIP(findingMarkdown string, bundle PoCBundle) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	rawJSON, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, err
	}
	files := []struct {
		name string
		body []byte
	}{
		{"finding.md", []byte(findingMarkdown)},
		{"poc.json", rawJSON},
		{"repro.py", []byte(RenderReproPython(bundle))},
		{"repro.sh", []byte(RenderReproShell(bundle))},
	}
	for _, f := range files {
		hdr := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		hdr.Modified = time.Now().UTC()
		w, wErr := zw.CreateHeader(hdr)
		if wErr != nil {
			return nil, wErr
		}
		if _, wErr = w.Write(f.body); wErr != nil {
			return nil, wErr
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
