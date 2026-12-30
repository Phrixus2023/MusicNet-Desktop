package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"musicnet/internal/hostcore/yaochunk"
)

// 单曲 P2P 取用热度（近似）：
//   - 本机在 contrib 记账时，按曲目累计近 7 天「独立取用节点」与「有效节点日」；
//   - 防御策略：同一节点对同一首歌每天只计 1 次（无论取多少次、分几个块），
//     统计文档用 7 天位图记录每个节点哪些天取用过，跨缓存节点合并时按位图 OR 去重，
//     所以同一节点同一天从多个节点取歌也只算一次；同一节点最多贡献 7 个节点日；
//   - 每份统计文档限制曲目数、体积与单曲节点键数量，校验版本与归属节点；
//   - 统计基于服务端实际响应 FindValue 的观察结果，并按已认证会话节点 ID 记账，不信任报文体里的自称身份；
//   - 同时把本机统计作为小文档发布到 DHT 键 musicnet:heat:<nodeID>；
//   - 查询时并发向在线节点读取各自文档，合并去重后得到网络近似热度。
//
// 热度分 = 独立取用节点数 × 100 + 有效节点日 × 10。
const (
	heatKeyPrefix        = "musicnet:heat:"
	heatFileVersion      = 1
	heatDocVersion       = 2
	heatWindowDays       = 7
	heatKeepDays         = 30
	heatCacheTTL         = 12 * time.Second
	maxHeatTracks        = 500
	maxHeatPublishTracks = 80
	maxHeatDocBytes      = 24 << 10
	maxHeatPeerKeys      = 256
	heatDayMask          = (1 << heatWindowDays) - 1
)

func heatKey(owner string) string { return heatKeyPrefix + owner }

func heatPeerKey(peerID string) string {
	sum := sha256.Sum256([]byte(peerID))
	return hex.EncodeToString(sum[:4])
}

func heatMatchKey(title, artist string) string {
	return normalizeHeatText(title) + "\x00" + normalizeHeatText(artist)
}

func normalizeHeatText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

type heatDay struct {
	// Peers: 节点短指纹 → 当日是否取用过（固定为 1；兼容旧文件时把旧计数归一到 1）。
	Peers map[string]int `json:"peers,omitempty"`
}

type heatTrackRecord struct {
	TrackHash string              `json:"track_hash"`
	Title     string              `json:"title,omitempty"`
	Artist    string              `json:"artist,omitempty"`
	Duration  int                 `json:"duration,omitempty"`
	UpdatedAt int64               `json:"updated_at"`
	Days      map[string]*heatDay `json:"days,omitempty"`
}

type heatFile struct {
	Version int                         `json:"version"`
	Tracks  map[string]*heatTrackRecord `json:"tracks"`
}

// nodeHeatTrack 是本机发布到 DHT 的单曲统计。
// PeerDays: 节点短指纹 → 近 7 天有效取用位图（bit0=今天，bit1=昨天…）。
type nodeHeatTrack struct {
	TrackHash string         `json:"track_hash,omitempty"`
	Title     string         `json:"title,omitempty"`
	Artist    string         `json:"artist,omitempty"`
	Duration  int            `json:"duration,omitempty"`
	Listeners int            `json:"listeners"`
	Serves    int            `json:"serves"`
	Score     int            `json:"score"`
	UpdatedAt int64          `json:"updated_at,omitempty"`
	PeerDays  map[string]int `json:"peer_days,omitempty"`
	// PeerKeys 仅用于兼容 v1 旧文档（无每日位图时按单日计入）。
	PeerKeys []string `json:"peer_keys,omitempty"`
}

type nodeHeatDoc struct {
	Version   int             `json:"version"`
	Node      string          `json:"node"`
	UpdatedAt int64           `json:"updated_at"`
	Tracks    []nodeHeatTrack `json:"tracks"`
}

// TrackHeat 是聚合后的单曲 P2P 取用热度（对外 API）。
type TrackHeat struct {
	TrackHash string `json:"track_hash,omitempty"`
	Title     string `json:"title,omitempty"`
	Artist    string `json:"artist,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Listeners int    `json:"listeners"`
	Serves    int    `json:"serves"`
	Score     int    `json:"score"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
}

// HeatSummary 是当前已知在线节点的单曲热度近似汇总。
type HeatSummary struct {
	GeneratedAt int64       `json:"generated_at"`
	Nodes       int         `json:"nodes"`
	PeersOnline int         `json:"peers_online"`
	Tracks      []TrackHeat `json:"tracks"`
}

func (s *Service) initHeat() {
	s.heatPath = filepath.Join(s.cfg.Dir, "heat.json")
	s.heatPubCh = make(chan struct{}, 1)
	s.loadHeatLocked()
	go s.heatPublishWorker()
}

