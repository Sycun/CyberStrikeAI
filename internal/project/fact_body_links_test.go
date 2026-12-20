package project

import (
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

func TestParseLinksFromBodyDependsOn(t *testing.T) {
	t.Parallel()
	// English headings are the default; legacy Chinese headings are still accepted.
	for _, body := range []string{
		"## Related\n- Depends on: target/api\n- Related fact_key: auth/session",
		"## \u5173\u8054\n- \u4f9d\u8d56\u4e8b\u5b9e: target/api\n- \u76f8\u5173 fact_key: auth/session",
	} {
		links := ParseLinksFromBody(body)
		if len(links) != 2 {
			t.Fatalf("want 2 links for %q, got %d", body, len(links))
		}
	}
}

func TestSyncBodyLinksSection(t *testing.T) {
	t.Parallel()
	body := "## Conclusion\nx\n\n## Related\n- Depends on: old/key"
	edges := []*database.ProjectFactEdge{{EdgeType: "discovered_on", SourceFactKey: "target/a"}}
	out := SyncBodyLinksSection(body, edges)
	if !strings.Contains(out, "discovered_on: target/a") {
		t.Fatalf("missing synced edge: %q", out)
	}
	if !strings.Contains(out, "## Related") || strings.Contains(out, "## \u5173\u8054") {
		t.Fatalf("expected English Related section: %q", out)
	}

	// A legacy Chinese Related section is still recognized and upgraded in place.
	legacy := "## \u7ed3\u8bba\nx\n\n## \u5173\u8054\n- \u4f9d\u8d56\u4e8b\u5b9e: old/key"
	legacyOut := SyncBodyLinksSection(legacy, edges)
	if !strings.Contains(legacyOut, "discovered_on: target/a") || strings.Contains(legacyOut, "old/key") {
		t.Fatalf("missing synced edge in legacy body: %q", legacyOut)
	}
}

func TestFactGraphIntegration(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	db, err := database.NewDB(dbPath, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	p, err := db.CreateProject(&database.Project{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct{ key, cat, summary string }{
		{"target/root", "target", "root"},
		{"finding/x", "finding", "finding x"},
	} {
		_, err := db.UpsertProjectFact(&database.ProjectFact{
			ProjectID: p.ID, FactKey: spec.key, Category: spec.cat, Summary: spec.summary, Confidence: "confirmed",
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := db.ReplaceIncomingProjectFactEdges(p.ID, "finding/x", []database.ProjectFactEdgeFromInput{
		{From: "target/root", Type: "discovered_on"},
	}); err != nil {
		t.Fatal(err)
	}
	graph, err := BuildProjectFactGraph(db, p.ID, "path", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) < 2 || len(graph.Edges) < 1 {
		t.Fatalf("expected graph nodes/edges, got %d/%d", len(graph.Nodes), len(graph.Edges))
	}
}
