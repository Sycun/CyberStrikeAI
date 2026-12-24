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
	"slices"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"go.uber.org/zap"
)

var ErrProjectCleanupPending = errors.New("项目记录已删除，服务器将重试文件清理")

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

func validCleanupRoot(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsRune(path, 0)
}

// 数据库存储斜杠路径，旧清单和 filepath.Join 产生本机路径。
// 先校验再转换，不能用 Clean 将无效路径改写成另一个文件。
func (entry deletionRoot) localizePaths() error {
	if !validCleanupRoot(entry.Root) {
		return fmt.Errorf("invalid project cleanup root %q", entry.Root)
	}
	for _, paths := range [][]string{entry.Directories, entry.Files} {
		for i, name := range paths {
			slash := filepath.ToSlash(name)
			local, err := filepath.Localize(slash)
			if err != nil || local == "." || strings.ContainsAny(slash, "\\\x00") || (len(slash) > 1 && slash[1] == ':') {
				return fmt.Errorf("invalid project cleanup path %q", name)
			}
			paths[i] = local
		}
	}
	return nil
}

func (plan *projectCleanup) add(root string, directories, files []string) error {
	if root == "" || len(directories)+len(files) == 0 {
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	entry := deletionRoot{Root: abs, Directories: slices.Clone(directories), Files: slices.Clone(files)}
	if err := entry.localizePaths(); err != nil {
		return err
	}
	plan.Roots = append(plan.Roots, entry)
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
func (entry *deletionRoot) remove() error {
	root, err := os.OpenRoot(entry.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	for _, group := range []struct {
		paths  *[]string
		remove func(string) error
	}{
		{&entry.Files, root.Remove}, {&entry.Directories, root.RemoveAll},
	} {
		for len(*group.paths) > 0 {
			path := (*group.paths)[0]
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
			// Even a missing path may later be reused by a different record.
			*group.paths = (*group.paths)[1:]
		}
	}
	return nil
}

// SQLite 的 Windows 盘符必须在 file URI 的路径部分，例如 file:///C:/data/kb.db。
func knowledgeCleanupDSN(name string) string {
	path := filepath.ToSlash(name)
	if len(path) >= 3 && path[1:3] == ":/" {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_busy_timeout=5000"}
	return u.String()
}

// run consumes only completed entries. On failure the remaining manifest can
// be persisted without replaying paths that may already have changed owners.
func (plan *projectCleanup) run() error {
	// 重启后可能读取旧版本写入的清单。先校验全部路径，再处理任何文件。
	if plan.KnowledgeDB != "" && !validCleanupRoot(plan.KnowledgeDB) {
		return fmt.Errorf("invalid knowledge cleanup path %q", plan.KnowledgeDB)
	}
	for _, entry := range plan.Roots {
		if err := entry.localizePaths(); err != nil {
			return err
		}
	}
	for len(plan.Roots) > 0 {
		if err := plan.Roots[0].remove(); err != nil {
			return err
		}
		plan.Roots = plan.Roots[1:]
	}
	if plan.KnowledgeDB == "" {
		return nil
	}
	if _, err := os.Stat(plan.KnowledgeDB); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	conn, err := sql.Open("sqlite3", knowledgeCleanupDSN(plan.KnowledgeDB))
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
		before := plan.remainingPaths()
		err = plan.run()
		if err == nil {
			err = checkCleanupUpdate(db.Exec("DELETE FROM project_deletion_cleanup WHERE project_id=? AND manifest=?", id, raw))
			// If removing the queue row failed, an empty plan is safe to retry.
			plan = projectCleanup{}
		}
		if err != nil && plan.remainingPaths() < before {
			err = errors.Join(err, db.saveRemainingCleanup(id, raw, plan))
		}
	}
	if err != nil {
		db.logger.Warn("项目清理待重试", zap.String("projectId", id), zap.Error(err))
		return fmt.Errorf("%w: %v", ErrProjectCleanupPending, err)
	}
	return nil
}

func (plan projectCleanup) remainingPaths() int {
	count := len(plan.Roots)
	for _, entry := range plan.Roots {
		count += len(entry.Files) + len(entry.Directories)
	}
	if plan.KnowledgeDB != "" {
		count++
	}
	return count
}

func (db *DB) saveRemainingCleanup(id, previous string, plan projectCleanup) error {
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	return checkCleanupUpdate(db.Exec("UPDATE project_deletion_cleanup SET manifest=? WHERE project_id=? AND manifest=?", string(data), id, previous))
}

func checkCleanupUpdate(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return errors.New("项目清理清单已变更")
	}
	return nil
}

func (db *DB) retryProjectDeletions() error {
	ids, err := deletionIDs(db.DB, "SELECT project_id FROM project_deletion_cleanup")
	if err != nil {
		db.logger.Warn("读取待清理项目失败", zap.Error(err))
		return err
	}
	var failures []error
	for _, id := range ids {
		if err := db.FinishProjectDeletion(id); err != nil {
			failures = append(failures, fmt.Errorf("project %q: %w", id, err))
		}
	}
	return errors.Join(failures...)
}
