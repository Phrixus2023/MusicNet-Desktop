package server

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"musicnet/internal/model"
)

var importURLRe = regexp.MustCompile(`https?://[^\s]+`)

var importablePlaylistPlatforms = map[string]bool{
	"netease": true,
	"qq":      true,
	"kugou":   true,
	"kuwo":    true,
	"migu":    true,
	"joox":    true,
	"audius":  true,
}

// handleImportPlaylist 从歌单分享链接或纯歌单 ID 导入一个在线歌单为「我的列表」。
// 请求体：{platform, input, name?}；同一平台同一歌单重复导入会更新已有列表，不重复创建。
func (s *Server) handleImportPlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		Input    string `json:"input"`
		Name     string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	platform := strings.ToLower(strings.TrimSpace(body.Platform))
	input := strings.TrimSpace(body.Input)
	if input == "" {
		writeErr(w, http.StatusBadRequest, "请粘贴歌单分享链接或输入歌单 ID")
		return
	}
	if platform != "" && !importablePlaylistPlatforms[platform] {
		writeErr(w, http.StatusBadRequest, "该音源暂不支持通过链接导入歌单")
		return
	}
	if platform == "" {
		platform = detectImportPlatform(input)
		if platform == "" {
			if resolved := resolveShortImportLink(input); resolved != "" {
				input = resolved
				platform = detectImportPlatform(resolved)
			}
		}
		if platform == "" {
			if idFromEmbeddedQuery(input) != "" || isDigitsOnly(input) {
				writeErr(w, http.StatusBadRequest, "这是纯歌单 ID，无法判断来自哪个音源，请选择音源平台后再导入")
			} else {
				writeErr(w, http.StatusBadRequest, "无法识别链接来自哪个音源，请粘贴歌单分享链接，或手动选择音源平台")
			}
			return
		}
	}
	playlistID := extractPlaylistID(platform, input)
	if playlistID == "" {
		writeErr(w, http.StatusBadRequest, "无法从这个链接中识别出歌单 ID，请确认复制的是完整歌单分享链接")
		return
	}
	tracks, err := s.d.Src.PlaylistTracks(model.Playlist{Source: platform, ID: playlistID})
	if err != nil {
		writeErr(w, http.StatusBadGateway, "获取歌单歌曲失败: "+err.Error())
		return
	}
	if len(tracks) == 0 {
		writeErr(w, http.StatusBadGateway, "歌单为空，或音源没有返回可导入的歌曲")
		return
	}
	platformName := s.d.Src.PlatformName(platform)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = platformName + "歌单 " + playlistID
	}
	cover := ""
	for _, t := range tracks {
		if t.Cover != "" {
			cover = t.Cover
			break
		}
	}
	sourceKey := model.PlaylistKey(platform, playlistID)
	updated := false
	var list model.LocalList
	if existing, ok := s.d.Lib.FindListBySource(sourceKey); ok {
		if err := s.d.Lib.ReplaceListItems(existing.Key, tracks); err != nil {
			writeErr(w, http.StatusInternalServerError, "更新列表失败: "+err.Error())
			return
		}
		if cur, ok := s.d.Lib.GetList(existing.Key); ok {
			list = cur
		} else {
			list = existing
		}
		updated = true
	} else {
		list, err = s.d.Lib.CreateList(name, cover, sourceKey, tracks)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "创建列表失败: "+err.Error())
			return
		}
	}
	s.publishPlaylists()
	s.d.Logf("[import] 从 %s 导入歌单 %s 为列表「%s」，曲目 %d 首（更新=%v）", platformName, playlistID, list.Name, list.TrackCount, updated)
	writeJSON(w, http.StatusOK, map[string]any{
		"list":          list,
		"updated":       updated,
		"playlist_id":   playlistID,
		"platform":      platform,
		"platform_name": platformName,
	})
}

