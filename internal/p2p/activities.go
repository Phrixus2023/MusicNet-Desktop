package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"musicnet/internal/hostcore/yaochunk"

	"musicnet/internal/artist"
)

// 动态互通：每个节点把自己的「动态」缓存（仅收藏歌曲 / 我的列表 / 收藏歌单涉及的歌手中已缓存的条目）
// 发布为一份 gzip(JSON) 快照，DHT 指针键为 musicnet:activities:<nodeID>。
// 其他在线节点读取快照后按歌手名合并：命中的远程数据在 30 分钟有效期内可直接复用，
// 省去重复请求外部资讯源的时间；较旧或不同的条目会与本机条目合并（按链接/标题去重），内容更全。
const (
	activitySharingPrefix   = "musicnet:activities:"
	activitySharingVersion  = 1
	maxActivitySnapshotSize = 4 << 20
	maxSharedActivityCount  = 300
	activitySnapshotFresh   = 45 * time.Second
	maxRemoteNewsItems      = 12
	maxRemoteReleaseItems   = 8
)

func activitySharingKey(owner string) string { return activitySharingPrefix + owner }

// ActivitySnapshot 是节点公开分享的动态缓存快照。
type ActivitySnapshot struct {
	Version    int               `json:"version"`
	Node       string            `json:"node"`
	UpdatedAt  int64             `json:"updated_at"`
	Activities []artist.Activity `json:"activities"`
}

// RemoteActivityBatch 是从在线节点汇总到的某批歌手的动态（可能含多个节点的重复条目，由上层合并）。
type RemoteActivityBatch struct {
	Activities []artist.Activity
	Peers      int // 实际贡献了相关歌手动态的在线节点数
}

// PublishActivitiesAsync 请求尽快重新发布一次本机动态快照（异步、去抖）。
func (s *Service) PublishActivitiesAsync() {
	if s == nil || s.actPubCh == nil {
		return
	}
	select {
	case s.actPubCh <- struct{}{}:
	default:
	}
}

func (s *Service) publishActivityWorker() {
	if s.cfg.LocalActivities == nil {
		return
	}
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			return
		case <-s.actPubCh:
			if timer == nil {
				timer = time.NewTimer(1200 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			if s.Seeding() {
				if err := s.PublishActivitiesNow(); err != nil {
					s.cfg.Logf("[p2p] 发布动态缓存失败: %v", err)
				}
			}
		case <-tick.C:
			if s.Seeding() {
				if err := s.PublishActivitiesNow(); err != nil {
					s.cfg.Logf("[p2p] 发布动态缓存失败: %v", err)
				}
			}
		}
	}
}

// PublishActivitiesNow 立即把本机动态缓存快照发布到 Yao 网络。没有可分享内容时不发布。
func (s *Service) PublishActivitiesNow() error {
	s.actPublishMu.Lock()
	defer s.actPublishMu.Unlock()
	if s.cfg.LocalActivities == nil {
		return nil
	}
	acts := s.cfg.LocalActivities()
	if len(acts) == 0 {
		return nil
	}
	owner := s.identity.NodeIDHex()
	now := time.Now().UnixMilli()
	clean := make([]artist.Activity, 0, len(acts))
	seen := map[string]bool{}
	for _, a := range acts {
		sa, ok := sanitizeSharedActivity(a, true)
		if !ok {
			continue
		}
		key := artist.ActivityNameKey(sa.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		clean = append(clean, sa)
		if len(clean) >= maxSharedActivityCount {
			break
		}
	}
	if len(clean) == 0 {
		return nil
	}
	sort.SliceStable(clean, func(i, j int) bool {
		if clean[i].UpdatedAt != clean[j].UpdatedAt {
			return clean[i].UpdatedAt > clean[j].UpdatedAt
		}
		return clean[i].Name < clean[j].Name
	})
	snap := ActivitySnapshot{Version: activitySharingVersion, Node: owner, UpdatedAt: now, Activities: clean}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	for len(snap.Activities) > 1 && len(data) > maxActivitySnapshotSize {
		keep := len(snap.Activities) * 3 / 4
		if keep < 1 {
			keep = 1
		}
		snap.Activities = snap.Activities[:keep]
		if data, err = json.Marshal(snap); err != nil {
			return err
		}
	}
	if len(data) > maxActivitySnapshotSize {
		return fmt.Errorf("动态快照过大（%.1f MB，上限 %d MB）", float64(len(data))/(1<<20), maxActivitySnapshotSize>>20)
	}
	gz, err := gzipBytes(data)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(gz)
	hash := hex.EncodeToString(sum[:])
	// 相同快照 5 分钟内不重复上传/写 DHT，避免预热完成与页面请求同时触发多次发布。
	if hash == s.actLastHash && time.Since(s.actLastAt) < 5*time.Minute {
		return nil
	}
	pub := &bridgePublisher{s: s}
	if err := s.publishBlob(pub, owner, hash, "activities.json.gz", gz, manifestTTL, nil); err != nil {
		return fmt.Errorf("发布动态快照失败: %w", err)
	}
	ptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: hash, Size: int64(len(gz)), UpdatedAt: now})
	if _, err := pub.Publish(activitySharingKey(owner), ptr, manifestTTL); err != nil {
		return fmt.Errorf("发布动态指针失败: %w", err)
	}
	s.actLastHash = hash
	s.actLastAt = time.Now()
	s.cfg.Logf("[p2p] 已发布动态缓存 %d 位歌手（%.1f KB）", len(snap.Activities), float64(len(data))/(1<<10))
	return nil
}

