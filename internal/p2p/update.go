package p2p

// P2P 更新包分发：
//   - 本机发布：把单个更新包（如 musicnet-0.2.0.exe）保存在 updates/ 下，按 16MB 逻辑段
//     通过 Yao chunk 层发布（每段内部是 32KB 块），再发布签名的总清单与节点指针
//     musicnet:update:<nodeID>。磁盘上只保留一个更新包，不产生分片文件。
//   - 发现：向所有在线节点直问更新指针并验签（清单由节点 Ed25519 私钥签名）。
//   - 拉取：可同时从多个提供同一更新包的节点拉取不同块，逐块校验并写入单个 .part 临时
//     文件，完成后校验总分片与整包 SHA-256，再原子重命名为最终更新包，删除临时文件。
//   - 记录：本机拉取（downloads）与别人从本机拉取（serves）都持久化到 updates/history.json。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"musicnet/internal/hostcore/yaochunk"
	"musicnet/internal/hostcore/yaodht"

	"musicnet/internal/cache"
)

const (
	updateKeyPrefix        = "musicnet:update:"
	updatePartBytes        = cache.PartSize // 16MB：512 个 32KB 块，清单仍在单帧预算内
	maxUpdateBytes         = 256 << 20
	maxUpdateParts         = 16
	maxUpdateManifestBytes = 1 << 20
	updateHistoryVersion   = 1
	maxUpdateHistory       = 200
	updateRepublishEvery   = 20 * time.Minute
	updateAutoCheckEvery   = 15 * time.Minute
	updateAutoCheckDelay   = 15 * time.Second
	updateDownloadWorkers  = 8
)

func updateKey(node string) string { return updateKeyPrefix + node }
func updateKeyFor(node, platform string) string {
	return updateKeyPrefix + node + ":" + platform
}

// UpdatePart 是更新包的一个逻辑分段（≤16MB）的内容承诺。
type UpdatePart struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

// UpdateArtifact 描述同一份更新共享包里某个平台的安装包（桌面端或安卓端）。
// 安卓包与桌面版各自独立发版，因此版本号允许不同；两者共用同一份签名清单与节点指针，
// 老客户端会忽略多出来的 android 字段，仍按桌面版字段检查更新。
type UpdateArtifact struct {
	Version  string       `json:"version"`
	FileName string       `json:"file_name"`
	Size     int64        `json:"size"`
	Hash     string       `json:"hash"`
	Parts    []UpdatePart `json:"parts,omitempty"`
	// Path 仅在本机内存中使用，不进入 update.json / 网络清单。
	Path string `json:"-"`
}

// UpdateManifest 是更新包的签名总清单（放在 chunk 内容寻址层，由发布节点签名）。
type UpdateManifest struct {
	Version     string          `json:"version"`
	Platform    string          `json:"platform,omitempty"`
	Node        string          `json:"node"`
	FileName    string          `json:"file_name"`
	Size        int64           `json:"size"`
	Hash        string          `json:"hash"`
	Notes       string          `json:"notes,omitempty"`
	PublishedAt int64           `json:"published_at"`
	Parts       []UpdatePart    `json:"parts"`
	Android     *UpdateArtifact `json:"android,omitempty"`
}

// UpdateLocalInfo 是本机当前共享的更新包信息。
type UpdateLocalInfo struct {
	Version     string          `json:"version"`
	FileName    string          `json:"file_name"`
	Size        int64           `json:"size"`
	Hash        string          `json:"hash"`
	Notes       string          `json:"notes,omitempty"`
	PublishedAt int64           `json:"published_at"`
	Parts       []UpdatePart    `json:"parts,omitempty"`
	Android     *UpdateArtifact `json:"android,omitempty"`
	Path        string          `json:"path,omitempty"`
}

// UpdatePeerInfo 是节点引用。
type UpdatePeerInfo struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// UpdateAvailable 是检查更新发现的新版本。
type UpdateAvailable struct {
	Version       string           `json:"version"`
	FileName      string           `json:"file_name"`
	Size          int64            `json:"size"`
	Hash          string           `json:"hash"`
	Notes         string           `json:"notes,omitempty"`
	PublishedAt   int64            `json:"published_at"`
	PublisherID   string           `json:"publisher_id"`
	PublisherName string           `json:"publisher_name,omitempty"`
	Peers         []UpdatePeerInfo `json:"peers"`
}

// UpdateAvailableArtifact 是网络中发现的最新安卓安装包及可提供它的在线节点。
type UpdateAvailableArtifact struct {
	UpdateArtifact
	PublisherID   string           `json:"publisher_id,omitempty"`
	PublisherName string           `json:"publisher_name,omitempty"`
	Peers         []UpdatePeerInfo `json:"peers"`
}

// UpdateTask 是当前/最近一次更新包下载任务的状态。
type UpdateTask struct {
	State       string           `json:"state"`          // preparing | downloading | verifying | ready | error
	Kind        string           `json:"kind,omitempty"` // windows | android
	Version     string           `json:"version,omitempty"`
	FileName    string           `json:"file_name,omitempty"`
	Hash        string           `json:"hash,omitempty"`
	Total       int64            `json:"total"`
	Done        int64            `json:"done"`
	Percent     float64          `json:"percent"`
	BlocksTotal int              `json:"blocks_total"`
	BlocksDone  int              `json:"blocks_done"`
	Peers       []UpdatePeerInfo `json:"peers,omitempty"`
	Resumed     bool             `json:"resumed,omitempty"`
	ResumedFrom int64            `json:"resumed_from,omitempty"`
	StartedAt   int64            `json:"started_at,omitempty"`
	FinishedAt  int64            `json:"finished_at,omitempty"`
	SpeedBps    int64            `json:"speed_bps,omitempty"`
	Path        string           `json:"path,omitempty"`
	Error       string           `json:"error,omitempty"`
}

// updateResumeMeta 记录 .part 临时文件对应的版本与整包哈希，防止把旧版本残留误当成本次断点。
type updateResumeMeta struct {
	Version  string `json:"version"`
	Hash     string `json:"hash"`
	FileName string `json:"file_name"`
	Size     int64  `json:"size"`
}

// UpdateDownloadRecord 记录一次本机从其他节点拉取更新包。
type UpdateDownloadRecord struct {
	ID         int64            `json:"id"`
	At         int64            `json:"at"`
	Kind       string           `json:"kind,omitempty"` // windows | android
	Version    string           `json:"version"`
	FileName   string           `json:"file_name,omitempty"`
	Hash       string           `json:"hash,omitempty"`
	Bytes      int64            `json:"bytes"`
	DurationMs int64            `json:"duration_ms"`
	Peers      []UpdatePeerInfo `json:"peers,omitempty"`
	PeerIDs    []string         `json:"peer_ids,omitempty"`
	Path       string           `json:"path,omitempty"`
	Status     string           `json:"status"` // ok | error
	Error      string           `json:"error,omitempty"`
}

// UpdateServeRecord 记录一次其他节点从本机拉取更新包的流量。
type UpdateServeRecord struct {
	ID       int64  `json:"id"`
	At       int64  `json:"at"`
	PeerID   string `json:"peer_id"`
	PeerName string `json:"peer_name,omitempty"`
	Version  string `json:"version"`
	Bytes    int64  `json:"bytes"`
	Blocks   int    `json:"blocks"`
}

// UpdateStatus 是更新页的完整状态。
type UpdateStatus struct {
	Enabled          bool                     `json:"enabled"`
	CurrentVersion   string                   `json:"current_version"`
	Seeding          bool                     `json:"seeding"`
	Local            *UpdateLocalInfo         `json:"local,omitempty"`
	Publishing       bool                     `json:"publishing"`
	PublishDone      int                      `json:"publish_done"`
	PublishTotal     int                      `json:"publish_total"`
	PublishError     string                   `json:"publish_error,omitempty"`
	Checking         bool                     `json:"checking"`
	CheckedAt        int64                    `json:"checked_at,omitempty"`
	CheckError       string                   `json:"check_error,omitempty"`
	Available        *UpdateAvailable         `json:"available,omitempty"`
	AndroidAvailable *UpdateAvailableArtifact `json:"-"`
	Task             *UpdateTask              `json:"task,omitempty"`
	Downloads        []UpdateDownloadRecord   `json:"downloads"`
	Serves           []UpdateServeRecord      `json:"serves"`
}

type updateServeTarget struct {
	Version string `json:"version"`
	// Countable 只有更新包本体分块才置 true；版本清单（update.json）和分块清单
	// 只是其他节点检查更新时读取的元数据，不应算作“本机提供更新包”。
	Countable bool `json:"-"`
}

type updateState struct {
	mu                    sync.Mutex
	local                 *UpdateLocalInfo
	publishing            bool
	pubDone               int
	pubTotal              int
	pubErr                string
	lastPublished         int64
	checking              bool
	androidSyncing        bool
	androidTriggerPending bool
	lastAndroidTrigger    int64
	checkedAt             int64
	checkErr              string
	available             *UpdateAvailable
	androidAvailable      *UpdateAvailableArtifact
	task                  *UpdateTask
	downloadBusy          bool
	installPending        bool
}

type updateManifestResult struct {
	peerID     string
	name       string
	mf         *UpdateManifest
	androidMf  *UpdateManifest
	err        error
	androidErr error
}

type updateHistoryFile struct {
	Version   int                    `json:"version"`
	NextID    int64                  `json:"next_id"`
	Downloads []UpdateDownloadRecord `json:"downloads"`
	Serves    []UpdateServeRecord    `json:"serves"`
}

type pendingUpdateServe struct {
	rec    UpdateServeRecord
	lastAt int64
}

func (s *Service) initUpdate() {
	if s == nil {
		return
	}
	dir := s.updateDir()
	_ = os.MkdirAll(filepath.Join(dir, "downloads"), 0o755)
	// 启动时顺手清理 updates/publish 里历史版本的安装包，避免长期升级累积占用磁盘。
	defer s.cleanupPublishDir()
	s.updHistPath = filepath.Join(dir, "history.json")
	s.loadUpdateHistory()
	metaPath := filepath.Join(dir, "update.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return
	}
	var info UpdateLocalInfo
	if json.Unmarshal(raw, &info) != nil || strings.TrimSpace(info.Version) == "" || strings.TrimSpace(info.FileName) == "" {
		return
	}
	p := filepath.Join(dir, filepath.Base(info.FileName))
	if st, err := os.Stat(p); err != nil || st.IsDir() || st.Size() <= 0 {
		return
	}
	info.Path = p
	info.Size = fileSize(p)
	if info.Android != nil {
		ap := filepath.Join(dir, filepath.Base(info.Android.FileName))
		if ast, aerr := os.Stat(ap); aerr == nil && !ast.IsDir() && ast.Size() > 0 {
			info.Android.Path = ap
			info.Android.Size = ast.Size()
		} else {
			info.Android = nil
		}
	}
	s.upd.mu.Lock()
	s.upd.local = &info
	s.upd.mu.Unlock()
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func (s *Service) updateDir() string {
	if s.cfg.DataDir != "" {
		return filepath.Join(s.cfg.DataDir, "updates")
	}
	return filepath.Join(filepath.Dir(s.cfg.Dir), "updates")
}

func (s *Service) downloadsDir() string { return filepath.Join(s.updateDir(), "downloads") }

// ---------- 版本与文件名 ----------

func normalizeUpdateVersion(v string) (string, error) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" {
		return "", errors.New("请填写更新版本号")
	}
	parts := strings.Split(v, ".")
	if len(parts) > 4 {
		return "", errors.New("版本号格式不正确（示例：0.2.0）")
	}
	for _, p := range parts {
		if p == "" {
			return "", errors.New("版本号格式不正确（示例：0.2.0）")
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return "", errors.New("版本号格式不正确（示例：0.2.0）")
			}
		}
	}
	return v, nil
}

func parseVersionNums(v string) []int {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n := 0
		ok := p != ""
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				ok = false
				break
			}
			n = n*10 + int(p[i]-'0')
		}
		if !ok {
			break
		}
		out = append(out, n)
	}
	return out
}

