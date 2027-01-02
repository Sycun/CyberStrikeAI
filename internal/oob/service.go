// Package oob provides a dual-mode Out-of-Band callback correlation engine:
// 1) Native built-in Go HTTP + UDP/TCP DNS authoritative callback listeners, and
// 2) External self-hosted Interactsh server polling/adapter for NAT/local workstations.
// Inbound callbacks automatically attribute to (project, conversation, assessment, step),
// persist evidence, notify active chat SSE streams, and wake waiting Deep Assessment planners.
package oob

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

var (
	tokenLabelRe = regexp.MustCompile(`(?i)\boob([a-f0-9]{16})\b`)
	defaultSvc   atomic.Pointer[Service]
)

type TokenRecord struct {
	Token          string    `json:"token"`
	OwnerUserID    string    `json:"owner_user_id,omitempty"`
	ProjectID      string    `json:"project_id,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	AssessmentID   string    `json:"assessment_id,omitempty"`
	StepID         string    `json:"step_id,omitempty"`
	Note           string    `json:"note,omitempty"`
	DNSDomain      string    `json:"dns_domain,omitempty"`
	HTTPURL        string    `json:"http_url,omitempty"`
	Mode           string    `json:"mode"` // native | interactsh | loopback_only
	ExpiresAt      time.Time `json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
}

type HitRecord struct {
	ID          string    `json:"id"`
	Token       string    `json:"token"`
	Protocol    string    `json:"protocol"` // http | dns_udp | dns_tcp | interactsh
	RemoteAddr  string    `json:"remote_addr"`
	QNameOrPath string    `json:"qname_or_path"`
	Summary     string    `json:"summary"`
	EvidenceID  string    `json:"evidence_id,omitempty"`
	ObservedAt  time.Time `json:"observed_at"`
}

type HitWakeHook func(tok TokenRecord, hit HitRecord)

type Service struct {
	db         *sql.DB
	logger     *zap.Logger
	mu         sync.RWMutex
	cfg        config.OOBConfig
	httpSrv    *http.Server
	httpAddr   string
	udpConn    net.PacketConn
	tcpLn      net.Listener
	dnsAddr    string
	cancel     context.CancelFunc
	onHitHooks []HitWakeHook
}

func NewService(db *sql.DB, cfg config.OOBConfig, logger *zap.Logger) *Service {
	s := &Service{db: db, cfg: cfg, logger: logger}
	return s
}

func Default() *Service     { return defaultSvc.Load() }
func SetDefault(s *Service) { defaultSvc.Store(s) }

func (s *Service) OnHit(fn HitWakeHook) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	s.onHitHooks = append(s.onHitHooks, fn)
	s.mu.Unlock()
}

func (s *Service) ConfigureAndRestart(cfg config.OOBConfig) error {
	if s == nil {
		return nil
	}
	s.Stop()
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	if !cfg.Enabled {
		return nil
	}
	return s.Start()
}

func (s *Service) Start() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.Enabled {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	if addr := strings.TrimSpace(s.cfg.HTTPListenAddr); addr != "" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			cancel()
			return fmt.Errorf("oob HTTP listen %s: %w", addr, err)
		}
		s.httpAddr = ln.Addr().String()
		mux := http.NewServeMux()
		mux.HandleFunc("/", s.handleHTTPCallback)
		s.httpSrv = &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			_ = s.httpSrv.Serve(ln)
		}()
	}

	if dnsAddr := strings.TrimSpace(s.cfg.DNSListenAddr); dnsAddr != "" {
		udpConn, err := net.ListenPacket("udp", dnsAddr)
		if err != nil {
			if s.httpSrv != nil {
				_ = s.httpSrv.Close()
			}
			cancel()
			return fmt.Errorf("oob UDP DNS listen %s: %w", dnsAddr, err)
		}
		s.udpConn = udpConn
		s.dnsAddr = udpConn.LocalAddr().String()
		go s.serveUDPDNS(ctx, udpConn)

		if tcpLn, tcpErr := net.Listen("tcp", s.dnsAddr); tcpErr == nil {
			s.tcpLn = tcpLn
			go s.serveTCPDNS(ctx, tcpLn)
		}
	}
	return nil
}

func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.httpSrv != nil {
		_ = s.httpSrv.Close()
		s.httpSrv = nil
	}
	if s.udpConn != nil {
		_ = s.udpConn.Close()
		s.udpConn = nil
	}
	if s.tcpLn != nil {
		_ = s.tcpLn.Close()
		s.tcpLn = nil
	}
}

