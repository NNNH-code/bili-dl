package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSMSValidationHelpers(t *testing.T) {
	if v, ok := cleanSMSField("  abc  ", 10); !ok || v != "abc" {
		t.Errorf("cleanSMSField trim = %q,%v", v, ok)
	}
	if _, ok := cleanSMSField(strings.Repeat("a", 11), 10); ok {
		t.Error("expected too-long field to fail")
	}
	if _, ok := cleanSMSField("a\nb", 10); ok {
		t.Error("expected control character to fail")
	}
	if cid, ok := normalizeSMSCID(0); !ok || cid != 86 {
		t.Errorf("default cid = %d,%v", cid, ok)
	}
	if cid, ok := normalizeSMSCID(852); !ok || cid != 852 {
		t.Errorf("cid 852 = %d,%v", cid, ok)
	}
	if cid, ok := normalizeSMSCID(1); !ok || cid != 1 {
		t.Errorf("cid 1 = %d,%v", cid, ok)
	}
	if _, ok := normalizeSMSCID(9999); ok {
		t.Error("expected invalid cid to fail")
	}
	if !isDigits("123456") || isDigits("12a456") || isDigits("") {
		t.Error("isDigits mismatch")
	}
}

func TestSMSHandlersRejectBadInput(t *testing.T) {
	s := &Server{}
	post := func(h http.HandlerFunc, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/login/sms", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code
	}
	req := httptest.NewRequest(http.MethodGet, "/api/login/sms/captcha", nil)
	rec := httptest.NewRecorder()
	s.handleSMSCaptcha(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET captcha status = %d", rec.Code)
	}
	if code := post(s.handleSMSSend, `{bad`); code != http.StatusBadRequest {
		t.Errorf("bad json status = %d", code)
	}
	if code := post(s.handleSMSSend, `{"phone":"13800138000","cid":9999,"token":"t","challenge":"c","validate":"v","seccode":"s"}`); code != http.StatusBadRequest {
		t.Errorf("bad cid status = %d", code)
	}
	if code := post(s.handleSMSSend, `{"phone":"","cid":86,"token":"t","challenge":"c","validate":"v","seccode":"s"}`); code != http.StatusBadRequest {
		t.Errorf("empty phone status = %d", code)
	}
	if code := post(s.handleSMSSend, `{"phone":"13800138000","cid":86,"token":"t","challenge":"","validate":"v","seccode":"s"}`); code != http.StatusBadRequest {
		t.Errorf("missing challenge status = %d", code)
	}
	if code := post(s.handleSMSVerify, `{"phone":"13800138000","cid":86,"code":"12ab","captcha_key":"k"}`); code != http.StatusBadRequest {
		t.Errorf("non-digit code status = %d", code)
	}
	if code := post(s.handleSMSVerify, `{"phone":"13800138000","cid":86,"code":"123456","captcha_key":""}`); code != http.StatusBadRequest {
		t.Errorf("missing captcha_key status = %d", code)
	}
}

func TestRunSMSPhaseParsing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-bilidl.sh")
	argsFile := filepath.Join(dir, "args.txt")
	script := `#!/bin/sh
printf '%s\n' "$@" > "` + argsFile + `"
echo "some log line"
echo '{"ok":true,"token":"tok-1","gt":"gt-1","challenge":"ch-1"}'
`
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Server{cliPath: cli, cliDir: dir}
	out := s.runSMSPhase(context.Background(), "captcha", nil, 5*time.Second)
	if out["ok"] != true || out["token"] != "tok-1" || out["gt"] != "gt-1" {
		t.Fatalf("unexpected phase result: %#v", out)
	}
	args, _ := os.ReadFile(argsFile)
	argStr := string(args)
	for _, want := range []string{"login\n", "--sms\n", "--sms-json\n", "--sms-phase\ncaptcha\n"} {
		if !strings.Contains(argStr, want) {
			t.Errorf("CLI args missing %q: %q", want, argStr)
		}
	}

	// API error JSON should pass through.
	errorCLI := filepath.Join(dir, "fake-error.sh")
	if err := os.WriteFile(errorCLI, []byte("#!/bin/sh\necho '{\"ok\":false,\"error\":\"极验验证失败\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.cliPath = errorCLI
	out = s.runSMSPhase(context.Background(), "send", []string{"--phone=13800138000"}, 5*time.Second)
	if out["ok"] != false || out["error"] != "极验验证失败" {
		t.Fatalf("unexpected error result: %#v", out)
	}

	// Non-JSON output should surface as a readable error.
	s.cliPath = cli
	badCLI := filepath.Join(dir, "fake-bad.sh")
	if err := os.WriteFile(badCLI, []byte("#!/bin/sh\necho '错误: 未找到 bilidl 可执行文件'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.cliPath = badCLI
	out = s.runSMSPhase(context.Background(), "verify", nil, 5*time.Second)
	if out["ok"] != false || !strings.Contains(out["error"].(string), "未找到") {
		t.Fatalf("unexpected fallback error result: %#v", out)
	}
}

func TestSMSHandlerWithFakeCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-bilidl.sh")
	script := `#!/bin/sh
echo '{"ok":true,"captcha_key":"key-99"}'
`
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Server{cliPath: cli, cliDir: dir}
	body := `{"phone":"13800138000","cid":86,"token":"tok","challenge":"ch","validate":"val","seccode":"val|jordan"}`
	req := httptest.NewRequest(http.MethodPost, "/api/login/sms/send", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	s.handleSMSSend(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if out["ok"] != true || out["captcha_key"] != "key-99" {
		t.Fatalf("unexpected response: %#v", out)
	}
}
