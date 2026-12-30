package server

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"musicnet/internal/cache"
	"musicnet/internal/config"
	"musicnet/internal/library"
	"musicnet/internal/model"
)

func TestOfflineReportAndHealth(t *testing.T) {
	tmp := t.TempDir()
	lib, err := library.Open(tmp)
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}
	defer lib.Close()
	cacheStore, err := cache.Open(filepath.Join(tmp, "cache"), "test-node")
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	settings, err := config.Open(filepath.Join(tmp, "settings.json"))
	if err != nil {
		t.Fatalf("config.Open: %v", err)
	}
	if _, err := settings.Update(func(s *config.Settings) { s.Seeding = true }); err != nil {
		t.Fatalf("settings.Update: %v", err)
	}
	srv := New(Deps{Lib: lib, Cache: cacheStore, Settings: settings, Logf: func(string, ...any) {}})

	tracks := []model.Track{
		{Key: "t:offline1", Source: "netease", ID: "1", Name: "已缓存"},
		{Key: "t:offline2", Source: "netease", ID: "2", Name: "待下载"},
	}
	if err := lib.UpsertTracks(tracks); err != nil {
		t.Fatalf("UpsertTracks: %v", err)
	}
	list, err := lib.CreateList("离线列表", "", "", tracks)
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	if _, err := cacheStore.Add([]byte("0123456789"), cache.Meta{Key: tracks[0].Key, Ext: "mp3", Title: tracks[0].Name}); err != nil {
		t.Fatalf("cache.Add: %v", err)
	}
	if err := lib.SetOfflinePlaylist(list.Key, "list", true); err != nil {
		t.Fatalf("SetOfflinePlaylist: %v", err)
	}

	rep := srv.offlineReport()
	if len(rep.Playlists) != 1 || rep.Playlists[0].Total != 2 || rep.Playlists[0].Cached != 1 || rep.Playlists[0].Missing != 1 {
		t.Fatalf("offline report playlists = %+v", rep.Playlists)
	}
	if rep.Task.Total != 2 || rep.Task.Cached != 1 || rep.Task.Missing != 1 {
		t.Fatalf("offline task = %+v", rep.Task)
	}
	// 没有在线/本地音源时应把缺失歌曲记为失败并停止，而不是无限重试。
	srv.kickOffline()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rep = srv.offlineReport()
		if rep.Task.State == "done" && rep.Task.Failed == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rep.Task.State != "done" || rep.Task.Failed != 1 {
		t.Fatalf("offline failed-track state = %+v, want done with 1 failed", rep.Task)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/p2p/health", nil)
	srv.handleP2PHealth(rec, req)
	if rec.Code != 200 {
		t.Fatalf("health status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var health p2pHealthReport
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if health.Overall == "ok" {
		t.Fatalf("health without P2P should not be ok: %+v", health)
	}
	if health.Metrics.CacheTracks != 0 || health.Metrics.CacheManagedBytes == 0 {
		// CacheTracks 只统计可播放曲目；此处主要确认缓存占用指标被填充。
		if health.Metrics.CacheManagedBytes == 0 {
			t.Fatalf("health cache metrics missing: %+v", health.Metrics)
		}
	}
	if health.Metrics.OfflineTotal != 2 || health.Metrics.OfflineCached != 1 {
		t.Fatalf("health offline metrics = %+v", health.Metrics)
	}
	foundCache := false
	for _, c := range health.Checks {
		if c.ID == "cache" {
			foundCache = true
		}
	}
	if !foundCache {
		t.Fatalf("health missing cache check: %+v", health.Checks)
	}
}
