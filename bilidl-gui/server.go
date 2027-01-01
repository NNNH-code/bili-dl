package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Server struct {
	cliPath  string
	cliDir   string
	token    string
	version  string
	webFS    embed.FS
	hub      *eventHub
	jobs     *jobManager
	qr       *qrManager
	subs     *subscriptionManager
	onQuit   func()
	quitOnce sync.Once
	quitting atomic.Bool

	liveMu       sync.Mutex
	liveResidues map[string]liveResidue

	liveJobMu      sync.Mutex
	liveJobRunning bool
	liveJobCancel  context.CancelFunc
	liveJobResults []liveResidueResult

	stateDirOnce  sync.Once
	stateDirCache string

	updateMu           sync.Mutex
	update             updateDownloadState
	updateApplyFailure string
}

func newServer(cliPath string, webFS embed.FS, version string) *Server {
	hub := newEventHub()
	cliDir := filepath.Dir(cliPath)
	jobs := newJobManager(hub)
	srv := &Server{
		cliPath:            cliPath,
		cliDir:             cliDir,
		token:              randomHex(16),
		version:            version,
		webFS:              webFS,
		hub:                hub,
		jobs:               jobs,
		qr:                 newQRManager(cliPath, cliDir),
		updateApplyFailure: consumeUpdateApplyFailure(cliDir),
	}
	jobs.storeDir = srv.stateDir()
	srv.subs = newSubscriptionManager(cliPath, cliDir, srv.stateDir(), jobs, hub, srv.loadSettings)
	srv.cleanupOldLogs()
	jobs.Restore(cliPath, cliDir)
	srv.cleanupStaleRemuxTemps()
	srv.scanLiveResidues()
	return srv
}

