package p2p

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"musicnet/internal/hostcore/yaodht"
)

// PointsRule 是积分规则的展示文案，与 bytesToPoints 保持一致。
const PointsRule = "每为其他节点提供 1 MB 音乐流量计 1 积分（不足 1 MB 按 1 分计）"

const (
	contribFileVersion = 1
	maxContribRecords  = 200
	contribDisplayN    = 30
	serveFlushIdle     = 2500 * time.Millisecond
)

// serveKeyTarget 描述一个已发布到 DHT 的键对应哪首曲目。
type serveKeyTarget struct {
	TrackHash string `json:"track_hash"`
	Title     string `json:"title"`
	Artist    string `json:"artist,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Kind      string `json:"kind"` // local=本地曲库文件缓存, cache=托管缓存
}

// ServeRecord 是一条“本地音乐被其他节点取用”的记录。
type ServeRecord struct {
	ID        int64  `json:"id"`
	At        int64  `json:"at"` // Unix 毫秒
	PeerID    string `json:"peer_id"`
	PeerName  string `json:"peer_name,omitempty"`
	TrackHash string `json:"track_hash"`
	Title     string `json:"title"`
	Artist    string `json:"artist,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Kind      string `json:"kind"`
	Bytes     int64  `json:"bytes"`
	Points    int    `json:"points"`
}

// Contribution 是节点页展示的贡献汇总。
type Contribution struct {
	TotalCalls  int           `json:"total_calls"`
	TotalBytes  int64         `json:"total_bytes"`
	TotalPoints int           `json:"total_points"`
	Recent      []ServeRecord `json:"recent"`
	Rule        string        `json:"rule"`
	// 当日做种上传统计（本地日期 YYYY-MM-DD，跨天自动清零）。
	TodayDay    string `json:"today_day,omitempty"`
	TodayCalls  int    `json:"today_calls"`
	TodayBytes  int64  `json:"today_bytes"`
	TodayPoints int    `json:"today_points"`
	TodayPeers  int    `json:"today_peers"`
}

func contributionDay(now time.Time) string { return now.Format("2006-01-02") }

type contribFile struct {
	Version     int           `json:"version"`
	NextID      int64         `json:"next_id"`
	TotalCalls  int           `json:"total_calls"`
	TotalBytes  int64         `json:"total_bytes"`
	TotalPoints int           `json:"total_points"`
	Records     []ServeRecord `json:"records"`
	// 当日统计随贡献文件落盘，跨天后首次写入时清零。
	TodayDay     string          `json:"today_day,omitempty"`
	TodayCalls   int             `json:"today_calls"`
	TodayBytes   int64           `json:"today_bytes"`
	TodayPoints  int             `json:"today_points"`
	TodayPeerIDs map[string]bool `json:"today_peer_ids,omitempty"`
}

type pendingServe struct {
	rec    ServeRecord
	lastAt int64
}

func bytesToPoints(n int64) int {
	if n <= 0 {
		return 0
	}
	p := int((n + (1 << 20) - 1) >> 20)
	if p < 1 {
		p = 1
	}
	return p
}

// setServeKeys 用新发布的音频键集合替换当前可计费的键映射。
func (s *Service) setServeKeys(keys map[string]serveKeyTarget) {
	if s == nil {
		return
	}
	s.serveKeysMu.Lock()
	s.serveKeys = keys
	s.serveKeysMu.Unlock()
}

// Contribution 返回贡献统计与最近被调用记录（最近在前）。
func (s *Service) Contribution() Contribution {
	out := Contribution{Recent: []ServeRecord{}, Rule: PointsRule}
	if s == nil {
		return out
	}
	s.contribMu.Lock()
	defer s.contribMu.Unlock()
	out.TotalCalls = s.contribFile.TotalCalls
	out.TotalBytes = s.contribFile.TotalBytes
	out.TotalPoints = s.contribFile.TotalPoints
	if s.contribFile.TodayDay == contributionDay(time.Now()) {
		out.TodayDay = s.contribFile.TodayDay
		out.TodayCalls = s.contribFile.TodayCalls
		out.TodayBytes = s.contribFile.TodayBytes
		out.TodayPoints = s.contribFile.TodayPoints
		out.TodayPeers = len(s.contribFile.TodayPeerIDs)
	}
	n := len(s.contribFile.Records)
	if n > contribDisplayN {
		n = contribDisplayN
	}
	if n > 0 {
		out.Recent = append(out.Recent, s.contribFile.Records[:n]...)
	}
	return out
}

