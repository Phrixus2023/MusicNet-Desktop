// Package server 提供 MusicNet 的本地 HTTP API 与音频流服务。
//
// 前端（Wails WebView 或浏览器）通过相对路径 /api/... 访问；Wails 模式下
// 由 AssetServer 的 Handler 兜底转进来，headless 模式下由同一个 mux 直接提供。
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"musicnet/docs"
	"musicnet/internal/artist"
	"musicnet/internal/cache"
	"musicnet/internal/config"
	"musicnet/internal/devicesync"
	"musicnet/internal/library"
	"musicnet/internal/model"
	"musicnet/internal/p2p"
	"musicnet/internal/source"
)

// Deps 是 Server 的依赖集合。
type Deps struct {
	DataDir         string // 数据目录（用于日志/更新包等运行状态统计）
	Version         string
	Lib             *library.Library
	Cache           *cache.Store
	Src             *source.Manager
	Artists         *artist.Service
	P2P             *p2p.Service // 可能为 nil（关闭 P2P）
	DeviceSync      *devicesync.Service
	Settings        *config.Store
	DefaultCacheDir string // 默认缓存目录（<数据目录>/share）
	Logf            func(format string, args ...any)
}

// Server 聚合 HTTP 路由与准备任务状态。
type Server struct {
	d        Deps
	mux      *http.ServeMux
	jobs     *jobStore
	client   *http.Client
	coverCli *http.Client

	cacheMu     sync.Mutex
	cacheTask   *cacheTask
	cacheCancel context.CancelFunc
	offline     *offlineManager

	// 运行期下载统计（用于节点健康诊断，按本地日期重置）。
	statMu            sync.Mutex
	statDay           string
	statDownloadBytes int64
	statP2PBytes      int64
	statOnlineBytes   int64

	// 动态汇总后台预热与在线节点互通状态。
	feedBuildMu    sync.Mutex
	feedWarmCh     chan struct{}
	feedWarmOnce   sync.Once
	feedWarming    atomic.Bool
	feedLastShared atomic.Int64

	// 运行状态 CPU 百分比采样（两次 /api/runtime/status 请求之间的差值）。
	cpuMu      sync.Mutex
	cpuLastSec float64
	cpuLastAt  time.Time

	// 音频指纹后台补算任务状态。
	fpScanMu sync.Mutex
	fpScan   fingerprintScanState

	// 内存压力自动回收节流。
	trimMu     sync.Mutex
	lastTrimAt time.Time
}

// New 构造 Server 并注册全部路由。
func New(d Deps) *Server {
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	s := &Server{
		d:          d,
		mux:        http.NewServeMux(),
		jobs:       newJobStore(),
		client:     &http.Client{Timeout: 180 * time.Second},
		feedWarmCh: make(chan struct{}, 1),
	}
	s.offline = newOfflineManager(s)
	s.routes()
	return s
}

// Handler 返回 HTTP 处理器。
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	// Go 1.22+ 模式路由：方法 + 路径 + 通配符。
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("GET /api/runtime/status", s.handleRuntimeStatus)
	s.mux.HandleFunc("POST /api/runtime/trim", s.handleRuntimeTrim)
	s.mux.HandleFunc("GET /api/runtime/diagnostic", s.handleRuntimeDiagnostic)
	s.mux.HandleFunc("GET /api/about", s.handleAbout)
	s.mux.HandleFunc("GET /api/about/help", s.handleAboutHelp)
	s.mux.HandleFunc("GET /api/about/changelog", s.handleAboutChangelog)
	s.mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("GET /api/search", s.handleSearch)
	s.mux.HandleFunc("GET /api/playlist", s.handlePlaylist)
	s.mux.HandleFunc("GET /api/album", s.handleAlbum)
	s.mux.HandleFunc("GET /api/lyric", s.handleLyric)
	s.mux.HandleFunc("GET /api/comments", s.handleComments)
	s.mux.HandleFunc("GET /api/artist/links", s.handleArtistLinks)
	s.mux.HandleFunc("POST /api/artist/links", s.handleArtistLinkBind)
	s.mux.HandleFunc("GET /api/artist/activity", s.handleArtistActivity)
	s.mux.HandleFunc("GET /api/activity/feed", s.handleActivityFeed)
	s.mux.HandleFunc("GET /api/activity/feed/stream", s.handleActivityFeedStream)
	s.mux.HandleFunc("GET /api/radio/stations", s.handleRadioStations)
	s.mux.HandleFunc("GET /api/radio/stream/{id}", s.handleRadioStream)
	s.mux.HandleFunc("GET /api/radio/hls/{id}/index.m3u8", s.handleRadioHLSManifest)
	s.mux.HandleFunc("GET /api/radio/hls/{id}/res", s.handleRadioHLSResource)
	s.mux.HandleFunc("GET /api/lists", s.handleLists)
	s.mux.HandleFunc("POST /api/lists", s.handleCreateList)
	s.mux.HandleFunc("POST /api/import/playlist", s.handleImportPlaylist)
	s.mux.HandleFunc("GET /api/list/{key}", s.handleListDetail)
	s.mux.HandleFunc("PATCH /api/list/{key}", s.handleRenameList)
	s.mux.HandleFunc("DELETE /api/list/{key}", s.handleDeleteList)
	s.mux.HandleFunc("POST /api/list/{key}/items", s.handleAddListItems)
	s.mux.HandleFunc("POST /api/list/{key}/remove", s.handleRemoveListItem)
	s.mux.HandleFunc("POST /api/favorite", s.handleFavorite)
	s.mux.HandleFunc("GET /api/favorites", s.handleFavorites)
	s.mux.HandleFunc("GET /api/history", s.handleHistory)
	s.mux.HandleFunc("POST /api/history", s.handleAddHistory)
	s.mux.HandleFunc("DELETE /api/history", s.handleClearHistory)
	s.mux.HandleFunc("POST /api/prepare", s.handlePrepare)
	s.mux.HandleFunc("GET /api/prepare/{id}", s.handlePrepareStatus)
	s.mux.HandleFunc("GET /api/offline/status", s.handleOfflineStatus)
	s.mux.HandleFunc("POST /api/offline/toggle", s.handleOfflineToggle)
	s.mux.HandleFunc("POST /api/offline/control", s.handleOfflineControl)
	s.mux.HandleFunc("GET /api/seed-whitelist", s.handleSeedWhitelistGet)
	s.mux.HandleFunc("POST /api/seed-whitelist/toggle", s.handleSeedWhitelistToggle)
	s.mux.HandleFunc("GET /api/fingerprint", s.handleFingerprintGet)
	s.mux.HandleFunc("POST /api/fingerprint/scan", s.handleFingerprintScan)
	s.mux.HandleFunc("GET /api/stream/{id}", s.handleStream)
	s.mux.HandleFunc("GET /api/audio/{hash}", s.handleAudio)
	s.mux.HandleFunc("GET /api/cache", s.handleCacheList)
	s.mux.HandleFunc("GET /api/cache/task", s.handleCacheTask)
	s.mux.HandleFunc("POST /api/cache/location", s.handleCacheLocation)
	s.mux.HandleFunc("POST /api/cache/scan", s.handleCacheScan)
	s.mux.HandleFunc("POST /api/cache/libraries", s.handleCacheLibraryAdd)
	s.mux.HandleFunc("POST /api/cache/libraries/remove", s.handleCacheLibraryRemove)
	s.mux.HandleFunc("POST /api/cache/remove", s.handleCacheRemove)
	s.mux.HandleFunc("GET /api/p2p/status", s.handleP2PStatus)
	s.mux.HandleFunc("GET /api/p2p/health", s.handleP2PHealth)
	s.mux.HandleFunc("GET /api/device-sync/status", s.handleDeviceSyncStatus)
	s.mux.HandleFunc("GET /api/device-sync/qr", s.handleDeviceSyncQR)
	s.mux.HandleFunc("POST /api/device-sync/sync", s.handleDeviceSyncNow)
	s.mux.HandleFunc("POST /api/device-sync/regenerate", s.handleDeviceSyncRegenerate)
	s.mux.HandleFunc("GET /api/p2p/heat", s.handleP2PHeat)
	s.mux.HandleFunc("GET /api/network/now-playing", s.handleNetworkNowPlaying)
	s.mux.HandleFunc("POST /api/now-playing", s.handleSetNowPlaying)
	s.mux.HandleFunc("POST /api/p2p/peers", s.handleAddPeer)
	s.mux.HandleFunc("DELETE /api/p2p/peers/{id}", s.handleRemovePeer)
	s.mux.HandleFunc("POST /api/p2p/peers/{id}/refresh", s.handleRefreshPeer)
	s.mux.HandleFunc("POST /api/p2p/publish", s.handlePublishNow)
	s.mux.HandleFunc("GET /api/network/playlists", s.handleNetworkPlaylists)
	s.mux.HandleFunc("GET /api/network/playlists/stream", s.handleNetworkPlaylistsStream)
	s.mux.HandleFunc("GET /api/network/playlist", s.handleNetworkPlaylist)
	s.mux.HandleFunc("POST /api/network/playlists/import", s.handleImportNetworkPlaylist)
	s.mux.HandleFunc("GET /api/update/status", s.handleUpdateStatus)
	s.mux.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	s.mux.HandleFunc("POST /api/update/download", s.handleUpdateDownload)
	s.mux.HandleFunc("POST /api/update/install", s.handleUpdateInstall)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "接口不存在")
	})
}

