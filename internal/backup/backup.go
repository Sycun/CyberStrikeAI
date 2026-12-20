// Package backup exports consistent SQLite snapshots and validated file archives.
// Restore is deliberately offline, under the same database instance lock used by
// normal startup. No uploaded path is used as a destination.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cyberstrike-ai/internal/config"
	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"gopkg.in/yaml.v3"
)

const maxArchiveBytes int64 = 50 << 30
const maxFiles = 1000000

type Entry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	MainDatabase         string            `json:"main_database"`
	Roots                map[string]string `json:"roots"`
	SecretKeyFingerprint string            `json:"secret_key_fingerprint,omitempty"`
	Format               int               `json:"format"`
	Version              string            `json:"version"`
	CreatedAt            time.Time         `json:"created_at"`
	Entries              []Entry           `json:"entries"`
	Skipped              []string          `json:"skipped"`
	ExternalSecretKey    bool              `json:"external_secret_key"`
	SecretKeyExcluded    bool              `json:"secret_key_excluded,omitempty"`
	Encrypted            bool              `json:"encrypted,omitempty"`
}

func localSecretKeyPath(cfg *config.Config) string {
	db := absoluteRuntime(cfg.Database.Path, "data/conversations.db")
	return filepath.Join(filepath.Dir(db), "secret.key")
}

func isLocalSecretKeyFile(cfg *config.Config, path string) bool {
	abs, _ := filepath.Abs(path)
	if abs == localSecretKeyPath(cfg) {
		return true
	}
	dataRoot := filepath.Dir(absoluteRuntime(cfg.Database.Path, "data/conversations.db"))
	return filepath.Dir(abs) == dataRoot && filepath.Base(abs) == "secret.key"
}

func secretKeyFingerprint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

// IsEncryptedFile peeks the leading bytes of path to determine whether it is a CSAI encrypted backup.
func IsEncryptedFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var head [8]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return IsEncryptedArchive(head[:n]), nil
}

func absoluteRuntime(path, fallback string) string {
	if path == "" {
		path = fallback
	}
	p, _ := filepath.Abs(path)
	return p
}
func Roots(cfg *config.Config, configPath string) map[string]string {
	relativeConfig := func(path, fallback string) string {
		if path == "" {
			path = fallback
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(configPath), path)
		}
		return absoluteRuntime(path, "")
	}
	db := absoluteRuntime(cfg.Database.Path, "data/conversations.db")
	roots := map[string]string{"data": filepath.Dir(db), "sessions": absoluteRuntime(cfg.AgentSessionDir(), "data/pi-sessions"), "workspace": absoluteRuntime(cfg.Agent.WorkspaceRootDir, "tmp/workspace"), "knowledge": relativeConfig(cfg.Knowledge.BasePath, "knowledge_base"), "skills": relativeConfig(cfg.SkillsDir, "skills"), "roles": relativeConfig(cfg.RolesDir, "roles"), "agents": relativeConfig(cfg.AgentsDir, "agents"), "uploads": absoluteRuntime("chat_uploads", ""), "reduction": absoluteRuntime(cfg.MultiAgent.Runtime.ReductionRootDir, "tmp/reduction"), "c2": absoluteRuntime("tmp/c2", "")}
	if cfg.MultiAgent.Runtime.CheckpointDir != "" {
		roots["legacy_checkpoints"] = absoluteRuntime(cfg.MultiAgent.Runtime.CheckpointDir, "")
	}
	return roots
}
func extraFiles(cfg *config.Config) map[string]string {
	files := map[string]string{}
	if cfg.Database.KnowledgeDBPath != "" {
		path := absoluteRuntime(cfg.Database.KnowledgeDBPath, "")
		if path != absoluteRuntime(cfg.Database.Path, "data/conversations.db") {
			files["database/knowledge.db"] = path
		}
	}
	return files
}

