// Package wireverify provides non-destructive, deterministic HTTP QA and security
// configuration conformance verifiers shared across CyberStrikeAI entrypoints.
package wireverify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/sessionvault"
	"cyberstrike-ai/internal/trafficintel"
)

var dynamicTokenNoiseRe = regexp.MustCompile(`(?i)([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?Z?|\b\d{10,13}\b)`)

type RequestTemplate struct {
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	SessionName string            `json:"session,omitempty"`
}

type ObservedExchange struct {
	EvidenceID  string      `json:"evidence_id,omitempty"`
	Status      int         `json:"status"`
	ContentType string      `json:"content_type,omitempty"`
	Headers     http.Header `json:"-"`
	Body        string      `json:"-"`
	NormWords   map[string]bool `json:"-"`
	DurationMS  int64       `json:"duration_ms"`
}

type Engine struct {
	DB       *database.DB
	Evidence *evidence.Store
	Vault    *sessionvault.Vault
	Governor *project.NoiseGovernor
}

func NewEngine(db *database.DB, ev *evidence.Store, vault *sessionvault.Vault, gov *project.NoiseGovernor) *Engine {
	if vault == nil {
		vault = sessionvault.Default()
	}
	return &Engine{DB: db, Evidence: ev, Vault: vault, Governor: gov}
}

func (e *Engine) ResolveTemplate(ctx context.Context, args map[string]any) (RequestTemplate, error) {
	if eid, _ := args["evidence_id"].(string); strings.TrimSpace(eid) != "" {
		if e.Evidence == nil {
			return RequestTemplate{}, errors.New("evidence store unavailable")
		}
		rec, err := e.Evidence.Get(ctx, strings.TrimSpace(eid), true)
		if err != nil || rec.Kind != "http" || rec.Payload == nil {
			return RequestTemplate{}, fmt.Errorf("HTTP evidence %s not found", eid)
		}
		hdrs := map[string]string{}
		for k, vals := range rec.Payload.RequestHeaders {
			if len(vals) > 0 && vals[0] != "[REDACTED]" {
				hdrs[k] = strings.Join(vals, "; ")
			}
		}
		sess, _ := args["session"].(string)
		return RequestTemplate{
			Method:      rec.Method,
			URL:         rec.URL,
			Headers:     hdrs,
			Body:        string(rec.Payload.Request),
			SessionName: strings.TrimSpace(sess),
		}, nil
	}
	rawURL, _ := args["url"].(string)
	if reqObj, ok := args["request"].(map[string]any); ok {
		if u, _ := reqObj["url"].(string); u != "" {
			rawURL = u
		}
		method, _ := reqObj["method"].(string)
		body, _ := reqObj["body"].(string)
		sess, _ := reqObj["session"].(string)
		hdrs := map[string]string{}
		if hMap, ok := reqObj["headers"].(map[string]any); ok {
			for k, v := range hMap {
				hdrs[k] = fmt.Sprint(v)
			}
		}
		if strings.TrimSpace(rawURL) == "" {
			return RequestTemplate{}, errors.New("url or evidence_id is required")
		}
		if method == "" {
			method = http.MethodGet
		}
		return RequestTemplate{Method: strings.ToUpper(method), URL: strings.TrimSpace(rawURL), Headers: hdrs, Body: body, SessionName: sess}, nil
	}
	if strings.TrimSpace(rawURL) == "" {
		return RequestTemplate{}, errors.New("url, request, or evidence_id is required")
	}
	method, _ := args["method"].(string)
	if method == "" {
		method = http.MethodGet
	}
	body, _ := args["body"].(string)
	sess, _ := args["session"].(string)
	hdrs := map[string]string{}
	if hMap, ok := args["headers"].(map[string]any); ok {
		for k, v := range hMap {
			hdrs[k] = fmt.Sprint(v)
		}
	}
	return RequestTemplate{Method: strings.ToUpper(method), URL: strings.TrimSpace(rawURL), Headers: hdrs, Body: body, SessionName: strings.TrimSpace(sess)}, nil
}

