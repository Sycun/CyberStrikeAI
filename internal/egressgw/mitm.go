package egressgw

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/evidence"
)

type proxyContextAttribution struct {
	AssessmentID string
	StepID       string
	ExecutionID  string
}

const proxyContextUserPrefix = "csai_ctx_"

// FormatAttributedProxyURL embeds optional per-assessment / per-step / per-execution
// observability tags into a sandbox proxy URL's Basic-Auth username without altering
// the 256-bit scope token password. The gateway strips Proxy-Authorization before forwarding.
func FormatAttributedProxyURL(rawProxyURL, assessmentID, stepID, executionID string) string {
	rawProxyURL = strings.TrimSpace(rawProxyURL)
	if rawProxyURL == "" {
		return ""
	}
	u, err := url.Parse(rawProxyURL)
	if err != nil || u.User == nil {
		return rawProxyURL
	}
	pass, hasPass := u.User.Password()
	if !hasPass || pass == "" {
		return rawProxyURL
	}
	q := url.Values{}
	if strings.TrimSpace(assessmentID) != "" {
		q.Set("aid", strings.TrimSpace(assessmentID))
	}
	if strings.TrimSpace(stepID) != "" {
		q.Set("sid", strings.TrimSpace(stepID))
	}
	if strings.TrimSpace(executionID) != "" {
		q.Set("eid", strings.TrimSpace(executionID))
	}
	if len(q) == 0 {
		return rawProxyURL
	}
	u.User = url.UserPassword(proxyContextUserPrefix+q.Encode(), pass)
	return u.String()
}

func parseProxyUserAndAttribution(user string) (proxyContextAttribution, bool) {
	if user == "csai" {
		return proxyContextAttribution{}, true
	}
	if !strings.HasPrefix(user, proxyContextUserPrefix) {
		return proxyContextAttribution{}, false
	}
	vals, err := url.ParseQuery(strings.TrimPrefix(user, proxyContextUserPrefix))
	if err != nil {
		return proxyContextAttribution{}, false
	}
	return proxyContextAttribution{
		AssessmentID: strings.TrimSpace(vals.Get("aid")),
		StepID:       strings.TrimSpace(vals.Get("sid")),
		ExecutionID:  strings.TrimSpace(vals.Get("eid")),
	}, true
}

type mitmAuthority struct {
	mu         sync.Mutex
	caCert     *x509.Certificate
	caKey      *ecdsa.PrivateKey
	caPEM      []byte
	bundlePath string
	leafCache  map[string]*tls.Certificate
}

var systemCABundleCandidates = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/cert.pem",
}

