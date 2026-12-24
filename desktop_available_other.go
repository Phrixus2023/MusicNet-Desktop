//go:build !windows

package main

func desktopShellUsable() bool {
	return desktopShellAvailable
}
