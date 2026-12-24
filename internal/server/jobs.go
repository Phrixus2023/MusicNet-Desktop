package server

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Job 是一次「准备播放（缓存命中 / P2P 取回 / 在线下载）」任务的状态。
type Job struct {
	mu sync.Mutex

	ID       string `json:"id"`
	Key      string `json:"key"`
	State    string `json:"state"` // running | done | error
	Phase    string `json:"phase"`
	Progress int    `json:"progress"`
	Origin   string `json:"origin,omitempty"` // cache | p2p | online
	Peer     string `json:"peer,omitempty"`
	PeerName string `json:"peer_name,omitempty"`
	// CrossSource 表示 P2P 是按「同曲」跨音源匹配命中的，MatchedKey 是对端目录里实际命中的条目键。
	CrossSource bool   `json:"cross_source,omitempty"`
	MatchedKey  string `json:"matched_key,omitempty"`
	// Fallback 表示原音源解析/下载失败后，自动切换到的其它音源 id（如 netease）。
	Fallback string `json:"fallback,omitempty"`
	// StreamGen > 0 表示本次准备已经可以边下边播；每次切换提供者/音源会递增。
	StreamGen int    `json:"stream_gen,omitempty"`
	Hash      string `json:"hash,omitempty"`
	Ext       string `json:"ext,omitempty"`
	Note      string `json:"note,omitempty"`
	Error     string `json:"error,omitempty"`
	UpdatedAt int64  `json:"updated_at"`

	stream *trackStream
}

func (j *Job) snapshot() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	return &Job{
		ID: j.ID, Key: j.Key, State: j.State, Phase: j.Phase, Progress: j.Progress,
		Origin: j.Origin, Peer: j.Peer, PeerName: j.PeerName, CrossSource: j.CrossSource, MatchedKey: j.MatchedKey, Fallback: j.Fallback, StreamGen: j.StreamGen, Hash: j.Hash, Ext: j.Ext,
		Note: j.Note, Error: j.Error, UpdatedAt: j.UpdatedAt,
	}
}

func (j *Job) set(fn func(j *Job)) {
	j.mu.Lock()
	fn(j)
	j.UpdatedAt = time.Now().UnixMilli()
	j.mu.Unlock()
}

func (j *Job) setPhase(phase string, progress int) {
	j.set(func(j *Job) {
		j.Phase = phase
		j.Progress = progress
	})
}

func (j *Job) setNote(note string) {
	j.set(func(j *Job) { j.Note = note })
}

func (j *Job) finish(origin string, hash, ext, peer, peerName string) {
	j.set(func(j *Job) {
		j.State = "done"
		j.Phase = "done"
		j.Progress = 100
		j.Origin = origin
		j.Hash = hash
		j.Ext = ext
		j.Peer = peer
		j.PeerName = peerName
	})
	if j.stream != nil {
		j.stream.Finish(hash)
	}
}

func (j *Job) fail(msg string) {
	j.set(func(j *Job) {
		j.State = "error"
		j.Phase = "error"
		j.Progress = 100
		j.Error = msg
	})
	if j.stream != nil {
		j.stream.Fail(msg)
	}
}

type jobStore struct {
	mu  sync.Mutex
	seq atomic.Uint64
	m   map[string]*Job
}

func newJobStore() *jobStore { return &jobStore{m: map[string]*Job{}} }

func (js *jobStore) create(key string) *Job {
	now := time.Now().UnixMilli()
	id := fmt.Sprintf("j%d-%d", now, js.seq.Add(1))
	j := &Job{ID: id, Key: key, State: "running", Phase: "queued", Progress: 1, UpdatedAt: now, stream: newTrackStream()}
	js.mu.Lock()
	// 清理超过 1 小时的旧任务。
	for k, old := range js.m {
		if s := old.snapshot(); now-s.UpdatedAt > 3600_000 {
			delete(js.m, k)
		}
	}
	js.m[id] = j
	js.mu.Unlock()
	return j
}

func (js *jobStore) get(id string) (*Job, bool) {
	j, ok := js.live(id)
	if !ok {
		return nil, false
	}
	return j.snapshot(), true
}

// live 返回未脱敏的任务对象，供音频流处理器实时读取数据与等待唤醒。
func (js *jobStore) live(id string) (*Job, bool) {
	js.mu.Lock()
	j, ok := js.m[id]
	js.mu.Unlock()
	return j, ok
}
