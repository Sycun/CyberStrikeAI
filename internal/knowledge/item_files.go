package knowledge

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// A row owns a reference. Only the last reference may remove the document.
func (m *Manager) CreateItem(category, title, content string) (*KnowledgeItem, error) {
	now := time.Now()
	item := &KnowledgeItem{ID: uuid.NewString(), Category: category, Title: title, Content: content, CreatedAt: now, UpdatedAt: now}
	if err := m.changeDocument("", item); err != nil {
		return nil, err
	}
	return item, nil
}

func (m *Manager) UpdateItem(id, category, title, content string) (*KnowledgeItem, error) {
	if id == "" {
		return nil, errors.New("知识项不存在")
	}
	item := &KnowledgeItem{ID: id, Category: category, Title: title, Content: content, UpdatedAt: time.Now()}
	if err := m.changeDocument(id, item); err != nil {
		return nil, err
	}
	return item, nil
}

func (m *Manager) DeleteItem(id string) error {
	if id == "" {
		return errors.New("知识项不存在")
	}
	return m.changeDocument(id, nil)
}

// changeDocument resolves ownership in one transaction. Perform all database
// statements before touching files, then compensate for a failed commit.
func (m *Manager) changeDocument(id string, next *KnowledgeItem) error {
	m.filesMu.Lock()
	defer m.filesMu.Unlock()
	if strings.TrimSpace(m.basePath) == "" {
		return errors.New("知识库路径未配置")
	}
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var oldPath string
	var previous sql.NullString
	if id != "" {
		var created time.Time
		err = tx.QueryRow("SELECT file_path, content, created_at FROM knowledge_base_items WHERE id = ?", id).Scan(&oldPath, &previous, &created)
		if err != nil {
			return fmt.Errorf("查询知识项失败: %w", err)
		}
		if next != nil {
			next.CreatedAt = created
		}
	}
	if next != nil {
		next.FilePath = filepath.Join(m.basePath, next.Category, next.Title+".md")
	}
	var result sql.Result
	switch {
	case next == nil:
		result, err = tx.Exec("DELETE FROM knowledge_base_items WHERE id = ?", id)
	case id == "":
		result, err = tx.Exec(`INSERT INTO knowledge_base_items(id,category,title,file_path,content,created_at,updated_at)
            VALUES (?,?,?,?,?,?,?)`, next.ID, next.Category, next.Title, next.FilePath, next.Content, next.CreatedAt, next.UpdatedAt)
	default:
		result, err = tx.Exec(`UPDATE knowledge_base_items SET category=?,title=?,file_path=?,content=?,updated_at=? WHERE id=?`,
			next.Category, next.Title, next.FilePath, next.Content, next.UpdatedAt, id)
	}
	if err != nil {
		return fmt.Errorf("保存知识项失败: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("知识项未保存，已保留原文件")
	}
	if id != "" && next != nil {
		if _, err := tx.Exec("DELETE FROM knowledge_embeddings WHERE item_id = ?", id); err != nil {
			return fmt.Errorf("清理过期记录失败: %w", err)
		}
	}
	var old, newName string
	if oldPath != "" {
		old, err = m.documentName(oldPath)
		if err != nil {
			return err
		}
	}
	if next != nil {
		newName, err = m.documentName(next.FilePath)
		if err != nil {
			return err
		}
	}
	if next != nil {
		if err := os.MkdirAll(m.basePath, 0755); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(m.basePath)
	if err != nil {
		if os.IsNotExist(err) && next == nil {
			return tx.Commit()
		}
		return err
	}
	defer root.Close()
	// On a case-insensitive filesystem, or through an older directory
	// alias, two distinct stored paths can refer to the same document.
	var original os.FileInfo
	if old != "" {
		original, err = root.Lstat(old)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	change := documentChange{root: root, old: old, name: newName, original: original}
	shared, err := m.checkReferences(tx, &change, next)
	if err != nil {
		return err
	}
	if shared {
		change.old = ""
	}
	if change.old == "" && next == nil {
		return tx.Commit()
	}
	if err := change.apply(next, previous); err != nil {
		return errors.Join(err, change.undo())
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(err, change.undo())
	}
	if change.saved != "" {
		if err := root.Remove(change.saved); err != nil {
			m.logger.Warn("知识项已保存，旧文件副本未清理", zap.Error(err))
		}
		// Remove only an empty former subdirectory. Never remove the configured root.
		if dir := filepath.Dir(old); dir != "." && dir != filepath.Dir(newName) {
			if info, err := root.Lstat(dir); err == nil && info.IsDir() {
				_ = root.Remove(dir)
			}
		}
	}
	return nil
}

// Keep stored paths compatible with both relative and absolute base paths.
func (m *Manager) documentName(path string) (string, error) {
	base, err := filepath.Abs(m.basePath)
	if err != nil {
		return "", err
	}
	full, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, full)
	if err != nil || !filepath.IsLocal(rel) || rel == "." || !strings.EqualFold(filepath.Ext(rel), ".md") {
		return "", errors.New("知识项文件路径无效")
	}
	return rel, nil
}

// Legacy databases may contain duplicate or differently normalized references.
func (m *Manager) checkReferences(tx *sql.Tx, change *documentChange, next *KnowledgeItem) (bool, error) {
	var omit string
	if next != nil {
		omit = next.ID
	}
	rows, err := tx.Query("SELECT file_path FROM knowledge_base_items WHERE id <> ?", omit)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	shared := false
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return false, err
		}
		other, err := m.documentName(path)
		if err != nil {
			continue
		}
		if change.name != "" && other == change.name {
			return false, errors.New("知识项文件已被其他记录引用")
		}
		if change.old != "" && other == change.old {
			shared = true
		}
		if !shared && change.original != nil {
			info, err := change.root.Stat(other)
			if err == nil && os.SameFile(info, change.original) {
				shared = true
			}
		}
	}
	return shared, rows.Err()
}