func (e *Engine) SendOne(ctx context.Context, projID, convID string, tpl RequestTemplate, maskValue string) (ObservedExchange, error) {
	if e.DB != nil {
		if err := project.EvaluateProjectScope(e.DB, ctx, projID, convID, "http_request", map[string]any{"url": tpl.URL}); err != nil {
			return ObservedExchange{}, err
		}
	}
	var bodyReader io.Reader
	if tpl.Body != "" {
		bodyReader = strings.NewReader(tpl.Body)
	}
	method := strings.ToUpper(strings.TrimSpace(tpl.Method))
	if method == "" {
		method = http.MethodGet
	}
	if ti := trafficintel.Default(); ti != nil {
		if err := ti.CheckLoginGuard(projID, tpl.URL, method); err != nil {
			return ObservedExchange{}, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, tpl.URL, bodyReader)
	if err != nil {
		return ObservedExchange{}, err
	}
	for k, v := range tpl.Headers {
		req.Header.Set(k, v)
	}
	p, _ := authctx.PrincipalFromContext(ctx)
	if tpl.SessionName != "" && e.Vault != nil {
		if err := e.Vault.ApplyToRequest(p.UserID, projID, tpl.SessionName, req); err != nil {
			return ObservedExchange{}, err
		}
	}

	client := &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	start := time.Now()
	resp, err := client.Do(req)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return ObservedExchange{}, err
	}
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 192<<10))
	_ = resp.Body.Close()

	var evID string
	if e.Evidence != nil {
		evID, _ = e.Evidence.Save(ctx, evidence.Record{
			Identity: evidence.Identity{
				OwnerID:        p.UserID,
				ProjectID:      projID,
				ConversationID: convID,
			},
			Kind:       "http",
			Source:     "wireverify",
			Method:     method,
			URL:        tpl.URL,
			Status:     resp.StatusCode,
			DurationMS: dur,
		}, evidence.Payload{
			RequestHeaders:  req.Header.Clone(),
			Request:         []byte(tpl.Body),
			ResponseHeaders: resp.Header.Clone(),
			Response:        rawBody,
		})
	}

	ct, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	bodyStr := string(rawBody)
	return ObservedExchange{
		EvidenceID:  evID,
		Status:      resp.StatusCode,
		ContentType: strings.TrimSpace(ct),
		Headers:     resp.Header.Clone(),
		Body:        bodyStr,
		NormWords:   normalizeResponseTokens(bodyStr, maskValue),
		DurationMS:  dur,
	}, nil
}

// normalizeResponseTokens masks all reflected encodings of sentVal and dynamic timestamps/UUIDs
// so echo-only reflections read as unchanged across comparisons.
func normalizeResponseTokens(body, sentVal string) map[string]bool {
	text := body
	if sentVal != "" {
		forms := []string{
			sentVal,
			html.EscapeString(sentVal),
			url.QueryEscape(sentVal),
			strings.ReplaceAll(sentVal, `"`, `\"`),
		}
		for _, f := range forms {
			if f != "" {
				text = strings.ReplaceAll(text, f, "__PROBE_VAL__")
			}
		}
	}
	text = dynamicTokenNoiseRe.ReplaceAllString(text, "__DYN__")
	words := strings.Fields(text)
	set := make(map[string]bool, min(len(words), 512))
	for i, w := range words {
		if i >= 1024 {
			break
		}
		set[w] = true
	}
	return set
}

func mutateTemplateParam(tpl RequestTemplate, param, place, newVal string) RequestTemplate {
	cp := tpl
	cp.Headers = make(map[string]string, len(tpl.Headers))
	for k, v := range tpl.Headers {
		cp.Headers[k] = v
	}
	p := strings.ToLower(strings.TrimSpace(place))
	u, uErr := url.Parse(cp.URL)
	if p == "" {
		if uErr == nil && u.Query().Has(param) {
			p = "query"
		} else if strings.HasPrefix(strings.TrimSpace(cp.Body), "{") {
			p = "json"
		} else if cp.Body != "" {
			p = "form"
		} else {
			p = "query"
		}
	}
	switch p {
	case "header":
		cp.Headers[param] = newVal
	case "json":
		var obj map[string]any
		if json.Unmarshal([]byte(cp.Body), &obj) == nil {
			obj[param] = newVal
			if b, err := json.Marshal(obj); err == nil {
				cp.Body = string(b)
			}
		}
	case "form":
		vals, err := url.ParseQuery(cp.Body)
		if err == nil {
			vals.Set(param, newVal)
			cp.Body = vals.Encode()
		}
	default: // query
		if uErr == nil {
			q := u.Query()
			q.Set(param, newVal)
			u.RawQuery = q.Encode()
			cp.URL = u.String()
		}
	}
	return cp
}

func jaccardSimilarity(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1.0
	}
	inter := 0
	union := len(a)
	for k := range b {
		if a[k] {
			inter++
		} else {
			union++
		}
	}
	if union == 0 {
		return 1.0
	}
	return float64(inter) / float64(union)
}

