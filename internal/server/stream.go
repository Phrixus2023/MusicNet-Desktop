package server

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"musicnet/internal/cache"
)

var errStreamReset = errors.New("stream reset")

// trackStream 是准备任务与 HTTP 音频流之间的“边下边播”缓冲区。
// 下载/取回线程逐块写入，播放器请求 /api/stream/{jobId} 后从当前已写入位置持续读取。
type trackStream struct {
	mu      sync.Mutex
	cond    *sync.Cond
	gen     int
	data    []byte
	total   int64
	ext     string
	done    bool
	errMsg  string
	hash    string
	readers int
}

func newTrackStream() *trackStream {
	s := &trackStream{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *trackStream) Begin(total int64, ext string) {
	s.mu.Lock()
	s.gen++
	s.data = nil
	s.total = total
	s.ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	s.done = false
	s.errMsg = ""
	s.hash = ""
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *trackStream) Gen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

func (s *trackStream) Write(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.gen == 0 {
		s.mu.Unlock()
		return errors.New("音频流尚未初始化")
	}
	if s.done {
		s.mu.Unlock()
		return errors.New("音频流已结束")
	}
	s.data = append(s.data, p...)
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}

// Abort 结束当前这一代流（例如 P2P 提供者失败，马上要切换下一个提供者或在线音源）。
func (s *trackStream) Abort(err error) {
	s.mu.Lock()
	if s.gen == 0 {
		s.mu.Unlock()
		return
	}
	s.done = true
	if err != nil {
		s.errMsg = err.Error()
	}
	if s.readers == 0 {
		s.data = nil
	}
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *trackStream) Fail(msg string) {
	s.mu.Lock()
	if s.gen == 0 {
		s.mu.Unlock()
		return
	}
	s.done = true
	s.errMsg = msg
	if s.readers == 0 {
		s.data = nil
	}
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Finish 标记整首已校验并写入本地缓存；已建立的流继续读完，新的请求改由缓存文件提供。
func (s *trackStream) Finish(hash string) {
	s.mu.Lock()
	if s.gen == 0 {
		s.mu.Unlock()
		return
	}
	s.done = true
	s.hash = hash
	s.errMsg = ""
	if s.readers == 0 {
		s.data = nil
	}
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Job 实现 p2p.TrackSink：P2P 每取回一个已校验的块就写入本任务的播放流。
func (j *Job) Begin(total int64, ext string) {
	if j.stream == nil {
		return
	}
	j.stream.Begin(total, ext)
	gen := j.stream.Gen()
	j.set(func(j *Job) { j.StreamGen = gen })
}

func (j *Job) Write(p []byte) error {
	if j.stream == nil {
		return nil
	}
	return j.stream.Write(p)
}

func (j *Job) Abort(err error) {
	if j.stream != nil {
		j.stream.Abort(err)
	}
}

type trackStreamReader struct {
	s   *trackStream
	gen int
	off int64
}

func (r *trackStreamReader) Read(p []byte) (int, error) {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.gen != r.gen {
			return 0, errStreamReset
		}
		if r.off < int64(len(s.data)) {
			n := copy(p, s.data[r.off:])
			r.off += int64(n)
			return n, nil
		}
		if s.done {
			if s.errMsg != "" && r.off == 0 {
				return 0, errors.New(s.errMsg)
			}
			return 0, io.EOF
		}
		s.cond.Wait()
	}
}

// handleStream 边下边播入口：请求会保持连接，随着准备任务写入数据持续响应。
// 任务已经完成时直接改用本地缓存文件，支持后续拖动进度（Range）。
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	j, ok := s.jobs.live(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "播放任务不存在或已过期")
		return
	}
	snap := j.snapshot()
	if snap.State == "done" && snap.Hash != "" {
		s.serveAudioHash(w, r, snap.Hash)
		return
	}
	if snap.State == "error" {
		msg := snap.Error
		if msg == "" {
			msg = "音频准备失败"
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	st := j.stream
	if st == nil {
		writeErr(w, http.StatusNotFound, "音频尚未开始传输")
		return
	}
	st.mu.Lock()
	gen := st.gen
	if gen == 0 {
		st.mu.Unlock()
		writeErr(w, http.StatusNotFound, "音频尚未开始传输")
		return
	}
	st.readers++
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		st.readers--
		if st.readers == 0 && st.done {
			st.data = nil
		}
		st.mu.Unlock()
	}()

	// 等到第一批音频到达（或流被中止/切代）再决定响应头。
	st.mu.Lock()
	for st.gen == gen && len(st.data) == 0 && !st.done {
		st.cond.Wait()
	}
	if st.gen != gen {
		st.mu.Unlock()
		writeErr(w, http.StatusConflict, "音频源已切换，请重新加载")
		return
	}
	if len(st.data) == 0 && st.done {
		msg := st.errMsg
		hash := st.hash
		st.mu.Unlock()
		if hash != "" {
			s.serveAudioHash(w, r, hash)
			return
		}
		if msg == "" {
			msg = "音频流已结束"
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	total := st.total
	ext := st.ext
	st.mu.Unlock()

	start, end := int64(0), int64(-1)
	status := http.StatusOK
	acceptRanges := total > 0
	contentLen := total
	if total > 0 {
		if rng := strings.TrimSpace(r.Header.Get("Range")); rng != "" {
			rs, re, ok, invalid := parseByteRange(rng, total)
			if invalid {
				w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(total, 10))
				writeErr(w, http.StatusRequestedRangeNotSatisfiable, "请求的音频范围无效")
				return
			}
			if ok {
				start, end = rs, re
				contentLen = end - start + 1
				status = http.StatusPartialContent
				w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+"/"+strconv.FormatInt(total, 10))
			}
		}
	}

	w.Header().Set("Content-Type", cache.ContentType(ext))
	w.Header().Set("Cache-Control", "no-store")
	if acceptRanges {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	if contentLen > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(contentLen, 10))
	}
	w.WriteHeader(status)

	tr := &trackStreamReader{s: st, gen: gen, off: start}
	var src io.Reader = tr
	if contentLen > 0 {
		src = io.LimitReader(tr, contentLen)
	}
	buf := make([]byte, 32*1024)
	fl, _ := w.(http.Flusher)
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			return
		}
	}
}

// parseByteRange 解析单段 Range（bytes=start-end / bytes=start- / bytes=-suffix）。
func parseByteRange(h string, total int64) (start, end int64, ok, invalid bool) {
	if total <= 0 || !strings.HasPrefix(strings.ToLower(h), "bytes=") {
		return 0, 0, false, false
	}
	spec := strings.TrimSpace(h[len("bytes="):])
	if spec == "" || strings.Contains(spec, ",") {
		return 0, 0, false, false
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false, true
	}
	a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if a == "" {
		// 后缀范围：最后 N 字节。
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, true
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true, false
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 {
		return 0, 0, false, true
	}
	if start >= total {
		return 0, 0, false, true
	}
	end = total - 1
	if b != "" {
		end, err = strconv.ParseInt(b, 10, 64)
		if err != nil || end < start {
			return 0, 0, false, true
		}
		if end >= total {
			end = total - 1
		}
	}
	return start, end, true, false
}