func (s *Server) URL(base string) string {
	// Put the token in the fragment: fragments are never sent to the server,
	// not stored in Referer, and app.js moves it into sessionStorage immediately.
	return strings.TrimRight(base, "/") + "/#token=" + s.token
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/app.css", s.handleStatic("web/app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/app.js", s.handleStatic("web/app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("/geetest-frame.html", s.handleGeetestFrame)
	mux.HandleFunc("/geetest-frame.js", s.handleStatic("web/geetest-frame.js", "application/javascript; charset=utf-8"))

	mux.HandleFunc("/api/bootstrap", s.auth(s.handleBootstrap))
	mux.HandleFunc("/api/status", s.auth(s.handleStatus))
	mux.HandleFunc("/api/accounts", s.auth(s.handleAccounts))
	mux.HandleFunc("/api/account/use", s.auth(s.handleAccountUse))
	mux.HandleFunc("/api/account/remove", s.auth(s.handleAccountRemove))
	mux.HandleFunc("/api/avatar", s.auth(s.handleAvatar))
	mux.HandleFunc("/api/info", s.auth(s.handleInfo))
	mux.HandleFunc("/api/formats", s.auth(s.handleFormats))
	mux.HandleFunc("/api/preview", s.auth(s.handlePreview))
	mux.HandleFunc("/api/download", s.auth(s.handleDownload))
	mux.HandleFunc("/api/jobs", s.auth(s.handleJobs))
	mux.HandleFunc("/api/jobs/clear-finished", s.auth(s.handleJobsClearFinished))
	mux.HandleFunc("/api/job/", s.auth(s.handleJob))
	mux.HandleFunc("/api/clipboard", s.auth(s.handleClipboard))
	mux.HandleFunc("/api/extract-links", s.auth(s.handleExtractLinks))
	mux.HandleFunc("/api/login/cookie", s.auth(s.handleLoginCookie))
	mux.HandleFunc("/api/logout", s.auth(s.handleLogout))
	mux.HandleFunc("/api/refresh", s.auth(s.handleRefresh))
	mux.HandleFunc("/api/login/qr", s.auth(s.handleQRStart))
	mux.HandleFunc("/api/login/qr/", s.auth(s.handleQR))
	mux.HandleFunc("/api/login/sms/captcha", s.auth(s.handleSMSCaptcha))
	mux.HandleFunc("/api/login/sms/send", s.auth(s.handleSMSSend))
	mux.HandleFunc("/api/login/sms/verify", s.auth(s.handleSMSVerify))
	mux.HandleFunc("/api/open", s.auth(s.handleOpen))
	mux.HandleFunc("/api/events", s.auth(s.handleEvents))
	mux.HandleFunc("/api/settings", s.auth(s.handleSettings))
	mux.HandleFunc("/api/settings/diagnostics", s.auth(s.handleSettingsDiagnostics))
	mux.HandleFunc("/api/update/check", s.auth(s.handleUpdateCheck))
	mux.HandleFunc("/api/update/status", s.auth(s.handleUpdateStatus))
	mux.HandleFunc("/api/update/download", s.auth(s.handleUpdateDownload))
	mux.HandleFunc("/api/update/apply", s.auth(s.handleUpdateApply))
	mux.HandleFunc("/api/announcement", s.auth(s.handleAnnouncement))
	mux.HandleFunc("/api/announcement/dismiss", s.auth(s.handleAnnouncementDismiss))
	mux.HandleFunc("/api/live-residues", s.auth(s.handleLiveResidues))
	mux.HandleFunc("/api/live-residues/convert", s.auth(s.handleLiveResiduesConvert))
	mux.HandleFunc("/api/live-residues/status", s.auth(s.handleLiveResiduesStatus))
	mux.HandleFunc("/api/live-residues/delete", s.auth(s.handleLiveResiduesDelete))
	mux.HandleFunc("/api/subscriptions", s.auth(s.handleSubscriptions))
	mux.HandleFunc("/api/subscription/delete", s.auth(s.handleSubscriptionDelete))
	mux.HandleFunc("/api/subscription/check", s.auth(s.handleSubscriptionCheck))
	mux.HandleFunc("/api/subscription/update", s.auth(s.handleSubscriptionUpdate))
	mux.HandleFunc("/api/quit", s.auth(s.handleQuit))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Bilidl-Token")
		if tok == "" {
			tok = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	b, err := s.webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "page not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	_, _ = w.Write(b)
}

const contentSecurityPolicy = "default-src 'self'; script-src 'self' https://static.geetest.com; style-src 'self' 'unsafe-inline' https://static.geetest.com; connect-src 'self' https://*.geetest.com https://static.geetest.com; frame-src 'self' data: blob:; img-src 'self' data: blob: https://*.geetest.com; font-src 'self' data:; base-uri 'none'; form-action 'self'; object-src 'none'"

func (s *Server) handleGeetestFrame(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/geetest-frame.html" {
		http.NotFound(w, r)
		return
	}
	b, err := s.webFS.ReadFile("web/geetest-frame.html")
	if err != nil {
		http.Error(w, "page not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	_, _ = w.Write(b)
}

func (s *Server) handleStatic(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := s.webFS.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Method != http.MethodPost {
		return fmt.Errorf("method not allowed")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("请求格式错误")
	}
	return nil
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	cliVersion := ""
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"--version"}, 5*time.Second, nil)
	if res.ExitCode == 0 {
		cliVersion = strings.TrimSpace(stripANSI(res.Raw))
	}
	defaultOutput := s.defaultDownloadsDir()
	if st, err := s.loadSettings(); err == nil && strings.TrimSpace(st.Naming.DefaultDir) != "" {
		d := st.Naming.DefaultDir
		if !isAbsPath(d) {
			d = joinPath(s.cliDir, d)
		}
		defaultOutput = cleanPath(d)
	}
	s.updateMu.Lock()
	applyFailure := s.updateApplyFailure
	s.updateApplyFailure = ""
	s.updateMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"version":              s.version,
		"update_apply_failure": applyFailure,
		"platform":             runtime.GOOS,
		"cli_path":             s.cliPath,
		"cli_dir":              s.cliDir,
		"cli_version":          cliVersion,
		"config_path":          s.configPath(),
		"settings_path":        s.settingsPath(),
		"logs_dir":             s.logsDir(),
		"default_output":       defaultOutput,
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"status"}, 30*time.Second, nil)
	st := parseStatus(res.Raw)
	st.Raw = res.Raw
	st.OK = res.ExitCode == 0 && res.Err == nil
	if !st.OK {
		if res.Err != nil {
			st.Error = res.Err.Error()
		} else if msg := lastMeaningfulLine(res.Raw); msg != "" {
			st.Error = msg
		} else {
			st.Error = "获取账号状态失败"
		}
	}
	if st.ConfigPath == "" {
		st.ConfigPath = s.configPath()
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.runAccountsAction(w, r, []string{"accounts", "--json"})
}

func (s *Server) handleAccountUse(w http.ResponseWriter, r *http.Request) {
	s.handleAccountAction(w, r, "use")
}

func (s *Server) handleAccountRemove(w http.ResponseWriter, r *http.Request) {
	s.handleAccountAction(w, r, "remove")
}

