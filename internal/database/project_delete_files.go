package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"go.uber.org/zap"
)

var ErrProjectCleanupPending = errors.New("project records deleted; the server will retry file cleanup")

type deletionRoot struct {
	Root        string
	Directories []string
	Files       []string
}

type projectCleanup struct {
	Roots       []deletionRoot
	KnowledgeDB string
	Chats       []string
}

func validateDeletionSegment(id string) error {
	if !filepath.IsLocal(id) || id == "." || strings.ContainsAny(id, `/\`) || sanitizeConversationPathSegment(id) != id {
		return fmt.Errorf("invalid project cleanup identifier %q", id)
	}
	return nil
}

func (plan *projectCleanup) add(root string, directories, files []string) error {
	if root == "" || len(directories)+len(files) == 0 {
		return nil
	}
	for _, paths := range [][]string{directories, files} {
		for _, path := range paths {
			if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path {
				return fmt.Errorf("invalid project cleanup path %q", path)
			}
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	plan.Roots = append(plan.Roots, deletionRoot{abs, directories, files})
	return nil
}

func (db *DB) queueProjectFiles(tx *sql.Tx, id string, chats, uploadDates []string) error {
	var plan projectCleanup
	scopes := []string{filepath.Join("projects", id)}
	var sessionKeys []string
	for _, chat := range chats {
		if err := validateDeletionSegment(chat); err != nil {
			return err
		}
		// A conversation may have acquired a project after its workspace was created.
		scopes = append(scopes, filepath.Join("conversations", chat))
		sessionKeys = append(sessionKeys, agentruntime.ConversationStorageKey(chat))
	}
	for _, root := range []string{db.agentWorkspaceBaseDir(), db.agentReductionBaseDir()} {
		if err := plan.add(root, scopes, nil); err != nil {
			return err
		}
	}
	for _, root := range []string{db.conversationArtifactsDir, db.agentPlantaskBaseDir, db.agentCheckpointBaseDir} {
		if err := plan.add(root, chats, nil); err != nil {
			return err
		}
	}
	piRoots, err := deletionIDs(tx, "SELECT path FROM pi_session_roots")
	if err != nil {
		return err
	}
	for _, root := range piRoots {
		if err := plan.add(root, sessionKeys, nil); err != nil {
			return err
		}
	}
	if db.chatUploadsDir != "" && len(chats) != 0 {
		files, err := deletionIDs(tx, `SELECT relative_path FROM chat_upload_artifacts WHERE conversation_id IN (SELECT id FROM project_delete_scope WHERE kind='conversation')`)
		if err != nil {
			return err
		}
		dirs, err := db.legacyProjectUploadDirs(tx, chats, uploadDates)
		if err != nil {
			return err
		}
		if err := plan.add(db.chatUploadsDir, dirs, files); err != nil {
			return err
		}
	}
	asmTasks, err := deletionIDs(tx, `SELECT id FROM project_delete_scope WHERE kind='asm_task'`)
	if err != nil {
		return err
	}
	for _, task := range asmTasks {
		if err := validateDeletionSegment(task); err != nil {
			return err
		}
	}
	if db.dbPath != "" && db.dbPath != ":memory:" {
		if err := plan.add(filepath.Join(filepath.Dir(db.dbPath), "asm_screenshots"), asmTasks, nil); err != nil {
			return err
		}
	}
	workflowRuns, err := deletionIDs(tx, `SELECT id FROM project_delete_scope WHERE kind='workflow_run'`)
	if err != nil {
		return err
	}
	var ckptFiles []string
	for _, runID := range workflowRuns {
		if err := validateDeletionSegment(runID); err != nil {
			return err
		}
		ckptFiles = append(ckptFiles, runID+".ckpt", runID+".ckpt.tmp")
	}
	workflowCkptDir := db.projectWorkflowCkptDir
	if workflowCkptDir == "" && db.dbPath != "" && db.dbPath != ":memory:" {
		workflowCkptDir = filepath.Join(filepath.Dir(db.dbPath), "workflow-checkpoints")
	}
	if err := plan.add(workflowCkptDir, nil, ckptFiles); err != nil {
		return err
	}
	if err := plan.addListenerFiles(tx, db.projectC2Root); err != nil {
		return err
	}
	if db.projectKnowledgeDB != "" && len(chats) > 0 {
		plan.KnowledgeDB, err = filepath.Abs(db.projectKnowledgeDB)
		if err != nil {
			return err
		}
		plan.Chats = chats
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO project_deletion_cleanup(project_id,manifest) VALUES(?,?)", id, string(raw))
	return err
}

func (plan *projectCleanup) addListenerFiles(tx *sql.Tx, root string) error {
	if root == "" {
		return nil
	}
	const ownedSessions = `SELECT id FROM c2_sessions WHERE listener_id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener')`
	payloads, err := deletionIDs(tx, `SELECT filename FROM c2_payload_artifacts WHERE listener_id IN (SELECT id FROM project_delete_scope WHERE kind='c2_listener')`)
	if err != nil {
		return err
	}
	files := []string{}
	for _, name := range payloads {
		if err := validateDeletionSegment(name); err != nil {
			return err
		}
		files = append(files, filepath.Join("payloads", name))
	}
	// Use writer-generated file/task IDs, never an arbitrary stored local path.
	downstream, err := deletionIDs(tx, `SELECT id FROM c2_files WHERE direction='upload' AND session_id IN (`+ownedSessions+`)`)
	if err != nil {
		return err
	}
	for _, key := range downstream {
		if err := validateDeletionSegment(key); err != nil {
			return err
		}
		files = append(files, filepath.Join("downstream", key+".bin"))
	}
	rows, err := tx.Query(`SELECT id,coalesce(result_blob_path,'') FROM c2_tasks WHERE session_id IN (` + ownedSessions + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, path string
		if err := rows.Scan(&key, &path); err != nil {
			return err
		}
		if err := validateDeletionSegment(key); err != nil {
			return err
		}
		files = append(files, filepath.Join("uploads", key+".bin"))
		if name := filepath.Base(path); path != "" && strings.HasPrefix(name, key+".") {
			files = append(files, filepath.Join("results", name))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return plan.add(root, nil, files)
}

func (db *DB) listChatUploadDates() ([]string, error) {
	if db.chatUploadsDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(db.chatUploadsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := time.Parse(time.DateOnly, entry.Name()); err != nil {
			continue
		}
		dates = append(dates, entry.Name())
	}
	return dates, nil
}

// Indexed files may have been moved anywhere under chat_uploads. The historical
// date/chat folders also contain unindexed files. Preserve registered files belonging to other
// conversations, including their ancestor directories.
func (db *DB) legacyProjectUploadDirs(tx *sql.Tx, chats, uploadDates []string) ([]string, error) {
	if len(chats) == 0 || len(uploadDates) == 0 {
		return nil, nil
	}
	var dirs []string
	for _, dateName := range uploadDates {
		for _, chat := range chats {
			dir := filepath.Join(dateName, chat)
			if _, err := os.Lstat(filepath.Join(db.chatUploadsDir, dir)); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, err
			}
			others, err := deletionIDs(tx, `SELECT relative_path FROM chat_upload_artifacts
				WHERE relative_path LIKE ? ESCAPE '\' AND conversation_id NOT IN
				(SELECT id FROM project_delete_scope WHERE kind='conversation')`, escapeLikePrefix(filepath.ToSlash(dir)+"/")+"%")
			if err != nil {
				return nil, err
			}
			if len(others) == 0 {
				dirs = append(dirs, dir)
				continue
			}
			keep := map[string]bool{dir: true}
			for _, file := range others {
				for path := filepath.Clean(file); strings.HasPrefix(path, dir+string(filepath.Separator)); path = filepath.Dir(path) {
					keep[path] = true
				}
			}
			err = fs.WalkDir(os.DirFS(db.chatUploadsDir), filepath.ToSlash(dir), func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if keep[filepath.FromSlash(path)] {
					return nil
				}
				dirs = append(dirs, filepath.FromSlash(path))
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return dirs, nil
}

// Remove only children of configured roots. A symlink at the leaf is unlinked,
// and a symlink in a parent must never redirect deletion into a sibling project.
func (entry deletionRoot) remove() error {
	root, err := os.OpenRoot(entry.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	for _, group := range []struct {
		paths  []string
		remove func(string) error
	}{
		{entry.Files, root.Remove}, {entry.Directories, root.RemoveAll},
	} {
		for _, path := range group.paths {
			for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
				info, err := root.Lstat(dir)
				if errors.Is(err, os.ErrNotExist) {
					break
				}
				if err != nil {
					return err
				}
				if info.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("refusing cleanup through symlink %s", dir)
				}
			}
			if err := group.remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (plan projectCleanup) run() error {
	for _, entry := range plan.Roots {
		if err := entry.remove(); err != nil {
			return err
		}
	}
	if plan.KnowledgeDB == "" {
		return nil
	}
	if _, err := os.Stat(plan.KnowledgeDB); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: plan.KnowledgeDB, RawQuery: "mode=rw&_busy_timeout=5000"}
	conn, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return err
	}
	defer conn.Close()
	var hasLogs int
	if err := conn.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='knowledge_retrieval_logs'").Scan(&hasLogs); err != nil {
		return err
	}
	if hasLogs == 0 {
		return nil
	}
	chats, err := json.Marshal(plan.Chats)
	if err != nil {
		return err
	}
	_, err = conn.Exec("DELETE FROM knowledge_retrieval_logs WHERE conversation_id IN (SELECT value FROM json_each(?))", string(chats))
	return err
}

func (db *DB) FinishProjectDeletion(id string) error {
	db.projectCleanupMu.Lock()
	defer db.projectCleanupMu.Unlock()
	var raw string
	err := db.QueryRow("SELECT manifest FROM project_deletion_cleanup WHERE project_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var plan projectCleanup
	if err == nil {
		err = json.Unmarshal([]byte(raw), &plan)
	}
	if err == nil {
		err = plan.run()
	}
	if err == nil {
		_, err = db.Exec("DELETE FROM project_deletion_cleanup WHERE project_id=?", id)
	}
	if err != nil {
		db.logger.Warn("project cleanup pending retry", zap.String("projectId", id), zap.Error(err))
		return fmt.Errorf("%w: %v", ErrProjectCleanupPending, err)
	}
	return nil
}

func (db *DB) retryProjectDeletions() {
	ids, err := deletionIDs(db.DB, "SELECT project_id FROM project_deletion_cleanup")
	if err != nil {
		db.logger.Warn("failed to read project pending cleanup", zap.Error(err))
		return
	}
	for _, id := range ids {
		_ = db.FinishProjectDeletion(id)
	}
}