func (s *Service) loadHeatLocked() {
	s.heatMu.Lock()
	defer s.heatMu.Unlock()
	s.heatFile = heatFile{Version: heatFileVersion, Tracks: map[string]*heatTrackRecord{}}
	raw, err := os.ReadFile(s.heatPath)
	if err != nil {
		return
	}
	var f heatFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return
	}
	if f.Tracks == nil {
		f.Tracks = map[string]*heatTrackRecord{}
	}
	f.Version = heatFileVersion
	// 旧版按次数计数，这里统一归一为「当天是否取用」。
	for _, tr := range f.Tracks {
		if tr == nil {
			continue
		}
		for _, day := range tr.Days {
			if day == nil || day.Peers == nil {
				continue
			}
			for pk, n := range day.Peers {
				if n > 0 {
					day.Peers[pk] = 1
				} else {
					delete(day.Peers, pk)
				}
			}
		}
	}
	s.heatFile = f
	s.pruneHeatLocked(time.Now())
}

func (s *Service) saveHeatLocked() {
	data, err := json.MarshalIndent(s.heatFile, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.heatPath), 0o755); err != nil {
		return
	}
	tmp := s.heatPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.heatPath)
}

func (s *Service) pruneHeatLocked(now time.Time) {
	cutoff := now.AddDate(0, 0, -(heatKeepDays - 1)).Format("2006-01-02")
	for hash, tr := range s.heatFile.Tracks {
		if tr == nil {
			delete(s.heatFile.Tracks, hash)
			continue
		}
		for day := range tr.Days {
			if day < cutoff {
				delete(tr.Days, day)
			}
		}
		if len(tr.Days) == 0 {
			delete(s.heatFile.Tracks, hash)
		}
	}
	if len(s.heatFile.Tracks) > maxHeatTracks {
		list := make([]*heatTrackRecord, 0, len(s.heatFile.Tracks))
		for _, tr := range s.heatFile.Tracks {
			list = append(list, tr)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt > list[j].UpdatedAt })
		for _, tr := range list[maxHeatTracks:] {
			delete(s.heatFile.Tracks, tr.TrackHash)
		}
	}
}

// recordHeatBatch 把刚落账的取用记录累计进热度统计并持久化（调用方不持 heatMu）。
func (s *Service) recordHeatBatch(recs []ServeRecord) {
	if len(recs) == 0 {
		return
	}
	now := time.Now()
	s.heatMu.Lock()
	if s.heatFile.Tracks == nil {
		s.heatFile.Tracks = map[string]*heatTrackRecord{}
	}
	changed := false
	for _, rec := range recs {
		if rec.TrackHash == "" || rec.PeerID == "" || rec.Bytes <= 0 {
			continue
		}
		tr := s.heatFile.Tracks[rec.TrackHash]
		if tr == nil {
			tr = &heatTrackRecord{TrackHash: rec.TrackHash, Days: map[string]*heatDay{}}
			s.heatFile.Tracks[rec.TrackHash] = tr
		}
		if tr.Days == nil {
			tr.Days = map[string]*heatDay{}
		}
		if rec.Title != "" {
			tr.Title = rec.Title
		}
		if rec.Artist != "" {
			tr.Artist = rec.Artist
		}
		if rec.Duration > 0 {
			tr.Duration = rec.Duration
		}
		at := time.UnixMilli(rec.At)
		dayKey := at.Format("2006-01-02")
		day := tr.Days[dayKey]
		if day == nil {
			day = &heatDay{Peers: map[string]int{}}
			tr.Days[dayKey] = day
		}
		if day.Peers == nil {
			day.Peers = map[string]int{}
		}
		pk := heatPeerKey(rec.PeerID)
		// 同一节点同一天无论取多少次只记 1 次。
		if day.Peers[pk] == 0 {
			day.Peers[pk] = 1
		}
		if rec.At > tr.UpdatedAt {
			tr.UpdatedAt = rec.At
		}
		changed = true
	}
	if !changed {
		s.heatMu.Unlock()
		return
	}
	s.pruneHeatLocked(now)
	s.saveHeatLocked()
	s.heatMu.Unlock()
	s.queueHeatPublish()
}

