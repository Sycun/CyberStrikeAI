package deepassessment

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"cyberstrike-ai/internal/database"
	"github.com/google/uuid"
)

type CredentialInput struct {
	Label        string   `json:"label"`
	RoleTag      string   `json:"role_tag"`
	AuthKind     string   `json:"auth_kind"` // password | cookie | bearer | header | api_key | other
	Username     string   `json:"username"`
	TargetScope  string   `json:"target_scope"`
	TargetScopes []string `json:"target_scopes,omitempty"`
	Secret       string   `json:"secret"`
	Notes        string   `json:"notes"`
}

// CredentialSummary never exposes plaintext secrets; only masked SecretHint is returned.
type CredentialSummary struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	Label        string    `json:"label"`
	RoleTag      string    `json:"role_tag,omitempty"`
	AuthKind     string    `json:"auth_kind"`
	Username     string    `json:"username,omitempty"`
	TargetScope  string    `json:"target_scope,omitempty"`
	TargetScopes []string  `json:"target_scopes,omitempty"`
	SecretHint   string    `json:"secret_hint"`
	Notes        string    `json:"notes,omitempty"`
	Revision     int64     `json:"revision"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CredentialRevealed is returned exclusively to an active Worker executing an intent.
type CredentialRevealed struct {
	CredentialSummary
	Secret string `json:"secret"`
}

func encryptCredentialSecret(key []byte, taskID, credID, plaintext string) (string, error) {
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
	aad := []byte(taskID + "\x00" + credID)
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), aad)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptCredentialSecret(key []byte, taskID, credID, encoded string) (string, error) {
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
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", fmt.Errorf("ciphertext too short")
	}
	aad := []byte(taskID + "\x00" + credID)
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func maskSecretHint(secret string) string {
	r := []rune(secret)
	if len(r) == 0 {
		return "••••"
	}
	if len(r) <= 4 {
		return "••••"
	}
	if len(r) <= 8 {
		return "••••" + string(r[len(r)-2:])
	}
	return "••••" + string(r[len(r)-4:])
}

func (s *Store) SaveCredential(taskID, credID string, revision int64, in CredentialInput) (CredentialSummary, error) {
	in.Label = strings.TrimSpace(in.Label)
	in.RoleTag = strings.TrimSpace(in.RoleTag)
	in.AuthKind = strings.ToLower(strings.TrimSpace(in.AuthKind))
	if in.AuthKind == "" {
		in.AuthKind = "password"
	}
	switch in.AuthKind {
	case "password", "cookie", "bearer", "header", "api_key", "other":
	default:
		return CredentialSummary{}, fmt.Errorf("无效的凭据类型 auth_kind")
	}
	in.Username = strings.TrimSpace(in.Username)
	normScope, normScopes := database.MergeCredentialTargetScopes(in.TargetScope, in.TargetScopes)
	in.TargetScope = normScope
	in.Notes = strings.TrimSpace(in.Notes)
	if in.Label == "" || utf8.RuneCountInString(in.Label) > 120 ||
		utf8.RuneCountInString(in.RoleTag) > 80 || utf8.RuneCountInString(in.Username) > 200 ||
		utf8.RuneCountInString(in.TargetScope) > database.MaxCredentialTargetScopeRunes || utf8.RuneCountInString(in.Notes) > 1000 ||
		len(in.Secret) > 8192 {
		return CredentialSummary{}, fmt.Errorf("请填写有效的凭据名称，且各字段不超过长度上限")
	}
	if credID == "" && strings.TrimSpace(in.Secret) == "" {
		return CredentialSummary{}, fmt.Errorf("新建测试凭据必须填写口令或令牌内容")
	}

	key, err := s.DB.SecretKey()
	if err != nil {
		return CredentialSummary{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return CredentialSummary{}, err
	}
	defer tx.Rollback()

	var archived bool
	if err = tx.QueryRow(`SELECT COALESCE(json_extract(payload,'$.archived'),0) FROM deep_assessments WHERE id=?`, taskID).Scan(&archived); err != nil {
		return CredentialSummary{}, err
	}
	if archived {
		return CredentialSummary{}, ErrConflict
	}

	now := time.Now().UTC()
	out := CredentialSummary{
		ID:          strings.TrimSpace(credID),
		TaskID:      taskID,
		Label:       in.Label,
		RoleTag:     in.RoleTag,
		AuthKind:    in.AuthKind,
		Username:     in.Username,
		TargetScope:  in.TargetScope,
		TargetScopes: normScopes,
		Notes:        in.Notes,
		UpdatedAt:   now,
	}

	if out.ID == "" {
		out.ID = "cred:" + uuid.NewString()[:8]
		out.Revision = 1
		out.SecretHint = maskSecretHint(in.Secret)
		ct, encErr := encryptCredentialSecret(key, taskID, out.ID, in.Secret)
		if encErr != nil {
			return CredentialSummary{}, encErr
		}
		if _, err = tx.Exec(`INSERT INTO deep_assessment_credentials(id,task_id,label,role_tag,auth_kind,username,target_scope,secret_ciphertext,secret_hint,notes,revision,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			out.ID, taskID, out.Label, out.RoleTag, out.AuthKind, out.Username, out.TargetScope, ct, out.SecretHint, out.Notes, out.Revision, out.UpdatedAt); err != nil {
			return CredentialSummary{}, err
		}
	} else {
		var curRev int64
		var curCT, curHint string
		if err = tx.QueryRow(`SELECT revision,secret_ciphertext,secret_hint FROM deep_assessment_credentials WHERE id=? AND task_id=?`, out.ID, taskID).
			Scan(&curRev, &curCT, &curHint); err != nil {
			return CredentialSummary{}, err
		}
		if revision > 0 && curRev != revision {
			return CredentialSummary{}, ErrConflict
		}
		out.Revision = curRev + 1
		ct, hint := curCT, curHint
		if strings.TrimSpace(in.Secret) != "" {
			ct, err = encryptCredentialSecret(key, taskID, out.ID, in.Secret)
			if err != nil {
				return CredentialSummary{}, err
			}
			hint = maskSecretHint(in.Secret)
		}
		out.SecretHint = hint
		if _, err = tx.Exec(`UPDATE deep_assessment_credentials SET label=?,role_tag=?,auth_kind=?,username=?,target_scope=?,secret_ciphertext=?,secret_hint=?,notes=?,revision=?,updated_at=?
			WHERE id=? AND task_id=?`,
			out.Label, out.RoleTag, out.AuthKind, out.Username, out.TargetScope, ct, out.SecretHint, out.Notes, out.Revision, out.UpdatedAt, out.ID, taskID); err != nil {
			return CredentialSummary{}, err
		}
	}
	if err = Signal(tx, taskID); err != nil {
		return CredentialSummary{}, err
	}
	if err = tx.Commit(); err != nil {
		return CredentialSummary{}, err
	}
	return out, nil
}

