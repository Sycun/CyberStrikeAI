package backup

import (
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/config"
)

func TestInterruptedRestoreChecksWholeJournalBeforeMoving(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	data := filepath.Join(dir, "data")
	old := filepath.Join(data, ".restore-previous-test")
	cp := filepath.Join(dir, "settings.yaml")
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(data, "records.db")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path, want string) {
		t.Helper()
		if b, e := os.ReadFile(path); e != nil || string(b) != want {
			t.Fatalf("unexpected state of %s: %v", filepath.Base(path), e)
		}
	}
	one := restoreMove{Dest: cfg.Database.Path, Old: filepath.Join(old, "one"), Existed: true}
	two := restoreMove{Dest: filepath.Join(data, "notes.txt"), Old: filepath.Join(old, "two"), Existed: true}
	three := restoreMove{Dest: filepath.Join(data, "new.txt"), Old: filepath.Join(old, "three"), Existed: false}
	write(two.Old, "old notes")
	write(two.Dest, "staged notes")
	write(three.Dest, "staged addition")
	if err := saveJournal(cp, []restoreMove{one, two, three}); err != nil {
		t.Fatal(err)
	}
	if err := RecoverInterrupted(cfg, cp); err == nil {
		t.Error("cleared journal with a missing original and destination")
	}
	read(two.Old, "old notes")
	read(two.Dest, "staged notes")
	read(three.Dest, "staged addition")
	if _, err := os.Stat(journalPath(cp)); err != nil {
		t.Fatal(err)
	}
	write(one.Old, "original database")
	for range 2 {
		if err := RecoverInterrupted(cfg, cp); err != nil {
			t.Fatal(err)
		}
		read(one.Dest, "original database")
		read(two.Dest, "old notes")
		if _, err := os.Stat(three.Dest); !os.IsNotExist(err) {
			t.Fatal("staged addition survived recovery")
		}
	}
}
