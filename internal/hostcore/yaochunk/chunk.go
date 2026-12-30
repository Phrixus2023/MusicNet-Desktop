// Package chunk 是 MusicNet 侧内容寻址分块协议的本地实现（32KB 块 +
// SHA-256 清单 + 可选大清单分片）。不再 import yaocore；签名由宿主身份代签，
// DHT 发布/取回通过 dht Publisher/Fetcher 接口走宿主 API。
package chunk

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

const (
	ChunkSize = 32 * 1024
	// MaxManifestBytes 对齐 Yao-Core protocol.MaxRPCValue（43997）。
	MaxManifestBytes  = 43997
	MaxShards         = 1024
	maxManifestChunks = 1 << 20
)

type Manifest struct {
	FileID    string   `json:"file_id"`
	Name      string   `json:"name"`
	Size      int64    `json:"size"`
	ChunkSize int      `json:"chunk_size"`
	Chunks    []string `json:"chunks,omitempty"`
	Shards    []string `json:"shards,omitempty"`
	Entry     string   `json:"entry,omitempty"`
	Perms     []string `json:"perms,omitempty"`
	Pub       string   `json:"pub"`
	Sig       []byte   `json:"sig"`
}

func MaxBlockFor(int64) int { return ChunkSize }

func (m *Manifest) blockSize() int {
	if m.ChunkSize > 0 {
		return m.ChunkSize
	}
	return ChunkSize
}

func expectedChunks(size int64, bs int) int64 {
	if bs <= 0 {
		bs = ChunkSize
	}
	if size <= 0 {
		return 1
	}
	n := size / int64(bs)
	if size%int64(bs) != 0 {
		n++
	}
	return n
}

func (m *Manifest) SignedBody() ([]byte, error) {
	cp := *m
	cp.Sig = nil
	if len(cp.Shards) > 0 {
		cp.Chunks = nil
	}
	return json.Marshal(&cp)
}

// SignWith 用宿主代签函数签名清单。
func (m *Manifest) SignWith(sign func([]byte) ([]byte, error)) error {
	body, err := m.SignedBody()
	if err != nil {
		return err
	}
	sig, err := sign(body)
	if err != nil {
		return err
	}
	if len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("chunk: 签名长度非法")
	}
	m.Sig = sig
	return nil
}

func (m *Manifest) Verify(pub []byte) error {
	if len(pub) == 2*ed25519.PublicKeySize {
		pub = pub[ed25519.PublicKeySize:]
	}
	body, err := m.SignedBody()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), body, m.Sig) {
		return fmt.Errorf("chunk: 清单签名验证失败")
	}
	return nil
}

func Split(name string, data []byte, pub string) (*Manifest, [][]byte) {
	bs := MaxBlockFor(int64(len(data)))
	sum := sha256.Sum256(data)
	fileID := hex.EncodeToString(sum[:])
	var chunks []string
	var blocks [][]byte
	for off := 0; off < len(data) || off == 0; off += bs {
		end := off + bs
		if end > len(data) {
			end = len(data)
		}
		block := data[off:end]
		h := sha256.Sum256(block)
		chunks = append(chunks, hex.EncodeToString(h[:]))
		blocks = append(blocks, block)
		if len(data) == 0 {
			break
		}
	}
	m := &Manifest{
		FileID: fileID, Name: name, Size: int64(len(data)),
		ChunkSize: bs, Chunks: chunks, Pub: pub,
	}
	assignLayout(m)
	return m, blocks
}

func ChunkKey(blockHashHex string) string { return "chunk:" + blockHashHex }
func FileKey(fileID string) string        { return "file:" + fileID }
func ShardKey(shardID string) string      { return "shard:" + shardID }

type Fetcher interface {
	Fetch(key string) ([]byte, error)
}

type Publisher interface {
	Publish(key string, value []byte, ttl time.Duration) (int, error)
	Fetcher
}

func Publish(p Publisher, m *Manifest, blocks [][]byte, ttl time.Duration) error {
	if len(blocks) != len(m.Chunks) {
		return fmt.Errorf("chunk: 块数不匹配 %d != %d", len(blocks), len(m.Chunks))
	}
	bs := m.blockSize()
	for i, block := range blocks {
		if len(block) > bs {
			return fmt.Errorf("chunk: 第 %d 块 %d 字节超过块大小 %d", i, len(block), bs)
		}
		h := sha256.Sum256(block)
		if hex.EncodeToString(h[:]) != m.Chunks[i] {
			return fmt.Errorf("chunk: 第 %d 块哈希不匹配", i)
		}
		if _, err := p.Publish(ChunkKey(m.Chunks[i]), block, ttl); err != nil {
			return fmt.Errorf("chunk: 块 %d 发布失败: %w", i, err)
		}
	}
	if err := publishStoredManifest(p, m, ttl); err != nil {
		return err
	}
	return nil
}

func FetchManifest(p Fetcher, fileID string) (*Manifest, error) {
	raw, err := p.Fetch(FileKey(fileID))
	if err != nil || len(raw) == 0 {
		n := len(fileID)
		if n > 12 {
			n = 12
		}
		return nil, fmt.Errorf("chunk: 清单不存在 %s", fileID[:n])
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("chunk: 清单非法: %w", err)
	}
	if len(m.Shards) > 0 {
		if err := ExpandShards(p, &m); err != nil {
			return nil, err
		}
	}
	return &m, nil
}

