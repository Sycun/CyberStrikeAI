package deepassessment

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	CapabilityPolicyShadow = "shadow"
	CapabilityPolicyStrict = "strict"

	// MinDiscoveryWordlistEntries enforces a real wordlist sweep before route space
	// may be declared exhausted.
	MinDiscoveryWordlistEntries = 50
)

type Hypothesis struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	Hypothesis   string    `json:"hypothesis"`
	Direction    string    `json:"direction,omitempty"`
	Status       string    `json:"status"` // open | closed
	CloseReason  string    `json:"close_reason,omitempty"`
	NewEvidence  string    `json:"new_evidence,omitempty"`
	ReopenReason string    `json:"reopen_reason,omitempty"`
	UpdatedRound int       `json:"updated_round"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type HypothesisInput struct {
	ID           string `json:"id"`
	Hypothesis   string `json:"hypothesis"`
	Direction    string `json:"direction"`
	Status       string `json:"status"`
	CloseReason  string `json:"close_reason"`
	NewEvidence  string `json:"new_evidence"`
	ReopenReason string `json:"reopen_reason"`
}

type Capability struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	StepID       string    `json:"step_id,omitempty"`
	Status       string    `json:"status"` // held | required | closed
	Holder       string    `json:"holder"`
	Verb         string    `json:"verb"`
	Object       string    `json:"object"`
	Precondition string    `json:"precondition,omitempty"`
	EvidenceNote string    `json:"evidence_note"`
	Confidence   string    `json:"confidence"` // observed | inferred
	Verified     bool      `json:"verified"`
	ProvingIDs   []string  `json:"proving_ids,omitempty"`
	AssetIDs     []string  `json:"asset_ids,omitempty"`
	CloseReason  string    `json:"close_reason,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type CapabilityInput struct {
	ID           string   `json:"id"`
	Status       string   `json:"status"`
	Holder       string   `json:"holder"`
	Verb         string   `json:"verb"`
	Object       string   `json:"object"`
	Precondition string   `json:"precondition"`
	EvidenceNote string   `json:"evidence_note"`
	Confidence   string   `json:"confidence"`
	ProvingIDs   []string `json:"proving_ids"`
	AssetIDs     []string `json:"asset_ids"`
	CloseReason  string   `json:"close_reason"`
}

type DiscoveryArtifact struct {
	TaskID            string    `json:"task_id"`
	Surface           string    `json:"surface"`
	Host              string    `json:"host,omitempty"`
	Wordlist          string    `json:"wordlist"`
	EntriesTested     int       `json:"entries_tested"`
	NestedPaths       []string  `json:"nested_paths"`
	ParametersTested  []string  `json:"parameters_tested"`
	MethodMatrix      []string  `json:"method_matrix"`
	StaticDocsJS      []string  `json:"static_docs_js"`
	EvidenceReceiptID string    `json:"evidence_receipt_id"`
	StepID            string    `json:"step_id,omitempty"`
	Complete          bool      `json:"complete"`
	MissingChecks     []string  `json:"missing_checks,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func (a DiscoveryArtifact) Missing() []string {
	var missing []string
	if strings.TrimSpace(a.Wordlist) == "" || a.EntriesTested < MinDiscoveryWordlistEntries || strings.TrimSpace(a.EvidenceReceiptID) == "" {
		missing = append(missing, fmt.Sprintf("(a) 真实字典枚举（wordlist 非空、entries_tested >= %d，且绑定本测评成功原始回执 evidence_receipt_id）", MinDiscoveryWordlistEntries))
	}
	if len(cleanNonEmptyList(a.NestedPaths)) == 0 {
		missing = append(missing, "(b) 已发现路径下的二级/嵌套路径枚举（nested_paths）")
	}
	if len(cleanNonEmptyList(a.ParametersTested)) == 0 {
		missing = append(missing, "(c) 参数名发现与探测（parameters_tested）")
	}
	methods := uniqueUpperMethods(a.MethodMatrix)
	if len(methods) < 2 {
		missing = append(missing, "(d) HTTP 方法矩阵探测（method_matrix 至少覆盖 2 种以上方法，如 GET/POST/PUT/DELETE/OPTIONS）")
	}
	if len(cleanNonEmptyList(a.StaticDocsJS)) == 0 {
		missing = append(missing, "(e) 前端静态资源/JS bundle/接口文档审查记录（static_docs_js）")
	}
	return missing
}

var (
	routeExhaustionClaimRe = regexp.MustCompile(`(?i)(\broute(?:\s+space)?\s+exhaust(?:ed|ion)?\b|\bexhaust(?:ed|ion)\s+(?:all\s+)?routes\b|\bno\s+(?:more\s+)?(?:api\s+)?routes\b|\bendpoint(?:\s+space)?\s+exhaust(?:ed|ion)?\b|\bwordlist\s+exhaust(?:ed|ion)?\b|\bsurface\s+exhaust(?:ed|ion)?\b|路由(?:空间)?已?穷尽|接口(?:空间)?已?穷尽|目录已?穷尽|所有(?:路由|接口|端点)均已(?:枚举|穷尽|探测完毕)|无更多(?:路由|接口|端点))`)
	claimURLRe             = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>\])]+`)
	claimHostTokenRe       = regexp.MustCompile(`(?i)\b([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+|localhost)(?::\d+)?\b`)
	directionTokenRe       = regexp.MustCompile(`(?i)[a-z0-9_./:-]{3,}|[\p{Han}]{2,}`)
)

