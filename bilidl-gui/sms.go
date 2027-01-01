package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// runSMSPhase asks the bundled CLI to execute one step of the SMS login flow
// and returns its JSON result. Keeping the HTTP/cookie/config work inside the
// CLI means the GUI and CLI always share one implementation.
func (s *Server) runSMSPhase(ctx context.Context, phase string, extraArgs []string, timeout time.Duration) map[string]any {
	args := []string{"login", "--sms", "--sms-json", "--sms-phase", phase}
	args = append(args, extraArgs...)
	res := runCLI(ctx, s.cliPath, s.cliDir, args, timeout, nil)
	for _, line := range reverseLines(res.Raw) {
		line = strings.TrimSpace(stripANSI(line))
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil {
			if _, ok := obj["ok"]; ok {
				return obj
			}
		}
	}
	msg := lastMeaningfulLine(res.Raw)
	if res.Err != nil {
		msg = res.Err.Error()
	}
	if msg == "" {
		msg = "与 bilidl CLI 通信失败，请确认 CLI 与 GUI 版本一致"
	}
	return map[string]any{"ok": false, "error": msg}
}

func reverseLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		out = append(out, lines[i])
	}
	return out
}

func cleanSMSField(v string, max int) (string, bool) {
	v = strings.TrimSpace(v)
	if len(v) > max {
		return "", false
	}
	for _, r := range v {
		if r == '\n' || r == '\r' || r == 0 {
			return "", false
		}
	}
	return v, true
}

func normalizeSMSCID(cid int) (int, bool) {
	if cid == 0 {
		cid = 86
	}
	if cid < 1 || cid > 999 {
		return 0, false
	}
	return cid, true
}

func (s *Server) handleSMSCaptcha(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	out := s.runSMSPhase(r.Context(), "captcha", nil, 30*time.Second)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSMSSend(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone     string `json:"phone"`
		CID       int    `json:"cid"`
		Token     string `json:"token"`
		Challenge string `json:"challenge"`
		Validate  string `json:"validate"`
		Seccode   string `json:"seccode"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cid, ok := normalizeSMSCID(body.CID)
	if !ok {
		writeErr(w, http.StatusBadRequest, "国家/地区编号无效")
		return
	}
	phone, ok := cleanSMSField(body.Phone, 32)
	if !ok || phone == "" || strings.HasPrefix(phone, "-") {
		writeErr(w, http.StatusBadRequest, "请输入正确的手机号")
		return
	}
	token, ok1 := cleanSMSField(body.Token, 512)
	challenge, ok2 := cleanSMSField(body.Challenge, 512)
	validate, ok3 := cleanSMSField(body.Validate, 2048)
	seccode, ok4 := cleanSMSField(body.Seccode, 2048)
	if !ok1 || !ok2 || !ok3 || !ok4 || token == "" || challenge == "" || validate == "" || seccode == "" {
		writeErr(w, http.StatusBadRequest, "极验验证参数不完整，请重新验证")
		return
	}
	args := []string{
		"--phone=" + phone,
		"--cid=" + strconv.Itoa(cid),
		"--captcha-token=" + token,
		"--captcha-challenge=" + challenge,
		"--validate=" + validate,
		"--seccode=" + seccode,
	}
	out := s.runSMSPhase(r.Context(), "send", args, 40*time.Second)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSMSVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone      string `json:"phone"`
		CID        int    `json:"cid"`
		Code       string `json:"code"`
		CaptchaKey string `json:"captcha_key"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cid, ok := normalizeSMSCID(body.CID)
	if !ok {
		writeErr(w, http.StatusBadRequest, "国家/地区编号无效")
		return
	}
	phone, ok := cleanSMSField(body.Phone, 32)
	if !ok || phone == "" || strings.HasPrefix(phone, "-") {
		writeErr(w, http.StatusBadRequest, "请输入正确的手机号")
		return
	}
	code, ok := cleanSMSField(body.Code, 12)
	if !ok || !isDigits(code) {
		writeErr(w, http.StatusBadRequest, "请输入短信验证码")
		return
	}
	key, ok := cleanSMSField(body.CaptchaKey, 512)
	if !ok || key == "" {
		writeErr(w, http.StatusBadRequest, "缺少验证码会话，请重新发送验证码")
		return
	}
	args := []string{
		"--phone=" + phone,
		"--cid=" + strconv.Itoa(cid),
		"--code=" + code,
		"--captcha-key=" + key,
	}
	out := s.runSMSPhase(r.Context(), "verify", args, 60*time.Second)
	writeJSON(w, http.StatusOK, out)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
