package binaryintel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzeHostExecutableSurface(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip("os.Executable unavailable")
	}
	root := t.TempDir()
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(root, "sample.bin")
	if err := os.WriteFile(sample, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(func() []string { return []string{root} })
	rep, err := svc.Analyze(sample)
	if err != nil {
		t.Fatalf("Analyze host test binary failed: %v", err)
	}
	if rep.Format == "" || len(rep.Sections) == 0 {
		t.Fatalf("expected non-empty binary format and sections, got %+v", rep)
	}
}
