package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	mlmodel "github.com/guohuiyuan/music-lib/model"
)

// 海外补充音源：Audius、Internet Archive。
// 这些源主要提供开放/独立/公有领域音乐，不涉及商业平台 DRM 绕过。
// Free Music Archive 官方已关闭 API 并禁止热链与检索抓取，因此未注册为实时音源。

const intlAppName = "MusicNet"

func newIntlHTTP(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

func getIntlJSON(ctx context.Context, client *http.Client, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MusicNet/0.1 (desktop music player)")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("响应解析失败: %w", err)
	}
	return nil
}

// ---------- Audius ----------

type audiusSource struct {
	client *http.Client
	base   string
}

func newAudius() *audiusSource {
	return &audiusSource{
		client: newIntlHTTP(6 * time.Second),
		base:   "https://api.audius.co",
	}
}

type audiusUser struct {
	Name   string `json:"name"`
	Handle string `json:"handle"`
}

type audiusStream struct {
	URL string `json:"url"`
}

type audiusTrack struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	Duration     int            `json:"duration"`
	Artwork      map[string]any `json:"artwork"`
	Permalink    string         `json:"permalink"`
	IsStreamable bool           `json:"is_streamable"`
	IsDelete     bool           `json:"is_delete"`
	Stream       audiusStream   `json:"stream"`
	User         audiusUser     `json:"user"`
}

type audiusPlaylist struct {
	ID           string         `json:"id"`
	PlaylistName string         `json:"playlist_name"`
	Description  string         `json:"description"`
	TrackCount   int            `json:"track_count"`
	Artwork      map[string]any `json:"artwork"`
	User         audiusUser     `json:"user"`
}

func (a *audiusSource) streamURL(id string) string {
	q := url.Values{}
	q.Set("app_name", intlAppName)
	return a.base + "/v1/tracks/" + url.PathEscape(id) + "/stream?" + q.Encode()
}

func audiusArtwork(m map[string]any) string {
	for _, key := range []string{"480x480", "1000x1000", "150x150"} {
		if v, ok := m[key].(string); ok && isHTTP(v) {
			return v
		}
	}
	return ""
}

func (a *audiusSource) convertTrack(t audiusTrack) (mlmodel.Song, bool) {
	id := strings.TrimSpace(t.ID)
	name := strings.TrimSpace(t.Title)
	if id == "" || name == "" || t.IsDelete || !t.IsStreamable {
		return mlmodel.Song{}, false
	}
	artist := strings.TrimSpace(t.User.Name)
	if artist == "" {
		artist = strings.TrimSpace(t.User.Handle)
	}
	link := ""
	if strings.HasPrefix(t.Permalink, "/") {
		link = "https://audius.co" + t.Permalink
	}
	return mlmodel.Song{
		ID:       id,
		Source:   "audius",
		Name:     name,
		Artist:   artist,
		Duration: t.Duration,
		Cover:    audiusArtwork(t.Artwork),
		URL:      a.streamURL(id),
		Ext:      "mp3",
		Link:     link,
	}, true
}

func (a *audiusSource) Search(keyword string) ([]mlmodel.Song, error) {
	return a.SearchPage(keyword, 1, 30)
}