func compareVersion(a, b string) int {
	an, bn := parseVersionNums(a), parseVersionNums(b)
	if len(an) == 0 || len(bn) == 0 {
		return strings.Compare(strings.TrimPrefix(a, "v"), strings.TrimPrefix(b, "v"))
	}
	n := len(an)
	if len(bn) > n {
		n = len(bn)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(an) {
			av = an[i]
		}
		if i < len(bn) {
			bv = bn[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func safeFileName(version string) string {
	var b strings.Builder
	for _, r := range version {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		name = "update"
	}
	return "musicnet-" + name + ".exe"
}

func safePackageName(name, version string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")))
	var b strings.Builder
	for _, r := range name {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	lower := strings.ToLower(out)
	if out == "" || (!strings.HasSuffix(lower, ".exe") && !strings.HasSuffix(lower, ".apk")) {
		return safeFileName(version)
	}
	return out
}

func safeAndroidPackageName(name, version string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")))
	var b strings.Builder
	for _, r := range name {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || !strings.HasSuffix(strings.ToLower(out), ".apk") {
		v := strings.TrimPrefix(strings.TrimSpace(version), "v")
		if v == "" {
			v = "update"
		}
		return "musicnet-android-" + v + ".apk"
	}
	return out
}

func isSetupPackage(path string) bool {
	return strings.Contains(strings.ToLower(filepath.Base(path)), "setup")
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// PrepareInstallUpdate 校验已下载完成的更新包，并启动一个后台替换助手：
// 用户关闭当前播放器窗口、旧进程退出后，助手会把新版本 exe 覆盖到当前程序位置并重新启动。
// 这样浏览器/PWA 窗口不需要被强杀，也不会留下两个播放器实例。
func (s *Service) PrepareInstallUpdate() error {
	if s == nil {
		return errors.New("P2P 节点未启用")
	}
	s.upd.mu.Lock()
	if s.upd.installPending {
		s.upd.mu.Unlock()
		return errors.New("已准备安装，关闭播放器窗口后会自动替换并重启")
	}
	task := s.upd.task
	if task == nil || task.State != "ready" || strings.TrimSpace(task.Path) == "" {
		s.upd.mu.Unlock()
		return errors.New("请先下载完成并校验更新包")
	}
	if task.Kind == "android" || strings.HasSuffix(strings.ToLower(task.FileName), ".apk") {
		s.upd.mu.Unlock()
		return errors.New("这是安卓版安装包，不能安装到桌面版；请传到手机安装")
	}
	src, wantHash, version := task.Path, task.Hash, task.Version
	s.upd.mu.Unlock()

	st, err := os.Stat(src)
	if err != nil || st.IsDir() || st.Size() <= 0 {
		return errors.New("更新包文件不存在或已损坏")
	}
	gotHash, err := hashFileSHA256(src)
	if err != nil {
		return fmt.Errorf("校验更新包失败: %w", err)
	}
	if wantHash != "" && !strings.EqualFold(gotHash, wantHash) {
		return errors.New("更新包哈希校验失败，请重新下载")
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	if sameFilePath(src, exe) {
		return errors.New("更新包与当前程序相同，无需安装")
	}
	if isSetupPackage(src) {
		installLog := filepath.Join(s.updateDir(), "install.log")
		if err := scheduleRunInstallerOnExit(os.Getpid(), src, exe, version, installLog); err != nil {
			return fmt.Errorf("准备自动安装失败: %w", err)
		}
	} else if err := scheduleReplaceOnExit(os.Getpid(), src, exe); err != nil {
		return fmt.Errorf("准备自动安装失败: %w", err)
	}
	s.upd.mu.Lock()
	s.upd.installPending = true
	s.upd.mu.Unlock()
	s.cfg.Logf("[update] 已准备自动安装 v%s：关闭播放器窗口后将运行安装包并重新启动", version)
	return nil
}

func sameFilePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if strings.EqualFold(aa, bb) {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(aa)
	rb, err2 := filepath.EvalSymlinks(bb)
	return err1 == nil && err2 == nil && strings.EqualFold(ra, rb)
}

// ---------- 自动共享当前运行版本 ----------

// findUpdateInstaller 查找与当前版本匹配的 NSIS 安装包（Setup.exe）。
// 找不到时不做自动共享：更新包必须是安装包，不能退回共享裸程序 exe（否则客户端无法正常覆盖升级）。
func (s *Service) findUpdateInstaller(exe, ver string) string {
	// 安装包文件名有两种常见来源：
	// 1) GitHub Release 资产：MusicNet-Desktop-v<ver>-windows-amd64-Setup.exe
	// 2) P2P 更新/自动共享保存：musicnet-<ver>-Setup.exe
	// 通过 P2P 更新时，安装器会把自己原样复制到 publish 目录，文件名是第 2 种，
	// 因此这里必须同时兼容两种命名，不能只认 GitHub 资产名。
	names := []string{
		fmt.Sprintf("MusicNet-Desktop-v%s-windows-amd64-Setup.exe", ver),
		fmt.Sprintf("musicnet-%s-Setup.exe", ver),
		fmt.Sprintf("MusicNet-%s-Setup.exe", ver),
	}
	var candidates []string
	if env := strings.TrimSpace(os.Getenv("MUSICNET_UPDATE_INSTALLER")); env != "" {
		candidates = append(candidates, env)
	}
	dirs := []string{filepath.Join(s.updateDir(), "publish")}
	exeDir := filepath.Dir(exe)
	dirs = append(dirs, exeDir, filepath.Join(exeDir, "release"))
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, name := range names {
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	// 兜底：扫描上述目录，接受带版本号且包含 Setup 的安装包文件名。
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			if !strings.HasSuffix(lower, ".exe") || !strings.Contains(lower, "setup") {
				continue
			}
			if !containsVersionToken(lower, ver) {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
				return p
			}
		}
	}
	return ""
}

func containsVersionToken(name, ver string) bool {
	name = strings.ToLower(name)
	ver = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ver), "v"))
	if ver == "" {
		return false
	}
	for _, token := range []string{"v" + ver, ver} {
		offset := 0
		for {
			i := strings.Index(name[offset:], token)
			if i < 0 {
				break
			}
			pos := offset + i
			end := pos + len(token)
			beforeOK := pos == 0 || name[pos-1] < '0' || name[pos-1] > '9'
			afterOK := end == len(name) || name[end] < '0' || name[end] > '9'
			if beforeOK && afterOK {
				return true
			}
			offset = pos + 1
		}
	}
	return false
}

// startAutoShareSelf 在节点启动后异步把当前版本的更新包共享到 Yao 网络。
func (s *Service) startAutoShareSelf() {
	if s == nil || strings.TrimSpace(s.cfg.Version) == "" {
		return
	}
	go s.autoShareSelf()
}

// startAutoUpdateCheck 后台定期向在线节点查询更新，让侧边栏提示无需打开更新页也能出现。
func (s *Service) startAutoUpdateCheck() {
	if s == nil {
		return
	}
	go func() {
		delay := time.NewTimer(updateAutoCheckDelay)
		defer delay.Stop()
		select {
		case <-s.closed:
			return
		case <-delay.C:
		}
		s.autoCheckUpdate()
		s.triggerSharedAndroidSync()
		tick := time.NewTicker(updateAutoCheckEvery)
		defer tick.Stop()
		for {
			select {
			case <-s.closed:
				return
			case <-tick.C:
				s.autoCheckUpdate()
				s.triggerSharedAndroidSync()
			}
		}
	}()
}

// autoCheckUpdate 只在存在在线节点且当前没有手动检查任务时静默查询更新。
func (s *Service) autoCheckUpdate() {
	if s == nil || s.node == nil {
		return
	}
	s.mu.Lock()
	ids := make([]string, 0, len(s.peers))
	for id, p := range s.peers {
		if p.card != nil {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	hasOnline := false
	for _, id := range ids {
		if st := s.node.SessionState(id); st == "alive" {
			hasOnline = true
			break
		}
	}
	if !hasOnline {
		return
	}
	s.upd.mu.Lock()
	checking := s.upd.checking
	var prev *UpdateAvailable
	if s.upd.available != nil {
		cp := *s.upd.available
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.available.Peers...)
		prev = &cp
	}
	var prevAndroid *UpdateAvailableArtifact
	if s.upd.androidAvailable != nil {
		cp := *s.upd.androidAvailable
		cp.Parts = append([]UpdatePart(nil), s.upd.androidAvailable.Parts...)
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.androidAvailable.Peers...)
		prevAndroid = &cp
	}
	s.upd.mu.Unlock()
	if checking {
		return
	}
	// 后台查询失败时保留之前已发现的更新，避免网络瞬断让侧边栏提示闪烁消失；
	// 如果能正常完成查询且没有更高版本，CheckUpdate 会把 available 清空。
	if _, err := s.CheckUpdate(); err != nil && (prev != nil || prevAndroid != nil) {
		s.upd.mu.Lock()
		if s.upd.available == nil && prev != nil {
			s.upd.available = prev
			s.upd.checkErr = ""
		}
		if s.upd.androidAvailable == nil && prevAndroid != nil {
			s.upd.androidAvailable = prevAndroid
		}
		s.upd.mu.Unlock()
	}
}

// androidAPKVersion 从 MusicNet 安卓安装包文件名解析版本号（如 MusicNet-Android-v0.1.97.apk）。
// 只识别带 musicnet + android 的 APK，避免误把用户其它 APK 当更新包共享或清理。
func androidAPKVersion(name string) string {
	lower := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	if !strings.HasSuffix(lower, ".apk") || !strings.Contains(lower, "musicnet") || !strings.Contains(lower, "android") {
		return ""
	}
	base := strings.TrimSuffix(lower, ".apk")
	i := strings.Index(base, "android")
	rest := strings.TrimLeft(base[i+len("android"):], "-_ ")
	rest = strings.TrimPrefix(rest, "v")
	ver, err := normalizeUpdateVersion(rest)
	if err != nil {
		return ""
	}
	return ver
}

// sharedAndroidSource 返回当前节点已持有、应继续加入共享的安卓安装包。
// 不扫描数据目录：只沿用上一次已登记的共享安卓包，或通过 MUSICNET_UPDATE_ANDROID 显式指定文件。
func (s *Service) sharedAndroidSource(prev *UpdateArtifact) (string, string) {
	usable := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && !st.IsDir() && st.Size() > 0 && st.Size() <= maxUpdateBytes
	}
	var src, ver string
	if prev != nil {
		p := strings.TrimSpace(prev.Path)
		if p == "" && strings.TrimSpace(prev.FileName) != "" {
			p = filepath.Join(s.updateDir(), filepath.Base(prev.FileName))
		}
		if p != "" && usable(p) {
			v := strings.TrimSpace(prev.Version)
			if v == "" {
				v = androidAPKVersion(filepath.Base(p))
			}
			if v != "" {
				src, ver = p, v
			}
		}
	}
	if env := strings.TrimSpace(os.Getenv("MUSICNET_UPDATE_ANDROID")); env != "" && usable(env) {
		if v := androidAPKVersion(filepath.Base(env)); v != "" {
			if ver == "" || compareVersion(v, ver) > 0 {
				src, ver = env, v
			}
		}
	}
	return src, ver
}

// removeOldSharedAndroid 只删除本机 updates 根目录里上一次登记共享的旧安卓包，不触碰用户目录。
func (s *Service) removeOldSharedAndroid(old *UpdateArtifact, keepPath string) {
	if old == nil || strings.TrimSpace(old.Path) == "" {
		return
	}
	oldPath := filepath.Clean(old.Path)
	keepClean := filepath.Clean(keepPath)
	if strings.EqualFold(oldPath, keepClean) {
		return
	}
	if !strings.EqualFold(filepath.Dir(oldPath), filepath.Clean(s.updateDir())) {
		return
	}
	_ = os.Remove(oldPath)
}

func (s *Service) autoShareSelf() {
	exe, err := os.Executable()
	if err == nil {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
	}
	ver := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.cfg.Version), "v"))
	if ver == "" {
		return
	}
	fail := func(err error) {
		s.upd.mu.Lock()
		s.upd.publishing = false
		s.upd.pubErr = err.Error()
		s.upd.mu.Unlock()
		s.cfg.Logf("[update] 自动共享当前版本失败: %v", err)
	}
	if err != nil {
		fail(fmt.Errorf("无法定位当前程序文件: %w", err))
		return
	}
	pkg := s.findUpdateInstaller(exe, ver)
	if pkg == "" {
		fail(fmt.Errorf("未找到 v%s 的 Setup 安装包，跳过自动共享（更新包必须是安装包）", ver))
		return
	}
	fileName := safePackageName(fmt.Sprintf("musicnet-%s-Setup.exe", ver), ver)
	st, err := os.Stat(pkg)
	if err != nil || st.IsDir() || st.Size() <= 0 {
		fail(errors.New("无法读取更新包文件"))
		return
	}
	if st.Size() > maxUpdateBytes {
		fail(fmt.Errorf("更新包过大（%.1f MB，上限 %d MB）", float64(st.Size())/(1<<20), maxUpdateBytes>>20))
		return
	}
	s.upd.mu.Lock()
	if s.upd.publishing {
		s.upd.mu.Unlock()
		return
	}
	var prevAndroid *UpdateArtifact
	if s.upd.local != nil && s.upd.local.Android != nil {
		ac := *s.upd.local.Android
		ac.Parts = append([]UpdatePart(nil), s.upd.local.Android.Parts...)
		prevAndroid = &ac
	}
	s.upd.publishing = true
	s.upd.pubDone = 0
	s.upd.pubTotal = 0
	s.upd.pubErr = ""
	s.upd.mu.Unlock()

	dir := s.updateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(fmt.Errorf("创建更新目录失败: %w", err))
		return
	}
	target := filepath.Join(dir, fileName)
	tmp := target + ".new"
	sum, size, parts, err := copyAndHashUpdate(pkg, tmp)
	if err != nil {
		_ = os.Remove(tmp)
		fail(err)
		return
	}
	if len(parts) > maxUpdateParts {
		_ = os.Remove(tmp)
		fail(fmt.Errorf("更新包分段过多（%d 段，上限 %d 段）", len(parts), maxUpdateParts))
		return
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		fail(fmt.Errorf("保存当前版本文件失败: %w", err))
		return
	}

	// 可选附带共享已持有/显式指定的安卓安装包；安卓包有问题不影响桌面版更新包正常共享。
	var android *UpdateArtifact
	if androidSrc, androidVer := s.sharedAndroidSource(prevAndroid); androidSrc != "" {
		androidName := safeAndroidPackageName(fmt.Sprintf("musicnet-android-%s.apk", androidVer), androidVer)
		androidTarget := filepath.Join(dir, androidName)
		androidTmp := androidTarget + ".new"
		asum, asize, aparts, aerr := copyAndHashUpdate(androidSrc, androidTmp)
		if aerr == nil && len(aparts) > maxUpdateParts {
			aerr = fmt.Errorf("安卓包分段过多（%d 段，上限 %d 段）", len(aparts), maxUpdateParts)
		}
		if aerr == nil {
			aerr = os.Rename(androidTmp, androidTarget)
		}
		if aerr != nil {
			_ = os.Remove(androidTmp)
			s.cfg.Logf("[update] 安卓安装包未纳入共享（桌面更新包不受影响）: %v", aerr)
		} else {
			android = &UpdateArtifact{
				Version: androidVer, FileName: androidName, Size: asize, Hash: asum, Parts: aparts, Path: androidTarget,
			}
			s.removeOldSharedAndroid(prevAndroid, androidTarget)
			s.cfg.Logf("[update] 已附带安卓版 v%s（%.1f MB，%d 段，安装包 %s）", androidVer, float64(asize)/(1<<20), len(aparts), androidName)
		}
	}

	// 只保留一个可见桌面更新包：删除 updates 根目录里旧版本的 musicnet-*.exe。
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if name == fileName || !strings.HasPrefix(strings.ToLower(name), "musicnet-") || !strings.HasSuffix(strings.ToLower(name), ".exe") {
				continue
			}
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	info := &UpdateLocalInfo{
		Version: ver, FileName: fileName, Size: size, Hash: sum,
		PublishedAt: time.Now().UnixMilli(), Parts: parts, Android: android, Path: target,
	}
	if err := s.saveLocalUpdate(info); err != nil {
		fail(fmt.Errorf("保存更新元数据失败: %w", err))
		return
	}
	totalParts := len(parts)
	metaCount := 1
	if android != nil {
		totalParts += len(android.Parts)
		metaCount = 2
	}
	s.upd.mu.Lock()
	s.upd.local = info
	s.upd.pubDone = 0
	s.upd.pubTotal = totalParts + metaCount
	s.upd.mu.Unlock()
	if err := s.publishUpdateNetwork(info); err != nil {
		fail(fmt.Errorf("发布当前版本失败: %w", err))
		return
	}
	s.upd.mu.Lock()
	s.upd.publishing = false
	s.upd.lastPublished = time.Now().UnixMilli()
	s.upd.pubErr = ""
	s.upd.mu.Unlock()
	if android != nil {
		s.cfg.Logf("[update] 已自动共享当前版本 v%s（%.1f MB，%d 段，更新包 %s；含安卓版 v%s）", info.Version, float64(info.Size)/(1<<20), len(info.Parts), info.FileName, android.Version)
	} else {
		s.cfg.Logf("[update] 已自动共享当前版本 v%s（%.1f MB，%d 段，更新包 %s）", info.Version, float64(info.Size)/(1<<20), len(info.Parts), info.FileName)
	}
	// 本地共享包已就绪：清理历史安装包，并立即检查网络里是否有更新的安卓包（启动早期可能已经发现节点，但当时本地包还没发布完成）。
	s.cleanupPublishDir()
	s.triggerSharedAndroidSyncNow()
}

