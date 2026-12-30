// Package cache 实现按内容寻址的音乐缓存库，它同时也是 Yao 网络共享目录。
//
// 目录结构（ShareDir）：
//
//	catalog.json            曲目索引（trackKey → 哈希/大小/元数据/分段）
//	audio/<sha256>.p0 …     音频文件，每段 ≤ 16MB（Yao chunk 层单文件上限约 21MB）
//
// 同一份数据只存一份：本地播放直接按段读取（支持拖动进度的 Range 请求），
// P2P 分享时每个分段与 catalog.json 各自作为一个内容寻址对象发布到 Yao 网络。
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"musicnet/internal/fingerprint"
	"musicnet/internal/model"
)

const (
	// PartSize 是音频分段大小：Yao chunk 层分块清单单文件上限约 21MB，
	// 16MB 一段（512 块，清单约 34KB）留足余量。
	PartSize = 16 << 20
	// MaxTrackBytes 是单曲上限（覆盖常见 FLAC / 24bit 音频）。
	MaxTrackBytes = 160 << 20
	// MaxParts 与 MaxTrackBytes 匹配（160MB / 16MB = 10 段）。
	MaxParts = 12
)

// Part 是音频的一个分段。
type Part struct {
	Path string `json:"path"` // 相对 ShareDir 的路径（正斜杠）
	Hash string `json:"hash"` // 分段 SHA-256 hex
	Size int64  `json:"size"`
}

