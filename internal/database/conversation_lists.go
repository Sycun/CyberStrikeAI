package database

import (
	"database/sql"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/conversation"
)

// ConversationLists reuses the existing scoped SQLite queries for history views,
// hiding background task worker sub-sessions from the primary Chat sidebar.
type ConversationLists struct{ DB *DB }

const topLevelConversationClause = ` AND TRIM(COALESCE(c.parent_task_id, '')) = '' AND NOT EXISTS (SELECT 1 FROM deep_assessment_sessions das WHERE das.conversation_id = c.id)`

func summaries(rows []*Conversation, err error) ([]conversation.Summary, error) {
	if err != nil {
		return nil, err
	}
	out := make([]conversation.Summary, len(rows))
	for i, row := range rows {
		out[i] = conversation.Summary{
			ID: row.ID, Title: row.Title, ProjectID: row.ProjectID, RoleName: row.RoleName, AgentMode: row.AgentMode,
			Pinned: row.Pinned, Archived: row.Archived, ArchivedAt: row.ArchivedAt,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
	}
	return out, nil
}

func (s ConversationLists) topLevelWhere(f conversation.ChatFilter) (string, []any) {
	where := " WHERE 1 = 1" + topLevelConversationClause
	var args []any
	if strings.TrimSpace(f.Search) != "" {
		pattern := "%" + f.Search + "%"
		where += ` AND (c.title LIKE ? OR EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id AND m.content LIKE ?))`
		args = append(args, pattern, pattern)
	}
	where, args = appendConversationProjectFilter(where, args, f.ProjectID, "c")
	where, args = appendConversationArchiveFilter(where, args, resolveConversationArchiveFilter(f.Archived), "c")
	where, args = appendConversationAccessFilter(where, args, f.UserID, f.Scope, "c")
	return where, args
}

func (s ConversationLists) ChatRows(f conversation.ChatFilter, sortBy string, limit, offset int) ([]conversation.Summary, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where, args := s.topLevelWhere(f)
	orderClause := conversationOrderClause(sortBy, "c")
	args = append(args, limit, offset)
	rows, err := s.DB.Query(
		`SELECT c.id, c.title, COALESCE(c.pinned, 0), COALESCE(c.archived, 0), c.archived_at, c.created_at, c.updated_at, c.project_id, c.role_name, c.agent_mode
		 FROM conversations c`+where+` `+orderClause+` LIMIT ? OFFSET ?`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("查询对话列表失败: %w", err)
	}
	defer rows.Close()
	return summaries(scanConversationRows(rows))
}

func (s ConversationLists) ChatCount(f conversation.ChatFilter) (int, error) {
	where, args := s.topLevelWhere(f)
	var count int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM conversations c`+where, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("统计对话失败: %w", err)
	}
	return count, nil
}

func (s ConversationLists) ChatGroups(f conversation.ChatFilter) ([]conversation.ProjectGroup, error) {
	fNoProj := f
	fNoProj.ProjectID = ""
	where, args := s.topLevelWhere(fNoProj)
	rows, err := s.DB.Query(
		`SELECT TRIM(COALESCE(c.project_id, '')), COUNT(*) FROM conversations c`+where+`
		 GROUP BY 1 ORDER BY MAX(c.updated_at) DESC, 1`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []conversation.ProjectGroup{}
	for rows.Next() {
		var g conversation.ProjectGroup
		if err := rows.Scan(&g.ProjectID, &g.Total); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func (s ConversationLists) CheckProject(id string) error {
	_, err := s.DB.GetProject(id)
	return err
}

func (s ConversationLists) ProjectRows(id, archived string, limit, offset int) ([]conversation.Summary, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	f := conversation.ChatFilter{ProjectID: id, Archived: archived, Scope: RBACScopeAll}
	return s.ChatRows(f, "updated_at", limit, offset)
}

func (s ConversationLists) ProjectCount(id, archived string) (int, error) {
	var count int
	where, args := s.topLevelWhere(conversation.ChatFilter{ProjectID: id, Archived: archived, Scope: RBACScopeAll})
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM conversations c`+where, args...).Scan(&count)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return count, err
}
