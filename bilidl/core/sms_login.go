package core

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	passportBaseURL = "https://passport.bilibili.com"
	smsSourceWeb    = "main_web"
)

// LoginCaptcha is the Geetest challenge returned before sending an SMS code.
type LoginCaptcha struct {
	Type      string `json:"type"`
	Token     string `json:"token"`
	GT        string `json:"gt"`
	Challenge string `json:"challenge"`
}

type loginCaptchaEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	TTL     int    `json:"ttl"`
	Data    struct {
		Type    string `json:"type"`
		Token   string `json:"token"`
		Geetest struct {
			GT        string `json:"gt"`
			Challenge string `json:"challenge"`
		} `json:"geetest"`
		Tencent struct {
			AppID string `json:"appid"`
		} `json:"tencent"`
	} `json:"data"`
}

type smsSendEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	TTL     int    `json:"ttl"`
	Data    struct {
		CaptchaKey string `json:"captcha_key"`
	} `json:"data"`
}

type smsLoginEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	TTL     int    `json:"ttl"`
	Data    struct {
		IsNew        bool   `json:"is_new"`
		Status       int    `json:"status"`
		URL          string `json:"url"`
		RefreshToken string `json:"refresh_token"`
	} `json:"data"`
}

// requestLoginCaptcha asks Bilibili Passport for a Geetest challenge tied to an SMS login.
func requestLoginCaptcha(ctx context.Context, cl *Client) (*LoginCaptcha, error) {
	u := passportBaseURL + "/x/passport-login/captcha?source=" + url.QueryEscape(smsSourceWeb)
	body, _, err := cl.doRequest(ctx, http.MethodGet, u, nil, apiOpts{
		Referer: "https://passport.bilibili.com/",
		Timeout: 20 * time.Second,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("申请极验验证码失败: %w", err)
	}
	var env loginCaptchaEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("解析极验验证码响应失败: %w", err)
	}
	if env.Code != 0 {
		return nil, &APIError{Code: env.Code, Message: nonEmpty(env.Message, "申请极验验证码失败")}
	}
	typ := strings.ToLower(strings.TrimSpace(env.Data.Type))
	if typ != "" && typ != "geetest" {
		return nil, fmt.Errorf("暂不支持该人机验证方式: %s", env.Data.Type)
	}
	out := &LoginCaptcha{
		Type:      "geetest",
		Token:     strings.TrimSpace(env.Data.Token),
		GT:        strings.TrimSpace(env.Data.Geetest.GT),
		Challenge: strings.TrimSpace(env.Data.Geetest.Challenge),
	}
	if out.Token == "" || out.GT == "" || out.Challenge == "" {
		return nil, errors.New("极验验证码参数不完整，请稍后重试")
	}
	return out, nil
}

// sendSMSCode requests Bilibili to send a login verification code.
func sendSMSCode(ctx context.Context, cl *Client, cid int, tel string, cap *LoginCaptcha, validate, seccode string) (string, error) {
	if cap == nil || cap.Token == "" || cap.Challenge == "" {
		return "", errors.New("缺少极验验证参数，请重新获取验证码")
	}
	validate = strings.TrimSpace(validate)
	seccode = strings.TrimSpace(seccode)
	if validate == "" || seccode == "" {
		return "", errors.New("请先完成极验人机验证")
	}
	if !strings.Contains(seccode, "|") {
		seccode += "|jordan"
	}
	form := url.Values{}
	form.Set("cid", strconv.Itoa(cid))
	form.Set("tel", tel)
	form.Set("source", smsSourceWeb)
	form.Set("token", cap.Token)
	form.Set("challenge", cap.Challenge)
	form.Set("validate", validate)
	form.Set("seccode", seccode)

	body, _, err := cl.doRequest(ctx, http.MethodPost, passportBaseURL+"/x/passport-login/web/sms/send", form, apiOpts{
		Referer: "https://passport.bilibili.com/",
		Timeout: 25 * time.Second,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("发送短信验证码失败: %w", err)
	}
	var env smsSendEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("解析发送验证码响应失败: %w", err)
	}
	if env.Code != 0 {
		return "", &APIError{Code: env.Code, Message: smsAPIErrorMessage(env.Code, env.Message, true)}
	}
	key := strings.TrimSpace(env.Data.CaptchaKey)
	if key == "" {
		return "", errors.New("短信接口未返回 captcha_key，请重试")
	}
	return key, nil
}

