package database

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrProjectBusy      = errors.New("project still has running tasks; stop them before deleting the project")
	ErrProjectForbidden = errors.New("no permission to permanently delete this project or its associated data belonging to other users")
)

// ProjectDeleteAccess describes the caller's RBAC identity when cascading
// deletion must enforce ownership and child-module delete permissions.
type ProjectDeleteAccess struct {
	Enforce       bool
	UserID        string
	Scope         string
	HasPermission func(string) bool
}

// ProjectDeleteOptions hooks runtime state and RBAC checks into the single
// relational cascade transaction.
type ProjectDeleteOptions struct {
	Access         ProjectDeleteAccess
	ChatBusy       func(conversationID string) bool
	AssessmentBusy func(assessmentID string) bool
	// C2RuntimeAttached reports whether C2ListenerBusy reflects live listener
	// state (including false when the C2 subsystem is shut down, avoiding false
	// 409s from persisted status='running' rows). When false, SQL checks status.
	C2RuntimeAttached bool
	C2ListenerBusy    func(listenerID string) bool
}

// Materialize ownership before any ON DELETE SET NULL can change it. An explicit
// project on a finding or conversation takes precedence over inherited ownership.
const collectProjectDeletionScope = `
WITH assessments AS (SELECT id FROM deep_assessments WHERE project_id=?1),
queues AS (SELECT id FROM batch_task_queues WHERE project_id=?1),
chat_owners(chat_id, project_id) AS (
 SELECT s.conversation_id,d.project_id FROM deep_assessment_sessions s JOIN deep_assessments d ON d.id=s.task_id
 UNION ALL SELECT t.conversation_id,coalesce(q.project_id,'') FROM batch_tasks t JOIN batch_task_queues q ON q.id=t.queue_id
 UNION ALL SELECT conversation_id,source_project_id FROM vulnerability_retests
),
direct_chats AS (
 SELECT id FROM conversations WHERE project_id=?1 OR (coalesce(project_id,'')='' AND id IN (
  SELECT chat_id FROM chat_owners GROUP BY chat_id HAVING min(project_id)=?1 AND max(project_id)=?1
 ))
),
findings AS (
 SELECT id FROM vulnerabilities WHERE project_id=?1 OR (coalesce(project_id,'')='' AND (
  conversation_id IN direct_chats OR id IN (SELECT vulnerability_id FROM vulnerability_assessment_sources WHERE assessment_id IN assessments)
 ))
),
retest_chats AS (
 SELECT c.id FROM conversations c
 JOIN vulnerability_retests vr ON vr.conversation_id=c.id
 WHERE coalesce(c.project_id,'')='' AND coalesce(vr.source_project_id,'')=''
  AND vr.vulnerability_id IN findings
),
chats AS (
 SELECT id FROM direct_chats UNION SELECT id FROM retest_chats
)
INSERT INTO project_delete_scope(kind,id)
SELECT 'project', ?1
UNION ALL SELECT 'conversation', id FROM chats
UNION ALL SELECT 'vulnerability', id FROM findings
UNION ALL SELECT 'deep_assessment', id FROM assessments
UNION ALL SELECT 'batch_task', id FROM queues
UNION ALL SELECT 'asset', id FROM assets WHERE project_id=?1
UNION ALL SELECT 'webshell', id FROM webshell_connections WHERE project_id=?1
UNION ALL SELECT 'c2_listener', id FROM c2_listeners WHERE project_id=?1
UNION ALL SELECT 'asm_task', id FROM asm_tasks WHERE project_id=?1 OR (project_id='' AND conversation_id IN chats)
UNION ALL SELECT 'workflow_run', id FROM workflow_runs WHERE project_id=?1 OR (coalesce(project_id,'')='' AND conversation_id IN chats)
UNION ALL SELECT 'vulnerability_case', id FROM vulnerability_cases WHERE project_id=?1 OR (project_id='' AND assessment_id IN assessments)
`

