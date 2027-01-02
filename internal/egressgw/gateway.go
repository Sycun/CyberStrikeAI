// Package egressgw implements the Go-host controlled egress proxy (HTTP, HTTPS CONNECT,
// and SOCKS5/SOCKS5h) for isolated task sandboxes (`network: egress_enforced`).
// It enforces per-session ephemeral token auth, Project TargetScopeGuard, S1 Time-Window RoE,
// anti-DNS-rebinding post-resolution IP pinning, cloud IMDS/loopback blocks, NoiseGovernor
// rate limiting, and encrypted HTTP evidence capture.
package egressgw

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/project"
)

// ScopeBinding links a 256-bit ephemeral sandbox proxy token to a live CSAI session/project.
type ScopeBinding struct {
	ScopeKey       string    `json:"scope_key"`
	Token          string    `json:"-"`
	OwnerUserID    string    `json:"owner_user_id"`
	ConversationID string    `json:"conversation_id"`
	ProjectID      string    `json:"project_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Options configures the host-embedded controlled egress gateway.
type Options struct {
	ListenAddr           string // Default "0.0.0.0:0" (ephemeral high port, protected by 256-bit token auth)
	DB                   *database.DB
	Evidence             *evidence.Store
	Governor             *project.NoiseGovernor
	AllowPrivateHTTP     func() bool
	MITMEnabled          func() bool
	MITMCADir            string
	NoiseResolver        func(ctx context.Context, binding ScopeBinding) string
	UpstreamProxy        func(ctx context.Context, binding ScopeBinding) string
	LookupNetIP          func(ctx context.Context, host string) ([]netip.Addr, error)
	Now                  func() time.Time
	allowLoopbackForTest bool // unexported: strictly for in-package unit tests against httptest servers
}

// GatewayStats reports live enforcement telemetry for GET /api/config/operations/health.
type GatewayStats struct {
	Listening          bool   `json:"listening"`
	ListenPort         int    `json:"listen_port"`
	MITMEnabled        bool   `json:"mitm_enabled"`
	ActiveTokens       int    `json:"active_tokens"`
	AllowedConnections int64  `json:"allowed_connections"`
	BlockedAuth        int64  `json:"blocked_auth"`
	BlockedScope       int64  `json:"blocked_scope"`
	BlockedTimeWindow  int64  `json:"blocked_time_window"`
	BlockedIMDSPrivate int64  `json:"blocked_imds_private"`
	CapturedHTTP       int64  `json:"captured_http"`
	CapturedMITM       int64  `json:"captured_mitm"`
	LastBlockReason    string `json:"last_block_reason,omitempty"`
}

type Gateway struct {
	opts    Options
	mu      sync.RWMutex
	ln      net.Listener
	port    int
	closed  bool
	mitm    *mitmAuthority
	byToken map[string]ScopeBinding
	byScope map[string]string
	lastBlk atomic.Value // string

	allowedConns atomic.Int64
	blockedAuth  atomic.Int64
	blockedScope atomic.Int64
	blockedWin   atomic.Int64
	blockedIMDS  atomic.Int64
	capturedHTTP atomic.Int64
	capturedMITM atomic.Int64
}

var defaultGateway atomic.Pointer[Gateway]

func Default() *Gateway     { return defaultGateway.Load() }
func SetDefault(g *Gateway) { defaultGateway.Store(g) }

func New(opts Options) *Gateway {
	if opts.ListenAddr == "" {
		opts.ListenAddr = "0.0.0.0:0"
	}
	if opts.LookupNetIP == nil {
		opts.LookupNetIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Gateway{
		opts:    opts,
		byToken: make(map[string]ScopeBinding),
		byScope: make(map[string]string),
	}
}

func (g *Gateway) ensureStartedLocked() error {
	if g.closed {
		return errors.New("egress gateway is closed")
	}
	if g.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp", g.opts.ListenAddr)
	if err != nil {
		return fmt.Errorf("启动受控沙箱出站网关失败: %w", err)
	}
	g.ln = ln
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		g.port = tcpAddr.Port
	}
	go g.acceptLoop(ln)
	return nil
}

// Port returns the active listening TCP port (0 if not started yet).
func (g *Gateway) Port() int {
	if g == nil {
		return 0
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.port
}

func (g *Gateway) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	g.closed = true
	ln := g.ln
	g.ln = nil
	g.byToken = make(map[string]ScopeBinding)
	g.byScope = make(map[string]string)
	g.mu.Unlock()
	if ln != nil {
		return ln.Close()
	}
	return nil
}

func mintToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// IssueScopeProxy starts the listener if needed, binds a 256-bit ephemeral token to scopeKey,
// and returns (httpProxyURL, socks5hProxyURL, port, error) for `hostAddr` (e.g. "host.docker.internal" or "127.0.0.1").
func (g *Gateway) IssueScopeProxy(scopeKey, ownerID, convID, projID, hostAddr string) (httpURL, socksURL string, port int, err error) {
	if g == nil {
		return "", "", 0, errors.New("egress gateway not initialized")
	}
	scopeKey = strings.TrimSpace(scopeKey)
	if scopeKey == "" {
		return "", "", 0, errors.New("scopeKey is required")
	}
	if strings.TrimSpace(hostAddr) == "" {
		hostAddr = "host.docker.internal"
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ensureStartedLocked(); err != nil {
		return "", "", 0, err
	}
	token, exists := g.byScope[scopeKey]
	if !exists {
		token, err = mintToken()
		if err != nil {
			return "", "", 0, err
		}
		g.byScope[scopeKey] = token
	}
	g.byToken[token] = ScopeBinding{
		ScopeKey:       scopeKey,
		Token:          token,
		OwnerUserID:    strings.TrimSpace(ownerID),
		ConversationID: strings.TrimSpace(convID),
		ProjectID:      strings.TrimSpace(projID),
		CreatedAt:      g.opts.Now(),
	}
	hostPort := net.JoinHostPort(hostAddr, strconv.Itoa(g.port))
	httpURL = fmt.Sprintf("http://csai:%s@%s", token, hostPort)
	socksURL = fmt.Sprintf("socks5h://csai:%s@%s", token, hostPort)
	return httpURL, socksURL, g.port, nil
}

// RevokeScope invalidates the proxy token for scopeKey immediately.
func (g *Gateway) RevokeScope(scopeKey string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	if tok, ok := g.byScope[strings.TrimSpace(scopeKey)]; ok {
		delete(g.byScope, strings.TrimSpace(scopeKey))
		delete(g.byToken, tok)
	}
	g.mu.Unlock()
}

func (g *Gateway) Stats() GatewayStats {
	if g == nil {
		return GatewayStats{}
	}
	g.mu.RLock()
	listening := g.ln != nil && !g.closed
	port := g.port
	tokens := len(g.byToken)
	g.mu.RUnlock()
	lastReason, _ := g.lastBlk.Load().(string)
	return GatewayStats{
		Listening:          listening,
		ListenPort:         port,
		MITMEnabled:        g.isMITMEnabled(),
		ActiveTokens:       tokens,
		AllowedConnections: g.allowedConns.Load(),
		BlockedAuth:        g.blockedAuth.Load(),
		BlockedScope:       g.blockedScope.Load(),
		BlockedTimeWindow:  g.blockedWin.Load(),
		BlockedIMDSPrivate: g.blockedIMDS.Load(),
		CapturedHTTP:       g.capturedHTTP.Load(),
		CapturedMITM:       g.capturedMITM.Load(),
		LastBlockReason:    lastReason,
	}
}

func (g *Gateway) lookupToken(candidate string) (ScopeBinding, bool) {
	if len(candidate) != 64 {
		return ScopeBinding{}, false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	// Constant-time scan over active scope tokens (typically <= 16 concurrent sandboxes)
	var matched ScopeBinding
	found := 0
	candBytes := []byte(candidate)
	for tok, bind := range g.byToken {
		if len(tok) == len(candBytes) && subtle.ConstantTimeCompare([]byte(tok), candBytes) == 1 {
			matched = bind
			found = 1
		}
	}
	return matched, found == 1
}

func (g *Gateway) recordBlock(counter *atomic.Int64, reason string) {
	counter.Add(1)
	g.lastBlk.Store(reason)
}

func (g *Gateway) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go g.serveConn(conn)
	}
}

func (g *Gateway) serveConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReaderSize(conn, 16*1024)
	first, err := br.Peek(1)
	if err != nil || len(first) == 0 {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	if first[0] == 0x05 {
		g.handleSOCKS5(conn, br)
		return
	}
	g.handleHTTPProxy(conn, br)
}

var (
	nat64WellKnownPrefix = netip.MustParsePrefix("64:ff9b::/96")
	nat64LocalUsePrefix  = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFourPrefix      = netip.MustParsePrefix("2002::/16")
)

func embeddedTransitionIPv4(addr netip.Addr) (netip.Addr, bool) {
	if !addr.Is6() {
		return netip.Addr{}, false
	}
	b := addr.As16()
	if nat64WellKnownPrefix.Contains(addr) {
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	}
	if sixToFourPrefix.Contains(addr) {
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// isAlwaysForbiddenIP unconditionally blocks loopback, unspecified, multicast,
// link-local, and cloud metadata (AWS/GCP/Azure 169.254.169.254, IPv6 fd00:ec2::254, Alibaba 100.100.100.200),
// including IPv4 addresses embedded inside NAT64 (64:ff9b::/96) or 6to4 (2002::/16) transition prefixes.
func isAlwaysForbiddenIP(ip netip.Addr) (string, bool) {
	addr := ip.Unmap()
	if !addr.IsValid() {
		return "invalid IP", true
	}
	if v4, ok := embeddedTransitionIPv4(addr); ok {
		if why, bad := isAlwaysForbiddenIP(v4); bad {
			return "IPv6 transition (" + addr.String() + ") -> " + why, true
		}
	}
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
		return "loopback/unspecified/multicast address " + addr.String(), true
	}
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return "link-local / cloud IMDS address " + addr.String(), true
	}
	// AWS IPv6 IMDS fd00:ec2::254 & Alibaba Cloud IMDS 100.100.100.200
	s := strings.ToLower(addr.String())
	if s == "fd00:ec2::254" || s == "100.100.100.200" {
		return "cloud metadata endpoint " + s, true
	}
	return "", false
}

func isPrivateAddress(ip netip.Addr) bool {
	addr := ip.Unmap()
	if addr.IsPrivate() {
		return true
	}
	if addr.Is6() && (nat64WellKnownPrefix.Contains(addr) || nat64LocalUsePrefix.Contains(addr) || sixToFourPrefix.Contains(addr)) {
		return true
	}
	return false
}

// authorizeAndDial enforces all 5 layers (Auth -> TimeWindow -> Pre-DNS Scope -> Controlled DNS & Post-DNS IP Pinning -> NoiseGovernor)
// and returns a connected net.Conn, resolved projectID, pinned origDst ("ip:port"), release callback, HTTP status, and error.
func (g *Gateway) authorizeAndDial(ctx context.Context, binding ScopeBinding, rawHostPort string) (net.Conn, string, string, func(), int, error) {
	host, portStr, err := net.SplitHostPort(rawHostPort)
	if err != nil {
		return nil, "", "", nil, http.StatusBadRequest, fmt.Errorf("invalid target host:port %q", rawHostPort)
	}
	host = strings.TrimSpace(strings.TrimSuffix(host, "."))
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, "", "", nil, http.StatusBadRequest, fmt.Errorf("invalid target port %q", portStr)
	}
	if host == "" {
		return nil, "", "", nil, http.StatusBadRequest, errors.New("empty target host")
	}

	// Prevent self-proxy loops targeting our own gateway port on host.docker.internal / localhost
	lowerHost := strings.ToLower(host)
	if (lowerHost == "localhost" && !g.opts.allowLoopbackForTest) || lowerHost == "host.docker.internal" {
		reason := fmt.Sprintf("禁止沙箱访问宿主机内部地址 %s:%d", host, portNum)
		g.recordBlock(&g.blockedIMDS, reason)
		return nil, "", "", nil, http.StatusForbidden, errors.New(reason)
	}

	// Resolve bound project (live from DB so dynamic scope/blackout edits apply immediately!)
	var proj *database.Project
	projID := strings.TrimSpace(binding.ProjectID)
	if projID == "" && g.opts.DB != nil && binding.ConversationID != "" {
		projID, _ = g.opts.DB.GetConversationProjectID(binding.ConversationID)
	}
	if projID != "" && g.opts.DB != nil {
		proj, _ = g.opts.DB.GetProject(projID)
		if proj != nil && proj.Status == database.ProjectStatusArchived {
			reason := fmt.Sprintf("项目 %s 已归档，出站网关拒绝新连接", proj.Name)
			g.recordBlock(&g.blockedScope, reason)
			return nil, "", "", nil, http.StatusForbidden, errors.New(reason)
		}
	}

	// Layer 2: S1 Time-Window RoE Enforcement
	if proj != nil {
		if tw := project.EvaluateProjectTimeWindow(proj, g.opts.Now()); tw != nil {
			g.recordBlock(&g.blockedWin, tw.Error())
			return nil, "", "", nil, http.StatusForbidden, tw
		}
	}

	// Layer 3: Pre-DNS Hostname TargetScopeGuard Check
	var guard *project.TargetScopeGuard
	explicitPrivateAllowed := false
	if proj != nil {
		guard = project.BuildTargetScopeGuardFromProject(proj)
		if v := guard.CheckValueWithMode(host, project.ScopeCheckFull); v != nil {
			g.recordBlock(&g.blockedScope, v.Error())
			return nil, "", "", nil, http.StatusForbidden, v
		}
		parsedScope := project.ParseProjectScope(proj.ScopeJSON)
		if len(parsedScope.Targets) > 0 {
			allowOnlyGuard := project.BuildTargetScopeGuardFromScopeJSON(fmt.Sprintf(`{"targets":%s,"strict_targets":true}`, mustJSON(parsedScope.Targets)))
			if allowOnlyGuard.CheckValueWithMode(host, project.ScopeCheckFull) == nil {
				explicitPrivateAllowed = true
			}
		}
	}

	// Layer 4: Host-Controlled DNS Resolution & Post-DNS IP Pinning (Defeats DNS Rebinding & IMDS SSRF!)
	var addrs []netip.Addr
	if ipLiteral, parseErr := netip.ParseAddr(host); parseErr == nil {
		addrs = []netip.Addr{ipLiteral.Unmap()}
	} else {
		resolveCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		resolved, dErr := g.opts.LookupNetIP(resolveCtx, host)
		cancel()
		if dErr != nil || len(resolved) == 0 {
			return nil, "", "", nil, http.StatusBadGateway, fmt.Errorf("DNS resolution failed for %s: %v", host, dErr)
		}
		for _, a := range resolved {
			addrs = append(addrs, a.Unmap())
		}
	}

	allowPriv := g.opts.AllowPrivateHTTP != nil && g.opts.AllowPrivateHTTP()
	var verifiedAddr netip.Addr
	for _, addr := range addrs {
		if addr.IsLoopback() && g.opts.allowLoopbackForTest {
			// In-package unit test against local httptest server; still run scope checks below.
		} else if why, forbidden := isAlwaysForbiddenIP(addr); forbidden {
			reason := fmt.Sprintf("出站网关硬阻断危险目标 %s -> %s", host, why)
			g.recordBlock(&g.blockedIMDS, reason)
			return nil, "", "", nil, http.StatusForbidden, errors.New(reason)
		}
		if isPrivateAddress(addr) && !allowPriv {
			// Permit private RFC1918 IP ONLY if explicitly declared in project targets!
			ipExplicit := explicitPrivateAllowed
			if !ipExplicit && proj != nil {
				parsedScope := project.ParseProjectScope(proj.ScopeJSON)
				if len(parsedScope.Targets) > 0 {
					allowOnlyGuard := project.BuildTargetScopeGuardFromScopeJSON(fmt.Sprintf(`{"targets":%s,"strict_targets":true}`, mustJSON(parsedScope.Targets)))
					if allowOnlyGuard.CheckValueWithMode(addr.String(), project.ScopeCheckFull) == nil {
						ipExplicit = true
					}
				}
			}
			if !ipExplicit {
				reason := fmt.Sprintf("出站网关阻断未授权私网地址 %s (%s)；如需测试内网请在项目 targets 显式授权或开启 allow_private_http", host, addr.String())
				g.recordBlock(&g.blockedIMDS, reason)
				return nil, "", "", nil, http.StatusForbidden, errors.New(reason)
			}
		}
		// Re-evaluate resolved IP against exclusion rules to stop DNS Rebinding to excluded hosts!
		if guard != nil {
			if v := guard.CheckValueWithMode(addr.String(), project.ScopeCheckExcludeOnly); v != nil {
				reason := fmt.Sprintf("DNS 重绑定拦截：域名 %s 解析至排除 IP %s (%v)", host, addr.String(), v)
				g.recordBlock(&g.blockedScope, reason)
				return nil, "", "", nil, http.StatusForbidden, errors.New(reason)
			}
		}
		if !verifiedAddr.IsValid() {
			verifiedAddr = addr
		}
	}

	// Layer 5: NoiseGovernor Per-Host Pacing
	noiseProfile := ""
	if g.opts.NoiseResolver != nil {
		noiseProfile = g.opts.NoiseResolver(ctx, binding)
	} else if proj != nil {
		noiseProfile = project.ProjectNoiseProfile(proj.ScopeJSON)
	}
	release := func() {}
	if g.opts.Governor != nil {
		rel, _, gErr := g.opts.Governor.Acquire(ctx, host, noiseProfile)
		if gErr != nil {
			return nil, "", "", nil, http.StatusServiceUnavailable, gErr
		}
		release = rel
	}

	pinnedTarget := net.JoinHostPort(verifiedAddr.String(), strconv.Itoa(portNum))
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	upstreamConn, err := dialer.DialContext(ctx, "tcp", pinnedTarget)
	if err != nil {
		release()
		return nil, "", "", nil, http.StatusBadGateway, err
	}
	g.allowedConns.Add(1)
	return upstreamConn, projID, pinnedTarget, release, http.StatusOK, nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func parseBasicProxyToken(headerVal string) (string, proxyContextAttribution, bool) {
	const prefix = "Basic "
	if len(headerVal) < len(prefix) || !strings.EqualFold(headerVal[:len(prefix)], prefix) {
		return "", proxyContextAttribution{}, false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(headerVal[len(prefix):]))
	if err != nil {
		return "", proxyContextAttribution{}, false
	}
	user, pass, ok := strings.Cut(string(decoded), ":")
	if !ok || pass == "" {
		return "", proxyContextAttribution{}, false
	}
	attr, userOK := parseProxyUserAndAttribution(user)
	if !userOK {
		return "", proxyContextAttribution{}, false
	}
	return pass, attr, true
}

func writeHTTPProxyError(w io.Writer, status int, msg string) {
	body := msg + "\n"
	fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		status, http.StatusText(status), len(body), body)
}

func (g *Gateway) handleHTTPProxy(clientConn net.Conn, br *bufio.Reader) {
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	defer req.Body.Close()

	tok, attr, ok := parseBasicProxyToken(req.Header.Get("Proxy-Authorization"))
	binding, valid := ScopeBinding{}, false
	if ok {
		binding, valid = g.lookupToken(tok)
	}
	if !valid {
		g.recordBlock(&g.blockedAuth, "missing or invalid sandbox proxy token")
		writeHTTPProxyError(clientConn, http.StatusProxyAuthRequired, "Sandbox Egress Gateway: Proxy authentication required")
		return
	}
	req.Header.Del("Proxy-Authorization")
	req.Header.Del("Proxy-Connection")

	ctx := context.Background()
	if strings.EqualFold(req.Method, http.MethodConnect) {
		hostPort := req.Host
		if !strings.Contains(hostPort, ":") {
			hostPort += ":443"
		}
		upConn, resolvedProjID, pinnedOrigDst, release, code, dErr := g.authorizeAndDial(ctx, binding, hostPort)
		if dErr != nil {
			writeHTTPProxyError(clientConn, code, dErr.Error())
			return
		}
		defer release()
		defer upConn.Close()

		if g.isMITMEnabled() {
			g.serveHTTPSMITM(ctx, clientConn, br, upConn, binding, attr, resolvedProjID, hostPort, pinnedOrigDst)
			return
		}

		_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		pipeBidirectional(clientConn, br, upConn)
		return
	}

	// Plain HTTP proxy request
	targetURL := req.URL
	if targetURL.Scheme == "" {
		targetURL.Scheme = "http"
	}
	hostPort := targetURL.Host
	if hostPort == "" {
		hostPort = req.Host
	}
	if !strings.Contains(hostPort, ":") {
		if strings.EqualFold(targetURL.Scheme, "https") {
			hostPort += ":443"
		} else {
			hostPort += ":80"
		}
	}

	upConn, resolvedProjID, pinnedOrigDst, release, code, dErr := g.authorizeAndDial(ctx, binding, hostPort)
	if dErr != nil {
		writeHTTPProxyError(clientConn, code, dErr.Error())
		return
	}
	defer release()
	defer upConn.Close()

	upReader := bufio.NewReader(upConn)
	if err := g.forwardAndRecordHTTPTransaction(ctx, clientConn, upConn, upReader, req, targetURL.Scheme, hostPort, pinnedOrigDst, binding, attr, resolvedProjID, false); err != nil && err != io.EOF {
		writeHTTPProxyError(clientConn, http.StatusBadGateway, err.Error())
	}
}

func sanitizeURLUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func (g *Gateway) handleSOCKS5(clientConn net.Conn, br *bufio.Reader) {
	// 1. Greeting: VER(0x05) NMETHODS METHODS...
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(br, hdr); err != nil || hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	hasUserPass := false
	for _, m := range methods {
		if m == 0x02 {
			hasUserPass = true
			break
		}
	}
	if !hasUserPass {
		g.recordBlock(&g.blockedAuth, "SOCKS5 client did not offer username/password auth")
		_, _ = clientConn.Write([]byte{0x05, 0xFF})
		return
	}
	_, _ = clientConn.Write([]byte{0x05, 0x02})

	// 2. RFC 1929 Username/Password Subnegotiation: VER(0x01) ULEN UNAME PLEN PASSWD
	authVer := make([]byte, 2)
	if _, err := io.ReadFull(br, authVer); err != nil || authVer[0] != 0x01 {
		return
	}
	uBuf := make([]byte, int(authVer[1]))
	if _, err := io.ReadFull(br, uBuf); err != nil {
		return
	}
	pLenBuf := make([]byte, 1)
	if _, err := io.ReadFull(br, pLenBuf); err != nil {
		return
	}
	pBuf := make([]byte, int(pLenBuf[0]))
	if _, err := io.ReadFull(br, pBuf); err != nil {
		return
	}
	binding, valid := ScopeBinding{}, false
	if _, userOK := parseProxyUserAndAttribution(string(uBuf)); userOK {
		binding, valid = g.lookupToken(string(pBuf))
	}
	if !valid {
		g.recordBlock(&g.blockedAuth, "invalid SOCKS5 sandbox proxy token")
		_, _ = clientConn.Write([]byte{0x01, 0x01})
		return
	}
	_, _ = clientConn.Write([]byte{0x01, 0x00})

	// 3. SOCKS5 Request: VER(0x05) CMD(0x01=CONNECT) RSV(0x00) ATYP
	reqHdr := make([]byte, 4)
	if _, err := io.ReadFull(br, reqHdr); err != nil || reqHdr[0] != 0x05 {
		return
	}
	if reqHdr[1] != 0x01 { // Only CONNECT supported
		_, _ = clientConn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	var host string
	switch reqHdr[3] {
	case 0x01: // IPv4
		ipBytes := make([]byte, 4)
		if _, err := io.ReadFull(br, ipBytes); err != nil {
			return
		}
		host = net.IP(ipBytes).String()
	case 0x03: // Domain name (SOCKS5h!)
		dLen := make([]byte, 1)
		if _, err := io.ReadFull(br, dLen); err != nil {
			return
		}
		dBytes := make([]byte, int(dLen[0]))
		if _, err := io.ReadFull(br, dBytes); err != nil {
			return
		}
		host = string(dBytes)
	case 0x04: // IPv6
		ipBytes := make([]byte, 16)
		if _, err := io.ReadFull(br, ipBytes); err != nil {
			return
		}
		host = net.IP(ipBytes).String()
	default:
		_, _ = clientConn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(br, portBytes); err != nil {
		return
	}
	portNum := int(binary.BigEndian.Uint16(portBytes))
	hostPort := net.JoinHostPort(host, strconv.Itoa(portNum))

	upConn, _, _, release, status, dErr := g.authorizeAndDial(context.Background(), binding, hostPort)
	if dErr != nil {
		rep := byte(0x05) // Connection refused
		if status == http.StatusForbidden {
			rep = 0x02 // Connection not allowed by ruleset!
		}
		_, _ = clientConn.Write([]byte{0x05, rep, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer release()
	defer upConn.Close()

	// Success reply
	_, _ = clientConn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	pipeBidirectional(clientConn, br, upConn)
}

func pipeBidirectional(clientConn net.Conn, clientBuf *bufio.Reader, upConn net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if clientBuf != nil && clientBuf.Buffered() > 0 {
			buffered, _ := clientBuf.Peek(clientBuf.Buffered())
			if len(buffered) > 0 {
				_, _ = upConn.Write(buffered)
				_, _ = clientBuf.Discard(len(buffered))
			}
		}
		_, _ = io.Copy(upConn, clientConn)
		if tc, ok := upConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, upConn)
		if tc, ok := clientConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}
