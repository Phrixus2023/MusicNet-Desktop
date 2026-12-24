package source

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	mlmodel "github.com/guohuiyuan/music-lib/model"

	"musicnet/internal/model"
)

// 聚合搜索：搜索页不展示平台，后台并发查询多个主流音乐平台，
// 合并去重后按「文本相关性 + 多平台共识（RRF）」排序，分页由服务端统一切片。
//
// 为什么需要聚合：单个平台曲库不全（例如网易云没有周杰伦大部分歌曲的版权，
// 只搜网易云时「梯田」出来的全是翻唱/同名曲）；聚合后酷我/咪咕/酷狗/QQ 的结果
// 会进入候选并排到前面，播放地址仍按曲目自己的 source 解析。

const (
	// DefaultPageSize 是搜索分页的默认每页条数（单曲 / 歌单共用）。
	DefaultPageSize = 20
	// aggPoolCap 是聚合搜索时每个平台最多拉取的条数，也决定最多能翻到第几页。
	aggPoolCap = 100
	// aggPageChunk 是向单个平台分页拉取时每页请求的条数。
	aggPageChunk = 30
	// rrfK 是倒数排名融合的平滑常数。
	rrfK = 60.0
)

type pagedSongSearcher interface {
	SearchPage(keyword string, page, pageSize int) ([]mlmodel.Song, error)
}

type pagedPlaylistSearcher interface {
	SearchPlaylistPage(keyword string, page, pageSize int) ([]mlmodel.Playlist, error)
}

// IsAggregatePlatform 判断平台参数是否表示「聚合全部主流平台」。
func IsAggregatePlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	return p == "" || p == "all"
}

// pagedSongProvider 返回支持分页搜索歌曲的 provider；不支持时返回 (nil,false)。
func (p *libProvider) pagedSongProvider() (pagedSongSearcher, bool) {
	ps, ok := p.music.(pagedSongSearcher)
	return ps, ok
}

// searchWindow 从某平台拉取前 want 条搜索结果（按块并发请求后按原顺序拼接）。
// 不支持分页接口的平台退回旧的 Search（仅第一页）。
func (p *libProvider) searchWindow(keyword string, want int) ([]model.Track, error) {
	ps, ok := p.pagedSongProvider()
	if !ok {
		return p.search(keyword)
	}
	if want < 1 {
		want = DefaultPageSize
	}
	pages := (want + aggPageChunk - 1) / aggPageChunk
	results := make([][]model.Track, pages)
	errs := make([]error, pages)
	var wg sync.WaitGroup
	for i := 0; i < pages; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			songs, err := ps.SearchPage(keyword, i+1, aggPageChunk)
			if err != nil {
				errs[i] = err
				return
			}
			out := make([]model.Track, 0, len(songs))
			for _, s := range songs {
				if t, ok := convSong(s, p.id); ok {
					out = append(out, t)
				}
			}
			results[i] = out
		}(i)
	}
	wg.Wait()
	if errs[0] != nil {
		return nil, errs[0]
	}
	var out []model.Track
	for i := 0; i < pages; i++ {
		if errs[i] != nil || len(results[i]) == 0 {
			break
		}
		out = append(out, results[i]...)
		if len(results[i]) < aggPageChunk {
			break // 该平台已没有更多结果
		}
	}
	if len(out) > want {
		out = out[:want]
	}
	return out, nil
}