func AssembleBlocks(p Fetcher, m *Manifest, wantID string, wantSize int64) ([]byte, error) {
	if m.Size < 0 {
		return nil, fmt.Errorf("chunk: 清单声明大小为负")
	}
	if wantID != "" && m.FileID != wantID {
		return nil, fmt.Errorf("chunk: 清单 file_id 与期望内容不符")
	}
	if wantSize >= 0 && m.Size != wantSize {
		return nil, fmt.Errorf("chunk: 清单声明大小 %d 与期望 %d 不符", m.Size, wantSize)
	}
	if wantID == "" {
		wantID = m.FileID
	}
	mc := m
	if len(m.Chunks) == 0 && len(m.Shards) > 0 {
		cp := *m
		if err := ExpandShards(p, &cp); err != nil {
			return nil, err
		}
		mc = &cp
	}
	bs := m.blockSize()
	var out []byte
	for i, ch := range mc.Chunks {
		raw, err := p.Fetch(ChunkKey(ch))
		if err != nil {
			return nil, fmt.Errorf("chunk: 第 %d 块不可达", i)
		}
		if len(raw) > bs {
			return nil, fmt.Errorf("chunk: 第 %d 块 %d 字节超过声明块大小 %d", i, len(raw), bs)
		}
		if int64(len(out))+int64(len(raw)) > m.Size {
			return nil, fmt.Errorf("chunk: 累计长度超过清单声明大小 %d", m.Size)
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != ch {
			return nil, fmt.Errorf("chunk: 第 %d 块哈希不匹配（疑似篡改/损坏）", i)
		}
		out = append(out, raw...)
	}
	sum := sha256.Sum256(out)
	if hex.EncodeToString(sum[:]) != wantID || int64(len(out)) != m.Size {
		return nil, fmt.Errorf("chunk: 整文件哈希/长度不匹配（清单与内容不一致）")
	}
	return out, nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func splitChunksIntoShards(chunks []string) ([][]byte, []string) {
	if len(chunks) == 0 {
		return nil, nil
	}
	perShard := (MaxManifestBytes - 8) / 67
	if perShard < 1 {
		perShard = 1
	}
	var blobs [][]byte
	var ids []string
	for start := 0; start < len(chunks); {
		n := perShard
		if start+n > len(chunks) {
			n = len(chunks) - start
		}
		var raw []byte
		for {
			raw, _ = json.Marshal(chunks[start : start+n])
			if len(raw) <= MaxManifestBytes || n <= 1 {
				break
			}
			n--
		}
		blobs = append(blobs, raw)
		sum := sha256.Sum256(raw)
		ids = append(ids, hex.EncodeToString(sum[:]))
		start += n
	}
	return blobs, ids
}

func assignLayout(m *Manifest) {
	m.Shards = nil
	if len(m.Chunks) == 0 {
		return
	}
	cp := *m
	cp.Sig = nil
	cp.Shards = nil
	if b, err := json.Marshal(&cp); err == nil && len(b) <= MaxManifestBytes {
		return
	}
	_, ids := splitChunksIntoShards(m.Chunks)
	m.Shards = ids
}

func wireManifestJSON(m *Manifest) ([]byte, error) {
	cp := *m
	if len(cp.Shards) > 0 {
		cp.Chunks = nil
	}
	return json.Marshal(&cp)
}

func publishStoredManifest(p Publisher, m *Manifest, ttl time.Duration) error {
	if len(m.Shards) > 0 {
		blobs, ids := splitChunksIntoShards(m.Chunks)
		if len(ids) != len(m.Shards) {
			return fmt.Errorf("chunk: 清单分片布局不一致（声明 %d 片，实际 %d 片）", len(m.Shards), len(ids))
		}
		for i, raw := range blobs {
			if ids[i] != m.Shards[i] {
				return fmt.Errorf("chunk: 清单第 %d 个分片 ID 与内容不符", i)
			}
			if _, err := p.Publish(ShardKey(ids[i]), raw, ttl); err != nil {
				return fmt.Errorf("chunk: 分片 %d 发布失败: %w", i, err)
			}
		}
	}
	data, err := wireManifestJSON(m)
	if err != nil {
		return err
	}
	if len(data) > MaxManifestBytes {
		return fmt.Errorf("chunk: 清单 %d 字节超过单帧预算 %d（块数 %d，分片数 %d）",
			len(data), MaxManifestBytes, len(m.Chunks), len(m.Shards))
	}
	_, err = p.Publish(FileKey(m.FileID), data, ttl)
	return err
}

func ExpandShards(p Fetcher, m *Manifest) error {
	if m == nil || len(m.Shards) == 0 {
		return nil
	}
	if len(m.Shards) > MaxShards {
		return fmt.Errorf("chunk: 清单分片数 %d 超过上限 %d", len(m.Shards), MaxShards)
	}
	expected := expectedChunks(m.Size, m.blockSize())
	if expected > maxManifestChunks {
		return fmt.Errorf("chunk: 清单声明块数 %d 超过上限 %d", expected, maxManifestChunks)
	}
	all := make([]string, 0, expected)
	for i, id := range m.Shards {
		if !isHex64(id) {
			return fmt.Errorf("chunk: 清单第 %d 个分片 ID 非法", i)
		}
		raw, err := p.Fetch(ShardKey(id))
		if err != nil || len(raw) == 0 {
			return fmt.Errorf("chunk: 分片 %d 不可达", i)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != id {
			return fmt.Errorf("chunk: 分片 %d 哈希不匹配", i)
		}
		var part []string
		if err := json.Unmarshal(raw, &part); err != nil {
			return fmt.Errorf("chunk: 分片 %d 非法: %v", i, err)
		}
		all = append(all, part...)
		if int64(len(all)) > expected {
			return fmt.Errorf("chunk: 分片块数超过清单声明（%d）", expected)
		}
	}
	if int64(len(all)) != expected {
		return fmt.Errorf("chunk: 清单块数 %d 与声明大小应有 %d 块不符", len(all), expected)
	}
	m.Chunks = all
	return nil
}
