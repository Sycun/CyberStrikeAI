package purpleteam

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"go.uber.org/zap"
)

func TestPurpleTeamAlertCorrelationAndNonDestructiveCVEControlCheck(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pt.db")
	db, err := database.NewDB(dbPath, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	evStore, err := evidence.New(db.DB, bytes.Repeat([]byte{0x24}, 32), config.OperationsConfig{
		RecordHTTP:    true,
		RetentionDays: 7,
		MaxBodyBytes:  65536,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService(db, evStore, func() config.PurpleTeamConfig {
		return config.PurpleTeamConfig{Enabled: true, CorrelationWindowS: 120}
	})
	ctx := context.Background()

	// 1. Non-destructive CVE control validation refuses POST and succeeds on GET with 403 -> blocked_by_control.
	wafSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-CSAI-Control-Validation") == "" {
			t.Error("missing X-CSAI-Control-Validation attribution header")
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer wafSrv.Close()

	if _, err := svc.ValidateCVEControl(ctx, "u1", CVEValidationInput{
		CVEID:     "CVE-2024-99999",
		TargetURL: wafSrv.URL + "/health",
		Method:    http.MethodPost,
	}); err == nil {
		t.Fatal("expected POST method to be rejected by non-destructive CVE control validator")
	}

	cveRes, err := svc.ValidateCVEControl(ctx, "u1", CVEValidationInput{
		ProjectID: "proj-pt",
		CVEID:     "CVE-2024-99999",
		TargetURL: wafSrv.URL + "/health",
		Method:    http.MethodGet,
	})
	if err != nil {
		t.Fatalf("ValidateCVEControl GET failed: %v", err)
	}
	if cveRes.ControlOutcome != "blocked_by_control" || cveRes.EvidenceID == "" {
		t.Fatalf("expected blocked_by_control with saved evidence, got %+v", cveRes)
	}

	// 2. Ingest WAF alert 350ms later for the same host and verify automatic correlation & dwell_time_ms!
	alert, err := svc.IngestAlert(ctx, AlertInput{
		ProjectID:   "proj-pt",
		Source:      "waf",
		RuleID:      "WAF-942100",
		RuleName:    "Control Attribution Match",
		ActionTaken: "blocked",
		TargetURL:   wafSrv.URL + "/health",
		ObservedAt:  time.Now().UTC().Add(350 * time.Millisecond),
	})
	if err != nil {
		t.Fatalf("IngestAlert failed: %v", err)
	}
	if alert.MatchedEvidenceID != cveRes.EvidenceID {
		t.Fatalf("expected alert to correlate to evidence %s, got %q", cveRes.EvidenceID, alert.MatchedEvidenceID)
	}

	rep, err := svc.Correlate(ctx, "proj-pt", 20)
	if err != nil {
		t.Fatal(err)
	}
	if rep.BlockedAlerts != 1 || rep.MatchedOperations != 1 {
		t.Fatalf("unexpected correlation report: %+v", rep)
	}
}
