package source

import (
	"sort"
	"strings"
	"sync"

	"musicnet/internal/model"
)

// fallbackOrder 是所选音源解析/下载失败后，跨平台查找同曲并尝试播放的顺序（越靠前越优先）。
var fallbackOrder = []string{"kuwo", "migu", "joox", "qq", "netease", "kugou"}

const (
	fallbackPerPlatform = 2
	fallbackMaxCands    = 8
)

// AlternateSources 在其它平台按「歌名 + 主要歌手」搜索，并筛出与 track 指向同一录音的候选曲目。
// 用于所选音源解析或下载失败时自动切换音源。
// 排序：严格匹配优先（专辑一致 > 仅歌名/歌手/时长一致）→ 宽松匹配（歌手完全一致且时长差 ≤1s，
// 覆盖歌名被翻译/罗马音化的情况）→ 平台顺序 → 时长最接近。
func (m *Manager) AlternateSources(track model.Track) []model.Track {
	if track.Name == "" || track.Duration <= 0 {
		return nil
	}
	pa := primaryArtist(track.Artist)
	kw := track.Name
	if pa != "" {
		kw += " " + pa
	}
	type cand struct {
		t        model.Track
		strength int // 3=严格且专辑一致 2=严格 1=宽松（歌手一致+时长几乎相同）
		diff     int
		platRank int
	}
	var mu sync.Mutex
	var cands []cand
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for rank, id := range fallbackOrder {
		if id == track.Source {
			continue
		}
		p := m.providers[id]
		if p == nil {
			continue
		}
		wg.Add(1)
		go func(id string, rank int, p *libProvider) {
			defer wg.Done()
			collect := func(songs []model.Track, fromAlbum bool) int {
				mu.Lock()
				defer mu.Unlock()
				matched := 0
				for _, t := range songs {
					if t.Key == track.Key || seen[t.Key] {
						continue
					}
					strength := 0
					if tier := model.SameRecording(track.Name, track.Artist, track.Album, track.Duration, t.Name, t.Artist, t.Album, t.Duration); tier > 0 {
						strength = 1 + tier // 2 或 3
					} else if model.SameArtistDuration(track.Name, track.Artist, track.Duration, t.Name, t.Artist, t.Duration) {
						// 部分平台会把歌名翻译或写成罗马音（如 JOOX 的 Lのテーマ → L no Theme），按歌手+时长兜底匹配。
						strength = 1
					} else if fromAlbum && model.SameTitleDuration(track.Name, track.Duration, t.Name, t.Duration) {
						// 同一张专辑内歌名与时长一致，允许歌手简繁/署名差异。
						strength = 2
					}
					if strength == 0 {
						continue
					}
					seen[t.Key] = true
					d := t.Duration - track.Duration
					if d < 0 {
						d = -d
					}
					cands = append(cands, cand{t: t, strength: strength, diff: d, platRank: rank})
					matched++
				}
				return matched
			}
			songs, err := p.searchWindow(kw, 12)
			matched := 0
			if err == nil {
				matched = collect(songs, false)
			}
			if matched == 0 && pa != "" {
				// 多词查询在部分平台（尤其 JOOX）召回很差，退回只按歌手搜索再按同曲规则筛。
				if songs2, err2 := p.searchWindow(pa, 20); err2 == nil {
					matched += collect(songs2, false)
				}
			}
			if matched == 0 && track.Album != "" && p.alb != nil {
				// 曲库搜索对日文/冷门曲目召回差，但专辑本身完整收录：按专辑名找到专辑后逐曲匹配。
				// 例如酷我收录了整张「DEATH NOTE オリジナル・サウンドトラック」且可正常播放。
				als, err2 := p.searchAlbums(track.Album)
				if err2 == nil {
					qn := model.NormText(track.Album)
					fetched := 0
					for _, al := range als {
						if fetched >= 2 {
							break
						}
						an := model.NormText(al.Name)
						if qn == "" || an == "" {
							continue
						}
						if an != qn && !strings.Contains(an, qn) && !strings.Contains(qn, an) {
							continue
						}
						fetched++
						if ts, e := p.albumTracks(al.ID); e == nil {
							matched += collect(ts, true)
						}
					}
				}
			}
		}(id, rank, p)
	}
	wg.Wait()
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].strength != cands[j].strength {
			return cands[i].strength > cands[j].strength
		}
		if cands[i].platRank != cands[j].platRank {
			return cands[i].platRank < cands[j].platRank
		}
		if cands[i].diff != cands[j].diff {
			return cands[i].diff < cands[j].diff
		}
		return cands[i].t.Key < cands[j].t.Key
	})
	// 同一平台最多保留 fallbackPerPlatform 个候选，避免同一平台的多个重复版本挤占其它平台机会。
	out := make([]model.Track, 0, fallbackMaxCands)
	perPlat := map[string]int{}
	for _, c := range cands {
		if len(out) >= fallbackMaxCands {
			break
		}
		if perPlat[c.t.Source] >= fallbackPerPlatform {
			continue
		}
		perPlat[c.t.Source]++
		out = append(out, c.t)
	}
	return out
}
