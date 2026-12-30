// Package config 管理 MusicNet 的用户设置（settings.json）与数据目录。
package config

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 音质档位（与 music-lib 的规范值一致）。
const (
	QualityStandard = "standard" // 128k
	QualityHigher   = "higher"   // 192k
	QualityHigh     = "high"     // 320k
	QualityLossless = "lossless" // FLAC
)

// DefaultGDAPI 是 GD 音乐台的公开接口地址（可作为网易云/JOOX 的备用解析）。
const DefaultGDAPI = "https://music-api.gdstudio.xyz/api.php"

// DefaultDiscoveryURL 是内置的公网节点发现服务器地址；客户端默认使用它自动发现节点，
// 用户可在设置里改地址或留空关闭。
const DefaultDiscoveryURL = "http://110.41.133.112:8787"

// Settings 是持久化的用户设置。
type Settings struct {
	Quality    string `json:"quality"`     // 首选音质
	Platform   string `json:"platform"`    // 默认搜索平台
	P2PEnabled bool   `json:"p2p_enabled"` // 解析时优先走 P2P
	Seeding    bool   `json:"seeding"`     // 把本地缓存发布到网络（贡献缓存）
	GDAPI      string `json:"gd_api"`      // GD 音乐台接口地址
	// CacheDir 是必需的托管缓存目录（可为 NAS 挂载路径）；空表示使用默认 <数据目录>/share。
	CacheDir string `json:"cache_dir,omitempty"`
	// LibraryDirs 是用户额外添加的本地曲库文件夹列表（可多个，支持 NAS 路径）。
	// 程序会扫描这些文件夹里的音乐直接加入本地曲库并共享，不会复制或移动原文件。
	LibraryDirs []string `json:"library_dirs,omitempty"`
	// CacheLimitGB 是下载缓存目录的容量上限（GB）；0 表示不限。
	// 达到上限时按最近访问时间自动清理非收藏 / 非歌单 / 非最近播放的缓存，为新媒体腾出空间。
	CacheLimitGB float64 `json:"cache_limit_gb,omitempty"`
	// SeedUploadLimitKB 是做种（音乐音频上传）的全局限速，单位 KB/s；0 表示不限速。
	SeedUploadLimitKB int `json:"seed_upload_limit_kb,omitempty"`
	// SeedScheduleEnabled 控制是否只在指定时段内允许音乐音频做种上传。
	SeedScheduleEnabled bool `json:"seed_schedule_enabled,omitempty"`
	// SeedScheduleStart / SeedScheduleEnd 是做种时段（本地时间 HH:MM）。
	// 跨午夜填写如 23:00 → 07:00；开始与结束相同表示全天允许。
	SeedScheduleStart string `json:"seed_schedule_start,omitempty"`
	SeedScheduleEnd   string `json:"seed_schedule_end,omitempty"`
	// Language 是界面语言（system 跟随系统 / zh-CN / en / ja / ko / ru / es 等）。
	Language string `json:"language,omitempty"`
	// DiscoveryURL 是公网节点发现服务器地址（如 https://musicnet.example.com）；
	// 默认使用内置发现服务器；显式留空时只使用局域网 mDNS 与手动见面卡。
	DiscoveryURL string `json:"discovery_url"`
	// ShareNowPlaying 控制是否把本机当前正在播放的曲目摘要（只含歌名/歌手/专辑/封面）
	// 发布到 Yao 网络，供其他节点在「共享歌单 → 正在听」里查看。
	ShareNowPlaying bool `json:"share_now_playing"`
	// UIStyle 是界面风格（default 经典深色 / smooth 透明玻璃 / light 云白亮色），参与设备间设置同步。
	UIStyle string `json:"ui_style,omitempty"`
	// SeedWhitelistEnabled 开启后仅共享白名单歌单（以及可选的本地曲库）中的曲目。
	SeedWhitelistEnabled bool `json:"seed_whitelist_enabled,omitempty"`
	// SeedWhitelistIncludeLocal 开启白名单时同时允许共享本地曲库文件。
	SeedWhitelistIncludeLocal bool `json:"seed_whitelist_include_local,omitempty"`
	// UpdatedAt 是设置最后修改时间（用于自有设备间设置同步的冲突比较）。
	UpdatedAt int64 `json:"updated_at,omitempty"`
	// DeviceSyncEnabled 控制是否开启自有设备间同步（收藏、歌单与可同步设置）。
	DeviceSyncEnabled bool `json:"device_sync_enabled,omitempty"`
	// DeviceSyncKey 是自有设备间共享的同步码（base64url 32 字节密钥，仅凭此码才能解密同步内容）。
	DeviceSyncKey string `json:"device_sync_key,omitempty"`
}

