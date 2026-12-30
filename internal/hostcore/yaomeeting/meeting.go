// Package meeting 是 MusicNet 侧对 Yao 见面卡协议的本地实现：
// 只做卡结构/编解码/验签/地址解析，不再链接 yaocore。宿主负责身份与发卡，
// 本包用于验证对端卡、解析地址，以及在局部/测试里构造带签名的卡。
package meeting

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

const CardFormat = 1

const CardPrefix = "YAO1:"

type CardPub struct {
	Ed25519 string `json:"ed25519"`
	X25519  string `json:"x25519"`
}

type Card struct {
	Format   int      `json:"yao"`
	Name     *string  `json:"name"`
	Note     *string  `json:"note"`
	NodeID   string   `json:"node_id"`
	PowNonce uint64   `json:"pow_nonce,omitempty"`
	Pub      CardPub  `json:"pub"`
	Addrs    []string `json:"addrs"`
	TS       int64    `json:"ts"`
	Sig      string   `json:"sig"`
}

// IdentityLike 是签发见面卡所需的最小身份视图（由 hostcore 身份实现）。
type IdentityLike interface {
	NodeIDHex() string
	Ed25519PublicKey() []byte
	PowNonceValue() uint64
	SignMsg([]byte) []byte
}

func Make(id IdentityLike, addrs []string, name, note string) (*Card, error) {
	clean, err := CleanAddrList(addrs)
	if err != nil {
		return nil, err
	}
	pub := id.Ed25519PublicKey()
	if len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("meeting: 缺少 Ed25519 公钥")
	}
	x := make([]byte, 32)
	// X25519 公钥只做协议占位校验：宿主生成的卡带真实值，本地构造测试卡不参与握手。
	c := &Card{
		Format:   CardFormat,
		NodeID:   id.NodeIDHex(),
		PowNonce: id.PowNonceValue(),
		Pub: CardPub{
			Ed25519: base64.StdEncoding.EncodeToString(pub),
			X25519:  base64.StdEncoding.EncodeToString(x),
		},
		Addrs: clean,
		TS:    time.Now().UnixMilli(),
	}
	SortAddrsV6First(c.Addrs)
	if name != "" {
		c.Name = &name
	}
	if note != "" {
		c.Note = &note
	}
	canonical, err := canonicalWithoutSig(c)
	if err != nil {
		return nil, err
	}
	sig := id.SignMsg(canonical)
	if len(sig) != ed25519.SignatureSize {
		return nil, errors.New("meeting: 宿主签名不可用")
	}
	c.Sig = base64.StdEncoding.EncodeToString(sig)
	return c, nil
}

func (c *Card) Encode() (string, error) {
	body := map[string]any{
		"yao": c.Format, "name": c.Name, "note": c.Note, "node_id": c.NodeID,
		"pub": c.Pub, "addrs": c.Addrs, "ts": c.TS, "sig": c.Sig,
	}
	if c.PowNonce > 0 {
		body["pow_nonce"] = c.PowNonce
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return "", fmt.Errorf("meeting: 序列化失败: %w", err)
	}
	raw := []byte(strings.TrimRight(buf.String(), "\n"))
	return CardPrefix + b32enc.EncodeToString(raw), nil
}

func DecodeCard(text string) (*Card, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, CardPrefix) {
		return nil, fmt.Errorf("meeting: 缺少前缀 %s", CardPrefix)
	}
	raw, err := b32enc.DecodeString(strings.ToUpper(strings.TrimSpace(text[len(CardPrefix):])))
	if err != nil {
		return nil, fmt.Errorf("meeting: base32 解码失败: %w", err)
	}
	var c Card
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("meeting: JSON 解析失败: %w", err)
	}
	if err := c.Verify(); err != nil {
		return nil, err
	}
	return &c, nil
}

var b32enc = base32.StdEncoding.WithPadding(base32.NoPadding)

func (c *Card) Verify() error {
	if c.Format != CardFormat {
		return fmt.Errorf("meeting: 格式版本不符: %d", c.Format)
	}
	if len(c.NodeID) != 32 {
		return fmt.Errorf("meeting: node_id 应为 32 位 hex")
	}
	if _, err := hexDecode(c.NodeID); err != nil {
		return fmt.Errorf("meeting: node_id 不是合法 hex")
	}
	if len(c.Addrs) == 0 {
		return fmt.Errorf("meeting: addrs 应为非空列表")
	}
	edPub, err := base64.StdEncoding.DecodeString(c.Pub.Ed25519)
	if err != nil || len(edPub) != ed25519.PublicKeySize {
		return fmt.Errorf("meeting: ed25519 公钥非法")
	}
	xPub, err := base64.StdEncoding.DecodeString(c.Pub.X25519)
	if err != nil || len(xPub) != 32 {
		return fmt.Errorf("meeting: x25519 公钥非法")
	}
	sig, err := base64.StdEncoding.DecodeString(c.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("meeting: 签名非法")
	}
	canonical, err := canonicalWithoutSig(c)
	if err != nil {
		return err
	}
	if !ed25519.Verify(edPub, canonical, sig) {
		return fmt.Errorf("meeting: 见面卡签名验证失败（内容被篡改或身份不符）")
	}
	if c.PowNonce > 0 {
		id := derivePowID(edPub, c.PowNonce)
		if fmt.Sprintf("%x", id) != strings.ToLower(c.NodeID) {
			return fmt.Errorf("meeting: node_id 与工作量证明不配对")
		}
		if leadingZeroBits(id[:]) < 20 {
			return fmt.Errorf("meeting: 工作量证明难度不足")
		}
	} else {
		want := sha256.Sum256(append([]byte("YAO-NODEID-v0"), edPub...))
		if fmt.Sprintf("%x", want[:16]) != strings.ToLower(c.NodeID) {
			return fmt.Errorf("meeting: node_id 与 Ed25519 公钥不配对")
		}
	}
	return nil
}