// promoteDownloadedAndroid 把本节点刚下载并校验通过的最新安卓包加入本机共享。
// 不扫描任何目录：节点真正持有这份安卓包后，才把它登记到共享清单并重新发布。
func (s *Service) promoteDownloadedAndroid(artifact *UpdateArtifact, srcPath string) {
	if s == nil || artifact == nil || strings.TrimSpace(srcPath) == "" {
		return
	}
	ver := strings.TrimSpace(artifact.Version)
	if ver == "" {
		return
	}
	waitIdle := func(limit time.Duration) bool {
		deadline := time.Now().Add(limit)
		for {
			s.upd.mu.Lock()
			busy := s.upd.publishing
			s.upd.mu.Unlock()
			if !busy {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if !waitIdle(60 * time.Second) {
		s.cfg.Logf("[update] 安卓版 v%s 暂未加入共享：更新发布仍在进行", ver)
		return
	}
	s.upd.mu.Lock()
	local := s.upd.local
	if local == nil || strings.TrimSpace(local.Version) == "" || s.upd.publishing {
		s.upd.mu.Unlock()
		return
	}
	if local.Android != nil {
		if compareVersion(local.Android.Version, ver) > 0 {
			s.upd.mu.Unlock()
			return
		}
		if local.Android.Version == ver && strings.EqualFold(local.Android.Hash, artifact.Hash) {
			s.upd.mu.Unlock()
			return
		}
	}
	var oldCopy *UpdateArtifact
	if local.Android != nil {
		oc := *local.Android
		oc.Parts = append([]UpdatePart(nil), local.Android.Parts...)
		oldCopy = &oc
	}
	s.upd.mu.Unlock()

	dir := s.updateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.cfg.Logf("[update] 安卓版加入共享失败（创建目录）: %v", err)
		return
	}
	name := safeAndroidPackageName(fmt.Sprintf("musicnet-android-%s.apk", ver), ver)
	target := filepath.Join(dir, name)
	tmp := target + ".new"
	sum, size, parts, err := copyAndHashUpdate(srcPath, tmp)
	if err == nil && (size != artifact.Size || !strings.EqualFold(sum, artifact.Hash)) {
		err = errors.New("安卓安装包校验与共享清单不符")
	}
	if err == nil && (len(parts) == 0 || len(parts) > maxUpdateParts) {
		err = fmt.Errorf("安卓包分段过多（%d 段，上限 %d 段）", len(parts), maxUpdateParts)
	}
	if err == nil {
		err = os.Rename(tmp, target)
	}
	if err != nil {
		_ = os.Remove(tmp)
		s.cfg.Logf("[update] 安卓版加入共享失败（桌面更新共享不受影响）: %v", err)
		return
	}
	newArt := &UpdateArtifact{Version: ver, FileName: name, Size: size, Hash: sum, Parts: parts, Path: target}

	if !waitIdle(30 * time.Second) {
		_ = os.Remove(target)
		s.cfg.Logf("[update] 安卓版 v%s 暂未加入共享：更新发布仍在进行", ver)
		return
	}
	s.upd.mu.Lock()
	local = s.upd.local
	if local == nil || strings.TrimSpace(local.Version) == "" || s.upd.publishing {
		s.upd.mu.Unlock()
		_ = os.Remove(target)
		return
	}
	info := *local
	info.Android = newArt
	s.upd.local = &info
	s.upd.publishing = true
	s.upd.pubDone = 0
	s.upd.pubTotal = len(info.Parts) + len(newArt.Parts) + 2
	s.upd.pubErr = ""
	s.upd.mu.Unlock()

	if err := s.saveLocalUpdate(&info); err != nil {
		s.upd.mu.Lock()
		s.upd.local = local
		s.upd.publishing = false
		s.upd.pubErr = err.Error()
		s.upd.mu.Unlock()
		_ = os.Remove(target)
		s.cfg.Logf("[update] 安卓版保存共享元数据失败: %v", err)
		return
	}
	if err := s.publishUpdateNetwork(&info); err != nil {
		s.upd.mu.Lock()
		s.upd.publishing = false
		s.upd.pubErr = err.Error()
		s.upd.mu.Unlock()
		s.cfg.Logf("[update] 安卓版 v%s 已登记共享，但发布失败（稍后续期时会重试）: %v", ver, err)
		return
	}
	s.upd.mu.Lock()
	s.upd.publishing = false
	s.upd.lastPublished = time.Now().UnixMilli()
	s.upd.pubErr = ""
	s.upd.mu.Unlock()
	s.removeOldSharedAndroid(oldCopy, target)
	s.cfg.Logf("[update] 已把下载的安卓版 v%s 加入本机共享（%.1f MB，%d 段）", ver, float64(size)/(1<<20), len(parts))
}

func copyAndHashUpdate(src, tmp string) (string, int64, []UpdatePart, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, nil, fmt.Errorf("打开更新包失败: %w", err)
	}
	defer in.Close()
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", 0, nil, fmt.Errorf("创建临时更新包失败: %w", err)
	}
	whole := sha256.New()
	buf := make([]byte, 1<<20)
	var parts []UpdatePart
	var partLen int64
	partHash := sha256.New()
	var total int64
	flushPart := func() {
		if partLen <= 0 {
			return
		}
		parts = append(parts, UpdatePart{Hash: hex.EncodeToString(partHash.Sum(nil)), Size: partLen})
		partLen = 0
		partHash.Reset()
	}
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				return "", 0, nil, fmt.Errorf("写入临时更新包失败: %w", err)
			}
			whole.Write(buf[:n])
			partHash.Write(buf[:n])
			partLen += int64(n)
			total += int64(n)
			if total > maxUpdateBytes {
				out.Close()
				return "", 0, nil, fmt.Errorf("更新包过大（上限 %d MB）", maxUpdateBytes>>20)
			}
			if partLen >= updatePartBytes {
				flushPart()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return "", 0, nil, fmt.Errorf("读取更新包失败: %w", rerr)
		}
	}
	flushPart()
	if err := out.Sync(); err != nil {
		out.Close()
		return "", 0, nil, fmt.Errorf("刷盘更新包失败: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", 0, nil, fmt.Errorf("关闭临时更新包失败: %w", err)
	}
	return hex.EncodeToString(whole.Sum(nil)), total, parts, nil
}

func (s *Service) saveLocalUpdate(info *UpdateLocalInfo) error {
	dir := s.updateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cp := *info
	cp.Path = ""
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "update.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "update.json"))
}

