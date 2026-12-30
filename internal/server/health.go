package server

import (
	"fmt"
	"net/http"
	"time"

	"musicnet/internal/fingerprint"
	"musicnet/internal/hostcore"
	"musicnet/internal/p2p"
)

type healthCheck struct {
	ID     string `json:"id"`
	Level  string `json:"level"` // ok | warn | error | info
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type p2pHealthMetrics struct {
	PeersOnline        int    `json:"peers_online"`
	PeersTotal         int    `json:"peers_total"`
	DiscoveryEnabled   bool   `json:"discovery_enabled"`
	DiscoveryLastAt    int64  `json:"discovery_last_at"`
	DiscoveryError     string `json:"discovery_error,omitempty"`
	PublicAddr         string `json:"public_addr,omitempty"`
	RelayAddr          string `json:"relay_addr,omitempty"`
	RelayAt            int64  `json:"relay_at"`
	RelayError         string `json:"relay_error,omitempty"`
	LastPublishAt      int64  `json:"last_publish_at"`
	LastPublishErr     string `json:"last_publish_err,omitempty"`
	Seeding            bool   `json:"seeding"`
	SeedLimitKB        int    `json:"seed_upload_limit_kb"`
	SeedScheduleOn     bool   `json:"seed_schedule_enabled"`
	SeedScheduleActive bool   `json:"seed_schedule_active"`
	TodayUploadBytes   int64  `json:"today_upload_bytes"`
	TodayUploadPoints  int    `json:"today_upload_points"`
	TodayUploadCalls   int    `json:"today_upload_calls"`
	TodayDownloadBytes int64  `json:"today_download_bytes"`
	TodayP2PBytes      int64  `json:"today_p2p_bytes"`
	TodayOnlineBytes   int64  `json:"today_online_bytes"`
	CacheTracks        int    `json:"cache_tracks"`
	CacheManagedBytes  int64  `json:"cache_managed_bytes"`
	CacheLimitBytes    int64  `json:"cache_limit_bytes"`
	CacheHits          int64  `json:"cache_hits"`
	CacheMisses        int64  `json:"cache_misses"`
	CacheEvictions     int64  `json:"cache_evictions"`
	CacheEvictedBytes  int64  `json:"cache_evicted_bytes"`
	OfflineTotal       int    `json:"offline_total"`
	OfflineCached      int    `json:"offline_cached"`
	OfflineMissing     int    `json:"offline_missing"`
	OfflineFailed      int    `json:"offline_failed"`
}

type p2pHealthReport struct {
	GeneratedAt int64            `json:"generated_at"`
	Overall     string           `json:"overall"` // ok | warn | error
	Summary     string           `json:"summary"`
	Checks      []healthCheck    `json:"checks"`
	Metrics     p2pHealthMetrics `json:"metrics"`
}

func (s *Server) noteDownload(origin string, n int64) {
	if s == nil || n <= 0 {
		return
	}
	s.statMu.Lock()
	day := time.Now().Format("2006-01-02")
	if s.statDay != day {
		s.statDay = day
		s.statDownloadBytes, s.statP2PBytes, s.statOnlineBytes = 0, 0, 0
	}
	s.statDownloadBytes += n
	if origin == "p2p" {
		s.statP2PBytes += n
	} else {
		s.statOnlineBytes += n
	}
	s.statMu.Unlock()
}

func (s *Server) todayDownloadStats() (total, p2pBytes, onlineBytes int64) {
	s.statMu.Lock()
	defer s.statMu.Unlock()
	if s.statDay != time.Now().Format("2006-01-02") {
		return 0, 0, 0
	}
	return s.statDownloadBytes, s.statP2PBytes, s.statOnlineBytes
}

// handleP2PHealth 汇总节点连通性、做种、缓存与今日流量，给出可读的自检结论。
func (s *Server) handleP2PHealth(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	rep := p2pHealthReport{GeneratedAt: now.UnixMilli(), Overall: "ok"}
	checks := []healthCheck{}
	m := p2pHealthMetrics{}
	cfg := s.d.Settings.Get()
	m.Seeding = cfg.Seeding
	m.SeedLimitKB = cfg.SeedUploadLimitKB
	m.SeedScheduleOn = cfg.SeedScheduleEnabled

	var st *p2p.Status
	var contrib p2p.Contribution
	if s.d.P2P != nil {
		got := s.d.P2P.Status()
		st = &got
		contrib = s.d.P2P.Contribution()
		m.PeersOnline = st.PeersOnline
		m.DiscoveryEnabled = st.DiscoveryEnabled
		m.DiscoveryLastAt = st.DiscoveryLastAt
		m.DiscoveryError = st.DiscoveryError
		m.PublicAddr = st.PublicAddr
		m.RelayAddr = st.DiscoveryRelayAddr
		m.RelayAt = st.DiscoveryRelayAt
		m.RelayError = st.DiscoveryRelayError
		m.LastPublishAt = st.LastPublishAt
		m.LastPublishErr = st.LastPublishErr
		m.Seeding = st.Seeding
		m.SeedLimitKB = st.SeedUploadLimitKB
		m.SeedScheduleOn = st.SeedScheduleEnabled
		m.SeedScheduleActive = st.SeedScheduleActive
		peers := s.d.P2P.Peers()
		m.PeersTotal = len(peers)

		checks = append(checks, healthCheck{ID: "p2p", Level: "ok", Title: "P2P 节点", Detail: fmt.Sprintf("已启动 · UDP 端口 %d · 节点 %s", st.UDPPort, shortID(st.NodeID))})
		// 公网发现
		switch {
		case !st.DiscoveryEnabled:
			checks = append(checks, healthCheck{ID: "discovery", Level: "warn", Title: "公网发现", Detail: "未配置公网发现服务器，当前只能通过局域网或手动见面卡互联"})
		case st.DiscoveryError != "":
			checks = append(checks, healthCheck{ID: "discovery", Level: "error", Title: "公网发现", Detail: "登记失败：" + st.DiscoveryError})
		case st.DiscoveryLastAt == 0:
			checks = append(checks, healthCheck{ID: "discovery", Level: "warn", Title: "公网发现", Detail: "尚未完成首次登记，正在等待公网发现服务器响应"})
		case now.Sub(time.UnixMilli(st.DiscoveryLastAt)) > 15*time.Minute:
			checks = append(checks, healthCheck{ID: "discovery", Level: "warn", Title: "公网发现", Detail: fmt.Sprintf("上次成功登记在 %s，可能网络波动或发现服务器不可达", time.UnixMilli(st.DiscoveryLastAt).Format("15:04"))})
		default:
			checks = append(checks, healthCheck{ID: "discovery", Level: "ok", Title: "公网发现", Detail: fmt.Sprintf("已登记 · 发现 %d 个公网节点", st.DiscoveryPeers)})
		}
		// NAT / STUN
		if st.PublicAddr != "" {
			checks = append(checks, healthCheck{ID: "nat", Level: "ok", Title: "NAT / 公网映射", Detail: "STUN 探测成功，公网 UDP 地址 " + st.PublicAddr})
		} else {
			checks = append(checks, healthCheck{ID: "nat", Level: "warn", Title: "NAT / 公网映射", Detail: "未获得公网 UDP 映射，跨网络连接可能需要依赖中继或端口映射"})
		}
		// 中继
		switch {
		case st.DiscoveryRelayError != "":
			checks = append(checks, healthCheck{ID: "relay", Level: "warn", Title: "中继通道", Detail: "中继报到失败：" + st.DiscoveryRelayError})
		case st.DiscoveryRelayAt > 0 && st.DiscoveryRelayAddr != "":
			checks = append(checks, healthCheck{ID: "relay", Level: "ok", Title: "中继通道", Detail: "已向中继 " + st.DiscoveryRelayAddr + " 报到，可作为直连失败的兜底"})
		case st.DiscoveryEnabled:
			checks = append(checks, healthCheck{ID: "relay", Level: "warn", Title: "中继通道", Detail: "尚未向中继报到，直连失败时暂时没有中继兜底"})
		}
		// 在线节点
		if st.PeersOnline > 0 {
			checks = append(checks, healthCheck{ID: "peers", Level: "ok", Title: "在线节点", Detail: fmt.Sprintf("%d 个节点在线（共发现 %d 个）", st.PeersOnline, m.PeersTotal)})
		} else if m.PeersTotal > 0 {
			checks = append(checks, healthCheck{ID: "peers", Level: "warn", Title: "在线节点", Detail: fmt.Sprintf("已记录 %d 个节点但当前都不在线，取歌会回落在线音源", m.PeersTotal)})
		} else {
			checks = append(checks, healthCheck{ID: "peers", Level: "warn", Title: "在线节点", Detail: "尚未发现其他节点，取歌会直接回落在线音源"})
		}
		// 发布
		if st.LastPublishErr != "" {
			checks = append(checks, healthCheck{ID: "publish", Level: "warn", Title: "目录发布", Detail: "最近一次发布告警：" + st.LastPublishErr})
		} else if st.LastPublishAt > 0 {
			checks = append(checks, healthCheck{ID: "publish", Level: "ok", Title: "目录发布", Detail: fmt.Sprintf("最近发布于 %s，共共享 %d 个文件", time.UnixMilli(st.LastPublishAt).Format("15:04"), st.PublishedFiles)})
		} else {
			checks = append(checks, healthCheck{ID: "publish", Level: "ok", Title: "目录发布", Detail: "尚未发布，启动后会自动发布本机曲库"})
		}
	} else {
		checks = append(checks, healthCheck{ID: "p2p", Level: "warn", Title: "P2P 节点", Detail: "P2P 节点未启用，当前为纯本地播放器模式"})
	}

	// 做种与积分
	switch {
	case !m.Seeding:
		checks = append(checks, healthCheck{ID: "seeding", Level: "warn", Title: "做种与积分", Detail: "做种已关闭，其他节点无法从本机取歌，也不会增加流量积分"})
	case m.SeedScheduleOn && !m.SeedScheduleActive:
		checks = append(checks, healthCheck{ID: "seeding", Level: "warn", Title: "做种与积分", Detail: "当前不在做种时段，音频上传已暂停，不会增加流量积分"})
	default:
		detail := "正在做种，可为其他节点供源并累积流量积分"
		if m.SeedLimitKB > 0 {
			detail += fmt.Sprintf("（上传限速 %d KB/s）", m.SeedLimitKB)
		}
		checks = append(checks, healthCheck{ID: "seeding", Level: "ok", Title: "做种与积分", Detail: detail})
	}
	if cfg.SeedWhitelistEnabled {
		wlCount := 0
		if st != nil {
			wlCount = st.SeedWhitelistCount
		}
		if wlCount > 0 {
			checks = append(checks, healthCheck{ID: "whitelist", Level: "ok", Title: "做种白名单", Detail: fmt.Sprintf("仅共享白名单歌单（当前允许 %d 首音频）", wlCount)})
		} else {
			checks = append(checks, healthCheck{ID: "whitelist", Level: "warn", Title: "做种白名单", Detail: "已开启做种白名单但当前没有可共享的音频，请把歌单加入白名单或开启包含本地曲库"})
		}
	}

	// 缓存与离线歌单
	cnt := s.d.Cache.Counters()
	m.CacheHits, m.CacheMisses = cnt.Hits, cnt.Misses
	m.CacheEvictions, m.CacheEvictedBytes = cnt.Evictions, cnt.EvictedBytes
	m.CacheTracks, _ = s.d.Cache.Stats()
	m.CacheManagedBytes = s.d.Cache.ManagedBytes()
	m.CacheLimitBytes = s.d.Cache.MaxBytes()
	off := s.offlineReport()
	m.OfflineTotal = off.Task.Total
	m.OfflineCached = off.Task.Cached
	m.OfflineMissing = off.Task.Missing
	m.OfflineFailed = off.Task.Failed

	cacheDetail := fmt.Sprintf("已缓存 %d 首 · 占用 %s", m.CacheTracks, fmtBytes(m.CacheManagedBytes))
	if m.CacheLimitBytes > 0 {
		cacheDetail += " / " + fmtBytes(m.CacheLimitBytes)
	}
	cacheDetail += fmt.Sprintf(" · 播放准备命中 %d / 未命中 %d", cnt.Hits, cnt.Misses)
	if cnt.Evictions > 0 {
		cacheDetail += fmt.Sprintf(" · 已自动淘汰 %d 首（释放 %s）", cnt.Evictions, fmtBytes(cnt.EvictedBytes))
	}
	cacheLevel := "ok"
	if m.CacheLimitBytes > 0 && m.CacheManagedBytes >= m.CacheLimitBytes {
		cacheLevel = "warn"
		cacheDetail += " · 已达上限，新增缓存会清理最久未使用的内容"
	} else if m.CacheLimitBytes > 0 && float64(m.CacheManagedBytes) >= float64(m.CacheLimitBytes)*0.9 {
		cacheLevel = "warn"
		cacheDetail += " · 已接近容量上限"
	}
	if len(off.Playlists) > 0 {
		cacheDetail += fmt.Sprintf(" · 离线歌单 %d 个（%d/%d 首就绪）", len(off.Playlists), m.OfflineCached, m.OfflineTotal)
		if m.OfflineFailed > 0 {
			cacheLevel = "warn"
			cacheDetail += fmt.Sprintf("，%d 首失败待重试", m.OfflineFailed)
		}
	}
	checks = append(checks, healthCheck{ID: "cache", Level: cacheLevel, Title: "缓存与离线", Detail: cacheDetail})

	// 音频指纹与同曲复用
	fpTotal := s.d.Cache.FingerprintCount()
	if !fingerprint.Available() {
		checks = append(checks, healthCheck{ID: "fingerprint", Level: "warn", Title: "音频指纹", Detail: "未检测到 ffmpeg，跨源同曲指纹复用暂不可用（不影响正常播放）；安装 ffmpeg 并加入 PATH 后重启即可启用"})
	} else {
		pending := len(s.d.Cache.UnfingerprintedHashes())
		fpDetail := fmt.Sprintf("ffmpeg 可用 · 已生成 %d 个音频指纹", fpTotal)
		if pending > 0 {
			fpDetail += fmt.Sprintf(" · 还有 %d 首待补算（可在「重复歌曲」卡片后台补算）", pending)
		}
		checks = append(checks, healthCheck{ID: "fingerprint", Level: "ok", Title: "音频指纹", Detail: fpDetail})
	}
	if herr := hostcore.LastHostError(); herr != "" {
		checks = append(checks, healthCheck{ID: "host", Level: "warn", Title: "统一 Yao 宿主", Detail: "宿主侧车启动曾失败：" + herr})
	}

	// 今日流量
	m.TodayUploadCalls = contrib.TodayCalls
	m.TodayUploadBytes = contrib.TodayBytes
	m.TodayUploadPoints = contrib.TodayPoints
	m.TodayDownloadBytes, m.TodayP2PBytes, m.TodayOnlineBytes = s.todayDownloadStats()
	if st != nil {
		traffic := fmt.Sprintf("今日做种上传 %s（%d 积分） · 本机下载 %s", fmtBytes(m.TodayUploadBytes), m.TodayUploadPoints, fmtBytes(m.TodayDownloadBytes))
		if m.TodayDownloadBytes > 0 {
			traffic += fmt.Sprintf("（P2P %s / 在线 %s）", fmtBytes(m.TodayP2PBytes), fmtBytes(m.TodayOnlineBytes))
		}
		checks = append(checks, healthCheck{ID: "traffic", Level: "ok", Title: "今日流量", Detail: traffic})
	}

	rep.Metrics = m
	rep.Checks = checks
	warns, errs := 0, 0
	for _, c := range checks {
		switch c.Level {
		case "error":
			errs++
		case "warn":
			warns++
		}
	}
	switch {
	case errs > 0:
		rep.Overall = "error"
		rep.Summary = fmt.Sprintf("发现 %d 项需要处理的问题", errs)
	case warns > 0:
		rep.Overall = "warn"
		rep.Summary = fmt.Sprintf("基本可用，有 %d 项提示可关注", warns)
	default:
		rep.Overall = "ok"
		rep.Summary = "节点运行正常"
	}
	writeJSON(w, http.StatusOK, rep)
}

func fmtBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		exp++
		div *= unit
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
