package cache

import (
	"errors"
	"testing"
)

func TestCapacityLimit(t *testing.T) {
	s, err := Open(t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckCapacity(); err != nil {
		t.Fatalf("unlimited should pass: %v", err)
	}
	const halfMB = 600 * 1024
	s.SetMaxBytes(1 << 20) // 1 MB
	mk := func(seed byte) []byte {
		b := make([]byte, halfMB)
		for i := range b {
			b[i] = byte((i*31 + int(seed)*17) % 251)
		}
		return b
	}
	a := mk(1)
	metaA, err := s.Add(a, Meta{Key: "test:a", Ext: "mp3", Title: "A", Quality: "high"})
	if err != nil {
		t.Fatalf("first add should succeed: %v", err)
	}
	if got := s.ManagedBytes(); got < halfMB {
		t.Fatalf("managed bytes=%d want >= %d", got, halfMB)
	}
	b := mk(2)
	if _, err := s.Add(b, Meta{Key: "test:b", Ext: "mp3", Title: "B", Quality: "high"}); !errors.Is(err, ErrCacheLimit) {
		t.Fatalf("second add should hit ErrCacheLimit, got %v", err)
	}
	if s.LocalTrackCount() != 0 {
		t.Fatalf("no local tracks expected")
	}
	if tracks, _ := s.Stats(); tracks != 1 {
		t.Fatalf("tracks=%d want 1", tracks)
	}
	if s.CheckCapacity() != nil {
		t.Fatalf("over-limit store should report CheckCapacity")
	}
	// 同一份内容以另一个曲目键登记：不新增磁盘文件，应允许。
	if _, err := s.Add(a, Meta{Key: "test:a2", Ext: "mp3", Title: "A2", Quality: "high"}); err != nil {
		t.Fatalf("alias add of same content should succeed: %v", err)
	}
	if tracks, _ := s.Stats(); tracks != 2 {
		t.Fatalf("tracks=%d want 2 after alias", tracks)
	}
	// 调大上限后允许新增。
	s.SetMaxBytes(2 << 20)
	if _, err := s.Add(b, Meta{Key: "test:b", Ext: "mp3", Title: "B", Quality: "high"}); err != nil {
		t.Fatalf("add after raising limit should succeed: %v", err)
	}
	// 已有缓存仍可读。
	rc, size, err := s.OpenAudio(metaA.Hash)
	if err != nil || size != halfMB {
		t.Fatalf("existing audio still readable: size=%d err=%v", size, err)
	}
	_ = rc.Close()
}