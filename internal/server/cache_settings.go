package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"musicnet/internal/cache"
	"musicnet/internal/config"
)

// cacheTask 是一次缓存目录切换 / 本地曲库扫描任务的状态。
type cacheTask struct {
	mu sync.Mutex

	ID          string `json:"id"`
	State       string `json:"state"` // running | done | error
	Phase       string `json:"phase"` // migrate | scan | done | error
	Message     string `json:"message"`
	Progress    int    `json:"progress"` // 0..100（粗粒度）
	Done        int    `json:"done"`
	Total       int    `json:"total"`
	Added       int    `json:"added"`
	Updated     int    `json:"updated"`
	Removed     int    `json:"removed"`
	Skipped     int    `json:"skipped"`
	Failed      int    `json:"failed"`
	LocalTracks int    `json:"local_tracks"`
	Bytes       int64  `json:"bytes"`
	Dir         string `json:"dir"`
	Error       string `json:"error,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
	doneCh      chan struct{}
}

type cacheTaskView struct {
	ID          string `json:"id"`
	State       string `json:"state"`
	Phase       string `json:"phase"`
	Message     string `json:"message"`
	Progress    int    `json:"progress"`
	Done        int    `json:"done"`
	Total       int    `json:"total"`
	Added       int    `json:"added"`
	Updated     int    `json:"updated"`
	Removed     int    `json:"removed"`
	Skipped     int    `json:"skipped"`
	Failed      int    `json:"failed"`
	LocalTracks int    `json:"local_tracks"`
	Bytes       int64  `json:"bytes"`
	Dir         string `json:"dir"`
	Error       string `json:"error,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (t *cacheTask) update(fn func(t *cacheTask)) {
	t.mu.Lock()
	fn(t)
	t.UpdatedAt = time.Now().UnixMilli()
	t.mu.Unlock()
}

func (t *cacheTask) view() cacheTaskView {
	t.mu.Lock()
	defer t.mu.Unlock()
	return cacheTaskView{
		ID: t.ID, State: t.State, Phase: t.Phase, Message: t.Message, Progress: t.Progress,
		Done: t.Done, Total: t.Total, Added: t.Added, Updated: t.Updated, Removed: t.Removed,
		Skipped: t.Skipped, Failed: t.Failed, LocalTracks: t.LocalTracks, Bytes: t.Bytes,
		Dir: t.Dir, Error: t.Error, UpdatedAt: t.UpdatedAt,
	}
}

func (s *Server) cacheTaskView() *cacheTaskView {
	s.cacheMu.Lock()
	t := s.cacheTask
	s.cacheMu.Unlock()
	if t == nil {
		return nil
	}
	v := t.view()
	return &v
}

