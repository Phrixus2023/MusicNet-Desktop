// Package p2p 把 MusicNet 接入 Yao 网络（进程内嵌入 yaocore）。
//
// 复用的 Yao 能力：
//   - node        身份 / 加密握手 / UDP 打洞 / 会话
//   - dht         Kademlia 路由 + 值存储（NodeBridge.Publish / Fetch / Call）
//   - chunk       内容寻址分块分发（32KB 块 + SHA-256 清单 + DHT 发布）
//   - mdns        局域网零配置发现（_yao._udp.local，与 yaod/yaoapp 互通）
//
// 注意：Yao 的 workspace（共享目录清单）带「开放格式白名单」执法闸，
// ScanFolder 只放行文本/图片，二进制音频会被拒绝；所以 MusicNet 不走
// workspace 目录共享，而是直接用更底层的 chunk 内容寻址层发布二进制：
// 每个音频分段与 catalog.json 都是一个 chunk 文件（块 key = chunk:<块哈希>，
// 清单 key = file:<整文件哈希>，清单由本节点 Ed25519 私钥签名）。
//
// MusicNet 自己的约定：
//   - 本地缓存目录：catalog.json + audio/<sha256>.pN（每段 ≤ 16MB）；
//   - 目录指针：DHT 键 "musicnet:catalog:<nodeID>" → {node, hash, size}，
//     指向内容寻址的 catalog.json（按需刷新，体积不受单值预算限制）；
//   - 在线节点 = 已知节点且会话可达；直问对端取目录指针并验签得其曲目索引；
//   - 取歌时按目录里的分段哈希逐段取回（每块校验 SHA-256、每段校验整段哈希、
//     最后校验整曲 SHA-256）；取到后落本地缓存并重新发布目录（leech → seed）。
package p2p

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"musicnet/internal/hostcore/yaochunk"
	"musicnet/internal/hostcore/yaodht"
	"musicnet/internal/hostcore/yaoidentity"
	"musicnet/internal/hostcore/yaomeeting"
	nodepkg "musicnet/internal/hostcore/yaonode"

	"musicnet/internal/artist"
	"musicnet/internal/cache"
	"musicnet/internal/model"
)

const (
	manifestTTL  = 2 * time.Hour
	refreshEvery = 25 * time.Minute
	// audioPartRepublishAfter：音频分段上次发布不足该时长时，下次发布直接复用其清单与块索引（
	// TTL 2 小时，留出 45 分钟安全余量），只重新发布新增/变更的分段。
	audioPartRepublishAfter = 75 * time.Minute
	catalogFreshFor         = 60 * time.Second
	catalogLookupBudget     = 1200 * time.Millisecond
	catalogFailBackoff      = 15 * time.Second
	catalogLookupWorkers    = 8
	maxCatalogBytes         = 8 << 20
	maxTrackBytes           = cache.MaxTrackBytes
	// maxPartBytes 与缓存分段大小一致：16MB 一段 → 512 个 32KB 块，
	// chunk 清单约 34KB，仍在单帧 RPC 预算（≈44KB）内。
	maxPartBytes = cache.PartSize

	catalogKeyPrefix  = "musicnet:catalog:"
	playlistKeyPrefix = "musicnet:playlists:"
	maxPlaylistBytes  = 8 << 20
	// playlistIndexVersion=2：索引只放歌单摘要与前三首预览，每份歌单的完整曲目按内容哈希单独发布，
	// 打开/导入某份歌单时才取它自己的那一份，避免一个节点几千首歌把列表拖到几 MB。
	playlistIndexVersion = 2
	playlistPreviewCount = 3
)

// catalogKey 返回某节点曲目索引指针的 DHT 键。
func catalogKey(owner string) string { return catalogKeyPrefix + owner }

// playlistKey 返回某节点共享歌单索引指针的 DHT 键。
func playlistKey(owner string) string { return playlistKeyPrefix + owner }

