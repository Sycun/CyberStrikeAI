package backup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"cyberstrike-ai/internal/config"
)

type restoreMove struct {
	Dest    string `json:"destination"`
	Old     string `json:"previous"`
	Existed bool   `json:"existed"`
}

func journalPath(configPath string) string { return configPath + ".restore-journal.json" }
func saveJournal(configPath string, moves []restoreMove) error {
	data, e := json.Marshal(moves)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(configPath), ".restore-journal-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if _, e = tmp.Write(data); e != nil {
		tmp.Close()
		return e
	}
	if e = tmp.Sync(); e != nil {
		tmp.Close()
		return e
	}
	if e = tmp.Close(); e != nil {
		return e
	}
	return os.Rename(tmp.Name(), journalPath(configPath))
}
func destinationRoot(cfg *config.Config, configPath, dest string) (string, string, error) {
	dest, _ = filepath.Abs(dest)
	cp, _ := filepath.Abs(configPath)
	if dest == cp {
		return filepath.Dir(cp), filepath.Base(cp), nil
	}
	for _, file := range extraFiles(cfg) {
		if dest == file || dest == file+"-wal" || dest == file+"-shm" {
			return filepath.Dir(file), filepath.Base(dest), nil
		}
	}
	longest := ""
	relative := ""
	for _, root := range Roots(cfg, configPath) {
		rel, e := filepath.Rel(root, dest)
		if e == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && len(root) > len(longest) {
			longest = root
			relative = rel
		}
	}
	if longest == "" {
		return "", "", errors.New("恢复路径超出目标存储区")
	}
	return longest, relative, nil
}

// RecoverInterrupted runs before any SQLite connection with the instance lock
// held. Root handles prevent symlink races from escaping configured stores.
func RecoverInterrupted(cfg *config.Config, configPath string) error {
	raw, e := os.ReadFile(journalPath(configPath))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var moves []restoreMove
	if e = json.Unmarshal(raw, &moves); e != nil {
		return e
	}
	// Preflight the whole journal. A missing original must stop startup
	// before any other files are replaced or the journal is discarded.
	targets := make([]restoreTarget, len(moves))
	for i, move := range moves {
		target, err := checkRestoreTarget(cfg, configPath, move)
		if err != nil {
			return err
		}
		targets[i] = target
	}
	for i := len(targets) - 1; i >= 0; i-- {
		if err := targets[i].rollback(); err != nil {
			return err
		}
	}
	return os.Remove(journalPath(configPath))
}

type restoreTarget struct {
	root, destination, previous string
	existed                     bool
}

func checkRestoreTarget(cfg *config.Config, configPath string, move restoreMove) (restoreTarget, error) {
	var target restoreTarget
	rootPath, relative, err := destinationRoot(cfg, configPath, move.Dest)
	if err != nil {
		return target, err
	}
	old, err := filepath.Rel(rootPath, move.Old)
	if err != nil || !strings.HasPrefix(old, ".restore-previous-") || !strings.Contains(old, string(filepath.Separator)) || !filepath.IsLocal(old) || old == relative {
		return target, errors.New("恢复日志路径校验失败")
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return target, err
	}
	defer root.Close()
	target = restoreTarget{rootPath, relative, old, move.Existed}
	if _, err := target.hasOriginal(root); err != nil {
		return target, err
	}
	return target, nil
}

// A move is journaled before touching the original. The old name can be
// absent both before the first move and after an earlier successful retry.
func (t restoreTarget) hasOriginal(root *os.Root) (bool, error) {
	dest, err := root.Lstat(t.destination)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if dest != nil && !dest.Mode().IsRegular() {
		return false, errors.New("恢复目标不是普通文件")
	}
	if !t.existed {
		return false, nil
	}
	prev, err := root.Lstat(t.previous)
	if os.IsNotExist(err) {
		if dest == nil {
			return false, errors.New("原文件与回退副本均缺失，已保留恢复日志")
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !prev.Mode().IsRegular() {
		return false, errors.New("回退副本不是普通文件")
	}
	return true, nil
}

func (t restoreTarget) rollback() error {
	root, err := os.OpenRoot(t.root)
	if err != nil {
		return err
	}
	defer root.Close()
	hasOriginal, err := t.hasOriginal(root)
	if err != nil {
		return err
	}
	temp := filepath.Join(filepath.Dir(t.destination), ".restore-new-"+filepath.Base(t.previous))
	if err := root.Remove(temp); err != nil && !os.IsNotExist(err) {
		return err
	}
	if t.existed && !hasOriginal {
		return nil
	}
	if err := root.Remove(t.destination); err != nil && !os.IsNotExist(err) {
		return err
	}
	if hasOriginal {
		return root.Rename(t.previous, t.destination)
	}
	return nil
}
