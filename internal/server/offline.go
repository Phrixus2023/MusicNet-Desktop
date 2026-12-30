package server

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"musicnet/internal/model"
)

// offlineManager 后台串行把「离线歌单」里尚未缓存的曲目逐首准备好。
// 离线歌单的曲目会被 library.ProtectedTrackKeys 纳入缓存保护集合，不会被 LRU 自动淘汰。
type offlineManager struct {
	s *Server

	mu        sync.Mutex
	paused    bool
	state     string // idle | running | paused | done
	current   string
	curName   string
	curArtist string
	phase     string
	progress  int
	lastErr   string
	updated   int64
	failed    map[string]string

	startOnce sync.Once
	kickCh    chan struct{}
}

type offlineTaskView struct {
	State           string `json:"state"`
	Total           int    `json:"total"`
	Cached          int    `json:"cached"`
	Missing         int    `json:"missing"`
	Failed          int    `json:"failed"`
	CurrentKey      string `json:"current_key,omitempty"`
	CurrentName     string `json:"current_name,omitempty"`
	CurrentArtist   string `json:"current_artist,omitempty"`
	CurrentPhase    string `json:"current_phase,omitempty"`
	CurrentProgress int    `json:"current_progress"`
	LastError       string `json:"last_error,omitempty"`
	UpdatedAt       int64  `json:"updated_at"`
}

type offlinePlaylistStatus struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Cover   string `json:"cover,omitempty"`
	Total   int    `json:"total"`
	Cached  int    `json:"cached"`
	Missing int    `json:"missing"`
}

type offlineReport struct {
	Playlists []offlinePlaylistStatus `json:"playlists"`
	Task      offlineTaskView         `json:"task"`
}

func newOfflineManager(s *Server) *offlineManager {
	return &offlineManager{
		s:      s,
		state:  "idle",
		failed: map[string]string{},
		kickCh: make(chan struct{}, 1),
	}
}

func (m *offlineManager) kick() {
	if m == nil {
		return
	}
	m.startOnce.Do(func() { go m.loop() })
	select {
	case m.kickCh <- struct{}{}:
	default:
	}
}

func (m *offlineManager) loop() {
	for range m.kickCh {
		m.run()
	}
}

func (m *offlineManager) setState(state string) {
	m.mu.Lock()
	if state == "running" && m.paused {
		state = "paused"
	}
	m.state = state
	if state != "running" && state != "paused" {
		m.current, m.curName, m.curArtist, m.phase, m.progress = "", "", "", "", 0
	}
	m.updated = time.Now().UnixMilli()
	m.mu.Unlock()
}

func (m *offlineManager) isPaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

func (m *offlineManager) markFailed(key, msg string) {
	m.mu.Lock()
	m.failed[key] = msg
	if strings.TrimSpace(msg) != "" {
		m.lastErr = msg
	}
	m.updated = time.Now().UnixMilli()
	m.mu.Unlock()
}

func (m *offlineManager) clearFailed(key string) {
	m.mu.Lock()
	delete(m.failed, key)
	m.mu.Unlock()
}

func (m *offlineManager) failedMsg(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failed[key]
}

