// Package sessionvault holds live authenticated browser sessions (Normal + Incognito jars)
// strictly in process RAM so AuthMatrix and deterministic Go verifiers can replay
// authenticated endpoints across identities (including SSO/MFA/Passkeys) without
// writing cookies/tokens to SQLite or exposing raw credentials to the LLM.
package sessionvault

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	labelPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)
	reservedLabels = map[string]bool{
		"anon":       true,
		"signed_out": true,
		"signed-out": true,
	}
	defaultVault atomic.Pointer[Vault]
)

const DefaultSessionIdleTTL = 8 * time.Hour

type CookieEntry struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain"`
	Path   string `json:"path,omitempty"`
}

type SyncInput struct {
	Label        string            `json:"label"`
	Jar          string            `json:"jar"` // normal | incognito | custom
	ProjectID    string            `json:"project_id,omitempty"`
	AllowedHosts []string          `json:"allowed_hosts"`
	Cookies      []CookieEntry     `json:"cookies"`
	TokenHeaders map[string]string `json:"token_headers"`
}

// SessionMeta is the strictly secret-free projection exposed to LLM tools and UI status bars.
type SessionMeta struct {
	Label        string    `json:"label"`
	Jar          string    `json:"jar"`
	ProjectID    string    `json:"project_id,omitempty"`
	Sites        []string  `json:"sites"`
	CookieCount  int       `json:"cookie_count"`
	TokenHeaders []string  `json:"token_headers"`
	UpdatedAt    time.Time `json:"updated_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type storedSession struct {
	ownerID      string
	projectID    string
	label        string
	jar          string
	allowedHosts []string
	cookies      []CookieEntry
	tokenHeaders map[string]string
	updatedAt    time.Time
	expiresAt    time.Time
}

type Vault struct {
	mu       sync.RWMutex
	ttl      time.Duration
	sessions map[string]*storedSession // key: ownerID + "\x00" + label
}

func New(ttl time.Duration) *Vault {
	if ttl <= 0 {
		ttl = DefaultSessionIdleTTL
	}
	return &Vault{
		ttl:      ttl,
		sessions: make(map[string]*storedSession),
	}
}

func Default() *Vault {
	if v := defaultVault.Load(); v != nil {
		return v
	}
	v := New(DefaultSessionIdleTTL)
	if defaultVault.CompareAndSwap(nil, v) {
		return v
	}
	return defaultVault.Load()
}

func SetDefault(v *Vault) {
	defaultVault.Store(v)
}

func ValidateLabel(label string) error {
	l := strings.TrimSpace(label)
	if !labelPattern.MatchString(l) {
		return errors.New("会话标签须匹配 ^[A-Za-z0-9_-]{1,24}$")
	}
	if reservedLabels[strings.ToLower(l)] {
		return fmt.Errorf("会话标签 %q 为系统保留匿名标签", l)
	}
	return nil
}

func vaultKey(ownerID, label string) string {
	return strings.TrimSpace(ownerID) + "\x00" + strings.ToLower(strings.TrimSpace(label))
}

func cookieDomainMatchesAllowed(cookieDomain string, patterns []string) bool {
	if hostMatchesAllowed(cookieDomain, patterns) {
		return true
	}
	d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(cookieDomain), "."))
	if d == "" {
		return false
	}
	for _, raw := range patterns {
		clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "*.")
		if clean == d || strings.HasSuffix(clean, "."+d) {
			return true
		}
	}
	return false
}

func hostMatchesAllowed(targetHost string, patterns []string) bool {
	h := strings.ToLower(strings.TrimSpace(targetHost))
	if idx := strings.IndexByte(h, ':'); idx > 0 && !strings.Contains(h, "]") {
		h = h[:idx]
	}
	h = strings.Trim(h, "[]")
	if h == "" {
		return false
	}
	for _, raw := range patterns {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "*.") {
			suffix := p[1:] // ".domain.tld"
			if strings.HasSuffix(h, suffix) && len(h) > len(suffix) {
				return true
			}
		} else if h == p {
			return true
		}
	}
	return false
}

func (v *Vault) Put(ownerID string, in SyncInput) (SessionMeta, error) {
	if strings.TrimSpace(ownerID) == "" {
		return SessionMeta{}, errors.New("owner_id is required")
	}
	if err := ValidateLabel(in.Label); err != nil {
		return SessionMeta{}, err
	}
	var sites []string
	seenSites := map[string]bool{}
	for _, h := range in.AllowedHosts {
		clean := strings.ToLower(strings.TrimSpace(h))
		if clean != "" && !seenSites[clean] {
			seenSites[clean] = true
			sites = append(sites, clean)
		}
	}
	if len(sites) == 0 {
		return SessionMeta{}, errors.New("allowed_hosts 不能为空")
	}
	sort.Strings(sites)

	// Filter cookies strictly to allowedHosts.
	filteredCookies := make([]CookieEntry, 0, len(in.Cookies))
	for _, c := range in.Cookies {
		name := strings.TrimSpace(c.Name)
		dom := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(c.Domain)), ".")
		if name == "" || c.Value == "" {
			continue
		}
		if dom != "" && !cookieDomainMatchesAllowed(dom, sites) {
			continue
		}
		filteredCookies = append(filteredCookies, CookieEntry{
			Name:   name,
			Value:  c.Value,
			Domain: dom,
			Path:   c.Path,
		})
	}
	cleanHeaders := make(map[string]string, len(in.TokenHeaders))
	for k, val := range in.TokenHeaders {
		kt := strings.TrimSpace(k)
		vt := strings.TrimSpace(val)
		if kt == "" || vt == "" || strings.EqualFold(kt, "cookie") || strings.EqualFold(kt, "host") {
			continue
		}
		cleanHeaders[kt] = vt
	}

	jar := strings.ToLower(strings.TrimSpace(in.Jar))
	if jar == "" {
		jar = "normal"
	}
	now := time.Now().UTC()
	sess := &storedSession{
		ownerID:      strings.TrimSpace(ownerID),
		projectID:    strings.TrimSpace(in.ProjectID),
		label:        strings.TrimSpace(in.Label),
		jar:          jar,
		allowedHosts: sites,
		cookies:      filteredCookies,
		tokenHeaders: cleanHeaders,
		updatedAt:    now,
		expiresAt:    now.Add(v.ttl),
	}

	v.mu.Lock()
	v.purgeLocked(now)
	v.sessions[vaultKey(ownerID, in.Label)] = sess
	v.mu.Unlock()
	return sess.meta(), nil
}

func (s *storedSession) meta() SessionMeta {
	hdrNames := make([]string, 0, len(s.tokenHeaders))
	for k := range s.tokenHeaders {
		hdrNames = append(hdrNames, k)
	}
	sort.Strings(hdrNames)
	return SessionMeta{
		Label:        s.label,
		Jar:          s.jar,
		ProjectID:    s.projectID,
		Sites:        append([]string(nil), s.allowedHosts...),
		CookieCount:  len(s.cookies),
		TokenHeaders: hdrNames,
		UpdatedAt:    s.updatedAt,
		ExpiresAt:    s.expiresAt,
	}
}

func (v *Vault) purgeLocked(now time.Time) {
	for k, s := range v.sessions {
		if now.After(s.expiresAt) {
			// Wipe in-memory token maps on eviction.
			clear(s.tokenHeaders)
			s.cookies = nil
			delete(v.sessions, k)
		}
	}
}

func (v *Vault) List(ownerID, projectID string) []SessionMeta {
	now := time.Now().UTC()
	v.mu.Lock()
	v.purgeLocked(now)
	out := make([]SessionMeta, 0)
	for _, s := range v.sessions {
		if s.ownerID != strings.TrimSpace(ownerID) {
			continue
		}
		if projectID != "" && s.projectID != "" && s.projectID != projectID {
			continue
		}
		out = append(out, s.meta())
	}
	v.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

func (v *Vault) Delete(ownerID, label string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := vaultKey(ownerID, label)
	s, ok := v.sessions[key]
	if !ok {
		return false
	}
	clear(s.tokenHeaders)
	s.cookies = nil
	delete(v.sessions, key)
	return true
}

// ApplyToRequest blindly injects the session's scoped cookies, auth headers, and
// double-submit CSRF cookie/header tokens into an outgoing HTTP request without
// exposing any secret values to the caller.
func (v *Vault) ApplyToRequest(ownerID, projectID, label string, req *http.Request) error {
	if req == nil || req.URL == nil {
		return errors.New("invalid request")
	}
	lbl := strings.ToLower(strings.TrimSpace(label))
	if reservedLabels[lbl] {
		// Anonymous / signed-out identity: explicitly strip all auth & cookie headers.
		req.Header.Del("Cookie")
		req.Header.Del("Authorization")
		req.Header.Del("X-API-Key")
		req.Header.Del("X-Auth-Token")
		req.Header.Del("X-CSRF-Token")
		req.Header.Del("X-XSRF-Token")
		return nil
	}

	now := time.Now().UTC()
	v.mu.RLock()
	sess, ok := v.sessions[vaultKey(ownerID, label)]
	v.mu.RUnlock()
	if !ok || now.After(sess.expiresAt) {
		return fmt.Errorf("未找到内存实时会话 %q（可能已停止同步或过期）", label)
	}
	if projectID != "" && sess.projectID != "" && sess.projectID != projectID {
		return fmt.Errorf("实时会话 %q 不属于当前项目作用域", label)
	}
	targetHost := req.URL.Hostname()
	if !hostMatchesAllowed(targetHost, sess.allowedHosts) {
		return fmt.Errorf("目标主机 %s 不在实时会话 %q 的授权站点列表内", targetHost, label)
	}
	// Never inject credentials over cleartext HTTP unless targeting loopback testing hosts.
	if req.URL.Scheme == "http" && targetHost != "localhost" && targetHost != "127.0.0.1" && targetHost != "::1" {
		// Still allow local lab / private targets when explicitly listed in allowedHosts as exact host.
		exactMatch := false
		for _, h := range sess.allowedHosts {
			if strings.EqualFold(h, targetHost) {
				exactMatch = true
				break
			}
		}
		if !exactMatch {
			return fmt.Errorf("拒绝向非精确匹配的明文 HTTP 主机 %s 注入凭据", targetHost)
		}
	}

	// Replace Cookie header with session jar cookies + automatic double-submit CSRF sync.
	req.Header.Del("Cookie")
	req.Header.Del("Authorization")
	var cookiePairs []string
	csrfValues := map[string]string{}
	for _, c := range sess.cookies {
		if c.Domain != "" && !strings.HasSuffix(strings.ToLower(targetHost), c.Domain) {
			continue
		}
		cookiePairs = append(cookiePairs, c.Name+"="+c.Value)
		lc := strings.ToLower(c.Name)
		if strings.Contains(lc, "csrf") || strings.Contains(lc, "xsrf") {
			csrfValues[lc] = c.Value
		}
	}
	if len(cookiePairs) > 0 {
		req.Header.Set("Cookie", strings.Join(cookiePairs, "; "))
	}
	for hk, hv := range sess.tokenHeaders {
		req.Header.Set(hk, hv)
	}
	// Double-submit CSRF cookie -> header swap on mutating requests when session header wasn't captured yet.
	if req.Method != http.MethodGet && req.Method != http.MethodHead && req.Method != http.MethodOptions {
		if vCSRF, ok := csrfValues["xsrf-token"]; ok && req.Header.Get("X-XSRF-Token") == "" {
			if unesc, err := url.QueryUnescape(vCSRF); err == nil {
				req.Header.Set("X-XSRF-Token", unesc)
			} else {
				req.Header.Set("X-XSRF-Token", vCSRF)
			}
		}
		for ck, cv := range csrfValues {
			if strings.Contains(ck, "csrf") && req.Header.Get("X-CSRF-Token") == "" {
				req.Header.Set("X-CSRF-Token", cv)
				break
			}
		}
	}
	return nil
}
