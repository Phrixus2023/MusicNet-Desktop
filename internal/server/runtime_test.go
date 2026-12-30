package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeStatusAndDiagnostic(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "updates", "publish"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "musicnet.log"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "updates", "publish", "pkg.exe"), make([]byte, 123), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(Deps{Version: "9.9.9", DataDir: dir})

	req := httptest.NewRequest(http.MethodGet, "/api/runtime/status", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status code %d", rec.Code)
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["version"] != "9.9.9" {
		t.Fatalf("version = %v", st["version"])
	}
	storage, _ := st["storage"].(map[string]any)
	if storage == nil || int64(storage["log_bytes"].(float64)) != 12 || int64(storage["updates_bytes"].(float64)) != 123 {
		t.Fatalf("storage stats = %#v", storage)
	}
	_, hasCPU := st["cpu_percent"]
	_, hasMem := st["memory"]
	if !hasCPU || !hasMem {
		t.Fatalf("missing cpu/memory: %#v", st)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/runtime/diagnostic", nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("diagnostic status code %d", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "musicnet-diagnostic.json") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	var diag map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &diag); err != nil {
		t.Fatal(err)
	}
	if tail, _ := diag["log_tail"].(string); !strings.Contains(tail, "line1") || !strings.Contains(tail, "line2") {
		t.Fatalf("log_tail = %q", tail)
	}
}