func (s *Store) DeleteCredential(taskID, credID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM deep_assessment_credentials WHERE task_id=? AND id=?`, taskID, strings.TrimSpace(credID))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	if err = Signal(tx, taskID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListCredentials(taskID string) ([]CredentialSummary, error) {
	rows, err := s.DB.Query(`SELECT id,task_id,label,role_tag,auth_kind,username,target_scope,secret_hint,notes,revision,updated_at
		FROM deep_assessment_credentials WHERE task_id=? ORDER BY updated_at DESC,id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CredentialSummary{}
	for rows.Next() {
		var c CredentialSummary
		if err = rows.Scan(&c.ID, &c.TaskID, &c.Label, &c.RoleTag, &c.AuthKind, &c.Username, &c.TargetScope, &c.SecretHint, &c.Notes, &c.Revision, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.TargetScopes = database.ParseCredentialTargetScopes(c.TargetScope)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) RevealCredentialForWorker(taskID, credID string) (*CredentialRevealed, error) {
	key, err := s.DB.SecretKey()
	if err != nil {
		return nil, err
	}
	var c CredentialSummary
	var ct string
	err = s.DB.QueryRow(`SELECT id,task_id,label,role_tag,auth_kind,username,target_scope,secret_ciphertext,secret_hint,notes,revision,updated_at
		FROM deep_assessment_credentials WHERE task_id=? AND id=?`, taskID, strings.TrimSpace(credID)).
		Scan(&c.ID, &c.TaskID, &c.Label, &c.RoleTag, &c.AuthKind, &c.Username, &c.TargetScope, &ct, &c.SecretHint, &c.Notes, &c.Revision, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.TargetScopes = database.ParseCredentialTargetScopes(c.TargetScope)
	plain, err := decryptCredentialSecret(key, taskID, c.ID, ct)
	if err != nil {
		return nil, fmt.Errorf("解密测试凭据失败: %w", err)
	}
	return &CredentialRevealed{CredentialSummary: c, Secret: plain}, nil
}

// RedactTaskSecrets scrubs stored plaintext secrets (>=6 bytes) and their URL-encoded
// forms from persisted tool call arguments and receipt outputs.
func (s *Store) RedactTaskSecrets(taskID, text string) string {
	return s.redactTaskSecretsQuerier(s.DB, taskID, text)
}

func (s *Store) redactTaskSecretsQuerier(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, taskID, text string) string {
	if text == "" || taskID == "" || s == nil || s.DB == nil {
		return text
	}
	key, err := s.DB.SecretKey()
	if err != nil {
		return text
	}
	rows, err := q.Query(`SELECT id,label,secret_ciphertext FROM deep_assessment_credentials WHERE task_id=?`, taskID)
	if err != nil {
		return text
	}
	type pair struct{ secret, mask string }
	var pairs []pair
	for rows.Next() {
		var id, label, ct string
		if rows.Scan(&id, &label, &ct) != nil {
			continue
		}
		plain, decErr := decryptCredentialSecret(key, taskID, id, ct)
		if decErr != nil || len(plain) < 6 {
			continue
		}
		tag := fmt.Sprintf("[REDACTED:%s]", id)
		pairs = append(pairs, pair{secret: plain, mask: tag})
		if escaped := url.QueryEscape(plain); escaped != plain && len(escaped) >= 6 {
			pairs = append(pairs, pair{secret: escaped, mask: tag})
		}
		_ = label
	}
	rows.Close()
	if len(pairs) == 0 {
		return text
	}
	sort.Slice(pairs, func(i, j int) bool { return len(pairs[i].secret) > len(pairs[j].secret) })
	for _, p := range pairs {
		text = strings.ReplaceAll(text, p.secret, p.mask)
	}
	return text
}
