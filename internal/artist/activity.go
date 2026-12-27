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
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// ActivityItem 是全网近期提到该歌手的一条资讯，或来自演出聚合站的演出 / 审批公示条目。
type ActivityItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Source  string `json:"source,omitempty"`
	Time    string `json:"time,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Kind 为空表示普通资讯；event 为待开演/售票中的演出，notice 为演出审批公示，
	// event_news 为演出站内的专项资讯（仍按最近一周过滤）。
	Kind string `json:"kind,omitempty"`
	// Date / EndDate 是演出或审批条目的起止日期（YYYY-MM-DD），用于判断是否已过期及排序。
	Date    string `json:"date,omitempty"`
	EndDate string `json:"end_date,omitempty"`
}

const (
	activityKindEvent     = "event"
	activityKindNotice    = "notice"
	activityKindEventNews = "event_news"
)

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
	// Partial 表示至少有一个来源暂时失败，用于缩短缓存时间并在后台重试。
	Partial bool `json:"partial,omitempty"`
}

type storedActivityFile struct {
	Version    int                  `json:"version,omitempty"`
	Activities map[string]*Activity `json:"activities"`
}

// activityCacheVersion 是本地动态缓存的规则版本。旧版本缓存加载时会重新做资讯相关性过滤。
const activityCacheVersion = 11

// 动态资讯只做短期本地缓存，不作为长期资料库保存。
// 超过保留期的歌手动态会在启动与写入缓存时自动清理，长时间未访问的旧条目不再占用磁盘。
const activityLocalRetention = 24 * time.Hour

// 动态资讯只保留当天和最近一周（含当天共 7 个自然日）的内容。
const activityNewsMaxAgeDays = 7

var (
	newsCST             = time.FixedZone("CST", 8*3600)
	newsAgoRe           = regexp.MustCompile(`^(\d+)\s*(秒|分钟|小时|天|周|星期)前`)
	newsDayWordRe       = regexp.MustCompile(`^(今天|今日|昨天|昨日|前天)\s*(?:(\d{1,2})[:：](\d{2}))?`)
	newsYMDRe           = regexp.MustCompile(`^(\d{4})[年\-/.](\d{1,2})[月\-/.](\d{1,2})日?(?:\s+(\d{1,2})[:：](\d{2})(?::(\d{2}))?)?`)
	newsMonthDayRe      = regexp.MustCompile(`^(\d{1,2})月(\d{1,2})日(?:\s*(\d{1,2})[:：](\d{2}))?`)
	newsSlashMonthDayRe = regexp.MustCompile(`^(\d{1,2})[-/.](\d{1,2})(?:\s+(\d{1,2}):(\d{2}))?$`)
)

const (
	maxMergedNewsItems    = 20
	maxMergedReleaseItems = 12
)

// ActivityNameKey 返回跨节点匹配歌手动态用的规范化键（去合作歌手、忽略大小写/标点并折叠常见繁体字）。
func ActivityNameKey(name string) string {
	return normName(foldName(CleanName(name)))
}

// SameActivityContent 判断两份动态的内容是否一致：只比较资讯与作品条目，
// 忽略 UpdatedAt / Partial / 头像等元信息，供后台抓取后判断是否有新信息需要推送给前端。
func SameActivityContent(a, b Activity) bool {
	an, bn := a.News, b.News
	if an == nil {
		an = []ActivityItem{}
	}
	if bn == nil {
		bn = []ActivityItem{}
	}
	ar, br := a.Releases, b.Releases
	if ar == nil {
		ar = []ReleaseItem{}
	}
	if br == nil {
		br = []ReleaseItem{}
	}
	return reflect.DeepEqual(an, bn) && reflect.DeepEqual(ar, br)
}

// mergeActivityData 合并同一歌手来自不同节点/时间的动态：资讯按链接或标题去重，作品按链接或标题+日期去重，
// 以更新时间较新的一份为主，较旧的一份用于补齐（最多 20 条资讯 / 12 张作品）。
func mergeActivityData(a, b Activity) Activity {
	primary, secondary := a, b
	if b.UpdatedAt > a.UpdatedAt {
		primary, secondary = b, a
	}
	out := copyActivity(&primary)
	out.News = mergeActivityNews(primary.News, secondary.News)
	out.Releases = mergeActivityReleases(primary.Releases, secondary.Releases)
	if out.Avatar == "" {
		out.Avatar = secondary.Avatar
	}
	if secondary.UpdatedAt > out.UpdatedAt {
		out.UpdatedAt = secondary.UpdatedAt
	}
	return out
}

func activityNewsKey(it ActivityItem) string {
	if u := strings.ToLower(strings.TrimSpace(it.URL)); u != "" {
		return "url:" + u
	}
	if t := ActivityNameKey(it.Title); t != "" {
		return "title:" + t
	}
	return ""
}

func mergeActivityNews(primary, secondary []ActivityItem) []ActivityItem {
	out := make([]ActivityItem, 0, len(primary)+len(secondary))
	seen := map[string]bool{}
	appendList := func(items []ActivityItem) {
		for _, it := range items {
			if len(out) >= maxMergedNewsItems {
				return
			}
			key := activityNewsKey(it)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, it)
		}
	}
	appendList(primary)
	appendList(secondary)
	return sortActivityItems(out)
}

// isUpcomingActivityKind 表示演出 / 审批公示条目：保留未来场次，不受普通资讯最近一周窗口限制。
func isUpcomingActivityKind(kind string) bool {
	return kind == activityKindEvent || kind == activityKindNotice
}

func activityKindRank(kind string) int {
	switch kind {
	case activityKindEvent:
		return 0
	case activityKindNotice:
		return 1
	case activityKindEventNews:
		return 2
	default:
		return 3
	}
}

// sortActivityItems 将演出与审批公示排在普通资讯之前：演出按最近场次升序，审批公示紧随其后；普通资讯保持原顺序。
func sortActivityItems(items []ActivityItem) []ActivityItem {
	out := append([]ActivityItem(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := activityKindRank(out[i].Kind), activityKindRank(out[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if ri <= 1 {
			di := strings.TrimSpace(out[i].Date)
			if di == "" {
				di = strings.TrimSpace(out[i].EndDate)
			}
			dj := strings.TrimSpace(out[j].Date)
			if dj == "" {
				dj = strings.TrimSpace(out[j].EndDate)
			}
			if di != dj {
				return di < dj
			}
		}
		return false
	})
	return out
}

func activityReleaseKey(it ReleaseItem) string {
	if u := strings.ToLower(strings.TrimSpace(it.URL)); u != "" {
		return "url:" + u
	}
	if t := ActivityNameKey(it.Title); t != "" {
		return "title:" + t + "|" + strings.TrimSpace(it.Date)
	}
	return ""
}

func mergeActivityReleases(primary, secondary []ReleaseItem) []ReleaseItem {
	out := make([]ReleaseItem, 0, len(primary)+len(secondary))
	seen := map[string]bool{}
	appendList := func(items []ReleaseItem) {
		for _, it := range items {
			if len(out) >= maxMergedReleaseItems {
				return
			}
			key := activityReleaseKey(it)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, it)
		}
	}
	appendList(primary)
	appendList(secondary)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}

// activityEntryLocked 按规范化键查找缓存；直接键未命中时再按繁简折叠键扫描，
// 避免「周杰倫」与「周杰伦」在合并远端动态后各存一份。调用方需持有 s.mu。
func (s *Service) activityEntryLocked(name string) (string, *Activity) {
	key := normName(name)
	if key == "" {
		key = name
	}
	if a := s.activities[key]; a != nil {
		return key, a
	}
	fold := ActivityNameKey(name)
	if fold == "" {
		return key, nil
	}
	for k, a := range s.activities {
		if a != nil && ActivityNameKey(k) == fold {
			return k, a
		}
	}
	return key, nil
}

// CachedActivities 返回指定歌手中已经缓存在本机的动态（不触发网络请求），按更新时间从新到旧排序。
// 供 P2P 发布「动态」快照使用：只分享收藏/歌单相关歌手的缓存，不暴露其它随手查看过的歌手。
func (s *Service) CachedActivities(names []string) []Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	out := make([]Activity, 0, len(names))
	for _, raw := range names {
		name := CleanName(raw)
		if name == "" {
			continue
		}
		_, a := s.activityEntryLocked(name)
		if a == nil || (len(a.News) == 0 && len(a.Releases) == 0 && strings.TrimSpace(a.Avatar) == "") {
			continue
		}
		dedupeKey := ActivityNameKey(name)
		if dedupeKey == "" {
			dedupeKey = normName(name)
		}
		if seen[dedupeKey] {
			continue
		}
		seen[dedupeKey] = true
		cp := copyActivity(a)
		cp.Name = name
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ImportRemote 把其他在线节点分享的同名歌手动态合并进本机缓存并落盘，返回是否有变化。
// 若合并后仍处于 30 分钟有效期内，后续 Activity/Activities 会直接命中缓存，避免重复请求外部资讯源；
// 若远程数据已过期，只作为本机抓取失败时的兜底内容保留。
func (s *Service) ImportRemote(remotes []Activity) bool {
	if len(remotes) == 0 {
		return false
	}
	s.mu.Lock()
	changed := false
	for _, r := range remotes {
		name := CleanName(r.Name)
		if name == "" || (len(r.News) == 0 && len(r.Releases) == 0 && strings.TrimSpace(r.Avatar) == "") {
			continue
		}
		r.Name = name
		r.News = filterRecentNews(r.News, s.now())
		if r.News == nil {
			r.News = []ActivityItem{}
		}
		if r.Releases == nil {
			r.Releases = []ReleaseItem{}
		}
		key, old := s.activityEntryLocked(name)
		if old != nil {
			merged := mergeActivityData(*old, r)
			// 保留本机已有的歌手显示名（例如本机列表里的简体名），避免被远端繁体/异体写法覆盖。
			if strings.TrimSpace(old.Name) != "" {
				merged.Name = old.Name
			} else {
				merged.Name = name
			}
			if reflect.DeepEqual(*old, merged) {
				continue
			}
			s.activities[key] = &merged
		} else {
			cp := copyActivity(&r)
			cp.Name = name
			s.activities[key] = &cp
		}
		changed = true
	}
	if changed {
		s.saveActivityLocked()
	}
	s.mu.Unlock()
	return changed
}

const (
	defaultToutiaoNewsBase = "https://m.toutiao.com/search/"
	defaultNewsBase        = "https://news.so.com/ns"
	defaultEventBase       = "https://www.df962388.com"
	maxNewsItems           = 10
	maxReleaseItems        = 6
	maxSummaryRunes        = 220
	newsUserAgent          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	toutiaoMobileUA        = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Mobile Safari/537.36"
)

var (
	htmlTagRe        = regexp.MustCompile(`<[^>]*>`)
	errToutiaoVerify = errors.New("今日头条触发安全验证")
)

// 今日头条触发滑块验证后短暂暂停该源，避免继续并发请求扩大风控；期间直接走 360 兜底。
const toutiaoBlockDuration = 5 * time.Minute

func (s *Service) toutiaoInCooldown() bool {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	return s.now().Before(s.toutiaoBlockedUntil)
}

func (s *Service) blockToutiao() {
	s.newsMu.Lock()
	s.toutiaoBlockedUntil = s.now().Add(toutiaoBlockDuration)
	s.newsMu.Unlock()
}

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

	s.mu.Lock()
	key, cached := s.activityEntryLocked(name)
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
			if len(news) > 0 {
				// 普通资讯源失败但演出源成功：保留旧资讯并合并新抓到的演出条目。
				news = mergeActivityNews(old.News, news)
			} else {
				news = old.News
			}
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
	return s.ActivitiesEach(ctx, rawNames, refresh, concurrency, nil)
}

// ActivitiesEach 与 Activities 相同，但每完成一位歌手就通过 onResult 回调一次（按完成顺序），
// 供「动态」页按条流式更新；返回的切片仍按输入顺序排列。callback 在单个收集协程中串行调用，无需加锁。
func (s *Service) ActivitiesEach(ctx context.Context, rawNames []string, refresh bool, concurrency int, onResult func(index int, name string, a Activity)) []Activity {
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
	normalize := func(a *Activity, name string) {
		if a.Name == "" {
			a.Name = name
		}
		if a.News == nil {
			a.News = []ActivityItem{}
		}
		if a.Releases == nil {
			a.Releases = []ReleaseItem{}
		}
	}
	type activityResult struct {
		idx int
		act Activity
	}
	jobs := make(chan int, len(names))
	for i := range names {
		jobs <- i
	}
	close(jobs)
	results := make(chan activityResult, concurrency)
	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				a := s.Activity(ctx, names[i], refresh)
				normalize(&a, names[i])
				results <- activityResult{idx: i, act: a}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()
	for r := range results {
		out[r.idx] = r.act
		if onResult != nil {
			onResult(r.idx, names[r.idx], r.act)
		}
	}
	for i := range out {
		if out[i].Name == "" {
			normalize(&out[i], names[i])
		}
	}
	return out
}

// StaleActivityNames 返回需要重新抓取的歌手：没有缓存、标记过期（UpdatedAt<=0）或超过缓存有效期。
// 已命中的远端节点动态只要仍在有效期内就不会出现在结果里，从而直接复用、减少外部抓取。
func (s *Service) StaleActivityNames(rawNames []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	out := make([]string, 0, len(rawNames))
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
		_, cached := s.activityEntryLocked(name)
		if cached == nil {
			out = append(out, name)
			continue
		}
		ttl := s.activityTTL
		if cached.Partial {
			ttl = s.activityPartialTTL
		}
		if cached.UpdatedAt <= 0 || s.now().Sub(time.Unix(cached.UpdatedAt, 0)) >= ttl {
			out = append(out, name)
		}
	}
	return out
}

// pruneActivitiesLocked 清理过期的动态缓存，只保留短期内容；调用方需持有 s.mu。
func (s *Service) pruneActivitiesLocked(now time.Time) bool {
	cutoff := now.Add(-activityLocalRetention)
	removed := false
	for key, act := range s.activities {
		if act == nil || act.UpdatedAt <= 0 || time.Unix(act.UpdatedAt, 0).Before(cutoff) {
			delete(s.activities, key)
			removed = true
		}
	}
	return removed
}

func (s *Service) saveActivityLocked() {
	s.pruneActivitiesLocked(s.now())
	b, err := json.MarshalIndent(storedActivityFile{Version: activityCacheVersion, Activities: s.activities}, "", "  ")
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
	var (
		eventItems []ActivityItem
		eventErr   error
		evWG       sync.WaitGroup
	)
	if strings.TrimSpace(s.eventBase) != "" {
		evWG.Add(1)
		go func() {
			defer evWG.Done()
			eventItems, eventErr = s.fetchEventNews(ctx, name)
		}()
	}
	general, generalErr := s.fetchGeneralNews(ctx, name)
	evWG.Wait()
	if eventErr != nil {
		s.logf("[artist] 演出资讯 %s 获取失败: %v", name, eventErr)
	}
	eventItems = filterActivityItemsForArtist(name, eventItems)
	if generalErr != nil {
		// 普通资讯源全部失败时仍返回已抓到的演出条目，便于上层与旧缓存合并保留演出信息。
		eventOnly := sortActivityItems(filterRecentNews(eventItems, s.now()))
		if len(eventOnly) == 0 {
			return nil, generalErr
		}
		return eventOnly, generalErr
	}
	combined := append(eventItems, general...)
	return sortActivityItems(filterRecentNews(combined, s.now())), nil
}

// fetchGeneralNews 获取普通资讯：优先今日头条公开搜索页，抓取失败或没有近期相关结果时回退 360 资讯。
func (s *Service) fetchGeneralNews(ctx context.Context, name string) ([]ActivityItem, error) {
	var toutiaoErr error
	toutiaoOK := false
	if base := strings.TrimSpace(s.toutiaoNewsBase); base != "" && !s.toutiaoInCooldown() {
		items, err := s.fetchToutiaoNews(ctx, name)
		if err != nil {
			toutiaoErr = err
			if errors.Is(err, errToutiaoVerify) {
				s.blockToutiao()
				s.logf("[artist] 今日头条搜索触发安全验证，暂停今日头条源 %s，期间改用360资讯兜底", toutiaoBlockDuration)
			} else {
				s.logf("[artist] 今日头条搜索 %s 失败，改用360资讯兜底: %v", name, err)
			}
		} else {
			toutiaoOK = true
			if filtered := filterNewsForArtist(name, items); len(filtered) > 0 {
				return filtered, nil
			}
		}
	}
	items360, err360 := s.fetch360News(ctx, name)
	if err360 == nil {
		return filterNewsForArtist(name, items360), nil
	}
	if toutiaoOK {
		// 今日头条已成功响应，只是没有符合最近一周窗口的结果；兜底源失败时不标记为部分失败。
		return []ActivityItem{}, nil
	}
	if toutiaoErr != nil {
		return nil, fmt.Errorf("今日头条: %v; 360资讯: %v", toutiaoErr, err360)
	}
	return nil, fmt.Errorf("360资讯: %v", err360)
}

// newsQuery 返回资讯搜索关键词。两字中文姓名重名极多（例如“李昊”同时对应歌手、足球门将和企业家），
// 追加“歌手”让搜索倾向音乐/娱乐领域；三字及以上或外文名保持原样，避免缩小召回范围。
func newsQuery(name string) string {
	if hasCJK(name) {
		return name + " 歌手"
	}
	if isSingleLatinToken(name) {
		return name + " 音乐"
	}
	return name
}

func isShortHanName(name string) bool {
	n := 0
	for _, r := range name {
		if !unicode.Is(unicode.Han, r) {
			return false
		}
		n++
	}
	return n == 2
}

// 同名人物 / 分词误匹配的资讯需要排除：命中其他行业或普通人生活语境词，且没有任何音乐/娱乐语境时丢弃。
// 英文常见单词歌手名（如 Beyond）额外要求必须有娱乐语境，避免匹配到汽车型号、游戏名等英文词组。
var (
	entertainmentContextTerms = []string{
		"歌手", "歌曲", "新歌", "单曲", "专辑", "唱片", "演唱会", "巡演", "音乐会", "音乐节", "音乐", "乐队", "主唱",
		"演唱", "献唱", "翻唱", "合唱", "歌词", "作曲", "作词", "编曲", "旋律", "MV", "舞台", "出道", "粉丝", "歌迷",
		"偶像", "男团", "女团", "练习生", "经纪", "工作室", "演员", "电影", "电视剧", "网剧", "影视", "主演", "出演",
		"参演", "演技", "角色", "荧幕", "银幕", "票房", "上映", "首映", "定档", "预告", "剧集", "综艺", "节目", "导演",
		"编剧", "红毯", "颁奖", "热搜", "娱乐", "明星", "剧组", "杀青", "开播", "乐坛", "歌坛", "金曲", "摇滚", "民谣",
		"说唱", "嘻哈", "爵士", "古典", "配乐", "原声", "OST", "制作人", "EP", "乐迷", "影迷", "成员", "吉他手", "贝斯手",
		"鼓手", "键盘手", "表演", "演出", "复出", "重组", "合体", "缅怀", "纪念", "遗作", "忌日", "冥诞", "亮相", "现身",
		"造型", "穿搭", "代言", "时尚", "写真", "海报",
	}
	// strongEntertainmentTerms 是更明确的音乐 / 影视演艺语境词，用于单个英文名和强冲突场景的判定，
	// 避免「创新工作室」「婚纱造型」这类泛用词被当成娱乐语境。
	strongEntertainmentTerms = []string{
		"歌手", "歌曲", "新歌", "单曲", "专辑", "唱片", "演唱会", "巡演", "音乐会", "音乐节", "音乐", "乐队", "主唱",
		"演唱", "献唱", "翻唱", "合唱", "歌词", "作曲", "作词", "编曲", "旋律", "出道", "歌迷", "乐迷",
		"男团", "女团", "练习生", "演员", "电影", "电视剧", "主演", "出演", "参演", "演技", "票房", "上映", "首映",
		"定档", "剧集", "综艺", "导演", "编剧", "乐坛", "歌坛", "金曲", "摇滚", "民谣", "说唱", "嘻哈", "爵士",
		"配乐", "原声", "OST", "制作人", "吉他手", "贝斯手", "鼓手", "键盘手", "复出", "重组", "合体", "MV", "EP",
	}
	// strongConflictTerms 指向其他作品/节目中的明显同名人物，或明显无关的软文主题（如水果种植、美食推广）；
	// 命中且没有明确音乐/演艺语境时直接丢弃。
	strongConflictTerms = []string{
		"恋综", "恋爱综艺", "相亲节目", "婚恋节目", "女神配对计划", "配对成功", "成功配对",
		"百香果", "杨桃", "水果", "果园", "果农", "种植", "采摘", "亩产", "农产品", "特产", "美食",
	}
	otherDomainConflictTerms = []string{
		"足球", "篮球", "排球", "网球", "乒乓", "球员", "门将", "前锋", "中场", "后卫", "主教练", "教练", "球队", "俱乐部",
		"中超", "中甲", "中乙", "亚冠", "世界杯", "亚洲杯", "NBA", "CBA", "联赛", "赛季", "转会", "进球", "点球", "留洋",
		"赛场", "比分", "绝杀", "首发", "替补", "国足", "国奥", "国安", "申花", "海港",
		"董事长", "集团", "公司", "企业", "党委", "书记", "市长", "省长", "主席", "部长", "主任", "委员", "政府", "管委会",
		"会见", "座谈", "调研", "会议", "公示", "任命", "教授", "院士", "研究院", "大学", "医院", "医生", "股市", "股票",
		"基金", "证券", "银行", "上市", "A股", "港股", "美股", "总裁", "CEO", "总经理",
		"融资", "投资", "天使轮", "估值", "创业", "创始人", "营收", "净利", "市值", "股价", "股东", "控股", "子公司",
		"分公司", "总部", "工厂", "产业", "制造业", "供应链", "销量", "市场份额", "科技", "有限公司", "品牌", "产品",
		"汽车", "车型", "SUV", "轿车", "电动车", "新能源", "车企", "丰田", "本田", "日产", "大众", "宝马", "奔驰", "特斯拉",
		"比亚迪", "轮胎", "发动机", "驾驶", "车主", "试驾", "座舱", "游戏", "Steam", "玩家", "电竞", "显卡", "芯片",
		"处理器", "手机", "平板", "电脑", "人工智能", "大模型", "机器人", "软件",
		"ETC", "RSU", "OBU", "路侧单元", "收费站", "标定", "定位功能", "卫星定位", "射频", "天线", "传感器", "雷达",
		"车联网", "物联网", "无线通信", "测绘", "定位精度", "算法", "信号处理", "电子收费", "通信技术",
		"百香果", "杨桃", "水果", "果园", "果农", "种植", "采摘", "亩产", "农产品", "农业", "特产", "美食",
		"父亲", "母亲", "女儿", "儿子", "爸爸", "妈妈", "老爹", "老人", "百岁", "父女", "父子", "村民", "居民", "市民",
		"群众", "患者", "老师", "教师", "学生", "同学", "丈夫", "妻子", "家庭", "警方", "公安", "法院", "判决", "案件",
	}
)

// 常见繁体字到简体字的折叠表，用于「黃霑 / 黄沾」「鄧紫棋 / 邓紫棋」这类简繁混用的歌手名匹配。
const (
	tradNameChars = "門這個們時會為與來見聽還麼樣過現開關無電聲樂團對後從車長風飛機書畫區醫藥師學國親愛夢頭臉髮發臺臺灣島東廣慶場館廳樓閣問間陰陽雲龍鳳鳥魚馬輪轉運連遠邊達進選遺郵鄉鄰鄭鄧張劉陳楊黃羅蕭謝蘇吳許趙孫葉鍾譚韋於餘歐齊傑華榮豔艷嬌嫻詠憶蓮呂麗費賢傳葦樺萬強嶽動兒倫靜瑋亞盧禮瑩懸綺貞鋒軒駒貫紅鈞樹韓偉銘輝濤鵬凱澤剛曉穎儀霑"
	simNameChars  = "门这个们时会为与来见听还么样过现开关无电声乐团对后从车长风飞机书画区医药师学国亲爱梦头脸发发台台湾岛东广庆场馆厅楼阁问间阴阳云龙风鸟鱼马轮转运连远边达进选遗邮乡邻郑邓张刘陈杨黄罗萧谢苏吴许赵孙叶钟谭韦于余欧齐杰华荣艳艳娇娴咏忆莲吕丽费贤传苇桦万强岳动儿伦静玮亚卢礼莹悬绮贞锋轩驹贯红钧树韩伟铭辉涛鹏凯泽刚晓颖仪沾"
)

func foldName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if x, ok := tradToSimp[r]; ok {
			r = x
		}
		b.WriteRune(r)
	}
	return b.String()
}

var tradToSimp = func() map[rune]rune {
	t := []rune(tradNameChars)
	s := []rune(simNameChars)
	if len(t) != len(s) {
		panic("artist: 简繁字表长度不一致")
	}
	m := make(map[rune]rune, len(t))
	for i := range t {
		m[t[i]] = s[i]
	}
	return m
}()

func isLatinScriptName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	hasLetter := false
	for _, r := range name {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return false
		}
		if unicode.IsLetter(r) {
			hasLetter = true
		}
	}
	return hasLetter
}

// isSingleLatinToken 判断是否为单个英文单词式的歌手名（如 Beyond、Adele、Pink）。
// 这类名字常与普通英文词组撞车（Beyond Zero、Beyond Power、Beyond the Walls），需要更严格的语境过滤。
func isSingleLatinToken(name string) bool {
	if !isLatinScriptName(name) {
		return false
	}
	tokens := 0
	inToken := false
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inToken {
				tokens++
				inToken = true
			}
		} else {
			inToken = false
		}
	}
	return tokens == 1
}

func isLatinWordRune(r rune) bool {
	return unicode.Is(unicode.Latin, r) || unicode.IsDigit(r)
}

// containsLatinPhrase 按完整单词/词组匹配英文名，避免 Beyond 命中 BeyondPower 这类粘连词。
func containsLatinPhrase(text, phrase string) bool {
	hay := strings.ToLower(text)
	needle := strings.ToLower(strings.TrimSpace(phrase))
	if needle == "" {
		return false
	}
	from := 0
	for {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(needle)
		leftOK := true
		if i > 0 {
			r, _ := utf8.DecodeLastRuneInString(hay[:i])
			leftOK = !isLatinWordRune(r)
		}
		rightOK := true
		if end < len(hay) {
			r, _ := utf8.DecodeRuneInString(hay[end:])
			rightOK = !isLatinWordRune(r)
		}
		if leftOK && rightOK {
			return true
		}
		from = i + 1
	}
}

// specialTextMentionsArtist 用于演出 / 演出资讯：名称含拉丁字母时同样要求词边界，避免「小V」命中「小VIP」。
func specialTextMentionsArtist(text, name, key string) bool {
	needle := strings.ToLower(foldName(name))
	if needle == "" {
		return false
	}
	if strings.IndexFunc(needle, isLatinWordRune) < 0 {
		return key != "" && strings.Contains(normName(foldName(text)), key)
	}
	hay := strings.ToLower(foldName(text))
	for from := 0; from < len(hay); {
		pos := strings.Index(hay[from:], needle)
		if pos < 0 {
			return false
		}
		pos += from
		leftOK := true
		if pos > 0 {
			r, _ := utf8.DecodeLastRuneInString(hay[:pos])
			leftOK = !isLatinWordRune(r)
		}
		end := pos + len(needle)
		rightOK := true
		if end < len(hay) {
			r, _ := utf8.DecodeRuneInString(hay[end:])
			rightOK = !isLatinWordRune(r)
		}
		if leftOK && rightOK {
			return true
		}
		from = pos + 1
	}
	return false
}

func newsTextMentionsArtist(text, name, key string) bool {
	if isLatinScriptName(name) {
		return containsLatinPhrase(text, name)
	}
	return key != "" && strings.Contains(normName(foldName(text)), key)
}

// filterRecentNews 只保留当天及最近一周的资讯；演出与审批公示保留今天及未来场次；
// 无法识别发布时间或缺失时间的普通资讯直接丢弃。
func filterRecentNews(items []ActivityItem, now time.Time) []ActivityItem {
	out := make([]ActivityItem, 0, len(items))
	local := now.In(newsCST)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, newsCST)
	cutoff := today.AddDate(0, 0, -(activityNewsMaxAgeDays - 1))
	maxTime := now.Add(24 * time.Hour)
	for _, it := range items {
		if isUpcomingActivityKind(it.Kind) {
			endRaw := strings.TrimSpace(it.EndDate)
			if endRaw == "" {
				endRaw = strings.TrimSpace(it.Date)
			}
			if endRaw == "" {
				if m := regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})`).FindStringSubmatch(strings.TrimSpace(it.Time)); m != nil {
					endRaw = m[1]
				}
			}
			end, err := time.ParseInLocation("2006-01-02", endRaw, newsCST)
			if err != nil || end.Before(today) {
				continue
			}
			out = append(out, it)
			continue
		}
		t, ok := parseNewsTime(it.Time, now)
		if !ok {
			if strings.TrimSpace(it.Date) != "" {
				t, ok = parseNewsTime(it.Date, now)
			}
		}
		if !ok {
			continue
		}
		if t.Before(cutoff) || t.After(maxTime) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// filterActivityItemsForArtist 对普通资讯使用完整的相关性过滤；演出 / 审批 / 演出资讯只要求确实提到该歌手。