// publishUpdateNetwork 把更新包（桌面版与可选安卓版）的各分段、总清单与指针发布到本机存储（通过 Yao 网络直问提供）。
func (s *Service) publishUpdateNetwork(info *UpdateLocalInfo) error {
	s.updPublishMu.Lock()
	defer s.updPublishMu.Unlock()
	owner := s.identity.NodeIDHex()
	pub := &bridgePublisher{s: s}
	serve := map[string]updateServeTarget{}
	register := func(man *chunk.Manifest, version string, countable bool) {
		// 分块清单本身只是元数据，不单独计入提供流量；只有更新包分块才计费。
		serve[dht.StoreKey(chunk.FileKey(man.FileID))] = updateServeTarget{Version: version}
		chunkTarget := updateServeTarget{Version: version, Countable: countable}
		for _, ch := range man.Chunks {
			serve[dht.StoreKey(chunk.ChunkKey(ch))] = chunkTarget
		}
	}
	totalParts := len(info.Parts)
	if info.Android != nil {
		totalParts += len(info.Android.Parts)
	}
	done := 0
	publishArtifact := func(path string, parts []UpdatePart, version, namePrefix string) error {
		if path == "" {
			return errors.New("缺少安装包文件路径")
		}
		f, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("打开安装包失败: %w", err)
		}
		defer f.Close()
		var offset int64
		for i, part := range parts {
			data := make([]byte, part.Size)
			if _, err := io.ReadFull(io.NewSectionReader(f, offset, part.Size), data); err != nil {
				return fmt.Errorf("读取第 %d/%d 段失败: %w", i+1, len(parts), err)
			}
			offset += part.Size
			name := fmt.Sprintf("%s-%d.bin", namePrefix, i)
			if err := s.publishBlob(pub, owner, part.Hash, name, data, manifestTTL, func(man *chunk.Manifest) {
				register(man, version, true)
			}); err != nil {
				return fmt.Errorf("发布第 %d/%d 段失败: %w", i+1, len(parts), err)
			}
			done++
			s.upd.mu.Lock()
			s.upd.pubDone = done
			s.upd.mu.Unlock()
		}
		return nil
	}
	if err := publishArtifact(info.Path, info.Parts, info.Version, "update-part"); err != nil {
		return err
	}
	manifest := UpdateManifest{
		Version: info.Version, Node: owner, FileName: info.FileName, Size: info.Size, Hash: info.Hash,
		Notes: info.Notes, PublishedAt: info.PublishedAt, Parts: info.Parts,
	}
	if info.Android != nil {
		ap := info.Android.Path
		if ap == "" {
			ap = filepath.Join(s.updateDir(), filepath.Base(info.Android.FileName))
		}
		if err := publishArtifact(ap, info.Android.Parts, info.Android.Version, "update-android-part"); err != nil {
			return fmt.Errorf("发布安卓版失败: %w", err)
		}
		a := *info.Android
		a.Path = ""
		a.Parts = append([]UpdatePart(nil), info.Android.Parts...)
		manifest.Android = &a
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := s.publishBlob(pub, owner, hash, "update.json", data, manifestTTL, func(man *chunk.Manifest) {
		register(man, info.Version, false)
	}); err != nil {
		return fmt.Errorf("发布更新清单失败: %w", err)
	}
	ptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: hash, Size: int64(len(data)), UpdatedAt: info.PublishedAt})
	if _, err := pub.Publish(updateKey(owner), ptr, manifestTTL); err != nil {
		return fmt.Errorf("发布更新指针失败: %w", err)
	}
	metaCount := 1
	if manifest.Android != nil {
		// 同时按新协议发布独立安卓平台清单与 musicnet:update:<node>:android 指针，
		// 让 Android 节点和新版客户端能直接读取这份 APK；旧单指针里的 android 字段继续保留兼容旧客户端。
		am := UpdateManifest{
			Version: manifest.Android.Version, Platform: "android", Node: owner,
			FileName: manifest.Android.FileName, Size: manifest.Android.Size, Hash: manifest.Android.Hash,
			Notes: info.Notes, PublishedAt: info.PublishedAt, Parts: manifest.Android.Parts,
		}
		adata, err := json.Marshal(am)
		if err != nil {
			return err
		}
		asum := sha256.Sum256(adata)
		ahash := hex.EncodeToString(asum[:])
		if err := s.publishBlob(pub, owner, ahash, "update.json", adata, manifestTTL, func(man *chunk.Manifest) {
			register(man, manifest.Android.Version, false)
		}); err != nil {
			return fmt.Errorf("发布安卓版更新清单失败: %w", err)
		}
		aptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: ahash, Size: int64(len(adata)), UpdatedAt: info.PublishedAt})
		if _, err := pub.Publish(updateKeyFor(owner, "android"), aptr, manifestTTL); err != nil {
			return fmt.Errorf("发布安卓版更新指针失败: %w", err)
		}
		metaCount = 2
	}
	s.updateServeMu.Lock()
	s.updateServeKeys = serve
	s.updateServeMu.Unlock()
	s.upd.mu.Lock()
	s.upd.pubDone = totalParts + metaCount
	s.upd.mu.Unlock()
	return nil
}

// maybeRepublishUpdate 在后台刷新本机更新包的 TTL（由发布循环调用）。
func (s *Service) maybeRepublishUpdate() {
	if s == nil || !s.Seeding() {
		return
	}
	s.upd.mu.Lock()
	if s.upd.local == nil || s.upd.publishing {
		s.upd.mu.Unlock()
		return
	}
	if s.upd.lastPublished > 0 && time.Since(time.UnixMilli(s.upd.lastPublished)) < updateRepublishEvery {
		s.upd.mu.Unlock()
		return
	}
	meta := *s.upd.local
	if s.upd.local.Android != nil {
		ac := *s.upd.local.Android
		ac.Parts = append([]UpdatePart(nil), s.upd.local.Android.Parts...)
		meta.Android = &ac
	}
	s.upd.publishing = true
	s.upd.pubDone = 0
	s.upd.pubTotal = len(meta.Parts) + 1
	if meta.Android != nil {
		s.upd.pubTotal += len(meta.Android.Parts) + 1
	}
	s.upd.pubErr = ""
	s.upd.mu.Unlock()
	go func() {
		err := s.publishUpdateNetwork(&meta)
		s.upd.mu.Lock()
		s.upd.publishing = false
		if err != nil {
			s.upd.pubErr = err.Error()
		} else {
			s.upd.lastPublished = time.Now().UnixMilli()
			s.upd.pubErr = ""
			if meta.Android != nil {
				s.cfg.Logf("[update] 已续期发布更新包 v%s（含安卓版 v%s）", meta.Version, meta.Android.Version)
			} else {
				s.cfg.Logf("[update] 已续期发布更新包 v%s", meta.Version)
			}
		}
		s.upd.mu.Unlock()
	}()
}

// ---------- 发现与校验 ----------

func validUpdatePart(p UpdatePart) bool {
	return isHex64(p.Hash) && p.Size > 0 && p.Size <= updatePartBytes
}

func validUpdateArtifact(a *UpdateArtifact) error {
	if a == nil {
		return errors.New("安装包信息为空")
	}
	if _, err := normalizeUpdateVersion(a.Version); err != nil {
		return errors.New("安卓版版本号非法")
	}
	if fn := strings.TrimSpace(a.FileName); fn == "" || filepath.Base(fn) != fn || strings.ContainsAny(fn, "\\/") {
		return errors.New("安卓版文件名非法")
	}
	if !isHex64(a.Hash) || a.Size <= 0 || a.Size > maxUpdateBytes {
		return errors.New("安卓版文件信息非法")
	}
	if len(a.Parts) == 0 || len(a.Parts) > maxUpdateParts {
		return errors.New("安卓版分段数量非法")
	}
	var sum int64
	for _, p := range a.Parts {
		if !validUpdatePart(p) {
			return errors.New("安卓版分段信息非法")
		}
		sum += p.Size
	}
	if sum != a.Size {
		return errors.New("安卓版分段长度与总大小不符")
	}
	return nil
}

func validUpdateManifest(peerID string, m *UpdateManifest) error {
	if m == nil {
		return errors.New("更新清单为空")
	}
	if m.Node != peerID {
		return errors.New("更新清单归属不符")
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("更新清单版本为空")
	}
	if !isHex64(m.Hash) || m.Size <= 0 || m.Size > maxUpdateBytes {
		return errors.New("更新清单文件信息非法")
	}
	if len(m.Parts) == 0 || len(m.Parts) > maxUpdateParts {
		return errors.New("更新清单分段数量非法")
	}
	var sum int64
	for _, p := range m.Parts {
		if !validUpdatePart(p) {
			return errors.New("更新清单分段信息非法")
		}
		sum += p.Size
	}
	if sum != m.Size {
		return errors.New("更新清单分段长度与总大小不符")
	}
	if m.Android != nil {
		if err := validUpdateArtifact(m.Android); err != nil {
			return err
		}
	}
	return nil
}

// validAndroidPlatformManifest 校验安卓节点发布的独立安卓平台清单。
// Android 端使用 musicnet:update:<node>:android 指针，清单顶层字段就是当前 APK 的信息。
func validAndroidPlatformManifest(peerID string, m *UpdateManifest) error {
	if m == nil {
		return errors.New("安卓更新清单为空")
	}
	if m.Node != peerID {
		return errors.New("安卓更新清单归属不符")
	}
	if !strings.EqualFold(strings.TrimSpace(m.Platform), "android") {
		return errors.New("更新清单平台不是安卓")
	}
	return validUpdateArtifact(&UpdateArtifact{
		Version: m.Version, FileName: m.FileName, Size: m.Size, Hash: m.Hash, Parts: m.Parts,
	})
}

