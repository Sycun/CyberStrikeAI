package asm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

func minimalWebPBytes() []byte {
	// Valid RIFF....WEBP header recognized by imageContentType.
	return []byte{'R', 'I', 'F', 'F', 0x10, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' ', 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
}

func TestLunaFoxAdapterProtocolAndEndToEndSync(t *testing.T) {
	const jwtToken = "lunafox-jwt-access-token"

	profilePayload := `{
		"name": "scanWorkflows/default/profile",
		"scanWorkflow": "scanWorkflows/default",
		"configuration": {
			"steps": {
				"subdomain_discovery": {
					"enabled": true,
					"engineConfig": {
						"recon": {"enabled": true, "timeout": 7200, "threads": 10},
						"bruteforce": {
							"enabled": false,
							"timeout": 28800,
							"wordlist": "subdomains-top1million-110000.txt",
							"resolvers": "resolvers.txt",
							"threads": 100,
							"rate-limit": 150
						},
						"resolve": {
							"enabled": true,
							"timeout": 14400,
							"threads": 100,
							"rate-limit": 150,
							"resolvers": "resolvers.txt"
						}
					}
				},
				"port_scan": {
					"enabled": true,
					"engineConfig": {
						"naabu_active": {
							"enabled": true,
							"timeout": 3600,
							"threads": 10,
							"port-mode": "top-and-custom",
							"ports": "",
							"top-ports": "100",
							"rate": 100
						},
						"naabu_passive": {"enabled": true, "timeout": 3600}
					}
				},
				"website_discovery": {
					"enabled": true,
					"engineConfig": {
						"httpx": {"enabled": true, "threads": 25, "rate-limit": 150, "request-timeout": 10, "retries": 1}
					}
				},
				"fingerprint_detection": {
					"enabled": true,
					"engineConfig": {
						"observer_ward": {"enabled": true, "threads": 25, "request-timeout": 10}
					}
				},
				"url_collection": {
					"enabled": true,
					"engineConfig": {
						"waymore": {"enabled": true, "timeout": 28800},
						"katana": {"enabled": true, "depth": 3, "concurrency": 10, "rate-limit": 30, "request-timeout": 10}
					}
				},
				"directory_scan": {
					"enabled": true,
					"engineConfig": {
						"ffuf": {"enabled": true, "wordlist": "dir_default.txt", "threads": 10, "rate": 0, "request-timeout": 10}
					}
				},
				"screenshot": {
					"enabled": true,
					"engineConfig": {
						"capture": {"enabled": true, "page-timeout": 15, "concurrency": 5}
					}
				},
				"nuclei_vulnerability": {
					"enabled": false,
					"engineConfig": {
						"nuclei": {
							"enabled": true,
							"scan-targets": ["website"],
							"concurrency": 25,
							"rate-limit": 150,
							"request-timeout": 5,
							"severity": ["medium", "high", "critical"],
							"tags": []
						}
					}
				}
			}
		}
	}`

	var stopped, deleted bool
	var subdomainPagesRequested []int

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/blob") {
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(minimalWebPBytes())
			return
		}
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path == "/v1/sessions" && r.Method == http.MethodPost {
			var login map[string]string
			if err := json.NewDecoder(r.Body).Decode(&login); err != nil {
				t.Errorf("decode login: %v", err)
			}
			if login["username"] != "admin" || login["password"] != "secret" {
				http.Error(w, `{"error":"Invalid username or password"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"accessToken":"` + jwtToken + `","refreshToken":"ref","expiresIn":3600,"user":{"id":1,"username":"admin","email":"admin@example.test"}}`))
			return
		}

		if r.Header.Get("Authorization") != "Bearer "+jwtToken {
			http.Error(w, `{"error":"Authorization header required"}`, http.StatusUnauthorized)
			return
		}

		parsePage := func() int {
			tok := r.URL.Query().Get("pageToken")
			if tok == "" {
				return 1
			}
			raw, err := base64.RawURLEncoding.DecodeString(tok)
			if err != nil || !strings.HasPrefix(string(raw), "page:") {
				t.Errorf("invalid LunaFox pageToken %q", tok)
				return 1
			}
			var p int
			_, _ = fmt.Sscanf(string(raw), "page:%d", &p)
			return p
		}

		switch {
		case r.URL.Path == "/v1/users/current" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":1,"username":"admin","email":"admin@example.test"}`))
		case r.URL.Path == "/v1/scanWorkflows" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[{"name":"scanWorkflows/default","displayName":"Default Scan","description":"Built-in workflow","isBuiltin":true,"isExecutable":true}],"totalSize":1}`))
		case r.URL.Path == "/v1/scanWorkflows/default" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"name":"scanWorkflows/default","displayName":"Default Scan","description":"Built-in workflow","isBuiltin":true,"isExecutable":true}`))
		case r.URL.Path == "/v1/scanWorkflows/default/profile" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(profilePayload))
		case r.URL.Path == "/v1/engines" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[{"name":"engines/engine.lunafox.port_scan","engineId":"engine.lunafox.port_scan","packageVersion":"1.0.0"}],"totalSize":1}`))
		case r.URL.Path == "/v1/wordlists" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[
				{"id":11,"name":"wordlists/11","fileName":"resolvers.txt","lineCount":50},
				{"id":12,"name":"wordlists/12","fileName":"subdomains-top1million-110000.txt","lineCount":110000},
				{"id":13,"name":"wordlists/13","fileName":"dir_default.txt","lineCount":4000}
			],"totalSize":3}`))
		case r.URL.Path == "/v1/admin/agents" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[{"id":3,"name":"agents/3","displayName":"Worker-03","status":"online"}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans:quickCreate" && r.Method == http.MethodPost:
			var body map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode quickCreate: %v", err)
			}
			if body["scanWorkflow"] != "scanWorkflows/default" {
				t.Errorf("unexpected scanWorkflow: %v", body["scanWorkflow"])
			}
			if body["inputSource"] != "scanSnapshot" {
				t.Errorf("unexpected inputSource: %v", body["inputSource"])
			}
			if body["agent"] != "agents/3" {
				t.Errorf("unexpected agent: %v", body["agent"])
			}
			targets, _ := body["targets"].([]interface{})
			if len(targets) != 2 || targets[0] != "example.test" || targets[1] != "api.example.test" {
				t.Errorf("unexpected targets: %#v", body["targets"])
			}
			steps := valueMap(pathValue(body, "configuration", "steps"))
			// directory_scan was disabled by caller -> LunaFox requires {"enabled": false} with NO engineConfig!
			dirStep := valueMap(steps["directory_scan"])
			if dirStep == nil || dirStep["enabled"] != false || len(dirStep) != 1 {
				t.Errorf("disabled step must omit engineConfig, got: %#v", dirStep)
			}
			// subdomain_discovery resolve.resolvers must be canonical "wordlists/11"
			if got := pathValue(steps, "subdomain_discovery", "engineConfig", "resolve", "resolvers"); got != "wordlists/11" {
				t.Errorf("expected canonical resolvers wordlists/11, got %v", got)
			}
			// port_scan custom ports must switch port-mode to custom
			if got := pathValue(steps, "port_scan", "engineConfig", "naabu_active", "port-mode"); got != "custom" {
				t.Errorf("expected port-mode custom, got %v", got)
			}
			if got := pathValue(steps, "port_scan", "engineConfig", "naabu_active", "ports"); got != "80,443,8443" {
				t.Errorf("expected ports 80,443,8443, got %v", got)
			}
			// nuclei_scan=true must enable nuclei_vulnerability and clamp concurrency <= 100
			if got := pathValue(steps, "nuclei_vulnerability", "enabled"); got != true {
				t.Errorf("expected nuclei_vulnerability enabled, got %v", got)
			}
			if got := numberInt(pathValue(steps, "nuclei_vulnerability", "engineConfig", "nuclei", "concurrency")); got != 100 {
				t.Errorf("expected nuclei concurrency clamped to 100, got %v", got)
			}
			// screenshot concurrency must be clamped <= 20
			if got := numberInt(pathValue(steps, "screenshot", "engineConfig", "capture", "concurrency")); got != 20 {
				t.Errorf("expected screenshot concurrency clamped to 20, got %v", got)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{
				"count": 2,
				"scans": [
					{"id": 42, "name": "scans/42", "scanWorkflow": "scanWorkflows/default", "plannedEngineIds": ["engine.lunafox.port_scan"], "status": "pending", "progress": 0, "target": {"id": 1, "name": "example.test", "displayName": "example.test", "type": "domain"}},
					{"id": 43, "name": "scans/43", "scanWorkflow": "scanWorkflows/default", "plannedEngineIds": ["engine.lunafox.port_scan"], "status": "pending", "progress": 0, "target": {"id": 2, "name": "api.example.test", "displayName": "api.example.test", "type": "domain"}}
				]
			}`))
		case r.URL.Path == "/v1/scans/42" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{
				"id": 42, "name": "scans/42", "scanWorkflow": "scanWorkflows/default",
				"plannedEngineIds": ["engine.lunafox.subdomain_discovery", "engine.lunafox.port_scan", "engine.lunafox.nuclei_vulnerability"],
				"status": "completed", "progress": 100, "currentStage": "nuclei_vulnerability",
				"target": {"id": 1, "name": "example.test", "displayName": "example.test", "type": "domain"},
				"cachedStats": {"subdomainsCount": 2, "websitesCount": 1, "ipsCount": 1, "vulnsTotal": 1}
			}`))
		case r.URL.Path == "/v1/scans" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[{"id":42,"name":"scans/42","status":"completed","progress":100,"target":{"id":1,"name":"example.test"}}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42/websites":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"scanId":42,"name":"scans/42/websiteSnapshots/1","url":"https://portal.example.test:8443","host":"portal.example.test","title":"LunaFox Portal","statusCode":200,"webserver":"nginx/1.25","tech":["Vue","Nginx"]}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42/subdomains":
			p := parsePage()
			subdomainPagesRequested = append(subdomainPagesRequested, p)
			if p == 1 {
				items := make([]string, 0, 100)
				items = append(items, `{"id":1,"scanId":42,"name":"scans/42/subdomainSnapshots/1","dnsName":"portal.example.test"}`)
				for i := 2; i <= 100; i++ {
					items = append(items, fmt.Sprintf(`{"id":%d,"scanId":42,"name":"scans/42/subdomainSnapshots/%d","dnsName":"sub%d.example.test"}`, i, i, i))
				}
				nextTok := base64.RawURLEncoding.EncodeToString([]byte("page:2"))
				_, _ = w.Write([]byte(fmt.Sprintf(`{"results":[%s],"nextPageToken":%q,"totalSize":101}`, strings.Join(items, ","), nextTok)))
			} else {
				_, _ = w.Write([]byte(`{"results":[{"id":101,"scanId":42,"name":"scans/42/subdomainSnapshots/101","dnsName":"page2.example.test"}],"totalSize":101}`))
			}
		case r.URL.Path == "/v1/scans/42/hostPorts":
			_, _ = w.Write([]byte(`{"results":[{"id":5,"scanId":42,"name":"scans/42/hostPortSnapshots/5","host":"portal.example.test","ip":"198.51.100.10","port":8443}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42/endpoints":
			_, _ = w.Write([]byte(`{"results":[{"id":7,"scanId":42,"name":"scans/42/endpointSnapshots/7","url":"https://portal.example.test:8443/api/v1/health","host":"portal.example.test","statusCode":200,"webserver":"nginx"}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42/directories":
			_, _ = w.Write([]byte(`{"results":[],"totalSize":0}`))
		case r.URL.Path == "/v1/scans/42/screenshots":
			_, _ = w.Write([]byte(`{"results":[{"id":9,"scanId":42,"name":"scans/42/screenshotSnapshots/9","url":"https://portal.example.test:8443","statusCode":200}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42/vulnerabilities":
			_, _ = w.Write([]byte(`{"results":[{
				"id": 15, "scanId": 42, "name": "scans/42/vulnerabilitySnapshots/15",
				"url": "https://portal.example.test:8443/actuator/env",
				"vulnType": "spring-boot-actuator-env",
				"severity": "high",
				"source": "nuclei",
				"description": "Spring Boot Actuator env endpoint exposed",
				"rawOutput": {
					"template-id": "CVE-2026-0001",
					"info": {"name": "Spring Boot Actuator Env Exposure", "remediation": "Restrict management endpoints"},
					"matched-at": "https://portal.example.test:8443/actuator/env",
					"curl-command": "curl -k https://portal.example.test:8443/actuator/env"
				}
			}],"totalSize":1}`))
		case r.URL.Path == "/v1/scans/42:stop" && r.Method == http.MethodPost:
			stopped = true
			_, _ = w.Write([]byte(`{"revokedTaskCount":2}`))
		case r.URL.Path == "/v1/scans/42" && r.Method == http.MethodDelete:
			deleted = true
			_, _ = w.Write([]byte(`{"scanId":42,"deletedCount":1,"deletedScans":["scans/42"]}`))
		default:
			t.Errorf("unhandled mock LunaFox route: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dbPath := filepath.Join(t.TempDir(), "lunafox_asm.db")
	db, err := database.NewDB(dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("new db: %v", err)
	}
	defer db.Close()

	svc, err := NewService(db, dbPath, zap.NewNop())
	if err != nil {
		t.Fatalf("new asm service: %v", err)
	}

	ctx := context.Background()
	verifyTLS := false
	res, err := svc.CreateResource(CreateResourceInput{
		Name:       "月狐测试节点",
		Provider:   "月狐",
		BaseURL:    server.URL,
		Username:   "admin",
		Credential: "secret",
		AuthType:   "password",
		VerifyTLS:  &verifyTLS,
	})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	if res.Provider != ProviderLunaFox {
		t.Fatalf("expected normalized provider %q, got %q", ProviderLunaFox, res.Provider)
	}

	if _, err := svc.TestConnection(ctx, res.ID); err != nil {
		t.Fatalf("test connection: %v", err)
	}

	allOpts, err := svc.ListTaskOptions(ctx, res.ID, TaskOptionFilter{Kind: "all", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list all task options: %v", err)
	}
	allRes, ok := allOpts.(AllTaskOptionsResult)
	if !ok || allRes.Partial {
		t.Fatalf("expected complete all options result, got %#v", allOpts)
	}
	if _, skipped := func() (TaskOptionSkip, bool) {
		for _, s := range allRes.SkippedKinds {
			if s.Kind == "workflow_detail" {
				return s, true
			}
		}
		return TaskOptionSkip{}, false
	}(); !skipped {
		t.Fatalf("expected workflow_detail to be skipped in kind=all: %#v", allRes.SkippedKinds)
	}

	wfDetail, err := svc.ListTaskOptions(ctx, res.ID, TaskOptionFilter{Kind: "workflow_detail", ID: "default"})
	if err != nil || !strings.Contains(fmt.Sprint(wfDetail), "subdomain_discovery") {
		t.Fatalf("workflow_detail failed: val=%#v err=%v", wfDetail, err)
	}

	created, err := svc.CreateTask(ctx, res.ID, TaskRequest{
		Name:   "LunaFox 联调扫描",
		Target: "example.test\napi.example.test",
		Options: map[string]interface{}{
			"scan_workflow":  "default",
			"input_source":   "scanSnapshot",
			"agent":          "3",
			"ports":          "80,443,8443",
			"directory_scan": false,
			"nuclei_scan":    true,
			"concurrency":    120,
			"rate_limit":     200,
		},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	createdMap := valueMap(created)
	localIDs := historyStringSlice(createdMap["local_task_ids"])
	if len(localIDs) != 2 {
		t.Fatalf("expected 2 recorded local tasks for 2 quickCreate targets, got %#v", createdMap)
	}

	syncedTask, err := svc.SyncTaskHistory(ctx, localIDs[0])
	if err != nil {
		t.Fatalf("sync task history: %v", err)
	}
	if syncedTask.Status != "completed" || syncedTask.Target != "example.test" {
		t.Fatalf("unexpected synced task state: status=%q target=%q", syncedTask.Status, syncedTask.Target)
	}
	if numberInt(syncedTask.Summary["subdomainsCount"]) != 2 {
		t.Fatalf("expected cachedStats mapped to summary, got %#v", syncedTask.Summary)
	}

	syncView, err := svc.SyncTaskResults(ctx, localIDs[0])
	if err != nil {
		t.Fatalf("sync task results: %v", err)
	}
	if syncView.Status != "completed" {
		t.Fatalf("expected completed result sync, got %#v", syncView)
	}
	if len(subdomainPagesRequested) != 2 || subdomainPagesRequested[0] != 1 || subdomainPagesRequested[1] != 2 {
		t.Fatalf("expected multi-page cursor pagination [1, 2] via totalSize/pageToken, got %v", subdomainPagesRequested)
	}

	shotRes, err := svc.SyncTaskScreenshots(ctx, localIDs[0])
	if err != nil || len(shotRes.Screenshots) != 1 {
		t.Fatalf("expected 1 cached WebP screenshot, got res=%#v err=%v", shotRes, err)
	}
	if shotRes.Screenshots[0].Label != "https://portal.example.test:8443" {
		t.Fatalf("expected screenshot label to be target URL instead of AIP path, got %q", shotRes.Screenshots[0].Label)
	}

	// Verify auto-ingested unified assets & vulnerabilities
	assets, totalAssets, err := db.ListAssets(200, 0, database.AssetListFilter{Source: "asm:lunafox"}, database.RBACListAccess{Scope: database.RBACScopeAll})
	if err != nil {
		t.Fatalf("list ingested assets: %v", err)
	}
	if totalAssets < 101 {
		t.Fatalf("expected at least 101 ingested LunaFox assets (including page 2 subdomain), got %d", totalAssets)
	}
	foundPage2Domain := false
	for _, a := range assets {
		if strings.Contains(a.Host, "subdomainSnapshots") || strings.Contains(a.Domain, "subdomainSnapshots") {
			t.Fatalf("AIP resource path leaked into asset domain/host: %#v", a)
		}
		if a.Domain == "page2.example.test" {
			foundPage2Domain = true
		}
	}
	if !foundPage2Domain {
		t.Fatalf("page 2 subdomain page2.example.test was not imported into Asset Library")
	}

	vulns, err := db.ListVulnerabilities(20, 0, database.VulnerabilityListFilter{})
	if err != nil || len(vulns) != 1 {
		t.Fatalf("expected 1 ingested LunaFox vulnerability, got count=%d err=%v", len(vulns), err)
	}
	if vulns[0].Title != "Spring Boot Actuator Env Exposure" || vulns[0].Severity != "high" {
		t.Fatalf("unexpected vulnerability title/severity: %#v", vulns[0])
	}
	if !strings.Contains(vulns[0].Evidence, "CVE-2026-0001") || !strings.Contains(vulns[0].ReproSteps, "curl -k") {
		t.Fatalf("expected rawOutput Nuclei fields in vulnerability evidence/repro: %#v", vulns[0])
	}

	if _, err := svc.StopTask(ctx, res.ID, localIDs[0]); err != nil || !stopped {
		t.Fatalf("stop task failed: stopped=%v err=%v", stopped, err)
	}
	if _, err := svc.ManageTask(ctx, res.ID, TaskManageRequest{Action: "delete", TaskID: "42"}); err != nil || !deleted {
		t.Fatalf("delete task failed: deleted=%v err=%v", deleted, err)
	}
}
