package pluginhub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"go.uber.org/zap"
)

func TestCheckCatalogUpdates24hCacheAndMockReleaseDetection(t *testing.T) {
	hits := 0
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://github.com/BaaRai/ARTEX/releases/tag/v9.9.9"}`))
	}))
	defer ghSrv.Close()
	restore := SetGitHubAPIBaseForTesting(ghSrv.URL)
	defer restore()

	tmp := t.TempDir()
	db, err := database.NewDB(filepath.Join(tmp, "ph.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mgr, err := New(db, config.PluginsConfig{}, tmp, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}

	items, err := mgr.CheckCatalogUpdates(context.Background(), true)
	if err != nil {
		t.Fatalf("CheckCatalogUpdates failed: %v", err)
	}
	foundArtex := false
	for _, it := range items {
		if it.ID == "artex" {
			foundArtex = true
			if !it.UpdateAvailable || it.LatestTag != "v9.9.9" {
				t.Fatalf("expected artex update_available=true latest=v9.9.9, got %+v", it)
			}
		}
	}
	if !foundArtex {
		t.Fatal("expected artex in catalog update list")
	}

	// Second call without forceRefresh must hit the 24h in-memory cache without re-querying GitHub.
	prevHits := hits
	if _, err := mgr.CheckCatalogUpdates(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if hits != prevHits {
		t.Fatalf("expected 24h cache hit (0 new HTTP requests), got %d -> %d", prevHits, hits)
	}
}
