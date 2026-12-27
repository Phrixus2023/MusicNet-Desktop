package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"musicnet/internal/artist"
	"musicnet/internal/model"
)

// feedArtistActivity 是「动态」页里单个歌手的汇总项。
type feedArtistActivity struct {
	Name      string                `json:"name"`
	Avatar    string                `json:"avatar,omitempty"`
	News      []artist.ActivityItem `json:"news"`
	Releases  []artist.ReleaseItem  `json:"releases"`
	UpdatedAt int64                 `json:"updated_at"`
	Partial   bool                  `json:"partial,omitempty"`
	SongCount int                   `json:"song_count"`
}

type activityFeedResponse struct {
	Artists       []feedArtistActivity `json:"artists"`
	TotalArtists  int                  `json:"total_artists"`
	TotalNews     int                  `json:"total_news"`
	TotalReleases int                  `json:"total_releases"`
	UpdatedAt     int64                `json:"updated_at"`
	Partial       bool                 `json:"partial"`
	RefreshedAt   int64                `json:"refreshed_at"`
}

type feedArtistCount struct {
	Name  string
	Count int
}

// handleActivityFeed 汇总「收藏歌曲 / 我的列表 / 收藏的歌单」中所有歌手的近期动态。
// 逐个歌手复用 artist.Service 的 30 分钟本地缓存；refresh=1 时强制刷新。
func (s *Server) handleActivityFeed(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	inputs := s.collectFeedArtists(r.Context())
	resp := activityFeedResponse{
		Artists:     []feedArtistActivity{},
		RefreshedAt: time.Now().Unix(),
	}
	if len(inputs) == 0 {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	names := make([]string, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
	}
	var acts []artist.Activity
	if s.d.Artists != nil {
		acts = s.d.Artists.Activities(r.Context(), names, refresh, 6)
	}
	for i, in := range inputs {
		a := artist.Activity{Name: in.Name, News: []artist.ActivityItem{}, Releases: []artist.ReleaseItem{}}
		if i < len(acts) {
			a = acts[i]
		}
		if a.Name == "" {
			a.Name = in.Name
		}
		if a.News == nil {
			a.News = []artist.ActivityItem{}
		}
		if a.Releases == nil {
			a.Releases = []artist.ReleaseItem{}
		}
		resp.Artists = append(resp.Artists, feedArtistActivity{
			Name:      a.Name,
			Avatar:    a.Avatar,
			News:      a.News,
			Releases:  a.Releases,
			UpdatedAt: a.UpdatedAt,
			Partial:   a.Partial,
			SongCount: in.Count,
		})
		resp.TotalNews += len(a.News)
		resp.TotalReleases += len(a.Releases)
		if a.UpdatedAt > resp.UpdatedAt {
			resp.UpdatedAt = a.UpdatedAt
		}
		if a.Partial {
			resp.Partial = true
		}
	}
	resp.TotalArtists = len(resp.Artists)
	writeJSON(w, http.StatusOK, resp)
}

// collectFeedArtists 从收藏歌曲、我的列表、收藏的歌单中提取歌手并按出现歌曲数降序排列。
// 一个歌手在同一首歌里只按第一主歌手计一次（例如「周杰伦 / 费玉清」记为「周杰伦」）。
func (s *Server) collectFeedArtists(ctx context.Context) []feedArtistCount {
	if s.d.Lib == nil {
		return nil
	}
	names := map[string]string{}
	counts := map[string]int{}
	add := func(raw string) {
		name := artist.CleanName(raw)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if _, ok := names[key]; !ok {
			names[key] = name
		}
		counts[key]++
	}
	for _, t := range s.d.Lib.FavoriteTracks() {
		add(t.Artist)
	}
	for _, l := range s.d.Lib.Lists() {
		for _, t := range s.d.Lib.ListItems(l.Key) {
			add(t.Artist)
		}
	}
	favPls := s.d.Lib.FavoritePlaylists()
	s.ensureFavoritePlaylistItems(ctx, favPls)
	for _, pl := range favPls {
		for _, t := range s.d.Lib.PlaylistItems(pl.Key) {
			add(t.Artist)
		}
	}
	out := make([]feedArtistCount, 0, len(names))
	for key, name := range names {
		out = append(out, feedArtistCount{Name: name, Count: counts[key]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ensureFavoritePlaylistItems 为尚未缓存歌曲的收藏歌单补拉一次曲目（最多 4 并发、单个 6 秒超时），
// 成功写入本地快照；失败或超时直接跳过，避免个别歌单拖慢整个动态汇总。
func (s *Server) ensureFavoritePlaylistItems(ctx context.Context, pls []model.Playlist) {
	if s.d.Lib == nil || s.d.Src == nil || len(pls) == 0 {
		return
	}
	var missing []model.Playlist
	for _, pl := range pls {
		if pl.TrackCount <= 0 {
			continue
		}
		if len(s.d.Lib.PlaylistItems(pl.Key)) > 0 {
			continue
		}
		missing = append(missing, pl)
	}
	if len(missing) == 0 {
		return
	}
	type fetched struct {
		pl     model.Playlist
		tracks []model.Track
	}
	results := make(chan fetched, len(missing))
	jobs := make(chan model.Playlist)
	workers := 4
	if len(missing) < workers {
		workers = len(missing)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pl := range jobs {
				type fetchResult struct {
					tracks []model.Track
					err    error
				}
				ch := make(chan fetchResult, 1)
				go func(pl model.Playlist) {
					tracks, err := s.d.Src.PlaylistTracks(pl)
					ch <- fetchResult{tracks: tracks, err: err}
				}(pl)
				select {
				case <-ctx.Done():
					return
				case <-time.After(6 * time.Second):
					if s.d.Logf != nil {
						s.d.Logf("[activity] 收藏歌单《%s》补拉歌曲超时，暂时跳过", pl.Name)
					}
				case res := <-ch:
					if res.err != nil {
						if s.d.Logf != nil {
							s.d.Logf("[activity] 收藏歌单《%s》补拉歌曲失败: %v", pl.Name, res.err)
						}
						continue
					}
					if len(res.tracks) > 0 {
						results <- fetched{pl: pl, tracks: res.tracks}
					}
				}
			}
		}()
	}
	go func() {
		for _, pl := range missing {
			select {
			case jobs <- pl:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	wg.Wait()
	close(results)
	for f := range results {
		if err := s.d.Lib.ReplacePlaylistItems(f.pl.Key, f.tracks); err != nil {
			continue
		}
		if f.pl.TrackCount != len(f.tracks) {
			f.pl.TrackCount = len(f.tracks)
			_ = s.d.Lib.UpsertPlaylists([]model.Playlist{f.pl})
		}
	}
}