// fetchUpdateManifestFor 按指定 P2P 指针键读取并校验清单。
// platform 为空表示旧版单指针桌面清单；platform=="android" 表示独立安卓平台清单。
func (s *Service) fetchUpdateManifestFor(peerID, key, platform string, dial bool) (*UpdateManifest, error) {
	card := s.peerCard(peerID)
	if card == nil {
		return nil, errors.New("缺少该节点见面卡")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	if dial {
		if s.node.SessionState(peerID) == "alive" {
			if err := s.br.Ping(peerID, time.Second); err != nil {
				s.node.MarkSessionDead(peerID)
			}
		}
		if s.node.SessionState(peerID) != "alive" {
			if err := s.dialCard(card, 5*time.Second); err != nil {
				return nil, fmt.Errorf("连接节点失败: %w", err)
			}
		}
	}
	rawPtr, err := s.fetchKeyFor(peerID, true)(key)
	if err != nil {
		// 对端明确回复“没有”才是尚未发布；网络/会话失败要作为错误返回，不能再伪装成未发布导致检查更新静默无提示。
		if strings.Contains(err.Error(), "对端没有") {
			return nil, errors.New("节点尚未发布更新包")
		}
		return nil, fmt.Errorf("读取更新指针失败: %w", err)
	}
	var ptr catalogPointer
	if err := json.Unmarshal(rawPtr, &ptr); err != nil || ptr.Node != peerID || !isHex64(ptr.Hash) || ptr.Size <= 0 || ptr.Size > maxUpdateManifestBytes {
		return nil, errors.New("更新指针非法")
	}
	fetcher := fetchFn(s.fetchKeyFor(peerID, true))
	m, err := chunk.FetchManifest(fetcher, ptr.Hash)
	if err != nil {
		return nil, fmt.Errorf("取更新清单失败: %w", err)
	}
	if m.Pub != peerID || m.FileID != ptr.Hash || m.Size != ptr.Size {
		return nil, errors.New("更新清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		return nil, fmt.Errorf("更新清单验签失败: %w", err)
	}
	data, err := chunk.AssembleBlocks(fetcher, m, ptr.Hash, ptr.Size)
	if err != nil {
		return nil, fmt.Errorf("取更新清单内容失败: %w", err)
	}
	var mf UpdateManifest
	if err := json.Unmarshal(data, &mf); err != nil {
		return nil, errors.New("更新清单解析失败")
	}
	if platform == "android" {
		if err := validAndroidPlatformManifest(peerID, &mf); err != nil {
			return nil, err
		}
		return &mf, nil
	}
	if err := validUpdateManifest(peerID, &mf); err != nil {
		return nil, err
	}
	return &mf, nil
}

// fetchUpdateManifest 从指定节点取回旧版单指针里的更新清单（桌面包，可能携带嵌套 android 字段）。
func (s *Service) fetchUpdateManifest(peerID string, dial bool) (*UpdateManifest, error) {
	return s.fetchUpdateManifestFor(peerID, updateKey(peerID), "", dial)
}

// fetchAndroidPlatformManifest 读取 Android 客户端发布的独立安卓平台更新清单（musicnet:update:<node>:android）。
func (s *Service) fetchAndroidPlatformManifest(peerID string, dial bool) (*UpdateManifest, error) {
	return s.fetchUpdateManifestFor(peerID, updateKeyFor(peerID, "android"), "android", dial)
}

// CheckUpdate 查询所有在线节点的更新包，返回高于当前版本的最新版本（没有则返回 nil）。
func (s *Service) CheckUpdate() (*UpdateAvailable, error) {
	if s == nil {
		return nil, errors.New("P2P 节点未启用")
	}
	s.upd.mu.Lock()
	if s.upd.checking {
		s.upd.mu.Unlock()
		return nil, errors.New("正在检查更新")
	}
	s.upd.checking = true
	s.upd.checkErr = ""
	s.upd.mu.Unlock()

	s.mu.Lock()
	ids := make([]string, 0, len(s.peers))
	for id, p := range s.peers {
		if p.card != nil {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()

	type found = updateManifestResult
	resultsCh := make(chan found, len(ids))
	for _, id := range ids {
		id := id
		go func() {
			f := found{peerID: id, name: s.peerDisplayName(id)}
			f.mf, f.err = s.fetchUpdateManifest(id, true)
			resultsCh <- f
		}()
	}
	// 在线节点列表里可能还有刚下线的节点（发现服务 TTL 3 分钟），拨号失败一次要等十几秒。
	// 检查更新以“先拿到的可用结果”为准：最多等 5 秒，一旦发现更高版本再多等 0.7 秒收集其他提供节点。
	const checkOverallTimeout = 5 * time.Second
	const checkNewerGrace = 700 * time.Millisecond
	overall := time.NewTimer(checkOverallTimeout)
	defer overall.Stop()
	var graceC <-chan time.Time
	var graceTimer *time.Timer
	results := make([]found, 0, len(ids))
	pending := len(ids)
	for pending > 0 {
		select {
		case r := <-resultsCh:
			results = append(results, r)
			pending--
			isNewer := r.err == nil && r.mf != nil && (s.cfg.Version == "" || compareVersion(r.mf.Version, s.cfg.Version) > 0)
			if isNewer && graceTimer == nil {
				graceTimer = time.NewTimer(checkNewerGrace)
				graceC = graceTimer.C
			}
		case <-graceC:
			pending = 0
		case <-overall.C:
			pending = 0
		}
	}
	if graceTimer != nil {
		graceTimer.Stop()
	}

	var newer []found
	var errs []string
	for _, r := range results {
		if r.err != nil {
			if !strings.Contains(r.err.Error(), "尚未发布更新包") {
				errs = append(errs, shortID(r.peerID)+": "+r.err.Error())
			}
			continue
		}
		if r.mf != nil && (s.cfg.Version == "" || compareVersion(r.mf.Version, s.cfg.Version) > 0) {
			newer = append(newer, r)
		}
	}
	var avail *UpdateAvailable
	if len(newer) > 0 {
		sort.SliceStable(newer, func(i, j int) bool {
			c := compareVersion(newer[i].mf.Version, newer[j].mf.Version)
			if c != 0 {
				return c > 0
			}
			if newer[i].mf.PublishedAt != newer[j].mf.PublishedAt {
				return newer[i].mf.PublishedAt > newer[j].mf.PublishedAt
			}
			return newer[i].peerID < newer[j].peerID
		})
		best := newer[0].mf
		pub := UpdatePeerInfo{ID: newer[0].peerID, Name: newer[0].name}
		peers := []UpdatePeerInfo{pub}
		seen := map[string]bool{newer[0].peerID: true}
		for _, r := range newer[1:] {
			if r.mf.Version == best.Version && r.mf.Hash == best.Hash && !seen[r.peerID] {
				seen[r.peerID] = true
				peers = append(peers, UpdatePeerInfo{ID: r.peerID, Name: r.name})
			}
		}
		pubName := newer[0].name
		if pubName == "" {
			pubName = "节点 " + shortID(newer[0].peerID)
		}
		avail = &UpdateAvailable{
			Version: best.Version, FileName: best.FileName, Size: best.Size, Hash: best.Hash, Notes: best.Notes,
			PublishedAt: best.PublishedAt, PublisherID: newer[0].peerID, PublisherName: pubName, Peers: peers,
		}
	}
	// 这里只检查桌面版；安卓共享包由后台 syncSharedAndroidPackage 静默处理，不影响更新页结果。
	var checkErr string
	if len(ids) == 0 {
		checkErr = "还没有发现在线节点"
	} else if avail == nil && len(results) == 0 {
		checkErr = "检查更新超时：在线节点暂时没有响应，请稍后再试"
	} else if avail == nil && len(errs) == len(results) && len(errs) > 0 {
		checkErr = strings.Join(errs, "; ")
	}
	s.upd.mu.Lock()
	s.upd.checking = false
	s.upd.checkedAt = time.Now().UnixMilli()
	s.upd.available = avail
	s.upd.checkErr = checkErr
	s.upd.mu.Unlock()
	if checkErr != "" {
		return nil, errors.New(checkErr)
	}
	return avail, nil
}

// ---------- 多节点并发下载 ----------

func (s *Service) StartUpdateDownload(version, hash string) error {
	if s == nil {
		return errors.New("P2P 节点未启用")
	}
	version = strings.TrimSpace(version)
	hash = strings.TrimSpace(hash)
	if version == "" {
		return errors.New("缺少更新版本")
	}
	s.upd.mu.Lock()
	if s.upd.downloadBusy {
		s.upd.mu.Unlock()
		return errors.New("已有更新包正在下载")
	}
	var av *UpdateAvailable
	if s.upd.available != nil && (hash == "" || s.upd.available.Hash == hash) && s.upd.available.Version == version {
		cp := *s.upd.available
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.available.Peers...)
		av = &cp
	}
	if av == nil {
		s.upd.mu.Unlock()
		return errors.New("没有找到可下载的更新版本，请先检查更新")
	}
	job := updateDownloadJob{
		Kind: "windows", Version: av.Version, Hash: av.Hash, FileName: av.FileName, Size: av.Size,
		Peers: append([]UpdatePeerInfo(nil), av.Peers...),
	}
	s.upd.downloadBusy = true
	s.upd.task = &UpdateTask{
		State: "preparing", Kind: job.Kind, Version: job.Version, FileName: job.FileName, Hash: job.Hash, Total: job.Size,
		Peers: append([]UpdatePeerInfo(nil), job.Peers...), StartedAt: time.Now().UnixMilli(), Percent: 0,
	}
	s.upd.mu.Unlock()
	go s.runUpdateDownload(job)
	return nil
}

// maybeAutoDownloadAndroid 在发现较新的安卓共享包时自动后台下载，无需用户确认。
// 已经共享同版本同哈希的安卓包，或已有下载任务进行中时跳过。
func (s *Service) maybeAutoDownloadAndroid() {
	if s == nil {
		return
	}
	s.upd.mu.Lock()
	av := s.upd.androidAvailable
	if av == nil {
		s.upd.mu.Unlock()
		return
	}
	if s.upd.downloadBusy {
		s.upd.mu.Unlock()
		return
	}
	local := s.upd.local
	if local == nil || strings.TrimSpace(local.Version) == "" {
		// 本机还没有桌面共享包时无法登记安卓共享包，避免反复下载。
		s.upd.mu.Unlock()
		return
	}
	if local.Android != nil {
		c := compareVersion(local.Android.Version, av.Version)
		if c > 0 || (c == 0 && strings.EqualFold(local.Android.Hash, av.Hash)) {
			s.upd.mu.Unlock()
			return
		}
	}
	ver, hash := av.Version, av.Hash
	s.upd.mu.Unlock()
	if err := s.StartAndroidDownload(ver, hash); err != nil {
		if !strings.Contains(err.Error(), "已有更新包正在下载") {
			s.cfg.Logf("[update] 自动下载安卓版 v%s 未启动: %v", ver, err)
		}
		return
	}
	s.cfg.Logf("[update] 发现最新安卓版 v%s，已在后台自动下载并准备更新共享包（无需确认）", ver)
}

// triggerSharedAndroidSync 在发现节点或后台定时器触发时启动安卓共享包静默同步。
// 60 秒内只触发一次，避免发现服务每 30 秒轮询都重复读取清单。
func (s *Service) triggerSharedAndroidSync() {
	s.triggerSharedAndroidSyncMode(false)
}

// triggerSharedAndroidSyncNow 在本地桌面共享包刚发布完成、局域网新节点出现或下载结束后立即同步，
// 不受 60 秒节流限制；若当前正在同步或下载，会在结束后自动补跑一轮。
func (s *Service) triggerSharedAndroidSyncNow() {
	s.triggerSharedAndroidSyncMode(true)
}

func (s *Service) triggerSharedAndroidSyncMode(force bool) {
	if s == nil || strings.TrimSpace(s.cfg.Version) == "" {
		return
	}
	now := time.Now().UnixMilli()
	s.upd.mu.Lock()
	if s.upd.androidSyncing || s.upd.downloadBusy {
		s.upd.androidTriggerPending = true
		s.upd.mu.Unlock()
		return
	}
	if !force && s.upd.lastAndroidTrigger > 0 && now-s.upd.lastAndroidTrigger < 60_000 {
		s.upd.mu.Unlock()
		return
	}
	s.upd.lastAndroidTrigger = now
	s.upd.androidTriggerPending = false
	s.upd.mu.Unlock()
	go s.syncSharedAndroidPackage()
}

// syncSharedAndroidPackage 在后台静默发现网络里最新的安卓共享包，并自动下载更新本机共享。
// 同时兼容两类来源：旧桌面清单里的嵌套 android 字段，以及 Android 节点独立发布的
// musicnet:update:<node>:android 平台清单。它不参与桌面版检查更新，也不向更新页暴露安卓可用状态或进度。
func (s *Service) syncSharedAndroidPackage() {
	if s == nil {
		return
	}
	s.upd.mu.Lock()
	if s.upd.androidSyncing || s.upd.downloadBusy {
		s.upd.mu.Unlock()
		return
	}
	s.upd.androidSyncing = true
	s.upd.mu.Unlock()
	defer func() {
		rerun := false
		s.upd.mu.Lock()
		s.upd.androidSyncing = false
		if s.upd.androidTriggerPending && !s.upd.downloadBusy {
			s.upd.androidTriggerPending = false
			s.upd.lastAndroidTrigger = time.Now().UnixMilli()
			rerun = true
		}
		s.upd.mu.Unlock()
		if rerun {
			go s.syncSharedAndroidPackage()
		}
	}()

	s.mu.Lock()
	ids := make([]string, 0, len(s.peers))
	for id, p := range s.peers {
		if p.card != nil {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		// 尚无任何已发现节点时清掉节流时间，保证节点一出现就能立即触发同步。
		s.upd.mu.Lock()
		s.upd.lastAndroidTrigger = 0
		s.upd.mu.Unlock()
		return
	}
	resultsCh := make(chan updateManifestResult, len(ids))
	for _, id := range ids {
		id := id
		go func() {
			r := updateManifestResult{peerID: id, name: s.peerDisplayName(id)}
			r.mf, r.err = s.fetchUpdateManifest(id, true)
			// 第一次读取已建立/复用了会话，独立安卓平台清单直接走同一会话读取，不再重复拨号。
			r.androidMf, r.androidErr = s.fetchAndroidPlatformManifest(id, false)
			resultsCh <- r
		}()
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	results := make([]updateManifestResult, 0, len(ids))
	pending := len(ids)
	for pending > 0 {
		select {
		case r := <-resultsCh:
			results = append(results, r)
			pending--
		case <-timer.C:
			pending = 0
		}
	}
	type androidCand struct {
		peerID      string
		name        string
		art         *UpdateArtifact
		publishedAt int64
	}
	var androidCands []androidCand
	for _, r := range results {
		if r.err == nil && r.mf != nil && r.mf.Android != nil && validUpdateArtifact(r.mf.Android) == nil {
			a := *r.mf.Android
			a.Parts = append([]UpdatePart(nil), r.mf.Android.Parts...)
			androidCands = append(androidCands, androidCand{peerID: r.peerID, name: r.name, art: &a, publishedAt: r.mf.PublishedAt})
		}
		if r.androidErr == nil && r.androidMf != nil && validAndroidPlatformManifest(r.peerID, r.androidMf) == nil {
			a := &UpdateArtifact{
				Version: r.androidMf.Version, FileName: r.androidMf.FileName, Size: r.androidMf.Size,
				Hash: r.androidMf.Hash, Parts: append([]UpdatePart(nil), r.androidMf.Parts...),
			}
			androidCands = append(androidCands, androidCand{peerID: r.peerID, name: r.name, art: a, publishedAt: r.androidMf.PublishedAt})
		}
	}
	var androidBest *UpdateAvailableArtifact
	if len(androidCands) > 0 {
		sort.SliceStable(androidCands, func(i, j int) bool {
			a, b := androidCands[i].art, androidCands[j].art
			if c := compareVersion(a.Version, b.Version); c != 0 {
				return c > 0
			}
			if androidCands[i].publishedAt != androidCands[j].publishedAt {
				return androidCands[i].publishedAt > androidCands[j].publishedAt
			}
			return androidCands[i].peerID < androidCands[j].peerID
		})
		best := androidCands[0]
		bestA := best.art
		peers := []UpdatePeerInfo{{ID: best.peerID, Name: best.name}}
		seen := map[string]bool{best.peerID: true}
		for _, c := range androidCands[1:] {
			if c.art.Version == bestA.Version && c.art.Hash == bestA.Hash && !seen[c.peerID] {
				seen[c.peerID] = true
				peers = append(peers, UpdatePeerInfo{ID: c.peerID, Name: c.name})
			}
		}
		pubName := best.name
		if pubName == "" {
			pubName = "节点 " + shortID(best.peerID)
		}
		a := *bestA
		a.Parts = append([]UpdatePart(nil), bestA.Parts...)
		a.Path = ""
		androidBest = &UpdateAvailableArtifact{
			UpdateArtifact: a, PublisherID: best.peerID, PublisherName: pubName, Peers: peers,
		}
	}
	s.upd.mu.Lock()
	s.upd.androidAvailable = androidBest
	s.upd.mu.Unlock()
	s.maybeAutoDownloadAndroid()
}

// StartAndroidDownload 下载网络中发现的最新安卓安装包；与桌面版更新互不覆盖，但共用一条下载任务。
func (s *Service) StartAndroidDownload(version, hash string) error {
	if s == nil {
		return errors.New("P2P 节点未启用")
	}
	version = strings.TrimSpace(version)
	hash = strings.TrimSpace(hash)
	if version == "" {
		return errors.New("缺少安卓版版本")
	}
	s.upd.mu.Lock()
	if s.upd.downloadBusy {
		s.upd.mu.Unlock()
		return errors.New("已有更新包正在下载")
	}
	var av *UpdateAvailableArtifact
	if s.upd.androidAvailable != nil && (hash == "" || s.upd.androidAvailable.Hash == hash) && s.upd.androidAvailable.Version == version {
		cp := *s.upd.androidAvailable
		cp.Parts = append([]UpdatePart(nil), s.upd.androidAvailable.Parts...)
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.androidAvailable.Peers...)
		av = &cp
	}
	if av == nil {
		s.upd.mu.Unlock()
		return errors.New("没有找到可下载的安卓版安装包，请先检查更新")
	}
	job := updateDownloadJob{
		Kind: "android", Version: av.Version, Hash: av.Hash, FileName: av.FileName, Size: av.Size,
		Peers: append([]UpdatePeerInfo(nil), av.Peers...),
	}
	s.upd.downloadBusy = true
	s.upd.task = &UpdateTask{
		State: "preparing", Kind: job.Kind, Version: job.Version, FileName: job.FileName, Hash: job.Hash, Total: job.Size,
		Peers: append([]UpdatePeerInfo(nil), job.Peers...), StartedAt: time.Now().UnixMilli(), Percent: 0,
	}
	s.upd.mu.Unlock()
	go s.runUpdateDownload(job)
	return nil
}

type updateDownloadJob struct {
	Kind     string
	Version  string
	Hash     string
	FileName string
	Size     int64
	Peers    []UpdatePeerInfo
}

func updateArtifactForJob(mf *UpdateManifest, kind string) *UpdateArtifact {
	if mf == nil {
		return nil
	}
	if kind == "android" {
		return mf.Android
	}
	return &UpdateArtifact{Version: mf.Version, FileName: mf.FileName, Size: mf.Size, Hash: mf.Hash, Parts: mf.Parts}
}

// fetchArtifactForJob 按任务类型读取实际要下载的安装包信息。
// 安卓任务既兼容旧桌面清单里的嵌套 android 字段，也支持 Android 节点的 :android 平台清单。
func (s *Service) fetchArtifactForJob(peerID, kind string) (*UpdateArtifact, error) {
	if kind != "android" {
		mf, err := s.fetchUpdateManifest(peerID, true)
		if err != nil {
			return nil, err
		}
		art := updateArtifactForJob(mf, "windows")
		if art == nil {
			return nil, errors.New("节点未发布桌面版更新包")
		}
		art.Parts = append([]UpdatePart(nil), art.Parts...)
		return art, nil
	}
	mf, oldErr := s.fetchUpdateManifest(peerID, true)
	if oldErr == nil && mf != nil && mf.Android != nil && validUpdateArtifact(mf.Android) == nil {
		art := *mf.Android
		art.Parts = append([]UpdatePart(nil), mf.Android.Parts...)
		return &art, nil
	}
	amf, platErr := s.fetchAndroidPlatformManifest(peerID, false)
	if platErr == nil && amf != nil {
		return &UpdateArtifact{
			Version: amf.Version, FileName: amf.FileName, Size: amf.Size, Hash: amf.Hash,
			Parts: append([]UpdatePart(nil), amf.Parts...),
		}, nil
	}
	if oldErr == nil {
		if platErr != nil {
			return nil, platErr
		}
		return nil, errors.New("节点未共享安卓版安装包")
	}
	return nil, oldErr
}

type updateBlock struct {
	partIdx int
	offset  int64
	length  int
	hash    string
}

const (
	updatePeerPriorityLAN     = 0 // 见面卡含本机同网段地址，真正局域网直连
	updatePeerPrioritySameWAN = 1 // 同一公网出口（典型是同局域网但卡片没带内网地址，走 NAT 回环）
	updatePeerPriorityDirect  = 2 // 其他公网直连节点
	updatePeerPriorityRelay   = 3 // 中继节点
)

type updateProvider struct {
	peer     UpdatePeerInfo
	chunk    map[int]*chunk.Manifest // part index → manifest signed by this peer
	priority int
	sem      chan struct{} // 非局域网提供节点的并发上限，避免多路 32KB 突发打崩慢速链路
}

func updatePeerPriorityLabel(p int) string {
	switch p {
	case updatePeerPriorityLAN:
		return "局域网"
	case updatePeerPrioritySameWAN:
		return "同网直连"
	case updatePeerPriorityDirect:
		return "公网直连"
	default:
		return "中继"
	}
}

func (s *Service) lastConnRoute(peerID string) string {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	for i := len(s.connLog) - 1; i >= 0; i-- {
		if s.connLog[i].PeerID == peerID {
			return s.connLog[i].Route
		}
	}
	return ""
}

// updatePeerPriority 评估下载源优先级：同局域网 > 同一公网出口 > 其他公网直连 > 中继。
// 同一公网出口的判断用于手机端尚未在见面卡写内网地址时，仍能优先走手机而不是公网种子兜底。
func (s *Service) updatePeerPriority(peerID string, localNets []*net.IPNet, localWAN net.IP) int {
	if s.peerLANReachable(peerID, localNets) {
		return updatePeerPriorityLAN
	}
	if cardHasRemoteIP(s.peerCardAddrs(peerID), localWAN) {
		return updatePeerPrioritySameWAN
	}
	if s.lastConnRoute(peerID) == "relay" {
		return updatePeerPriorityRelay
	}
	return updatePeerPriorityDirect
}

func (p *updateProvider) maxConcurrent() int {
	if p.priority <= updatePeerPriorityLAN {
		return 0 // 局域网节点不额外限流，由全局 worker 数控制
	}
	if p.priority == updatePeerPrioritySameWAN {
		return 4 // NAT 回环路径给 4 路并发，既提速又避免一次打满 Wi-Fi 突发
	}
	return 1 // 公网直连/中继（典型是 1Mbps 种子）单路顺序拉取最稳
}

func (p *updateProvider) acquire(ctx context.Context) (func(), bool) {
	if p.sem == nil {
		return func() {}, true
	}
	select {
	case p.sem <- struct{}{}:
		return func() { <-p.sem }, true
	case <-ctx.Done():
		return nil, false
	}
}

func (s *Service) runUpdateDownload(job updateDownloadJob) {
	started := time.Now()
	kindLabel := "更新包"
	if job.Kind == "android" {
		kindLabel = "安卓安装包"
	}
	finishErr := func(err error) {
		path := ""
		var taskCopy *UpdateTask
		s.upd.mu.Lock()
		if s.upd.task != nil {
			s.upd.task.State = "error"
			s.upd.task.Error = err.Error()
			s.upd.task.FinishedAt = time.Now().UnixMilli()
			s.upd.task.SpeedBps = speedBps(s.upd.task.Done, started)
			cp := *s.upd.task
			taskCopy = &cp
		}
		s.upd.downloadBusy = false
		s.upd.mu.Unlock()
		if taskCopy != nil {
			path = taskCopy.Path
		}
		s.recordDownload(UpdateDownloadRecord{
			Kind: job.Kind, Version: job.Version, FileName: job.FileName, Hash: job.Hash, Bytes: 0,
			DurationMs: time.Since(started).Milliseconds(), Peers: job.Peers, Path: path, Status: "error", Error: err.Error(),
		})
		s.cfg.Logf("[update] 下载%s v%s 失败: %v", kindLabel, job.Version, err)
	}
	// 1) 取并验证更新清单（优先从提供该版本的节点取，安卓任务兼容独立 :android 平台清单）。
	var artifact *UpdateArtifact
	var lastErr error
	for _, p := range job.Peers {
		art, err := s.fetchArtifactForJob(p.ID, job.Kind)
		if err != nil {
			lastErr = err
			continue
		}
		if art.Version != job.Version || art.Hash != job.Hash {
			lastErr = errors.New("节点提供的安装包版本与检查结果不符")
			continue
		}
		artifact = art
		break
	}
	if artifact == nil {
		if lastErr == nil {
			lastErr = errors.New("没有可用的更新提供节点")
		}
		finishErr(fmt.Errorf("获取更新清单失败: %w", lastErr))
		return
	}
	parts := artifact.Parts
	// 2) 收集每个分段的可用提供节点及其分段清单。
	localNets := localSubnetSet()
	_, _, _, _, _, discoveryPublicAddr := s.discoveryState()
	localWAN := parseRemoteEndpointIP(discoveryPublicAddr)
	providerMap := map[string]*updateProvider{}
	providers := make([]*updateProvider, 0, len(job.Peers))
	seenProvider := map[string]bool{}
	for _, p := range job.Peers {
		if seenProvider[p.ID] {
			continue
		}
		seenProvider[p.ID] = true
		prio := s.updatePeerPriority(p.ID, localNets, localWAN)
		prov := &updateProvider{peer: p, chunk: map[int]*chunk.Manifest{}, priority: prio}
		if n := prov.maxConcurrent(); n > 0 {
			prov.sem = make(chan struct{}, n)
		}
		providerMap[p.ID] = prov
		providers = append(providers, prov)
	}
	sort.SliceStable(providers, func(i, j int) bool {
		return providers[i].priority < providers[j].priority
	})
	if len(providers) > 0 {
		order := make([]string, 0, len(providers))
		for _, prov := range providers {
			name := prov.peer.Name
			if name == "" {
				name = shortID(prov.peer.ID)
			}
			order = append(order, fmt.Sprintf("%s(%s)", name, updatePeerPriorityLabel(prov.priority)))
		}
		s.cfg.Logf("[update] 更新包下载源顺序: %s", strings.Join(order, " > "))
	}
	partProviders := make([][]*updateProvider, len(parts))
	partManifests := make([]*chunk.Manifest, len(parts))
	for i, part := range parts {
		for _, prov := range providers {
			man, err := s.fetchUpdatePartManifest(prov.peer.ID, part)
			if err != nil {
				continue
			}
			prov.chunk[i] = man
			partProviders[i] = append(partProviders[i], prov)
			if partManifests[i] == nil {
				partManifests[i] = man
			}
		}
		if len(partProviders[i]) == 0 {
			finishErr(fmt.Errorf("第 %d/%d 段没有可用节点提供", i+1, len(parts)))
			return
		}
	}
	// 3) 展开所有块，计算全局偏移与长度。
	var blocks []updateBlock
	var globalOff int64
	totalBlocks := 0
	for i, part := range parts {
		man := partManifests[i]
		bs := man.ChunkSize
		if bs <= 0 {
			bs = chunk.ChunkSize
		}
		if len(man.Chunks) == 0 {
			finishErr(fmt.Errorf("第 %d/%d 段清单为空", i+1, len(parts)))
			return
		}
		for bi, ch := range man.Chunks {
			length := bs
			if bi == len(man.Chunks)-1 {
				length = int(part.Size - int64(bi)*int64(bs))
			}
			if length <= 0 || length > bs {
				finishErr(fmt.Errorf("第 %d/%d 段块长度非法", i+1, len(parts)))
				return
			}
			blocks = append(blocks, updateBlock{partIdx: i, offset: globalOff + int64(bi)*int64(bs), length: length, hash: ch})
		}
		globalOff += part.Size
		totalBlocks += len(man.Chunks)
	}
	totalBytes := artifact.Size
	s.upd.mu.Lock()
	if s.upd.task != nil {
		s.upd.task.State = "downloading"
		s.upd.task.Total = totalBytes
		s.upd.task.BlocksTotal = totalBlocks
	}
	s.upd.mu.Unlock()

	dir := s.downloadsDir()
	_ = os.MkdirAll(dir, 0o755)
	var finalName string
	if job.Kind == "android" {
		finalName = safeAndroidPackageName(job.FileName, job.Version)
	} else {
		finalName = safePackageName(job.FileName, job.Version)
	}
	finalPath := filepath.Join(dir, finalName)
	tmpPath := finalPath + ".part"
	metaPath := tmpPath + ".meta"
	tmpName := filepath.Base(tmpPath)
	metaName := filepath.Base(metaPath)
	// 清理旧的已完成包与其他残留：只保留本次文件（含可能可续传的 .part/.meta）以及另一平台最新一个完整安装包。
	cleanupUpdateDownloads(dir, finalName, job.Kind, tmpName, metaName)
	meta := updateResumeMeta{Version: job.Version, Hash: job.Hash, FileName: finalName, Size: totalBytes}
	resumed := false
	var resumedBytes int64
	var doneBlocks []bool
	if rm, ok := readUpdateResumeMeta(metaPath); ok &&
		rm.Version == job.Version && rm.Hash == job.Hash && rm.FileName == finalName && rm.Size == totalBytes {
		if st, err := os.Stat(tmpPath); err == nil && !st.IsDir() && st.Size() == totalBytes {
			if rf, err := os.OpenFile(tmpPath, os.O_RDWR, 0o755); err == nil {
				doneBlocks, resumedBytes = verifyUpdatePartial(rf, blocks)
				_ = rf.Close()
				if resumedBytes > 0 {
					resumed = true
				}
			}
		}
	}
	if !resumed {
		doneBlocks = make([]bool, len(blocks))
		_ = os.Remove(tmpPath)
		_ = os.Remove(metaPath)
	}
	var f *os.File
	var err error
	if resumed {
		f, err = os.OpenFile(tmpPath, os.O_RDWR, 0o755)
		if err == nil {
			if st, serr := f.Stat(); serr != nil || st.Size() != totalBytes {
				_ = f.Close()
				f = nil
				err = errors.New("临时文件大小与目标不符")
			}
		}
		if err != nil {
			resumed = false
			resumedBytes = 0
			doneBlocks = make([]bool, len(blocks))
			_ = os.Remove(tmpPath)
			_ = os.Remove(metaPath)
		}
	}
	if f == nil {
		f, err = os.OpenFile(tmpPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o755)
		if err != nil {
			finishErr(fmt.Errorf("创建临时更新包失败: %w", err))
			return
		}
		if err := f.Truncate(totalBytes); err != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			_ = os.Remove(metaPath)
			finishErr(fmt.Errorf("预分配更新包失败: %w", err))
			return
		}
	}
	if err := writeUpdateResumeMeta(metaPath, meta); err != nil {
		_ = f.Close()
		finishErr(fmt.Errorf("保存断点信息失败: %w", err))
		return
	}
	pending := make([]updateBlock, 0, len(blocks))
	for i, b := range blocks {
		if i < len(doneBlocks) && doneBlocks[i] {
			continue
		}
		pending = append(pending, b)
	}
	if resumed {
		s.upd.mu.Lock()
		if s.upd.task != nil {
			s.upd.task.Resumed = true
			s.upd.task.ResumedFrom = resumedBytes
			s.upd.task.Done = resumedBytes
			s.upd.task.BlocksDone = len(blocks) - len(pending)
			if totalBytes > 0 {
				s.upd.task.Percent = float64(resumedBytes) * 100 / float64(totalBytes)
			}
		}
		s.upd.mu.Unlock()
		s.cfg.Logf("[update] 检测到可续传的更新包 v%s：已校验 %d/%d 块（%.1f%%），从断点继续",
			job.Version, len(blocks)-len(pending), len(blocks), float64(resumedBytes)*100/float64(totalBytes))
	}

	// 4) 多个节点并发提供不同块：每个块优先取当前分段的可用节点，失败自动换节点。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var next int64 = -1
	var firstErr error
	var errOnce sync.Once
	var wg sync.WaitGroup
	blocksToFetch := pending
	workers := updateDownloadWorkers
	// 只有公网/中继提供节点时（典型是 1Mbps 的公网种子），多路并发 32KB 的 UDP RPC
	// 响应会形成大突发分片丢包，整块只能等超时重试，实测吞吐反而掉到十几 KB/s。
	// 每个公网节点限制单路，worker 数也只开与最优公网节点数一致；局域网/同网节点存在时
	// 才放开多路并发，把公网种子留给失败兜底。
	bestPriority := updatePeerPriorityDirect
	hasProvider := false
	for _, prov := range providers {
		if !hasProvider || prov.priority < bestPriority {
			bestPriority = prov.priority
			hasProvider = true
		}
	}
	if !hasProvider || bestPriority >= updatePeerPriorityDirect {
		bestCount := 0
		for _, prov := range providers {
			if prov.priority == bestPriority {
				bestCount++
			}
		}
		if bestCount < 1 {
			bestCount = 1
		}
		if bestCount < workers {
			workers = bestCount
		}
	}
	if len(blocksToFetch) < workers {
		workers = len(blocksToFetch)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(atomic.AddInt64(&next, 1))
				if idx >= len(blocksToFetch) {
					return
				}
				b := blocksToFetch[idx]
				provs := partProviders[b.partIdx]
				// provs 已按优先级排序：正常情况下总是先找最优节点（局域网/同网），
				// 只有它失败才按顺序回退到公网种子；同优先级有多个节点时再轮转分摊。
				bestCount := 1
				bestPrio := provs[0].priority
				for bestCount < len(provs) && provs[bestCount].priority == bestPrio {
					bestCount++
				}
				start := 0
				if bestCount > 1 {
					start = (worker + idx) % bestCount
				}
				var data []byte
				var last error
				for attempt := 0; attempt < len(provs); attempt++ {
					prov := provs[(start+attempt)%len(provs)]
					release, ok := prov.acquire(ctx)
					if !ok {
						last = ctx.Err()
						break
					}
					v, err := s.fetchUpdateBlock(prov.peer.ID, b.hash)
					release()
					if err != nil {
						last = err
						continue
					}
					if len(v) != b.length {
						last = fmt.Errorf("块长度不符（%d != %d）", len(v), b.length)
						continue
					}
					sum := sha256.Sum256(v)
					if hex.EncodeToString(sum[:]) != b.hash {
						last = errors.New("块哈希不匹配")
						continue
					}
					data = v
					break
				}
				if data == nil {
					// 最后再走 DHT 通用查找兜底（其他在线节点可能缓存了该块）。
					v, err := s.br.Fetch(chunk.ChunkKey(b.hash), s.params)
					if err == nil && len(v) == b.length {
						sum := sha256.Sum256(v)
						if hex.EncodeToString(sum[:]) == b.hash {
							data = v
						}
					}
					if data == nil {
						if last == nil {
							last = err
						}
						if last == nil {
							last = errors.New("没有可用节点返回该块")
						}
						errOnce.Do(func() { firstErr = fmt.Errorf("第 %d 块拉取失败: %w", idx+1, last) })
						cancel()
						return
					}
				}
				if _, err := f.WriteAt(data, b.offset); err != nil {
					errOnce.Do(func() { firstErr = fmt.Errorf("写入更新包失败: %w", err) })
					cancel()
					return
				}
				s.upd.mu.Lock()
				if s.upd.task != nil {
					s.upd.task.Done += int64(len(data))
					s.upd.task.BlocksDone++
					if s.upd.task.Total > 0 {
						s.upd.task.Percent = float64(s.upd.task.Done) * 100 / float64(s.upd.task.Total)
					}
					sessionDone := s.upd.task.Done
					if s.upd.task.Resumed {
						sessionDone -= s.upd.task.ResumedFrom
					}
					s.upd.task.SpeedBps = speedBps(sessionDone, started)
				}
				s.upd.mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	if firstErr != nil {
		_ = f.Close()
		// 保留 .part 与断点元数据，下次点击下载/重试时校验已完成的块并继续。
		finishErr(firstErr)
		return
	}

	// 5) 校验每段哈希与整包 SHA-256，然后原子重命名为单个更新包。
	s.upd.mu.Lock()
	if s.upd.task != nil {
		s.upd.task.State = "verifying"
		s.upd.task.Percent = 100
	}
	s.upd.mu.Unlock()
	for i, part := range parts {
		buf := make([]byte, part.Size)
		var off int64
		for _, mp := range parts[:i] {
			off += mp.Size
		}
		if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			_ = os.Remove(metaPath)
			finishErr(fmt.Errorf("读取第 %d 段校验失败: %w", i+1, err))
			return
		}
		sum := sha256.Sum256(buf)
		if hex.EncodeToString(sum[:]) != part.Hash {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			_ = os.Remove(metaPath)
			finishErr(fmt.Errorf("第 %d/%d 段哈希校验失败", i+1, len(parts)))
			return
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		_ = os.Remove(metaPath)
		finishErr(fmt.Errorf("校验整包失败: %w", err))
		return
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		_ = os.Remove(metaPath)
		finishErr(fmt.Errorf("计算整包哈希失败: %w", err))
		return
	}
	if hex.EncodeToString(hash.Sum(nil)) != artifact.Hash {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		_ = os.Remove(metaPath)
		finishErr(errors.New("整包哈希校验失败（内容与清单不符）"))
		return
	}
	_ = f.Close()
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		_ = os.Remove(metaPath)
		finishErr(fmt.Errorf("保存更新包失败: %w", err))
		return
	}
	_ = os.Remove(metaPath)
	// 清理下载目录中的其他旧包：每个平台只保留最新一个完整安装包（当前包与另一平台最新包）。
	cleanupUpdateDownloads(dir, finalName, job.Kind)
	elapsed := time.Since(started)
	s.upd.mu.Lock()
	if s.upd.task != nil {
		s.upd.task.State = "ready"
		s.upd.task.Kind = job.Kind
		s.upd.task.FileName = finalName
		s.upd.task.Done = artifact.Size
		s.upd.task.Percent = 100
		s.upd.task.BlocksDone = totalBlocks
		s.upd.task.Path = finalPath
		s.upd.task.FinishedAt = time.Now().UnixMilli()
		s.upd.task.SpeedBps = speedBps(artifact.Size, started)
	}
	s.upd.downloadBusy = false
	s.upd.mu.Unlock()
	peerIDs := make([]string, 0, len(job.Peers))
	for _, p := range job.Peers {
		peerIDs = append(peerIDs, p.ID)
	}
	s.recordDownload(UpdateDownloadRecord{
		Kind: job.Kind, Version: job.Version, FileName: finalName, Hash: artifact.Hash, Bytes: artifact.Size,
		DurationMs: elapsed.Milliseconds(), Peers: job.Peers, PeerIDs: peerIDs, Path: finalPath, Status: "ok",
	})
	s.cfg.Logf("[update] 已下载%s v%s（%.1f MB，%.1fs，%d 个提供节点）到 %s", kindLabel, job.Version, float64(artifact.Size)/(1<<20), elapsed.Seconds(), len(job.Peers), finalPath)
	if job.Kind == "android" {
		art := *artifact
		art.Parts = append([]UpdatePart(nil), artifact.Parts...)
		s.promoteDownloadedAndroid(&art, finalPath)
	} else {
		// 桌面版更新下载期间若发现了新版安卓共享包，等当前任务结束后继续后台静默处理。
		s.triggerSharedAndroidSyncNow()
	}
}

// cleanupUpdateDownloads 清理下载目录：保留 keepName（本次下载文件）、extraKeep 以及另一平台最新的一份完整安装包。
// 这样桌面版安装包和安卓 APK 可以各留最新一份，不会因为下载另一个平台的文件把已有包删掉。
func cleanupUpdateDownloads(dir, keepName, kind string, extraKeep ...string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	if keepName != "" {
		keep[keepName] = true
	}
	for _, n := range extraKeep {
		if n != "" {
			keep[n] = true
		}
	}
	oppSuffix := ".apk"
	if kind == "android" {
		oppSuffix = ".exe"
	}
	newestOpp := ""
	var newestMod time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if keep[name] {
			continue
		}
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, oppSuffix) && !strings.Contains(lower, ".part") {
			if info, ierr := e.Info(); ierr == nil && (newestOpp == "" || info.ModTime().After(newestMod)) {
				newestOpp = name
				newestMod = info.ModTime()
			}
		}
	}
	if newestOpp != "" {
		keep[newestOpp] = true
	}
	for _, e := range entries {
		if e.IsDir() || keep[e.Name()] {
			continue
		}
		// 正在续传的临时文件由调用方通过 extraKeep 显式保留；这里其余都是可删的旧包或残留。
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// packageVersionNumber 从安装包文件名里提取第一个版本号（如 0.1.102）。
// 仅用于清理历史安装包时比较新旧，格式不符返回空串（调用方会保守保留）。
func packageVersionNumber(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	for i := 0; i < len(base); i++ {
		if base[i] < '0' || base[i] > '9' {
			continue
		}
		// 版本号前必须是文件开头或非数字分隔符，避免取到 "amd64" 之类的数字。
		if i > 0 && (base[i-1] == 'v' || base[i-1] == '-' || base[i-1] == '_' || base[i-1] == ' ') {
			j := i
			dots := 0
			for j < len(base) && ((base[j] >= '0' && base[j] <= '9') || (base[j] == '.' && dots < 3)) {
				if base[j] == '.' {
					dots++
				}
				j++
			}
			v := strings.TrimRight(base[i:j], ".")
			if dots >= 1 && v != "" {
				return v
			}
		}
	}
	return ""
}

// cleanupPublishDir 清理 updates/publish 目录：桌面版 Setup 只保留当前（或更高）版本，安卓包只保留最新版本，
// 不触碰当前版本文件、本地清单已登记文件以及目录内的其他无关文件。
func (s *Service) cleanupPublishDir() {
	if s == nil {
		return
	}
	dir := filepath.Join(s.updateDir(), "publish")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	curVer := strings.TrimPrefix(strings.TrimSpace(s.cfg.Version), "v")
	keepNames := map[string]bool{}
	var androidKeepVer string
	s.upd.mu.Lock()
	if s.upd.local != nil {
		if v := strings.TrimPrefix(strings.TrimSpace(s.upd.local.Version), "v"); compareVersion(v, curVer) > 0 {
			curVer = v
		}
		if s.upd.local.FileName != "" {
			keepNames[filepath.Base(s.upd.local.FileName)] = true
		}
		if a := s.upd.local.Android; a != nil {
			if a.Version != "" {
				androidKeepVer = strings.TrimPrefix(strings.TrimSpace(a.Version), "v")
			}
			if a.FileName != "" {
				keepNames[filepath.Base(a.FileName)] = true
			}
		}
	}
	s.upd.mu.Unlock()

	// 先找出目录内最新的安卓版本（本地清单里的版本也参与比较）。
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if v := androidAPKVersion(e.Name()); v != "" && compareVersion(v, androidKeepVer) > 0 {
			androidKeepVer = v
		}
	}

	removed := 0
	var reclaimed int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if keepNames[name] {
			continue
		}
		lower := strings.ToLower(name)
		isSetup := strings.HasSuffix(lower, ".exe") && strings.Contains(lower, "musicnet") && isSetupPackage(name)
		isAndroid := androidAPKVersion(name) != ""
		if !isSetup && !isAndroid {
			continue
		}
		remove := false
		if isSetup {
			if ver := packageVersionNumber(name); ver != "" {
				// 只删除明确低于当前版本的旧安装包，更高版本/无法解析版本的文件保守保留。
				remove = curVer != "" && compareVersion(ver, curVer) < 0
			}
		} else {
			if ver := androidAPKVersion(name); ver != "" && androidKeepVer != "" {
				remove = compareVersion(ver, androidKeepVer) < 0
			}
		}
		if !remove {
			continue
		}
		if info, ierr := e.Info(); ierr == nil {
			reclaimed += info.Size()
		}
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			removed++
		}
	}
	if removed > 0 {
		s.cfg.Logf("[update] 已清理 %d 个历史安装包（释放 %.1f MB）", removed, float64(reclaimed)/(1<<20))
	}
}