// playlistWindow 从某平台拉取前 want 个歌单搜索结果。
func (p *libProvider) playlistWindow(keyword string, want int) ([]model.Playlist, error) {
	ps, ok := p.pl.(pagedPlaylistSearcher)
	if !ok {
		return p.searchPlaylists(keyword)
	}
	if want < 1 {
		want = DefaultPageSize
	}
	pages := (want + aggPageChunk - 1) / aggPageChunk
	results := make([][]model.Playlist, pages)
	errs := make([]error, pages)
	var wg sync.WaitGroup
	for i := 0; i < pages; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pls, err := ps.SearchPlaylistPage(keyword, i+1, aggPageChunk)
			if err != nil {
				errs[i] = err
				return
			}
			out := make([]model.Playlist, 0, len(pls))
			for _, pl := range pls {
				if t, ok := convPlaylist(pl, p.id); ok {
					out = append(out, t)
				}
			}
			results[i] = out
		}(i)
	}
	wg.Wait()
	if errs[0] != nil {
		return nil, errs[0]
	}
	var out []model.Playlist
	for i := 0; i < pages; i++ {
		if errs[i] != nil || len(results[i]) == 0 {
			break
		}
		out = append(out, results[i]...)
		if len(results[i]) < aggPageChunk {
			break
		}
	}
	if len(out) > want {
		out = out[:want]
	}
	return out, nil
}

func convPlaylist(pl mlmodel.Playlist, platform string) (model.Playlist, bool) {
	id := strings.TrimSpace(pl.ID)
	name := strings.TrimSpace(pl.Name)
	if id == "" || name == "" {
		return model.Playlist{}, false
	}
	raw, _ := json.Marshal(pl)
	return model.Playlist{
		Key:         model.PlaylistKey(platform, id),
		Source:      platform,
		ID:          id,
		Name:        name,
		Cover:       pl.Cover,
		TrackCount:  pl.TrackCount,
		Creator:     strings.TrimSpace(pl.Creator),
		Description: strings.TrimSpace(pl.Description),
		Raw:         string(raw),
	}, true
}

// SearchPage 按页搜索单曲。
// platform 为空 / "all" 时聚合全部主流平台；否则只查指定平台。
func (m *Manager) SearchPage(platform, keyword string, page, pageSize int) ([]model.Track, bool, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, false, errors.New("搜索关键词为空")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = DefaultPageSize
	}
	if !IsAggregatePlatform(platform) {
		p := m.providers[platform]
		if p == nil {
			return nil, false, errors.New("未知音源: " + platform)
		}
		ts, err := p.searchWindow(keyword, page*pageSize)
		if err != nil {
			return nil, false, err
		}
		lo := (page - 1) * pageSize
		if lo > len(ts) {
			lo = len(ts)
		}
		hi := lo + pageSize
		if hi > len(ts) {
			hi = len(ts)
		}
		return ts[lo:hi], len(ts) > hi, nil
	}

	pool := page * pageSize
	if pool > aggPoolCap {
		pool = aggPoolCap
	}
	type srcRes struct {
		id     string
		tracks []model.Track
		err    error
	}
	ch := make(chan srcRes, len(m.agg))
	var wg sync.WaitGroup
	for _, id := range m.agg {
		p := m.providers[id]
		if p == nil {
			continue
		}
		wg.Add(1)
		go func(id string, p *libProvider) {
			defer wg.Done()
			ts, err := p.searchWindow(keyword, pool)
			ch <- srcRes{id, ts, err}
		}(id, p)
	}
	wg.Wait()
	close(ch)

	byID := map[string]srcRes{}
	okCount := 0
	var lastErr error
	for r := range ch {
		if r.err != nil {
			lastErr = r.err
			continue
		}
		byID[r.id] = r
		okCount++
	}
	if okCount == 0 {
		if lastErr == nil {
			lastErr = errors.New("没有可用的音源")
		}
		return nil, false, lastErr
	}
	ranked := rankTrackHits(keyword, m.agg, func(id string) []model.Track {
		if r, ok := byID[id]; ok {
			return r.tracks
		}
		return nil
	})
	// 任一平台把本窗口拉满，说明它后面还有更多结果。
	anyFull := false
	for _, r := range byID {
		if len(r.tracks) >= pool && pool < aggPoolCap {
			anyFull = true
			break
		}
	}
	lo := (page - 1) * pageSize
	if lo > len(ranked) {
		lo = len(ranked)
	}
	hi := lo + pageSize
	if hi > len(ranked) {
		hi = len(ranked)
	}
	hasMore := len(ranked) > hi || (anyFull && pool < aggPoolCap) || (len(ranked) >= pool && pool < aggPoolCap)
	return ranked[lo:hi], hasMore, nil
}

