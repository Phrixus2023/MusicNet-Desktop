package discovery

import (
	"context"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"yaocore/node/identity"
	"yaocore/node/meeting"
	"yaocore/node/stun"
)

func testCard(t *testing.T, note string) string {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	card, err := meeting.Make(id, []string{"udp/8.8.8.8:23456"}, "TestNode", note)
	if err != nil {
		t.Fatalf("meeting.Make: %v", err)
	}
	text, err := card.Encode()
	if err != nil {
		t.Fatalf("card.Encode: %v", err)
	}
	return text
}

func TestServerAnnouncePeersAndExpiry(t *testing.T) {
	now := time.Unix(1700000000, 0)
	srv := NewServer(Options{TTL: 30 * time.Second, STUNAdvertise: "stun.example.com:3478", RelayAdvertise: "relay.example.com:3478", RelayID: "0123456789abcdef0123456789abcdef"})
	srv.now = func() time.Time { return now }
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := NewClient(ts.URL)
	ctx := context.Background()

	cfg, err := client.Config(ctx)
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	if cfg.Version != ProtocolVersion || cfg.TTLSeconds != 30 || cfg.STUN != "stun.example.com:3478" ||
		cfg.Relay != "relay.example.com:3478" || cfg.RelayID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected config: %+v", cfg)
	}

	cardA := testCard(t, "MusicNet 音乐缓存节点")
	cardB := testCard(t, "MusicNet 音乐缓存节点")

	if _, err := client.Announce(ctx, cardA); err != nil {
		t.Fatalf("announce A: %v", err)
	}
	resp, err := client.Announce(ctx, cardB)
	if err != nil {
		t.Fatalf("announce B: %v", err)
	}
	if !resp.OK || len(resp.Peers) != 1 {
		t.Fatalf("expected B to see A, got %+v", resp)
	}
	if resp.Peers[0].Card != cardA || len(resp.Peers[0].Addrs) == 0 {
		t.Fatalf("unexpected peer entry: %+v", resp.Peers[0])
	}

	peers, err := client.Peers(ctx, "", 10)
	if err != nil {
		t.Fatalf("Peers: %v", err)
	}
	if len(peers.Peers) != 2 {
		t.Fatalf("expected 2 peers, got %d", len(peers.Peers))
	}

	now = now.Add(31 * time.Second)
	peers, err = client.Peers(ctx, "", 10)
	if err != nil {
		t.Fatalf("Peers after expiry: %v", err)
	}
	if len(peers.Peers) != 0 {
		t.Fatalf("expected expired peers removed, got %d", len(peers.Peers))
	}

	if _, err := client.Announce(ctx, testCard(t, "OtherApp")); err == nil {
		t.Fatal("expected non-MusicNet card to be rejected")
	}
	if _, err := client.Announce(ctx, "not-a-card"); err == nil {
		t.Fatal("expected invalid card to be rejected")
	}
}

func TestSTUNBindingResponse(t *testing.T) {
	serverConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen stun: %v", err)
	}
	defer serverConn.Close()
	go func() { _ = ServeSTUN(serverConn) }()

	clientConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen client: %v", err)
	}
	defer clientConn.Close()

	ext, err := stun.Query(clientConn, serverConn.LocalAddr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("stun.Query: %v", err)
	}
	wantPort := clientConn.LocalAddr().(*net.UDPAddr).Port
	if !ext.IP.Equal(net.ParseIP("127.0.0.1")) || ext.Port != wantPort {
		t.Fatalf("unexpected mapped addr %s, want 127.0.0.1:%d", ext.String(), wantPort)
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	if got := NormalizeBaseURL(" example.com:8787/ "); got != "http://example.com:8787" {
		t.Fatalf("unexpected normalize: %q", got)
	}
	if got := NormalizeBaseURL("https://music.example.com///"); got != "https://music.example.com" {
		t.Fatalf("unexpected normalize https: %q", got)
	}
	if got := NormalizeBaseURL(""); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}
