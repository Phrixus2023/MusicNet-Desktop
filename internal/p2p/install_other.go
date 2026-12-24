//go:build !windows

package p2p

import "errors"

func scheduleReplaceOnExit(pid int, src, dst string) error {
	return errors.New("当前平台暂不支持自动替换程序，请手动运行更新包")
}

func scheduleRunInstallerOnExit(pid int, src, dst, version, logPath string) error {
	return errors.New("当前平台暂不支持自动安装更新包，请手动运行安装包")
}
