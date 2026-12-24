//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func findChromiumBrowser() string {
	var candidates []string
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		for _, base := range []string{"/Applications", filepath.Join(home, "Applications")} {
			candidates = append(candidates,
				filepath.Join(base, "Google Chrome.app", "Contents", "MacOS", "Google Chrome"),
				filepath.Join(base, "Microsoft Edge.app", "Contents", "MacOS", "Microsoft Edge"),
				filepath.Join(base, "Chromium.app", "Contents", "MacOS", "Chromium"),
			)
		}
	} else {
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func openDefaultBrowser(rawURL string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", rawURL)
	} else {
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

func openInstallGuideWindow(rawURL string) error {
	if browser := findChromiumBrowser(); browser != "" {
		cmd := exec.Command(browser, "--new-window", rawURL)
		if err := cmd.Start(); err == nil {
			return nil
		}
	}
	return openDefaultBrowser(rawURL)
}

// openBrowserWindow 用系统浏览器展示界面：auto 优先用 Chrome/Chromium 的 --app
// 独立窗口，app 强制 --app，tab 强制默认浏览器。
func openBrowserWindow(rawURL, mode string) error {
	if mode != "tab" {
		if browser := findChromiumBrowser(); browser != "" {
			if mode == "app" {
				cmd := exec.Command(browser, "--app="+rawURL, "--window-size=1240,800")
				if err := cmd.Start(); err == nil {
					return nil
				}
			} else {
				appURL := withQueryParam(rawURL, "launch", "app")
				cmd := exec.Command(browser, "--app="+appURL, "--window-size=1240,800")
				if err := cmd.Start(); err == nil {
					return nil
				}
			}
		}
	}
	return openDefaultBrowser(rawURL)
}