func filterActivityItemsForArtist(name string, items []ActivityItem) []ActivityItem {
	var special, normal []ActivityItem
	for _, it := range items {
		switch it.Kind {
		case activityKindEvent, activityKindNotice, activityKindEventNews:
			special = append(special, it)
		default:
			normal = append(normal, it)
		}
	}
	filteredSpecial := make([]ActivityItem, 0, len(special))
	key := ActivityNameKey(name)
	for _, it := range special {
		if specialTextMentionsArtist(it.Title+" "+it.Summary, name, key) {
			filteredSpecial = append(filteredSpecial, it)
		}
	}
	normal = filterNewsForArtist(name, normal)
	return append(filteredSpecial, normal...)
}

func parseNewsTime(raw string, now time.Time) (time.Time, bool) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\u3000", " "))
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "发布于"))
	if raw == "" {
		return time.Time{}, false
	}
	local := now.In(newsCST)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, newsCST)

	if strings.Contains(raw, "刚刚") {
		return local, true
	}
	if m := newsAgoRe.FindStringSubmatch(raw); m != nil {
		v, err := strconv.Atoi(m[1])
		if err != nil {
			return time.Time{}, false
		}
		switch m[2] {
		case "秒":
			return now.Add(-time.Duration(v) * time.Second), true
		case "分钟":
			return now.Add(-time.Duration(v) * time.Minute), true
		case "小时":
			return now.Add(-time.Duration(v) * time.Hour), true
		case "天":
			return today.AddDate(0, 0, -v), true
		case "周", "星期":
			return today.AddDate(0, 0, -7*v), true
		}
	}
	if m := newsDayWordRe.FindStringSubmatch(raw); m != nil {
		offset := 0
		switch m[1] {
		case "昨天", "昨日":
			offset = 1
		case "前天":
			offset = 2
		}
		h, min := 0, 0
		if m[2] != "" {
			h, _ = strconv.Atoi(m[2])
			min, _ = strconv.Atoi(m[3])
		}
		return today.AddDate(0, 0, -offset).Add(time.Duration(h)*time.Hour + time.Duration(min)*time.Minute), true
	}
	if m := newsYMDRe.FindStringSubmatch(raw); m != nil {
		year, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		h, min, sec := 0, 0, 0
		if m[4] != "" {
			h, _ = strconv.Atoi(m[4])
			min, _ = strconv.Atoi(m[5])
			if m[6] != "" {
				sec, _ = strconv.Atoi(m[6])
			}
		}
		t := time.Date(year, time.Month(month), day, h, min, sec, 0, newsCST)
		if t.Month() != time.Month(month) || t.Day() != day {
			return time.Time{}, false
		}
		return t, true
	}
	monthDay := func(mon, day int, h, min int) (time.Time, bool) {
		if mon < 1 || mon > 12 || day < 1 || day > 31 {
			return time.Time{}, false
		}
		t := time.Date(today.Year(), time.Month(mon), day, h, min, 0, 0, newsCST)
		if t.Month() != time.Month(mon) || t.Day() != day {
			return time.Time{}, false
		}
		// 只有月日没有年份：若日期晚于今天，视为去年同日（例如年初搜到 12 月的旧闻）。
		tDate := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, newsCST)
		if tDate.After(today) {
			t = time.Date(today.Year()-1, time.Month(mon), day, h, min, 0, 0, newsCST)
		}
		return t, true
	}
	if m := newsMonthDayRe.FindStringSubmatch(raw); m != nil {
		mon, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		h, min := 0, 0
		if m[3] != "" {
			h, _ = strconv.Atoi(m[3])
			min, _ = strconv.Atoi(m[4])
		}
		return monthDay(mon, day, h, min)
	}
	if m := newsSlashMonthDayRe.FindStringSubmatch(raw); m != nil {
		mon, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		h, min := 0, 0
		if m[3] != "" {
			h, _ = strconv.Atoi(m[3])
			min, _ = strconv.Atoi(m[4])
		}
		return monthDay(mon, day, h, min)
	}
	return time.Time{}, false
}

