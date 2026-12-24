//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

func chooseNativeFolder(title, current string) (string, error) {
	if title == "" {
		title = "选择文件夹"
	}
	if runtime.GOOS == "darwin" {
		escaped := strings.ReplaceAll(strings.ReplaceAll(title, `\`, `\\`), `"`, `\"`)
		script := fmt.Sprintf(`POSIX path of (choose folder with prompt "%s")`, escaped)
		out, err := exec.Command("osascript", "-e", script).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", nil // 用户取消
			}
			return "", err
		}
		p := strings.TrimSpace(string(out))
		if len(p) > 1 {
			p = strings.TrimSuffix(p, "/")
		}
		return p, nil
	}

	if zenity, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--directory", "--title=" + title}
		if current != "" {
			args = append(args, "--filename="+strings.TrimSuffix(current, "/")+"/")
		}
		out, err := exec.Command(zenity, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", nil // 用户取消
			}
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		args := []string{"--getexistingdirectory", current, "--title", title}
		out, err := exec.Command(kdialog, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", nil
			}
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", fmt.Errorf("未找到可用的系统文件夹选择器（需要 zenity 或 kdialog）")
}