func (s *Service) setActivitiesErr(id, msg string) {
	s.mu.Lock()
	if p := s.peers[id]; p != nil {
		p.actErr = msg
	}
	s.mu.Unlock()
}

// fetchActivities 取回并校验某节点的动态快照（与共享歌单相同：指针 → chunk 清单验签 → 拼装 → gzip 解压）。
func (s *Service) fetchActivities(id string, force bool) (*ActivitySnapshot, error) {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		s.mu.Unlock()
		return nil, errors.New("未知节点")
	}
	if !force && p.activities != nil && time.Since(p.actAt) < activitySnapshotFresh {
		snap := p.activities
		s.mu.Unlock()
		return snap, nil
	}
	card := p.card
	s.mu.Unlock()
	if card == nil {
		return nil, errors.New("缺少该节点的见面卡")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	if s.node.SessionState(id) != "alive" {
		if err := s.dialCard(card, 4*time.Second); err != nil {
			s.setActivitiesErr(id, "连接失败")
			return nil, fmt.Errorf("连接节点失败: %w", err)
		}
	}
	rawPtr, err := retryBytes(2, func() ([]byte, error) { return s.fetchKeyFor(id, true)(activitySharingKey(id)) })
	if err != nil {
		s.setActivitiesErr(id, "节点尚未发布动态缓存")
		return nil, fmt.Errorf("节点尚未发布动态缓存: %w", err)
	}
	var ptr catalogPointer
	if err := json.Unmarshal(rawPtr, &ptr); err != nil || ptr.Node != id || !isHex64(ptr.Hash) || ptr.Size <= 0 || ptr.Size > maxActivitySnapshotSize {
		s.setActivitiesErr(id, "动态指针非法")
		return nil, errors.New("动态指针非法")
	}
	fetcher := retryFetch(fetchFn(s.fetchKeyFor(id, false)), 2)
	m, err := chunk.FetchManifest(fetcher, ptr.Hash)
	if err != nil {
		s.setActivitiesErr(id, "取动态清单失败")
		return nil, fmt.Errorf("取动态清单失败: %w", err)
	}
	if m.Pub != id || m.FileID != ptr.Hash || m.Size != ptr.Size {
		s.setActivitiesErr(id, "动态清单与指针不符")
		return nil, errors.New("动态清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		s.setActivitiesErr(id, "动态验签失败")
		return nil, fmt.Errorf("动态验签失败: %w", err)
	}
	raw, err := chunk.AssembleBlocks(fetcher, m, ptr.Hash, ptr.Size)
	if err != nil {
		s.setActivitiesErr(id, "取动态失败")
		return nil, fmt.Errorf("取动态失败: %w", err)
	}
	data := raw
	if isGzipData(data) {
		if data, err = gunzipLimited(data, maxActivitySnapshotSize); err != nil {
			s.setActivitiesErr(id, "动态解压失败")
			return nil, fmt.Errorf("动态解压失败: %w", err)
		}
	}
	var snap ActivitySnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		s.setActivitiesErr(id, "动态解析失败")
		return nil, errors.New("动态解析失败")
	}
	if snap.Node != id {
		s.setActivitiesErr(id, "动态归属不符")
		return nil, errors.New("动态归属不符")
	}
	if snap.Version != activitySharingVersion {
		s.setActivitiesErr(id, "动态版本不支持")
		return nil, fmt.Errorf("动态版本不支持（%d）", snap.Version)
	}
	if len(snap.Activities) > maxSharedActivityCount+64 {
		snap.Activities = snap.Activities[:maxSharedActivityCount+64]
	}
	clean := make([]artist.Activity, 0, len(snap.Activities))
	seen := map[string]bool{}
	for _, a := range snap.Activities {
		sa, ok := sanitizeSharedActivity(a, false)
		if !ok {
			continue
		}
		key := artist.ActivityNameKey(sa.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		clean = append(clean, sa)
	}
	snap.Activities = clean
	now := time.Now()
	s.mu.Lock()
	if pp := s.peers[id]; pp != nil {
		pp.activities = &snap
		pp.actAt = now
		pp.actErr = ""
		pp.lastSeen = now.UnixMilli()
	}
	s.mu.Unlock()
	return &snap, nil
}

// RemoteActivities 并发读取所有在线节点的动态快照，筛出 names 中歌手的条目并返回（尚未去重合并）。
// 单个节点失败/超时不影响其他节点；ctx 取消时返回已收集到的部分。
func (s *Service) RemoteActivities(ctx context.Context, names []string) RemoteActivityBatch {
	res := RemoteActivityBatch{Activities: []artist.Activity{}}
	if s == nil || s.identity == nil || len(names) == 0 {
		return res
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wanted := map[string]string{}
	for _, n := range names {
		k := artist.ActivityNameKey(n)
		if k == "" {
			continue
		}
		if _, ok := wanted[k]; !ok {
			clean := artist.CleanName(n)
			if clean != "" {
				wanted[k] = clean
			}
		}
	}
	if len(wanted) == 0 {
		return res
	}
	selfID := s.identity.NodeIDHex()
	type target struct{ id, name string }
	var targets []target
	for _, p := range s.Peers() {
		if p.ID == selfID || !p.Online {
			continue
		}
		targets = append(targets, target{id: p.ID, name: p.Name})
	}
	if len(targets) == 0 {
		return res
	}
	type peerResult struct {
		acts []artist.Activity
		err  error
	}
	ch := make(chan peerResult, len(targets))
	var wg sync.WaitGroup
	for _, tg := range targets {
		tg := tg
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap, err := s.fetchActivities(tg.id, false)
			if err != nil || snap == nil {
				ch <- peerResult{err: err}
				return
			}
			acts := make([]artist.Activity, 0, len(wanted))
			for _, a := range snap.Activities {
				localName, ok := wanted[artist.ActivityNameKey(a.Name)]
				if !ok {
					continue
				}
				cp := a
				cp.Name = localName
				acts = append(acts, cp)
			}
			ch <- peerResult{acts: acts}
		}()
	}
	go func() {
		wg.Wait()
		close(ch)
	}()
	for {
		select {
		case <-ctx.Done():
			return res
		case pr, ok := <-ch:
			if !ok {
				return res
			}
			if len(pr.acts) > 0 {
				res.Peers++
				res.Activities = append(res.Activities, pr.acts...)
			}
		}
	}
}

func truncateActivityRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

func safeActivityURL(raw string, max int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > max {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return raw
}

// sanitizeSharedActivity 限制远端/本机动态字段的长度、数量和链接协议，避免恶意节点塞入非法链接或超大文本。
// forPublish=true 时保留本机条目（上限更宽），false 时按远端不可信输入严格收窄。
func sanitizeSharedActivity(a artist.Activity, forPublish bool) (artist.Activity, bool) {
	name := truncateActivityRunes(a.Name, 80)
	if name == "" {
		return artist.Activity{}, false
	}
	out := artist.Activity{
		Name:      name,
		UpdatedAt: a.UpdatedAt,
		Partial:   a.Partial,
		News:      []artist.ActivityItem{},
		Releases:  []artist.ReleaseItem{},
	}
	if a.UpdatedAt < 0 {
		out.UpdatedAt = 0
	}
	if av := safeActivityURL(a.Avatar, 1024); av != "" {
		out.Avatar = av
	}
	maxNews := maxMergedNewsLimit(forPublish)
	for _, it := range a.News {
		if len(out.News) >= maxNews {
			break
		}
		u := safeActivityURL(it.URL, 2048)
		title := truncateActivityRunes(it.Title, 240)
		if u == "" || title == "" {
			continue
		}
		kind := ""
		switch it.Kind {
		case "event", "notice", "event_news":
			kind = it.Kind
		}
		out.News = append(out.News, artist.ActivityItem{
			Title:   title,
			URL:     u,
			Source:  truncateActivityRunes(it.Source, 40),
			Time:    truncateActivityRunes(it.Time, 40),
			Summary: truncateActivityRunes(it.Summary, 320),
			Kind:    kind,
			Date:    truncateActivityRunes(it.Date, 32),
			EndDate: truncateActivityRunes(it.EndDate, 32),
		})
	}
	maxRel := maxReleaseLimit(forPublish)
	for _, it := range a.Releases {
		if len(out.Releases) >= maxRel {
			break
		}
		u := safeActivityURL(it.URL, 2048)
		title := truncateActivityRunes(it.Title, 240)
		if u == "" || title == "" {
			continue
		}
		rel := artist.ReleaseItem{
			Title: title,
			URL:   u,
			Date:  truncateActivityRunes(it.Date, 32),
		}
		if c := safeActivityURL(it.Cover, 1024); c != "" {
			rel.Cover = c
		}
		if it.Tracks > 0 && it.Tracks < 10000 {
			rel.Tracks = it.Tracks
		}
		out.Releases = append(out.Releases, rel)
	}
	if len(out.News) == 0 && len(out.Releases) == 0 {
		return artist.Activity{}, false
	}
	return out, true
}

func maxMergedNewsLimit(forPublish bool) int {
	if forPublish {
		return 20
	}
	return maxRemoteNewsItems
}

func maxReleaseLimit(forPublish bool) int {
	if forPublish {
		return 12
	}
	return maxRemoteReleaseItems
}
