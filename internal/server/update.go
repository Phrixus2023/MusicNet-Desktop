package server

import (
	"net/http"
	"strings"

	"musicnet/internal/p2p"
)

// ---------- P2P 更新包 ----------

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeJSON(w, http.StatusOK, p2p.UpdateStatus{
			Enabled: false, CurrentVersion: s.d.Version,
			Downloads: []p2p.UpdateDownloadRecord{}, Serves: []p2p.UpdateServeRecord{},
		})
		return
	}
	writeJSON(w, http.StatusOK, s.d.P2P.UpdateStatus())
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	av, err := s.d.P2P.CheckUpdate()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": av, "status": s.d.P2P.UpdateStatus()})
}

func (s *Server) handleUpdateDownload(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	var body struct {
		Version string `json:"version"`
		Hash    string `json:"hash"`
		Kind    string `json:"kind"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	var err error
	if strings.EqualFold(strings.TrimSpace(body.Kind), "android") {
		err = s.d.P2P.StartAndroidDownload(body.Version, body.Hash)
	} else {
		err = s.d.P2P.StartUpdateDownload(body.Version, body.Hash)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"started": true, "status": s.d.P2P.UpdateStatus()})
}

func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if s.d.P2P == nil {
		writeErr(w, http.StatusServiceUnavailable, "P2P 节点未启用")
		return
	}
	if err := s.d.P2P.PrepareInstallUpdate(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scheduled": true})
}
