package server

import (
	"net/http"
	"strings"

	qrcode "github.com/skip2/go-qrcode"

	"musicnet/internal/config"
	"musicnet/internal/devicesync"
)

func (s *Server) handleDeviceSyncStatus(w http.ResponseWriter, r *http.Request) {
	if s.d.DeviceSync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": s.d.DeviceSync.Status()})
}

func (s *Server) handleDeviceSyncNow(w http.ResponseWriter, r *http.Request) {
	if s.d.DeviceSync == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用，无法同步")
		return
	}
	s.d.DeviceSync.SyncNowAsync()
	writeJSON(w, http.StatusOK, map[string]any{"queued": true, "status": s.d.DeviceSync.Status()})
}

func (s *Server) handleDeviceSyncQR(w http.ResponseWriter, r *http.Request) {
	if s.d.Settings == nil {
		writeErr(w, http.StatusServiceUnavailable, "设置尚未就绪")
		return
	}
	key := strings.TrimSpace(s.d.Settings.Get().DeviceSyncKey)
	if key == "" {
		writeErr(w, http.StatusNotFound, "尚未生成同步码")
		return
	}
	png, err := qrcode.Encode(key, qrcode.Medium, 320)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成同步码二维码失败: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

func (s *Server) handleDeviceSyncRegenerate(w http.ResponseWriter, r *http.Request) {
	if s.d.DeviceSync == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用，无法同步")
		return
	}
	key, err := devicesync.GenerateKey()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成同步码失败: "+err.Error())
		return
	}
	cur, err := s.d.Settings.Update(func(st *config.Settings) {
		st.DeviceSyncKey = key
		st.DeviceSyncEnabled = true
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存设置失败: "+err.Error())
		return
	}
	s.d.DeviceSync.SyncNowAsync()
	writeJSON(w, http.StatusOK, map[string]any{"settings": cur, "key": key, "status": s.d.DeviceSync.Status()})
}
