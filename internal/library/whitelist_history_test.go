package library

import (
	"testing"

	"musicnet/internal/model"
)

func TestSeedWhitelistPlaylists(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	list, err := l.CreateList("我的白名单", "", "", []model.Track{{Key: "test:a", Name: "A"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetSeedWhitelistPlaylist(list.Key, "list", true); err != nil {
		t.Fatal(err)
	}
	ws := l.SeedWhitelistPlaylists()
	if len(ws) != 1 || ws[0].Key != list.Key || ws[0].Kind != "list" {
		t.Fatalf("unexpected whitelist: %+v", ws)
	}
	tracks := l.WhitelistPlaylistTracks(ws[0])
	if len(tracks) != 1 || tracks[0].Key != "test:a" {
		t.Fatalf("unexpected whitelist tracks: %+v", tracks)
	}
	if err := l.SetSeedWhitelistPlaylist(list.Key, "list", false); err != nil {
		t.Fatal(err)
	}
	if len(l.SeedWhitelistPlaylists()) != 0 {
		t.Fatal("whitelist entry should be removed")
	}
	// 删除歌单时白名单记录也应清理。
	if err := l.SetSeedWhitelistPlaylist(list.Key, "list", true); err != nil {
		t.Fatal(err)
	}
	if err := l.DeleteList(list.Key); err != nil {
		t.Fatal(err)
	}
	if len(l.SeedWhitelistPlaylists()) != 0 {
		t.Fatal("deleting list should clear whitelist entry")
	}
}

func TestHistorySyncExportAndClearTombstone(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.UpsertTracks([]model.Track{{Key: "test:hist", Source: "test", ID: "hist", Name: "历史曲目"}}); err != nil {
		t.Fatal(err)
	}
	if err := l.AddHistory("test:hist"); err != nil {
		t.Fatal(err)
	}
	st, err := l.ExportSyncState()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.History) != 1 || st.History[0].Track.Key != "test:hist" {
		t.Fatalf("history should be exported, got %+v", st.History)
	}
	if err := l.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	st, err = l.ExportSyncState()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.History) != 0 {
		t.Fatalf("history should be cleared, got %+v", st.History)
	}
	found := false
	for _, ts := range st.Tombstones {
		if ts.Entity == "history" && ts.Key == "all" {
			found = true
		}
	}
	if !found {
		t.Fatalf("clearing history should record history/all tombstone, got %+v", st.Tombstones)
	}
}
