package database

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type ProjectCredentialInput struct {
	Label            string   `json:"label"`
	RoleTag          string   `json:"role_tag"`
	AuthKind         string   `json:"auth_kind"` // password | cookie | bearer | header | api_key | other
	Username         string   `json:"username"`
	TargetScope      string   `json:"target_scope"`
	TargetScopes     []string `json:"target_scopes,omitempty"`
	AllowedPurposes  []string `json:"allowed_purposes"`
	Secret           string   `json:"secret"`
	Notes            string   `json:"notes"`
	ExpiresAt        string   `json:"expires_at"` // optional RFC3339 timestamp
	ExpectedRevision int64    `json:"expected_revision,omitempty"`
}

// ProjectCredentialSummary never exposes plaintext secrets; only masked secret_hint is returned.
type ProjectCredentialSummary struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	Label           string     `json:"label"`
	RoleTag         string     `json:"role_tag,omitempty"`
	AuthKind        string     `json:"auth_kind"`
	Username        string     `json:"username,omitempty"`
	TargetScope     string     `json:"target_scope,omitempty"`
	TargetScopes    []string   `json:"target_scopes,omitempty"`
	AllowedPurposes []string   `json:"allowed_purposes,omitempty"`
	SecretHint      string     `json:"secret_hint"`
	Notes           string     `json:"notes,omitempty"`
	Status          string     `json:"status"` // active | expired | revoked
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	RevokedReason   string     `json:"revoked_reason,omitempty"`
	Revision        int64      `json:"revision"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ProjectCredentialRevealed is returned only to authorized runtime consumers after lifecycle & scope checks pass.
type ProjectCredentialRevealed struct {
	ProjectCredentialSummary
	Secret string `json:"secret"`
}

func (db *DB) ensureProjectCredentialsTable() error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS project_credentials (
		id TEXT PRIMARY KEY,
		project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		label TEXT NOT NULL,
		role_tag TEXT NOT NULL DEFAULT '',
		auth_kind TEXT NOT NULL DEFAULT 'other',
		username TEXT NOT NULL DEFAULT '',
		target_scope TEXT NOT NULL DEFAULT '',
		allowed_purposes TEXT NOT NULL DEFAULT '[]',
		secret_enc TEXT NOT NULL DEFAULT '',
		secret_hint TEXT NOT NULL DEFAULT '',
		notes TEXT NOT NULL DEFAULT '',
		expires_at DATETIME,
		revoked_at DATETIME,
		revoked_reason TEXT NOT NULL DEFAULT '',
		revision INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_project_credentials_project ON project_credentials(project_id, updated_at DESC);`)
	return err
}

func normalizeProjectCredAuthKind(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "password", "cookie", "bearer", "header", "api_key", "other":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return "other"
	}
}

func normalizePurposes(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range list {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" || len(p) > 64 || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func maskProjectSecretHint(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 4 {
		return "••••"
	}
	if len(r) <= 10 {
		return "••••" + string(r[len(r)-2:])
	}
	return "••••" + string(r[len(r)-4:])
}

func encryptProjectSecret(key []byte, projectID, credID, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	aad := []byte("proj-cred\x00" + projectID + "\x00" + credID)
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), aad)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptProjectSecret(key []byte, projectID, credID, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("corrupt encrypted credential")
	}
	aad := []byte("proj-cred\x00" + projectID + "\x00" + credID)
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func parseOptionalExpiry(raw string) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t2, err2 := time.Parse("2006-01-02", s)
		if err2 != nil {
			return nil, fmt.Errorf("expires_at 须为 RFC3339 或 YYYY-MM-DD 格式")
		}
		end := t2.UTC().Add(24*time.Hour - time.Second)
		return &end, nil
	}
	u := t.UTC()
	return &u, nil
}

func computeProjectCredentialStatus(expiresAt, revokedAt *time.Time, now time.Time) string {
	if revokedAt != nil {
		return "revoked"
	}
	if expiresAt != nil && now.After(*expiresAt) {
		return "expired"
	}
	return "active"
}

func scanProjectCredentialRow(row interface{ Scan(...any) error }, now time.Time) (ProjectCredentialSummary, string, error) {
	var item ProjectCredentialSummary
	var purposesJSON, secretEnc string
	var expiresAt, revokedAt sql.NullTime
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.Label, &item.RoleTag, &item.AuthKind,
		&item.Username, &item.TargetScope, &purposesJSON, &secretEnc, &item.SecretHint,
		&item.Notes, &expiresAt, &revokedAt, &item.RevokedReason,
		&item.Revision, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return item, "", err
	}
	item.TargetScopes = ParseCredentialTargetScopes(item.TargetScope)
	if strings.TrimSpace(purposesJSON) != "" {
		_ = json.Unmarshal([]byte(purposesJSON), &item.AllowedPurposes)
	}
	if expiresAt.Valid {
		t := expiresAt.Time.UTC()
		item.ExpiresAt = &t
	}
	if revokedAt.Valid {
		t := revokedAt.Time.UTC()
		item.RevokedAt = &t
	}
	item.Status = computeProjectCredentialStatus(item.ExpiresAt, item.RevokedAt, now)
	return item, secretEnc, nil
}

