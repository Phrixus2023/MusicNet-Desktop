package p2p

import (
	"fmt"
	"testing"
)

func TestConnLogOrderingDedupeAndCap(t *testing.T) {
	s := &Service{}
	s.recordConn("peer-a", "direct", true, "1.2.3.4:1000")
	s.recordConn("peer-a", "direct", true, "1.2.3.4:1000") // 60 秒内重复事件只刷新时间
	s.recordConn("peer-b", "relay", true, "110.41.133.112:3478")
	s.recordConn("peer-c", "fail", false, "")

	got := s.ConnLog(10)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (duplicate consecutive event should be merged): %+v", len(got), got)
	}
	if got[0].PeerID != "peer-c" || got[1].PeerID != "peer-b" || got[2].PeerID != "peer-a" {
		t.Fatalf("not newest-first: %+v", got)
	}
	if got[1].Route != "relay" || got[1].Addr == "" || !got[1].OK {
		t.Fatalf("relay entry mismatch: %+v", got[1])
	}

	if got := s.ConnLog(2); len(got) != 2 || got[0].PeerID != "peer-c" || got[1].PeerID != "peer-b" {
		t.Fatalf("limit not applied: %+v", got)
	}

	for i := 0; i < connLogCap+25; i++ {
		s.recordConn(fmt.Sprintf("bulk-%d", i), "fail", false, "")
	}
	if len(s.connLog) != connLogCap {
		t.Fatalf("ring cap = %d, want %d", len(s.connLog), connLogCap)
	}
	if all := s.ConnLog(0); len(all) != connLogCap {
		t.Fatalf("ConnLog default limit = %d, want %d", len(all), connLogCap)
	}
}
