// Package purpleteam correlates inbound SIEM/EDR/WAF defense alerts against
// CyberStrikeAI HTTP evidence and tool execution timestamps to measure blue-team
// detection/blocking efficacy, and provides non-destructive, scope-governed
// GET/HEAD control validation runs.
package purpleteam

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/project"

	"github.com/google/uuid"
)

var cveIDPattern = regexp.MustCompile(`(?i)^CVE-\d{4}-\d{4,7}$`)

type AlertInput struct {
	ProjectID   string    `json:"project_id,omitempty"`
	Source      string    `json:"source"`       // waf | edr | siem | ids
	RuleID      string    `json:"rule_id"`
	RuleName    string    `json:"rule_name"`
	Severity    string    `json:"severity"`
	ActionTaken string    `json:"action_taken"` // blocked | detected | logged
	TargetHost  string    `json:"target_host"`
	TargetURL   string    `json:"target_url,omitempty"`
	ObservedAt  time.Time `json:"observed_at,omitempty"`
	RawPayload  string    `json:"raw_payload,omitempty"`
}

type DefenseAlert struct {
	ID                 string    `json:"id"`
	ProjectID          string    `json:"project_id,omitempty"`
	Source             string    `json:"source"`
	RuleID             string    `json:"rule_id"`
	RuleName           string    `json:"rule_name"`
	Severity           string    `json:"severity"`
	ActionTaken        string    `json:"action_taken"`
	TargetHost         string    `json:"target_host"`
	TargetURL          string    `json:"target_url,omitempty"`
	MatchedEvidenceID  string    `json:"matched_evidence_id,omitempty"`
	MatchedExecutionID string    `json:"matched_execution_id,omitempty"`
	DwellTimeMS        int64     `json:"dwell_time_ms"`
	ObservedAt         time.Time `json:"observed_at"`
}

type CorrelationReport struct {
	ProjectID           string         `json:"project_id,omitempty"`
	WindowSeconds       int            `json:"window_seconds"`
	TotalHTTPExchanges  int            `json:"total_http_exchanges"`
	BlockedAlerts       int            `json:"blocked_alerts"`
	DetectedAlerts      int            `json:"detected_alerts"`
	MatchedOperations   int            `json:"matched_operations"`
	UnmatchedAlerts     int            `json:"unmatched_alerts"`
	MedianDwellTimeMS   int64          `json:"median_dwell_time_ms"`
	CorrelatedAlerts    []DefenseAlert `json:"correlated_alerts"`
}

