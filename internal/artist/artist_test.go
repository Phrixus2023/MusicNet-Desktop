package artist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestCleanNameAndValidURL(t *testing.T) {
	cases := map[string]string{
		"周杰伦":                           "周杰伦",
		"周杰伦 / 费玉清":                     "周杰伦",
		"周杰伦、方文山":                       "周杰伦",
		"Radiohead":                     "Radiohead",
		"Lady Gaga feat. Ariana Grande": "Lady Gaga",
		"Jay 周杰伦":                       "周杰伦",
		"周杰伦 Jay Chou":                  "周杰伦",
		"G.E.M. 邓紫棋":                    "邓紫棋",
		"Simon & Garfunkel":             "Simon & Garfunkel",
	}
	for in, want := range cases {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q)=%q, want %q", in, got, want)
		}
	}
	if _, err := ValidExternalURL("https://example.com/blog"); err != nil {
		t.Errorf("valid url rejected: %v", err)
	}
	for _, bad := range []string{"", "javascript:alert(1)", "file:///c:/x", "ftp://example.com", "https://exa mple.com", "https:///nohost"} {
		if _, err := ValidExternalURL(bad); err == nil {
			t.Errorf("invalid url accepted: %q", bad)
		}
	}
}

func TestAddLinkAndPersist(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.AddLink("周杰伦 / 费玉清", "https://example.com/jay", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Links) != 1 || p.Links[0].Source != "local" || p.Links[0].Kind != "custom" {
		t.Fatalf("unexpected links: %+v", p.Links)
	}
	// 同一链接重复绑定不产生重复项。
	if p, err = s.AddLink("周杰伦", "https://example.com/jay", ""); err != nil || len(p.Links) != 1 {
		t.Fatalf("duplicate add: links=%+v err=%v", p.Links, err)
	}
	if _, err := s.AddLink("周杰伦", "javascript:alert(1)", ""); err == nil {
		t.Fatal("expected invalid url error")
	}
	// 重新打开仍能读到本地绑定。
	s2, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Get(context.Background(), "周杰伦")
	if len(got.Links) == 0 || got.Links[0].URL != "https://example.com/jay" {
		t.Fatalf("reloaded links = %+v", got.Links)
	}
}

func TestResolveLinksAndCache(t *testing.T) {
	var neCalls, mbCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/get/web":
			atomic.AddInt32(&neCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{"artists": []map[string]any{
					{"id": 1, "name": "周杰伦.", "picUrl": ""},
					{"id": 6452, "name": "周杰伦", "picUrl": "https://img.example/jay.jpg", "alias": []string{"Jay Chou"}},
				}},
			})
		case r.URL.Path == "/artist":
			atomic.AddInt32(&mbCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"artists": []map[string]any{{"id": "mb-1", "name": "周杰倫", "score": 100}},
			})
		case r.URL.Path == "/artist/mb-1":
			atomic.AddInt32(&mbCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "mb-1",
				"relations": []map[string]any{
					{"type": "social network", "url": map[string]any{"resource": "https://weibo.com/jay"}},
					{"type": "blog", "url": map[string]any{"resource": "https://blog.example/jay"}},
					{"type": "official homepage", "url": map[string]any{"resource": "https://jay.example/"}},
					{"type": "discogs", "url": map[string]any{"resource": "https://www.discogs.com/artist/1"}},
					{"type": "official homepage", "url": map[string]any{"resource": "javascript:alert(1)"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.neBase = srv.URL
	s.mbBase = srv.URL
	s.client = srv.Client()

	p := s.Get(context.Background(), "周杰伦")
	if len(p.Links) != 4 {
		t.Fatalf("links=%+v, want 4", p.Links)
	}
	wantOrder := []string{"官方网站", "博客", "微博", "网易云音乐歌手页"}
	for i, want := range wantOrder {
		if p.Links[i].Label != want {
			t.Errorf("link[%d].label=%q, want %q", i, p.Links[i].Label, want)
		}
	}
	if p.Avatar != "https://img.example/jay.jpg" {
		t.Errorf("avatar=%q", p.Avatar)
	}
	beforeNE, beforeMB := atomic.LoadInt32(&neCalls), atomic.LoadInt32(&mbCalls)
	_ = s.Get(context.Background(), "周杰伦")
	if atomic.LoadInt32(&neCalls) != beforeNE || atomic.LoadInt32(&mbCalls) != beforeMB {
		t.Fatal("second lookup should hit cache")
	}
	// 缓存过期后刷新时，本地手动绑定的链接仍保留在最前面。
	if _, err := s.AddLink("周杰伦", "https://my.example/jay", "我的博客"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.profiles[normName("周杰伦")].UpdatedAt = 1
	s.mu.Unlock()
	p = s.Get(context.Background(), "周杰伦")
	if len(p.Links) == 0 || p.Links[0].URL != "https://my.example/jay" {
		t.Fatalf("local link should stay first after refresh: %+v", p.Links)
	}
}

// TestLiveResolve 是可选的联网验收测试：MUSICNET_LIVE_TEST=1 go test ./internal/artist -run TestLiveResolve -v
func TestLiveResolve(t *testing.T) {
	if os.Getenv("MUSICNET_LIVE_TEST") == "" {
		t.Skip("set MUSICNET_LIVE_TEST=1 to hit MusicBrainz and NetEase")
	}
	s, err := Open(t.TempDir(), t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"周杰伦", "Radiohead"} {
		p := s.Get(context.Background(), name)
		t.Logf("%s: avatar=%s links=%+v", name, p.Avatar, p.Links)
		if len(p.Links) == 0 {
			t.Errorf("%s: no links resolved", name)
		}
	}
}

func TestCustomLinkMeta(t *testing.T) {
	cases := []struct{ in, kind, label string }{
		{"https://www.douyin.com/user/MS4wLjABAAAA", "douyin", "抖音"},
		{"https://v.douyin.com/abc/", "douyin", "抖音"},
		{"https://weibo.com/u/123", "weibo", "微博"},
		{"https://space.bilibili.com/123", "bilibili", "哔哩哔哩"},
		{"https://www.xiaohongshu.com/user/profile/abc", "xiaohongshu", "小红书"},
		{"https://www.youtube.com/@jaychou", "youtube", "YouTube 频道"},
		{"https://x.com/jaychou", "x", "X"},
		{"https://example.com/blog/jay", "custom", "我的绑定"},
	}
	for _, c := range cases {
		k, l := CustomLinkMeta(c.in)
		if k != c.kind || l != c.label {
			t.Errorf("CustomLinkMeta(%q) = (%q,%q), want (%q,%q)", c.in, k, l, c.kind, c.label)
		}
	}
}

func TestAddDouyinLinkAndMigrateLegacy(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"profiles":{"周杰伦":{"name":"周杰伦","links":[{"label":"我的绑定","url":"https://www.douyin.com/user/abc","kind":"custom","source":"local"}],"updated_at":1798268600}}}`
	if err := os.WriteFile(filepath.Join(dir, "artist_links.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	migrated := copyProfile(s.profiles[normName("周杰伦")])
	s.mu.Unlock()
	if len(migrated.Links) != 1 || migrated.Links[0].Kind != "douyin" || migrated.Links[0].Label != "抖音" {
		t.Fatalf("legacy migration got %+v", migrated.Links)
	}
	p, err := s.AddLink("周杰伦", "https://v.douyin.com/xyz/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Links) == 0 || p.Links[0].Kind != "douyin" || p.Links[0].Label != "抖音" {
		t.Fatalf("AddLink douyin got %+v", p.Links)
	}
}