func (s *Service) BoundAddresses() (httpAddr, dnsAddr string) {
	if s == nil {
		return "", ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.httpAddr, s.dnsAddr
}

func (s *Service) Status() map[string]any {
	if s == nil {
		return map[string]any{"enabled": false}
	}
	s.mu.RLock()
	cfg := s.cfg
	httpAddr := s.httpAddr
	dnsAddr := s.dnsAddr
	s.mu.RUnlock()
	mode := "disabled"
	if cfg.Enabled {
		if strings.TrimSpace(cfg.InteractshServerURL) != "" {
			mode = "interactsh"
		} else {
			mode = "native"
		}
	}
	return map[string]any{
		"enabled":               cfg.Enabled,
		"mode":                  mode,
		"http_listen_addr":      httpAddr,
		"dns_listen_addr":       dnsAddr,
		"dns_domain":            cfg.PublicDomain,
		"http_base_url":         cfg.PublicHTTPBaseURL,
		"interactsh_configured": strings.TrimSpace(cfg.InteractshServerURL) != "",
	}
}

type IssueInput struct {
	OwnerUserID    string
	ProjectID      string
	ConversationID string
	AssessmentID   string
	StepID         string
	Note           string
}

func (s *Service) IssueProbe(ctx context.Context, in IssueInput) (TokenRecord, error) {
	if s == nil || s.db == nil {
		return TokenRecord{}, errors.New("OOB 引擎未初始化")
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return TokenRecord{}, err
	}
	tok := "oob" + hex.EncodeToString(raw[:])

	s.mu.RLock()
	cfg := s.cfg
	httpAddr := s.httpAddr
	s.mu.RUnlock()

	ttlMin := cfg.TokenTTLMinutes
	if ttlMin <= 0 || ttlMin > 10080 {
		ttlMin = 120
	}
	now := time.Now().UTC()
	exp := now.Add(time.Duration(ttlMin) * time.Minute)

	mode := "native"
	dnsDomain := ""
	httpURL := ""
	if pubDom := strings.Trim(strings.TrimSpace(cfg.PublicDomain), "."); pubDom != "" {
		dnsDomain = tok + "." + pubDom
	} else if ishURL := strings.TrimSpace(cfg.InteractshServerURL); ishURL != "" {
		mode = "interactsh"
		host := strings.TrimPrefix(strings.TrimPrefix(ishURL, "https://"), "http://")
		host = strings.TrimSuffix(host, "/")
		dnsDomain = tok + "." + host
		httpURL = strings.TrimRight(ishURL, "/") + "/" + tok
	}
	if pubHTTP := strings.TrimRight(strings.TrimSpace(cfg.PublicHTTPBaseURL), "/"); pubHTTP != "" {
		httpURL = pubHTTP + "/oob/" + tok
	} else if httpURL == "" && httpAddr != "" {
		httpURL = "http://" + httpAddr + "/oob/" + tok
		if dnsDomain == "" {
			mode = "loopback_only"
		}
	}

	rec := TokenRecord{
		Token:          tok,
		OwnerUserID:    in.OwnerUserID,
		ProjectID:      in.ProjectID,
		ConversationID: in.ConversationID,
		AssessmentID:   in.AssessmentID,
		StepID:         in.StepID,
		Note:           strings.TrimSpace(in.Note),
		DNSDomain:      dnsDomain,
		HTTPURL:        httpURL,
		Mode:           mode,
		ExpiresAt:      exp,
		CreatedAt:      now,
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO oob_tokens (token, owner_user_id, project_id, conversation_id, assessment_id, step_id, note, dns_domain, http_url, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.Token, rec.OwnerUserID, rec.ProjectID, rec.ConversationID, rec.AssessmentID, rec.StepID, rec.Note, rec.DNSDomain, rec.HTTPURL, rec.ExpiresAt, rec.CreatedAt)
	return rec, err
}

func (s *Service) CheckHits(ctx context.Context, token, conversationID, projectID string) ([]HitRecord, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("OOB 引擎未初始化")
	}
	token = strings.ToLower(strings.TrimSpace(token))
	query := `
		SELECT h.id, h.token, h.protocol, h.remote_addr, h.qname_or_path, h.summary, h.evidence_id, h.observed_at
		FROM oob_hits h
		JOIN oob_tokens t ON t.token = h.token
		WHERE 1=1
	`
	var args []any
	if token != "" {
		query += ` AND h.token = ?`
		args = append(args, token)
	} else if conversationID != "" {
		query += ` AND t.conversation_id = ?`
		args = append(args, conversationID)
	} else if projectID != "" {
		query += ` AND t.project_id = ?`
		args = append(args, projectID)
	} else {
		return []HitRecord{}, nil
	}
	query += ` ORDER BY h.observed_at DESC LIMIT 50`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HitRecord
	for rows.Next() {
		var h HitRecord
		if err := rows.Scan(&h.ID, &h.Token, &h.Protocol, &h.RemoteAddr, &h.QNameOrPath, &h.Summary, &h.EvidenceID, &h.ObservedAt); err == nil {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}

// RecordCallback attributes a callback containing an oob<16hex> token, saves the hit,
// and triggers registered wakeup hooks (such as waking a waiting Deep Assessment planner).
func (s *Service) RecordCallback(protocol, remoteAddr, qnameOrPath, summary string) bool {
	if s == nil || s.db == nil {
		return false
	}
	m := tokenLabelRe.FindStringSubmatch(qnameOrPath)
	if len(m) != 2 {
		m = tokenLabelRe.FindStringSubmatch(summary)
	}
	if len(m) != 2 {
		return false
	}
	tok := "oob" + strings.ToLower(m[1])
	var rec TokenRecord
	err := s.db.QueryRow(`
		SELECT token, owner_user_id, project_id, conversation_id, assessment_id, step_id, note, dns_domain, http_url, expires_at, created_at
		FROM oob_tokens WHERE token = ?
	`, tok).Scan(&rec.Token, &rec.OwnerUserID, &rec.ProjectID, &rec.ConversationID, &rec.AssessmentID, &rec.StepID, &rec.Note, &rec.DNSDomain, &rec.HTTPURL, &rec.ExpiresAt, &rec.CreatedAt)
	if err != nil || time.Now().UTC().After(rec.ExpiresAt) {
		return false
	}
	now := time.Now().UTC()
	hit := HitRecord{
		ID:          uuid.NewString(),
		Token:       tok,
		Protocol:    protocol,
		RemoteAddr:  remoteAddr,
		QNameOrPath: qnameOrPath,
		Summary:     summary,
		ObservedAt:  now,
	}
	_, err = s.db.Exec(`
		INSERT INTO oob_hits (id, token, protocol, remote_addr, qname_or_path, summary, evidence_id, observed_at)
		VALUES (?, ?, ?, ?, ?, ?, '', ?)
	`, hit.ID, hit.Token, hit.Protocol, hit.RemoteAddr, hit.QNameOrPath, hit.Summary, hit.ObservedAt)
	if err != nil {
		return false
	}
	s.mu.RLock()
	hooks := append([]HitWakeHook(nil), s.onHitHooks...)
	s.mu.RUnlock()
	for _, fn := range hooks {
		go fn(rec, hit)
	}
	return true
}

func (s *Service) handleHTTPCallback(w http.ResponseWriter, r *http.Request) {
	bodyPreview, _ := io.ReadAll(io.LimitReader(r.Body, 512))
	summary := fmt.Sprintf("%s %s UA=%q len=%d", r.Method, r.URL.RequestURI(), r.UserAgent(), len(bodyPreview))
	s.RecordCallback("http", r.RemoteAddr, r.Host+r.URL.RequestURI(), summary)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (s *Service) serveUDPDNS(ctx context.Context, conn net.PacketConn) {
	buf := make([]byte, 1500)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				continue
			}
		}
		pkt := append([]byte(nil), buf[:n]...)
		if qname, resp := s.processDNSPacket(pkt, "dns_udp", addr.String()); len(resp) > 0 && qname != "" {
			_, _ = conn.WriteTo(resp, addr)
		}
	}
}

func (s *Service) serveTCPDNS(ctx context.Context, ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				continue
			}
		}
		go func(conn net.Conn) {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
			var length uint16
			if binary.Read(conn, binary.BigEndian, &length) != nil || length < 12 || length > 4096 {
				return
			}
			pkt := make([]byte, int(length))
			if _, rErr := io.ReadFull(conn, pkt); rErr != nil {
				return
			}
			if _, resp := s.processDNSPacket(pkt, "dns_tcp", conn.RemoteAddr().String()); len(resp) > 0 {
				var outLen [2]byte
				binary.BigEndian.PutUint16(outLen[:], uint16(len(resp)))
				_, _ = conn.Write(outLen[:])
				_, _ = conn.Write(resp)
			}
		}(c)
	}
}

