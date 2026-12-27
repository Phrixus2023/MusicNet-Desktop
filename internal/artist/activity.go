package artist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// ActivityItem 是全网近期提到该歌手的一条资讯。
type ActivityItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Source  string `json:"source,omitempty"`
	Time    string `json:"time,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// ReleaseItem 是歌手近期发行的一张专辑 / 单曲。
type ReleaseItem struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Cover  string `json:"cover,omitempty"`
	Date   string `json:"date,omitempty"`
	Tracks int    `json:"tracks,omitempty"`
}

// Activity 是某位歌手的近期全网动态：新闻资讯 + 新作品。
type Activity struct {
	Name      string         `json:"name"`
	Avatar    string         `json:"avatar,omitempty"`
	News      []ActivityItem `json:"news"`
	Releases  []ReleaseItem  `json:"releases"`
	UpdatedAt int64          `json:"updated_at,omitempty"`
	// Partial 表示至少有一个来源暂时失败，界面提示稍后刷新重试，并缩短缓存时间。
	Partial bool `json:"partial,omitempty"`
}

type storedActivityFile struct {
	Activities map[string]*Activity `json:"activities"`
}

const (
	defaultNewsBase      = "https://news.so.com/ns"
	defaultBaiduNewsBase = "https://www.baidu.com/s"
	maxNewsItems         = 10
	maxReleaseItems      = 6
	maxSummaryRunes      = 220
	newsUserAgent        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

var (
	htmlTagRe     = regexp.MustCompile(`<[^>]*>`)
	baiduSDataRe  = regexp.MustCompile(`(?s)<!--s-data:(\{.*?\})-->`)
	errBaiduBlock = errors.New("百度资讯触发安全验证")
)

func copyActivity(a *Activity) Activity {
	if a == nil {
		return Activity{News: []ActivityItem{}, Releases: []ReleaseItem{}}
	}
	out := *a
	out.News = append([]ActivityItem(nil), a.News...)
	out.Releases = append([]ReleaseItem(nil), a.Releases...)
	if out.News == nil {
		out.News = []ActivityItem{}
	}
	if out.Releases == nil {
		out.Releases = []ReleaseItem{}
	}
	return out
}

// Activity 返回歌手的近期动态。默认使用 30 分钟缓存（部分来源失败时 8 分钟），
// refresh=true 时强制重新抓取；新抓取失败会保留上次成功抓到的对应内容。
func (s *Service) Activity(ctx context.Context, rawName string, refresh bool) Activity {
	name := CleanName(rawName)
	if name == "" {
		return Activity{News: []ActivityItem{}, Releases: []ReleaseItem{}}
	}
	key := normName(name)
	if key == "" {
		key = name
	}

	s.mu.Lock()
	cached := s.activities[key]
	ttl := s.activityTTL
	if cached != nil && cached.Partial {
		ttl = s.activityPartialTTL
	}
	if !refresh && cached != nil && s.now().Sub(time.Unix(cached.UpdatedAt, 0)) < ttl {
		out := copyActivity(cached)
		s.mu.Unlock()
		return out
	}
	old := copyActivity(cached)
	s.mu.Unlock()

	var (
		news     []ActivityItem
		newsErr  error
		releases []ReleaseItem
		avatar   string
		relErr   error
		wg       sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		news, newsErr = s.fetchNews(ctx, name)
	}()
	go func() {
		defer wg.Done()
		releases, avatar, relErr = s.fetchReleases(ctx, name)
	}()
	wg.Wait()

	partial := false
	if newsErr != nil {
		partial = true
		s.logf("[artist] %s 近期资讯获取失败: %v", name, newsErr)
		if len(old.News) > 0 {
			news = old.News
		}
	}
	if relErr != nil {
		partial = true
		s.logf("[artist] %s 近期作品获取失败: %v", name, relErr)
		if len(old.Releases) > 0 {
			releases = old.Releases
		}
		if avatar == "" {
			avatar = old.Avatar
		}
	}
	if avatar == "" {
		avatar = old.Avatar
	}
	if news == nil {
		news = []ActivityItem{}
	}
	if releases == nil {
		releases = []ReleaseItem{}
	}

	act := &Activity{
		Name:      name,
		Avatar:    avatar,
		News:      news,
		Releases:  releases,
		UpdatedAt: s.now().Unix(),
		Partial:   partial,
	}
	s.mu.Lock()
	s.activities[key] = act
	s.saveActivityLocked()
	s.mu.Unlock()
	if partial {
		s.logf("[artist] %s 动态部分来源失败，返回 %d 条资讯 / %d 张作品，8 分钟后重试", name, len(news), len(releases))
	} else {
		s.logf("[artist] %s 动态更新：%d 条资讯 / %d 张作品", name, len(news), len(releases))
	}
	return copyActivity(act)
}

// Activities 按歌手名批量获取近期动态（保持输入顺序并去重）。
// 同一时间最多并发 concurrency 个歌手的抓取，逐个歌手仍复用 30 分钟本地缓存；
// refresh=true 时强制刷新每个歌手。用于「动态」页汇总收藏与歌单里的全部歌手。
func (s *Service) Activities(ctx context.Context, rawNames []string, refresh bool, concurrency int) []Activity {
	if concurrency <= 0 {
		concurrency = 6
	}
	names := make([]string, 0, len(rawNames))
	seen := map[string]bool{}
	for _, raw := range rawNames {
		name := CleanName(raw)
		if name == "" {
			continue
		}
		key := normName(name)
		if key == "" {
			key = name
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, name)
	}
	out := make([]Activity, len(names))
	if len(names) == 0 {
		return out
	}
	if concurrency > len(names) {
		concurrency = len(names)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = s.Activity(ctx, names[i], refresh)
			}
		}()
	}
	for i := range names {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i := range out {
		if out[i].Name == "" {
			out[i].Name = names[i]
		}
		if out[i].News == nil {
			out[i].News = []ActivityItem{}
		}
		if out[i].Releases == nil {
			out[i].Releases = []ReleaseItem{}
		}
	}
	return out
}

func (s *Service) saveActivityLocked() {
	b, err := json.MarshalIndent(storedActivityFile{Activities: s.activities}, "", "  ")
	if err != nil {
		return
	}
	tmp := s.activityPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		s.logf("[artist] 保存动态缓存失败: %v", err)
		return
	}
	if err := os.Rename(tmp, s.activityPath); err != nil {
		_ = os.Remove(tmp)
		s.logf("[artist] 保存动态缓存失败: %v", err)
	}
}

// ---------- 近期资讯 ----------

func (s *Service) fetchNews(ctx context.Context, name string) ([]ActivityItem, error) {
	items, err := s.fetch360News(ctx, name)
	if err == nil {
		return items, nil
	}
	s.logf("[artist] 360资讯搜索 %s 失败，改用百度资讯: %v", name, err)
	bItems, bErr := s.fetchBaiduNews(ctx, name)
	if bErr == nil {
		return bItems, nil
	}
	return nil, fmt.Errorf("360资讯: %v; 百度资讯: %v", err, bErr)
}

func (s *Service) getHTML(ctx context.Context, rawURL string, headers map[string]string, timeout time.Duration) ([]byte, error) {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func (s *Service) fetch360News(ctx context.Context, name string) ([]ActivityItem, error) {
	q := url.Values{}
	q.Set("q", name)
	q.Set("pn", "1")
	q.Set("tn", "news")
	q.Set("rank", "pdate")
	rawURL := s.newsBase + "?" + q.Encode()
	body, err := s.getHTML(ctx, rawURL, map[string]string{
		"User-Agent":      newsUserAgent,
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"Referer":         "https://news.so.com/",
	}, 6*time.Second)
	if err != nil {
		return nil, err
	}
	page := string(body)
	items := parse360NewsHTML(page)
	if len(items) == 0 {
		if strings.Contains(page, "没有找到") || strings.Contains(page, "暂无相关") || strings.Contains(page, "未找到相关") {
			return []ActivityItem{}, nil
		}
		return nil, errors.New("360资讯页面未解析到结果")
	}
	return items, nil
}

// parse360NewsHTML 解析 360 资讯搜索结果页中的 li.res-list 条目。
func parse360NewsHTML(page string) []ActivityItem {
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	var items []ActivityItem
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "li") && nodeHasClass(n, "res-list") {
			if it, ok := extract360Item(n); ok {
				items = appendUniqueActivity(items, it)
			}
			return // 跳过条目内部的 li（图片列表等），避免重复解析
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(items) > maxNewsItems {
		items = items[:maxNewsItems]
	}
	return items
}

func extract360Item(li *xhtml.Node) (ActivityItem, bool) {
	titleNode := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && (nodeHasClass(n, "g-title") || strings.EqualFold(n.Data, "h3"))
	})
	title := ""
	if titleNode != nil {
		title = nodeText(titleNode)
	}
	a := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "a") && attrVal(n, "href") != ""
	})
	if title == "" && a != nil {
		title = cleanText(attrVal(a, "title"))
	}
	title = cleanText(title)
	if title == "" {
		return ActivityItem{}, false
	}

	rawURL := strings.TrimSpace(attrVal(li, "data-url"))
	if rawURL == "" && a != nil {
		rawURL = strings.TrimSpace(attrVal(a, "href"))
	} else if a != nil {
		// data-url 必须是可直接访问的绝对 http(s) 链接，否则回退到 a[href]。
		if _, err := resolveExternalURL(rawURL, "https://news.so.com/"); err != nil {
			rawURL = strings.TrimSpace(attrVal(a, "href"))
		}
	}
	link, err := resolveExternalURL(rawURL, "https://news.so.com/")
	if err != nil {
		return ActivityItem{}, false
	}

	summary := ""
	if p := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && (nodeHasClass(n, "summary") || nodeHasClass(n, "g-ellipsis3"))
	}); p != nil {
		summary = truncateRunes(nodeText(p), maxSummaryRunes)
	}
	source := ""
	if cite := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "cite") && nodeHasClass(n, "sitename")
	}); cite != nil {
		source = nodeText(cite)
	} else if cite := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "cite")
	}); cite != nil {
		source = nodeText(cite)
	}
	published := ""
	if tm := findFirstNode(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "span") && nodeHasClass(n, "time")
	}); tm != nil {
		published = nodeText(tm)
	}
	return ActivityItem{
		Title:   title,
		URL:     link,
		Source:  truncateRunes(source, 30),
		Time:    truncateRunes(published, 30),
		Summary: summary,
	}, true
}

func (s *Service) fetchBaiduNews(ctx context.Context, name string) ([]ActivityItem, error) {
	q := url.Values{}
	q.Set("tn", "news")
	q.Set("rtt", "1")
	q.Set("bsst", "1")
	q.Set("cl", "2")
	q.Set("wd", name)
	rawURL := s.baiduNewsBase + "?" + q.Encode()
	body, err := s.getHTML(ctx, rawURL, map[string]string{
		"User-Agent":      newsUserAgent,
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"Referer":         "https://www.baidu.com/",
	}, 6*time.Second)
	if err != nil {
		return nil, err
	}
	return parseBaiduNewsHTML(string(body))
}

type baiduNewsRaw struct {
	Title      string `json:"title"`
	TitleURL   string `json:"titleUrl"`
	Summary    string `json:"summary"`
	DispTime   string `json:"dispTime"`
	SourceName string `json:"sourceName"`
	Rtses      string `json:"rtses"`
}

// parseBaiduNewsHTML 从百度资讯页内嵌的 <!--s-data:{...}--> 注释中提取结果。
func parseBaiduNewsHTML(page string) ([]ActivityItem, error) {
	if strings.Contains(page, "安全验证码") || strings.Contains(page, "wappass.baidu.com") {
		return nil, errBaiduBlock
	}
	matches := baiduSDataRe.FindAllStringSubmatch(page, -1)
	var items []ActivityItem
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		var raw baiduNewsRaw
		if json.Unmarshal([]byte(m[1]), &raw) != nil {
			continue
		}
		title := stripInline(raw.Title)
		link, err := resolveExternalURL(raw.TitleURL, "https://www.baidu.com/")
		if title == "" || err != nil {
			continue
		}
		src := strings.TrimSpace(raw.SourceName)
		if src == "" {
			src = strings.TrimSpace(raw.Rtses)
		}
		items = appendUniqueActivity(items, ActivityItem{
			Title:   title,
			URL:     link,
			Source:  truncateRunes(cleanText(src), 30),
			Time:    truncateRunes(cleanText(raw.DispTime), 30),
			Summary: truncateRunes(stripInline(raw.Summary), maxSummaryRunes),
		})
		if len(items) >= maxNewsItems {
			break
		}
	}
	if len(items) == 0 && (strings.Contains(page, "news-title_") == false && len(page) < 8000) {
		return nil, errBaiduBlock
	}
	return items, nil
}

// ---------- 近期作品（网易云音乐）----------

type neAlbumsResp struct {
	Code   int `json:"code"`
	Artist struct {
		PicURL string `json:"picUrl"`
	} `json:"artist"`
	HotAlbums []struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		PicURL      string `json:"picUrl"`
		PublishTime int64  `json:"publishTime"`
		Size        int    `json:"size"`
	} `json:"hotAlbums"`
}

func (s *Service) fetchReleases(ctx context.Context, name string) ([]ReleaseItem, string, error) {
	id, avatar, err := s.searchNeteaseArtist(ctx, name)
	if err != nil {
		return nil, "", err
	}
	if id <= 0 {
		return []ReleaseItem{}, "", nil
	}
	var out neAlbumsResp
	headers := map[string]string{
		"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126 Safari/537.36",
		"Referer":    "https://music.163.com/",
	}
	rawURL := fmt.Sprintf("%s/artist/albums/%d?limit=%d", s.neBase, id, maxReleaseItems)
	if err := s.doJSON(ctx, http.MethodGet, rawURL, headers, &out, 6*time.Second); err != nil {
		s.logf("[artist] 网易云歌手作品 %s 失败: %v", name, err)
		return nil, avatar, err
	}
	if out.Code != 0 && out.Code != 200 {
		return nil, avatar, fmt.Errorf("网易云返回 code %d", out.Code)
	}
	if avatar == "" {
		avatar = strings.TrimSpace(out.Artist.PicURL)
	}
	items := make([]ReleaseItem, 0, len(out.HotAlbums))
	seen := map[string]bool{}
	for _, a := range out.HotAlbums {
		title := cleanText(a.Name)
		if title == "" || a.ID <= 0 {
			continue
		}
		link := fmt.Sprintf("https://music.163.com/#/album?id=%d", a.ID)
		if seen[link] {
			continue
		}
		seen[link] = true
		cover := strings.TrimSpace(a.PicURL)
		if cleanCover, err := ValidExternalURL(cover); err == nil {
			cover = cleanCover
		} else {
			cover = ""
		}
		items = append(items, ReleaseItem{
			Title:  title,
			URL:    link,
			Cover:  cover,
			Date:   releaseDate(a.PublishTime),
			Tracks: a.Size,
		})
		if len(items) >= maxReleaseItems {
			break
		}
	}
	return items, avatar, nil
}

// releaseDate 把网易云的发布时间（毫秒或秒时间戳）格式化为北京时间日期。
func releaseDate(ts int64) string {
	if ts <= 0 {
		return ""
	}
	if ts < 1e12 {
		ts *= 1000
	}
	cst := time.FixedZone("CST", 8*3600)
	return time.UnixMilli(ts).In(cst).Format("2006-01-02")
}

// ---------- 解析辅助 ----------

func appendUniqueActivity(dst []ActivityItem, it ActivityItem) []ActivityItem {
	normTitle := normName(it.Title)
	trimURL := strings.TrimRight(it.URL, "/")
	for _, old := range dst {
		if strings.TrimRight(old.URL, "/") == trimURL || (normTitle != "" && normName(old.Title) == normTitle) {
			return dst
		}
	}
	return append(dst, it)
}

func resolveExternalURL(raw, base string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("链接为空")
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if !u.IsAbs() {
		bu, err := url.Parse(base)
		if err != nil {
			return "", err
		}
		u = bu.ResolveReference(u)
	}
	return ValidExternalURL(u.String())
}

func cleanText(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	return strings.Join(strings.Fields(s), " ")
}

func stripInline(s string) string {
	return cleanText(stdhtml.UnescapeString(htmlTagRe.ReplaceAllString(s, "")))
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

func attrVal(n *xhtml.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func nodeHasClass(n *xhtml.Node, class string) bool {
	if n == nil {
		return false
	}
	for _, f := range strings.Fields(attrVal(n, "class")) {
		if f == class {
			return true
		}
	}
	return false
}

func findFirstNode(root *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	var found *xhtml.Node
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if found != nil {
			return
		}
		if match(n) {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return found
}

func nodeText(root *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
		} else if n.Type == xhtml.ElementNode && (strings.EqualFold(n.Data, "script") || strings.EqualFold(n.Data, "style")) {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return cleanText(b.String())
}
