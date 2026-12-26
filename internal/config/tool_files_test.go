package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToolFilesByNameUsesDeclaredName(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	hyphen := write("query-execution-result.yaml", "name: \"query_execution_result\"\ncommand: \"internal:query_execution_result\"\n")
	yml := write("nmap.yml", "name: nmap\ncommand: nmap\n")
	first := write("a-dup.yaml", "name: dup\ncommand: one\n")
	write("b-dup.yaml", "name: dup\ncommand: two\n")
	write("broken.yaml", "name: [unclosed\n")
	write("unnamed.yaml", "command: nothing\n")
	write("notes.txt", "name: ignored\n")
	if err := os.Mkdir(filepath.Join(dir, "sub.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}

	got := ToolFilesByName(dir)
	want := map[string]string{"query_execution_result": hyphen, "nmap": yml, "dup": first}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for name, path := range want {
		if got[name] != path {
			t.Errorf("%s -> %q, want %q", name, got[name], path)
		}
	}
	if len(ToolFilesByName(filepath.Join(dir, "missing"))) != 0 {
		t.Error("missing dir should yield an empty map")
	}
}
