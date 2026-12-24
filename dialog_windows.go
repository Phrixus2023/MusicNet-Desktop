//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const folderPickerScript = `
Add-Type -AssemblyName System.Windows.Forms
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = $env:MUSICNET_DLG_TITLE
$d.UseDescriptionForTitle = $true
$cur = $env:MUSICNET_DLG_CUR
if ($cur -and (Test-Path -LiteralPath $cur -PathType Container)) { $d.SelectedPath = $cur }
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.StartPosition = 'CenterScreen'
$owner.Size = New-Object System.Drawing.Size(1, 1)
$owner.ShowInTaskbar = $false
$owner.Opacity = 0
if ($d.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }
$owner.Dispose()
`

// chooseNativeFolder 在 Windows 上通过系统 FolderBrowserDialog 选择文件夹。
// 由本地 Go 服务代为弹窗，浏览器前端通过 /api/browser/folder 获取绝对路径。
func chooseNativeFolder(title, current string) (string, error) {
	if title == "" {
		title = "选择文件夹"
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-NonInteractive", "-Command", folderPickerScript)
	cmd.Env = append(os.Environ(),
		"MUSICNET_DLG_TITLE="+title,
		"MUSICNET_DLG_CUR="+current,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			if stderr := strings.TrimSpace(string(ee.Stderr)); stderr != "" {
				return "", fmt.Errorf("%v: %s", err, stderr)
			}
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
