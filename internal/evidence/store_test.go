package evidence

import (
	"context"
	"cyberstrike-ai/internal/config"
	"database/sql"
	_ "github.com/mattn/go-sqlite3"
	"net/http"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	db, e := sql.Open("sqlite3", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	db.Exec(`CREATE TABLE vulnerabilities(id TEXT PRIMARY KEY);INSERT INTO vulnerabilities VALUES('v')`)
	s, e := New(db, []byte(strings.Repeat("k", 32)), config.OperationsConfig{RecordHTTP: true, RecordLLM: true, MaxBodyBytes: 4096})
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestEncryptedEvidenceIntegrityAndRetention(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	id, e := s.Save(ctx, Record{Kind: "http", URL: "https://example.com/a?b=%2f&x=1", Identity: Identity{OwnerID: "owner"}}, Payload{RequestHeaders: http.Header{"Authorization": {"Bearer credential"}}, Request: []byte("private-body"), Response: []byte(strings.Repeat("r", 5000))})
	if e != nil {
		t.Fatal(e)
	}
	var raw []byte
	s.db.QueryRow(`SELECT payload FROM operation_evidence WHERE id=?`, id).Scan(&raw)
	if strings.Contains(string(raw), "private-body") {
		t.Fatal("plaintext stored")
	}
	r, e := s.Get(ctx, id, true)
	if e != nil || !r.Truncated || len(r.Payload.Response) != 4096 || r.Payload.RequestHeaders.Get("Authorization") != "[REDACTED]" || r.URL != "https://example.com/a?b=%2f&x=1" {
		t.Fatalf("%+v %v", r, e)
	}
	if e = s.Bind(ctx, id, "v", "proof", "fixture"); e != nil {
		t.Fatal(e)
	}
	s.db.Exec(`UPDATE operation_evidence SET created_at=?`, time.Now().AddDate(0, 0, -20).UTC().Format(time.RFC3339Nano))
	if n, e := s.Purge(ctx); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if s.Delete(ctx, id) == nil {
		t.Fatal("bound evidence deleted")
	}
	raw[len(raw)-1] ^= 1
	s.db.Exec(`UPDATE operation_evidence SET payload=? WHERE id=?`, raw, id)
	if _, e = s.Get(ctx, id, true); e == nil {
		t.Fatal("tamper accepted")
	}
}
func TestModelCredentialsRedacted(t *testing.T) {
	s := fixture(t)
	id, e := s.Save(context.Background(), Record{Kind: "llm", URL: "https://user:pass@example.com?api_key=abc"}, Payload{
		RequestHeaders: http.Header{"Authorization": {"Bearer secret-value"}},
		Request:        []byte(`{"api_key":"secret-value","access_token":"tok-12345","max_tokens":4096,"message":"secret-value"}`),
		Response:       []byte(`{"usage":{"prompt_tokens":120,"completion_tokens":80,"total_tokens":200}}`),
	})
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Get(context.Background(), id, true)
	if e != nil || strings.Contains(string(r.Payload.Request), "secret-value") || strings.Contains(string(r.Payload.Request), "tok-12345") || strings.Contains(r.URL, "abc") || strings.Contains(r.URL, "pass") {
		t.Fatal(r, e)
	}
	if !strings.Contains(string(r.Payload.Request), `"max_tokens":4096`) || !strings.Contains(string(r.Payload.Response), `"prompt_tokens":120`) || !strings.Contains(string(r.Payload.Response), `"total_tokens":200`) {
		t.Fatalf("LLM token metrics were mistakenly redacted: req=%s resp=%s", r.Payload.Request, r.Payload.Response)
	}
}

func TestProvenanceAndExplicitImport(t *testing.T) {
	db, e := sql.Open("sqlite3", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	db.Exec(`CREATE TABLE vulnerabilities(id TEXT PRIMARY KEY);`)
	// Passive RecordHTTP is false; SaveExplicit must still persist operator-imported evidence.
	s, e := New(db, []byte(strings.Repeat("k", 32)), config.OperationsConfig{RecordHTTP: false, RecordLLM: false, MaxBodyBytes: 4096})
	if e != nil {
		t.Fatal(e)
	}
	id, e := s.SaveExplicit(context.Background(), Record{
		Kind:   "http",
		Source: "browser_extension",
		Method: "POST",
		URL:    "https://target.example.com/api/login",
		Status: 200,
		Provenance: &Provenance{
			CaptureMode:     CaptureModeExternalImport,
			Importer:        "browser_extension",
			ClientTruncated: true,
			Note:            "captured from devtools",
		},
	}, Payload{
		RequestHeaders: http.Header{"Cookie": {"sid=secret"}, "Content-Type": {"application/json"}},
		Request:        []byte(`{"user":"alice"}`),
		Response:       []byte(`{"ok":true}`),
	})
	if e != nil || id == "" {
		t.Fatalf("SaveExplicit failed: id=%q err=%v", id, e)
	}
	rec, e := s.Get(context.Background(), id, true)
	if e != nil {
		t.Fatal(e)
	}
	if !rec.Truncated || rec.Provenance == nil || rec.Provenance.CaptureMode != CaptureModeExternalImport || !rec.Provenance.ClientTruncated || !rec.Provenance.HeadersRedacted {
		t.Fatalf("unexpected provenance: %+v", rec.Provenance)
	}
	if rec.Payload.RequestHeaders.Get("Cookie") != "[REDACTED]" {
		t.Fatalf("expected Cookie header to be redacted, got %q", rec.Payload.RequestHeaders.Get("Cookie"))
	}
}