// A displaced document stays in the same directory, outside the Markdown
// scanner, until the SQLite commit succeeds. Never replace an unrelated file.
type documentChange struct {
	root              *os.Root
	old, name, saved  string
	original, created os.FileInfo
}

func (d *documentChange) apply(next *KnowledgeItem, previous sql.NullString) error {
	mode := os.FileMode(0644)
	if d.original != nil {
		if !d.original.Mode().IsRegular() {
			return errors.New("知识项不是普通文件")
		}
		// When a shared document is copied under a new name, retain its
		// original permission bits even though it must stay in place.
		mode = d.original.Mode().Perm()
	}
	if d.old != "" && d.original != nil {
		current, err := d.root.Lstat(d.old)
		if err != nil || !os.SameFile(d.original, current) {
			return errors.New("文件已更改，请先刷新知识库")
		}
		if previous.Valid {
			data, err := d.root.ReadFile(d.old)
			if err != nil {
				return err
			}
			if string(data) != previous.String {
				return errors.New("文件已更改，请先刷新知识库")
			}
		}
		backup := filepath.Join(filepath.Dir(d.old), ".previous-"+uuid.NewString())
		if err := d.root.Rename(d.old, backup); err != nil {
			return err
		}
		d.saved = backup
	}
	if next == nil {
		return nil
	}
	if err := d.root.MkdirAll(filepath.Dir(d.name), 0755); err != nil {
		return err
	}
	f, err := d.root.OpenFile(d.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("无法创建知识项文件: %w", err)
	}
	d.created, err = f.Stat()
	if err == nil {
		_, err = f.WriteString(next.Content)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (d *documentChange) undo() error {
	if d.created != nil {
		info, err := d.root.Lstat(d.name)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			if !os.SameFile(info, d.created) {
				return errors.New("文件已被替换，保留旧副本供复核")
			}
			if err := d.root.Remove(d.name); err != nil {
				return err
			}
		}
	}
	if d.saved == "" {
		return nil
	}
	if _, err := d.root.Lstat(d.old); !os.IsNotExist(err) {
		return errors.New("原路径已占用，保留旧副本供复核")
	}
	return d.root.Rename(d.saved, d.old)
}
