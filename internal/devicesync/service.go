// Package devicesync 实现自有设备之间的收藏、歌单与设置同步。
//
// 同步码是一串随机生成的 32 字节密钥（base64url 编码），只有输入同一同步码的设备才能解密同步快照。
// 每个节点把自己的同步快照加密后发布到 Yao 网络（musicnet:device-sync:<nodeID>），
// 其他在线节点尝试拉取并用同一同步码解密：密钥不匹配的节点会直接忽略，不会泄露内容。
package devicesync

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"musicnet/internal/config"
	"musicnet/internal/library"
)

const (
	snapshotVersion      = 1
	maxSnapshotPlainSize = 8 << 20
	maxSnapshotWireSize  = 8 << 20
	peerRetryDelay       = 2 * time.Minute
	peerSuccessDelay     = 20 * time.Second
	publishRefreshEvery  = 10 * time.Minute
	syncLoopEvery        = 30 * time.Second
	debounceDelay        = 1200 * time.Millisecond
)

var snapshotAAD = []byte("musicnet-device-sync-v1")

// Transport 是同步服务依赖的 P2P 传输能力（由 p2p.Service 实现）。
type Transport interface {
	SelfNodeID() string
	DeviceSyncPeers() []string
	PublishDeviceSync(data []byte) error
	FetchDeviceSync(peerID string) ([]byte, error)
}

// Deps 是 Service 的依赖集合。
type Deps struct {
	Lib       *library.Library
	Settings  *config.Store
	Transport Transport
	Logf      func(format string, args ...any)
	// OnSettingsApplied 在远程设置覆盖本机设置后调用，用于让缓存上限/做种/发现服务器等立即生效。
	OnSettingsApplied func(config.Settings)
	// OnLibraryChanged 在远程收藏/歌单合并后调用（例如触发网络共享歌单刷新）。
	OnLibraryChanged func()
}

// Snapshot 是设备间同步的明文快照。
type Snapshot struct {
	Version   int                 `json:"version"`
	Node      string              `json:"node"`
	UpdatedAt int64               `json:"updated_at"`
	Settings  config.SyncSettings `json:"settings"`
	Library   library.SyncState   `json:"library"`
}

// Status 是对外展示的同步状态。
type Status struct {
	Enabled       bool     `json:"enabled"`
	KeySet        bool     `json:"key_set"`
	NodeID        string   `json:"node_id"`
	Syncing       bool     `json:"syncing"`
	LastSyncAt    int64    `json:"last_sync_at,omitempty"`
	LastPublishAt int64    `json:"last_publish_at,omitempty"`
	LastError     string   `json:"last_error,omitempty"`
	PeersTried    int      `json:"peers_tried"`
	PeersSynced   int      `json:"peers_synced"`
	Devices       []string `json:"devices"`
}

// Service 管理设备同步的加解密、合并、发布与后台轮询。
type Service struct {
	d Deps

	mu            sync.Mutex
	syncing       bool
	lastSyncAt    int64
	lastPublishAt int64
	lastError     string
	peersTried    int
	peersSynced   int
	devices       []string
	peerNext      map[string]time.Time
	lastPubHash   string
	lastPubKeyID  string
	lastPubAt     time.Time
	syncMu        sync.Mutex
	kick          chan struct{}
	closed        chan struct{}
	once          sync.Once
}

// New 构造设备同步服务（不自动开始后台循环，需调用 Start）。
func New(d Deps) *Service {
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	return &Service{
		d: d, peerNext: map[string]time.Time{},
		kick: make(chan struct{}, 1), closed: make(chan struct{}),
	}
}

// Start 启动后台同步循环。
func (s *Service) Start() {
	if s == nil {
		return
	}
	go s.loop()
	s.NotifyLocalChange()
}

// Close 停止后台同步循环。
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() { close(s.closed) })
}

// GenerateKey 生成新的同步码（32 字节随机密钥，base64url 无填充）。
func GenerateKey() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func decodeKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("未设置同步码")
	}
	encs := []*base64.Encoding{
		base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding,
	}
	for _, enc := range encs {
		if b, err := enc.DecodeString(raw); err == nil {
			if len(b) == 32 {
				return b, nil
			}
		}
	}
	return nil, errors.New("同步码格式无效（需要 32 字节密钥）")
}

// NotifyLocalChange 请求尽快发布一次本机变化；关闭状态下不会实际执行。
func (s *Service) NotifyLocalChange() {
	if s == nil || s.kick == nil {
		return
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// SyncNowAsync 异步立即触发一次同步与发布。
func (s *Service) SyncNowAsync() { s.NotifyLocalChange() }

func (s *Service) loop() {
	tick := time.NewTicker(syncLoopEvery)
	defer tick.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-s.closed:
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.kick:
			if timer == nil {
				timer = time.NewTimer(debounceDelay)
				timerC = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(debounceDelay)
			}
		case <-timerC:
			timer, timerC = nil, nil
			_ = s.syncOnce(true)
		case <-tick.C:
			_ = s.syncOnce(false)
		}
	}
}

