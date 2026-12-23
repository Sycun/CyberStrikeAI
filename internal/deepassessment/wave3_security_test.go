package deepassessment

import (
	"strings"
	"testing"

	"cyberstrike-ai/internal/agentruntime"
)

func TestEncryptedCredentialsAADAndReceiptRedaction(t *testing.T) {
	s, task := fixture(t)
	other := *task
	other.ID = "other-task"
	if err := s.Create(&other); err != nil {
		t.Fatal(err)
	}

	rawSecret := "Sup3rS3cret#Token99"
	saved, err := s.SaveCredential(task.ID, "", 0, CredentialInput{
		Label:       "User A Account",
		RoleTag:     "user_a",
		AuthKind:    "bearer",
		Username:    "alice@example.test",
		TargetScope: "https://api.example.test",
		Secret:      rawSecret,
		Notes:       "Low privilege customer account",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(saved.SecretHint, "Sup3rS3cret") || !strings.HasSuffix(saved.SecretHint, "en99") {
		t.Fatalf("unexpected secret hint: %q", saved.SecretHint)
	}

	// ListCredentials never leaks plaintext.
	list, err := s.ListCredentials(task.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected credentials list: %+v, err=%v", list, err)
	}

	// RevealCredentialForWorker returns decrypted secret for owning task.
	rev, err := s.RevealCredentialForWorker(task.ID, saved.ID)
	if err != nil || rev.Secret != rawSecret {
		t.Fatalf("expected decrypted secret, got %+v, err=%v", rev, err)
	}

	// Cross-task ciphertext transplant (mutating task_id in DB) must fail AES-GCM AAD verification!
	if _, err := s.DB.Exec(`UPDATE deep_assessment_credentials SET task_id=? WHERE id=?`, other.ID, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevealCredentialForWorker(other.ID, saved.ID); err == nil {
		t.Fatal("expected AES-GCM AAD verification to reject cross-task ciphertext transplant")
	}
	if _, err := s.DB.Exec(`UPDATE deep_assessment_credentials SET task_id=? WHERE id=?`, task.ID, saved.ID); err != nil {
		t.Fatal(err)
	}

	// Updating metadata with empty Secret preserves existing secret, normalizes multi-entry scopes (>240 runes), and populates TargetScopes.
	multiEntries := []string{
		"https://account.ninebot.example.test/oauth/authorize?scope=openid,profile",
		"https://mall.ninebot.example.test/api/v1/auth/login",
		"https://bbs.ninebot.example.test/member/signin",
		"https://open.ninebot.example.test/developer/portal/login",
		"https://admin-gateway.ninebot.example.test/sso/callback",
		"https://iot-cloud.ninebot.example.test/device-center/login",
	}
	updated, err := s.SaveCredential(task.ID, saved.ID, saved.Revision, CredentialInput{
		Label:        "User A Updated",
		RoleTag:      "user_a",
		AuthKind:     "bearer",
		TargetScope:  multiEntries[0] + "；" + multiEntries[1] + "; " + multiEntries[2] + "\n" + multiEntries[3],
		TargetScopes: []string{multiEntries[4] + "，" + multiEntries[5], multiEntries[1]},
		Secret:       "",
	})
	if err != nil || updated.Revision != 2 {
		t.Fatalf("expected revision 2 update, got %+v, err=%v", updated, err)
	}
	if len(updated.TargetScope) <= 240 {
		t.Fatalf("expected >240 rune multi-entry target_scope to succeed, len=%d", len(updated.TargetScope))
	}
	if len(updated.TargetScopes) != len(multiEntries) {
		t.Fatalf("unexpected TargetScopes count: got=%v", updated.TargetScopes)
	}
	revAfter, err := s.RevealCredentialForWorker(task.ID, saved.ID)
	if err != nil || revAfter.Secret != rawSecret || len(revAfter.TargetScopes) != len(multiEntries) {
		t.Fatalf("secret or target_scopes lost after metadata update: %+v, err=%v", revAfter, err)
	}

	// Tool call arguments and results automatically redact plaintext and URL-encoded secrets!
	call := agentruntime.ToolCall{
		ID:        "call-cred-1",
		Name:      "http-framework-test",
		Arguments: map[string]any{"header": "Authorization: Bearer " + rawSecret},
	}
	if err := s.BeginCall(task.ID, "s1", call); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishCall(call, agentruntime.ToolResult{
		Content: "Echoed query token=Sup3rS3cret%23Token99 and raw " + rawSecret,
	}, false); err != nil {
		t.Fatal(err)
	}
	var storedArgs, storedResult string
	if err := s.DB.QueryRow(`SELECT arguments,result FROM deep_assessment_calls WHERE id='call-cred-1'`).Scan(&storedArgs, &storedResult); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedArgs, rawSecret) || strings.Contains(storedResult, rawSecret) || strings.Contains(storedResult, "Sup3rS3cret%23Token99") {
		t.Fatalf("secret leaked into persisted receipt! args=%q result=%q", storedArgs, storedResult)
	}
	if !strings.Contains(storedArgs, "[REDACTED:"+saved.ID+"]") || !strings.Contains(storedResult, "[REDACTED:"+saved.ID+"]") {
		t.Fatalf("expected redaction marker in persisted receipt: args=%q result=%q", storedArgs, storedResult)
	}
}

func TestExclusionGuardBlocksDomainsWildcardsCIDRsAndPercentEncodedTargets(t *testing.T) {
	task := &Task{
		Objective: "Assess https://app.corp.example",
		Scope:     "禁止测试生产支付网关 pay.corp.example 及内网段 10.42.0.0/16，排除 *.staging.corp.example",
	}
	deny := []AssessmentConstraint{
		{ID: "c1", Kind: "deny", Text: "不得触碰 192.168.99.88 与 hr.corp.example"},
	}
	guard := BuildExclusionGuard(task, deny, "sso.corp.example")

	blocked := []string{
		"https://pay.corp.example/api/charge",
		"https://api.pay.corp.example/v1",
		"https://node1.staging.corp.example/health",
		"http://10.42.19.5:8080/admin",
		"curl http://192.168.99.88/status",
		"https://sso.corp.example/login",
		"https%3A%2F%2Fhr.corp.example%2Fexport",
	}
	for _, sample := range blocked {
		if v := guard.CheckText(sample); v == nil {
			t.Errorf("expected ExclusionGuard to block %q, but it was allowed", sample)
		}
	}

	allowed := []string{
		"https://app.corp.example/api/orders",
		"https://portal.corp.example/login",
		"http://10.43.0.1:8080/",
	}
	for _, sample := range allowed {
		if v := guard.CheckText(sample); v != nil {
			t.Errorf("unexpected block on allowed in-scope target %q: %v", sample, v)
		}
	}
}
