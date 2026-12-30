package discovery

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
)

// ErrInvalidIndex 表示节点上报的曲目摘要长度或编码不合法。
var ErrInvalidIndex = errors.New("曲目摘要格式错误")

const (
	// IndexVersion 是节点曲目摘要（布隆过滤器）的格式版本。
	IndexVersion = 1
	// IndexBytes 是摘要过滤器的固定字节长度（16384 bit，4 个哈希位置）。
	// 约 2000 首曲目时误判率仍低于 0.3%，单节点 2KB，发现服务器内存开销很低。
	IndexBytes = 2048
	// MaxIndexBytes 是发现服务器愿意保存的摘要上限，防止异常请求撑爆内存。
	MaxIndexBytes = 4096
	indexHashes   = 4
)

func bloomPositions(key string, nbits int) [indexHashes]int {
	sum := sha256.Sum256([]byte("musicnet-index-v1\x00" + key))
	var out [indexHashes]int
	for i := 0; i < indexHashes; i++ {
		v := binary.BigEndian.Uint32(sum[i*4 : i*4+4])
		out[i] = int(v % uint32(nbits))
	}
	return out
}

// BuildBloomIndex 根据曲目键集合生成布隆过滤器摘要；集合为空时返回 nil。
func BuildBloomIndex(keys []string) []byte {
	bits := make([]byte, IndexBytes)
	nbits := len(bits) * 8
	seen := make(map[string]struct{}, len(keys))
	count := 0
	for _, raw := range keys {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		count++
		for _, pos := range bloomPositions(key, nbits) {
			bits[pos>>3] |= 1 << uint(pos&7)
		}
	}
	if count == 0 {
		return nil
	}
	return bits
}

// BloomContains 判断摘要是否可能包含某个曲目键。
func BloomContains(bits []byte, key string) bool {
	if len(bits) == 0 || strings.TrimSpace(key) == "" {
		return false
	}
	nbits := len(bits) * 8
	for _, pos := range bloomPositions(key, nbits) {
		if bits[pos>>3]&(1<<uint(pos&7)) == 0 {
			return false
		}
	}
	return true
}

// EncodeIndex 把二进制摘要编码为发现协议里的 base64 文本。
func EncodeIndex(bits []byte) string {
	if len(bits) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(bits)
}

// DecodeIndex 解码并校验发现协议里的摘要文本。
func DecodeIndex(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) < 64 || len(raw) > MaxIndexBytes {
		return nil, ErrInvalidIndex
	}
	return raw, nil
}
