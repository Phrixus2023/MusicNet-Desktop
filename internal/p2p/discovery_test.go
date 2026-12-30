package p2p

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"musicnet/internal/cache"
	"musicnet/internal/discovery"
	"yaocore/node/identity"
	"yaocore/node/stun"
)

func newDiscoveryTestService(t *testing.T, name string) (*Service, string) {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	store, err := cache.Open(t.TempDir(), id.NodeIDHex())
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	svc, err := New(Config{
		Dir:         t.TempDir(),
		DataDir:     t.TempDir(),
		Store:       store,
		Name:        name,
		DisableMDNS: true,
		Version:     "test",
	}, id)
	if err != nil {
		t.Fatalf("p2p.New: %v", err)
	}
	t.Cleanup(svc.Stop)
	return svc, id.NodeIDHex()
}

func TestDiscoveryCycleRegistersAndFindsPeer(t *testing.T) {
	srv := discovery.NewServer(discovery.Options{TTL: time.Minute})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	svcA, idA := newDiscoveryTestService(t, "NodeA")
	svcB, idB := newDiscoveryTestService(t, "NodeB")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 不启动后台循环，直接手动走周期，避免测试等待真实心跳间隔。
	svcA.discoveryCycle(ctx, ts.URL)
	svcB.discoveryCycle(ctx, ts.URL)
	// A 的第一次登记发生在 B 之前，再跑一次周期以拉取 B。
	svcA.discoveryCycle(ctx, ts.URL)

	waitPeer := func(svc *Service, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			for _, p := range svc.Peers() {
				if p.ID == want {
					return
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("peer %s not discovered; peers=%+v", want, svc.Peers())
	}
	waitPeer(svcA, idB)
	waitPeer(svcB, idA)

	if got := svcA.Card(); got == "" {
		t.Fatal("expected service card to be present")
	}
}

func TestRelayOnlySeedRegistersForUpdateAndDiscovery(t *testing.T) {
	relayID, _ := identity.Generate()
	relaySvc, err := New(Config{
		Dir: t.TempDir(), DataDir: t.TempDir(), Name: "musicnet-seed", DisableMDNS: true, RelayOnly: true, Version: "test",
	}, relayID)
	if err != nil {
		t.Fatalf("relay seed New: %v", err)
	}
	t.Cleanup(relaySvc.Stop)
	relaySvc.EnableEmbeddedSTUN()
	relayAddr := net.JoinHostPort("127.0.0.1", itoa(relaySvc.LocalPort()))
	// 模拟公网种子：见面卡固定写公网可达地址。
	relaySvc.cfg.AdvertiseAddr = relayAddr
	_ = relaySvc
	srv := discovery.NewServer(discovery.Options{
		TTL: time.Minute, STUNAdvertise: relayAddr, RelayAdvertise: relayAddr, RelayID: relaySvc.NodeID(),
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	relaySvc.discoveryCycle(ctx, ts.URL)

	resp, err := http.Get(ts.URL + "/v1/peers?limit=10")
	if err != nil {
		t.Fatalf("get peers: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Peers []discovery.PeerEntry `json:"peers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode peers: %v", err)
	}
	if len(out.Peers) != 1 || out.Peers[0].NodeID != relaySvc.NodeID() {
		t.Fatalf("seed not registered as discovery peer: %+v", out.Peers)
	}
	if out.Peers[0].Addrs == nil || len(out.Peers[0].Addrs) == 0 {
		t.Fatalf("seed card missing advertised address: %+v", out.Peers[0])
	}
	foundAdv := false
	for _, a := range out.Peers[0].Addrs {
		if a == "udp/"+relayAddr {
			foundAdv = true
		}
	}
	if !foundAdv {
		t.Fatalf("seed card addrs = %v, want public %s", out.Peers[0].Addrs, relayAddr)
	}
}

func TestEmbeddedSTUNAndRelayFallback(t *testing.T) {
	// 中继节点：与 STUN 共用同一个 UDP 端口，不参与发现和普通拨号。
	relayID, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	relaySvc, err := New(Config{
		Dir: t.TempDir(), DataDir: t.TempDir(), Name: "Relay", DisableMDNS: true, RelayOnly: true, Version: "test",
	}, relayID)
	if err != nil {
		t.Fatalf("relay New: %v", err)
	}
	t.Cleanup(relaySvc.Stop)
	relaySvc.EnableEmbeddedSTUN()
	relayAddr := net.JoinHostPort("127.0.0.1", itoa(relaySvc.LocalPort()))

	// 同一端口既能回答 STUN，也能作为中继转发。
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("probe listen: %v", err)
	}
	defer probe.Close()
	ext, err := stun.Query(probe, relayAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("embedded STUN query: %v", err)
	}
	if want := probe.LocalAddr().(*net.UDPAddr).Port; ext.Port != want {
		t.Fatalf("STUN mapped port = %d, want %d", ext.Port, want)
	}

	srv := discovery.NewServer(discovery.Options{
		TTL: time.Minute, STUNAdvertise: relayAddr,
		RelayAdvertise: relayAddr, RelayID: relaySvc.NodeID(),
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	svcA, _ := newDiscoveryTestService(t, "NodeA")
	svcB, idB := newDiscoveryTestService(t, "NodeB")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 记录发现服务器地址，否则 relayConfig 会因地址不匹配而丢弃中继配置。
	svcA.discMu.Lock()
	svcA.discURL = ts.URL
	svcA.discMu.Unlock()
	// A 正常走发现周期（取得中继配置）；B 只向中继报到，不登记到发现服务器，
	// 避免 A 通过发现列表建立局域网直连而绕过中继兜底。
	svcA.discoveryCycle(ctx, ts.URL)
	if err := svcB.node.AnnounceRelay(relayAddr, relaySvc.NodeID()); err != nil {
		t.Fatalf("NodeB announce relay: %v", err)
	}
	// AnnounceRelay 只发送报到包不等回包；等中继表真正学到双方地址后再拨号。
	waitUntil := time.Now().Add(time.Second)
	for time.Now().Before(waitUntil) {
		tbl := relaySvc.node.RelayTable()
		_, rID := svcA.relayConfig()
		if tbl != nil && tbl.Len() >= 2 && rID != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 构造一个不可直连的公网地址，强制走中继兜底。
	card, err := svcB.node.Card([]string{"udp/203.0.113.1:9"}, "NodeB", musicNetCardNote)
	if err != nil {
		t.Fatalf("card: %v", err)
	}
	if err := svcA.dialCard(card, 2*time.Second); err != nil {
		t.Fatalf("dialCard via relay: %v", err)
	}
	if st := relaySvc.node.RelayStats(); st.Forwarded == 0 {
		t.Fatalf("relay forwarded = 0, fallback did not use relay: %+v", st)
	}
	if st := svcA.node.SessionState(idB); st != "alive" {
		t.Fatalf("relay session state = %q, want alive", st)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