// SearchPlaylistsPage 按页搜索歌单，platform 为空 / "all" 时聚合全部主流平台。
func (m *Manager) SearchPlaylistsPage(platform, keyword string, page, pageSize int) ([]model.Playlist, bool, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, false, errors.New("搜索关键词为空")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = DefaultPageSize
	}
	if !IsAggregatePlatform(platform) {
		p := m.providers[platform]
		if p == nil {
			return nil, false, errors.New("未知音源: " + platform)
		}
		pls, err := p.playlistWindow(keyword, page*pageSize)
		if err != nil {
			return nil, false, err
		}
		lo := (page - 1) * pageSize
		if lo > len(pls) {
			lo = len(pls)
		}
		hi := lo + pageSize
		if hi > len(pls) {
			hi = len(pls)
		}
		return pls[lo:hi], len(pls) > hi, nil
	}

	pool := page * pageSize
	if pool > aggPoolCap {
		pool = aggPoolCap
	}
	type srcRes struct {
		id string
		pl []model.Playlist
	}
	ch := make(chan srcRes, len(m.agg))
	var wg sync.WaitGroup
	for _, id := range m.agg {
		p := m.providers[id]
		if p == nil || p.pl == nil {
			continue
		}
		wg.Add(1)
		go func(id string, p *libProvider) {
			defer wg.Done()
			pls, err := p.playlistWindow(keyword, pool)
			if err != nil {
				return
			}
			ch <- srcRes{id, pls}
		}(id, p)
	}
	wg.Wait()
	close(ch)
	byID := map[string][]model.Playlist{}
	for r := range ch {
		byID[r.id] = r.pl
	}
	if len(byID) == 0 {
		return nil, false, errors.New("歌单搜索失败：所有音源都不可用")
	}
	ranked := rankPlaylistHits(keyword, m.agg, func(id string) []model.Playlist { return byID[id] })
	anyFull := false
	for _, pls := range byID {
		if len(pls) >= pool && pool < aggPoolCap {
			anyFull = true
			break
		}
	}
	lo := (page - 1) * pageSize
	if lo > len(ranked) {
		lo = len(ranked)
	}
	hi := lo + pageSize
	if hi > len(ranked) {
		hi = len(ranked)
	}
	hasMore := len(ranked) > hi || (anyFull && pool < aggPoolCap)
	return ranked[lo:hi], hasMore, nil
}

// ---------- 相关性排序 ----------

func normText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func queryTokens(q string) []string {
	return strings.Fields(strings.ToLower(q))
}

// primaryArtist 取第一顺位歌手用于去重（"周杰伦、方文山" → "周杰伦"）。
func primaryArtist(artist string) string {
	a := strings.TrimSpace(artist)
	if a == "" {
		return ""
	}
	cut := func(s string, seps string) string {
		if i := strings.IndexAny(s, seps); i >= 0 {
			return s[:i]
		}
		return s
	}
	a = cut(a, "/、,，&;；")
	return strings.ReplaceAll(normText(a), " ", "")
}

func trackTextScore(qNorm string, tokens []string, name, artist, album string) float64 {
	n, ar, al := normText(name), normText(artist), normText(album)
	var score float64
	switch {
	case n == qNorm:
		score = 100
	case strings.HasPrefix(n, qNorm):
		score = 82
	case strings.Contains(n, qNorm):
		score = 68
	default:
		score = 30
	}
	allIn := len(tokens) > 1
	for _, tok := range tokens {
		switch {
		case strings.Contains(n, tok):
			score += 12
		case strings.Contains(ar, tok):
			score += 14
		case strings.Contains(al, tok):
			score += 5
			allIn = false
		default:
			score -= 16
			allIn = false
		}
	}
	if allIn {
		// 多个关键词全部落在标题或歌手里（例如「梯田 周杰伦」）
		score += 30
	}
	return score
}

type rankedTrack struct {
	track model.Track
	score float64
	rrf   float64
	prio  int
	first int
}