// run 按离线歌单顺序串行准备缺失曲目；失败曲目记入 failed，等待用户点「重试失败歌曲」。
func (m *offlineManager) run() {
	s := m.s
	for {
		if m.isPaused() {
			m.setState("paused")
			return
		}
		offs := s.d.Lib.OfflinePlaylists()
		if len(offs) == 0 {
			m.setState("idle")
			return
		}
		var next *model.Track
		seen := map[string]bool{}
		for _, o := range offs {
			for _, t := range s.d.Lib.OfflinePlaylistTracks(o) {
				if t.Key == "" || seen[t.Key] {
					continue
				}
				seen[t.Key] = true
				if _, ok := s.d.Cache.Available(t.Key); ok {
					m.clearFailed(t.Key)
					continue
				}
				if m.failedMsg(t.Key) != "" {
					continue
				}
				cp := t
				next = &cp
				break
			}
			if next != nil {
				break
			}
		}
		if next == nil {
			m.setState("done")
			return
		}
		if m.isPaused() {
			m.setState("paused")
			return
		}
		m.mu.Lock()
		if !m.paused {
			m.state = "running"
		}
		m.current, m.curName, m.curArtist, m.phase, m.progress = next.Key, next.Name, next.Artist, "queued", 1
		m.updated = time.Now().UnixMilli()
		m.mu.Unlock()

		track, ok := s.d.Lib.GetTrack(next.Key)
		if !ok {
			m.markFailed(next.Key, "曲目快照不存在")
			continue
		}
		quality := s.d.Settings.Get().Quality
		job := s.jobs.create(track.Key)
		doneCh := make(chan struct{})
		go func() {
			s.runPrepare(job, track, quality)
			close(doneCh)
		}()
		ticker := time.NewTicker(150 * time.Millisecond)
	waitLoop:
		for {
			select {
			case <-doneCh:
				break waitLoop
			case <-ticker.C:
				if snap, ok := s.jobs.get(job.ID); ok {
					m.mu.Lock()
					m.phase, m.progress = snap.Phase, snap.Progress
					m.updated = time.Now().UnixMilli()
					m.mu.Unlock()
				}
			}
		}
		ticker.Stop()
		snap, ok := s.jobs.get(job.ID)
		if !ok || snap.State != "done" {
			msg := "准备失败"
			if ok && strings.TrimSpace(snap.Error) != "" {
				msg = snap.Error
			}
			m.markFailed(next.Key, msg)
			s.d.Logf("[offline] %s 离线准备失败: %s", next.Key, msg)
		} else {
			m.clearFailed(next.Key)
			s.d.Logf("[offline] %s 离线准备完成（%s）", next.Key, snap.Origin)
		}
	}
}

func (m *offlineManager) pause() {
	m.mu.Lock()
	m.paused = true
	if m.state == "running" {
		m.state = "paused"
	}
	m.updated = time.Now().UnixMilli()
	m.mu.Unlock()
}

func (m *offlineManager) resume() {
	m.mu.Lock()
	m.paused = false
	if m.state == "paused" {
		m.state = "running"
	}
	m.updated = time.Now().UnixMilli()
	m.mu.Unlock()
	m.kick()
}

func (m *offlineManager) retry() {
	m.mu.Lock()
	m.failed = map[string]string{}
	m.lastErr = ""
	if !m.paused {
		if m.state == "done" {
			m.state = "running"
		}
	}
	m.updated = time.Now().UnixMilli()
	m.mu.Unlock()
	m.kick()
}

