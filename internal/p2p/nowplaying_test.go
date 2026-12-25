package p2p

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMakeNowDocNormalizesAndClearsWhenPaused(t *testing.T) {
	now := time.UnixMilli(1700000000000)
	doc := makeNowDoc("node-a", NowPlayingInput{
		Title:    "  夜曲\n",
		Artist:   " 周杰伦 ",
		Album:    "十一月的萧邦",
		Cover:    "https://example.com/a.jpg",
		Duration: 226,
		Playing:  true,
	}, now)
	if !doc.Playing || doc.Title != "夜曲" || doc.Artist != "周杰伦" || doc.Album != "十一月的萧邦" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if doc.Cover != "https://example.com/a.jpg" || doc.Duration != 226 || doc.Node != "node-a" {
		t.Fatalf("cover/duration/node mismatch: %+v", doc)
	}
	// 非 http(s) 封面或 script 等应被丢弃，避免前端把危险 URL 渲染进 img。
	bad := makeNowDoc("node-a", NowPlayingInput{Title: "x", Cover: "javascript:alert(1)", Playing: true}, now)
	if bad.Cover != "" {
		t.Fatalf("unsafe cover should be dropped, got %q", bad.Cover)
	}
	// 暂停时只保留墓碑，不泄露暂停前曲目。
	paused := makeNowDoc("node-a", NowPlayingInput{Title: "夜曲", Artist: "周杰伦", Playing: false}, now)
	if paused.Playing || paused.Title != "" || paused.Artist != "" || paused.Cover != "" {
		t.Fatalf("paused doc should be tombstone: %+v", paused)
	}
	// 标题为空视为未播放。
	empty := makeNowDoc("node-a", NowPlayingInput{Title: "   ", Playing: true}, now)
	if empty.Playing {
		t.Fatalf("empty title must not be published as playing")
	}
}

func TestParseNowDocValidatesPeerAndFreshness(t *testing.T) {
	now := time.UnixMilli(1700000000000)
	base := nowPlayingDoc{
		Version: nowDocVersion, Node: "node-a", UpdatedAt: now.Add(-5 * time.Second).UnixMilli(),
		Playing: true, Title: "晴天", Artist: "周杰伦", Album: "叶惠美", Duration: 269,
	}
	raw, _ := json.Marshal(base)
	entry, ok := parseNowDoc(raw, "node-a", now)
	if !ok || entry.NodeID != "node-a" || entry.Title != "晴天" || entry.Artist != "周杰伦" {
		t.Fatalf("valid doc rejected: ok=%v entry=%+v", ok, entry)
	}
	// 归属不符：不能把别的节点发的内容算到被询问节点头上。
	if _, ok := parseNowDoc(raw, "node-b", now); ok {
		t.Fatalf("node mismatch must be rejected")
	}
	// 过期文档。
	stale := base
	stale.UpdatedAt = now.Add(-nowStaleAfter - time.Second).UnixMilli()
	staleRaw, _ := json.Marshal(stale)
	if _, ok := parseNowDoc(staleRaw, "node-a", now); ok {
		t.Fatalf("stale doc must be rejected")
	}
	// 墓碑。
	paused := base
	paused.Playing = false
	pausedRaw, _ := json.Marshal(paused)
	if _, ok := parseNowDoc(pausedRaw, "node-a", now); ok {
		t.Fatalf("paused doc must be skipped")
	}
	// 超大值。
	if _, ok := parseNowDoc(make([]byte, maxNowDocBytes+513), "node-a", now); ok {
		t.Fatalf("oversized doc must be rejected")
	}
	// 未来时间按本机时间截断。
	future := base
	future.UpdatedAt = now.Add(10 * time.Minute).UnixMilli()
	futureRaw, _ := json.Marshal(future)
	if entry, ok := parseNowDoc(futureRaw, "node-a", now); !ok || entry.UpdatedAt > now.UnixMilli() {
		t.Fatalf("future timestamp should be clamped: ok=%v entry=%+v", ok, entry)
	}
}

func TestNowDocTruncatesLongFields(t *testing.T) {
	now := time.Now()
	doc := makeNowDoc("node-a", NowPlayingInput{
		Title:   strings.Repeat("歌", maxNowTitleLen+50),
		Artist:  strings.Repeat("手", maxNowArtistLen+50),
		Album:   strings.Repeat("辑", maxNowAlbumLen+50),
		Cover:   "https://example.com/" + strings.Repeat("a", maxNowCoverLen+50),
		Playing: true,
	}, now)
	if len([]rune(doc.Title)) != maxNowTitleLen || len([]rune(doc.Artist)) != maxNowArtistLen || len([]rune(doc.Album)) != maxNowAlbumLen {
		t.Fatalf("fields not truncated: title=%d artist=%d album=%d", len([]rune(doc.Title)), len([]rune(doc.Artist)), len([]rune(doc.Album)))
	}
	if len([]rune(doc.Cover)) > maxNowCoverLen {
		t.Fatalf("cover too long: %d", len([]rune(doc.Cover)))
	}
	raw, _ := json.Marshal(doc)
	if len(raw) > maxNowDocBytes {
		t.Fatalf("normalized doc still over budget: %d", len(raw))
	}
}

func TestNowPlayingSummaryNilService(t *testing.T) {
	var s *Service
	sum := s.NowPlayingSummary(false)
	if sum.Entries == nil || len(sum.Entries) != 0 || sum.Nodes != 0 {
		t.Fatalf("nil service summary should be empty slice: %+v", sum)
	}
}
