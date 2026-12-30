package p2p

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// peerPerf 记录节点近期取块耗时与成功率，用于选源排序（越低越好）。
type peerPerf struct {
	RTTMs  float64
	OK     int
	Fail   int
	LastOK int64
}

func (p *peerPerf) score() float64 {
	if p == nil {
		return 80 // 未知节点给中等默认分
	}
	rtt := p.RTTMs
	if rtt <= 0 {
		rtt = 120
	}
	total := p.OK + p.Fail
	failRate := 0.0
	if total > 0 {
		failRate = float64(p.Fail) / float64(total)
	}
	stable := 1.0
	if total >= 3 {
		stable = float64(p.OK) / float64(total)
		if stable < 0.05 {
			stable = 0.05
		}
	}
	return (rtt / stable) + failRate*220
}

func (s *Service) recordPeerResult(peerID string, dur time.Duration, ok bool) {
	if s == nil || peerID == "" {
		return
	}
	ms := float64(dur.Microseconds()) / 1000
	s.peerPerfMu.Lock()
	p := s.peerPerf[peerID]
	if p == nil {
		p = &peerPerf{RTTMs: ms}
		s.peerPerf[peerID] = p
	}
	if ok {
		if p.RTTMs <= 0 {
			p.RTTMs = ms
		} else {
			p.RTTMs = p.RTTMs*0.75 + ms*0.25
		}
		p.OK++
		p.LastOK = time.Now().UnixMilli()
	} else {
		p.Fail++
	}
	s.peerPerfMu.Unlock()
}

func (s *Service) peerScore(peerID string) float64 {
	s.peerPerfMu.Lock()
	p := s.peerPerf[peerID]
	score := p.score()
	s.peerPerfMu.Unlock()
	return score
}

// partialPath 返回分块断点缓存文件路径（按块内容哈希寻址）。
func (s *Service) partialPath(hash string) string {
	if s == nil || s.partialDir == "" || !isHex64(hash) {
		return ""
	}
	return filepath.Join(s.partialDir, hash[:2], hash)
}

// loadPartialBlock 读取之前已校验并落盘的块；内容与期望哈希不一致时删除。
func (s *Service) loadPartialBlock(hash string) []byte {
	path := s.partialPath(hash)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	return data
}

// savePartialBlock 将已通过哈希校验的块原子落盘，供本次或下次取歌断点续传。
func (s *Service) savePartialBlock(hash string, data []byte) {
	path := s.partialPath(hash)
	if path == "" || len(data) == 0 {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// clearPartialBlocks 在整曲取回成功后清理该曲所有分块断点缓存。
func (s *Service) clearPartialBlocks(hashes []string) {
	for _, h := range hashes {
		if p := s.partialPath(h); p != "" {
			_ = os.Remove(p)
		}
	}
}

func (s *Service) prunePartialBlocks() {
	if s == nil || s.partialDir == "" {
		return
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	_ = filepath.WalkDir(s.partialDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
		}
		return nil
	})
	// 清理空的两位子目录
	_ = filepath.WalkDir(s.partialDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || !d.IsDir() || path == s.partialDir {
			return nil
		}
		if strings.Count(filepath.Clean(path), string(os.PathSeparator)) > 1 {
			_ = os.Remove(path)
		}
		return nil
	})
}