// SyncSettings 是会在自有设备间同步的设置子集。
// 缓存目录、本地曲库文件夹等与具体设备路径相关的字段不参与同步。
type SyncSettings struct {
	Quality                   string  `json:"quality"`
	Platform                  string  `json:"platform"`
	P2PEnabled                bool    `json:"p2p_enabled"`
	Seeding                   bool    `json:"seeding"`
	CacheLimitGB              float64 `json:"cache_limit_gb,omitempty"`
	SeedUploadLimitKB         int     `json:"seed_upload_limit_kb,omitempty"`
	SeedScheduleEnabled       bool    `json:"seed_schedule_enabled,omitempty"`
	SeedScheduleStart         string  `json:"seed_schedule_start,omitempty"`
	SeedScheduleEnd           string  `json:"seed_schedule_end,omitempty"`
	Language                  string  `json:"language,omitempty"`
	DiscoveryURL              string  `json:"discovery_url"`
	ShareNowPlaying           bool    `json:"share_now_playing"`
	UIStyle                   string  `json:"ui_style,omitempty"`
	SeedWhitelistEnabled      bool    `json:"seed_whitelist_enabled,omitempty"`
	SeedWhitelistIncludeLocal bool    `json:"seed_whitelist_include_local,omitempty"`
	UpdatedAt                 int64   `json:"updated_at"`
}

// SyncView 提取可跨设备同步的设置。
func (s Settings) SyncView() SyncSettings {
	return SyncSettings{
		Quality: s.Quality, Platform: s.Platform, P2PEnabled: s.P2PEnabled, Seeding: s.Seeding,
		CacheLimitGB: s.CacheLimitGB, SeedUploadLimitKB: s.SeedUploadLimitKB,
		SeedScheduleEnabled: s.SeedScheduleEnabled, SeedScheduleStart: s.SeedScheduleStart, SeedScheduleEnd: s.SeedScheduleEnd,
		Language: s.Language, DiscoveryURL: s.DiscoveryURL,
		ShareNowPlaying: s.ShareNowPlaying, UIStyle: s.UIStyle,
		SeedWhitelistEnabled: s.SeedWhitelistEnabled, SeedWhitelistIncludeLocal: s.SeedWhitelistIncludeLocal,
		UpdatedAt: s.UpdatedAt,
	}
}

// CacheLimitBytes 把 GB 上限换算为字节数；0 表示不限。
func (s Settings) CacheLimitBytes() int64 {
	if s.CacheLimitGB <= 0 || math.IsNaN(s.CacheLimitGB) || math.IsInf(s.CacheLimitGB, 0) {
		return 0
	}
	return int64(s.CacheLimitGB * float64(int64(1)<<30))
}

func defaults() Settings {
	return Settings{
		Quality:           QualityHigh,
		Platform:          "netease",
		P2PEnabled:        true,
		Seeding:           true,
		GDAPI:             DefaultGDAPI,
		Language:          "system",
		DiscoveryURL:      DefaultDiscoveryURL,
		ShareNowPlaying:   true,
		UIStyle:           "default",
		SeedScheduleStart: "00:00",
		SeedScheduleEnd:   "00:00",
	}
}

// Store 是带文件落盘的设置存储。
type Store struct {
	path string
	mu   sync.RWMutex
	cur  Settings
}

// Open 读取设置文件；不存在或损坏时回落到默认值。
func Open(path string) (*Store, error) {
	s := &Store{path: path, cur: defaults()}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, s.saveLocked()
		}
		return nil, err
	}
	got := defaults()
	if json.Unmarshal(raw, &got) == nil {
		s.cur = normalize(got)
	}
	return s, nil
}