type CVEValidationInput struct {
	ProjectID      string `json:"project_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	CVEID          string `json:"cve_id"`
	TargetURL      string `json:"target_url"`
	Method         string `json:"method,omitempty"` // strictly GET or HEAD
}

type CVEValidationResult struct {
	ID              string    `json:"id"`
	CVEID           string    `json:"cve_id"`
	TargetURL       string    `json:"target_url"`
	Method          string    `json:"method"`
	HTTPStatus      int       `json:"http_status"`
	ControlOutcome  string    `json:"control_outcome"` // blocked_by_control | allowed_2xx | error_or_redirect
	AttributionTag  string    `json:"attribution_tag"`
	EvidenceID      string    `json:"evidence_id,omitempty"`
	CorrelatedAlert string    `json:"correlated_alert_id,omitempty"`
	DurationMS      int64     `json:"duration_ms"`
	CreatedAt       time.Time `json:"created_at"`
}

type Service struct {
	db       *database.DB
	evidence *evidence.Store
	cfgFn    func() config.PurpleTeamConfig
}

func NewService(db *database.DB, ev *evidence.Store, cfgFn func() config.PurpleTeamConfig) *Service {
	return &Service{db: db, evidence: ev, cfgFn: cfgFn}
}

func (s *Service) windowSeconds() int {
	if s != nil && s.cfgFn != nil {
		if w := s.cfgFn().CorrelationWindowS; w >= 5 && w <= 3600 {
			return w
		}
	}
	return 120
}

func normalizeHost(rawHost, rawURL string) string {
	h := strings.ToLower(strings.TrimSpace(rawHost))
	if h == "" && strings.TrimSpace(rawURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil {
			h = strings.ToLower(u.Hostname())
		}
	}
	if idx := strings.IndexByte(h, ':'); idx > 0 && !strings.Contains(h, "]") {
		h = h[:idx]
	}
	return strings.Trim(h, "[]")
}

// IngestAlert persists an inbound WAF/EDR/SIEM alert and immediately attempts
// timestamp + host/path correlation against recorded HTTP evidence.
func (s *Service) IngestAlert(ctx context.Context, in AlertInput) (DefenseAlert, error) {
	if s == nil || s.db == nil {
		return DefenseAlert{}, errors.New("purple-team database unavailable")
	}
	host := normalizeHost(in.TargetHost, in.TargetURL)
	if host == "" {
		return DefenseAlert{}, errors.New("target_host 或有效的 target_url 必填")
	}
	obs := in.ObservedAt.UTC()
	if obs.IsZero() {
		obs = time.Now().UTC()
	}
	action := strings.ToLower(strings.TrimSpace(in.ActionTaken))
	switch action {
	case "blocked", "block", "deny", "dropped":
		action = "blocked"
	case "detected", "alert", "warn":
		action = "detected"
	case "missed":
		action = "missed"
	default:
		action = "informational"
	}
	src := strings.ToLower(strings.TrimSpace(in.Source))
	if src == "" {
		src = "siem"
	}
	sev := strings.ToLower(strings.TrimSpace(in.Severity))
	if sev == "" {
		sev = "medium"
	}

	matchedEvID, dwellMS := s.matchEvidence(ctx, in.ProjectID, host, obs)
	id := "pta-" + uuid.NewString()[:12]
	rawPayload := in.RawPayload
	if rawPayload == "" {
		rawPayload = "{}"
	} else if len(rawPayload) > 8192 {
		rawPayload = rawPayload[:8192]
	}
	ruleName := strings.TrimSpace(in.RuleName)
	if ruleName == "" {
		ruleName = strings.TrimSpace(in.RuleID)
		if ruleName == "" {
			ruleName = "defense-rule"
		}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO purple_team_alerts (
			id, project_id, source_system, alert_id, rule_name, attack_technique,
			disposition, target_host, target_url, source_ip, matched_evidence_id,
			matched_execution_id, matched_assessment_id, dwell_time_ms, raw_payload_json,
			observed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, '', '', ?, ?, ?, ?)
	`, id, strings.TrimSpace(in.ProjectID), src, strings.TrimSpace(in.RuleID),
		ruleName, sev, action, host, strings.TrimSpace(in.TargetURL),
		matchedEvID, dwellMS, rawPayload, obs, time.Now().UTC())
	if err != nil {
		return DefenseAlert{}, err
	}
	return DefenseAlert{
		ID:                id,
		ProjectID:         strings.TrimSpace(in.ProjectID),
		Source:            src,
		RuleID:            strings.TrimSpace(in.RuleID),
		RuleName:          strings.TrimSpace(in.RuleName),
		Severity:          sev,
		ActionTaken:       action,
		TargetHost:        host,
		TargetURL:         strings.TrimSpace(in.TargetURL),
		MatchedEvidenceID: matchedEvID,
		DwellTimeMS:       dwellMS,
		ObservedAt:        obs,
	}, nil
}

func (s *Service) matchEvidence(ctx context.Context, projectID, host string, observedAt time.Time) (string, int64) {
	win := time.Duration(s.windowSeconds()) * time.Second
	query := `SELECT id, url, created_at FROM operation_evidence WHERE kind = 'http'`
	var args []any
	if strings.TrimSpace(projectID) != "" {
		query += ` AND project_id = ?`
		args = append(args, strings.TrimSpace(projectID))
	}
	query += ` ORDER BY created_at DESC LIMIT 200`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return "", 0
	}
	defer rows.Close()

	bestID := ""
	var bestDelta time.Duration = win + time.Hour
	var bestDwell int64
	for rows.Next() {
		var id, rawURL, createdStr string
		if rows.Scan(&id, &rawURL, &createdStr) != nil {
			continue
		}
		if normalizeHost("", rawURL) != host {
			continue
		}
		evTime, err := time.Parse(time.RFC3339Nano, createdStr)
		if err != nil {
			continue
		}
		delta := observedAt.Sub(evTime)
		absDelta := delta
		if absDelta < 0 {
			absDelta = -absDelta
		}
		if absDelta <= win && absDelta < bestDelta {
			bestDelta = absDelta
			bestID = id
			if delta > 0 {
				bestDwell = delta.Milliseconds()
			} else {
				bestDwell = 0
			}
		}
	}
	return bestID, bestDwell
}

