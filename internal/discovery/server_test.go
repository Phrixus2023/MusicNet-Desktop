package discovery

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	yaomeeting "musicnet/internal/hostcore/yaomeeting"
	yaostun "musicnet/internal/hostcore/yaostun"
)

// testIdentity 是 discovery 单测用的确定性身份，不拉起宿主进程。
type testIdentity struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
	id   string
}

func newTestIdentity(t *testing.T) *testIdentity {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	nid := yaomeeting.NodeIDFromPub(pub)
	return &testIdentity{pub: pub, priv: priv, id: hex.EncodeToString(nid[:])}
}

func (i *testIdentity) NodeIDHex() string         { return i.id }
func (i *testIdentity) Ed25519PublicKey() []byte  { return append([]byte(nil), i.pub...) }
func (i *testIdentity) PowNonceValue() uint64     { return 0 }
func (i *testIdentity) SignMsg(msg []byte) []byte { return ed25519.Sign(i.priv, msg) }

func testCard(t *testing.T, note string) string {
	t.Helper()
	id := newTestIdentity(t)
	card, err := yaomeeting.Make(id, []string{"udp/8.8.8.8:23456"}, "TestNode", note)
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

func TestIndexBloomLocatesCandidatePeer(t *testing.T) {
	now := time.Unix(1700000000, 0)
	srv := NewServer(Options{TTL: 30 * time.Second})
	srv.now = func() time.Time { return now }
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := NewClient(ts.URL)
	ctx := context.Background()

	cardA := testCard(t, "MusicNet 音乐缓存节点")
	cardB := testCard(t, "MusicNet 音乐缓存节点")
	idxA := BuildBloomIndex([]string{"kuwo:1", "netease:2", "local:abc"})
	if len(idxA) != IndexBytes {
		t.Fatalf("unexpected bloom size: %d", len(idxA))
	}
	if _, err := client.AnnounceWithIndex(ctx, cardA, idxA); err != nil {
		t.Fatalf("announce A: %v", err)
	}
	if _, err := client.AnnounceWithIndex(ctx, cardB, BuildBloomIndex([]string{"qq:9"})); err != nil {
		t.Fatalf("announce B: %v", err)
	}
	resp, err := client.LocateIndex(ctx, "netease:2", "", 10)
	if err != nil {
		t.Fatalf("LocateIndex: %v", err)
	}
	if len(resp.Peers) != 1 || resp.Peers[0].NodeID == "" || resp.Peers[0].Name != "TestNode" {
		t.Fatalf("unexpected index peers: %+v", resp.Peers)
	}
	cardAObj, _ := yaomeeting.DecodeCard(cardA)
	if !strings.EqualFold(resp.Peers[0].NodeID, cardAObj.NodeID) {
		t.Fatalf("unexpected node id: %s", resp.Peers[0].NodeID)
	}
	miss, err := client.LocateIndex(ctx, "kuwo:404", "", 10)
	if err != nil {
		t.Fatalf("LocateIndex miss: %v", err)
	}
	if len(miss.Peers) != 0 {
		t.Fatalf("expected no candidate for unknown key, got %+v", miss.Peers)
	}
	if _, err := client.AnnounceWithIndex(ctx, cardB, []byte("bad-index")); err == nil {
		t.Fatal("expected malformed index to be rejected")
	}
	now = now.Add(31 * time.Second)
	expired, err := client.LocateIndex(ctx, "netease:2", "", 10)
	if err != nil {
		t.Fatalf("LocateIndex after expiry: %v", err)
	}
	if len(expired.Peers) != 0 {
		t.Fatalf("expected expired index peers removed, got %+v", expired.Peers)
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

	ext, err := yaostun.Query(clientConn, serverConn.LocalAddr().String(), 2*time.Second)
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