// filterNewsForArtist 只保留确实提到该歌手、且不是明显属于其他行业/普通同名人物或搜索分词误匹配的资讯。
func filterNewsForArtist(name string, items []ActivityItem) []ActivityItem {
	out := make([]ActivityItem, 0, len(items))
	key := normName(foldName(name))
	if key == "" {
		return out
	}
	singleLatin := isSingleLatinToken(name)
	for _, it := range items {
		if !newsTextMentionsArtist(it.Title, name, key) && !newsTextMentionsArtist(it.Summary, name, key) {
			continue
		}
		corpus := it.Title + " " + it.Summary
		hasEntertainment := containsAnyTerm(corpus, entertainmentContextTerms)
		hasStrongEntertainment := containsAnyTerm(corpus, strongEntertainmentTerms)
		if singleLatin && !hasStrongEntertainment {
			// 单个英文单词名必须出现明确的音乐/演艺语境，过滤 ETC 的 DOA 定位、汽车型号、游戏名、商业品牌等英文词组。
			continue
		}
		if containsAnyTerm(corpus, strongConflictTerms) && !hasStrongEntertainment {
			// 类似恋综 / 相亲节目里同名演员，没有明确音乐演艺语境时丢弃。
			continue
		}
		if containsAnyTerm(corpus, otherDomainConflictTerms) && !hasEntertainment {
			continue
		}
		out = append(out, it)
	}
	return out
}

