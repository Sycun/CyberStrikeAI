package database

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type ASMTask struct {
	ID             string     `json:"id"`
	BatchID        string     `json:"batch_id,omitempty"`
	BatchIndex     int        `json:"batch_index,omitempty"`
	BatchSize      int        `json:"batch_size,omitempty"`
	ResourceID     string     `json:"resource_id"`
	ResourceName   string     `json:"resource_name"`
	Provider       string     `json:"provider"`
	ProjectID      string     `json:"project_id,omitempty"`
	ConversationID string     `json:"conversation_id,omitempty"`
	OwnerUserID    string     `json:"owner_user_id,omitempty"`
	AutoIngest     bool       `json:"auto_ingest"`
	IngestedAssets int        `json:"ingested_assets"`
	IngestedVulns  int        `json:"ingested_vulns"`
	CollectionID   string     `json:"collection_id,omitempty"`
	CreationSource string     `json:"creation_source"`
	RemoteTaskID   string     `json:"remote_task_id"`
	Name           string     `json:"name"`
	Target         string     `json:"target"`
	OptionsJSON    string     `json:"options_json"`
	Status         string     `json:"status"`
	Progress       int        `json:"progress"`
	Stage          string     `json:"stage"`
	SummaryJSON    string     `json:"summary_json"`
	DetailJSON     string     `json:"detail_json,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	LastSyncedAt   *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type ASMTaskFilter struct {
	Provider   string
	ResourceID string
	ProjectID  string
	Status     string
	Query      string
	Page       int
	PageSize   int
}

type ASMScreenshot struct {
	ID          string    `json:"id"`
	TaskID      string    `json:"task_id"`
	SourceURL   string    `json:"-"`
	Label       string    `json:"label"`
	FilePath    string    `json:"-"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	SHA256      string    `json:"sha256"`
	URL         string    `json:"url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type ASMResultItem struct {
	TaskID      string
	AssetType   string
	ItemKey     string
	ProviderKey string
	PayloadJSON string
	SearchText  string
	SortOrder   int
	UpdatedAt   time.Time
}

type ASMResultSyncState struct {
	TaskID    string     `json:"task_id"`
	AssetType string     `json:"asset_type"`
	Status    string     `json:"status"`
	ItemCount int        `json:"item_count"`
	LastError string     `json:"last_error,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	SyncedAt  *time.Time `json:"synced_at,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

const asmTaskColumns = `id, batch_id, batch_index, batch_size, resource_id, resource_name, provider,
	COALESCE(project_id, ''), COALESCE(conversation_id, ''), COALESCE(owner_user_id, ''), COALESCE(auto_ingest, 1),
	COALESCE(ingested_assets, 0), COALESCE(ingested_vulns, 0), COALESCE(collection_id, ''),
	creation_source, remote_task_id, name, target, options_json, status, progress, stage, summary_json, detail_json,
	last_error, last_synced_at, created_at, updated_at`

func scanASMTask(scanner interface{ Scan(...interface{}) error }) (*ASMTask, error) {
	var item ASMTask
	var autoIngest int
	var syncedAt sql.NullString
	var createdAt, updatedAt string
	if err := scanner.Scan(
		&item.ID, &item.BatchID, &item.BatchIndex, &item.BatchSize,
		&item.ResourceID, &item.ResourceName, &item.Provider,
		&item.ProjectID, &item.ConversationID, &item.OwnerUserID, &autoIngest,
		&item.IngestedAssets, &item.IngestedVulns, &item.CollectionID,
		&item.CreationSource, &item.RemoteTaskID,
		&item.Name, &item.Target, &item.OptionsJSON, &item.Status, &item.Progress, &item.Stage,
		&item.SummaryJSON, &item.DetailJSON, &item.LastError, &syncedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	item.AutoIngest = autoIngest != 0
	item.CreatedAt = parseDBTime(createdAt)
	item.UpdatedAt = parseDBTime(updatedAt)
	if syncedAt.Valid && strings.TrimSpace(syncedAt.String) != "" {
		parsed := parseDBTime(syncedAt.String)
		item.LastSyncedAt = &parsed
	}
	return &item, nil
}

func (db *DB) CreateASMTask(item *ASMTask) error {
	if item == nil {
		return fmt.Errorf("ASM task must not be empty")
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.BatchSize < 1 {
		item.BatchSize = 1
	}
	if strings.TrimSpace(item.CreationSource) == "" {
		item.CreationSource = "legacy"
	}
	autoIngestInt := 1
	if !item.AutoIngest {
		autoIngestInt = 0
	}
	item.UpdatedAt = now
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := RequireProject(tx, strings.TrimSpace(item.ProjectID)); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO asm_tasks (
		id, batch_id, batch_index, batch_size, resource_id, resource_name, provider,
		project_id, conversation_id, owner_user_id, auto_ingest, ingested_assets, ingested_vulns, collection_id,
		creation_source, remote_task_id, name, target,
		options_json, status, progress, stage, summary_json, detail_json, last_error,
		last_synced_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.BatchID, item.BatchIndex, item.BatchSize,
		item.ResourceID, item.ResourceName, item.Provider,
		strings.TrimSpace(item.ProjectID), strings.TrimSpace(item.ConversationID), strings.TrimSpace(item.OwnerUserID),
		autoIngestInt, item.IngestedAssets, item.IngestedVulns, strings.TrimSpace(item.CollectionID),
		item.CreationSource, item.RemoteTaskID,
		item.Name, item.Target, item.OptionsJSON, item.Status, item.Progress, item.Stage,
		item.SummaryJSON, item.DetailJSON, item.LastError, item.LastSyncedAt,
		item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create ASM task record: %w", err)
	}
	return tx.Commit()
}

func (db *DB) UpdateASMTask(item *ASMTask) error {
	if item == nil {
		return fmt.Errorf("ASM task must not be empty")
	}
	item.UpdatedAt = time.Now().UTC()
	if item.BatchSize < 1 {
		item.BatchSize = 1
	}
	if strings.TrimSpace(item.CreationSource) == "" {
		item.CreationSource = "legacy"
	}
	autoIngestInt := 1
	if !item.AutoIngest {
		autoIngestInt = 0
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := RequireProject(tx, strings.TrimSpace(item.ProjectID)); err != nil {
		return err
	}
	result, err := tx.Exec(`UPDATE asm_tasks SET batch_id = ?, batch_index = ?, batch_size = ?,
		project_id = ?, conversation_id = ?, owner_user_id = ?, auto_ingest = ?,
		ingested_assets = ?, ingested_vulns = ?, collection_id = ?,
		creation_source = ?, name = ?, target = ?, status = ?, progress = ?, stage = ?,
		summary_json = ?, detail_json = ?, last_error = ?, last_synced_at = ?, updated_at = ?
		WHERE id = ?`, item.BatchID, item.BatchIndex, item.BatchSize,
		strings.TrimSpace(item.ProjectID), strings.TrimSpace(item.ConversationID), strings.TrimSpace(item.OwnerUserID), autoIngestInt,
		item.IngestedAssets, item.IngestedVulns, strings.TrimSpace(item.CollectionID),
		item.CreationSource, item.Name, item.Target, item.Status, item.Progress, item.Stage, item.SummaryJSON,
		item.DetailJSON, item.LastError, item.LastSyncedAt, item.UpdatedAt, item.ID)
	if err != nil {
		return fmt.Errorf("failed to update ASM task record: %w", err)
	}
	if rows, rowsErr := result.RowsAffected(); rowsErr == nil && rows == 0 {
		return fmt.Errorf("ASM task record not found")
	}
	return tx.Commit()
}

func (db *DB) GetASMTask(id string) (*ASMTask, error) {
	item, err := scanASMTask(db.QueryRow(`SELECT `+asmTaskColumns+` FROM asm_tasks WHERE id = ?`, strings.TrimSpace(id)))
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("ASM task record not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get ASM task record: %w", err)
	}
	return item, nil
}

func (db *DB) FindASMTask(resourceID, remoteTaskID string) (*ASMTask, error) {
	item, err := scanASMTask(db.QueryRow(`SELECT `+asmTaskColumns+` FROM asm_tasks WHERE resource_id = ? AND remote_task_id = ?`, strings.TrimSpace(resourceID), strings.TrimSpace(remoteTaskID)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find ASM task record: %w", err)
	}
	return item, nil
}

func normalizeASMTaskPagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func (db *DB) ListASMTasks(filter ASMTaskFilter) ([]*ASMTask, int, error) {
	page, pageSize := normalizeASMTaskPagination(filter.Page, filter.PageSize)
	where := []string{"1 = 1"}
	args := make([]interface{}, 0, 8)
	if value := strings.TrimSpace(filter.Provider); value != "" {
		where = append(where, "provider = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ResourceID); value != "" {
		where = append(where, "resource_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ProjectID); value != "" {
		if value == ProjectFilterUnbound {
			where = append(where, "COALESCE(project_id, '') = ''")
		} else {
			where = append(where, "project_id = ?")
			args = append(args, value)
		}
	}
	if value := strings.TrimSpace(filter.Status); value != "" {
		where = append(where, "status = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.Query); value != "" {
		where = append(where, "(name LIKE ? ESCAPE '\\' OR target LIKE ? ESCAPE '\\' OR remote_task_id LIKE ? ESCAPE '\\')")
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
		like := "%" + escaped + "%"
		args = append(args, like, like, like)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM asm_tasks WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count ASM tasks: %w", err)
	}
	queryArgs := append(append([]interface{}{}, args...), pageSize, (page-1)*pageSize)
	rows, err := db.Query(`SELECT `+asmTaskColumns+` FROM asm_tasks WHERE `+clause+` ORDER BY julianday(created_at) DESC, rowid DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query ASM tasks: %w", err)
	}
	defer rows.Close()
	items := make([]*ASMTask, 0)
	for rows.Next() {
		item, scanErr := scanASMTask(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("failed to read ASM task: %w", scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("failed to iterate ASM tasks: %w", err)
	}
	return items, total, nil
}

func (db *DB) UpsertASMTaskResult(taskID, assetType, payloadJSON string) error {
	_, err := db.Exec(`INSERT INTO asm_task_results (task_id, asset_type, payload_json, updated_at)
		VALUES (?, ?, ?, ?) ON CONFLICT(task_id, asset_type) DO UPDATE SET
		payload_json = excluded.payload_json, updated_at = excluded.updated_at`,
		strings.TrimSpace(taskID), strings.TrimSpace(assetType), payloadJSON, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("failed to save ASM result snapshot: %w", err)
	}
	return nil
}

func (db *DB) GetASMTaskResult(taskID, assetType string) (string, *time.Time, error) {
	var payload, updated string
	err := db.QueryRow(`SELECT payload_json, updated_at FROM asm_task_results WHERE task_id = ? AND asset_type = ?`, strings.TrimSpace(taskID), strings.TrimSpace(assetType)).Scan(&payload, &updated)
	if err == sql.ErrNoRows {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("failed to get ASM result snapshot: %w", err)
	}
	parsed := parseDBTime(updated)
	return payload, &parsed, nil
}

func (db *DB) ReplaceASMResultItems(taskID, assetType string, items []ASMResultItem) error {
	taskID, assetType = strings.TrimSpace(taskID), strings.TrimSpace(assetType)
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start ASM results transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DELETE FROM asm_result_items WHERE task_id = ? AND asset_type = ?`, taskID, assetType); err != nil {
		return fmt.Errorf("failed to clean up old ASM results: %w", err)
	}
	now := time.Now().UTC()
	for index := range items {
		item := items[index]
		if _, err = tx.Exec(`INSERT INTO asm_result_items
			(task_id, asset_type, item_key, provider_key, payload_json, search_text, sort_order, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, taskID, assetType, item.ItemKey, item.ProviderKey,
			item.PayloadJSON, item.SearchText, item.SortOrder, now); err != nil {
			return fmt.Errorf("failed to save ASM result: %w", err)
		}
	}
	return tx.Commit()
}

func (db *DB) ListASMResultItems(taskID, assetType, query string, page, pageSize int) ([]string, int, error) {
	page, pageSize = normalizeASMTaskPagination(page, pageSize)
	where := `task_id = ? AND asset_type = ?`
	args := []interface{}{strings.TrimSpace(taskID), strings.TrimSpace(assetType)}
	if query = strings.TrimSpace(strings.ToLower(query)); query != "" {
		where += ` AND search_text LIKE ? ESCAPE '\'`
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
		args = append(args, "%"+escaped+"%")
	}
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM asm_result_items WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count ASM results: %w", err)
	}
	queryArgs := append(append([]interface{}{}, args...), pageSize, (page-1)*pageSize)
	rows, err := db.Query(`SELECT payload_json FROM asm_result_items WHERE `+where+` ORDER BY sort_order, item_key LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query ASM results: %w", err)
	}
	defer rows.Close()
	result := make([]string, 0, pageSize)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, 0, fmt.Errorf("failed to read ASM result: %w", err)
		}
		result = append(result, raw)
	}
	return result, total, rows.Err()
}

func (db *DB) GetASMResultItem(taskID, assetType, providerKey string) (string, error) {
	var raw string
	err := db.QueryRow(`SELECT payload_json FROM asm_result_items WHERE task_id = ? AND asset_type = ? AND (provider_key = ? OR item_key = ?) LIMIT 1`,
		strings.TrimSpace(taskID), strings.TrimSpace(assetType), strings.TrimSpace(providerKey), strings.TrimSpace(providerKey)).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get ASM result details: %w", err)
	}
	return raw, nil
}

func (db *DB) UpsertASMResultSyncState(state ASMResultSyncState) error {
	now := time.Now().UTC()
	_, err := db.Exec(`INSERT INTO asm_result_sync_states
		(task_id, asset_type, status, item_count, last_error, started_at, synced_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(task_id, asset_type) DO UPDATE SET
		status = excluded.status, item_count = excluded.item_count, last_error = excluded.last_error,
		started_at = excluded.started_at, synced_at = excluded.synced_at, updated_at = excluded.updated_at`,
		strings.TrimSpace(state.TaskID), strings.TrimSpace(state.AssetType), strings.TrimSpace(state.Status),
		state.ItemCount, state.LastError, state.StartedAt, state.SyncedAt, now)
	if err != nil {
		return fmt.Errorf("failed to save ASM result sync status: %w", err)
	}
	return nil
}

func (db *DB) ListASMResultSyncStates(taskID string) ([]ASMResultSyncState, error) {
	rows, err := db.Query(`SELECT task_id, asset_type, status, item_count, last_error, started_at, synced_at, updated_at
		FROM asm_result_sync_states WHERE task_id = ? ORDER BY asset_type`, strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("failed to query ASM result sync status: %w", err)
	}
	defer rows.Close()
	states := make([]ASMResultSyncState, 0)
	for rows.Next() {
		var state ASMResultSyncState
		var started, synced sql.NullString
		var updated string
		if err := rows.Scan(&state.TaskID, &state.AssetType, &state.Status, &state.ItemCount, &state.LastError, &started, &synced, &updated); err != nil {
			return nil, fmt.Errorf("failed to read ASM result sync status: %w", err)
		}
		state.UpdatedAt = parseDBTime(updated)
		if started.Valid {
			value := parseDBTime(started.String)
			state.StartedAt = &value
		}
		if synced.Valid {
			value := parseDBTime(synced.String)
			state.SyncedAt = &value
		}
		states = append(states, state)
	}
	return states, rows.Err()
}

func (db *DB) UpsertASMScreenshot(item *ASMScreenshot) error {
	if item == nil {
		return fmt.Errorf("ASM screenshot must not be empty")
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	_, err := db.Exec(`INSERT INTO asm_screenshots (
		id, task_id, source_url, label, file_path, content_type, size_bytes, sha256, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(task_id, source_url) DO UPDATE SET
		label = excluded.label, file_path = excluded.file_path, content_type = excluded.content_type,
		size_bytes = excluded.size_bytes, sha256 = excluded.sha256`,
		item.ID, item.TaskID, item.SourceURL, item.Label, item.FilePath, item.ContentType,
		item.SizeBytes, item.SHA256, item.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save ASM screenshot: %w", err)
	}
	return nil
}

func scanASMScreenshot(scanner interface{ Scan(...interface{}) error }) (*ASMScreenshot, error) {
	var item ASMScreenshot
	var created string
	if err := scanner.Scan(&item.ID, &item.TaskID, &item.SourceURL, &item.Label,
		&item.FilePath, &item.ContentType, &item.SizeBytes, &item.SHA256, &created); err != nil {
		return nil, err
	}
	item.CreatedAt = parseDBTime(created)
	return &item, nil
}

func (db *DB) ListASMScreenshots(taskID string) ([]*ASMScreenshot, error) {
	rows, err := db.Query(`SELECT id, task_id, source_url, label, file_path, content_type,
		size_bytes, sha256, created_at FROM asm_screenshots WHERE task_id = ? ORDER BY created_at, id`, strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("failed to query ASM screenshots: %w", err)
	}
	defer rows.Close()
	items := make([]*ASMScreenshot, 0)
	for rows.Next() {
		item, scanErr := scanASMScreenshot(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("failed to read ASM screenshot: %w", scanErr)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (db *DB) GetASMScreenshot(id string) (*ASMScreenshot, error) {
	item, err := scanASMScreenshot(db.QueryRow(`SELECT id, task_id, source_url, label, file_path,
		content_type, size_bytes, sha256, created_at FROM asm_screenshots WHERE id = ?`, strings.TrimSpace(id)))
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("ASM screenshot not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get ASM screenshot: %w", err)
	}
	return item, nil
}
