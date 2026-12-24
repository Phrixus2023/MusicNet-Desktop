package source

import (
	"context"
	"os"
	"testing"
)

func TestLiveSearchResolve(t *testing.T) {
	if os.Getenv("MUSICNET_LIVE") == "" {
		t.Skip("set MUSICNET_LIVE=1 to run live source tests")
	}
	m := New("")
	for _, pl := range m.Platforms() {
		t.Logf("platform: %+v", pl)
	}
	ts, err := m.Search("netease", "晴天 周杰伦")
	if err != nil {
		t.Fatalf("netease search: %v", err)
	}
	t.Logf("netease tracks: %d", len(ts))
	for i, tr := range ts {
		if i < 3 {
			t.Logf("  %s | %s | %s | key=%s", tr.Name, tr.Artist, tr.Album, tr.Key)
		}
	}
	if len(ts) > 0 {
		u, err := m.ResolveURL(ts[0], "high")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(u) > 110 {
			u = u[:110]
		}
		t.Logf("url ok: %s", u)
	}
	pls, err := m.SearchPlaylists("netease", "周杰伦")
	if err != nil {
		t.Fatalf("netease playlist search: %v", err)
	}
	t.Logf("playlists: %d", len(pls))
	if len(pls) > 0 {
		t.Logf("  %s | %s | %s | %d", pls[0].Key, pls[0].Name, pls[0].Creator, pls[0].TrackCount)
		songs, err := m.PlaylistTracks(pls[0])
		if err != nil {
			t.Fatalf("playlist tracks: %v", err)
		}
		t.Logf("  playlist tracks: %d", len(songs))
	}

	g, err := m.gd.Search(context.Background(), "netease", "晴天", 10)
	if err != nil {
		t.Fatalf("gd search: %v", err)
	}
	t.Logf("gd tracks: %d", len(g))
	if len(g) > 0 {
		t.Logf("  gd[0] %s | %s | key=%s raw=%s", g[0].Name, g[0].Artist, g[0].Key, g[0].Raw)
		u, err := m.gd.URL(context.Background(), "netease", g[0].ID, "high")
		if err != nil {
			t.Fatalf("gd url: %v", err)
		}
		if len(u) > 110 {
			u = u[:110]
		}
		t.Logf("  gd url ok: %s", u)
	}
}