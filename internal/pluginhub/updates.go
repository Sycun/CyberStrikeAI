package pluginhub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/pluginhub/catalog"
)

const catalogUpdateCacheTTL = 24 * time.Hour

type CatalogUpdateInfo struct {
	ID              string    `json:"id"`
	Repository      string    `json:"repository"`
	CurrentVersion  string    `json:"current_version"`
	LatestTag       string    `json:"latest_tag"`
	LatestURL       string    `json:"latest_url,omitempty"`
	UpdateAvailable bool      `json:"update_available"`
	CheckedAt       time.Time `json:"checked_at"`
	Error           string    `json:"error,omitempty"`
}

type catalogUpdateCache struct {
	mu          sync.Mutex
	checkedAt   time.Time
	items       map[string]CatalogUpdateInfo
	apiBaseURL  string
	httpClient  *http.Client
}

var globalUpdateCache = &catalogUpdateCache{
	apiBaseURL: "https://api.github.com",
	httpClient: &http.Client{Timeout: 8 * time.Second},
}

// SetGitHubAPIBaseForTesting overrides the GitHub API base URL in unit tests.
func SetGitHubAPIBaseForTesting(baseURL string) func() {
	globalUpdateCache.mu.Lock()
	prev := globalUpdateCache.apiBaseURL
	globalUpdateCache.apiBaseURL = strings.TrimRight(baseURL, "/")
	globalUpdateCache.checkedAt = time.Time{}
	globalUpdateCache.items = nil
	globalUpdateCache.mu.Unlock()
	return func() {
		globalUpdateCache.mu.Lock()
		globalUpdateCache.apiBaseURL = prev
		globalUpdateCache.checkedAt = time.Time{}
		globalUpdateCache.items = nil
		globalUpdateCache.mu.Unlock()
	}
}

func parseGitHubOwnerRepo(repoURL string) (string, string, bool) {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func normalizeSemverLoose(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	return strings.ReplaceAll(v, "+", ".")
}

func toManifestSemver(tag string) string {
	raw := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	raw = strings.TrimPrefix(raw, "V")
	parts := strings.Split(raw, ".")
	if len(parts) > 3 {
		return strings.Join(parts[:3], ".") + "+" + strings.Join(parts[3:], ".")
	}
	return raw
}

// CheckCatalogUpdates returns cached (24h cadence) or fresh upstream release metadata
// for every active catalog entry backed by a GitHub repository.
func (m *Manager) CheckCatalogUpdates(ctx context.Context, forceRefresh bool) ([]CatalogUpdateInfo, error) {
	entries, _, err := m.ListCatalog(ctx)
	if err != nil {
		return nil, err
	}

	globalUpdateCache.mu.Lock()
	if !forceRefresh && globalUpdateCache.items != nil && time.Since(globalUpdateCache.checkedAt) < catalogUpdateCacheTTL {
		out := make([]CatalogUpdateInfo, 0, len(entries))
		for _, e := range entries {
			if info, ok := globalUpdateCache.items[e.ID]; ok {
				out = append(out, info)
			}
		}
		globalUpdateCache.mu.Unlock()
		return out, nil
	}
	apiBase := globalUpdateCache.apiBaseURL
	client := globalUpdateCache.httpClient
	globalUpdateCache.mu.Unlock()

	results := make([]CatalogUpdateInfo, 0, len(entries))
	cacheMap := make(map[string]CatalogUpdateInfo, len(entries))
	now := time.Now().UTC()

	for _, entry := range entries {
		curVer := strings.TrimSpace(entry.Revision)
		if rawManifest, ok := m.CatalogManifest(ctx, entry.ID); ok {
			if v := extractManifestVersion(rawManifest); v != "" {
				curVer = v
			}
		}
		info := CatalogUpdateInfo{
			ID:             entry.ID,
			Repository:     entry.Repository,
			CurrentVersion: curVer,
			CheckedAt:      now,
		}
		owner, repo, ok := parseGitHubOwnerRepo(entry.Repository)
		if !ok {
			cacheMap[entry.ID] = info
			results = append(results, info)
			continue
		}
		endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", apiBase, url.PathEscape(owner), url.PathEscape(repo))
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			info.Error = reqErr.Error()
			cacheMap[entry.ID] = info
			results = append(results, info)
			continue
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "CyberStrikeAI-PluginHub")
		resp, doErr := client.Do(req)
		if doErr != nil {
			info.Error = "upstream_unreachable"
			cacheMap[entry.ID] = info
			results = append(results, info)
			continue
		}
		var payload struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if resp.StatusCode == http.StatusOK {
			_ = json.NewDecoder(resp.Body).Decode(&payload)
			info.LatestTag = strings.TrimSpace(payload.TagName)
			info.LatestURL = strings.TrimSpace(payload.HTMLURL)
			if info.LatestTag != "" && curVer != "" && normalizeSemverLoose(info.LatestTag) != normalizeSemverLoose(curVer) {
				info.UpdateAvailable = true
			} else if info.LatestTag != "" && curVer == "" {
				info.UpdateAvailable = true
			}
		} else {
			info.Error = fmt.Sprintf("http_%d", resp.StatusCode)
		}
		_ = resp.Body.Close()
		cacheMap[entry.ID] = info
		results = append(results, info)
	}

	globalUpdateCache.mu.Lock()
	globalUpdateCache.checkedAt = now
	globalUpdateCache.items = cacheMap
	globalUpdateCache.mu.Unlock()
	return results, nil
}

func extractManifestVersion(raw []byte) string {
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "version:") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "version:"))
			return strings.Trim(val, `"'`)
		}
	}
	var obj struct {
		Metadata struct {
			Version string `json:"version"`
		} `json:"metadata"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Metadata.Version != "" {
		return obj.Metadata.Version
	}
	return ""
}

// RewriteManifestForRelease updates a catalog manifest's metadata.version and
// matching container image tag so a one-click catalog upgrade re-plans cleanly.
func RewriteManifestForRelease(entry catalog.Entry, rawManifest []byte, latestTag string) []byte {
	tag := strings.TrimSpace(latestTag)
	if len(rawManifest) == 0 || tag == "" {
		return rawManifest
	}
	curVer := extractManifestVersion(rawManifest)
	text := string(rawManifest)
	manifestVer := toManifestSemver(tag)
	if curVer != "" {
		text = strings.Replace(text, `version: "`+curVer+`"`, `version: "`+manifestVer+`"`, 1)
		text = strings.Replace(text, `version: '`+curVer+`'`, `version: '`+manifestVer+`'`, 1)
		text = strings.Replace(text, `:`+curVer, `:`+tag, -1)
		text = strings.Replace(text, `:v`+normalizeSemverLoose(curVer), `:`+tag, -1)
	}
	return []byte(text)
}
