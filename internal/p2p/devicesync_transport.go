package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"musicnet/internal/hostcore/yaochunk"
)

// 设备同步快照通过 Yao P2P 的对象存储传输：
// 每个节点发布加密后的同步快照，指针键为 musicnet:device-sync:<nodeID>。
// 内容由 devicesync 包使用自有设备共享的同步码加密，P2P 层只负责签名、分块与完整性校验。
const (
	deviceSyncKeyPrefix = "musicnet:device-sync:"
	maxDeviceSyncSize   = 8 << 20
)

func deviceSyncKey(owner string) string { return deviceSyncKeyPrefix + owner }

// SelfNodeID 返回本机节点 ID。
func (s *Service) SelfNodeID() string {
	if s == nil || s.identity == nil {
		return ""
	}
	return s.identity.NodeIDHex()
}

// DeviceSyncPeers 返回可尝试同步的设备节点 ID（当前在线或手动添加的节点）。
func (s *Service) DeviceSyncPeers() []string {
	if s == nil || s.identity == nil {
		return nil
	}
	self := s.identity.NodeIDHex()
	seen := map[string]bool{}
	var out []string
	for _, p := range s.Peers() {
		if p.ID == "" || p.ID == self || seen[p.ID] {
			continue
		}
		if !p.Online && !p.Manual {
			continue
		}
		seen[p.ID] = true
		out = append(out, p.ID)
	}
	return out
}

// PublishDeviceSync 发布本节点的加密设备同步快照。
func (s *Service) PublishDeviceSync(data []byte) error {
	if s == nil || s.identity == nil {
		return errors.New("P2P 节点未启用")
	}
	if len(data) == 0 || len(data) > maxDeviceSyncSize {
		return fmt.Errorf("设备同步快照大小非法（%d 字节）", len(data))
	}
	owner := s.identity.NodeIDHex()
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	pub := &bridgePublisher{s: s}
	if err := s.publishBlob(pub, owner, hash, "device-sync.bin", data, manifestTTL, nil); err != nil {
		return err
	}
	ptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: hash, Size: int64(len(data)), UpdatedAt: time.Now().UnixMilli()})
	if _, err := pub.Publish(deviceSyncKey(owner), ptr, manifestTTL); err != nil {
		return fmt.Errorf("发布设备同步指针失败: %w", err)
	}
	return nil
}

// FetchDeviceSync 从指定节点读取并校验设备同步快照（内容是否可解密由上层判断）。
func (s *Service) FetchDeviceSync(peerID string) ([]byte, error) {
	if s == nil || s.identity == nil {
		return nil, errors.New("P2P 节点未启用")
	}
	peerID = strings.ToLower(strings.TrimSpace(peerID))
	if peerID == "" {
		return nil, errors.New("缺少节点 ID")
	}
	card := s.peerCard(peerID)
	if card == nil {
		return nil, errors.New("缺少该节点见面卡")
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, fmt.Errorf("节点公钥无效: %w", err)
	}
	if s.node.SessionState(peerID) != "alive" {
		if err := s.dialCard(card, 4*time.Second); err != nil {
			return nil, fmt.Errorf("连接节点失败: %w", err)
		}
	}
	rawPtr, err := retryBytes(2, func() ([]byte, error) { return s.fetchKeyFor(peerID, true)(deviceSyncKey(peerID)) })
	if err != nil {
		return nil, fmt.Errorf("节点尚未发布设备同步快照: %w", err)
	}
	var ptr catalogPointer
	if err := json.Unmarshal(rawPtr, &ptr); err != nil || ptr.Node != peerID || !isHex64(ptr.Hash) || ptr.Size <= 0 || ptr.Size > maxDeviceSyncSize {
		return nil, errors.New("设备同步指针非法")
	}
	fetcher := retryFetch(fetchFn(s.fetchKeyFor(peerID, false)), 2)
	m, err := chunk.FetchManifest(fetcher, ptr.Hash)
	if err != nil {
		return nil, fmt.Errorf("取设备同步清单失败: %w", err)
	}
	if m.Pub != peerID || m.FileID != ptr.Hash || m.Size != ptr.Size {
		return nil, errors.New("设备同步清单与指针不符")
	}
	if err := m.Verify(pub); err != nil {
		return nil, fmt.Errorf("设备同步清单验签失败: %w", err)
	}
	data, err := chunk.AssembleBlocks(fetcher, m, ptr.Hash, ptr.Size)
	if err != nil {
		return nil, fmt.Errorf("取设备同步内容失败: %w", err)
	}
	if len(data) > maxDeviceSyncSize {
		return nil, errors.New("设备同步快照过大")
	}
	return data, nil
}
