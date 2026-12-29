package p2p

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"yaocore/node/chunk"
	"yaocore/node/identity"
)

type memChunkPublisher struct {
	m map[string][]byte
}

func (p *memChunkPublisher) Publish(key string, value []byte, _ time.Duration) (int, error) {
	if p.m == nil {
		p.m = map[string][]byte{}
	}
	p.m[key] = append([]byte(nil), value...)
	return 1, nil
}

func (p *memChunkPublisher) Fetch(key string) ([]byte, error) {
	v, ok := p.m[key]
	if !ok {
		return nil, errors.New("not found")
	}
	return v, nil
}

func TestPublishPlaylistsSplitsIndexAndDetails(t *testing.T) {
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	owner := id.NodeIDHex()

	var tracks []SharedTrack
	for i := 0; i < 400; i++ {
		tracks = append(tracks, SharedTrack{
			Key: "netease:tr:" + strings.Repeat("x", 8), Source: "netease", ID: "id",
			Name: "歌曲", Artist: "歌手", Album: "专辑", Raw: `{"via":"gd","playable":true}`,
		})
	}
	local := []SharedPlaylist{
		{ID: "local:big", Name: "大歌单", Cover: "http://example/cover.jpg", UpdatedAt: 123, TrackCount: len(tracks), Tracks: tracks},
		{ID: "local:empty", Name: "空歌单", UpdatedAt: 124, Tracks: []SharedTrack{}},
	}
	svc := &Service{identity: id, cfg: Config{LocalPlaylists: func() ([]SharedPlaylist, error) { return local, nil }}}
	pub := &memChunkPublisher{}

	n, indexSize, err := svc.publishPlaylists(pub, owner)
	if err != nil {
		t.Fatalf("publishPlaylists: %v", err)
	}
	if n != 2 {
		t.Fatalf("published %d playlists, want 2", n)
	}
	if indexSize <= 0 || indexSize > 32*1024 {
		t.Fatalf("index size = %d, want small enough for one chunk even with a 400-track playlist", indexSize)
	}

	ptrRaw, ok := pub.m[playlistKey(owner)]
	if !ok {
		t.Fatal("missing playlist pointer")
	}
	var ptr catalogPointer
	if err := json.Unmarshal(ptrRaw, &ptr); err != nil {
		t.Fatalf("pointer json: %v", err)
	}
	if ptr.Node != owner || ptr.Size != int64(indexSize) {
		t.Fatalf("pointer mismatch: %+v", ptr)
	}

	indexBytes := fetchStoredBlob(t, pub, ptr.Hash, ptr.Size)
	if strings.Contains(string(indexBytes), `"raw"`) {
		t.Fatal("v2 index must not embed raw track payloads")
	}
	var snap PlaylistSnapshot
	if err := json.Unmarshal(indexBytes, &snap); err != nil {
		t.Fatalf("index json: %v", err)
	}
	if snap.Version != playlistIndexVersion || snap.Node != owner || len(snap.Playlists) != 2 {
		t.Fatalf("unexpected snapshot header: version=%d node=%s n=%d", snap.Version, snap.Node, len(snap.Playlists))
	}

	remote := (PlaylistNodeResult{OwnerID: owner, OwnerName: owner, Playlists: snap.Playlists}).RemotePlaylists()[0]
	if remote.TrackCount != 400 {
		t.Fatalf("remote track count = %d, want 400", remote.TrackCount)
	}
	if len(remote.Preview) != playlistPreviewCount {
		t.Fatalf("preview len = %d, want %d", len(remote.Preview), playlistPreviewCount)
	}

	for i, pl := range snap.Playlists {
		if !isHex64(pl.DetailHash) || pl.DetailSize <= 0 {
			t.Fatalf("playlist %d missing detail hash/size", i)
		}
		if len(pl.Tracks) > playlistPreviewCount {
			t.Fatalf("playlist %d preview has %d tracks, want <= %d", i, len(pl.Tracks), playlistPreviewCount)
		}
		gz := fetchStoredBlob(t, pub, pl.DetailHash, pl.DetailSize)
		raw, err := gunzipLimited(gz, maxPlaylistBytes)
		if err != nil {
			t.Fatalf("playlist %d gunzip: %v", i, err)
		}
		var d PlaylistDetail
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("playlist %d detail json: %v", i, err)
		}
		if d.Node != owner || d.ID != pl.ID || d.TrackCount != len(local[i].Tracks) || len(d.Tracks) != len(local[i].Tracks) {
			t.Fatalf("playlist %d detail mismatch: node=%s id=%s count=%d tracks=%d", i, d.Node, d.ID, d.TrackCount, len(d.Tracks))
		}
		for _, tr := range d.Tracks {
			if tr.Raw == "" {
				t.Fatal("detail lost raw payload needed by gd/extras playback")
			}
		}
	}
}

