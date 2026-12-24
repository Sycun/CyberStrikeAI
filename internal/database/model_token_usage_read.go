package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"cyberstrike-ai/internal/usage/query"
)

// ModelTokenUsageSummary is the aggregate shape used by dashboard and APIs.
type ModelTokenUsageSummary struct {
	Events           int64 `json:"events"`
	ModelCalls       int64 `json:"modelCalls"`
	PromptTokens     int64 `json:"promptTokens"`
	CompletionTokens int64 `json:"completionTokens"`
	TotalTokens      int64 `json:"totalTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	CachedTokens     int64 `json:"cachedTokens"`
	ReasoningTokens  int64 `json:"reasoningTokens"`
}

// ModelTokenUsageBreakdown is a grouped aggregate row.
type ModelTokenUsageBreakdown struct {
	Key              string `json:"key"`
	Label            string `json:"label,omitempty"`
	Events           int64  `json:"events"`
	ModelCalls       int64  `json:"modelCalls"`
	PromptTokens     int64  `json:"promptTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	TotalTokens      int64  `json:"totalTokens"`
	CacheWriteTokens int64  `json:"cacheWriteTokens"`
	CachedTokens     int64  `json:"cachedTokens"`
	ReasoningTokens  int64  `json:"reasoningTokens"`
}

// ModelTokenUsageStats is a compact API response for usage dashboards.
type ModelTokenUsageStats struct {
	Summary         ModelTokenUsageSummary     `json:"summary"`
	Today           ModelTokenUsageSummary     `json:"today"`
	ByDay           []ModelTokenUsageBreakdown `json:"byDay"`
	ByModel         []ModelTokenUsageBreakdown `json:"byModel"`
	ByOrchestration []ModelTokenUsageBreakdown `json:"byOrchestration"`
	Recent          []ModelTokenUsage          `json:"recent"`
}

// ModelTokenUsageFilter scopes usage queries.
type ModelTokenUsageFilter struct {
	ConversationID string
	ProjectID      string
	Since          time.Time
	Until          time.Time
	TodayStart     time.Time
	Days           int
	Access         RBACListAccess
	Limit          int
}

func (db *DB) GetModelTokenUsageStats(filter ModelTokenUsageFilter) (*ModelTokenUsageStats, error) {
	if db == nil {
		return nil, fmt.Errorf("database is nil")
	}
	if filter.Days <= 0 {
		filter.Days = query.DefaultDays
	}
	if filter.Limit <= 0 {
		filter.Limit = query.DefaultLimit
	}
	// Keep totals, breakdowns and recent records on the same SQLite snapshot.
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	where, args := buildModelTokenUsageWhere(filter, "mtu", "c")
	summary, err := queryModelTokenUsageSummary(tx, "SELECT "+modelTokenUsageSummarySelect("mtu")+" FROM model_token_usage mtu JOIN conversations c ON c.id = mtu.conversation_id"+where, args...)
	if err != nil {
		return nil, err
	}
	todayFilter := filter
	todayFilter.Since = filter.TodayStart
	if todayFilter.Since.IsZero() {
		todayFilter.Since = query.StartOfDay(time.Now())
	}
	todayWhere, todayArgs := buildModelTokenUsageWhere(todayFilter, "mtu", "c")
	today, err := queryModelTokenUsageSummary(tx, "SELECT "+modelTokenUsageSummarySelect("mtu")+" FROM model_token_usage mtu JOIN conversations c ON c.id = mtu.conversation_id"+todayWhere, todayArgs...)
	if err != nil {
		return nil, err
	}
	byDay, err := queryModelTokenUsageBreakdown(tx,
		"SELECT date(mtu.created_at, 'localtime') AS k, date(mtu.created_at, 'localtime') AS label, "+modelTokenUsageSummarySelect("mtu")+" FROM model_token_usage mtu JOIN conversations c ON c.id = mtu.conversation_id"+where+" GROUP BY date(mtu.created_at, 'localtime') ORDER BY k DESC LIMIT ?",
		append(args, filter.Days)...,
	)
	if err != nil {
		return nil, err
	}
	byModel, err := queryModelTokenUsageBreakdown(tx,
		"SELECT COALESCE(NULLIF(TRIM(mtu.model), ''), 'unknown') AS k, COALESCE(NULLIF(TRIM(mtu.model), ''), 'Unknown') AS label, "+modelTokenUsageSummarySelect("mtu")+" FROM model_token_usage mtu JOIN conversations c ON c.id = mtu.conversation_id"+where+" GROUP BY k ORDER BY SUM(mtu.total_tokens) DESC LIMIT ?",
		append(args, filter.Limit)...,
	)
	if err != nil {
		return nil, err
	}
	byOrch, err := queryModelTokenUsageBreakdown(tx,
		"SELECT COALESCE(NULLIF(TRIM(mtu.orchestration), ''), 'unknown') AS k, COALESCE(NULLIF(TRIM(mtu.orchestration), ''), 'Unknown') AS label, "+modelTokenUsageSummarySelect("mtu")+" FROM model_token_usage mtu JOIN conversations c ON c.id = mtu.conversation_id"+where+" GROUP BY k ORDER BY SUM(mtu.total_tokens) DESC LIMIT ?",
		append(args, filter.Limit)...,
	)
	if err != nil {
		return nil, err
	}
	recent, err := listModelTokenUsage(tx, filter)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &ModelTokenUsageStats{
		Summary:         summary,
		Today:           today,
		ByDay:           byDay,
		ByModel:         byModel,
		ByOrchestration: byOrch,
		Recent:          recent,
	}, nil
}