func (s *Server) handleAccountAction(w http.ResponseWriter, r *http.Request, action string) {
	var body struct {
		Ref string `json:"ref"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ref := strings.TrimSpace(body.Ref)
	if ref == "" || len(ref) > 128 || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\r\n\x00") {
		writeErr(w, http.StatusBadRequest, "账号 UID 或序号无效")
		return
	}
	s.runAccountsAction(w, r, []string{"accounts", action, ref, "--json"})
}

func (s *Server) runAccountsAction(w http.ResponseWriter, r *http.Request, args []string) {
	res := runCLI(r.Context(), s.cliPath, s.cliDir, args, 25*time.Second, nil)
	if res.ExitCode != 0 || res.Err != nil {
		msg := lastMeaningfulLine(res.Raw)
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = "账号操作失败"
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": msg, "output": stripANSI(res.Raw)})
		return
	}
	lines := strings.Split(strings.ReplaceAll(res.Raw, "\r\n", "\n"), "\n")
	line := ""
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(stripANSI(lines[i]))
		if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
			line = t
			break
		}
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(line), &payload); err != nil || payload == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "账号接口返回格式异常", "output": stripANSI(res.Raw)})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) queryTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		writeErr(w, http.StatusBadRequest, "请输入视频链接或 ID")
		return "", false
	}
	if len(target) > 2048 || strings.HasPrefix(target, "-") {
		writeErr(w, http.StatusBadRequest, "链接或 ID 无效")
		return "", false
	}
	return target, true
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	target, ok := s.queryTarget(w, r)
	if !ok {
		return
	}
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"info", target}, 75*time.Second, nil)
	out := parseInfo(res.Raw)
	out.Raw = res.Raw
	out.OK = res.ExitCode == 0 && res.Err == nil
	if !out.OK {
		if res.Err != nil {
			out.Error = res.Err.Error()
		} else {
			out.Error = lastMeaningfulLine(res.Raw)
		}
		if out.Error == "" {
			out.Error = "查询失败，请检查链接或网络"
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleFormats(w http.ResponseWriter, r *http.Request) {
	target, ok := s.queryTarget(w, r)
	if !ok {
		return
	}
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"formats", target}, 75*time.Second, nil)
	out := parseFormats(res.Raw)
	out.Raw = res.Raw
	out.OK = res.ExitCode == 0 && res.Err == nil
	if !out.OK {
		if res.Err != nil {
			out.Error = res.Err.Error()
		} else {
			out.Error = lastMeaningfulLine(res.Raw)
		}
		if out.Error == "" {
			out.Error = "获取清晰度失败，请检查链接或网络"
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req DownloadRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	args, out, err := buildDownloadArgs(req, s.cliDir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "command": formatCommand("bilidl", args), "args": args, "output": out,
	})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	var req DownloadRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	args, out, err := buildDownloadArgs(req, s.cliDir)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if argsLookLikeLive(args) {
		s.rememberLiveRoot(out)
	}
	title := deriveJobTitle(req, splitTargets(req.Target))
	job, err := s.jobs.Start(s.cliPath, s.cliDir, title, out, args, args)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job.Summary()})
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": s.jobs.Jobs()})
}

func (s *Server) handleJobsClearFinished(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	removed := s.jobs.ClearFinished()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed, "jobs": s.jobs.Jobs()})
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/job/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if len(parts) == 1 && parts[0] == "active" {
		if j := s.jobs.Active(); j != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": j.Detail()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": nil})
		return
	}
	j, ok := s.jobs.Get(parts[0])
	if !ok {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	if len(parts) == 2 && parts[1] == "stop" {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		stopped := j.Stop()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stopping": stopped, "job": j.Summary()})
		return
	}
	if len(parts) == 2 && parts[1] == "remove" {
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if _, err := s.jobs.Remove(parts[0]); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if len(parts) != 1 {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method == http.MethodDelete {
		if _, err := s.jobs.Remove(parts[0]); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": j.Detail()})
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	text, err := readClipboardText()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "text": "", "targets": []string{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "text": text, "targets": extractBilibiliTargets(text),
	})
}

func (s *Server) handleExtractLinks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "targets": extractBilibiliTargets(body.Text)})
}

func (s *Server) handleLoginCookie(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content  string `json:"content"`
		Filename string `json:"filename"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Content) == "" {
		writeErr(w, http.StatusBadRequest, "Cookie 内容为空")
		return
	}
	if len(body.Content) > 2<<20 {
		writeErr(w, http.StatusBadRequest, "Cookie 文件过大")
		return
	}
	records := splitCookieRecords(body.Content)
	if len(records) > 50 {
		writeErr(w, http.StatusBadRequest, "一次最多导入 50 个 Cookie")
		return
	}
	type cookieResult struct {
		Index  int    `json:"index"`
		OK     bool   `json:"ok"`
		Error  string `json:"error,omitempty"`
		Output string `json:"output,omitempty"`
	}
	results := make([]cookieResult, 0, len(records))
	var outputs []string
	successCount := 0
	failedCount := 0
	lastErr := ""
	for i, rec := range records {
		if r.Context().Err() != nil {
			break
		}
		item := cookieResult{Index: i + 1}
		f, err := os.CreateTemp("", "bilidl-cookie-*.txt")
		if err != nil {
			item.Error = "无法创建临时文件"
		} else {
			tmpPath := f.Name()
			_, werr := f.WriteString(rec)
			_ = f.Chmod(0o600)
			_ = f.Close()
			if werr != nil {
				item.Error = "无法写入临时 Cookie 文件"
			} else {
				res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"login", "--cookie-file", tmpPath}, 40*time.Second, nil)
				item.OK = res.ExitCode == 0 && res.Err == nil
				item.Output = stripANSI(res.Raw)
				if !item.OK {
					item.Error = lastMeaningfulLine(res.Raw)
					if item.Error == "" && res.Err != nil {
						item.Error = res.Err.Error()
					}
					if item.Error == "" {
						item.Error = "Cookie 登录失败"
					}
				}
			}
			_ = os.Remove(tmpPath)
		}
		if item.OK {
			successCount++
		} else {
			failedCount++
			lastErr = item.Error
		}
		if item.Output != "" {
			if len(records) > 1 {
				outputs = append(outputs, fmt.Sprintf("--- Cookie #%d ---", i+1))
			}
			outputs = append(outputs, strings.TrimRight(item.Output, "\n"))
		}
		results = append(results, item)
	}
	ok := failedCount == 0 && successCount > 0
	msg := ""
	if !ok {
		if len(records) == 1 {
			msg = lastErr
		} else {
			msg = fmt.Sprintf("成功 %d 个，失败 %d 个%s", successCount, failedCount, func() string {
				if lastErr != "" {
					return "：" + lastErr
				}
				return ""
			}())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": ok, "error": msg, "output": strings.Join(outputs, "\n"),
		"total": len(records), "success_count": successCount, "failed_count": failedCount,
		"results": results,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"logout"}, 30*time.Second, nil)
	ok := res.ExitCode == 0 && res.Err == nil
	msg := ""
	if !ok {
		msg = lastMeaningfulLine(res.Raw)
		if msg == "" {
			msg = "退出登录失败"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "error": msg, "output": stripANSI(res.Raw)})
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	res := runCLI(r.Context(), s.cliPath, s.cliDir, []string{"refresh-cookie"}, 75*time.Second, nil)
	ok := res.ExitCode == 0 && res.Err == nil
	msg := ""
	if !ok {
		msg = lastMeaningfulLine(res.Raw)
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = "刷新 Cookie 失败"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "error": msg, "output": stripANSI(res.Raw)})
}

