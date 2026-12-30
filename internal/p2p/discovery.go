package p2p

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"musicnet/internal/discovery"
	"musicnet/internal/hostcore/yaodht"
	"musicnet/internal/hostcore/yaomeeting"
)

const defaultDiscoveryInterval = 30 * time.Second

// SetDiscoveryURL 设置（或清空）公网发现服务器地址；修改后立即重启发现循环。
func (s *Service) SetDiscoveryURL(raw string) {
	base := discovery.NormalizeBaseURL(raw)
	s.discMu.Lock()
	if s.discCancel != nil {
		s.discCancel()
		s.discCancel = nil
	}
	s.discURL = base
	s.discLastAt = 0
	s.discErr = ""
	s.discPeers = 0
	s.discPublicAddr = ""
	s.discRelayAddr = ""
	s.discRelayID = ""
	s.discRelayAt = 0
	s.discRelayErr = ""
	if base == "" {
		s.discMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.discCancel = cancel
	s.discMu.Unlock()
	s.cfg.Logf("[p2p] 公网发现已启用: %s", base)
	go s.discoveryLoop(ctx, base)
}

func (s *Service) stopDiscovery() {
	s.discMu.Lock()
	if s.discCancel != nil {
		s.discCancel()
		s.discCancel = nil
	}
	s.discMu.Unlock()
}

func (s *Service) discoveryState() (enabled bool, base string, peers int, lastAt int64, errMsg, publicAddr string) {
	s.discMu.Lock()
	defer s.discMu.Unlock()
	return s.discURL != "", s.discURL, s.discPeers, s.discLastAt, s.discErr, s.discPublicAddr
}

func (s *Service) setDiscoveryResult(base string, peers int, publicAddr string, err error) {
	now := time.Now().UnixMilli()
	s.discMu.Lock()
	defer s.discMu.Unlock()
	if s.discURL != base {
		return // 已被新一轮 SetDiscoveryURL 替换
	}
	if err != nil {
		s.discErr = err.Error()
		return
	}
	s.discLastAt = now
	s.discErr = ""
	s.discPeers = peers
	s.discPublicAddr = publicAddr
}

func (s *Service) relayConfig() (addr, id string) {
	s.discMu.Lock()
	defer s.discMu.Unlock()
	if s.discRelayAt == 0 {
		return "", ""
	}
	return s.discRelayAddr, s.discRelayID
}

// setRelayResult 记录本次向中继报到的结果；仅在首次成功或错误变化时返回日志文本，避免每 30 秒刷屏。
func (s *Service) setRelayResult(base, addr, id string, err error) string {
	s.discMu.Lock()
	defer s.discMu.Unlock()
	if s.discURL != base {
		return ""
	}
	if err != nil {
		msg := err.Error()
		if s.discRelayErr == msg {
			return ""
		}
		s.discRelayErr = msg
		return fmt.Sprintf("[p2p] 中继报到失败: %v", err)
	}
	changed := s.discRelayAt == 0
	s.discRelayAddr = addr
	s.discRelayID = id
	s.discRelayAt = time.Now().UnixMilli()
	s.discRelayErr = ""
	if changed {
		return fmt.Sprintf("[p2p] 中继已报到: %s", addr)
	}
	return ""
}

func (s *Service) clearRelay(base string) {
	s.discMu.Lock()
	defer s.discMu.Unlock()
	if s.discURL != base {
		return
	}
	s.discRelayAddr = ""
	s.discRelayID = ""
	s.discRelayAt = 0
	s.discRelayErr = ""
}

// EnableEmbeddedSTUN 让中继节点在同一个 UDP 监听端口上兼做 STUN 服务，
// 这样公网服务器只需开放一个 UDP 端口即可同时提供 STUN 与中继转发。
func (s *Service) EnableEmbeddedSTUN() {
	if s.node == nil {
		return
	}
	s.node.SetRawPacketHook(func(pkt []byte, from *net.UDPAddr) []byte {
		return discovery.STUNBindingResponse(pkt, from)
	})
}

func (s *Service) discoveryLoop(ctx context.Context, base string) {
	interval := s.cfg.DiscoveryInterval
	if interval <= 0 {
		interval = defaultDiscoveryInterval
	}
	if interval < 10*time.Second {
		interval = 10 * time.Second
	}
	s.discoveryCycle(ctx, base)
	// 两个节点几乎同时启动时，先登记的一方可能看不到后登记的一方；
	// 启动后 5 秒补一次查询，让首批公网节点尽快出现在列表里。
	firstRetry := time.NewTimer(5 * time.Second)
	defer firstRetry.Stop()
	select {
	case <-ctx.Done():
		return
	case <-s.closed:
		return
	case <-firstRetry.C:
		s.discoveryCycle(ctx, base)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.closed:
			return
		case <-s.discKick:
			s.discoveryCycle(ctx, base)
		case <-t.C:
			s.discoveryCycle(ctx, base)
		}
	}
}