func moduleVersion(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path != path {
			continue
		}
		if dep.Replace != nil && dep.Replace.Version != "" && dep.Replace.Version != "(devel)" {
			return dep.Replace.Version
		}
		if dep.Version != "" && dep.Version != "(devel)" {
			return dep.Version
		}
	}
	return ""
}

// handleAbout 返回关于页需要的版本与运行环境信息。
func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	wailsVer := moduleVersion("github.com/wailsapp/wails/v2")
	if wailsVer == "" {
		wailsVer = "v2"
	}
	sqliteVer := moduleVersion("modernc.org/sqlite")
	if sqliteVer == "" {
		sqliteVer = "SQLite"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           "MusicNet Desktop",
		"version":        s.d.Version,
		"go_version":     runtime.Version(),
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
		"platform":       runtime.GOOS + "/" + runtime.GOARCH,
		"wails_version":  wailsVer,
		"sqlite_version": sqliteVer,
		"help_file":      "docs/HELP.md",
		"changelog_file": "docs/RELEASE_NOTES.md",
	})
}

// handleAboutHelp 返回随程序内置的使用帮助文件内容。
func (s *Server) handleAboutHelp(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"title":    "MusicNet 使用帮助",
		"file":     "docs/HELP.md",
		"markdown": docs.HelpMD,
	})
}

// handleAboutChangelog 返回随程序内置的版本更新日志内容。
func (s *Server) handleAboutChangelog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"title":    "MusicNet 更新日志",
		"file":     "docs/RELEASE_NOTES.md",
		"markdown": docs.ChangelogMD,
	})
}

// ---------- JSON 工具 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func readJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return errors.New("请求体为空")
	}
	return json.Unmarshal(body, dst)
}

// ---------- 状态 / 设置 ----------

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	tracks, bytes := s.d.Cache.Stats()
	settings := s.d.Settings.Get()
	var p2pSt *p2p.Status
	if s.d.P2P != nil {
		st := s.d.P2P.Status()
		p2pSt = &st
	}
	cacheInfo := map[string]any{
		"tracks":         tracks,
		"bytes":          bytes,
		"dir":            s.d.Cache.DirPath(),
		"default_dir":    s.d.DefaultCacheDir,
		"configured_dir": settings.CacheDir,
		"library_dirs":   settings.LibraryDirs,
		"local_tracks":   s.d.Cache.LocalTrackCount(),
		"local_bytes":    s.d.Cache.LocalBytes(),
		"managed_bytes":  s.d.Cache.ManagedBytes(),
		"limit_bytes":    s.d.Cache.MaxBytes(),
		"scan":           s.cacheTaskView(),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.d.Version,
		"cache":      cacheInfo,
		"settings":   settings,
		"platforms":  s.d.Src.Platforms(),
		"p2p":        p2pSt,
		"lib_tracks": s.d.Lib.CountTracks(),
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.d.Settings.Get())
}

