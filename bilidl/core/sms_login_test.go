package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type smsRTFunc func(*http.Request) (*http.Response, error)

func (f smsRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func smsJSONResponse(status int, body string, cookies ...*http.Cookie) *http.Response {
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	for _, c := range cookies {
		h.Add("Set-Cookie", c.String())
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newSMSTestClient(t *testing.T, rt http.RoundTripper) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := &Config{Cookies: map[string]string{"buvid3": "test-buvid3"}, RefreshToken: "stale-refresh-token"}
	normalizeConfig(cfg)
	return &Client{
		cookies:       map[string]string{"buvid3": "test-buvid3"},
		accounts:      cloneAccounts(cfg.Accounts),
		activeAccount: cfg.ActiveAccount,
		refreshToken:  cfg.RefreshToken,
		cfgPath:       cfgPath,
		ua:            "bilidl-test",
		http:          &http.Client{Transport: rt},
	}, cfgPath
}

func TestNormalizeSMSPhone(t *testing.T) {
	cases := []struct {
		in   string
		cid  int
		want string
	}{
		{"13800138000", 86, "13800138000"},
		{"+86 13800138000", 86, "13800138000"},
		{"86-138-0013-8000", 86, "13800138000"},
		{"0086 13800138000", 86, "13800138000"},
		{"  +852 1234 5678 ", 852, "12345678"},
		{"+1 4155550132", 1, "4155550132"},
		{"85212345", 852, "85212345"},
		{"852 1234 5678", 852, "85212345678"},
		{"+852 1234 5678", 1, "85212345678"},
		{"14155550132", 1, "14155550132"},
		{"", 86, ""},
	}
	for _, c := range cases {
		if got := normalizeSMSPhone(c.in, c.cid); got != c.want {
			t.Errorf("normalizeSMSPhone(%q,%d) = %q, want %q", c.in, c.cid, got, c.want)
		}
	}
	if err := validateSMSPhone("12345"); err == nil {
		t.Error("expected short phone to be rejected")
	}
	if err := validateSMSPhone("13800138000"); err != nil {
		t.Errorf("valid phone rejected: %v", err)
	}
}

func TestSMSAPIErrorMessage(t *testing.T) {
	cases := map[int]string{
		-400:  "人机验证",
		1002:  "手机号格式错误",
		1003:  "验证码已发送",
		1006:  "短信验证码不正确",
		1007:  "短信验证码已过期",
		1025:  "永久封禁",
		2400:  "登录密钥",
		2406:  "极验",
		86203: "次数已达上限",
	}
	for code, want := range cases {
		got := smsAPIErrorMessage(code, "raw", true)
		if !strings.Contains(got, want) {
			t.Errorf("code %d message = %q, want substring %q", code, got, want)
		}
	}
}

func TestRequestLoginCaptcha(t *testing.T) {
	var sawPath, sawQuery string
	cl, _ := newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		sawPath = r.URL.Path
		sawQuery = r.URL.Query().Get("source")
		if r.Header.Get("Referer") != "https://passport.bilibili.com/" {
			t.Errorf("unexpected referer: %q", r.Header.Get("Referer"))
		}
		return smsJSONResponse(200, `{"code":0,"message":"0","ttl":1,"data":{"type":"geetest","token":"tok123","geetest":{"gt":"gt123","challenge":"ch123"},"tencent":{"appid":""}}}`), nil
	}))
	cap, err := requestLoginCaptcha(context.Background(), cl)
	if err != nil {
		t.Fatalf("requestLoginCaptcha: %v", err)
	}
	if sawPath != "/x/passport-login/captcha" || sawQuery != "main_web" {
		t.Fatalf("unexpected request path=%q source=%q", sawPath, sawQuery)
	}
	if cap.Type != "geetest" || cap.Token != "tok123" || cap.GT != "gt123" || cap.Challenge != "ch123" {
		t.Fatalf("unexpected captcha: %+v", cap)
	}

	cl, _ = newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		return smsJSONResponse(200, `{"code":-105,"message":"验证码错误"}`), nil
	}))
	if _, err := requestLoginCaptcha(context.Background(), cl); err == nil || !strings.Contains(err.Error(), "验证码错误") {
		t.Fatalf("expected API error, got %v", err)
	}

	cl, _ = newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		return smsJSONResponse(200, `{"code":0,"data":{"type":"geetest","token":"tok","geetest":{"gt":"","challenge":""}}}`), nil
	}))
	if _, err := requestLoginCaptcha(context.Background(), cl); err == nil || !strings.Contains(err.Error(), "不完整") {
		t.Fatalf("expected incomplete error, got %v", err)
	}

	cl, _ = newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		return smsJSONResponse(200, `{"code":0,"data":{"type":"tencent","token":"tok"}}`), nil
	}))
	if _, err := requestLoginCaptcha(context.Background(), cl); err == nil || !strings.Contains(err.Error(), "暂不支持") {
		t.Fatalf("expected unsupported type error, got %v", err)
	}
}

