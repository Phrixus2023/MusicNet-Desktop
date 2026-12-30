package library

import (
	"testing"

	"musicnet/internal/model"
)

func TestListCoverFallsBackToTrackCover(t *testing.T) {
	lib, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer lib.Close()

	tr := model.Track{Key: "netease:1", Source: "netease", ID: "1", Name: "无封面曲目"}
	list, err := lib.CreateList("测试歌单", "", "", []model.Track{tr})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	if list.Cover != "" {
		t.Fatalf("CreateList cover = %q, want empty", list.Cover)
	}

	// 模拟旧数据：创建歌单时曲目还没有封面，之后曲目快照补上了封面。
	tr.Cover = "https://img.example/1.jpg"
	if err := lib.UpsertTracks([]model.Track{tr}); err != nil {
		t.Fatalf("UpsertTracks: %v", err)
	}

	got, ok := lib.GetList(list.Key)
	if !ok {
		t.Fatal("GetList not found")
	}
	if got.Cover != tr.Cover {
		t.Fatalf("GetList cover = %q, want %q", got.Cover, tr.Cover)
	}
	lists := lib.Lists()
	if len(lists) != 1 || lists[0].Cover != tr.Cover {
		t.Fatalf("Lists cover = %+v, want %q", lists, tr.Cover)
	}
}

func TestPlaylistCoverFallsBackToTrackCover(t *testing.T) {
	lib, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer lib.Close()

	pl := model.Playlist{Key: "netease:pl:1", Source: "netease", ID: "1", Name: "在线歌单", TrackCount: 1}
	if err := lib.UpsertPlaylists([]model.Playlist{pl}); err != nil {
		t.Fatalf("UpsertPlaylists: %v", err)
	}
	tr := model.Track{Key: "netease:2", Source: "netease", ID: "2", Name: "有封面曲目", Cover: "https://img.example/2.jpg"}
	if err := lib.ReplacePlaylistItems(pl.Key, []model.Track{tr}); err != nil {
		t.Fatalf("ReplacePlaylistItems: %v", err)
	}

	// 模拟历史快照封面为空：GetPlaylist 应从歌单曲目里补全。
	if _, err := lib.db.Exec(`UPDATE playlists SET cover = '' WHERE key = ?`, pl.Key); err != nil {
		t.Fatalf("clear cover: %v", err)
	}
	got, ok := lib.GetPlaylist(pl.Key)
	if !ok {
		t.Fatal("GetPlaylist not found")
	}
	if got.Cover != tr.Cover {
		t.Fatalf("GetPlaylist cover = %q, want %q", got.Cover, tr.Cover)
	}

	// 后续搜索结果又不带封面时，不能把已补全的封面覆盖为空。
	if err := lib.UpsertPlaylists([]model.Playlist{{Key: pl.Key, Source: "netease", ID: "1", Name: "在线歌单"}}); err != nil {
		t.Fatalf("UpsertPlaylists empty cover: %v", err)
	}
	got, _ = lib.GetPlaylist(pl.Key)
	if got.Cover != tr.Cover {
		t.Fatalf("cover after empty upsert = %q, want %q", got.Cover, tr.Cover)
	}

	if _, err := lib.ToggleFavoritePlaylist(pl.Key); err != nil {
		t.Fatalf("ToggleFavoritePlaylist: %v", err)
	}
	favs := lib.FavoritePlaylists()
	if len(favs) != 1 || favs[0].Cover != tr.Cover {
		t.Fatalf("FavoritePlaylists = %+v, want cover %q", favs, tr.Cover)
	}
}

func TestProtectedTrackKeysIncludesFavoritesListsPlaylistsAndHistory(t *testing.T) {
	lib, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer lib.Close()

	tracks := []model.Track{
		{Key: "t:fav", Source: "netease", ID: "1", Name: "收藏"},
		{Key: "t:list", Source: "netease", ID: "2", Name: "我的歌单"},
		{Key: "t:plfav", Source: "netease", ID: "3", Name: "收藏歌单"},
		{Key: "t:hist", Source: "netease", ID: "4", Name: "历史"},
	}
	if err := lib.UpsertTracks(tracks); err != nil {
		t.Fatalf("UpsertTracks: %v", err)
	}
	if _, err := lib.ToggleFavoriteTrack("t:fav"); err != nil {
		t.Fatalf("ToggleFavoriteTrack: %v", err)
	}
	if _, err := lib.CreateList("我的歌单", "", "", []model.Track{tracks[1]}); err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	pl := model.Playlist{Key: "netease:pl:9", Source: "netease", ID: "9", Name: "收藏歌单"}
	if err := lib.UpsertPlaylists([]model.Playlist{pl}); err != nil {
		t.Fatalf("UpsertPlaylists: %v", err)
	}
	if err := lib.ReplacePlaylistItems(pl.Key, []model.Track{tracks[2]}); err != nil {
		t.Fatalf("ReplacePlaylistItems: %v", err)
	}
	if _, err := lib.ToggleFavoritePlaylist(pl.Key); err != nil {
		t.Fatalf("ToggleFavoritePlaylist: %v", err)
	}
	if err := lib.AddHistory("t:hist"); err != nil {
		t.Fatalf("AddHistory: %v", err)
	}
	protected := lib.ProtectedTrackKeys()
	for _, k := range []string{"t:fav", "t:list", "t:plfav", "t:hist"} {
		if !protected[k] {
			t.Fatalf("ProtectedTrackKeys missing %s: %+v", k, protected)
		}
	}
	if protected["t:other"] {
		t.Fatalf("unexpected protected key: %+v", protected)
	}
}