func (a *audiusSource) SearchPage(keyword string, page, pageSize int) ([]mlmodel.Song, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词为空")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	q := url.Values{}
	q.Set("query", keyword)
	q.Set("limit", strconv.Itoa(pageSize))
	q.Set("offset", strconv.Itoa((page-1)*pageSize))
	q.Set("app_name", intlAppName)
	var resp struct {
		Data []audiusTrack `json:"data"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := getIntlJSON(ctx, a.client, a.base+"/v1/tracks/search?"+q.Encode(), &resp); err != nil {
		return nil, fmt.Errorf("Audius 搜索失败: %w", err)
	}
	out := make([]mlmodel.Song, 0, len(resp.Data))
	for _, tr := range resp.Data {
		if s, ok := a.convertTrack(tr); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (a *audiusSource) GetDownloadURL(s *mlmodel.Song) (string, error) {
	if s == nil || strings.TrimSpace(s.ID) == "" {
		return "", errors.New("Audius 曲目缺少 ID")
	}
	if isHTTP(s.URL) {
		return s.URL, nil
	}
	return a.streamURL(s.ID), nil
}

func (a *audiusSource) SearchPlaylist(keyword string) ([]mlmodel.Playlist, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词为空")
	}
	q := url.Values{}
	q.Set("query", keyword)
	q.Set("limit", "20")
	q.Set("app_name", intlAppName)
	var resp struct {
		Data []audiusPlaylist `json:"data"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := getIntlJSON(ctx, a.client, a.base+"/v1/playlists/search?"+q.Encode(), &resp); err != nil {
		return nil, fmt.Errorf("Audius 歌单搜索失败: %w", err)
	}
	out := make([]mlmodel.Playlist, 0, len(resp.Data))
	for _, pl := range resp.Data {
		id := strings.TrimSpace(pl.ID)
		name := strings.TrimSpace(pl.PlaylistName)
		if id == "" || name == "" {
			continue
		}
		creator := strings.TrimSpace(pl.User.Name)
		if creator == "" {
			creator = strings.TrimSpace(pl.User.Handle)
		}
		out = append(out, mlmodel.Playlist{
			ID:          id,
			Source:      "audius",
			Name:        name,
			Cover:       audiusArtwork(pl.Artwork),
			TrackCount:  pl.TrackCount,
			Creator:     creator,
			Description: strings.TrimSpace(pl.Description),
		})
	}
	return out, nil
}

func (a *audiusSource) GetPlaylistSongs(id string) ([]mlmodel.Song, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("Audius 歌单 ID 为空")
	}
	var out []mlmodel.Song
	for page := 0; page < 5; page++ {
		q := url.Values{}
		q.Set("limit", "100")
		q.Set("offset", strconv.Itoa(page*100))
		q.Set("app_name", intlAppName)
		var resp struct {
			Data []audiusTrack `json:"data"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := getIntlJSON(ctx, a.client, a.base+"/v1/playlists/"+url.PathEscape(id)+"/tracks?"+q.Encode(), &resp)
		cancel()
		if err != nil {
			if page == 0 {
				return nil, fmt.Errorf("Audius 读取歌单失败: %w", err)
			}
			break
		}
		for _, tr := range resp.Data {
			if s, ok := a.convertTrack(tr); ok {
				out = append(out, s)
			}
		}
		if len(resp.Data) < 100 {
			break
		}
	}
	return out, nil
}

// ---------- Internet Archive ----------

type archiveSource struct {
	client *http.Client

	mu        sync.Mutex
	downUntil time.Time
}

func newArchive() *archiveSource {
	return &archiveSource{client: newIntlHTTP(2 * time.Second)}
}

// 网络不可达时短暂熔断，避免每次聚合搜索都卡在同一个超时上。
func (a *archiveSource) isTemporarilyDown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.downUntil)
}

func (a *archiveSource) markDown() {
	a.mu.Lock()
	a.downUntil = time.Now().Add(90 * time.Second)
	a.mu.Unlock()
}

func (a *archiveSource) markUp() {
	a.mu.Lock()
	a.downUntil = time.Time{}
	a.mu.Unlock()
}

type archiveSearchDoc struct {
	Identifier flexString `json:"identifier"`
	Title      flexString `json:"title"`
	Creator    flexList   `json:"creator"`
}

type archiveFile struct {
	Name    string     `json:"name"`
	Title   string     `json:"title"`
	Artist  string     `json:"artist"`
	Creator flexList   `json:"creator"`
	Format  string     `json:"format"`
	Length  flexString `json:"length"`
	Size    flexString `json:"size"`
	Private flexString `json:"private"`
}

type archiveMetadataResp struct {
	Metadata struct {
		Title   flexString `json:"title"`
		Creator flexList   `json:"creator"`
	} `json:"metadata"`
	Files []archiveFile `json:"files"`
}

func archiveEscapePath(s string) string {
	parts := strings.Split(s, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func archiveDownloadURL(identifier, name string) string {
	return "https://archive.org/download/" + url.PathEscape(identifier) + "/" + archiveEscapePath(name)
}

func archiveAudioExt(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	switch ext {
	case "mp3", "ogg", "flac", "m4a", "opus", "wav":
		return ext
	}
	return ""
}

func archiveFormatRank(format string) int {
	switch strings.TrimSpace(format) {
	case "VBR MP3":
		return 0
	case "MP3":
		return 1
	case "128Kbps MP3":
		return 2
	case "64Kbps MP3":
		return 3
	case "Ogg Vorbis":
		return 4
	case "Flac":
		return 5
	case "24bit Flac":
		return 6
	case "WAVE":
		return 7
	}
	return -1
}

func parseArchiveLength(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if !strings.Contains(s, ":") {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f < 0 {
			return 0
		}
		return int(f)
	}
	parts := strings.Split(s, ":")
	total := 0
	for _, p := range parts {
		// Archive 的 MM:SS 有时会带小数秒。
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || f < 0 {
			return 0
		}
		total = total*60 + int(f)
	}
	return total
}

func pickArchiveFiles(files []archiveFile) []archiveFile {
	type picked struct {
		f    archiveFile
		rank int
	}
	byKey := map[string]picked{}
	var order []string
	for _, f := range files {
		if strings.EqualFold(strings.TrimSpace(string(f.Private)), "true") {
			continue
		}
		if archiveAudioExt(f.Name) == "" {
			continue
		}
		rank := archiveFormatRank(f.Format)
		if rank < 0 {
			continue
		}
		title := strings.TrimSpace(f.Title)
		if title == "" {
			title = strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name))
		}
		key := strings.ToLower(title)
		// 同一首歌可能同时有 FLAC 与多档 MP3 派生文件，优先选 MP3，避免重复结果。
		if cur, ok := byKey[key]; ok {
			if rank < cur.rank {
				byKey[key] = picked{f: f, rank: rank}
			}
			continue
		}
		byKey[key] = picked{f: f, rank: rank}
		order = append(order, key)
	}
	out := make([]archiveFile, 0, len(order))
	for _, key := range order {
		out = append(out, byKey[key].f)
	}
	return out
}

func (a *archiveSource) Search(keyword string) ([]mlmodel.Song, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词为空")
	}
	if a.isTemporarilyDown() {
		return nil, errors.New("Internet Archive 暂时不可用（网络超时，稍后自动重试）")
	}
	tokens := strings.Fields(keyword)
	if len(tokens) == 0 {
		return nil, errors.New("搜索关键词为空")
	}
	for i, t := range tokens {
		t = strings.ReplaceAll(t, `"`, " ")
		t = strings.ReplaceAll(t, "\\", " ")
		tokens[i] = `"` + t + `"`
	}
	q := url.Values{}
	q.Set("q", "mediatype:(audio) AND ("+strings.Join(tokens, " AND ")+")")
	q.Set("rows", "6")
	q.Set("page", "1")
	q.Set("output", "json")
	q.Add("sort[]", "downloads desc")
	q.Add("fl[]", "identifier")
	q.Add("fl[]", "title")
	q.Add("fl[]", "creator")
	var resp struct {
		Response struct {
			Docs []archiveSearchDoc `json:"docs"`
		} `json:"response"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := getIntlJSON(ctx, a.client, "https://archive.org/advancedsearch.php?"+q.Encode(), &resp); err != nil {
		a.markDown()
		return nil, fmt.Errorf("Internet Archive 搜索失败: %w", err)
	}
	a.markUp()
	docs := resp.Response.Docs
	if len(docs) == 0 {
		return nil, nil
	}

	results := make([][]mlmodel.Song, len(docs))
	var wg sync.WaitGroup
	for i, doc := range docs {
		identifier := strings.TrimSpace(string(doc.Identifier))
		if identifier == "" {
			continue
		}
		wg.Add(1)
		go func(i int, doc archiveSearchDoc, identifier string) {
			defer wg.Done()
			var meta archiveMetadataResp
			if err := getIntlJSON(ctx, a.client, "https://archive.org/metadata/"+url.PathEscape(identifier), &meta); err != nil {
				return
			}
			itemTitle := strings.TrimSpace(string(meta.Metadata.Title))
			if itemTitle == "" {
				itemTitle = strings.TrimSpace(string(doc.Title))
			}
			if itemTitle == "" {
				itemTitle = identifier
			}
			creator := strings.Join(meta.Metadata.Creator, " / ")
			if creator == "" {
				creator = strings.Join(doc.Creator, " / ")
			}
			files := pickArchiveFiles(meta.Files)
			if len(files) > 5 {
				files = files[:5]
			}
			songs := make([]mlmodel.Song, 0, len(files))
			for _, f := range files {
				title := strings.TrimSpace(f.Title)
				if title == "" {
					title = strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name))
				}
				if title == "" || f.Name == "" {
					continue
				}
				artist := strings.TrimSpace(f.Artist)
				if artist == "" {
					artist = strings.Join(f.Creator, " / ")
				}
				if artist == "" {
					artist = creator
				}
				size, _ := strconv.ParseInt(strings.TrimSpace(string(f.Size)), 10, 64)
				ext := archiveAudioExt(f.Name)
				songs = append(songs, mlmodel.Song{
					ID:       identifier + "/" + f.Name,
					Source:   "archive",
					Name:     title,
					Artist:   artist,
					Album:    itemTitle,
					Duration: parseArchiveLength(string(f.Length)),
					Size:     size,
					Cover:    "https://archive.org/services/img/" + url.PathEscape(identifier),
					URL:      archiveDownloadURL(identifier, f.Name),
					Ext:      ext,
					Link:     "https://archive.org/details/" + url.PathEscape(identifier),
				})
			}
			results[i] = songs
		}(i, doc, identifier)
	}
	wg.Wait()
	var out []mlmodel.Song
	for _, songs := range results {
		out = append(out, songs...)
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}

func (a *archiveSource) GetDownloadURL(s *mlmodel.Song) (string, error) {
	if s == nil {
		return "", errors.New("Internet Archive 曲目为空")
	}
	if isHTTP(s.URL) {
		return s.URL, nil
	}
	id := strings.TrimSpace(s.ID)
	slash := strings.Index(id, "/")
	if slash <= 0 || slash == len(id)-1 {
		return "", errors.New("Internet Archive 曲目 ID 无效")
	}
	return archiveDownloadURL(id[:slash], id[slash+1:]), nil
}