// inspectServedMessage 在消息交给 DHT 桥处理之前，判断这是否是其他节点向本机
// 请求（FindValue）且本机确实持有该键的已发布音乐内容；命中则累计流量。
func (s *Service) inspectServedMessage(fromNode string, msg []byte) {
	if s == nil || s.br == nil {
		return
	}
	rpc, err := dht.UnmarshalRPC(msg)
	if err != nil || rpc == nil || rpc.Type != dht.TypeFindValue || rpc.Target == "" {
		return
	}
	// 以传输层认证过的会话节点 ID（fromNode）为准，不信任报文体里自填的 From，
	// 避免伪造身份刷贡献积分或热度节点数。
	from := fromNode
	if from == "" {
		from = rpc.From
	}
	if from == "" || from == s.br.SelfID {
		return
	}
	// 更新包流量单独记录，不计入音乐积分。
	s.updateServeMu.RLock()
	ut, isUpdate := s.updateServeKeys[rpc.Target]
	s.updateServeMu.RUnlock()
	if isUpdate {
		if !ut.Countable {
			return
		}
		if val, found := s.br.Store.Get(rpc.Target); found && len(val) > 0 {
			s.noteUpdateServed(from, ut, int64(len(val)))
		}
		return
	}
	s.serveKeysMu.RLock()
	target, ok := s.serveKeys[rpc.Target]
	s.serveKeysMu.RUnlock()
	if !ok {
		return
	}
	val, found := s.br.Store.Get(rpc.Target)
	if !found || len(val) == 0 {
		return
	}
	s.noteServed(from, target, int64(len(val)))
}

func (s *Service) noteServed(fromID string, target serveKeyTarget, bytes int64) {
	if bytes <= 0 || fromID == "" {
		return
	}
	now := time.Now().UnixMilli()
	pk := fromID + "|" + target.TrackHash
	peerName := s.peerDisplayName(fromID)

	s.contribMu.Lock()
	p := s.pendingServes[pk]
	if p == nil {
		p = &pendingServe{rec: ServeRecord{
			At:        now,
			PeerID:    fromID,
			PeerName:  peerName,
			TrackHash: target.TrackHash,
			Title:     target.Title,
			Artist:    target.Artist,
			Duration:  target.Duration,
			Kind:      target.Kind,
		}}
		s.pendingServes[pk] = p
	}
	if p.rec.PeerName == "" && peerName != "" {
		p.rec.PeerName = peerName
	}
	if target.Title != "" && p.rec.Title == "" {
		p.rec.Title = target.Title
	}
	p.rec.Bytes += bytes
	p.lastAt = now
	if s.contribTimer != nil {
		s.contribTimer.Stop()
	}
	s.contribTimer = time.AfterFunc(serveFlushIdle, s.flushPendingServes)
	s.contribMu.Unlock()
}

func (s *Service) flushPendingServes() {
	s.contribMu.Lock()
	defer s.contribMu.Unlock()
	if len(s.pendingServes) == 0 {
		return
	}
	// 按曲名排序，保证同一批记录顺序稳定。
	keys := make([]string, 0, len(s.pendingServes))
	for k := range s.pendingServes {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if s.pendingServes[keys[j]].rec.At < s.pendingServes[keys[i]].rec.At {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	added := 0
	var addedRecs []ServeRecord
	for _, k := range keys {
		rec := s.pendingServes[k].rec
		if rec.Bytes <= 0 {
			continue
		}
		rec.Points = bytesToPoints(rec.Bytes)
		s.contribFile.NextID++
		rec.ID = s.contribFile.NextID
		s.contribFile.Records = append([]ServeRecord{rec}, s.contribFile.Records...)
		s.contribFile.TotalCalls++
		s.contribFile.TotalBytes += rec.Bytes
		s.contribFile.TotalPoints += rec.Points
		day := contributionDay(time.UnixMilli(rec.At))
		if s.contribFile.TodayDay != day {
			s.contribFile.TodayDay = day
			s.contribFile.TodayCalls = 0
			s.contribFile.TodayBytes = 0
			s.contribFile.TodayPoints = 0
			s.contribFile.TodayPeerIDs = map[string]bool{}
		}
		s.contribFile.TodayCalls++
		s.contribFile.TodayBytes += rec.Bytes
		s.contribFile.TodayPoints += rec.Points
		if rec.PeerID != "" {
			if s.contribFile.TodayPeerIDs == nil {
				s.contribFile.TodayPeerIDs = map[string]bool{}
			}
			s.contribFile.TodayPeerIDs[rec.PeerID] = true
		}
		addedRecs = append(addedRecs, rec)
		added++
	}
	s.pendingServes = map[string]*pendingServe{}
	if added == 0 {
		return
	}
	if len(s.contribFile.Records) > maxContribRecords {
		s.contribFile.Records = s.contribFile.Records[:maxContribRecords]
	}
	s.saveContributionLocked()
	s.recordHeatBatch(addedRecs)
}

func (s *Service) loadContributionLocked() {
	s.contribMu.Lock()
	defer s.contribMu.Unlock()
	s.contribFile = contribFile{Version: contribFileVersion, Records: []ServeRecord{}}
	data, err := os.ReadFile(s.contribPath)
	if err != nil {
		return
	}
	var f contribFile
	if err := json.Unmarshal(data, &f); err != nil {
		return
	}
	if f.Records == nil {
		f.Records = []ServeRecord{}
	}
	f.Version = contribFileVersion
	s.contribFile = f
}

func (s *Service) saveContributionLocked() {
	data, err := json.MarshalIndent(s.contribFile, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.contribPath), 0o755); err != nil {
		return
	}
	tmp := s.contribPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.contribPath)
}

func (s *Service) peerDisplayName(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.peers[id]; p != nil {
		return p.name
	}
	return ""
}
