// Package conversation defines the values shared by conversation history readers.
package conversation

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	Active   = "active"
	Archived = "archived"
	All      = "all"
)

var ErrArchiveFilter = errors.New("invalid archived filter")

func ParseArchiveFilter(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "no", Active:
		return Active, nil
	case "true", "1", "yes", Archived:
		return Archived, nil
	case All:
		return All, nil
	default:
		return "", fmt.Errorf("%w: %s", ErrArchiveFilter, strings.TrimSpace(raw))
	}
}

// Summary deliberately excludes messages and other detail-only fields.
type Summary struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	ProjectID  string     `json:"projectId,omitempty"`
	RoleName   string     `json:"roleName,omitempty"`
	AgentMode  string     `json:"agentMode,omitempty"`
	Pinned     bool       `json:"pinned"`
	Archived   bool       `json:"archived"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

type ProjectGroup struct {
	ProjectID string `json:"projectId"`
	Total     int    `json:"total"`
}

type ChatFilter struct {
	UserID, Scope               string
	Search, ProjectID, Archived string
}
