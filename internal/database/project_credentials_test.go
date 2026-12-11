package database

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestProjectCredentialsLifecycleAndScopeEnforcement(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "cred.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&Project{Name: "VaultTest", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}

	future := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	created, err := db.CreateProjectCredential(proj.ID, ProjectCredentialInput{
		Label:           "Admin Bearer",
		RoleTag:         "admin",
		AuthKind:        "bearer",
		TargetScope:     "app.example.com, 10.10.0.0/16",
		AllowedPurposes: []string{"http_auth", "idor_compare"},
		Secret:          "SuperSecretToken#9876",
		ExpiresAt:       future,
	})
	if err != nil {
		t.Fatalf("CreateProjectCredential failed: %v", err)
	}
	if created.Status != "active" || strings.Contains(created.SecretHint, "SuperSecret") || !strings.HasSuffix(created.SecretHint, "9876") {
		t.Fatalf("unexpected summary: %+v", created)
	}

	// Purpose restriction enforced.
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://app.example.com/api", "exfil"); err == nil {
		t.Fatal("expected disallowed purpose to be rejected")
	}
	// Target scope enforced.
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://other.evil.com/api", "http_auth"); err == nil {
		t.Fatal("expected out-of-scope target_url to be rejected")
	}
	// Valid target & purpose succeeds (exact subdomain & CIDR both work).
	rev, err := db.RevealProjectCredential(proj.ID, created.ID, "https://api.app.example.com/v1", "http_auth")
	if err != nil || rev.Secret != "SuperSecretToken#9876" {
		t.Fatalf("expected reveal to succeed: err=%v rev=%+v", err, rev)
	}
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "http://10.10.5.8/admin", "idor_compare"); err != nil {
		t.Fatalf("expected CIDR target match to succeed: %v", err)
	}

	// Revoke blocks future reveal immediately.
	revoked, err := db.RevokeProjectCredential(proj.ID, created.ID, "rotated after test")
	if err != nil || revoked.Status != "revoked" || revoked.RevokedReason != "rotated after test" {
		t.Fatalf("unexpected revoked state: %+v err=%v", revoked, err)
	}
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://app.example.com/api", "http_auth"); err == nil {
		t.Fatal("expected revoked credential to block reveal")
	}

	// Expired credential blocks reveal.
	past := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	expired, err := db.CreateProjectCredential(proj.ID, ProjectCredentialInput{
		Label:     "Expired Key",
		AuthKind:  "api_key",
		Secret:    "old-key-1234",
		ExpiresAt: past,
	})
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != "expired" {
		t.Fatalf("expected status=expired, got %q", expired.Status)
	}
	if _, err := db.RevealProjectCredential(proj.ID, expired.ID, "", ""); err == nil {
		t.Fatal("expected expired credential to block reveal")
	}
}
