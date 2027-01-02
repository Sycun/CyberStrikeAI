// Package evidence provides encrypted, bounded HTTP and model diagnostics shared
// by all execution modes. Payloads are never written to ordinary application logs.
package evidence

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/maintenance"
	"github.com/google/uuid"
)

type Identity struct {
	OwnerID        string `json:"owner_id"`
	ProjectID      string `json:"project_id"`
	ConversationID string `json:"conversation_id"`
	ExecutionID    string `json:"execution_id"`
}
type identityKey struct{}

func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
func IdentityFrom(ctx context.Context) Identity {
	id, _ := ctx.Value(identityKey{}).(Identity)
	return id
}

type Payload struct {
	RequestHeaders  http.Header `json:"request_headers"`
	Request         []byte      `json:"request"`
	ResponseHeaders http.Header `json:"response_headers"`
	Response        []byte      `json:"response"`
}

const (
	CaptureModeDirectHTTP      = "direct_http"
	CaptureModeStdoutBridge    = "tool_stdout_bridge"
	CaptureModeExternalImport  = "external_import"
	CaptureModeWebFetch        = "web_fetch"
	CaptureModePiProviderHook  = "pi_provider_hook"
	CaptureModeGoHTTPTransport = "go_http_transport"
	CaptureModeEgressProxy     = "egress_proxy"
	CaptureModeSandboxMITM     = "sandbox_mitm"
)

type Provenance struct {
	CaptureMode     string   `json:"capture_mode"`
	Importer        string   `json:"importer,omitempty"`
	ClientTruncated bool     `json:"client_truncated,omitempty"`
	HeadersRedacted bool     `json:"headers_redacted,omitempty"`
	BodyRedacted    bool     `json:"body_redacted,omitempty"`
	Transforms      []string `json:"transforms,omitempty"`
	Note            string   `json:"note,omitempty"`
}

type Binding struct {
	Role string `json:"role"`
	Note string `json:"note"`
}
type Record struct {
	ID string `json:"id"`
	Identity
	Kind       string      `json:"kind"`
	Source     string      `json:"source"`
	Method     string      `json:"method"`
	URL        string      `json:"url"`
	Status     int         `json:"status"`
	DurationMS int64       `json:"duration_ms"`
	Truncated  bool        `json:"truncated"`
	SHA256     string      `json:"sha256"`
	CreatedAt  string      `json:"created_at"`
	Provenance *Provenance `json:"provenance,omitempty"`
	Bindings   []Binding   `json:"bindings,omitempty"`
	Payload    *Payload    `json:"payload,omitempty"`
}
type Store struct {
	lastPurge   atomic.Int64
	db          *sql.DB
	key         []byte
	mu          sync.RWMutex
	cfg         config.OperationsConfig
	observersMu sync.RWMutex
	observers   []func(Record, Payload)
}

var current atomic.Pointer[Store]

