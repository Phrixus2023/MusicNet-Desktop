//go:build windows

package main

import (
	"encoding/json"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

func findChromiumBrowser() string {
	var candidates []string
	if pf := os.Getenv("ProgramFiles(x86)"); pf != "" {
		candidates = append(candidates,
			filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		)
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates,
			filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates,
			filepath.Join(local, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(local, "Microsoft", "Edge", "Application", "msedge.exe"),
		)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func openDefaultBrowser(rawURL string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// splitWindowsCommandLine 按 Windows 命令行引号规则拆分可执行文件和参数。
// 只用于解析浏览器写入卸载表的标准 UninstallString。
func splitWindowsCommandLine(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	started := false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
			started = true
		case (r == ' ' || r == '\t') && !inQuote:
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out
}

// findInstalledPwa 查找已安装的 MusicNet PWA。
// 旧版 Edge/Chrome 会在当前用户的卸载表写入
//
//	"<browser>_proxy.exe" --profile-directory=Default --uninstall-app-id=<id>
//
// 把卸载参数换成 --app-id 即可按浏览器原生方式唤起已安装的独立应用窗口。
func findInstalledPwa(rawURL string) (string, []string, bool) {
	if exe, args, ok := findInstalledPwaFromUninstall(); ok {
		return exe, args, true
	}
	return findInstalledPwaFromProfile(rawURL)
}

func findInstalledPwaFromUninstall() (string, []string, bool) {
	const uninstallRoot = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	root, err := registry.OpenKey(registry.CURRENT_USER, uninstallRoot, registry.READ)
	if err != nil {
		return "", nil, false
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return "", nil, false
	}
	for _, name := range names {
		key, err := registry.OpenKey(registry.CURRENT_USER, uninstallRoot+`\`+name, registry.READ)
		if err != nil {
			continue
		}
		displayName, _, _ := key.GetStringValue("DisplayName")
		uninstall, _, _ := key.GetStringValue("UninstallString")
		key.Close()
		if !strings.Contains(strings.ToLower(displayName), "musicnet") {
			continue
		}
		if !strings.Contains(uninstall, "--uninstall-app-id") {
			continue
		}
		parts := splitWindowsCommandLine(uninstall)
		if len(parts) < 2 {
			continue
		}
		exe := parts[0]
		if st, err := os.Stat(exe); err != nil || st.IsDir() {
			continue
		}
		args := make([]string, 0, len(parts)-1)
		found := false
		for i := 1; i < len(parts); i++ {
			arg := parts[i]
			if strings.HasPrefix(arg, "--uninstall-app-id=") {
				args = append(args, "--app-id="+strings.TrimPrefix(arg, "--uninstall-app-id="))
				found = true
			} else if arg == "--uninstall-app-id" && i+1 < len(parts) {
				args = append(args, "--app-id="+parts[i+1])
				i++
				found = true
			} else {
				args = append(args, arg)
			}
		}
		if found {
			return exe, args, true
		}
	}
	return "", nil, false
}

// findInstalledPwaFromProfile 兼容新版 Edge 147+：PWA 不再写入 HKCU 卸载表，
// 而是记录在浏览器默认配置的 Preferences（web_apps.daily_metrics 标明站点已安装，
// browser.app_window_placement 记录 _crx__<app-id>）以及 Web Applications 图标目录中。
func findInstalledPwaFromProfile(rawURL string) (string, []string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", nil, false
	}
	origin := u.Scheme + "://" + u.Host
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", nil, false
	}
	type browserProfile struct {
		userData   string
		proxyNames []string
		roots      []string
	}
	profiles := []browserProfile{
		{
			userData:   filepath.Join(local, "Microsoft", "Edge", "User Data"),
			proxyNames: []string{"msedge_proxy.exe"},
			roots: []string{
				filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application"),
				filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application"),
			},
		},
		{
			userData:   filepath.Join(local, "Google", "Chrome", "User Data"),
			proxyNames: []string{"chrome_proxy.exe", "chrome.exe"},
			roots: []string{
				filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application"),
				filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application"),
				filepath.Join(local, "Google", "Chrome", "Application"),
			},
		},
	}
	for _, bp := range profiles {
		profileDirs := []string{}
		if entries, err := os.ReadDir(bp.userData); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				dir := e.Name()
				if dir == "System Profile" || dir == "Guest Profile" {
					continue
				}
				if _, err := os.Stat(filepath.Join(bp.userData, dir, "Preferences")); err == nil {
					profileDirs = append(profileDirs, dir)
				}
			}
		}
		if len(profileDirs) == 0 {
			profileDirs = append(profileDirs, "Default")
		}
		// Default 优先，其次扫描其它已登录/多配置文件的 PWA。
		sort.SliceStable(profileDirs, func(i, j int) bool {
			if profileDirs[i] == "Default" {
				return true
			}
			if profileDirs[j] == "Default" {
				return false
			}
			return profileDirs[i] < profileDirs[j]
		})
		for _, profileDir := range profileDirs {
			prefsPath := filepath.Join(bp.userData, profileDir, "Preferences")
			raw, err := os.ReadFile(prefsPath)
			if err != nil {
				continue
			}
			var prefs struct {
				WebApps struct {
					DailyMetrics map[string]struct {
						Installed bool `json:"installed"`
					} `json:"daily_metrics"`
				} `json:"web_apps"`
				Browser struct {
					AppWindowPlacement map[string]json.RawMessage `json:"app_window_placement"`
				} `json:"browser"`
			}
			if err := json.Unmarshal(raw, &prefs); err != nil {
				continue
			}
			installed := false
			for k, m := range prefs.WebApps.DailyMetrics {
				norm := strings.TrimRight(k, "/")
				if m.Installed && (norm == origin || strings.HasPrefix(norm, origin+"/")) {
					installed = true
					break
				}
			}
			if !installed {
				continue
			}
			resRoot := filepath.Join(bp.userData, profileDir, "Web Applications", "Manifest Resources")
			var ids []string
			for k := range prefs.Browser.AppWindowPlacement {
				if strings.HasPrefix(k, "_crx__") {
					id := strings.TrimPrefix(k, "_crx__")
					if st, err := os.Stat(filepath.Join(resRoot, id)); err == nil && st.IsDir() {
						ids = append(ids, id)
					}
				}
			}
			if len(ids) == 0 {
				continue
			}
			// 多个已安装 PWA 时，优先取最近使用过（图标目录更新时间最新）的那个。
			sort.Slice(ids, func(i, j int) bool {
				si, _ := os.Stat(filepath.Join(resRoot, ids[i]))
				sj, _ := os.Stat(filepath.Join(resRoot, ids[j]))
				if si == nil || sj == nil {
					return ids[i] < ids[j]
				}
				return si.ModTime().After(sj.ModTime())
			})
			for _, root := range bp.roots {
				for _, name := range bp.proxyNames {
					exe := filepath.Join(root, name)
					if st, err := os.Stat(exe); err == nil && !st.IsDir() {
						return exe, []string{"--profile-directory=" + profileDir, "--app-id=" + ids[0]}, true
					}
				}
			}
		}
	}
	return "", nil, false
}

func launchInstalledPwa(rawURL string) bool {
	exe, args, ok := findInstalledPwa(rawURL)
	if !ok {
		return false
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		log.Printf("[browser] 启动已安装的桌面应用失败（%s）：%v", exe, err)
		return false
	}
	return true
}

// openInstallGuideWindow 用普通 Chromium 浏览器窗口打开安装引导页，
// 只有普通窗口才会触发 beforeinstallprompt，从而让用户一键安装 PWA。
func openInstallGuideWindow(rawURL string) error {
	if browser := findChromiumBrowser(); browser != "" {
		cmd := exec.Command(browser, "--new-window", rawURL)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err == nil {
			return nil
		}
	}
	return openDefaultBrowser(rawURL)
}

// openBrowserWindow 用系统浏览器展示界面：
//   - auto：优先唤起已安装的 PWA 独立窗口；尚未安装时先用 Chrome/Edge 的
//     --app 独立窗口直接展示，避免桌面快捷方式一打开就是带地址栏/标签页的浏览器。
//     临时独立窗口内可通过“安装桌面应用”再打开普通浏览器窗口完成 PWA 安装。
//   - app：直接用 Chrome/Edge 的 --app 应用窗口。
//   - tab：强制默认浏览器标签页。
func openBrowserWindow(rawURL, mode string) error {
	if mode != "tab" {
		if launchInstalledPwa(rawURL) {
			return nil
		}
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