func TestSendSMSCode(t *testing.T) {
	var form map[string]string
	cl, _ := newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/x/passport-login/web/sms/send" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		form = map[string]string{}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		return smsJSONResponse(200, `{"code":0,"message":"0","data":{"captcha_key":"sms-key-1"}}`), nil
	}))
	cap := &LoginCaptcha{Type: "geetest", Token: "tok123", GT: "gt123", Challenge: "ch123"}
	key, err := sendSMSCode(context.Background(), cl, 86, "13800138000", cap, "val-abc", "val-abc")
	if err != nil {
		t.Fatalf("sendSMSCode: %v", err)
	}
	if key != "sms-key-1" {
		t.Fatalf("captcha_key = %q", key)
	}
	want := map[string]string{
		"cid": "86", "tel": "13800138000", "source": "main_web", "token": "tok123",
		"challenge": "ch123", "validate": "val-abc", "seccode": "val-abc|jordan",
	}
	for k, v := range want {
		if form[k] != v {
			t.Errorf("form[%s] = %q, want %q", k, form[k], v)
		}
	}

	// Already-suffixed seccode must not get a second suffix.
	cl, _ = newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		_ = r.ParseForm()
		if r.PostForm.Get("seccode") != "val-abc|jordan" {
			t.Errorf("seccode = %q", r.PostForm.Get("seccode"))
		}
		return smsJSONResponse(200, `{"code":2406,"message":"验证极验服务出错"}`), nil
	}))
	_, err = sendSMSCode(context.Background(), cl, 86, "13800138000", cap, "val-abc", "val-abc|jordan")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != 2406 || !strings.Contains(err.Error(), "极验验证失败") {
		t.Fatalf("expected 2406 mapped error, got %v", err)
	}

	if _, err := sendSMSCode(context.Background(), cl, 86, "13800138000", cap, "", ""); err == nil || !strings.Contains(err.Error(), "极验") {
		t.Fatalf("expected missing validate error, got %v", err)
	}
}

func TestVerifySMSLoginFlow(t *testing.T) {
	var loginForm map[string]string
	cl, cfgPath := newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/x/passport-login/web/login/sms":
			_ = r.ParseForm()
			loginForm = map[string]string{}
			for k := range r.PostForm {
				loginForm[k] = r.PostForm.Get(k)
			}
			return smsJSONResponse(200, `{"code":0,"message":"0","data":{"is_new":false,"status":0,"url":"https://www.bilibili.com"}}`,
				&http.Cookie{Name: "SESSDATA", Value: "sess-1", Path: "/"},
				&http.Cookie{Name: "bili_jct", Value: "csrf-1", Path: "/"},
				&http.Cookie{Name: "DedeUserID", Value: "42", Path: "/"},
				&http.Cookie{Name: "DedeUserID__ckMd5", Value: "md5-1", Path: "/"},
			), nil
		case "/x/web-interface/nav":
			if !strings.Contains(r.Header.Get("Cookie"), "SESSDATA=sess-1") {
				t.Errorf("nav request missing new session cookie: %q", r.Header.Get("Cookie"))
			}
			return smsJSONResponse(200, `{"code":0,"message":"0","data":{"isLogin":true,"uname":"测试用户","mid":42,"level_info":{"current_level":6},"vipStatus":1,"vipType":2,"vip_label":{"text":"年度大会员"}}}`), nil
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			return smsJSONResponse(404, `{}`), nil
		}
	}))
	nav, err := verifySMSLogin(context.Background(), cl, 86, "13800138000", "123456", "sms-key-1")
	if err != nil {
		t.Fatalf("verifySMSLogin: %v", err)
	}
	summary := userSummary(nav)
	if !strings.Contains(summary, "测试用户") || !strings.Contains(summary, "Lv6") || !strings.Contains(summary, "大会员") {
		t.Fatalf("unexpected summary: %s", summary)
	}
	wantForm := map[string]string{
		"cid": "86", "tel": "13800138000", "code": "123456", "source": "main_web",
		"captcha_key": "sms-key-1", "keep": "true",
	}
	for k, v := range wantForm {
		if loginForm[k] != v {
			t.Errorf("login form[%s] = %q, want %q", k, loginForm[k], v)
		}
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("config not saved: %v", err)
	}
	var saved Config
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatalf("invalid saved config: %v", err)
	}
	if saved.Cookies["SESSDATA"] != "sess-1" || saved.Cookies["bili_jct"] != "csrf-1" || saved.Cookies["DedeUserID"] != "42" {
		t.Fatalf("saved cookies incomplete: %+v", saved.Cookies)
	}
	if saved.RefreshToken != "" {
		t.Fatalf("stale refresh token should be cleared, got %q", saved.RefreshToken)
	}
	if saved.SavedAt == "" {
		t.Error("saved_at should be set")
	}
}

