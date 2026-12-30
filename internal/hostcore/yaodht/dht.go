// Package dht 是 MusicNet 侧访问统一 Yao-Core 宿主 DHT 的轻量客户端：
// 保留 MusicNet 原有的 RPC/Store/Bridge 形状，但网络与存储都由宿主维护，
// 本进程不再链接 yaocore 的 Kademlia 路由、连接或存储实现。
package dht

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"musicnet/internal/hostcore"
)

const (
	TypePing      = "ping"
	TypePong      = "pong"
	TypeFindNode  = "find_node"
	TypeFindValue = "find_value"
	TypeStore     = "store"
	K             = 20
	// PingChallengeLen 与 Yao-Core 的 DHT PING 挑战长度一致。
	PingChallengeLen = 8
)

type Node struct {
	ID   string `json:"id"`
	Addr string `json:"addr"`
}

type RPC struct {
	Type   string `json:"t"`
	From   string `json:"from"`
	Target string `json:"target,omitempty"`
	Key    string `json:"k,omitempty"`
	Value  []byte `json:"v"`
	Nodes  []Node `json:"nodes,omitempty"`
	TTL    int    `json:"ttl,omitempty"`
	Stored *bool  `json:"stored,omitempty"`
	MsgID  string `json:"id"`
	PingC  []byte `json:"pc,omitempty"`
}

func MarshalRPC(r *RPC) ([]byte, error) { return json.Marshal(r) }

func UnmarshalRPC(data []byte) (*RPC, error) {
	var r RPC
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// IsRPCMessage 判断一条明文会话消息是否是 DHT 报文（宿主已代为处理）。
func IsRPCMessage(data []byte) bool {
	r, err := UnmarshalRPC(data)
	if err != nil || r == nil {
		return false
	}
	switch r.Type {
	case TypePing, TypePong, TypeFindNode, TypeFindValue, TypeStore:
		return true
	}
	return false
}

// StoreKey 把语义键映射到 128 位 DHT 存储键（与 Yao-Core 一致）。
func StoreKey(key string) string {
	h := sha256.New()
	h.Write([]byte("YAO-DHTKEY-v0"))
	h.Write([]byte(key))
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

type LookupParams struct {
	Alpha     int
	K         int
	Timeout   time.Duration
	MaxRounds int
	FindValue bool
}

func DefaultLookupParams() LookupParams {
	return LookupParams{Alpha: 3, K: K, Timeout: 2 * time.Second, MaxRounds: 8}
}

// Store 把本地存储操作代理到宿主 DHT 存储（key 为 StoreKey 结果）。
type Store struct {
	host *hostcore.Client
}

func NewStoreFor(host *hostcore.Client) *Store { return &Store{host: host} }

// SetMaxEntries / SetMaxBytes 保留旧调用形状；容量上限由宿主统一配置。
func (s *Store) SetMaxEntries(int) {}
func (s *Store) SetMaxBytes(int)   {}

func (s *Store) Put(key string, value []byte, ttl time.Duration) bool {
	if s == nil || s.host == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ok, err := s.host.DHTStoreRaw(ctx, key, value, ttl)
	return err == nil && ok
}

func (s *Store) Get(key string) ([]byte, bool) {
	if s == nil || s.host == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	v, found, err := s.host.DHTGetRaw(ctx, key)
	if err != nil || !found {
		return nil, false
	}
	return v, true
}

// NodeBridge 是对宿主共享 DHT 桥的本地视图。
type NodeBridge struct {
	SelfID string
	Store  *Store
	host   *hostcore.Client
}

func NewBridge(selfID string, _ any, _ any, store *Store) *NodeBridge {
	var host *hostcore.Client
	if store != nil {
		host = store.host
	}
	return &NodeBridge{SelfID: selfID, Store: store, host: host}
}

func (b *NodeBridge) Learn(from, addr string) {
	if b == nil || b.host == nil || from == "" || addr == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.host.DHTLearn(ctx, from, addr)
}

// HandleMessage 在宿主模式下只做"是否 DHT 报文"的判定：真正的路由/回包
// 由宿主事件循环完成，应用侧不应重复回复。
func (b *NodeBridge) HandleMessage(_ string, msg []byte) bool {
	return IsRPCMessage(msg)
}

// Ping 与 Yao-Core NodeBridge.Ping 同语义：带随机挑战，要求 PONG 回带一致。
func (b *NodeBridge) Ping(peerIDHex string, timeout time.Duration) error {
	var challenge []byte
	if PingChallengeLen > 0 {
		challenge = make([]byte, PingChallengeLen)
		if _, err := rand.Read(challenge); err != nil {
			return fmt.Errorf("dht: 挑战随机数生成失败: %w", err)
		}
	}
	resp, err := b.Call(peerIDHex, &RPC{Type: TypePing, PingC: challenge}, timeout)
	if err != nil {
		return err
	}
	if resp == nil {
		return errors.New("dht: PING 无响应")
	}
	if challenge != nil && !bytes.Equal(resp.PingC, challenge) {
		return errors.New("dht: pong 挑战回带不符")
	}
	return nil
}

func (b *NodeBridge) Call(peer string, req *RPC, timeout time.Duration) (*RPC, error) {
	if b == nil || b.host == nil {
		return nil, errors.New("dht: 宿主未配置")
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var rpcReq struct {
		Peer      string          `json:"peer"`
		RPC       json.RawMessage `json:"rpc"`
		TimeoutMS int             `json:"timeout_ms"`
	}
	rpcReq.Peer = peer
	rpcReq.RPC = raw
	rpcReq.TimeoutMS = int(timeout / time.Millisecond)
	body, _ := json.Marshal(rpcReq)
	// 复用 hostcore 的通用 POST 比较繁琐；这里直接用宿主客户端暴露的 HTTP 接口。
	status, respBody, err := b.host.DoJSON(ctx, "/api/host/v1/dht/call", body, timeout+2*time.Second)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("dht call 状态 %d: %s", status, trimBody(respBody))
	}
	var out struct {
		OK  bool `json:"ok"`
		RPC RPC  `json:"rpc"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, errors.New("dht call 失败")
	}
	return &out.RPC, nil
}

func (b *NodeBridge) Fetch(key string, params LookupParams) ([]byte, error) {
	if b == nil || b.host == nil {
		return nil, errors.New("dht: 宿主未配置")
	}
	ctx, cancel := context.WithTimeout(context.Background(), params.Timeout*8+3*time.Second)
	defer cancel()
	req := map[string]any{
		"key": key, "timeout_ms": int(params.Timeout / time.Millisecond), "max_rounds": params.MaxRounds,
	}
	raw, _ := json.Marshal(req)
	status, respBody, err := b.host.DoJSON(ctx, "/api/host/v1/dht/fetch", raw, params.Timeout*8+3*time.Second)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("dht fetch 状态 %d: %s", status, trimBody(respBody))
	}
	var out struct {
		OK    bool   `json:"ok"`
		Value []byte `json:"value"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, errors.New("dht fetch 未命中")
	}
	if out.Value == nil {
		out.Value = []byte{}
	}
	return out.Value, nil
}

func trimBody(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return string(b)
}
