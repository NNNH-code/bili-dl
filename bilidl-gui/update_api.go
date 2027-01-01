package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/core"
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	info, err := core.CheckForUpdate(ctx, s.version)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.resetUpdateIfVersionChanged(info.LatestVersion)
	asset, auto, manualURL, reason := planGUIUpdate(info)
	manualName := ""
	if asset != nil {
		manualName = asset.Name
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"info":         info,
		"auto_update":  auto,
		"auto_reason":  reason,
		"manual_url":   manualURL,
		"manual_name":  manualName,
		"platform":     runtime.GOOS + "-" + runtime.GOARCH,
		"pkg_platform": "windows-amd64",
	})
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": s.updateSnapshot()})
}

func (s *Server) handleUpdateDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.updateMu.Lock()
	if s.update.Running || s.update.Ready {
		state := s.update
		s.updateMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": false, "state": state})
		return
	}
	s.updateMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	info, err := core.CheckForUpdate(ctx, s.version)
	cancel()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	asset, auto, manualURL, reason := planGUIUpdate(info)
	if !auto {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":              false,
			"error":           reason,
			"manual_required": true,
			"manual_url":      manualURL,
			"manual_name":     assetName(asset),
		})
		return
	}
	s.updateMu.Lock()
	if s.update.Running {
		state := s.update
		s.updateMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": false, "state": state})
		return
	}
	s.update = updateDownloadState{
		Running:  true,
		Progress: 0,
		Status:   "正在准备下载更新包…",
		Version:  info.LatestVersion,
		Asset:    asset.Name,
	}
	s.updateMu.Unlock()
	go s.runGUIUpdate(info, asset)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "started": true, "state": s.updateSnapshot()})
}

func assetName(asset *core.UpdateAsset) string {
	if asset == nil {
		return ""
	}
	return asset.Name
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	state := s.updateSnapshot()
	if !state.Ready || state.StagedDir == "" {
		writeErr(w, http.StatusConflict, "请先下载更新包")
		return
	}
	if runtime.GOOS != "windows" {
		writeErr(w, http.StatusBadRequest, "当前平台不支持自动替换文件，请手动下载并替换")
		return
	}
	stageDir := filepath.Clean(state.StagedDir)
	rel, err := filepath.Rel(filepath.Clean(s.cliDir), stageDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		writeErr(w, http.StatusBadRequest, "更新目录无效，请重新下载更新")
		return
	}
	guiExe, err := os.Executable()
	if err != nil || strings.TrimSpace(guiExe) == "" {
		guiExe = filepath.Join(s.cliDir, "bilidl-gui.exe")
	}
	guiExe, _ = filepath.Abs(guiExe)
	if err := scheduleGUIUpdateApply(stageDir, s.cliDir, guiExe); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restarting": true, "version": state.Version})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	s.quitting.Store(true)
	go func() {
		time.Sleep(180 * time.Millisecond)
		s.quitOnce.Do(func() {
			if s.onQuit != nil {
				s.onQuit()
			}
		})
	}()
}