func modelTokenUsageSummarySelect(alias string) string {
	p := ""
	if alias != "" {
		p = alias + "."
	}
	return fmt.Sprintf(`COUNT(%sid),
COALESCE(SUM(%smodel_calls), 0),
COALESCE(SUM(%sprompt_tokens), 0),
COALESCE(SUM(%scompletion_tokens), 0),
COALESCE(SUM(%stotal_tokens), 0),
COALESCE(SUM(%scached_tokens), 0),
COALESCE(SUM(%scache_write_tokens), 0),
COALESCE(SUM(%sreasoning_tokens), 0)`, p, p, p, p, p, p, p, p)
}

func buildModelTokenUsageWhere(filter ModelTokenUsageFilter, usageAlias, convAlias string) (string, []interface{}) {
	where := " WHERE 1=1"
	args := []interface{}{}
	uPrefix := ""
	if usageAlias != "" {
		uPrefix = usageAlias + "."
	}
	if cid := strings.TrimSpace(filter.ConversationID); cid != "" {
		where += " AND " + uPrefix + "conversation_id = ?"
		args = append(args, cid)
	}
	where, args = appendConversationProjectFilter(where, args, filter.ProjectID, usageAlias)
	// Use the indexed date prefix to bound the scan. The adjacent UTC day
	// covers every stored offset. Compare instants for the inclusive edges.
	if !filter.Since.IsZero() {
		where += " AND " + uPrefix + "created_at >= ?"
		args = append(args, filter.Since.UTC().AddDate(0, 0, -1).Format(time.DateOnly))
		where += " AND julianday(" + uPrefix + "created_at) >= julianday(?)"
		args = append(args, formatSQLiteUTC(filter.Since))
	}
	if !filter.Until.IsZero() {
		where += " AND " + uPrefix + "created_at < ?"
		args = append(args, filter.Until.UTC().AddDate(0, 0, 2).Format(time.DateOnly))
		where += " AND julianday(" + uPrefix + "created_at) <= julianday(?)"
		args = append(args, formatSQLiteUTC(filter.Until))
	}
	where, args = appendConversationAccessFilter(where, args, filter.Access.UserID, filter.Access.Scope, convAlias)
	return where, args
}

func queryModelTokenUsageSummary(db *sql.Tx, query string, args ...interface{}) (ModelTokenUsageSummary, error) {
	var s ModelTokenUsageSummary
	err := db.QueryRow(query, args...).Scan(
		&s.Events, &s.ModelCalls, &s.PromptTokens, &s.CompletionTokens,
		&s.TotalTokens, &s.CachedTokens, &s.CacheWriteTokens, &s.ReasoningTokens,
	)
	if err != nil {
		return s, fmt.Errorf("查询模型Token用量汇总失败: %w", err)
	}
	return s, nil
}

func queryModelTokenUsageBreakdown(db *sql.Tx, query string, args ...interface{}) ([]ModelTokenUsageBreakdown, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询模型Token用量分组失败: %w", err)
	}
	defer rows.Close()
	out := []ModelTokenUsageBreakdown{}
	for rows.Next() {
		var row ModelTokenUsageBreakdown
		if err := rows.Scan(
			&row.Key, &row.Label, &row.Events, &row.ModelCalls, &row.PromptTokens,
			&row.CompletionTokens, &row.TotalTokens, &row.CachedTokens, &row.CacheWriteTokens, &row.ReasoningTokens,
		); err != nil {
			return nil, fmt.Errorf("扫描模型Token用量分组失败: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历模型Token用量分组失败: %w", err)
	}
	return out, nil
}

func (db *DB) ListModelTokenUsage(filter ModelTokenUsageFilter) ([]ModelTokenUsage, error) {
	return listModelTokenUsage(db.DB, filter)
}

type usageRows interface {
	Query(string, ...any) (*sql.Rows, error)
}

func listModelTokenUsage(db usageRows, filter ModelTokenUsageFilter) ([]ModelTokenUsage, error) {
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	if filter.Limit > query.MaxLimit {
		filter.Limit = query.MaxLimit
	}
	where, args := buildModelTokenUsageWhere(filter, "mtu", "c")
	args = append(args, filter.Limit)
	rows, err := db.Query(`
SELECT mtu.id, mtu.process_detail_id, mtu.message_id, mtu.conversation_id,
	COALESCE(mtu.project_id, ''), mtu.source, mtu.orchestration, mtu.reason, mtu.model,
	mtu.model_calls, mtu.prompt_tokens, mtu.completion_tokens, mtu.total_tokens,
	mtu.cached_tokens, mtu.cache_write_tokens, mtu.reasoning_tokens, mtu.created_at, mtu.updated_at
FROM model_token_usage mtu
JOIN conversations c ON c.id = mtu.conversation_id`+where+`
ORDER BY julianday(mtu.created_at) DESC, mtu.rowid DESC
LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("查询模型Token用量明细失败: %w", err)
	}
	defer rows.Close()
	out := []ModelTokenUsage{}
	for rows.Next() {
		var u ModelTokenUsage
		var createdAt, updatedAt string
		if err := rows.Scan(
			&u.ID, &u.ProcessDetailID, &u.MessageID, &u.ConversationID, &u.ProjectID,
			&u.Source, &u.Orchestration, &u.Reason, &u.Model, &u.ModelCalls,
			&u.PromptTokens, &u.CompletionTokens, &u.TotalTokens, &u.CachedTokens,
			&u.CacheWriteTokens, &u.ReasoningTokens, &createdAt, &updatedAt,
		); err != nil {
			return nil, fmt.Errorf("扫描模型Token用量明细失败: %w", err)
		}
		u.CreatedAt = parseModelTokenUsageTime(createdAt)
		u.UpdatedAt = parseModelTokenUsageTime(updatedAt)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历模型Token用量明细失败: %w", err)
	}
	return out, nil
}

func parseModelTokenUsageTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t
		}
	}
	return time.Time{}
}