// RunAuthMatrix compares endpoint responses across an owner identity and one or more
// test identities (via RAM-Only SessionVault labels or anonymous session).
func (e *Engine) RunAuthMatrix(ctx context.Context, projID, convID string, tpl RequestTemplate, ownerSession string, identities []string) (map[string]any, error) {
	if ownerSession != "" {
		tpl.SessionName = ownerSession
	}
	base1, err := e.SendOne(ctx, projID, convID, tpl, "")
	if err != nil {
		return nil, err
	}
	base2, err := e.SendOne(ctx, projID, convID, tpl, "")
	if err != nil {
		return nil, err
	}
	baseStable := base1.Status == base2.Status && jaccardSimilarity(base1.NormWords, base2.NormWords) >= 0.75

	if len(identities) == 0 {
		identities = []string{"anon"}
	}
	rows := make([]map[string]any, 0, len(identities))
	for _, idLabel := range identities {
		probeTpl := tpl
		probeTpl.SessionName = strings.TrimSpace(idLabel)
		obs, pErr := e.SendOne(ctx, projID, convID, probeTpl, "")
		if pErr != nil {
			rows = append(rows, map[string]any{"identity": idLabel, "verdict": "error", "error": pErr.Error()})
			continue
		}
		sim := jaccardSimilarity(base1.NormWords, obs.NormWords)
		verdict := "inconclusive"
		switch {
		case obs.Status == 401 || obs.Status == 403 || (obs.Status >= 300 && obs.Status < 400):
			verdict = "access_denied_properly"
		case !baseStable:
			verdict = "baseline_unstable"
		case obs.Status == base1.Status && base1.Status >= 200 && base1.Status < 300 && sim >= 0.80:
			verdict = "potential_unauthorized_parity"
		default:
			verdict = "distinct_response"
		}
		rows = append(rows, map[string]any{
			"identity":        idLabel,
			"status":          obs.Status,
			"baseline_status": base1.Status,
			"similarity":      fmt.Sprintf("%.2f", sim),
			"verdict":         verdict,
			"evidence_id":     obs.EvidenceID,
		})
	}
	return map[string]any{
		"baseline_status":      base1.Status,
		"baseline_evidence_id": base1.EvidenceID,
		"baseline_stable":      baseStable,
		"comparisons":          rows,
	}, nil
}

// DiffRecordedIdentities compares two already-recorded HTTP exchanges without re-sending traffic.
func (e *Engine) DiffRecordedIdentities(ctx context.Context, baselineID, comparisonID string) (map[string]any, error) {
	if e.Evidence == nil {
		return nil, errors.New("evidence store unavailable")
	}
	bRec, err := e.Evidence.Get(ctx, baselineID, true)
	if err != nil || bRec.Payload == nil {
		return nil, fmt.Errorf("baseline evidence %s not found", baselineID)
	}
	cRec, err := e.Evidence.Get(ctx, comparisonID, true)
	if err != nil || cRec.Payload == nil {
		return nil, fmt.Errorf("comparison evidence %s not found", comparisonID)
	}
	bWords := normalizeResponseTokens(string(bRec.Payload.Response), "")
	cWords := normalizeResponseTokens(string(cRec.Payload.Response), "")
	sim := jaccardSimilarity(bWords, cWords)
	verdict := "distinct"
	if cRec.Status == 401 || cRec.Status == 403 {
		verdict = "access_denied"
	} else if bRec.Status == cRec.Status && sim >= 0.82 {
		verdict = "matching_authorized_structure"
	}
	return map[string]any{
		"baseline_id":     baselineID,
		"comparison_id":   comparisonID,
		"baseline_status": bRec.Status,
		"compare_status":  cRec.Status,
		"similarity":      fmt.Sprintf("%.2f", sim),
		"verdict":         verdict,
	}, nil
}

