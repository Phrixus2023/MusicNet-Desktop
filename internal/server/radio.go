package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"musicnet/internal/radio"
)

const radioUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"

var (
	// 直播流客户端不设整体超时（长连接），仅限制建连 / 响应头等待时间。
	radioStreamClient = &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   4 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 5 * time.Second,
			IdleConnTimeout:       60 * time.Second,
			DisableCompression:    true,
		},
	}
	// HLS 清单与分片需要整体超时，避免卡死占用资源。
	radioFetchClient = &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second,
			IdleConnTimeout:       60 * time.Second,
			DisableCompression:    true,
		},
	}
	radioURLKey   = make([]byte, 32)
	hlsURIAttrRe  = regexp.MustCompile(`URI="([^"]+)"`)
	radioCatOrder = []string{"新闻", "音乐", "交通", "经济", "文艺", "曲艺", "综合", "生活", "外语"}
)

func init() {
	_, _ = rand.Read(radioURLKey)
}

func setRadioHeaders(req *http.Request) {
	req.Header.Set("User-Agent", radioUA)
	req.Header.Set("Accept", "*/*")
}

// ---------- 电台目录 ----------

func (s *Server) handleRadioStations(w http.ResponseWriter, r *http.Request) {
	stations := radio.All()
	seenSource := map[string]bool{}
	seenCat := map[string]bool{}
	sources := make([]string, 0, 16)
	catsPresent := map[string]bool{}
	for _, st := range stations {
		if !seenSource[st.Source] {
			seenSource[st.Source] = true
			sources = append(sources, st.Source)
		}
		if !seenCat[st.Category] {
			seenCat[st.Category] = true
			catsPresent[st.Category] = true
		}
	}
	categories := make([]string, 0, len(catsPresent))
	for _, c := range radioCatOrder {
		if catsPresent[c] {
			categories = append(categories, c)
			delete(catsPresent, c)
		}
	}
	for _, st := range stations {
		if catsPresent[st.Category] {
			delete(catsPresent, st.Category)
			categories = append(categories, st.Category)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stations":   stations,
		"sources":    sources,
		"categories": categories,
	})
}

// ---------- 直连 MP3/AAC 直播流代理 ----------

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

type openedDirect struct {
	resp    *http.Response
	first   []byte
	release context.CancelFunc
}

// openDirectCandidate 连接一条上游直播线路，并在交出响应前预读首包音频，
// 避免上游只回响应头却长期不出数据时浏览器一直空等。
func openDirectCandidate(parent context.Context, rawURL string) (*openedDirect, error) {
	ctx, cancel := context.WithCancel(parent)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	setRadioHeaders(req)
	resp, err := radioStreamClient.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || strings.Contains(ct, "text/html") || strings.Contains(ct, "json") {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	buf := make([]byte, 16*1024)
	timer := time.AfterFunc(4*time.Second, cancel)
	n, rerr := 0, error(nil)
	for n == 0 && rerr == nil {
		n, rerr = resp.Body.Read(buf)
	}
	timer.Stop()
	if n == 0 || ctx.Err() != nil {
		_ = resp.Body.Close()
		cancel()
		if rerr != nil {
			return nil, rerr
		}
		return nil, fmt.Errorf("上游未返回音频数据")
	}
	first := make([]byte, n)
	copy(first, buf[:n])
	return &openedDirect{resp: resp, first: first, release: cancel}, nil
}

func (s *Server) handleRadioStream(w http.ResponseWriter, r *http.Request) {
	st, ok := radio.Find(r.PathValue("id"))
	if !ok {
		http.Error(w, "电台不存在", http.StatusNotFound)
		return
	}
	var cands []radio.Stream
	for _, c := range st.Streams {
		if c.Kind == "direct" {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		http.Error(w, "该电台需要使用 HLS 线路播放", http.StatusBadRequest)
		return
	}

	flusher, _ := w.(http.Flusher)
	headersWritten := false
	failCount := 0
	idx := 0
	lastErr := ""

	for {
		if r.Context().Err() != nil {
			return
		}
		c := cands[idx%len(cands)]
		idx++
		opened, err := openDirectCandidate(r.Context(), c.URL)
		if err != nil {
			lastErr = err.Error()
			if !headersWritten {
				failCount++
				if failCount >= len(cands) {
					s.d.Logf("[radio] %s 直播源不可用: %s", st.Name, lastErr)
					http.Error(w, "电台直播源暂时不可用", http.StatusBadGateway)
					return
				}
				continue
			}
			failCount++
			if failCount >= 6 {
				return
			}
			if !sleepCtx(r.Context(), 450*time.Millisecond) {
				return
			}
			continue
		}

		if !headersWritten {
			ct := opened.resp.Header.Get("Content-Type")
			if !strings.HasPrefix(strings.ToLower(ct), "audio/") {
				ct = "audio/mpeg"
			}
			h := w.Header()
			h.Set("Content-Type", ct)
			h.Set("Cache-Control", "no-store, no-cache, must-revalidate")
			h.Set("Pragma", "no-cache")
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			if flusher != nil {
				flusher.Flush()
			}
			headersWritten = true
			failCount = 0
		}

		got := int64(0)
		if _, werr := w.Write(opened.first); werr != nil {
			_ = opened.resp.Body.Close()
			opened.release()
			return
		}
		got += int64(len(opened.first))
		if flusher != nil {
			flusher.Flush()
		}

		buf := make([]byte, 16*1024)
		for {
			n, rerr := opened.resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					_ = opened.resp.Body.Close()
					opened.release()
					return
				}
				got += int64(n)
				if flusher != nil {
					flusher.Flush()
				}
			}
			if rerr != nil {
				break
			}
		}
		_ = opened.resp.Body.Close()
		opened.release()
		if got > 0 {
			failCount = 0
		} else {
			failCount++
			if failCount >= 6 {
				return
			}
		}
		// 直播流正常情况下不应结束；上游断开时短暂等待，用下一条线路继续写同一响应。
		if !sleepCtx(r.Context(), 350*time.Millisecond) {
			return
		}
	}
}