// Meta 是一首已缓存曲目的索引元数据（同时是 P2P 目录条目）。
type Meta struct {
	Key      string `json:"key"`
	Hash     string `json:"hash"` // 整段音频 SHA-256 hex（内容寻址地址）
	Size     int64  `json:"size"`
	Ext      string `json:"ext"`
	Title    string `json:"title,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
	Duration int    `json:"duration,omitempty"`
	Bitrate  int    `json:"bitrate,omitempty"`
	Quality  string `json:"quality,omitempty"`
	Source   string `json:"source,omitempty"`
	TrackID  string `json:"track_id,omitempty"`
	Parts    []Part `json:"parts"`
	AddedAt  int64  `json:"added_at"`
	// LastAccessAt 是最近一次本地播放 / P2P 供块的时间（毫秒）；容量上限触发自动淘汰时按此做 LRU 排序。
	LastAccessAt int64 `json:"last_access_at,omitempty"`
	// Fingerprint 是可选的音频能量指纹（由 ffmpeg 解码采样提取），用于跨音源同曲识别。
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Catalog 是整个共享目录的索引（catalog.json）。
type Catalog struct {
	Version   int              `json:"version"`
	Node      string           `json:"node"`
	UpdatedAt int64            `json:"updated_at"`
	Tracks    map[string]*Meta `json:"tracks"`
}

// ErrCacheLimit 表示下载缓存目录已达到用户设置的容量上限，拒绝新增缓存曲目。
var ErrCacheLimit = errors.New("缓存目录已达到容量上限")

// Store 管理缓存目录与 catalog.json。
// Dir 下除托管缓存（audio/ + catalog.json）外，还可以摆放用户自己的音乐文件；
// 这些文件不复制、不改名，按内容哈希登记进 catalog，并由本地曲库索引（local_library.json）记录位置。
type Store struct {
	Dir string
	mu  sync.Mutex
	cat *Catalog
	// ext 是外部本地文件（不归缓存托管）的音频哈希 → 源文件信息；由 local_library.json 重建。
	ext map[string]ExtInfo
	// localFiles 记录已扫描过的目录内音频文件（相对路径 → 哈希/大小/mtime），用于增量扫描。
	localFiles map[string]LocalFileState
	// maxBytes 是托管缓存（audio/ 目录）的容量上限，0 表示不限。
	maxBytes int64
	// protect 返回不应被自动淘汰的曲目键集合（收藏、歌单、最近播放等，由上层注入）。
	protect func() map[string]bool
	// pins 记录当前正在播放 / 读取的音频哈希，自动淘汰时跳过。
	pins map[string]int
	// 运行期统计：播放准备的缓存查询命中/未命中，以及 LRU 自动/手动淘汰数量与释放字节。
	hits         int64
	misses       int64
	evictions    int64
	evictedBytes int64
}

// CacheCounters 是缓存运行期统计快照。
type CacheCounters struct {
	Hits         int64 `json:"hits"`
	Misses       int64 `json:"misses"`
	Evictions    int64 `json:"evictions"`
	EvictedBytes int64 `json:"evicted_bytes"`
}

// RecordLookup 记录一次播放准备阶段的缓存命中/未命中。
func (s *Store) RecordLookup(hit bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if hit {
		s.hits++
	} else {
		s.misses++
	}
	s.mu.Unlock()
}

// Counters 返回缓存运行期统计。
func (s *Store) Counters() CacheCounters {
	if s == nil {
		return CacheCounters{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return CacheCounters{Hits: s.hits, Misses: s.misses, Evictions: s.evictions, EvictedBytes: s.evictedBytes}
}

// Open 打开（或初始化）缓存目录。
func Open(dir, node string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "audio"), 0o755); err != nil {
		return nil, err
	}
	s := &Store{Dir: dir, cat: &Catalog{Version: 1, Node: node, Tracks: map[string]*Meta{}}, ext: map[string]ExtInfo{}, localFiles: map[string]LocalFileState{}, pins: map[string]int{}}
	catPath := filepath.Join(dir, "catalog.json")
	raw, err := os.ReadFile(catPath)
	switch {
	case err == nil:
		var cat Catalog
		if jerr := json.Unmarshal(raw, &cat); jerr == nil && cat.Version >= 1 {
			if cat.Tracks == nil {
				cat.Tracks = map[string]*Meta{}
			}
			if cat.Version == 0 {
				cat.Version = 1
			}
			s.cat = &cat
		} else {
			// 损坏的索引留档，不阻塞启动（音频分段仍可被重新 Add 复用）。
			_ = os.WriteFile(catPath+".bad", raw, 0o644)
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	s.loadLocalIndexLocked()
	changed := s.cat.Node != node || s.cat.Version == 0
	s.cat.Version = 1
	s.cat.Node = node
	if changed {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// DirPath 返回当前生效的缓存目录（并发安全）。
func (s *Store) DirPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Dir
}

// Node 返回当前索引里记录的本机节点 ID。
func (s *Store) Node() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cat.Node
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cat, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.Dir, "catalog.json"), data)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Add 把音频写入缓存并登记到 catalog。返回最终元数据与被写出的分段。
// 同一首（同 Key）重复添加相同内容时保留原 AddedAt。
func (s *Store) Add(data []byte, m Meta) (*Meta, error) {
	if strings.TrimSpace(m.Key) == "" {
		return nil, errors.New("cache: 缺少曲目键")
	}
	if len(data) == 0 {
		return nil, errors.New("cache: 音频数据为空")
	}
	if len(data) > MaxTrackBytes {
		return nil, fmt.Errorf("cache: 音频过大（%.1f MB，上限 %d MB）", float64(len(data))/(1<<20), MaxTrackBytes>>20)
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	s.mu.Lock()
	defer s.mu.Unlock()

	// 若这份音频已经以用户本地文件的形式登记过，直接复用外部文件，不再复制一份到 audio/。
	var parts []Part
	reuseExt := s.extSourceOKLocked(hash, int64(len(data)))
	if !reuseExt {
		// 容量上限：同一份内容已作为托管缓存存在时不新增磁盘占用，允许登记别名；
		// 只有真正新增托管文件时才检查上限（不自动删除已有缓存）。
		alreadyManaged := false
		if old, ok := s.byHashLocked(hash); ok && old != nil {
			if _, isExt := s.ext[old.Hash]; !isExt && s.partsExistLocked(old) {
				alreadyManaged = true
			}
		}
		if !alreadyManaged && s.maxBytes > 0 {
			size := int64(len(data))
			if size > s.maxBytes {
				return nil, fmt.Errorf("%w（单曲 %s 超过容量上限 %s）", ErrCacheLimit, formatCacheBytes(size), formatCacheBytes(s.maxBytes))
			}
			used := s.managedBytesLocked()
			if used+size > s.maxBytes {
				if _, err := s.makeRoomLocked(size); err != nil {
					return nil, err
				}
			}
		}
	}
	for i, off := 0, 0; off < len(data); i++ {
		end := off + PartSize
		if end > len(data) {
			end = len(data)
		}
		chunk := data[off:end]
		ph := sha256.Sum256(chunk)
		rel := fmt.Sprintf("audio/%s.p%d", hash, i)
		if !reuseExt {
			abs := filepath.Join(s.Dir, filepath.FromSlash(rel))
			if st, err := os.Stat(abs); err != nil || st.Size() != int64(len(chunk)) {
				if err := writeAtomic(abs, chunk); err != nil {
					return nil, err
				}
			}
		}
		parts = append(parts, Part{Path: rel, Hash: hex.EncodeToString(ph[:]), Size: int64(len(chunk))})
		off = end
	}

	meta := m
	meta.Key = strings.TrimSpace(meta.Key)
	meta.Hash = hash
	meta.Size = int64(len(data))
	meta.Ext = NormalizeExt(meta.Ext)
	meta.Parts = parts
	if meta.AddedAt == 0 {
		meta.AddedAt = time.Now().UnixMilli()
	}
	if old, ok := s.cat.Tracks[meta.Key]; ok && old != nil && old.Hash == hash && old.AddedAt != 0 {
		meta.AddedAt = old.AddedAt
	}
	if meta.LastAccessAt == 0 {
		meta.LastAccessAt = time.Now().UnixMilli()
	}
	if meta.Fingerprint == "" {
		if old, ok := s.byHashLocked(hash); ok && old != nil {
			meta.Fingerprint = old.Fingerprint
		}
	}
	s.cat.Tracks[meta.Key] = &meta
	s.cat.UpdatedAt = time.Now().UnixMilli()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := meta
	cp.Parts = append([]Part(nil), parts...)
	return &cp, nil
}

// Lookup 按键查目录条目（不检查磁盘分段是否完整）。
func (s *Store) Lookup(key string) (*Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.cat.Tracks[key]
	if !ok || m == nil {
		return nil, false
	}
	cp := *m
	cp.Parts = append([]Part(nil), m.Parts...)
	return &cp, true
}

// AddAlias 把新的曲目键登记到已有音频哈希上（复用同一份分段文件与指纹），用于同曲跨源/指纹复用。
func (s *Store) AddAlias(m Meta, existingHash string) (*Meta, error) {
	if strings.TrimSpace(m.Key) == "" {
		return nil, errors.New("cache: 缺少曲目键")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var base *Meta
	if old := s.cat.Tracks[m.Key]; old != nil && old.Hash == existingHash {
		base = old
	}
	if base == nil {
		for _, v := range s.cat.Tracks {
			if v != nil && v.Hash == existingHash && s.partsExistLocked(v) {
				base = v
				break
			}
		}
	}
	if base == nil || !s.partsExistLocked(base) {
		return nil, errors.New("cache: 目标音频不存在或不完整")
	}
	meta := *base
	meta.Key = strings.TrimSpace(m.Key)
	meta.Title = m.Title
	meta.Artist = m.Artist
	meta.Album = m.Album
	meta.Duration = m.Duration
	meta.Source = m.Source
	meta.TrackID = m.TrackID
	if m.Quality != "" {
		meta.Quality = m.Quality
	}
	if meta.Ext == "" {
		meta.Ext = NormalizeExt(m.Ext)
	}
	meta.Parts = append([]Part(nil), base.Parts...)
	meta.AddedAt = time.Now().UnixMilli()
	meta.LastAccessAt = meta.AddedAt
	meta.Fingerprint = base.Fingerprint
	s.cat.Tracks[meta.Key] = &meta
	s.cat.UpdatedAt = time.Now().UnixMilli()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := meta
	cp.Parts = append([]Part(nil), meta.Parts...)
	return &cp, nil
}

// SetFingerprint 给同一音频哈希的所有目录条目写入指纹（已存在相同指纹时跳过）。
func (s *Store) SetFingerprint(hash, fp string) error {
	if strings.TrimSpace(hash) == "" || strings.TrimSpace(fp) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, m := range s.cat.Tracks {
		if m != nil && m.Hash == hash && m.Fingerprint != fp {
			m.Fingerprint = fp
			changed = true
		}
	}
	if !changed {
		return nil
	}
	s.cat.UpdatedAt = time.Now().UnixMilli()
	return s.saveLocked()
}

// FingerprintCount 返回已计算指纹的音频哈希数量。
func (s *Store) FingerprintCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, m := range s.cat.Tracks {
		if m != nil && m.Fingerprint != "" && !seen[m.Hash] {
			seen[m.Hash] = true
		}
	}
	return len(seen)
}

// FingerprintTrack 是通过音频指纹判定为同一录音的一个曲目键条目。
type FingerprintTrack struct {
	Key         string `json:"key"`
	Hash        string `json:"hash"`
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Quality     string `json:"quality,omitempty"`
	Source      string `json:"source,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// FingerprintGroup 是一组音频指纹相同（同一录音 / 同曲不同源）的曲目。
type FingerprintGroup struct {
	Fingerprint string             `json:"fingerprint"`
	Tracks      []FingerprintTrack `json:"tracks"`
}

// FingerprintGroups 返回包含多个曲目键的指纹分组，用于「重复歌曲 / 同曲不同源」整理。
func (s *Store) FingerprintGroups() []FingerprintGroup {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	byFP := map[string][]FingerprintTrack{}
	for _, m := range s.cat.Tracks {
		if m == nil || m.Fingerprint == "" || m.Key == "" || m.Hash == "" {
			continue
		}
		byFP[m.Fingerprint] = append(byFP[m.Fingerprint], FingerprintTrack{
			Key: m.Key, Hash: m.Hash, Title: m.Title, Artist: m.Artist,
			Quality: m.Quality, Source: m.Source, Fingerprint: m.Fingerprint,
		})
	}
	var out []FingerprintGroup
	for fp, list := range byFP {
		if len(list) < 2 {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
		out = append(out, FingerprintGroup{Fingerprint: fp, Tracks: list})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Fingerprint < out[j].Fingerprint })
	return out
}

// UnfingerprintedHashes 返回尚未计算指纹且有本地音频的哈希列表（每个哈希仅返回一次）。
func (s *Store) UnfingerprintedHashes() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, m := range s.cat.Tracks {
		if m == nil || m.Hash == "" || m.Fingerprint != "" || seen[m.Hash] {
			continue
		}
		if !s.partsExistLocked(m) {
			continue
		}
		seen[m.Hash] = true
		out = append(out, m.Hash)
	}
	return out
}

