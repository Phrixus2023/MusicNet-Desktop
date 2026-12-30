package devicesync

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"musicnet/internal/config"
	"musicnet/internal/library"
	"musicnet/internal/model"
)

type fakeNet struct {
	mu    sync.Mutex
	blobs map[string][]byte
	peers map[string][]string
}

func newFakeNet() *fakeNet {
	return &fakeNet{blobs: map[string][]byte{}, peers: map[string][]string{}}
}

func (n *fakeNet) transport(id string) *fakeTransport { return &fakeTransport{n: n, id: id} }

func (n *fakeNet) connect(a, b string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.peers[a] = append(n.peers[a], b)
	n.peers[b] = append(n.peers[b], a)
}

type fakeTransport struct {
	n  *fakeNet
	id string
}

func (f *fakeTransport) SelfNodeID() string { return f.id }

func (f *fakeTransport) DeviceSyncPeers() []string {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	return append([]string(nil), f.n.peers[f.id]...)
}

func (f *fakeTransport) PublishDeviceSync(data []byte) error {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	f.n.blobs[f.id] = append([]byte(nil), data...)
	return nil
}

func (f *fakeTransport) FetchDeviceSync(peerID string) ([]byte, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	b, ok := f.n.blobs[peerID]
	if !ok {
		return nil, errors.New("not found")
	}
	return append([]byte(nil), b...), nil
}

type nodeEnv struct {
	lib *library.Library
	cfg *config.Store
	svc *Service
	tr  *fakeTransport
}

func newNodeEnv(t *testing.T, root, id string, net *fakeNet, key string) *nodeEnv {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lib.Close() })
	cfg, err := config.Open(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		if _, err := cfg.Update(func(s *config.Settings) {
			s.DeviceSyncEnabled = true
			s.DeviceSyncKey = key
		}); err != nil {
			t.Fatal(err)
		}
	}
	tr := net.transport(id)
	svc := New(Deps{
		Lib: lib, Settings: cfg, Transport: tr,
		Logf: func(string, ...any) {},
	})
	return &nodeEnv{lib: lib, cfg: cfg, svc: svc, tr: tr}
}

func TestTwoDevicesSyncLibraryAndSettingsWithDeletion(t *testing.T) {
	root := t.TempDir()
	net := newFakeNet()
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	a := newNodeEnv(t, root, "device-a", net, key)
	b := newNodeEnv(t, root, "device-b", net, key)
	net.connect("device-a", "device-b")
	track := model.Track{Key: "netease:1", Source: "netease", ID: "1", Name: "测试歌曲", Artist: "歌手", Duration: 120}
	if err := a.lib.UpsertTrack(track); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lib.ToggleFavoriteTrack(track.Key); err != nil {
		t.Fatal(err)
	}
	list, err := a.lib.CreateList("我的通勤歌单", "", "", []model.Track{track})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.cfg.Update(func(s *config.Settings) { s.Quality = config.QualityLossless; s.Language = "en" }); err != nil {
		t.Fatal(err)
	}

	if err := a.svc.SyncNow(); err != nil {
		t.Fatalf("A sync: %v", err)
	}
	if err := b.svc.SyncNow(); err != nil {
		t.Fatalf("B sync: %v", err)
	}
	if favs := b.lib.FavoriteTracks(); len(favs) != 1 || favs[0].Key != track.Key {
		t.Fatalf("B 未同步到收藏: %+v", favs)
	}
	if _, ok := b.lib.GetList(list.Key); !ok {
		t.Fatalf("B 未同步到歌单 %s", list.Key)
	}
	if items := b.lib.ListItems(list.Key); len(items) != 1 || items[0].Key != track.Key {
		t.Fatalf("B 歌单曲目不一致: %+v", items)
	}
	if cur := b.cfg.Get(); cur.Quality != config.QualityLossless || cur.Language != "en" {
		t.Fatalf("B 未应用远程设置: %+v", cur)
	}

	// B 取消收藏并重命名歌单，再同步回 A。
	if _, err := b.lib.ToggleFavoriteTrack(track.Key); err != nil {
		t.Fatal(err)
	}
	if err := b.lib.RenameList(list.Key, "改名后的歌单"); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if favs := a.lib.FavoriteTracks(); len(favs) != 0 {
		t.Fatalf("A 应同步到删除墓碑，实际仍有收藏: %+v", favs)
	}
	if got, ok := a.lib.GetList(list.Key); !ok || got.Name != "改名后的歌单" {
		t.Fatalf("A 未同步到歌单改名: %+v ok=%v", got, ok)
	}

	// 另一把同步码的设备不能解密，也不应修改本地数据。
	c := newNodeEnv(t, root, "device-c", net, "")
	otherKey, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.cfg.Update(func(s *config.Settings) { s.DeviceSyncEnabled = true; s.DeviceSyncKey = otherKey }); err != nil {
		t.Fatal(err)
	}
	net.connect("device-c", "device-a")
	if err := c.svc.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if favs := c.lib.FavoriteTracks(); len(favs) != 0 {
		t.Fatalf("不同同步码设备不应同步到数据: %+v", favs)
	}
	if cur := c.cfg.Get(); cur.Quality == config.QualityLossless {
		t.Fatalf("不同同步码设备不应应用远程设置: %+v", cur)
	}
}

func TestEncryptDecryptRejectsWrongKey(t *testing.T) {
	k1, _ := GenerateKey()
	k2, _ := GenerateKey()
	b1, _ := decodeKey(k1)
	b2, _ := decodeKey(k2)
	wire, err := encryptSnapshot(b1, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptSnapshot(b2, wire); err == nil {
		t.Fatal("错误同步码不应解密成功")
	}
	plain, err := decryptSnapshot(b1, wire)
	if err != nil || string(plain) != "hello" {
		t.Fatalf("正确同步码解密失败: %q %v", plain, err)
	}
}
