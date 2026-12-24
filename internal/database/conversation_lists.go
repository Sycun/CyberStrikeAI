package database

import "cyberstrike-ai/internal/conversation"

// ConversationLists reuses the existing scoped SQLite queries for both history views.
type ConversationLists struct{ DB *DB }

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

func (s ConversationLists) ChatRows(f conversation.ChatFilter, sortBy string, limit, offset int) ([]conversation.Summary, error) {
	return summaries(s.DB.ListConversationsForAccess(limit, offset, f.Search, sortBy, f.ProjectID, f.UserID, f.Scope, f.Archived))
}

func (s ConversationLists) ChatCount(f conversation.ChatFilter) (int, error) {
	return s.DB.CountConversationsForAccess(f.Search, f.ProjectID, f.UserID, f.Scope, f.Archived)
}

func (s ConversationLists) ChatGroups(f conversation.ChatFilter) ([]conversation.ProjectGroup, error) {
	return s.DB.ListConversationProjectGroups(f.Search, f.UserID, f.Scope, f.Archived)
}

func (s ConversationLists) CheckProject(id string) error {
	_, err := s.DB.GetProject(id)
	return err
}

func (s ConversationLists) ProjectRows(id, archived string, limit, offset int) ([]conversation.Summary, error) {
	return summaries(s.DB.ListConversationsByProjectID(id, limit, offset, archived))
}

func (s ConversationLists) ProjectCount(id, archived string) (int, error) {
	return s.DB.CountConversationsByProjectID(id, archived)
}