// SyncNow 立即同步执行一次（强制拉取所有候选设备的快照并合并，然后发布本机快照）。
func (s *Service) SyncNow() error {
	if s == nil {
		return nil
	}
	return s.syncOnce(true)
}

func (s *Service) syncOnce(force bool) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.setSyncing(true)
	defer s.setSyncing(false)
	if s.d.Settings == nil || s.d.Lib == nil {
		return nil
	}
	cfg := s.d.Settings.Get()
	if !cfg.DeviceSyncEnabled || strings.TrimSpace(cfg.DeviceSyncKey) == "" {
		s.setError("")
		return nil
	}
	key, err := decodeKey(cfg.DeviceSyncKey)
	if err != nil {
		s.setError(err.Error())
		return err
	}
	if s.d.Transport == nil {
		err := errors.New("P2P 节点未启用")
		s.setError(err.Error())
		return err
	}
	self := s.d.Transport.SelfNodeID()
	if self == "" {
		err := errors.New("缺少本机节点身份")
		s.setError(err.Error())
		return err
	}

	// 1) 拉取其他节点发布的快照，用同一同步码解密；解密失败的节点直接忽略。
	peers := s.syncPeers(self)
	sort.Strings(peers)
	now := time.Now()
	s.mu.Lock()
	peerNext := make(map[string]time.Time, len(s.peerNext))
	for k, v := range s.peerNext {
		peerNext[k] = v
	}
	s.mu.Unlock()
	setPeerNext := func(id string, at time.Time) {
		s.mu.Lock()
		s.peerNext[id] = at
		s.mu.Unlock()
	}
	tried := 0
	synced := 0
	devices := []string{}
	var firstErr error
	for _, peerID := range peers {
		if !force {
			if next, ok := peerNext[peerID]; ok && now.Before(next) {
				continue
			}
		}
		tried++
		blob, ferr := s.d.Transport.FetchDeviceSync(peerID)
		if ferr != nil {
			setPeerNext(peerID, now.Add(peerRetryDelay))
			if firstErr == nil {
				firstErr = ferr
			}
			continue
		}
		remote, derr := s.decryptSnapshot(key, blob)
		if derr != nil {
			// 对方使用不同同步码或不是自有设备：保持安静，拉长下次检查间隔。
			setPeerNext(peerID, now.Add(5*time.Minute))
			continue
		}
		if remote.Node != peerID || remote.Version != snapshotVersion {
			setPeerNext(peerID, now.Add(5*time.Minute))
			continue
		}
		synced++
		devices = append(devices, peerID)
		setPeerNext(peerID, now.Add(peerSuccessDelay))
		s.applyRemote(remote)
	}

	// 2) 发布合并后的本机快照，供其他自有设备拉取。
	pubErr := s.publishLocal(key, self)
	if pubErr != nil {
		s.setError(pubErr.Error())
		s.updateRunStatus(tried, synced, len(peers), devices, pubErr)
		return pubErr
	}
	if firstErr != nil && synced == 0 && len(peers) > 0 {
		// 其他节点暂时不可达不影响本机发布，但记录一条非致命提示便于排查。
		s.d.Logf("[device-sync] 暂无可用设备（尝试 %d 台）: %v", tried, firstErr)
	}
	if synced > 0 {
		s.d.Logf("[device-sync] 已与 %d 台自有设备同步（当前共发现 %d 台在线节点）", synced, len(peers))
	}
	s.updateRunStatus(tried, synced, len(peers), devices, nil)
	return nil
}

