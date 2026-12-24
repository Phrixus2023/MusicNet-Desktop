package p2p

import (
	"os"
	"path/filepath"

	"yaocore/node/identity"
)

// EnsureIdentity 读取（不存在则生成并落盘）Yao 节点身份。
// 身份文件位于 dir/identity.json，首次启动自动生成。
func EnsureIdentity(dir string) (*identity.Identity, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "identity.json")
	if id, err := identity.Load(path); err == nil {
		return id, nil
	}
	id, err := identity.Generate()
	if err != nil {
		return nil, err
	}
	if err := id.Save(path); err != nil {
		return nil, err
	}
	return id, nil
}