// Suffix 返回某个音频哈希在缓存中的文件后缀（如 mp3 / flac），未知时返回空串。
func (s *Store) Suffix(hash string) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if info, ok := s.ext[hash]; ok {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(info.Path)), ".")
		if ext != "" {
			return ext
		}
	}
	if m, ok := s.byHashLocked(hash); ok {
		return strings.TrimPrefix(strings.ToLower(m.Ext), ".")
	}
	return ""
}

// FindByFingerprint 在本地缓存中查找与给定指纹相似的已有音频（跳过 excludeHash），返回其元数据。
func (s *Store) FindByFingerprint(fp, excludeHash string) (*Meta, bool) {
	if s == nil || strings.TrimSpace(fp) == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Meta
	for _, m := range s.cat.Tracks {
		if m == nil || m.Fingerprint == "" || m.Hash == excludeHash || !s.partsExistLocked(m) {
			continue
		}
		if !fingerprint.Similar(fp, m.Fingerprint) {
			continue
		}
		if best == nil || m.LastAccessAt > best.LastAccessAt {
			cp := *m
			cp.Parts = append([]Part(nil), m.Parts...)
			best = &cp
		}
	}
	return best, best != nil
}

// LocalHashes 返回本地曲库外部文件（非托管缓存）对应的音频哈希列表。
func (s *Store) LocalHashes() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, m := range s.cat.Tracks {
		if m == nil || m.Hash == "" || seen[m.Hash] {
			continue
		}
		if m.Source == "local" || strings.HasPrefix(m.Key, "local:") {
			seen[m.Hash] = true
			out = append(out, m.Hash)
		}
	}
	return out
}

