package server

import (
	"musicnet/internal/cache"
	"musicnet/internal/fingerprint"
	"musicnet/internal/model"
)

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
