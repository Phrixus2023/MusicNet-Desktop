package server

import (
	"context"
	"encoding/json"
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
	// PeersShared 是本次汇总中实际贡献了相关歌手动态的在线节点数。
	PeersShared int `json:"peers_shared,omitempty"`
	// Warming 表示后台预热仍在进行，当前返回的是已缓存的快速快照。
	Warming bool `json:"warming,omitempty"`
}

type feedArtistCount struct {
	Name  string
	Count int
}

// handleActivityFeed 汇总「收藏歌曲 / 我的列表 / 收藏的歌单」中所有歌手的近期动态。
// 后台预热（启动后 3 秒、每 10 分钟、歌单变化后 3 秒）会提前填充缓存并发布给其他节点；
// 预热进行中，本接口直接返回已缓存的快速快照，不再等待网络。refresh=1 时强制刷新。
func (s *Server) handleActivityFeed(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	if !refresh && s.feedWarming.Load() {
		writeJSON(w, http.StatusOK, s.cachedActivityFeed(r.Context()))
		return
	}
	s.feedBuildMu.Lock()
	resp := s.buildActivityFeedLocked(r.Context(), refresh, false)
	s.feedBuildMu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

// cachedActivityFeed 在后台预热期间返回不触发任何网络请求的缓存快照。
func (s *Server) cachedActivityFeed(ctx context.Context) activityFeedResponse {
	resp := activityFeedResponse{
		Artists:     []feedArtistActivity{},
		RefreshedAt: time.Now().Unix(),
		Warming:     true,
		PeersShared: int(s.feedLastShared.Load()),
	}
	inputs := s.collectFeedArtists(ctx, false)
	if len(inputs) == 0 {
		return resp
	}
	names := make([]string, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
	}
	var acts []artist.Activity
	if s.d.Artists != nil {
		acts = s.d.Artists.CachedActivities(names)
	}
	return fillFeedResponse(resp, inputs, acts)
}

// buildActivityFeedLocked 实际构建动态汇总。调用方需持有 feedBuildMu。
// warm=true 表示后台预热：会合并在线节点分享的动态快照并抓取缺失/过期的歌手。
func (s *Server) buildActivityFeedLocked(ctx context.Context, refresh, warm bool) activityFeedResponse {
	inputs := s.collectFeedArtists(ctx, true)
	resp := activityFeedResponse{
		Artists:     []feedArtistActivity{},
		RefreshedAt: time.Now().Unix(),
	}
	if len(inputs) == 0 {
		return resp
	}
	names := make([]string, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
	}
	if !refresh && s.d.P2P != nil {
		pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		batch := s.d.P2P.RemoteActivities(pctx, names)
		cancel()
		if len(batch.Activities) > 0 && s.d.Artists != nil {
			s.d.Artists.ImportRemote(batch.Activities)
		}
		resp.PeersShared = batch.Peers
		s.feedLastShared.Store(int64(batch.Peers))
	}
	var acts []artist.Activity
	if s.d.Artists != nil {
		acts = s.d.Artists.Activities(ctx, names, refresh, 6)
	}
	resp = fillFeedResponse(resp, inputs, acts)
	if s.d.P2P != nil && len(acts) > 0 && (warm || refresh) {
		s.d.P2P.PublishActivitiesAsync()
	}
	return resp
}

func feedEntryFor(in feedArtistCount, a artist.Activity) feedArtistActivity {
	if a.Name == "" {
		a.Name = in.Name
	}
	if a.News == nil {
		a.News = []artist.ActivityItem{}
	}
	if a.Releases == nil {
		a.Releases = []artist.ReleaseItem{}
	}
	return feedArtistActivity{
		Name:      a.Name,
		Avatar:    a.Avatar,
		News:      a.News,
		Releases:  a.Releases,
		UpdatedAt: a.UpdatedAt,
		Partial:   a.Partial,
		SongCount: in.Count,
	}
}

// fillFeedResponse 按输入歌手顺序填充响应（CachedActivities 可能只返回部分歌手的缓存，因此按名字匹配）。
func fillFeedResponse(resp activityFeedResponse, inputs []feedArtistCount, acts []artist.Activity) activityFeedResponse {
	byName := make(map[string]artist.Activity, len(acts))
	for _, a := range acts {
		key := artist.ActivityNameKey(a.Name)
		if key != "" {
			byName[key] = a
		}
	}
	for _, in := range inputs {
		a, ok := byName[artist.ActivityNameKey(in.Name)]
		if !ok {
			a = artist.Activity{Name: in.Name, News: []artist.ActivityItem{}, Releases: []artist.ReleaseItem{}}
		}
		entry := feedEntryFor(in, a)
		resp.Artists = append(resp.Artists, entry)
		resp.TotalNews += len(entry.News)
		resp.TotalReleases += len(entry.Releases)
		if entry.UpdatedAt > resp.UpdatedAt {
			resp.UpdatedAt = entry.UpdatedAt
		}
		if entry.Partial {
			resp.Partial = true
		}
	}
	resp.TotalArtists = len(resp.Artists)
	return resp
}

type feedStreamEvent struct {
	Type          string                `json:"type"` // snapshot | artists | artist | done
	Snapshot      *activityFeedResponse `json:"snapshot,omitempty"`
	Artist        *feedArtistActivity   `json:"artist,omitempty"`
	Artists       []feedArtistActivity  `json:"artists,omitempty"`
	TotalArtists  int                   `json:"total_artists"`
	TotalNews     int                   `json:"total_news"`
	TotalReleases int                   `json:"total_releases"`
	UpdatedAt     int64                 `json:"updated_at"`
	Partial       bool                  `json:"partial"`
	RefreshedAt   int64                 `json:"refreshed_at"`
	PeersShared   int                   `json:"peers_shared"`
	Warming       bool                  `json:"warming"`
}

// handleActivityFeedStream 以 NDJSON 流式返回动态汇总：
//   - snapshot：立即发送本机已缓存的完整快照，页面无需等待即可展示；
//   - artists：合并在线节点快照后，发送因此发生变化的歌手条目；
//   - artist：后台抓取每完成一位过期/缺失歌手就立即推送一条；
//   - done：最终统计信息（含 peers_shared / partial / refreshed_at / warming）。
//
// 后台预热进行中时直接发送缓存快照并标记 warming=true，由前端稍后重连。
func (s *Server) handleActivityFeedStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.handleActivityFeed(w, r)
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	enc := json.NewEncoder(w)
	streamCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	send := func(ev feedStreamEvent) bool {
		if streamCtx.Err() != nil {
			return false
		}
		if err := enc.Encode(ev); err != nil {
			cancel()
			return false
		}
		flusher.Flush()
		return true
	}
	sendDone := func(resp activityFeedResponse) {
		send(feedStreamEvent{
			Type:          "done",
			TotalArtists:  resp.TotalArtists,
			TotalNews:     resp.TotalNews,
			TotalReleases: resp.TotalReleases,
			UpdatedAt:     resp.UpdatedAt,
			Partial:       resp.Partial,
			RefreshedAt:   resp.RefreshedAt,
			PeersShared:   resp.PeersShared,
			Warming:       resp.Warming,
		})
	}

	if !refresh && s.feedWarming.Load() {
		resp := s.cachedActivityFeed(streamCtx)
		if !send(feedStreamEvent{Type: "snapshot", Snapshot: &resp}) {
			return
		}
		sendDone(resp)
		return
	}

	// 先用纯本地缓存构建首屏快照（不触发任何网络请求），保证页面立即有内容可显示。
	inputs := s.collectFeedArtists(streamCtx, false)
	base := activityFeedResponse{
		Artists:     []feedArtistActivity{},
		RefreshedAt: time.Now().Unix(),
		PeersShared: int(s.feedLastShared.Load()),
		Warming:     false,
	}
	names := make([]string, len(inputs))
	inputByKey := make(map[string]feedArtistCount, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
		inputByKey[artist.ActivityNameKey(in.Name)] = in
	}
	var cachedActs []artist.Activity
	if s.d.Artists != nil {
		cachedActs = s.d.Artists.CachedActivities(names)
	}
	initial := fillFeedResponse(base, inputs, cachedActs)
	// 先发送本机缓存快照，再排队等待构建锁：即使后台预热正占用锁，页面也能立即显示已有内容。
	if !send(feedStreamEvent{Type: "snapshot", Snapshot: &initial}) {
		return
	}
	// sentByKey 记录已经推送给前端的每位歌手动态内容；后台抓取/远端合并后只推送内容确实有变化的歌手。
	sentByKey := make(map[string]feedArtistActivity, len(initial.Artists))
	setSent := func(resp activityFeedResponse) {
		sentByKey = make(map[string]feedArtistActivity, len(resp.Artists))
		for _, a := range resp.Artists {
			sentByKey[artist.ActivityNameKey(a.Name)] = a
		}
	}
	setSent(initial)

	s.feedBuildMu.Lock()
	defer s.feedBuildMu.Unlock()

	// 等锁期间预热可能补齐了收藏歌单曲目，若歌手集合有新增或歌曲数变化则补发一次快照。
	lockedInputs := s.collectFeedArtists(streamCtx, true)
	changed := len(lockedInputs) != len(inputs)
	if !changed {
		for i, in := range lockedInputs {
			if i >= len(inputs) || artist.ActivityNameKey(in.Name) != artist.ActivityNameKey(inputs[i].Name) || in.Count != inputs[i].Count {
				changed = true
				break
			}
		}
	}
	if changed {
		inputs = lockedInputs
		names = make([]string, len(inputs))
		inputByKey = make(map[string]feedArtistCount, len(inputs))
		for i, in := range inputs {
			names[i] = in.Name
			inputByKey[artist.ActivityNameKey(in.Name)] = in
		}
		var lockedCached []artist.Activity
		if s.d.Artists != nil {
			lockedCached = s.d.Artists.CachedActivities(names)
		}
		lockedBase := base
		lockedBase.PeersShared = int(s.feedLastShared.Load())
		lockedBase.RefreshedAt = time.Now().Unix()
		lockedSnap := fillFeedResponse(lockedBase, inputs, lockedCached)
		if !send(feedStreamEvent{Type: "snapshot", Snapshot: &lockedSnap}) {
			return
		}
		setSent(lockedSnap)
	}
	if len(inputs) == 0 {
		base.RefreshedAt = time.Now().Unix()
		sendDone(base)
		return
	}

	sameAsSent := func(entry feedArtistActivity) bool {
		prev, ok := sentByKey[artist.ActivityNameKey(entry.Name)]
		if !ok {
			return false
		}
		return artist.SameActivityContent(
			artist.Activity{News: prev.News, Releases: prev.Releases},
			artist.Activity{News: entry.News, Releases: entry.Releases},
		)
	}

	remoteChanged := false
	if !refresh && s.d.P2P != nil && s.d.Artists != nil {
		pctx, pcancel := context.WithTimeout(streamCtx, 4*time.Second)
		batch := s.d.P2P.RemoteActivities(pctx, names)
		pcancel()
		if len(batch.Activities) > 0 {
			remoteChanged = s.d.Artists.ImportRemote(batch.Activities)
		}
		if batch.Peers > 0 {
			s.feedLastShared.Store(int64(batch.Peers))
			remoteKeys := make(map[string]bool, len(batch.Activities))
			for _, a := range batch.Activities {
				if k := artist.ActivityNameKey(a.Name); k != "" {
					remoteKeys[k] = true
				}
			}
			updatedActs := s.d.Artists.CachedActivities(names)
			updatedByKey := make(map[string]artist.Activity, len(updatedActs))
			for _, a := range updatedActs {
				updatedByKey[artist.ActivityNameKey(a.Name)] = a
			}
			changedEntries := make([]feedArtistActivity, 0, len(remoteKeys))
			for _, in := range inputs {
				key := artist.ActivityNameKey(in.Name)
				if !remoteKeys[key] {
					continue
				}
				a, ok := updatedByKey[key]
				if !ok {
					continue
				}
				entry := feedEntryFor(in, a)
				if sameAsSent(entry) {
					continue
				}
				changedEntries = append(changedEntries, entry)
				sentByKey[key] = entry
			}
			if len(changedEntries) > 0 {
				if !send(feedStreamEvent{Type: "artists", Artists: changedEntries, PeersShared: batch.Peers}) {
					return
				}
			}
		}
	}

	staleNames := names
	if !refresh && s.d.Artists != nil {
		staleNames = s.d.Artists.StaleActivityNames(names)
	}
	if s.d.Artists != nil && len(staleNames) > 0 {
		s.d.Artists.ActivitiesEach(streamCtx, staleNames, refresh, 6, func(_ int, name string, a artist.Activity) {
			if streamCtx.Err() != nil {
				return
			}
			in, ok := inputByKey[artist.ActivityNameKey(name)]
			if !ok {
				in = feedArtistCount{Name: name}
			}
			entry := feedEntryFor(in, a)
			// 后台已经对比过：资讯与作品内容没变化就不推送，避免前端做无效刷新。
			if sameAsSent(entry) {
				return
			}
			sentByKey[artist.ActivityNameKey(entry.Name)] = entry
			if !send(feedStreamEvent{Type: "artist", Artist: &entry}) {
				cancel()
			}
		})
		if streamCtx.Err() != nil {
			return
		}
	}

	finalResp := base
	if s.d.Artists != nil {
		finalActs := s.d.Artists.CachedActivities(names)
		for _, a := range finalActs {
			finalResp.TotalNews += len(a.News)
			finalResp.TotalReleases += len(a.Releases)
			if a.UpdatedAt > finalResp.UpdatedAt {
				finalResp.UpdatedAt = a.UpdatedAt
			}
			if a.Partial {
				finalResp.Partial = true
			}
		}
	}
	finalResp.TotalArtists = len(inputs)
	finalResp.RefreshedAt = time.Now().Unix()
	sendDone(finalResp)
	if s.d.P2P != nil && (refresh || remoteChanged || len(staleNames) > 0) {
		s.d.P2P.PublishActivitiesAsync()
	}
	if s.d.Logf != nil {
		s.d.Logf("[activity] 动态流式汇总完成: 歌手=%d 抓取=%d 节点贡献=%d", len(inputs), len(staleNames), finalResp.PeersShared)
	}
}

