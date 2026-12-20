package app

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"go.uber.org/zap"
)

// peekedConn hands the connection to net/http or crypto/tls after the first byte has been pre-read.
type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

// chanListener delivers sniffed and redirected connections to a single long-lived http.Server.Serve,
// preserving http.Server's unexported HTTP/2 configuration and Shutdown connection-tracking state.
type chanListener struct {
	addr      net.Addr
	conns     chan net.Conn
	closed    chan struct{}
	closeOnce sync.Once
}

func newChanListener(addr net.Addr) *chanListener {
	return &chanListener{
		addr:   addr,
		conns:  make(chan net.Conn, 128),
		closed: make(chan struct{}),
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c, ok := <-l.conns:
		if !ok || c == nil {
			return nil, net.ErrClosed
		}
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Enqueue(c net.Conn) bool {
	select {
	case <-l.closed:
		_ = c.Close()
		return false
	default:
	}
	select {
	case l.conns <- c:
		return true
	case <-l.closed:
		_ = c.Close()
		return false
	}
}

func (l *chanListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.closed)
		for {
			select {
			case c := <-l.conns:
				if c != nil {
					_ = c.Close()
				}
			default:
				return
			}
		}
	})
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

func isTLSHandshakeRecord(b byte) bool {
	return b == 0x16
}

func newHTTPToHTTPSRedirectHandler(httpsPort int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		var target string
		if httpsPort == 443 {
			target = fmt.Sprintf("https://%s%s", host, r.URL.RequestURI())
		} else {
			target = fmt.Sprintf("https://%s:%d%s", host, httpsPort, r.URL.RequestURI())
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	})
}

func portFromListenAddr(addr string) int {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 443
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 {
		return 443
	}
	return p
}

func ensureMainTLSConfigCerts(mode mainTLSMode, tlsConf *tls.Config, certFile, keyFile string) (*tls.Config, error) {
	if mode != mainTLSFromFiles {
		return tlsConf, nil
	}
	if tlsConf == nil {
		tlsConf = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if len(tlsConf.Certificates) > 0 {
		return tlsConf, nil
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	tlsConf.Certificates = []tls.Certificate{cert}
	return tlsConf, nil
}

type mainServerMux struct {
	ln          net.Listener
	tlsLis      *chanListener
	httpLis     *chanListener
	httpsSrv    *http.Server
	redirectSrv *http.Server
	logger      *zap.Logger
}

func newMainServerMux(ln net.Listener, httpsSrv *http.Server, httpsPort int, logger *zap.Logger) *mainServerMux {
	// net/http uses the header timeout for the TLS handshake and clears it before streaming the response.
	if httpsSrv.ReadHeaderTimeout == 0 {
		httpsSrv.ReadHeaderTimeout = 15 * time.Second
	}
	return &mainServerMux{
		ln:          ln,
		tlsLis:      newChanListener(ln.Addr()),
		httpLis:     newChanListener(ln.Addr()),
		httpsSrv:    httpsSrv,
		redirectSrv: &http.Server{Handler: newHTTPToHTTPSRedirectHandler(httpsPort), ReadHeaderTimeout: 10 * time.Second},
		logger:      logger,
	}
}

func (m *mainServerMux) Serve() error {
	tlsListener := tls.NewListener(m.tlsLis, m.httpsSrv.TLSConfig)
	go func() {
		if err := m.httpsSrv.Serve(tlsListener); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
			if m.logger != nil {
				m.logger.Error("HTTPS split service exited unexpectedly", zap.Error(err))
			}
		}
	}()
	go func() {
		if err := m.redirectSrv.Serve(m.httpLis); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
			if m.logger != nil {
				m.logger.Debug("HTTP redirect service exited", zap.Error(err))
			}
		}
	}()

	for {
		conn, err := m.ln.Accept()
		if err != nil {
			_ = m.tlsLis.Close()
			_ = m.httpLis.Close()
			if errors.Is(err, net.ErrClosed) {
				return http.ErrServerClosed
			}
			return err
		}
		go m.handleConn(conn)
	}
}

func (m *mainServerMux) handleConn(raw net.Conn) {
	if err := raw.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		_ = raw.Close()
		return
	}
	br := bufio.NewReader(raw)
	b, err := br.Peek(1)
	if err != nil {
		_ = raw.Close()
		return
	}
	_ = raw.SetReadDeadline(time.Time{})

	pc := &peekedConn{Conn: raw, r: br}
	if isTLSHandshakeRecord(b[0]) {
		m.tlsLis.Enqueue(pc)
		return
	}
	m.httpLis.Enqueue(pc)
}

func (m *mainServerMux) Shutdown(ctx context.Context) error {
	_ = m.ln.Close()
	_ = m.tlsLis.Close()
	_ = m.httpLis.Close()
	var err1, err2 error
	if m.httpsSrv != nil {
		err1 = m.httpsSrv.Shutdown(ctx)
	}
	if m.redirectSrv != nil {
		err2 = m.redirectSrv.Shutdown(ctx)
	}
	if err1 != nil {
		return err1
	}
	return err2
}
