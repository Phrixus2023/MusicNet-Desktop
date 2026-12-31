package hostcore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	buildMu   sync.Mutex
	builtBin  string
	buildErr  error
	buildOnce sync.Once

	hostErrMu   sync.Mutex
	hostLastErr string
)

// LastHostError 返回最近一次宿主拉起/探测失败的诊断信息；成功启动后清空。
// 供健康诊断面板显示，避免用户只能看到 P2P 离线却不知道宿主侧车为何没起来。
func LastHostError() string {
	hostErrMu.Lock()
	defer hostErrMu.Unlock()
	return hostLastErr
}

func setHostError(msg string) {
	hostErrMu.Lock()
	hostLastErr = msg
	hostErrMu.Unlock()
}

func tailFile(path string, max int) string {
	b, e := os.ReadFile(path)
	if e != nil || len(b) == 0 {
		return ""
	}
	start := len(b) - max
	if start < 0 {
		start = 0
	}
	return strings.TrimSpace(string(b[start:]))
}

// EnsureLocal 确保 runtimePath 指向一个活着的统一 Yao-Core 宿主。
// 若已有活宿主直接复用；否则在 homeDir 拉起 `yaod apphost` 侧车进程
// （带共享 DHT 桥，不启用 apphost 自带 mDNS，避免与应用的 mDNS 通告抢包），
// 写 runtime.json 后返回客户端。ctx 取消时只停止租约保活，不强制杀宿主
// （app-host 会在托管方失联 30s 后自动退出）。
func EnsureLocal(ctx context.Context, runtimePath, homeDir, name string) (*Client, error) {
	return EnsureLocalPort(ctx, runtimePath, homeDir, name, 0)
}

