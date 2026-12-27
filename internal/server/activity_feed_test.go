package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"musicnet/internal/library"
	"musicnet/internal/model"
)

func TestActivityFeedCollectsFavoriteAndPlaylistArtists(t *testing.T) {
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()

	tracks := []model.Track{
		{Key: "netease:1", Source: "netease", ID: "1", Name: "歌一", Artist: "周杰伦"},
		{Key: "netease:2", Source: "netease", ID: "2", Name: "歌二", Artist: "Radiohead"},
		{Key: "netease:3", Source: "netease", ID: "3", Name: "歌三", Artist: "周杰伦 / 费玉清"},
		{Key: "netease:4", Source: "netease", ID: "4", Name: "歌四", Artist: "Taylor Swift"},
	}
	if err := lib.UpsertTracks(tracks); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.ToggleFavoriteTrack("netease:1"); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.CreateList("混合列表", "", "", []model.Track{tracks[1], tracks[2]}); err != nil {
		t.Fatal(err)
	}
	pl := model.Playlist{Key: model.PlaylistKey("netease", "pl1"), Source: "netease", ID: "pl1", Name: "收藏歌单", TrackCount: 1}
	if err := lib.UpsertPlaylists([]model.Playlist{pl}); err != nil {
		t.Fatal(err)
	}
	if err := lib.ReplacePlaylistItems(pl.Key, []model.Track{tracks[3]}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.ToggleFavoritePlaylist(pl.Key); err != nil {
		t.Fatal(err)
	}

	s := New(Deps{Lib: lib})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/activity/feed", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Artists []struct {
			Name      string            `json:"name"`
			News      []json.RawMessage `json:"news"`
			Releases  []json.RawMessage `json:"releases"`
			SongCount int               `json:"song_count"`
		} `json:"artists"`
		TotalArtists  int `json:"total_artists"`
		TotalNews     int `json:"total_news"`
		TotalReleases int `json:"total_releases"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalArtists != 3 || len(resp.Artists) != 3 {
		t.Fatalf("artists = %d, want 3: %+v", resp.TotalArtists, resp.Artists)
	}
	if resp.Artists[0].Name != "周杰伦" || resp.Artists[0].SongCount != 2 {
		t.Fatalf("first artist = %+v, want 周杰伦 count 2", resp.Artists[0])
	}
	got := map[string]int{}
	for _, a := range resp.Artists {
		got[a.Name] = a.SongCount
		if a.News == nil || a.Releases == nil {
			t.Fatalf("artist %q has nil slices: %+v", a.Name, a)
		}
	}
	if got["Radiohead"] != 1 || got["Taylor Swift"] != 1 {
		t.Fatalf("unexpected counts: %+v", got)
	}
}
