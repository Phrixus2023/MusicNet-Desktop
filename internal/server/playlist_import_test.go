package server

import "testing"

func TestExtractPlaylistID(t *testing.T) {
	cases := []struct {
		platform string
		input    string
		want     string
	}{
		{"netease", "https://music.163.com/playlist?id=3778678&userid=1", "3778678"},
		{"netease", "分享歌单：https://music.163.com/playlist?id=3778678 (来自@网易云音乐)", "3778678"},
		{"netease", "music.163.com/#/playlist?id=3778678", "3778678"},
		{"netease", "3778678", "3778678"},
		{"netease", "netease:pl:3778678", "3778678"},
		{"qq", "https://y.qq.com/n/ryqq/playlist/7529616294", "7529616294"},
		{"qq", "https://i.y.qq.com/n2/m/share/details/taoge.html?id=7529616294", "7529616294"},
		{"kugou", "https://www.kugou.com/yy/special/single/123456.html", "123456"},
		{"kugou", "https://m.kugou.com/plist/list/3/654321.html?from=share", "654321"},
		{"kuwo", "https://www.kuwo.cn/playlist_detail/987654", "987654"},
		{"migu", "https://music.migu.cn/v3/music/playlist/112233", "112233"},
		{"joox", "6f0f8a1b-2c3d-4e5f-9a0b-1c2d3e4f5a6b", "6f0f8a1b-2c3d-4e5f-9a0b-1c2d3e4f5a6b"},
		{"audius", "https://audius.co/artist/my-playlist-nqZmb", "nqZmb"},
		{"netease", "not-a-playlist", ""},
		{"netease", "https://music.163.com/playlist?id=abc", ""},
	}
	for _, tc := range cases {
		if got := extractPlaylistID(tc.platform, tc.input); got != tc.want {
			t.Errorf("extractPlaylistID(%q, %q) = %q, want %q", tc.platform, tc.input, got, tc.want)
		}
	}
}

func TestDetectImportPlatform(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"https://music.163.com/playlist?id=3778678", "netease"},
		{"分享歌单：https://music.163.com/playlist?id=3778678", "netease"},
		{"https://y.qq.com/n/ryqq/playlist/7529616294", "qq"},
		{"https://i.y.qq.com/n2/m/share/details/taoge.html?id=7529616294", "qq"},
		{"https://www.kugou.com/yy/special/single/123456.html", "kugou"},
		{"https://www.kuwo.cn/playlist_detail/987654", "kuwo"},
		{"https://music.migu.cn/v3/music/playlist/112233", "migu"},
		{"https://www.joox.com/id/playlist/abc123", "joox"},
		{"https://audius.co/artist/my-playlist-nqZmb", "audius"},
		{"3778678", ""},
		{"not-a-link", ""},
	}
	for _, tc := range cases {
		if got := detectImportPlatform(tc.input); got != tc.want {
			t.Errorf("detectImportPlatform(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