// Foreign keys handle messages, project memory, assessment evidence, attachments
// and the children of queues and assets. The remaining associations lack cascades.
const purgeProjectRecords = `
INSERT INTO project_delete_scope(kind,id)
 SELECT 'refresh_asset',assets.id FROM assets WHERE id NOT IN (SELECT id FROM project_delete_scope WHERE kind='asset') AND (
 last_scan_conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation')
 OR last_scan_queue_id IN (SELECT id FROM project_delete_scope WHERE kind='batch_task')
 OR last_scan_task_id IN (SELECT id FROM project_delete_scope WHERE kind='asm_task')
 OR EXISTS(SELECT 1 FROM vulnerabilities v WHERE v.id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability') AND ` + assetVulnerabilityMatchExpr + `));
UPDATE assets SET last_scan_conversation_id='' WHERE last_scan_conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
UPDATE assets SET last_scan_task_id='' WHERE last_scan_task_id IN (
 SELECT id FROM project_delete_scope WHERE kind='asm_task' UNION SELECT id FROM batch_tasks WHERE queue_id IN (SELECT id FROM project_delete_scope WHERE kind='batch_task'));
UPDATE assets SET last_scan_queue_id='' WHERE last_scan_queue_id IN (SELECT id FROM project_delete_scope WHERE kind='batch_task');
DELETE FROM rbac_resource_assignments WHERE (resource_type, resource_id) IN (SELECT kind,id FROM project_delete_scope);
UPDATE project_facts SET related_vulnerability_id=NULL WHERE related_vulnerability_id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability');
DELETE FROM vulnerability_case_events WHERE case_id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability_case');
DELETE FROM vulnerability_cases WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability_case');
DELETE FROM vulnerability_retests WHERE vulnerability_id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability');
DELETE FROM vulnerabilities WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability');
DELETE FROM vulnerability_assessment_sources WHERE assessment_id IN (SELECT id FROM project_delete_scope WHERE kind='deep_assessment');
DELETE FROM deep_assessments WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='deep_assessment');
DELETE FROM workflow_runs WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='workflow_run');
DELETE FROM batch_task_queues WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='batch_task');
UPDATE batch_tasks SET conversation_id=NULL WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM asm_tasks WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='asm_task');
DELETE FROM assets WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='asset');
UPDATE conversations SET webshell_connection_id=NULL WHERE webshell_connection_id IN (SELECT id FROM project_delete_scope WHERE kind='webshell');
DELETE FROM webshell_connections WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='webshell');
DELETE FROM c2_events WHERE session_id IN (SELECT id FROM c2_sessions WHERE listener_id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener'))
 OR task_id IN (SELECT id FROM c2_tasks WHERE session_id IN (SELECT id FROM c2_sessions WHERE listener_id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener')))
 OR (json_valid(data_json) AND json_extract(data_json, '$.listener_id') IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener'));
UPDATE c2_tasks SET conversation_id=NULL WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM c2_payload_artifacts WHERE listener_id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener');
DELETE FROM c2_listeners WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener');
DELETE FROM knowledge_retrieval_logs WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM agent_async_runs WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM hitl_conversation_configs WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM hitl_interrupts WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM asm_agent_continuations WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM tool_executions WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM conversations WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='conversation');
DELETE FROM asset_suppressions WHERE scope_project_id IN (SELECT id FROM project_delete_scope WHERE kind='project');
DELETE FROM projects WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='project');
UPDATE assets SET vulnerability_count=` + assetVulnerabilityCountExpr + `, risk_score=` + assetRiskScoreQueryExpr + `, risk_level=` + assetRiskLevelQueryExpr + `
 WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='refresh_asset');
DROP TABLE temp.project_delete_scope;
`

func (db *DB) DeleteProject(id string) error {
	_, err := db.DeleteProjectRecords(id, nil)
	if err != nil {
		return err
	}
	return db.FinishProjectDeletion(id)
}

// DeleteProjectRecords commits the relational cascade and its file cleanup
// manifest together. Callers may evict runtime state before removing the files.
func (db *DB) DeleteProjectRecords(id string, chatBusy func(string) bool) ([]string, error) {
	return db.DeleteProjectRecordsWithOptions(id, ProjectDeleteOptions{ChatBusy: chatBusy})
}