// processDNSPacket parses a standard RFC 1035 DNS query header & QNAME, logs any
// matching OOB token hit, and builds a minimal authoritative 127.0.0.1 / NOERROR reply.
func (s *Service) processDNSPacket(pkt []byte, proto, remote string) (string, []byte) {
	if len(pkt) < 12 {
		return "", nil
	}
	flags := binary.BigEndian.Uint16(pkt[2:4])
	if flags&0x8000 != 0 { // Ignore response packets
		return "", nil
	}
	qdCount := binary.BigEndian.Uint16(pkt[4:6])
	if qdCount == 0 {
		return "", nil
	}
	pos := 12
	var labels []string
	for pos < len(pkt) {
		l := int(pkt[pos])
		pos++
		if l == 0 {
			break
		}
		if l > 63 || pos+l > len(pkt) {
			return "", nil
		}
		labels = append(labels, string(pkt[pos:pos+l]))
		pos += l
	}
	if pos+4 > len(pkt) || len(labels) == 0 {
		return "", nil
	}
	qType := binary.BigEndian.Uint16(pkt[pos : pos+2])
	qEnd := pos + 4
	qname := strings.Join(labels, ".")
	s.RecordCallback(proto, remote, qname, fmt.Sprintf("DNS QTYPE=%d QNAME=%s", qType, qname))

	// Build minimal DNS response echoing the question section with AA=1, RCODE=0.
	resp := make([]byte, 12, qEnd+16)
	copy(resp[0:2], pkt[0:2])
	respFlags := uint16(0x8400) | (flags & 0x0100)
	binary.BigEndian.PutUint16(resp[2:4], respFlags)
	binary.BigEndian.PutUint16(resp[4:6], 1)
	ansCount := uint16(0)
	if qType == 1 { // A record -> 127.0.0.1
		ansCount = 1
	}
	binary.BigEndian.PutUint16(resp[6:8], ansCount)
	resp = append(resp, pkt[12:qEnd]...)
	if ansCount == 1 {
		// Pointer 0xC00C, Type A (1), Class IN (1), TTL 30, RDLENGTH 4, 127.0.0.1
		resp = append(resp, 0xc0, 0x0c, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x1e, 0x00, 0x04, 127, 0, 0, 1)
	}
	return qname, resp
}

