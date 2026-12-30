package discovery

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"musicnet/internal/hostcore/yaomeeting"
)

// Options 是发现服务器的配置。
type Options struct {
	TTL           time.Duration // 节点登记过期时间
	MaxPeers      int           // 最多保存的节点数
	STUNPort      int           // 未显式指定 STUNAdvertise 时，用于推导 host:port
	STUNAdvertise string        // 返回给客户端的 STUN 地址；为空且 STUNPort>0 时按请求 Host 推导
	// RelayAdvertise/RelayPort/RelayID 是同一服务附带的 Yao 中继信息；RelayID 为空表示未启用中继。
	RelayAdvertise string
	RelayPort      int
	RelayID        string
	Logf           func(format string, args ...any)
}

type peerRecord struct {
	entry    PeerEntry
	lastSeen time.Time
	index    []byte // 节点上报的曲目摘要（布隆过滤器）；可为空
}

// Server 是内存态公网节点发现服务器。
type Server struct {
	opts  Options
	mux   *http.ServeMux
	mu    sync.Mutex
	peers map[string]*peerRecord
	now   func() time.Time
}

// NewServer 创建一个发现服务器。
func NewServer(opts Options) *Server {
	if opts.TTL <= 0 {
		opts.TTL = DefaultTTL
	}
	if opts.MaxPeers <= 0 {
		opts.MaxPeers = MaxPeers
	}
	if opts.STUNPort <= 0 {
		opts.STUNPort = 3478
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	s := &Server{
		opts:  opts,
		mux:   http.NewServeMux(),
		peers: map[string]*peerRecord{},
		now:   time.Now,
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /v1/config", s.handleConfig)
	s.mux.HandleFunc("GET /v1/peers", s.handlePeers)
	s.mux.HandleFunc("GET /v1/index", s.handleIndex)
	s.mux.HandleFunc("POST /v1/announce", s.handleAnnounce)
	return s
}

// Handler 返回 HTTP 处理器。
func (s *Server) Handler() http.Handler { return s.mux }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) stunAdvertise(r *http.Request) string {
	if v := strings.TrimSpace(s.opts.STUNAdvertise); v != "" {
		return v
	}
	if s.opts.STUNPort <= 0 {
		return ""
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		host = strings.Trim(host, "[]")
	}
	if host == "" {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(s.opts.STUNPort))
}

func (s *Server) relayInfo(r *http.Request) (addr, id string) {
	id = strings.TrimSpace(s.opts.RelayID)
	if id == "" {
		return "", ""
	}
	if v := strings.TrimSpace(s.opts.RelayAdvertise); v != "" {
		return v, id
	}
	port := s.opts.RelayPort
	if port <= 0 {
		port = s.opts.STUNPort
	}
	if port <= 0 {
		return "", ""
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return "", ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		host = strings.Trim(host, "[]")
	}
	if host == "" {
		return "", ""
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), id
}

func (s *Server) pruneLocked(now time.Time) {
	for id, rec := range s.peers {
		if now.Sub(rec.lastSeen) > s.opts.TTL {
			delete(s.peers, id)
		}
	}
}

func (s *Server) peersLocked(exclude string, limit int) []PeerEntry {
	if limit <= 0 || limit > MaxPeersPerResponse {
		limit = MaxPeersPerResponse
	}
	exclude = strings.ToLower(strings.TrimSpace(exclude))
	out := make([]PeerEntry, 0, len(s.peers))
	for _, rec := range s.peers {
		if exclude != "" && strings.ToLower(rec.entry.NodeID) == exclude {
			continue
		}
		entry := rec.entry
		entry.Addrs = append([]string(nil), rec.entry.Addrs...)
		out = append(out, entry)
	}
	// 按最近心跳排序，方便客户端优先连活跃节点；同时间按 node_id 固定顺序。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			a, b := out[j-1], out[j]
			if a.LastSeen > b.LastSeen || (a.LastSeen == b.LastSeen && a.NodeID <= b.NodeID) {
				break
			}
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.pruneLocked(s.now())
	n := len(s.peers)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peers": n})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	relay, relayID := s.relayInfo(r)
	writeJSON(w, http.StatusOK, ConfigResponse{
		Version:    ProtocolVersion,
		TTLSeconds: int(s.opts.TTL / time.Second),
		STUN:       s.stunAdvertise(r),
		Relay:      relay,
		RelayID:    relayID,
	})
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	exclude := strings.TrimSpace(r.URL.Query().Get("exclude"))
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	s.mu.Lock()
	s.pruneLocked(s.now())
	peers := s.peersLocked(exclude, limit)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, PeersResponse{Peers: peers, TTLSeconds: int(s.opts.TTL / time.Second)})
}