// report 汇总离线歌单进度与后台任务状态。
func (s *Server) offlineReport() offlineReport {
	rep := offlineReport{Playlists: []offlinePlaylistStatus{}}
	offs := s.d.Lib.OfflinePlaylists()
	total, cached, missing := 0, 0, 0
	seen := map[string]bool{}
	for _, o := range offs {
		row := offlinePlaylistStatus{Key: o.Key, Kind: o.Kind, Name: o.Key}
		if o.Kind == "list" {
			if l, ok := s.d.Lib.GetList(o.Key); ok {
				row.Name, row.Cover = l.Name, l.Cover
			}
		} else if p, ok := s.d.Lib.GetPlaylist(o.Key); ok {
			row.Name, row.Cover = p.Name, p.Cover
		}
		for _, t := range s.d.Lib.OfflinePlaylistTracks(o) {
			row.Total++
			if _, ok := s.d.Cache.Available(t.Key); ok {
				row.Cached++
			}
			if !seen[t.Key] {
				seen[t.Key] = true
				total++
				if _, ok := s.d.Cache.Available(t.Key); ok {
					cached++
				}
			}
		}
		row.Missing = row.Total - row.Cached
		missing += row.Missing
		rep.Playlists = append(rep.Playlists, row)
	}
	if s.offline != nil {
		s.offline.mu.Lock()
		t := offlineTaskView{
			State: s.offline.state, CurrentKey: s.offline.current, CurrentName: s.offline.curName,
			CurrentArtist: s.offline.curArtist, CurrentPhase: s.offline.phase, CurrentProgress: s.offline.progress,
			LastError: s.offline.lastErr, UpdatedAt: s.offline.updated,
		}
		if len(s.offline.failed) > 0 {
			for k := range s.offline.failed {
				if seen[k] {
					if _, ok := s.d.Cache.Available(k); !ok {
						t.Failed++
					}
				}
			}
		}
		s.offline.mu.Unlock()
		if len(offs) == 0 {
			t.State = "idle"
			t.CurrentKey, t.CurrentName, t.CurrentArtist, t.CurrentPhase, t.CurrentProgress = "", "", "", "", 0
			t.Failed = 0
		} else if missing == 0 {
			t.Failed = 0
			t.CurrentKey, t.CurrentName, t.CurrentArtist, t.CurrentPhase, t.CurrentProgress = "", "", "", "", 0
			t.State = "done"
		}
		t.Total, t.Cached, t.Missing = total, cached, missing
		rep.Task = t
	} else {
		rep.Task = offlineTaskView{State: "idle", Total: total, Cached: cached, Missing: missing}
	}
	return rep
}

// StartOfflineResume 在启动几秒后自动续传之前保存的离线歌单（不阻塞窗口启动）。
func (s *Server) StartOfflineResume() {
	if s.offline == nil || len(s.d.Lib.OfflinePlaylists()) == 0 {
		return
	}
	go func() {
		time.Sleep(6 * time.Second)
		s.offline.kick()
	}()
}

func (s *Server) kickOffline() {
	if s.offline != nil {
		s.offline.kick()
	}
}

// handleOfflineStatus 返回离线歌单进度与后台下载任务状态。
func (s *Server) handleOfflineStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.offlineReport())
}

// handleOfflineToggle 添加或取消离线歌单。
func (s *Server) handleOfflineToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key     string `json:"key"`
		Kind    string `json:"kind"`
		Offline bool   `json:"offline"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌单 key")
		return
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		if strings.HasPrefix(key, "local:") {
			kind = "list"
		} else {
			kind = "playlist"
		}
	}
	if kind == "list" {
		if _, ok := s.d.Lib.GetList(key); !ok {
			writeErr(w, http.StatusNotFound, "我的歌单不存在")
			return
		}
	} else {
		kind = "playlist"
		if _, ok := s.d.Lib.GetPlaylist(key); !ok {
			writeErr(w, http.StatusNotFound, "歌单不存在，请先打开再离线保存")
			return
		}
	}
	if err := s.d.Lib.SetOfflinePlaylist(key, kind, body.Offline); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新离线歌单失败: "+err.Error())
		return
	}
	if body.Offline {
		s.kickOffline()
	} else if evicted, freed, err := s.d.Cache.EnforceLimit(); err != nil {
		s.d.Logf("[offline] 取消离线歌单后清理缓存失败: %v", err)
	} else if evicted > 0 {
		s.d.Logf("[offline] 取消离线保护后自动清理 %d 首缓存（释放 %.1f MB）", evicted, float64(freed)/(1<<20))
	}
	writeJSON(w, http.StatusOK, s.offlineReport())
}

// handleOfflineControl 控制离线下载任务：pause / resume / retry。
func (s *Server) handleOfflineControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if s.offline == nil {
		writeErr(w, http.StatusServiceUnavailable, "离线任务未初始化")
		return
	}
	switch strings.TrimSpace(body.Action) {
	case "pause":
		s.offline.pause()
	case "resume":
		s.offline.resume()
	case "retry":
		s.offline.retry()
	default:
		writeErr(w, http.StatusBadRequest, "不支持的操作")
		return
	}
	writeJSON(w, http.StatusOK, s.offlineReport())
}