// verifySMSLogin submits the SMS code, verifies the resulting login state, and saves the config.
func verifySMSLogin(ctx context.Context, cl *Client, cid int, tel, code, captchaKey string) (*NavResp, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("请输入短信验证码")
	}
	if strings.TrimSpace(captchaKey) == "" {
		return nil, errors.New("缺少发送验证码时返回的 captcha_key，请重新发送验证码")
	}
	cl.beginLoginSession()
	form := url.Values{}
	form.Set("cid", strconv.Itoa(cid))
	form.Set("tel", tel)
	form.Set("code", code)
	form.Set("source", smsSourceWeb)
	form.Set("captcha_key", strings.TrimSpace(captchaKey))
	form.Set("keep", "true")

	body, _, err := cl.doRequest(ctx, http.MethodPost, passportBaseURL+"/x/passport-login/web/login/sms", form, apiOpts{
		Referer: "https://passport.bilibili.com/",
		Timeout: 25 * time.Second,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("短信登录失败: %w", err)
	}
	var env smsLoginEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("解析短信登录响应失败: %w", err)
	}
	if env.Code != 0 {
		return nil, &APIError{Code: env.Code, Message: smsAPIErrorMessage(env.Code, env.Message, false)}
	}
	if cl.getCookie("SESSDATA") == "" || cl.getCookie("bili_jct") == "" {
		return nil, errors.New("登录接口返回成功，但未收到登录 Cookie，请重试")
	}

	nav, err := cl.getNav(ctx)
	if err != nil {
		return nil, fmt.Errorf("登录 Cookie 已获取，但校验登录状态失败: %w", err)
	}
	if nav == nil || !nav.Data.IsLogin {
		return nil, errors.New("登录 Cookie 已获取，但校验登录状态失败，请稍后重试")
	}

	if _, err := cl.saveLoginAccount(nav, env.Data.RefreshToken); err != nil {
		return nil, fmt.Errorf("登录成功但保存 Cookie 失败: %w", err)
	}
	return nav, nil
}

func smsAPIErrorMessage(code int, raw string, sending bool) string {
	fallback := strings.TrimSpace(raw)
	if fallback == "" || fallback == "0" {
		fallback = "未知错误"
	}
	switch code {
	case -400:
		if sending {
			return "请求参数有误或人机验证参数已失效，请重新发送验证码"
		}
		return "请求参数有误，请检查手机号与验证码后重试"
	case 1002:
		return "手机号格式错误，请检查国家/地区与手机号"
	case 1003:
		return "验证码已发送，请勿频繁操作（60 秒内只能发送一次）"
	case 1006:
		return "短信验证码不正确，请检查后重试"
	case 1007:
		return "短信验证码已过期（有效期 5 分钟），请重新发送"
	case 1025:
		return "该手机号在哔哩哔哩有永久封禁记录，无法使用短信登录"
	case 2400:
		return "登录密钥错误或已过期，请重新获取验证码"
	case 2406:
		return "极验验证失败或验证已过期，请重新完成人机验证"
	case 86005:
		return "手机号格式错误，请检查手机号及国家/地区代码"
	case 86203:
		return "该手机号今日短信发送次数已达上限，请改天再试"
	case -105:
		return "极验验证失败或验证已过期，请重新完成人机验证"
	default:
		return fmt.Sprintf("%s（code=%d）", fallback, code)
	}
}

