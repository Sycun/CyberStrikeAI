package evidence

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"cyberstrike-ai/internal/config"
	_ "github.com/mattn/go-sqlite3"
)

func newTestEvidenceStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, _ = db.Exec(`CREATE TABLE conversations (id TEXT PRIMARY KEY, project_id TEXT);
		CREATE TABLE vulnerabilities (id TEXT PRIMARY KEY);
		INSERT INTO vulnerabilities(id) VALUES ('vuln-poc-1');`)
	key := bytes.Repeat([]byte{0x42}, 32)
	s, err := New(db, key, config.OperationsConfig{RecordHTTP: true, RetentionDays: 7, MaxBodyBytes: 65536})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCompilePoCBundleSecretParameterizationAndVerifyReplay(t *testing.T) {
	var patched atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer live-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		if r.URL.Query().Get("account") == "other_tenant" {
			if patched.Load() {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"access_denied"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"tenant_data":"QA_TENANT_ISOLATION_MARKER","owner":"other_tenant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"baseline_ok"}`))
	}))
	defer srv.Close()

	store := newTestEvidenceStore(t)
	ctx := context.Background()

	baseID, err := store.SaveExplicit(ctx, Record{
		Kind:   "http",
		Source: "http_request",
		Method: http.MethodGet,
		URL:    srv.URL + "/api/profile?account=self",
		Status: http.StatusOK,
	}, Payload{
		RequestHeaders:  http.Header{"Authorization": []string{"Bearer old-redacted"}},
		ResponseHeaders: http.Header{"Content-Type": []string{"application/json"}},
		Response:        []byte(`{"status":"baseline_ok"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	proofID, err := store.SaveExplicit(ctx, Record{
		Kind:   "http",
		Source: "http_request",
		Method: http.MethodGet,
		URL:    srv.URL + "/api/profile?account=other_tenant",
		Status: http.StatusOK,
	}, Payload{
		RequestHeaders:  http.Header{"Authorization": []string{"Bearer old-redacted"}},
		ResponseHeaders: http.Header{"Content-Type": []string{"application/json"}},
		Response:        []byte(`{"tenant_data":"QA_TENANT_ISOLATION_MARKER","owner":"other_tenant"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Bind(ctx, baseID, "vuln-poc-1", "baseline", "self profile"); err != nil {
		t.Fatal(err)
	}
	if err := store.Bind(ctx, proofID, "vuln-poc-1", "proof", "cross-tenant read"); err != nil {
		t.Fatal(err)
	}

	bundle, err := store.CompilePoCBundle(ctx, PoCBundleMeta{
		VulnerabilityID: "vuln-poc-1",
		Title:           "Cross-Tenant Profile Read",
		Severity:        "high",
		CWEID:           "CWE-639",
	})
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Completeness == "narrative_only" || len(bundle.Parameters) == 0 {
		t.Fatalf("expected parameterized executable bundle, got completeness=%s params=%v", bundle.Completeness, bundle.Parameters)
	}

	// 1. Missing required credential parameter must fail closed with ErrReplayConflict.
	if _, err := VerifyReplay(ctx, bundle, ReplayRequest{}, nil, nil); !errors.Is(err, ErrReplayConflict) {
		t.Fatalf("expected ErrReplayConflict without required credential, got %v", err)
	}

	// 2. Supplying parameter via Headers reproduces cleanly before patch.
	res1, err := VerifyReplay(ctx, bundle, ReplayRequest{
		Headers: map[string]string{"Authorization": "Bearer live-secret-token"},
	}, nil, nil)
	if err != nil {
		t.Fatalf("VerifyReplay unpatched failed: %v", err)
	}
	if res1.Verdict != "reproduced" {
		t.Fatalf("expected verdict=reproduced, got %s (%s)", res1.Verdict, res1.Summary)
	}

	// 3. After simulated patch, baseline still passes (200) and proof returns 403 -> not_reproduced.
	patched.Store(true)
	res2, err := VerifyReplay(ctx, bundle, ReplayRequest{
		Headers: map[string]string{"Authorization": "Bearer live-secret-token"},
	}, nil, nil)
	if err != nil {
		t.Fatalf("VerifyReplay patched failed: %v", err)
	}
	if res2.Verdict != "not_reproduced" {
		t.Fatalf("expected verdict=not_reproduced after patch, got %s (%s)", res2.Verdict, res2.Summary)
	}

	// 4. ZIP packager & HEAD-with-body shell guard check.
	zipBytes, err := BuildPoCBundleZIP("# Finding\n", bundle)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil || len(zr.File) != 4 {
		t.Fatalf("expected 4 files in PoC ZIP, got err=%v count=%d", err, len(zr.File))
	}

	headBundle := bundle
	headBundle.Steps = []PoCStep{{Index: 1, Role: "proof", Method: http.MethodHead, URL: srv.URL, Body: "non-empty"}}
	shScript := RenderReproShell(headBundle)
	if !strings.Contains(shScript, "curl cannot replay a HEAD request with a body") {
		t.Fatalf("expected HEAD-with-body guard in repro.sh, got:\n%s", shScript)
	}
}
