package source

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	mlmodel "github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/utils"

	"musicnet/internal/model"
)

// ---------- 歌词 ----------

// libProvider 取一首歌的歌词原文。
func (p *libProvider) lyricRaw(t model.Track) (string, error) {
	if p.lrc == nil {
		return "", errors.New("音源不支持歌词")
	}
	var song mlmodel.Song
	if t.Raw != "" {
		_ = json.Unmarshal([]byte(t.Raw), &song)
	}
	if song.ID == "" {
		song.ID = t.ID
	}
	song.Source = p.id
	if song.Name == "" {
		song.Name = t.Name
	}
	if song.Artist == "" {
		song.Artist = t.Artist
	}
	if song.Album == "" {
		song.Album = t.Album
	}
	if song.Duration == 0 {
		song.Duration = t.Duration
	}
	text, err := p.lrc.GetLyrics(&song)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("歌词为空")
	}
	return text, nil
}

// Lyric 获取歌词（LRC 风格文本）。先查曲目自身音源，失败再到其它主流平台按「歌名 + 歌手」匹配同名歌曲取歌词。
func (m *Manager) Lyric(t model.Track) (text string, from string, err error) {
	if p := m.providers[t.Source]; p != nil && p.lrc != nil {
		if s, e := p.lyricRaw(t); e == nil && strings.TrimSpace(s) != "" {
			return s, p.id, nil
		}
	}
	kw := strings.TrimSpace(t.Name)
	pa := primaryArtist(t.Artist)
	if pa != "" {
		kw += " " + pa
	}
	qn := normText(t.Name)
	pal := strings.ToLower(pa)
	for _, id := range albumOrder {
		if id == t.Source {
			continue
		}
		p := m.providers[id]
		if p == nil || p.lrc == nil {
			continue
		}
		ps, ok := p.pagedSongProvider()
		if !ok {
			continue
		}
		songs, e := ps.SearchPage(kw, 1, 5)
		if e != nil {
			continue
		}
		for i := range songs {
			s := songs[i]
			if normText(s.Name) != qn {
				continue
			}
			ar := strings.ToLower(s.Artist)
			if pal != "" && !strings.Contains(strings.ReplaceAll(ar, " ", ""), pal) && !strings.Contains(ar, normText(t.Artist)) {
				continue
			}
			s.Source = id
			if s.Duration == 0 {
				s.Duration = t.Duration
			}
			if s.Name == "" {
				s.Name = t.Name
			}
			if s.Artist == "" {
				s.Artist = t.Artist
			}
			if lrc, le := p.lrc.GetLyrics(&s); le == nil && strings.TrimSpace(lrc) != "" {
				return lrc, id, nil
			}
			break // 同名同歌手的只试第一条
		}
	}
	return "", "", errors.New("暂未找到这首歌的歌词")
}

// ---------- 评论（网易云音乐）----------

// Comment 是一条评论（只保留展示需要的字段）。
type Comment struct {
	ID        string `json:"id,omitempty"`
	User      string `json:"user"`
	Avatar    string `json:"avatar,omitempty"`
	Content   string `json:"content"`
	Likes     int    `json:"likes"`
	Time      int64  `json:"time"` // 秒级时间戳
	Hot       bool   `json:"hot,omitempty"`
	RepliedTo string `json:"replied_to,omitempty"`
}

// CommentsResult 是某首歌的评论聚合结果。
type CommentsResult struct {
	Total     int       `json:"total"`
	Hot       []Comment `json:"hot"`
	Comments  []Comment `json:"comments"`
	More      bool      `json:"more"`
	NeteaseID string    `json:"netease_id,omitempty"`
	Note      string    `json:"note,omitempty"`
}

type commentCacheEntry struct {
	res CommentsResult
	at  time.Time
}

const commentCacheTTL = 10 * time.Minute