// ExportEncrypted writes a passphrase-encrypted (AES-256-GCM + Argon2id) backup archive.
func ExportEncrypted(ctx context.Context, cfg *config.Config, configPath string, dst io.Writer, passphrase string) (Manifest, error) {
	enc, err := NewEncryptingWriter(dst, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	manifest, err := exportArchive(ctx, cfg, configPath, enc, true)
	if err != nil {
		return manifest, err
	}
	if err := enc.Close(); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func Export(ctx context.Context, cfg *config.Config, configPath string, dst io.Writer) (Manifest, error) {
	return exportArchive(ctx, cfg, configPath, dst, false)
}

func exportArchive(ctx context.Context, cfg *config.Config, configPath string, dst io.Writer, encrypted bool) (Manifest, error) {
	manifest := Manifest{
		MainDatabase:      "data/" + filepath.Base(absoluteRuntime(cfg.Database.Path, "data/conversations.db")),
		Roots:             Roots(cfg, configPath),
		Format:            1,
		Version:           cfg.Version,
		CreatedAt:         time.Now().UTC(),
		Entries:           []Entry{},
		Skipped:           []string{},
		ExternalSecretKey: strings.TrimSpace(os.Getenv("CSAI_SECRET_KEY")) != "",
		SecretKeyExcluded: true,
		Encrypted:         encrypted,
	}
	if manifest.ExternalSecretKey {
		manifest.SecretKeyFingerprint = secretKeyFingerprint(os.Getenv("CSAI_SECRET_KEY"))
	} else if rawKey, err := os.ReadFile(localSecretKeyPath(cfg)); err == nil {
		manifest.SecretKeyFingerprint = secretKeyFingerprint(string(rawKey))
	}
	temp, e := os.MkdirTemp("", "csai-backup-")
	if e != nil {
		return manifest, e
	}
	defer os.RemoveAll(temp)
	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	add := func(name, path string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(manifest.Entries) >= maxFiles {
			return errors.New("too many backup files")
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() {
			return errors.New("backup file is not a regular file")
		}
		if e = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: st.Size(), ModTime: st.ModTime(), Typeflag: tar.TypeReg}); e != nil {
			return e
		}
		hash := sha256.New()
		n, e := io.Copy(tw, io.TeeReader(f, hash))
		if e != nil || n != st.Size() {
			return errors.New("backup file changed while being read")
		}
		manifest.Entries = append(manifest.Entries, Entry{name, n, hex.EncodeToString(hash.Sum(nil))})
		return nil
	}
	roots := Roots(cfg, configPath)
	keys := []string{}
	for key := range roots {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	extra := extraFiles(cfg)
	seen := map[string]bool{}
	for _, key := range keys {
		root := roots[key]
		if _, e := os.Stat(root); os.IsNotExist(e) {
			continue
		}
		e = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rel, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			name := filepath.ToSlash(filepath.Join(key, rel))
			if d.IsDir() {
				if path != root {
					for _, other := range roots {
						if other == path {
							return filepath.SkipDir
						}
					}
				}
				if strings.HasPrefix(d.Name(), ".restore-") || d.Name() == ".backups" || d.Name() == "node_modules" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") || strings.HasSuffix(path, ".instance.lock") || isLocalSecretKeyFile(cfg, path) {
				manifest.Skipped = append(manifest.Skipped, name)
				return nil
			}
			for _, externalFile := range extra {
				if path == externalFile {
					return nil
				}
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			source := path
			header := make([]byte, 16)
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			_, _ = f.Read(header)
			f.Close()
			if string(header) == "SQLite format 3\x00" {
				snapshot := filepath.Join(temp, uuid.NewString()+".db")
				db, e := sql.Open("sqlite3", path+"?mode=ro&_busy_timeout=5000")
				if e != nil {
					return e
				}
				_, e = db.ExecContext(ctx, "VACUUM INTO ?", snapshot)
				db.Close()
				if e != nil {
					return fmt.Errorf("SQLite snapshot failed for %s: %w", name, e)
				}
				source = snapshot
			}
			return add(name, source)
		})
		if e != nil {
			return manifest, e
		}
	}
	for name, path := range extra {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		snapshot := filepath.Join(temp, uuid.NewString()+".db")
		db, err := sql.Open("sqlite3", path+"?mode=ro&_busy_timeout=5000")
		if err != nil {
			return manifest, err
		}
		_, err = db.ExecContext(ctx, "VACUUM INTO ?", snapshot)
		db.Close()
		if err != nil {
			return manifest, err
		}
		if err = add(name, snapshot); err != nil {
			return manifest, err
		}
	}
	if e = add("configuration/config.yaml", configPath); e != nil {
		return manifest, e
	}
	data, e := json.Marshal(manifest)
	if len(data) > 32<<20 {
		return manifest, errors.New("backup manifest exceeds 32 MiB")
	}
	if e != nil {
		return manifest, e
	}
	if e = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); e != nil {
		return manifest, e
	}
	if _, e = tw.Write(data); e != nil {
		return manifest, e
	}
	if e = tw.Close(); e != nil {
		return manifest, e
	}
	return manifest, gz.Close()
}

