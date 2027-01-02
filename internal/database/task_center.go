package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ConversationTaskLink bridges a front-stage chat conversation with a back-stage
// persistent execution task across all four CSAI task engines.
type ConversationTaskLink struct {
	ID                 string         `json:"id"`
	ConversationID     string         `json:"conversation_id"`
	MessageID          string         `json:"message_id,omitempty"`
	TaskKind           string         `json:"task_kind"` // deep_assessment | batch_queue | workflow | asm_scan
	TaskID             string         `json:"task_id"`
	Title              string         `json:"title"`
	StatusHint         string         `json:"status_hint"`
	AutoStart          bool           `json:"auto_start"`
	SeedFirstIntent    bool           `json:"seed_first_intent"`
	DraftPayload       map[string]any `json:"draft_payload,omitempty"`
	PromotedFromDirect bool           `json:"promoted_from_direct"`
	CreatedBy          string         `json:"created_by,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

func NormalizeUnifiedTaskKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "deep_assessment", "assessment", "autonomous", "pentest":
		return "deep_assessment"
	case "batch_queue", "batch", "batch_task", "queue":
		return "batch_queue"
	case "workflow", "dag", "pipeline":
		return "workflow"
	case "asm_scan", "asm", "surface_scan":
		return "asm_scan"
	default:
		return ""
	}
}

func (db *DB) UpsertConversationTaskLink(link ConversationTaskLink) (*ConversationTaskLink, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	link.ConversationID = strings.TrimSpace(link.ConversationID)
	link.TaskKind = NormalizeUnifiedTaskKind(link.TaskKind)
	link.TaskID = strings.TrimSpace(link.TaskID)
	if link.ConversationID == "" || link.TaskKind == "" || link.TaskID == "" {
		return nil, errors.New("conversation_id, task_kind, and task_id are required")
	}
	if strings.TrimSpace(link.ID) == "" {
		link.ID = uuid.NewString()
	}
	if strings.TrimSpace(link.StatusHint) == "" {
		link.StatusHint = "draft"
	}
	now := time.Now().UTC()
	if link.CreatedAt.IsZero() {
		link.CreatedAt = now
	}
	link.UpdatedAt = now
	payloadBytes := []byte("{}")
	if len(link.DraftPayload) > 0 {
		if b, err := json.Marshal(link.DraftPayload); err == nil {
			payloadBytes = b
		}
	}
	autoStartInt := 0
	if link.AutoStart {
		autoStartInt = 1
	}
	seedInt := 0
	if link.SeedFirstIntent {
		seedInt = 1
	}
	promotedInt := 0
	if link.PromotedFromDirect {
		promotedInt = 1
	}
	_, err := db.Exec(`
		INSERT INTO conversation_task_links (
			id, conversation_id, message_id, task_kind, task_id, title, status_hint,
			auto_start, seed_first_intent, draft_payload_json, promoted_from_direct,
			created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(conversation_id, task_kind, task_id) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE conversation_task_links.title END,
			status_hint = excluded.status_hint,
			auto_start = excluded.auto_start,
			seed_first_intent = excluded.seed_first_intent,
			draft_payload_json = CASE WHEN excluded.draft_payload_json != '{}' THEN excluded.draft_payload_json ELSE conversation_task_links.draft_payload_json END,
			promoted_from_direct = CASE WHEN excluded.promoted_from_direct != 0 THEN 1 ELSE conversation_task_links.promoted_from_direct END,
			updated_at = excluded.updated_at
	`, link.ID, link.ConversationID, strings.TrimSpace(link.MessageID), link.TaskKind, link.TaskID,
		strings.TrimSpace(link.Title), strings.TrimSpace(link.StatusHint),
		autoStartInt, seedInt, string(payloadBytes), promotedInt,
		strings.TrimSpace(link.CreatedBy), link.CreatedAt, link.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return db.GetConversationTaskLink(link.ConversationID, link.TaskKind, link.TaskID)
}

func scanConversationTaskLink(scanner interface{ Scan(...any) error }) (*ConversationTaskLink, error) {
	var out ConversationTaskLink
	var autoStart, seed, promoted int
	var rawPayload, createdRaw, updatedRaw string
	err := scanner.Scan(
		&out.ID, &out.ConversationID, &out.MessageID, &out.TaskKind, &out.TaskID,
		&out.Title, &out.StatusHint, &autoStart, &seed, &rawPayload, &promoted,
		&out.CreatedBy, &createdRaw, &updatedRaw,
	)
	if err != nil {
		return nil, err
	}
	out.AutoStart = autoStart != 0
	out.SeedFirstIntent = seed != 0
	out.PromotedFromDirect = promoted != 0
	if strings.TrimSpace(rawPayload) != "" && rawPayload != "{}" {
		_ = json.Unmarshal([]byte(rawPayload), &out.DraftPayload)
	}
	out.CreatedAt = parseDBTime(createdRaw)
	out.UpdatedAt = parseDBTime(updatedRaw)
	return &out, nil
}

func (db *DB) GetConversationTaskLink(conversationID, taskKind, taskID string) (*ConversationTaskLink, error) {
	row := db.QueryRow(`
		SELECT id, conversation_id, message_id, task_kind, task_id, title, status_hint,
		       auto_start, seed_first_intent, draft_payload_json, promoted_from_direct,
		       created_by, created_at, updated_at
		FROM conversation_task_links
		WHERE conversation_id = ? AND task_kind = ? AND task_id = ?
	`, strings.TrimSpace(conversationID), NormalizeUnifiedTaskKind(taskKind), strings.TrimSpace(taskID))
	return scanConversationTaskLink(row)
}

func (db *DB) ListConversationTaskLinks(conversationID string) ([]*ConversationTaskLink, error) {
	rows, err := db.Query(`
		SELECT id, conversation_id, message_id, task_kind, task_id, title, status_hint,
		       auto_start, seed_first_intent, draft_payload_json, promoted_from_direct,
		       created_by, created_at, updated_at
		FROM conversation_task_links
		WHERE conversation_id = ?
		ORDER BY created_at DESC
	`, strings.TrimSpace(conversationID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ConversationTaskLink
	for rows.Next() {
		item, err := scanConversationTaskLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (db *DB) ListConversationsLinkedToTask(taskKind, taskID string) ([]string, error) {
	rows, err := db.Query(`
		SELECT conversation_id FROM conversation_task_links
		WHERE task_kind = ? AND task_id = ?
		ORDER BY created_at ASC
	`, NormalizeUnifiedTaskKind(taskKind), strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			return nil, err
		}
		ids = append(ids, cid)
	}
	return ids, rows.Err()
}

func (db *DB) UpdateTaskLinkStatus(taskKind, taskID, statusHint string) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`
		UPDATE conversation_task_links
		SET status_hint = ?, updated_at = ?
		WHERE task_kind = ? AND task_id = ?
	`, strings.TrimSpace(statusHint), time.Now().UTC(), NormalizeUnifiedTaskKind(taskKind), strings.TrimSpace(taskID))
	return err
}

// SetConversationParentTask binds a triggered child session (such as a clean-room
// retest, independent verification, or consolidation helper) to its owning task.
func (db *DB) SetConversationParentTask(conversationID, taskKind, taskID string) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`
		UPDATE conversations
		SET parent_task_kind = ?, parent_task_id = ?, updated_at = ?
		WHERE id = ?
	`, NormalizeUnifiedTaskKind(taskKind), strings.TrimSpace(taskID), time.Now().UTC(), strings.TrimSpace(conversationID))
	return err
}

type TriggeredTaskConversation struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	AgentMode      string    `json:"agent_mode"`
	RoleName       string    `json:"role_name"`
	ParentTaskKind string    `json:"parent_task_kind"`
	ParentTaskID   string    `json:"parent_task_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (db *DB) ListConversationsByParentTask(taskKind, taskID string, limit int) ([]TriggeredTaskConversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	kind := NormalizeUnifiedTaskKind(taskKind)
	taskID = strings.TrimSpace(taskID)
	var rows *sql.Rows
	var err error
	if kind == "deep_assessment" {
		rows, err = db.Query(`
			SELECT c.id, c.title, COALESCE(c.agent_mode,''), COALESCE(c.role_name,''),
			       COALESCE(NULLIF(c.parent_task_kind,''), 'deep_assessment'),
			       COALESCE(NULLIF(c.parent_task_id,''), ?),
			       c.created_at, c.updated_at
			FROM conversations c
			WHERE (c.parent_task_kind = 'deep_assessment' AND c.parent_task_id = ?)
			   OR EXISTS (SELECT 1 FROM deep_assessment_sessions s WHERE s.task_id = ? AND s.conversation_id = c.id)
			ORDER BY c.updated_at DESC
			LIMIT ?
		`, taskID, taskID, taskID, limit)
	} else {
		rows, err = db.Query(`
			SELECT id, title, COALESCE(agent_mode,''), COALESCE(role_name,''),
			       COALESCE(parent_task_kind,''), COALESCE(parent_task_id,''),
			       created_at, updated_at
			FROM conversations
			WHERE parent_task_kind = ? AND parent_task_id = ?
			ORDER BY updated_at DESC
			LIMIT ?
		`, kind, taskID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TriggeredTaskConversation, 0)
	for rows.Next() {
		var item TriggeredTaskConversation
		var cRaw, uRaw string
		if err := rows.Scan(&item.ID, &item.Title, &item.AgentMode, &item.RoleName, &item.ParentTaskKind, &item.ParentTaskID, &cRaw, &uRaw); err != nil {
			return nil, err
		}
		item.CreatedAt = parseDBTime(cRaw)
		item.UpdatedAt = parseDBTime(uRaw)
		out = append(out, item)
	}
	return out, rows.Err()
}
