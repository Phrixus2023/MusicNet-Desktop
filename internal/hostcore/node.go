package hostcore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// NodeEvent 是 /api/host/v1/node/events 推来的一条节点事件。
type NodeEvent struct {
	Type    string `json:"type"`
	NodeID  string `json:"node_id,omitempty"`
	Addr    string `json:"addr,omitempty"`
	Message []byte `json:"message,omitempty"`
}

// SubscribeNodeEvents 订阅宿主共享节点事件流（NDJSON）。ctx 取消后通道关闭。
// 连接断开时自动重连，重连间隔 500ms → 3s。
func (c *Client) SubscribeNodeEvents(ctx context.Context) (<-chan NodeEvent, error) {
	info, err := c.NodeInfo(ctx)
	if err != nil {
		return nil, err
	}
	if !info.OK || strings.TrimSpace(info.NodeID) == "" {
		return nil, errors.New("宿主节点不可用")
	}
	out := make(chan NodeEvent, 256)
	go func() {
		defer close(out)
		backoff := 500 * time.Millisecond
		hc := &http.Client{}
		for {
			if ctx.Err() != nil {
				return
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL("/api/host/v1/node/events"), nil)
			if err != nil {
				return
			}
			resp, err := hc.Do(req)
			if err != nil || resp.StatusCode != http.StatusOK {
				if resp != nil {
					resp.Body.Close()
				}
				if !sleepCtx(ctx, backoff) {
					return
				}
				if backoff < 3*time.Second {
					backoff *= 2
				}
				continue
			}
			backoff = 500 * time.Millisecond
			sc := bufio.NewScanner(resp.Body)
			sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
			for sc.Scan() {
				line := bytes.TrimSpace(sc.Bytes())
				if len(line) == 0 {
					continue
				}
				var ev NodeEvent
				if json.Unmarshal(line, &ev) != nil {
					continue
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					resp.Body.Close()
					return
				}
			}
			resp.Body.Close()
			if !sleepCtx(ctx, backoff) {
				return
			}
		}
	}()
	return out, nil
}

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

func (c *Client) NodeSend(ctx context.Context, nodeID string, data []byte) error {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 3*time.Second, "/api/host/v1/node/send",
		map[string]any{"node": nodeID, "data": data}, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("node/send 失败: %s", out.Error)
	}
	return nil
}

func (c *Client) NodeDial(ctx context.Context, card, addr string, timeout time.Duration) error {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	ms := int(timeout / time.Millisecond)
	if err := c.postJSONTimeout(ctx, timeout+2*time.Second, "/api/host/v1/node/dial",
		map[string]any{"card": card, "addr": addr, "timeout_ms": ms}, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("node/dial 失败: %s", out.Error)
	}
	return nil
}

func (c *Client) NodeSession(ctx context.Context, peer string) string {
	var out struct {
		OK    bool   `json:"ok"`
		State string `json:"state"`
	}
	if err := c.getJSON(ctx, "/api/host/v1/node/session?node="+QueryString(peer), &out); err != nil {
		return ""
	}
	return out.State
}

func (c *Client) AnnounceRelay(ctx context.Context, addr, id string) error {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 3*time.Second, "/api/host/v1/node/announce-relay",
		map[string]string{"addr": addr, "id": id}, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("node/announce-relay 失败: %s", out.Error)
	}
	return nil
}

func (c *Client) ProbeExternal(ctx context.Context, server string, timeout time.Duration) (string, int, error) {
	var out struct {
		OK    bool   `json:"ok"`
		IP    string `json:"ip"`
		Port  int    `json:"port"`
		Error string `json:"error"`
	}
	ms := int(timeout / time.Millisecond)
	if err := c.postJSONTimeout(ctx, timeout+2*time.Second, "/api/host/v1/node/probe-external",
		map[string]any{"server": server, "timeout_ms": ms}, &out); err != nil {
		return "", 0, err
	}
	if !out.OK {
		return "", 0, fmt.Errorf("node/probe-external 失败: %s", out.Error)
	}
	return out.IP, out.Port, nil
}

func (c *Client) PunchBlind(ctx context.Context, addr string, rounds int, gap time.Duration) (int, error) {
	var out struct {
		OK   bool `json:"ok"`
		Sent int  `json:"sent"`
	}
	if err := c.postJSONTimeout(ctx, time.Duration(rounds+1)*gap+2*time.Second, "/api/host/v1/node/punch-blind",
		map[string]any{"addr": addr, "rounds": rounds, "interval_ms": int(gap / time.Millisecond)}, &out); err != nil {
		return 0, err
	}
	return out.Sent, nil
}

// SignMessage 让宿主用共享节点身份签名（不暴露私钥）。
func (c *Client) SignMessage(ctx context.Context, message []byte) ([]byte, error) {
	var out struct {
		OK        bool   `json:"ok"`
		Signature []byte `json:"signature"`
		Error     string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/identity/sign",
		map[string]any{"message": message}, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, fmt.Errorf("宿主签名失败: %s", out.Error)
	}
	return out.Signature, nil
}

// NodeCard 让宿主用其身份生成一张带指定地址的签名见面卡。
func (c *Client) NodeCard(ctx context.Context, addrs []string, name, note string) (string, error) {
	var out struct {
		OK    bool   `json:"ok"`
		Card  string `json:"card"`
		Error string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 3*time.Second, "/api/host/v1/node/card",
		map[string]any{"addrs": addrs, "name": name, "note": note}, &out); err != nil {
		return "", err
	}
	if !out.OK {
		return "", fmt.Errorf("宿主生成见面卡失败: %s", out.Error)
	}
	return out.Card, nil
}

