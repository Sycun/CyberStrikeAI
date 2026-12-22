package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"gopkg.in/yaml.v3"
)

func TestEncryptedBackupExcludesAndPreservesSecretKey(t *testing.T) {
	t.Setenv("CSAI_SECRET_KEY", "")
	dir := t.TempDir()
	t.Chdir(dir)
	dataDir := filepath.Join(dir, "data")
	os.MkdirAll(dataDir, 0700)
	dbPath := filepath.Join(dataDir, "conversations.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE sample(v TEXT); INSERT INTO sample VALUES('before'); CREATE TABLE deep_assessments(status TEXT,payload TEXT);`); err != nil {
		t.Fatal(err)
	}
	secretKeyPath := filepath.Join(dataDir, "secret.key")
	secretKeyHex := strings.Repeat("ab", 32) + "\n"
	if err := os.WriteFile(secretKeyPath, []byte(secretKeyHex), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{}
	cfg.Database.Path = dbPath
	cfg.AgentRuntime.SessionDir = filepath.Join(dataDir, "pi-sessions")
	os.MkdirAll(cfg.AgentRuntime.SessionDir, 0700)
	cp := filepath.Join(dir, "config.yaml")
	raw, _ := yaml.Marshal(cfg)
	os.WriteFile(cp, raw, 0600)

	const passphrase = "CorrectHorseBatteryStaple!2026"
	var buf bytes.Buffer
	manifest, err := ExportEncrypted(context.Background(), cfg, cp, &buf, passphrase)
	if err != nil {
		t.Fatalf("ExportEncrypted failed: %v", err)
	}
	if !manifest.Encrypted || !manifest.SecretKeyExcluded {
		t.Fatalf("expected encrypted & secret_key_excluded flags, got %+v", manifest)
	}
	if manifest.SecretKeyFingerprint == "" {
		t.Fatal("expected secret_key_fingerprint to be recorded for local secret.key")
	}
	for _, entry := range manifest.Entries {
		if strings.HasSuffix(entry.Name, "secret.key") {
			t.Fatalf("secret.key leaked into backup entries: %s", entry.Name)
		}
	}
	if !IsEncryptedArchive(buf.Bytes()) {
		t.Fatal("encrypted output missing CSAIBKP1 magic")
	}
	if bytes.Contains(buf.Bytes(), []byte("conversations.db")) || bytes.Contains(buf.Bytes(), []byte(secretKeyHex[:16])) {
		t.Fatal("encrypted archive leaked plaintext metadata or key material")
	}

	// Wrong passphrase must fail.
	if _, err := StageEncrypted(context.Background(), bytes.NewReader(buf.Bytes()), t.TempDir(), "WrongPassphrase123"); err == nil {
		t.Fatal("expected wrong passphrase to fail")
	}

	// Tampered ciphertext must fail.
	tampered := append([]byte(nil), buf.Bytes()...)
	tampered[len(tampered)-5] ^= 0xff
	if _, err := StageEncrypted(context.Background(), bytes.NewReader(tampered), t.TempDir(), passphrase); err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}

	// Trailing garbage must fail.
	withTrailing := append(append([]byte(nil), buf.Bytes()...), byte(0x00))
	if _, err := StageEncrypted(context.Background(), bytes.NewReader(withTrailing), t.TempDir(), passphrase); err == nil {
		t.Fatal("expected trailing bytes after final chunk to fail")
	}

	// Truncated archive must fail.
	if _, err := StageEncrypted(context.Background(), bytes.NewReader(buf.Bytes()[:len(buf.Bytes())-10]), t.TempDir(), passphrase); err == nil {
		t.Fatal("expected truncated archive to fail")
	}

	db.Exec(`UPDATE sample SET v='after'`)
	db.Close()

	archivePath := filepath.Join(dir, "snapshot"+EncryptedFileExt)
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	// Mismatched secret.key must fail restore.
	if err := os.WriteFile(secretKeyPath, []byte(strings.Repeat("cd", 32)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWithPassphrase(context.Background(), cfg, cp, archivePath, passphrase); err == nil {
		t.Fatal("expected mismatched secret.key to block restore")
	}

	// Missing secret.key (and no CSAI_SECRET_KEY) must fail restore.
	os.Remove(secretKeyPath)
	if err := RestoreWithPassphrase(context.Background(), cfg, cp, archivePath, passphrase); err == nil {
		t.Fatal("expected missing secret.key to block restore")
	}

	// Restore succeeds when matching secret.key is in place, and preserves secret.key on disk.
	if err := os.WriteFile(secretKeyPath, []byte(secretKeyHex), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWithPassphrase(context.Background(), cfg, cp, archivePath, passphrase); err != nil {
		t.Fatalf("RestoreWithPassphrase failed: %v", err)
	}
	gotKey, err := os.ReadFile(secretKeyPath)
	if err != nil || string(gotKey) != secretKeyHex {
		t.Fatalf("secret.key was not preserved during restore: err=%v got=%q", err, string(gotKey))
	}
	db, _ = sql.Open("sqlite3", dbPath)
	defer db.Close()
	var val string
	db.QueryRow(`SELECT v FROM sample`).Scan(&val)
	if val != "before" {
		t.Fatalf("expected restored value 'before', got %q", val)
	}
}

func TestValidatePassphraseRejectsShort(t *testing.T) {
	for _, bad := range []string{"", "   ", "1234567", "  short  "} {
		if err := ValidatePassphrase(bad); err == nil {
			t.Fatalf("expected short passphrase %q to be rejected", bad)
		}
	}
	if err := ValidatePassphrase("12345678"); err != nil {
		t.Fatalf("unexpected error for valid passphrase: %v", err)
	}
}

func TestStageRejectsSmuggledSecretKey(t *testing.T) {
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	body := []byte("0123456789")
	_ = tw.WriteHeader(&tar.Header{Name: "data/secret.key", Size: int64(len(body)), Mode: 0600, Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	tw.Close()
	gz.Close()
	if _, err := Stage(context.Background(), &out, t.TempDir()); err == nil {
		t.Fatal("expected Stage to reject archive containing data/secret.key")
	}
}