func normalize(s Settings) Settings {
	d := defaults()
	if s.Quality == "" {
		s.Quality = d.Quality
	}
	switch s.Quality {
	case QualityStandard, QualityHigher, QualityHigh, QualityLossless:
	default:
		s.Quality = d.Quality
	}
	if s.Platform == "" {
		s.Platform = d.Platform
	}
	if s.GDAPI == "" {
		s.GDAPI = d.GDAPI
	}
	if s.CacheLimitGB < 0 || math.IsNaN(s.CacheLimitGB) || math.IsInf(s.CacheLimitGB, 0) {
		s.CacheLimitGB = 0
	}
	if s.SeedUploadLimitKB < 0 {
		s.SeedUploadLimitKB = 0
	}
	const maxSeedLimitKB = 1048576 // 1 GB/s 上限，防止误填极端数值
	if s.SeedUploadLimitKB > maxSeedLimitKB {
		s.SeedUploadLimitKB = maxSeedLimitKB
	}
	s.SeedScheduleStart = normalizeHHMM(s.SeedScheduleStart, d.SeedScheduleStart)
	s.SeedScheduleEnd = normalizeHHMM(s.SeedScheduleEnd, d.SeedScheduleEnd)
	if strings.TrimSpace(s.Language) == "" {
		s.Language = d.Language
	}
	s.DiscoveryURL = strings.TrimSpace(s.DiscoveryURL)
	switch strings.TrimSpace(s.UIStyle) {
	case "smooth", "light", "default":
		s.UIStyle = strings.TrimSpace(s.UIStyle)
	default:
		s.UIStyle = d.UIStyle
	}
	s.DeviceSyncKey = strings.TrimSpace(s.DeviceSyncKey)
	if len(s.LibraryDirs) > 0 {
		seen := map[string]bool{}
		out := make([]string, 0, len(s.LibraryDirs))
		for _, dir := range s.LibraryDirs {
			dir = strings.TrimSpace(dir)
			if dir == "" {
				continue
			}
			dir = filepath.Clean(dir)
			key := strings.ToLower(dir)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, dir)
		}
		s.LibraryDirs = out
	}
	return s
}

// normalizeHHMM 规范化 HH:MM 时间（允许 H:MM），非法时回落到 fallback。
func normalizeHHMM(v, fallback string) string {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) != 2 {
		return fallback
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return fallback
	}
	return fmt.Sprintf("%02d:%02d", h, m)
}

// Get 返回当前设置的副本。
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// Update 用 fn 修改设置并落盘。
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.cur
	fn(&s.cur)
	s.cur = normalize(s.cur)
	// 只有可同步设置实际变化时才更新同步时间戳；切换设备同步开关/同步码不应覆盖其他设备的设置。
	if !sameSyncable(prev, s.cur) {
		s.bumpUpdatedAtLocked()
	}
	return s.cur, s.saveLocked()
}

func sameSyncable(a, b Settings) bool {
	av, bv := a.SyncView(), b.SyncView()
	av.UpdatedAt, bv.UpdatedAt = 0, 0
	return av == bv
}

func (s *Store) bumpUpdatedAtLocked() {
	now := time.Now().UnixMilli()
	if now <= s.cur.UpdatedAt {
		now = s.cur.UpdatedAt + 1
	}
	s.cur.UpdatedAt = now
}

// ApplySync 在远程设置时间更新时应用可跨设备同步的设置子集；
// 缓存目录、本地曲库目录、GD API 等设备本地字段保持不变。
func (s *Store) ApplySync(v SyncSettings) (Settings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.UpdatedAt <= 0 || v.UpdatedAt <= s.cur.UpdatedAt {
		return s.cur, false, nil
	}
	next := s.cur
	next.Quality = v.Quality
	next.Platform = v.Platform
	next.P2PEnabled = v.P2PEnabled
	next.Seeding = v.Seeding
	next.CacheLimitGB = v.CacheLimitGB
	next.SeedUploadLimitKB = v.SeedUploadLimitKB
	next.SeedScheduleEnabled = v.SeedScheduleEnabled
	next.SeedScheduleStart = v.SeedScheduleStart
	next.SeedScheduleEnd = v.SeedScheduleEnd
	next.Language = v.Language
	next.DiscoveryURL = v.DiscoveryURL
	next.ShareNowPlaying = v.ShareNowPlaying
	next.UIStyle = v.UIStyle
	next.SeedWhitelistEnabled = v.SeedWhitelistEnabled
	next.SeedWhitelistIncludeLocal = v.SeedWhitelistIncludeLocal
	next.UpdatedAt = v.UpdatedAt
	s.cur = normalize(next)
	if err := s.saveLocked(); err != nil {
		return s.cur, false, err
	}
	return s.cur, true, nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cur, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, data)
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DefaultDataDir 返回默认数据目录：%APPDATA%\MusicNet（可用环境变量 MUSICNET_DATA 覆盖）。
func DefaultDataDir() string {
	if v := os.Getenv("MUSICNET_DATA"); v != "" {
		return v
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "MusicNet")
}