type settingsPatch struct {
	Quality                   *string  `json:"quality"`
	Platform                  *string  `json:"platform"`
	P2PEnabled                *bool    `json:"p2p_enabled"`
	Seeding                   *bool    `json:"seeding"`
	GDAPI                     *string  `json:"gd_api"`
	CacheLimitGB              *float64 `json:"cache_limit_gb"`
	SeedUploadLimitKB         *int     `json:"seed_upload_limit_kb"`
	SeedScheduleEnabled       *bool    `json:"seed_schedule_enabled"`
	SeedScheduleStart         *string  `json:"seed_schedule_start"`
	SeedScheduleEnd           *string  `json:"seed_schedule_end"`
	Language                  *string  `json:"language"`
	DiscoveryURL              *string  `json:"discovery_url"`
	ShareNowPlaying           *bool    `json:"share_now_playing"`
	UIStyle                   *string  `json:"ui_style"`
	SeedWhitelistEnabled      *bool    `json:"seed_whitelist_enabled"`
	SeedWhitelistIncludeLocal *bool    `json:"seed_whitelist_include_local"`
	DeviceSyncEnabled         *bool    `json:"device_sync_enabled"`
	DeviceSyncKey             *string  `json:"device_sync_key"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var p settingsPatch
	if err := readJSON(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	cur, err := s.d.Settings.Update(func(st *config.Settings) {
		if p.Quality != nil {
			st.Quality = *p.Quality
		}
		if p.Platform != nil {
			st.Platform = *p.Platform
		}
		if p.P2PEnabled != nil {
			st.P2PEnabled = *p.P2PEnabled
		}
		if p.Seeding != nil {
			st.Seeding = *p.Seeding
		}
		if p.GDAPI != nil {
			st.GDAPI = strings.TrimSpace(*p.GDAPI)
		}
		if p.CacheLimitGB != nil {
			st.CacheLimitGB = *p.CacheLimitGB
		}
		if p.SeedUploadLimitKB != nil {
			st.SeedUploadLimitKB = *p.SeedUploadLimitKB
		}
		if p.SeedScheduleEnabled != nil {
			st.SeedScheduleEnabled = *p.SeedScheduleEnabled
		}
		if p.SeedScheduleStart != nil {
			st.SeedScheduleStart = strings.TrimSpace(*p.SeedScheduleStart)
		}
		if p.SeedScheduleEnd != nil {
			st.SeedScheduleEnd = strings.TrimSpace(*p.SeedScheduleEnd)
		}
		if p.Language != nil {
			if v := strings.TrimSpace(*p.Language); v != "" {
				st.Language = v
			}
		}
		if p.DiscoveryURL != nil {
			st.DiscoveryURL = strings.TrimSpace(*p.DiscoveryURL)
		}
		if p.ShareNowPlaying != nil {
			st.ShareNowPlaying = *p.ShareNowPlaying
		}
		if p.UIStyle != nil {
			st.UIStyle = strings.TrimSpace(*p.UIStyle)
		}
		if p.SeedWhitelistEnabled != nil {
			st.SeedWhitelistEnabled = *p.SeedWhitelistEnabled
		}
		if p.SeedWhitelistIncludeLocal != nil {
			st.SeedWhitelistIncludeLocal = *p.SeedWhitelistIncludeLocal
		}
		if p.DeviceSyncEnabled != nil {
			st.DeviceSyncEnabled = *p.DeviceSyncEnabled
		}
		if p.DeviceSyncKey != nil {
			st.DeviceSyncKey = strings.TrimSpace(*p.DeviceSyncKey)
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存设置失败: "+err.Error())
		return
	}
	s.d.Src.SetGDAPI(cur.GDAPI)
	s.d.Cache.SetMaxBytes(cur.CacheLimitBytes())
	evicted, freed, eerr := s.d.Cache.EnforceLimit()
	if eerr != nil {
		s.d.Logf("[cache] 按新上限主动清理失败: %v", eerr)
	} else if evicted > 0 {
		s.d.Logf("[cache] 按新上限自动清理 %d 首最久未使用缓存（释放 %d 字节）", evicted, freed)
	}
	if s.d.P2P != nil {
		s.d.P2P.SetSeeding(cur.Seeding)
		s.d.P2P.SetSeedControl(cur.SeedUploadLimitKB, cur.SeedScheduleEnabled, cur.SeedScheduleStart, cur.SeedScheduleEnd)
		s.RefreshSeedWhitelist()
		if cur.Seeding {
			s.d.P2P.PublishAsync()
		}
		if p.DiscoveryURL != nil {
			s.d.P2P.SetDiscoveryURL(cur.DiscoveryURL)
		}
		if p.ShareNowPlaying != nil {
			s.d.P2P.SetShareNowPlaying(cur.ShareNowPlaying)
		}
	}
	if s.d.DeviceSync != nil {
		if cur.DeviceSyncEnabled && strings.TrimSpace(cur.DeviceSyncKey) == "" {
			if key, kerr := devicesync.GenerateKey(); kerr == nil {
				if updated, uerr := s.d.Settings.Update(func(st *config.Settings) { st.DeviceSyncKey = key }); uerr == nil {
					cur = updated
				}
			}
		}
		s.d.DeviceSync.NotifyLocalChange()
		if p.DeviceSyncEnabled != nil || p.DeviceSyncKey != nil {
			s.d.DeviceSync.SyncNowAsync()
		}
	}
	writeJSON(w, http.StatusOK, cur)
}

// ---------- 搜索 / 歌单 ----------

func (s *Server) decorateTracks(ts []model.Track) {
	for i := range ts {
		if _, ok := s.d.Cache.Available(ts[i].Key); ok {
			ts[i].Cached = true
			continue
		}
		// 缓存目录里已有用户自己的同曲文件时，也标记为本地可播（播放时直接复用，不重复下载）。
		if ts[i].Duration > 0 {
			if _, ok := s.d.Cache.FindSameRecording(ts[i].Name, ts[i].Artist, ts[i].Album, ts[i].Duration, ts[i].Key); ok {
				ts[i].Cached = true
			}
		}
	}
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeErr(w, http.StatusBadRequest, "请输入搜索关键词")
		return
	}
	// platform 留空（或 all）表示聚合搜索全部主流平台；指定平台时只查该平台。
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	typ := r.URL.Query().Get("type")
	if typ == "" {
		typ = "tracks"
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = source.DefaultPageSize
	}
	switch typ {
	case "playlists":
		pls, hasMore, err := s.d.Src.SearchPlaylistsPage(platform, q, page, pageSize)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "歌单搜索失败: "+err.Error())
			return
		}
		if err := s.d.Lib.UpsertPlaylists(pls); err != nil {
			s.d.Logf("[api] 保存歌单快照失败: %v", err)
		}
		for i := range pls {
			s.d.Lib.FillPlaylistCover(&pls[i])
		}
		writeJSON(w, http.StatusOK, map[string]any{"playlists": pls, "page": page, "has_more": hasMore})
	default:
		tracks, hasMore, err := s.d.Src.SearchPage(platform, q, page, pageSize)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "搜索失败: "+err.Error())
			return
		}
		if err := s.d.Lib.UpsertTracks(tracks); err != nil {
			s.d.Logf("[api] 保存歌曲快照失败: %v", err)
		}
		s.decorateTracks(tracks)
		writeJSON(w, http.StatusOK, map[string]any{"tracks": tracks, "page": page, "has_more": hasMore})
	}
}

func (s *Server) handlePlaylist(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌单 key")
		return
	}
	pl, ok := s.d.Lib.GetPlaylist(key)
	if !ok {
		writeErr(w, http.StatusNotFound, "歌单不存在，请先搜索后再打开")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	tracks := s.d.Lib.PlaylistItems(key)
	if refresh || len(tracks) == 0 {
		fresh, err := s.d.Src.PlaylistTracks(pl)
		if err == nil && len(fresh) == 0 && pl.TrackCount > 0 {
			// 在线音源偶发抖动时会返回空列表：稍等重试一次，避免首次打开歌单空白。
			time.Sleep(400 * time.Millisecond)
			fresh, err = s.d.Src.PlaylistTracks(pl)
		}
		if err != nil {
			if len(tracks) == 0 {
				writeErr(w, http.StatusBadGateway, "获取歌单歌曲失败: "+err.Error())
				return
			}
			s.d.Logf("[api] 刷新歌单失败（沿用本地快照）: %v", err)
		} else {
			if err := s.d.Lib.ReplacePlaylistItems(key, fresh); err != nil {
				writeErr(w, http.StatusInternalServerError, "保存歌单歌曲失败: "+err.Error())
				return
			}
			if pl.TrackCount != len(fresh) {
				pl.TrackCount = len(fresh)
				_ = s.d.Lib.UpsertPlaylists([]model.Playlist{pl})
			}
			s.d.Lib.FillPlaylistCover(&pl)
			tracks = s.d.Lib.PlaylistItems(key)
			s.kickOffline()
		}
	}
	s.decorateTracks(tracks)
	s.d.Lib.FillPlaylistCover(&pl)
	writeJSON(w, http.StatusOK, map[string]any{"playlist": pl, "tracks": tracks})
}

// handleAlbum 按「专辑名 + 歌手」查找专辑，返回专辑信息（含 key，之后用 /api/playlist?key= 取曲目）。
func (s *Server) handleAlbum(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	artist := strings.TrimSpace(r.URL.Query().Get("artist"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "缺少专辑名")
		return
	}
	al, err := s.d.Src.FindAlbum(name, artist)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err := s.d.Lib.UpsertPlaylists([]model.Playlist{al}); err != nil {
		s.d.Logf("[api] 保存专辑快照失败: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"album": al})
}

// handleLyric 获取歌词（LRC 风格文本，由前端解析并滚动同步）。
func (s *Server) handleLyric(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌曲 key")
		return
	}
	t, ok := s.d.Lib.GetTrack(key)
	if !ok {
		writeErr(w, http.StatusNotFound, "找不到这首歌")
		return
	}
	text, from, err := s.d.Src.Lyric(t)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lyric": text, "source": from})
}

// handleComments 获取歌曲评论（网易云热门评论 + 最新评论；自动把各平台曲目映射到网易云歌曲）。
func (s *Server) handleComments(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌曲 key")
		return
	}
	t, ok := s.d.Lib.GetTrack(key)
	if !ok {
		writeErr(w, http.StatusNotFound, "找不到这首歌")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	res, err := s.d.Src.Comments(t, limit)
	if err != nil {
		if res.Note == "" {
			res.Note = "暂时没有可用的评论"
		}
		res.Hot = []source.Comment{}
		res.Comments = []source.Comment{}
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- 本机列表（用户自建歌单） ----------

func (s *Server) handleLists(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"lists": s.d.Lib.Lists()})
}

// publishPlaylists 通知 Yao 节点本机歌单有变化，异步重发共享歌单索引，并触发动态预热。
func (s *Server) publishPlaylists() {
	if s.d.P2P != nil {
		s.d.P2P.PublishPlaylistsAsync()
	}
	if s.d.DeviceSync != nil {
		s.d.DeviceSync.NotifyLocalChange()
	}
	s.WarmActivityFeedAsync()
	s.kickOffline()
}

// handleCreateList 新建列表：
//   - {name}                              空白新列表
//   - {name?, from_playlist: <歌单 key>}  把在线歌单整体收藏为一个列表（同一歌单已收藏过则直接返回已有列表）
//   - {name?, keys: [...]}                新建并带入若干曲目（曲目从本地曲库取权威快照）
func (s *Server) handleCreateList(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         string   `json:"name"`
		FromPlaylist string   `json:"from_playlist"`
		Keys         []string `json:"keys"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	cover, sourceKey := "", ""
	var tracks []model.Track

	if pk := strings.TrimSpace(body.FromPlaylist); pk != "" {
		// 同一个在线歌单已经收藏成列表：不重复创建，直接返回已有列表。
		if exist, ok := s.d.Lib.FindListBySource(pk); ok {
			writeJSON(w, http.StatusOK, map[string]any{"list": exist, "existing": true})
			return
		}
		pl, ok := s.d.Lib.GetPlaylist(pk)
		if !ok {
			writeErr(w, http.StatusNotFound, "歌单不存在，请先搜索后再收藏")
			return
		}
		if name == "" {
			name = pl.Name
		}
		cover = pl.Cover
		sourceKey = pk
		items := s.d.Lib.PlaylistItems(pk)
		if len(items) == 0 || len(items) < pl.TrackCount {
			fresh, err := s.d.Src.PlaylistTracks(pl)
			if err == nil && len(fresh) == 0 && pl.TrackCount > 0 {
				time.Sleep(400 * time.Millisecond)
				fresh, err = s.d.Src.PlaylistTracks(pl)
			}
			if err != nil {
				if len(items) == 0 {
					writeErr(w, http.StatusBadGateway, "获取歌单歌曲失败: "+err.Error())
					return
				}
				s.d.Logf("[api] 收藏歌单为列表时刷新失败（沿用本地快照）: %v", err)
			} else {
				if err := s.d.Lib.ReplacePlaylistItems(pk, fresh); err != nil {
					writeErr(w, http.StatusInternalServerError, "保存歌单歌曲失败: "+err.Error())
					return
				}
				if pl.TrackCount != len(fresh) {
					pl.TrackCount = len(fresh)
					_ = s.d.Lib.UpsertPlaylists([]model.Playlist{pl})
				}
				items = s.d.Lib.PlaylistItems(pk)
			}
		}
		tracks = items
		if strings.TrimSpace(cover) == "" {
			s.d.Lib.FillPlaylistCover(&pl)
			cover = pl.Cover
		}
	} else {
		for _, k := range body.Keys {
			if t, ok := s.d.Lib.GetTrack(strings.TrimSpace(k)); ok {
				tracks = append(tracks, t)
			}
		}
	}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "请输入歌单名称")
		return
	}
	list, err := s.d.Lib.CreateList(name, cover, sourceKey, tracks)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建歌单失败: "+err.Error())
		return
	}
	s.publishPlaylists()
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