// neteaseSongID 把任意平台的曲目映射到网易云歌曲 ID，用于拉取评论：
//  1. 本身就是网易云曲目：直接用；
//  2. 网易云搜索「歌名 + 歌手」找同名同歌手的版本；
//  3. 用专辑名在网易云搜到同名专辑，再从专辑曲目里按歌名匹配（网易云部分歌曲搜不到但专辑里还在）。
func (m *Manager) neteaseSongID(t model.Track) string {
	if t.Source == "netease" && strings.TrimSpace(t.ID) != "" {
		return t.ID
	}
	if m.ne == nil {
		return ""
	}
	qn := normText(t.Name)
	pa := primaryArtist(t.Artist)
	pal := strings.ToLower(pa)
	artistOK := func(artist string) bool {
		if pal == "" {
			return true
		}
		a := strings.ToLower(artist)
		return strings.Contains(strings.ReplaceAll(a, " ", ""), pal) || strings.Contains(a, normText(t.Artist))
	}
	// 2) 直接搜索
	kw := strings.TrimSpace(t.Name)
	if pa != "" {
		kw += " " + pa
	}
	if songs, err := m.ne.SearchPage(kw, 1, 8); err == nil {
		for _, s := range songs {
			if normText(s.Name) == qn && artistOK(s.Artist) && s.ID != "" {
				return s.ID
			}
		}
	}
	// 3) 专辑映射
	if strings.TrimSpace(t.Album) != "" {
		akw := strings.TrimSpace(t.Album)
		if pa != "" {
			akw += " " + pa
		}
		if als, err := m.ne.SearchAlbum(akw); err == nil {
			for _, al := range als {
				if normText(al.Name) != normText(t.Album) {
					continue
				}
				if pal != "" && !artistOK(al.Creator) {
					continue
				}
				songs, e := m.ne.GetAlbumSongs(al.ID)
				if e != nil {
					continue
				}
				for _, s := range songs {
					if normText(s.Name) == qn && s.ID != "" {
						return s.ID
					}
				}
				return "" // 同名专辑里没有这首歌，不再继续找别的同名专辑
			}
		}
	}
	return ""
}

type neCommentUser struct {
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatarUrl"`
}

type neComment struct {
	CommentID  int64         `json:"commentId"`
	User       neCommentUser `json:"user"`
	Content    string        `json:"content"`
	LikedCount int           `json:"likedCount"`
	Time       int64         `json:"time"`
	BeReplied  []struct {
		User    neCommentUser `json:"user"`
		Content string        `json:"content"`
	} `json:"beReplied"`
}

// Comments 获取歌曲评论（网易云热门评论 + 最新评论），结果在内存中缓存 10 分钟。
func (m *Manager) Comments(t model.Track, limit int) (CommentsResult, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	nid := m.neteaseSongID(t)
	if nid == "" {
		return CommentsResult{Note: "这首歌暂时匹配不到评论"}, errors.New("no comment source")
	}
	m.cmu.Lock()
	if c, ok := m.commentMem[nid]; ok && time.Since(c.at) < commentCacheTTL {
		m.cmu.Unlock()
		return c.res, nil
	}
	m.cmu.Unlock()

	api := fmt.Sprintf("https://music.163.com/api/v1/resource/comments/R_SO_4_%s?limit=%d&offset=0", url.QueryEscape(nid), limit)
	body, err := utils.Get(api,
		utils.WithHeader("Referer", "https://music.163.com/"),
		utils.WithHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"),
		utils.WithRandomIPHeader(),
	)
	if err != nil {
		return CommentsResult{NeteaseID: nid, Note: "评论加载失败"}, err
	}
	if len(body) > 4*1024*1024 {
		return CommentsResult{NeteaseID: nid, Note: "评论数据过大"}, errors.New("comments too large")
	}
	var resp struct {
		Code        int         `json:"code"`
		Total       int         `json:"total"`
		More        bool        `json:"more"`
		HotComments []neComment `json:"hotComments"`
		Comments    []neComment `json:"comments"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return CommentsResult{NeteaseID: nid, Note: "评论解析失败"}, err
	}
	if resp.Code != http.StatusOK && resp.Code != 200 {
		return CommentsResult{NeteaseID: nid, Note: "评论接口返回异常"}, fmt.Errorf("netease comments code %d", resp.Code)
	}
	conv := func(c neComment, hot bool) Comment {
		out := Comment{
			ID:      fmt.Sprintf("%d", c.CommentID),
			User:    c.User.Nickname,
			Avatar:  c.User.Avatar,
			Content: strings.TrimSpace(c.Content),
			Likes:   c.LikedCount,
			Time:    c.Time / 1000,
			Hot:     hot,
		}
		if len(c.BeReplied) > 0 && c.BeReplied[0].User.Nickname != "" {
			out.RepliedTo = c.BeReplied[0].User.Nickname
		}
		if out.User == "" {
			out.User = "匿名用户"
		}
		return out
	}
	res := CommentsResult{Total: resp.Total, More: resp.More, NeteaseID: nid, Hot: []Comment{}, Comments: []Comment{}}
	seen := map[string]bool{}
	for _, c := range resp.HotComments {
		if strings.TrimSpace(c.Content) == "" {
			continue
		}
		cc := conv(c, true)
		res.Hot = append(res.Hot, cc)
		seen[cc.ID] = true
	}
	for _, c := range resp.Comments {
		if strings.TrimSpace(c.Content) == "" {
			continue
		}
		cc := conv(c, false)
		if seen[cc.ID] {
			continue
		}
		res.Comments = append(res.Comments, cc)
	}
	m.cmu.Lock()
	m.commentMem[nid] = commentCacheEntry{res: res, at: time.Now()}
	m.cmu.Unlock()
	return res, nil
}