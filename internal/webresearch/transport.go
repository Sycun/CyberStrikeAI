package webresearch

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/net/proxy"
)

// Pin destination DNS even behind a proxy. A normal HTTP forward proxy would
// resolve the absolute URI itself, bypassing the host's address validation.
func transportFor(u *url.URL, addresses []string, proxyURL string, insecure bool) (*http.Transport, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	minTLS := uint16(tls.VersionTLS12)
	if insecure {
		minTLS = tls.VersionTLS10
	}
	tr.TLSClientConfig = &tls.Config{
		MinVersion:         minTLS,
		ServerName:         u.Hostname(),
		InsecureSkipVerify: insecure, //nolint:gosec // explicit pentest target option on http_request only
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	if proxyURL == "" {
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			var lastErr error
			for _, addr := range addresses {
				conn, err := dialer.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				lastErr = err
				if ctx.Err() != nil {
					break
				}
			}
			if lastErr == nil {
				lastErr = errors.New("no available target address")
			}
			return nil, lastErr
		}
		return tr, nil
	}
	p, e := url.Parse(proxyURL)
	if e != nil || p.Hostname() == "" {
		return nil, errors.New("invalid outbound proxy")
	}
	targetPort := u.Port()
	if targetPort == "" {
		targetPort = "80"
		if u.Scheme == "https" {
			targetPort = "443"
		}
	}
	targets := addresses
	if len(targets) == 0 {
		targets = []string{net.JoinHostPort(u.Hostname(), targetPort)}
	}
	if p.Scheme == "socks5" || p.Scheme == "socks5h" {
		pCopy := *p
		pCopy.Scheme = "socks5"
		d, e := proxy.FromURL(&pCopy, dialer)
		if e != nil {
			return nil, errors.New("invalid SOCKS5 proxy")
		}
		cd, ok := d.(proxy.ContextDialer)
		if !ok {
			return nil, errors.New("SOCKS5 proxy does not support cancellation")
		}
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			var lastErr error
			for _, addr := range targets {
				conn, err := cd.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				lastErr = err
				if ctx.Err() != nil {
					break
				}
			}
			return nil, lastErr
		}
		return tr, nil
	}
	if p.Scheme != "http" && p.Scheme != "https" {
		return nil, errors.New("invalid outbound proxy scheme")
	}
	// If local DNS could not resolve an authorized private target behind an HTTP proxy,
	// let Go's standard proxy transport forward the hostname directly to the proxy.
	if len(addresses) == 0 {
		tr.Proxy = http.ProxyURL(p)
		return tr, nil
	}
	dialViaConnect := func(ctx context.Context, target string) (net.Conn, int, error) {
		port := p.Port()
		if port == "" {
			port = "80"
			if p.Scheme == "https" {
				port = "443"
			}
		}
		endpoint := net.JoinHostPort(p.Hostname(), port)
		conn, e := dialer.DialContext(ctx, "tcp", endpoint)
		if e != nil {
			return nil, 0, e
		}
		success := false
		defer func() {
			if !success {
				conn.Close()
			}
		}()
		deadline := time.Now().Add(15 * time.Second)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		_ = conn.SetDeadline(deadline)
		if p.Scheme == "https" {
			secure := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: p.Hostname()})
			if e = secure.HandshakeContext(ctx); e != nil {
				return nil, 0, e
			}
			conn = secure
		}
		req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}, Host: target, Header: make(http.Header)}
		if p.User != nil {
			pass, _ := p.User.Password()
			req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(p.User.Username()+":"+pass)))
		}
		if e = req.Write(conn); e != nil {
			return nil, 0, e
		}
		reader := bufio.NewReader(conn)
		resp, e := http.ReadResponse(reader, req)
		if e != nil {
			return nil, 0, e
		}
		if resp.StatusCode != 200 {
			return nil, resp.StatusCode, errors.New("proxy rejected CONNECT request")
		}
		_ = conn.SetDeadline(time.Time{})
		success = true
		return &bufferedConn{Conn: conn, reader: reader}, 200, nil
	}
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var lastErr error
		for _, addr := range targets {
			conn, _, err := dialViaConnect(ctx, addr)
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				break
			}
		}
		return nil, lastErr
	}
	return tr, nil
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
