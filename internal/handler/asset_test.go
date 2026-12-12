package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/database"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestAssetListPaginatesWithinProject(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.NewDB(filepath.Join(t.TempDir(), "asset-list-pagination.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	project, err := db.CreateProject(&database.Project{Name: "Paged Project", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	otherProject, err := db.CreateProject(&database.Project{Name: "Other Project", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}

	assets := make([]*database.Asset, 0, 8)
	for i := 1; i <= 7; i++ {
		assets = append(assets, &database.Asset{
			ProjectID: project.ID,
			IP:        fmt.Sprintf("192.0.2.%d", i),
			Port:      80,
			Protocol:  "http",
		})
	}
	assets = append(assets, &database.Asset{
		ProjectID: otherProject.ID,
		IP:        "198.51.100.1",
		Port:      443,
		Protocol:  "https",
	})
	unassigned := &database.Asset{IP: "203.0.113.2", Protocol: "ip"}
	assets = append(assets, unassigned)
	if _, err := db.UpsertAssets(assets, "", true); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	handler := NewAssetHandler(db, zap.NewNop())
	router.GET("/api/assets", handler.List)
	router.GET("/api/assets/selection", handler.Selection)
	request := httptest.NewRequest(http.MethodGet, "/api/assets?project_id="+project.ID+"&page=2&page_size=3", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Assets     []*database.Asset `json:"assets"`
		Total      int               `json:"total"`
		Page       int               `json:"page"`
		PageSize   int               `json:"page_size"`
		TotalPages int               `json:"total_pages"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Total != 7 || payload.Page != 2 || payload.PageSize != 3 || payload.TotalPages != 3 {
		t.Fatalf("unexpected pagination: total=%d page=%d page_size=%d total_pages=%d",
			payload.Total, payload.Page, payload.PageSize, payload.TotalPages)
	}
	if len(payload.Assets) != 3 {
		t.Fatalf("expected 3 assets on page 2, got %d", len(payload.Assets))
	}
	for _, asset := range payload.Assets {
		if asset.ProjectID != project.ID {
			t.Fatalf("asset from another project leaked into page: %#v", asset)
		}
	}

	for _, path := range []string{"/api/assets", "/api/assets/selection"} {
		response = httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?project_unassigned=true", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Total != 1 || len(payload.Assets) != 1 || payload.Assets[0].ID != unassigned.ID {
			t.Fatalf("%s returned assets outside the unassigned scope: %s", path, response.Body.String())
		}
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/assets?project_id="+project.ID+"&id="+assets[6].ID, nil))
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || payload.Total != 1 || len(payload.Assets) != 1 || payload.Assets[0].ID != assets[6].ID {
		t.Fatalf("exact asset lookup failed: %s", response.Body.String())
	}
}

func TestProjectAssetTrackingLargeBatchIsolationOrderingAndDeletion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.NewDB(filepath.Join(t.TempDir(), "issue-16-project-assets.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	targetsA := make([]string, 0, 25)
	batchA := make([]*database.Asset, 0, 25)
	for i := 1; i <= 25; i++ {
		host := fmt.Sprintf("https://asset%02d.proja.example", i)
		targetsA = append(targetsA, `"`+host+`"`)
		batchA = append(batchA, &database.Asset{
			Host:   host,
			Source: "manual-import",
		})
	}
	projectA, err := db.CreateProject(&database.Project{
		Name:      "Project A",
		Status:    "active",
		ScopeJSON: `{"targets":[` + fmt.Sprintf("%s", joinTestStrings(targetsA, ",")) + `]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range batchA {
		a.ProjectID = projectA.ID
	}
	if _, err := db.UpsertAssets(batchA, "", true); err != nil {
		t.Fatal(err)
	}

	// Unassigned asset that happens to appear in a tool output later; Project B must not hijack it.
	unassigned := &database.Asset{Host: "https://unassigned06.proja.example", Source: "manual-import"}
	if _, err := db.UpsertAssets([]*database.Asset{unassigned}, "", true); err != nil {
		t.Fatal(err)
	}

	projectB, err := db.CreateProject(&database.Project{
		Name:      "Project B",
		Status:    "active",
		ScopeJSON: `{"targets":["projb.example","https://app.projb.example"]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	convB, err := db.CreateConversation("Project B Recon", database.ConversationCreateMeta{ProjectID: projectB.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Tool output in Project B mentions foreign URLs from Project A and unassigned assets (e.g. from global listing or HTTP links).
	if _, err := db.Exec(
		`INSERT INTO tool_executions (id, conversation_id, tool_name, arguments, status, result, start_time, created_at)
		 VALUES ('exec_b1', ?, 'http_request', '{}', 'completed', ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		convB.ID,
		"Observed links: https://portal.projb.example/login https://asset06.proja.example/admin https://newleak.proja.example:8443/api https://unassigned06.proja.example/console",
	); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	h := NewAssetHandler(db, zap.NewNop())
	router.GET("/api/assets", h.List)
	router.POST("/api/assets/import", h.Import)
	router.DELETE("/api/assets/:id", h.Delete)
	router.POST("/api/assets/batch-delete", h.BatchDelete)
	router.PUT("/api/assets/project-binding", h.UpdateProjectBinding)

	listProject := func(pid string, page int) ([]*database.Asset, int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/assets?project_id=%s&page=%d&page_size=20&sync_project_scope=1", pid, page), nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/assets status=%d body=%s", rec.Code, rec.Body.String())
		}
		var out struct {
			Assets []*database.Asset `json:"assets"`
			Total  int               `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Assets, out.Total
	}

	// 1. Consecutive refreshes on Project A with 25 assets must preserve exact order and source metadata.
	firstPage1, totalA := listProject(projectA.ID, 1)
	firstPage2, _ := listProject(projectA.ID, 2)
	if totalA != 25 || len(firstPage1) != 20 || len(firstPage2) != 5 {
		t.Fatalf("expected 25 assets (20+5), got total=%d p1=%d p2=%d", totalA, len(firstPage1), len(firstPage2))
	}
	for _, a := range firstPage1 {
		if a.Source != "manual-import" {
			t.Fatalf("refresh clobbered asset source to %q on %s", a.Source, a.Host)
		}
	}
	for refresh := 0; refresh < 5; refresh++ {
		p1, tot := listProject(projectA.ID, 1)
		p2, _ := listProject(projectA.ID, 2)
		if tot != 25 {
			t.Fatalf("refresh %d total=%d", refresh, tot)
		}
		for i := range firstPage1 {
			if p1[i].ID != firstPage1[i].ID {
				t.Fatalf("refresh %d re-ordered page 1 at index %d: got %s want %s", refresh, i, p1[i].Host, firstPage1[i].Host)
			}
		}
		for i := range firstPage2 {
			if p2[i].ID != firstPage2[i].ID {
				t.Fatalf("refresh %d re-ordered page 2 at index %d: got %s want %s", refresh, i, p2[i].Host, firstPage2[i].Host)
			}
		}
	}

	// 2. Project B sync must materialize in-scope portal.projb.example & app.projb.example,
	//    but MUST NOT leak Project A's or unassigned foreign hosts from tool outputs.
	assetsB, _ := listProject(projectB.ID, 1)
	seenAppB, seenPortalB := false, false
	for _, a := range assetsB {
		if a.Domain == "asset06.proja.example" || a.Domain == "newleak.proja.example" || a.Domain == "unassigned06.proja.example" {
			t.Fatalf("foreign asset leaked into Project B: %+v", a)
		}
		if a.Domain == "app.projb.example" {
			seenAppB = true
		}
		if a.Domain == "portal.projb.example" {
			seenPortalB = true
		}
	}
	if !seenAppB || !seenPortalB {
		t.Fatalf("expected in-scope app.projb.example and portal.projb.example in Project B, got %+v", assetsB)
	}
	savedUnassigned, err := db.GetAsset(unassigned.ID, database.RBACListAccess{Scope: database.RBACScopeAll})
	if err != nil || savedUnassigned.ProjectID != "" {
		t.Fatalf("unassigned asset was hijacked: %+v err=%v", savedUnassigned, err)
	}

	// 3. Deleting assets in Project A must NOT repopulate on subsequent sync_project_scope=1 refreshes.
	delTarget := firstPage1[5] // e.g. asset06
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/assets/"+delTarget.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE status=%d body=%s", rec.Code, rec.Body.String())
	}

	batchDelBody := fmt.Sprintf(`{"asset_ids":[%q,%q]}`, firstPage1[6].ID, firstPage1[7].ID)
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/assets/batch-delete", strings.NewReader(batchDelBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch-delete status=%d body=%s", rec.Code, rec.Body.String())
	}

	_, totalAfterDelete := listProject(projectA.ID, 1)
	if totalAfterDelete != 22 {
		t.Fatalf("deleted assets repopulated on refresh: got total=%d want 22", totalAfterDelete)
	}

	// 4. Reassigning asset[8] to Project B and unbinding asset[9] to unassigned must NOT repopulate in Project A.
	rebindBody := fmt.Sprintf(`{"asset_ids":[%q],"project_id":%q}`, firstPage1[8].ID, projectB.ID)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/assets/project-binding", strings.NewReader(rebindBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rebind status=%d body=%s", rec.Code, rec.Body.String())
	}

	unbindBody := fmt.Sprintf(`{"asset_ids":[%q],"project_id":""}`, firstPage1[9].ID)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/assets/project-binding", strings.NewReader(unbindBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unbind status=%d body=%s", rec.Code, rec.Body.String())
	}

	_, totalAfterRebind := listProject(projectA.ID, 1)
	if totalAfterRebind != 20 {
		t.Fatalf("reassigned/unbound assets repopulated into Project A: got total=%d want 20", totalAfterRebind)
	}

	// 5. Explicit manual re-import of the previously deleted asset into Project A must clear suppression and succeed.
	reimportBody := fmt.Sprintf(`{"assets":[{"host":%q,"project_id":%q}],"source":"manual"}`, delTarget.Host, projectA.ID)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/assets/import", strings.NewReader(reimportBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reimport status=%d body=%s", rec.Code, rec.Body.String())
	}
	_, totalAfterReimport := listProject(projectA.ID, 1)
	if totalAfterReimport != 21 {
		t.Fatalf("explicit reimport failed to restore deleted asset: got total=%d want 21", totalAfterReimport)
	}
}

func joinTestStrings(items []string, sep string) string {
	return strings.Join(items, sep)
}
