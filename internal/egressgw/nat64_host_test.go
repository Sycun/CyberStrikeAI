package egressgw

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestNAT64And6to4TransitionIPBlocksAndHostConflict421(t *testing.T) {
	// 1. NAT64 embedding AWS IMDS 169.254.169.254 (a9fe:a9fe) must ALWAYS be forbidden.
	imdsNat64 := netip.MustParseAddr("64:ff9b::a9fe:a9fe")
	if _, forbidden := isAlwaysForbiddenIP(imdsNat64); !forbidden {
		t.Fatal("expected NAT64-embedded IMDS address 64:ff9b::a9fe:a9fe to be unconditionally forbidden")
	}

	// 2. 6to4 embedding 127.0.0.1 (2002:7f00:0001::1) must ALWAYS be forbidden.
	loopback6to4 := netip.MustParseAddr("2002:7f00:0001::1")
	if _, forbidden := isAlwaysForbiddenIP(loopback6to4); !forbidden {
		t.Fatal("expected 6to4-embedded loopback address 2002:7f00:0001::1 to be unconditionally forbidden")
	}

	// 3. Generic NAT64 / 6to4 addresses are treated as restricted private/transition ranges when allow_private_http=false.
	for _, raw := range []string{"64:ff9b::0808:0808", "64:ff9b:1::1", "2002:0808:0808::1"} {
		if !isPrivateAddress(netip.MustParseAddr(raw)) {
			t.Fatalf("expected transition IPv6 %s to be guarded by allow_private_http", raw)
		}
	}

	// 4. Conflicting HTTP Host header vs authorized authority must return 421 Misdirected Request without forwarding upstream.
	gw := New(Options{})
	req, _ := http.NewRequest(http.MethodGet, "http://authorized.example.test/status", nil)
	req.Host = "internal-admin.corp.local"
	var clientOut, upstreamOut bytes.Buffer
	err := gw.forwardAndRecordHTTPTransaction(
		context.Background(),
		&clientOut,
		&upstreamOut,
		bufio.NewReader(strings.NewReader("")),
		req,
		"http",
		"authorized.example.test:80",
		"93.184.216.34:80",
		ScopeBinding{},
		proxyContextAttribution{},
		"",
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if upstreamOut.Len() != 0 {
		t.Fatal("conflicting Host request must NOT be written upstream")
	}
	if !strings.Contains(clientOut.String(), "421 Misdirected Request") {
		t.Fatalf("expected 421 Misdirected Request response, got:\n%s", clientOut.String())
	}
}