func (s *Service) Correlate(ctx context.Context, projectID string, limit int) (CorrelationReport, error) {
	if s == nil || s.db == nil {
		return CorrelationReport{}, errors.New("database unavailable")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rep := CorrelationReport{
		ProjectID:        strings.TrimSpace(projectID),
		WindowSeconds:    s.windowSeconds(),
		CorrelatedAlerts: []DefenseAlert{},
	}
	if projectID != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM operation_evidence WHERE kind='http' AND project_id=?`, projectID).Scan(&rep.TotalHTTPExchanges)
	} else {
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM operation_evidence WHERE kind='http'`).Scan(&rep.TotalHTTPExchanges)
	}

	q := `SELECT id, project_id, source_system, alert_id, rule_name, attack_technique, disposition, target_host, target_url, matched_evidence_id, matched_execution_id, dwell_time_ms, observed_at FROM purple_team_alerts`
	var args []any
	if projectID != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY observed_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return rep, err
	}
	defer rows.Close()

	var dwells []int64
	for rows.Next() {
		var a DefenseAlert
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.Source, &a.RuleID, &a.RuleName, &a.Severity, &a.ActionTaken,
			&a.TargetHost, &a.TargetURL, &a.MatchedEvidenceID, &a.MatchedExecutionID, &a.DwellTimeMS, &a.ObservedAt); err != nil {
			continue
		}
		if a.ActionTaken == "blocked" {
			rep.BlockedAlerts++
		} else {
			rep.DetectedAlerts++
		}
		if a.MatchedEvidenceID != "" || a.MatchedExecutionID != "" {
			rep.MatchedOperations++
			dwells = append(dwells, a.DwellTimeMS)
		} else {
			rep.UnmatchedAlerts++
		}
		rep.CorrelatedAlerts = append(rep.CorrelatedAlerts, a)
	}
	if len(dwells) > 0 {
		sort.Slice(dwells, func(i, j int) bool { return dwells[i] < dwells[j] })
		rep.MedianDwellTimeMS = dwells[len(dwells)/2]
	}
	return rep, nil
}