func rankTrackHits(keyword string, order []string, get func(id string) []model.Track) []model.Track {
	qNorm := normText(keyword)
	tokens := queryTokens(keyword)
	prioOf := map[string]int{}
	for i, id := range order {
		prioOf[id] = i
	}
	merged := map[string]*rankedTrack{}
	seq := 0
	for _, id := range order {
		hits := get(id)
		prio := prioOf[id]
		for i, t := range hits {
			seq++
			dkey := normText(t.Name) + "|" + primaryArtist(t.Artist)
			score := trackTextScore(qNorm, tokens, t.Name, t.Artist, t.Album)
			rrf := 1.0 / (rrfK + float64(i+1))
			rec, ok := merged[dkey]
			if !ok {
				merged[dkey] = &rankedTrack{track: t, score: score, rrf: rrf, prio: prio, first: seq}
				continue
			}
			rec.rrf += rrf
			if score > rec.score || (score == rec.score && prio < rec.prio) {
				rec.track = t
				rec.score = score
				rec.prio = prio
			}
		}
	}
	list := make([]*rankedTrack, 0, len(merged))
	for _, r := range merged {
		list = append(list, r)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.rrf != b.rrf {
			return a.rrf > b.rrf
		}
		if a.prio != b.prio {
			return a.prio < b.prio
		}
		return a.first < b.first
	})
	out := make([]model.Track, 0, len(list))
	for _, r := range list {
		out = append(out, r.track)
	}
	return out
}

// ---------- 专辑查找 ----------

// albumOrder 是专辑查找时各平台的优先级（同样命中时优先实际可播放的平台）。
var albumOrder = []string{"kuwo", "migu", "kugou", "qq", "netease"}

// FindAlbum 按「专辑名 + 歌手」在所有主流平台里聚合查找专辑，返回最匹配的一张。
// 返回的 Playlist.Kind 为 "album"，Key 形如 <platform>:al:<id>。
func (m *Manager) FindAlbum(name, artist string) (model.Playlist, error) {
	name = strings.TrimSpace(name)
	artist = strings.TrimSpace(artist)
	if name == "" {
		return model.Playlist{}, errors.New("缺少专辑名")
	}
	keyword := name
	if pa := primaryArtist(artist); pa != "" {
		keyword = name + " " + pa
	}
	type srcRes struct {
		id string
		pl []model.Playlist
	}
	ch := make(chan srcRes, len(albumOrder))
	var wg sync.WaitGroup
	for _, id := range albumOrder {
		p := m.providers[id]
		if p == nil || p.alb == nil {
			continue
		}
		wg.Add(1)
		go func(id string, p *libProvider) {
			defer wg.Done()
			als, err := p.searchAlbums(keyword)
			if err != nil || len(als) == 0 {
				return
			}
			ch <- srcRes{id, als}
		}(id, p)
	}
	wg.Wait()
	close(ch)
	byID := map[string][]model.Playlist{}
	for r := range ch {
		byID[r.id] = r.pl
	}
	if len(byID) == 0 {
		return model.Playlist{}, fmt.Errorf("没有找到专辑「%s」", name)
	}
	ranked := rankAlbumHits(name, artist, albumOrder, func(id string) []model.Playlist { return byID[id] })
	if len(ranked) == 0 {
		return model.Playlist{}, fmt.Errorf("没有找到专辑「%s」", name)
	}
	// 平台的模糊搜索在完全没命中时会塞回一些无关专辑，这里挡掉。
	top := ranked[0]
	if qn, tn := normText(name), normText(top.Name); !strings.Contains(tn, qn) && !strings.Contains(qn, tn) {
		return model.Playlist{}, fmt.Errorf("没有找到专辑「%s」", name)
	}
	return top, nil
}

