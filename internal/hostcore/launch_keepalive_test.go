package hostcore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 应用自动更新后，新进程会通过 runtime.json 复用旧进程拉起的统一宿主。
// 新进程必须接手 /api/host/v1/ping 租约保活，否则宿主 30s 后自行退出。
func TestEnsureLocalReuseStartsLeaseKeepAlive(t *testing.T) {
	var pings atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/host/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "api_version": APIVersion, "mode": "app", "node_id": "abc",
			})
		case "/api/host/v1/ping":
			pings.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	rtPath := filepath.Join(dir, "host", "runtime.json")
	raw, _ := json.Marshal(map[string]any{
		"ok": true, "schema_version": 1, "api_version": APIVersion,
		"mode": "app", "http": strings.TrimPrefix(srv.URL, "http://"),
	})
	if err := os.MkdirAll(filepath.Dir(rtPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rtPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := EnsureLocal(ctx, rtPath, filepath.Dir(rtPath), "musicnet-test")
	if err != nil {
		t.Fatalf("EnsureLocal 复用已有宿主失败: %v", err)
	}
	if c.LaunchedPID != 0 {
		t.Fatalf("复用已有宿主不应拉起新侧车: pid=%d", c.LaunchedPID)
	}

	deadline := time.Now().Add(1500 * time.Millisecond)
	for pings.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)
	}
	if pings.Load() == 0 {
		t.Fatal("复用已有宿主后未发送租约保活 ping，宿主会因托管方失联自动退出")
	}
}
