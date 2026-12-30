package server

import (
	"net/http"
	"strings"
)

// RefreshSeedWhitelist 重新计算做种白名单对应的音频哈希并下发给 P2P 服务。
func (s *Server) RefreshSeedWhitelist() {
	if s == nil || s.d.P2P == nil {
		return
	}
	st := s.d.Settings.Get()
	if !st.SeedWhitelistEnabled {
		s.d.P2P.SetSeedWhitelist(false, nil)
		return
	}
	seen := map[string]bool{}
	for _, w := range s.d.Lib.SeedWhitelistPlaylists() {
		for _, t := range s.d.Lib.WhitelistPlaylistTracks(w) {
			if meta, ok := s.d.Cache.Available(t.Key); ok && meta.Hash != "" {
				seen[meta.Hash] = true
			}
		}
	}
	if st.SeedWhitelistIncludeLocal {
		for _, h := range s.d.Cache.LocalHashes() {
			seen[h] = true
		}
	}
	hashes := make([]string, 0, len(seen))
	for h := range seen {
		hashes = append(hashes, h)
	}
	s.d.P2P.SetSeedWhitelist(true, hashes)
}

func (s *Server) seedWhitelistReport() map[string]any {
	list := []map[string]any{}
	for _, w := range s.d.Lib.SeedWhitelistPlaylists() {
		list = append(list, map[string]any{"key": w.Key, "kind": w.Kind, "created_at": w.CreatedAt})
	}
	st := s.d.Settings.Get()
	enabled, count := false, 0
	if s.d.P2P != nil {
		ps := s.d.P2P.Status()
		enabled, count = ps.SeedWhitelistEnabled, ps.SeedWhitelistCount
	}
	return map[string]any{
		"playlists": list, "enabled": st.SeedWhitelistEnabled,
		"include_local":  st.SeedWhitelistIncludeLocal,
		"allowed_hashes": count, "active": enabled,
	}
}

func (s *Server) handleSeedWhitelistGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.seedWhitelistReport())
}

func (s *Server) handleSeedWhitelistToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key  string `json:"key"`
		Kind string `json:"kind"`
		On   bool   `json:"on"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少歌单 key")
		return
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		if strings.HasPrefix(key, "local:") {
			kind = "list"
		} else {
			kind = "playlist"
		}
	}
	if kind == "list" {
		if _, ok := s.d.Lib.GetList(key); !ok {
			writeErr(w, http.StatusNotFound, "我的歌单不存在")
			return
		}
	} else {
		kind = "playlist"
		if _, ok := s.d.Lib.GetPlaylist(key); !ok {
			writeErr(w, http.StatusNotFound, "歌单不存在")
			return
		}
	}
	if err := s.d.Lib.SetSeedWhitelistPlaylist(key, kind, body.On); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新做种白名单失败: "+err.Error())
		return
	}
	s.RefreshSeedWhitelist()
	if s.d.P2P != nil && s.d.Settings.Get().Seeding {
		s.d.P2P.PublishAsync()
	}
	writeJSON(w, http.StatusOK, s.seedWhitelistReport())
}
