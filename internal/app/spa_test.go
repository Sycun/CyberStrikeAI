package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSPABuildArtifacts verifies that frontend build artifacts are committed to the repository:
// The homepage must reference hashed assets under /static/app/assets/, and these files must actually exist.
// Frontend source is in web/frontend; build command: npm run --prefix web/frontend build.
func TestSPABuildArtifacts(t *testing.T) {
	root := filepath.Join("..", "..", "web", "static", "app")
	indexPath := filepath.Join(root, "index.html")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("frontend build artifact missing %s: %v", indexPath, err)
	}
	html := string(index)
	if !strings.Contains(html, `<div id="root">`) {
		t.Fatalf("index.html missing React mount point: %s", indexPath)
	}

	assetPattern := regexp.MustCompile(`(?:src|href)="(/static/app/[^"]+)"`)
	matches := assetPattern.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		t.Fatalf("index.html does not reference any build assets: %s", indexPath)
	}
	staticRoot := filepath.Join("..", "..", "web", "static")
	for _, match := range matches {
		relative := strings.TrimPrefix(match[1], "/static/")
		if strings.HasPrefix(relative, "favicon") || strings.HasPrefix(relative, "site.webmanifest") {
			continue
		}
		assetPath := filepath.Join(staticRoot, filepath.FromSlash(relative))
		if _, err := os.Stat(assetPath); err != nil {
			t.Fatalf("asset referenced by index.html does not exist: %s", assetPath)
		}
	}
}

// TestSPAEntryDoesNotDependOnLegacyTemplates prevents the page from falling back to Go template rendering.
func TestSPAEntryDoesNotDependOnLegacyTemplates(t *testing.T) {
	source, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	code := string(source)
	if strings.Contains(code, "LoadHTMLGlob") {
		t.Fatal("app.go still loads Go templates; the frontend should be served uniformly from web/static/app")
	}
	if !strings.Contains(code, `c.File("./web/static/app/index.html")`) {
		t.Fatal("app.go does not serve the frontend entry via c.File")
	}
}
