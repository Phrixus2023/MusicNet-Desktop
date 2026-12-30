package cache

import (
	"errors"
	"testing"
)

func capTestData(seed byte, size int) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte((i*31 + int(seed)*17) % 251)
	}
	return b
}

func TestCapacityAutoEvictsLRU(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	const size = 600 * 1024
	s.SetMaxBytes(1 << 20) // 1 MB
	a := capTestData(1, size)
	b := capTestData(2, size)
	if _, err := s.Add(a, Meta{Key: "test:a", Ext: "mp3", Title: "A", AddedAt: 1000, LastAccessAt: 1000}); err != nil {
		t.Fatalf("add A: %v", err)
	}
	if _, err := s.Add(b, Meta{Key: "test:b", Ext: "mp3", Title: "B", AddedAt: 2000, LastAccessAt: 2000}); err != nil {
		t.Fatalf("add B should evict A: %v", err)
	}
	if _, ok := s.Lookup("test:a"); ok {
		t.Fatal("least recently used A should be evicted")
	}
	if _, ok := s.Lookup("test:b"); !ok {
		t.Fatal("newly added B should remain")
	}
	if got := s.ManagedBytes(); got > 1<<20 {
		t.Fatalf("managed bytes=%d exceeds limit after eviction", got)
	}
}

func TestProtectedAndPinnedTracksNotEvicted(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	const size = 600 * 1024
	s.SetMaxBytes(1 << 20)
	metaA, err := s.Add(capTestData(1, size), Meta{Key: "test:a", Ext: "mp3", Title: "A", AddedAt: 1000, LastAccessAt: 1000})
	if err != nil {
		t.Fatal(err)
	}
	// 把上限调到刚好等于 A 的大小，此时缓存已满且 A 受保护。
	s.SetMaxBytes(size)
	protected := map[string]bool{"test:a": true}
	s.SetProtector(func() map[string]bool { return protected })
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B"}); !errors.Is(err, ErrCacheLimit) {
		t.Fatalf("protected A should block eviction, got %v", err)
	}
	if _, ok := s.Lookup("test:a"); !ok {
		t.Fatal("protected A should remain")
	}
	if s.CheckCapacity() == nil {
		t.Fatal("full cache with only protected entries should report CheckCapacity")
	}

	// 去掉保护后，正在读取的 pin 仍应阻止淘汰。
	protected = nil
	s.PinHash(metaA.Hash)
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B"}); !errors.Is(err, ErrCacheLimit) {
		t.Fatalf("pinned A should block eviction, got %v", err)
	}
	if s.CheckCapacity() == nil {
		t.Fatal("full cache with only pinned entries should report CheckCapacity")
	}
	s.UnpinHash(metaA.Hash)
	if err := s.CheckCapacity(); err != nil {
		t.Fatalf("unpinned A is evictable, CheckCapacity should pass: %v", err)
	}
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B"}); err != nil {
		t.Fatalf("add B after unprotect/unpin: %v", err)
	}
	if _, ok := s.Lookup("test:a"); ok {
		t.Fatal("unprotected A should be evicted")
	}
}

func TestAliasGroupSharesProtectionAndEviction(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	const size = 600 * 1024
	s.SetMaxBytes(1 << 20)
	a := capTestData(1, size)
	if _, err := s.Add(a, Meta{Key: "test:a", Ext: "mp3", Title: "A", AddedAt: 1000, LastAccessAt: 1000}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(a, Meta{Key: "test:a2", Ext: "mp3", Title: "A2", AddedAt: 1000, LastAccessAt: 1000}); err != nil {
		t.Fatal(err)
	}
	protected := map[string]bool{"test:a2": true}
	s.SetProtector(func() map[string]bool { return protected })
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B"}); !errors.Is(err, ErrCacheLimit) {
		t.Fatalf("alias group protected by a2 should block eviction, got %v", err)
	}
	protected = nil
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B"}); err != nil {
		t.Fatalf("add B after unprotect: %v", err)
	}
	if _, ok := s.Lookup("test:a"); ok {
		t.Fatal("alias test:a should be evicted with its audio file")
	}
	if _, ok := s.Lookup("test:a2"); ok {
		t.Fatal("alias test:a2 should be evicted with its audio file")
	}
	if tracks, _ := s.Stats(); tracks != 1 {
		t.Fatalf("tracks=%d want 1 after evicting alias group", tracks)
	}
}

func TestEnforceLimitUsesRecentAccess(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	const size = 600 * 1024
	if _, err := s.Add(capTestData(1, size), Meta{Key: "test:a", Ext: "mp3", Title: "A", AddedAt: 1000, LastAccessAt: 1000}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(capTestData(2, size), Meta{Key: "test:b", Ext: "mp3", Title: "B", AddedAt: 2000, LastAccessAt: 2000}); err != nil {
		t.Fatal(err)
	}
	// 播放 A 后它变成最近访问，应收敛为淘汰 B。
	if !s.TouchByHash(hashOf(t, s, "test:a")) {
		t.Fatal("TouchByHash should find A")
	}
	s.SetMaxBytes(1 << 20)
	evicted, freed, err := s.EnforceLimit()
	if err != nil {
		t.Fatalf("EnforceLimit: %v", err)
	}
	if evicted != 1 || freed < size {
		t.Fatalf("evicted=%d freed=%d, want 1 track and >= %d bytes", evicted, freed, size)
	}
	if _, ok := s.Lookup("test:a"); !ok {
		t.Fatal("recently touched A should remain")
	}
	if _, ok := s.Lookup("test:b"); ok {
		t.Fatal("LRU B should be evicted by EnforceLimit")
	}
}

func TestAliasAddDoesNotNeedExtraSpace(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	const size = 600 * 1024
	s.SetMaxBytes(1 << 20)
	a := capTestData(1, size)
	if _, err := s.Add(a, Meta{Key: "test:a", Ext: "mp3", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(a, Meta{Key: "test:a2", Ext: "mp3", Title: "A2"}); err != nil {
		t.Fatalf("alias add of same content should succeed: %v", err)
	}
	if tracks, _ := s.Stats(); tracks != 2 {
		t.Fatalf("tracks=%d want 2 after alias", tracks)
	}
}

func hashOf(t *testing.T, s *Store, key string) string {
	t.Helper()
	m, ok := s.Lookup(key)
	if !ok {
		t.Fatalf("lookup %s not found", key)
	}
	return m.Hash
}
