package handler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// configFileMu serializes complete read-modify-write transactions across
// handlers that share config.yaml. Per-handler locks cannot prevent lost
// updates when another settings page saves a different YAML section.
var configFileMu sync.Mutex

var errSettingsConflict = errors.New("配置已被修改，请刷新后重新保存")

// Callers hold configFileMu from opening a settings file to publishing it.
// Keep the original bytes for the backup and to detect outside edits.
type settingsFile struct {
	path     string
	doc      *yaml.Node
	original []byte
	info     os.FileInfo
}

func parseSettings(data []byte) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
		return newEmptyYAMLDocument(), nil
	} else if err != nil {
		return nil, errors.New("配置文件不是有效的 YAML")
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || !errors.Is(dec.Decode(&yaml.Node{}), io.EOF) {
		return nil, errors.New("配置文件必须为单个 YAML 映射")
	}
	return &doc, nil
}

func openSettingsFile(path string) (*settingsFile, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("配置路径必须指向普通文件")
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, err
	}
	doc, err := parseSettings(data)
	if err != nil {
		return nil, err
	}
	return &settingsFile{path: resolved, doc: doc, original: data, info: info}, nil
}

// replaceSettings writes only to a private, same-directory temporary file.
// The caller can reject the fully written file before the atomic rename.
func replaceSettings(path string, data []byte, mode os.FileMode, check func([]byte) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".settings-*.yaml")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	written, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(written, data) {
		return io.ErrShortWrite
	}
	if check != nil {
		if err := check(written); err != nil {
			return err
		}
	}
	if err := os.Chmod(name, mode.Perm()); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (f *settingsFile) save(backup bool, verify func(*yaml.Node) error) error {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(f.doc); err != nil {
		return fmt.Errorf("编码配置文件失败: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	return replaceSettings(f.path, buf.Bytes(), f.info.Mode(), func(staged []byte) error {
		doc, err := parseSettings(staged)
		if err != nil {
			return err
		}
		if verify != nil {
			if err := verify(doc); err != nil {
				return err
			}
		}
		if backup {
			if err := f.checkOriginal(); err != nil {
				return err
			}
			if err := replaceSettings(f.path+".backup", f.original, 0600, nil); err != nil {
				return fmt.Errorf("创建配置备份失败: %w", err)
			}
		}
		return f.checkOriginal()
	})
}

func saveConfigSection(path, key string, value any) error {
	configFileMu.Lock()
	defer configFileMu.Unlock()
	f, err := openSettingsFile(path)
	if err != nil {
		return err
	}
	if err := ensureMap(f.doc.Content[0], key).Encode(value); err != nil {
		return err
	}
	return f.save(false, nil)
}

func (f *settingsFile) checkOriginal() error {
	current, err := os.Stat(f.path)
	if err != nil {
		return err
	}
	if !os.SameFile(f.info, current) || f.info.Mode() != current.Mode() {
		return errSettingsConflict
	}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, f.original) {
		return errSettingsConflict
	}
	return nil
}