const projectCredentialCols = `id, project_id, label, role_tag, auth_kind, username, target_scope, allowed_purposes, secret_enc, secret_hint, notes, expires_at, revoked_at, revoked_reason, revision, created_at, updated_at`

func (db *DB) ListProjectCredentials(projectID string) ([]ProjectCredentialSummary, error) {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE project_id=? ORDER BY updated_at DESC, id`, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := []ProjectCredentialSummary{}
	for rows.Next() {
		item, _, err := scanProjectCredentialRow(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (db *DB) CreateProjectCredential(projectID string, in ProjectCredentialInput) (*ProjectCredentialSummary, error) {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	label := strings.TrimSpace(in.Label)
	if projectID == "" || label == "" || utf8.RuneCountInString(label) > 120 {
		return nil, errors.New("凭据名称必填且不超过 120 字符")
	}
	if strings.TrimSpace(in.Secret) == "" {
		return nil, errors.New("创建凭据时必须提供密钥/密码值")
	}
	if len(in.Secret) > 16384 {
		return nil, errors.New("凭据值不能超过 16 KiB")
	}
	expiresAt, err := parseOptionalExpiry(in.ExpiresAt)
	if err != nil {
		return nil, err
	}
	targetScope, _ := MergeCredentialTargetScopes(in.TargetScope, in.TargetScopes)
	if utf8.RuneCountInString(targetScope) > MaxCredentialTargetScopeRunes {
		return nil, fmt.Errorf("目标范围不能超过 %d 字符", MaxCredentialTargetScopeRunes)
	}
	key, err := db.SecretKey()
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	enc, err := encryptProjectSecret(key, projectID, id, in.Secret)
	if err != nil {
		return nil, err
	}
	purposes := normalizePurposes(in.AllowedPurposes)
	purposesJSON, _ := json.Marshal(purposes)
	now := time.Now().UTC()
	var expArg any
	if expiresAt != nil {
		expArg = *expiresAt
	}
	_, err = db.Exec(`INSERT INTO project_credentials(id, project_id, label, role_tag, auth_kind, username, target_scope, allowed_purposes, secret_enc, secret_hint, notes, expires_at, revoked_at, revoked_reason, revision, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,NULL,'',1,?,?)`,
		id, projectID, label, strings.TrimSpace(in.RoleTag), normalizeProjectCredAuthKind(in.AuthKind),
		strings.TrimSpace(in.Username), targetScope, string(purposesJSON),
		enc, maskProjectSecretHint(in.Secret), strings.TrimSpace(in.Notes), expArg, now, now)
	if err != nil {
		return nil, err
	}
	item, _, err := scanProjectCredentialRow(db.QueryRow(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE id=? AND project_id=?`, id, projectID), now)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (db *DB) UpdateProjectCredential(projectID, credID string, in ProjectCredentialInput) (*ProjectCredentialSummary, error) {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	credID = strings.TrimSpace(credID)
	now := time.Now().UTC()
	existing, secretEnc, err := scanProjectCredentialRow(db.QueryRow(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE id=? AND project_id=?`, credID, projectID), now)
	if err != nil {
		return nil, err
	}
	if in.ExpectedRevision > 0 && existing.Revision != in.ExpectedRevision {
		return nil, errors.New("凭据版本冲突，请刷新后重试")
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = existing.Label
	}
	if utf8.RuneCountInString(label) > 120 {
		return nil, errors.New("凭据名称不超过 120 字符")
	}
	targetScope, _ := MergeCredentialTargetScopes(in.TargetScope, in.TargetScopes)
	if utf8.RuneCountInString(targetScope) > MaxCredentialTargetScopeRunes {
		return nil, fmt.Errorf("目标范围不能超过 %d 字符", MaxCredentialTargetScopeRunes)
	}
	hint := existing.SecretHint
	if strings.TrimSpace(in.Secret) != "" {
		if len(in.Secret) > 16384 {
			return nil, errors.New("凭据值不能超过 16 KiB")
		}
		key, err := db.SecretKey()
		if err != nil {
			return nil, err
		}
		secretEnc, err = encryptProjectSecret(key, projectID, credID, in.Secret)
		if err != nil {
			return nil, err
		}
		hint = maskProjectSecretHint(in.Secret)
	}
	expiresAt := existing.ExpiresAt
	if in.ExpiresAt != "" {
		if strings.EqualFold(strings.TrimSpace(in.ExpiresAt), "none") || strings.EqualFold(strings.TrimSpace(in.ExpiresAt), "clear") {
			expiresAt = nil
		} else {
			parsed, err := parseOptionalExpiry(in.ExpiresAt)
			if err != nil {
				return nil, err
			}
			expiresAt = parsed
		}
	}
	purposes := existing.AllowedPurposes
	if in.AllowedPurposes != nil {
		purposes = normalizePurposes(in.AllowedPurposes)
	}
	purposesJSON, _ := json.Marshal(purposes)
	var expArg any
	if expiresAt != nil {
		expArg = *expiresAt
	}
	_, err = db.Exec(`UPDATE project_credentials
		SET label=?, role_tag=?, auth_kind=?, username=?, target_scope=?, allowed_purposes=?, secret_enc=?, secret_hint=?, notes=?, expires_at=?, revision=revision+1, updated_at=?
		WHERE id=? AND project_id=?`,
		label, strings.TrimSpace(in.RoleTag), normalizeProjectCredAuthKind(in.AuthKind),
		strings.TrimSpace(in.Username), targetScope, string(purposesJSON),
		secretEnc, hint, strings.TrimSpace(in.Notes), expArg, now, credID, projectID)
	if err != nil {
		return nil, err
	}
	updated, _, err := scanProjectCredentialRow(db.QueryRow(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE id=? AND project_id=?`, credID, projectID), now)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func (db *DB) RevokeProjectCredential(projectID, credID, reason string) (*ProjectCredentialSummary, error) {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	res, err := db.Exec(`UPDATE project_credentials SET revoked_at=?, revoked_reason=?, revision=revision+1, updated_at=? WHERE id=? AND project_id=?`,
		now, strings.TrimSpace(reason), now, strings.TrimSpace(credID), strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	item, _, err := scanProjectCredentialRow(db.QueryRow(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE id=? AND project_id=?`, strings.TrimSpace(credID), strings.TrimSpace(projectID)), now)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (db *DB) DeleteProjectCredential(projectID, credID string) error {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return err
	}
	res, err := db.Exec(`DELETE FROM project_credentials WHERE id=? AND project_id=?`, strings.TrimSpace(credID), strings.TrimSpace(projectID))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RevealProjectCredential enforces revocation, expiration, purpose restriction, and target_scope match before decrypting.
func (db *DB) RevealProjectCredential(projectID, credID, targetURL, purpose string) (*ProjectCredentialRevealed, error) {
	if err := db.ensureProjectCredentialsTable(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	item, secretEnc, err := scanProjectCredentialRow(db.QueryRow(`SELECT `+projectCredentialCols+` FROM project_credentials WHERE id=? AND project_id=?`, strings.TrimSpace(credID), strings.TrimSpace(projectID)), now)
	if err != nil {
		return nil, err
	}
	if item.Status == "revoked" {
		return nil, errors.New("该凭据已撤销，禁止提取使用")
	}
	if item.Status == "expired" {
		return nil, errors.New("该凭据已过期，请先轮换密钥或更新有效期")
	}
	if len(item.AllowedPurposes) > 0 {
		reqPurpose := strings.ToLower(strings.TrimSpace(purpose))
		allowed := false
		for _, p := range item.AllowedPurposes {
			if p == reqPurpose {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("凭据用途受限（仅允许 %s），请明确传入匹配的 purpose", strings.Join(item.AllowedPurposes, ", "))
		}
	}
	if strings.TrimSpace(item.TargetScope) != "" {
		if !credentialTargetMatchesScope(item.TargetScope, targetURL) {
			return nil, fmt.Errorf("凭据绑定目标范围 (%s)，请提供匹配该范围的 target_url 后再提取", item.TargetScope)
		}
	}
	key, err := db.SecretKey()
	if err != nil {
		return nil, err
	}
	secret, err := decryptProjectSecret(key, item.ProjectID, item.ID, secretEnc)
	if err != nil {
		return nil, errors.New("凭据解密失败（请核对 CSAI_SECRET_KEY / data/secret.key）")
	}
	return &ProjectCredentialRevealed{
		ProjectCredentialSummary: item,
		Secret:                   secret,
	}, nil
}

func credentialTargetMatchesScope(scope, target string) bool {
	candHost := extractCredentialHost(target)
	if candHost == "" {
		return false
	}
	candIP, isIP := parseCredentialIP(candHost)
	for _, entry := range ParseCredentialTargetScopes(scope) {
		for _, token := range strings.Fields(entry) {
			t := strings.TrimSpace(token)
			if t == "" {
				continue
			}
			if pfx, err := netip.ParsePrefix(t); err == nil {
				if isIP && pfx.Contains(candIP) {
					return true
				}
				continue
			}
			ruleHost := strings.TrimPrefix(extractCredentialHost(t), "*.")
			if ruleHost == "" {
				continue
			}
			if ruleIP, ok := parseCredentialIP(ruleHost); ok {
				if isIP && candIP == ruleIP {
					return true
				}
				continue
			}
			if candHost == ruleHost || strings.HasSuffix(candHost, "."+ruleHost) {
				return true
			}
		}
	}
	return false
}

func extractCredentialHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		}
	}
	if u, err := url.Parse("https://" + s); err == nil && u.Hostname() != "" {
		return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	}
	return strings.ToLower(strings.TrimSuffix(s, "."))
}

func parseCredentialIP(host string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
