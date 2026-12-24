//go:build !windows

package p2p

// RunUpdateHelper 仅在 Windows 上提供更新助手模式；其他平台直接返回 false。
func RunUpdateHelper(args []string) bool { return false }
