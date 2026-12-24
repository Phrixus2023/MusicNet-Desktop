package p2p

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"musicnet/internal/cache"
)

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", desc)
}

func TestContributionLedger(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "dataA")
	dirB := filepath.Join(root, "dataB")
	idA, err := EnsureIdentity(dirA)
	if err != nil {
		t.Fatal(err)
	}
	idB, err := EnsureIdentity(dirB)
	if err != nil {
		t.Fatal(err)
	}
	storeA, err := cache.Open(filepath.Join(dirA, "share"), idA.NodeIDHex())
	if err != nil {
		t.Fatal(err)
	}
	storeB, err := cache.Open(filepath.Join(dirB, "share"), idB.NodeIDHex())
	if err != nil {
		t.Fatal(err)
	}

	// 1) 托管缓存曲目（400KB 随机内容）
	audio := make([]byte, 400*1024)
	for i := range audio {
		audio[i] = byte((i*131 + 17) % 251)
	}
	if _, err := storeA.Add(audio, cache.Meta{Key: "test:track1", Ext: "mp3", Title: "缓存测试曲", Artist: "测试歌手", Duration: 123, Quality: "high", Source: "kugou"}); err != nil {
		t.Fatal(err)
	}
	// 2) 本地曲库文件夹里的曲目（60KB）
	libDir := filepath.Join(root, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	localData := bytes.Repeat([]byte{0x41, 0x42, 0x43, 0x44}, 15*1024)
	localFile := filepath.Join(libDir, "本地歌手 - 本地歌曲.mp3")
	if err := os.WriteFile(localFile, localData, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.ScanLibrary(t.Context(), []string{libDir}, nil); err != nil {
		t.Fatal(err)
	}
	localSum := sha256.Sum256(localData)
	localHash := hex.EncodeToString(localSum[:])

	svcA, err := New(Config{Dir: dirA, Store: storeA, Name: "NodeA", DisableMDNS: true}, idA)
	if err != nil {
		t.Fatal(err)
	}
	defer svcA.Stop()
	if err := svcA.PublishNow(); err != nil {
		t.Fatalf("publish A: %v", err)
	}
	svcB, err := New(Config{Dir: dirB, Store: storeB, Name: "NodeB", DisableMDNS: true}, idB)
	if err != nil {
		t.Fatal(err)
	}
	defer svcB.Stop()
	if _, err := svcB.AddPeerCard(svcA.Status().Card); err != nil {
		t.Fatalf("add peer: %v", err)
	}
	waitFor(t, 12*time.Second, "B sees A online", func() bool {
		for _, p := range svcB.Peers() {
			if p.Name == "NodeA" && p.Online {
				return true
			}
		}
		return false
	})

	got, err := svcB.FetchTrack(TrackQuery{Key: "test:track1"}, nil)
	if err != nil || got == nil {
		for _, p := range svcB.Peers() {
			cat, cerr := svcB.RefreshCatalog(p.ID)
			t.Logf("peer %s online=%v session=%s refresh err=%v cat=%v", p.ID, p.Online, p.Session, cerr, cat != nil)
		}
		t.Fatalf("fetch cache track: res=%v err=%v", got, err)
	}
	if !bytes.Equal(got.Data, audio) {
		t.Fatalf("fetched audio mismatch")
	}
	waitFor(t, 8*time.Second, "cache serve recorded", func() bool {
		return svcA.Contribution().TotalCalls >= 1
	})
	c := svcA.Contribution()
	if c.TotalPoints < 1 || c.TotalBytes <= 0 || len(c.Recent) == 0 {
		t.Fatalf("bad contribution: %+v", c)
	}
	r0 := c.Recent[0]
	if r0.Kind != "cache" || r0.Title != "缓存测试曲" || r0.PeerID == "" || r0.TrackHash != got.Meta.Hash {
		t.Fatalf("bad record: %+v", r0)
	}
	t.Logf("cache record: %+v", r0)

	got2, err := svcB.FetchTrack(TrackQuery{Key: "local:" + localHash}, nil)
	if err != nil || got2 == nil {
		t.Fatalf("fetch local track: res=%v err=%v", got2, err)
	}
	if !bytes.Equal(got2.Data, localData) {
		t.Fatalf("fetched local audio mismatch")
	}
	waitFor(t, 8*time.Second, "local serve recorded", func() bool {
		return svcA.Contribution().TotalCalls >= 2
	})
	c2 := svcA.Contribution()
	foundLocal := false
	for _, r := range c2.Recent {
		if r.Kind == "local" && r.Title == "本地歌曲" && r.Artist == "本地歌手" && r.TrackHash == localHash && r.PeerID != "" {
			foundLocal = true
			t.Logf("local record: %+v", r)
		}
	}
	if !foundLocal {
		t.Fatalf("local serve record missing: %+v", c2.Recent)
	}
	if c2.TotalPoints != c.Recent[0].Points+c2.Recent[0].Points && c2.TotalPoints < 2 {
		t.Fatalf("points not accumulated: %+v", c2)
	}
	raw, rerr := os.ReadFile(filepath.Join(dirA, "contrib.json"))
	if rerr != nil {
		t.Fatalf("contrib.json missing: %v", rerr)
	}
	var saved contribFile
	if jerr := json.Unmarshal(raw, &saved); jerr != nil || saved.TotalCalls != 2 {
		t.Fatalf("bad contrib.json: err=%v calls=%d", jerr, saved.TotalCalls)
	}

	// 单曲 P2P 取用热度：A 本机先有记录，发布到 DHT 后 B 汇总在线节点也能看到。
	localHeat := svcA.HeatSummary(false)
	if len(localHeat.Tracks) == 0 || localHeat.Tracks[0].Listeners < 1 || localHeat.Tracks[0].Serves < 1 {
		t.Fatalf("local heat missing: %+v", localHeat)
	}
	waitFor(t, 15*time.Second, "heat doc visible to B", func() bool {
		sum := svcB.HeatSummary(true)
		for _, h := range sum.Tracks {
			if h.Title == "缓存测试曲" && h.TrackHash == got.Meta.Hash && h.Listeners >= 1 && h.Serves >= 1 && h.Score >= 100 {
				return true
			}
		}
		return false
	})
	agg := svcB.HeatSummary(true)
	if agg.Nodes < 2 || agg.PeersOnline < 1 {
		t.Fatalf("bad aggregate participants: %+v", agg)
	}
	if _, err := os.Stat(filepath.Join(dirA, "heat.json")); err != nil {
		t.Fatalf("heat.json missing: %v", err)
	}
}