// normalizeSMSPhone strips formatting characters and an optional country-code
// prefix. The current Bilibili web login sends the international dialing code
// (for example 86 for mainland China, 852 for Hong Kong) as cid, so the phone
// itself must not repeat that prefix.
func normalizeSMSPhone(raw string, cid int) string {
	s := strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	explicit := strings.HasPrefix(s, "+")
	if strings.HasPrefix(digits, "00") {
		digits = digits[2:]
		explicit = true
	}
	// Only strip the cid prefix when the caller explicitly marked it (+/00),
	// or for the common bare mainland 86-1xxxxxxxxxx form. Bare numbers that
	// merely start with their own country code (e.g. cid=852 local 85212345)
	// must be left intact.
	if cid > 0 && (explicit || (cid == 86 && len(digits) == 13 && strings.HasPrefix(digits, "86"))) {
		prefix := strconv.Itoa(cid)
		if strings.HasPrefix(digits, prefix) {
			digits = digits[len(prefix):]
		}
	}
	return digits
}

func validateSMSPhone(tel string) error {
	if len(tel) < 6 || len(tel) > 15 {
		return errors.New("手机号格式错误，请输入正确的手机号（不需要填写 +86 或区号）")
	}
	return nil
}

// ---------- interactive CLI flow ----------

type smsLoginOptions struct {
	sms              bool
	Phone            string
	CID              int
	Code             string
	Validate         string
	Seccode          string
	JSON             bool
	Phase            string
	CaptchaToken     string
	CaptchaChallenge string
	CaptchaKey       string
}

func runSMSLogin(ctx context.Context, cl *Client, opts smsLoginOptions) error {
	if opts.CID <= 0 {
		opts.CID = 86
	}
	reader := bufio.NewReader(os.Stdin)
	rawPhone := strings.TrimSpace(opts.Phone)
	if rawPhone == "" {
		fmt.Print("手机号（不需要填写 +86 或区号）: ")
		line, err := reader.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return errors.New("未输入手机号")
		}
		rawPhone = line
	}
	tel := normalizeSMSPhone(rawPhone, opts.CID)
	if err := validateSMSPhone(tel); err != nil {
		return err
	}

	cap, err := requestLoginCaptcha(ctx, cl)
	if err != nil {
		return err
	}

	validate, seccode := strings.TrimSpace(opts.Validate), strings.TrimSpace(opts.Seccode)
	if validate == "" || seccode == "" {
		fmt.Println("需要完成极验人机验证（官方 Geetest 滑块/点选），请在弹出的页面中完成验证。")
		res, err := runGeetestHelper(ctx, cap)
		if err != nil {
			return err
		}
		validate, seccode = res.Validate, res.Seccode
	}

	captchaKey, err := sendSMSCode(ctx, cl, opts.CID, tel, cap, validate, seccode)
	if err != nil {
		return err
	}
	fmt.Printf("短信验证码已发送至 %s（5 分钟内有效）。\n", maskPhone(tel))

	code := strings.TrimSpace(opts.Code)
	if code == "" {
		fmt.Print("请输入短信验证码: ")
		line, err := reader.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return errors.New("未输入短信验证码")
		}
		code = strings.TrimSpace(line)
	}
	if code == "" {
		return errors.New("请输入短信验证码")
	}

	nav, err := verifySMSLogin(ctx, cl, opts.CID, tel, code, captchaKey)
	if err != nil {
		return err
	}
	fmt.Printf("短信登录成功：%s\n", userSummary(nav))
	if cl.AccountCount() > 1 {
		fmt.Printf("当前账号池 %d 个账号，当前已切换为本次登录账号\n", cl.AccountCount())
	}
	fmt.Printf("Cookie 已保存到: %s\n", cl.cfgPath)
	return nil
}

func maskPhone(tel string) string {
	r := []rune(tel)
	if len(r) <= 4 {
		return tel
	}
	if len(r) >= 7 {
		return string(r[:3]) + "****" + string(r[len(r)-4:])
	}
	return string(r[:1]) + "****" + string(r[len(r)-2:])
}

