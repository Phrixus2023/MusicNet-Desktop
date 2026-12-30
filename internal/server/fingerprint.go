package server

import (
	"io"
	"net/http"

	"musicnet/internal/cache"
	"musicnet/internal/fingerprint"
	"musicnet/internal/model"
)

type fingerprintScanState struct {
	Running bool   `json:"running"`
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	Failed  int    `json:"failed"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) fingerprintReport() map[string]any {
	available := fingerprint.Available()
	total := 0
	var groups []cache.FingerprintGroup
	if s != nil && s.d.Cache != nil {
		total = s.d.Cache.FingerprintCount()
		groups = s.d.Cache.FingerprintGroups()
	}
	if groups == nil {
		groups = []cache.FingerprintGroup{}
	}
	s.fpScanMu.Lock()
	scan := s.fpScan
	s.fpScanMu.Unlock()
	return map[string]any{
		"available":         available,
		"fingerprint_count": total,
		"groups":            groups,
		"scan":              scan,
	}
}

func (s *Server) handleFingerprintGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.fingerprintReport())
}

func (s *Server) handleFingerprintScan(w http.ResponseWriter, r *http.Request) {
	if s.d.Cache == nil {
		writeErr(w, http.StatusBadRequest, "缓存未启用")
		return
	}
	if !fingerprint.Available() {
		writeErr(w, http.StatusBadRequest, "未检测到 ffmpeg，无法补算音频指纹；安装 ffmpeg 并加入 PATH 后重启即可")
		return
	}
	s.startFingerprintScan()
	writeJSON(w, http.StatusOK, s.fingerprintReport())
}

// startFingerprintScan 在后台低优先级补算缓存中尚未计算指纹的音频。
func (s *Server) startFingerprintScan() {
	if s == nil || s.d.Cache == nil || !fingerprint.Available() {
		return
	}
	s.fpScanMu.Lock()
	if s.fpScan.Running {
		s.fpScanMu.Unlock()
		return
	}
	hashes := s.d.Cache.UnfingerprintedHashes()
	s.fpScan = fingerprintScanState{Running: true, Total: len(hashes)}
	s.fpScanMu.Unlock()
	if len(hashes) == 0 {
		s.fpScanMu.Lock()
		s.fpScan.Running = false
		s.fpScanMu.Unlock()
		return
	}
	go func() {
		defer func() {
			s.fpScanMu.Lock()
			s.fpScan.Running = false
			s.fpScanMu.Unlock()
		}()
		for _, hash := range hashes {
			if err := s.fingerprintHash(hash); err != nil {
				s.fpScanMu.Lock()
				s.fpScan.Failed++
				s.fpScanMu.Unlock()
			}
			s.fpScanMu.Lock()
			s.fpScan.Done++
			s.fpScanMu.Unlock()
		}
		s.RefreshSeedWhitelist()
		s.d.Logf("[fingerprint] 后台补算完成：共 %d 首，失败 %d 首", len(hashes), s.fpScan.Failed)
	}()
}

func (s *Server) fingerprintHash(hash string) error {
	rc, _, err := s.d.Cache.OpenAudio(hash)
	if err != nil {
		return err
	}
	data, rerr := io.ReadAll(rc)
	_ = rc.Close()
	if rerr != nil || len(data) == 0 {
		return rerr
	}
	ext := s.d.Cache.Suffix(hash)
	if ext == "" {
		ext = cache.SniffExt(data, "mp3")
	}
	fp, err := fingerprint.ComputeBytes(data, ext)
	if err != nil || fp == "" {
		return err
	}
	return s.d.Cache.SetFingerprint(hash, fp)
}

// cacheFingerprintAsync 在播放准备完成后异步计算音频指纹并写回缓存目录（不阻塞播放）。
func (s *Server) cacheFingerprintAsync(hash string, data []byte, ext string) {
	if s == nil || s.d.Cache == nil || len(data) == 0 || !fingerprint.Available() {
		return
	}
	go func() {
		fp, err := fingerprint.ComputeBytes(data, ext)
		if err != nil || fp == "" {
			return
		}
		if err := s.d.Cache.SetFingerprint(hash, fp); err == nil {
			s.d.Logf("[fingerprint] 已为缓存 %s 生成音频指纹", shortID(hash))
		}
	}()
}

// matchFingerprintAlias 在本机已有音频指纹中查找与当前下载数据相同的录音；
// 命中则把当前曲目键登记为已有音频的别名（不重复占用缓存），返回复用条目。
func (s *Server) matchFingerprintAlias(track model.Track, quality string, data []byte, ext string) (*cache.Meta, bool) {
	if s == nil || s.d.Cache == nil || len(data) == 0 || !fingerprint.Available() {
		return nil, false
	}
	if s.d.Cache.FingerprintCount() == 0 {
		return nil, false
	}
	fp, err := fingerprint.ComputeBytes(data, ext)
	if err != nil || fp == "" {
		return nil, false
	}
	existing, ok := s.d.Cache.FindByFingerprint(fp, "")
	if !ok {
		return nil, false
	}
	cm := cacheMeta(track, quality, existing.Ext)
	if existing.Bitrate > 0 {
		cm.Bitrate = existing.Bitrate
	}
	if existing.Quality != "" {
		cm.Quality = existing.Quality
	}
	meta, err := s.d.Cache.AddAlias(cm, existing.Hash)
	if err != nil {
		return nil, false
	}
	s.d.Logf("[prepare] %s 通过音频指纹复用本机缓存 %s（%s - %s）", track.Key, shortID(meta.Hash), existing.Title, existing.Artist)
	return meta, true
}
