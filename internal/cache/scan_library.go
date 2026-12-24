package cache

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func normalizeLibraryRoots(roots []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			r = abs
		}
		r = filepath.Clean(r)
		key := strings.ToLower(r)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

func pathWithinRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." {
		return rel == "."
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ScanLibrary 扫描所有已配置的本地曲库文件夹（递归、跳过隐藏目录），把未索引或已变化的
// 音乐文件登记进 catalog（键 local:<hash>），供本地复用与 Yao 网络共享。文件保留在原位置，
// 不复制进缓存目录。暂不可用的路径（例如 NAS 未挂载）会保留上次索引，不当作文件被删除。
// 未变化的文件直接复用 local_library.json 里的哈希，启动时无需重复读盘。
func (s *Store) ScanLibrary(ctx context.Context, roots []string, progress func(ScanProgress)) (ScanResult, error) {
	if progress == nil {
		progress = func(ScanProgress) {}
	}
	res := ScanResult{}
	s.mu.Lock()
	cacheDir := s.Dir
	prev := make(map[string]LocalFileState, len(s.localFiles))
	for p, v := range s.localFiles {
		prev[p] = v
	}
	existingLocal := map[string]*Meta{}
	for k, m := range s.cat.Tracks {
		if m != nil && m.Source == "local" && strings.HasPrefix(k, "local:") {
			cp := *m
			cp.Parts = append([]Part(nil), m.Parts...)
			existingLocal[k] = &cp
		}
	}
	s.mu.Unlock()
	res.Dir = cacheDir

	roots = normalizeLibraryRoots(roots)
	res.Roots = append([]string(nil), roots...)
	available := map[string]bool{}
	var offline []string
	for _, r := range roots {
		ok := false
		if st, err := os.Stat(r); err == nil && st.IsDir() {
			if f, oerr := os.Open(r); oerr == nil {
				_ = f.Close()
				ok = true
			}
		}
		if ok {
			available[r] = true
		} else {
			offline = append(offline, r)
		}
	}
	res.OfflineRoots = len(offline)

	type cand struct {
		abs   string
		root  string
		ext   string
		name  string
		size  int64
		mtime int64
	}
	var cands []cand
	seenAbs := map[string]bool{}
	oversized := 0
	progress(ScanProgress{Stage: "walk", Message: "正在查找本地曲库文件夹内的音频文件…", OfflineRoots: len(offline)})

	for _, root := range roots {
		if !available[root] {
			continue
		}
		root := root
		werr := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil // 单个目录/文件无权限时不中断整次扫描
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			clean := filepath.Clean(path)
			if d.IsDir() {
				if clean == root {
					return nil
				}
				// 曲库路径包含了缓存目录本身时跳过托管缓存目录，避免把程序生成的分段当成外部音乐。
				if clean == cacheDir && root != cacheDir {
					return filepath.SkipDir
				}
				// 曲库路径就是缓存目录时，只跳过根级的 audio/ 托管缓存分段目录。
				if root == cacheDir && filepath.Dir(clean) == cacheDir && d.Name() == "audio" {
					return filepath.SkipDir
				}
				if skipLibraryDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(d.Name()), "."))
			if !isSupportedLibraryExt(ext) {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
				return nil
			}
			if info.Size() > MaxTrackBytes {
				oversized++
				return nil
			}
			if seenAbs[clean] {
				return nil
			}
			seenAbs[clean] = true
			cands = append(cands, cand{
				abs: clean, root: root, ext: ext, name: d.Name(),
				size: info.Size(), mtime: info.ModTime().UnixMilli(),
			})
			return nil
		})
		if werr != nil {
			return res, werr
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].abs < cands[j].abs })
	total := len(cands)
	progress(ScanProgress{
		Stage: "scan", Total: total, Skipped: oversized, OfflineRoots: len(offline),
		Message: fmt.Sprintf("共发现 %d 个音频文件，开始识别…", total),
	})

	newFiles := make(map[string]LocalFileState, total)
	found := map[string]*Meta{}
	hashFirstPath := map[string]string{}
	added, updated, reused, failed := 0, 0, 0, 0
	var localBytes int64

	// 暂不可用的曲库路径（例如 NAS 未挂载）：保留上次的索引与 catalog 条目，不误删。
	for p, st := range prev {
		if st.Hash == "" {
			continue
		}
		inOffline := false
		for _, r := range offline {
			if pathWithinRoot(p, r) {
				inOffline = true
				break
			}
		}
		if !inOffline {
			continue
		}
		key := "local:" + st.Hash
		m := existingLocal[key]
		if m == nil {
			continue
		}
		newFiles[p] = st
		if found[key] == nil {
			found[key] = m
			localBytes += m.Size
		}
		if _, exists := hashFirstPath[st.Hash]; !exists {
			hashFirstPath[st.Hash] = p
		}
	}

	for i, c := range cands {
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		default:
		}
		emit := func(msg string) {
			progress(ScanProgress{
				Stage: "scan", Message: msg, Done: i + 1, Total: total,
				Added: added, Updated: updated, Skipped: oversized + reused, Failed: failed,
				LocalTracks: len(found), Bytes: localBytes, OfflineRoots: len(offline),
			})
		}
		// 未变化文件：复用上次哈希，不重复读盘。
		if p, ok := prev[c.abs]; ok && p.Hash != "" && p.Size == c.size && p.MTime == c.mtime {
			if _, has := existingLocal["local:"+p.Hash]; has {
				newFiles[c.abs] = p
				key := "local:" + p.Hash
				if found[key] == nil {
					if m := existingLocal[key]; m != nil {
						found[key] = m
						localBytes += m.Size
					}
				}
				if _, exists := hashFirstPath[p.Hash]; !exists {
					hashFirstPath[p.Hash] = c.abs
				}
				reused++
				emit("已识别（跳过未变化）" + c.name)
				continue
			}
		}
		hash, size, parts, herr := hashFileParts(c.abs)
		if herr != nil {
			failed++
			emit("跳过无法读取的文件：" + c.name)
			continue
		}
		for j := range parts {
			parts[j].Path = fmt.Sprintf("audio/%s.p%d", hash, j)
		}
		key := "local:" + hash
		if _, exists := hashFirstPath[hash]; !exists {
			hashFirstPath[hash] = c.abs
		}
		newFiles[c.abs] = LocalFileState{Hash: hash, Size: size, MTime: c.mtime}
		if found[key] != nil {
			// 曲库里有内容完全相同的重复文件：只登记一个曲目条目，但保留多路径用于下次跳过读盘。
			reused++
			emit("发现重复内容：" + c.name)
			continue
		}
		title, artist, album, duration := probeAudio(c.abs, c.ext, size)
		if strings.TrimSpace(title) == "" {
			title = strings.TrimSuffix(c.name, filepath.Ext(c.name))
		}
		bitrate := 0
		if duration > 0 && size > 0 {
			bitrate = int(float64(size*8) / float64(duration) / 1000)
		}
		md := Meta{
			Key: key, Hash: hash, Size: size, Ext: NormalizeExt(c.ext),
			Title: title, Artist: artist, Album: album, Duration: duration, Bitrate: bitrate,
			Quality: "local", Source: "local", TrackID: hash, Parts: parts,
			AddedAt: time.Now().UnixMilli(),
		}
		if old := existingLocal[key]; old != nil && old.Hash == hash && old.AddedAt != 0 {
			md.AddedAt = old.AddedAt
		}
		if _, had := existingLocal[key]; had {
			updated++
		} else {
			added++
		}
		found[key] = &md
		localBytes += size
		emit("识别本地曲目：" + title)
	}

	// 提交：校验缓存目录未在扫描期间被切换，再原子替换本地索引并更新 catalog。
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Dir != cacheDir {
		return res, errors.New("缓存目录已切换，本次扫描结果已放弃")
	}
	removed := 0
	for k := range existingLocal {
		if _, ok := found[k]; !ok {
			delete(s.cat.Tracks, k)
			removed++
		}
	}
	changed := added+updated+removed > 0
	for k, m := range found {
		s.cat.Tracks[k] = m
	}
	// 重建 哈希 → 源文件 映射（按绝对路径排序选第一个文件作为读取源）。
	newExt := map[string]ExtInfo{}
	paths := make([]string, 0, len(newFiles))
	for p := range newFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		st := newFiles[p]
		if _, ok := newExt[st.Hash]; !ok {
			newExt[st.Hash] = ExtInfo{Path: p, Size: st.Size, MTime: st.MTime}
		}
	}
	s.ext = newExt
	s.localFiles = newFiles
	if changed {
		s.cat.UpdatedAt = time.Now().UnixMilli()
		if err := s.saveLocked(); err != nil {
			return res, err
		}
	}
	if err := s.saveLocalIndexLocked(); err != nil {
		return res, err
	}
	res.LocalTracks = len(found)
	res.Added, res.Updated, res.Removed = added, updated, removed
	res.Skipped = oversized + reused
	res.Failed = failed
	res.Bytes = localBytes

	msg := fmt.Sprintf("已识别 %d 首本地曲目（新增 %d，更新 %d，移除 %d）", res.LocalTracks, res.Added, res.Updated, res.Removed)
	if len(roots) == 0 {
		msg = fmt.Sprintf("还没有添加本地曲库路径（移除旧条目 %d）", removed)
	} else if len(offline) > 0 {
		msg += fmt.Sprintf("，%d 个曲库路径暂不可用，已保留原索引", len(offline))
	}
	progress(ScanProgress{
		Stage: "commit", Message: msg,
		Done: total, Total: total, Added: added, Updated: updated, Removed: removed,
		Skipped: res.Skipped, Failed: failed, LocalTracks: res.LocalTracks, Bytes: localBytes,
		OfflineRoots: len(offline),
	})
	return res, nil
}