func (s *Server) handleListDetail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	list, ok := s.d.Lib.GetList(key)
	if !ok {
		writeErr(w, http.StatusNotFound, "歌单不存在")
		return
	}
	tracks := s.d.Lib.ListItems(key)
	s.decorateTracks(tracks)
	writeJSON(w, http.StatusOK, map[string]any{"list": list, "tracks": tracks})
}

func (s *Server) handleRenameList(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if err := s.d.Lib.RenameList(key, body.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.publishPlaylists()
	list, _ := s.d.Lib.GetList(key)
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

func (s *Server) handleDeleteList(w http.ResponseWriter, r *http.Request) {
	if err := s.d.Lib.DeleteList(r.PathValue("key")); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除歌单失败: "+err.Error())
		return
	}
	s.publishPlaylists()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAddListItems(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var body struct {
		Key  string   `json:"key"`
		Keys []string `json:"keys"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Key) != "" {
		body.Keys = append(body.Keys, body.Key)
	}
	if len(body.Keys) == 0 {
		writeErr(w, http.StatusBadRequest, "缺少歌曲 key")
		return
	}
	if _, ok := s.d.Lib.GetList(key); !ok {
		writeErr(w, http.StatusNotFound, "歌单不存在")
		return
	}
	tracks := make([]model.Track, 0, len(body.Keys))
	for _, k := range body.Keys {
		if t, ok := s.d.Lib.GetTrack(strings.TrimSpace(k)); ok {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) == 0 {
		writeErr(w, http.StatusNotFound, "曲目不在本地曲库中，请重新搜索后再试")
		return
	}
	added, err := s.d.Lib.AppendListItems(key, tracks)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "添加到歌单失败: "+err.Error())
		return
	}
	if added > 0 {
		s.publishPlaylists()
	}
	list, _ := s.d.Lib.GetList(key)
	writeJSON(w, http.StatusOK, map[string]any{"list": list, "added": added, "skipped": len(body.Keys) - added})
}

func (s *Server) handleRemoveListItem(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var body struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Key) == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌曲 key")
		return
	}
	if err := s.d.Lib.RemoveListItem(key, body.Key); err != nil {
		writeErr(w, http.StatusInternalServerError, "移出歌单失败: "+err.Error())
		return
	}
	s.publishPlaylists()
	list, _ := s.d.Lib.GetList(key)
	writeJSON(w, http.StatusOK, map[string]any{"list": list})
}

// ---------- 收藏 / 历史 ----------

func (s *Server) handleFavorite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type string `json:"type"` // track | playlist
		Key  string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	switch body.Type {
	case "track":
		if _, ok := s.d.Lib.GetTrack(body.Key); !ok {
			writeErr(w, http.StatusNotFound, "曲目不存在，请先搜索")
			return
		}
		fav, err := s.d.Lib.ToggleFavoriteTrack(body.Key)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "收藏失败: "+err.Error())
			return
		}
		s.WarmActivityFeedAsync()
		if s.d.DeviceSync != nil {
			s.d.DeviceSync.NotifyLocalChange()
		}
		writeJSON(w, http.StatusOK, map[string]any{"favorite": fav})
	case "playlist":
		if _, ok := s.d.Lib.GetPlaylist(body.Key); !ok {
			writeErr(w, http.StatusNotFound, "歌单不存在，请先搜索")
			return
		}
		fav, err := s.d.Lib.ToggleFavoritePlaylist(body.Key)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "收藏失败: "+err.Error())
			return
		}
		s.WarmActivityFeedAsync()
		if s.d.DeviceSync != nil {
			s.d.DeviceSync.NotifyLocalChange()
		}
		writeJSON(w, http.StatusOK, map[string]any{"favorite": fav})
	default:
		writeErr(w, http.StatusBadRequest, "type 只能是 track 或 playlist")
	}
}

func (s *Server) handleFavorites(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("type") {
	case "playlists":
		writeJSON(w, http.StatusOK, map[string]any{"playlists": s.d.Lib.FavoritePlaylists()})
	default:
		tracks := s.d.Lib.FavoriteTracks()
		s.decorateTracks(tracks)
		writeJSON(w, http.StatusOK, map[string]any{"tracks": tracks})
	}
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	list := s.d.Lib.History(100)
	for i := range list {
		if _, ok := s.d.Cache.Available(list[i].Track.Key); ok {
			list[i].Track.Cached = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": list})
}

func (s *Server) handleAddHistory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil || body.Key == "" {
		writeErr(w, http.StatusBadRequest, "缺少曲目 key")
		return
	}
	if _, ok := s.d.Lib.GetTrack(body.Key); !ok {
		writeErr(w, http.StatusNotFound, "曲目不存在")
		return
	}
	if err := s.d.Lib.AddHistory(body.Key); err != nil {
		writeErr(w, http.StatusInternalServerError, "记录历史失败: "+err.Error())
		return
	}
	if s.d.DeviceSync != nil {
		s.d.DeviceSync.NotifyLocalChange()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.d.Lib.ClearHistory(); err != nil {
		writeErr(w, http.StatusInternalServerError, "清空历史失败: "+err.Error())
		return
	}
	if s.d.DeviceSync != nil {
		s.d.DeviceSync.NotifyLocalChange()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 准备播放（缓存 → P2P → 在线） ----------

func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key     string `json:"key"`
		Quality string `json:"quality"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	track, ok := s.d.Lib.GetTrack(body.Key)
	if !ok {
		writeErr(w, http.StatusNotFound, "曲目不存在，请先搜索")
		return
	}
	quality := strings.TrimSpace(body.Quality)
	if quality == "" {
		quality = s.d.Settings.Get().Quality
	}
	job := s.jobs.create(track.Key)
	go s.runPrepare(job, track, quality)
	writeJSON(w, http.StatusOK, map[string]any{"jobId": job.ID})
}

func (s *Server) handlePrepareStatus(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "任务不存在或已过期")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func cacheMeta(t model.Track, quality, ext string) cache.Meta {
	return cache.Meta{
		Key:      t.Key,
		Ext:      ext,
		Title:    t.Name,
		Artist:   t.Artist,
		Album:    t.Album,
		Duration: t.Duration,
		Bitrate:  t.Bitrate,
		Quality:  quality,
		Source:   t.Source,
		TrackID:  t.ID,
	}
}

func (s *Server) runPrepare(job *Job, track model.Track, quality string) {
	defer func() {
		if rec := recover(); rec != nil {
			job.fail(fmt.Sprintf("内部错误: %v", rec))
		}
	}()

	// 1) 本地缓存命中。
	if meta, ok := s.d.Cache.Available(track.Key); ok {
		s.d.Cache.RecordLookup(true)
		job.setPhase("cache_check", 30)
		_ = s.d.Lib.SetTrackCache(track.Key, meta.Hash, quality)
		job.finish("cache", meta.Hash, meta.Ext, "", "")
		return
	}
	s.d.Cache.RecordLookup(false)

	// 1b) 本机已缓存其它音源的同曲：直接复用同一份音频（内容寻址天然去重），按当前曲目键登记。
	if meta, ok := s.d.Cache.FindSameRecording(track.Name, track.Artist, track.Album, track.Duration, track.Key); ok {
		if rc, _, oerr := s.d.Cache.OpenAudio(meta.Hash); oerr == nil {
			data, rerr := io.ReadAll(io.LimitReader(rc, cache.MaxTrackBytes+1))
			_ = rc.Close()
			if rerr == nil && len(data) > 0 {
				q := meta.Quality
				if q == "" {
					q = quality
				}
				cm := cacheMeta(track, q, meta.Ext)
				if meta.Bitrate > 0 {
					cm.Bitrate = meta.Bitrate
				}
				if nm, aerr := s.d.Cache.Add(data, cm); aerr == nil {
					_ = s.d.Lib.SetTrackCache(track.Key, nm.Hash, q)
					if s.d.P2P != nil {
						s.d.P2P.PublishAsync()
					}
					job.setNote("已复用本机同曲缓存")
					job.finish("cache", nm.Hash, nm.Ext, "", "")
					s.d.Logf("[prepare] %s 复用本机同曲缓存 %s（%s，来自 %s）", track.Key, nm.Hash[:12], meta.Title, meta.Key)
					return
				}
			}
		}
	}

	// 2) 在线节点 P2P（先按曲目键精确匹配，未命中再跨音源匹配同一录音）。
	// 缓存已达容量上限时不再下载/取回新曲目（已缓存曲目仍可播放）。
	if cerr := s.d.Cache.CheckCapacity(); cerr != nil {
		job.fail(cerr.Error())
		s.d.Logf("[prepare] %s 缓存已满，停止新增缓存: %v", track.Key, cerr)
		return
	}
	st := s.d.Settings.Get()
	if st.P2PEnabled && s.d.P2P != nil {
		job.setPhase("probing", 5)
		res, err := s.d.P2P.FetchTrackWithSink(p2p.TrackQuery{
			Key: track.Key, Title: track.Name, Artist: track.Artist, Album: track.Album, Duration: track.Duration,
		}, func(stage string, done, total int) {
			switch stage {
			case "p2p_catalog":
				job.setPhase("probing", 8)
			case "p2p_match":
				job.setPhase("probing", 10)
			case "p2p_fetch":
				pct := 12
				if total > 0 {
					pct = 12 + done*66/total
				}
				job.setPhase("p2p_fetch", pct)
			}
		}, job)
		if err != nil {
			job.setNote("P2P 取回失败，已回落在在线音源: " + err.Error())
			s.d.Logf("[prepare] %s P2P 失败: %v", track.Key, err)
		}
		if err == nil && res != nil {
			job.setPhase("p2p_save", 86)
			ext := res.Meta.Ext
			if res.CrossSource {
				ext = cache.SniffExt(res.Data, ext)
			}
			if fpMeta, fpOK := s.matchFingerprintAlias(track, quality, res.Data, ext); fpOK {
				_ = s.d.Lib.SetTrackCache(track.Key, fpMeta.Hash, fpMeta.Quality)
				s.noteDownload("p2p", fpMeta.Size)
				s.RefreshSeedWhitelist()
				s.d.P2P.PublishAsync()
				job.setNote("已通过音频指纹复用本机同曲缓存")
				job.setPhase("p2p_save", 96)
				job.finish("p2p", fpMeta.Hash, fpMeta.Ext, res.PeerID, res.PeerName)
				return
			}
			cm := cacheMeta(track, quality, ext)
			if res.CrossSource {
				// 跨源取回的是对端另一音源的音频：登记对端真实的音质/码率与按内容判断的后缀。
				if res.Meta.Quality != "" {
					cm.Quality = res.Meta.Quality
				}
				if res.Meta.Bitrate > 0 {
					cm.Bitrate = res.Meta.Bitrate
				}
				cm.Ext = ext
			}
			meta, aerr := s.d.Cache.Add(res.Data, cm)
			if aerr == nil {
				_ = s.d.Lib.SetTrackCache(track.Key, meta.Hash, cm.Quality)
				s.noteDownload("p2p", meta.Size)
				s.cacheFingerprintAsync(meta.Hash, res.Data, ext)
				s.RefreshSeedWhitelist()
				s.d.P2P.PublishAsync() // 取到即做种：更新并重新发布目录
				if res.CrossSource {
					job.set(func(j *Job) {
						j.CrossSource = true
						j.MatchedKey = res.Meta.Key
					})
					s.d.Logf("[prepare] %s 跨源命中节点 %s 的同曲 %s（%s - %s）", track.Key, shortID(res.PeerID), res.Meta.Key, res.Meta.Title, res.Meta.Artist)
				}
				job.finish("p2p", meta.Hash, meta.Ext, res.PeerID, res.PeerName)
				s.d.Logf("[prepare] %s 命中 P2P 节点 %s", track.Key, shortID(res.PeerID))
				return
			}
			if errors.Is(aerr, cache.ErrCacheLimit) {
				job.fail(aerr.Error())
				return
			}
			job.setNote("P2P 数据写入缓存失败，已回落在在线音源: " + aerr.Error())
		}
	}

	// 3) 在线音源：所选曲目自身音源优先；解析或下载失败时自动跨平台查找同曲重试。
	job.setPhase("online_resolve", 8)
	data, ext, bitrate, fbSource, err := s.onlineFetch(job, track, quality)
	if err != nil {
		job.fail(err.Error())
		s.d.Logf("[prepare] %s 在线音源全部失败: %v", track.Key, err)
		return
	}
	job.setPhase("saving", 94)
	if fpMeta, fpOK := s.matchFingerprintAlias(track, quality, data, ext); fpOK {
		_ = s.d.Lib.SetTrackCache(track.Key, fpMeta.Hash, fpMeta.Quality)
		s.noteDownload("online", fpMeta.Size)
		s.RefreshSeedWhitelist()
		if s.d.P2P != nil {
			s.d.P2P.PublishAsync()
		}
		job.setNote("已通过音频指纹复用本机同曲缓存")
		job.finish("online", fpMeta.Hash, fpMeta.Ext, "", "")
		return
	}
	cm := cacheMeta(track, quality, ext)
	if fbSource != "" && bitrate > 0 {
		cm.Bitrate = bitrate
	}
	meta, err := s.d.Cache.Add(data, cm)
	if err != nil {
		if errors.Is(err, cache.ErrCacheLimit) {
			job.fail(err.Error())
		} else {
			job.fail("写入缓存失败: " + err.Error())
		}
		return
	}
	_ = s.d.Lib.SetTrackCache(track.Key, meta.Hash, quality)
	s.noteDownload("online", meta.Size)
	s.cacheFingerprintAsync(meta.Hash, data, ext)
	s.RefreshSeedWhitelist()
	if s.d.P2P != nil {
		s.d.P2P.PublishAsync()
	}
	if fbSource != "" {
		job.set(func(j *Job) { j.Fallback = fbSource })
		s.d.Logf("[prepare] %s 已自动改用 %s 同曲，在线下载完成 %s（%.1f MB）", track.Key, fbSource, meta.Hash[:12], float64(meta.Size)/(1<<20))
	} else {
		s.d.Logf("[prepare] %s 在线下载完成 %s（%.1f MB）", track.Key, meta.Hash[:12], float64(meta.Size)/(1<<20))
	}
	job.finish("online", meta.Hash, meta.Ext, "", "")
}

// onlineFetch 用在线音源取回音频：先试所选曲目自身音源，解析地址或下载失败时
// 在其它平台按「同一录音」匹配同曲依次重试（最多 4 个候选），返回实际使用的音源 id。
func (s *Server) onlineFetch(job *Job, track model.Track, quality string) (data []byte, ext string, bitrate int, fbSource string, err error) {
	var firstErr error
	job.setPhase("online_resolve", 8)
	if u, rerr := s.d.Src.ResolveURL(track, quality); rerr != nil {
		firstErr = rerr
	} else {
		job.setPhase("online_download", 12)
		d, ext, derr := s.downloadStream(job, u, track.Ext)
		if derr == nil && len(d) > 0 {
			return d, ext, track.Bitrate, "", nil
		}
		if derr != nil {
			firstErr = derr
		} else {
			firstErr = errors.New("音源返回了空音频")
		}
	}
	pname := s.d.Src.PlatformName(track.Source)
	s.d.Logf("[prepare] %s %s音源失败: %v", track.Key, pname, firstErr)

	cands := s.d.Src.AlternateSources(track)
	if len(cands) == 0 {
		return nil, "", 0, "", fmt.Errorf("%s音源暂时无法播放这首歌，其它平台也没有找到可用的同曲", pname)
	}
	job.setPhase("online_fallback", 12)
	s.d.Logf("[prepare] %s 尝试其它平台的同曲候选 %d 个", track.Key, len(cands))
	var triedNames []string
	tryPlatform := func(name string) {
		for _, n := range triedNames {
			if n == name {
				return
			}
		}
		triedNames = append(triedNames, name)
	}
	for _, cand := range cands {
		cpname := s.d.Src.PlatformName(cand.Source)
		tryPlatform(cpname)
		u, rerr := s.d.Src.ResolveURL(cand, quality)
		if rerr != nil || u == "" {
			s.d.Logf("[prepare] %s 候选 %s（%s音源）解析失败: %v", track.Key, cand.Key, cpname, rerr)
			continue
		}
		job.setPhase("online_download", 12)
		d, ext, derr := s.downloadStream(job, u, cand.Ext)
		if derr != nil || len(d) == 0 {
			s.d.Logf("[prepare] %s 候选 %s（%s音源）下载失败: %v", track.Key, cand.Key, cpname, derr)
			continue
		}
		return d, ext, cand.Bitrate, cand.Source, nil
	}
	return nil, "", 0, "", fmt.Errorf("%s音源暂时无法播放这首歌，已自动尝试%s平台的同曲但均不可用", pname, strings.Join(triedNames, "、"))
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// downloadStream 下载在线音频，并边下载边写入任务播放流，让前端不必等整首下载完才播放。
func (s *Server) downloadStream(job *Job, urlStr, extHint string) ([]byte, string, error) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, "", fmt.Errorf("音源返回 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/plain") {
		return nil, "", fmt.Errorf("音源返回的不是音频（%s）", ct)
	}
	total := int64(0)
	if resp.ContentLength > 0 && !resp.Uncompressed && resp.ContentLength <= cache.MaxTrackBytes {
		total = resp.ContentLength
	}
	var buf bytes.Buffer
	if total > 0 {
		buf.Grow(int(total))
	}
	limited := io.LimitReader(resp.Body, cache.MaxTrackBytes+1)
	tmp := make([]byte, 32*1024)
	began := false
	fail := func(err error) ([]byte, string, error) {
		if began && job != nil && job.stream != nil {
			job.stream.Abort(err)
		}
		return nil, "", err
	}
	lastPct := -1
	updatePct := func() {
		if total <= 0 || job == nil {
			return
		}
		pct := 12 + int(int64(buf.Len())*78/total)
		if pct != lastPct {
			lastPct = pct
			job.setPhase("online_download", pct)
		}
	}

	// 先读第一块：确认是音频并识别真实后缀，再开启播放流，避免把错误页喂给播放器。
	n, rerr := limited.Read(tmp)
	if n <= 0 {
		if rerr == nil || rerr == io.EOF {
			return fail(errors.New("音源返回了空内容"))
		}
		return fail(rerr)
	}
	head := bytes.TrimSpace(tmp[:minInt(64, n)])
	if len(head) > 0 && (head[0] == '<' || head[0] == '{') {
		return fail(errors.New("音源返回的内容不是音频（可能是错误页）"))
	}
	ext := cache.SniffExt(tmp[:n], extHint)
	buf.Write(tmp[:n])
	if job != nil && job.stream != nil {
		job.Begin(total, ext)
		began = true
		if werr := job.Write(tmp[:n]); werr != nil {
			return fail(fmt.Errorf("写入播放流失败: %w", werr))
		}
	}
	updatePct()

	for rerr != io.EOF {
		if rerr != nil {
			return fail(rerr)
		}
		n, rerr = limited.Read(tmp)
		if n > 0 {
			buf.Write(tmp[:n])
			if buf.Len() > cache.MaxTrackBytes {
				return fail(fmt.Errorf("音频超过上限 %d MB", cache.MaxTrackBytes>>20))
			}
			if began {
				if werr := job.Write(tmp[:n]); werr != nil {
					return fail(fmt.Errorf("写入播放流失败: %w", werr))
				}
			}
			updatePct()
		}
	}
	if buf.Len() == 0 {
		return fail(errors.New("音源返回了空内容"))
	}
	if buf.Len() > cache.MaxTrackBytes {
		return fail(fmt.Errorf("音频超过上限 %d MB", cache.MaxTrackBytes>>20))
	}
	if total > 0 && int64(buf.Len()) != total {
		return fail(fmt.Errorf("音频长度不符（收到 %d 字节，声明 %d 字节）", buf.Len(), total))
	}
	return buf.Bytes(), ext, nil
}

func (s *Server) download(job *Job, urlStr string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("音源返回 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/plain") {
		return nil, fmt.Errorf("音源返回的不是音频（%s）", ct)
	}
	total := resp.ContentLength
	var buf bytes.Buffer
	if total > 0 && total <= cache.MaxTrackBytes {
		buf.Grow(int(total))
	}
	limited := io.LimitReader(resp.Body, cache.MaxTrackBytes+1)
	tmp := make([]byte, 32*1024)
	lastPct := -1
	for {
		n, rerr := limited.Read(tmp)
		if n > 0 {
			buf.Write(tmp[:n])
			if total > 0 {
				pct := 12 + int(int64(buf.Len())*78/total)
				if pct != lastPct {
					lastPct = pct
					job.setPhase("online_download", pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
	}
	if buf.Len() == 0 {
		return nil, errors.New("音源返回了空内容")
	}
	if buf.Len() > cache.MaxTrackBytes {
		return nil, fmt.Errorf("音频超过上限 %d MB", cache.MaxTrackBytes>>20)
	}
	head := bytes.TrimSpace(buf.Bytes()[:minInt(64, buf.Len())])
	if len(head) > 0 && (head[0] == '<' || head[0] == '{') {
		return nil, errors.New("音源返回的内容不是音频（可能是错误页）")
	}
	return buf.Bytes(), nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------- 音频流 ----------

func (s *Server) handleAudio(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	if len(hash) != 64 {
		writeErr(w, http.StatusBadRequest, "非法的音频哈希")
		return
	}
	s.serveAudioHash(w, r, hash)
}

// serveAudioHash 从本地缓存提供音频（支持 Range），供 /api/audio 与完成后的 /api/stream 共用。
func (s *Server) serveAudioHash(w http.ResponseWriter, r *http.Request, hash string) {
	meta, ok := s.d.Cache.ByHash(hash)
	if !ok {
		writeErr(w, http.StatusNotFound, "音频不在本地缓存中")
		return
	}
	rc, _, err := s.d.Cache.OpenAudio(hash)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "音频文件缺失")
			return
		}
		writeErr(w, http.StatusInternalServerError, "打开音频失败: "+err.Error())
		return
	}
	defer rc.Close()
	// 正在读取播放的音频在读取期间 pin 住，避免自动清理在 Windows 上遇到文件占用。
	s.d.Cache.PinHash(hash)
	defer s.d.Cache.UnpinHash(hash)
	w.Header().Set("Content-Type", cache.ContentType(meta.Ext))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, hash+"."+meta.Ext, time.Time{}, rc)
}

// ---------- 缓存列表 ----------

func (s *Server) handleCacheList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tracks": s.d.Cache.List()})
}

// handleCacheRemove 删除某首歌的本地缓存文件（catalog 条目 + 磁盘分段），并重新发布共享目录。
func (s *Server) handleCacheRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌曲 key")
		return
	}
	removed, freed, err := s.d.Cache.Remove(key)
	if err != nil {
		writeErr(w, http.StatusConflict, "删除文件失败: "+err.Error())
		return
	}
	_ = s.d.Lib.ClearTrackCache(key)
	if removed && s.d.P2P != nil {
		s.d.P2P.PublishAsync()
	}
	s.d.Logf("[cache] 删除本地缓存 %s removed=%v freed=%d", key, removed, freed)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed, "freed": freed})
}

