package project

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

func TestConversationLedgerPreviewCommitAndResumeInjection(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "ledger.db"), zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&database.Project{
		Name:      "Portal Pentest",
		ScopeJSON: `{"targets":["api.portal.example.com"]}`,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Seed an asset, a human-confirmed fact (must never be overwritten!), and a tentative fact (should merge).
	resImport, err := db.UpsertAutomatedAssetsInProject([]*database.Asset{{
		ProjectID: proj.ID,
		Host:      "https://api.portal.example.com",
		Domain:    "api.portal.example.com",
		Port:      443,
		Protocol:  "https",
		Source:    "manual",
	}}, "", true, proj.ID)
	if err != nil || len(resImport.AppliedIDs) != 1 {
		t.Fatalf("UpsertAutomatedAssetsInProject: %+v, err=%v", resImport, err)
	}
	assetID := resImport.AppliedIDs[0]

	if _, err := db.UpsertProjectFact(&database.ProjectFact{
		ProjectID:        proj.ID,
		FactKey:          "auth/jwt-gateway",
		Category:         FactCategoryAuth,
		Summary:          "Human-verified RS256 gateway key pinning",
		Body:             "Confirmed by operator.",
		Confidence:       "confirmed",
		ConfirmationNote: "Verified manually",
	}); err != nil {
		t.Fatalf("seed confirmed fact: %v", err)
	}
	if _, err := db.UpsertProjectFact(&database.ProjectFact{
		ProjectID:  proj.ID,
		FactKey:    "target/api.portal.example.com",
		Category:   FactCategoryTarget,
		Summary:    "Portal API v1",
		Body:       "Initial observation",
		Confidence: "tentative",
	}); err != nil {
		t.Fatalf("seed tentative fact: %v", err)
	}

	conv, err := db.CreateConversation("Deep API Recon", database.ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if _, err := db.AddMessage(conv.ID, "user", "Check api.portal.example.com GraphQL & upload endpoints", nil); err != nil {
		t.Fatalf("AddMessage user: %v", err)
	}
	if _, err := db.AddMessage(conv.ID, "assistant", "GraphQL introspection is disabled (403); Nginx 1.25.3 fronts /v2/.", nil); err != nil {
		t.Fatalf("AddMessage assistant: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO tool_executions(id, tool_name, arguments, status, result, start_time, conversation_id)
		VALUES ('exec-ok-1', 'httpx', '{"u":"https://api.portal.example.com/graphql"}', 'completed', '403 Forbidden', ?, ?)`,
		time.Now().UTC(), conv.ID); err != nil {
		t.Fatalf("insert tool_executions: %v", err)
	}

	vis := database.FactVisibility{
		CanReadProjects:      true,
		ProjectScope:         database.RBACScopeAll,
		CanReadConversations: true,
		ConversationScope:    database.RBACScopeAll,
	}
	preview, err := GenerateConversationLedgerPreview(
		context.Background(),
		db,
		proj.ID,
		conv.ID,
		vis,
		database.RBACListAccess{Scope: database.RBACScopeAll},
		func(_ context.Context, sys, user string) (*ConversationLedgerDraft, error) {
			if !strings.Contains(user, "exec-ok-1") || !strings.Contains(user, assetID) {
				t.Fatalf("prompt missing receipt or asset context: %s", user)
			}
			return ParseLedgerDraftJSON("```json\n" + `{
				"digest": "API gateway runs Nginx 1.25.3; GraphQL introspection was tested and blocked.",
				"items": [
					{
						"fact_key": "target/api.portal.example.com",
						"category": "target",
						"summary": "Portal API v1/v2 fronted by Nginx 1.25.3",
						"body": "## 摘要\nNginx 1.25.3 reverse proxy exposing /v1 and /v2",
						"asset_ids": ["` + assetID + `", "cross-project-invalid"],
						"execution_ids": ["exec-ok-1", "nonexistent-exec"]
					},
					{
						"fact_key": "test/api.portal.example.com-graphql-introspection",
						"category": "note",
						"summary": "api.portal.example.com /graphql 匿名条件下 introspection 已禁用(403)",
						"body": "## 已测条件\n匿名 POST /graphql\n\n## 方法与证据\n返回 403 Forbidden\n\n## 结论与边界\n匿名 introspection 在已测条件下未开放\n\n## 复测触发条件\n获取认证态 Token 后复测",
						"asset_ids": ["` + assetID + `"],
						"execution_ids": ["exec-ok-1"],
						"links": [{"from": "target/api.portal.example.com", "type": "discovered_on"}]
					},
					{
						"fact_key": "auth/jwt-gateway",
						"category": "auth",
						"summary": "Attempt to overwrite confirmed fact",
						"body": "Should be redirected to a sibling tentative key"
					},
					{
						"fact_key": "note/context-illegal",
						"category": "note",
						"summary": "Reserved prefix must be rewritten",
						"body": "Notes"
					}
				]
			}` + "\n```")
		},
	)
	if err != nil {
		t.Fatalf("GenerateConversationLedgerPreview: %v", err)
	}
	if len(preview.Items) != 4 {
		t.Fatalf("expected 4 sanitized items, got %d: %+v", len(preview.Items), preview.Items)
	}
	if preview.Items[0].MergeMode != "update" || len(preview.Items[0].AssetIDs) != 1 || len(preview.Items[0].ExecutionIDs) != 1 {
		t.Fatalf("item 0 merge/filter mismatch: %+v", preview.Items[0])
	}
	if preview.Items[2].FactKey == "auth/jwt-gateway" {
		t.Fatalf("human-confirmed fact key was not protected from overwrite: %+v", preview.Items[2])
	}
	if database.IsContextCheckpointKey(preview.Items[3].FactKey) {
		t.Fatalf("reserved checkpoint prefix was not rewritten: %s", preview.Items[3].FactKey)
	}

	commitRes, err := CommitConversationLedger(db, ConversationLedgerCommitOptions{
		ProjectID:           proj.ID,
		ConversationID:      conv.ID,
		Digest:              preview.Digest,
		Items:               preview.Items,
		ArchiveConversation: true,
		AllowAssetWrite:     true,
		AllowGlobalAssets:   true,
	})
	if err != nil {
		t.Fatalf("CommitConversationLedger: %v", err)
	}
	if !commitRes.Archived || commitRes.FactsUpdated != 1 || commitRes.FactsCreated != 3 {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// Verify human-confirmed fact remained untouched.
	confirmedFact, err := db.GetProjectFactByKey(proj.ID, "auth/jwt-gateway")
	if err != nil || confirmedFact.Confidence != "confirmed" || confirmedFact.Body != "Confirmed by operator." {
		t.Fatalf("confirmed fact was altered: %+v, err=%v", confirmedFact, err)
	}

	// Verify asset ledger view now surfaces the linked facts!
	assetFacts, err := db.ListFactsForAsset(assetID, 10)
	if err != nil || len(assetFacts) < 2 {
		t.Fatalf("expected >=2 facts linked to asset, got %d (err=%v)", len(assetFacts), err)
	}

	// Verify subsequent conversation's BuildFactIndexBlock injects the new test/* record in its resume section!
	nextConv, err := db.CreateConversation("Next Task", database.ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation nextConv: %v", err)
	}
	indexBlock, err := BuildFactIndexBlock(db, proj.ID, config.ProjectConfig{Enabled: true}, nextConv.ID)
	if err != nil {
		t.Fatalf("BuildFactIndexBlock: %v", err)
	}
	if !strings.Contains(indexBlock, "test/api.portal.example.com-graphql-introspection") ||
		!strings.Contains(indexBlock, "Nginx 1.25.3") {
		t.Fatalf("blackboard resume block missing archived ledger items:\n%s", indexBlock)
	}
}

func TestSyncAssessmentLedgerAndArchiveChats(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "assessment_sync.db"), zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&database.Project{Name: "Assessment Project"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	resImport, _ := db.UpsertAutomatedAssetsInProject([]*database.Asset{{
		ProjectID: proj.ID,
		Host:      "app.example.com",
		Domain:    "app.example.com",
		Source:    "manual",
	}}, "", true, proj.ID)
	assetID := resImport.AppliedIDs[0]

	step1, _ := db.CreateConversation("Assessment · Step 1", database.ConversationCreateMeta{ProjectID: proj.ID})
	step2, _ := db.CreateConversation("Assessment · Step 2", database.ConversationCreateMeta{ProjectID: proj.ID})
	_, _ = db.Exec(`INSERT INTO tool_executions(id, tool_name, arguments, status, result, start_time, conversation_id)
		VALUES ('exec-cov-1', 'sqlmap', '{}', 'completed', 'not injectable', ?, ?)`, time.Now().UTC(), step1.ID)

	syncRes, err := SyncAssessmentLedgerAndArchiveChats(db, AssessmentCoverageSyncInput{
		AssessmentID:      "task-abc123456",
		AssessmentName:    "Full Web Assessment",
		ProjectID:         proj.ID,
		StepConversations: []string{step1.ID, step2.ID},
		Coverage: []AssessmentCoverageEntry{
			{Surface: "https://app.example.com/api/login", RiskArea: "sqli", Outcome: "no_issue_found", ExecutionID: "exec-cov-1", ConversationID: step1.ID},
			{Surface: "https://app.example.com/api/login", RiskArea: "xxe", Outcome: "ruled_out", Reason: "JSON-only parser rejects XML Content-Type", ConversationID: step1.ID},
		},
		ClosedHypotheses: []AssessmentClosedHypothesis{
			{ID: "h1", Hypothesis: "JWT alg=none bypass", Direction: "jwt_alg_none", CloseReason: "Server strictly enforces RS256"},
		},
		ArchiveChats: true,
	})
	if err != nil {
		t.Fatalf("SyncAssessmentLedgerAndArchiveChats: %v", err)
	}
	if syncRes.ConversationsArchived != 2 || syncRes.FactsCreated != 2 {
		t.Fatalf("unexpected sync result: %+v", syncRes)
	}

	assetFacts, err := db.ListFactsForAsset(assetID, 10)
	if err != nil || len(assetFacts) != 1 {
		t.Fatalf("expected surface test fact auto-linked to asset %s, got %+v (err=%v)", assetID, assetFacts, err)
	}
	if len(assetFacts[0].ExecutionIDs) != 1 || assetFacts[0].ExecutionIDs[0] != "exec-cov-1" {
		t.Fatalf("expected receipt exec-cov-1 linked to surface test fact, got %+v", assetFacts[0].ExecutionIDs)
	}
}
