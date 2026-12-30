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
	"strconv"
	"strings"
	"time"
)

const localIndexName = "local_library.json"

// ExtInfo 描述一首“外部本地曲目”（用户自己添加到本地曲库文件夹里的音乐文件）的实际位置。
// 这类文件不复制进缓存目录，只登记内容哈希与分段哈希，播放/做种时直接读取源文件。
type ExtInfo struct {
	Path  string `json:"path"` // 源文件绝对路径
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // 毫秒时间戳，用于发现文件被改动
}

// LocalFileState 是增量扫描索引里一条音频文件记录。索引的键是文件绝对路径。
type LocalFileState struct {
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

type localIndexFile struct {
	Version int                       `json:"version"`
	Files   map[string]LocalFileState `json:"files"` // 绝对路径 → 状态
}

// ScanProgress 是扫描进度快照。
type ScanProgress struct {
	Stage        string `json:"stage"` // walk | scan | commit
	Message      string `json:"message"`
	Done         int    `json:"done"`
	Total        int    `json:"total"`
	Added        int    `json:"added"`
	Updated      int    `json:"updated"`
	Removed      int    `json:"removed"`
	Skipped      int    `json:"skipped"`
	Failed       int    `json:"failed"`
	LocalTracks  int    `json:"local_tracks"`
	Bytes        int64  `json:"bytes"`
	OfflineRoots int    `json:"offline_roots,omitempty"`
}

// ScanResult 是一次本地曲库扫描的结果。
type ScanResult struct {
	Dir          string   `json:"dir"`
	Roots        []string `json:"roots,omitempty"`
	OfflineRoots int      `json:"offline_roots,omitempty"`
	LocalTracks  int      `json:"local_tracks"`
	Added        int      `json:"added"`
	Updated      int      `json:"updated"`
	Removed      int      `json:"removed"`
	Skipped      int      `json:"skipped"`
	Failed       int      `json:"failed"`
	Bytes        int64    `json:"bytes"`
}

func (s *Store) localIndexPathLocked() string {
	return filepath.Join(s.Dir, localIndexName)
}

func (s *Store) loadLocalIndexLocked() {
	s.ext = map[string]ExtInfo{}
	s.localFiles = map[string]LocalFileState{}
	raw, err := os.ReadFile(s.localIndexPathLocked())
	if err != nil {
		return
	}
	var idx localIndexFile
	if json.Unmarshal(raw, &idx) != nil || idx.Files == nil {
		return
	}
	// 兼容 v1 索引（键为相对缓存目录的路径）：统一转换为绝对路径。
	for key, st := range idx.Files {
		p := key
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.Dir, filepath.FromSlash(p))
		}
		s.localFiles[filepath.Clean(p)] = st
	}
	// 内容哈希 → 源文件：按绝对路径字典序选第一个，保证多次启动/扫描结果稳定。
	paths := make([]string, 0, len(s.localFiles))
	for p := range s.localFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		st := s.localFiles[p]
		if st.Hash == "" {
			continue
		}
		if _, ok := s.ext[st.Hash]; !ok {
			s.ext[st.Hash] = ExtInfo{Path: p, Size: st.Size, MTime: st.MTime}
		}
	}
}

func (s *Store) saveLocalIndexLocked() error {
	idx := localIndexFile{Version: 2, Files: s.localFiles}
	if idx.Files == nil {
		idx.Files = map[string]LocalFileState{}
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.localIndexPathLocked(), data)
}

// extSourceOKLocked 判断哈希对应的外部源文件是否仍然完好（大小/修改时间一致、大小与期望相同）。
func (s *Store) extSourceOKLocked(hash string, size int64) bool {
	ext, ok := s.ext[hash]
	if !ok || ext.Size != size || size <= 0 {
		return false
	}
	st, err := os.Stat(ext.Path)
	if err != nil {
		return false
	}
	return st.Size() == ext.Size && st.ModTime().UnixMilli() == ext.MTime
}

// IsExternal 返回某个音频哈希是否来自用户自己的本地文件（而非托管缓存分段）。
func (s *Store) IsExternal(hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.ext[hash]
	return ok
}

// LocalTrackCount 返回当前索引里由缓存目录已有文件识别出来的曲目数。
func (s *Store) LocalTrackCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, m := range s.cat.Tracks {
		if m != nil && m.Source == "local" && strings.HasPrefix(k, "local:") {
			n++
		}
	}
	return n
}

// LocalBytes 返回由外部本地曲目贡献的字节数（按内容哈希去重）。
func (s *Store) LocalBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]int64{}
	for k, m := range s.cat.Tracks {
		if m == nil || m.Source != "local" || !strings.HasPrefix(k, "local:") {
			continue
		}
		if _, ok := s.ext[m.Hash]; ok {
			seen[m.Hash] = m.Size
		}
	}
	var total int64
	for _, sz := range seen {
		total += sz
	}
	return total
}

// CatalogBytes 返回当前 catalog.json 的原始字节（供 P2P 发布）。
func (s *Store) CatalogBytes() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(filepath.Join(s.Dir, "catalog.json"))
	if err == nil && len(raw) > 0 {
		return raw, nil
	}
	return json.Marshal(s.cat)
}

