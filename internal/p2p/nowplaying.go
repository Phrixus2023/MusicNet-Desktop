package p2p

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 网络正在听（Now Playing）：
//   - 正在播放音乐的节点把当前曲目摘要（歌名/歌手/专辑/时长/封面）发布到 DHT 本地存储的
//     小键 musicnet:now:<nodeID>，并每 25 秒续期一次；暂停/停止/关闭共享时写入一条
//     playing=false 的墓碑覆盖旧值，节点异常退出时文档会在 2 分钟后自然过期。
//   - 其他节点汇总时直接向每个在线节点发 FindValue 读取这个键，只接受：
//     1) 对方会话已认证、Node 字段等于被询问的节点 ID；
//     2) 版本匹配、文档体积受限、标题/歌手等字段裁剪长度；
//     3) playing=true 且 updated_at 足够新。
//   - 只发布展示字段，不发布本地路径、音源、歌曲 key、缓存哈希等隐私信息；支持在节点页
//     关闭「共享正在听」，关闭后立即撤销当前发布。
const (
	nowKeyPrefix    = "musicnet:now:"
	nowDocVersion   = 1
	nowDocTTL       = 2 * time.Minute
	nowRefreshEvery = 25 * time.Second
	nowStaleAfter   = 2*time.Minute + 15*time.Second
	nowCacheTTL     = 3 * time.Second
	maxNowDocBytes  = 4 << 10
	maxNowEntries   = 80
	maxNowTitleLen  = 120
	maxNowArtistLen = 120
	maxNowAlbumLen  = 120
	maxNowCoverLen  = 512
)

func nowKey(owner string) string { return nowKeyPrefix + owner }

