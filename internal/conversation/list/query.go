// Package list coordinates the chat history and project history queries.
package list

import (
	"errors"
	"strings"

	"cyberstrike-ai/internal/conversation"
)

const (
	DefaultChatLimit    = 50
	MaxChatLimit        = 1000
	DefaultProjectLimit = 100
)

var ErrProjectNotFound = errors.New("项目不存在")

type ChatReader interface {
	ChatRows(filter conversation.ChatFilter, sortBy string, limit, offset int) ([]conversation.Summary, error)
	ChatCount(filter conversation.ChatFilter) (int, error)
	ChatGroups(filter conversation.ChatFilter) ([]conversation.ProjectGroup, error)
}

type ProjectReader interface {
	CheckProject(projectID string) error
	ProjectRows(projectID, archived string, limit, offset int) ([]conversation.Summary, error)
	ProjectCount(projectID, archived string) (int, error)
}

type ChatQuery struct {
	Filter         conversation.ChatFilter
	SortBy         string
	Limit, Offset  int
	GroupByProject bool
}

type ProjectQuery struct {
	ProjectID, Archived string
	Limit, Offset       int
}

type Page struct {
	Conversations []conversation.Summary `json:"conversations"`
	Total         int                    `json:"total"`
	Limit         int                    `json:"limit"`
	Offset        int                    `json:"offset"`
}

type ChatPage struct {
	Page
	// A requested empty group list is [], while an unrequested list is omitted.
	ProjectGroups *[]conversation.ProjectGroup `json:"projectGroups,omitempty"`
}

type ProjectPage struct {
	Page
	ActiveTotal   int `json:"active_total"`
	ArchivedTotal int `json:"archived_total"`
}

func page(rows []conversation.Summary, total, limit, offset int) Page {
	if rows == nil {
		rows = []conversation.Summary{}
	}
	return Page{Conversations: rows, Total: total, Limit: limit, Offset: offset}
}

func Chat(reader ChatReader, q ChatQuery) (ChatPage, error) {
	mode, err := conversation.ParseArchiveFilter(q.Filter.Archived)
	if err != nil {
		return ChatPage{}, err
	}
	q.Filter.Archived = mode
	q.Filter.ProjectID = strings.TrimSpace(q.Filter.ProjectID)
	if q.Limit <= 0 {
		q.Limit = DefaultChatLimit
	}
	q.Limit = min(q.Limit, MaxChatLimit)
	rows, err := reader.ChatRows(q.Filter, strings.TrimSpace(q.SortBy), q.Limit, q.Offset)
	if err != nil {
		return ChatPage{}, err
	}
	total, err := reader.ChatCount(q.Filter)
	if err != nil {
		return ChatPage{}, err
	}
	result := ChatPage{Page: page(rows, total, q.Limit, q.Offset)}
	if q.GroupByProject {
		// The sidebar spans all accessible projects even with one project selected.
		q.Filter.ProjectID = ""
		groups, err := reader.ChatGroups(q.Filter)
		if err != nil {
			return ChatPage{}, err
		}
		if groups == nil {
			groups = []conversation.ProjectGroup{}
		}
		result.ProjectGroups = &groups
	}
	return result, nil
}

func Project(reader ProjectReader, q ProjectQuery) (ProjectPage, error) {
	// Preserve lookup precedence and the existing 404 for failed project lookups.
	if err := reader.CheckProject(q.ProjectID); err != nil {
		return ProjectPage{}, ErrProjectNotFound
	}
	mode, err := conversation.ParseArchiveFilter(q.Archived)
	if err != nil {
		return ProjectPage{}, err
	}
	rows, err := reader.ProjectRows(q.ProjectID, mode, q.Limit, q.Offset)
	if err != nil {
		return ProjectPage{}, err
	}

	// Legacy project totals are best-effort, unlike the chat count.
	total, _ := reader.ProjectCount(q.ProjectID, mode)
	active, _ := reader.ProjectCount(q.ProjectID, conversation.Active)
	archived, _ := reader.ProjectCount(q.ProjectID, conversation.Archived)
	return ProjectPage{Page: page(rows, total, q.Limit, q.Offset), ActiveTotal: active, ArchivedTotal: archived}, nil
}