func (s *Server) handleQRStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q, err := s.qr.Start()
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "qr": q.snapshot()})
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/login/qr/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if len(parts) == 2 && parts[1] == "cancel" {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		q, ok := s.qr.Get(parts[0])
		if ok {
			s.qr.Cancel(parts[0])
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "qr": q.snapshot()})
			return
		}
		writeErr(w, http.StatusNotFound, "扫码会话不存在")
		return
	}
	q, ok := s.qr.Get(parts[0])
	if !ok {
		writeErr(w, http.StatusNotFound, "扫码会话不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "qr": q.snapshot()})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	ch, unsubscribe := s.hub.subscribe()
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-ch:
			if !ok {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-ping.C:
			_, _ = io.WriteString(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	p := strings.TrimSpace(body.Path)
	if p == "" {
		p = s.defaultDownloadsDir()
	}
	if strings.ContainsRune(p, 0) {
		writeErr(w, http.StatusBadRequest, "路径无效")
		return
	}
	if !isAbsPath(p) {
		p = joinPath(s.cliDir, p)
	}
	if err := ensureDir(p); err != nil {
		writeErr(w, http.StatusBadRequest, "无法创建或打开目录: "+err.Error())
		return
	}
	if err := openFolder(p); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": p})
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	s.quitting.Store(true)
	go func() {
		time.Sleep(80 * time.Millisecond)
		s.quitOnce.Do(func() {
			if s.onQuit != nil {
				s.onQuit()
			}
		})
	}()
}

func (s *Server) StartBackground() {
	if s.subs != nil {
		s.subs.Start()
	}
}

func (s *Server) Close() {
	s.quitting.Store(true)
	s.liveJobMu.Lock()
	cancelLive := s.liveJobCancel
	s.liveJobMu.Unlock()
	if cancelLive != nil {
		cancelLive()
	}
	if s.subs != nil {
		s.subs.Stop()
	}
	s.qr.Shutdown()
	// Keep unfinished jobs in queue.json so the next launch can restore them.
	s.jobs.SnapshotQueue()
	s.jobs.Shutdown(4500 * time.Millisecond)
}
