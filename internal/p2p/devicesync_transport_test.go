package p2p

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"musicnet/internal/cache"
)

func TestPublishAndFetchDeviceSyncSnapshot(t *testing.T) {
	root := t.TempDir()
	mk := func(name string) (*Service, *cache.Store) {
		dir := filepath.Join(root, name)
		id, err := EnsureIdentity(dir)
		if err != nil {
			t.Fatal(err)
		}
		store, err := cache.Open(filepath.Join(dir, "share"), id.NodeIDHex())
		if err != nil {
			t.Fatal(err)
		}
		svc, err := New(Config{Dir: dir, DataDir: dir, Store: store, Name: name, DisableMDNS: true}, id)
		if err != nil {
			t.Fatal(err)
		}
		return svc, store
	}
	a, _ := mk("syncA")
	defer a.Stop()
	b, _ := mk("syncB")
	defer b.Stop()
	if _, err := b.AddPeerCard(a.Status().Card); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 12*time.Second, "B sees A online", func() bool {
		for _, p := range b.Peers() {
			if p.ID == a.SelfNodeID() && p.Online {
				return true
			}
		}
		return false
	})
	payload := bytes.Repeat([]byte("encrypted-sync-payload-"), 4096)
	if err := a.PublishDeviceSync(payload); err != nil {
		t.Fatalf("publish device sync: %v", err)
	}
	got, err := b.FetchDeviceSync(a.SelfNodeID())
	if err != nil {
		t.Fatalf("fetch device sync: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("device sync payload mismatch: got %d want %d", len(got), len(payload))
	}
}