func containsAnyTerm(text string, terms []string) bool {
	lower := strings.ToLower(text)
	for _, term := range terms {
		if strings.Contains(lower, strings.ToLower(term)) {
			return true
		}
	}
	return false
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
	q.Set("q", newsQuery(name))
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

func (s *Service) fetchToutiaoNews(ctx context.Context, name string) ([]ActivityItem, error) {
	base := strings.TrimRight(strings.TrimSpace(s.toutiaoNewsBase), "/")
	if base == "" {
		return nil, errors.New("未配置今日头条搜索地址")
	}
	q := url.Values{}
	q.Set("keyword", newsQuery(name))
	q.Set("pd", "information")
	rawURL := base + "/?" + q.Encode()
	body, err := s.getHTML(ctx, rawURL, map[string]string{
		"User-Agent":      toutiaoMobileUA,
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"Referer":         "https://m.toutiao.com/",
	}, 6*time.Second)
	if err != nil {
		return nil, err
	}
	return parseToutiaoNewsHTML(string(body))
}

type toutiaoCardEnvelope struct {
	Data map[string]any `json:"data"`
}

// parseToutiaoNewsHTML 解析今日头条搜索页（pd=information）服务端返回的卡片数据。
// 每条结果放在 <script data-druid-card-data-id="..." type="application/json"> 的 JSON 中。
func parseToutiaoNewsHTML(page string) ([]ActivityItem, error) {
	if strings.Contains(page, `"challenge_code"`) || strings.Contains(page, "window.isCheating=1") || strings.Contains(page, "滑块验证") {
		return nil, errToutiaoVerify
	}
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return nil, err
	}
	var items []ActivityItem
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "script") {
			switch {
			case attrVal(n, "data-druid-card-data-id") != "":
				if it, ok := parseToutiaoCard(rawScriptText(n)); ok {
					items = appendUniqueActivity(items, it)
				}
			case attrVal(n, "data-for") == "ala-data":
				if it, ok := parseToutiaoAlaData(rawScriptText(n)); ok {
					items = appendUniqueActivity(items, it)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(items) > maxNewsItems {
		items = items[:maxNewsItems]
	}
	if len(items) == 0 {
		if strings.Contains(page, "没有找到") || strings.Contains(page, "暂无相关") || strings.Contains(page, "未找到相关") {
			return []ActivityItem{}, nil
		}
		return nil, errors.New("今日头条页面未解析到结果")
	}
	return items, nil
}

func rawScriptText(n *xhtml.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

func parseToutiaoCard(raw string) (ActivityItem, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ActivityItem{}, false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var env toutiaoCardEnvelope
	if err := dec.Decode(&env); err != nil || env.Data == nil {
		return ActivityItem{}, false
	}
	return toutiaoItemFromData(env.Data)
}

// parseToutiaoAlaData 解析移动版搜索页内嵌的 window.T...call(...,{ data: {...} }) 结果数据。
func parseToutiaoAlaData(raw string) (ActivityItem, bool) {
	idx := strings.Index(raw, "data:")
	if idx < 0 {
		return ActivityItem{}, false
	}
	rest := strings.TrimSpace(raw[idx+len("data:"):])
	if !strings.HasPrefix(rest, "{") {
		return ActivityItem{}, false
	}
	dec := json.NewDecoder(strings.NewReader(rest))
	dec.UseNumber()
	var d map[string]any
	if err := dec.Decode(&d); err != nil || d == nil {
		return ActivityItem{}, false
	}
	return toutiaoItemFromData(d)
}

func toutiaoItemFromData(d map[string]any) (ActivityItem, bool) {
	tpl := strings.TrimSpace(jsonAnyString(d["template_key"]))
	switch tpl {
	case "SearchBar", "SearchFilter", "BottomBar":
		return ActivityItem{}, false
	}
	title := truncateRunes(stripInline(jsonAnyString(d["title"])), 160)
	if title == "" {
		return ActivityItem{}, false
	}
	published := toutiaoPublishTime(d)
	if published == "" {
		// 没有发布时间的多为百科 / 账号卡片，不属于近期资讯。
		return ActivityItem{}, false
	}
	link := toutiaoCardLink(d)
	if link == "" {
		return ActivityItem{}, false
	}
	source := cleanText(jsonAnyString(d["media_name"]))
	if source == "" {
		source = cleanText(jsonAnyString(d["source"]))
	}
	if source == "" {
		source = "今日头条"
	}
	summary := truncateRunes(stripInline(jsonAnyString(d["abstract"])), maxSummaryRunes)
	return ActivityItem{
		Title:   title,
		URL:     link,
		Source:  truncateRunes(source, 30),
		Time:    truncateRunes(published, 30),
		Summary: cleanText(summary),
	}, true
}

func jsonAnyString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func toutiaoPublishTime(d map[string]any) string {
	if dt := cleanText(jsonAnyString(d["datetime"])); dt != "" {
		return dt
	}
	for _, key := range []string{"publish_time", "display_time", "create_time", "behot_time"} {
		raw := jsonAnyString(d[key])
		if raw == "" {
			continue
		}
		sec, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || sec <= 0 {
			continue
		}
		if sec > 1e12 {
			sec /= 1000
		}
		return time.Unix(sec, 0).In(newsCST).Format("2006-01-02 15:04:05")
	}
	return ""
}

func toutiaoCardLink(d map[string]any) string {
	for _, key := range []string{"article_url", "share_url", "seo_url", "open_url", "source_url", "url"} {
		raw := jsonAnyString(d[key])
		if raw == "" {
			continue
		}
		if link := toutiaoCleanLink(raw); link != "" {
			return link
		}
	}
	gid := jsonAnyString(d["group_id"])
	if gid == "" {
		gid = jsonAnyString(d["item_id"])
	}
	if gid != "" {
		return "https://www.toutiao.com/group/" + url.PathEscape(gid) + "/"
	}
	return ""
}

// toutiaoCleanLink 清理今日头条跳转链接：拒绝 sslocal，展开 zlink 中的真实 h5_url。
func toutiaoCleanLink(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(strings.ToLower(raw), "sslocal://") || strings.HasPrefix(strings.ToLower(raw), "snssdk") {
		return ""
	}
	if u, err := url.Parse(raw); err == nil {
		if strings.Contains(strings.ToLower(u.Host), "zlink.toutiao.com") {
			if h5 := strings.TrimSpace(u.Query().Get("h5_url")); h5 != "" {
				raw = h5
			} else {
				return ""
			}
		}
	}
	if link, err := resolveExternalURL(raw, "https://www.toutiao.com/"); err == nil {
		return link
	}
	return ""
}

// ---------- 演出资讯（东方演出网聚合：演出排期、审批公示、演出相关资讯） ----------

func (s *Service) fetchEventNews(ctx context.Context, name string) ([]ActivityItem, error) {
	base := strings.TrimRight(strings.TrimSpace(s.eventBase), "/")
	if base == "" || strings.TrimSpace(name) == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("q", name)
	rawURL := base + "/search?" + q.Encode()
	body, err := s.getHTML(ctx, rawURL, map[string]string{
		"User-Agent":      newsUserAgent,
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "zh-CN,zh;q=0.9",
		"Referer":         base + "/",
	}, 7*time.Second)
	if err != nil {
		return nil, err
	}
	return parseEventSearchHTML(string(body), base), nil
}

// parseEventSearchHTML 提取东方演出网搜索结果页中「近期相关演出」「最新审批公示动态」「相关资讯」三个区块。
func parseEventSearchHTML(page, baseURL string) []ActivityItem {
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	var items []ActivityItem
	if sec := findNodeByID(doc, "search-projects"); sec != nil {
		for _, art := range findAllNodes(sec, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "article") && nodeHasClass(n, "sd-show")
		}) {
			if it, ok := extractShowItem(art, baseURL); ok {
				items = appendUniqueActivity(items, it)
			}
		}
	}
	if sec := findNodeByID(doc, "search-upcoming-notices"); sec != nil {
		for _, art := range findAllNodes(sec, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "article")
		}) {
			if it, ok := extractNoticeItem(art, baseURL); ok {
				items = appendUniqueActivity(items, it)
			}
		}
	}
	if sec := findNodeByID(doc, "search-articles"); sec != nil {
		for _, art := range findAllNodes(sec, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "article") && nodeHasClass(n, "sd-news")
		}) {
			if it, ok := extractEventNewsItem(art, baseURL); ok {
				items = appendUniqueActivity(items, it)
			}
		}
	}
	if len(items) > 20 {
		items = items[:20]
	}
	return items
}

