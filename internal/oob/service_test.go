package oob

import (
	"context"
	"database/sql"
	"encoding/binary"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	_ "github.com/mattn/go-sqlite3"
)

func buildDNSQueryPacket(qname string) []byte {
	pkt := make([]byte, 12)
	binary.BigEndian.PutUint16(pkt[0:2], 0x1337) // ID
	binary.BigEndian.PutUint16(pkt[2:4], 0x0100) // Standard query, RD=1
	binary.BigEndian.PutUint16(pkt[4:6], 1)      // QDCOUNT=1
	for _, lbl := range strings.Split(qname, ".") {
		pkt = append(pkt, byte(len(lbl)))
		pkt = append(pkt, []byte(lbl)...)
	}
	pkt = append(pkt, 0x00)       // Root label
	pkt = append(pkt, 0x00, 0x01) // QTYPE=A
	pkt = append(pkt, 0x00, 0x01) // QCLASS=IN
	return pkt
}

func TestOOBNativeHTTPAndUDPDNSCallbacksAndWakeHook(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:oobtest?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE oob_tokens (
			token TEXT PRIMARY KEY, owner_user_id TEXT, project_id TEXT, conversation_id TEXT,
			assessment_id TEXT, step_id TEXT, note TEXT, dns_domain TEXT, http_url TEXT,
			expires_at DATETIME, created_at DATETIME
		);
		CREATE TABLE oob_hits (
			id TEXT PRIMARY KEY, token TEXT, protocol TEXT, remote_addr TEXT,
			qname_or_path TEXT, summary TEXT, evidence_id TEXT, observed_at DATETIME
		);
	`)
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService(db, config.OOBConfig{
		Enabled:        true,
		HTTPListenAddr: "127.0.0.1:0",
		DNSListenAddr:  "127.0.0.1:0",
		PublicDomain:   "oob.example.test",
	}, nil)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()

	var wakeHits atomic.Int32
	svc.OnHit(func(tok TokenRecord, hit HitRecord) {
		if tok.AssessmentID == "assess-42" {
			wakeHits.Add(1)
		}
	})

	ctx := context.Background()
	probe, err := svc.IssueProbe(ctx, IssueInput{
		OwnerUserID:    "u1",
		ProjectID:      "p1",
		ConversationID: "c1",
		AssessmentID:   "assess-42",
		StepID:         "s1",
		Note:           "async callback check",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Trigger HTTP callback.
	resp, err := http.Get(probe.HTTPURL + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	// 2. Trigger UDP DNS callback.
	_, dnsAddr := svc.BoundAddresses()
	udpConn, err := net.DialTimeout("udp", dnsAddr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	_ = udpConn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := udpConn.Write(buildDNSQueryPacket("sub." + probe.DNSDomain)); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 512)
	n, err := udpConn.Read(reply)
	if err != nil || n < 16 {
		t.Fatalf("expected valid DNS reply packet, got n=%d err=%v", n, err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && wakeHits.Load() < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	if wakeHits.Load() < 2 {
		t.Fatalf("expected 2 async wake callbacks (HTTP + DNS), got %d", wakeHits.Load())
	}

	hits, err := svc.CheckHits(ctx, probe.Token, "c1", "p1")
	if err != nil || len(hits) != 2 {
		t.Fatalf("CheckHits expected 2 recorded hits, got len=%d err=%v", len(hits), err)
	}
}