// Remove 从本地缓存删除一首曲目：删除目录条目，并在没有其他条目引用同一音频哈希时删除磁盘分段文件。
// 返回是否删掉了目录条目与释放的字节数；文件删除失败（例如被占用）时保留目录条目并返回错误。
func (s *Store) Remove(key string) (removed bool, freed int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.cat.Tracks[key]
	if !ok || m == nil {
		return false, 0, nil
	}
	shared := false
	for k, o := range s.cat.Tracks {
		if k != key && o != nil && o.Hash == m.Hash {
			shared = true
			break
		}
	}
	_, extBacked := s.ext[m.Hash]
	if !shared && !extBacked {
		for _, p := range m.Parts {
			abs := filepath.Join(s.Dir, filepath.FromSlash(p.Path))
			if e := os.Remove(abs); e != nil && !os.IsNotExist(e) {
				return false, 0, fmt.Errorf("删除缓存文件失败（可能正在被占用）: %w", e)
			}
			freed += p.Size
		}
	}
	delete(s.cat.Tracks, key)
	if extBacked && !shared {
		// 外部本地曲目只从索引中移除，绝不删除用户自己的文件。
		delete(s.ext, m.Hash)
		for rel, st := range s.localFiles {
			if st.Hash == m.Hash {
				delete(s.localFiles, rel)
			}
		}
		_ = s.saveLocalIndexLocked()
	}
	s.cat.UpdatedAt = time.Now().UnixMilli()
	if err := s.saveLocked(); err != nil {
		return true, freed, err
	}
	return true, freed, nil
}

