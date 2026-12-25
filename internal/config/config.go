// Package config 管理 MusicNet 的用户设置（settings.json）与数据目录。
package config

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// CacheLimitGB 是下载缓存目录的容量上限（GB）；0 表示不限。达到上限后不再新增缓存曲目，
	// 已缓存的曲目仍可正常播放与共享（不做自动删除）。
	CacheLimitGB float64 `json:"cache_limit_gb,omitempty"`
	// Language 是界面语言（system 跟随系统 / zh-CN / en / ja / ko / ru / es 等）。
	Language string `json:"language,omitempty"`
	// DiscoveryURL 是公网节点发现服务器地址（如 https://musicnet.example.com）；
	// 默认使用内置发现服务器；显式留空时只使用局域网 mDNS 与手动见面卡。
	DiscoveryURL string `json:"discovery_url"`
	// ShareNowPlaying 控制是否把本机当前正在播放的曲目摘要（只含歌名/歌手/专辑/封面）
	// 发布到 Yao 网络，供其他节点在「共享歌单 → 正在听」里查看。
	ShareNowPlaying bool `json:"share_now_playing"`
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
		Quality:         QualityHigh,
		Platform:        "netease",
		P2PEnabled:      true,
		Seeding:         true,
		GDAPI:           DefaultGDAPI,
		Language:        "system",
		DiscoveryURL:    DefaultDiscoveryURL,
		ShareNowPlaying: true,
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
	if strings.TrimSpace(s.Language) == "" {
		s.Language = d.Language
	}
	s.DiscoveryURL = strings.TrimSpace(s.DiscoveryURL)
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
	fn(&s.cur)
	s.cur = normalize(s.cur)
	return s.cur, s.saveLocked()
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