func extractShowItem(art *xhtml.Node, baseURL string) (ActivityItem, bool) {
	h3 := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "h3")
	})
	a := findFirstNode(h3, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "a") && attrVal(n, "href") != ""
	})
	if a == nil {
		return ActivityItem{}, false
	}
	title := cleanText(nodeText(a))
	link, err := resolveExternalURL(attrVal(a, "href"), baseURL)
	if title == "" || err != nil {
		return ActivityItem{}, false
	}
	date, endDate := "", ""
	if tm := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "time")
	}); tm != nil {
		raw := strings.TrimSpace(attrVal(tm, "datetime")) + " " + nodeText(tm)
		date, endDate = parseDateRange(raw)
	}
	if date == "" {
		return ActivityItem{}, false
	}
	city := nodeText(findFirstNode(art, func(n *xhtml.Node) bool { return nodeHasClass(n, "sd-city") }))
	state := nodeText(findFirstNode(art, func(n *xhtml.Node) bool { return nodeHasClass(n, "sd-state") }))
	venue := nodeText(findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "p") && nodeHasClass(n, "sd-place")
	}))
	price := nodeText(findFirstNode(art, func(n *xhtml.Node) bool { return nodeHasClass(n, "sd-price") }))

	var meta []string
	if s := formatDateRange(date, endDate); s != "" {
		meta = append(meta, s)
	}
	if city != "" {
		meta = append(meta, city)
	}
	if state != "" {
		meta = append(meta, state)
	}
	var sum []string
	if venue != "" {
		sum = append(sum, "场馆："+venue)
	}
	if price != "" {
		sum = append(sum, "票价："+price)
	}
	return ActivityItem{
		Title:   truncateRunes(title, 120),
		URL:     link,
		Source:  "东方演出网",
		Time:    strings.Join(meta, " · "),
		Summary: strings.Join(sum, " · "),
		Kind:    activityKindEvent,
		Date:    date,
		EndDate: endDate,
	}, true
}