func fetchStoredBlob(t *testing.T, pub *memChunkPublisher, hash string, size int64) []byte {
	t.Helper()
	m, err := chunk.FetchManifest(pub, hash)
	if err != nil {
		t.Fatalf("FetchManifest(%s): %v", hash, err)
	}
	if m.FileID != hash || m.Size != size {
		t.Fatalf("manifest mismatch: file=%s size=%d want %s/%d", m.FileID, m.Size, hash, size)
	}
	data, err := chunk.AssembleBlocks(pub, m, hash, size)
	if err != nil {
		t.Fatalf("AssembleBlocks(%s): %v", hash, err)
	}
	return data
}

func TestRemotePlaylistsSupportsV1AndV2Snapshots(t *testing.T) {
	v1 := PlaylistNodeResult{OwnerID: "node", Playlists: []SharedPlaylist{
		{ID: "a", Name: "旧歌单", Tracks: []SharedTrack{{Name: "一"}, {Name: "二"}, {Name: "三"}, {Name: "四"}}},
	}}
	got := v1.RemotePlaylists()
	if len(got) != 1 || got[0].TrackCount != 4 || len(got[0].Preview) != 3 {
		t.Fatalf("v1 fallback mismatch: %+v", got)
	}
	v2 := PlaylistNodeResult{OwnerID: "node", Playlists: []SharedPlaylist{
		{ID: "b", Name: "新歌单", TrackCount: 639, Tracks: []SharedTrack{{Name: "一"}, {Name: "二"}, {Name: "三"}}},
	}}
	got = v2.RemotePlaylists()
	if len(got) != 1 || got[0].TrackCount != 639 || len(got[0].Preview) != 3 {
		t.Fatalf("v2 summary mismatch: %+v", got)
	}
}

func TestGzipAndPreviewHelpers(t *testing.T) {
	raw := []byte(strings.Repeat("共享歌单-", 1000))
	gz, err := gzipBytes(raw)
	if err != nil {
		t.Fatalf("gzipBytes: %v", err)
	}
	if !isGzipData(gz) || len(gz) >= len(raw) {
		t.Fatalf("expected compressed gzip data: len=%d raw=%d", len(gz), len(raw))
	}
	out, err := gunzipLimited(gz, int64(len(raw)))
	if err != nil || string(out) != string(raw) {
		t.Fatalf("gunzipLimited round trip failed: %v", err)
	}
	if _, err := gunzipLimited(gz, 10); err == nil {
		t.Fatal("gunzipLimited should reject output over limit")
	}

	preview := playlistPreviewTracks([]SharedTrack{
		{Key: "k1", Name: "一", Artist: "甲", Raw: "{}"},
		{Name: "  "},
		{Key: "k2", Name: "二"},
		{Key: "k3", Name: "三"},
		{Key: "k4", Name: "四"},
	})
	if len(preview) != 3 {
		t.Fatalf("preview len = %d, want 3", len(preview))
	}
	for _, tr := range preview {
		if tr.Key != "" || tr.Raw != "" || tr.Name == "" {
			t.Fatalf("preview should only keep display fields: %+v", tr)
		}
	}
}

func TestSharedPlaylistCoverFallbackToTrack(t *testing.T) {
	if got := sharedPlaylistCover("", []SharedTrack{{Cover: ""}, {Cover: "https://img.example/a.jpg"}}); got != "https://img.example/a.jpg" {
		t.Fatalf("sharedPlaylistCover = %q", got)
	}
	if got := sharedPlaylistCover("https://img.example/cover.jpg", []SharedTrack{{Cover: "https://img.example/a.jpg"}}); got != "https://img.example/cover.jpg" {
		t.Fatalf("sharedPlaylistCover should keep playlist cover, got %q", got)
	}
	preview := playlistPreviewTracks([]SharedTrack{{Name: "一", Cover: "https://img.example/a.jpg"}})
	if len(preview) != 1 || preview[0].Cover != "https://img.example/a.jpg" {
		t.Fatalf("preview cover = %+v", preview)
	}
	res := PlaylistNodeResult{
		OwnerID: "node",
		Playlists: []SharedPlaylist{
			{ID: "p1", Name: "旧共享歌单", Tracks: []SharedTrack{{Name: "一", Cover: "https://img.example/b.jpg"}}},
		},
	}
	remote := res.RemotePlaylists()
	if len(remote) != 1 || remote[0].Cover != "https://img.example/b.jpg" {
		t.Fatalf("RemotePlaylists cover = %+v", remote)
	}
}
