// Package core 负责把各模块按启动顺序装配起来（Wails 窗口与 headless 模式共用）。
package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"musicnet/internal/artist"
	"musicnet/internal/cache"
	"musicnet/internal/config"
	"musicnet/internal/devicesync"
	"musicnet/internal/hostcore"
	"musicnet/internal/library"
	"musicnet/internal/p2p"
	"musicnet/internal/server"
	"musicnet/internal/source"
)

// Options 是启动参数。
type Options struct {
	DataDir string
	UDPPort int    // Yao 节点 UDP 端口（0=随机）
	Name    string // 节点名（写进见面卡）
	NoMDNS  bool
	NoP2P   bool
	Version string
	// DiscoveryURL 覆盖设置里的公网发现服务器；为空时读取 MUSICNET_DISCOVERY_URL 或 settings.json。
	DiscoveryURL  string
	DiscoverySTUN string
	// RelayOnly 以公网中继/更新源身份运行：启用 Yao 中继转发，不参与 mDNS 与主动拨号，
	// 但仍登记到发现服务，供旧客户端直接连上来拉取更新包。
	RelayOnly bool
	// AdvertiseAddr 是写进本机见面卡的固定可达地址（公网种子使用）。
	AdvertiseAddr string
	// HostRuntime 指定统一 Yao-Core 宿主的 runtime.json；空则按
	// YAO_RUNTIME 环境变量、当前目录 runtime.json 顺序发现。
	HostRuntime string
	Logf        func(format string, args ...any)
}

// localPlaylistsFunc 把本机「我的列表」转换成可发布到 Yao 网络的共享歌单快照。
func localPlaylistsFunc(lib *library.Library) func() ([]p2p.SharedPlaylist, error) {
	return func() ([]p2p.SharedPlaylist, error) {
		lists := lib.Lists()
		out := make([]p2p.SharedPlaylist, 0, len(lists))
		for _, l := range lists {
			items := lib.ListItems(l.Key)
			tracks := make([]p2p.SharedTrack, 0, len(items))
			for _, t := range items {
				tracks = append(tracks, p2p.SharedTrack{
					Key: t.Key, Source: t.Source, ID: t.ID, Name: t.Name, Artist: t.Artist, Album: t.Album,
					Duration: t.Duration, Cover: t.Cover, Ext: t.Ext, Bitrate: t.Bitrate, Size: t.Size,
					Link: t.Link, Raw: t.Raw,
				})
			}
			cover := l.Cover
			if strings.TrimSpace(cover) == "" {
				for _, t := range tracks {
					if strings.TrimSpace(t.Cover) != "" {
						cover = t.Cover
						break
					}
				}
			}
			out = append(out, p2p.SharedPlaylist{
				ID: l.Key, Name: l.Name, Cover: cover, TrackCount: len(items), UpdatedAt: l.UpdatedAt, Tracks: tracks,
			})
		}
		return out, nil
	}
}

// App 持有全部运行时组件。
type App struct {
	DataDir    string
	Settings   *config.Store
	Lib        *library.Library
	Cache      *cache.Store
	Src        *source.Manager
	P2P        *p2p.Service
	DeviceSync *devicesync.Service
	Server     *server.Server
	Host       *hostcore.Client
}