func runSMSLoginJSON(ctx context.Context, cl *Client, opts smsLoginOptions) error {
	out := map[string]any{"ok": false}
	fail := func(err error) error {
		out["ok"] = false
		out["error"] = err.Error()
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return nil
	}
	if opts.CID <= 0 {
		opts.CID = 86
	}
	switch strings.ToLower(strings.TrimSpace(opts.Phase)) {
	case "captcha":
		cap, err := requestLoginCaptcha(ctx, cl)
		if err != nil {
			return fail(err)
		}
		b, _ := json.Marshal(map[string]any{
			"ok":        true,
			"type":      cap.Type,
			"token":     cap.Token,
			"gt":        cap.GT,
			"challenge": cap.Challenge,
		})
		fmt.Println(string(b))
		return nil
	case "send":
		tel := normalizeSMSPhone(opts.Phone, opts.CID)
		if err := validateSMSPhone(tel); err != nil {
			return fail(err)
		}
		cap := &LoginCaptcha{Type: "geetest", Token: strings.TrimSpace(opts.CaptchaToken), Challenge: strings.TrimSpace(opts.CaptchaChallenge)}
		key, err := sendSMSCode(ctx, cl, opts.CID, tel, cap, opts.Validate, opts.Seccode)
		if err != nil {
			return fail(err)
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "captcha_key": key})
		fmt.Println(string(b))
		return nil
	case "verify":
		tel := normalizeSMSPhone(opts.Phone, opts.CID)
		if err := validateSMSPhone(tel); err != nil {
			return fail(err)
		}
		nav, err := verifySMSLogin(ctx, cl, opts.CID, tel, opts.Code, opts.CaptchaKey)
		if err != nil {
			return fail(err)
		}
		msg := "登录成功：" + userSummary(nav)
		b, _ := json.Marshal(map[string]any{"ok": true, "message": msg, "user": userSummary(nav)})
		fmt.Println(string(b))
		return nil
	default:
		return fail(errors.New("不支持的短信登录步骤"))
	}
}

// ---------- local Geetest helper page (interactive CLI only) ----------

type geetestResult struct {
	Validate string `json:"validate"`
	Seccode  string `json:"seccode"`
}

type geetestHelper struct {
	url    string
	result chan geetestResult
	srv    *http.Server
	once   sync.Once
	stop   sync.Once
}

func runGeetestHelper(ctx context.Context, cap *LoginCaptcha) (*geetestResult, error) {
	h, err := startGeetestHelper(cap)
	if err != nil {
		return nil, err
	}
	defer h.close()

	fmt.Println("请在浏览器中打开以下地址完成极验人机验证：")
	fmt.Printf("  %s\n", h.url)
	if os.Getenv("BILIDL_NO_BROWSER") == "" {
		openLocalBrowser(h.url)
	}
	fmt.Println("（验证完成后会自动继续，请勿关闭终端）")

	select {
	case res := <-h.result:
		return &res, nil
	case <-ctx.Done():
		return nil, errors.New("等待极验验证超时或被取消，请重试")
	}
}

func startGeetestHelper(cap *LoginCaptcha) (*geetestHelper, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动本地极验验证页面失败: %w", err)
	}
	idBytes := make([]byte, 12)
	if _, err := rand.Read(idBytes); err != nil {
		_ = ln.Close()
		return nil, err
	}
	basePath := "/g/" + hex.EncodeToString(idBytes)
	h := &geetestHelper{
		url:    "http://" + ln.Addr().String() + basePath + "/",
		result: make(chan geetestResult, 1),
	}
	tmpl, err := template.New("geetest").Parse(geetestHelperHTML)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc(basePath+"/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != basePath+"/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = tmpl.Execute(w, map[string]string{
			"GT":        cap.GT,
			"Challenge": cap.Challenge,
			"Submit":    basePath + "/submit",
		})
	})
	mux.HandleFunc(basePath+"/submit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var res geetestResult
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&res); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		res.Validate = strings.TrimSpace(res.Validate)
		res.Seccode = strings.TrimSpace(res.Seccode)
		if res.Validate == "" || res.Seccode == "" || len(res.Validate) > 2048 || len(res.Seccode) > 2048 {
			http.Error(w, "invalid result", http.StatusBadRequest)
			return
		}
		h.once.Do(func() {
			h.result <- res
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	h.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = h.srv.Serve(ln) }()
	return h, nil
}