// NowPlayingInput 是上层提交的本机播放状态（来自本地 API）。
type NowPlayingInput struct {
	Title    string `json:"title"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Duration int    `json:"duration,omitempty"`
	Playing  bool   `json:"playing"`
}

type nowPlayingDoc struct {
	Version   int    `json:"version"`
	Node      string `json:"node"`
	UpdatedAt int64  `json:"updated_at"`
	Playing   bool   `json:"playing"`
	Title     string `json:"title,omitempty"`
	Artist    string `json:"artist,omitempty"`
	Album     string `json:"album,omitempty"`
	Cover     string `json:"cover,omitempty"`
	Duration  int    `json:"duration,omitempty"`
}

// NowPlayingEntry 是汇总接口返回的一条「某节点正在听」。
type NowPlayingEntry struct {
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name,omitempty"`
	Title     string `json:"title"`
	Artist    string `json:"artist,omitempty"`
	Album     string `json:"album,omitempty"`
	Cover     string `json:"cover,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	UpdatedAt int64  `json:"updated_at"`
}

// NowPlayingSummary 是当前在线节点正在听歌的汇总。
type NowPlayingSummary struct {
	GeneratedAt int64             `json:"generated_at"`
	PeersOnline int               `json:"peers_online"`
	Nodes       int               `json:"nodes"`
	Entries     []NowPlayingEntry `json:"entries"`
}

func cleanNowText(s string, maxRunes int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) > maxRunes {
		s = string(r[:maxRunes])
	}
	return s
}

func cleanNowCover(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxNowCoverLen*2 {
		return ""
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	r := []rune(s)
	if len(r) > maxNowCoverLen {
		s = string(r[:maxNowCoverLen])
	}
	return s
}

func cleanNowDuration(sec int) int {
	if sec < 0 || sec > 24*3600 {
		return 0
	}
	return sec
}

func makeNowDoc(node string, in NowPlayingInput, at time.Time) nowPlayingDoc {
	doc := nowPlayingDoc{
		Version:   nowDocVersion,
		Node:      node,
		UpdatedAt: at.UnixMilli(),
		Playing:   in.Playing,
	}
	if !in.Playing {
		return doc
	}
	doc.Title = cleanNowText(in.Title, maxNowTitleLen)
	if doc.Title == "" {
		doc.Playing = false
		return doc
	}
	doc.Artist = cleanNowText(in.Artist, maxNowArtistLen)
	doc.Album = cleanNowText(in.Album, maxNowAlbumLen)
	doc.Cover = cleanNowCover(in.Cover)
	doc.Duration = cleanNowDuration(in.Duration)
	return doc
}

func (s *Service) initNowPlaying() {
	s.nowPubCh = make(chan struct{}, 1)
}

// SetShareNowPlaying 打开/关闭本机“正在听”上报。关闭时立即发布墓碑撤销当前曲目。
func (s *Service) SetShareNowPlaying(v bool) {
	if s == nil {
		return
	}
	s.nowMu.Lock()
	changed := s.nowShare != v
	s.nowShare = v
	s.nowMu.Unlock()
	if changed || !v {
		s.queueNowPublish()
	}
}

// ShareNowPlaying 返回当前是否允许上报正在听。
func (s *Service) ShareNowPlaying() bool {
	if s == nil {
		return false
	}
	s.nowMu.Lock()
	defer s.nowMu.Unlock()
	return s.nowShare
}

// SetNowPlaying 记录本机当前播放状态，并异步发布到 DHT 本地存储。
func (s *Service) SetNowPlaying(in NowPlayingInput) {
	if s == nil {
		return
	}
	now := time.Now()
	s.nowMu.Lock()
	prev := s.nowLocal
	next := makeNowDoc(s.identity.NodeIDHex(), in, now)
	// 同一首歌反复触发 play/pause 时只在状态或曲目变化时更新，避免无意义地刷新 UpdatedAt。
	if prev.Playing == next.Playing && prev.Title == next.Title && prev.Artist == next.Artist &&
		prev.Album == next.Album && prev.Cover == next.Cover && prev.Duration == next.Duration {
		s.nowMu.Unlock()
		return
	}
	s.nowLocal = next
	s.nowMu.Unlock()
	s.queueNowPublish()
}

func (s *Service) queueNowPublish() {
	if s == nil || s.nowPubCh == nil {
		return
	}
	select {
	case s.nowPubCh <- struct{}{}:
	default:
	}
}

func (s *Service) currentNowDoc() nowPlayingDoc {
	now := time.Now()
	s.nowMu.Lock()
	defer s.nowMu.Unlock()
	if !s.nowShare || !s.nowLocal.Playing || s.nowLocal.Title == "" {
		return nowPlayingDoc{Version: nowDocVersion, Node: s.identity.NodeIDHex(), UpdatedAt: now.UnixMilli(), Playing: false}
	}
	doc := s.nowLocal
	doc.Version = nowDocVersion
	doc.Node = s.identity.NodeIDHex()
	doc.UpdatedAt = now.UnixMilli()
	return doc
}

// PublishNowPlayingNow 立即把本机当前正在听（或撤销墓碑）写入 DHT 本地存储。
func (s *Service) PublishNowPlayingNow() error {
	if s == nil || s.br == nil || s.br.Store == nil {
		return nil
	}
	s.nowPublishMu.Lock()
	defer s.nowPublishMu.Unlock()
	doc := s.currentNowDoc()
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if len(data) > maxNowDocBytes {
		// 字段均已限长；极端情况下仍超限则退化为墓碑，保证不会写入超大值。
		doc = nowPlayingDoc{Version: nowDocVersion, Node: doc.Node, UpdatedAt: time.Now().UnixMilli(), Playing: false}
		if data, err = json.Marshal(doc); err != nil {
			return err
		}
	}
	_, err = (&bridgePublisher{s: s}).Publish(nowKey(s.identity.NodeIDHex()), data, nowDocTTL)
	return err
}

func (s *Service) nowPlayingWorker() {
	ticker := time.NewTicker(nowRefreshEvery)
	defer ticker.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.nowPubCh:
			if timer == nil {
				timer = time.NewTimer(350 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			if err := s.PublishNowPlayingNow(); err != nil {
				s.cfg.Logf("[p2p] 发布正在听状态失败: %v", err)
			}
		case <-ticker.C:
			s.nowMu.Lock()
			active := s.nowShare && s.nowLocal.Playing && s.nowLocal.Title != ""
			s.nowMu.Unlock()
			if active {
				if err := s.PublishNowPlayingNow(); err != nil {
					s.cfg.Logf("[p2p] 续期正在听状态失败: %v", err)
				}
			}
		}
	}
}

// parseNowDoc 校验并转换某节点发布的正在听文档。校验失败或不处于播放状态时返回 false。
func parseNowDoc(raw []byte, peerID string, now time.Time) (NowPlayingEntry, bool) {
	if len(raw) == 0 || len(raw) > maxNowDocBytes+512 || peerID == "" {
		return NowPlayingEntry{}, false
	}
	var doc nowPlayingDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return NowPlayingEntry{}, false
	}
	if doc.Version != nowDocVersion || doc.Node != peerID || !doc.Playing {
		return NowPlayingEntry{}, false
	}
	if doc.UpdatedAt <= 0 {
		return NowPlayingEntry{}, false
	}
	if now.UnixMilli()-doc.UpdatedAt > nowStaleAfter.Milliseconds() {
		return NowPlayingEntry{}, false
	}
	title := cleanNowText(doc.Title, maxNowTitleLen)
	if title == "" {
		return NowPlayingEntry{}, false
	}
	updated := doc.UpdatedAt
	// 对端时钟明显超前时按本机时间展示，避免排序/时间显示异常。
	if updated > now.Add(time.Minute).UnixMilli() {
		updated = now.UnixMilli()
	}
	return NowPlayingEntry{
		NodeID:    peerID,
		Title:     title,
		Artist:    cleanNowText(doc.Artist, maxNowArtistLen),
		Album:     cleanNowText(doc.Album, maxNowAlbumLen),
		Cover:     cleanNowCover(doc.Cover),
		Duration:  cleanNowDuration(doc.Duration),
		UpdatedAt: updated,
	}, true
}

func cloneNowPlayingSummary(s *NowPlayingSummary) *NowPlayingSummary {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Entries = append([]NowPlayingEntry(nil), s.Entries...)
	return &cp
}

// NowPlayingSummary 汇总在线节点当前正在听的歌曲（不含本机）。
// force=true 时忽略 3 秒缓存重新向在线节点读取。
func (s *Service) NowPlayingSummary(force bool) NowPlayingSummary {
	if s == nil {
		return NowPlayingSummary{Entries: []NowPlayingEntry{}}
	}
	s.nowCacheMu.Lock()
	defer s.nowCacheMu.Unlock()
	if !force && s.nowCache != nil && time.Since(s.nowCacheAt) < nowCacheTTL {
		return *cloneNowPlayingSummary(s.nowCache)
	}
	now := time.Now()
	selfID := s.identity.NodeIDHex()
	type target struct{ id, name string }
	var targets []target
	online := 0
	for _, p := range s.Peers() {
		if p.Online {
			online++
		}
		if !p.Online || p.ID == selfID {
			continue
		}
		targets = append(targets, target{id: p.ID, name: p.Name})
	}
	entries := make([]NowPlayingEntry, 0, len(targets))
	if len(targets) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, tg := range targets {
			tg := tg
			wg.Add(1)
			go func() {
				defer wg.Done()
				raw, err := s.fetchKeyFor(tg.id, true)(nowKey(tg.id))
				if err != nil || len(raw) == 0 || len(raw) > maxNowDocBytes+512 {
					return
				}
				entry, ok := parseNowDoc(raw, tg.id, now)
				if !ok {
					return
				}
				entry.NodeName = tg.name
				mu.Lock()
				entries = append(entries, entry)
				mu.Unlock()
			}()
		}
		wg.Wait()
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].UpdatedAt != entries[j].UpdatedAt {
			return entries[i].UpdatedAt > entries[j].UpdatedAt
		}
		if entries[i].Title != entries[j].Title {
			return entries[i].Title < entries[j].Title
		}
		return entries[i].NodeID < entries[j].NodeID
	})
	if len(entries) > maxNowEntries {
		entries = entries[:maxNowEntries]
	}
	out := NowPlayingSummary{
		GeneratedAt: now.UnixMilli(),
		PeersOnline: online,
		Nodes:       len(entries),
		Entries:     entries,
	}
	s.nowCache = cloneNowPlayingSummary(&out)
	s.nowCacheAt = now
	return out
}