// beginCacheTask 创建新任务；若已有任务在跑则先取消并短暂等待它退出（扫描每处理一个文件都会检查取消）。
func (s *Server) beginCacheTask(phase, message, dir string) (*cacheTask, context.Context) {
	s.cacheMu.Lock()
	old := s.cacheTask
	if old != nil && old.State == "running" {
		if s.cacheCancel != nil {
			s.cacheCancel()
		}
		s.cacheMu.Unlock()
		select {
		case <-old.doneCh:
		case <-time.After(4 * time.Second):
		}
		s.cacheMu.Lock()
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &cacheTask{
		ID: fmt.Sprintf("ct%d", time.Now().UnixNano()), State: "running", Phase: phase,
		Message: message, Dir: dir, UpdatedAt: time.Now().UnixMilli(), doneCh: make(chan struct{}),
	}
	s.cacheTask = t
	s.cacheCancel = cancel
	s.cacheMu.Unlock()
	return t, ctx
}

func (s *Server) launchCacheTask(t *cacheTask, ctx context.Context, run func(*cacheTask, context.Context)) {
	go func() {
		defer close(t.doneCh)
		defer func() {
			s.cacheMu.Lock()
			if s.cacheTask == t {
				s.cacheCancel = nil
			}
			s.cacheMu.Unlock()
		}()
		run(t, ctx)
	}()
}

// StartStartupScan 在启动时后台识别缓存目录里已有的音乐文件，完成后自动重新发布共享目录。
func (s *Server) StartStartupScan() {
	dir := s.d.Cache.DirPath()
	t, ctx := s.beginCacheTask("scan", "正在识别本地曲库文件夹里已有的音乐文件…", dir)
	s.launchCacheTask(t, ctx, s.runScanTask)
}

func humanBytes(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	}
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	if n >= 1<<10 {
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func (s *Server) runScanTask(t *cacheTask, ctx context.Context) {
	dir := s.d.Cache.DirPath()
	roots := s.d.Settings.Get().LibraryDirs
	msg := "正在扫描本地曲库文件夹…"
	if len(roots) == 0 {
		msg = "还没有添加本地曲库文件夹…"
	}
	t.update(func(t *cacheTask) {
		t.Dir = dir
		t.Phase = "scan"
		t.Message = msg
		t.Progress = 2
	})
	res, err := s.d.Cache.ScanLibrary(ctx, roots, func(p cache.ScanProgress) {
		t.update(func(t *cacheTask) {
			t.Phase = "scan"
			if p.Message != "" {
				t.Message = p.Message
			}
			t.Done, t.Total = p.Done, p.Total
			t.Added, t.Updated, t.Removed = p.Added, p.Updated, p.Removed
			t.Skipped, t.Failed = p.Skipped, p.Failed
			t.LocalTracks, t.Bytes = p.LocalTracks, p.Bytes
			if p.Total > 0 && p.Stage == "scan" {
				t.Progress = 5 + p.Done*90/p.Total
			}
		})
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "扫描已取消"
				t.Message = "扫描已取消"
			})
			return
		}
		t.update(func(t *cacheTask) {
			t.State = "error"
			t.Phase = "error"
			t.Error = "扫描失败: " + err.Error()
			t.Message = "扫描失败: " + err.Error()
		})
		s.d.Logf("[cache] 扫描 %s 失败: %v", dir, err)
		return
	}
	t.update(func(t *cacheTask) {
		t.State = "done"
		t.Phase = "done"
		t.Progress = 100
		t.Dir = res.Dir
		t.Done, t.Total = res.LocalTracks, res.LocalTracks
		t.Added, t.Updated, t.Removed = res.Added, res.Updated, res.Removed
		t.Skipped, t.Failed = res.Skipped, res.Failed
		t.LocalTracks, t.Bytes = res.LocalTracks, res.Bytes
		msg := fmt.Sprintf("已识别 %d 首本地曲目（新增 %d，更新 %d，移除 %d）", res.LocalTracks, res.Added, res.Updated, res.Removed)
		if len(roots) == 0 {
			msg = fmt.Sprintf("还没有添加本地曲库文件夹（移除旧条目 %d）", res.Removed)
		} else if res.OfflineRoots > 0 {
			msg += fmt.Sprintf("，%d 个曲库文件夹暂不可用，已保留原索引", res.OfflineRoots)
		}
		t.Message = msg
	})
	scope := "（未添加曲库文件夹）"
	if len(roots) > 0 {
		scope = strings.Join(roots, "; ")
	}
	s.d.Logf("[cache] 扫描本地曲库 %s 完成：本地曲目 %d 首（新增 %d，更新 %d，移除 %d，跳过 %d，失败 %d）", scope, res.LocalTracks, res.Added, res.Updated, res.Removed, res.Skipped, res.Failed)
	if s.d.P2P != nil {
		s.d.P2P.PublishAsync()
	}
}