func albumTextScore(name, artist, alName, creator string) float64 {
	qn, n, c := normText(name), normText(alName), normText(creator)
	var score float64
	switch {
	case n == qn:
		score = 100
	case strings.HasPrefix(n, qn):
		score = 82
	case strings.Contains(n, qn):
		score = 68
	default:
		score = 30
	}
	// 标题里只是包含专辑名（如「周杰伦《叶惠美》吉他翻唱版」）降一档。
	if n != qn && strings.Contains(n, qn) {
		score -= 12
	}
	// 歌手对得上（歌手名出现在专辑创作者里，兼容英文名 "Jay Chou" 这类写法差异时只做加分不加分也可）。
	if artist != "" && c != "" {
		al := normText(artist)
		pa := strings.ToLower(primaryArtist(artist))
		if strings.Contains(strings.ReplaceAll(c, " ", ""), pa) || strings.Contains(c, al) {
			score += 24
		}
	}
	return score
}

func rankAlbumHits(name, artist string, order []string, get func(id string) []model.Playlist) []model.Playlist {
	prioOf := map[string]int{}
	for i, id := range order {
		prioOf[id] = i
	}
	type rankedAlbum struct {
		pl    model.Playlist
		score float64
		rrf   float64
		prio  int
		first int
	}
	merged := map[string]*rankedAlbum{}
	seq := 0
	for _, id := range order {
		hits := get(id)
		prio := prioOf[id]
		for i, pl := range hits {
			seq++
			dkey := normText(pl.Name)
			score := albumTextScore(name, artist, pl.Name, pl.Creator)
			rrf := 1.0 / (rrfK + float64(i+1))
			rec, ok := merged[dkey]
			if !ok {
				merged[dkey] = &rankedAlbum{pl: pl, score: score, rrf: rrf, prio: prio, first: seq}
				continue
			}
			rec.rrf += rrf
			if score > rec.score || (score == rec.score && prio < rec.prio) {
				rec.pl = pl
				rec.score = score
				rec.prio = prio
			}
		}
	}
	list := make([]*rankedAlbum, 0, len(merged))
	for _, r := range merged {
		list = append(list, r)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.rrf != b.rrf {
			return a.rrf > b.rrf
		}
		if a.prio != b.prio {
			return a.prio < b.prio
		}
		return a.first < b.first
	})
	out := make([]model.Playlist, 0, len(list))
	for _, r := range list {
		out = append(out, r.pl)
	}
	return out
}

type rankedPlaylist struct {
	pl    model.Playlist
	score float64
	rrf   float64
	prio  int
	first int
}

func playlistTextScore(qNorm string, tokens []string, name, creator, desc string) float64 {
	return trackTextScore(qNorm, tokens, name, creator, desc)
}

func rankPlaylistHits(keyword string, order []string, get func(id string) []model.Playlist) []model.Playlist {
	qNorm := normText(keyword)
	tokens := queryTokens(keyword)
	prioOf := map[string]int{}
	for i, id := range order {
		prioOf[id] = i
	}
	merged := map[string]*rankedPlaylist{}
	seq := 0
	for _, id := range order {
		hits := get(id)
		prio := prioOf[id]
		for i, pl := range hits {
			seq++
			dkey := normText(pl.Name)
			score := playlistTextScore(qNorm, tokens, pl.Name, pl.Creator, pl.Description)
			rrf := 1.0 / (rrfK + float64(i+1))
			rec, ok := merged[dkey]
			if !ok {
				merged[dkey] = &rankedPlaylist{pl: pl, score: score, rrf: rrf, prio: prio, first: seq}
				continue
			}
			rec.rrf += rrf
			if score > rec.score || (score == rec.score && prio < rec.prio) {
				rec.pl = pl
				rec.score = score
				rec.prio = prio
			}
		}
	}
	list := make([]*rankedPlaylist, 0, len(merged))
	for _, r := range merged {
		list = append(list, r)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.rrf != b.rrf {
			return a.rrf > b.rrf
		}
		if a.prio != b.prio {
			return a.prio < b.prio
		}
		return a.first < b.first
	})
	out := make([]model.Playlist, 0, len(list))
	for _, r := range list {
		out = append(out, r.pl)
	}
	return out
}