func writeUpdateResumeMeta(path string, meta updateResumeMeta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readUpdateResumeMeta(path string) (updateResumeMeta, bool) {
	var meta updateResumeMeta
	raw, err := os.ReadFile(path)
	if err != nil {
		return meta, false
	}
	if json.Unmarshal(raw, &meta) != nil {
		return meta, false
	}
	return meta, true
}

// verifyUpdatePartial 扫描已有 .part 文件：逐块按清单哈希校验，只有校验通过的块才算可续传进度。
func verifyUpdatePartial(f *os.File, blocks []updateBlock) ([]bool, int64) {
	done := make([]bool, len(blocks))
	var doneBytes int64
	for i, b := range blocks {
		if b.length <= 0 {
			continue
		}
		buf := make([]byte, b.length)
		n, err := f.ReadAt(buf, b.offset)
		if (err != nil && err != io.EOF) || n != len(buf) {
			continue
		}
		sum := sha256.Sum256(buf)
		if hex.EncodeToString(sum[:]) == b.hash {
			done[i] = true
			doneBytes += int64(b.length)
		}
	}
	return done, doneBytes
}

func speedBps(done int64, started time.Time) int64 {
	sec := time.Since(started).Seconds()
	if sec < 0.2 || done <= 0 {
		return 0
	}
	return int64(float64(done) / sec)
}

func (s *Service) fetchUpdateBlock(peerID, hash string) ([]byte, error) {
	// 公网种子节点可能只有 1Mbps 带宽，多块并发时单块 RPC 超过默认 3 秒很常见；
	// 更新块单独使用更长超时并重试，避免慢速更新源在几十块后偶发超时导致整包失败。
	const blockTimeout = 6 * time.Second
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		resp, err := s.br.Call(peerID, &dht.RPC{Type: dht.TypeFindValue, Target: dht.StoreKey(chunk.ChunkKey(hash))}, blockTimeout)
		if err == nil {
			if resp == nil || len(resp.Value) == 0 {
				lastErr = errors.New("节点没有该块")
			} else {
				return resp.Value, nil
			}
		} else {
			lastErr = err
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt+1) * 250 * time.Millisecond)
		}
	}
	return nil, lastErr
}

