package artist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParse360NewsHTML(t *testing.T) {
	page := `<!doctype html><html><body><ul class="result">
<li class="full-txt res-list" data-url="https://example.com/news/1">
  <a href="https://example.com/news/1" title="周杰伦 到访宇树科技">
    <h3 class="g-title js-title"><div class="g-title-inner"><div class="g-txt-inner"><em>周杰伦</em> 到访宇树科技</div></div></h3>
    <p class="summary g-ellipsis3">近日播出的综艺中，周杰伦一行到访宇树科技 &amp; 现场交流。</p>
    <p class="g-linkinfo"><cite class="sitename">金融界</cite><span class="g-linkinfo-txt time">2天前</span></p>
    <ul><li><img src="x.png"></li><li><img src="y.png"></li></ul>
  </a>
</li>
<li class="res-list pure-txt" data-url="https://example.com/news/2">
  <a href="https://example.com/news/2"><h3 class="g-title">周杰伦 新专辑消息</h3><p class="summary">摘要二</p><cite class="sitename">新浪娱乐</cite><span class="time">3天前</span></a>
</li>
<li class="res-list" data-url="https://example.com/news/1">
  <a href="https://example.com/news/1"><h3 class="g-title">重复条目</h3></a>
</li>
</ul></body></html>`
	items := parse360NewsHTML(page)
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	if items[0].Title != "周杰伦 到访宇树科技" || items[0].Source != "金融界" || items[0].Time != "2天前" || items[0].URL != "https://example.com/news/1" {
		t.Fatalf("unexpected first item: %+v", items[0])
	}
	if !strings.Contains(items[0].Summary, "周杰伦一行到访宇树科技 & 现场交流") {
		t.Fatalf("summary not cleaned: %q", items[0].Summary)
	}
	if items[1].Title != "周杰伦 新专辑消息" || items[1].Source != "新浪娱乐" {
		t.Fatalf("unexpected second item: %+v", items[1])
	}
}