// NodeIDLabel 与 Yao-Core protocol.NodeIDLabel 保持一致。
const NodeIDLabel = "YAO-NODEID-v0"

// NodeIDFromPub 计算 v0 node_id（前 16 字节）。
func NodeIDFromPub(pub []byte) [16]byte {
	h := sha256.New()
	h.Write([]byte(NodeIDLabel))
	h.Write(pub)
	var out [16]byte
	copy(out[:], h.Sum(nil))
	return out
}

func derivePowID(pub []byte, nonce uint64) [16]byte {
	h := sha256.New()
	h.Write([]byte("YAO-POWID-v1"))
	h.Write(pub)
	var nb [8]byte
	binary.LittleEndian.PutUint64(nb[:], nonce)
	h.Write(nb[:])
	var out [16]byte
	copy(out[:], h.Sum(nil))
	return out
}

func leadingZeroBits(b []byte) int {
	n := 0
	for _, c := range b {
		if c == 0 {
			n += 8
			continue
		}
		for bit := 7; bit >= 0; bit-- {
			if c&(1<<uint(bit)) != 0 {
				return n
			}
			n++
		}
		return n
	}
	return n
}

func (c *Card) Ed25519PublicBytes() ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(c.Pub.Ed25519)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("meeting: ed25519 公钥非法")
	}
	return b, nil
}

func (c *Card) X25519PublicBytes() ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(c.Pub.X25519)
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("meeting: x25519 公钥非法")
	}
	return b, nil
}

func canonicalWithoutSig(c *Card) ([]byte, error) {
	body := map[string]any{
		"yao": c.Format, "name": c.Name, "note": c.Note, "node_id": c.NodeID,
		"pub": c.Pub, "addrs": c.Addrs, "ts": c.TS,
	}
	if c.PowNonce > 0 {
		body["pow_nonce"] = c.PowNonce
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, fmt.Errorf("meeting: 规范化失败: %w", err)
	}
	return []byte(strings.TrimRight(buf.String(), "\n")), nil
}

func CleanAddrList(addrs []string) ([]string, error) {
	if len(addrs) == 0 {
		return nil, fmt.Errorf("meeting: 见面卡至少需要一个地址")
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		host, port, err := ParseEndpoint(a)
		if err != nil {
			return nil, fmt.Errorf("meeting: 见面卡地址非法 %q: %w", a, err)
		}
		out = append(out, FormatEndpoint(host, port))
	}
	return out, nil
}

func ParseEndpoint(text string) (string, int, error) {
	text = strings.TrimSpace(text)
	if len(text) >= 4 && strings.EqualFold(text[:4], "udp/") {
		text = text[4:]
	}
	var host, portS string
	if idx := strings.LastIndex(text, "]"); idx >= 0 {
		if !strings.HasPrefix(text, "[") || idx+1 >= len(text) || text[idx+1] != ':' {
			return "", 0, fmt.Errorf("meeting: 非法地址 %q", text)
		}
		host = text[1:idx]
		portS = text[idx+2:]
	} else {
		idx := strings.LastIndex(text, ":")
		if idx < 0 || idx == 0 {
			return "", 0, fmt.Errorf("meeting: 缺少端口 %q", text)
		}
		host = text[:idx]
		portS = text[idx+1:]
		if strings.Count(host, ":") > 1 {
			return "", 0, fmt.Errorf("meeting: IPv6 地址需写作 [addr]:port %q", text)
		}
	}
	port := 0
	for _, ch := range portS {
		if ch < '0' || ch > '9' {
			return "", 0, fmt.Errorf("meeting: 端口不是数字 %q", text)
		}
		port = port*10 + int(ch-'0')
		if port > 65535 {
			return "", 0, fmt.Errorf("meeting: 端口超界 %q", text)
		}
	}
	if port < 1 {
		return "", 0, fmt.Errorf("meeting: 端口超界 %q", text)
	}
	if net.ParseIP(host) == nil {
		return "", 0, fmt.Errorf("meeting: 主机不是合法 IP %q", host)
	}
	return host, port, nil
}

func FormatEndpoint(host string, port int) string {
	if strings.Contains(host, ":") {
		return fmt.Sprintf("udp/[%s]:%d", host, port)
	}
	return fmt.Sprintf("udp/%s:%d", host, port)
}

func SortAddrsV6First(addrs []string) {
	sort.SliceStable(addrs, func(i, j int) bool {
		hi, _, erri := ParseEndpoint(addrs[i])
		hj, _, errj := ParseEndpoint(addrs[j])
		bi := erri == nil && strings.Contains(hi, ":")
		bj := errj == nil && strings.Contains(hj, ":")
		if bi != bj {
			return bi
		}
		return false
	})
}

func hexDecode(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, errors.New("奇数长度")
	}
	out := make([]byte, len(s)/2)
	for i := range out {
		hi, ok1 := hexVal(s[i*2])
		lo, ok2 := hexVal(s[i*2+1])
		if !ok1 || !ok2 {
			return nil, errors.New("非法 hex 字符")
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