// ReadPart 读取某个曲目的一段音频字节：托管缓存读 audio/<hash>.pN，
// 外部本地曲目则按分段偏移直接读用户自己的源文件（不复制）。
func (s *Store) ReadPart(trackHash string, p Part) ([]byte, error) {
	s.mu.Lock()
	dir := s.Dir
	ext, isExt := s.ext[trackHash]
	s.mu.Unlock()
	if !isExt {
		return os.ReadFile(filepath.Join(dir, filepath.FromSlash(p.Path)))
	}
	idx, ok := partIndex(p.Path)
	if !ok || p.Size <= 0 {
		return nil, fmt.Errorf("分段路径非法: %s", p.Path)
	}
	abs := ext.Path
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() != ext.Size || st.ModTime().UnixMilli() != ext.MTime {
		return nil, fmt.Errorf("本地曲库文件已变动，请重新扫描: %s", filepath.Base(abs))
	}
	off := int64(idx) * PartSize
	if off < 0 || off+p.Size > st.Size() {
		return nil, fmt.Errorf("分段 %s 超出本地文件范围", p.Path)
	}
	buf := make([]byte, p.Size)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	// 外部文件在扫描后即使 mtime 未变，也复核一次分段哈希，防止内容被静默改写。
	sum := sha256.Sum256(buf)
	if hex.EncodeToString(sum[:]) != p.Hash {
		return nil, fmt.Errorf("本地曲库分段校验失败，请重新扫描: %s", filepath.Base(abs))
	}
	return buf, nil
}