func (s *Service) RegisterMCPTools(server *mcp.Server, assessResolver func(convID string) (string, string)) {
	if s == nil || server == nil {
		return
	}
	str := map[string]any{"type": "string"}
	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolOOBProbe,
		ShortDescription: "签发任务隔离的多协议带外回调探针（原生 HTTP/DNS 或外接 Interactsh）",
		Description:      "为 SSRF、XXE、盲命令执行、盲 SQLi、Log4j/JNDI 或异步 Webhook 漏洞验证签发唯一归因的 OOB 域名与 HTTP 回调 URL；异步收到回调后自动归因并唤醒等待中的深度测评任务。",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"note": str},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := authctx.PrincipalFromContext(ctx)
		convID := mcp.MCPConversationIDFromContext(ctx)
		projID := mcp.MCPProjectIDFromContext(ctx)
		assessID, stepID := "", ""
		if assessResolver != nil && convID != "" {
			assessID, stepID = assessResolver(convID)
		}
		note, _ := args["note"].(string)
		rec, err := s.IssueProbe(ctx, IssueInput{
			OwnerUserID:    p.UserID,
			ProjectID:      projID,
			ConversationID: convID,
			AssessmentID:   assessID,
			StepID:         stepID,
			Note:           note,
		})
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(rec)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})

	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolOOBCheck,
		ShortDescription: "查询 OOB 带外探针的 HTTP / UDP+TCP DNS 回调命中记录",
		Description:      "按 token（或留空查询当前对话/项目全部探针）查询已捕获的 HTTP 与 DNS 带外回调命中详情。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"token": str},
		},
	}, func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
		tok, _ := args["token"].(string)
		hits, err := s.CheckHits(ctx, tok, mcp.MCPConversationIDFromContext(ctx), mcp.MCPProjectIDFromContext(ctx))
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(map[string]any{"confirmed_hits": len(hits), "hits": hits})
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
