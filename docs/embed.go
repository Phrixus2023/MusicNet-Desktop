package docs

import _ "embed"

// HelpMD 是随程序内置的使用帮助文件（docs/HELP.md）。
//
//go:embed HELP.md
var HelpMD string

// ChangelogMD 是随程序内置的版本更新日志（docs/RELEASE_NOTES.md）。
//
//go:embed RELEASE_NOTES.md
var ChangelogMD string