// ReadPartAt 从某个音频分段中按需读取一段字节（供 P2P 按块从磁盘直出，避免把整段音频
// 常驻内存）。off 是分段内偏移，n 是读取长度。
func (s *Store) ReadPartAt(trackHash string, p Part, off int64, n int) ([]byte, error) {
	if off < 0 || n <= 0 || off+int64(n) > p.Size {
		return nil, fmt.Errorf("分段读取范围非法: %s", p.Path)
	}
	s.mu.Lock()
	dir := s.Dir
	ext, isExt := s.ext[trackHash]
	s.mu.Unlock()
	if !isExt {
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(p.Path)))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		buf := make([]byte, n)
		if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		return buf, nil
	}
	idx, ok := partIndex(p.Path)
	if !ok {
		return nil, fmt.Errorf("分段路径非法: %s", p.Path)
	}
	f, err := os.Open(ext.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() != ext.Size || st.ModTime().UnixMilli() != ext.MTime {
		return nil, fmt.Errorf("本地曲库文件已变动，请重新扫描: %s", filepath.Base(ext.Path))
	}
	base := int64(idx) * PartSize
	if base < 0 || base+p.Size > st.Size() || base+off+int64(n) > st.Size() {
		return nil, fmt.Errorf("分段 %s 超出本地文件范围", p.Path)
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, base+off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf, nil
}

// CopyManagedTo 把当前目录里托管缓存的音频分段（不含外部本地曲目）复制到目标目录，
// 返回可以合并进目标 catalog 的条目。用于切换缓存目录时迁移已下载的缓存。
func (s *Store) CopyManagedTo(dstDir string, progress func(done, total int, bytesDone, bytesTotal int64)) ([]Meta, error) {
	s.mu.Lock()
	srcDir := s.Dir
	var entries []Meta
	for _, m := range s.cat.Tracks {
		if m == nil || len(m.Parts) == 0 {
			continue
		}
		if _, isExt := s.ext[m.Hash]; isExt {
			// 同一个哈希可能同时对应“已下载的托管缓存”和“用户本地文件”（内容相同）：
			// 只跳过纯外部曲目；托管条目若磁盘上确实有托管分段，仍会复制到新目录（由下方 os.Stat 校验决定）。
			if strings.HasPrefix(m.Key, "local:") || m.Source == "local" {
				continue // 外部本地曲目跟随原目录，不搬运用户文件
			}
		}
		if strings.HasPrefix(m.Key, "local:") || m.Source == "local" {
			continue
		}
		ok := true
		for _, p := range m.Parts {
			st, err := os.Stat(filepath.Join(srcDir, filepath.FromSlash(p.Path)))
			if err != nil || st.Size() != p.Size {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		cp := *m
		cp.Parts = append([]Part(nil), m.Parts...)
		entries = append(entries, cp)
	}
	s.mu.Unlock()

	if progress == nil {
		progress = func(int, int, int64, int64) {}
	}
	// 按分段文件去重（同一内容哈希可能被多个曲目键引用）。
	type partJob struct {
		rel  string
		hash string
		size int64
	}
	seen := map[string]bool{}
	var jobs []partJob
	var totalBytes int64
	for _, m := range entries {
		for _, p := range m.Parts {
			if seen[p.Path] {
				continue
			}
			seen[p.Path] = true
			jobs = append(jobs, partJob{rel: p.Path, hash: p.Hash, size: p.Size})
			totalBytes += p.Size
		}
	}
	if err := os.MkdirAll(filepath.Join(dstDir, "audio"), 0o755); err != nil {
		return nil, fmt.Errorf("创建目标缓存目录失败: %w", err)
	}
	var doneBytes int64
	for i, job := range jobs {
		src := filepath.Join(srcDir, filepath.FromSlash(job.rel))
		dst := filepath.Join(dstDir, filepath.FromSlash(job.rel))
		if st, err := os.Stat(dst); err == nil && st.Size() == job.size {
			doneBytes += job.size
			progress(i+1, len(jobs), doneBytes, totalBytes)
			continue
		}
		if err := copyFileAtomic(src, dst); err != nil {
			return nil, fmt.Errorf("迁移缓存分段 %s 失败: %w", filepath.Base(job.rel), err)
		}
		doneBytes += job.size
		progress(i+1, len(jobs), doneBytes, totalBytes)
	}
	return entries, nil
}

func copyFileAtomic(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := fmt.Sprintf("%s.tmp%d", dst, os.Getpid())
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// MergeEntries 把迁移过来的托管缓存条目合并进当前目录的 catalog（已存在的键跳过）。
func (s *Store) MergeEntries(entries []Meta) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	for _, m := range entries {
		if m.Key == "" || m.Hash == "" || len(m.Parts) == 0 {
			continue
		}
		if _, exists := s.cat.Tracks[m.Key]; exists {
			continue
		}
		ok := true
		var total int64
		for _, p := range m.Parts {
			st, err := os.Stat(filepath.Join(s.Dir, filepath.FromSlash(p.Path)))
			if err != nil || st.Size() != p.Size {
				ok = false
				break
			}
			total += p.Size
		}
		if !ok || total != m.Size {
			continue
		}
		cp := m
		cp.Parts = append([]Part(nil), m.Parts...)
		s.cat.Tracks[cp.Key] = &cp
		added++
	}
	if added > 0 {
		s.cat.UpdatedAt = time.Now().UnixMilli()
		if err := s.saveLocked(); err != nil {
			return added, err
		}
	}
	return added, nil
}

// ReplaceWith 用新目录打开的 Store 替换当前实例的内容（热切换缓存目录；调用方仍持有同一个 *Store 指针）。
func (s *Store) ReplaceWith(other *Store) {
	if other == nil {
		return
	}
	other.mu.Lock()
	dir, cat := other.Dir, other.cat
	ext, localFiles := other.ext, other.localFiles
	other.mu.Unlock()
	s.mu.Lock()
	s.Dir, s.cat, s.ext, s.localFiles = dir, cat, ext, localFiles
	// 容量上限、保护回调和 pins 属于当前运行状态，不随新打开的 Store 丢失。
	s.mu.Unlock()
}

func partIndex(rel string) (int, bool) {
	base := filepath.Base(rel)
	i := strings.LastIndex(base, ".p")
	if i < 0 || i+2 >= len(base) {
		return 0, false
	}
	n, err := strconv.Atoi(base[i+2:])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func isSupportedLibraryExt(ext string) bool {
	switch strings.ToLower(ext) {
	case "mp3", "flac", "m4a", "aac", "ogg", "opus", "wav":
		return true
	}
	return false
}

func skipLibraryDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "@eadir", "#recycle", "$recycle.bin", "system volume information", "lost+found", "node_modules", "__macosx":
		return true
	}
	return false
}

// hashFileParts 顺序读取文件，同时算出整文件 SHA-256 与 16MB 分段哈希（不修改/不复制文件）。
func hashFileParts(path string) (hash string, size int64, parts []Part, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, nil, err
	}
	size = st.Size()
	if size <= 0 {
		return "", 0, nil, errors.New("空文件")
	}
	if size > MaxTrackBytes {
		return "", 0, nil, fmt.Errorf("文件过大（%.1f MB，上限 %d MB）", float64(size)/(1<<20), MaxTrackBytes>>20)
	}
	whole := sha256.New()
	buf := make([]byte, 1<<20)
	var off int64
	for off < size {
		plen := int64(PartSize)
		if rem := size - off; rem < plen {
			plen = rem
		}
		ph := sha256.New()
		var partRead int64
		for partRead < plen {
			n := int64(len(buf))
			if rem := plen - partRead; rem < n {
				n = rem
			}
			r, rerr := io.ReadFull(f, buf[:n])
			if r > 0 {
				_, _ = ph.Write(buf[:r])
				_, _ = whole.Write(buf[:r])
				partRead += int64(r)
			}
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
					return "", 0, nil, fmt.Errorf("读取文件时长度发生变化")
				}
				return "", 0, nil, rerr
			}
		}
		parts = append(parts, Part{Hash: hex.EncodeToString(ph.Sum(nil)), Size: plen})
		off += plen
	}
	if len(parts) > MaxParts {
		return "", 0, nil, fmt.Errorf("分段过多（%d 段，上限 %d 段）", len(parts), MaxParts)
	}
	return hex.EncodeToString(whole.Sum(nil)), size, parts, nil
}