// Start 初始化数据目录、曲库、缓存、Yao 节点与 HTTP 服务。
func Start(o Options) (*App, error) {
	if o.Version == "" {
		o.Version = "0.1.106"
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Name == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			o.Name = h
		} else {
			o.Name = "MusicNet"
		}
	}
	if err := os.MkdirAll(o.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	settings, err := config.Open(filepath.Join(o.DataDir, "settings.json"))
	if err != nil {
		return nil, fmt.Errorf("读取设置失败: %w", err)
	}

	// Yao 身份先生成：缓存目录的 catalog.json 要记录本机 node_id。
	p2pDir := filepath.Join(o.DataDir, "p2p")
	id, err := p2p.EnsureIdentity(p2pDir)
	if err != nil {
		return nil, fmt.Errorf("初始化 Yao 身份失败: %w", err)
	}

	defaultShareDir := filepath.Join(o.DataDir, "share")
	st := settings.Get()
	cacheDir := defaultShareDir
	if raw := strings.TrimSpace(st.CacheDir); raw != "" {
		target := strings.TrimSpace(os.ExpandEnv(raw))
		if abs, aerr := filepath.Abs(target); aerr == nil {
			target = abs
		}
		if cerr := os.MkdirAll(target, 0o755); cerr == nil {
			cacheDir = target
		} else {
			o.Logf("[core] 无法访问设置的缓存目录 %s，暂用默认目录: %v", target, cerr)
		}
	}
	cacheStore, err := cache.Open(cacheDir, id.NodeIDHex())
	if err != nil && cacheDir != defaultShareDir {
		o.Logf("[core] 打开缓存目录 %s 失败，回退默认目录: %v", cacheDir, err)
		cacheDir = defaultShareDir
		cacheStore, err = cache.Open(defaultShareDir, id.NodeIDHex())
	}
	if err != nil {
		return nil, fmt.Errorf("打开缓存目录失败: %w", err)
	}
	cacheStore.SetMaxBytes(st.CacheLimitBytes())
	if st.CacheLimitGB > 0 {
		o.Logf("[core] 缓存容量上限 %.2f GB", st.CacheLimitGB)
	}
	o.Logf("[core] 缓存目录 %s", cacheDir)

	lib, err := library.Open(o.DataDir)
	if err != nil {
		return nil, fmt.Errorf("打开曲库失败: %w", err)
	}
	cacheStore.SetProtector(lib.ProtectedTrackKeys)
	if evicted, freed, eerr := cacheStore.EnforceLimit(); eerr != nil {
		o.Logf("[core] 启动时按缓存上限清理失败: %v", eerr)
	} else if evicted > 0 {
		o.Logf("[core] 启动时按缓存上限自动清理 %d 首最久未使用缓存（释放 %.1f MB）", evicted, float64(freed)/(1<<20))
	}

	src := source.New(st.GDAPI)
	artistSvc, err := artist.Open(o.DataDir, o.Logf)
	if err != nil {
		return nil, fmt.Errorf("初始化歌手主页缓存失败: %w", err)
	}

	// 统一 Yao-Core 宿主接入第一层：发现本机活宿主并声明应用。
	// P2P/DHT 仍在过渡期使用本进程自带节点，后续逐项迁到宿主
	// /api/host/v1/node/* 与 /dht/*（宿主不可达时保持原有独立模式）。
	var host *hostcore.Client
	if hc, herr := hostcore.Discover(context.Background(), o.HostRuntime); herr == nil {
		host = hc
		claim := hostcore.AppClaim{
			ID: "musicnet", Ver: o.Version, Name: "MusicNet",
			Tags: []string{"music", "p2p", "player"},
		}
		if derr := hc.Declare(context.Background(), claim); derr != nil {
			o.Logf("[host] 发现统一宿主 %s，但应用声明失败: %v", hc.BaseURL, derr)
		} else {
			o.Logf("[host] 已接入统一 Yao-Core 宿主 %s（mode=%s node=%s）并声明 musicnet",
				hc.BaseURL, hc.Runtime.Mode, shortNode(hc.Runtime.NodeID))
		}
	} else if strings.TrimSpace(o.HostRuntime) != "" || strings.TrimSpace(os.Getenv("YAO_RUNTIME")) != "" {
		o.Logf("[host] 指定的统一宿主不可用，继续独立模式: %v", herr)
	}

	var p2pSvc *p2p.Service
	var syncSvc *devicesync.Service
	var srv *server.Server
	if !o.NoP2P {
		discoveryURL := strings.TrimSpace(o.DiscoveryURL)
		if discoveryURL == "" {
			discoveryURL = strings.TrimSpace(os.Getenv("MUSICNET_DISCOVERY_URL"))
		}
		if discoveryURL == "" && !o.RelayOnly {
			discoveryURL = strings.TrimSpace(st.DiscoveryURL)
		}
		discoverySTUN := strings.TrimSpace(o.DiscoverySTUN)
		if discoverySTUN == "" {
			discoverySTUN = strings.TrimSpace(os.Getenv("MUSICNET_DISCOVERY_STUN"))
		}
		p2pSvc, err = p2p.New(p2p.Config{
			Dir:            p2pDir,
			DataDir:        o.DataDir,
			ShareDir:       cacheDir,
			Store:          cacheStore,
			Version:        o.Version,
			UDPPort:        o.UDPPort,
			Name:           o.Name,
			DisableMDNS:    o.NoMDNS,
			DiscoveryURL:   discoveryURL,
			DiscoverySTUN:  discoverySTUN,
			RelayOnly:      o.RelayOnly,
			AdvertiseAddr:  o.AdvertiseAddr,
			Logf:           o.Logf,
			LocalPlaylists: localPlaylistsFunc(lib),
			// 动态快照只读本地缓存（不触发网络），由 Server 从收藏/列表/收藏歌单相关歌手中提取。
			LocalActivities: func() []artist.Activity {
				if srv == nil {
					return nil
				}
				return srv.LocalActivitySnapshot()
			},
		}, id)
		if err != nil {
			// P2P 是增强能力：节点起不来（端口占用等）时降级为纯本地播放器。
			o.Logf("[core] Yao 节点启动失败，降级为纯本地模式: %v", err)
			p2pSvc = nil
		} else {
			p2pSvc.SetSeeding(st.Seeding)
			p2pSvc.SetShareNowPlaying(st.ShareNowPlaying)
			p2pSvc.SetSeedControl(st.SeedUploadLimitKB, st.SeedScheduleEnabled, st.SeedScheduleStart, st.SeedScheduleEnd)
			p2pSvc.PublishAsync()
		}
	}
	if p2pSvc != nil {
		syncSvc = devicesync.New(devicesync.Deps{
			Lib:       lib,
			Settings:  settings,
			Transport: p2pSvc,
			Logf:      o.Logf,
			OnSettingsApplied: func(cur config.Settings) {
				cacheStore.SetMaxBytes(cur.CacheLimitBytes())
				if evicted, freed, eerr := cacheStore.EnforceLimit(); eerr != nil {
					o.Logf("[core] 按新缓存上限清理失败: %v", eerr)
				} else if evicted > 0 {
					o.Logf("[core] 按新缓存上限自动清理 %d 首最久未使用缓存（释放 %.1f MB）", evicted, float64(freed)/(1<<20))
				}
				p2pSvc.SetSeeding(cur.Seeding)
				p2pSvc.SetShareNowPlaying(cur.ShareNowPlaying)
				p2pSvc.SetDiscoveryURL(cur.DiscoveryURL)
				p2pSvc.SetSeedControl(cur.SeedUploadLimitKB, cur.SeedScheduleEnabled, cur.SeedScheduleStart, cur.SeedScheduleEnd)
				if srv != nil {
					srv.RefreshSeedWhitelist()
				}
				if cur.Seeding {
					p2pSvc.PublishAsync()
				}
			},
			OnLibraryChanged: func() {
				p2pSvc.PublishPlaylistsAsync()
				if srv != nil {
					srv.WarmActivityFeedAsync()
				}
			},
		})
	}

	srv = server.New(server.Deps{
		DataDir:         o.DataDir,
		Version:         o.Version,
		Lib:             lib,
		Cache:           cacheStore,
		Src:             src,
		Artists:         artistSvc,
		P2P:             p2pSvc,
		DeviceSync:      syncSvc,
		Settings:        settings,
		DefaultCacheDir: defaultShareDir,
		Logf:            o.Logf,
	})
	if syncSvc != nil {
		syncSvc.Start()
	}
	if p2pSvc != nil {
		srv.RefreshSeedWhitelist()
	}
	// 后台识别缓存目录里已有的音乐文件并发布到 Yao 网络，不阻塞窗口启动。
	srv.StartStartupScan()
	// 动态后台预热：启动后提前拉取/合并收藏相关歌手的动态，打开「动态」页时直接命中缓存。
	srv.StartActivityFeedWarm()
	// 启动后自动续传之前保存的离线歌单（延迟执行，不阻塞启动）。
	srv.StartOfflineResume()

	return &App{
		DataDir:    o.DataDir,
		Settings:   settings,
		Lib:        lib,
		Cache:      cacheStore,
		Src:        src,
		P2P:        p2pSvc,
		DeviceSync: syncSvc,
		Server:     srv,
		Host:       host,
	}, nil
}

func shortNode(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 12 {
		return id[:12] + "…"
	}
	return id
}

// Close 按逆序关闭组件。
func (a *App) Close() {
	if a == nil {
		return
	}
	if a.Host != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = a.Host.Withdraw(ctx, "musicnet")
		cancel()
	}
	if a.DeviceSync != nil {
		a.DeviceSync.Close()
	}
	if a.P2P != nil {
		a.P2P.Stop()
	}
	if a.Lib != nil {
		_ = a.Lib.Close()
	}
}