// StartActivityFeedWarm 启动动态后台预热循环：启动 3 秒后先预热一次，之后每 10 分钟一次，
// 歌单/收藏变化时也会去抖（3 秒）触发一次。重复调用安全。
func (s *Server) StartActivityFeedWarm() {
	s.feedWarmOnce.Do(func() {
		go s.activityFeedWarmLoop()
	})
}

// WarmActivityFeedAsync 请求尽快预热一次动态（去抖 3 秒，异步）。
func (s *Server) WarmActivityFeedAsync() {
	if s == nil || s.feedWarmCh == nil {
		return
	}
	select {
	case s.feedWarmCh <- struct{}{}:
	default:
	}
}

func (s *Server) activityFeedWarmLoop() {
	initial := time.NewTimer(3 * time.Second)
	tick := time.NewTicker(10 * time.Minute)
	var debounce *time.Timer
	var debounceC <-chan time.Time
	defer initial.Stop()
	defer tick.Stop()
	for {
		select {
		case <-initial.C:
			s.runActivityFeedWarm("启动")
		case <-tick.C:
			s.runActivityFeedWarm("定时")
		case <-s.feedWarmCh:
			if debounce == nil {
				debounce = time.NewTimer(3 * time.Second)
				debounceC = debounce.C
			}
		case <-debounceC:
			if debounce != nil {
				debounce.Stop()
				debounce = nil
				debounceC = nil
			}
			s.runActivityFeedWarm("歌单变化")
		}
	}
}