func extractNoticeItem(art *xhtml.Node, baseURL string) (ActivityItem, bool) {
	h3 := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "h3")
	})
	a := findFirstNode(h3, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "a") && attrVal(n, "href") != ""
	})
	if a == nil {
		return ActivityItem{}, false
	}
	title := cleanText(nodeText(a))
	link, err := resolveExternalURL(attrVal(a, "href"), baseURL)
	if title == "" || err != nil {
		return ActivityItem{}, false
	}
	status, city, dateText := "", "", ""
	for _, span := range findAllNodes(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "span")
	}) {
		t := nodeText(span)
		if t == "" {
			continue
		}
		if strings.Contains(t, "批文") {
			status = t
		} else if strings.Contains(t, "拟演") {
			dateText = t
		} else if d, _ := parseDateRange(t); d != "" {
			dateText = t
		} else if city == "" && utf8.RuneCountInString(t) <= 12 && !strings.Contains(t, "查看") {
			city = t
		}
	}
	date, endDate := parseDateRange(dateText)
	if date == "" {
		date, endDate = parseDateRange(nodeText(art))
	}
	if date == "" {
		return ActivityItem{}, false
	}
	if status == "" {
		status = "批文已公示"
	}
	venue := ""
	if p := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "p")
	}); p != nil {
		venue = nodeText(p)
	}
	var meta []string
	meta = append(meta, status)
	if city != "" {
		meta = append(meta, city)
	}
	if dateText != "" {
		meta = append(meta, dateText)
	} else {
		meta = append(meta, "拟演 "+formatDateRange(date, endDate))
	}
	summary := ""
	if venue != "" {
		summary = "场馆：" + venue
	}
	return ActivityItem{
		Title:   truncateRunes(title, 120),
		URL:     link,
		Source:  "东方演出网",
		Time:    strings.Join(meta, " · "),
		Summary: summary,
		Kind:    activityKindNotice,
		Date:    date,
		EndDate: endDate,
	}, true
}

