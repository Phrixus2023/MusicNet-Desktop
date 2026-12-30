package p2p

import (
	"testing"
	"time"

	yaoidentity "musicnet/internal/hostcore/yaoidentity"
)

// testIdentity 为单个测试启动独立 yaod apphost 侧车，并在测试结束时停掉，避免残留进程。
func testIdentity(t *testing.T) *yaoidentity.Identity {
	t.Helper()
	id, err := yaoidentity.EnsureIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("yaoidentity: %v", err)
	}
	c := id.HostClient()
	t.Cleanup(func() {
		if c != nil {
			c.StopSidecar()
			time.Sleep(250 * time.Millisecond)
		}
	})
	return id
}