func TestActivitySourcesCacheAndPersist(t *testing.T) {
	const newsPage = `<html><body><ul>
<li class="res-list" data-url="https://example.com/news/1">
  <a href="https://example.com/news/1"><h3 class="g-title"><em>周杰伦</em> 近期动态</h3><p class="summary">摘要</p><cite class="sitename">新浪娱乐</cite><span class="time">1天前</span></a>
</li></ul></body></html>`

	released := time.Date(2026, 2, 14, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	var newsCalls, neSearchCalls, albumCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			atomic.AddInt32(&newsCalls, 1)
			if r.URL.Query().Get("q") != "周杰伦 歌手" {
				t.Errorf("unexpected news query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(newsPage))
		case "/search/get/web":
			atomic.AddInt32(&neSearchCalls, 1)
			_ = writeTestJSON(w, map[string]any{
				"result": map[string]any{"artists": []map[string]any{
					{"id": 6452, "name": "周杰伦", "picUrl": "https://example.com/avatar.jpg"},
				}},
			})
		case "/artist/albums/6452":
			atomic.AddInt32(&albumCalls, 1)
			_ = writeTestJSON(w, map[string]any{
				"code":   200,
				"artist": map[string]any{"picUrl": "https://example.com/avatar2.jpg"},
				"hotAlbums": []map[string]any{
					{"id": 11, "name": "太阳之子", "publishTime": released.UnixMilli(), "size": 13, "picUrl": "https://example.com/cover.jpg"},
					{"id": 12, "name": "恒星不忘", "publishTime": released.AddDate(0, -1, 0).UnixMilli(), "size": 1, "picUrl": ""},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(time.Local)
	s.now = func() time.Time { return now }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = ""
	s.neBase = srv.URL
	s.eventBase = ""
	s.client = srv.Client()

	act := s.Activity(context.Background(), "周杰伦 / 费玉清", false)
	if act.Name != "周杰伦" || len(act.News) != 1 || len(act.Releases) != 2 {
		t.Fatalf("unexpected activity: %+v", act)
	}
	if act.Avatar != "https://example.com/avatar.jpg" || act.Partial || act.UpdatedAt != now.Unix() {
		t.Fatalf("unexpected metadata: %+v", act)
	}
	if act.News[0].Title != "周杰伦 近期动态" || act.News[0].Source != "新浪娱乐" || act.News[0].Time != "1天前" {
		t.Fatalf("unexpected news: %+v", act.News[0])
	}
	if act.Releases[0].Title != "太阳之子" || act.Releases[0].Date != "2026-02-14" || act.Releases[0].Tracks != 13 || act.Releases[0].URL != "https://music.163.com/#/album?id=11" {
		t.Fatalf("unexpected release: %+v", act.Releases[0])
	}

	// 第二次命中缓存，不再请求网络。
	now = now.Add(10 * time.Minute)
	_ = s.Activity(context.Background(), "周杰伦", false)
	if newsCalls != 1 || neSearchCalls != 1 || albumCalls != 1 {
		t.Fatalf("cache miss: news=%d search=%d albums=%d", newsCalls, neSearchCalls, albumCalls)
	}

	// 强制刷新会重新抓取。
	_ = s.Activity(context.Background(), "周杰伦", true)
	if newsCalls != 2 || neSearchCalls != 2 || albumCalls != 2 {
		t.Fatalf("refresh did not refetch: news=%d search=%d albums=%d", newsCalls, neSearchCalls, albumCalls)
	}

	// 重新打开服务仍能读到持久化缓存（不触发新的网络请求）。
	if _, err := os.Stat(filepath.Join(dir, "artist_activity.json")); err != nil {
		t.Fatalf("activity cache not saved: %v", err)
	}
	s2, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s2.now = func() time.Time { return now.Add(5 * time.Minute) }
	got := s2.Activity(context.Background(), "周杰伦", false)
	if got.Name != "周杰伦" || len(got.News) != 1 || len(got.Releases) != 2 {
		t.Fatalf("reloaded activity = %+v", got)
	}
}

func TestActivityFallsBackTo360(t *testing.T) {
	const newsPage = `<html><body><ul><li class="res-list" data-url="https://example.com/n/1"><a href="https://example.com/n/1"><h3 class="g-title"><em>周杰伦</em> 360资讯</h3><p class="summary">360摘要</p><cite class="sitename">北晚在线</cite><span class="time">昨天12:15</span></a></li></ul></body></html>`
	var newsCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			atomic.AddInt32(&newsCalls, 1)
			_, _ = w.Write([]byte(newsPage))
		case "/search/get/web":
			_ = writeTestJSON(w, map[string]any{"result": map[string]any{"artists": []map[string]any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = ""
	s.neBase = srv.URL
	s.eventBase = ""
	s.client = srv.Client()

	act := s.Activity(context.Background(), "周杰伦", false)
	if act.Partial {
		t.Fatalf("expected no partial when fallback succeeds and netease succeeds empty: %+v", act)
	}
	if len(act.News) != 1 || act.News[0].Title != "周杰伦 360资讯" || act.News[0].Source != "北晚在线" {
		t.Fatalf("unexpected fallback news: %+v", act.News)
	}
	if len(act.Releases) != 0 || newsCalls != 1 {
		t.Fatalf("releases=%d newsCalls=%d", len(act.Releases), newsCalls)
	}
}

func TestGeneralNewsUsesBaiduFirst(t *testing.T) {
	const baiduPage = `<html><body><div class="result-op">` +
		`<!--s-data:{"title":"<em>周杰伦</em> 百度资讯","titleUrl":"https://example.com/b/1","summary":"百度摘要","dispTime":"昨天12:15","sourceName":"测试来源","rtses":""}-->` +
		`</div></body></html>`
	var soCalls, baiduCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			atomic.AddInt32(&soCalls, 1)
			http.Error(w, "unexpected 360 call", http.StatusForbidden)
		case "/bd":
			atomic.AddInt32(&baiduCalls, 1)
			_, _ = w.Write([]byte(baiduPage))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST) }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = srv.URL + "/bd"
	s.eventBase = ""
	s.client = srv.Client()

	news, err := s.fetchGeneralNews(context.Background(), "周杰伦")
	if err != nil {
		t.Fatalf("expected Baidu search to succeed: %v", err)
	}
	if len(news) != 1 || news[0].Title != "周杰伦 百度资讯" || news[0].Source != "测试来源" {
		t.Fatalf("unexpected Baidu news: %+v", news)
	}
	if baiduCalls != 1 || soCalls != 0 {
		t.Fatalf("calls baidu=%d so=%d", baiduCalls, soCalls)
	}
}

func TestBaiduStaleResultsFallBackTo360(t *testing.T) {
	const baiduPage = `<html><body><div class="result-op">` +
		`<!--s-data:{"title":"<em>周杰伦</em> 百度旧闻","titleUrl":"https://example.com/b/1","summary":"旧闻","dispTime":"10月1日","sourceName":"测试来源","rtses":""}-->` +
		`</div></body></html>`
	const soPage = `<html><body><ul><li class="res-list" data-url="https://example.com/n/1"><a href="https://example.com/n/1"><h3 class="g-title"><em>周杰伦</em> 360近期资讯</h3><p class="summary">360摘要</p><cite class="sitename">北晚在线</cite><span class="time">昨天12:15</span></a></li></ul></body></html>`
	var soCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bd":
			_, _ = w.Write([]byte(baiduPage))
		case "/ns":
			atomic.AddInt32(&soCalls, 1)
			_, _ = w.Write([]byte(soPage))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST) }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = srv.URL + "/bd"
	s.eventBase = ""
	s.client = srv.Client()

	news, err := s.fetchGeneralNews(context.Background(), "周杰伦")
	if err != nil {
		t.Fatalf("expected 360 fallback to succeed: %v", err)
	}
	if len(news) != 1 || news[0].Title != "周杰伦 360近期资讯" {
		t.Fatalf("unexpected fallback news: %+v", news)
	}
	if soCalls != 1 {
		t.Fatalf("soCalls=%d", soCalls)
	}
}

func TestBaiduBlockCooldown(t *testing.T) {
	var baiduCalls, soCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			atomic.AddInt32(&soCalls, 1)
			http.Error(w, "access denied", http.StatusForbidden)
		case "/bd":
			atomic.AddInt32(&baiduCalls, 1)
			_, _ = w.Write([]byte(`<html><title>百度安全验证</title><body>安全验证码</body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST)
	s.now = func() time.Time { return now }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = srv.URL + "/bd"
	s.eventBase = ""
	s.client = srv.Client()

	if _, err := s.fetchGeneralNews(context.Background(), "周杰伦"); err == nil {
		t.Fatal("expected error when all general sources fail")
	}
	if baiduCalls != 1 || soCalls != 1 {
		t.Fatalf("baiduCalls=%d soCalls=%d want 1,1", baiduCalls, soCalls)
	}
	now = now.Add(time.Minute)
	if _, err := s.fetchGeneralNews(context.Background(), "李昊"); err == nil {
		t.Fatal("expected error during Baidu cooldown")
	}
	if baiduCalls != 1 || soCalls != 2 {
		t.Fatalf("Baidu should be skipped during cooldown, baiduCalls=%d soCalls=%d", baiduCalls, soCalls)
	}
	now = now.Add(baiduBlockDuration)
	_, _ = s.fetchGeneralNews(context.Background(), "叶倩文")
	if baiduCalls != 2 {
		t.Fatalf("Baidu should be retried after cooldown, calls=%d", baiduCalls)
	}
}

func TestBaiduBlockFallsBackTo360(t *testing.T) {
	var baiduCalls, newsCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bd":
			atomic.AddInt32(&baiduCalls, 1)
			_, _ = w.Write([]byte(`<html><title>百度安全验证</title><body>安全验证码</body></html>`))
		case "/ns":
			atomic.AddInt32(&newsCalls, 1)
			q := r.URL.Query().Get("q")
			_, _ = w.Write([]byte(`<html><body><ul><li class="res-list" data-url="https://example.com/news/1"><a href="https://example.com/news/1"><h3 class="g-title">` + q + ` 近期动态</h3><cite class="sitename">测试来源</cite><span class="time">1天前</span></a></li></ul></body></html>`))
		case "/search/get/web":
			_ = writeTestJSON(w, map[string]any{"result": map[string]any{"artists": []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST)
	s.now = func() time.Time { return now }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = srv.URL + "/bd"
	s.neBase = srv.URL
	s.eventBase = ""
	s.client = srv.Client()

	if act := s.Activity(context.Background(), "周深", false); len(act.News) == 0 || act.Partial {
		t.Fatalf("first artist should fall back to 360 without partial: %+v", act)
	}
	now = now.Add(time.Minute)
	if act := s.Activity(context.Background(), "李昊", false); len(act.News) == 0 || act.Partial {
		t.Fatalf("second artist should use 360 during cooldown: %+v", act)
	}
	if baiduCalls != 1 || newsCalls != 2 {
		t.Fatalf("expected Baidu skipped during cooldown: baiduCalls=%d newsCalls=%d", baiduCalls, newsCalls)
	}
	now = now.Add(baiduBlockDuration)
	_ = s.Activity(context.Background(), "叶倩文", false)
	if baiduCalls != 2 {
		t.Fatalf("expected Baidu retried after cooldown, calls=%d", baiduCalls)
	}
}

func TestActivitiesConcurrentAndDedupe(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			atomic.AddInt32(&calls, 1)
			q := r.URL.Query().Get("q")
			_, _ = w.Write([]byte(`<html><body><ul><li class="res-list" data-url="https://example.com/news/1"><a href="https://example.com/news/1"><h3 class="g-title">` + q + ` 近期动态</h3><cite class="sitename">测试来源</cite><span class="time">昨天</span></a></li></ul></body></html>`))
		case "/search/get/web":
			_ = writeTestJSON(w, map[string]any{"result": map[string]any{"artists": []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = ""
	s.neBase = srv.URL
	s.eventBase = ""
	s.client = srv.Client()

	acts := s.Activities(context.Background(), []string{"周杰伦 / 费玉清", "Radiohead", "周杰伦"}, false, 2)
	if len(acts) != 2 {
		t.Fatalf("got %d activities, want 2 deduped artists", len(acts))
	}
	if acts[0].Name != "周杰伦" || acts[1].Name != "Radiohead" {
		t.Fatalf("unexpected order/names: %q, %q", acts[0].Name, acts[1].Name)
	}
	if len(acts[0].News) != 1 || acts[0].News[0].Title != "周杰伦 歌手 近期动态" {
		t.Fatalf("unexpected first artist news: %+v", acts[0].News)
	}
	if calls != 2 {
		t.Fatalf("news calls = %d, want 2", calls)
	}
	// 再次批量获取命中缓存，不再发起网络请求。
	_ = s.Activities(context.Background(), []string{"周杰伦", "Radiohead"}, false, 2)
	if calls != 2 {
		t.Fatalf("cache miss: news calls = %d", calls)
	}
}

func TestLiveActivity(t *testing.T) {
	if os.Getenv("MUSICNET_LIVE_TEST") != "1" {
		t.Skip("set MUSICNET_LIVE_TEST=1 to run live artist activity test")
	}
	s, err := Open(t.TempDir(), t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"周杰伦", "Radiohead"} {
		a := s.Activity(context.Background(), name, false)
		t.Logf("%s: partial=%v avatar=%s news=%d releases=%d", name, a.Partial, a.Avatar, len(a.News), len(a.Releases))
		for i, n := range a.News {
			if i >= 3 {
				break
			}
			t.Logf("  news[%d]: %s | %s | %s | %s", i, n.Title, n.Source, n.Time, n.URL)
		}
		for i, r := range a.Releases {
			if i >= 3 {
				break
			}
			t.Logf("  release[%d]: %s | %s | %d tracks | %s", i, r.Title, r.Date, r.Tracks, r.URL)
		}
		if len(a.News) == 0 && len(a.Releases) == 0 {
			t.Errorf("%s: no activity resolved", name)
		}
	}
}

func TestNewsRelevanceFilter(t *testing.T) {
	if got := newsQuery("李昊"); got != "李昊 歌手" {
		t.Fatalf("newsQuery(李昊) = %q", got)
	}
	if got := newsQuery("周杰伦"); got != "周杰伦 歌手" {
		t.Fatalf("newsQuery(周杰伦) = %q", got)
	}
	if got := newsQuery("大門一也"); got != "大門一也 歌手" {
		t.Fatalf("newsQuery(大門一也) = %q", got)
	}
	if got := newsQuery("Beyond"); got != "Beyond 音乐" {
		t.Fatalf("newsQuery(Beyond) = %q", got)
	}
	if got := newsQuery("Guns N' Roses"); got != "Guns N' Roses" {
		t.Fatalf("newsQuery(Guns N' Roses) = %q", got)
	}

	gateItems := []ActivityItem{
		{Title: "嘉興嘉善人工智能核心產業長出硬實力", Summary: "打開大門 引進一也人才"},
		{Title: "在京招飛首向文科女敞開大門", Summary: "一也"},
		{Title: "大門一也献唱奥特曼主题曲", Summary: "歌手大門一也"},
		{Title: "大門一也近况"},
	}
	got := filterNewsForArtist("大門一也", gateItems)
	if len(got) != 2 || got[0].Title != "大門一也献唱奥特曼主题曲" || got[1].Title != "大門一也近况" {
		t.Fatalf("大門一也 filtered = %+v", got)
	}

	liItems := []ActivityItem{
		{Title: "中超2027赛季冬窗将至,李昊等本土优质球员可能溢价", Summary: "多支球队关注"},
		{Title: "昨晚比赛后,门将李昊迅速蹿红", Summary: "点球大战"},
		{Title: "卢进会见济南高新区管委会副主任、济高控股集团董事长李昊一行", Summary: "座谈会"},
		{Title: "青年歌手李昊受聘为顺德城市形象推广大使", Summary: "歌手"},
		{Title: "种地吧李昊状态让粉丝谴责三方", Summary: "热搜"},
	}
	got = filterNewsForArtist("李昊", liItems)
	if len(got) != 2 || !strings.Contains(got[0].Title, "青年歌手李昊") || !strings.Contains(got[1].Title, "种地吧李昊") {
		t.Fatalf("李昊 filtered = %+v", got)
	}

	// 歌手名使用繁体、资讯正文使用简体时也能匹配。
	huang := filterNewsForArtist("黃霑", []ActivityItem{
		{Title: "“鬼才”黄沾值得吗?", Summary: "黄沾被六次退稿后的灵光乍现"},
		{Title: "黄沾音乐会", Summary: "纪念黄沾"},
	})
	if len(huang) != 2 {
		t.Fatalf("黃霑 folded filtered = %+v", huang)
	}

	// 三字姓名同样要过滤同名不同人（如「张国荣」被普通人新闻蹭到）及明显无关的商业分析。
	jay := filterNewsForArtist("周杰伦", []ActivityItem{
		{Title: "周杰伦也救不了的美邦", Summary: "A股休闲服饰第一股"},
		{Title: "周杰伦新专辑即将发布", Summary: "收录多首新歌"},
	})
	if len(jay) != 1 || !strings.Contains(jay[0].Title, "新专辑") {
		t.Fatalf("周杰伦 filtered = %+v", jay)
	}

	beyond := filterNewsForArtist("Beyond", []ActivityItem{
		{Title: "“海阔天空”Beyond乐队经典专场唱响李沧剧院", Summary: "倾情演唱了《光辉岁月》《海阔天空》等经典作品"},
		{Title: "Beyond Power获红杉中国等天使轮投资", Summary: "运动科技品牌（深圳市齐昕动力科技有限公司）完成融资，红杉中国基金投资"},
		{Title: "丰田bz3x纯电动SUV,能否成为市场新宠?", Summary: "丰田bZ系列(Beyond Zero)是品牌迈向零排放出行的新作"},
		{Title: "心理恐怖《Backrooms: Beyond the Walls》开启抢先体验", Summary: "游戏支持1至4名玩家，Steam抢先体验"},
		{Title: "《海阔天空》- Beyond", Summary: "黄家驹遗作，旋律大气，歌词写尽追逐梦想"},
		{Title: "BeyondPower 发布新品", Summary: "科技公司新品"},
	})
	if len(beyond) != 2 || !strings.Contains(beyond[0].Title, "Beyond乐队") || !strings.Contains(beyond[1].Title, "《海阔天空》") {
		t.Fatalf("Beyond filtered = %+v", beyond)
	}

	cheung := filterNewsForArtist("张国荣", []ActivityItem{
		{Title: "遇见你丨老爹在,就是幸福!这对父女的日常看暖了很多人", Summary: "在张国荣这里，张天贵年过百岁，父亲始终智慧可靠，女儿..."},
		{Title: "张国荣把帽子扔下台,观众扔了回来,他捡起来接着唱", Summary: "二十四岁的张国荣站在舞台中央，用歌声打动观众"},
		{Title: "梅艳芳在酒店被陌生男人闯入,张国荣从此和她住有门相通的套间", Summary: "公司常安排他们同台演出，张国荣公开承认他们是舞台情侣"},
		{Title: "张国荣王祖贤领衔主演电影", Summary: "虎扑影视资讯"},
	})
	if len(cheung) != 3 {
		t.Fatalf("张国荣 filtered = %+v", cheung)
	}
	if !containsLatinPhrase("Beyond Zero", "Beyond") || containsLatinPhrase("BeyondPower", "Beyond") {
		t.Fatal("containsLatinPhrase should respect Latin word boundaries")
	}
}

func TestShortNameSearchesWithSingerContext(t *testing.T) {
	const page = `<html><body><ul>
<li class="res-list" data-url="https://example.com/news/1"><a href="https://example.com/news/1"><h3 class="g-title">门将李昊回应留洋</h3><p class="summary">中超球员</p><cite class="sitename">体育报</cite><span class="time">1天前</span></a></li>
<li class="res-list" data-url="https://example.com/news/2"><a href="https://example.com/news/2"><h3 class="g-title">歌手李昊红馆开唱</h3><p class="summary">演唱会现场</p><cite class="sitename">娱乐报</cite><span class="time">2天前</span></a></li>
</ul></body></html>`
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			query = r.URL.Query().Get("q")
			_, _ = w.Write([]byte(page))
		case "/search/get/web":
			_ = writeTestJSON(w, map[string]any{"result": map[string]any{"artists": []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = ""
	s.neBase = srv.URL
	s.eventBase = ""
	s.client = srv.Client()

	act := s.Activity(context.Background(), "李昊", false)
	if query != "李昊 歌手" {
		t.Fatalf("360 query = %q, want 李昊 歌手", query)
	}
	if len(act.News) != 1 || act.News[0].Title != "歌手李昊红馆开唱" {
		t.Fatalf("unexpected filtered news: %+v", act.News)
	}
}

func TestOldActivityCacheSanitizedOnOpen(t *testing.T) {
	dir := t.TempDir()
	old := `{"activities":{
"大門一也":{"name":"大門一也","news":[{"title":"打開大門 引進一也人才","url":"https://example.com/1","time":"1天前"},{"title":"大門一也近况","url":"https://example.com/2","time":"1天前"}],"releases":[]},
"李昊":{"name":"李昊","news":[{"title":"门将李昊回应留洋","url":"https://example.com/3","time":"1天前"},{"title":"歌手李昊红馆开唱","url":"https://example.com/4","time":"1天前"}],"releases":[]}
}}`
	if err := os.WriteFile(filepath.Join(dir, "artist_activity.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.activities["大門一也"]; got == nil || len(got.News) != 1 || got.News[0].Title != "大門一也近况" {
		t.Fatalf("大门一也 cache not sanitized: %+v", got)
	}
	if got := s.activities["李昊"]; got == nil || len(got.News) != 1 || got.News[0].Title != "歌手李昊红馆开唱" {
		t.Fatalf("李昊 cache not sanitized: %+v", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "artist_activity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved storedActivityFile
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != activityCacheVersion {
		t.Fatalf("saved version = %d, want %d", saved.Version, activityCacheVersion)
	}
}

func writeTestJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func TestRemoteActivityMergeAndCachedSnapshot(t *testing.T) {
	dir := t.TempDir()
	svc, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ActivityNameKey("周杰倫") != ActivityNameKey("周杰伦") {
		t.Fatalf("traditional/simplified keys should match: %q vs %q", ActivityNameKey("周杰倫"), ActivityNameKey("周杰伦"))
	}
	now := time.Now().Unix()
	local := Activity{
		Name:      "周杰伦",
		UpdatedAt: now - 1000,
		News:      []ActivityItem{{Title: "本机资讯A", URL: "https://example.com/a", Time: "1小时前"}},
		Releases:  []ReleaseItem{},
	}
	svc.mu.Lock()
	svc.activities[normName(local.Name)] = &local
	svc.saveActivityLocked()
	svc.mu.Unlock()

	changed := svc.ImportRemote([]Activity{
		{
			Name:      "周杰倫",
			UpdatedAt: now,
			News: []ActivityItem{
				{Title: "远端资讯B", URL: "https://example.com/b", Time: "昨天"},
				{Title: "重复的A", URL: "https://example.com/a", Time: "1小时前"},
			},
			Releases: []ReleaseItem{{Title: "新歌R", URL: "https://example.com/r", Date: "2026-01-01"}},
		},
		{Name: "", UpdatedAt: now},
	})
	if !changed {
		t.Fatal("expected remote import to change cache")
	}
	snap := svc.CachedActivities([]string{"周杰倫", "未缓存歌手"})
	if len(snap) != 1 || snap[0].Name != "周杰倫" && snap[0].Name != "周杰伦" {
		t.Fatalf("unexpected cached snapshot: %+v", snap)
	}
	if len(snap[0].News) != 2 || len(snap[0].Releases) != 1 {
		t.Fatalf("expected merged 2 news + 1 release, got %+v", snap[0])
	}
	if snap[0].UpdatedAt != now {
		t.Fatalf("expected max updated_at %d, got %d", now, snap[0].UpdatedAt)
	}

	svc2, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap2 := svc2.CachedActivities([]string{"周杰伦"})
	if len(snap2) != 1 || len(snap2[0].News) != 2 || len(snap2[0].Releases) != 1 {
		t.Fatalf("merged cache not persisted: %+v", snap2)
	}
	if svc2.ImportRemote([]Activity{{Name: "周杰伦", UpdatedAt: now, News: []ActivityItem{{Title: "远端资讯B", URL: "https://example.com/b", Time: "1天前"}}, Releases: []ReleaseItem{{Title: "新歌R", URL: "https://example.com/r", Date: "2026-01-01"}}}}) {
		t.Fatal("re-importing identical remote data should not report changes")
	}
}

func TestSameActivityContentIgnoresMeta(t *testing.T) {
	a := Activity{
		Name:      "周杰伦",
		Avatar:    "https://example.com/a.jpg",
		News:      []ActivityItem{{Title: "新闻", URL: "https://example.com/n", Source: "来源", Time: "1小时前"}},
		Releases:  []ReleaseItem{{Title: "新歌", URL: "https://example.com/r", Date: "2026-01-01", Tracks: 1}},
		UpdatedAt: 100,
		Partial:   true,
	}
	b := Activity{
		Name:      "周杰伦",
		Avatar:    "",
		News:      []ActivityItem{{Title: "新闻", URL: "https://example.com/n", Source: "来源", Time: "1小时前"}},
		Releases:  []ReleaseItem{{Title: "新歌", URL: "https://example.com/r", Date: "2026-01-01", Tracks: 1}},
		UpdatedAt: 200,
		Partial:   false,
	}
	if !SameActivityContent(a, b) {
		t.Fatal("same news/releases should be treated as unchanged")
	}
	c := b
	c.News = append([]ActivityItem(nil), b.News...)
	c.News[0].Title = "有更新的新闻"
	if SameActivityContent(a, c) {
		t.Fatal("changed news content should be detected")
	}
	d := Activity{}
	e := Activity{News: []ActivityItem{}, Releases: []ReleaseItem{}}
	if !SameActivityContent(d, e) {
		t.Fatal("nil and empty slices should be equivalent")
	}
}

func TestFilterNewsRejectsAcronymAndNamesakeContexts(t *testing.T) {
	// 单个英文名 DOA 被 ETC 的 DOA 定位技术稿撞到：只有「创新工作室」这类泛用词，没有明确音乐语境，应丢弃。
	doa := filterNewsForArtist("DOA", []ActivityItem{
		{
			Title:   "标定技术再迭代!云星宇雷小剑创新工作室两项RSU标定技术获国家...",
			Summary: "具备DOA定位功能的ETC路侧单元,其安装高度、旋转角度等参数直接决定OBU定位精度。",
		},
		{
			Title:   "DOA乐队新专辑巡演开启",
			Summary: "主唱表示将在音乐节演唱新歌",
		},
	})
	if len(doa) != 1 || !strings.Contains(doa[0].Title, "DOA乐队") {
		t.Fatalf("DOA filtered = %+v", doa)
	}

	// 叶蒨文同名：TVB 恋综里的同名演员没有明确音乐演艺语境，应过滤；林子祥叶蒨文演唱会保留。
	ye := filterNewsForArtist("叶蒨文", []ActivityItem{
		{
			Title:   "TVB恋综迎来收官!网传仅2对CP配对成功,郭珮文婚纱造型曝光很抢镜",
			Summary: "上一季成功配对的叶蒨文与曾展望也到场；提前放出《女神配对计划 2 最后告白》的剧照和花絮，穿上婚纱的五位女神各有风采。",
		},
		{
			Title:   "江冰说岭南|外来血统,岭南风味:一颗果的移民史",
			Summary: "它像一棵大树，根系深扎在岭南的土壤里。不由地想起叶蒨文歌声：“敢于交出深情，哪算可悲？”是呀，杨桃百香果跨越山海。",
		},
		{
			Title:   "林子祥、叶蒨文夫妇现身拉斯维加斯,在演唱会唱响《每一个晚上》",
			Summary: "叶蒨文先站上台开唱",
		},
	})
	if len(ye) != 1 || !strings.Contains(ye[0].Title, "拉斯维加斯") {
		t.Fatalf("叶蒨文 filtered = %+v", ye)
	}
}

func TestFilterRecentNews(t *testing.T) {
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST)
	raw := []struct {
		time string
		want bool
	}{
		{"刚刚", true},
		{"2小时前", true},
		{"昨天13:09", true},
		{"前天10:05", true},
		{"3天前", true},
		{"6天前", true},
		{"7天前", false},
		{"1周前", false},
		{"12月21日", true},
		{"12月20日", false},
		{"12-25", true},
		{"12-19", false},
		{"2026-12-27 00:00", true},
		{"2026-12-21 08:00", true},
		{"2026-12-20 23:59", false},
		{"2026年12月25日", true},
		{"2026-09-28 00:00", false},
		{"2025年12月27日", false},
		{"12月30日", false},
		{"", false},
	}
	items := make([]ActivityItem, 0, len(raw))
	for _, r := range raw {
		items = append(items, ActivityItem{Title: r.time, Time: r.time, URL: "https://example.com/" + r.time})
	}
	got := filterRecentNews(items, now)
	if len(got) != 11 {
		t.Fatalf("recent count = %d, got %+v", len(got), got)
	}
	gotSet := map[string]bool{}
	for _, it := range got {
		gotSet[it.Time] = true
	}
	for _, r := range raw {
		if gotSet[r.time] != r.want {
			t.Errorf("time %q kept=%v, want %v", r.time, gotSet[r.time], r.want)
		}
	}
}

func TestReleaseDatePre2001Milliseconds(t *testing.T) {
	cases := []struct {
		name string
		ts   int64
		want string
	}{
		{"2000年毫秒时间戳", time.Date(2000, 6, 27, 12, 0, 0, 0, newsCST).UnixMilli(), "2000-06-27"},
		{"2000年秒时间戳", time.Date(2000, 6, 27, 12, 0, 0, 0, newsCST).Unix(), "2000-06-27"},
		{"现代毫秒时间戳", time.Date(2026, 12, 25, 12, 0, 0, 0, newsCST).UnixMilli(), "2026-12-25"},
		{"异常未来时间", time.Date(32217, 6, 27, 0, 0, 0, 0, newsCST).UnixMilli(), ""},
	}
	for _, c := range cases {
		if got := releaseDate(c.ts); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestParseEventSearchHTML(t *testing.T) {
	const page = `<html><body>
<section id="search-projects">
<article class="sd-show">
  <h3><a href="https://www.df962388.com/yanchu/450201.html"><mark>周杰伦</mark>世界巡回演唱会</a></h3>
  <div class="sd-meta"><time datetime="2027-04-09">2027-04-09 ~ 2027-04-11</time><span class="sd-city">武汉</span><span class="sd-state">未开演</span></div>
  <p class="sd-place"><span>武汉体育中心主体育场</span></p>
  <span class="sd-price"><small>¥</small>580–2380</span>
</article>
</section>
<section id="search-upcoming-notices">
<article>
  <span>批文已公示</span><span>福州市</span><span>拟演 2027-03-26 至 2027-03-28</span>
  <h3><a href="https://www.df962388.com/swyc/413139.html">幸福 福州 嘉年华2027 周杰伦巡回演唱会</a></h3>
  <p>福州海峡奥林匹克体育中心体育场</p>
</article>
</section>
<section id="search-articles">
<article class="sd-news">
  <h3><a href="https://www.df962388.com/news/464878.html"><mark>周杰伦</mark>2026-2027嘉年华巡回演唱会定档时间表</a></h3>
  <div class="sd-news-meta"><span>演出资讯</span><span>发布 2026-12-25</span><time datetime="2026-12-26T10:00:00+08:00">2026-12-26</time></div>
</article>
</section>
</body></html>`
	items := parseEventSearchHTML(page, "https://www.df962388.com")
	if len(items) != 3 {
		t.Fatalf("items = %d: %+v", len(items), items)
	}
	if items[0].Kind != activityKindEvent || items[0].Date != "2027-04-09" || items[0].EndDate != "2027-04-11" || !strings.Contains(items[0].Time, "武汉") || !strings.Contains(items[0].Summary, "体育场") || !strings.Contains(items[0].Title, "周杰伦") {
		t.Fatalf("show item = %+v", items[0])
	}
	if items[1].Kind != activityKindNotice || items[1].Date != "2027-03-26" || items[1].EndDate != "2027-03-28" || !strings.Contains(items[1].Time, "福州市") {
		t.Fatalf("notice item = %+v", items[1])
	}
	if items[2].Kind != activityKindEventNews || items[2].Date != "2026-12-25" || !strings.Contains(items[2].Title, "周杰伦") {
		t.Fatalf("event news item = %+v", items[2])
	}
}

func TestFilterRecentNewsKeepsUpcomingEvents(t *testing.T) {
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST)
	items := []ActivityItem{
		{Title: "未来演出", Kind: activityKindEvent, Date: "2027-04-09", EndDate: "2027-04-11", Time: "2027-04-09 ~ 2027-04-11"},
		{Title: "今天演出", Kind: activityKindEvent, Date: "2026-12-27", Time: "2026-12-27"},
		{Title: "昨天结束的演出", Kind: activityKindEvent, Date: "2026-12-26", EndDate: "2026-12-26", Time: "2026-12-26"},
		{Title: "未来批文", Kind: activityKindNotice, Date: "2027-03-26", Time: "拟演 2027-03-26"},
		{Title: "过期演出资讯", Kind: activityKindEventNews, Time: "2026-12-01", Date: "2026-12-01"},
		{Title: "近期演出资讯", Kind: activityKindEventNews, Time: "2026-12-25", Date: "2026-12-25"},
	}
	got := filterRecentNews(items, now)
	if len(got) != 4 {
		t.Fatalf("filtered = %+v", got)
	}
	for _, it := range got {
		if it.Title == "昨天结束的演出" || it.Title == "过期演出资讯" {
			t.Fatalf("stale item kept: %+v", got)
		}
	}
	filtered := filterActivityItemsForArtist("周杰伦", []ActivityItem{
		{Title: "周杰伦世界巡回演唱会", Kind: activityKindEvent},
		{Title: "无关歌手演唱会", Kind: activityKindEvent},
	})
	if len(filtered) != 1 || filtered[0].Title != "周杰伦世界巡回演唱会" {
		t.Fatalf("event name filter = %+v", filtered)
	}
	mixed := filterActivityItemsForArtist("小V", []ActivityItem{
		{Title: "《遇见女儿会》家庭2大1小VIP席演出票", Kind: activityKindEvent},
		{Title: "小V 2027 巡回演唱会", Kind: activityKindEvent},
	})
	if len(mixed) != 1 || mixed[0].Title != "小V 2027 巡回演唱会" {
		t.Fatalf("mixed latin name boundary filter = %+v", mixed)
	}

	// 场馆名或普通词命中不能当作演出与该歌手相关。
	venueCases := []ActivityItem{
		{Title: "一支麦脱口秀巡演合肥站", Summary: "场馆：幸福蓝海国际影城演出厅", Kind: activityKindEvent},
		{Title: "中外名曲新年音乐会", Summary: "场馆：重庆群星剧院", Kind: activityKindEvent},
		{Title: "北京 | 12.27 牧歌·敖特根图娅长调专场新年音乐会", Summary: "场馆：Blue Note Beijing", Kind: activityKindEvent},
	}
	for name, want := range map[string]int{"幸福": 0, "群星": 0, "Blue": 0, "周杰伦": 0} {
		if got := filterActivityItemsForArtist(name, venueCases); len(got) != want {
			t.Fatalf("venue match should be rejected for %q: %+v", name, got)
		}
	}
	for _, name := range []string{"幸福", "群星", "童声合唱", "GALA", "Blue"} {
		if !skipEventNewsSearch(name) {
			t.Fatalf("generic event search name %q should be skipped", name)
		}
	}
	for _, name := range []string{"周杰伦", "小V", "Radiohead"} {
		if skipEventNewsSearch(name) {
			t.Fatalf("normal artist %q should not skip event search", name)
		}
	}
}

func TestLiveEventNews(t *testing.T) {
	if os.Getenv("MUSICNET_LIVE_TEST") != "1" {
		t.Skip("set MUSICNET_LIVE_TEST=1 to run live event news test")
	}
	s, err := Open(t.TempDir(), t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.fetchEventNews(context.Background(), "周杰伦")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("event items=%d", len(items))
	for i, it := range items {
		if i >= 8 {
			break
		}
		t.Logf("[%d] kind=%s title=%s time=%s date=%s~%s source=%s summary=%s url=%s", i, it.Kind, it.Title, it.Time, it.Date, it.EndDate, it.Source, it.Summary, it.URL)
	}
}

func TestFetchNewsKeepsEventItemsWhenGeneralSourcesFail(t *testing.T) {
	const eventPage = `<html><body><section id="search-projects"><article class="sd-show"><h3><a href="/yanchu/1.html">周杰伦世界巡回演唱会</a></h3><time datetime="2027-04-09">2027-04-09</time><span class="sd-city">武汉</span><span class="sd-state">未开演</span><p class="sd-place">体育中心</p></article></section></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ns":
			http.Error(w, "blocked", http.StatusForbidden)
		case "/event/search":
			_, _ = w.Write([]byte(eventPage))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 27, 13, 0, 0, 0, newsCST) }
	s.newsBase = srv.URL + "/ns"
	s.baiduNewsBase = ""
	s.eventBase = srv.URL + "/event"
	s.client = srv.Client()
	items, err := s.fetchNews(context.Background(), "周杰伦")
	if err == nil {
		t.Fatal("expected general source error to be reported")
	}
	if len(items) != 1 || items[0].Kind != activityKindEvent || items[0].Date != "2027-04-09" {
		t.Fatalf("event items should survive general source failure: %+v", items)
	}
}

func TestActivityLocalCacheShortTermPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Unix()
	oldAt := now - int64((activityLocalRetention+time.Hour)/time.Second)
	doc := map[string]any{
		"version": activityCacheVersion,
		"activities": map[string]any{
			"周杰伦": map[string]any{"name": "周杰伦", "updated_at": now, "news": []any{}, "releases": []any{}},
			"旧歌手": map[string]any{"name": "旧歌手", "updated_at": oldAt, "news": []any{}, "releases": []any{}},
			"无时间": map[string]any{"name": "无时间", "news": []any{}, "releases": []any{}},
		},
	}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "artist_activity.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.activities["周杰伦"] == nil {
		t.Fatal("fresh activity cache should be kept")
	}
	if s.activities["旧歌手"] != nil || s.activities["无时间"] != nil {
		t.Fatalf("expired/untimed activity entries should be pruned: %+v", s.activities)
	}
	// 写盘后的缓存文件也不应再保留过期条目。
	raw, err := os.ReadFile(filepath.Join(dir, "artist_activity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved storedActivityFile
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Activities) != 1 {
		t.Fatalf("saved activities = %d, want 1", len(saved.Activities))
	}
}
