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
		return "", "", errors.New("restore path is outside the target storage area")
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
	for i := len(moves) - 1; i >= 0; i-- {
		m := moves[i]
		rootPath, relative, e := destinationRoot(cfg, configPath, m.Dest)
		if e != nil {
			return e
		}
		oldRelative, e := filepath.Rel(rootPath, m.Old)
		if e != nil || !strings.HasPrefix(oldRelative, ".restore-previous-") || !strings.Contains(oldRelative, string(filepath.Separator)) || strings.Contains(oldRelative, ".."+string(filepath.Separator)) {
			return errors.New("restore journal path validation failed")
		}
		root, e := os.OpenRoot(rootPath)
		if e != nil {
			return e
		}
		_ = root.Remove(filepath.Join(filepath.Dir(relative), ".restore-new-"+filepath.Base(m.Old)))
		if m.Existed {
			if _, e := root.Lstat(oldRelative); os.IsNotExist(e) {
				root.Close()
				continue
			} else if e != nil {
				root.Close()
				return e
			}
			if e = root.Remove(relative); e != nil && !os.IsNotExist(e) {
				root.Close()
				return e
			}
			e = root.Rename(oldRelative, relative)
		} else {
			e = root.Remove(relative)
			if os.IsNotExist(e) {
				e = nil
			}
		}
		root.Close()
		if e != nil {
			return e
		}
	}
	return os.Remove(journalPath(configPath))
}
