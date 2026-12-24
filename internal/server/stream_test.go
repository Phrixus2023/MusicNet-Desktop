package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseByteRange(t *testing.T) {
	cases := []struct {
		header  string
		total   int64
		start   int64
		end     int64
		ok      bool
		invalid bool
	}{
		{"bytes=0-", 100, 0, 99, true, false},
		{"bytes=10-19", 100, 10, 19, true, false},
		{"bytes=90-200", 100, 90, 99, true, false},
		{"bytes=-10", 100, 90, 99, true, false},
		{"bytes=100-", 100, 0, 0, false, true},
		{"bytes=20-10", 100, 0, 0, false, true},
		{"items=0-1", 100, 0, 0, false, false},
	}
	for _, c := range cases {
		start, end, ok, invalid := parseByteRange(c.header, c.total)
		if ok != c.ok || invalid != c.invalid || (ok && (start != c.start || end != c.end)) {
			t.Fatalf("parseByteRange(%q,%d) = (%d,%d,%v,%v), want (%d,%d,%v,%v)",
				c.header, c.total, start, end, ok, invalid, c.start, c.end, c.ok, c.invalid)
		}
	}
}

func TestStreamHandlerWaitsForProgressiveData(t *testing.T) {
	s := &Server{jobs: newJobStore()}
	job := s.jobs.create("k")
	job.Begin(10, "mp3")
	job.Write([]byte("0123"))

	req := httptest.NewRequest(http.MethodGet, "/api/stream/"+job.ID, nil)
	req.Header.Set("Range", "bytes=0-")
	req.SetPathValue("id", job.ID)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleStream(rec, req)
		close(done)
	}()

	waitReader := func(j *Job) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			j.stream.mu.Lock()
			n := j.stream.readers
			j.stream.mu.Unlock()
			if n > 0 {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("stream handler did not attach")
	}
	waitReader(job)

	// 后半段稍后再写入：处理器应当在未完成时就能先送出已到达的数据并持续等待。
	job.Write([]byte("456789"))
	job.stream.Finish(strings.Repeat("a", 64))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream handler did not finish")
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206; body=%q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 0-9/10" {
		t.Fatalf("Content-Range = %q", got)
	}
	if got := rec.Body.String(); got != "0123456789" {
		t.Fatalf("body = %q", got)
	}
}

func TestStreamHandlerRangeMidStream(t *testing.T) {
	s := &Server{jobs: newJobStore()}
	job := s.jobs.create("k")
	job.Begin(10, "mp3")
	job.Write([]byte("0123456789"))

	req := httptest.NewRequest(http.MethodGet, "/api/stream/"+job.ID, nil)
	req.Header.Set("Range", "bytes=4-6")
	req.SetPathValue("id", job.ID)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleStream(rec, req)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream handler did not finish")
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got := rec.Body.String(); got != "456" {
		t.Fatalf("body = %q, want 456", got)
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 4-6/10" {
		t.Fatalf("Content-Range = %q", got)
	}
}