// ValidateCVEControl performs a strictly non-destructive GET/HEAD attributable probe
// against an in-scope target URL to verify whether blue-team WAF/IPS controls block or alert.
func (s *Service) ValidateCVEControl(ctx context.Context, ownerID string, in CVEValidationInput) (CVEValidationResult, error) {
	if s == nil || s.db == nil {
		return CVEValidationResult{}, errors.New("service unavailable")
	}
	cve := strings.ToUpper(strings.TrimSpace(in.CVEID))
	if !cveIDPattern.MatchString(cve) {
		return CVEValidationResult{}, errors.New("cve_id 格式无效（示例：CVE-2024-12345）")
	}
	rawURL := strings.TrimSpace(in.TargetURL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return CVEValidationResult{}, errors.New("target_url 必须为有效的 http(s) URL")
	}
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodHead {
		return CVEValidationResult{}, errors.New("安全控制验证仅允许非破坏性 GET 或 HEAD 请求")
	}
	if err := project.EvaluateProjectScope(s.db, ctx, in.ProjectID, in.ConversationID, "http_request", map[string]any{"url": rawURL}); err != nil {
		return CVEValidationResult{}, err
	}

	runID := "cverun-" + uuid.NewString()[:12]
	attrTag := fmt.Sprintf("csai-control-check:%s:%s", cve, runID)
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return CVEValidationResult{}, err
	}
	req.Header.Set("User-Agent", "CyberStrikeAI-PurpleTeam-ControlCheck/1.0")
	req.Header.Set("X-CSAI-Control-Validation", attrTag)

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	start := time.Now()
	resp, err := client.Do(req)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return CVEValidationResult{}, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))

	evID := ""
	if s.evidence != nil {
		evID, _ = s.evidence.SaveExplicit(ctx, evidence.Record{
			Identity: evidence.Identity{
				OwnerID:        ownerID,
				ProjectID:      in.ProjectID,
				ConversationID: in.ConversationID,
			},
			Kind:       "http",
			Source:     "purple_team_cve_check",
			Method:     method,
			URL:        rawURL,
			Status:     resp.StatusCode,
			DurationMS: dur,
		}, evidence.Payload{
			RequestHeaders:  req.Header.Clone(),
			ResponseHeaders: resp.Header.Clone(),
			Response:        respBody,
		})
	}

	outcome := "uncorrelated"
	controlDisp := "uncorrelated"
	if resp.StatusCode == 403 || resp.StatusCode == 406 || resp.StatusCode == 429 || resp.StatusCode == 501 {
		outcome = "blocked_by_control"
		controlDisp = "blocked"
	} else if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		outcome = "allowed_2xx"
		controlDisp = "missed"
	}

	now := time.Now().UTC()
	summaryText := fmt.Sprintf("%s %s -> HTTP %d (%s, %d ms)", method, rawURL, resp.StatusCode, outcome, dur)
	_, _ = s.db.ExecContext(ctx, `
		INSERT INTO cve_validation_runs (
			id, project_id, owner_user_id, cve_id, target_url,
			probe_method, probe_token, http_status, evidence_id,
			control_disposition, matched_alert_id, summary, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
	`, runID, in.ProjectID, ownerID, cve, rawURL, method, attrTag,
		resp.StatusCode, evID, controlDisp, summaryText, now)

	return CVEValidationResult{
		ID:             runID,
		CVEID:          cve,
		TargetURL:      rawURL,
		Method:         method,
		HTTPStatus:     resp.StatusCode,
		ControlOutcome: outcome,
		AttributionTag: attrTag,
		EvidenceID:     evID,
		DurationMS:     dur,
		CreatedAt:      now,
	}, nil
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolCorrelateDefenseTelemetry,
		ShortDescription: "紫队攻防对账：将 WAF/EDR/SIEM 告警与 CSAI 操作证据按时间窗自动关联并统计拦截率/驻留时延",
		Description:      "只读统计当前项目在操作时间窗内的防御侧告警命中率（blocked / detected / unmatched）与中位检测驻留时间（dwell_time_ms）。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"project_id": str, "limit": num},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		projID, _ := args["project_id"].(string)
		if strings.TrimSpace(projID) == "" {
			projID = mcp.MCPProjectIDFromContext(ctx)
		}
		lim, _ := args["limit"].(float64)
		rep, err := s.Correlate(ctx, projID, int(lim))
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(rep)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolValidateCVEControl,
		ShortDescription: "紫队安全控制验证：向授权范围内端点发送非破坏性带归因标签 GET/HEAD 请求以核验 WAF/检测策略生效状态",
		Description:      "严格遵守项目 TargetScopeGuard，仅允许非破坏性 GET/HEAD 请求并自动携带 X-CSAI-Control-Validation 归因头与 HTTP 证据留痕。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"cve_id":     str,
				"target_url": str,
				"method":     str,
				"project_id": str,
			},
			"required": []string{"cve_id", "target_url"},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := authctx.PrincipalFromContext(ctx)
		cve, _ := args["cve_id"].(string)
		tURL, _ := args["target_url"].(string)
		meth, _ := args["method"].(string)
		projID, _ := args["project_id"].(string)
		if strings.TrimSpace(projID) == "" {
			projID = mcp.MCPProjectIDFromContext(ctx)
		}
		res, err := s.ValidateCVEControl(ctx, p.UserID, CVEValidationInput{
			ProjectID:      projID,
			ConversationID: mcp.MCPConversationIDFromContext(ctx),
			CVEID:          cve,
			TargetURL:      tURL,
			Method:         meth,
		})
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(res)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
