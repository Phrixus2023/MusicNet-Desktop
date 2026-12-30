package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"musicnet/internal/config"
	"musicnet/internal/fingerprint"
	"musicnet/internal/p2p"
)

var serverStartAt = time.Now()

func dataDirForDeps(s *Server) string {
	if s != nil && s.d.DataDir != "" {
		return s.d.DataDir
	}
	return config.DefaultDataDir()
}

func dirUsage(dir string) (bytes int64, files int) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			bytes += info.Size()
			files++
		}
		return nil
	})
	return
}

func logFilesUsage(dataDir string) (bytes int64, files int) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name != "musicnet.log" && !strings.HasPrefix(name, "musicnet.log.") {
			continue
		}
		if info, ierr := e.Info(); ierr == nil {
			bytes += info.Size()
			files++
		}
	}
	return
}

func tailLog(dataDir string, maxBytes int64, maxLines int) string {
	path := filepath.Join(dataDir, "musicnet.log")
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	start := int64(0)
	if st.Size() > maxBytes {
		start = st.Size() - maxBytes
	}
	buf := make([]byte, st.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && len(buf) == 0 {
		return ""
	}
	text := strings.TrimRight(string(buf), "\r\n")
	lines := strings.Split(text, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func (s *Server) runtimeStatus() map[string]any {
	s.maybeTrimMemory()
	dataDir := dataDirForDeps(s)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	now := time.Now()

	cpuSec := processCPUSeconds()
	rss, commit := processMemoryBytes()
	s.cpuMu.Lock()
	var cpuPct float64
	if !s.cpuLastAt.IsZero() {
		dt := now.Sub(s.cpuLastAt).Seconds()
		if dt >= 0.2 && cpuSec >= s.cpuLastSec {
			cpuPct = (cpuSec - s.cpuLastSec) / dt * 100
			if cpuPct < 0 {
				cpuPct = 0
			}
		}
	}
	s.cpuLastSec = cpuSec
	s.cpuLastAt = now
	s.cpuMu.Unlock()

	logBytes, logFiles := logFilesUsage(dataDir)
	updatesDir := filepath.Join(dataDir, "updates")
	updatesBytes, updatesFiles := dirUsage(updatesDir)
	publishBytes, publishFiles := dirUsage(filepath.Join(updatesDir, "publish"))
	downloadsBytes, _ := dirUsage(filepath.Join(updatesDir, "downloads"))

	cacheInfo := map[string]any{}
	fpCount := 0
	if s.d.Cache != nil {
		tracks, bytes := s.d.Cache.Stats()
		fpCount = s.d.Cache.FingerprintCount()
		cacheInfo = map[string]any{
			"tracks":        tracks,
			"bytes":         bytes,
			"managed_bytes": s.d.Cache.ManagedBytes(),
			"local_tracks":  s.d.Cache.LocalTrackCount(),
			"local_bytes":   s.d.Cache.LocalBytes(),
			"limit_bytes":   s.d.Cache.MaxBytes(),
			"dir":           s.d.Cache.DirPath(),
		}
	}

	var p2pInfo any
	if s.d.P2P != nil {
		st := s.d.P2P.Status()
		p2pInfo = st
	}
	return map[string]any{
		"generated_at":   now.UnixMilli(),
		"version":        s.d.Version,
		"uptime_seconds": int64(now.Sub(serverStartAt).Seconds()),
		"go": map[string]any{
			"version":    runtime.Version(),
			"os":         runtime.GOOS,
			"arch":       runtime.GOARCH,
			"num_cpu":    runtime.NumCPU(),
			"goroutines": runtime.NumGoroutine(),
			"gomaxprocs": runtime.GOMAXPROCS(0),
		},
		"memory": map[string]any{
			"heap_alloc":        ms.HeapAlloc,
			"heap_inuse":        ms.HeapInuse,
			"heap_sys":          ms.HeapSys,
			"stack_inuse":       ms.StackInuse,
			"sys":               ms.Sys,
			"total_alloc":       ms.TotalAlloc,
			"gc_count":          ms.NumGC,
			"gc_pause_total_ns": ms.PauseTotalNs,
			"rss_bytes":         rss,
			"commit_bytes":      commit,
		},
		"cpu_seconds": cpuSec,
		"cpu_percent": cpuPct,
		"cache":       cacheInfo,
		"fingerprint": map[string]any{
			"available":         fingerprint.Available(),
			"fingerprint_count": fpCount,
		},
		"storage": map[string]any{
			"data_dir":        dataDir,
			"log_bytes":       logBytes,
			"log_files":       logFiles,
			"updates_bytes":   updatesBytes,
			"updates_files":   updatesFiles,
			"publish_bytes":   publishBytes,
			"publish_files":   publishFiles,
			"downloads_bytes": downloadsBytes,
		},
		"p2p": p2pInfo,
	}
}

// maybeTrimMemory 在进程常驻内存较高时按节流间隔主动 GC 并归还空闲页给系统，
// 避免长时间挂机后 RSS 只升不降；正常占用时不做额外操作。
func (s *Server) maybeTrimMemory() {
	rss, _ := processMemoryBytes()
	if rss < 1500<<20 {
		return
	}
	s.trimMu.Lock()
	defer s.trimMu.Unlock()
	if time.Since(s.lastTrimAt) < 5*time.Minute {
		return
	}
	s.lastTrimAt = time.Now()
	debug.FreeOSMemory()
	s.d.Logf("[runtime] 内存占用较高（%.0f MB），已执行 GC 并归还空闲内存", float64(rss)/(1<<20))
}

func (s *Server) handleRuntimeTrim(w http.ResponseWriter, r *http.Request) {
	s.trimMu.Lock()
	s.lastTrimAt = time.Now()
	s.trimMu.Unlock()
	debug.FreeOSMemory()
	writeJSON(w, http.StatusOK, s.runtimeStatus())
}

func (s *Server) handleRuntimeStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.runtimeStatus())
}

func (s *Server) handleRuntimeDiagnostic(w http.ResponseWriter, r *http.Request) {
	dataDir := dataDirForDeps(s)
	diag := map[string]any{
		"generated_at": time.Now().UnixMilli(),
		"version":      s.d.Version,
		"runtime":      s.runtimeStatus(),
		"log_tail":     tailLog(dataDir, 32<<10, 150),
	}
	if s.d.P2P != nil {
		diag["p2p_status"] = s.d.P2P.Status()
		diag["p2p_peers"] = s.d.P2P.Peers()
		diag["update_status"] = s.d.P2P.UpdateStatus()
	} else {
		diag["p2p_status"] = nil
		diag["p2p_peers"] = []p2p.Peer{}
	}
	if s.d.Settings != nil {
		st := s.d.Settings.Get()
		// 诊断信息不导出可能包含密钥的字段。
		st.GDAPI = ""
		st.DeviceSyncKey = ""
		diag["settings"] = st
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(diag); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("生成诊断信息失败: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="musicnet-diagnostic.json"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(buf.String()))
}