func (h *geetestHelper) close() {
	h.stop.Do(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		defer cancel()
		_ = h.srv.Shutdown(shutdownCtx)
	})
}

func openLocalBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err == nil && cmd.Process != nil {
		_ = cmd.Process.Release()
	}
}

const geetestHelperHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>bilidl · 短信登录人机验证</title>
<style>
  :root { color-scheme: light; }
  * { box-sizing: border-box; }
  body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center;
         background: #f3f6fb; color: #1f2937; font: 15px/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", "Microsoft YaHei", sans-serif; padding: 24px; }
  .card { width: min(460px, 100%); background: #fff; border-radius: 16px; padding: 28px 26px 24px;
          box-shadow: 0 12px 40px rgba(31, 51, 92, .12); }
  h1 { margin: 0 0 6px; font-size: 20px; }
  .sub { margin: 0 0 18px; color: #6b7280; font-size: 13px; }
  .badge { display: inline-block; margin-bottom: 12px; padding: 3px 10px; border-radius: 999px; background: #eaf2ff; color: #2563eb; font-size: 12px; font-weight: 600; }
  #captcha-box { min-height: 72px; display: flex; align-items: center; justify-content: center; padding: 10px;
                 border: 1px solid #e5e7eb; border-radius: 10px; background: #fafbfc; }
  #status { margin-top: 14px; font-size: 13px; color: #6b7280; text-align: center; word-break: break-all; }
  #status.ok { color: #059669; font-weight: 600; }
  #status.err { color: #dc2626; }
  .hint { margin-top: 12px; padding-top: 12px; border-top: 1px solid #f1f5f9; font-size: 12px; color: #9ca3af; text-align: center; }
</style>
</head>
<body>
<div class="card">
  <span class="badge">bilidl · 短信登录</span>
  <h1>请完成 B 站人机验证</h1>
  <p class="sub">这是 Bilibili 官方 Geetest 验证，完成后终端会自动发送短信验证码。</p>
  <div id="captcha-box" data-gt="{{.GT}}" data-challenge="{{.Challenge}}" data-submit="{{.Submit}}"></div>
  <div id="status">正在加载极验组件…</div>
  <div class="hint">验证通过后请关闭本页面，返回终端输入短信验证码。</div>
</div>
<script src="https://static.geetest.com/static/tools/gt.js"></script>
<script>
(function () {
  var box = document.getElementById('captcha-box');
  var status = document.getElementById('status');
  function setStatus(text, cls) { status.textContent = text; status.className = cls || ''; }
  if (typeof window.initGeetest !== 'function') {
    setStatus('极验脚本加载失败，请检查网络后刷新本页面。', 'err');
    return;
  }
  setStatus('正在初始化验证…');
  window.initGeetest({
    gt: box.dataset.gt,
    challenge: box.dataset.challenge,
    offline: false,
    new_captcha: true,
    product: 'float',
    lang: 'zh-cn',
    width: '100%'
  }, function (captcha) {
    captcha.appendTo('#captcha-box');
    captcha.onReady(function () { setStatus('请点击上方按钮开始验证'); });
    captcha.onError(function (err) { setStatus('验证组件出错，请刷新页面重试。', 'err'); });
    captcha.onSuccess(function () {
      var res = captcha.getValidate();
      if (!res || !res.geetest_validate || !res.geetest_seccode) {
        setStatus('验证结果不完整，请刷新页面重试。', 'err');
        return;
      }
      setStatus('验证成功，正在提交给终端…');
      fetch(box.dataset.submit, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ validate: res.geetest_validate, seccode: res.geetest_seccode })
      }).then(function (r) {
        if (!r.ok) throw new Error('HTTP ' + r.status);
        setStatus('验证成功 ✓ 请返回终端输入短信验证码，本页面可以关闭。', 'ok');
      }).catch(function () {
        setStatus('结果提交失败，请刷新页面重试。', 'err');
      });
    });
    captcha.onClose(function () { setStatus('请重新点击上方按钮完成验证'); });
  });
})();
</script>
</body>
</html>
`