func IsRouteExhaustionClaim(text string) bool {
	return routeExhaustionClaimRe.MatchString(text)
}

func IsRouteDiscoveryRiskArea(riskArea string) bool {
	r := strings.ToLower(strings.TrimSpace(riskArea))
	switch r {
	case "route_discovery", "api_routes", "routes", "endpoints", "surface_discovery", "route_enumeration", "endpoint_enumeration", "endpoint_discovery":
		return true
	default:
		return strings.Contains(r, "route_discovery") || strings.Contains(r, "endpoint_discovery") || strings.Contains(r, "surface_discovery")
	}
}

func cleanNonEmptyList(items []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range items {
		t := strings.Join(strings.Fields(raw), " ")
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, Clip(t, 300))
		if len(out) >= 64 {
			break
		}
	}
	return out
}

func uniqueUpperMethods(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range items {
		for _, tok := range strings.FieldsFunc(strings.ToUpper(raw), func(r rune) bool {
			return r == ',' || r == ';' || r == '/' || r == ' ' || r == '\t'
		}) {
			if tok == "" || seen[tok] {
				continue
			}
			seen[tok] = true
			out = append(out, tok)
		}
	}
	sort.Strings(out)
	return out
}

func normalizeDiscoveryHost(surface string) string {
	s := strings.TrimSpace(strings.ToLower(surface))
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		}
	}
	if strings.Contains(s, " ") {
		return ""
	}
	if idx := strings.IndexAny(s, "/?#"); idx >= 0 {
		s = s[:idx]
	}
	if host, _, ok := strings.Cut(s, ":"); ok && !strings.Contains(host, "]") {
		s = host
	}
	s = strings.TrimSuffix(s, ".")
	if s != "localhost" && !strings.Contains(s, ".") && !strings.Contains(s, ":") {
		return ""
	}
	return s
}

func extractClaimHosts(text string) []string {
	seen := map[string]bool{}
	var hosts []string
	add := func(h string) {
		h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
		if h == "" || seen[h] {
			return
		}
		for _, ext := range []string{".txt", ".js", ".mjs", ".ts", ".json", ".yaml", ".yml", ".xml", ".html", ".css", ".png", ".jpg", ".svg", ".go", ".py", ".sh", ".md", ".pdf"} {
			if strings.HasSuffix(h, ext) {
				return
			}
		}
		seen[h] = true
		hosts = append(hosts, h)
	}
	for _, raw := range claimURLRe.FindAllString(text, 16) {
		if u, err := url.Parse(strings.TrimRight(raw, `.,;:'")`)); err == nil && u.Hostname() != "" {
			add(u.Hostname())
		}
	}
	for _, m := range claimHostTokenRe.FindAllStringSubmatch(text, 16) {
		if len(m) >= 2 {
			add(m[1])
		}
	}
	return hosts
}

func normalizeDirectionKey(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	matches := directionTokenRe.FindAllString(text, 24)
	stop := map[string]bool{
		"http": true, "https": true, "test": true, "check": true, "verify": true, "probe": true, "try": true,
		"attempt": true, "endpoint": true, "route": true, "target": true, "测试": true, "验证": true, "尝试": true,
		"检查": true, "探测": true, "继续": true, "针对": true, "接口": true, "是否存在": true,
	}
	var kept []string
	seen := map[string]bool{}
	for _, tok := range matches {
		tok = strings.Trim(tok, ".:/-_")
		if len([]rune(tok)) < 2 || stop[tok] || seen[tok] {
			continue
		}
		seen[tok] = true
		kept = append(kept, tok)
	}
	sort.Strings(kept)
	return strings.Join(kept, "|")
}

