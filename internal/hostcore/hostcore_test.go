package hostcore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverDeclareWithdrawAndNodeInfo(t *testing.T) {
	var declared AppClaim
	var withdrawn string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/host/v1/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "api_version": "v1", "mode": "full", "node_id": "abc",
		})
	})
	mux.HandleFunc("/api/host/v1/apps/declare", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "post", http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&declared)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/host/v1/apps/withdraw", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		withdrawn = body.ID
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/host/v1/node/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "api_version": "v1", "node_id": "abc", "udp_port": 7777,
			"has_bridge": true, "has_identity": true,
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	rt := map[string]any{
		"ok": true, "schema_version": 1, "api_version": "v1",
		"mode": "full", "http": addr, "node_id": "abc",
	}
	raw, _ := json.Marshal(rt)
	path := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := Discover(context.Background(), path)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if c.Runtime.Mode != "full" || c.BaseURL != srv.URL {
		t.Fatalf("runtime 解析异常: %+v", c.Runtime)
	}
	ctx := context.Background()
	if err := c.Declare(ctx, AppClaim{ID: "musicnet", Ver: "1.2.3", Name: "MusicNet", Tags: []string{"music"}}); err != nil {
		t.Fatalf("Declare: %v", err)
	}
	if declared.ID != "musicnet" || declared.Ver != "1.2.3" {
		t.Fatalf("声明内容不符: %+v", declared)
	}
	info, err := c.NodeInfo(ctx)
	if err != nil || info.NodeID != "abc" || info.UDPPort != 7777 || !info.HasBridge {
		t.Fatalf("NodeInfo: %+v err=%v", info, err)
	}
	if err := c.Withdraw(ctx, "musicnet"); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	if withdrawn != "musicnet" {
		t.Fatalf("撤回 id 不符: %q", withdrawn)
	}
}

func TestDiscoverRejectsStaleRuntime(t *testing.T) {
	rt := map[string]any{
		"ok": true, "schema_version": 1, "api_version": "v1",
		"mode": "full", "http": "127.0.0.1:1",
	}
	raw, _ := json.Marshal(rt)
	path := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(context.Background(), path); err == nil {
		t.Fatal("残留/不可达 runtime.json 应被视为无效")
	}
}