func (c *Client) PunchBack(ctx context.Context) (uint64, error) {
	var out struct {
		OK    bool   `json:"ok"`
		Count uint64 `json:"count"`
	}
	if err := c.getJSON(ctx, "/api/host/v1/node/punch-back", &out); err != nil {
		return 0, err
	}
	return out.Count, nil
}

func (c *Client) DialRelay(ctx context.Context, relay, card string, timeout time.Duration) (string, error) {
	var out struct {
		OK    bool   `json:"ok"`
		Peer  string `json:"peer"`
		Error string `json:"error"`
	}
	ms := int(timeout / time.Millisecond)
	if err := c.postJSONTimeout(ctx, timeout+2*time.Second, "/api/host/v1/node/dial-relay",
		map[string]any{"relay": relay, "card": card, "timeout_ms": ms}, &out); err != nil {
		return "", err
	}
	if !out.OK {
		return "", fmt.Errorf("中继拨号失败: %s", out.Error)
	}
	return out.Peer, nil
}

func (c *Client) EnableRelay(ctx context.Context) error {
	return c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/node/relay-enable", map[string]any{}, nil)
}

func (c *Client) SetRawHook(ctx context.Context, callbackURL string) error {
	return c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/node/raw-hook", map[string]string{"url": callbackURL}, nil)
}

func (c *Client) ClearRawHook(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.URL("/api/host/v1/node/raw-hook"), nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("node/raw-hook 状态 %d", resp.StatusCode)
	}
	return nil
}

// DHTStoreRaw / DHTGetRaw 直接操作宿主 DHT 存储层的已算好键（对应 dht.StoreKey 结果）。
func (c *Client) DHTStoreRaw(ctx context.Context, storeKey string, value []byte, ttl time.Duration) (bool, error) {
	sec := int(ttl / time.Second)
	if sec <= 0 {
		sec = 3600
	}
	var out struct {
		OK     bool `json:"ok"`
		Stored bool `json:"stored"`
	}
	if err := c.postJSONTimeout(ctx, 3*time.Second, "/api/host/v1/dht/raw/store",
		map[string]any{"key": storeKey, "value": value, "ttl_s": sec}, &out); err != nil {
		return false, err
	}
	return out.Stored, nil
}

func (c *Client) DHTGetRaw(ctx context.Context, storeKey string) ([]byte, bool, error) {
	var out struct {
		OK    bool   `json:"ok"`
		Found bool   `json:"found"`
		Value []byte `json:"value"`
	}
	if err := c.getJSON(ctx, "/api/host/v1/dht/raw/get?key="+QueryString(storeKey), &out); err != nil {
		return nil, false, err
	}
	return out.Value, out.Found, nil
}

func (c *Client) DHTLearn(ctx context.Context, nodeID, addr string) error {
	return c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/dht/learn",
		map[string]string{"node": nodeID, "addr": addr}, nil)
}

func (c *Client) DHTProvide(ctx context.Context, key, callbackURL string) error {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/dht/provide",
		map[string]string{"key": key, "url": callbackURL}, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("dht/provide 拒绝: %s", out.Error)
	}
	return nil
}

func (c *Client) DHTUnprovide(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete,
		c.URL("/api/host/v1/dht/provide?key="+QueryString(key)), nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dht/provide 注销状态 %d", resp.StatusCode)
	}
	return nil
}

// MDNSAnnounce 让宿主代播一条 mDNS 见面卡；返回的 stop 可停止通告。
func (c *Client) MDNSAnnounce(ctx context.Context, instance, card string, ttl time.Duration) (func(), error) {
	var out struct {
		OK    bool   `json:"ok"`
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	if err := c.postJSONTimeout(ctx, 2*time.Second, "/api/host/v1/mdns/announce",
		map[string]any{"instance": instance, "card": card, "ttl_ms": int(ttl / time.Millisecond)}, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, fmt.Errorf("mdns announce 失败: %s", out.Error)
	}
	id := out.ID
	stop := func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx2, http.MethodDelete,
			c.URL("/api/host/v1/mdns/announce?id="+QueryString(id)), nil)
		if err != nil {
			return
		}
		resp, err := c.HTTP.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}
	return stop, nil
}

type MDNSRecord struct {
	Instance string `json:"instance"`
	Card     string `json:"card"`
	From     string `json:"from"`
}

func (c *Client) MDNSBrowse(ctx context.Context, timeout time.Duration) ([]MDNSRecord, error) {
	var out struct {
		OK      bool         `json:"ok"`
		Results []MDNSRecord `json:"results"`
	}
	total := timeout + 2*time.Second
	if err := c.postJSONTimeout(ctx, total, "/api/host/v1/mdns/browse",
		map[string]any{"timeout_ms": int(timeout / time.Millisecond)}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// DoJSON 发送原始 JSON POST，返回状态码与响应体（供兼容层构造自定义请求）。
func (c *Client) DoJSON(ctx context.Context, path string, raw []byte, timeout time.Duration) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL(path), bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func (c *Client) postJSONTimeout(ctx context.Context, timeout time.Duration, path string, body any, dst any) error {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), timeout)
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
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("POST %s 状态 %d: %s", path, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if dst != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
	}
	return nil
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	ctx, cancel := context.WithTimeout(ctxOrBackground(ctx), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL(path), nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s 状态 %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
}
