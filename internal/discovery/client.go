package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 4 << 20

// Client 是发现服务器的 HTTP 客户端。
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient 创建一个带默认超时的发现客户端。
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: NormalizeBaseURL(baseURL),
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) endpoint(path string) string {
	base := NormalizeBaseURL(c.BaseURL)
	if base == "" {
		return ""
	}
	return base + path
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	if c == nil || NormalizeBaseURL(c.BaseURL) == "" {
		return fmt.Errorf("未配置公网发现服务器")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path), reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MusicNet-Discovery/1")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errBody) == nil && strings.TrimSpace(errBody.Error) != "" {
			return fmt.Errorf("发现服务器返回 %d: %s", resp.StatusCode, strings.TrimSpace(errBody.Error))
		}
		return fmt.Errorf("发现服务器返回 HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析发现服务器响应失败: %w", err)
	}
	return nil
}

// Config 拉取发现服务器配置（TTL 与 STUN 地址）。
func (c *Client) Config(ctx context.Context) (*ConfigResponse, error) {
	var out ConfigResponse
	if err := c.do(ctx, http.MethodGet, "/v1/config", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Announce 向发现服务器登记（或续期）本机签名见面卡，并取回其他在线节点。
func (c *Client) Announce(ctx context.Context, card string) (*AnnounceResponse, error) {
	return c.AnnounceWithIndex(ctx, card, nil)
}

// AnnounceWithIndex 在登记见面卡时附带曲目摘要（布隆过滤器），供其他节点快速筛选候选来源。
// index 为空时与旧版登记请求一致，兼容尚未升级的发现服务器。
func (c *Client) AnnounceWithIndex(ctx context.Context, card string, index []byte) (*AnnounceResponse, error) {
	req := AnnounceRequest{Card: card}
	if len(index) > 0 {
		req.Index = EncodeIndex(index)
	}
	var out AnnounceResponse
	if err := c.do(ctx, http.MethodPost, "/v1/announce", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LocateIndex 询问发现服务器哪些在线节点的曲目摘要可能包含 key。
// 旧版发现服务器没有 /v1/index 接口时会返回错误，调用方应回落到逐个节点查目录。
func (c *Client) LocateIndex(ctx context.Context, key, exclude string, limit int) (*IndexResponse, error) {
	q := url.Values{}
	q.Set("key", strings.TrimSpace(key))
	if strings.TrimSpace(exclude) != "" {
		q.Set("exclude", strings.TrimSpace(exclude))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out IndexResponse
	if err := c.do(ctx, http.MethodGet, "/v1/index?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Peers 拉取发现服务器上的在线节点。
func (c *Client) Peers(ctx context.Context, exclude string, limit int) (*PeersResponse, error) {
	q := url.Values{}
	if strings.TrimSpace(exclude) != "" {
		q.Set("exclude", strings.TrimSpace(exclude))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v1/peers"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out PeersResponse
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