// FindSameRecording 在本地目录中查找与给定元数据指向同一录音的其它曲目（跨音源同曲复用）。
// 只返回分段文件完整可读的条目；优先专辑一致的条目，其次时长差最小。
func (s *Store) FindSameRecording(title, artist, album string, duration int, excludeKey string) (*Meta, bool) {
	if strings.TrimSpace(title) == "" || duration <= 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Meta
	bestTier, bestDiff := 0, 0
	for k, m := range s.cat.Tracks {
		if m == nil || k == excludeKey {
			continue
		}
		tier := model.SameRecording(title, artist, album, duration, m.Title, m.Artist, m.Album, m.Duration)
		if tier == 0 || !s.partsExistLocked(m) {
			continue
		}
		diff := m.Duration - duration
		if diff < 0 {
			diff = -diff
		}
		if best == nil || tier > bestTier || (tier == bestTier && diff < bestDiff) ||
			(tier == bestTier && diff == bestDiff && k < best.Key) {
			best = m
			bestTier = tier
			bestDiff = diff
		}
	}
	if best == nil {
		return nil, false
	}
	cp := *best
	cp.Parts = append([]Part(nil), best.Parts...)
	return &cp, true
}

// Available 返回本地确实可直接播放的曲目（目录有条目且分段文件齐全）。
func (s *Store) Available(key string) (*Meta, bool) {
	m, ok := s.Lookup(key)
	if !ok || !s.partsExist(m) {
		return nil, false
	}
	return m, true
}

func (s *Store) partsExist(m *Meta) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.partsExistLocked(m)
}

func (s *Store) partsExistLocked(m *Meta) bool {
	if m == nil || len(m.Parts) == 0 || m.Size <= 0 {
		return false
	}
	if ext, ok := s.ext[m.Hash]; ok {
		// 外部本地曲目：核对源文件大小与修改时间，文件被改动/移走后先判不可用，等待重新扫描。
		st, err := os.Stat(ext.Path)
		if err != nil {
			return false
		}
		if st.Size() != m.Size || st.Size() != ext.Size || st.ModTime().UnixMilli() != ext.MTime {
			return false
		}
		var total int64
		for _, p := range m.Parts {
			if p.Size <= 0 {
				return false
			}
			total += p.Size
		}
		return total == m.Size
	}
	var total int64
	for _, p := range m.Parts {
		st, err := os.Stat(filepath.Join(s.Dir, filepath.FromSlash(p.Path)))
		if err != nil || st.Size() != p.Size {
			return false
		}
		total += p.Size
	}
	return total == m.Size && total > 0
}

// ByHash 按音频哈希查任意一个目录条目。
func (s *Store) ByHash(hash string) (*Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byHashLocked(hash)
}

func (s *Store) byHashLocked(hash string) (*Meta, bool) {
	for _, m := range s.cat.Tracks {
		if m != nil && m.Hash == hash {
			cp := *m
			cp.Parts = append([]Part(nil), m.Parts...)
			return &cp, true
		}
	}
	return nil, false
}

// SetMaxBytes 设置托管缓存容量上限（字节）；<=0 表示不限。
// 修改本身不立即删除文件，调用 EnforceLimit 可按新上限主动清理。
func (s *Store) SetMaxBytes(n int64) {
	if n < 0 {
		n = 0
	}
	s.mu.Lock()
	s.maxBytes = n
	s.mu.Unlock()
}

// SetProtector 设置自动淘汰时的保护集合回调（例如收藏歌曲、我的歌单、最近播放）。
func (s *Store) SetProtector(fn func() map[string]bool) {
	s.mu.Lock()
	s.protect = fn
	s.mu.Unlock()
}

