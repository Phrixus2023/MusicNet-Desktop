// Package discovery 实现 MusicNet 的公网节点发现协议与轻量发现服务器。
//
// 节点通过一个公网 HTTP 发现服务器登记自己的签名见面卡，并拉取其他在线节点；
// 同一台服务器还可以启动一个最小 STUN UDP 监听，让节点探测自己的公网 UDP
// 映射地址（写入见面卡，供公网直连使用）。
package discovery

import (
	"strings"
	"time"
)

const (
	// ProtocolVersion 是发现接口协议版本。
	ProtocolVersion = 1
	// DefaultTTL 是节点不续期后从发现列表过期的默认时长。
	DefaultTTL = 3 * time.Minute
	// MaxCardBytes 是单张见面卡的最大字节数（YAO1: 文本）。
	MaxCardBytes = 8 << 10
	// MaxPeers 是单个发现服务器默认保存的最大节点数。
	MaxPeers = 2000
	// MaxPeersPerResponse 是单次响应最多返回的节点数。
	MaxPeersPerResponse = 200
)

// ConfigResponse 是 GET /v1/config 的响应。
type ConfigResponse struct {
	Version    int    `json:"version"`
	TTLSeconds int    `json:"ttl_seconds"`
	STUN       string `json:"stun,omitempty"`
	// Relay/RelayID 是同一发现服务器附带的 Yao 中继地址与节点 ID；
	// 旧客户端会忽略这些字段，新客户端可在直连失败时经中继兜底。
	Relay   string `json:"relay,omitempty"`
	RelayID string `json:"relay_id,omitempty"`
}

// AnnounceRequest 是 POST /v1/announce 的请求体。
// Index 是可选的曲目摘要（布隆过滤器 base64）；发现服务器只保存它用于按曲目键筛选候选节点，
// 不包含曲目名称或完整目录。旧客户端不带该字段时，仍按原有发现流程工作。
type AnnounceRequest struct {
	Card  string `json:"card"`
	Index string `json:"index,omitempty"`
}

// PeerEntry 是发现服务器保存并返回给客户端的一个节点条目。
type PeerEntry struct {
	NodeID   string   `json:"node_id"`
	Name     string   `json:"name,omitempty"`
	Card     string   `json:"card"`
	Addrs    []string `json:"addrs,omitempty"`
	LastSeen int64    `json:"last_seen"` // Unix 毫秒
}

// AnnounceResponse 是 POST /v1/announce 的响应，顺带返回当前在线节点列表。
type AnnounceResponse struct {
	OK         bool        `json:"ok"`
	TTLSeconds int         `json:"ttl_seconds"`
	STUN       string      `json:"stun,omitempty"`
	Relay      string      `json:"relay,omitempty"`
	RelayID    string      `json:"relay_id,omitempty"`
	Peers      []PeerEntry `json:"peers"`
}

// PeersResponse 是 GET /v1/peers 的响应。
type PeersResponse struct {
	Peers      []PeerEntry `json:"peers"`
	TTLSeconds int         `json:"ttl_seconds"`
}

// IndexPeer 是 GET /v1/index 按曲目摘要筛出的候选节点。
type IndexPeer struct {
	NodeID   string `json:"node_id"`
	Name     string `json:"name,omitempty"`
	LastSeen int64  `json:"last_seen"`
}

// IndexResponse 是 GET /v1/index 的响应。
type IndexResponse struct {
	Peers []IndexPeer `json:"peers"`
}

// NormalizeBaseURL 规范化发现服务器地址：补齐 http:// 前缀并去掉末尾斜杠。
func NormalizeBaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "http://" + raw
	}
	return strings.TrimRight(raw, "/")
}
