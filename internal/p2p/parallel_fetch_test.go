package p2p

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"musicnet/internal/cache"
)

func TestFetchTrackParallelFromMultiplePeers(t *testing.T) {
	root := t.TempDir()
	var logMu sync.Mutex
	var logs []string
	logf := func(format string, args ...any) {
		logMu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		logMu.Unlock()
	}
	mk := func(name string) (*Service, *cache.Store, string) {
		dir := filepath.Join(root, name)
		id, err := EnsureIdentity(dir)
		if err != nil {
			t.Fatal(err)
		}
		store, err := cache.Open(filepath.Join(dir, "share"), id.NodeIDHex())
		if err != nil {
			t.Fatal(err)
		}
		svc, err := New(Config{Dir: dir, DataDir: dir, Store: store, Name: name, DisableMDNS: true, Logf: logf}, id)
		if err != nil {
			t.Fatal(err)
		}
		return svc, store, dir
	}
	audio := make([]byte, 420*1024)
	for i := range audio {
		audio[i] = byte((i*73 + 29) % 251)
	}
	meta := cache.Meta{Key: "test:parallel1", Ext: "mp3", Title: "并行取块测试", Artist: "测试歌手", Duration: 60, Quality: "high", Source: "kugou"}
	pubA, storeA, _ := mk("nodeA")
	defer pubA.Stop()
	pubC, storeC, _ := mk("nodeC")
	defer pubC.Stop()
	if _, err := storeA.Add(audio, meta); err != nil {
		t.Fatal(err)
	}
	if _, err := storeC.Add(audio, meta); err != nil {
		t.Fatal(err)
	}
	if err := pubA.PublishNow(); err != nil {
		t.Fatal(err)
	}
	if err := pubC.PublishNow(); err != nil {
		t.Fatal(err)
	}
	svcB, _, _ := mk("nodeB")
	defer svcB.Stop()
	for _, card := range []string{pubA.Status().Card, pubC.Status().Card} {
		if _, err := svcB.AddPeerCard(card); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, 15*time.Second, "B sees both publishers online", func() bool {
		seen := 0
		for _, p := range svcB.Peers() {
			if p.Online && (p.Name == "nodeA" || p.Name == "nodeC") {
				seen++
			}
		}
		return seen >= 2
	})
	var streamed bytes.Buffer
	res, err := svcB.FetchTrackWithSink(TrackQuery{Key: meta.Key}, nil, &testTrackSink{buf: &streamed})
	if err != nil {
		t.Fatalf("parallel fetch failed: %v", err)
	}
	if res == nil || !bytes.Equal(res.Data, audio) {
		t.Fatalf("parallel fetch data mismatch (len=%d)", len(streamed.Bytes()))
	}
	if !bytes.Equal(streamed.Bytes(), audio) {
		t.Fatalf("streamed data mismatch: got %d want %d", streamed.Len(), len(audio))
	}
	logMu.Lock()
	defer logMu.Unlock()
	found := false
	for _, line := range logs {
		if strings.Contains(line, "并行取回") && strings.Contains(line, "2 个提供节点") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("未走多节点并行取块路径，日志: %v", logs)
	}
}

type testTrackSink struct {
	buf *bytes.Buffer
}

func (s *testTrackSink) Begin(total int64, ext string) {}
func (s *testTrackSink) Write(p []byte) error {
	_, err := s.buf.Write(p)
	return err
}
func (s *testTrackSink) Abort(err error) {}