func (s *Service) fetchUpdatePartManifest(peerID string, part UpdatePart) (*chunk.Manifest, error) {
	card := s.peerCard(peerID)
	if card == nil {
		return nil, errors.New("缺少节点见面卡")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, err
	}
	fetcher := fetchFn(s.fetchKeyFor(peerID, true))
	man, err := chunk.FetchManifest(fetcher, part.Hash)
	if err != nil {
		return nil, err
	}
	if man.Pub != peerID || man.FileID != part.Hash || man.Size != part.Size {
		return nil, errors.New("分段清单与更新清单不符")
	}
	if err := man.Verify(pub); err != nil {
		return nil, err
	}
	bs := man.ChunkSize
	if bs <= 0 {
		bs = chunk.ChunkSize
	}
	want := int((part.Size + int64(bs) - 1) / int64(bs))
	if want <= 0 || len(man.Chunks) != want {
		return nil, errors.New("分段清单块数量非法")
	}
	return man, nil
}

// ---------- 状态与记录 ----------

func (s *Service) UpdateStatus() UpdateStatus {
	st := UpdateStatus{Enabled: true, Seeding: s.Seeding()}
	if s == nil {
		st.Enabled = false
		st.Downloads = []UpdateDownloadRecord{}
		st.Serves = []UpdateServeRecord{}
		return st
	}
	st.CurrentVersion = s.cfg.Version
	s.upd.mu.Lock()
	if s.upd.local != nil {
		cp := *s.upd.local
		cp.Parts = append([]UpdatePart(nil), s.upd.local.Parts...)
		if s.upd.local.Android != nil {
			ac := *s.upd.local.Android
			ac.Parts = append([]UpdatePart(nil), s.upd.local.Android.Parts...)
			ac.Path = ""
			cp.Android = &ac
		}
		cp.Path = ""
		st.Local = &cp
	}
	st.Publishing = s.upd.publishing
	st.PublishDone = s.upd.pubDone
	st.PublishTotal = s.upd.pubTotal
	st.PublishError = s.upd.pubErr
	st.Checking = s.upd.checking
	st.CheckedAt = s.upd.checkedAt
	st.CheckError = s.upd.checkErr
	if s.upd.available != nil {
		cp := *s.upd.available
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.available.Peers...)
		st.Available = &cp
	}
	if s.upd.androidAvailable != nil {
		cp := *s.upd.androidAvailable
		cp.Parts = append([]UpdatePart(nil), s.upd.androidAvailable.Parts...)
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.androidAvailable.Peers...)
		cp.Path = ""
		st.AndroidAvailable = &cp
	}
	if s.upd.task != nil {
		cp := *s.upd.task
		cp.Peers = append([]UpdatePeerInfo(nil), s.upd.task.Peers...)
		st.Task = &cp
	}
	s.upd.mu.Unlock()
	st.Downloads, st.Serves = s.updateHistorySnapshot()
	return st
}

