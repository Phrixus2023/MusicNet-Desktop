//go:build !desktop

package main

import (
	"fmt"

	"musicnet/internal/core"
)

const desktopShellAvailable = false

func runDesktop(app *core.App) error {
	_ = app
	return fmt.Errorf("当前构建未包含内嵌 WebView 桌面壳；请使用 -tags desktop 重新构建，或直接使用默认的浏览器模式")
}