// PinHash / UnpinHash 在读取或播放某个音频期间避免它被自动淘汰。
func (s *Store) PinHash(hash string) {
	if hash == "" {
		return
	}
	s.mu.Lock()
	if s.pins == nil {
		s.pins = map[string]int{}
	}
	s.pins[hash]++
	s.mu.Unlock()
}

func (s *Store) UnpinHash(hash string) {
	if hash == "" {
		return
	}
	s.mu.Lock()
	if s.pins[hash] <= 1 {
		delete(s.pins, hash)
	} else {
		s.pins[hash]--
	}
	s.mu.Unlock()
}

// TouchByHash 更新某个音频所有目录条目的最近访问时间（LRU 排序依据）。
// 这里只更新内存索引，后续 Add/Remove/EnforceLimit 保存目录时自然落盘。
func (s *Store) TouchByHash(hash string) bool {
	if hash == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.touchHashLocked(hash)
}

func (s *Store) touchHashLocked(hash string) bool {
	now := time.Now().UnixMilli()
	changed := false
	for _, m := range s.cat.Tracks {
		if m != nil && m.Hash == hash {
			if now > m.LastAccessAt {
				m.LastAccessAt = now
			}
			changed = true
		}
	}
	return changed
}

// MaxBytes 返回当前托管缓存容量上限（0 = 不限）。
func (s *Store) MaxBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxBytes
}

// ManagedBytes 返回下载缓存（audio/ 目录内托管文件）当前占用的字节数。
func (s *Store) ManagedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.managedBytesLocked()
}

func (s *Store) managedBytesLocked() int64 {
	entries, err := os.ReadDir(filepath.Join(s.Dir, "audio"))
	if err != nil {
		return 0
	}
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, ierr := e.Info(); ierr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total
}

type evictCandidate struct {
	hash     string
	keys     []string
	accessAt int64
	addedAt  int64
	size     int64
}

func (s *Store) protectSetLocked() map[string]bool {
	if s.protect == nil {
		return nil
	}
	return s.protect()
}

func metaAccessTime(m *Meta) int64 {
	if m == nil {
		return 0
	}
	if m.LastAccessAt > 0 {
		return m.LastAccessAt
	}
	return m.AddedAt
}

// evictCandidatesLocked 返回按 LRU 排序的可淘汰音频哈希组（同一哈希的多个别名作为一组），
// 以及可释放的总字节数。收藏 / 歌单 / 最近播放等保护键与当前 pins 中的音频不会被选中。
func (s *Store) evictCandidatesLocked() ([]evictCandidate, int64) {
	protected := s.protectSetLocked()
	groups := map[string]*evictCandidate{}
	groupProtected := map[string]bool{}
	for key, m := range s.cat.Tracks {
		if m == nil || m.Hash == "" || len(m.Parts) == 0 || m.Size <= 0 {
			continue
		}
		if _, isExt := s.ext[m.Hash]; isExt {
			continue
		}
		g := groups[m.Hash]
		if g == nil {
			g = &evictCandidate{hash: m.Hash, size: m.Size}
			groups[m.Hash] = g
		}
		g.keys = append(g.keys, key)
		if at := metaAccessTime(m); at > g.accessAt {
			g.accessAt = at
		}
		if m.AddedAt > g.addedAt {
			g.addedAt = m.AddedAt
		}
		if (protected != nil && protected[key]) || s.pins[m.Hash] > 0 {
			groupProtected[m.Hash] = true
		}
	}
	out := make([]evictCandidate, 0, len(groups))
	var total int64
	for hash, g := range groups {
		if groupProtected[hash] {
			continue
		}
		out = append(out, *g)
		total += g.size
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].accessAt != out[j].accessAt {
			return out[i].accessAt < out[j].accessAt
		}
		if out[i].addedAt != out[j].addedAt {
			return out[i].addedAt < out[j].addedAt
		}
		return out[i].hash < out[j].hash
	})
	return out, total
}

