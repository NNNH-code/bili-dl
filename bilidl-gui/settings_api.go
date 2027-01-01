package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

func (s *Server) configPath() string {
	if env := strings.TrimSpace(os.Getenv("BILIDL_CONFIG")); env != "" {
		return env
	}
	return filepath.Join(s.stateDir(), "config.json")
}

func (s *Server) settingsPath() string {
	return settings.PathForConfig(s.configPath())
}

func (s *Server) loadSettings() (settings.Settings, error) {
	return settings.Load(s.settingsPath())
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st, err := s.loadSettings()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"path":     s.settingsPath(),
			"settings": st,
			"defaults": settings.Defaults(),
		})
	case http.MethodPost:
		var body struct {
			Settings settings.Settings `json:"settings"`
		}
		if err := decodeBody(w, r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := settings.Save(s.settingsPath(), body.Settings); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		st, _ := s.loadSettings()
		warnings := []string{}
		exe, _ := os.Executable()
		if err := setAutoStart(st.General.AutoStart, exe); err != nil {
			if runtime.GOOS == "windows" {
				warnings = append(warnings, "开机自启设置失败: "+err.Error())
			} else {
				warnings = append(warnings, "开机自启仅支持 Windows，当前平台已保存设置但不生效")
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "path": s.settingsPath(), "settings": st, "warnings": warnings,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) logsDir() string {
	return filepath.Join(s.stateDir(), "logs")
}

// cleanupOldLogs deletes job log files older than the configured retention.
func (s *Server) cleanupOldLogs() {
	st, err := s.loadSettings()
	if err != nil {
		return
	}
	days := st.Advanced.LogRetentionDays
	if days <= 0 {
		return
	}
	entries, err := os.ReadDir(s.logsDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.logsDir(), e.Name()))
		}
	}
}

func (s *Server) handleSettingsDiagnostics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := s.loadSettings()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	masked := settings.Masked(st)
	sb := &strings.Builder{}
	sb.WriteString("bili-dl 诊断信息\n")
	sb.WriteString("生成时间: " + time.Now().Format(time.RFC3339) + "\n")
	sb.WriteString("GUI 版本: " + s.version + "\n")
	sb.WriteString("平台: " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	sb.WriteString("CLI 路径: " + s.cliPath + "\n")
	sb.WriteString("配置目录: " + s.stateDir() + "\n")
	sb.WriteString("设置文件: " + s.settingsPath() + "\n")
	sb.WriteString("日志目录: " + s.logsDir() + "\n")
	sb.WriteString("队列文件: " + filepath.Join(s.stateDir(), "queue.json") + "\n")
	sb.WriteString("\n--- 设置（代理凭据已脱敏，不含 Cookie） ---\n")
	b, _ := json.MarshalIndent(masked, "", "  ")
	sb.Write(b)
	sb.WriteString("\n\n--- 最近任务 ---\n")
	for _, j := range s.jobs.Jobs() {
		sb.WriteString(fmt.Sprintf("[%s] %s | 状态=%s 退出码=%d | %s\n", j.ID, j.Title, j.Status, j.ExitCode, j.Output))
	}
	dir := filepath.Join(s.stateDir(), "diagnostics")
	_ = os.MkdirAll(dir, 0o700)
	outPath := filepath.Join(dir, "bili-dl-diagnostics-"+time.Now().Format("20060102-150405")+".txt")
	if err := os.WriteFile(outPath, []byte(sb.String()), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, "写入诊断文件失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": outPath, "text": sb.String()})
}