// ---------- P2P 管理 ----------

func (s *Server) handleP2PStatus(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": nil, "peers": []p2p.Peer{}, "contribution": p2p.Contribution{Recent: []p2p.ServeRecord{}, Rule: p2p.PointsRule},
			"conn_log": []p2p.ConnLogEntry{},
		})
		return
	}
	st := s.d.P2P.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": st, "peers": s.d.P2P.Peers(), "contribution": s.d.P2P.Contribution(),
		"conn_log": s.d.P2P.ConnLog(100),
	})
}

// handleP2PHeat 汇总本机与在线节点的单曲 P2P 取用热度（近 7 天近似值）。
func (s *Server) handleP2PHeat(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"p2p": false, "generated_at": time.Now().UnixMilli(), "nodes": 0, "peers_online": 0, "tracks": []p2p.TrackHeat{},
		})
		return
	}
	sum := s.d.P2P.HeatSummary(r.URL.Query().Get("refresh") == "1")
	writeJSON(w, http.StatusOK, map[string]any{
		"p2p": true, "generated_at": sum.GeneratedAt, "nodes": sum.Nodes,
		"peers_online": sum.PeersOnline, "tracks": sum.Tracks,
	})
}

// handleNetworkNowPlaying 汇总在线节点当前正在听的歌曲。
func (s *Server) handleNetworkNowPlaying(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"p2p": false, "generated_at": time.Now().UnixMilli(), "peers_online": 0, "nodes": 0, "entries": []p2p.NowPlayingEntry{},
		})
		return
	}
	sum := s.d.P2P.NowPlayingSummary(r.URL.Query().Get("refresh") == "1")
	writeJSON(w, http.StatusOK, map[string]any{
		"p2p": true, "generated_at": sum.GeneratedAt, "peers_online": sum.PeersOnline,
		"nodes": sum.Nodes, "entries": sum.Entries,
	})
}

