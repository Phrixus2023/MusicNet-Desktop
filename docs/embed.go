package docs

import _ "embed"

// HelpMD 是随程序内置的使用帮助文件（docs/HELP.md）。
//
//go:embed HELP.md
var HelpMD string
