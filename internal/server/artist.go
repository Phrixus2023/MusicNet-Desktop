package server

import (
	"net/http"
	"strings"

	"musicnet/internal/artist"
)

// handleArtistLinks 解析并返回歌手主页链接（本地绑定 + MusicBrainz + 网易云歌手页）。
func (s *Server) handleArtistLinks(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌手名")
		return
	}
	if s.d.Artists == nil {
		writeJSON(w, http.StatusOK, map[string]any{"artist": artist.CleanName(name), "avatar": "", "links": []artist.Link{}})
		return
	}
	p := s.d.Artists.Get(r.Context(), name)
	links := p.Links
	if links == nil {
		links = []artist.Link{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"artist":     p.Name,
		"avatar":     p.Avatar,
		"links":      links,
		"updated_at": p.UpdatedAt,
	})
}

// handleArtistActivity 返回歌手近期全网动态（新闻资讯 + 近期发行作品）。
func (s *Server) handleArtistActivity(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌手名")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	if s.d.Artists == nil {
		writeJSON(w, http.StatusOK, artist.Activity{Name: artist.CleanName(name), News: []artist.ActivityItem{}, Releases: []artist.ReleaseItem{}})
		return
	}
	a := s.d.Artists.Activity(r.Context(), name, refresh)
	writeJSON(w, http.StatusOK, a)
}

// handleArtistLinkBind 为歌手绑定一个本地主页链接（博客 / 微博 / B站 / 官网等）。
func (s *Server) handleArtistLinkBind(w http.ResponseWriter, r *http.Request) {
	if s.d.Artists == nil {
		writeErr(w, http.StatusServiceUnavailable, "歌手主页服务不可用")
		return
	}
	var req struct {
		Name  string `json:"name"`
		URL   string `json:"url"`
		Label string `json:"label"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌手名")
		return
	}
	p, err := s.d.Artists.AddLink(req.Name, req.URL, req.Label)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	links := p.Links
	if links == nil {
		links = []artist.Link{}
	}
	s.d.Logf("[artist] %s 绑定主页: %s", p.Name, strings.TrimSpace(req.URL))
	writeJSON(w, http.StatusOK, map[string]any{
		"artist":     p.Name,
		"avatar":     p.Avatar,
		"links":      links,
		"updated_at": p.UpdatedAt,
	})
}