func newMITMAuthority(dir string) (*mitmAuthority, error) {
	if strings.TrimSpace(dir) == "" {
		tmp, err := os.MkdirTemp("", "csai-egress-ca-*")
		if err != nil {
			return nil, err
		}
		dir = tmp
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	certFile := filepath.Join(dir, "egress_ca.pem")
	keyFile := filepath.Join(dir, "egress_ca.key")
	bundleFile := filepath.Join(dir, "egress_ca_bundle.pem")

	var caCert *x509.Certificate
	var caKey *ecdsa.PrivateKey
	var caPEM []byte

	if certBytes, err1 := os.ReadFile(certFile); err1 == nil {
		if keyBytes, err2 := os.ReadFile(keyFile); err2 == nil {
			if c, k, parseErr := parseCAKeyPair(certBytes, keyBytes); parseErr == nil && time.Now().Add(7*24*time.Hour).Before(c.NotAfter) {
				caCert, caKey, caPEM = c, k, certBytes
			}
		}
	}

	if caCert == nil || caKey == nil {
		priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		serial, err := randSerial()
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		tmpl := &x509.Certificate{
			SerialNumber: serial,
			Subject: pkix.Name{
				Organization: []string{"CyberStrikeAI Sandbox Egress"},
				CommonName:   "CyberStrikeAI Controlled Egress MITM CA",
			},
			NotBefore:             now.Add(-1 * time.Hour),
			NotAfter:              now.AddDate(10, 0, 0),
			KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
			BasicConstraintsValid: true,
			IsCA:                  true,
			MaxPathLen:            1,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
		if err != nil {
			return nil, err
		}
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		keyDER, err := x509.MarshalECPrivateKey(priv)
		if err != nil {
			return nil, err
		}
		caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

		if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(certFile, caPEM, 0o644); err != nil {
			return nil, err
		}
		caCert, caKey = parsed, priv
	}

	// Build combined bundle (system roots + CSAI MITM CA) with world-readable 0644 permissions
	// so non-root sandbox container users can trust both standard CAs and our MITM CA via SSL_CERT_FILE.
	var bundle bytes.Buffer
	for _, sysPath := range systemCABundleCandidates {
		if b, err := os.ReadFile(sysPath); err == nil && len(b) > 0 {
			bundle.Write(b)
			if b[len(b)-1] != '\n' {
				bundle.WriteByte('\n')
			}
			break
		}
	}
	bundle.Write(caPEM)
	if err := os.WriteFile(bundleFile, bundle.Bytes(), 0o644); err != nil {
		return nil, err
	}
	_ = os.Chmod(bundleFile, 0o644)

	return &mitmAuthority{
		caCert:     caCert,
		caKey:      caKey,
		caPEM:      caPEM,
		bundlePath: bundleFile,
		leafCache:  make(map[string]*tls.Certificate),
	}, nil
}

func parseCAKeyPair(certPEM, keyPEM []byte) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cb, _ := pem.Decode(certPEM)
	kb, _ := pem.Decode(keyPEM)
	if cb == nil || kb == nil {
		return nil, nil, errors.New("invalid PEM block")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func randSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func (m *mitmAuthority) certificateForHost(host string) (*tls.Certificate, error) {
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	if host == "" {
		host = "unknown.invalid"
	}
	key := strings.ToLower(host)

	m.mu.Lock()
	if cached, ok := m.leafCache[key]; ok {
		if cached.Leaf != nil && time.Now().Add(30*time.Minute).Before(cached.Leaf.NotAfter) {
			m.mu.Unlock()
			return cached, nil
		}
		delete(m.leafCache, key)
	}
	if len(m.leafCache) >= 512 {
		// Simple bounded eviction
		m.leafCache = make(map[string]*tls.Certificate)
	}
	m.mu.Unlock()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	// Deterministic-ish or random serial
	serial, err := randSerial()
	if err != nil {
		sum := sha256.Sum256([]byte(key + time.Now().String()))
		serial = new(big.Int).SetBytes(sum[:16])
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: key,
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.Add(48 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(key); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{key}
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, &priv.PublicKey, m.caKey)
	if err != nil {
		return nil, err
	}
	leafParsed, _ := x509.ParseCertificate(der)
	cert := &tls.Certificate{
		Certificate: [][]byte{der, m.caCert.Raw},
		PrivateKey:  priv,
		Leaf:        leafParsed,
	}

	m.mu.Lock()
	m.leafCache[key] = cert
	m.mu.Unlock()
	return cert, nil
}

type bufferedReadConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *bufferedReadConn) Read(p []byte) (int, error) {
	return c.br.Read(p)
}

func (g *Gateway) ensureMITMLocked() (*mitmAuthority, error) {
	if g.mitm != nil {
		return g.mitm, nil
	}
	auth, err := newMITMAuthority(g.opts.MITMCADir)
	if err != nil {
		return nil, err
	}
	g.mitm = auth
	return auth, nil
}

// MITMCertPath returns the PEM bundle path (system CAs + CSAI MITM Root CA) for read-only
// bind-mounting into managed sandbox containers when HTTPS MITM capture is enabled.
func (g *Gateway) MITMCertPath() string {
	if g == nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	auth, err := g.ensureMITMLocked()
	if err != nil || auth == nil {
		return ""
	}
	return auth.bundlePath
}

// CAPEM returns the raw PEM-encoded CyberStrikeAI MITM Root CA certificate for operator download/inspection.
func (g *Gateway) CAPEM() ([]byte, error) {
	if g == nil {
		return nil, errors.New("egress gateway not initialized")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	auth, err := g.ensureMITMLocked()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), auth.caPEM...), nil
}

func (g *Gateway) isMITMEnabled() bool {
	if g == nil || g.opts.MITMEnabled == nil {
		return false
	}
	return g.opts.MITMEnabled()
}

// serveHTTPSMITM intercepts an authorized CONNECT tunnel over the already-pinned TCP upConn
// (preserving exact origIP:origPort without DNS re-resolution), decrypts HTTP/1.1 traffic,
// and saves bounded request/response payloads into the encrypted operation_evidence vault.
func (g *Gateway) serveHTTPSMITM(
	ctx context.Context,
	clientConn net.Conn,
	clientBuf *bufio.Reader,
	upConn net.Conn,
	binding ScopeBinding,
	attr proxyContextAttribution,
	resolvedProjID string,
	connectHostPort string,
	pinnedOrigDst string,
) {
	_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")

	// Peek first byte: if client is speaking a non-TLS protocol over CONNECT, fall back to opaque TCP relay.
	_ = clientConn.SetReadDeadline(time.Now().Add(15 * time.Second))
	first, err := clientBuf.Peek(1)
	_ = clientConn.SetReadDeadline(time.Time{})
	if err != nil || len(first) == 0 {
		return
	}
	if first[0] != 0x16 { // 0x16 == TLS Handshake record
		pipeBidirectional(clientConn, clientBuf, upConn)
		return
	}

	g.mu.Lock()
	auth, caErr := g.ensureMITMLocked()
	g.mu.Unlock()
	if caErr != nil || auth == nil {
		pipeBidirectional(clientConn, clientBuf, upConn)
		return
	}

	logicalHost, logicalPort, splitErr := net.SplitHostPort(connectHostPort)
	if splitErr != nil {
		logicalHost = connectHostPort
		logicalPort = "443"
	}
	logicalHostClean := strings.Trim(logicalHost, "[]")

	// 1. Complete TLS handshake with downstream sandbox client first so we also know SNI if offered.
	wrappedClient := &bufferedReadConn{Conn: clientConn, br: clientBuf}
	var negotiatedSNI string
	tlsDown := tls.Server(wrappedClient, &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			targetName := logicalHostClean
			if hello != nil && strings.TrimSpace(hello.ServerName) != "" {
				negotiatedSNI = strings.TrimSpace(hello.ServerName)
				targetName = negotiatedSNI
			}
			return auth.certificateForHost(targetName)
		},
	})
	hsCtx, hsCancel := context.WithTimeout(ctx, 15*time.Second)
	err = tlsDown.HandshakeContext(hsCtx)
	hsCancel()
	if err != nil {
		return
	}
	defer tlsDown.Close()

	// 2. Complete TLS handshake with upstream pinned target TCP connection (never re-resolving DNS!).
	upSNI := logicalHostClean
	if net.ParseIP(upSNI) != nil {
		upSNI = negotiatedSNI // IP literals must not be sent as TLS SNI hostname
	}
	tlsUp := tls.Client(upConn, &tls.Config{
		MinVersion:         tls.VersionTLS10,
		ServerName:         upSNI,
		InsecureSkipVerify: true, //nolint:gosec // pentest sandbox targets frequently use self-signed / IP certs; DNS & scope were already verified by authorizeAndDial
		NextProtos:         []string{"http/1.1"},
	})
	upHsCtx, upHsCancel := context.WithTimeout(ctx, 15*time.Second)
	err = tlsUp.HandshakeContext(upHsCtx)
	upHsCancel()
	if err != nil {
		return
	}
	defer tlsUp.Close()

	downReader := bufio.NewReaderSize(tlsDown, 32*1024)
	upReader := bufio.NewReaderSize(tlsUp, 32*1024)

	authority := connectHostPort
	if logicalPort == "443" {
		if strings.Contains(logicalHostClean, ":") {
			authority = "[" + logicalHostClean + "]"
		} else {
			authority = logicalHostClean
		}
	}

	for {
		_ = tlsDown.SetReadDeadline(time.Now().Add(90 * time.Second))
		req, rErr := http.ReadRequest(downReader)
		_ = tlsDown.SetReadDeadline(time.Time{})
		if rErr != nil {
			return
		}

		if g.forwardAndRecordHTTPTransaction(ctx, tlsDown, tlsUp, upReader, req, "https", authority, pinnedOrigDst, binding, attr, resolvedProjID, true) != nil {
			_ = req.Body.Close()
			return
		}
		_ = req.Body.Close()
		if req.Close {
			return
		}
	}
}