func (s *Service) discoveryCycle(ctx context.Context, base string) {
	client := discovery.NewClient(base)
	cfgResp, cfgErr := client.Config(ctx)
	stunAddr := strings.TrimSpace(s.cfg.DiscoverySTUN)
	if stunAddr == "" && cfgErr == nil && cfgResp != nil {
		stunAddr = strings.TrimSpace(cfgResp.STUN)
	}
	relayAddr, relayID := "", ""
	if cfgErr == nil && cfgResp != nil {
		relayAddr = strings.TrimSpace(cfgResp.Relay)
		relayID = strings.TrimSpace(cfgResp.RelayID)
	}

	// 先向中继报到（续期 relay 表条目），这样即使后续发现接口偶发失败，中继通道仍然有效。
	if relayAddr != "" && relayID != "" {
		if aerr := s.node.AnnounceRelay(relayAddr, relayID); aerr != nil {
			if msg := s.setRelayResult(base, relayAddr, relayID, aerr); msg != "" {
				s.cfg.Logf("%s", msg)
			}
		} else if msg := s.setRelayResult(base, relayAddr, relayID, nil); msg != "" {
			s.cfg.Logf("%s", msg)
		}
	} else {
		s.clearRelay(base)
	}

	publicAddr := ""
	if stunAddr != "" {
		if ext, err := s.node.ProbeExternal(stunAddr, 2*time.Second); err == nil && ext != nil && ext.IP != nil {
			publicAddr = meeting.FormatEndpoint(ext.IP.String(), ext.Port)
		}
	}

	cardText, err := s.buildDiscoveryCard(publicAddr)
	if err != nil {
		s.setDiscoveryResult(base, 0, publicAddr, err)
		s.cfg.Logf("[p2p] 公网发现构造见面卡失败: %v", err)
		return
	}

	resp, err := client.AnnounceWithIndex(ctx, cardText, s.catalogIndexBytes())
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.setDiscoveryResult(base, 0, publicAddr, err)
		s.cfg.Logf("[p2p] 公网发现登记失败: %v", err)
		return
	}
	valid := s.ingestDiscoveryPeers(resp.Peers)
	s.setDiscoveryResult(base, valid, publicAddr, nil)
	if publicAddr != "" {
		s.cfg.Logf("[p2p] 公网发现已登记: 在线节点 %d 个，公网地址 %s", valid, publicAddr)
	} else {
		s.cfg.Logf("[p2p] 公网发现已登记: 在线节点 %d 个（未获得公网 UDP 映射）", valid)
	}
}