func (s *Service) updateHistorySnapshot() ([]UpdateDownloadRecord, []UpdateServeRecord) {
	s.updHistMu.Lock()
	defer s.updHistMu.Unlock()
	dl := append([]UpdateDownloadRecord(nil), s.updHist.Downloads...)
	for i := range dl {
		dl[i].Peers = append([]UpdatePeerInfo(nil), dl[i].Peers...)
		dl[i].PeerIDs = append([]string(nil), dl[i].PeerIDs...)
	}
	sv := filterUpdateServes(append([]UpdateServeRecord(nil), s.updHist.Serves...))
	if dl == nil {
		dl = []UpdateDownloadRecord{}
	}
	if sv == nil {
		sv = []UpdateServeRecord{}
	}
	return dl, sv
}

func (s *Service) recordDownload(rec UpdateDownloadRecord) {
	if s == nil {
		return
	}
	now := time.Now().UnixMilli()
	if rec.At == 0 {
		rec.At = now
	}
	s.updHistMu.Lock()
	s.updHist.NextID++
	rec.ID = s.updHist.NextID
	s.updHist.Downloads = append([]UpdateDownloadRecord{rec}, s.updHist.Downloads...)
	if len(s.updHist.Downloads) > maxUpdateHistory {
		s.updHist.Downloads = s.updHist.Downloads[:maxUpdateHistory]
	}
	s.saveUpdateHistoryLocked()
	s.updHistMu.Unlock()
}

func (s *Service) loadUpdateHistory() {
	s.updHistMu.Lock()
	defer s.updHistMu.Unlock()
	s.updHist = updateHistoryFile{Version: updateHistoryVersion, Downloads: []UpdateDownloadRecord{}, Serves: []UpdateServeRecord{}}
	data, err := os.ReadFile(s.updHistPath)
	if err != nil {
		return
	}
	var f updateHistoryFile
	if json.Unmarshal(data, &f) != nil {
		return
	}
	if f.Downloads == nil {
		f.Downloads = []UpdateDownloadRecord{}
	}
	if f.Serves == nil {
		f.Serves = []UpdateServeRecord{}
	}
	// 旧版本会把其他节点检查更新时读取 update.json 清单的流量也记成“本机提供记录”
	// （只有 1~2 块、几百字节），这里顺手清理掉这类历史噪声记录。
	f.Serves = filterUpdateServes(f.Serves)
	f.Version = updateHistoryVersion
	s.updHist = f
}

// filterUpdateServes 过滤旧版本误记的版本清单查询记录；真实更新包分块每条都 >= 32KB。
func filterUpdateServes(in []UpdateServeRecord) []UpdateServeRecord {
	out := make([]UpdateServeRecord, 0, len(in))
	for _, r := range in {
		if r.Blocks <= 2 && r.Bytes < 4096 {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (s *Service) saveUpdateHistoryLocked() {
	if s.updHistPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.updHistPath), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(s.updHist, "", "  ")
	if err != nil {
		return
	}
	tmp := s.updHistPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.updHistPath)
}

// noteUpdateServed 累计其他节点从本机拉取更新包的流量，空闲 2.5 秒后落一条记录。
func (s *Service) noteUpdateServed(fromID string, target updateServeTarget, bytes int64) {
	if s == nil || fromID == "" || bytes <= 0 {
		return
	}
	now := time.Now().UnixMilli()
	key := fromID + "|" + target.Version
	peerName := s.peerDisplayName(fromID)
	s.updHistMu.Lock()
	p := s.updPendingServes[key]
	if p == nil {
		p = &pendingUpdateServe{rec: UpdateServeRecord{
			At: now, PeerID: fromID, PeerName: peerName, Version: target.Version,
		}}
		s.updPendingServes[key] = p
	}
	if p.rec.PeerName == "" && peerName != "" {
		p.rec.PeerName = peerName
	}
	p.rec.Bytes += bytes
	p.rec.Blocks++
	p.rec.At = now
	p.lastAt = now
	if s.updHistTimer != nil {
		s.updHistTimer.Stop()
	}
	s.updHistTimer = time.AfterFunc(2500*time.Millisecond, s.flushUpdateServes)
	s.updHistMu.Unlock()
}

func (s *Service) flushUpdateServes() {
	s.updHistMu.Lock()
	defer s.updHistMu.Unlock()
	if len(s.updPendingServes) == 0 {
		return
	}
	keys := make([]string, 0, len(s.updPendingServes))
	for k := range s.updPendingServes {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if s.updPendingServes[keys[j]].rec.At < s.updPendingServes[keys[i]].rec.At {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, k := range keys {
		rec := s.updPendingServes[k].rec
		if rec.Bytes <= 0 {
			continue
		}
		s.updHist.NextID++
		rec.ID = s.updHist.NextID
		s.updHist.Serves = append([]UpdateServeRecord{rec}, s.updHist.Serves...)
	}
	s.updPendingServes = map[string]*pendingUpdateServe{}
	if len(s.updHist.Serves) > maxUpdateHistory {
		s.updHist.Serves = s.updHist.Serves[:maxUpdateHistory]
	}
	s.saveUpdateHistoryLocked()
}
