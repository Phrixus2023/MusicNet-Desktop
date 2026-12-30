// Package hostcore 是 MusicNet 接入统一 Yao-Core 宿主的轻量客户端。
//
// 它不 import yaocore 任何内部包，只读宿主写出的 runtime.json 并通过
// /api/host/v1/* 回环 HTTP 契约通信。当前阶段用于：
//   - 发现并校验本机活着的 Yao 宿主（yaod all / ui / apphost）；
//   - 启动时声明 MusicNet 应用、退出时撤回；
//   - 预留节点/DHT 能力调用（NodeInfo / DHTCall 等），供后续替换
//     internal/p2p 的直接 import。
package hostcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const APIVersion = "v1"

// RuntimeInfo 是宿主 runtime.json 的最小子集（schema v1）。
type RuntimeInfo struct {
	OK           bool     `json:"ok"`
	Schema       int      `json:"schema_version"`
	APIVersion   string   `json:"api_version"`
	Version      string   `json:"version"`
	CoreVersion  string   `json:"core_version"`
	Mode         string   `json:"mode"`
	Capabilities []string `json:"capabilities"`
	NodeID       string   `json:"node_id"`
	HTTP         string   `json:"http"`
	UDPPort      int      `json:"udp_port"`
	Role         string   `json:"role"`
	Card         string   `json:"card"`
	PID          int      `json:"pid"`
	StartedMs    int64    `json:"started_ms"`
}

// AppClaim 是宿主 /apps/declare 的请求体形状（与 hostapi.AppClaim 对齐）。
type AppClaim struct {
	ID    string   `json:"id"`
	Ver   string   `json:"ver,omitempty"`
	Name  string   `json:"name,omitempty"`
	Tags  []string `json:"tags,omitempty"`
	Needs []string `json:"needs,omitempty"`
}

// Client 指向一个已校验存活的统一宿主。
type Client struct {
	RuntimePath string
	Runtime     RuntimeInfo
	BaseURL     string
	HTTP        *http.Client
	// LaunchedPID 非 0 表示该宿主是由本进程 EnsureLocal 拉起的侧车。
	LaunchedPID int
}

type healthResp struct {
	OK         bool   `json:"ok"`
	APIVersion string `json:"api_version"`
	Mode       string `json:"mode"`
	NodeID     string `json:"node_id"`
}

// Discover 在显式路径 / YAO_RUNTIME 环境变量 / 当前目录 runtime.json 中
// 寻找活着的统一宿主；找不到或宿主不健康返回错误，调用方应降级继续运行。
func Discover(ctx context.Context, explicitPath string) (*Client, error) {
	candidates := runtimeCandidates(explicitPath)
	var lastErr error
	for _, p := range candidates {
		c, err := probeRuntime(ctx, p)
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("未找到 runtime.json")
	}
	return nil, lastErr
}

func runtimeCandidates(explicit string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err == nil {
			p = abs
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if strings.TrimSpace(explicit) != "" {
		add(explicit)
		return out
	}
	add(os.Getenv("YAO_RUNTIME"))
	add("runtime.json")
	return out
}

func probeRuntime(ctx context.Context, path string) (*Client, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读 runtime.json 失败: %w", err)
	}
	var rt RuntimeInfo
	if err := json.Unmarshal(raw, &rt); err != nil {
		return nil, fmt.Errorf("runtime.json 解析失败: %w", err)
	}
	if !rt.OK || strings.TrimSpace(rt.HTTP) == "" || strings.TrimSpace(rt.APIVersion) == "" {
		return nil, errors.New("runtime.json 不是有效宿主记录")
	}
	base := "http://" + strings.TrimSpace(rt.HTTP)
	hc := &http.Client{Timeout: 1200 * time.Millisecond}
	c := &Client{RuntimePath: path, Runtime: rt, BaseURL: base, HTTP: hc}
	if _, err := c.Health(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) URL(path string) string {
	return c.BaseURL + path
}

func (c *Client) ctxOrDefault(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, 2*time.Second)
}

// Health 校验宿主存活与 API 版本。
func (c *Client) Health(ctx context.Context) (*healthResp, error) {
	ctx, cancel := c.ctxOrDefault(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL("/api/host/v1/health"), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("宿主 /health 不可达: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("宿主 /health 状态 %d", resp.StatusCode)
	}
	var h healthResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&h); err != nil {
		return nil, err
	}
	if !h.OK || strings.TrimSpace(h.APIVersion) == "" {
		return nil, errors.New("宿主 /health 响应不是 Yao 统一宿主")
	}
	if h.APIVersion != APIVersion {
		return nil, fmt.Errorf("宿主 API 版本 %q 不兼容（需要 %s）", h.APIVersion, APIVersion)
	}
	return &h, nil
}

func (c *Client) postJSON(ctx context.Context, path string, body any, dst any) error {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), 2*time.Second)
	defer cancel()
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL(path), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("POST %s 状态 %d", path, resp.StatusCode)
	}
	if dst != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst)
	}
	return nil
}

func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// Declare 向宿主声明/刷新 MusicNet 应用。
func (c *Client) Declare(ctx context.Context, claim AppClaim) error {
	if strings.TrimSpace(claim.ID) == "" {
		return errors.New("app id 不能为空")
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := c.postJSON(ctx, "/api/host/v1/apps/declare", claim, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("宿主拒绝声明: %s", out.Error)
	}
	return nil
}

// Withdraw 撤回应用声明。
func (c *Client) Withdraw(ctx context.Context, id string) error {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := c.postJSON(ctx, "/api/host/v1/apps/withdraw", map[string]string{"id": id}, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("宿主拒绝撤回: %s", out.Error)
	}
	return nil
}

// NodeInfo 读取宿主共享节点的身份与端口（后续 p2p 迁移用）。
type NodeInfo struct {
	OK          bool   `json:"ok"`
	APIVersion  string `json:"api_version"`
	NodeID      string `json:"node_id"`
	UDPPort     int    `json:"udp_port"`
	Card        string `json:"card"`
	HasBridge   bool   `json:"has_bridge"`
	HasIdentity bool   `json:"has_identity"`
}

func (c *Client) NodeInfo(ctx context.Context) (*NodeInfo, error) {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL("/api/host/v1/node/info"), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("node/info 状态 %d", resp.StatusCode)
	}
	var info NodeInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info); err != nil {
		return nil, err
	}
	if !info.OK {
		return nil, errors.New("node/info 返回 ok=false")
	}
	return &info, nil
}

// QueryString 把语义键安全地拼进查询串（测试/后续 DHT 客户端复用）。
func QueryString(key string) string { return url.QueryEscape(key) }