func TestVerifySMSLoginErrors(t *testing.T) {
	cl, cfgPath := newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/x/passport-login/web/login/sms" {
			return smsJSONResponse(200, `{"code":1006,"message":"请输入正确的短信验证码"}`), nil
		}
		t.Errorf("nav should not be called after API error")
		return smsJSONResponse(500, `{}`), nil
	}))
	_, err := verifySMSLogin(context.Background(), cl, 86, "13800138000", "000000", "key")
	if err == nil || !strings.Contains(err.Error(), "短信验证码不正确") {
		t.Fatalf("expected 1006 mapped error, got %v", err)
	}
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Errorf("config should not be saved on login error")
	}

	cl, cfgPath = newSMSTestClient(t, smsRTFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/x/passport-login/web/login/sms":
			return smsJSONResponse(200, `{"code":0,"data":{"is_new":false,"status":0}}`,
				&http.Cookie{Name: "SESSDATA", Value: "sess-2", Path: "/"},
				&http.Cookie{Name: "bili_jct", Value: "csrf-2", Path: "/"},
			), nil
		case "/x/web-interface/nav":
			return smsJSONResponse(200, `{"code":0,"message":"0","data":{"isLogin":false,"uname":"","mid":0}}`), nil
		}
		return smsJSONResponse(404, `{}`), nil
	}))
	_, err = verifySMSLogin(context.Background(), cl, 86, "13800138000", "123456", "key")
	if err == nil || !strings.Contains(err.Error(), "校验登录状态失败") {
		t.Fatalf("expected nav failure, got %v", err)
	}
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Errorf("config should not be saved when nav says not logged in")
	}
}

func TestGeetestHelperPageAndSubmit(t *testing.T) {
	cap := &LoginCaptcha{Type: "geetest", Token: "tok", GT: "gt-value", Challenge: "challenge-value"}
	h, err := startGeetestHelper(cap)
	if err != nil {
		t.Fatalf("startGeetestHelper: %v", err)
	}
	defer h.close()

	resp, err := http.Get(h.url)
	if err != nil {
		t.Fatalf("GET helper: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("helper status = %d", resp.StatusCode)
	}
	page := string(body)
	for _, want := range []string{"gt-value", "challenge-value", "static.geetest.com/static/tools/gt.js", "initGeetest"} {
		if !strings.Contains(page, want) {
			t.Errorf("helper page missing %q", want)
		}
	}

	resp, err = http.Post(h.url+"submit", "application/json", strings.NewReader(`{"validate":"v1","seccode":"v1|jordan"}`))
	if err != nil {
		t.Fatalf("POST submit: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("submit status = %d", resp.StatusCode)
	}
	select {
	case got := <-h.result:
		if got.Validate != "v1" || got.Seccode != "v1|jordan" {
			t.Fatalf("unexpected result: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("helper did not deliver result")
	}
}