func Default() *Store     { return current.Load() }
func SetDefault(s *Store) { current.Store(s) }
func New(db *sql.DB, key []byte, cfg config.OperationsConfig) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("evidence encryption requires a 32-byte key")
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS operation_evidence (
 id TEXT PRIMARY KEY,owner_id TEXT NOT NULL,project_id TEXT NOT NULL,conversation_id TEXT NOT NULL,execution_id TEXT NOT NULL,
 kind TEXT NOT NULL,source TEXT NOT NULL,method TEXT NOT NULL,url TEXT NOT NULL,status INTEGER NOT NULL,duration_ms INTEGER NOT NULL,truncated INTEGER NOT NULL,
 sha256 TEXT NOT NULL,created_at TEXT NOT NULL,payload BLOB NOT NULL,provenance TEXT NOT NULL DEFAULT '');
 CREATE INDEX IF NOT EXISTS operation_evidence_scope ON operation_evidence(conversation_id,created_at);
 CREATE INDEX IF NOT EXISTS operation_evidence_created ON operation_evidence(kind,created_at);
 CREATE TABLE IF NOT EXISTS operation_evidence_bindings (evidence_id TEXT NOT NULL REFERENCES operation_evidence(id) ON DELETE CASCADE,vulnerability_id TEXT NOT NULL REFERENCES vulnerabilities(id) ON DELETE CASCADE,role TEXT NOT NULL,note TEXT NOT NULL,PRIMARY KEY(evidence_id,vulnerability_id,role));`)
	if err != nil {
		return nil, err
	}
	if err := ensureProvenanceColumn(db); err != nil {
		return nil, err
	}
	s := &Store{db: db, key: append([]byte{}, key...)}
	s.Configure(cfg)
	return s, nil
}
func Normalize(c config.OperationsConfig) config.OperationsConfig {
	if c.RetentionDays == 0 {
		c.RetentionDays = 7
	}
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = 256 << 10
	}
	if c.Sandbox.Image == "" {
		c.Sandbox.Image = "ghcr.io/sycun/cyberstrikeai:kali"
	}
	if c.Sandbox.Network == "" {
		c.Sandbox.Network = "none"
	}
	if c.Sandbox.MemoryMiB == 0 {
		c.Sandbox.MemoryMiB = 1024
	}
	if c.Sandbox.CPUs == 0 {
		c.Sandbox.CPUs = 1
	}
	if c.Sandbox.PIDs == 0 {
		c.Sandbox.PIDs = 128
	}

	return c
}
func Validate(c config.OperationsConfig) error {
	c = Normalize(c)
	if c.RetentionDays < 1 || c.RetentionDays > 365 || c.MaxBodyBytes < 4096 || c.MaxBodyBytes > 2<<20 {
		return errors.New("记录保留期须为 1–365 天，正文限制须为 4 KiB–2 MiB")
	}
	if c.Sandbox.MemoryMiB < 128 || c.Sandbox.MemoryMiB > 65536 || c.Sandbox.CPUs < 0.1 || c.Sandbox.CPUs > 64 || c.Sandbox.PIDs < 16 || c.Sandbox.PIDs > 4096 {
		return errors.New("沙箱资源限制无效")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:@-]{0,240}$`).MatchString(c.Sandbox.Image) || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,100}$`).MatchString(c.Sandbox.Network) {
		return errors.New("沙箱镜像或网络名称无效")
	}
	if c.Sandbox.Network == "host" || c.Sandbox.Network == "container" {
		return errors.New("禁止共享宿主或其他容器网络")
	}
	if u := strings.TrimSpace(c.Sandbox.DockerProxyURL); u != "" {
		parsed, err := url.Parse(u)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "tcp" && parsed.Scheme != "unix") {
			return errors.New("Docker 代理地址无效（支持 http/https/tcp/unix）")
		}
	}
	if v := strings.TrimSpace(c.Sandbox.DockerAPIVersion); v != "" && !regexp.MustCompile(`^[0-9]+\.[0-9]+$`).MatchString(v) {
		return errors.New("Docker Engine API 版本格式无效（示例: 1.44）")
	}
	return nil
}
func (s *Store) OnRecord(fn func(Record, Payload)) {
	if s == nil || fn == nil {
		return
	}
	s.observersMu.Lock()
	s.observers = append(s.observers, fn)
	s.observersMu.Unlock()
}
func (s *Store) Configure(c config.OperationsConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = Normalize(c)
}
func (s *Store) Config() config.OperationsConfig {
	if s == nil {
		return Normalize(config.OperationsConfig{})
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}
func (s *Store) Enabled(kind string) bool {
	if s == nil {
		return false
	}
	c := s.Config()
	return (kind == "llm" && c.RecordLLM) || (kind == "http" && c.RecordHTTP)
}
func (s *Store) Save(ctx context.Context, r Record, p Payload) (string, error) {
	return s.saveInternal(ctx, r, p, true)
}

// SaveExplicit persists explicitly operator-imported HTTP evidence even when passive recording switches are off.
func (s *Store) SaveExplicit(ctx context.Context, r Record, p Payload) (string, error) {
	return s.saveInternal(ctx, r, p, false)
}

func (s *Store) saveInternal(ctx context.Context, r Record, p Payload, requireEnabled bool) (string, error) {
	if s == nil {
		return "", nil
	}
	if requireEnabled && !s.Enabled(r.Kind) {
		return "", nil
	}
	now := time.Now().Unix()
	last := s.lastPurge.Load()
	if now-last > 3600 && s.lastPurge.CompareAndSwap(last, now) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			runCtx, release, err := maintenance.Lease(ctx)
			if err != nil {
				return
			}
			defer release()
			_, _ = s.Purge(runCtx)
		}()
	}
	if r.Kind != "http" && r.Kind != "llm" {
		return "", errors.New("invalid evidence kind")
	}
	if r.ConversationID != "" && r.ProjectID == "" {
		_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(project_id,'') FROM conversations WHERE id=?`, r.ConversationID).Scan(&r.ProjectID)
	}
	prov := normalizeProvenance(r)
	if prov.ClientTruncated {
		r.Truncated = true
		prov.Transforms = appendUniqueTransform(prov.Transforms, "client_truncated")
	}
	limit := s.Config().MaxBodyBytes
	if len(p.Request) > limit {
		p.Request = p.Request[:limit]
		r.Truncated = true
		prov.Transforms = appendUniqueTransform(prov.Transforms, "request_truncated")
	}
	if len(p.Response) > limit {
		p.Response = p.Response[:limit]
		r.Truncated = true
		prov.Transforms = appendUniqueTransform(prov.Transforms, "response_truncated")
	}
	// Authorization headers are never stored, even in the encrypted payload.
	secrets := []string{}
	headersRedacted := false
	for k, vs := range p.RequestHeaders {
		if secretKey(k) {
			headersRedacted = true
			secrets = append(secrets, vs...)
		}
	}
	for k := range p.ResponseHeaders {
		if secretKey(k) {
			headersRedacted = true
		}
	}
	p.RequestHeaders = redactHeaders(p.RequestHeaders)
	p.ResponseHeaders = redactHeaders(p.ResponseHeaders)
	if headersRedacted {
		prov.HeadersRedacted = true
		prov.Transforms = appendUniqueTransform(prov.Transforms, "headers_redacted")
	}
	if r.Kind == "llm" {
		p.Request = redactBytes(p.Request, secrets)
		p.Response = redactBytes(p.Response, secrets)
		prov.BodyRedacted = true
		prov.Transforms = appendUniqueTransform(prov.Transforms, "body_redacted")
	}
	r.Provenance = prov
	provJSON, _ := json.Marshal(prov)
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	r.ID = uuid.NewString()
	r.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256(data)
	r.SHA256 = hex.EncodeToString(sum[:])
	r.URL = SafeURL(r.URL)
	block, _ := aes.NewCipher(s.key)
	gcm, _ := cipher.NewGCM(block)
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, data, []byte(r.ID))
	_, err = s.db.ExecContext(ctx, `INSERT INTO operation_evidence(id,owner_id,project_id,conversation_id,execution_id,kind,source,method,url,status,duration_ms,truncated,sha256,created_at,payload,provenance) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.OwnerID, r.ProjectID, r.ConversationID, r.ExecutionID, r.Kind, r.Source, r.Method, r.URL, r.Status, r.DurationMS, r.Truncated, r.SHA256, r.CreatedAt, sealed, string(provJSON))
	if err == nil {
		s.observersMu.RLock()
		hooks := make([]func(Record, Payload), len(s.observers))
		copy(hooks, s.observers)
		s.observersMu.RUnlock()
		if len(hooks) > 0 {
			recCopy := r
			payCopy := p
			for _, fn := range hooks {
				go fn(recCopy, payCopy)
			}
		}
	}
	return r.ID, err
}

const columns = `id,owner_id,project_id,conversation_id,execution_id,kind,source,method,url,status,duration_ms,truncated,sha256,created_at,provenance`

func scan(row interface{ Scan(...any) error }) (Record, error) {
	r := Record{}
	var provRaw string
	e := row.Scan(&r.ID, &r.OwnerID, &r.ProjectID, &r.ConversationID, &r.ExecutionID, &r.Kind, &r.Source, &r.Method, &r.URL, &r.Status, &r.DurationMS, &r.Truncated, &r.SHA256, &r.CreatedAt, &provRaw)
	if e != nil {
		return r, e
	}
	if strings.TrimSpace(provRaw) != "" {
		var p Provenance
		if json.Unmarshal([]byte(provRaw), &p) == nil && p.CaptureMode != "" {
			r.Provenance = &p
		}
	}
	if r.Provenance == nil {
		r.Provenance = normalizeProvenance(r)
	}
	return r, nil
}

func ensureProvenanceColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(operation_evidence)`)
	if err != nil {
		return err
	}
	hasCol := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err == nil && name == "provenance" {
			hasCol = true
		}
	}
	_ = rows.Close()
	if hasCol {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE operation_evidence ADD COLUMN provenance TEXT NOT NULL DEFAULT ''`)
	return err
}

func normalizeProvenance(r Record) *Provenance {
	p := &Provenance{}
	if r.Provenance != nil {
		*p = *r.Provenance
		if len(r.Provenance.Transforms) > 0 {
			p.Transforms = append([]string{}, r.Provenance.Transforms...)
		}
	}
	if p.CaptureMode == "" {
		switch {
		case r.Kind == "llm" && r.Source == "pi_native_provider":
			p.CaptureMode = CaptureModePiProviderHook
		case r.Kind == "llm":
			p.CaptureMode = CaptureModeGoHTTPTransport
		case r.Source == "http-framework-test":
			p.CaptureMode = CaptureModeStdoutBridge
			p.Transforms = appendUniqueTransform(p.Transforms, "stdout_parsed")
		case r.Source == "web_fetch":
			p.CaptureMode = CaptureModeWebFetch
		case r.Source == "browser_extension" || r.Source == "burp_suite" || r.Source == "external_import":
			p.CaptureMode = CaptureModeExternalImport
			if p.Importer == "" {
				p.Importer = r.Source
			}
		default:
			p.CaptureMode = CaptureModeDirectHTTP
		}
	}
	if r.Truncated {
		p.Transforms = appendUniqueTransform(p.Transforms, "truncated")
	}
	return p
}

func appendUniqueTransform(list []string, item string) []string {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

type ListFilter struct {
	Kind            string
	ConversationID  string
	ProjectID       string
	VulnerabilityID string
	AssessmentID    string
	ExecutionID     string
	Query           string
	Method          string
	Source          string
	Status          int
}

func (s *Store) List(ctx context.Context, kind, conversation, vulnerability string, limit, offset int, visibility ...*Visibility) ([]Record, error) {
	return s.ListFiltered(ctx, ListFilter{Kind: kind, ConversationID: conversation, VulnerabilityID: vulnerability}, limit, offset, visibility...)
}

func (s *Store) ListFiltered(ctx context.Context, f ListFilter, limit, offset int, visibility ...*Visibility) ([]Record, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + columns + ` FROM operation_evidence e WHERE (?='' OR kind=?) AND (?='' OR conversation_id=?) AND (?='' OR project_id=?) AND (?='' OR execution_id=?) AND (?='' OR id IN (SELECT evidence_id FROM operation_evidence_bindings WHERE vulnerability_id=?))`
	args := []any{f.Kind, f.Kind, f.ConversationID, f.ConversationID, f.ProjectID, f.ProjectID, f.ExecutionID, f.ExecutionID, f.VulnerabilityID, f.VulnerabilityID}
	if strings.TrimSpace(f.Method) != "" {
		m := strings.ToUpper(strings.TrimSpace(f.Method))
		query += ` AND UPPER(method)=?`
		args = append(args, m)
	}
	if strings.TrimSpace(f.Source) != "" {
		s := strings.TrimSpace(f.Source)
		query += ` AND source=?`
		args = append(args, s)
	}
	if f.Status > 0 {
		query += ` AND status=?`
		args = append(args, f.Status)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		query += ` AND (LOWER(url) LIKE ? OR LOWER(source) LIKE ? OR LOWER(provenance) LIKE ?)`
		args = append(args, like, like, like)
	}
	if f.AssessmentID != "" {
		query += ` AND (execution_id IN (SELECT execution_id FROM deep_assessment_calls WHERE task_id=? AND execution_id<>'') OR conversation_id IN (SELECT conversation_id FROM deep_assessment_sessions WHERE task_id=? AND conversation_id<>'') OR id IN (SELECT b.evidence_id FROM operation_evidence_bindings b JOIN vulnerabilities v ON v.id=b.vulnerability_id WHERE v.assessment_id=?))`
		args = append(args, f.AssessmentID, f.AssessmentID, f.AssessmentID)
	}
	if len(visibility) > 0 {
		clause, more := visibilitySQL(visibility[0])
		query += clause
		args = append(args, more...)
	}
	query += ` ORDER BY created_at DESC,id LIMIT ? OFFSET ?`
	args = append(args, limit+1, offset)
	rows, e := s.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		r, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.VulnerabilityID != "" && len(out) > 0 {
		for i := range out {
			out[i].Bindings, _ = s.Bindings(ctx, out[i].ID, f.VulnerabilityID)
		}
	}
	return out, nil
}

func (s *Store) Bindings(ctx context.Context, evidenceID, vulnerabilityID string) ([]Binding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT role,note FROM operation_evidence_bindings WHERE evidence_id=? AND (?='' OR vulnerability_id=?) ORDER BY role`, evidenceID, vulnerabilityID, vulnerabilityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Binding
	for rows.Next() {
		var b Binding
		if err := rows.Scan(&b.Role, &b.Note); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *Store) Get(ctx context.Context, id string, body bool) (Record, error) {
	r, e := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM operation_evidence WHERE id=?`, id))
	if e != nil || !body {
		return r, e
	}
	var sealed []byte
	if e = s.db.QueryRowContext(ctx, `SELECT payload FROM operation_evidence WHERE id=?`, id).Scan(&sealed); e != nil {
		return r, e
	}
	block, _ := aes.NewCipher(s.key)
	gcm, _ := cipher.NewGCM(block)
	if len(sealed) < gcm.NonceSize() {
		return r, errors.New("corrupt evidence")
	}
	plain, e := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte(id))
	if e != nil {
		return r, errors.New("evidence decryption failed")
	}
	hash := sha256.Sum256(plain)
	if hex.EncodeToString(hash[:]) != r.SHA256 {
		return r, errors.New("evidence checksum mismatch")
	}
	var p Payload
	if e = json.Unmarshal(plain, &p); e != nil {
		return r, e
	}
	r.Payload = &p
	return r, nil
}
func (s *Store) Bind(ctx context.Context, id, vulnerability, role, note string) error {
	if role != "baseline" && role != "proof" && role != "verification" && role != "supporting" {
		return errors.New("证据用途无效")
	}
	if len(note) > 2000 {
		return errors.New("证据备注过长")
	}
	_, e := s.db.ExecContext(ctx, `INSERT INTO operation_evidence_bindings VALUES(?,?,?,?) ON CONFLICT(evidence_id,vulnerability_id,role) DO UPDATE SET note=excluded.note`, id, vulnerability, role, note)
	return e
}
func (s *Store) Purge(ctx context.Context) (int64, error) {
	res, e := s.db.ExecContext(ctx, `DELETE FROM operation_evidence WHERE created_at<? AND id NOT IN (SELECT evidence_id FROM operation_evidence_bindings)`, time.Now().UTC().AddDate(0, 0, -s.Config().RetentionDays).Format(time.RFC3339Nano))
	if e != nil {
		return 0, e
	}
	return res.RowsAffected()
}
func (s *Store) Delete(ctx context.Context, id string) error {
	var n int
	if e := s.db.QueryRowContext(ctx, `SELECT count(*) FROM operation_evidence_bindings WHERE evidence_id=?`, id).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("已绑定漏洞的证据不能清理")
	}
	_, e := s.db.ExecContext(ctx, `DELETE FROM operation_evidence WHERE id=?`, id)
	return e
}
func SafeURL(raw string) string {
	u, e := url.Parse(raw)
	if e != nil {
		return ""
	}
	u.User = nil
	u.Fragment = ""
	q := u.Query()
	changed := false
	for k := range q {
		if secretKey(k) {
			q.Set(k, "[REDACTED]")
			changed = true
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}
func isTokenMetricKey(k string) bool {
	if strings.HasSuffix(k, "_tokens") || strings.HasSuffix(k, "tokens") {
		return k != "auth_tokens" && k != "access_tokens" && k != "refresh_tokens" && k != "api_tokens"
	}
	switch k {
	case "token_count", "token_usage", "token_limit", "token_budget", "token_estimate", "token_id", "next_page_token":
		return true
	}
	return false
}

func secretKey(k string) bool {
	k = strings.ToLower(strings.TrimSpace(k))
	if isTokenMetricKey(k) {
		return false
	}
	for _, s := range []string{"authorization", "cookie", "password", "passwd", "secret", "token", "api_key", "apikey", "api-key", "credential"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}
func redactHeaders(h http.Header) http.Header {
	out := h.Clone()
	for k := range out {
		if secretKey(k) {
			out.Set(k, "[REDACTED]")
		}
	}
	return out
}
func redactBytes(b []byte, secrets []string) []byte {
	text := string(b)
	for _, s := range secrets {
		for _, v := range []string{s, strings.TrimPrefix(s, "Bearer ")} {
			if len(v) >= 4 {
				text = strings.ReplaceAll(text, v, "[REDACTED]")
			}
		}
	}
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		var walk func(any)
		walk = func(v any) {
			switch n := v.(type) {
			case map[string]any:
				for k, x := range n {
					if secretKey(k) {
						n[k] = "[REDACTED]"
					} else {
						walk(x)
					}
				}
			case []any:
				for _, x := range n {
					walk(x)
				}
			}
		}
		walk(v)
		if out, e := json.Marshal(v); e == nil {
			return out
		}
	}
	return []byte(text)
}
func Redacted(r Record) Record {
	if r.Payload != nil {
		p := *r.Payload
		p.Request = redactBytes(p.Request, nil)
		p.Response = redactBytes(p.Response, nil)
		r.Payload = &p
	}
	prov := normalizeProvenance(r)
	prov.BodyRedacted = true
	r.Provenance = prov
	return r
}
func (s *Store) String() string {
	return fmt.Sprintf("encrypted evidence store (retention=%dd)", s.Config().RetentionDays)
}
