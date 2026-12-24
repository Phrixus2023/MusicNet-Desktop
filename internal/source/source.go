// Package source 是 MusicNet 的音源适配层。
//
// 主源：music-lib（网易云、QQ、酷狗、酷我、咪咕、JOOX、哔哩哔哩）。
// 备用：GD 音乐台 API（网易云搜索/播放地址兜底，接口见 gd.go）。
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/guohuiyuan/music-lib/bilibili"
	"github.com/guohuiyuan/music-lib/joox"
	"github.com/guohuiyuan/music-lib/kugou"
	"github.com/guohuiyuan/music-lib/kuwo"
	"github.com/guohuiyuan/music-lib/migu"
	mlmodel "github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/netease"
	"github.com/guohuiyuan/music-lib/qq"

	"musicnet/internal/model"
)

// PlatformInfo 描述一个可选音源平台。
type PlatformInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	GDFallback  bool   `json:"gd_fallback"`
	Description string `json:"description,omitempty"`
}

type songSearcher interface {
	Search(keyword string) ([]mlmodel.Song, error)
}

type songDownloader interface {
	GetDownloadURL(s *mlmodel.Song) (string, error)
}

type qualityDownloader interface {
	GetDownloadURLWithQuality(s *mlmodel.Song, quality string) (string, error)
}

type playlistProvider interface {
	SearchPlaylist(keyword string) ([]mlmodel.Playlist, error)
	GetPlaylistSongs(id string) ([]mlmodel.Song, error)
}

type albumProvider interface {
	SearchAlbum(keyword string) ([]mlmodel.Playlist, error)
	GetAlbumSongs(id string) ([]mlmodel.Song, error)
}

type lyricProvider interface {
	GetLyrics(s *mlmodel.Song) (string, error)
}

// Manager 汇总所有音源。
type Manager struct {
	gd        *gdClient
	ne        *netease.Netease // 单独保留一个网易云实例，用于评论映射等附加能力
	providers map[string]*libProvider
	order     []string
	agg       []string // 聚合搜索参与的平台（按去重时的优先级顺序）

	cmu        sync.Mutex
	commentMem map[string]commentCacheEntry
}

// New 构造音源管理器。gdAPI 留空时使用 GD 音乐台默认地址。
func New(gdAPI string) *Manager {
	gd := newGD(gdAPI)
	ne := netease.New("")
	m := &Manager{gd: gd, ne: ne, providers: map[string]*libProvider{}, commentMem: map[string]commentCacheEntry{}}

	add := func(id, name, desc string, music interface{}, pl interface{}, q interface{}, gdFallback string) {
		p := &libProvider{id: id, name: name, gd: gd, gdFallback: gdFallback}
		if s, ok := music.(songSearcher); ok {
			p.music = s
		}
		if d, ok := music.(songDownloader); ok {
			p.dl = d
		}
		if qq, ok := q.(qualityDownloader); ok {
			p.q = qq
		}
		if s, ok := pl.(playlistProvider); ok {
			p.pl = s
		}
		if a, ok := pl.(albumProvider); ok {
			p.alb = a
		}
		if l, ok := music.(lyricProvider); ok {
			p.lrc = l
		}
		if p.music == nil || p.dl == nil {
			return
		}
		m.providers[id] = p
		m.order = append(m.order, id)
	}

	// 网易云：主源 + GD 音乐台兜底（两者用同一套歌曲 ID）。
	add("netease", "网易云", "music-lib 主源，GD 音乐台兜底", ne, ne, ne, "netease")
	add("qq", "QQ音乐", "", qq.New(""), qq.New(""), qq.New(""), "")
	add("kugou", "酷狗", "", kugou.New(""), kugou.New(""), kugou.New(""), "")
	add("kuwo", "酷我", "", kuwo.New(""), kuwo.New(""), kuwo.New(""), "")
	add("migu", "咪咕", "", migu.New(""), migu.New(""), migu.New(""), "")
	add("joox", "JOOX", "", joox.New(""), joox.New(""), joox.New(""), "")
	add("bilibili", "哔哩哔哩", "", bilibili.New(""), bilibili.New(""), bilibili.New(""), "")

	// 海外开放音源：补充独立音乐与公有领域/现场录音。
	au := newAudius()
	ar := newArchive()
	add("audius", "Audius", "", au, au, nil, "")
	add("archive", "Internet Archive", "", ar, nil, nil, "")
	// 聚合搜索参与的主流平台；顺序即同分同共识时的优先顺序（国内源优先，海外源补充）。
	m.agg = []string{"netease", "kuwo", "migu", "kugou", "qq", "joox", "audius", "archive"}
	return m
}