// localHeatTracks 汇总本机最近 7 天的单曲热度（按热度分从高到低）。
func (s *Service) localHeatTracks(now time.Time) []nodeHeatTrack {
	dayIndex := make(map[string]int, heatWindowDays)
	for i := 0; i < heatWindowDays; i++ {
		dayIndex[now.AddDate(0, 0, -i).Format("2006-01-02")] = i
	}
	s.heatMu.Lock()
	defer s.heatMu.Unlock()
	out := make([]nodeHeatTrack, 0, len(s.heatFile.Tracks))
	for _, tr := range s.heatFile.Tracks {
		if tr == nil {
			continue
		}
		peerDays := map[string]int{}
		for dayKey, day := range tr.Days {
			idx, ok := dayIndex[dayKey]
			if !ok || day == nil {
				continue
			}
			for pk, n := range day.Peers {
				if n <= 0 {
					continue
				}
				peerDays[pk] |= 1 << idx
			}
		}
		if len(peerDays) == 0 {
			continue
		}
		nodeDays := 0
		for _, mask := range peerDays {
			nodeDays += bits.OnesCount(uint(mask & heatDayMask))
		}
		if nodeDays <= 0 {
			continue
		}
		out = append(out, nodeHeatTrack{
			TrackHash: tr.TrackHash,
			Title:     tr.Title,
			Artist:    tr.Artist,
			Duration:  tr.Duration,
			Listeners: len(peerDays),
			Serves:    nodeDays,
			Score:     len(peerDays)*100 + nodeDays*10,
			UpdatedAt: tr.UpdatedAt,
			PeerDays:  peerDays,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Serves != out[j].Serves {
			return out[i].Serves > out[j].Serves
		}
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].TrackHash < out[j].TrackHash
	})
	return out
}

// ---- DHT 发布 ----

func (s *Service) queueHeatPublish() {
	if s.heatPubCh == nil {
		return
	}
	select {
	case s.heatPubCh <- struct{}{}:
	default:
	}
}

func (s *Service) heatPublishWorker() {
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.heatPubCh:
			if timer == nil {
				timer = time.NewTimer(1800 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			if s.Seeding() {
				if err := s.PublishHeatNow(); err != nil {
					s.cfg.Logf("[p2p] 发布单曲热度索引失败: %v", err)
				}
			}
		}
	}
}

// PublishHeatNow 立即把本机近 7 天单曲热度统计写入 DHT 本地存储（供其他节点查询）。
func (s *Service) PublishHeatNow() error {
	if s == nil || s.br == nil {
		return nil
	}
	s.heatPublishMu.Lock()
	defer s.heatPublishMu.Unlock()
	pub := &bridgePublisher{s: s}
	return s.publishHeatDoc(pub, s.identity.NodeIDHex())
}