// VerifyTiming measures target response latency variance against neighbor zero-delay controls.
func (e *Engine) VerifyTiming(ctx context.Context, projID, convID string, tpl RequestTemplate, param, place string, delaySec int) (map[string]any, error) {
	if delaySec <= 0 {
		delaySec = 2
	}
	if delaySec > 8 {
		delaySec = 8
	}
	// Warm-up
	_, _ = e.SendOne(ctx, projID, convID, tpl, "")

	var ctrlDurs, testDurs []int64
	for round := 0; round < 3; round++ {
		cObs, err := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, param, place, "0"), "0")
		if err != nil {
			return nil, err
		}
		ctrlDurs = append(ctrlDurs, cObs.DurationMS)
		val := fmt.Sprintf("%d", delaySec)
		tObs, err := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, param, place, val), val)
		if err != nil {
			return nil, err
		}
		testDurs = append(testDurs, tObs.DurationMS)
	}
	var maxDrift int64
	for i := 1; i < len(ctrlDurs); i++ {
		diff := ctrlDurs[i] - ctrlDurs[i-1]
		if diff < 0 {
			diff = -diff
		}
		if diff > maxDrift {
			maxDrift = diff
		}
	}
	detectableFloorMS := max(maxDrift*2, 250)
	targetDelayMS := int64(delaySec) * 1000
	verdict := "not_delayed"
	if detectableFloorMS >= targetDelayMS {
		verdict = "noisy"
	} else {
		allDelayed := true
		for i := range testDurs {
			if testDurs[i]-ctrlDurs[i] < int64(float64(targetDelayMS)*0.75) {
				allDelayed = false
				break
			}
		}
		if allDelayed {
			verdict = "delayed_consistently"
		}
	}
	return map[string]any{
		"verdict":             verdict,
		"detectable_delay_ms": detectableFloorMS,
		"control_durations":   ctrlDurs,
		"probe_durations":     testDurs,
	}, nil
}

// RunConcurrencyCheck sends barrier-synchronized requests to verify endpoint idempotency under concurrency.
func (e *Engine) RunConcurrencyCheck(ctx context.Context, projID, convID string, tpl RequestTemplate, count, rounds int) (map[string]any, error) {
	if count < 2 {
		count = 5
	}
	if count > 16 {
		count = 16
	}
	if rounds < 1 {
		rounds = 1
	}
	if rounds > 3 {
		rounds = 3
	}
	roundSummaries := make([]map[string]any, 0, rounds)
	for r := 1; r <= rounds; r++ {
		startGate := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		statusDist := map[int]int{}
		var evIDs []string
		for i := 0; i < count; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startGate
				obs, err := e.SendOne(ctx, projID, convID, tpl, "")
				if err == nil {
					mu.Lock()
					statusDist[obs.Status]++
					if obs.EvidenceID != "" && len(evIDs) < 6 {
						evIDs = append(evIDs, obs.EvidenceID)
					}
					mu.Unlock()
				}
			}()
		}
		close(startGate)
		wg.Wait()
		roundSummaries = append(roundSummaries, map[string]any{
			"round":               r,
			"concurrency":         count,
			"status_distribution": statusDist,
			"sample_evidence_ids": evIDs,
		})
	}
	return map[string]any{"rounds": roundSummaries}, nil
}

// ProbeBodyContract tests JSON schema enforcement (required fields, type validation, and unknown field recognition) using benign synthetic values.
func (e *Engine) ProbeBodyContract(ctx context.Context, projID, convID string, tpl RequestTemplate, candidates []string) (map[string]any, error) {
	if tpl.Method == http.MethodDelete {
		return nil, errors.New("DELETE endpoints are excluded from body contract checks for safety")
	}
	base1, err := e.SendOne(ctx, projID, convID, tpl, "")
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(tpl.Body), &obj); err != nil {
		obj = map[string]any{}
	}
	randField := "csai_unknown_check_f9a2"
	randTpl := mutateTemplateParam(tpl, randField, "json", "probe_val")
	randObs, err := e.SendOne(ctx, projID, convID, randTpl, "probe_val")
	if err != nil {
		return nil, err
	}

	fieldLabels := map[string]string{}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if i >= 12 {
			break
		}
		without := make(map[string]any, len(obj))
		for okKey, okVal := range obj {
			if okKey != k {
				without[okKey] = okVal
			}
		}
		b, _ := json.Marshal(without)
		cp := tpl
		cp.Body = string(b)
		obs, sErr := e.SendOne(ctx, projID, convID, cp, "")
		if sErr != nil {
			continue
		}
		if (obs.Status == 400 || obs.Status == 422) && base1.Status != obs.Status {
			fieldLabels[k] = "REQUIRED"
		} else {
			fieldLabels[k] = "NOT_REQUIRED"
		}
	}

	candidateLabels := map[string]string{}
	for i, cand := range candidates {
		if i >= 16 {
			break
		}
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		obs, sErr := e.SendOne(ctx, projID, convID, mutateTemplateParam(tpl, cand, "json", "probe_val"), "probe_val")
		if sErr != nil {
			continue
		}
		if obs.Status == 403 || obs.Status == 406 {
			candidateLabels[cand] = "FILTERED"
		} else if obs.Status != randObs.Status || jaccardSimilarity(obs.NormWords, randObs.NormWords) < 0.85 {
			candidateLabels[cand] = "RECOGNIZED"
		} else {
			candidateLabels[cand] = "IGNORED"
		}
	}
	return map[string]any{
		"baseline_status":  base1.Status,
		"existing_fields":  fieldLabels,
		"candidate_fields": candidateLabels,
	}, nil
}

