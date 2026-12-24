//go:build desktop

package main

import (
	"bufio"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDesktopStreamServerOnlyServesStreamWithCORS(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("{\"type\":\"start\"}\n"))
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write([]byte("{\"type\":\"done\"}\n"))
	})
	base, closeFn, err := startDesktopStreamServer(handler)
	if err != nil {
		t.Fatalf("startDesktopStreamServer: %v", err)
	}
	defer closeFn()

	req, err := http.NewRequest(http.MethodGet, base+"/api/network/playlists/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://wails.localhost")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://wails.localhost" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	sc := bufio.NewScanner(resp.Body)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || !strings.Contains(lines[0], `"start"`) || !strings.Contains(lines[1], `"done"`) {
		t.Fatalf("unexpected stream lines: %#v", lines)
	}

	optReq, _ := http.NewRequest(http.MethodOptions, base+"/api/network/playlists/stream", nil)
	optReq.Header.Set("Origin", "http://wails.localhost")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil {
		t.Fatalf("OPTIONS stream: %v", err)
	}
	_ = optResp.Body.Close()
	if optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", optResp.StatusCode)
	}

	otherReq, _ := http.NewRequest(http.MethodGet, base+"/api/status", nil)
	otherResp, err := http.DefaultClient.Do(otherReq)
	if err != nil {
		t.Fatalf("GET other path: %v", err)
	}
	_ = otherResp.Body.Close()
	if otherResp.StatusCode != http.StatusNotFound {
		t.Fatalf("other path status = %d, want 404", otherResp.StatusCode)
	}
}
