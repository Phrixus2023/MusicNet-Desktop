package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"musicnet/internal/model"
)

// gdClient 是 GD 音乐台（api.php）的备用客户端。
//
// 接口形状（见 GDmusic 扩展）：
//
//	搜索：?types=search&source=<SRC>&name=<KW>&count=<N>&pages=<P>
//	播放：?types=url&source=<SRC>&id=<TRACK_ID>&br=<128|192|320|740|999>
//	封面：?types=pic&source=<SRC>&id=<PIC_ID>&size=<300|500>
//
// 站点在 Cloudflare 后面：不能带浏览器风格的 sec-fetch-* 头，普通 GET 即可。
type gdClient struct {
	mu  sync.RWMutex
	api string
	hc  *http.Client
}

func newGD(api string) *gdClient {
	return &gdClient{
		api: normalizeGDAPI(api),
		hc:  &http.Client{Timeout: 15 * time.Second},
	}
}

func normalizeGDAPI(api string) string {
	api = strings.TrimSpace(api)
	if api == "" {
		return "https://music-api.gdstudio.xyz/api.php"
	}
	return api
}

// SetAPI 运行时更新 GD 接口地址（设置页可改）。
func (c *gdClient) SetAPI(api string) {
	c.mu.Lock()
	c.api = normalizeGDAPI(api)
	c.mu.Unlock()
}

func (c *gdClient) base() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.api
}

// gdMeta 是 GD 来源曲目写进 Track.Raw 的描述符，解析播放地址时用。
type gdMeta struct {
	Via     string `json:"via"` // 固定 "gd"
	Source  string `json:"source"`
	ID      string `json:"id"`
	PicID   string `json:"pic_id,omitempty"`
	LyricID string `json:"lyric_id,omitempty"`
}

type gdTrackJSON struct {
	ID      flexString `json:"id"`
	Name    string     `json:"name"`
	Artist  flexList   `json:"artist"`
	Album   string     `json:"album"`
	PicID   flexString `json:"pic_id"`
	LyricID flexString `json:"lyric_id"`
	Source  string     `json:"source"`
}

func (c *gdClient) get(ctx context.Context, params url.Values) ([]byte, error) {
	u := c.base() + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GD音乐台 HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// Search 在 GD 音乐台的指定平台上搜索单曲。
func (c *gdClient) Search(ctx context.Context, gdSource, keyword string, limit int) ([]model.Track, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	q := url.Values{}
	q.Set("types", "search")
	q.Set("source", gdSource)
	q.Set("name", keyword)
	q.Set("count", fmt.Sprint(limit))
	q.Set("pages", "1")
	body, err := c.get(ctx, q)
	if err != nil {
		return nil, err
	}
	var items []gdTrackJSON
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("GD音乐台返回无法解析: %w", err)
	}
	out := make([]model.Track, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(string(it.ID))
		name := strings.TrimSpace(it.Name)
		if id == "" || name == "" {
			continue
		}
		artists := []string(it.Artist)
		meta, _ := json.Marshal(gdMeta{Via: "gd", Source: gdSource, ID: id, PicID: string(it.PicID), LyricID: string(it.LyricID)})
		cover := ""
		if pid := strings.TrimSpace(string(it.PicID)); pid != "" {
			cover = c.CoverURL(gdSource, pid)
		}
		out = append(out, model.Track{
			Key:    model.TrackKey(gdSource, id),
			Source: gdSource,
			ID:     id,
			Name:   name,
			Artist: strings.Join(artists, " / "),
			Album:  strings.TrimSpace(it.Album),
			Cover:  cover,
			Raw:    string(meta),
		})
	}
	return out, nil
}

// CoverURL 返回 GD 封面地址。
func (c *gdClient) CoverURL(gdSource, picID string) string {
	q := url.Values{}
	q.Set("types", "pic")
	q.Set("source", gdSource)
	q.Set("id", picID)
	q.Set("size", "300")
	return c.base() + "?" + q.Encode()
}

// gdQualityBR 把统一音质档位映射为 GD 的码率参数。
func gdQualityBR(quality string) int {
	switch quality {
	case "lossless":
		return 740
	case "high":
		return 320
	case "higher":
		return 192
	default:
		return 128
	}
}

// URL 向 GD 音乐台要播放地址。
func (c *gdClient) URL(ctx context.Context, gdSource, id, quality string) (string, error) {
	q := url.Values{}
	q.Set("types", "url")
	q.Set("source", gdSource)
	q.Set("id", id)
	q.Set("br", fmt.Sprint(gdQualityBR(quality)))
	body, err := c.get(ctx, q)
	if err != nil {
		return "", err
	}
	var out struct {
		URL string `json:"url"`
		BR  int    `json:"br"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("GD音乐台 url 响应无法解析: %w", err)
	}
	u := strings.TrimSpace(out.URL)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("GD音乐台没有返回可用播放地址（可能未开放或版权受限）")
	}
	return u, nil
}

// flexString 同时接受 JSON 字符串与数字。
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	*f = flexString(strings.Trim(s, `"`))
	return nil
}

// flexList 同时接受 JSON 字符串与字符串数组。
type flexList []string

func (f *flexList) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == "" {
		*f = nil
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var v []flexString
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		out := make([]string, 0, len(v))
		for _, x := range v {
			out = append(out, string(x))
		}
		*f = out
		return nil
	}
	var v flexString
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v == "" {
		*f = nil
	} else {
		*f = []string{string(v)}
	}
	return nil
}