// handleIndex 按曲目键在在线节点的布隆过滤器里筛选可能持有该曲目的节点。
// 命中的节点仍是候选（布隆过滤器可能误判），客户端取到目录后再校验真实曲目键。
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少曲目键")
		return
	}
	if len(key) > 512 {
		writeErr(w, http.StatusBadRequest, "曲目键过长")
		return
	}
	exclude := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("exclude")))
	limit := 32
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > 100 {
		limit = 100
	}
	now := s.now()
	s.mu.Lock()
	s.pruneLocked(now)
	out := make([]IndexPeer, 0)
	for _, rec := range s.peers {
		if exclude != "" && strings.ToLower(rec.entry.NodeID) == exclude {
			continue
		}
		if len(rec.index) == 0 || !BloomContains(rec.index, key) {
			continue
		}
		out = append(out, IndexPeer{
			NodeID: rec.entry.NodeID, Name: rec.entry.Name, LastSeen: rec.entry.LastSeen,
		})
	}
	s.mu.Unlock()
	// 与 peersLocked 一致：最近心跳优先，其次按 node_id 固定顺序。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			a, b := out[j-1], out[j]
			if a.LastSeen > b.LastSeen || (a.LastSeen == b.LastSeen && a.NodeID <= b.NodeID) {
				break
			}
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	writeJSON(w, http.StatusOK, IndexResponse{Peers: out})
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func (s *Server) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "请求体过大")
		return
	}
	var req AnnounceRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	cardText := strings.TrimSpace(req.Card)
	if cardText == "" || len(cardText) > MaxCardBytes {
		writeErr(w, http.StatusBadRequest, "见面卡为空或过长")
		return
	}
	card, err := meeting.DecodeCard(cardText)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "见面卡校验失败")
		return
	}
	if card.Note == nil || !strings.Contains(*card.Note, "MusicNet") {
		writeErr(w, http.StatusForbidden, "不是 MusicNet 节点")
		return
	}
	if len(card.Addrs) == 0 || len(card.Addrs) > 32 {
		writeErr(w, http.StatusBadRequest, "见面卡地址数量非法")
		return
	}
	if _, err := meeting.CleanAddrList(card.Addrs); err != nil {
		writeErr(w, http.StatusBadRequest, "见面卡地址非法")
		return
	}

	id := strings.ToLower(card.NodeID)
	idx, err := DecodeIndex(req.Index)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "曲目摘要格式错误")
		return
	}
	entry := PeerEntry{
		NodeID: id,
		Card:   cardText,
		Addrs:  append([]string(nil), card.Addrs...),
	}
	if card.Name != nil {
		entry.Name = truncateRunes(strings.TrimSpace(*card.Name), 80)
	}

	now := s.now()
	s.mu.Lock()
	s.pruneLocked(now)
	if _, exists := s.peers[id]; !exists && len(s.peers) >= s.opts.MaxPeers {
		s.mu.Unlock()
		writeErr(w, http.StatusServiceUnavailable, "发现服务器节点已满")
		return
	}
	entry.LastSeen = now.UnixMilli()
	s.peers[id] = &peerRecord{entry: entry, lastSeen: now, index: idx}
	peers := s.peersLocked(id, MaxPeersPerResponse)
	s.mu.Unlock()

	relay, relayID := s.relayInfo(r)
	writeJSON(w, http.StatusOK, AnnounceResponse{
		OK:         true,
		TTLSeconds: int(s.opts.TTL / time.Second),
		STUN:       s.stunAdvertise(r),
		Relay:      relay,
		RelayID:    relayID,
		Peers:      peers,
	})
}
