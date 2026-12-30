package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestPartialBlockCacheAndPeerPerf(t *testing.T) {
	dir := t.TempDir()
	s := &Service{partialDir: dir + "/partial", peerPerf: map[string]*peerPerf{}}
	data := []byte("musicnet-chunk-data")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	s.savePartialBlock(hash, data)
	got := s.loadPartialBlock(hash)
	if string(got) != string(data) {
		t.Fatalf("partial block = %q want %q", got, data)
	}
	s.clearPartialBlocks([]string{hash})
	if again := s.loadPartialBlock(hash); again != nil {
		t.Fatalf("partial block should be cleared, got %d bytes", len(again))
	}

	// 低延迟高成功率的节点评分应优于慢/失败节点。
	for i := 0; i < 5; i++ {
		s.recordPeerResult("fast", 20*time.Millisecond, true)
	}
	for i := 0; i < 5; i++ {
		s.recordPeerResult("slow", 300*time.Millisecond, i == 0)
	}
	if s.peerScore("fast") >= s.peerScore("slow") {
		t.Fatalf("expected fast peer score < slow peer score: fast=%.1f slow=%.1f", s.peerScore("fast"), s.peerScore("slow"))
	}
}