func extractEventNewsItem(art *xhtml.Node, baseURL string) (ActivityItem, bool) {
	h3 := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "h3")
	})
	a := findFirstNode(h3, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "a") && attrVal(n, "href") != ""
	})
	if a == nil {
		return ActivityItem{}, false
	}
	title := cleanText(nodeText(a))
	link, err := resolveExternalURL(attrVal(a, "href"), baseURL)
	if title == "" || err != nil {
		return ActivityItem{}, false
	}
	metaText := nodeText(art)
	date := ""
	if m := regexp.MustCompile(`发布\s*(\d{4}-\d{2}-\d{2})`).FindStringSubmatch(metaText); m != nil {
		date = m[1]
	} else if m := regexp.MustCompile(`更新于\s*(\d{4}-\d{2}-\d{2})`).FindStringSubmatch(metaText); m != nil {
		date = m[1]
	} else if tm := findFirstNode(art, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "time")
	}); tm != nil {
		date, _ = parseDateRange(attrVal(tm, "datetime"))
	}
	if date == "" {
		return ActivityItem{}, false
	}
	return ActivityItem{
		Title:  truncateRunes(title, 120),
		URL:    link,
		Source: "东方演出网",
		Time:   date,
		Kind:   activityKindEventNews,
		Date:   date,
	}, true
}