// SetGDAPI 运行时更新 GD 音乐台接口地址。
func (m *Manager) SetGDAPI(api string) { m.gd.SetAPI(api) }

// Platforms 返回平台列表（保持注册顺序）。
func (m *Manager) Platforms() []PlatformInfo {
	out := make([]PlatformInfo, 0, len(m.order))
	for _, id := range m.order {
		p := m.providers[id]
		out = append(out, PlatformInfo{ID: id, Name: p.name, GDFallback: p.gdFallback != ""})
	}
	return out
}

// Search 搜索单曲。
func (m *Manager) Search(platform, keyword string) ([]model.Track, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词为空")
	}
	p := m.providers[platform]
	if p == nil {
		return nil, fmt.Errorf("未知音源: %s", platform)
	}
	return p.search(keyword)
}

// SearchPlaylists 搜索歌单。
func (m *Manager) SearchPlaylists(platform, keyword string) ([]model.Playlist, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词为空")
	}
	p := m.providers[platform]
	if p == nil {
		return nil, fmt.Errorf("未知音源: %s", platform)
	}
	return p.searchPlaylists(keyword)
}

// PlaylistTracks 取歌单 / 专辑内的歌曲。
func (m *Manager) PlaylistTracks(pl model.Playlist) ([]model.Track, error) {
	p := m.providers[pl.Source]
	if p == nil {
		return nil, fmt.Errorf("未知音源: %s", pl.Source)
	}
	if pl.Kind == "album" || model.KindOf(pl.Key) == "album" {
		if p.alb == nil {
			return nil, fmt.Errorf("音源 %s 不支持专辑", pl.Source)
		}
		return p.albumTracks(pl.ID)
	}
	if p.pl == nil {
		return nil, fmt.Errorf("音源 %s 不支持歌单", pl.Source)
	}
	return p.playlistTracks(pl.ID)
}

// PlatformName 返回音源的显示名（未知音源返回原 id）。
func (m *Manager) PlatformName(id string) string {
	if p := m.providers[id]; p != nil && p.name != "" {
		return p.name
	}
	return id
}