func (s *Server) runSwitchTask(t *cacheTask, ctx context.Context, target string, isDefault bool) {
	oldDir := s.d.Cache.DirPath()
	same := strings.EqualFold(filepath.Clean(oldDir), filepath.Clean(target))
	if !same {
		t.update(func(t *cacheTask) {
			t.Phase = "migrate"
			t.Message = "正在迁移已下载的缓存到新目录…"
			t.Progress = 2
		})
		entries, err := s.d.Cache.CopyManagedTo(target, func(done, total int, bytesDone, bytesTotal int64) {
			t.update(func(t *cacheTask) {
				t.Phase = "migrate"
				t.Done, t.Total = done, total
				if total > 0 {
					t.Progress = 2 + done*20/total
				}
				t.Message = fmt.Sprintf("正在迁移缓存文件 %d/%d（%s / %s）", done, total, humanBytes(bytesDone), humanBytes(bytesTotal))
			})
		})
		if err != nil {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "迁移缓存失败: " + err.Error()
				t.Message = t.Error
			})
			s.d.Logf("[cache] 切换缓存目录失败（迁移阶段）: %v", err)
			return
		}
		newStore, err := cache.Open(target, s.d.Cache.Node())
		if err != nil {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "打开新缓存目录失败: " + err.Error()
				t.Message = t.Error
			})
			s.d.Logf("[cache] 打开新缓存目录 %s 失败: %v", target, err)
			return
		}
		merged, err := newStore.MergeEntries(entries)
		if err != nil {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "合并缓存索引失败: " + err.Error()
				t.Message = t.Error
			})
			s.d.Logf("[cache] 合并缓存索引到 %s 失败: %v", target, err)
			return
		}
		// 先保存设置，成功后再热切换内存里的 Store，避免设置写盘失败却已切换目录。
		savedVal := target
		if isDefault || strings.EqualFold(filepath.Clean(target), filepath.Clean(s.d.DefaultCacheDir)) {
			savedVal = ""
		}
		if _, err := s.d.Settings.Update(func(st *config.Settings) { st.CacheDir = savedVal }); err != nil {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "保存缓存目录设置失败: " + err.Error()
				t.Message = t.Error
			})
			s.d.Logf("[cache] 保存缓存目录设置失败: %v", err)
			return
		}
		s.d.Cache.ReplaceWith(newStore)
		if evicted, freed, eerr := s.d.Cache.EnforceLimit(); eerr != nil {
			s.d.Logf("[cache] 新目录按容量上限清理失败: %v", eerr)
		} else if evicted > 0 {
			s.d.Logf("[cache] 新目录按容量上限自动清理 %d 首最久未使用缓存（释放 %d 字节）", evicted, freed)
		}
		s.d.Logf("[cache] 缓存目录已切换：%s → %s（迁移 %d 个已缓存条目）", oldDir, target, merged)
	} else {
		savedVal := oldDir
		if isDefault || strings.EqualFold(filepath.Clean(target), filepath.Clean(s.d.DefaultCacheDir)) {
			savedVal = ""
		}
		if _, err := s.d.Settings.Update(func(st *config.Settings) { st.CacheDir = savedVal }); err != nil {
			t.update(func(t *cacheTask) {
				t.State = "error"
				t.Phase = "error"
				t.Error = "保存缓存目录设置失败: " + err.Error()
				t.Message = t.Error
			})
			return
		}
	}
	select {
	case <-ctx.Done():
		t.update(func(t *cacheTask) {
			t.State = "error"
			t.Phase = "error"
			t.Error = "任务已取消"
			t.Message = t.Error
		})
		return
	default:
	}
	// 在新目录上继续识别已有音乐文件。
	s.runScanTask(t, ctx)
}

func (s *Server) handleCacheTask(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"task": s.cacheTaskView()})
}

func (s *Server) handleCacheScan(w http.ResponseWriter, r *http.Request) {
	dir := s.d.Cache.DirPath()
	t, ctx := s.beginCacheTask("scan", "正在重新扫描本地曲库文件夹…", dir)
	s.launchCacheTask(t, ctx, s.runScanTask)
	writeJSON(w, http.StatusOK, map[string]any{"task": t.view()})
}

