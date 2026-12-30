package p2p

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"musicnet/internal/hostcore/yaodht"
)

const (
	defaultSeedScheduleStart = "00:00"
	defaultSeedScheduleEnd   = "00:00"
	seedAudioServeWorkers    = 32
	audioTouchThrottle       = 30 * time.Second
)

// uploadLimiter 是一个无突发的上传限速器：按字节数预约发送时间，调用方按返回的延迟等待。
type uploadLimiter struct {
	mu       sync.Mutex
	limitBps int64
	next     time.Time
	now      func() time.Time
}

func newUploadLimiter() *uploadLimiter {
	return &uploadLimiter{now: time.Now}
}

func (l *uploadLimiter) clock() time.Time {
	if l != nil && l.now != nil {
		return l.now()
	}
	return time.Now()
}

// setLimitKBps 设置上传上限（KB/s，0 表示不限）。修改上限后重置排队窗口。
func (l *uploadLimiter) setLimitKBps(kb int) {
	if l == nil {
		return
	}
	if kb < 0 {
		kb = 0
	}
	l.mu.Lock()
	l.limitBps = int64(kb) * 1024
	l.next = time.Time{}
	l.mu.Unlock()
}

// reserve 预约发送 n 字节需要等待的时间，并推进下一次可用时间。
func (l *uploadLimiter) reserve(n int) time.Duration {
	if l == nil || n <= 0 {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limitBps <= 0 {
		l.next = time.Time{}
		return 0
	}
	now := l.clock()
	if l.next.Before(now) {
		l.next = now
	}
	wait := l.next.Sub(now)
	dur := time.Duration(float64(n) * float64(time.Second) / float64(l.limitBps))
	if dur < time.Millisecond {
		dur = time.Millisecond
	}
	l.next = l.next.Add(dur)
	return wait
}

func parseSeedMinutes(v string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// seedScheduleAllows 判断当前本地时间是否处于允许做种的时段。
// 未启用时段控制时始终允许；开始与结束相同表示全天；start > end 表示跨午夜时段。
func seedScheduleAllows(enabled bool, startMin, endMin int, now time.Time) bool {
	if !enabled {
		return true
	}
	cur := now.Hour()*60 + now.Minute()
	if startMin == endMin {
		return true
	}
	if startMin < endMin {
		return cur >= startMin && cur < endMin
	}
	return cur >= startMin || cur < endMin
}

// SetSeedControl 更新做种上传限速与做种时段。
func (s *Service) SetSeedControl(limitKB int, scheduleEnabled bool, start, end string) {
	if s == nil {
		return
	}
	if limitKB < 0 {
		limitKB = 0
	}
	sm, ok := parseSeedMinutes(start)
	if !ok {
		sm, _ = parseSeedMinutes(defaultSeedScheduleStart)
		start = defaultSeedScheduleStart
	}
	em, ok := parseSeedMinutes(end)
	if !ok {
		em, _ = parseSeedMinutes(defaultSeedScheduleEnd)
		end = defaultSeedScheduleEnd
	}
	s.seedCtlMu.Lock()
	s.seedUploadLimitKB = limitKB
	s.seedScheduleEnabled = scheduleEnabled
	s.seedScheduleStart = start
	s.seedScheduleEnd = end
	s.seedStartMin = sm
	s.seedEndMin = em
	s.seedCtlMu.Unlock()
	if s.seedLimiter != nil {
		s.seedLimiter.setLimitKBps(limitKB)
	}
}

func (s *Service) seedControlState() (limitKB int, enabled bool, start, end string, startMin, endMin int) {
	s.seedCtlMu.RLock()
	limitKB = s.seedUploadLimitKB
	enabled = s.seedScheduleEnabled
	start = s.seedScheduleStart
	end = s.seedScheduleEnd
	startMin = s.seedStartMin
	endMin = s.seedEndMin
	s.seedCtlMu.RUnlock()
	return
}

func (s *Service) seedScheduleActive(now time.Time) bool {
	_, enabled, _, _, sm, em := s.seedControlState()
	return s.Seeding() && seedScheduleAllows(enabled, sm, em, now)
}

// canServeAudioNow 判断当前是否允许向其他节点上传音乐音频块。
// 做种总开关关闭或不在做种时段时都不再响应音频块请求，对端会自动回退其它节点 / 在线音源。
func (s *Service) canServeAudioNow() bool {
	if s == nil {
		return false
	}
	return s.seedScheduleActive(time.Now())
}

// waitSeedUpload 按限速预约等待；节点关闭时提前返回 false。
func (s *Service) waitSeedUpload(n int) bool {
	if s.seedLimiter == nil {
		return true
	}
	wait := s.seedLimiter.reserve(n)
	if wait <= 0 {
		select {
		case <-s.closed:
			return false
		default:
			return true
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-s.closed:
		return false
	}
}

// touchServedAudio 对刚被其他节点取走的音频做限频访问时间更新，让热门共享内容在 LRU 清理中更晚被淘汰。
func (s *Service) touchServedAudio(trackHash string) {
	if s == nil || s.cfg.Store == nil || trackHash == "" {
		return
	}
	now := time.Now().UnixMilli()
	s.audioTouchMu.Lock()
	if s.audioTouch == nil {
		s.audioTouch = map[string]int64{}
	}
	if prev, ok := s.audioTouch[trackHash]; ok && now-prev < audioTouchThrottle.Milliseconds() {
		s.audioTouchMu.Unlock()
		return
	}
	if len(s.audioTouch) > 4096 {
		s.audioTouch = map[string]int64{}
	}
	s.audioTouch[trackHash] = now
	s.audioTouchMu.Unlock()
	s.cfg.Store.TouchByHash(trackHash)
}

// sendLocalAudioChunk 在异步 worker 中读取并回传一个已校验的音频块（受上传限速约束）。
func (s *Service) sendLocalAudioChunk(fromNode string, rpc *dht.RPC, ref audioChunkRef) {
	defer func() { <-s.serveSem }()
	if rpc == nil || !s.canServeAudioNow() || !s.audioTrackAllowed(ref.trackHash) {
		return
	}
	data, err := s.cfg.Store.ReadPartAt(ref.trackHash, ref.part, ref.offset, ref.length)
	if err != nil || len(data) != ref.length {
		return
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ref.hash {
		return
	}
	if !s.waitSeedUpload(len(data)) || !s.canServeAudioNow() {
		return
	}
	resp := &dht.RPC{
		Type: dht.TypeFindValue, From: s.br.SelfID, MsgID: rpc.MsgID,
		Target: rpc.Target, Value: data,
	}
	raw, err := dht.MarshalRPC(resp)
	if err != nil {
		return
	}
	if err := s.node.Send(fromNode, raw); err == nil {
		s.noteServed(fromNode, ref.target, int64(len(data)))
		s.touchServedAudio(ref.trackHash)
	}
}