// EnsureLocalPort 同 EnsureLocal，可指定期望的 UDP 监听端口（0=随机）。
// 先尝试指定端口；若宿主在该端口启动失败，退回随机端口再试一次。
func EnsureLocalPort(ctx context.Context, runtimePath, homeDir, name string, udpPort int) (*Client, error) {
	if c, err := probeRuntime(ctx, runtimePath); err == nil {
		// 复用已有宿主（典型场景：应用自动更新后，新进程接管旧进程拉起的侧车）。
		// 旧进程退出后它的保活协程也随之消失，新进程必须接手 ping 租约，
		// 否则宿主会因 30s 内没有续租而自动退出（0.1.107 公网发现失败即此原因）。
		startLeaseKeepAlive(c)
		setHostError("")
		return c, nil
	}
	// 最多尝试两次：首次若侧车进程在启动窗口内提前退出（端口冲突等），清理 runtime 后重试一次；
	// 指定端口连续失败时再退回随机端口一次。
	ports := []int{udpPort, udpPort}
	if udpPort != 0 {
		ports = append(ports, 0)
	}
	var lastErr error
	for _, port := range ports {
		c, err := launchLocalAttempt(ctx, runtimePath, homeDir, name, port)
		if err == nil {
			setHostError("")
			return c, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		time.Sleep(180 * time.Millisecond)
	}
	setHostError(lastErr.Error())
	return nil, lastErr
}

func launchLocalAttempt(ctx context.Context, runtimePath, homeDir, name string, udpPort int) (*Client, error) {
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建宿主目录失败: %w", err)
	}
	bin, err := resolveYaodBinary()
	if err != nil {
		return nil, err
	}
	logPath := filepath.Join(homeDir, "launch.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		lf = nil
	}
	args := []string{
		"apphost",
		"-home", homeDir,
		"-http", "127.0.0.1:0",
		"-port", fmt.Sprintf("%d", udpPort),
		"-lan=false",
		"-role", "app",
	}
	if strings.TrimSpace(name) != "" {
		args = append(args, "-name", name)
	}
	cmd := exec.Command(bin, args...)
	if lf != nil {
		cmd.Stdout = lf
		cmd.Stderr = lf
		defer lf.Close()
	}
	detachProcess(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("拉起 yaod apphost 失败: %w", err)
	}
	exitCh := make(chan error, 1)
	go func() { exitCh <- cmd.Wait() }()

	deadline := time.Now().Add(35 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select {
		case werr := <-exitCh:
			tail := tailFile(logPath, 800)
			if tail != "" {
				return nil, fmt.Errorf("yaod apphost 提前退出（%v）; 日志: %s", werr, tail)
			}
			return nil, fmt.Errorf("yaod apphost 提前退出（%v）", werr)
		default:
		}
		c, err := probeRuntime(ctx, runtimePath)
		if err == nil {
			c.LaunchedPID = cmd.Process.Pid
			startLeaseKeepAlive(c)
			return c, nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	tail := tailFile(logPath, 800)
	if tail != "" {
		return nil, fmt.Errorf("等待统一宿主启动超时: %v; 日志: %s", lastErr, tail)
	}
	return nil, fmt.Errorf("等待统一宿主启动超时: %v", lastErr)
}

// StopSidecar 终止由 EnsureLocal 拉起的侧车宿主（复用的外部宿主不会被动）。
func (c *Client) StopSidecar() {
	if c == nil || c.LaunchedPID <= 0 {
		return
	}
	if p, err := os.FindProcess(c.LaunchedPID); err == nil {
		_ = p.Kill()
	}
}

func startLeaseKeepAlive(c *Client) {
	go func() {
		fails := 0
		client := &http.Client{Timeout: 1500 * time.Millisecond}
		for {
			req, _ := http.NewRequest(http.MethodPost, c.URL("/api/host/v1/ping"), nil)
			if req != nil {
				resp, err := client.Do(req)
				if err == nil {
					resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						fails = 0
					}
				} else {
					fails++
				}
			}
			if fails >= 3 {
				return
			}
			time.Sleep(10 * time.Second)
		}
	}()
}

func resolveYaodBinary() (string, error) {
	if p := strings.TrimSpace(os.Getenv("YAO_BIN")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
		abs, _ := filepath.Abs(p)
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs, nil
		}
		return "", fmt.Errorf("YAO_BIN 指向的文件不存在: %s", p)
	}
	if p := bundledYaodPath(); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("yaod"); err == nil {
		return p, nil
	}
	buildOnce.Do(func() {
		buildMu.Lock()
		defer buildMu.Unlock()
		dir := findYaoCoreDir()
		if dir == "" {
			buildErr = errors.New("未找到 yaod 可执行文件（可设置 YAO_BIN 或 YAO_CORE_DIR）")
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		out := filepath.Join(os.TempDir(), fmt.Sprintf("musicnet-yaod-%d%s", os.Getpid(), ext))
		cmd := exec.Command("go", "build", "-o", out, "./cmd/yaod")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("构建 yaod 失败: %v: %s", err, strings.TrimSpace(string(b)))
			return
		}
		builtBin = out
	})
	if buildErr != nil {
		return "", buildErr
	}
	return builtBin, nil
}

// bundledYaodPath 查找与 musicnet 可执行文件放在同一目录的 yaod（安装包/便携包自带）。
func bundledYaodPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	dir := filepath.Dir(exe)
	name := "yaod"
	if runtime.GOOS == "windows" {
		name = "yaod.exe"
	}
	for _, cand := range []string{filepath.Join(dir, name), filepath.Join(dir, "resources", name)} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

func findYaoCoreDir() string {
	if p := strings.TrimSpace(os.Getenv("YAO_CORE_DIR")); p != "" {
		if looksLikeYaoCore(p) {
			return p
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	dir := wd
	for i := 0; i < 8; i++ {
		cand := filepath.Join(dir, "Yao-Core")
		if looksLikeYaoCore(cand) {
			return cand
		}
		cand2 := filepath.Join(filepath.Dir(dir), "Yao-Core")
		if looksLikeYaoCore(cand2) {
			return cand2
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func looksLikeYaoCore(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "cmd", "yaod")); err != nil {
		return false
	}
	return true
}
