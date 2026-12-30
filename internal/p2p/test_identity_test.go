package p2p

import (
	"os"
	"sync"
	"testing"
	"time"

	yaoidentity "musicnet/internal/hostcore/yaoidentity"
)

// 测试包启动一次共享的宿主侧车池，避免每个测试反复拉起/停止 yaod 造成
// Windows 上端口释放、临时文件占用和启动超时引起的偶发失败。
const testIdentityPoolSize = 4

var (
	testIDMu   sync.Mutex
	testIDPool []*yaoidentity.Identity
	testIDNext int
)

func TestMain(m *testing.M) {
	code := m.Run()
	testIDMu.Lock()
	for _, id := range testIDPool {
		if id != nil {
			if c := id.HostClient(); c != nil {
				c.StopSidecar()
			}
		}
	}
	testIDPool = nil
	testIDMu.Unlock()
	time.Sleep(200 * time.Millisecond)
	os.Exit(code)
}

func testIdentity(t *testing.T) *yaoidentity.Identity {
	t.Helper()
	testIDMu.Lock()
	defer testIDMu.Unlock()
	if len(testIDPool) == 0 {
		base, err := os.MkdirTemp("", "musicnet-p2p-host-*")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		for i := 0; i < testIdentityPoolSize; i++ {
			id, err := yaoidentity.EnsureIdentity(base + string(os.PathSeparator) + "id" + string(rune('A'+i)))
			if err != nil {
				t.Fatalf("yaoidentity: %v", err)
			}
			testIDPool = append(testIDPool, id)
		}
	}
	id := testIDPool[testIDNext%len(testIDPool)]
	testIDNext++
	return id
}