// detectImportPlatform 根据歌单分享文本中的域名识别音源平台。
func detectImportPlatform(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case lower == "":
		return ""
	case strings.Contains(lower, "music.163.com"), strings.Contains(lower, "163cn.tv"):
		return "netease"
	case strings.Contains(lower, "y.qq.com"), strings.Contains(lower, "taoge.html"):
		return "qq"
	case strings.Contains(lower, "kugou.com"):
		return "kugou"
	case strings.Contains(lower, "kuwo.cn"):
		return "kuwo"
	case strings.Contains(lower, "migu.cn"):
		return "migu"
	case strings.Contains(lower, "joox.com"):
		return "joox"
	case strings.Contains(lower, "audius.co"):
		return "audius"
	}
	return ""
}

// resolveShortImportLink 跟随短链跳转，返回最终地址；失败时返回空字符串。
func resolveShortImportLink(raw string) string {
	m := importURLRe.FindString(raw)
	if m == "" {
		return ""
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(m)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.Request == nil || resp.Request.URL == nil {
		return ""
	}
	return resp.Request.URL.String()
}

func isDigitsOnly(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func extractPlaylistID(platform, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if m := importURLRe.FindString(raw); m != "" {
		raw = strings.TrimRight(m, "。，,.;；)）]】>\"'")
	} else if strings.Contains(raw, "://") {
		raw = strings.TrimRight(raw, "。，,.;；)）]】>\"'")
	}
	if !strings.Contains(raw, "://") {
		// 兼容直接粘贴的 `#/playlist?id=123` 或 `playlist?id=123` 片段。
		if id := idFromEmbeddedQuery(raw); isPlausiblePlaylistID(platform, id) {
			return id
		}
		for _, prefix := range []string{platform + ":pl:", platform + ":"} {
			if strings.HasPrefix(strings.ToLower(raw), prefix) {
				cand := raw[len(prefix):]
				if isPlausiblePlaylistID(platform, cand) {
					return cand
				}
			}
		}
		if isPlausiblePlaylistID(platform, raw) {
			return raw
		}
		// 没有 scheme 的网页链接，如 music.163.com/playlist?id=123。
		if strings.Contains(raw, ".") && strings.Contains(raw, "/") && !strings.Contains(raw, " ") {
			raw = "https://" + strings.TrimLeft(raw, "/")
		} else {
			return ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	for _, key := range []string{"id", "playlistId", "playlist_id", "specialid", "specialId"} {
		if v := strings.TrimSpace(u.Query().Get(key)); v != "" && isPlausiblePlaylistID(platform, v) {
			return v
		}
	}
	if frag := u.Fragment; frag != "" {
		if m := importURLRe.FindString(frag); m != "" {
			if id := extractPlaylistID(platform, m); id != "" {
				return id
			}
		}
		if id := idFromEmbeddedQuery(frag); isPlausiblePlaylistID(platform, id) {
			return id
		}
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if platform == "audius" {
		for i := len(segs) - 1; i >= 0; i-- {
			seg := strings.TrimSpace(segs[i])
			if j := strings.LastIndex(seg, "-"); j >= 0 {
				seg = seg[j+1:]
			}
			if isPlausiblePlaylistID(platform, seg) {
				return seg
			}
		}
	}
	for i := len(segs) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(segs[i])
		seg = strings.TrimSuffix(seg, ".html")
		seg = strings.TrimSuffix(seg, ".htm")
		if isPlausiblePlaylistID(platform, seg) {
			return seg
		}
	}
	return ""
}

func idFromEmbeddedQuery(s string) string {
	s = strings.TrimSpace(s)
	for _, key := range []string{"?id=", "&id=", "#id=", "?specialid=", "&specialid="} {
		if i := strings.Index(strings.ToLower(s), key); i >= 0 {
			v := s[i+len(key):]
			if j := strings.IndexAny(v, "&#? \t\r\n"); j >= 0 {
				v = v[:j]
			}
			if decoded, err := url.QueryUnescape(v); err == nil {
				v = decoded
			}
			v = strings.TrimSpace(v)
			if v != "" {
				return v
			}
		}
	}
	return ""
}

func isPlausiblePlaylistID(platform, s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 80 {
		return false
	}
	switch platform {
	case "joox", "audius":
		if len(s) < 4 {
			return false
		}
		for _, c := range s {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
				return false
			}
		}
		return true
	default:
		if len(s) < 4 || len(s) > 24 {
			return false
		}
		_, err := strconv.ParseUint(s, 10, 64)
		return err == nil
	}
}