func (s *Server) runActivityFeedWarm(reason string) {
	s.feedWarming.Store(true)
	defer s.feedWarming.Store(false)
	t0 := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	s.feedBuildMu.Lock()
	resp := s.buildActivityFeedLocked(ctx, false, true)
	s.feedBuildMu.Unlock()
	if s.d.Logf != nil {
		s.d.Logf("[activity] 动态预热完成（%s）: 歌手=%d 资讯=%d 作品=%d 节点贡献=%d 耗时=%s",
			reason, resp.TotalArtists, resp.TotalNews, resp.TotalReleases, resp.PeersShared, time.Since(t0).Round(time.Millisecond))
	}
}

// LocalActivitySnapshot 返回本机收藏/列表相关歌手中已缓存的动态，供 P2P 发布动态快照使用；
// 只读本地缓存，不触发任何网络请求。
func (s *Server) LocalActivitySnapshot() []artist.Activity {
	if s.d.Artists == nil {
		return nil
	}
	inputs := s.collectFeedArtists(context.Background(), false)
	if len(inputs) == 0 {
		return nil
	}
	names := make([]string, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
	}
	return s.d.Artists.CachedActivities(names)
}

// collectFeedArtists 从收藏歌曲、我的列表、收藏的歌单中提取歌手并按出现歌曲数降序排列。
// 一个歌手在同一首歌里只按第一主歌手计一次（例如「周杰伦 / 费玉清」记为「周杰伦」）。
// ensureItems=true 时为缺少曲目快照的收藏歌单补拉一次歌曲；后台预热/发布快照时用 false 保持纯本地快速读取。
func (s *Server) collectFeedArtists(ctx context.Context, ensureItems bool) []feedArtistCount {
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
	if ensureItems {
		s.ensureFavoritePlaylistItems(ctx, favPls)
	}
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