func parseDateRange(raw string) (string, string) {
	re := regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	found := re.FindAllString(raw, -1)
	if len(found) == 0 {
		return "", ""
	}
	valid := make([]string, 0, len(found))
	for _, d := range found {
		if _, err := time.ParseInLocation("2006-01-02", d, newsCST); err == nil {
			valid = append(valid, d)
		}
	}
	if len(valid) == 0 {
		return "", ""
	}
	start := valid[0]
	end := ""
	if len(valid) > 1 && valid[len(valid)-1] != start {
		end = valid[len(valid)-1]
	}
	return start, end
}

func formatDateRange(date, endDate string) string {
	if date == "" {
		return ""
	}
	if endDate != "" && endDate != date {
		return date + " ~ " + endDate
	}
	return date
}

func findNodeByID(root *xhtml.Node, id string) *xhtml.Node {
	return findFirstNode(root, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && attrVal(n, "id") == id
	})
}

func findAllNodes(root *xhtml.Node, match func(*xhtml.Node) bool) []*xhtml.Node {
	var out []*xhtml.Node
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if match(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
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
// 注意：2001 年之前的毫秒时间戳小于 1e12（例如 2000 年是 9.5e11 左右），
// 不能用 1e12 判断秒/毫秒，否则会被多乘 1000 变成 32217 年这类异常日期。
func releaseDate(ts int64) string {
	if ts <= 0 {
		return ""
	}
	if ts < 1e11 {
		ts *= 1000
	}
	t := time.UnixMilli(ts).In(newsCST)
	if t.Year() < 1900 || t.Year() > 2100 {
		return ""
	}
	return t.Format("2006-01-02")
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
	if root == nil {
		return ""
	}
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
