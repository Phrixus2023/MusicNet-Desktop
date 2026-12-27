package p2p

import (
	"testing"

	"musicnet/internal/artist"
)


func TestSanitizeSharedActivityLimits(t *testing.T) {
	in := artist.Activity{
		Name:   "  周杰伦  ",
		Avatar: "javascript:alert(1)",
		News: []artist.ActivityItem{
			{Title: "ok", URL: "https://example.com/1"},
			{Title: "bad", URL: "javascript:alert(1)"},
		},
		Releases: []artist.ReleaseItem{{Title: "r", URL: "http://example.com/r", Cover: "file:///c:/x", Date: "2026-01-01"}},
	}
	out, ok := sanitizeSharedActivity(in, false)
	if !ok || out.Name != "周杰伦" || out.Avatar != "" {
		t.Fatalf("unexpected sanitize result: ok=%v %+v", ok, out)
	}
	if len(out.News) != 1 || out.News[0].URL != "https://example.com/1" {
		t.Fatalf("unsafe news url should be dropped: %+v", out.News)
	}
	if len(out.Releases) != 1 || out.Releases[0].Cover != "" {
		t.Fatalf("unsafe cover url should be dropped: %+v", out.Releases)
	}
	if _, ok := sanitizeSharedActivity(artist.Activity{Name: "x", Avatar: "https://example.com/a.png"}, false); ok {
		t.Fatal("empty activity without news/releases should be rejected")
	}
}