func (s *Server) handleCacheLocation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	input := strings.TrimSpace(body.Dir)
	isDefault := input == ""
	target := s.d.DefaultCacheDir
	if !isDefault {
		expanded := strings.TrimSpace(os.ExpandEnv(input))
		if strings.HasPrefix(expanded, "~") {
			if home, herr := os.UserHomeDir(); herr == nil && home != "" {
				expanded = filepath.Join(home, strings.TrimLeft(expanded[1:], `/\`))
			}
		}
		if expanded == "" {
			writeErr(w, http.StatusBadRequest, "缓存目录路径为空")
			return
		}
		abs, aerr := filepath.Abs(expanded)
		if aerr == nil {
			expanded = abs
		}
		target = filepath.Clean(expanded)
		if st, serr := os.Stat(target); serr == nil {
			if !st.IsDir() {
				writeErr(w, http.StatusBadRequest, "该路径不是文件夹，请填一个目录")
				return
			}
		} else if os.IsNotExist(serr) {
			// 允许自动创建：如果父目录不存在（例如 NAS 未挂载），MkdirAll 会失败并给出可读提示。
		} else {
			writeErr(w, http.StatusBadRequest, "无法访问该目录："+serr.Error())
			return
		}
		if merr := os.MkdirAll(target, 0o755); merr != nil {
			writeErr(w, http.StatusBadRequest, "无法创建或访问缓存目录，请确认路径正确、NAS 已挂载： "+merr.Error())
			return
		}
		probe := filepath.Join(target, fmt.Sprintf(".musicnet_write_test_%d", os.Getpid()))
		if werr := os.WriteFile(probe, []byte("ok"), 0o644); werr != nil {
			writeErr(w, http.StatusBadRequest, "该目录不可写，请检查权限或 NAS 挂载状态： "+werr.Error())
			return
		}
		_ = os.Remove(probe)
	}
	t, ctx := s.beginCacheTask("migrate", "准备切换缓存目录…", target)
	s.launchCacheTask(t, ctx, func(t *cacheTask, ctx context.Context) {
		s.runSwitchTask(t, ctx, target, isDefault)
	})
	writeJSON(w, http.StatusOK, map[string]any{"task": t.view()})
}

// resolveUserDir 把用户输入的路径展开 ~ / 环境变量并转为绝对路径。
func resolveUserDir(input string) (string, error) {
	expanded := strings.TrimSpace(os.ExpandEnv(strings.TrimSpace(input)))
	if expanded == "" {
		return "", errors.New("请填写文件夹路径")
	}
	if strings.HasPrefix(expanded, "~") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			expanded = filepath.Join(home, strings.TrimLeft(expanded[1:], `/\`))
		}
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func (s *Server) startLibraryScanTask(message string) (*cacheTask, context.Context) {
	dir := s.d.Cache.DirPath()
	return s.beginCacheTask("scan", message, dir)
}

// handleCacheLibraryAdd 往本地曲库路径列表里新增一个文件夹并立即扫描。
func (s *Server) handleCacheLibraryAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	target, err := resolveUserDir(body.Dir)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请填写有效的文件夹路径："+err.Error())
		return
	}
	st, serr := os.Stat(target)
	if serr != nil {
		writeErr(w, http.StatusBadRequest, "无法访问该文件夹，请确认路径正确、NAS 已挂载： "+serr.Error())
		return
	}
	if !st.IsDir() {
		writeErr(w, http.StatusBadRequest, "该路径不是文件夹，请选择一个文件夹")
		return
	}
	f, oerr := os.Open(target)
	if oerr != nil {
		writeErr(w, http.StatusBadRequest, "无法读取该文件夹，请检查权限： "+oerr.Error())
		return
	}
	_ = f.Close()

	cur := s.d.Settings.Get()
	updated := make([]string, 0, len(cur.LibraryDirs)+1)
	exists := false
	for _, d := range cur.LibraryDirs {
		if sameDir(d, target) {
			exists = true
			updated = append(updated, filepath.Clean(d))
		} else {
			updated = append(updated, d)
		}
	}
	if !exists {
		updated = append(updated, target)
		if _, uerr := s.d.Settings.Update(func(st *config.Settings) { st.LibraryDirs = updated }); uerr != nil {
			writeErr(w, http.StatusInternalServerError, "保存本地曲库路径失败："+uerr.Error())
			return
		}
	}
	t, ctx := s.startLibraryScanTask("正在扫描本地曲库文件夹…")
	s.launchCacheTask(t, ctx, s.runScanTask)
	writeJSON(w, http.StatusOK, map[string]any{"task": t.view(), "library_dirs": updated, "already_exists": exists})
}

// handleCacheLibraryRemove 从本地曲库路径列表移除一个文件夹并重新扫描（只移出索引，不删除原文件）。
func (s *Server) handleCacheLibraryRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	target, err := resolveUserDir(body.Dir)
	if err != nil {
		target = strings.TrimSpace(body.Dir)
	}
	cur := s.d.Settings.Get()
	updated := make([]string, 0, len(cur.LibraryDirs))
	found := false
	for _, d := range cur.LibraryDirs {
		if sameDir(d, target) || strings.EqualFold(filepath.Clean(d), filepath.Clean(body.Dir)) {
			found = true
			continue
		}
		updated = append(updated, d)
	}
	if !found {
		writeErr(w, http.StatusBadRequest, "该路径不在本地曲库列表中")
		return
	}
	if _, uerr := s.d.Settings.Update(func(st *config.Settings) { st.LibraryDirs = updated }); uerr != nil {
		writeErr(w, http.StatusInternalServerError, "保存本地曲库路径失败："+uerr.Error())
		return
	}
	t, ctx := s.startLibraryScanTask("正在更新本地曲库索引…")
	s.launchCacheTask(t, ctx, s.runScanTask)
	writeJSON(w, http.StatusOK, map[string]any{"task": t.view(), "library_dirs": updated})
}