// handleSetNowPlaying 接收前端上报的本机播放状态；是否真正对外发布由设置开关决定。
func (s *Server) handleSetNowPlaying(w http.ResponseWriter, r *http.Request) {
	var in p2p.NowPlayingInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if s.d.P2P != nil {
		s.d.P2P.SetNowPlaying(in)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAddPeer(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	var body struct {
		Card string `json:"card"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	peer, err := s.d.P2P.AddPeerCard(body.Card)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"peer": peer})
}

func (s *Server) handleRemovePeer(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	s.d.P2P.RemovePeer(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRefreshPeer(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	cat, err := s.d.P2P.RefreshCatalog(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "刷新节点曲库失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tracks": len(cat.Tracks)})
}

func (s *Server) handlePublishNow(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	s.d.P2P.PublishAsync()
	writeJSON(w, http.StatusOK, map[string]any{"queued": true})
}

// ---------- Yao 网络共享歌单 ----------

func sharedPlaylistMatches(rp p2p.RemotePlaylist, q string) bool {
	if strings.Contains(strings.ToLower(rp.Name), q) || strings.Contains(strings.ToLower(rp.OwnerName), q) {
		return true
	}
	for _, t := range rp.Tracks {
		if strings.Contains(strings.ToLower(t.Name+" "+t.Artist+" "+t.Album), q) {
			return true
		}
	}
	return false
}

func sharedTrackModels(in []p2p.SharedTrack) []model.Track {
	out := make([]model.Track, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s.Key) == "" || strings.TrimSpace(s.Name) == "" {
			continue
		}
		out = append(out, model.Track{
			Key: s.Key, Source: s.Source, ID: s.ID, Name: s.Name, Artist: s.Artist, Album: s.Album,
			Duration: s.Duration, Cover: s.Cover, Ext: s.Ext, Bitrate: s.Bitrate, Size: s.Size, Link: s.Link, Raw: s.Raw,
		})
	}
	return out
}

// handleNetworkPlaylists 汇总并分页返回所有在线节点公开分享的歌单，支持按歌单名/节点名/歌曲名筛选。
func (s *Server) handleNetworkPlaylists(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"p2p": false, "playlists": []p2p.RemotePlaylist{}, "total": 0, "page": 1, "page_size": 20,
			"has_more": false, "nodes": 0, "peers_online": 0, "errors": []string{},
		})
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	node := strings.TrimSpace(r.URL.Query().Get("node"))
	page := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && n > 0 {
		page = n
	}
	pageSize := 20
	if n, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && n > 0 && n <= 60 {
		pageSize = n
	}
	force := r.URL.Query().Get("refresh") == "1"
	all, nodes, errs := s.d.P2P.OnlinePlaylists(force)
	filtered := make([]p2p.RemotePlaylist, 0, len(all))
	for _, rp := range all {
		if node != "" && rp.OwnerID != node {
			continue
		}
		if q == "" || sharedPlaylistMatches(rp, q) {
			filtered = append(filtered, rp)
		}
	}
	total := len(filtered)
	start := (page - 1) * pageSize
	items := []p2p.RemotePlaylist{}
	if start < total {
		end := start + pageSize
		if end > total {
			end = total
		}
		items = filtered[start:end]
	}
	online := 0
	for _, p := range s.d.P2P.Peers() {
		if p.Online {
			online++
		}
	}
	if errs == nil {
		errs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"p2p": true, "playlists": items, "total": total, "page": page, "page_size": pageSize,
		"has_more": start+len(items) < total, "nodes": nodes, "peers_online": online, "errors": errs,
	})
}

// sharedPlaylistStreamEvent 是共享歌单流式响应中的一行 JSON（NDJSON）。
type sharedPlaylistStreamEvent struct {
	Type        string               `json:"type"` // start | playlist | node | done
	P2P         bool                 `json:"p2p"`
	PeersOnline int                  `json:"peers_online"`
	OwnerID     string               `json:"owner_id,omitempty"`
	OwnerName   string               `json:"owner_name,omitempty"`
	Playlist    *p2p.RemotePlaylist  `json:"playlist,omitempty"`
	Playlists   []p2p.RemotePlaylist `json:"playlists,omitempty"`
	Nodes       int                  `json:"nodes,omitempty"`
	Errors      []string             `json:"errors,omitempty"`
}

// handleNetworkPlaylistsStream 以 NDJSON 流式返回共享歌单：哪个在线节点先完成就先推送，
// 前端可以边接收边渲染，不必等待最慢或掉线的节点。
func (s *Server) handleNetworkPlaylistsStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	emit := func(ev sharedPlaylistStreamEvent) bool {
		if err := enc.Encode(ev); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}
	if s.d.P2P == nil {
		emit(sharedPlaylistStreamEvent{Type: "start", P2P: false})
		emit(sharedPlaylistStreamEvent{Type: "done", P2P: false})
		return
	}
	online := 0
	for _, p := range s.d.P2P.Peers() {
		if p.Online {
			online++
		}
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	node := strings.TrimSpace(r.URL.Query().Get("node"))
	force := r.URL.Query().Get("refresh") == "1"
	if !emit(sharedPlaylistStreamEvent{Type: "start", P2P: true, PeersOnline: online}) {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	okNodes, errs := s.d.P2P.StreamOnlinePlaylists(ctx, force, func(res p2p.PlaylistNodeResult) {
		if res.Err != "" {
			return
		}
		if node != "" && res.OwnerID != node {
			return
		}
		list := res.RemotePlaylists()
		for i := range list {
			rp := list[i]
			if q != "" && !sharedPlaylistMatches(rp, q) {
				continue
			}
			if !emit(sharedPlaylistStreamEvent{
				Type: "playlist", P2P: true, PeersOnline: online,
				OwnerID: res.OwnerID, OwnerName: res.OwnerName, Playlist: &rp,
			}) {
				cancel()
				return
			}
		}
		if !emit(sharedPlaylistStreamEvent{
			Type: "node", P2P: true, PeersOnline: online,
			OwnerID: res.OwnerID, OwnerName: res.OwnerName,
		}) {
			cancel()
		}
	})
	if errs == nil {
		errs = []string{}
	}
	emit(sharedPlaylistStreamEvent{
		Type: "done", P2P: true, PeersOnline: online, Nodes: okNodes, Errors: errs,
	})
}

// handleNetworkPlaylist 返回某个在线节点的一份共享歌单详情（含曲目）。
// 同时把曲目快照写入本地曲库，保证直接点击播放时 /api/prepare 能取到完整元数据。
func (s *Server) handleNetworkPlaylist(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	node := strings.TrimSpace(r.URL.Query().Get("node"))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if node == "" || id == "" {
		writeErr(w, http.StatusBadRequest, "缺少节点或歌单参数")
		return
	}
	rp, err := s.d.P2P.PeerPlaylist(node, id, r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeErr(w, http.StatusNotFound, "读取共享歌单失败: "+err.Error())
		return
	}
	if strings.TrimSpace(rp.Cover) == "" {
		for _, t := range rp.Tracks {
			if strings.TrimSpace(t.Cover) != "" {
				rp.Cover = t.Cover
				break
			}
		}
	}
	tracks := sharedTrackModels(rp.Tracks)
	if err := s.d.Lib.UpsertTracks(tracks); err != nil {
		s.d.Logf("[network] 写入共享歌单曲目快照失败: %v", err)
	}
	out := make([]model.Track, 0, len(tracks))
	for _, t := range tracks {
		if lt, ok := s.d.Lib.GetTrack(t.Key); ok {
			out = append(out, lt)
		} else {
			out = append(out, t)
		}
	}
	s.decorateTracks(out)
	writeJSON(w, http.StatusOK, map[string]any{"playlist": rp, "tracks": out})
}

// handleImportNetworkPlaylist 把某在线节点分享的歌单导入为本机「我的列表」。
func (s *Server) handleImportNetworkPlaylist(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	var body struct {
		Node string `json:"node"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	node := strings.TrimSpace(body.Node)
	id := strings.TrimSpace(body.ID)
	if node == "" || id == "" {
		writeErr(w, http.StatusBadRequest, "缺少节点或歌单参数")
		return
	}
	rp, err := s.d.P2P.PeerPlaylist(node, id, false)
	if err != nil {
		writeErr(w, http.StatusNotFound, "读取共享歌单失败: "+err.Error())
		return
	}
	cover := strings.TrimSpace(rp.Cover)
	if cover == "" {
		for _, t := range rp.Tracks {
			if strings.TrimSpace(t.Cover) != "" {
				cover = t.Cover
				break
			}
		}
	}
	tracks := sharedTrackModels(rp.Tracks)
	if len(tracks) == 0 {
		writeErr(w, http.StatusBadRequest, "这个共享歌单是空的，无法导入")
		return
	}
	if err := s.d.Lib.UpsertTracks(tracks); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存歌曲快照失败: "+err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = rp.Name
	}
	list, err := s.d.Lib.CreateList(name, cover, "net:"+rp.OwnerID+":"+rp.ID, tracks)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导入歌单失败: "+err.Error())
		return
	}
	s.publishPlaylists()
	writeJSON(w, http.StatusOK, map[string]any{"list": list, "owner_name": rp.OwnerName})
}