func (s *Service) syncPeers(self string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range s.d.Transport.DeviceSyncPeers() {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || id == self || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (s *Service) applyRemote(remote *Snapshot) {
	// 先合并曲库，再应用设置，避免两个步骤互相影响。
	if res, err := s.d.Lib.ApplySyncState(remote.Library); err != nil {
		s.d.Logf("[device-sync] 合并远程曲库失败（%s）: %v", shortNode(remote.Node), err)
	} else if res.Changed && s.d.OnLibraryChanged != nil {
		s.d.OnLibraryChanged()
	}
	if cur, changed, err := s.d.Settings.ApplySync(remote.Settings); err != nil {
		s.d.Logf("[device-sync] 应用远程设置失败（%s）: %v", shortNode(remote.Node), err)
	} else if changed {
		if s.d.OnSettingsApplied != nil {
			s.d.OnSettingsApplied(cur)
		}
		s.d.Logf("[device-sync] 已应用来自设备 %s 的设置", shortNode(remote.Node))
	}
}

func (s *Service) buildSnapshot(node string) ([]byte, error) {
	libState, err := s.d.Lib.ExportSyncState()
	if err != nil {
		return nil, fmt.Errorf("导出本地曲库失败: %w", err)
	}
	snap := Snapshot{
		Version: snapshotVersion, Node: node, UpdatedAt: time.Now().UnixMilli(),
		Settings: s.d.Settings.Get().SyncView(),
		Library:  libState,
	}
	plain, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	if len(plain) > maxSnapshotPlainSize {
		// 曲库特别大时先压缩，压缩后仍超限则直接报错，避免无界占用内存。
		return nil, fmt.Errorf("同步快照过大（%.1f MB，上限 %d MB）", float64(len(plain))/(1<<20), maxSnapshotPlainSize>>20)
	}
	return plain, nil
}

func (s *Service) publishLocal(key []byte, self string) error {
	plain, err := s.buildSnapshot(self)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(plain)
	hash := hex.EncodeToString(sum[:])
	keySum := sha256.Sum256(key)
	keyID := hex.EncodeToString(keySum[:8])
	s.mu.Lock()
	if keyID != s.lastPubKeyID {
		// 同步码变化后此前基于旧同步码的节点检查缓存已失效，重新尝试所有候选设备。
		s.peerNext = map[string]time.Time{}
	}
	sameRecent := hash == s.lastPubHash && keyID == s.lastPubKeyID && time.Since(s.lastPubAt) < publishRefreshEvery
	s.mu.Unlock()
	if sameRecent {
		return nil
	}
	gz, err := gzipBytes(plain)
	if err != nil {
		return err
	}
	wire, err := encryptSnapshot(key, gz)
	if err != nil {
		return err
	}
	if len(wire) > maxSnapshotWireSize {
		return fmt.Errorf("加密后的同步快照过大（%.1f MB）", float64(len(wire))/(1<<20))
	}
	if err := s.d.Transport.PublishDeviceSync(wire); err != nil {
		return fmt.Errorf("发布同步快照失败: %w", err)
	}
	s.mu.Lock()
	s.lastPubHash = hash
	s.lastPubKeyID = keyID
	s.lastPubAt = time.Now()
	s.lastPublishAt = s.lastPubAt.UnixMilli()
	s.mu.Unlock()
	return nil
}

func (s *Service) decryptSnapshot(key, wire []byte) (*Snapshot, error) {
	gz, err := decryptSnapshot(key, wire)
	if err != nil {
		return nil, err
	}
	plain, err := gunzipLimited(gz, maxSnapshotPlainSize)
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(plain, &snap); err != nil {
		return nil, errors.New("同步快照解析失败")
	}
	return &snap, nil
}

func encryptSnapshot(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plain, snapshotAAD)
	return append(nonce, sealed...), nil
}

func decryptSnapshot(key, wire []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(wire) < ns+gcm.Overhead() {
		return nil, errors.New("同步快照长度不足")
	}
	nonce, ct := wire[:ns], wire[ns:]
	plain, err := gcm.Open(nil, nonce, ct, snapshotAAD)
	if err != nil {
		return nil, errors.New("同步码不匹配或内容被篡改")
	}
	return plain, nil
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gunzipLimited(data []byte, limit int64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	lr := io.LimitReader(zr, limit+1)
	out, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, errors.New("同步快照解压后过大")
	}
	return out, nil
}

func shortNode(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func (s *Service) setSyncing(v bool) {
	s.mu.Lock()
	s.syncing = v
	s.mu.Unlock()
}

func (s *Service) setError(msg string) {
	s.mu.Lock()
	s.lastError = msg
	s.mu.Unlock()
}

func (s *Service) updateRunStatus(tried, synced, knownPeers int, devices []string, err error) {
	s.mu.Lock()
	s.lastSyncAt = time.Now().UnixMilli()
	if tried > 0 || knownPeers == 0 {
		s.peersTried = tried
		s.peersSynced = synced
		s.devices = append([]string{}, devices...)
	}
	if err != nil {
		s.lastError = err.Error()
	} else {
		s.lastError = ""
	}
	s.mu.Unlock()
}

// Status 返回当前同步配置与最近一次运行状态。
func (s *Service) Status() Status {
	st := Status{Devices: []string{}}
	if s == nil {
		return st
	}
	s.mu.Lock()
	st.NodeID = ""
	st.Syncing = s.syncing
	st.LastSyncAt = s.lastSyncAt
	st.LastPublishAt = s.lastPublishAt
	st.LastError = s.lastError
	st.PeersTried = s.peersTried
	st.PeersSynced = s.peersSynced
	st.Devices = append(st.Devices, s.devices...)
	s.mu.Unlock()
	if s.d.Transport != nil {
		st.NodeID = s.d.Transport.SelfNodeID()
	}
	if s.d.Settings != nil {
		cfg := s.d.Settings.Get()
		st.Enabled = cfg.DeviceSyncEnabled
		_, err := decodeKey(cfg.DeviceSyncKey)
		st.KeySet = err == nil
	}
	return st
}