func directionsMatch(hypDir, candidate string) bool {
	a := normalizeDirectionKey(hypDir)
	b := normalizeDirectionKey(candidate)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	aParts := strings.Split(a, "|")
	if len(aParts) < 2 {
		return false
	}
	bSet := map[string]bool{}
	for _, part := range strings.Split(b, "|") {
		bSet[part] = true
	}
	hits := 0
	for _, part := range aParts {
		if bSet[part] {
			hits++
		}
	}
	// If every key token of the normalized closed hypothesis direction appears in
	// the new step, treat it as a variant of that closed hypothesis.
	return hits == len(aParts)
}

func (s *Store) SaveDiscoveryArtifact(taskID, stepID string, in DiscoveryArtifact) (*DiscoveryArtifact, error) {
	in.Surface = strings.Join(strings.Fields(in.Surface), " ")
	in.Wordlist = strings.Join(strings.Fields(in.Wordlist), " ")
	in.EvidenceReceiptID = strings.TrimSpace(in.EvidenceReceiptID)
	if in.Surface == "" || utf8.RuneCountInString(in.Surface) > 240 {
		return nil, fmt.Errorf("surface 必填且不超过 240 字符")
	}
	if in.EntriesTested < 0 {
		return nil, fmt.Errorf("entries_tested 不能为负数")
	}
	in.Host = normalizeDiscoveryHost(in.Surface)
	in.NestedPaths = cleanNonEmptyList(in.NestedPaths)
	in.ParametersTested = cleanNonEmptyList(in.ParametersTested)
	in.MethodMatrix = uniqueUpperMethods(in.MethodMatrix)
	in.StaticDocsJS = cleanNonEmptyList(in.StaticDocsJS)
	in.TaskID = taskID
	in.StepID = stepID
	in.UpdatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if in.EvidenceReceiptID != "" {
		var resolvedID string
		err = tx.QueryRow(`SELECT id FROM deep_assessment_calls WHERE task_id=? AND (id=? OR execution_id=?) AND status='completed' AND `+originalEvidenceTool+` LIMIT 1`,
			taskID, in.EvidenceReceiptID, in.EvidenceReceiptID).Scan(&resolvedID)
		if err != nil {
			return nil, fmt.Errorf("evidence_receipt_id %q 不是本测评已完成的真实工具回执", in.EvidenceReceiptID)
		}
		in.EvidenceReceiptID = resolvedID
	}

	nestedRaw, _ := json.Marshal(in.NestedPaths)
	paramsRaw, _ := json.Marshal(in.ParametersTested)
	methodsRaw, _ := json.Marshal(in.MethodMatrix)
	docsRaw, _ := json.Marshal(in.StaticDocsJS)
	if _, err = tx.Exec(`INSERT INTO deep_assessment_discovery_artifacts(
		task_id,surface,host,wordlist,entries_tested,nested_paths_json,parameters_tested_json,method_matrix_json,static_docs_js_json,evidence_receipt_id,step_id,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(task_id,surface) DO UPDATE SET
		host=excluded.host,wordlist=excluded.wordlist,entries_tested=excluded.entries_tested,
		nested_paths_json=excluded.nested_paths_json,parameters_tested_json=excluded.parameters_tested_json,
		method_matrix_json=excluded.method_matrix_json,static_docs_js_json=excluded.static_docs_js_json,
		evidence_receipt_id=excluded.evidence_receipt_id,step_id=excluded.step_id,updated_at=excluded.updated_at`,
		taskID, in.Surface, in.Host, in.Wordlist, in.EntriesTested,
		string(nestedRaw), string(paramsRaw), string(methodsRaw), string(docsRaw),
		in.EvidenceReceiptID, stepID, in.UpdatedAt); err != nil {
		return nil, err
	}
	if err = Signal(tx, taskID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	in.MissingChecks = in.Missing()
	in.Complete = len(in.MissingChecks) == 0
	return &in, nil
}

func (s *Store) ListDiscoveryArtifacts(taskID string) ([]DiscoveryArtifact, error) {
	return listDiscoveryArtifactsQuerier(s.DB, taskID)
}

func listDiscoveryArtifactsQuerier(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, taskID string) ([]DiscoveryArtifact, error) {
	rows, err := q.Query(`SELECT surface,host,wordlist,entries_tested,nested_paths_json,parameters_tested_json,method_matrix_json,static_docs_js_json,evidence_receipt_id,step_id,updated_at
		FROM deep_assessment_discovery_artifacts WHERE task_id=? ORDER BY updated_at DESC,surface`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DiscoveryArtifact{}
	for rows.Next() {
		var item DiscoveryArtifact
		var nestedRaw, paramsRaw, methodsRaw, docsRaw string
		if err = rows.Scan(&item.Surface, &item.Host, &item.Wordlist, &item.EntriesTested,
			&nestedRaw, &paramsRaw, &methodsRaw, &docsRaw, &item.EvidenceReceiptID, &item.StepID, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.TaskID = taskID
		_ = json.Unmarshal([]byte(nestedRaw), &item.NestedPaths)
		_ = json.Unmarshal([]byte(paramsRaw), &item.ParametersTested)
		_ = json.Unmarshal([]byte(methodsRaw), &item.MethodMatrix)
		_ = json.Unmarshal([]byte(docsRaw), &item.StaticDocsJS)
		item.MissingChecks = item.Missing()
		item.Complete = len(item.MissingChecks) == 0
		out = append(out, item)
	}
	return out, rows.Err()
}

func validateDiscoveryGate(items []DiscoveryArtifact, claimOrSurface string) error {
	targetHosts := extractClaimHosts(claimOrSurface)
	normSurface := strings.ToLower(strings.TrimSpace(claimOrSurface))
	normHost := normalizeDiscoveryHost(claimOrSurface)
	if normHost != "" {
		found := false
		for _, h := range targetHosts {
			if h == normHost {
				found = true
				break
			}
		}
		if !found {
			targetHosts = append(targetHosts, normHost)
		}
	}
	if len(items) == 0 {
		return fmt.Errorf("Discovery Gate 拦截：宣称路由/接口空间穷尽前必须先调用 assessment_record_discovery 完成五项发现质量核验（真实字典枚举>=%d条、嵌套路径、参数发现、HTTP方法矩阵、静态JS/文档审查）", MinDiscoveryWordlistEntries)
	}
	if len(targetHosts) > 0 {
		for _, host := range targetHosts {
			matchedComplete := false
			var bestMissing []string
			for _, art := range items {
				if art.Host == host || strings.Contains(strings.ToLower(art.Surface), host) {
					if art.Complete {
						matchedComplete = true
						break
					}
					if len(bestMissing) == 0 || len(art.MissingChecks) < len(bestMissing) {
						bestMissing = art.MissingChecks
					}
				}
			}
			if !matchedComplete {
				if len(bestMissing) > 0 {
					return fmt.Errorf("Discovery Gate 拦截：目标 %s 尚未完成路由穷尽五维核验，缺少：%s", host, strings.Join(bestMissing, "；"))
				}
				return fmt.Errorf("Discovery Gate 拦截：目标 %s 尚无 assessment_record_discovery 五维发现工件，不能宣称路由穷尽", host)
			}
		}
		return nil
	}
	for _, art := range items {
		if (normSurface == "" || strings.EqualFold(art.Surface, normSurface)) && art.Complete {
			return nil
		}
	}
	return fmt.Errorf("Discovery Gate 拦截：当前尚无满足全部五项准则的发现工件（缺项示例：%s）", strings.Join(items[0].MissingChecks, "；"))
}

func (s *Store) ValidateDiscoveryGateForSurface(taskID, surface string) error {
	items, err := s.ListDiscoveryArtifacts(taskID)
	if err != nil {
		return err
	}
	return validateDiscoveryGate(items, surface)
}

func (s *Store) UpsertHypothesis(taskID string, in HypothesisInput) (*Hypothesis, error) {
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "closed" {
		return nil, fmt.Errorf("status 必须是 open 或 closed")
	}
	in.Hypothesis = strings.TrimSpace(in.Hypothesis)
	in.Direction = strings.TrimSpace(in.Direction)
	in.CloseReason = strings.TrimSpace(in.CloseReason)
	in.NewEvidence = strings.TrimSpace(in.NewEvidence)
	in.ReopenReason = strings.TrimSpace(in.ReopenReason)
	if utf8.RuneCountInString(in.Hypothesis) > 1000 || utf8.RuneCountInString(in.Direction) > 500 ||
		utf8.RuneCountInString(in.CloseReason) > 1000 || utf8.RuneCountInString(in.NewEvidence) > 1000 || utf8.RuneCountInString(in.ReopenReason) > 1000 {
		return nil, fmt.Errorf("假设字段超出长度上限")
	}
	if status == "closed" && in.CloseReason == "" {
		return nil, fmt.Errorf("关闭假设必须填写 close_reason")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var rawTask string
	if err = tx.QueryRow(`SELECT payload FROM deep_assessments WHERE id=?`, taskID).Scan(&rawTask); err != nil {
		return nil, err
	}
	var t Task
	if err = json.Unmarshal([]byte(rawTask), &t); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var h Hypothesis
	id := strings.TrimSpace(in.ID)
	if id != "" {
		err = tx.QueryRow(`SELECT id,task_id,hypothesis,direction,status,close_reason,new_evidence,reopen_reason,updated_round,updated_at
			FROM deep_assessment_hypotheses WHERE task_id=? AND id=?`, taskID, id).
			Scan(&h.ID, &h.TaskID, &h.Hypothesis, &h.Direction, &h.Status, &h.CloseReason, &h.NewEvidence, &h.ReopenReason, &h.UpdatedRound, &h.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("假设 %s 不存在", id)
		}
		claimCtx := in.CloseReason + " " + in.Hypothesis + " " + in.Direction + " " + h.Hypothesis + " " + h.Direction
		if status == "closed" && IsRouteExhaustionClaim(claimCtx) {
			arts, artErr := listDiscoveryArtifactsQuerier(tx, taskID)
			if artErr != nil {
				return nil, artErr
			}
			if gerr := validateDiscoveryGate(arts, claimCtx); gerr != nil {
				return nil, gerr
			}
		}
		if h.Status == "closed" && status == "open" {
			if in.NewEvidence == "" || in.ReopenReason == "" {
				return nil, fmt.Errorf("重新打开已关闭假设必须同时提供 new_evidence 与 reopen_reason")
			}
			h.NewEvidence = in.NewEvidence
			h.ReopenReason = in.ReopenReason
		}
		if in.Hypothesis != "" {
			h.Hypothesis = in.Hypothesis
		}
		if in.Direction != "" {
			h.Direction = in.Direction
		}
		if status == "closed" {
			h.CloseReason = in.CloseReason
		}
		h.Status = status
		h.UpdatedRound = t.Rounds
		h.UpdatedAt = now
		if _, err = tx.Exec(`UPDATE deep_assessment_hypotheses SET hypothesis=?,direction=?,status=?,close_reason=?,new_evidence=?,reopen_reason=?,updated_round=?,updated_at=?
			WHERE task_id=? AND id=?`,
			h.Hypothesis, h.Direction, h.Status, h.CloseReason, h.NewEvidence, h.ReopenReason, h.UpdatedRound, h.UpdatedAt, taskID, h.ID); err != nil {
			return nil, err
		}
	} else {
		if in.Hypothesis == "" {
			return nil, fmt.Errorf("新建假设必须提供 hypothesis")
		}
		claimCtx := in.CloseReason + " " + in.Hypothesis + " " + in.Direction
		if status == "closed" && IsRouteExhaustionClaim(claimCtx) {
			arts, artErr := listDiscoveryArtifactsQuerier(tx, taskID)
			if artErr != nil {
				return nil, artErr
			}
			if gerr := validateDiscoveryGate(arts, claimCtx); gerr != nil {
				return nil, gerr
			}
		}
		h = Hypothesis{
			ID:           "hyp:" + uuid.NewString()[:8],
			TaskID:       taskID,
			Hypothesis:   in.Hypothesis,
			Direction:    in.Direction,
			Status:       status,
			CloseReason:  in.CloseReason,
			NewEvidence:  in.NewEvidence,
			ReopenReason: in.ReopenReason,
			UpdatedRound: t.Rounds,
			UpdatedAt:    now,
		}
		if _, err = tx.Exec(`INSERT INTO deep_assessment_hypotheses(id,task_id,hypothesis,direction,status,close_reason,new_evidence,reopen_reason,updated_round,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`,
			h.ID, h.TaskID, h.Hypothesis, h.Direction, h.Status, h.CloseReason, h.NewEvidence, h.ReopenReason, h.UpdatedRound, h.UpdatedAt); err != nil {
			return nil, err
		}
	}

	src, _ := json.Marshal(map[string]any{"direction": h.Direction, "close_reason": h.CloseReason, "new_evidence": h.NewEvidence, "reopen_reason": h.ReopenReason})
	labels := graphLabelsFor(t.Language)
	body := h.Hypothesis
	if h.Direction != "" {
		body += "\n" + labels.hypothesisDirection + h.Direction
	}
	if h.CloseReason != "" {
		body += "\n" + labels.hypothesisCloseReason + h.CloseReason
	}
	if h.ReopenReason != "" {
		body += "\n" + labels.hypothesisReopen + h.ReopenReason + " (" + h.NewEvidence + ")"
	}
	if err = graphNode(tx, taskID, Node{ID: h.ID, Kind: "hypothesis", State: h.Status, Title: Clip(h.Hypothesis, 120), Body: body, Source: src, Round: t.Rounds}); err != nil {
		return nil, err
	}
	if err = graphEdge(tx, taskID, "goal", h.ID, "hypothesizes"); err != nil {
		return nil, err
	}
	if err = Signal(tx, taskID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &h, nil
}

func (s *Store) ListHypotheses(taskID, status string, offset, limit int) ([]Hypothesis, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset = max(0, offset)
	rows, err := s.DB.Query(`SELECT id,task_id,hypothesis,direction,status,close_reason,new_evidence,reopen_reason,updated_round,updated_at
		FROM deep_assessment_hypotheses WHERE task_id=? AND (?='' OR status=?) ORDER BY updated_at DESC,id LIMIT ? OFFSET ?`,
		taskID, status, status, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hypothesis{}
	for rows.Next() {
		var h Hypothesis
		if err = rows.Scan(&h.ID, &h.TaskID, &h.Hypothesis, &h.Direction, &h.Status, &h.CloseReason, &h.NewEvidence, &h.ReopenReason, &h.UpdatedRound, &h.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// CheckProposalHypotheses rejects steps that repeat a closed hypothesis without
// explicit new_evidence + reopen_reason. When both are supplied, the closed
// hypothesis is reopened atomically.
func (s *Store) CheckProposalHypotheses(taskID string, steps []Step) error {
	if len(steps) == 0 {
		return nil
	}
	closedList, err := s.ListHypotheses(taskID, "closed", 0, 200)
	if err != nil || len(closedList) == 0 {
		return err
	}
	for _, st := range steps {
		var matched *Hypothesis
		for i := range closedList {
			h := &closedList[i]
			if strings.TrimSpace(st.HypothesisID) != "" && st.HypothesisID == h.ID {
				matched = h
				break
			}
			refDir := h.Direction
			if strings.TrimSpace(refDir) == "" {
				refDir = h.Hypothesis
			}
			if directionsMatch(refDir, st.Title+" "+st.Instruction) {
				matched = h
				break
			}
		}
		if matched == nil {
			continue
		}
		if strings.TrimSpace(st.NewEvidence) == "" || strings.TrimSpace(st.ReopenReason) == "" {
			return fmt.Errorf("假设 %s 已关闭（原因：%s）：同方向变体步骤 %q 被拦截；若确有新突破，请在步骤中同时填写 new_evidence 与 reopen_reason，否则请换其他方向",
				matched.ID, matched.CloseReason, st.ID)
		}
		if _, reopenErr := s.UpsertHypothesis(taskID, HypothesisInput{
			ID:           matched.ID,
			Status:       "open",
			NewEvidence:  st.NewEvidence,
			ReopenReason: st.ReopenReason,
		}); reopenErr != nil {
			return reopenErr
		}
	}
	return nil
}

func (s *Store) RecordCapability(taskID, stepID string, in CapabilityInput) (*Capability, error) {
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "held"
	}
	if status != "held" && status != "required" && status != "closed" {
		return nil, fmt.Errorf("status 必须是 held、required 或 closed")
	}
	confidence := strings.ToLower(strings.TrimSpace(in.Confidence))
	if confidence != "observed" && confidence != "inferred" {
		return nil, fmt.Errorf("confidence 必须是 observed 或 inferred")
	}
	in.Holder = strings.TrimSpace(in.Holder)
	in.Verb = strings.TrimSpace(in.Verb)
	in.Object = strings.TrimSpace(in.Object)
	in.Precondition = strings.TrimSpace(in.Precondition)
	in.EvidenceNote = strings.TrimSpace(in.EvidenceNote)
	in.CloseReason = strings.TrimSpace(in.CloseReason)
	if in.Holder == "" || in.Verb == "" || in.Object == "" || in.EvidenceNote == "" {
		return nil, fmt.Errorf("holder、verb、object、evidence_note 均为必填")
	}
	if utf8.RuneCountInString(in.Holder) > 200 || utf8.RuneCountInString(in.Verb) > 200 ||
		utf8.RuneCountInString(in.Object) > 400 || utf8.RuneCountInString(in.EvidenceNote) > 2000 ||
		utf8.RuneCountInString(in.Precondition) > 500 || utf8.RuneCountInString(in.CloseReason) > 1000 {
		return nil, fmt.Errorf("能力账本字段超出长度上限")
	}
	if status == "closed" && in.CloseReason == "" {
		return nil, fmt.Errorf("status=closed 时必须填写 close_reason")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var rawTask string
	if err = tx.QueryRow(`SELECT payload FROM deep_assessments WHERE id=?`, taskID).Scan(&rawTask); err != nil {
		return nil, err
	}
	var t Task
	if err = json.Unmarshal([]byte(rawTask), &t); err != nil {
		return nil, err
	}

	validProving := []string{}
	seenProving := map[string]bool{}
	for _, rawRef := range in.ProvingIDs {
		ref := strings.TrimSpace(rawRef)
		if ref == "" || seenProving[ref] {
			continue
		}
		seenProving[ref] = true
		var callID string
		if tx.QueryRow(`SELECT id FROM deep_assessment_calls WHERE task_id=? AND (id=? OR execution_id=?) AND status='completed' AND `+originalEvidenceTool+` LIMIT 1`,
			taskID, ref, ref).Scan(&callID) == nil && callID != "" {
			validProving = append(validProving, "receipt:"+callID)
			continue
		}
		var factID string
		if tx.QueryRow(`SELECT f.id FROM deep_assessment_facts f WHERE f.task_id=? AND f.id=? AND `+trustedObservation, taskID, ref).Scan(&factID) == nil && factID != "" {
			validProving = append(validProving, factID)
			continue
		}
		findingNode := ref
		if !strings.HasPrefix(findingNode, "finding:") {
			findingNode = "finding:" + findingNode
		}
		var nodeID string
		if tx.QueryRow(`SELECT id FROM deep_assessment_nodes WHERE task_id=? AND id=? AND kind='finding'`, taskID, findingNode).Scan(&nodeID) == nil && nodeID != "" {
			validProving = append(validProving, nodeID)
			continue
		}
		return nil, fmt.Errorf("proving_id %q 不是本测评已验证的成功回执、observed 事实或关联漏洞", ref)
	}

	verified := status == "held" && confidence == "observed" && len(validProving) > 0
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = "cap:" + uuid.NewString()[:8]
	} else if !strings.HasPrefix(id, "cap:") {
		id = "cap:" + id
	}
	cleanAssets := cleanNonEmptyList(in.AssetIDs)
	provingJSON, _ := json.Marshal(validProving)
	assetsJSON, _ := json.Marshal(cleanAssets)
	now := time.Now().UTC()
	if stepID == "planner" || stepID == "reviewer" {
		stepID = ""
	}
	capItem := Capability{
		ID:           id,
		TaskID:       taskID,
		StepID:       stepID,
		Status:       status,
		Holder:       in.Holder,
		Verb:         in.Verb,
		Object:       in.Object,
		Precondition: in.Precondition,
		EvidenceNote: in.EvidenceNote,
		Confidence:   confidence,
		Verified:     verified,
		ProvingIDs:   validProving,
		AssetIDs:     cleanAssets,
		CloseReason:  in.CloseReason,
		UpdatedAt:    now,
	}
	verifiedInt := 0
	if verified {
		verifiedInt = 1
	}
	if _, err = tx.Exec(`INSERT INTO deep_assessment_capabilities(
		id,task_id,step_id,status,holder,verb,object,precondition,evidence_note,confidence,verified,proving_json,assets_json,close_reason,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
		status=excluded.status,holder=excluded.holder,verb=excluded.verb,object=excluded.object,
		precondition=excluded.precondition,evidence_note=excluded.evidence_note,confidence=excluded.confidence,
		verified=excluded.verified,proving_json=excluded.proving_json,assets_json=excluded.assets_json,
		close_reason=excluded.close_reason,updated_at=excluded.updated_at
		WHERE deep_assessment_capabilities.task_id=excluded.task_id`,
		capItem.ID, taskID, stepID, capItem.Status, capItem.Holder, capItem.Verb, capItem.Object,
		capItem.Precondition, capItem.EvidenceNote, capItem.Confidence, verifiedInt,
		string(provingJSON), string(assetsJSON), capItem.CloseReason, now); err != nil {
		return nil, err
	}

	nodeState := capItem.Status
	if capItem.Status == "held" && !capItem.Verified {
		nodeState = "unverified"
	}
	src, _ := json.Marshal(map[string]any{"verified": capItem.Verified, "confidence": capItem.Confidence, "proving_ids": validProving, "asset_ids": cleanAssets})
	labels := graphLabelsFor(t.Language)
	body := fmt.Sprintf(labels.capabilitySummary, capItem.Holder, capItem.Verb, capItem.Object, capItem.Status, capItem.Verified, capItem.EvidenceNote)
	if capItem.Precondition != "" {
		body += "\n" + labels.capabilityPrecondition + capItem.Precondition
	}
	if capItem.CloseReason != "" {
		body += "\n" + labels.capabilityCloseReason + capItem.CloseReason
	}
	if err = graphNode(tx, taskID, Node{ID: capItem.ID, StepID: stepID, Kind: "capability", State: nodeState, Title: Clip(capItem.Holder+" · "+capItem.Verb+" → "+capItem.Object, 120), Body: body, Source: src, Round: t.Rounds}); err != nil {
		return nil, err
	}
	if stepID != "" {
		if err = graphEdge(tx, taskID, stepNode(stepID), capItem.ID, "produces"); err != nil {
			return nil, err
		}
	} else {
		if err = graphEdge(tx, taskID, "goal", capItem.ID, "plans"); err != nil {
			return nil, err
		}
	}
	for _, prov := range validProving {
		if err = graphEdge(tx, taskID, prov, capItem.ID, "supports"); err != nil {
			return nil, err
		}
	}
	if err = Signal(tx, taskID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &capItem, nil
}

func (s *Store) ListCapabilities(taskID, status string, offset, limit int) ([]Capability, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset = max(0, offset)
	rows, err := s.DB.Query(`SELECT id,task_id,step_id,status,holder,verb,object,precondition,evidence_note,confidence,verified,proving_json,assets_json,close_reason,updated_at
		FROM deep_assessment_capabilities WHERE task_id=? AND (?='' OR status=?) ORDER BY updated_at DESC,id LIMIT ? OFFSET ?`,
		taskID, status, status, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Capability{}
	for rows.Next() {
		var c Capability
		var verifiedInt int
		var provingRaw, assetsRaw string
		if err = rows.Scan(&c.ID, &c.TaskID, &c.StepID, &c.Status, &c.Holder, &c.Verb, &c.Object, &c.Precondition,
			&c.EvidenceNote, &c.Confidence, &verifiedInt, &provingRaw, &assetsRaw, &c.CloseReason, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Verified = verifiedInt != 0
		_ = json.Unmarshal([]byte(provingRaw), &c.ProvingIDs)
		_ = json.Unmarshal([]byte(assetsRaw), &c.AssetIDs)
		out = append(out, c)
	}
	return out, rows.Err()
}

// CheckProposalCapabilities enforces capability ledger rules in shadow (warning)
// or strict (rejection) mode.
func (s *Store) CheckProposalCapabilities(t *Task, steps []Step) ([]string, error) {
	if len(steps) == 0 {
		return nil, nil
	}
	strict := strings.EqualFold(strings.TrimSpace(t.CapabilityPolicy), CapabilityPolicyStrict)
	caps, err := s.ListCapabilities(t.ID, "", 0, 200)
	if err != nil {
		return nil, err
	}
	closedByID := map[string]Capability{}
	for _, c := range caps {
		if c.Status == "closed" {
			closedByID[c.ID] = c
		}
	}
	var warnings []string
	for _, st := range steps {
		for _, raw := range st.Consumes {
			cid := strings.TrimSpace(raw)
			if cp, closed := closedByID[cid]; closed {
				msg := fmt.Sprintf("步骤 %s 的 consumes 引用了已关闭/不可达能力 %s (%s %s: %s)", st.ID, cid, cp.Verb, cp.Object, cp.CloseReason)
				if strict {
					return nil, fmt.Errorf("Strict 能力门禁拦截：%s", msg)
				}
				warnings = append(warnings, msg)
			}
		}
		if len(cleanNonEmptyList(st.Gains)) == 0 {
			msg := fmt.Sprintf("步骤 %s 未声明预期利用能力收益 gains（当前为 Shadow 账本引导模式）", st.ID)
			if strict {
				return nil, fmt.Errorf("Strict 能力门禁拦截：步骤 %s 必须声明至少一项预期获取的 gains 利用能力", st.ID)
			}
			warnings = append(warnings, msg)
		}
	}
	return warnings, nil
}