// InspectJWTOIDC inspects JWT header/claims structure and checks OIDC discovery metadata posture.
func (e *Engine) InspectJWTOIDC(ctx context.Context, projID, convID string, tpl RequestTemplate, rawToken string) (map[string]any, error) {
	tok := strings.TrimSpace(rawToken)
	if tok == "" {
		for k, v := range tpl.Headers {
			if strings.EqualFold(k, "Authorization") && strings.HasPrefix(strings.ToLower(v), "bearer ") {
				tok = strings.TrimSpace(v[7:])
				break
			}
		}
	}
	jwtInfo := map[string]any{"present": false}
	if parts := strings.Split(tok, "."); len(parts) == 3 {
		var hdr, claims map[string]any
		if hb, err := base64.RawURLEncoding.DecodeString(parts[0]); err == nil {
			_ = json.Unmarshal(hb, &hdr)
		}
		if cb, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(cb, &claims)
		}
		// Omit sensitive subject/email claim values, keeping only claim keys & algorithm metadata.
		var claimKeys []string
		for k := range claims {
			claimKeys = append(claimKeys, k)
		}
		sort.Strings(claimKeys)
		jwtInfo = map[string]any{
			"present":         true,
			"alg":             hdr["alg"],
			"kid":             hdr["kid"],
			"typ":             hdr["typ"],
			"claim_keys":      claimKeys,
			"has_exp":         claims["exp"] != nil,
			"has_aud":         claims["aud"] != nil,
			"has_iss":         claims["iss"] != nil,
			"empty_signature": parts[2] == "",
		}
	}
	oidcInfo := map[string]any{"checked": false}
	if u, err := url.Parse(tpl.URL); err == nil && u.Scheme != "" && u.Host != "" {
		discTpl := RequestTemplate{
			Method: http.MethodGet,
			URL:    u.Scheme + "://" + u.Host + "/.well-known/openid-configuration",
		}
		if obs, dErr := e.SendOne(ctx, projID, convID, discTpl, ""); dErr == nil {
			var meta map[string]any
			_ = json.Unmarshal([]byte(obs.Body), &meta)
			oidcInfo = map[string]any{
				"checked":                         true,
				"status":                          obs.Status,
				"issuer":                          meta["issuer"],
				"jwks_uri":                        meta["jwks_uri"],
				"id_token_signing_alg_values":     meta["id_token_signing_alg_values_supported"],
				"evidence_id":                     obs.EvidenceID,
			}
		}
	}
	return map[string]any{"jwt_posture": jwtInfo, "oidc_discovery": oidcInfo}, nil
}

// InspectGraphQLPosture checks introspection availability and batch query handling on a GraphQL endpoint.
func (e *Engine) InspectGraphQLPosture(ctx context.Context, projID, convID string, tpl RequestTemplate) (map[string]any, error) {
	probe := tpl
	probe.Method = http.MethodPost
	if probe.Headers == nil {
		probe.Headers = map[string]string{}
	}
	probe.Headers["Content-Type"] = "application/json"
	probe.Body = `{"query":"query{__typename}"}`
	typenameObs, err := e.SendOne(ctx, projID, convID, probe, "")
	if err != nil {
		return nil, err
	}
	introProbe := probe
	introProbe.Body = `{"query":"query{__schema{queryType{name}}}"}`
	introObs, iErr := e.SendOne(ctx, projID, convID, introProbe, "")
	introEnabled := iErr == nil && introObs.Status == 200 && bytes.Contains([]byte(introObs.Body), []byte(`"__schema"`))

	batchProbe := probe
	batchProbe.Body = `[{"query":"query{__typename}"},{"query":"query{__typename}"}]`
	batchObs, bErr := e.SendOne(ctx, projID, convID, batchProbe, "")
	batchAllowed := bErr == nil && batchObs.Status == 200 && strings.HasPrefix(strings.TrimSpace(batchObs.Body), "[")

	return map[string]any{
		"reachable":             typenameObs.Status == 200,
		"baseline_status":       typenameObs.Status,
		"introspection_enabled": introEnabled,
		"array_batch_enabled":   batchAllowed,
		"evidence_id":           introObs.EvidenceID,
	}, nil
}
