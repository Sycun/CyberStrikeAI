package asm

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"cyberstrike-ai/internal/database"
	"go.uber.org/zap"
)

func TestValidateProjectTargetScopeAndEcosystemImports(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	db, err := database.NewDB(dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	svc, err := NewService(db, dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	proj, err := db.CreateProject(&database.Project{
		Name:      "Corp ASM Project",
		ScopeJSON: `{"targets":["example.com","10.20.0.0/16"],"exclude":["pay.example.com","10.20.99.9"]}`,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	if err := ValidateProjectTargetScope(db, proj.ID, "api.example.com 10.20.1.5"); err != nil {
		t.Fatalf("expected allowed targets to pass, got %v", err)
	}
	if err := ValidateProjectTargetScope(db, proj.ID, "pay.example.com"); err == nil {
		t.Fatal("expected excluded domain to be rejected")
	}
	if err := ValidateProjectTargetScope(db, proj.ID, "10.20.99.9"); err == nil {
		t.Fatal("expected excluded IP to be rejected")
	}
	if err := ValidateProjectTargetScope(db, proj.ID, "evil.org"); err == nil {
		t.Fatal("expected out-of-scope domain to be rejected")
	}

	now := time.Now().UTC()
	task := &database.ASMTask{
		ID:             "asmtask_bridge_1",
		ResourceID:     "asmres_1",
		ResourceName:   "Prod ScopeSentry",
		Provider:       ProviderScopeSentry,
		CreationSource: "task_center",
		RemoteTaskID:   "remote-101",
		Name:           "Q4 Perimeter Scan",
		Target:         "example.com",
		OptionsJSON:    "{}",
		Status:         "completed",
		Progress:       100,
		SummaryJSON:    "{}",
		DetailJSON:     "{}",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := db.CreateASMTask(task); err != nil {
		t.Fatalf("CreateASMTask: %v", err)
	}

	if err := db.ReplaceASMResultItems(task.ID, "site", []database.ASMResultItem{
		{
			TaskID:      task.ID,
			AssetType:   "site",
			ItemKey:     "site-1",
			ProviderKey: "https://portal.example.com:8443",
			PayloadJSON: `{"url":"https://portal.example.com:8443","ip":"10.20.1.8","title":"Portal Console","webServer":"nginx/1.24","technologies":["Spring Boot","Vue"]}`,
			SearchText:  "portal.example.com",
			SortOrder:   1,
		},
	}); err != nil {
		t.Fatalf("ReplaceASMResultItems site: %v", err)
	}
	_ = db.UpsertASMResultSyncState(database.ASMResultSyncState{
		TaskID: task.ID, AssetType: "site", Status: "completed", ItemCount: 1, SyncedAt: &now,
	})

	if err := db.ReplaceASMResultItems(task.ID, "vulnerability", []database.ASMResultItem{
		{
			TaskID:      task.ID,
			AssetType:   "vulnerability",
			ItemKey:     "vuln-1",
			ProviderKey: "vuln-1",
			PayloadJSON: `{"url":"https://portal.example.com:8443/actuator/env","vul_name":"Spring Actuator Env Exposure","severity":"high","template_id":"springboot-env","detail":{"request":"GET /actuator/env HTTP/1.1","response":"HTTP/1.1 200 OK\n{\"activeProfiles\":[\"prod\"]}"}}`,
			SearchText:  "springboot-env",
			SortOrder:   1,
		},
	}); err != nil {
		t.Fatalf("ReplaceASMResultItems vulnerability: %v", err)
	}
	_ = db.UpsertASMResultSyncState(database.ASMResultSyncState{
		TaskID: task.ID, AssetType: "vulnerability", Status: "completed", ItemCount: 1, SyncedAt: &now,
	})

	for _, emptyType := range []string{"domain", "ip", "service", "takeover"} {
		_ = db.UpsertASMResultSyncState(database.ASMResultSyncState{
			TaskID: task.ID, AssetType: emptyType, Status: "completed", ItemCount: 0, SyncedAt: &now,
		})
	}

	assetImport, err := svc.ImportTaskAssets(context.Background(), ImportTaskAssetsRequest{
		TaskID:           task.ID,
		ProjectID:        proj.ID,
		CreateCollection: true,
		AllowGlobal:      true,
	})
	if err != nil {
		t.Fatalf("ImportTaskAssets: %v", err)
	}
	if assetImport.Created != 1 || assetImport.Collection == nil {
		t.Fatalf("unexpected assetImport: %+v", assetImport)
	}

	vulnImport1, err := svc.ImportTaskVulnerabilities(context.Background(), ImportTaskVulnerabilitiesRequest{
		TaskID:    task.ID,
		ProjectID: proj.ID,
	})
	if err != nil {
		t.Fatalf("ImportTaskVulnerabilities 1: %v", err)
	}
	if vulnImport1.Created != 1 || len(vulnImport1.CreatedIDs) != 1 {
		t.Fatalf("unexpected first vuln import: %+v", vulnImport1)
	}

	// Second import must deduplicate cleanly.
	vulnImport2, err := svc.ImportTaskVulnerabilities(context.Background(), ImportTaskVulnerabilitiesRequest{
		TaskID:    task.ID,
		ProjectID: proj.ID,
	})
	if err != nil {
		t.Fatalf("ImportTaskVulnerabilities 2: %v", err)
	}
	if vulnImport2.Created != 0 || vulnImport2.SkippedDuplicate != 1 {
		t.Fatalf("expected duplicate skip on second import, got %+v", vulnImport2)
	}

	// Verify global vulnerability stats, project stats, asset scan coverage, and asset risk level!
	globalStats, err := db.GetVulnerabilityStats(database.VulnerabilityListFilter{})
	if err != nil || globalStats["total"] != 1 {
		t.Fatalf("expected global vulnerability stats total=1, got %+v (err=%v)", globalStats, err)
	}
	projStats, err := db.GetProjectStatsCounts(proj.ID)
	if err != nil || projStats.VulnCount != 1 {
		t.Fatalf("expected project vuln_count=1, got %+v (err=%v)", projStats, err)
	}
	assets, totalAssets, err := db.ListAssets(20, 0, database.AssetListFilter{ProjectID: proj.ID, ScanState: "scanned"}, database.RBACListAccess{Scope: database.RBACScopeAll})
	if err != nil || totalAssets != 1 || len(assets) != 1 {
		t.Fatalf("expected 1 scanned asset in unified library, got total=%d len=%d err=%v", totalAssets, len(assets), err)
	}
	if assets[0].VulnerabilityCount != 1 || assets[0].RiskLevel != "high" || assets[0].LastScanAt == nil {
		t.Fatalf("expected asset risk_level=high & vulnerability_count=1 & last_scan_at!=nil, got %+v", assets[0])
	}

	// Closing the vulnerability via retest/status update must drop the asset risk level back to normal!
	if err := db.UpdateVulnerabilityRetestResult(vulnImport1.CreatedIDs[0], "fixed", "verified patched", ""); err != nil {
		t.Fatalf("UpdateVulnerabilityRetestResult: %v", err)
	}
	refreshedAsset, err := db.GetAsset(assets[0].ID, database.RBACListAccess{Scope: database.RBACScopeAll})
	if err != nil {
		t.Fatalf("GetAsset: %v", err)
	}
	if refreshedAsset.RiskLevel != "normal" {
		t.Fatalf("expected asset risk_level to drop to normal after fixing vulnerability, got %q", refreshedAsset.RiskLevel)
	}
}

func TestASMImportIsolatesProjectTargetsAndSuppressesDeletedAssetsOnResync(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "issue-16-asm.db")
	db, err := database.NewDB(dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	svc, err := NewService(db, dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	projectA, err := db.CreateProject(&database.Project{
		Name:      "Project A",
		ScopeJSON: `{"targets":["alpha.example"]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := db.CreateProject(&database.Project{
		Name:      "Project B",
		ScopeJSON: `{"targets":["beta.example"]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = projectA

	// Legacy remote tasks discovered by ListTasks must not auto-ingest into a clean workspace.
	svc.recordListedTasks(&Connection{Resource: &database.ASMResource{
		ID: "asmres_ss", Name: "ScopeSentry", Provider: ProviderScopeSentry,
	}}, map[string]interface{}{
		"tasks": map[string]interface{}{
			"data": map[string]interface{}{
				"list": []interface{}{
					map[string]interface{}{
						"id": "64b000000000000000000099", "name": "Old Project A Scan",
						"target": "alpha.example", "status": 3, "progress": 100,
					},
				},
			},
		},
	})
	legacyTask, err := db.FindASMTask("asmres_ss", "64b000000000000000000099")
	if err != nil || legacyTask == nil {
		t.Fatalf("expected legacy task recorded, err=%v", err)
	}
	if legacyTask.AutoIngest {
		t.Fatalf("legacy discovered remote task must default AutoIngest=false, got true")
	}

	// Project B runs a ScopeSentry scan for beta.example (25 beta assets + 1 leaked alpha asset from upstream fuzzy match).
	now := time.Now().UTC()
	taskB := &database.ASMTask{
		ID:             "asmtask_projb_25",
		ResourceID:     "asmres_ss",
		ResourceName:   "ScopeSentry",
		Provider:       ProviderScopeSentry,
		ProjectID:      projectB.ID,
		AutoIngest:     true,
		CreationSource: "task_center",
		RemoteTaskID:   "64b000000000000000000100",
		Name:           "Project B Scan",
		Target:         "beta.example",
		OptionsJSON:    "{}",
		Status:         "completed",
		Progress:       100,
		SummaryJSON:    "{}",
		DetailJSON:     "{}",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := db.CreateASMTask(taskB); err != nil {
		t.Fatal(err)
	}

	items := make([]database.ASMResultItem, 0, 26)
	for i := 1; i <= 25; i++ {
		host := "https://sub" + strconvItoa(i) + ".beta.example"
		items = append(items, database.ASMResultItem{
			TaskID:      taskB.ID,
			AssetType:   "site",
			ItemKey:     "beta-" + strconvItoa(i),
			ProviderKey: host,
			PayloadJSON: `{"url":"` + host + `","ip":"10.88.0.` + strconvItoa(i) + `","title":"Beta"}`,
			SearchText:  host,
			SortOrder:   i,
		})
	}
	// Upstream leaked asset from Project A
	items = append(items, database.ASMResultItem{
		TaskID:      taskB.ID,
		AssetType:   "site",
		ItemKey:     "leaked-alpha-6",
		ProviderKey: "https://asset6.alpha.example",
		PayloadJSON: `{"url":"https://asset6.alpha.example","ip":"10.77.0.6","title":"Project A Asset 6"}`,
		SearchText:  "asset6.alpha.example",
		SortOrder:   26,
	})
	if err := db.ReplaceASMResultItems(taskB.ID, "site", items); err != nil {
		t.Fatal(err)
	}
	for _, rt := range []string{"site", "domain", "ip", "service", "takeover", "vulnerability"} {
		count := 0
		if rt == "site" {
			count = len(items)
		}
		_ = db.UpsertASMResultSyncState(database.ASMResultSyncState{
			TaskID: taskB.ID, AssetType: rt, Status: "completed", ItemCount: count, SyncedAt: &now,
		})
	}

	svc.autoIngestLocalizedTaskToEcosystem(context.Background(), taskB)

	access := database.RBACListAccess{Scope: database.RBACScopeAll}
	assetsB, totalB, err := db.ListAssets(50, 0, database.AssetListFilter{ProjectID: projectB.ID}, access)
	if err != nil {
		t.Fatal(err)
	}
	if totalB != 25 {
		t.Fatalf("expected 25 beta assets in Project B without leaked alpha asset, got total=%d", totalB)
	}
	for _, a := range assetsB {
		if a.Domain == "asset6.alpha.example" {
			t.Fatalf("Project A asset leaked into Project B via ASM auto-ingest: %+v", a)
		}
	}

	// Deleting one asset and unbinding another in Project B must NOT repopulate when auto-ingest runs again!
	if err := db.DeleteAsset(assetsB[5].ID, access); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateAssetsProject([]string{assetsB[6].ID}, "", access); err != nil {
		t.Fatal(err)
	}

	svc.autoIngestLocalizedTaskToEcosystem(context.Background(), taskB)

	_, totalAfterResync, err := db.ListAssets(50, 0, database.AssetListFilter{ProjectID: projectB.ID}, access)
	if err != nil {
		t.Fatal(err)
	}
	if totalAfterResync != 23 {
		t.Fatalf("deleted/unbound ASM assets repopulated on background auto-ingest: got %d want 23", totalAfterResync)
	}
}

func strconvItoa(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string([]rune{rune('0' + n/10), rune('0' + n%10)})
}