// ResolveURL 解析一首歌的在线播放地址：按首选音质 → 高 → 标准逐档尝试。
func (m *Manager) ResolveURL(t model.Track, quality string) (string, error) {
	p := m.providers[t.Source]
	if p == nil {
		return "", fmt.Errorf("未知音源: %s", t.Source)
	}
	var lastErr error
	for _, q := range qualityChain(quality) {
		u, err := p.resolveURL(t, q)
		if err == nil && u != "" {
			return u, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("音源未返回可用播放地址")
	}
	return "", lastErr
}

func qualityChain(q string) []string {
	switch q {
	case "lossless":
		return []string{"lossless", "high", "standard"}
	case "higher":
		return []string{"higher", "high", "standard"}
	case "standard":
		return []string{"standard", "high"}
	default:
		return []string{"high", "standard"}
	}
}

type libProvider struct {
	id         string
	name       string
	music      songSearcher
	dl         songDownloader
	q          qualityDownloader
	pl         playlistProvider
	alb        albumProvider
	lrc        lyricProvider
	gd         *gdClient
	gdFallback string // 需要用 GD 音乐台兜底的 GD 平台名（网易云 = netease）
}

func isHTTP(u string) bool {
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func convSong(s mlmodel.Song, platform string) (model.Track, bool) {
	id := strings.TrimSpace(s.ID)
	name := strings.TrimSpace(s.Name)
	if id == "" || name == "" {
		return model.Track{}, false
	}
	raw, _ := json.Marshal(s)
	return model.Track{
		Key:      model.TrackKey(platform, id),
		Source:   platform,
		ID:       id,
		Name:     name,
		Artist:   strings.TrimSpace(s.Artist),
		Album:    strings.TrimSpace(s.Album),
		Duration: s.Duration,
		Cover:    s.Cover,
		Ext:      s.Ext,
		Bitrate:  s.Bitrate,
		Size:     s.Size,
		Link:     s.Link,
		Raw:      string(raw),
	}, true
}

func (p *libProvider) search(keyword string) ([]model.Track, error) {
	songs, err := p.music.Search(keyword)
	out := make([]model.Track, 0, len(songs))
	for _, s := range songs {
		if t, ok := convSong(s, p.id); ok {
			out = append(out, t)
		}
	}
	if (err != nil || len(out) == 0) && p.gdFallback != "" {
		if g, gerr := p.gd.Search(context.Background(), p.gdFallback, keyword, 30); gerr == nil && len(g) > 0 {
			return g, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (p *libProvider) searchPlaylists(keyword string) ([]model.Playlist, error) {
	if p.pl == nil {
		return nil, fmt.Errorf("%s 不支持歌单搜索", p.name)
	}
	pls, err := p.pl.SearchPlaylist(keyword)
	if err != nil {
		return nil, err
	}
	out := make([]model.Playlist, 0, len(pls))
	for _, pl := range pls {
		id := strings.TrimSpace(pl.ID)
		name := strings.TrimSpace(pl.Name)
		if id == "" || name == "" {
			continue
		}
		raw, _ := json.Marshal(pl)
		out = append(out, model.Playlist{
			Key:         model.PlaylistKey(p.id, id),
			Source:      p.id,
			ID:          id,
			Name:        name,
			Cover:       pl.Cover,
			TrackCount:  pl.TrackCount,
			Creator:     strings.TrimSpace(pl.Creator),
			Description: strings.TrimSpace(pl.Description),
			Raw:         string(raw),
		})
	}
	return out, nil
}

func (p *libProvider) playlistTracks(id string) ([]model.Track, error) {
	songs, err := p.pl.GetPlaylistSongs(id)
	if err != nil {
		return nil, err
	}
	out := make([]model.Track, 0, len(songs))
	for _, s := range songs {
		if t, ok := convSong(s, p.id); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (p *libProvider) albumTracks(id string) ([]model.Track, error) {
	songs, err := p.alb.GetAlbumSongs(id)
	if err != nil {
		return nil, err
	}
	out := make([]model.Track, 0, len(songs))
	for _, s := range songs {
		if t, ok := convSong(s, p.id); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (p *libProvider) searchAlbums(keyword string) ([]model.Playlist, error) {
	als, err := p.alb.SearchAlbum(keyword)
	if err != nil {
		return nil, err
	}
	out := make([]model.Playlist, 0, len(als))
	for _, al := range als {
		id := strings.TrimSpace(al.ID)
		name := strings.TrimSpace(al.Name)
		if id == "" || name == "" {
			continue
		}
		raw, _ := json.Marshal(al)
		out = append(out, model.Playlist{
			Key:         model.AlbumKey(p.id, id),
			Kind:        "album",
			Source:      p.id,
			ID:          id,
			Name:        name,
			Cover:       al.Cover,
			TrackCount:  al.TrackCount,
			Creator:     strings.TrimSpace(al.Creator),
			Description: strings.TrimSpace(al.Description),
			Raw:         string(raw),
		})
	}
	return out, nil
}

// resolveURL 尝试用指定音质解析播放地址。
func (p *libProvider) resolveURL(t model.Track, quality string) (string, error) {
	ctx := context.Background()

	// 1) GD 兜底搜索得到的曲目：先问 GD。
	var gm gdMeta
	if t.Raw != "" && json.Unmarshal([]byte(t.Raw), &gm) == nil && gm.Via == "gd" {
		u, err := p.gd.URL(ctx, gm.Source, gm.ID, quality)
		if err == nil {
			return u, nil
		}
		if gm.Source != p.id {
			return "", err
		}
		// 同一平台还有 music-lib 实现：继续往下试。
	}

	// 2) music-lib 主源。
	var song mlmodel.Song
	if t.Raw != "" {
		_ = json.Unmarshal([]byte(t.Raw), &song)
	}
	if song.ID == "" {
		song.ID = t.ID
	}
	if song.Source == "" {
		song.Source = p.id
	}
	var firstErr error
	if p.q != nil {
		u, err := p.q.GetDownloadURLWithQuality(&song, quality)
		if err == nil && isHTTP(u) {
			return u, nil
		}
		if err != nil {
			firstErr = err
		}
	}
	if u, err := p.dl.GetDownloadURL(&song); err == nil && isHTTP(u) {
		return u, nil
	} else if err != nil && firstErr == nil {
		firstErr = err
	}

	// 3) GD 兜底（同平台同 ID）。
	if p.gdFallback != "" {
		if u, err := p.gd.URL(ctx, p.gdFallback, t.ID, quality); err == nil {
			return u, nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("音源未返回可用播放地址")
	}
	return "", firstErr
}