// StageEncrypted decrypts an encrypted backup archive with passphrase and validates its contents into dir.
func StageEncrypted(ctx context.Context, input io.Reader, dir, passphrase string) (Manifest, error) {
	dec, err := NewDecryptingReader(input, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	return Stage(ctx, dec, dir)
}

func Stage(ctx context.Context, input io.Reader, dir string) (Manifest, error) {
	var manifest Manifest
	if e := os.MkdirAll(dir, 0700); e != nil {
		return manifest, e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return manifest, e
	}
	defer root.Close()
	gz, e := gzip.NewReader(io.LimitReader(input, maxArchiveBytes))
	if e != nil {
		return manifest, e
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := map[string]Entry{}
	var total int64
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return manifest, e
		}
		if ctx.Err() != nil {
			return manifest, ctx.Err()
		}
		name := filepath.ToSlash(h.Name)
		if h.Typeflag != tar.TypeReg || !fs.ValidPath(name) || strings.Contains(name, "\\") || h.Size < 0 || h.Size > maxArchiveBytes || len(found) >= maxFiles {
			return manifest, errors.New("backup contains a disallowed path or file type")
		}
		if name == "data/secret.key" {
			return manifest, errors.New("backup must not contain a plaintext secret.key")
		}
		if _, ok := found[name]; ok {
			return manifest, errors.New("backup contains duplicate entries")
		}
		total += h.Size
		if total > maxArchiveBytes {
			return manifest, errors.New("backup exceeds 50 GiB after decompression")
		}
		if name == "manifest.json" {
			if h.Size > 32<<20 {
				return manifest, errors.New("manifest too large")
			}
			data, e := io.ReadAll(tr)
			if e != nil {
				return manifest, e
			}
			if e = json.Unmarshal(data, &manifest); e != nil {
				return manifest, e
			}
			found[name] = Entry{}
			continue
		}
		if e = root.MkdirAll(filepath.Dir(name), 0700); e != nil {
			return manifest, e
		}
		f, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return manifest, e
		}
		hash := sha256.New()
		n, e := io.Copy(f, io.TeeReader(tr, hash))
		closeErr := f.Close()
		if e != nil || closeErr != nil || n != h.Size {
			return manifest, errors.New("backup entry is incomplete")
		}
		found[name] = Entry{name, n, hex.EncodeToString(hash.Sum(nil))}
	}
	if manifest.Format != 1 || manifest.Roots["data"] == "" || manifest.MainDatabase == "" || len(manifest.Entries) != len(found)-1 {
		return manifest, errors.New("backup manifest mismatch")
	}
	seen := map[string]bool{}
	for _, entry := range manifest.Entries {
		actual, ok := found[entry.Name]
		if !ok || seen[entry.Name] || actual != entry {
			return manifest, errors.New("backup content verification failed")
		}
		seen[entry.Name] = true
	}
	return manifest, nil
}

// Restore must be called while the instance lock is held and before opening any
// application database or starting agents. A rollback journal preserves originals.
func Restore(ctx context.Context, cfg *config.Config, configPath, archive string) error {
	return RestoreWithPassphrase(ctx, cfg, configPath, archive, "")
}