// evictHashLocked 删除一个音频哈希对应的全部目录条目及其托管分段文件。
func (s *Store) evictHashLocked(hash string) (removed int, freed int64, err error) {
	var ref *Meta
	var keys []string
	for key, m := range s.cat.Tracks {
		if m == nil || m.Hash != hash {
			continue
		}
		if ref == nil {
			ref = m
			ref.Parts = append([]Part(nil), m.Parts...)
		}
		keys = append(keys, key)
	}
	if ref == nil {
		return 0, 0, nil
	}
	if _, isExt := s.ext[hash]; isExt {
		return 0, 0, nil
	}
	for _, p := range ref.Parts {
		abs := filepath.Join(s.Dir, filepath.FromSlash(p.Path))
		if e := os.Remove(abs); e != nil && !os.IsNotExist(e) {
			// 文件被占用时保留该条目，跳过此候选让调用方尝试下一首。
			return 0, 0, e
		}
		freed += p.Size
	}
	for _, key := range keys {
		delete(s.cat.Tracks, key)
	}
	s.cat.UpdatedAt = time.Now().UnixMilli()
	s.evictions++
	s.evictedBytes += freed
	return len(keys), freed, nil
}

// makeRoomLocked 在写入新音频前按 LRU 自动清理非保护缓存，直到腾出 need 字节。
func (s *Store) makeRoomLocked(need int64) (int64, error) {
	used := s.managedBytesLocked()
	if s.maxBytes <= 0 || used+need <= s.maxBytes {
		return 0, nil
	}
	needFree := used + need - s.maxBytes
	cands, total := s.evictCandidatesLocked()
	if total < needFree {
		return 0, s.cacheLimitErrLocked(used)
	}
	var freed int64
	for _, c := range cands {
		if freed >= needFree {
			break
		}
		_, f, err := s.evictHashLocked(c.hash)
		if err != nil {
			continue
		}
		freed += f
	}
	if freed > 0 {
		if err := s.saveLocked(); err != nil {
			return freed, err
		}
	}
	if freed < needFree {
		return freed, s.cacheLimitErrLocked(used - freed)
	}
	return freed, nil
}

// EnforceLimit 按当前容量上限淘汰超出部分的最久未使用缓存（保护集合与正在读取的音频除外）。
// 返回淘汰的音频数量与释放字节数；保护内容导致仍超限时保留现状并返回 nil。
func (s *Store) EnforceLimit() (evicted int, freed int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maxBytes <= 0 {
		return 0, 0, nil
	}
	used := s.managedBytesLocked()
	if used <= s.maxBytes {
		return 0, 0, nil
	}
	needFree := used - s.maxBytes
	cands, _ := s.evictCandidatesLocked()
	for _, c := range cands {
		if freed >= needFree {
			break
		}
		n, f, e := s.evictHashLocked(c.hash)
		if e != nil {
			continue
		}
		evicted += n
		freed += f
	}
	if freed > 0 {
		if err := s.saveLocked(); err != nil {
			return evicted, freed, err
		}
	}
	return evicted, freed, nil
}

// CheckCapacity 在开始下载/取回之前检查缓存是否已经达到上限且没有任何可自动清理的候选。
// 如果存在可淘汰的非保护缓存，返回 nil（Add 会按实际大小精确腾挪）。
func (s *Store) CheckCapacity() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maxBytes <= 0 {
		return nil
	}
	used := s.managedBytesLocked()
	if used < s.maxBytes {
		return nil
	}
	if _, evictable := s.evictCandidatesLocked(); evictable > 0 {
		return nil
	}
	return s.cacheLimitErrLocked(used)
}

func (s *Store) cacheLimitErrLocked(used int64) error {
	return fmt.Errorf("%w（当前缓存 %s / 上限 %s），可调大容量上限、清理收藏/歌单外的缓存，或移除部分保护曲目后再试", ErrCacheLimit, formatCacheBytes(used), formatCacheBytes(s.maxBytes))
}

func formatCacheBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// List 返回全部目录条目（按入库时间倒序）。
func (s *Store) List() []Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Meta, 0, len(s.cat.Tracks))
	for _, m := range s.cat.Tracks {
		if m == nil {
			continue
		}
		cp := *m
		cp.Parts = append([]Part(nil), m.Parts...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AddedAt != out[j].AddedAt {
			return out[i].AddedAt > out[j].AddedAt
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Stats 返回曲目数与去重后的字节数。
func (s *Store) Stats() (tracks int, bytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]int64{}
	for _, m := range s.cat.Tracks {
		if m == nil {
			continue
		}
		seen[m.Hash] = m.Size
	}
	for _, sz := range seen {
		bytes += sz
	}
	return len(s.cat.Tracks), bytes
}

// OpenAudio 打开一首已缓存音频的整体读取器（跨分段，支持 Seek / Range）。
// 本地曲库里的外部文件直接从源文件读取，不经过音频分段复制。
func (s *Store) OpenAudio(hash string) (io.ReadSeekCloser, int64, error) {
	m, ok := s.ByHash(hash)
	if !ok {
		return nil, 0, os.ErrNotExist
	}
	s.mu.Lock()
	ext, isExt := s.ext[m.Hash]
	if !isExt {
		s.touchHashLocked(m.Hash)
	}
	s.mu.Unlock()
	if isExt {
		f, err := os.Open(ext.Path)
		if err != nil {
			return nil, 0, err
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, 0, err
		}
		if st.Size() != m.Size || st.Size() != ext.Size || st.ModTime().UnixMilli() != ext.MTime {
			_ = f.Close()
			return nil, 0, fmt.Errorf("本地曲库文件已变动，请重新扫描缓存目录")
		}
		return f, st.Size(), nil
	}
	files := make([]*os.File, 0, len(m.Parts))
	starts := make([]int64, 0, len(m.Parts))
	sizes := make([]int64, 0, len(m.Parts))
	var off int64
	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
	}
	for _, p := range m.Parts {
		f, err := os.Open(filepath.Join(s.Dir, filepath.FromSlash(p.Path)))
		if err != nil {
			closeAll()
			return nil, 0, err
		}
		files = append(files, f)
		starts = append(starts, off)
		sizes = append(sizes, p.Size)
		off += p.Size
	}
	return &partsReader{files: files, starts: starts, sizes: sizes, total: off}, off, nil
}

// partsReader 把多个分段文件当作一个可随机读的整体。
type partsReader struct {
	files  []*os.File
	starts []int64
	sizes  []int64
	total  int64
	off    int64
}

func (r *partsReader) Read(p []byte) (int, error) {
	if r.off < 0 || r.off >= r.total {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	i := sort.Search(len(r.starts), func(i int) bool { return r.starts[i]+r.sizes[i] > r.off })
	if i >= len(r.files) {
		return 0, io.EOF
	}
	rel := r.off - r.starts[i]
	n := int64(len(p))
	if rem := r.sizes[i] - rel; n > rem {
		n = rem
	}
	m, err := r.files[i].ReadAt(p[:n], rel)
	r.off += int64(m)
	if err == io.EOF && int64(m) == n {
		err = nil
	}
	return m, err
}

func (r *partsReader) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = r.off + offset
	case io.SeekEnd:
		abs = r.total + offset
	default:
		return 0, errors.New("cache: 非法 Seek whence")
	}
	if abs < 0 {
		return 0, errors.New("cache: Seek 到负位置")
	}
	r.off = abs
	return abs, nil
}

func (r *partsReader) Close() error {
	var first error
	for _, f := range r.files {
		if err := f.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// NormalizeExt 规范化文件后缀（不带点、小写，非白名单回落 mp3）。
func NormalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	switch ext {
	case "mp3", "flac", "m4a", "aac", "ogg", "opus", "wav":
		return ext
	}
	return "mp3"
}

// SniffExt 通过文件头猜测音频后缀；hint 为空或非法时靠内容判断。
func SniffExt(data []byte, hint string) string {
	if len(data) >= 4 {
		switch {
		case data[0] == 'f' && data[1] == 'L' && data[2] == 'a' && data[3] == 'C':
			return "flac"
		case data[0] == 'O' && data[1] == 'g' && data[2] == 'g' && data[3] == 'S':
			return "ogg"
		case data[0] == 'R' && data[1] == 'I' && data[2] == 'F' && data[3] == 'F':
			return "wav"
		case len(data) >= 8 && string(data[4:8]) == "ftyp":
			return "m4a"
		case data[0] == 'I' && data[1] == 'D' && data[2] == '3':
			return "mp3"
		case data[0] == 0xFF && data[1]&0xE0 == 0xE0:
			return "mp3"
		}
	}
	h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(hint), "."))
	switch h {
	case "mp3", "flac", "m4a", "aac", "ogg", "opus", "wav":
		return h
	}
	return "mp3"
}

// ContentType 返回音频 MIME 类型。
func ContentType(ext string) string {
	switch NormalizeExt(ext) {
	case "flac":
		return "audio/flac"
	case "m4a", "aac":
		return "audio/mp4"
	case "ogg", "opus":
		return "audio/ogg"
	case "wav":
		return "audio/wav"
	default:
		return "audio/mpeg"
	}
}
