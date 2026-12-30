package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"time"
)

// startProviderServer 启动本机回环 HTTP 供值回调：
// 音频块不进宿主内存 DHT，宿主收到 FIND_VALUE 时按语义键回调这里，
// 由本进程从磁盘按需读取、限速并记账后再回给宿主。
func (s *Service) startProviderServer() error {
	if s == nil || s.identity == nil || s.identity.HostClient() == nil {
		return nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/dht/value", s.handleProviderValue)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	s.providerMu.Lock()
	s.providerLn = ln
	s.providerSrv = srv
	s.providerURL = "http://" + ln.Addr().String() + "/dht/value"
	s.providerMu.Unlock()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (s *Service) stopProviderServer() {
	if s == nil {
		return
	}
	s.providerMu.Lock()
	srv := s.providerSrv
	s.providerSrv = nil
	s.providerLn = nil
	s.providerURL = ""
	s.providerMu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

func (s *Service) providerCallbackURL() string {
	if s == nil {
		return ""
	}
	s.providerMu.Lock()
	u := s.providerURL
	s.providerMu.Unlock()
	return u
}

// registerProvider 把音频块的语义键登记到宿主：之后宿主收到该块的 FIND_VALUE
// 会回调本进程的 provider URL。
func (s *Service) registerProvider(key string) {
	if s == nil || key == "" {
		return
	}
	url := s.providerCallbackURL()
	if url == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.identity.HostClient().DHTProvide(ctx, key, url)
}

type providerReq struct {
	Key      string `json:"key"`
	StoreKey string `json:"store_key"`
	From     string `json:"from"`
}

type providerResp struct {
	Found bool   `json:"found"`
	Value []byte `json:"value,omitempty"`
}

func (s *Service) handleProviderValue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	defer r.Body.Close()
	var req providerReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	out := providerResp{}
	if val, ok := s.provideAudio(req); ok {
		out.Found = true
		out.Value = val
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Service) provideAudio(req providerReq) ([]byte, bool) {
	if s == nil || s.cfg.Store == nil || req.StoreKey == "" {
		return nil, false
	}
	s.audioServeMu.RLock()
	ref, ok := s.audioServe[req.StoreKey]
	s.audioServeMu.RUnlock()
	if !ok {
		return nil, false
	}
	if !s.canServeAudioNow() || !s.audioTrackAllowed(ref.trackHash) {
		return nil, false
	}
	select {
	case s.serveSem <- struct{}{}:
		defer func() { <-s.serveSem }()
	default:
		return nil, false
	}
	data, err := s.cfg.Store.ReadPartAt(ref.trackHash, ref.part, ref.offset, ref.length)
	if err != nil || len(data) != ref.length {
		return nil, false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ref.hash {
		return nil, false
	}
	if !s.waitSeedUpload(len(data)) || !s.canServeAudioNow() {
		return nil, false
	}
	if req.From != "" {
		s.noteServed(req.From, ref.target, int64(len(data)))
	}
	s.touchServedAudio(ref.trackHash)
	return data, true
}