func (db *DB) DeleteProjectRecordsWithOptions(id string, opts ProjectDeleteOptions) ([]string, error) {
	if err := validateDeletionSegment(id); err != nil {
		if _, lookupErr := db.GetProject(id); errors.Is(lookupErr, ErrProjectNotFound) {
			return nil, ErrProjectNotFound
		}
		return nil, err
	}
	// Pre-scan top-level upload date directories outside the global SQLite IMMEDIATE
	// write lock so large chat_uploads trees do not stall unrelated writes.
	uploadDates, err := db.listChatUploadDates()
	if err != nil {
		return nil, err
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var ownerUserID string
	if err := tx.QueryRow(`SELECT COALESCE(owner_user_id, '') FROM projects WHERE id=?`, id).Scan(&ownerUserID); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectNotFound
	} else if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`CREATE TEMP TABLE project_delete_scope(kind TEXT, id TEXT, PRIMARY KEY(kind,id)) WITHOUT ROWID`); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(collectProjectDeletionScope, id); err != nil {
		return nil, err
	}
	if err := verifyProjectDeletionAccess(tx, ownerUserID, opts.Access); err != nil {
		return nil, err
	}
	var busy string
	if err := tx.QueryRow(`SELECT CASE
		WHEN EXISTS(SELECT 1 FROM deep_assessments WHERE project_id=?1 AND status IN ('running','pausing','cancelling','recovering','waiting_retry','waiting_progress')) THEN 'Deep assessment'
		WHEN EXISTS(SELECT 1 FROM batch_task_queues WHERE project_id=?1 AND status='running') THEN 'Batch task'
		WHEN EXISTS(SELECT 1 FROM asm_tasks WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='asm_task') AND status IN ('running','submitted','queued')) THEN 'ASM task'
		WHEN EXISTS(SELECT 1 FROM workflow_runs WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='workflow_run') AND status IN ('running','awaiting_hitl')) THEN 'Workflow'
		WHEN ?2 = 0 AND EXISTS(SELECT 1 FROM c2_listeners WHERE project_id=?1 AND status='running') THEN 'C2 listener'
		ELSE '' END`, id, boolToInt(opts.C2RuntimeAttached)).Scan(&busy); err != nil {
		return nil, err
	}
	if busy != "" {
		return nil, fmt.Errorf("%w（%s）", ErrProjectBusy, busy)
	}
	if opts.AssessmentBusy != nil {
		assessments, err := deletionIDs(tx, `SELECT id FROM project_delete_scope WHERE kind='deep_assessment'`)
		if err != nil {
			return nil, err
		}
		for _, assessmentID := range assessments {
			if opts.AssessmentBusy(assessmentID) {
				return nil, fmt.Errorf("%w (deep assessment)", ErrProjectBusy)
			}
		}
	}
	if opts.C2RuntimeAttached && opts.C2ListenerBusy != nil {
		listeners, err := deletionIDs(tx, `SELECT id FROM project_delete_scope WHERE kind='c2_listener'`)
		if err != nil {
			return nil, err
		}
		for _, listenerID := range listeners {
			if opts.C2ListenerBusy(listenerID) {
				return nil, fmt.Errorf("%w (C2 listener)", ErrProjectBusy)
			}
		}
	}
	chats, err := deletionIDs(tx, `SELECT id FROM project_delete_scope WHERE kind='conversation'`)
	if err != nil {
		return nil, err
	}
	for _, chat := range chats {
		if opts.ChatBusy != nil && opts.ChatBusy(chat) {
			return nil, fmt.Errorf("%w (conversation)", ErrProjectBusy)
		}
	}
	if err := db.queueProjectFiles(tx, id, chats, uploadDates); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(purgeProjectRecords); err != nil {
		return nil, fmt.Errorf("failed to delete project-related records: %w", err)
	}
	return chats, tx.Commit()
}

func verifyProjectDeletionAccess(tx *sql.Tx, projectOwner string, access ProjectDeleteAccess) error {
	if !access.Enforce || access.Scope == RBACScopeAll {
		return nil
	}
	userID := strings.TrimSpace(access.UserID)
	if userID == "" || strings.TrimSpace(projectOwner) != userID {
		return ErrProjectForbidden
	}
	var foreignOwned int
	if err := tx.QueryRow(`SELECT CASE
		WHEN EXISTS(SELECT 1 FROM conversations WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='conversation') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM vulnerabilities WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='vulnerability') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM deep_assessments WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='deep_assessment') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM batch_task_queues WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='batch_task') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM assets WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='asset') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM webshell_connections WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='webshell') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM c2_listeners WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		WHEN EXISTS(SELECT 1 FROM asm_tasks WHERE id IN (SELECT id FROM project_delete_scope WHERE kind='asm_task') AND COALESCE(owner_user_id,'') NOT IN ('', ?1)) THEN 1
		ELSE 0 END`, userID).Scan(&foreignOwned); err != nil {
		return err
	}
	if foreignOwned != 0 {
		return ErrProjectForbidden
	}
	if access.HasPermission == nil {
		return ErrProjectForbidden
	}
	kindPermissions := []struct {
		kind string
		perm string
	}{
		{"conversation", "chat:delete"},
		{"vulnerability", "vulnerability:delete"},
		{"deep_assessment", "assessments:delete"},
		{"batch_task", "tasks:delete"},
		{"asset", "asset:delete"},
		{"webshell", "webshell:delete"},
		{"c2_listener", "c2:delete"},
	}
	for _, item := range kindPermissions {
		var present int
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM project_delete_scope WHERE kind=?)`, item.kind).Scan(&present); err != nil {
			return err
		}
		if present != 0 && !access.HasPermission(item.perm) {
			return ErrProjectForbidden
		}
	}
	return nil
}

func deletionIDs(q schemaQuerier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
