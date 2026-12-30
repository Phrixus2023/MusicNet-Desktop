package p2p

import (
	"os"

	yaoidentity "musicnet/internal/hostcore/yaoidentity"
)

// EnsureIdentity 返回该目录所属节点的统一 Yao-Core 宿主身份。
// 身份不再落盘在 MusicNet 目录：优先复用 YAO_RUNTIME 指定的设备统一宿主，
// 否则在 dir/yaohost 拉起/复用 yaod apphost 侧车（身份由宿主维护）。
func EnsureIdentity(dir string) (*yaoidentity.Identity, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return yaoidentity.EnsureIdentity(dir)
}