func canonicalHostOnly(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.Trim(s, "[]")
	return strings.ToLower(strings.TrimSuffix(s, "."))
}

func (g *Gateway) forwardAndRecordHTTPTransaction(
	ctx context.Context,
	clientWriter io.Writer,
	upWriter io.Writer,
	upReader *bufio.Reader,
	req *http.Request,
	scheme string,
	authority string,
	pinnedOrigDst string,
	binding ScopeBinding,
	attr proxyContextAttribution,
	resolvedProjID string,
	isMITM bool,
) error {
	if reqHost := canonicalHostOnly(req.Host); reqHost != "" {
		if authHost := canonicalHostOnly(authority); authHost != "" && reqHost != authHost {
			reason := "Host 请求头与已授权连接目标不一致 (" + reqHost + " != " + authHost + ")"
			g.recordBlock(&g.blockedScope, reason)
			writeHTTPProxyError(clientWriter, http.StatusMisdirectedRequest, reason)
			return nil
		}
	}
	start := time.Now()
	captureHTTP := g.opts.Evidence != nil && (g.opts.Evidence.Enabled("http") || isMITM)
	maxCap := 64 * 1024
	if g.opts.Evidence != nil {
		if cfgMax := g.opts.Evidence.Config().MaxBodyBytes; cfgMax > 0 {
			maxCap = cfgMax
		}
	}

	rawURI := req.RequestURI
	if rawURI == "" || strings.HasPrefix(strings.ToLower(rawURI), "http://") || strings.HasPrefix(strings.ToLower(rawURI), "https://") {
		rawURI = req.URL.RequestURI()
	}
	// Preserve exact origin-form request-target (including ../ or custom encodings) upstream!
	if strings.HasPrefix(rawURI, "/") {
		if qIdx := strings.IndexByte(rawURI, '?'); qIdx >= 0 {
			req.URL.Opaque = rawURI[:qIdx]
			req.URL.RawQuery = rawURI[qIdx+1:]
			req.URL.ForceQuery = rawURI[qIdx+1:] == ""
		} else {
			req.URL.Opaque = rawURI
			req.URL.RawQuery = ""
			req.URL.ForceQuery = false
		}
	}
	req.URL.Scheme = ""
	req.URL.Host = ""
	req.RequestURI = ""
	req.Header.Del("Proxy-Authorization")
	req.Header.Del("Proxy-Connection")

	var reqBodyCap bytes.Buffer
	var reqTrunc bool
	if captureHTTP && req.Body != nil {
		rawReqBody, _ := io.ReadAll(io.LimitReader(req.Body, int64(maxCap)+1))
		if len(rawReqBody) > maxCap {
			reqTrunc = true
			reqBodyCap.Write(rawReqBody[:maxCap])
		} else {
			reqBodyCap.Write(rawReqBody)
		}
		req.Body = io.NopCloser(io.MultiReader(bytes.NewReader(rawReqBody), req.Body))
	}

	if err := req.Write(upWriter); err != nil {
		return err
	}

	resp, err := http.ReadResponse(upReader, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var respBodyCap bytes.Buffer
	var respTrunc bool
	if captureHTTP && resp.Body != nil {
		rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, int64(maxCap)+1))
		if len(rawResp) > maxCap {
			respTrunc = true
			respBodyCap.Write(rawResp[:maxCap])
		} else {
			respBodyCap.Write(rawResp)
		}
		resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(rawResp), resp.Body))
	}

	// Commit encrypted evidence BEFORE flushing response to client so subsequent
	// immediate tool calls (e.g. search_http_evidence) always observe the record.
	if captureHTTP && g.opts.Evidence != nil {
		hostForURL := authority
		if req.Host != "" && !strings.Contains(authority, ":") {
			hostForURL = req.Host
		}
		uriForSave := rawURI
		if !strings.HasPrefix(uriForSave, "/") {
			uriForSave = "/" + uriForSave
		}
		fullURL := scheme + "://" + hostForURL + uriForSave

		execID := attr.ExecutionID
		capMode := evidence.CaptureModeEgressProxy
		src := "sandbox_egress_gateway"
		noteParts := []string{"orig_dst=" + pinnedOrigDst}
		if isMITM {
			capMode = evidence.CaptureModeSandboxMITM
			src = "sandbox_egress_mitm"
		}
		if attr.AssessmentID != "" {
			noteParts = append(noteParts, "assessment_id="+attr.AssessmentID)
		}
		if attr.StepID != "" {
			noteParts = append(noteParts, "step_id="+attr.StepID)
		}

		rec := evidence.Record{
			Identity: evidence.Identity{
				OwnerID:        binding.OwnerUserID,
				ProjectID:      resolvedProjID,
				ConversationID: binding.ConversationID,
				ExecutionID:    execID,
			},
			Kind:       "http",
			Source:     src,
			Method:     req.Method,
			URL:        sanitizeURLUserinfo(fullURL),
			Status:     resp.StatusCode,
			DurationMS: time.Since(start).Milliseconds(),
			Truncated:  reqTrunc || respTrunc,
			Provenance: &evidence.Provenance{
				CaptureMode: capMode,
				Note:        strings.Join(noteParts, "; "),
			},
		}
		var sErr error
		if isMITM {
			_, sErr = g.opts.Evidence.SaveExplicit(ctx, rec, evidence.Payload{
				RequestHeaders:  req.Header.Clone(),
				Request:         reqBodyCap.Bytes(),
				ResponseHeaders: resp.Header.Clone(),
				Response:        respBodyCap.Bytes(),
			})
		} else {
			_, sErr = g.opts.Evidence.Save(ctx, rec, evidence.Payload{
				RequestHeaders:  req.Header.Clone(),
				Request:         reqBodyCap.Bytes(),
				ResponseHeaders: resp.Header.Clone(),
				Response:        respBodyCap.Bytes(),
			})
		}
		if sErr == nil {
			g.capturedHTTP.Add(1)
			if isMITM {
				g.capturedMITM.Add(1)
			}
		}
	}

	writeErr := resp.Write(clientWriter)
	if resp.Close {
		return io.EOF
	}
	return writeErr
}