func (s *Service) publishHeatDoc(pub chunk.Publisher, owner string) error {
	now := time.Now()
	tracks := s.localHeatTracks(now)
	doc := nodeHeatDoc{Version: heatDocVersion, Node: owner, UpdatedAt: now.UnixMilli(), Tracks: tracks}
	if len(doc.Tracks) > maxHeatPublishTracks {
		doc.Tracks = doc.Tracks[:maxHeatPublishTracks]
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	// 单值控制在帧预算内：超过预算时从热度最低的曲目开始裁剪。
	for len(data) > maxHeatDocBytes && len(doc.Tracks) > 0 {
		doc.Tracks = doc.Tracks[:len(doc.Tracks)-1]
		data, err = json.Marshal(doc)
		if err != nil {
			return err
		}
	}
	_, err = pub.Publish(heatKey(owner), data, manifestTTL)
	return err
}

// ---- 在线节点汇总 ----

func cloneHeatSummary(h *HeatSummary) *HeatSummary {
	if h == nil {
		return nil
	}
	cp := *h
	cp.Tracks = append([]TrackHeat(nil), h.Tracks...)
	return &cp
}

func cleanPeerKey(pk string) string {
	pk = strings.TrimSpace(pk)
	if pk == "" || len(pk) > 32 {
		return ""
	}
	return pk
}

// aggregateHeatDocs 合并多个节点发布的单曲统计。
// 跨节点去重：同一节点短指纹的 7 天位图按位 OR —— 同一节点同一天即使从多个节点取歌也只算 1 个节点日。
func aggregateHeatDocs(docs []nodeHeatDoc) []TrackHeat {
	type aggTrack struct {
		track    TrackHeat
		peerDays map[string]int
		updated  int64
	}
	agg := map[string]*aggTrack{}
	for _, doc := range docs {
		for _, t := range doc.Tracks {
			if t.Listeners <= 0 && t.Serves <= 0 {
				continue
			}
			title := strings.TrimSpace(t.Title)
			artist := strings.TrimSpace(t.Artist)
			key := heatMatchKey(title, artist)
			if title == "" {
				key = "hash:" + t.TrackHash
			}
			a := agg[key]
			if a == nil {
				a = &aggTrack{track: TrackHeat{
					TrackHash: t.TrackHash, Title: title, Artist: artist, Duration: t.Duration,
				}, peerDays: map[string]int{}}
				agg[key] = a
			}
			if a.track.TrackHash == "" && t.TrackHash != "" {
				a.track.TrackHash = t.TrackHash
			}
			if a.track.Duration <= 0 && t.Duration > 0 {
				a.track.Duration = t.Duration
			}
			if t.UpdatedAt > a.updated {
				a.updated = t.UpdatedAt
				if t.TrackHash != "" {
					a.track.TrackHash = t.TrackHash
				}
			}
			if len(t.PeerDays) > 0 {
				n := 0
				for rawPK, mask := range t.PeerDays {
					if n >= maxHeatPeerKeys {
						break
					}
					pk := cleanPeerKey(rawPK)
					if pk == "" {
						continue
					}
					m := mask & heatDayMask
					if m == 0 {
						m = 1
					}
					a.peerDays[pk] |= m
					n++
				}
			} else if len(t.PeerKeys) > 0 {
				// 兼容旧文档：无位图，按单日计入，仍做节点去重。
				for i, rawPK := range t.PeerKeys {
					if i >= maxHeatPeerKeys {
						break
					}
					pk := cleanPeerKey(rawPK)
					if pk == "" {
						continue
					}
					a.peerDays[pk] |= 1
				}
			} else if t.Listeners > 0 {
				// 兼容更旧文档：没有节点键，按文档声明的独立节点数生成占位键（同文档内去重）。
				cnt := t.Listeners
				if cnt > maxHeatPeerKeys {
					cnt = maxHeatPeerKeys
				}
				for i := 0; i < cnt; i++ {
					a.peerDays["legacy:"+doc.Node+":"+strconv.Itoa(i)] |= 1
				}
			}
		}
	}
	tracks := make([]TrackHeat, 0, len(agg))
	for _, a := range agg {
		listeners := len(a.peerDays)
		if listeners <= 0 {
			continue
		}
		nodeDays := 0
		for _, mask := range a.peerDays {
			nodeDays += bits.OnesCount(uint(mask & heatDayMask))
		}
		a.track.Listeners = listeners
		a.track.Serves = nodeDays
		a.track.Score = listeners*100 + nodeDays*10
		a.track.UpdatedAt = a.updated
		tracks = append(tracks, a.track)
	}
	sort.Slice(tracks, func(i, j int) bool {
		if tracks[i].Score != tracks[j].Score {
			return tracks[i].Score > tracks[j].Score
		}
		if tracks[i].Serves != tracks[j].Serves {
			return tracks[i].Serves > tracks[j].Serves
		}
		if tracks[i].UpdatedAt != tracks[j].UpdatedAt {
			return tracks[i].UpdatedAt > tracks[j].UpdatedAt
		}
		if tracks[i].Title != tracks[j].Title {
			return tracks[i].Title < tracks[j].Title
		}
		return tracks[i].Artist < tracks[j].Artist
	})
	if len(tracks) > 100 {
		tracks = tracks[:100]
	}
	return tracks
}

// HeatSummary 汇总本机与在线节点的单曲 P2P 取用热度（近似值）。
// force=true 时忽略 12 秒缓存重新向在线节点拉取。
func (s *Service) HeatSummary(force bool) HeatSummary {
	if s == nil {
		return HeatSummary{Tracks: []TrackHeat{}}
	}
	s.heatCacheMu.Lock()
	defer s.heatCacheMu.Unlock()
	if !force && s.heatCache != nil && time.Since(s.heatCacheAt) < heatCacheTTL {
		return *cloneHeatSummary(s.heatCache)
	}
	now := time.Now()
	selfID := s.identity.NodeIDHex()
	docs := []nodeHeatDoc{{
		Version:   heatDocVersion,
		Node:      selfID,
		UpdatedAt: now.UnixMilli(),
		Tracks:    s.localHeatTracks(now),
	}}
	// 收集在线节点并并发拉取各自的 musicnet:heat:<nodeID> 小文档。
	var ids []string
	online := 0
	for _, p := range s.Peers() {
		if p.Online {
			online++
		}
		if !p.Online || p.ID == selfID {
			continue
		}
		ids = append(ids, p.ID)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, id := range ids {
		id := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, err := s.fetchKeyFor(id, true)(heatKey(id))
			if err != nil || len(raw) == 0 || len(raw) > maxHeatDocBytes+4096 {
				return
			}
			var doc nodeHeatDoc
			if err := json.Unmarshal(raw, &doc); err != nil || (doc.Version != 1 && doc.Version != heatDocVersion) || doc.Node != id {
				return
			}
			if len(doc.Tracks) > 300 {
				doc.Tracks = doc.Tracks[:300]
			}
			mu.Lock()
			docs = append(docs, doc)
			mu.Unlock()
		}()
	}
	wg.Wait()

	tracks := aggregateHeatDocs(docs)
	out := HeatSummary{
		GeneratedAt: now.UnixMilli(),
		Nodes:       len(docs),
		PeersOnline: online,
		Tracks:      tracks,
	}
	s.heatCache = cloneHeatSummary(&out)
	s.heatCacheAt = now
	return out
}