// buildDiscoveryCard 生成包含公网 UDP 映射地址（若 STUN 成功）的当前见面卡，
// 同时更新 card.txt 与本地 DHT 中的见面卡，供其他节点换取最新地址。
func (s *Service) buildDiscoveryCard(publicAddr string) (string, error) {
	addrs := localAddrs(s.node.LocalPort())
	if adv := strings.TrimSpace(s.cfg.AdvertiseAddr); adv != "" {
		dup := false
		for _, a := range addrs {
			if a == adv {
				dup = true
				break
			}
		}
		if !dup {
			addrs = append([]string{adv}, addrs...)
		}
	}
	if publicAddr != "" {
		dup := false
		for _, a := range addrs {
			if a == publicAddr {
				dup = true
				break
			}
		}
		if !dup {
			addrs = append([]string{publicAddr}, addrs...)
		}
	}
	card, err := s.node.Card(addrs, s.cfg.Name, musicNetCardNote)
	if err != nil {
		return "", err
	}
	text, err := card.Encode()
	if err != nil {
		return "", err
	}
	s.setCardText(text)
	return text, nil
}

func (s *Service) setCardText(text string) {
	s.cardMu.Lock()
	changed := s.cardText != text
	s.cardText = text
	s.cardMu.Unlock()
	if !changed {
		return
	}
	_ = os.WriteFile(filepath.Join(s.cfg.Dir, "card.txt"), []byte(text+"\n"), 0o644)
	if s.store != nil {
		s.store.Put(dht.StoreKey(cardKey(s.identity.NodeIDHex())), []byte(text), cardStoreTTL)
	}
}

// setCatalogIndex 更新本机曲目摘要并尽快重新登记到发现服务器，让其他节点能按曲目键快速筛选来源。
func (s *Service) setCatalogIndex(keys []string) {
	idx := discovery.BuildBloomIndex(keys)
	s.indexMu.Lock()
	s.catalogIndex = idx
	s.indexMu.Unlock()
	s.kickDiscovery()
}

func (s *Service) catalogIndexBytes() []byte {
	s.indexMu.RLock()
	defer s.indexMu.RUnlock()
	return s.catalogIndex
}

func (s *Service) kickDiscovery() {
	if s == nil || s.discKick == nil {
		return
	}
	select {
	case s.discKick <- struct{}{}:
	default:
	}
}

// locateIndexCandidates 询问公网发现服务器哪些节点可能持有 key。
// 发现服务器未升级（无 /v1/index）或请求超时时返回 nil，调用方回落到原有的节点目录查询。
func (s *Service) locateIndexCandidates(key string) []string {
	s.discMu.Lock()
	base := s.discURL
	s.discMu.Unlock()
	if base == "" || strings.TrimSpace(key) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()
	resp, err := discovery.NewClient(base).LocateIndex(ctx, key, s.identity.NodeIDHex(), 16)
	if err != nil || resp == nil || len(resp.Peers) == 0 {
		return nil
	}
	ids := make([]string, 0, len(resp.Peers))
	seen := map[string]bool{}
	for _, p := range resp.Peers {
		id := strings.ToLower(strings.TrimSpace(p.NodeID))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func (s *Service) ingestDiscoveryPeers(entries []discovery.PeerEntry) int {
	self := strings.ToLower(s.identity.NodeIDHex())
	// 中继/更新源节点只登记自己供客户端发现，不主动收集和拨号普通节点，避免额外流量与连接。
	if s.cfg.RelayOnly {
		valid := 0
		for _, e := range entries {
			id := strings.ToLower(strings.TrimSpace(e.NodeID))
			if id != "" && id != self {
				valid++
			}
		}
		return valid
	}
	valid := 0
	for _, e := range entries {
		id := strings.ToLower(strings.TrimSpace(e.NodeID))
		if id == "" || id == self {
			continue
		}
		card, err := meeting.DecodeCard(strings.TrimSpace(e.Card))
		if err != nil || !isMusicNetCard(card) || strings.ToLower(card.NodeID) != id {
			continue
		}
		pid := s.addPeer(card, "discovery")
		valid++
		if s.node.SessionState(pid) != "alive" {
			go s.connect(pid)
		}
	}
	if valid > 0 {
		// 发现节点后尽快在后台静默同步安卓共享包；按 60 秒节流，不阻塞发现流程。
		s.triggerSharedAndroidSync()
	}
	return valid
}
