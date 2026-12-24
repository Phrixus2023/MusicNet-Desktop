//go:build windows

package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RunUpdateHelper 在程序最早期被调用：如果当前进程是由更新调度器拉起的
// `musicnet.exe -apply-update <pid> <src> <dst> <version> <log>` 助手进程，
// 则执行“等旧进程退出 → 静默运行 Setup → 校验替换 → 重启新版本”并返回 true。
//
// 助手进程复用主程序 exe，因此不依赖 PowerShell；安装器通过 /PID=<旧 pid>
// 只结束旧实例，不会误杀仍在等待安装完成的助手进程。
func RunUpdateHelper(args []string) bool {
	if len(args) < 7 || args[1] != "-apply-update" {
		return false
	}
	pid, err := strconv.Atoi(args[2])
	if err != nil {
		pid = 0
	}
	runApplyUpdate(pid, args[3], args[4], args[5], args[6])
	return true
}

func runApplyUpdate(pid int, src, dst, version, logPath string) {
	logInstallf(logPath, "helper start: version=%s pid=%d src=%s dst=%s", version, pid, src, dst)
	if pid > 0 {
		if !waitForProcessExit(pid, 15*time.Minute) {
			logInstallf(logPath, "WARN wait for pid %d timed out; continue", pid)
		}
	}
	time.Sleep(700 * time.Millisecond)

	if st, err := os.Stat(src); err != nil || st.IsDir() || st.Size() <= 0 {
		logInstallf(logPath, "ERROR installer not found: %s (%v)", src, err)
		startInstalledApp(dst, logPath)
		return
	}
	installDir := filepath.Dir(dst)
	beforeHash, _ := fileHash(dst)
	logInstallf(logPath, "old exe hash=%s", shortHash(beforeHash))

	ok := false
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		logInstallf(logPath, "installer attempt %d: %s /S /PID=%d /D=%s", attempt, src, pid, installDir)
		lastErr = runSetupSilent(src, pid, installDir, 8*time.Minute)
		if lastErr != nil {
			logInstallf(logPath, "installer attempt %d error: %v", attempt, lastErr)
		}
		time.Sleep(700 * time.Millisecond)
		afterHash, herr := fileHash(dst)
		logInstallf(logPath, "after attempt %d: dst hash=%s err=%v", attempt, shortHash(afterHash), herr)
		if herr == nil && afterHash != "" && afterHash != beforeHash {
			ok = true
			break
		}
		time.Sleep(700 * time.Millisecond)
	}
	if ok {
		logInstallf(logPath, "install ok: %s replaced with version %s", dst, version)
	} else {
		logInstallf(logPath, "ERROR install did not replace %s (lastErr=%v); restarting current version", dst, lastErr)
	}
	startInstalledApp(dst, logPath)
}

func runSetupSilent(src string, oldPID int, installDir string, timeout time.Duration) error {
	installDir = strings.TrimRight(installDir, `\/`)
	// NSIS 的 /D= 必须是最后一个参数，且路径本身不能带引号；这里手工拼原始命令行。
	raw := quoteWinArg(src) + " /S"
	if oldPID > 0 {
		raw += " /PID=" + strconv.Itoa(oldPID)
	}
	raw += " /D=" + installDir

	cmd := exec.Command(src)
	cmd.Args = []string{src, "/S"}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:    raw,
		HideWindow: true,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		return errors.New("安装器运行超时")
	}
}

func startInstalledApp(dst, logPath string) {
	if st, err := os.Stat(dst); err != nil || st.IsDir() {
		logInstallf(logPath, "ERROR cannot restart %s: %v", dst, err)
		return
	}
	cmd := exec.Command(dst)
	cmd.Dir = filepath.Dir(dst)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    false,
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	}
	if err := cmd.Start(); err != nil {
		logInstallf(logPath, "ERROR restart %s failed: %v", dst, err)
		return
	}
	logInstallf(logPath, "restarted %s pid=%d", dst, cmd.Process.Pid)
	go func() { _ = cmd.Wait() }()
}

func waitForProcessExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !processAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

func fileHash(path string) (string, error) {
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

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	if h == "" {
		return "(none)"
	}
	return h
}

func logInstallf(path, format string, args ...interface{}) {
	if strings.TrimSpace(path) == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	line := fmt.Sprintf("%s [helper] %s\n", time.Now().Format("2006-01-02 15:04:05.000"), fmt.Sprintf(format, args...))
	_, _ = f.WriteString(line)
}

// quoteWinArg 按 Windows 命令行规则为一个参数加引号，供原始命令行拼接使用。
func quoteWinArg(s string) string {
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	bs := 0
	for _, r := range s {
		if r == '\\' {
			bs++
			continue
		}
		if r == '"' {
			b.WriteString(strings.Repeat(`\`, bs*2+1))
			b.WriteByte('"')
			bs = 0
			continue
		}
		if bs > 0 {
			b.WriteString(strings.Repeat(`\`, bs))
			bs = 0
		}
		b.WriteRune(r)
	}
	if bs > 0 {
		b.WriteString(strings.Repeat(`\`, bs*2))
	}
	b.WriteByte('"')
	return b.String()
}