// ---------- HLS 直播代理（m3u8 重写 + 分片/密钥代理） ----------

func signHLS(stationID, target string) string {
	mac := hmac.New(sha256.New, radioURLKey)
	mac.Write([]byte(stationID))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(target))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func verifyHLS(stationID, target, sig string) bool {
	if target == "" || sig == "" {
		return false
	}
	want := signHLS(stationID, target)
	return hmac.Equal([]byte(want), []byte(sig))
}

func hlsResourceURL(stationID, target string) string {
	return "/api/radio/hls/" + stationID + "/res?u=" + url.QueryEscape(target) + "&s=" + signHLS(stationID, target)
}

func resolveHLSURL(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "skd:") {
		return ""
	}
	ru, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ru)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

// rewriteHLSPlaylist 把 m3u8 里的分片 / 子清单 / 密钥地址改写成本地签名代理地址。
func rewriteHLSPlaylist(text string, base *url.URL, stationID string) string {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			lines[i] = ""
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if strings.Contains(trimmed, `URI="`) {
				lines[i] = hlsURIAttrRe.ReplaceAllStringFunc(trimmed, func(m string) string {
					sub := hlsURIAttrRe.FindStringSubmatch(m)[1]
					abs := resolveHLSURL(base, sub)
					if abs == "" {
						return m
					}
					return `URI="` + hlsResourceURL(stationID, abs) + `"`
				})
			} else {
				lines[i] = trimmed
			}
			continue
		}
		abs := resolveHLSURL(base, trimmed)
		if abs == "" {
			lines[i] = trimmed
			continue
		}
		lines[i] = hlsResourceURL(stationID, abs)
	}
	return strings.Join(lines, "\n")
}

func (s *Server) handleRadioHLSManifest(w http.ResponseWriter, r *http.Request) {
	st, ok := radio.Find(r.PathValue("id"))
	if !ok {
		http.Error(w, "电台不存在", http.StatusNotFound)
		return
	}
	var cands []radio.Stream
	for _, c := range st.Streams {
		if c.Kind == "hls" {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		http.Error(w, "该电台没有可用的 HLS 线路", http.StatusBadRequest)
		return
	}

	var body []byte
	var base *url.URL
	lastErr := ""
	for _, c := range cands {
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
		if err == nil {
			setRadioHeaders(req)
			var resp *http.Response
			resp, err = radioFetchClient.Do(req)
			if err == nil {
				if resp.StatusCode == http.StatusOK {
					b, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
					if rerr == nil && bytes.Contains(b, []byte("#EXTM3U")) && resp.Request != nil && resp.Request.URL != nil {
						body = b
						base = resp.Request.URL
						_ = resp.Body.Close()
						cancel()
						break
					}
					lastErr = "清单内容无效"
				} else {
					lastErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
				}
				_ = resp.Body.Close()
			} else {
				lastErr = err.Error()
			}
		} else {
			lastErr = err.Error()
		}
		cancel()
	}
	if body == nil || base == nil {
		s.d.Logf("[radio] %s HLS 清单不可用: %s", st.Name, lastErr)
		http.Error(w, "电台直播源暂时不可用", http.StatusBadGateway)
		return
	}

	out := rewriteHLSPlaylist(string(body), base, st.ID)
	h := w.Header()
	h.Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
	h.Set("Cache-Control", "no-store, no-cache, must-revalidate")
	h.Set("Pragma", "no-cache")
	h.Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, out)
}

func (s *Server) handleRadioHLSResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	target := r.URL.Query().Get("u")
	sig := r.URL.Query().Get("s")
	if _, ok := radio.Find(id); !ok {
		http.Error(w, "电台不存在", http.StatusNotFound)
		return
	}
	if !verifyHLS(id, target, sig) {
		http.Error(w, "无效的资源地址", http.StatusForbidden)
		return
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		http.Error(w, "无效的资源地址", http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "无效的资源地址", http.StatusBadRequest)
		return
	}
	setRadioHeaders(req)
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := radioFetchClient.Do(req)
	if err != nil {
		http.Error(w, "上游资源获取失败", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		http.Error(w, "上游资源获取失败", http.StatusBadGateway)
		return
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "video/mp2t"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		h.Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		h.Set("Content-Range", cr)
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		h.Set("Accept-Ranges", ar)
	}
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