// RestoreWithPassphrase restores either an encrypted (.csai-backup) or legacy tar.gz archive.
func RestoreWithPassphrase(ctx context.Context, cfg *config.Config, configPath, archive, passphrase string) error {
	if e := RecoverInterrupted(cfg, configPath); e != nil {
		return e
	}
	encrypted, e := IsEncryptedFile(archive)
	if e != nil {
		return e
	}
	temp, e := os.MkdirTemp(filepath.Dir(configPath), ".restore-stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	input, e := os.Open(archive)
	if e != nil {
		return e
	}
	var manifest Manifest
	if encrypted {
		manifest, e = StageEncrypted(ctx, input, temp, passphrase)
	} else {
		manifest, e = Stage(ctx, input, temp)
	}
	input.Close()
	if e != nil {
		return e
	}
	if manifest.ExternalSecretKey && strings.TrimSpace(os.Getenv("CSAI_SECRET_KEY")) == "" {
		return errors.New("backup uses an external CSAI_SECRET_KEY; the original key must be provided before restoring")
	}
	if manifest.ExternalSecretKey && manifest.SecretKeyFingerprint != "" {
		if secretKeyFingerprint(os.Getenv("CSAI_SECRET_KEY")) != manifest.SecretKeyFingerprint {
			return errors.New("external credential encryption key does not match the backup")
		}
	} else if !manifest.ExternalSecretKey && manifest.SecretKeyExcluded && manifest.SecretKeyFingerprint != "" {
		candidate := strings.TrimSpace(os.Getenv("CSAI_SECRET_KEY"))
		if candidate == "" {
			if rawKey, err := os.ReadFile(localSecretKeyPath(cfg)); err == nil {
				candidate = string(rawKey)
			}
		}
		if strings.TrimSpace(candidate) == "" {
			return errors.New("backup does not contain data/secret.key; before restoring, put the original secret.key back in the target data directory or provide the original key via the CSAI_SECRET_KEY environment variable")
		}
		if secretKeyFingerprint(candidate) != manifest.SecretKeyFingerprint {
			return errors.New("target credential encryption key does not match the backup (check CSAI_SECRET_KEY or data/secret.key)")
		}
	}
	rawConfig, e := os.ReadFile(filepath.Join(temp, "configuration", "config.yaml"))
	if e != nil {
		return e
	}
	stagedConfig := &config.Config{}
	if e = yaml.Unmarshal(rawConfig, stagedConfig); e != nil {
		return e
	}
	// Keep destination storage locations and listener binding; migrate business
	// settings, credentials and Pi sessions into the destination instance's roots.
	stagedConfig.Database = cfg.Database
	stagedConfig.Server = cfg.Server
	stagedConfig.AgentRuntime = cfg.AgentRuntime
	stagedConfig.Security.ToolsDir = cfg.Security.ToolsDir
	stagedConfig.MultiAgent.Runtime.CheckpointDir = cfg.MultiAgent.Runtime.CheckpointDir
	disabled := false
	stagedConfig.C2.Enabled = &disabled
	stagedConfig.Agent.WorkspaceRootDir = cfg.Agent.WorkspaceRootDir
	stagedConfig.Knowledge.BasePath = cfg.Knowledge.BasePath
	stagedConfig.SkillsDir = cfg.SkillsDir
	stagedConfig.RolesDir = cfg.RolesDir
	stagedConfig.AgentsDir = cfg.AgentsDir
	stagedConfig.MultiAgent.Runtime.ReductionRootDir = cfg.MultiAgent.Runtime.ReductionRootDir
	// Refuse mismatched main DB names rather than restoring data the server won't use.
	roots := Roots(cfg, configPath)
	mainPath := cfg.Database.Path
	if mainPath == "" {
		mainPath = "data/conversations.db"
	}
	dbEntry := manifest.MainDatabase
	if dbEntry == "" {
		dbEntry = "data/" + filepath.Base(mainPath)
	}
	hasDB := false
	for _, entry := range manifest.Entries {
		if entry.Name == dbEntry {
			hasDB = true
		}
	}
	if !hasDB {
		return errors.New("backup is missing the main database entry")
	}
	db, e := sql.Open("sqlite3", filepath.Join(temp, filepath.FromSlash(dbEntry)))
	if e != nil {
		return e
	}
	var integrity string
	e = db.QueryRow("PRAGMA integrity_check").Scan(&integrity)
	if e != nil || integrity != "ok" {
		db.Close()
		return errors.New("restored database integrity check failed")
	}
	// Recovery is inert: no task may resume merely because a backup was restored.
	for _, q := range []string{`UPDATE deep_assessments SET status='paused',payload=json_set(payload,'$.status','paused','$.auto_resume',json('false')) WHERE status IN ('running','waiting_retry','waiting_progress','recovering','pausing','cancelling')`, `UPDATE batch_task_queues SET status=CASE WHEN status IN ('running','pending') THEN 'paused' ELSE status END,schedule_enabled=0`, `UPDATE agent_async_runs SET status='interrupted' WHERE status IN ('accepted','running')`} {
		if _, err := db.Exec(q); err != nil && !strings.Contains(err.Error(), "no such table") {
			db.Close()
			return err
		}
	}
	if e = relocateDatabase(db, manifest.Roots, roots); e != nil {
		db.Close()
		return e
	}
	db.Close()
	for _, entry := range manifest.Entries {
		path := filepath.Join(temp, filepath.FromSlash(entry.Name))
		if strings.HasPrefix(entry.Name, "sessions/") && strings.HasSuffix(entry.Name, ".jsonl") {
			if e = relocateSession(path, manifest.Roots, roots); e != nil {
				return e
			}
		}
		if (strings.HasPrefix(entry.Name, "knowledge/") && strings.HasSuffix(entry.Name, ".db")) || entry.Name == "database/knowledge.db" {
			kb, err := sql.Open("sqlite3", path)
			if err != nil {
				return err
			}
			err = relocateDatabase(kb, manifest.Roots, roots)
			kb.Close()
			if err != nil {
				return err
			}
		}
	}
	destinations := map[string]string{}
	seenDestinations := map[string]bool{}
	special := extraFiles(cfg)
	for _, entry := range manifest.Entries {
		if entry.Name == "configuration/config.yaml" {
			continue
		}
		dest := ""
		if entry.Name == dbEntry {
			dest = absoluteRuntime(cfg.Database.Path, "data/conversations.db")
		} else if file, ok := special[entry.Name]; ok {
			dest = file
		} else {
			parts := strings.SplitN(entry.Name, "/", 2)
			targetRoot := ""
			if len(parts) == 2 {
				targetRoot = roots[parts[0]]
				if targetRoot == "" && parts[0] == "legacy_checkpoints" {
					targetRoot = absoluteRuntime("tmp/checkpoints", "")
					roots["legacy_checkpoints"] = targetRoot
				}
			}
			if len(parts) != 2 || targetRoot == "" {
				return errors.New("backup storage area is not configured on the target instance (an independent knowledge base requires knowledge_db_path)")
			}
			dest = filepath.Join(targetRoot, filepath.FromSlash(parts[1]))
		}
		if seenDestinations[dest] {
			return errors.New("backup destination path conflict")
		}
		seenDestinations[dest] = true
		destinations[entry.Name] = dest
	}
	rollbackName := ".restore-previous-" + uuid.NewString()
	done := []restoreMove{}
	success := false
	defer func() {
		if !success {
			_ = RecoverInterrupted(cfg, configPath)
		}
	}()
	moveAside := func(dest string, preserve bool) (*os.Root, string, error) {
		rootPath, relative, e := destinationRoot(cfg, configPath, dest)
		if e != nil {
			return nil, "", e
		}
		if e = os.MkdirAll(rootPath, 0700); e != nil {
			return nil, "", e
		}
		root, e := os.OpenRoot(rootPath)
		if e != nil {
			return nil, "", e
		}
		fail := func(e error) (*os.Root, string, error) { root.Close(); return nil, "", e }
		if e = root.MkdirAll(filepath.Dir(relative), 0700); e != nil {
			return fail(e)
		}
		oldRelative := filepath.Join(rollbackName, uuid.NewString())
		m := restoreMove{Dest: dest, Old: filepath.Join(rootPath, oldRelative)}
		if _, e = root.Lstat(relative); e == nil {
			m.Existed = true
			if e = root.MkdirAll(rollbackName, 0700); e != nil {
				return fail(e)
			}
		} else if !os.IsNotExist(e) {
			return fail(e)
		}
		if e = saveJournal(configPath, append(done, m)); e != nil {
			return fail(e)
		}
		if m.Existed {
			if preserve {
				e = root.Link(relative, oldRelative)
			} else {
				e = root.Rename(relative, oldRelative)
			}
			if e != nil {
				return fail(e)
			}
		}
		done = append(done, m)
		return root, relative, nil
	}
	install := func(source, dest string) error {
		root, relative, e := moveAside(dest, true)
		if e != nil {
			return e
		}
		defer root.Close()
		input, e := os.Open(source)
		if e != nil {
			return e
		}
		defer input.Close()
		tempRelative := filepath.Join(filepath.Dir(relative), ".restore-new-"+filepath.Base(done[len(done)-1].Old))
		defer root.Remove(tempRelative)
		output, e := root.OpenFile(tempRelative, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = io.Copy(output, input)
		if e == nil {
			e = output.Sync()
		}
		closed := output.Close()
		if e != nil {
			return e
		}
		if closed != nil {
			return closed
		}
		return root.Rename(tempRelative, relative)
	}
	for _, entry := range manifest.Entries {
		if entry.Name == "configuration/config.yaml" {
			continue
		}
		if e = install(filepath.Join(temp, filepath.FromSlash(entry.Name)), destinations[entry.Name]); e != nil {
			return e
		}
	}

	// Restore mutable runtime roots as snapshots, retaining displaced files in
	// the rollback directory. Skill/role/agent directories merge so a backup does
	// not delete new built-in resources shipped with the destination version.
	keep := map[string]bool{}
	for _, dest := range destinations {
		abs, _ := filepath.Abs(dest)
		keep[abs] = true
	}
	configAbs, _ := filepath.Abs(configPath)
	keep[configAbs] = true
	journalAbs, _ := filepath.Abs(journalPath(configPath))
	keep[journalAbs] = true
	keep[localSecretKeyPath(cfg)] = true
	visited := map[string]bool{}
	for _, key := range []string{"data", "sessions", "workspace", "knowledge", "uploads", "reduction", "c2", "legacy_checkpoints"} {
		root := roots[key]
		if root == "" {
			continue
		}
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root {
					for _, other := range roots {
						if path == other {
							return filepath.SkipDir
						}
					}
				}
				if strings.HasPrefix(d.Name(), ".restore-") || d.Name() == ".backups" {
					return filepath.SkipDir
				}
				return nil
			}
			abs, _ := filepath.Abs(path)
			if visited[abs] || keep[abs] || strings.HasSuffix(abs, ".instance.lock") {
				return nil
			}
			visited[abs] = true
			confined, _, e := moveAside(path, false)
			if e != nil {
				return e
			}
			confined.Close()
			return nil
		}); err != nil {
			return err
		}
	}
	for _, file := range special {
		for _, suffix := range []string{"-wal", "-shm"} {
			path := file + suffix
			if _, err := os.Lstat(path); err == nil {
				root, _, err := moveAside(path, false)
				if err != nil {
					return err
				}
				root.Close()
			}
		}
	}
	// YAML is serialized from validated configuration, never copied with old paths.
	if e = writeRestoredConfig(stagedConfig, filepath.Join(temp, "restored.yaml")); e != nil {
		return e
	}
	if e = install(filepath.Join(temp, "restored.yaml"), configPath); e != nil {
		return e
	}
	// Old WAL files cannot accompany the replaced main database.
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(filepath.Join(roots["data"], filepath.Base(mainPath)) + suffix)
	}
	if e = os.Remove(journalPath(configPath)); e != nil {
		return e
	}
	success = true
	return nil
}
