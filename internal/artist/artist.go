// Package artist 解析并缓存歌手主页链接：优先使用用户本机手动绑定的主页，
// 其次从 MusicBrainz（官方网站 / 博客 / Bandcamp / 社交主页）和网易云音乐歌手页解析。
// 结果按歌手名缓存在数据目录的 artist_links.json，避免每次右键都重复请求外部接口；
// 同一服务也负责抓取歌手近期全网资讯与网易云新作品（artist_activity.json）。
package artist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Link 是一个歌手外部主页链接。
type Link struct {
	Label  string `json:"label"`
	URL    string `json:"url"`
	Kind   string `json:"kind"`   // homepage / blog / bandcamp / social / video / netease / custom
	Source string `json:"source"` // local / musicbrainz / netease
}

// Profile 是某个歌手的主页资料。
type Profile struct {
	Name      string `json:"name"`
	Avatar    string `json:"avatar,omitempty"`
	Links     []Link `json:"links"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
	// Partial 表示有来源临时失败（如 MusicBrainz 繁忙），此时缩短缓存时间以便稍后补齐。
	Partial bool `json:"partial,omitempty"`
}

type storedFile struct {
	Profiles map[string]*Profile `json:"profiles"`
}

// Service 负责歌手主页解析与持久化缓存，同时提供歌手近期动态（资讯 + 新作品）。
type Service struct {
	mu         sync.Mutex
	path       string
	profiles   map[string]*Profile
	activities map[string]*Activity
	client     *http.Client
	logf       func(format string, args ...any)
	now        func() time.Time
	cacheTTL   time.Duration

	activityPath       string
	activityTTL        time.Duration
	activityPartialTTL time.Duration

	mbMu   sync.Mutex
	mbNext time.Time

	newsMu            sync.Mutex
	baiduBlockedUntil time.Time
	baiduMu           sync.Mutex
	baiduNext         time.Time
	baiduWarmOnce     sync.Once

	mbBase        string
	neBase        string
	newsBase      string
	baiduNewsBase string
	eventBase     string
}

const (
	defaultMBBase = "https://musicbrainz.org/ws/2"
	defaultNEBase = "https://music.163.com/api"
	mbUserAgent   = "MusicNet-Desktop/0.1.101 (https://github.com/Phrixus2023/MusicNet-Desktop)"
)

// Open 打开（或创建）数据目录下的歌手主页缓存。
func Open(dataDir string, logf func(format string, args ...any)) (*Service, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	jar, _ := cookiejar.New(nil)
	s := &Service{
		path:               filepath.Join(dataDir, "artist_links.json"),
		profiles:           map[string]*Profile{},
		activityPath:       filepath.Join(dataDir, "artist_activity.json"),
		activities:         map[string]*Activity{},
		client:             &http.Client{Timeout: 8 * time.Second, Jar: jar},
		logf:               logf,
		now:                time.Now,
		cacheTTL:           14 * 24 * time.Hour,
		activityTTL:        30 * time.Minute,
		activityPartialTTL: 8 * time.Minute,
		mbBase:             defaultMBBase,
		neBase:             defaultNEBase,
		newsBase:           defaultNewsBase,
		baiduNewsBase:      defaultBaiduNewsBase,
		eventBase:          defaultEventBase,
	}
	if b, err := os.ReadFile(s.path); err == nil && len(b) > 0 {
		var f storedFile
		if json.Unmarshal(b, &f) == nil && f.Profiles != nil {
			s.profiles = f.Profiles
		}
	}
	if b, err := os.ReadFile(s.activityPath); err == nil && len(b) > 0 {
		var f storedActivityFile
		if json.Unmarshal(b, &f) == nil && f.Activities != nil {
			s.activities = f.Activities
			// 旧版缓存的资讯未做歌手名/同名人物过滤：原地清理并写回新版本，避免升级后旧垃圾内容再展示 30 分钟。
			dirty := f.Version < activityCacheVersion
			if f.Version < activityCacheVersion {
				now := s.now()
				ttlSec := int64(s.activityTTL / time.Second)
				for _, act := range s.activities {
					if act == nil {
						continue
					}
					before := len(act.News)
					act.News = filterActivityItemsForArtist(act.Name, act.News)
					relevanceDropped := len(act.News) != before
					// 资讯只保留当天及最近一周；单纯因时间过旧被裁掉的条目无需立刻重抓全部歌手。
					act.News = filterRecentNews(act.News, now)
					badReleaseDate := false
					for i := range act.Releases {
						d := strings.TrimSpace(act.Releases[i].Date)
						if d == "" {
							continue
						}
						t, err := time.Parse("2006-01-02", d)
						if err != nil || t.Year() < 1900 || t.Year() > 2100 {
							act.Releases[i].Date = ""
							badReleaseDate = true
						}
					}
					// 新版过滤规则刚剔除过无关资讯、旧作品日期异常（如早期毫秒时间戳被误判成 32217 年），
					// 或旧版两字中文姓名改用了「姓名 + 歌手」查询：标记为过期，下次自动重抓。
					if relevanceDropped || badReleaseDate || (f.Version < 3 && isShortHanName(act.Name)) {
						act.UpdatedAt = 0
					} else if f.Version < 9 && act.UpdatedAt > 0 {
						// 首次接入演出聚合源时，按名称分散在未来 5–29 分钟内逐步回补，
						// 保留旧资讯可见并避免升级瞬间对全部缓存歌手集中重抓触发第三方限流。
						slot := 0
						for _, r := range act.Name {
							slot = (slot*31 + int(r)) % 25
						}
						delay := int64(300 + slot*60)
						act.UpdatedAt = now.Unix() - ttlSec + delay
						act.Partial = false
					}
					if act.UpdatedAt <= 0 {
						// 旧版无时间戳或已被标记重抓的条目补一个“刚过期”时间，仍可立即重抓并纳入短期清理。
						act.UpdatedAt = now.Unix() - ttlSec
					}
				}
			}
			if s.pruneActivitiesLocked(s.now()) {
				dirty = true
			}
			if dirty {
				s.saveActivityLocked()
			}
		}
	}
	// 旧版本手动绑定的链接统一叫「我的绑定」；启动时按域名补齐平台标签（如抖音）。
	changed := false
	for _, p := range s.profiles {
		for i := range p.Links {
			l := &p.Links[i]
			if l.Source != "local" || (l.Kind != "" && l.Kind != "custom") {
				continue
			}
			k, lab := CustomLinkMeta(l.URL)
			if k != "custom" && k != l.Kind {
				l.Kind = k
				if l.Label == "" || l.Label == "我的绑定" {
					l.Label = lab
				}
				changed = true
			}
		}
	}
	if changed {
		s.saveLocked()
	}
	return s, nil
}

// CustomLinkMeta 根据手动绑定的主页链接域名推断平台类型与显示名。
func CustomLinkMeta(rawURL string) (kind, label string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "custom", "我的绑定"
	}
	h := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	has := func(domains ...string) bool {
		for _, d := range domains {
			if h == d || strings.HasSuffix(h, "."+d) {
				return true
			}
		}
		return false
	}
	switch {
	case has("douyin.com", "iesdouyin.com"):
		return "douyin", "抖音"
	case has("weibo.com", "weibo.cn"):
		return "weibo", "微博"
	case has("bilibili.com", "b23.tv"):
		return "bilibili", "哔哩哔哩"
	case has("xiaohongshu.com", "xhslink.com"):
		return "xiaohongshu", "小红书"
	case has("youtube.com", "youtu.be"):
		return "youtube", "YouTube 频道"
	case has("x.com", "twitter.com"):
		return "x", "X"
	case has("facebook.com", "fb.com"):
		return "facebook", "Facebook"
	case has("instagram.com"):
		return "instagram", "Instagram"
	default:
		return "custom", "我的绑定"
	}
}

// CleanName 取主歌手名并清理常见分隔符（"周杰伦 / 费玉清" → "周杰伦"）。
func CleanName(raw string) string {
	a := strings.TrimSpace(raw)
	if a == "" {
		return ""
	}
	if i := strings.IndexAny(a, "/、,，;；|"); i > 0 {
		a = strings.TrimSpace(a[:i])
	}
	// 去掉 "feat." 之后的合作歌手，仅保留主歌手。
	lower := strings.ToLower(a)
	for _, sep := range []string{" feat. ", " feat ", " ft. ", " ft "} {
		if i := strings.Index(lower, sep); i > 0 {
			a = strings.TrimSpace(a[:i])
			break
		}
	}
	a = strings.Join(strings.Fields(a), " ")
	// 平台偶尔把中英文名连在一起（"Jay 周杰伦"、"周杰伦 Jay Chou"、"G.E.M. 邓紫棋"）：
	// 优先取含汉字的主歌手名，便于网易云 / MusicBrainz 命中。
	if hasCJK(a) && hasLatin(a) {
		fields := strings.Fields(a)
		var cjk []string
		for _, f := range fields {
			if hasCJK(f) {
				cjk = append(cjk, f)
			}
		}
		if len(cjk) > 0 && len(cjk) < len(fields) {
			a = strings.Join(cjk, " ")
		}
	}
	return a
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func hasLatin(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func normName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ValidExternalURL 只允许 http/https 外链，拒绝 javascript:、file: 等危险协议。
func ValidExternalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("主页链接为空")
	}
	if len(raw) > 2048 {
		return "", errors.New("主页链接过长")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", errors.New("主页链接包含非法字符")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("主页链接格式不正确")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("只支持 http 或 https 主页链接")
	}
	if u.Host == "" {
		return "", errors.New("主页链接缺少域名")
	}
	return u.String(), nil
}

func hasLocal(p *Profile) bool {
	if p == nil {
		return false
	}
	for _, l := range p.Links {
		if l.Source == "local" {
			return true
		}
	}
	return false
}

func localLinks(p *Profile) []Link {
	if p == nil {
		return nil
	}
	var out []Link
	for _, l := range p.Links {
		if l.Source == "local" {
			out = append(out, l)
		}
	}
	return out
}

func copyProfile(p *Profile) Profile {
	if p == nil {
		return Profile{}
	}
	out := *p
	out.Links = append([]Link(nil), p.Links...)
	return out
}

// Get 返回歌手主页资料；缓存未过期直接返回，否则重新解析并合并本地手动绑定的链接。
func (s *Service) Get(ctx context.Context, rawName string) Profile {
	name := CleanName(rawName)
	if name == "" {
		return Profile{}
	}
	key := normName(name)
	if key == "" {
		key = name
	}

	s.mu.Lock()
	cached := s.profiles[key]
	ttl := s.cacheTTL
	if cached != nil && cached.Partial {
		ttl = 30 * time.Minute
	}
	if cached != nil && s.now().Sub(time.Unix(cached.UpdatedAt, 0)) < ttl {
		p := copyProfile(cached)
		s.mu.Unlock()
		return p
	}
	local := localLinks(cached)
	s.mu.Unlock()

	// 解析外部来源；失败不影响返回本地绑定的主页。
	var neLinks []Link
	var neAvatar string
	var neErr error
	var mbLinks []Link
	var mbErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		neLinks, neAvatar, neErr = s.resolveNetease(ctx, name)
	}()
	go func() {
		defer wg.Done()
		mbLinks, mbErr = s.resolveMusicBrainz(ctx, name)
	}()
	wg.Wait()
	partial := neErr != nil || mbErr != nil

	links := make([]Link, 0, len(local)+len(mbLinks)+len(neLinks))
	links = append(links, local...)
	links = appendUnique(links, mbLinks...)
	links = appendUnique(links, neLinks...)

	avatar := neAvatar
	s.mu.Lock()
	if old := s.profiles[key]; old != nil && old.Avatar != "" {
		avatar = old.Avatar
	}
	p := &Profile{Name: name, Avatar: avatar, Links: links, UpdatedAt: s.now().Unix(), Partial: partial}
	s.profiles[key] = p
	s.saveLocked()
	s.mu.Unlock()
	if partial {
		s.logf("[artist] %s 解析到 %d 个主页链接（部分来源失败: netease=%v musicbrainz=%v），30 分钟后重试", name, len(links), neErr, mbErr)
	} else {
		s.logf("[artist] %s 解析到 %d 个主页链接", name, len(links))
	}
	return copyProfile(p)
}

// AddLink 为歌手绑定一个本机主页链接（博客 / 微博 / B站 / 官网等）。
func (s *Service) AddLink(rawName, rawURL, label string) (Profile, error) {
	name := CleanName(rawName)
	if name == "" {
		return Profile{}, errors.New("歌手名为空")
	}
	cleanURL, err := ValidExternalURL(rawURL)
	if err != nil {
		return Profile{}, err
	}
	autoKind, autoLabel := CustomLinkMeta(cleanURL)
	label = strings.TrimSpace(label)
	if label == "" {
		label = autoLabel
	}
	if len([]rune(label)) > 30 {
		label = string([]rune(label)[:30])
	}
	key := normName(name)
	if key == "" {
		key = name
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.profiles[key]
	created := false
	if p == nil {
		p = &Profile{Name: name, UpdatedAt: s.now().Unix()}
		s.profiles[key] = p
		created = true
	}
	for i := range p.Links {
		if p.Links[i].URL == cleanURL {
			l := &p.Links[i]
			if l.Source == "local" && (l.Kind == "" || l.Kind == "custom") && autoKind != "custom" {
				l.Kind = autoKind
				if l.Label == "" || l.Label == "我的绑定" {
					l.Label = autoLabel
				}
				s.saveLocked()
			}
			return copyProfile(p), nil
		}
	}
	// 本地绑定最多保留 8 条。
	localCount := 0
	for _, l := range p.Links {
		if l.Source == "local" {
			localCount++
		}
	}
	if localCount >= 8 {
		return Profile{}, errors.New("该歌手绑定主页过多（最多 8 条）")
	}
	p.Links = append([]Link{{Label: label, URL: cleanURL, Kind: autoKind, Source: "local"}}, p.Links...)
	p.UpdatedAt = s.now().Unix()
	if created {
		// 只有本地绑定、尚未做过自动解析时标记为部分资料，30 分钟后自动补齐外部主页。
		p.Partial = true
	}
	s.saveLocked()
	return copyProfile(p), nil
}

func (s *Service) saveLocked() {
	b, err := json.MarshalIndent(storedFile{Profiles: s.profiles}, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		s.logf("[artist] 保存主页缓存失败: %v", err)
		return
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		s.logf("[artist] 保存主页缓存失败: %v", err)
	}
}

func linkDedupeKey(l Link) string {
	u, err := url.Parse(l.URL)
	if err != nil {
		return strings.TrimRight(l.URL, "/")
	}
	h := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	switch l.Kind {
	case "homepage", "blog", "bandcamp":
		return l.Kind + "|" + h + strings.TrimRight(u.Path, "/")
	default:
		return strings.TrimRight(l.URL, "/")
	}
}

func appendUnique(dst []Link, src ...Link) []Link {
	seenSem := make(map[string]int, len(dst))
	seenExact := make(map[string]int, len(dst))
	for i, l := range dst {
		seenSem[linkDedupeKey(l)] = i
		seenExact[strings.TrimRight(l.URL, "/")] = i
	}
	for _, l := range src {
		if l.URL == "" {
			continue
		}
		exact := strings.TrimRight(l.URL, "/")
		sem := linkDedupeKey(l)
		idx, dupSem := seenSem[sem]
		if i2, dupExact := seenExact[exact]; dupExact {
			idx, dupSem = i2, true
		}
		if dupSem && idx >= 0 && idx < len(dst) {
			// 同一主页同时有 http/https 时优先保留 https 版本。
			if strings.HasPrefix(dst[idx].URL, "http://") && strings.HasPrefix(l.URL, "https://") {
				dst[idx] = l
				seenExact[exact] = idx
				seenSem[sem] = idx
			}
			continue
		}
		seenExact[exact] = len(dst)
		seenSem[sem] = len(dst)
		dst = append(dst, l)
	}
	return dst
}

func (s *Service) doJSON(ctx context.Context, method, rawURL string, headers map[string]string, dst any, timeout time.Duration) error {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(rctx, method, rawURL, nil)
		if err != nil {
			return err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		// MusicBrainz 在全局繁忙时会返回 503 + Retry-After；短暂退避后重试，避免直接丢失链接。
		if (resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests) && attempt < 2 {
			wait := time.Second
			if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
				if n, e := strconv.Atoi(ra); e == nil && n > 0 {
					wait = time.Duration(n) * time.Second
				}
			}
			if wait > 3*time.Second {
				wait = 3 * time.Second
			}
			t := time.NewTimer(wait)
			select {
			case <-rctx.Done():
				t.Stop()
				return fmt.Errorf("HTTP %d", resp.StatusCode)
			case <-t.C:
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return json.Unmarshal(body, dst)
	}
}

// ---------- 网易云音乐歌手页 ----------

type neSearchResp struct {
	Result struct {
		Artists []struct {
			ID     int64    `json:"id"`
			Name   string   `json:"name"`
			PicURL string   `json:"picUrl"`
			Alias  []string `json:"alias"`
			Alia   []string `json:"alia"`
		} `json:"artists"`
	} `json:"result"`
}

// searchNeteaseArtist 在网易云音乐搜索歌手并返回最匹配的歌手 ID 与头像。
// 未命中时返回 (0, "", nil)，网络或接口错误才返回 error。
func (s *Service) searchNeteaseArtist(ctx context.Context, name string) (int64, string, error) {
	q := url.Values{}
	q.Set("s", name)
	q.Set("type", "100")
	q.Set("limit", "12")
	var out neSearchResp
	headers := map[string]string{
		"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126 Safari/537.36",
		"Referer":    "https://music.163.com/",
	}
	if err := s.doJSON(ctx, http.MethodGet, s.neBase+"/search/get/web?"+q.Encode(), headers, &out, 6*time.Second); err != nil {
		s.logf("[artist] 网易云歌手搜索 %s 失败: %v", name, err)
		return 0, "", err
	}
	want := normName(name)
	bestRank := 0
	bestIdx := -1
	for i := range out.Result.Artists {
		a := &out.Result.Artists[i]
		if a.ID <= 0 {
			continue
		}
		rank := 0
		if strings.EqualFold(strings.TrimSpace(a.Name), name) {
			rank = 4
		} else if normName(a.Name) == want {
			rank = 2
		}
		for _, alias := range append(append([]string{}, a.Alias...), a.Alia...) {
			if strings.EqualFold(strings.TrimSpace(alias), name) {
				rank = max(rank, 3)
			} else if normName(alias) == want {
				rank = max(rank, 1)
			}
		}
		// 只接受名称或别名匹配的结果，避免把 "周杰伦." 这类伪匹配当成正主。
		if rank > bestRank {
			bestRank = rank
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		a := out.Result.Artists[bestIdx]
		return a.ID, strings.TrimSpace(a.PicURL), nil
	}
	return 0, "", nil
}

func (s *Service) resolveNetease(ctx context.Context, name string) ([]Link, string, error) {
	id, pic, err := s.searchNeteaseArtist(ctx, name)
	if err != nil {
		return nil, "", err
	}
	if id > 0 {
		return []Link{{
			Label:  "网易云音乐歌手页",
			URL:    fmt.Sprintf("https://music.163.com/#/artist?id=%d", id),
			Kind:   "netease",
			Source: "netease",
		}}, pic, nil
	}
	return nil, "", nil
}

// ---------- MusicBrainz 官方主页 / 博客 / 社交链接 ----------

type mbSearchResp struct {
	Artists []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Score int    `json:"score"`
	} `json:"artists"`
}

type mbLookupResp struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Relations []struct {
		Type string `json:"type"`
		URL  struct {
			Resource string `json:"resource"`
		} `json:"url"`
	} `json:"relations"`
}

func (s *Service) waitMusicBrainz(ctx context.Context) error {
	s.mbMu.Lock()
	defer s.mbMu.Unlock()
	wait := time.Until(s.mbNext)
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	s.mbNext = time.Now().Add(1100 * time.Millisecond)
	return nil
}

func escapeLucene(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return r.Replace(s)
}

func (s *Service) resolveMusicBrainz(ctx context.Context, name string) ([]Link, error) {
	q := url.Values{}
	q.Set("query", fmt.Sprintf(`artist:"%s"`, escapeLucene(name)))
	q.Set("fmt", "json")
	q.Set("limit", "5")
	headers := map[string]string{"User-Agent": mbUserAgent, "Accept": "application/json"}
	if err := s.waitMusicBrainz(ctx); err != nil {
		return nil, err
	}
	var sr mbSearchResp
	if err := s.doJSON(ctx, http.MethodGet, s.mbBase+"/artist?"+q.Encode(), headers, &sr, 6*time.Second); err != nil {
		s.logf("[artist] MusicBrainz 搜索 %s 失败: %v", name, err)
		return nil, err
	}
	if len(sr.Artists) == 0 {
		return nil, nil
	}
	var picked *struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Score int    `json:"score"`
	}
	want := normName(name)
	for i := range sr.Artists {
		a := &sr.Artists[i]
		if normName(a.Name) == want {
			picked = a
			break
		}
	}
	if picked == nil {
		top := &sr.Artists[0]
		// 简繁体/译名不同仍可能让 MB 给出 100 分；只在分数足够高时采纳。
		if top.Score >= 95 {
			picked = top
		}
	}
	if picked == nil || picked.ID == "" {
		return nil, nil
	}
	lookupURL := s.mbBase + "/artist/" + url.PathEscape(picked.ID) + "?inc=url-rels&fmt=json"
	if err := s.waitMusicBrainz(ctx); err != nil {
		return nil, err
	}
	var lr mbLookupResp
	if err := s.doJSON(ctx, http.MethodGet, lookupURL, headers, &lr, 6*time.Second); err != nil {
		s.logf("[artist] MusicBrainz 详情 %s 失败: %v", name, err)
		return nil, err
	}
	links := make([]Link, 0, 4)
	for _, rel := range lr.Relations {
		raw := strings.TrimSpace(rel.URL.Resource)
		u, err := ValidExternalURL(raw)
		if err != nil {
			continue
		}
		if hostOf(u) == "plus.google.com" {
			continue // Google+ 已停止服务，跳过失效的历史链接
		}
		var l Link
		l.URL = u
		l.Source = "musicbrainz"
		switch strings.ToLower(rel.Type) {
		case "official homepage", "homepage":
			l.Kind = "homepage"
			l.Label = "官方网站"
		case "blog":
			l.Kind = "blog"
			l.Label = "博客"
		case "bandcamp":
			l.Kind = "bandcamp"
			l.Label = "Bandcamp"
		case "social network":
			l.Kind = "social"
			l.Label = socialLabel(u)
		case "video channel", "youtube", "vimeo":
			l.Kind = "video"
			l.Label = videoLabel(u)
		default:
			continue
		}
		links = appendUnique(links, l)
		if len(links) >= 6 {
			break
		}
	}
	sort.SliceStable(links, func(i, j int) bool {
		return kindPriority(links[i].Kind) < kindPriority(links[j].Kind)
	})
	return links, nil
}

func kindPriority(kind string) int {
	switch kind {
	case "homepage":
		return 0
	case "blog":
		return 1
	case "bandcamp":
		return 2
	case "social":
		return 3
	case "video":
		return 4
	default:
		return 9
	}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func socialLabel(raw string) string {
	h := hostOf(raw)
	switch {
	case strings.Contains(h, "weibo.com") || strings.Contains(h, "weibo.cn"):
		return "微博"
	case strings.Contains(h, "bilibili.com"):
		return "哔哩哔哩"
	case h == "x.com" || strings.Contains(h, "twitter.com"):
		return "X"
	case strings.Contains(h, "facebook.com"):
		return "Facebook"
	case strings.Contains(h, "instagram.com"):
		return "Instagram"
	case strings.Contains(h, "douyin.com"):
		return "抖音"
	case strings.Contains(h, "xiaohongshu.com"):
		return "小红书"
	default:
		return "社交主页"
	}
}

func videoLabel(raw string) string {
	h := hostOf(raw)
	switch {
	case strings.Contains(h, "youtube.com") || h == "youtu.be":
		return "YouTube 频道"
	case strings.Contains(h, "bilibili.com"):
		return "哔哩哔哩"
	case strings.Contains(h, "vimeo.com"):
		return "Vimeo"
	default:
		return "视频频道"
	}
}