// SharedTrack 是随歌单共享出去的曲目快照（含 Raw，便于对端在无法 P2P 取回时走在线音源解析）。
type SharedTrack struct {
	Key      string `json:"key"`
	Source   string `json:"source"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
	Duration int    `json:"duration,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Ext      string `json:"ext,omitempty"`
	Bitrate  int    `json:"bitrate,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Link     string `json:"link,omitempty"`
	Raw      string `json:"raw,omitempty"`
}

// SharedPlaylist 是节点公开分享的一份本地歌单（用户在「列表」里自己的列表）。
// v2 索引里 Tracks 只保留前几首用于卡片预览，完整曲目见 DetailHash 指向的 PlaylistDetail；
// v1 旧快照 Tracks 就是完整曲目（DetailHash 为空）。
type SharedPlaylist struct {
	ID         string        `json:"id"` // 创建者本机的列表键，如 local:xxx
	Name       string        `json:"name"`
	Cover      string        `json:"cover,omitempty"`
	TrackCount int           `json:"track_count"`
	UpdatedAt  int64         `json:"updated_at"`
	Tracks     []SharedTrack `json:"tracks,omitempty"`
	DetailHash string        `json:"detail_hash,omitempty"` // gzip(PlaylistDetail JSON) 的 SHA-256 hex
	DetailSize int64         `json:"detail_size,omitempty"` // gzip 后字节数（chunk 清单校验用）
}

// PlaylistDetail 是一份共享歌单的完整曲目内容，gzip 压缩后单独按内容哈希发布。
type PlaylistDetail struct {
	Version    int           `json:"version"`
	Node       string        `json:"node"`
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Cover      string        `json:"cover,omitempty"`
	UpdatedAt  int64         `json:"updated_at"`
	TrackCount int           `json:"track_count"`
	Tracks     []SharedTrack `json:"tracks"`
}

// PlaylistSnapshot 是一个节点全部共享歌单的索引（内容寻址发布到 Yao 网络）。
type PlaylistSnapshot struct {
	Version   int              `json:"version"`
	Node      string           `json:"node"`
	UpdatedAt int64            `json:"updated_at"`
	Playlists []SharedPlaylist `json:"playlists"`
}

// RemotePlaylist 是聚合视图里的一条共享歌单（带所属节点信息）。
type RemotePlaylist struct {
	OwnerID    string        `json:"owner_id"`
	OwnerName  string        `json:"owner_name"`
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Cover      string        `json:"cover,omitempty"`
	TrackCount int           `json:"track_count"`
	UpdatedAt  int64         `json:"updated_at"`
	Preview    []string      `json:"preview,omitempty"`
	Tracks     []SharedTrack `json:"-"`
}

// catalogPointer 是 DHT 里的小指针值，指向内容寻址的 catalog.json。
type catalogPointer struct {
	Node      string `json:"node"`
	Hash      string `json:"hash"` // catalog.json 的 SHA-256 hex
	Size      int64  `json:"size"`
	UpdatedAt int64  `json:"updated_at"`
}

// fetchFn 把函数适配成 chunk.Fetcher。
type fetchFn func(key string) ([]byte, error)

func (f fetchFn) Fetch(key string) ([]byte, error) { return f(key) }

// Config 是 P2P 服务的启动参数。
type Config struct {
	Dir         string       // 状态目录：identity.json / card.txt / peers.json
	DataDir     string       // 数据目录（更新包与更新记录存放于其下的 updates/）
	ShareDir    string       // 共享目录（兼容旧调用；Store 非空时以 Store 当前目录为准）
	Store       *cache.Store // 缓存库（支持热切换目录与读取外部本地曲目，发布时优先使用）
	UDPPort     int          // 0 = 随机
	Name        string       // 节点显示名（写进见面卡）
	Version     string       // 当前程序版本（用于更新比较）
	DisableMDNS bool
	// DiscoveryURL 是公网节点发现服务器（如 http://1.2.3.4:8787 或 https://musicnet.example.com）；
	// 为空时仅使用局域网 mDNS + 手动见面卡。
	DiscoveryURL string
	// DiscoverySTUN 可显式指定 STUN 地址（host:port）；为空时使用发现服务器下发的 STUN 地址。
	DiscoverySTUN string
	// DiscoveryInterval 是公网登记/拉取周期；<=0 时默认 45 秒。
	DiscoveryInterval time.Duration
	// RelayOnly 表示本节点作为公网中继/更新源运行：启用 Yao 中继转发，不参与 mDNS 与主动拨号，
	// 但仍可登记到发现服务，让旧客户端通过发现列表直接连上来拉取更新包。
	RelayOnly bool
	// AdvertiseAddr 是写入本机见面卡的固定可达地址（如公网种子 udp/110.41.133.112:3478），
	// 用于本机不在 NAT 后、但自动探测不到公网地址的场景。
	AdvertiseAddr string
	Logf          func(format string, args ...any)
	// LocalPlaylists 返回本机当前要公开分享的歌单快照（由上层从本地曲库读取）；
	// 为 nil 时不发布歌单索引。
	LocalPlaylists func() ([]SharedPlaylist, error)
	// LocalActivities 返回本机收藏/列表相关歌手中已缓存的动态（由上层从本地动态缓存读取）；
	// 为 nil 时不发布动态快照。
	LocalActivities func() []artist.Activity
}

// Peer 是对外展示的节点视图。
type Peer struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Addrs         []string `json:"addrs,omitempty"`
	Source        string   `json:"source"` // mdns | manual | session（入站会话）
	Online        bool     `json:"online"`
	Session       string   `json:"session"`
	LastSeen      int64    `json:"last_seen"`
	CatalogTracks int      `json:"catalog_tracks"`
	CatalogAt     int64    `json:"catalog_at"`
	CatalogError  string   `json:"catalog_error,omitempty"`
	Manual        bool     `json:"manual"`
}

// Status 是节点状态摘要。
type Status struct {
	Enabled        bool   `json:"enabled"`
	NodeID         string `json:"node_id"`
	Name           string `json:"name"`
	UDPPort        int    `json:"udp_port"`
	Card           string `json:"card"`
	PeersOnline    int    `json:"peers_online"`
	LastPublishAt  int64  `json:"last_publish_at"`
	LastPublishErr string `json:"last_publish_err,omitempty"`
	PublishedFiles int    `json:"published_files"`
	Publishing     bool   `json:"publishing"`
	Seeding        bool   `json:"seeding"`
	MDNS           bool   `json:"mdns"`
	// 公网发现状态（通过一个轻量发现服务器交换签名见面卡）。
	DiscoveryEnabled bool   `json:"discovery_enabled"`
	DiscoveryURL     string `json:"discovery_url,omitempty"`
	DiscoveryPeers   int    `json:"discovery_peers"`
	DiscoveryLastAt  int64  `json:"discovery_last_at,omitempty"`
	DiscoveryError   string `json:"discovery_error,omitempty"`
	PublicAddr       string `json:"public_addr,omitempty"`
	// 中继报到状态（发现服务器同时提供 STUN/中继时）。
	DiscoveryRelayAddr  string `json:"discovery_relay_addr,omitempty"`
	DiscoveryRelayAt    int64  `json:"discovery_relay_at,omitempty"`
	DiscoveryRelayError string `json:"discovery_relay_error,omitempty"`
	// 做种限速与时段状态（详见 seedcontrol.go）。
	SeedUploadLimitKB    int    `json:"seed_upload_limit_kb"`
	SeedScheduleEnabled  bool   `json:"seed_schedule_enabled"`
	SeedScheduleStart    string `json:"seed_schedule_start,omitempty"`
	SeedScheduleEnd      string `json:"seed_schedule_end,omitempty"`
	SeedScheduleActive   bool   `json:"seed_schedule_active"`
	SeedWhitelistEnabled bool   `json:"seed_whitelist_enabled"`
	SeedWhitelistCount   int    `json:"seed_whitelist_count"`
}

// Provider 表示“某个在线节点拥有这首歌”。
type Provider struct {
	PeerID   string
	PeerName string
	Meta     *cache.Meta
	// CrossSource 为 true 表示这是跨音源同曲匹配：对端目录里的条目键与请求的曲目键不同。
	CrossSource bool
}

// TrackQuery 是一次取歌请求。Key 是请求方的曲目键（如 kuwo:324352）；
// 其余元数据用于精确键未命中时，在在线节点目录中按「歌名 + 歌手 + 时长(+专辑)」匹配同一录音。
type TrackQuery struct {
	Key      string
	Title    string
	Artist   string
	Album    string
	Duration int // 秒
}

// FetchResult 是从 P2P 取回的一首歌。
type FetchResult struct {
	Data     []byte
	Meta     cache.Meta
	PeerID   string
	PeerName string
	// CrossSource 为 true 表示音频来自对端另一音源的同曲条目（Meta.Key 与请求键不同）。
	CrossSource bool
}

// TrackProgress 报告取回进度（stage: p2p_catalog / p2p_fetch）。
type TrackProgress func(stage string, done, total int)

// TrackSink 接收 P2P 取回的音频流：每取回一个已校验的块就调用一次 Write，
// 让上层可以在整首校验完成前边下载边播放。Begin 可能因切换提供者而被多次调用。
type TrackSink interface {
	Begin(total int64, ext string)
	Write(p []byte) error
	Abort(err error)
}

type peerState struct {
	id            string
	name          string
	addrs         []string
	cardText      string
	card          *meeting.Card
	source        string
	manual        bool
	lastSeen      int64
	catalog       *cache.Catalog
	catalogAt     time.Time
	catalogErr    string
	catalogFailAt time.Time
	playlists     *PlaylistSnapshot
	plAt          time.Time
	plErr         string
	activities    *ActivitySnapshot
	actAt         time.Time
	actErr        string
	dialing       bool
	failCount     int
}

// ConnLogEntry 是一条节点连接记录，用于在客户端「节点」页直接展示直连/中继情况。
// Route 取值：lan（局域网直连）、direct（打洞直连）、relay（经公网中继）、fail（连接失败）、offline（连续离线被清理）。
type ConnLogEntry struct {
	At       int64  `json:"at"`
	PeerID   string `json:"peer_id"`
	PeerName string `json:"peer_name,omitempty"`
	Route    string `json:"route"`
	OK       bool   `json:"ok"`
	Addr     string `json:"addr,omitempty"`
}

const connLogCap = 200

// Service 是嵌入在 MusicNet 进程内的 Yao 节点。
type Service struct {
	cfg      Config
	identity *identity.Identity
	node     *nodepkg.Node
	br       *dht.NodeBridge
	params   dht.LookupParams
	cardMu   sync.RWMutex
	cardText string

	// 公网发现循环与状态（见 discovery.go）。
	discMu         sync.Mutex
	discURL        string
	discCancel     context.CancelFunc
	discLastAt     int64
	discErr        string
	discPeers      int
	discPublicAddr string
	discRelayAddr  string
	discRelayID    string
	discRelayAt    int64
	discRelayErr   string
	discKick       chan struct{}

	// 本机曲目摘要（布隆过滤器），随公网发现登记一起上报；只含曲目键的哈希位图，不含曲目名称。
	indexMu      sync.RWMutex
	catalogIndex []byte

	store          *dht.Store
	mu             sync.Mutex
	peers          map[string]*peerState
	catCallMu      sync.Mutex
	catCalls       map[string]*catalogFetchCall
	lastPublishAt  int64
	lastPublishErr string
	publishedFiles int
	publishing     bool
	seeding        bool
	// 做种上传限速与时段控制（详见 seedcontrol.go）。
	seedCtlMu           sync.RWMutex
	seedUploadLimitKB   int
	seedScheduleEnabled bool
	seedScheduleStart   string
	seedScheduleEnd     string
	seedStartMin        int
	seedEndMin          int
	seedLimiter         *uploadLimiter
	serveSem            chan struct{}
	audioTouchMu        sync.Mutex
	audioTouch          map[string]int64

	// 做种白名单：仅允许白名单歌单（及可选本地曲库）的音频哈希对外供块与发布。
	seedWhitelistMu      sync.RWMutex
	seedWhitelistEnabled bool
	seedAllowedHashes    map[string]bool
	// 已发布音频分段的缓存（哈希 → 发布时间与供块索引），用于增量发布跳过未变更分段。
	publishedParts map[string]*audioPartCache

	publishMu    sync.Mutex
	plPublishMu  sync.Mutex
	actPublishMu sync.Mutex
	actLastHash  string
	actLastAt    time.Time
	pubCh        chan struct{}
	pubListCh    chan struct{}
	actPubCh     chan struct{}
	closed       chan struct{}
	closeOnce    sync.Once
	stopMDNS     func()

	// 统一宿主按需供值回调（音频块懒加载）：本机回环 HTTP 地址与服务。
	providerMu  sync.Mutex
	providerSrv *http.Server
	providerLn  net.Listener
	providerURL string

	// 贡献记录：本机发布出去的内容键 → 曲目信息；对端 FindValue 取走时记一笔并计积分。
	serveKeysMu sync.RWMutex
	serveKeys   map[string]serveKeyTarget

	// 音频分段分块按需从磁盘读取提供，不再整段放进 DHT 内存存储：
	// 每个 chunk StoreKey → 缓存分段位置；避免音频缓存把进程内存顶到 2GB。
	audioServeMu sync.RWMutex
	audioServe   map[string]audioChunkRef

	contribMu     sync.Mutex
	contribFile   contribFile
	contribPath   string
	pendingServes map[string]*pendingServe
	contribTimer  *time.Timer

	peerPerfMu sync.Mutex
	peerPerf   map[string]*peerPerf
	partialDir string

	// 单曲 P2P 取用热度（近 7 天统计，发布到 DHT 供在线节点汇总，详见 heat.go）。
	heatMu        sync.Mutex
	heatFile      heatFile
	heatPath      string
	heatPublishMu sync.Mutex
	heatPubCh     chan struct{}
	heatCacheMu   sync.Mutex
	heatCacheAt   time.Time
	heatCache     *HeatSummary

	// 网络正在听：本机当前播放摘要与在线节点汇总（详见 nowplaying.go）。
	nowMu        sync.Mutex
	nowShare     bool
	nowLocal     nowPlayingDoc
	nowPublishMu sync.Mutex
	nowPubCh     chan struct{}
	nowCacheMu   sync.Mutex
	nowCacheAt   time.Time
	nowCache     *NowPlayingSummary

	// 最近的节点连接记录（内存环形缓冲，最新在末尾；详见 recordConn / ConnLog）。
	connMu  sync.Mutex
	connLog []ConnLogEntry

	// 更新包分发状态（P2P 更新，见 update.go）。
	upd              updateState
	updPublishMu     sync.Mutex
	updateServeMu    sync.RWMutex
	updateServeKeys  map[string]updateServeTarget
	updHistMu        sync.Mutex
	updHist          updateHistoryFile
	updHistPath      string
	updPendingServes map[string]*pendingUpdateServe
	updHistTimer     *time.Timer
}

type nodeSender struct{ n *nodepkg.Node }

func (s *nodeSender) Send(nodeIDHex string, msg []byte) error { return s.n.Send(nodeIDHex, msg) }

// bridgePublisher 把对象写入本机 DHT 存储，由在线节点直接响应其他节点的 FindValue 拉取。
// 不做全网 STORE 广播：逐块广播会被对端入站限速拖慢甚至卡在超时上，导致"正在后台自动发布"
// 长时间不结束；在线节点的本机存储始终可被直问取回。
type bridgePublisher struct{ s *Service }

func (p *bridgePublisher) Publish(key string, value []byte, ttl time.Duration) (int, error) {
	if p.s == nil || p.s.br == nil || p.s.br.Store == nil {
		return 0, errors.New("本地存储不可用")
	}
	if !p.s.br.Store.Put(dht.StoreKey(key), value, ttl) {
		return 0, errors.New("本地存储写入失败")
	}
	return 1, nil
}

func (p *bridgePublisher) Fetch(key string) ([]byte, error) {
	if p.s != nil && p.s.br != nil && p.s.br.Store != nil {
		if v, ok := p.s.br.Store.Get(dht.StoreKey(key)); ok && len(v) > 0 {
			return v, nil
		}
	}
	return p.s.br.Fetch(key, p.s.params)
}

// audioChunkRef 记录一个已发布的音频块在本地缓存分段里的位置。
// DHT 只保存体积很小的清单；音频块收到 FindValue 时再按偏移从磁盘读 32KB。
type audioChunkRef struct {
	trackHash string
	part      cache.Part
	offset    int64
	length    int
	hash      string
	target    serveKeyTarget
}

// audioDiskPublisher 发布音频分段时跳过块数据入库（块在磁盘上按需读取），
// 只把清单等小对象写入 DHT 内存存储。
type audioDiskPublisher struct {
	base   *bridgePublisher
	chunks map[string]audioChunkRef
}

func (p *audioDiskPublisher) Publish(key string, value []byte, ttl time.Duration) (int, error) {
	if strings.HasPrefix(key, "chunk:") {
		if _, ok := p.chunks[dht.StoreKey(key)]; !ok {
			return 0, fmt.Errorf("未登记音频块: %s", key)
		}
		if p.base != nil && p.base.s != nil {
			p.base.s.registerProvider(key)
		}
		return 1, nil
	}
	return p.base.Publish(key, value, ttl)
}

func (p *audioDiskPublisher) Fetch(key string) ([]byte, error) { return p.base.Fetch(key) }

func (s *Service) setAudioServeKeys(keys map[string]audioChunkRef) {
	if s == nil {
		return
	}
	s.audioServeMu.Lock()
	s.audioServe = keys
	s.audioServeMu.Unlock()
}

// handleLocalAudioFindValue 拦截其他节点对音频块的 FindValue，按需从磁盘读取并直接回包。
// 读取、限速等待与回包放到独立 worker 中执行，避免慢速上传阻塞节点事件循环。
// 返回 true 表示已处理（无论回包是否发送成功），消息不再交给 DHT 的通用处理。
func (s *Service) handleLocalAudioFindValue(fromNode string, msg []byte) bool {
	if s == nil || s.node == nil || s.cfg.Store == nil || s.br == nil {
		return false
	}
	rpc, err := dht.UnmarshalRPC(msg)
	if err != nil || rpc == nil || rpc.Type != dht.TypeFindValue || rpc.Target == "" {
		return false
	}
	s.audioServeMu.RLock()
	ref, ok := s.audioServe[rpc.Target]
	s.audioServeMu.RUnlock()
	if !ok {
		return false
	}
	// 关闭做种、不在做种时段或不在做种白名单时，不再响应音频请求，让对端自动回退到其它节点 / 在线音源。
	if !s.canServeAudioNow() || !s.audioTrackAllowed(ref.trackHash) {
		return true
	}
	select {
	case s.serveSem <- struct{}{}:
		go s.sendLocalAudioChunk(fromNode, rpc, ref)
	default:
		// 并发上传 worker 已满：丢弃本次请求，由对端超时重试或回退。
	}
	return true
}

// New 启动 Yao 节点：监听 UDP、生成见面卡、接上 DHT 桥、开始 mDNS 发现与发布循环。
func New(cfg Config, id *identity.Identity) (*Service, error) {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, err
	}
	// 优先使用持久化的稳定 UDP 端口：否则每次启动随机端口，已保存的节点见面卡里
	// 的地址会立即失效，只能依赖对方再次 mDNS 发现；在 mDNS 受限的网络里会直接断联。
	listenPort := cfg.UDPPort
	if listenPort == 0 {
		listenPort = preferredUDPPort(cfg.Dir, id.NodeIDHex())
	}
	n := nodepkg.New(id, nodepkg.Config{ListenPort: listenPort})
	if err := n.Listen(); err != nil {
		if cfg.UDPPort == 0 && listenPort != 0 {
			// 稳定端口被占用时退回随机端口，保证多实例/端口冲突时仍能启动。
			n = nodepkg.New(id, nodepkg.Config{ListenPort: 0})
			if err2 := n.Listen(); err2 != nil {
				return nil, fmt.Errorf("Yao 节点 UDP 监听失败: %w", err)
			}
		} else {
			return nil, fmt.Errorf("Yao 节点 UDP 监听失败: %w", err)
		}
	}
	_ = os.WriteFile(filepath.Join(cfg.Dir, "udp_port.txt"), []byte(fmt.Sprintf("%d\n", n.LocalPort())), 0o644)
	cardAddrs := localAddrs(n.LocalPort())
	if adv := strings.TrimSpace(cfg.AdvertiseAddr); adv != "" {
		cardAddrs = append([]string{adv}, cardAddrs...)
	}
	card, err := n.Card(cardAddrs, cfg.Name, musicNetCardNote)
	if err != nil {
		n.Close()
		return nil, fmt.Errorf("生成见面卡失败: %w", err)
	}
	cardText, err := card.Encode()
	if err != nil {
		n.Close()
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(cfg.Dir, "card.txt"), []byte(cardText+"\n"), 0o644)

	store := dht.NewStoreFor(id.HostClient())
	store.SetMaxEntries(131072)
	store.SetMaxBytes(512 << 20)
	br := dht.NewBridge(id.NodeIDHex(), &nodeSender{n: n}, nil, store)

	params := dht.DefaultLookupParams()
	params.Timeout = 3 * time.Second
	params.MaxRounds = 8

	s := &Service{
		cfg:              cfg,
		identity:         id,
		node:             n,
		br:               br,
		store:            store,
		audioServe:       map[string]audioChunkRef{},
		params:           params,
		cardText:         cardText,
		peers:            map[string]*peerState{},
		catCalls:         map[string]*catalogFetchCall{},
		seeding:          true,
		nowShare:         true,
		pubCh:            make(chan struct{}, 1),
		pubListCh:        make(chan struct{}, 1),
		actPubCh:         make(chan struct{}, 1),
		discKick:         make(chan struct{}, 1),
		closed:           make(chan struct{}),
		seedLimiter:      newUploadLimiter(),
		serveSem:         make(chan struct{}, seedAudioServeWorkers),
		publishedParts:   map[string]*audioPartCache{},
		audioTouch:       map[string]int64{},
		serveKeys:        map[string]serveKeyTarget{},
		pendingServes:    map[string]*pendingServe{},
		contribPath:      filepath.Join(cfg.Dir, "contrib.json"),
		peerPerf:         map[string]*peerPerf{},
		partialDir:       filepath.Join(cfg.Dir, "partial"),
		updateServeKeys:  map[string]updateServeTarget{},
		updPendingServes: map[string]*pendingUpdateServe{},
	}
	s.seedStartMin, _ = parseSeedMinutes(defaultSeedScheduleStart)
	s.seedEndMin, _ = parseSeedMinutes(defaultSeedScheduleEnd)
	s.seedScheduleStart = defaultSeedScheduleStart
	s.seedScheduleEnd = defaultSeedScheduleEnd
	s.loadContributionLocked()
	go s.prunePartialBlocks()
	s.initHeat()
	s.initNowPlaying()
	s.initUpdate()
	if err := s.startProviderServer(); err != nil {
		s.cfg.Logf("[p2p] 按需供值回调未启用: %v", err)
	}
	go s.nowPlayingWorker()
	// 把本机见面卡放进本地 DHT 存储：对端通过已建立的会话就能取到，不依赖 mDNS 一定能收包。
	store.Put(dht.StoreKey(cardKey(id.NodeIDHex())), []byte(cardText), cardStoreTTL)

	// 事件流 → DHT 桥（与 yaod / yaoapp 的接线方式一致）。
	go func() {
		for {
			select {
			case <-s.closed:
				return
			case ev := <-n.Events():
				switch ev.Type {
				case "session_open":
					br.Learn(ev.NodeID, ev.Addr)
					s.touchPeer(ev.NodeID)
					go s.fetchPeerCard(ev.NodeID)
				case "message":
					br.Learn(ev.NodeID, ev.Addr)
					// DHT 的 FIND_VALUE 已由统一宿主处理；音频块经 /dht/provide
					// 回调到本进程的 provider HTTP 供值，这里只保留取用记录旁路。
					s.inspectServedMessage(ev.NodeID, ev.Message)
					br.HandleMessage(ev.NodeID, ev.Message)
				}
			}
		}
	}()

	if !cfg.RelayOnly {
		s.loadPeers()
		if !cfg.DisableMDNS {
			s.startMDNS()
		}
	}
	go s.keepaliveLoop()
	go s.publishWorker()
	go s.publishPlaylistWorker()
	go s.publishActivityWorker()
	// 立即拨一次已保存的对端（中继节点不主动拨号）。
	if !cfg.RelayOnly {
		s.mu.Lock()
		ids := make([]string, 0, len(s.peers))
		for pid := range s.peers {
			ids = append(ids, pid)
		}
		s.mu.Unlock()
		for _, pid := range ids {
			go s.connect(pid)
		}
	}
	// 自动把当前运行版本作为更新包共享到网络（新版本运行起来即可被其他节点拉取）。
	s.startAutoShareSelf()
	s.startAutoUpdateCheck()
	if cfg.RelayOnly {
		n.EnableRelay(nil)
		s.cfg.Logf("[p2p] 已启用 Yao 中继（UDP %d）", n.LocalPort())
	}
	if strings.TrimSpace(cfg.DiscoveryURL) != "" {
		s.SetDiscoveryURL(cfg.DiscoveryURL)
	}
	cfg.Logf("[p2p] 节点已启动 node=%s udp=%d mdns=%v discovery=%v relay=%v", id.NodeIDHex()[:12], n.LocalPort(), !cfg.DisableMDNS && !cfg.RelayOnly, strings.TrimSpace(cfg.DiscoveryURL) != "", cfg.RelayOnly)
	return s, nil
}

// localAddrs 生成本机可被拨入的地址列表：局域网 IPv4 在前，回环兜底。
func localAddrs(port int) []string {
	var out []string
	seen := map[string]bool{}
	add := func(ip string) {
		if ip == "" || seen[ip] {
			return
		}
		seen[ip] = true
		out = append(out, meeting.FormatEndpoint(ip, port))
	}
	if ifaces, err := net.Interfaces(); err == nil {
		v6Count := 0
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := ifc.Addrs()
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
					continue
				}
				if ip.To4() == nil {
					// 只取一个全球可路由（非私有）IPv6：有公网 v6 时可直接跨网直连，
					// 同时避免系统临时隐私地址过多导致对端逐个拨号超时；跳过 Teredo。
					isTeredo := len(ip) >= 4 && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x00 && ip[3] == 0x00
					if !ip.IsGlobalUnicast() || ip.IsPrivate() || isTeredo {
						continue
					}
					if v6Count >= 1 {
						continue
					}
					v6Count++
				}
				add(ip.String())
			}
		}
	}
	add("127.0.0.1")
	return out
}

// ---------- 节点状态 ----------

// NodeID 返回本机 node_id hex。
func (s *Service) NodeID() string { return s.identity.NodeIDHex() }

// LocalPort 返回本节点实际监听的 UDP 端口。
func (s *Service) LocalPort() int { return s.node.LocalPort() }

// UDPPort 返回本机 UDP 监听端口。
func (s *Service) UDPPort() int { return s.node.LocalPort() }

// Card 返回本机当前见面卡文本（公网发现成功后可能包含 STUN 探测到的公网地址）。
func (s *Service) Card() string {
	s.cardMu.RLock()
	defer s.cardMu.RUnlock()
	return s.cardText
}

// Status 返回节点状态摘要。
// recordConn 记录一条节点连接事件；短时间内同一节点、同一结果的重复事件只刷新时间，
// 避免离线节点每轮自动拨号都把日志刷满。
func (s *Service) recordConn(peerID, route string, ok bool, addr string) {
	s.recordConnWithName(peerID, "", route, ok, addr)
}

func (s *Service) recordConnWithName(peerID, name, route string, ok bool, addr string) {
	if peerID == "" {
		return
	}
	if name == "" {
		s.mu.Lock()
		if p := s.peers[peerID]; p != nil {
			name = p.name
		}
		s.mu.Unlock()
	}
	now := time.Now().UnixMilli()
	e := ConnLogEntry{At: now, PeerID: peerID, PeerName: name, Route: route, OK: ok, Addr: addr}
	s.connMu.Lock()
	if n := len(s.connLog); n > 0 {
		last := &s.connLog[n-1]
		if last.PeerID == e.PeerID && last.Route == e.Route && last.OK == e.OK && now-last.At < 60_000 {
			last.At = now
			if name != "" {
				last.PeerName = name
			}
			if addr != "" {
				last.Addr = addr
			}
			s.connMu.Unlock()
			return
		}
	}
	s.connLog = append(s.connLog, e)
	if len(s.connLog) > connLogCap {
		s.connLog = append([]ConnLogEntry(nil), s.connLog[len(s.connLog)-connLogCap:]...)
	}
	s.connMu.Unlock()
}

// ConnLog 返回最近的节点连接记录，按时间倒序（最新在前），最多 limit 条。
func (s *Service) ConnLog(limit int) []ConnLogEntry {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	n := len(s.connLog)
	if n == 0 {
		return []ConnLogEntry{}
	}
	if limit <= 0 || limit > connLogCap {
		limit = connLogCap
	}
	from := n - limit
	if from < 0 {
		from = 0
	}
	out := make([]ConnLogEntry, 0, n-from)
	for i := n - 1; i >= from; i-- {
		out = append(out, s.connLog[i])
	}
	return out
}

func (s *Service) Status() Status {
	s.mu.Lock()
	var online int
	_ = online
	st := Status{
		Enabled:        true,
		NodeID:         s.identity.NodeIDHex(),
		Name:           s.cfg.Name,
		UDPPort:        s.node.LocalPort(),
		Card:           s.Card(),
		LastPublishAt:  s.lastPublishAt,
		LastPublishErr: s.lastPublishErr,
		PublishedFiles: s.publishedFiles,
		Publishing:     s.publishing,
		Seeding:        s.seeding,
		MDNS:           !s.cfg.DisableMDNS,
	}
	s.mu.Unlock()
	enabled, base, peers, lastAt, errMsg, publicAddr := s.discoveryState()
	st.DiscoveryEnabled = enabled
	st.DiscoveryURL = base
	st.DiscoveryPeers = peers
	st.DiscoveryLastAt = lastAt
	st.DiscoveryError = errMsg
	st.PublicAddr = publicAddr
	s.discMu.Lock()
	st.DiscoveryRelayAddr = s.discRelayAddr
	if s.discRelayAt > 0 {
		st.DiscoveryRelayAt = s.discRelayAt
		st.DiscoveryRelayError = s.discRelayErr
	}
	s.discMu.Unlock()
	limitKB, schedEnabled, schedStart, schedEnd, _, _ := s.seedControlState()
	st.SeedUploadLimitKB = limitKB
	st.SeedScheduleEnabled = schedEnabled
	st.SeedScheduleStart = schedStart
	st.SeedScheduleEnd = schedEnd
	st.SeedScheduleActive = s.seedScheduleActive(time.Now())
	wlOn, wlHashes := s.seedWhitelistState()
	st.SeedWhitelistEnabled = wlOn
	st.SeedWhitelistCount = len(wlHashes)
	for _, p := range s.Peers() {
		if p.Online {
			online++
		}
	}
	st.PeersOnline = online
	return st
}

// SetSeeding 打开/关闭做种（关闭后不再发布与续期共享目录；已在本机 DHT 存储里的块仍可被取）。
func (s *Service) SetSeeding(v bool) {
	s.mu.Lock()
	s.seeding = v
	s.mu.Unlock()
}

// Seeding 返回当前做种开关。
func (s *Service) Seeding() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seeding
}

// Peers 返回节点视图列表（在线优先）。
func (s *Service) Peers() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Peer, 0, len(s.peers)+2)
	seen := map[string]bool{}
	for id, p := range s.peers {
		seen[id] = true
		st := s.node.SessionState(id)
		ca := int64(0)
		if !p.catalogAt.IsZero() {
			ca = p.catalogAt.UnixMilli()
		}
		tracks := 0
		if p.catalog != nil {
			tracks = len(p.catalog.Tracks)
		}
		out = append(out, Peer{
			ID: p.id, Name: p.name, Addrs: append([]string(nil), p.addrs...), Source: p.source,
			// 只有会话活跃（近期有收发）才算在线；stale 只是超过复用时间、尚未确认失活的旧会话，
			// 不能计入在线节点，否则退出/断网的旧节点会长期被算作在线。
			Online: st == "alive", Session: st, LastSeen: p.lastSeen,
			CatalogTracks: tracks, CatalogAt: ca, CatalogError: p.catalogErr, Manual: p.manual,
		})
	}
	// 已有活跃入站会话、但还没来得及换取见面卡的节点（例如对方先连上来）：
	// 仅计入当前确实活跃的会话，陈旧/失灵会话不显示，避免历史 ghost 再次虚增数量。
	for _, id := range s.node.PeerIDs() {
		if seen[id] {
			continue
		}
		if s.node.SessionState(id) != "alive" {
			continue
		}
		out = append(out, Peer{ID: id, Source: "session", Online: true, Session: "alive"})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].LastSeen != out[j].LastSeen {
			return out[i].LastSeen > out[j].LastSeen
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ---------- 对端管理 ----------

type persistedPeer struct {
	Card   string `json:"card"`
	Source string `json:"source"`
	Manual bool   `json:"manual"`
}

func (s *Service) peersFile() string { return filepath.Join(s.cfg.Dir, "peers.json") }

func (s *Service) savePeersLocked() {
	list := make([]persistedPeer, 0, len(s.peers))
	for _, p := range s.peers {
		if p.cardText == "" {
			continue
		}
		list = append(list, persistedPeer{Card: p.cardText, Source: p.source, Manual: p.manual})
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	tmp := s.peersFile() + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, s.peersFile())
	}
}

func (s *Service) loadPeers() {
	raw, err := os.ReadFile(s.peersFile())
	if err != nil {
		return
	}
	var list []persistedPeer
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	self := s.identity.NodeIDHex()
	pruned := false
	for _, it := range list {
		card, err := meeting.DecodeCard(strings.TrimSpace(it.Card))
		if err != nil || card.NodeID == self || card.Verify() != nil {
			pruned = true
			continue
		}
		// 清理历史版本误收进来的非 MusicNet Yao 节点（例如同机运行的 yaod），它们不提供音乐资源。
		if !isMusicNetCard(card) {
			pruned = true
			continue
		}
		id := s.addPeer(card, it.Source)
		if it.Manual {
			s.mu.Lock()
			if p := s.peers[id]; p != nil {
				p.manual = true
			}
			s.mu.Unlock()
		}
	}
	if pruned {
		s.mu.Lock()
		s.savePeersLocked()
		s.mu.Unlock()
	}
}

// musicNetCardNote 是 MusicNet 节点写进 Yao 见面卡的类型标识，用来和同网络里的其它 Yao 应用区分。
const musicNetCardNote = "MusicNet 音乐缓存节点"

const cardStoreTTL = 24 * time.Hour

func cardKey(nodeID string) string { return "musicnet:card:" + nodeID }

// preferredUDPPort 返回本节点应优先使用的 UDP 端口：先用上次成功监听的端口，
// 没有记录时按节点 ID 派生一个稳定端口，避免每次启动都换端口导致他人保存的见面卡失效。
func preferredUDPPort(dir, nodeID string) int {
	if b, err := os.ReadFile(filepath.Join(dir, "udp_port.txt")); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p >= 1024 && p <= 65535 {
			return p
		}
	}
	sum := sha256.Sum256([]byte("musicnet-udp:" + nodeID))
	return 20000 + int(uint16(sum[0])<<8|uint16(sum[1]))%30000
}

// isMusicNetCard 判断见面卡是否来自 MusicNet 节点（而不是同网络里的 yaod 等其它 Yao 应用）。
func isMusicNetCard(card *meeting.Card) bool {
	if card == nil || card.Note == nil {
		return false
	}
	return strings.Contains(*card.Note, "MusicNet")
}

// fetchPeerCard 通过已建立的加密会话向对端索取 MusicNet 见面卡。
// 用于 mDNS 收包受限或对端换了地址的场景：只要会话在，就能知道对方是谁并恢复正常节点视图。
func (s *Service) fetchPeerCard(id string) {
	if id == "" || id == s.identity.NodeIDHex() {
		return
	}
	s.mu.Lock()
	p := s.peers[id]
	need := p == nil || p.card == nil
	s.mu.Unlock()
	if !need {
		return
	}
	resp, err := s.br.Call(id, &dht.RPC{Type: dht.TypeFindValue, Target: dht.StoreKey(cardKey(id))}, s.params.Timeout)
	if err != nil || resp == nil || len(resp.Value) == 0 {
		return
	}
	card, err := meeting.DecodeCard(strings.TrimSpace(string(resp.Value)))
	if err != nil || card.NodeID != id || card.Verify() != nil || !isMusicNetCard(card) {
		return
	}
	pid := s.addPeer(card, "session")
	if pid == id && s.node.SessionState(id) == "alive" {
		s.touchPeer(id)
	}
	s.triggerSharedAndroidSync()
}

// addPeer 登记或更新一个已知节点，返回 node_id。
func (s *Service) addPeer(card *meeting.Card, source string) string {
	id := card.NodeID
	text, _ := card.Encode()
	name := ""
	if card.Name != nil {
		name = *card.Name
	}
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		p = &peerState{id: id, source: source}
		s.peers[id] = p
	}
	if source == "manual" {
		p.manual = true
		p.source = "manual"
	}
	p.name = name
	p.addrs = append([]string(nil), card.Addrs...)
	p.card = card
	p.cardText = text
	s.savePeersLocked()
	s.mu.Unlock()
	return id
}

// AddPeerCard 手动添加一个节点（粘贴对方的见面卡），并立即尝试连接。
func (s *Service) AddPeerCard(cardText string) (*Peer, error) {
	text := extractCardText(cardText)
	if text == "" {
		return nil, errors.New("见面卡为空")
	}
	card, err := meeting.DecodeCard(text)
	if err != nil {
		return nil, fmt.Errorf("见面卡无法解析: %w", err)
	}
	if err := card.Verify(); err != nil {
		return nil, fmt.Errorf("见面卡验签失败: %w", err)
	}
	if card.NodeID == s.identity.NodeIDHex() {
		return nil, errors.New("这是本机自己的见面卡")
	}
	if !isMusicNetCard(card) {
		return nil, errors.New("这不是 MusicNet 节点（见面卡类型不匹配）")
	}
	id := s.addPeer(card, "manual")
	go s.connect(id)
	for _, p := range s.Peers() {
		if p.ID == id {
			cp := p
			return &cp, nil
		}
	}
	return &Peer{ID: id, Source: "manual", Manual: true}, nil
}

func extractCardText(in string) string {
	in = strings.TrimSpace(in)
	for _, line := range strings.Split(in, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "YAO1:") {
			return line
		}
	}
	return in
}

// RemovePeer 从已知节点里删除（不影响对方）。
func (s *Service) RemovePeer(id string) {
	s.mu.Lock()
	if p := s.peers[id]; p != nil {
		if p.manual || p.source != "session" {
			delete(s.peers, id)
			s.savePeersLocked()
		}
	}
	s.mu.Unlock()
}

func (s *Service) touchPeer(id string) {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	if p := s.peers[id]; p != nil {
		p.lastSeen = now
	}
	s.mu.Unlock()
}

func (s *Service) connect(id string) {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil || p.card == nil || p.dialing {
		s.mu.Unlock()
		return
	}
	if s.node.SessionState(id) == "alive" {
		p.lastSeen = time.Now().UnixMilli()
		s.mu.Unlock()
		return
	}
	p.dialing = true
	card := p.card
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if pp := s.peers[id]; pp != nil {
			pp.dialing = false
		}
		s.mu.Unlock()
	}()
	err := s.dialCard(card, 5*time.Second)
	s.mu.Lock()
	pp := s.peers[id]
	if pp != nil {
		pp.dialing = false
		if err == nil {
			pp.failCount = 0
		} else {
			pp.failCount++
			// 非手动添加的历史节点连续拨号失败后自动清理，避免旧测试节点/离线设备长期堆积在节点列表里。
			if pp.failCount >= 8 && !pp.manual && pp.source != "session" {
				offlineName := pp.name
				delete(s.peers, id)
				s.savePeersLocked()
				s.mu.Unlock()
				s.recordConnWithName(id, offlineName, "offline", false, "")
				s.cfg.Logf("[p2p] 清理连续离线节点 %s（%s）", shortID(id), pp.source)
				return
			}
		}
	}
	s.mu.Unlock()
	if err == nil {
		s.touchPeer(id)
		// 新建立/恢复的节点会话可能刚带来更新的安卓共享包，会话就绪后立即检查一次。
		s.triggerSharedAndroidSyncNow()
	}
}

func (s *Service) keepaliveLoop() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-t.C:
			s.mu.Lock()
			ids := make([]string, 0, len(s.peers))
			for id := range s.peers {
				ids = append(ids, id)
			}
			s.mu.Unlock()
			for _, id := range ids {
				if s.node.SessionState(id) == "alive" {
					go func(id string) {
						if err := s.br.Ping(id, 2*time.Second); err != nil {
							// 对端重启后旧会话可能还停留在 alive 状态，必须标记失效并重连，
							// 否则后续取更新清单/目录会一直走坏会话并失败。
							s.node.MarkSessionDead(id)
							s.connect(id)
						}
					}(id)
				} else {
					go s.connect(id)
				}
			}
		}
	}
}

// ---------- mDNS 局域网发现 ----------

func (s *Service) startMDNS() {
	stop, err := s.identity.HostClient().MDNSAnnounce(context.Background(), s.identity.NodeIDHex(), s.cardText, 20*time.Second)
	if err != nil {
		s.cfg.Logf("[p2p] mDNS 通告未启用: %v", err)
		return
	}
	s.stopMDNS = stop
	go func() {
		s.browseOnce()
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.closed:
				return
			case <-t.C:
				s.browseOnce()
			}
		}
	}()
}

func (s *Service) browseOnce() {
	found, err := s.identity.HostClient().MDNSBrowse(context.Background(), 1200*time.Millisecond)
	if err != nil {
		return
	}
	self := s.identity.NodeIDHex()
	discovered := false
	for _, d := range found {
		if d.Instance == self {
			continue
		}
		card, err := meeting.DecodeCard(d.Card)
		if err != nil || len(card.Addrs) == 0 || card.NodeID == self {
			continue
		}
		if card.Verify() != nil {
			continue
		}
		if !isMusicNetCard(card) {
			continue
		}
		id := s.addPeer(card, "mdns")
		discovered = true
		if s.node.SessionState(id) != "alive" {
			go s.connect(id)
		}
	}
	if discovered {
		s.triggerSharedAndroidSync()
	}
}

// ---------- 曲库索引与内容取回（chunk 内容寻址层） ----------

// fetchKeyFor 返回一个“向 peerID 取值”的函数：先直问对端本人
// （发布者本地一定存着一份：Publish 先落本地），未命中再走 DHT 迭代查找。
// missIsFinal=true 表示对端明确回了“没有这个键”就不必再全网查找——
// 用于目录指针：对端本人没有 = 它还没发布，直接判定未发布更快也更准确。
func (s *Service) fetchKeyFor(peerID string, missIsFinal bool) func(string) ([]byte, error) {
	return func(key string) ([]byte, error) {
		storeKey := dht.StoreKey(key)
		resp, err := s.br.Call(peerID, &dht.RPC{Type: dht.TypeFindValue, Target: storeKey}, s.params.Timeout)
		if err == nil && resp != nil {
			if resp.Value != nil {
				return resp.Value, nil
			}
			if missIsFinal {
				return nil, fmt.Errorf("对端没有 %s", key)
			}
		}
		return s.br.Fetch(key, s.params)
	}
}

func (s *Service) setCatalogErr(id, msg string) {
	s.mu.Lock()
	if p := s.peers[id]; p != nil {
		p.catalogErr = msg
		if p.catalog == nil {
			p.catalogFailAt = time.Now()
		}
	}
	s.mu.Unlock()
}

type catalogFetchCall struct {
	done chan struct{}
	cat  *cache.Catalog
	err  error
}

// peerCard 返回已知节点的见面卡（取 Ed25519 公钥用于验签）。
func (s *Service) peerCard(id string) *meeting.Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.peers[id]; p != nil {
		return p.card
	}
	return nil
}

// fetchCatalog 取回并校验某节点的曲目索引（catalog.json）。
//
// 流程：直问对端取目录指针 → 取 catalog 的 chunk 清单并验证签名者为该节点 →
// 逐块取回拼装（逐块 SHA-256 + 整文件 SHA-256/大小校验）。
func (s *Service) fetchCatalog(id string, force bool) (*cache.Catalog, error) {
	if force {
		return s.fetchCatalogDirect(id)
	}
	now := time.Now()
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		s.mu.Unlock()
		return nil, errors.New("未知节点")
	}
	if p.catalog != nil {
		cat := p.catalog
		stale := now.Sub(p.catalogAt) >= catalogFreshFor
		s.mu.Unlock()
		if stale {
			// 有旧目录先用旧目录，后台刷新即可，不让取歌等待目录更新。
			s.refreshCatalogAsync(id)
		}
		return cat, nil
	}
	if !p.catalogFailAt.IsZero() && now.Sub(p.catalogFailAt) < catalogFailBackoff {
		s.mu.Unlock()
		return nil, errors.New("节点曲库暂不可用，稍后重试")
	}
	s.mu.Unlock()
	return s.fetchCatalogShared(id)
}

// refreshCatalogAsync 后台刷新节点目录（同一节点的并发拉取由 fetchCatalogShared 合并）。
func (s *Service) refreshCatalogAsync(id string) {
	go func() { _, _ = s.fetchCatalogShared(id) }()
}

func (s *Service) fetchCatalogShared(id string) (*cache.Catalog, error) {
	s.catCallMu.Lock()
	if s.catCalls == nil {
		s.catCalls = map[string]*catalogFetchCall{}
	}
	if call := s.catCalls[id]; call != nil {
		s.catCallMu.Unlock()
		<-call.done
		return call.cat, call.err
	}
	call := &catalogFetchCall{done: make(chan struct{})}
	s.catCalls[id] = call
	s.catCallMu.Unlock()

	cat, err := s.fetchCatalogDirect(id)
	call.cat, call.err = cat, err
	s.catCallMu.Lock()
	delete(s.catCalls, id)
	s.catCallMu.Unlock()
	close(call.done)
	if err != nil {
		s.mu.Lock()
		if p := s.peers[id]; p != nil && p.catalog == nil {
			p.catalogFailAt = time.Now()
		}
		s.mu.Unlock()
	}
	return cat, err
}

// fetchCatalogDirect 取回并校验某节点的曲目索引（catalog.json）。
//
// 流程：直问对端取目录指针 → 取 catalog 的 chunk 清单并验证签名者为该节点 →
// 逐块取回拼装（逐块 SHA-256 + 整文件 SHA-256/大小校验）。
func (s *Service) fetchCatalogDirect(id string) (*cache.Catalog, error) {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		s.mu.Unlock()
		return nil, errors.New("未知节点")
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
		if err := s.dialCard(card, 5*time.Second); err != nil {
			s.setCatalogErr(id, "连接失败")
			return nil, fmt.Errorf("连接节点失败: %w", err)
		}
	}
	// 1) 目录指针：直问对端；明确没有 = 该节点尚未发布曲库。
	rawPtr, err := s.fetchKeyFor(id, true)(catalogKey(id))
	if err != nil {
		s.setCatalogErr(id, "节点尚未发布曲库")
		return nil, fmt.Errorf("节点尚未发布曲库: %w", err)
	}
	var ptr catalogPointer
	if err := json.Unmarshal(rawPtr, &ptr); err != nil || ptr.Node != id || !isHex64(ptr.Hash) || ptr.Size <= 0 || ptr.Size > maxCatalogBytes {
		s.setCatalogErr(id, "目录指针非法")
		return nil, errors.New("目录指针非法")
	}
	// 2) 曲目索引的 chunk 清单：签名者必须是该节点本人。
	fk := s.fetchKeyFor(id, false)
	fetcher := fetchFn(fk)
	m, err := chunk.FetchManifest(fetcher, ptr.Hash)
	if err != nil {
		s.setCatalogErr(id, "取曲目索引清单失败")
		return nil, fmt.Errorf("取曲目索引清单失败: %w", err)
	}
	if m.Pub != id || m.FileID != ptr.Hash || m.Size != ptr.Size {
		s.setCatalogErr(id, "曲目索引清单与指针不符")
		return nil, errors.New("曲目索引清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		s.setCatalogErr(id, "曲目索引验签失败")
		return nil, fmt.Errorf("曲目索引验签失败: %w", err)
	}
	// 3) 取块拼装 + 校验。
	data, err := chunk.AssembleBlocks(fetcher, m, ptr.Hash, ptr.Size)
	if err != nil {
		s.setCatalogErr(id, "取曲目索引失败")
		return nil, fmt.Errorf("取曲目索引失败: %w", err)
	}
	var cat cache.Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		s.setCatalogErr(id, "曲目索引解析失败")
		return nil, errors.New("曲目索引解析失败")
	}
	if cat.Node != "" && cat.Node != id {
		s.setCatalogErr(id, "曲目索引归属不符")
		return nil, errors.New("曲目索引归属不符")
	}
	if cat.Tracks == nil {
		cat.Tracks = map[string]*cache.Meta{}
	}
	now := time.Now()
	s.mu.Lock()
	if pp := s.peers[id]; pp != nil {
		pp.catalog = &cat
		pp.catalogAt = now
		pp.catalogErr = ""
		pp.catalogFailAt = time.Time{}
		pp.lastSeen = now.UnixMilli()
	}
	s.mu.Unlock()
	return &cat, nil
}

// RefreshCatalog 强制刷新某节点的曲库索引（供 UI「刷新目录」用）。
func (s *Service) RefreshCatalog(id string) (*cache.Catalog, error) {
	return s.fetchCatalog(id, true)
}

// ---------- 节点共享歌单 ----------

func (s *Service) setPlaylistsErr(id, msg string) {
	s.mu.Lock()
	if p := s.peers[id]; p != nil {
		p.plErr = msg
	}
	s.mu.Unlock()
}

func isGzipData(b []byte) bool {
	return len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b
}

// gunzipLimited 解压 gzip，并限制解压后的体积，避免对端用压缩炸弹撑爆内存。
func gunzipLimited(b []byte, limit int64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, fmt.Errorf("解压后超过上限 %d 字节", limit)
	}
	return out, nil
}

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// retryFetch 给单次取值加少量重试：慢网/中继上一次 32KB 包被分片丢失时，
// 不必把整份共享歌单或整个列表判为失败。
func retryFetch(fn fetchFn, attempts int) fetchFn {
	if attempts < 1 {
		attempts = 1
	}
	return func(key string) ([]byte, error) {
		var lastErr error
		for i := 0; i < attempts; i++ {
			if b, err := fn(key); err == nil && len(b) > 0 {
				return b, nil
			} else if err != nil {
				lastErr = err
			} else {
				lastErr = errors.New("空响应")
			}
			if i+1 < attempts {
				time.Sleep(time.Duration(i+1) * 250 * time.Millisecond)
			}
		}
		return nil, lastErr
	}
}

func retryBytes(attempts int, fn func() ([]byte, error)) ([]byte, error) {
	var lastErr error
	for i := 0; i < attempts; i++ {
		b, err := fn()
		if err == nil && len(b) > 0 {
			return b, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = errors.New("空响应")
		}
		if i+1 < attempts {
			time.Sleep(time.Duration(i+1) * 250 * time.Millisecond)
		}
	}
	return nil, lastErr
}

// fetchPlaylists 取回并校验某节点公开的共享歌单索引（playlists.json）。
// 流程与 fetchCatalog 相同：直问对端取指针 → 取 chunk 清单验签（必须是该节点）→ 逐块拼装校验。
// 索引只含歌单摘要，体积很小；完整曲目由 PeerPlaylist 在打开单份歌单时按需取回。
func (s *Service) fetchPlaylists(id string, force bool) (*PlaylistSnapshot, error) {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		s.mu.Unlock()
		return nil, errors.New("未知节点")
	}
	if !force && p.playlists != nil && time.Since(p.plAt) < catalogFreshFor {
		snap := p.playlists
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
		if err := s.dialCard(card, 5*time.Second); err != nil {
			s.setPlaylistsErr(id, "连接失败")
			return nil, fmt.Errorf("连接节点失败: %w", err)
		}
	}
	rawPtr, err := retryBytes(2, func() ([]byte, error) { return s.fetchKeyFor(id, true)(playlistKey(id)) })
	if err != nil {
		s.setPlaylistsErr(id, "节点尚未发布共享歌单")
		return nil, fmt.Errorf("节点尚未发布共享歌单: %w", err)
	}
	var ptr catalogPointer
	if err := json.Unmarshal(rawPtr, &ptr); err != nil || ptr.Node != id || !isHex64(ptr.Hash) || ptr.Size <= 0 || ptr.Size > maxPlaylistBytes {
		s.setPlaylistsErr(id, "共享歌单指针非法")
		return nil, errors.New("共享歌单指针非法")
	}
	fetcher := retryFetch(fetchFn(s.fetchKeyFor(id, false)), 2)
	m, err := chunk.FetchManifest(fetcher, ptr.Hash)
	if err != nil {
		s.setPlaylistsErr(id, "取共享歌单清单失败")
		return nil, fmt.Errorf("取共享歌单清单失败: %w", err)
	}
	if m.Pub != id || m.FileID != ptr.Hash || m.Size != ptr.Size {
		s.setPlaylistsErr(id, "共享歌单清单与指针不符")
		return nil, errors.New("共享歌单清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		s.setPlaylistsErr(id, "共享歌单验签失败")
		return nil, fmt.Errorf("共享歌单验签失败: %w", err)
	}
	data, err := chunk.AssembleBlocks(fetcher, m, ptr.Hash, ptr.Size)
	if err != nil {
		s.setPlaylistsErr(id, "取共享歌单失败")
		return nil, fmt.Errorf("取共享歌单失败: %w", err)
	}
	if isGzipData(data) {
		if data, err = gunzipLimited(data, maxPlaylistBytes); err != nil {
			s.setPlaylistsErr(id, "共享歌单解析失败")
			return nil, fmt.Errorf("共享歌单解压失败: %w", err)
		}
	}
	var snap PlaylistSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		s.setPlaylistsErr(id, "共享歌单解析失败")
		return nil, errors.New("共享歌单解析失败")
	}
	if snap.Node != id {
		s.setPlaylistsErr(id, "共享歌单归属不符")
		return nil, errors.New("共享歌单归属不符")
	}
	if snap.Version < 1 || snap.Version > playlistIndexVersion {
		s.setPlaylistsErr(id, "共享歌单版本不支持")
		return nil, fmt.Errorf("共享歌单版本不支持（%d）", snap.Version)
	}
	if snap.Playlists == nil {
		snap.Playlists = []SharedPlaylist{}
	}
	for i := range snap.Playlists {
		pl := &snap.Playlists[i]
		if pl.TrackCount <= 0 {
			pl.TrackCount = len(pl.Tracks)
		}
	}
	now := time.Now()
	s.mu.Lock()
	if pp := s.peers[id]; pp != nil {
		pp.playlists = &snap
		pp.plAt = now
		pp.plErr = ""
		pp.lastSeen = now.UnixMilli()
	}
	s.mu.Unlock()
	return &snap, nil
}

// PlaylistNodeResult 是单个在线节点共享歌单拉取完成后的结果。
type PlaylistNodeResult struct {
	OwnerID   string
	OwnerName string
	Playlists []SharedPlaylist
	Err       string
}

func sharedPlaylistCover(cover string, tracks []SharedTrack) string {
	if strings.TrimSpace(cover) != "" {
		return cover
	}
	for _, t := range tracks {
		if strings.TrimSpace(t.Cover) != "" {
			return t.Cover
		}
	}
	return ""
}

// RemotePlaylists 把该节点的共享歌单快照转成前端使用的摘要列表。
func (r PlaylistNodeResult) RemotePlaylists() []RemotePlaylist {
	out := make([]RemotePlaylist, 0, len(r.Playlists))
	owner := r.OwnerID
	for _, pl := range r.Playlists {
		tracks := pl.Tracks
		count := pl.TrackCount
		if count <= 0 {
			count = len(tracks)
		}
		out = append(out, RemotePlaylist{
			OwnerID:    owner,
			OwnerName:  owner,
			ID:         pl.ID,
			Name:       pl.Name,
			Cover:      sharedPlaylistCover(pl.Cover, tracks),
			TrackCount: count,
			UpdatedAt:  pl.UpdatedAt,
			Preview:    playlistPreviewNames(tracks),
		})
	}
	return out
}

// playlistPreviewNames 取歌单前几首的歌名用于列表卡片预览。
func playlistPreviewNames(tracks []SharedTrack) []string {
	preview := make([]string, 0, playlistPreviewCount)
	for _, t := range tracks {
		if len(preview) >= playlistPreviewCount {
			break
		}
		if strings.TrimSpace(t.Name) != "" {
			preview = append(preview, t.Name)
		}
	}
	return preview
}

// playlistPreviewTracks 生成 v2 索引里的歌曲预览：只保留歌名/歌手等展示字段，
// 不带 Raw 与播放地址，保证整份索引很小（单块即可取回）。
func playlistPreviewTracks(tracks []SharedTrack) []SharedTrack {
	out := make([]SharedTrack, 0, playlistPreviewCount)
	for _, t := range tracks {
		if len(out) >= playlistPreviewCount {
			break
		}
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		out = append(out, SharedTrack{Name: t.Name, Artist: t.Artist, Album: t.Album, Cover: t.Cover})
	}
	return out
}

// StreamOnlinePlaylists 并发拉取所有在线节点的共享歌单，每个节点完成即通过 emit 返回，
// 不必等待最慢的节点；ctx 取消时停止继续等待。返回成功节点数与错误摘要。
func (s *Service) StreamOnlinePlaylists(ctx context.Context, force bool, emit func(PlaylistNodeResult)) (int, []string) {
	if ctx == nil {
		ctx = context.Background()
	}
	type target struct{ id string }
	var targets []target
	s.mu.Lock()
	for id, p := range s.peers {
		if p.card == nil {
			continue
		}
		targets = append(targets, target{id: id})
	}
	s.mu.Unlock()
	if len(targets) == 0 {
		return 0, nil
	}
	results := make(chan PlaylistNodeResult, len(targets))
	var wg sync.WaitGroup
	for _, tg := range targets {
		tg := tg
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-ctx.Done():
				return
			default:
			}
			// 不再在这里静默跳过非 alive 的节点：交给 fetchPlaylists 尝试拨号。
			// 拨号失败会作为一个带错误的节点结果回报，而不是让页面毫无提示地空白。
			snap, err := s.fetchPlaylists(tg.id, force)
			if err != nil {
				results <- PlaylistNodeResult{OwnerID: tg.id, OwnerName: tg.id, Err: err.Error()}
				return
			}
			pls := snap.Playlists
			if pls == nil {
				pls = []SharedPlaylist{}
			}
			results <- PlaylistNodeResult{OwnerID: tg.id, OwnerName: tg.id, Playlists: pls}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()
	okNodes := 0
	var errs []string
	for {
		select {
		case <-ctx.Done():
			return okNodes, errs
		case res, ok := <-results:
			if !ok {
				sort.Strings(errs)
				return okNodes, errs
			}
			if res.Err != "" {
				errs = append(errs, shortID(res.OwnerID)+": "+res.Err)
			} else {
				okNodes++
			}
			if emit != nil {
				emit(res)
			}
		}
	}
}

// OnlinePlaylists 汇总所有在线节点公开分享的歌单（并发拉取，单节点失败不影响其它节点）。
// force=true 时忽略 20 秒缓存重新拉取。返回歌单列表、成功拉取的节点数、各节点错误摘要。
func (s *Service) OnlinePlaylists(force bool) ([]RemotePlaylist, int, []string) {
	var out []RemotePlaylist
	okNodes, errs := s.StreamOnlinePlaylists(context.Background(), force, func(res PlaylistNodeResult) {
		if res.Err != "" {
			return
		}
		out = append(out, res.RemotePlaylists()...)
	})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].OwnerName != out[j].OwnerName {
			return out[i].OwnerName < out[j].OwnerName
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, okNodes, errs
}

// PeerPlaylist 取某在线节点上指定 ID 的共享歌单（含曲目）。force=true 时强制刷新该节点索引。
// v2 索引只有摘要，这里按索引里的 DetailHash 单独取回这一份歌单的完整曲目（一次只传一份）。
func (s *Service) PeerPlaylist(owner, listID string, force bool) (*RemotePlaylist, error) {
	s.mu.Lock()
	p := s.peers[owner]
	cardOK := p != nil && p.card != nil
	s.mu.Unlock()
	if !cardOK {
		return nil, errors.New("节点不存在或缺少见面卡")
	}
	snap, err := s.fetchPlaylists(owner, force)
	if err != nil {
		return nil, err
	}
	for _, pl := range snap.Playlists {
		if pl.ID != listID {
			continue
		}
		tracks := pl.Tracks
		if pl.DetailHash != "" {
			tracks, err = s.fetchPlaylistDetail(owner, pl)
			if err != nil {
				return nil, err
			}
		}
		if tracks == nil {
			tracks = []SharedTrack{}
		}
		return &RemotePlaylist{
			OwnerID: owner, OwnerName: owner, ID: pl.ID, Name: pl.Name, Cover: sharedPlaylistCover(pl.Cover, tracks),
			TrackCount: len(tracks), UpdatedAt: pl.UpdatedAt, Preview: playlistPreviewNames(tracks), Tracks: tracks,
		}, nil
	}
	return nil, errors.New("该歌单不存在或已被对方删除")
}

// fetchPlaylistDetail 按索引里的内容哈希取回单份歌单的完整曲目（gzip JSON）。
func (s *Service) fetchPlaylistDetail(owner string, pl SharedPlaylist) ([]SharedTrack, error) {
	if !isHex64(pl.DetailHash) || pl.DetailSize <= 0 || pl.DetailSize > maxPlaylistBytes {
		return nil, errors.New("共享歌单详情指针非法")
	}
	card := s.peerCard(owner)
	if card == nil {
		return nil, errors.New("缺少该节点的见面卡")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	if s.node.SessionState(owner) != "alive" {
		if err := s.dialCard(card, 5*time.Second); err != nil {
			return nil, fmt.Errorf("连接节点失败: %w", err)
		}
	}
	fetcher := retryFetch(fetchFn(s.fetchKeyFor(owner, false)), 3)
	m, err := chunk.FetchManifest(fetcher, pl.DetailHash)
	if err != nil {
		return nil, fmt.Errorf("取共享歌单详情清单失败: %w", err)
	}
	if m.Pub != owner || m.FileID != pl.DetailHash || m.Size != pl.DetailSize {
		return nil, errors.New("共享歌单详情清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		return nil, fmt.Errorf("共享歌单详情验签失败: %w", err)
	}
	raw, err := chunk.AssembleBlocks(fetcher, m, pl.DetailHash, pl.DetailSize)
	if err != nil {
		return nil, fmt.Errorf("取共享歌单详情失败: %w", err)
	}
	data, err := gunzipLimited(raw, maxPlaylistBytes)
	if err != nil {
		return nil, fmt.Errorf("共享歌单详情解压失败: %w", err)
	}
	var d PlaylistDetail
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, errors.New("共享歌单详情解析失败")
	}
	if d.Node != owner || d.ID != pl.ID {
		return nil, errors.New("共享歌单详情归属不符")
	}
	if d.Tracks == nil {
		d.Tracks = []SharedTrack{}
	}
	return d.Tracks, nil
}

// ---------- 按曲目发现与取回 ----------

type catalogLookupResult struct {
	id  string
	cat *cache.Catalog
}

// lookupPeerIDs 返回当前值得询问曲库的节点（活跃或最近还可达）。
func (s *Service) lookupPeerIDs() []string {
	s.mu.Lock()
	ids := make([]string, 0, len(s.peers))
	for id := range s.peers {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	out := ids[:0]
	for _, id := range ids {
		st := s.node.SessionState(id)
		if st == "alive" || st == "stale" {
			out = append(out, id)
		}
	}
	return out
}

// loadCatalogs 先立即读取各节点已有目录缓存（过期则后台刷新），
// 对完全没有目录缓存的节点并行拉取；返回的通道可能在预算时间后仍陆续完成并写回缓存。
func (s *Service) loadCatalogs(ids []string) (map[string]*cache.Catalog, chan catalogLookupResult) {
	cats := make(map[string]*cache.Catalog, len(ids))
	var missing []string
	now := time.Now()
	for _, id := range ids {
		s.mu.Lock()
		p := s.peers[id]
		if p == nil {
			s.mu.Unlock()
			continue
		}
		cat := p.catalog
		stale := cat != nil && now.Sub(p.catalogAt) >= catalogFreshFor
		failAt := p.catalogFailAt
		s.mu.Unlock()
		if cat != nil {
			cats[id] = cat
			if stale {
				s.refreshCatalogAsync(id)
			}
			continue
		}
		if !failAt.IsZero() && now.Sub(failAt) < catalogFailBackoff {
			continue
		}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return cats, nil
	}
	ch := make(chan catalogLookupResult, len(missing))
	sem := make(chan struct{}, catalogLookupWorkers)
	var wg sync.WaitGroup
	for _, id := range missing {
		id := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cat, err := s.fetchCatalogShared(id)
			if err == nil && cat != nil {
				ch <- catalogLookupResult{id: id, cat: cat}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(ch)
	}()
	return cats, ch
}

// waitCatalogResults 最多等待 budget 收集冷目录结果；超时后不阻塞取歌，后台协程会继续写入目录缓存供下次使用。
func waitCatalogResults(cats map[string]*cache.Catalog, ch <-chan catalogLookupResult, budget time.Duration) map[string]*cache.Catalog {
	if ch == nil {
		return cats
	}
	timer := time.NewTimer(budget)
	defer timer.Stop()
	for {
		select {
		case r, ok := <-ch:
			if !ok {
				return cats
			}
			cats[r.id] = r.cat
		case <-timer.C:
			return cats
		}
	}
}

// cachedCatalogForLookup 只读内存里的目录缓存（允许过期并后台刷新），不阻塞等待网络。
func (s *Service) cachedCatalogForLookup(id string) *cache.Catalog {
	s.mu.Lock()
	p := s.peers[id]
	if p == nil {
		s.mu.Unlock()
		return nil
	}
	cat := p.catalog
	stale := cat != nil && time.Since(p.catalogAt) >= catalogFreshFor
	s.mu.Unlock()
	if cat != nil && stale {
		s.refreshCatalogAsync(id)
	}
	return cat
}

// FindProviders 询问所有在线节点，找出拥有这首歌的节点。
// 已有目录缓存立即匹配；完全没有缓存的节点并行拉取并最多等待 catalogLookupBudget，
// 无命中时快速回落在在线音源，避免逐个节点串行超时导致检索很久。
func (s *Service) FindProviders(key string) []Provider {
	ids := s.lookupPeerIDs()
	if len(ids) == 0 {
		// 没有任何在线节点时直接快速失败，不再空等发现服务目录索引。
		return nil
	}
	// 0) 先只看各节点已在内存里的目录缓存，不发起网络请求。
	//    过期目录后台刷新，冷目录留到下一步按摘要索引筛选后再拉取。
	cats := make(map[string]*cache.Catalog, len(ids))
	now := time.Now()
	for _, id := range ids {
		s.mu.Lock()
		p := s.peers[id]
		if p == nil {
			s.mu.Unlock()
			continue
		}
		cat := p.catalog
		stale := cat != nil && now.Sub(p.catalogAt) >= catalogFreshFor
		s.mu.Unlock()
		if cat != nil {
			cats[id] = cat
			if stale {
				s.refreshCatalogAsync(id)
			}
		}
	}
	type hit struct {
		p        Provider
		online   bool
		lan      bool
		lastSeen int64
	}
	collect := func() []hit {
		nets := localSubnetSet()
		var hits []hit
		for _, id := range ids {
			cat := cats[id]
			if cat == nil {
				continue
			}
			m, ok := cat.Tracks[key]
			if !ok || !validMeta(m) {
				continue
			}
			st := s.node.SessionState(id)
			if st != "alive" && st != "stale" {
				continue
			}
			name := ""
			lastSeen := int64(0)
			s.mu.Lock()
			if p := s.peers[id]; p != nil {
				name = p.name
				lastSeen = p.lastSeen
			}
			s.mu.Unlock()
			hits = append(hits, hit{
				p:        Provider{PeerID: id, PeerName: name, Meta: cloneMeta(m)},
				online:   st == "alive",
				lan:      s.peerLANReachable(id, nets),
				lastSeen: lastSeen,
			})
		}
		return hits
	}
	hits := collect()
	if len(hits) == 0 {
		// 1) 缓存里没有命中时，先查发现服务器的曲目摘要索引，只拉取可能持有该曲目的节点目录。
		//    旧版发现服务器没有索引接口时返回 nil，自动回落到下面的全量拉取。
		candidates := s.locateIndexCandidates(key)
		if len(candidates) > 0 {
			known := make(map[string]bool, len(ids))
			for _, id := range ids {
				known[id] = true
			}
			candIDs := make([]string, 0, len(candidates))
			for _, id := range candidates {
				if known[id] && cats[id] == nil {
					candIDs = append(candIDs, id)
				}
			}
			if len(candIDs) > 0 {
				ccats, pending := s.loadCatalogs(candIDs)
				ccats = waitCatalogResults(ccats, pending, catalogLookupBudget)
				for id, cat := range ccats {
					if cat != nil {
						cats[id] = cat
					}
				}
				hits = collect()
			}
		}
	}
	if len(hits) == 0 {
		// 2) 没有索引候选或候选未命中时，保留原有的全量并行拉取逻辑（兼容旧发现服务器与跨源同曲匹配）。
		allCats, pending := s.loadCatalogs(ids)
		allCats = waitCatalogResults(allCats, pending, catalogLookupBudget)
		cats = allCats
		hits = collect()
	}
	// 同一资源优先局域网直连节点，其次活跃会话，再按最近活跃时间与节点 ID 排序。
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].lan != hits[j].lan {
			return hits[i].lan
		}
		if hits[i].online != hits[j].online {
			return hits[i].online
		}
		// 同等条件下优先近期延迟低、成功率高的节点。
		if si, sj := s.peerScore(hits[i].p.PeerID), s.peerScore(hits[j].p.PeerID); si != sj {
			return si < sj
		}
		if hits[i].lastSeen != hits[j].lastSeen {
			return hits[i].lastSeen > hits[j].lastSeen
		}
		return hits[i].p.PeerID < hits[j].p.PeerID
	})
	out := make([]Provider, len(hits))
	for i := range hits {
		out[i] = hits[i].p
	}
	return out
}

// FindCrossSourceProviders 在所有在线节点的目录里查找与查询指向同一录音的条目（跨音源同曲）。
// 使用 FindProviders 已经预热好的内存目录缓存，不再二次等待网络；每个节点只取最匹配的一条。
func (s *Service) FindCrossSourceProviders(q TrackQuery) []Provider {
	if strings.TrimSpace(q.Key) == "" || strings.TrimSpace(q.Title) == "" || q.Duration <= 0 {
		return nil
	}
	ids := s.lookupPeerIDs()
	if len(ids) == 0 {
		return nil
	}
	type cand struct {
		p        Provider
		tier     int
		diff     int
		online   bool
		lan      bool
		lastSeen int64
	}
	nets := localSubnetSet()
	var cands []cand
	for _, id := range ids {
		cat := s.cachedCatalogForLookup(id)
		if cat == nil {
			continue
		}
		st := s.node.SessionState(id)
		if st != "alive" && st != "stale" {
			continue
		}
		var best *cache.Meta
		bestTier, bestDiff := -1, 0
		for k, m := range cat.Tracks {
			if m == nil || k == q.Key || !validMeta(m) {
				continue
			}
			tier := model.SameRecording(q.Title, q.Artist, q.Album, q.Duration, m.Title, m.Artist, m.Album, m.Duration)
			if tier == 0 {
				continue
			}
			diff := m.Duration - q.Duration
			if diff < 0 {
				diff = -diff
			}
			if best == nil || tier > bestTier || (tier == bestTier && diff < bestDiff) ||
				(tier == bestTier && diff == bestDiff && k < best.Key) {
				best = m
				bestTier = tier
				bestDiff = diff
			}
		}
		if best == nil {
			continue
		}
		name := ""
		lastSeen := int64(0)
		s.mu.Lock()
		if p := s.peers[id]; p != nil {
			name = p.name
			lastSeen = p.lastSeen
		}
		s.mu.Unlock()
		cands = append(cands, cand{
			p:        Provider{PeerID: id, PeerName: name, Meta: cloneMeta(best), CrossSource: true},
			tier:     bestTier,
			diff:     bestDiff,
			online:   st == "alive",
			lan:      s.peerLANReachable(id, nets),
			lastSeen: lastSeen,
		})
	}
	// 优先匹配度更高的同曲；匹配度相同时优先局域网直连节点，其次活跃会话与时长差。
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].tier != cands[j].tier {
			return cands[i].tier > cands[j].tier
		}
		if cands[i].lan != cands[j].lan {
			return cands[i].lan
		}
		if cands[i].online != cands[j].online {
			return cands[i].online
		}
		if si, sj := s.peerScore(cands[i].p.PeerID), s.peerScore(cands[j].p.PeerID); si != sj {
			return si < sj
		}
		if cands[i].diff != cands[j].diff {
			return cands[i].diff < cands[j].diff
		}
		if cands[i].lastSeen != cands[j].lastSeen {
			return cands[i].lastSeen > cands[j].lastSeen
		}
		return cands[i].p.PeerID < cands[j].p.PeerID
	})
	out := make([]Provider, len(cands))
	for i := range cands {
		out[i] = cands[i].p
	}
	return out
}

// FetchTrack 从在线节点取回指定曲目。先按曲目键精确匹配对端目录；没有节点拥有该键时，
// 再按「歌名 + 歌手 + 时长(+专辑)」跨音源查找同一录音，取回后由调用方按请求曲目键落库。
// 没有任何节点拥有这首歌（含跨源同曲）时返回 (nil, nil)。
func (s *Service) FetchTrack(q TrackQuery, progress TrackProgress) (*FetchResult, error) {
	return s.FetchTrackWithSink(q, progress, nil)
}

// FetchTrackWithSink 与 FetchTrack 相同，但在取回过程中把已校验的音频块实时写入 sink。
func (s *Service) FetchTrackWithSink(q TrackQuery, progress TrackProgress, sink TrackSink) (*FetchResult, error) {
	if progress == nil {
		progress = func(string, int, int) {}
	}
	if strings.TrimSpace(q.Key) == "" {
		return nil, errors.New("缺少曲目键")
	}
	progress("p2p_catalog", 0, 0)
	providers := s.FindProviders(q.Key)
	if len(providers) == 0 {
		progress("p2p_match", 0, 0)
		providers = s.FindCrossSourceProviders(q)
	}
	if len(providers) == 0 {
		return nil, nil
	}
	var errs []string
	for _, group := range groupProvidersByTrack(providers) {
		if len(group) > 1 {
			data, usedID, usedName, err := s.fetchMetaFromPeersParallel(group, progress, sink)
			if err != nil {
				ids := make([]string, 0, len(group))
				for _, g := range group {
					ids = append(ids, shortID(g.PeerID))
				}
				errs = append(errs, strings.Join(ids, "+")+": "+err.Error())
				continue
			}
			first := group[0]
			if s.peerLANReachable(usedID, localSubnetSet()) {
				s.cfg.Logf("[p2p] 局域网直连命中 %s（%s）", usedName, shortID(usedID))
			}
			s.cfg.Logf("[p2p] 已从 %d 个节点并行取回 %s（%d 个提供节点）", len(group), first.Meta.Title, len(group))
			return &FetchResult{Data: data, Meta: *first.Meta, PeerID: usedID, PeerName: usedName, CrossSource: first.CrossSource}, nil
		}
		hit := group[0]
		data, err := s.fetchMetaFromPeer(hit.PeerID, hit.Meta, progress, sink)
		if err != nil {
			errs = append(errs, shortID(hit.PeerID)+": "+err.Error())
			continue
		}
		if s.peerLANReachable(hit.PeerID, localSubnetSet()) {
			s.cfg.Logf("[p2p] 局域网直连命中 %s（%s）", hit.PeerName, shortID(hit.PeerID))
		}
		return &FetchResult{Data: data, Meta: *hit.Meta, PeerID: hit.PeerID, PeerName: hit.PeerName, CrossSource: hit.CrossSource}, nil
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("在线节点取回失败（%s）", strings.Join(errs, "; "))
	}
	return nil, nil
}

// groupProvidersByTrack 把音频内容完全相同的提供节点分到一组（同 Meta.Hash 且分段结构一致），
// 同一组内可以并行拉取不同块；不同音源/不同编码的提供节点仍按原顺序依次回退。
func groupProvidersByTrack(providers []Provider) [][]Provider {
	var groups [][]Provider
	indexByHash := map[string]int{}
	for _, p := range providers {
		if p.Meta == nil || !validMeta(p.Meta) {
			groups = append(groups, []Provider{p})
			continue
		}
		if idx, ok := indexByHash[p.Meta.Hash]; ok && samePartLayout(groups[idx][0].Meta, p.Meta) {
			groups[idx] = append(groups[idx], p)
			continue
		}
		indexByHash[p.Meta.Hash] = len(groups)
		groups = append(groups, []Provider{p})
	}
	return groups
}

func samePartLayout(a, b *cache.Meta) bool {
	if a == nil || b == nil || a.Hash != b.Hash || a.Size != b.Size || len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		if a.Parts[i].Hash != b.Parts[i].Hash || a.Parts[i].Size != b.Parts[i].Size {
			return false
		}
	}
	return true
}

type parallelPeer struct {
	peer      Provider
	fetch     fetchFn
	manifests []*chunk.Manifest
	fails     atomic.Int32
}

// fetchPeerManifests 取回并验证某个节点的全部音频分段清单（签名者必须是该节点本人）。
func (s *Service) fetchPeerManifests(p Provider) ([]*chunk.Manifest, []byte, error) {
	m := p.Meta
	if m == nil || !validMeta(m) {
		return nil, nil, errors.New("目录条目无效")
	}
	card := s.peerCard(p.PeerID)
	if card == nil {
		return nil, nil, errors.New("缺少该节点见面卡，无法验签")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	fetcher := fetchFn(s.fetchKeyFor(p.PeerID, false))
	manifests := make([]*chunk.Manifest, len(m.Parts))
	for i, part := range m.Parts {
		man, err := chunk.FetchManifest(fetcher, part.Hash)
		if err != nil {
			return nil, nil, fmt.Errorf("取第 %d/%d 段清单失败: %w", i+1, len(m.Parts), err)
		}
		if man.Pub != p.PeerID || man.FileID != part.Hash || man.Size != part.Size {
			return nil, nil, fmt.Errorf("第 %d/%d 段清单与目录不符", i+1, len(m.Parts))
		}
		if err := man.Verify(pub); err != nil {
			return nil, nil, fmt.Errorf("第 %d/%d 段清单验签失败: %w", i+1, len(m.Parts), err)
		}
		if len(man.Chunks) == 0 {
			return nil, nil, fmt.Errorf("第 %d/%d 段清单为空", i+1, len(m.Parts))
		}
		manifests[i] = man
	}
	return manifests, pub, nil
}

func manifestsCompatible(canonical, other []*chunk.Manifest) bool {
	if len(canonical) != len(other) {
		return false
	}
	for i := range canonical {
		a, b := canonical[i], other[i]
		if a.FileID != b.FileID || a.Size != b.Size || len(a.Chunks) != len(b.Chunks) {
			return false
		}
		bsa, bsb := a.ChunkSize, b.ChunkSize
		if bsa <= 0 {
			bsa = chunk.ChunkSize
		}
		if bsb <= 0 {
			bsb = chunk.ChunkSize
		}
		if bsa != bsb {
			return false
		}
		for j := range a.Chunks {
			if a.Chunks[j] != b.Chunks[j] {
				return false
			}
		}
	}
	return true
}

type parallelBlockTask struct {
	seq      int
	partIdx  int
	blockIdx int
	key      string
	hash     string
}

type parallelBlockResult struct {
	seq     int
	data    []byte
	peerIdx int
	err     error
}

// fetchMetaFromPeersParallel 从多个拥有同一音频内容的节点并行取块：
// 先校验各节点清单，再把块分配给多个工作协程按轮转顺序向不同节点拉取，单块失败会自动换节点重试；
// 收到的块按顺序写入 sink 与整曲缓冲，最后仍做逐块 SHA-256、逐段 SHA-256 与整曲 SHA-256 校验。
func (s *Service) fetchMetaFromPeersParallel(providers []Provider, progress TrackProgress, sink TrackSink) ([]byte, string, string, error) {
	if len(providers) < 2 {
		return nil, "", "", errors.New("并行取回需要至少两个提供节点")
	}
	m := providers[0].Meta
	if m == nil || !validMeta(m) {
		return nil, "", "", errors.New("目录条目无效")
	}
	// 1) 先找到一个可用节点作为清单基准，再并行验证其他节点的清单。
	var canonical *parallelPeer
	var lastErr error
	for _, p := range providers {
		manifests, _, err := s.fetchPeerManifests(p)
		if err != nil {
			lastErr = err
			continue
		}
		canonical = &parallelPeer{peer: p, fetch: fetchFn(s.fetchKeyFor(p.PeerID, false)), manifests: manifests}
		break
	}
	if canonical == nil {
		if lastErr == nil {
			lastErr = errors.New("没有可用节点")
		}
		return nil, "", "", lastErr
	}
	active := []*parallelPeer{canonical}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range providers {
		if p.PeerID == canonical.peer.PeerID {
			continue
		}
		p := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			manifests, _, err := s.fetchPeerManifests(p)
			if err != nil || !manifestsCompatible(canonical.manifests, manifests) {
				return
			}
			mu.Lock()
			if len(active) < 4 { // 超过 4 个节点时收益有限，避免对播放流造成过多并发请求
				active = append(active, &parallelPeer{peer: p, fetch: fetchFn(s.fetchKeyFor(p.PeerID, false)), manifests: manifests})
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(active) < 2 {
		// 其他节点清单不可用/不一致时退回单节点取回，避免破坏兼容性。
		data, err := s.fetchMetaFromPeer(canonical.peer.PeerID, canonical.peer.Meta, progress, sink)
		return data, canonical.peer.PeerID, canonical.peer.PeerName, err
	}
	sort.SliceStable(active, func(i, j int) bool {
		return s.peerScore(active[i].peer.PeerID) < s.peerScore(active[j].peer.PeerID)
	})

	// 2) 构建按顺序排列的块任务。
	var tasks []parallelBlockTask
	totalBlocks := 0
	for pi, man := range canonical.manifests {
		totalBlocks += len(man.Chunks)
		for bi, ch := range man.Chunks {
			tasks = append(tasks, parallelBlockTask{seq: len(tasks), partIdx: pi, blockIdx: bi, key: chunk.ChunkKey(ch), hash: ch})
		}
	}
	if totalBlocks == 0 {
		return nil, "", "", errors.New("音频分段清单为空")
	}

	var buf bytes.Buffer
	buf.Grow(int(m.Size))
	began := false
	if sink != nil {
		sink.Begin(m.Size, m.Ext)
		began = true
	}
	fail := func(err error) ([]byte, string, string, error) {
		if began && sink != nil {
			sink.Abort(err)
		}
		return nil, "", "", err
	}
	progress("p2p_fetch", 0, totalBlocks)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobCh := make(chan int)
	resCh := make(chan parallelBlockResult, 8)
	workers := len(active) * 2
	if workers < 2 {
		workers = 2
	}
	if workers > 6 {
		workers = 6
	}
	var rr atomic.Uint64
	var workerWG sync.WaitGroup
	for w := 0; w < workers; w++ {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for seq := range jobCh {
				if ctx.Err() != nil {
					return
				}
				task := tasks[seq]
				start := int(rr.Add(1)-1) % len(active)
				var block []byte
				var peerIdx int = -1
				var last error
				skippedUnhealthy := false
				if cachedBlock := s.loadPartialBlock(task.hash); len(cachedBlock) > 0 {
					sum := sha256.Sum256(cachedBlock)
					if hex.EncodeToString(sum[:]) == task.hash {
						block = cachedBlock
					}
				}
				for attempt := 0; block == nil && attempt < len(active); attempt++ {
					idx := (start + attempt) % len(active)
					// 连续失败多次的节点排到本轮最后再试，减少坏节点拖慢整体进度。
					if active[idx].fails.Load() >= 3 {
						skippedUnhealthy = true
						continue
					}
					t0 := time.Now()
					data, err := active[idx].fetch(task.key)
					s.recordPeerResult(active[idx].peer.PeerID, time.Since(t0), err == nil)
					if err == nil {
						sum := sha256.Sum256(data)
						if hex.EncodeToString(sum[:]) == task.hash {
							block = data
							peerIdx = idx
							s.savePartialBlock(task.hash, data)
							last = nil
							break
						}
						err = errors.New("块哈希不匹配")
					}
					active[idx].fails.Add(1)
					last = err
				}
				if block == nil && skippedUnhealthy {
					// 如果有节点因健康检查被跳过，最后兜底全量试一遍，避免所有节点都失败时直接放弃。
					for idx := range active {
						t0 := time.Now()
						data, err := active[idx].fetch(task.key)
						s.recordPeerResult(active[idx].peer.PeerID, time.Since(t0), err == nil)
						if err == nil {
							sum := sha256.Sum256(data)
							if hex.EncodeToString(sum[:]) == task.hash {
								block = data
								peerIdx = idx
								s.savePartialBlock(task.hash, data)
								last = nil
								break
							}
							err = errors.New("块哈希不匹配")
						}
						active[idx].fails.Add(1)
						last = err
					}
				}
				if block == nil {
					if last == nil {
						last = errors.New("所有节点均不可用")
					}
					select {
					case resCh <- parallelBlockResult{seq: seq, err: last}:
					case <-ctx.Done():
					}
					return
				}
				select {
				case resCh <- parallelBlockResult{seq: seq, data: block, peerIdx: peerIdx}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(resCh)
		workerWG.Wait()
	}()
	go func() {
		defer close(jobCh)
		for i := range tasks {
			select {
			case jobCh <- i:
			case <-ctx.Done():
				return
			}
		}
	}()

	// 3) 按块序号顺序消费结果：校验分段与整曲哈希，并顺序写入播放流，保证流式播放不抖动。
	pending := make(map[int]parallelBlockResult)
	next := 0
	done := 0
	peerUse := make([]int, len(active))
	curPart := -1
	var partBuf bytes.Buffer
	for done < totalBlocks {
		select {
		case res, ok := <-resCh:
			if !ok {
				return fail(fmt.Errorf("并行取回中断（已完成 %d/%d 块）", done, totalBlocks))
			}
			if res.err != nil {
				cancel()
				return fail(fmt.Errorf("第 %d/%d 块并行取回失败: %w", res.seq+1, totalBlocks, res.err))
			}
			pending[res.seq] = res
		case <-ctx.Done():
			return fail(ctx.Err())
		}
		for {
			res, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			task := tasks[next]
			if task.partIdx != curPart {
				curPart = task.partIdx
				partBuf.Reset()
			}
			part := m.Parts[task.partIdx]
			if int64(partBuf.Len())+int64(len(res.data)) > part.Size {
				cancel()
				return fail(fmt.Errorf("第 %d/%d 段第 %d 块内容超长", task.partIdx+1, len(m.Parts), task.blockIdx+1))
			}
			partBuf.Write(res.data)
			if sink != nil {
				if werr := sink.Write(res.data); werr != nil {
					cancel()
					return fail(fmt.Errorf("写入播放流失败: %w", werr))
				}
			}
			if res.peerIdx >= 0 {
				peerUse[res.peerIdx]++
			}
			if task.blockIdx == len(canonical.manifests[task.partIdx].Chunks)-1 {
				if int64(partBuf.Len()) != part.Size {
					cancel()
					return fail(fmt.Errorf("第 %d/%d 段长度不符（%d != %d）", task.partIdx+1, len(m.Parts), partBuf.Len(), part.Size))
				}
				ps := sha256.Sum256(partBuf.Bytes())
				if hex.EncodeToString(ps[:]) != part.Hash {
					cancel()
					return fail(fmt.Errorf("第 %d/%d 段哈希校验失败", task.partIdx+1, len(m.Parts)))
				}
				buf.Write(partBuf.Bytes())
				partBuf.Reset()
			}
			next++
			done++
			progress("p2p_fetch", done, totalBlocks)
		}
	}
	cancel()
	if int64(buf.Len()) != m.Size {
		return fail(fmt.Errorf("取回大小不符（%d != %d）", buf.Len(), m.Size))
	}
	sum := sha256.Sum256(buf.Bytes())
	if hex.EncodeToString(sum[:]) != m.Hash {
		return fail(errors.New("整曲哈希校验失败（内容与目录不符）"))
	}
	bestIdx := 0
	for i := range peerUse {
		if peerUse[i] > peerUse[bestIdx] {
			bestIdx = i
		}
	}
	for _, t := range tasks {
		s.clearPartialBlocks([]string{t.hash})
	}
	return buf.Bytes(), active[bestIdx].peer.PeerID, active[bestIdx].peer.PeerName, nil
}

// fetchMetaFromPeer 从节点 peerID 取回整首音频：逐段取回并校验（逐块 SHA-256、
// 每段整段 SHA-256/长度、整曲 SHA-256）。每段的 chunk 清单须由该节点签名。
func (s *Service) fetchMetaFromPeer(peerID string, m *cache.Meta, progress TrackProgress, sink TrackSink) ([]byte, error) {
	if !validMeta(m) {
		return nil, errors.New("目录条目无效")
	}
	card := s.peerCard(peerID)
	if card == nil {
		return nil, errors.New("缺少该节点见面卡，无法验签")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	fetcher := fetchFn(s.fetchKeyFor(peerID, false))

	// 1) 先取回并验证各段清单（签名者必须是该节点），同时算出总块数用于进度。
	manifests := make([]*chunk.Manifest, len(m.Parts))
	totalBlocks := 0
	for i, part := range m.Parts {
		man, err := chunk.FetchManifest(fetcher, part.Hash)
		if err != nil {
			return nil, fmt.Errorf("取第 %d/%d 段清单失败: %w", i+1, len(m.Parts), err)
		}
		if man.Pub != peerID || man.FileID != part.Hash || man.Size != part.Size {
			return nil, fmt.Errorf("第 %d/%d 段清单与目录不符", i+1, len(m.Parts))
		}
		if err := man.Verify(pub); err != nil {
			return nil, fmt.Errorf("第 %d/%d 段清单验签失败: %w", i+1, len(m.Parts), err)
		}
		if len(man.Chunks) == 0 {
			return nil, fmt.Errorf("第 %d/%d 段清单为空", i+1, len(m.Parts))
		}
		manifests[i] = man
		totalBlocks += len(man.Chunks)
	}

	// 2) 逐块取回（每块校验哈希），逐段校验，最后整曲校验。
	var buf bytes.Buffer
	buf.Grow(int(m.Size))
	done := 0
	began := false
	if sink != nil {
		sink.Begin(m.Size, m.Ext)
		began = true
	}
	fail := func(err error) ([]byte, error) {
		if began && sink != nil {
			sink.Abort(err)
		}
		return nil, err
	}
	progress("p2p_fetch", 0, totalBlocks)
	blockHashes := make([]string, 0, totalBlocks)
	for i, part := range m.Parts {
		man := manifests[i]
		bs := man.ChunkSize
		if bs <= 0 {
			bs = chunk.ChunkSize
		}
		var partBuf bytes.Buffer
		for bi, ch := range man.Chunks {
			var block []byte
			if cached := s.loadPartialBlock(ch); len(cached) > 0 {
				sum := sha256.Sum256(cached)
				if hex.EncodeToString(sum[:]) == ch {
					block = cached
				}
			}
			if block == nil {
				t0 := time.Now()
				data, err := fetcher.Fetch(chunk.ChunkKey(ch))
				s.recordPeerResult(peerID, time.Since(t0), err == nil)
				if err != nil {
					return fail(fmt.Errorf("第 %d/%d 段第 %d 块不可达: %w", i+1, len(m.Parts), bi+1, err))
				}
				if len(data) > bs || int64(partBuf.Len())+int64(len(data)) > part.Size {
					return fail(fmt.Errorf("第 %d/%d 段第 %d 块内容超长", i+1, len(m.Parts), bi+1))
				}
				sum := sha256.Sum256(data)
				if hex.EncodeToString(sum[:]) != ch {
					return fail(fmt.Errorf("第 %d/%d 段第 %d 块哈希不匹配", i+1, len(m.Parts), bi+1))
				}
				s.savePartialBlock(ch, data)
				block = data
			}
			if len(block) > bs || int64(partBuf.Len())+int64(len(block)) > part.Size {
				return fail(fmt.Errorf("第 %d/%d 段第 %d 块内容超长", i+1, len(m.Parts), bi+1))
			}
			partBuf.Write(block)
			if sink != nil {
				if werr := sink.Write(block); werr != nil {
					return fail(fmt.Errorf("写入播放流失败: %w", werr))
				}
			}
			blockHashes = append(blockHashes, ch)
			done++
			progress("p2p_fetch", done, totalBlocks)
		}
		if int64(partBuf.Len()) != part.Size {
			return fail(fmt.Errorf("第 %d/%d 段长度不符（%d != %d）", i+1, len(m.Parts), partBuf.Len(), part.Size))
		}
		ps := sha256.Sum256(partBuf.Bytes())
		if hex.EncodeToString(ps[:]) != part.Hash {
			return fail(fmt.Errorf("第 %d/%d 段哈希校验失败", i+1, len(m.Parts)))
		}
		buf.Write(partBuf.Bytes())
	}
	if int64(buf.Len()) != m.Size {
		return fail(fmt.Errorf("取回大小不符（%d != %d）", buf.Len(), m.Size))
	}
	sum := sha256.Sum256(buf.Bytes())
	if hex.EncodeToString(sum[:]) != m.Hash {
		return fail(errors.New("整曲哈希校验失败（内容与目录不符）"))
	}
	s.clearPartialBlocks(blockHashes)
	return buf.Bytes(), nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validMeta(m *cache.Meta) bool {
	if m == nil || !isHex64(m.Hash) || m.Size <= 0 || m.Size > maxTrackBytes {
		return false
	}
	if len(m.Parts) == 0 || len(m.Parts) > cache.MaxParts {
		return false
	}
	var sum int64
	for i, p := range m.Parts {
		if !isHex64(p.Hash) || p.Size <= 0 || p.Size > maxPartBytes {
			return false
		}
		if p.Path != fmt.Sprintf("audio/%s.p%d", m.Hash, i) {
			return false
		}
		sum += p.Size
	}
	return sum == m.Size
}

func cloneMeta(m *cache.Meta) *cache.Meta {
	cp := *m
	cp.Parts = append([]cache.Part(nil), m.Parts...)
	return &cp
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// ---------- 发布（做种） ----------

// PublishAsync 请求尽快重新发布一次共享目录（异步、去抖）。
func (s *Service) PublishAsync() {
	select {
	case s.pubCh <- struct{}{}:
	default:
	}
}

// PublishPlaylistsAsync 请求尽快重新发布一次共享歌单索引（只重发歌单，不重发音频分段）。
func (s *Service) PublishPlaylistsAsync() {
	select {
	case s.pubListCh <- struct{}{}:
	default:
	}
}

func (s *Service) publishPlaylistWorker() {
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			return
		case <-s.pubListCh:
			if timer == nil {
				timer = time.NewTimer(500 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			if s.Seeding() {
				if err := s.PublishPlaylistsNow(); err != nil {
					s.cfg.Logf("[p2p] 发布共享歌单失败: %v", err)
				}
			}
		}
	}
}

// PublishPlaylistsNow 立即重新发布本机共享歌单索引到 Yao 网络。
func (s *Service) PublishPlaylistsNow() error {
	s.plPublishMu.Lock()
	defer s.plPublishMu.Unlock()
	if s.cfg.LocalPlaylists == nil {
		return nil
	}
	pub := &bridgePublisher{s: s}
	n, size, err := s.publishPlaylists(pub, s.identity.NodeIDHex())
	if err != nil {
		return err
	}
	s.cfg.Logf("[p2p] 已发布共享歌单 %d 个（索引 %.1f KB）", n, float64(size)/(1<<10))
	return nil
}

// publishPlaylists 把本机共享歌单拆成「小索引 + 每份歌单独立内容」按 chunk 内容寻址发布，
// 并写入 DHT 指针键 musicnet:playlists:<node>。返回发布的歌单数量与索引字节数。
//
// 索引只包含每份歌单的摘要、前三首预览、完整曲目的内容哈希与大小；单份歌单的完整曲目
// 用 gzip 压缩后单独发布，其他节点打开/导入哪份歌单才取哪一份，不再一次拉几 MB。
func (s *Service) publishPlaylists(pub chunk.Publisher, owner string) (int, int, error) {
	if s.cfg.LocalPlaylists == nil {
		return 0, 0, nil
	}
	pls, err := s.cfg.LocalPlaylists()
	if err != nil {
		return 0, 0, err
	}
	if pls == nil {
		pls = []SharedPlaylist{}
	}
	summaries := make([]SharedPlaylist, 0, len(pls))
	for _, pl := range pls {
		tracks := pl.Tracks
		if tracks == nil {
			tracks = []SharedTrack{}
		}
		detail := PlaylistDetail{
			Version: 1, Node: owner, ID: pl.ID, Name: pl.Name, Cover: sharedPlaylistCover(pl.Cover, tracks),
			UpdatedAt: pl.UpdatedAt, TrackCount: len(tracks), Tracks: tracks,
		}
		rawDetail, err := json.Marshal(detail)
		if err != nil {
			return 0, 0, fmt.Errorf("序列化歌单「%s」失败: %w", pl.Name, err)
		}
		gzDetail, err := gzipBytes(rawDetail)
		if err != nil {
			return 0, 0, fmt.Errorf("压缩歌单「%s」失败: %w", pl.Name, err)
		}
		if len(gzDetail) > maxPlaylistBytes {
			return 0, 0, fmt.Errorf("共享歌单「%s」内容过大（压缩后 %.1f MB，上限 %d MB）", pl.Name, float64(len(gzDetail))/(1<<20), maxPlaylistBytes>>20)
		}
		dsum := sha256.Sum256(gzDetail)
		detailHash := hex.EncodeToString(dsum[:])
		detailName := "playlist-" + detailHash[:12] + ".json.gz"
		if err := s.publishBlob(pub, owner, detailHash, detailName, gzDetail, manifestTTL, nil); err != nil {
			return 0, 0, fmt.Errorf("发布共享歌单「%s」内容失败: %w", pl.Name, err)
		}
		summaries = append(summaries, SharedPlaylist{
			ID: pl.ID, Name: pl.Name, Cover: sharedPlaylistCover(pl.Cover, tracks), TrackCount: len(tracks), UpdatedAt: pl.UpdatedAt,
			Tracks: playlistPreviewTracks(tracks), DetailHash: detailHash, DetailSize: int64(len(gzDetail)),
		})
	}
	snap := PlaylistSnapshot{Version: playlistIndexVersion, Node: owner, UpdatedAt: time.Now().UnixMilli(), Playlists: summaries}
	data, err := json.Marshal(snap)
	if err != nil {
		return 0, 0, err
	}
	if len(data) > maxPlaylistBytes {
		return 0, 0, fmt.Errorf("共享歌单索引过大（%.1f MB，上限 %d MB）", float64(len(data))/(1<<20), maxPlaylistBytes>>20)
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := s.publishBlob(pub, owner, hash, "playlists.json", data, manifestTTL, nil); err != nil {
		return 0, 0, fmt.Errorf("发布共享歌单索引失败: %w", err)
	}
	ptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: hash, Size: int64(len(data)), UpdatedAt: snap.UpdatedAt})
	if _, err := pub.Publish(playlistKey(owner), ptr, manifestTTL); err != nil {
		return 0, 0, fmt.Errorf("发布共享歌单指针失败: %w", err)
	}
	return len(pls), len(data), nil
}

func (s *Service) publishWorker() {
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			return
		case <-s.pubCh:
			if timer == nil {
				timer = time.NewTimer(600 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			if s.Seeding() {
				_ = s.PublishNow()
			}
		case <-tick.C:
			if s.Seeding() {
				_ = s.PublishNow()
				s.maybeRepublishUpdate()
			}
		}
	}
}

// publishBlob 把一个二进制对象（音频分段或 catalog.json）按 Yao chunk 层发布：
// 每块 chunk:<块哈希> + 本节点签名的块清单 file:<整文件哈希>。
// 发布前先核对 data 的 SHA-256 == wantHash（内容寻址承诺）。
func (s *Service) publishBlob(pub chunk.Publisher, owner, wantHash, name string, data []byte, ttl time.Duration, onManifest func(*chunk.Manifest)) error {
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != wantHash {
		return fmt.Errorf("对象 %s 内容与期望哈希不符", name)
	}
	m, blocks := chunk.Split(name, data, owner)
	if m.FileID != wantHash {
		return fmt.Errorf("对象 %s 分块后整文件哈希不符", name)
	}
	if err := m.SignWith(func(body []byte) ([]byte, error) {
		sig := s.identity.SignMsg(body)
		if len(sig) == 0 {
			return nil, fmt.Errorf("宿主签名不可用")
		}
		return sig, nil
	}); err != nil {
		return fmt.Errorf("清单签名失败: %w", err)
	}
	if onManifest != nil {
		onManifest(m)
	}
	if err := chunk.Publish(pub, m, blocks, ttl); err != nil {
		return err
	}
	return nil
}

// PublishNow 读取本地缓存目录，把曲目索引与全部音频分段发布到 Yao 网络（同时续期 TTL）。
//
// 顺序：先发音频分段（按内容哈希去重）→ 再发 catalog.json 本体 → 最后更新目录指针，
// 这样其他节点看到新目录时，其中的分段一定已经可取了。
func (s *Service) PublishNow() error {
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	s.setPublishing(true)
	defer s.setPublishing(false)
	store := s.cfg.Store
	if store == nil && s.cfg.ShareDir == "" {
		return errors.New("未配置共享目录")
	}
	owner := s.identity.NodeIDHex()
	pub := &bridgePublisher{s: s}

	var catBytes []byte
	var err error
	if store != nil {
		catBytes, err = store.CatalogBytes()
	} else {
		catBytes, err = os.ReadFile(filepath.Join(s.cfg.ShareDir, "catalog.json"))
	}
	if err != nil {
		s.setPublishResult(0, err)
		return err
	}
	var cat cache.Catalog
	if err := json.Unmarshal(catBytes, &cat); err != nil {
		err = fmt.Errorf("catalog.json 解析失败: %w", err)
		s.setPublishResult(0, err)
		return err
	}
	// 做种白名单开启时，发布目录只包含允许共享的音频（过滤后重新序列化并按其哈希发布）。
	if wlOn, allowed := s.seedWhitelistState(); wlOn {
		filtered := make(map[string]*cache.Meta, len(cat.Tracks))
		for k, m := range cat.Tracks {
			if m != nil && allowed[m.Hash] {
				filtered[k] = m
			}
		}
		cat.Tracks = filtered
		if nb, merr := json.Marshal(&cat); merr == nil {
			catBytes = nb
		}
	}

	blobs := 0
	var failN int
	var firstErr error
	fail := func(err error) {
		failN++
		if firstErr == nil {
			firstErr = err
		}
	}

	// 0) 共享歌单索引先发：对象很小，且不依赖音频分段；避免被大量音频分段发布拖慢可见性。
	if n, size, perr := s.publishPlaylists(pub, owner); perr != nil {
		fail(fmt.Errorf("发布共享歌单失败: %w", perr))
	} else if s.cfg.LocalPlaylists != nil {
		s.cfg.Logf("[p2p] 已发布共享歌单 %d 个（索引 %.1f KB）", n, float64(size)/(1<<10))
	}
	// 单曲热度索引也是小值，同样提前发布并续期 TTL。
	s.heatPublishMu.Lock()
	if herr := s.publishHeatDoc(pub, owner); herr != nil {
		fail(fmt.Errorf("发布单曲热度索引失败: %w", herr))
	}
	s.heatPublishMu.Unlock()

	// 1) 音频分段：同一段哈希只发一次；按曲目分段并发发布，避免启动时
	// 逐个分段等待 DHT 发布超时导致整轮发布拖到好几分钟。
	type publishPart struct {
		trackHash string
		part      cache.Part
		target    serveKeyTarget
	}
	seen := map[string]bool{}
	serveKeys := map[string]serveKeyTarget{}
	audioServe := map[string]audioChunkRef{}
	reused := 0
	var jobs []publishPart
	for _, m := range cat.Tracks {
		if m == nil {
			continue
		}
		kind := "cache"
		if strings.HasPrefix(m.Key, "local:") || m.Source == "local" {
			kind = "local"
		}
		target := serveKeyTarget{TrackHash: m.Hash, Title: m.Title, Artist: m.Artist, Duration: m.Duration, Kind: kind}
		for _, p := range m.Parts {
			if !isHex64(p.Hash) || p.Size <= 0 || p.Size > maxPartBytes || seen[p.Hash] {
				continue
			}
			seen[p.Hash] = true
			if cached := s.publishedParts[p.Hash]; cached != nil && time.Since(cached.at) < audioPartRepublishAfter {
				for k, v := range cached.serve {
					serveKeys[k] = v
				}
				for k, v := range cached.audio {
					audioServe[k] = v
				}
				reused++
				continue
			}
			jobs = append(jobs, publishPart{trackHash: m.Hash, part: p, target: target})
		}
	}

	const publishWorkers = 2
	var resMu sync.Mutex
	jobsCh := make(chan publishPart)
	workerN := publishWorkers
	if len(jobs) < workerN {
		workerN = len(jobs)
	}
	var wg sync.WaitGroup
	for i := 0; i < workerN; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobsCh {
				p := job.part
				var data []byte
				var rerr error
				if store != nil {
					data, rerr = store.ReadPart(job.trackHash, p)
				} else {
					data, rerr = os.ReadFile(filepath.Join(s.cfg.ShareDir, filepath.FromSlash(p.Path)))
				}
				if rerr != nil {
					resMu.Lock()
					fail(fmt.Errorf("读分段 %s 失败: %w", p.Path, rerr))
					resMu.Unlock()
					continue
				}
				var localServe map[string]serveKeyTarget
				pendingAudio := make(map[string]audioChunkRef, 512)
				audioPub := &audioDiskPublisher{base: pub, chunks: pendingAudio}
				if err := s.publishBlob(audioPub, owner, p.Hash, filepath.Base(p.Path), data, manifestTTL, func(man *chunk.Manifest) {
					// DHT 网络上 FindValue 的 Target 是 StoreKey(键) 的哈希，因此按同样方式登记。
					localServe = make(map[string]serveKeyTarget, 1+len(man.Chunks))
					localServe[dht.StoreKey(chunk.FileKey(man.FileID))] = job.target
					bs := man.ChunkSize
					if bs <= 0 {
						bs = chunk.ChunkSize
					}
					for i, ch := range man.Chunks {
						key := chunk.ChunkKey(ch)
						localServe[dht.StoreKey(key)] = job.target
						off := int64(i) * int64(bs)
						length := len(data) - int(off)
						if length > bs {
							length = bs
						}
						if off < 0 || length <= 0 {
							continue
						}
						pendingAudio[dht.StoreKey(key)] = audioChunkRef{
							trackHash: job.trackHash, part: p, offset: off, length: length,
							hash: ch, target: job.target,
						}
					}
				}); err != nil {
					resMu.Lock()
					fail(fmt.Errorf("发布分段 %s 失败: %w", filepath.Base(p.Path), err))
					resMu.Unlock()
					continue
				}
				resMu.Lock()
				for k, v := range localServe {
					serveKeys[k] = v
				}
				for k, v := range pendingAudio {
					audioServe[k] = v
				}
				s.publishedParts[p.Hash] = &audioPartCache{at: time.Now(), serve: localServe, audio: pendingAudio}
				blobs++
				resMu.Unlock()
			}
		}()
	}
	for _, job := range jobs {
		jobsCh <- job
	}
	close(jobsCh)
	wg.Wait()
	// 发布目录指针前先更新可计费键映射：对端看到目录后发起的取用都能被记到对应曲目。
	s.setServeKeys(serveKeys)
	s.setAudioServeKeys(audioServe)

	// 2) 曲目索引本体（内容寻址）+ 3) 目录指针（小值，直接存 DHT）。
	catSum := sha256.Sum256(catBytes)
	catHash := hex.EncodeToString(catSum[:])
	if err := s.publishBlob(pub, owner, catHash, "catalog.json", catBytes, manifestTTL, nil); err != nil {
		fail(fmt.Errorf("发布曲目索引失败: %w", err))
	} else {
		blobs++
		ptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: catHash, Size: int64(len(catBytes)), UpdatedAt: time.Now().UnixMilli()})
		if _, err := pub.Publish(catalogKey(owner), ptr, manifestTTL); err != nil {
			fail(fmt.Errorf("发布目录指针失败: %w", err))
		}
	}

	if failN > 0 {
		err := fmt.Errorf("%d 项发布失败（%s）", failN, firstErr)
		s.setPublishResult(blobs, err)
		s.cfg.Logf("[p2p] 发布告警：成功 %d 个对象，失败 %d 项（%s）", blobs, failN, firstErr)
		return err
	}
	s.setPublishResult(blobs, nil)
	// 曲目摘要（布隆过滤器）在发布成功后更新并尽快重新登记到发现服务器，
	// 让其他节点按曲目键直接筛出可能持有该曲目的节点，不必逐个拉取所有节点的目录。
	keys := make([]string, 0, len(cat.Tracks))
	for k, m := range cat.Tracks {
		if validMeta(m) {
			keys = append(keys, k)
		}
	}
	s.setCatalogIndex(keys)
	if reused > 0 {
		s.cfg.Logf("[p2p] 已发布曲目索引 + %d 个音频分段（复用 %d 个未变更分段，本次发布 %d 个对象）", blobs-1, reused, blobs)
	} else {
		s.cfg.Logf("[p2p] 已发布曲目索引 + %d 个音频分段", blobs-1)
	}
	return nil
}

func (s *Service) setPublishing(v bool) {
	s.mu.Lock()
	s.publishing = v
	s.mu.Unlock()
}

func (s *Service) setPublishResult(files int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPublishAt = time.Now().UnixMilli()
	s.publishedFiles = files
	if err != nil {
		s.lastPublishErr = err.Error()
	} else {
		s.lastPublishErr = ""
	}
}

// Stop 关闭节点与后台循环。
func (s *Service) Stop() {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.stopDiscovery()
		if s.stopMDNS != nil {
			s.stopMDNS()
		}
		s.stopProviderServer()
		s.node.Close()
	})
}
