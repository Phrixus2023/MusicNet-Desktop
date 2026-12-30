package p2p

import "time"

// audioPartCache 记录某个音频分段最近一次成功发布的时间及对应供块索引；
// 在 TTL 安全期内再次发布时可直接复用，跳过读盘、校验与 chunk 清单重写。
type audioPartCache struct {
	at    time.Time
	serve map[string]serveKeyTarget
	audio map[string]audioChunkRef
}

// SetSeedWhitelist 设置做种白名单：enabled=false 时不限制；enabled=true 时仅 hashes 内的音频哈希可被发布与供块。
func (s *Service) SetSeedWhitelist(enabled bool, hashes []string) {
	if s == nil {
		return
	}
	m := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		if h != "" {
			m[h] = true
		}
	}
	s.seedWhitelistMu.Lock()
	s.seedWhitelistEnabled = enabled
	s.seedAllowedHashes = m
	s.seedWhitelistMu.Unlock()
}

func (s *Service) seedWhitelistState() (bool, map[string]bool) {
	if s == nil {
		return false, nil
	}
	s.seedWhitelistMu.RLock()
	defer s.seedWhitelistMu.RUnlock()
	if !s.seedWhitelistEnabled {
		return false, nil
	}
	return true, s.seedAllowedHashes
}

// audioTrackAllowed 判断某个音频哈希是否允许通过做种对外提供。
func (s *Service) audioTrackAllowed(trackHash string) bool {
	enabled, allowed := s.seedWhitelistState()
	if !enabled {
		return true
	}
	return allowed[trackHash]
}
