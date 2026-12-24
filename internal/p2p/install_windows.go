//go:build windows

package p2p

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// scheduleRunInstallerOnExit 启动一个独立的更新助手进程：
// 旧实例退出后由助手直接运行 Setup 安装包，校验目标程序确实被替换后再拉起新版本。
// 助手复用当前程序 exe 的 -apply-update 模式，不依赖 PowerShell / 脚本执行策略，
// 避免旧版隐藏脚本被安全策略拦截后“提示已准备安装但实际什么都没发生”。
func scheduleRunInstallerOnExit(pid int, src, dst, version, logPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	// 助手必须运行在安装目录之外的临时副本上：它负责运行安装包，
	// 如果助手本身占用着被覆盖的 musicnet.exe，安装器将无法删除/写入旧文件。
	// 固定文件名便于下次更新直接覆盖，不在 %TEMP% 里不断堆积旧副本。
	helperPath := filepath.Join(os.TempDir(), "MusicNetUpdateHelper.exe")
	data, err := os.ReadFile(exe)
	if err != nil {
		return fmt.Errorf("读取当前程序失败: %w", err)
	}
	if werr := os.WriteFile(helperPath, data, 0o700); werr != nil {
		helperPath = filepath.Join(os.TempDir(), fmt.Sprintf("MusicNetUpdateHelper-%d.exe", time.Now().UnixNano()))
		if werr2 := os.WriteFile(helperPath, data, 0o700); werr2 != nil {
			return fmt.Errorf("准备更新助手失败: %w", werr2)
		}
	}
	cmd := exec.Command(helperPath, "-apply-update", strconv.Itoa(pid), src, dst, version, logPath)
	// 脱离父进程与父控制台；旧实例退出后助手继续运行。
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(helperPath)
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// scheduleReplaceOnExit 在旧进程退出后替换当前 exe 并重新启动新版本。
// 替换由独立的隐藏 PowerShell 进程完成，避免 Windows 上运行中的 exe 被占用。
func scheduleReplaceOnExit(pid int, src, dst string) error {
	scriptPath := filepath.Join(os.TempDir(), fmt.Sprintf("musicnet-update-%d-%d.ps1", pid, time.Now().UnixNano()))
	script := fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
$waitPid = %d
for ($i = 0; $i -lt 1440; $i++) {
  if (-not (Get-Process -Id $waitPid -ErrorAction SilentlyContinue)) { break }
  Start-Sleep -Milliseconds 500
}
Start-Sleep -Milliseconds 800
$dst = %s
$src = %s
for ($i = 0; $i -lt 20; $i++) {
  try { Copy-Item -LiteralPath $src -Destination $dst -Force -ErrorAction Stop; break } catch { Start-Sleep -Milliseconds 500 }
}
if (Test-Path -LiteralPath $dst) { Start-Process -FilePath $dst }
Remove-Item -LiteralPath $PSCommandPath -Force
`, pid, psQuote(dst), psQuote(src))
	content := append([]byte{0xEF, 0xBB, 0xBF}, []byte(script)...)
	if err := os.WriteFile(scriptPath, content, 0o600); err != nil {
		return err
	}
	shell := "powershell.exe"
	if _, err := exec.LookPath(shell); err != nil {
		shell = "pwsh.exe"
	}
	cmd := exec.Command(shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
