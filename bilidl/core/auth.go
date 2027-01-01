package core

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// isBilibiliCookieDomain only accepts cookies scoped to bilibili.com (or a
// subdomain). Browser cookie exports often contain dozens of unrelated sites;
// importing them must never copy third-party credentials into bili-dl.
func isBilibiliCookieDomain(domain string) bool {
	d := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(domain), ".")))
	return d == "bilibili.com" || strings.HasSuffix(d, ".bilibili.com")
}

// parseNetscapeCookies 解析 Netscape / cookies.txt 导出格式：
// domain \t includeSubdomains \t path \t secure \t expiry \t name \t value
// 支持 curl / Cookie-Editor 等导出的 "#HttpOnly_" 前缀数据行，普通 # 注释行会被忽略。
func parseNetscapeCookies(lines []string) map[string]string {
	out := map[string]string{}
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		line = strings.TrimLeft(line, " \t")
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "#httponly_") {
			line = line[len("#HttpOnly_"):]
		} else if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 7)
		if len(fields) != 7 {
			continue
		}
		domain := strings.TrimSpace(fields[0])
		includeSub := strings.ToUpper(strings.TrimSpace(fields[1]))
		path := strings.TrimSpace(fields[2])
		secure := strings.ToUpper(strings.TrimSpace(fields[3]))
		expiry := strings.TrimSpace(fields[4])
		name := strings.TrimSpace(fields[5])
		value := strings.TrimSpace(fields[6])
		if domain == "" || name == "" || !strings.HasPrefix(path, "/") {
			continue
		}
		if !isBilibiliCookieDomain(domain) {
			continue
		}
		if expiry != "" {
			n, err := strconv.ParseInt(expiry, 10, 64)
			if err != nil {
				continue
			}
			if n > 0 && n < time.Now().Unix() {
				continue
			}
		}
		if includeSub != "TRUE" && includeSub != "FALSE" {
			continue
		}
		if secure != "TRUE" && secure != "FALSE" {
			continue
		}
		out[name] = value
	}
	return out
}

// parseCookies accepts:
//   - a Cookie request header ("SESSDATA=...; bili_jct=...")
//   - a JSON array from Cookie-Editor / Playwright / Chrome extensions ([{name,value},...])
//   - a JSON object map ({"SESSDATA":"...", ...})
//   - a Netscape cookies.txt export
func parseCookies(input string) (map[string]string, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(input, "\ufeff"))
	if raw == "" {
		return nil, errors.New("Cookie 内容为空")
	}
	out := map[string]string{}

	if strings.HasPrefix(raw, "[") {
		var arr []struct {
			Name   string `json:"name"`
			Value  string `json:"value"`
			Domain string `json:"domain"`
		}
		if err := json.Unmarshal([]byte(raw), &arr); err != nil {
			return nil, fmt.Errorf("JSON Cookie 数组解析失败: %w", err)
		}
		for _, c := range arr {
			if c.Name == "" {
				continue
			}
			// Cookie-Editor / Playwright exports include a domain; ignore
			// unrelated sites. Hand-written arrays without domain stay accepted.
			if strings.TrimSpace(c.Domain) != "" && !isBilibiliCookieDomain(c.Domain) {
				continue
			}
			out[c.Name] = c.Value
		}
		if len(out) == 0 {
			return nil, errors.New("JSON Cookie 数组中未找到 B 站域名的 name/value")
		}
		return out, nil
	}

	if strings.HasPrefix(raw, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			return nil, fmt.Errorf("JSON Cookie 对象解析失败: %w", err)
		}
		if inner, ok := m["cookies"]; ok {
			if arr, ok := inner.([]any); ok {
				for _, it := range arr {
					obj, _ := it.(map[string]any)
					if obj == nil {
						continue
					}
					name, _ := obj["name"].(string)
					val, _ := obj["value"].(string)
					dom, _ := obj["domain"].(string)
					if name == "" {
						continue
					}
					if strings.TrimSpace(dom) != "" && !isBilibiliCookieDomain(dom) {
						continue
					}
					out[name] = val
				}
			} else if im, ok := inner.(map[string]any); ok {
				for k, v := range im {
					out[k] = fmt.Sprint(v)
				}
			}
			if len(out) > 0 {
				return out, nil
			}
			if _, ok := m["cookies"]; ok {
				return nil, errors.New("Cookie 对象中没有 bilibili.com 域名的 Cookie")
			}
		}
		for k, v := range m {
			switch vv := v.(type) {
			case string:
				out[k] = vv
			case float64:
				out[k] = strconv.FormatFloat(vv, 'f', -1, 64)
			case bool:
				out[k] = strconv.FormatBool(vv)
			}
		}
		if len(out) == 0 {
			return nil, errors.New("JSON Cookie 对象中没有字符串值")
		}
		return out, nil
	}

	// Netscape cookies.txt: domain \t flag \t path \t secure \t expiry \t name \t value
	// 注意：HttpOnly Cookie 行以 "#HttpOnly_" 开头，它是数据行而不是注释。
	lines := strings.Split(raw, "\n")
	if netscape := parseNetscapeCookies(lines); len(netscape) > 0 {
		return netscape, nil
	}

	// Header string, possibly multiple lines / with a leading "Cookie:".
	var cleaned []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "cookie:") {
			line = strings.TrimSpace(line[len("cookie:"):])
		}
		cleaned = append(cleaned, line)
	}
	joined := strings.Join(cleaned, "; ")
	for _, part := range strings.Split(joined, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil, errors.New("未能从输入中解析出任何 Cookie（支持 Cookie 头、JSON 数组/对象、Netscape cookies.txt）")
	}
	return out, nil
}

func loadCookieFile(p string) (map[string]string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return parseCookies(string(b))
}

func userSummary(nav *NavResp) string {
	d := nav.Data
	if nav.Code == -101 || !d.IsLogin {
		return "未登录（游客）"
	}
	vip := "普通用户"
	if d.VipStatus > 0 || d.VipType > 0 {
		vip = "大会员"
		if d.VipLabel.Text != "" && d.VipLabel.Text != "大会员" {
			vip += "（" + d.VipLabel.Text + "）"
		}
	}
	level := d.LevelInfo.CurrentLevel
	if level <= 0 {
		level = d.Level
	}
	return fmt.Sprintf("%s（UID %d，Lv%d，%s）", d.Uname, d.Mid, level, vip)
}

func importCookies(ctx context.Context, cl *Client, cookies map[string]string, save bool) error {
	cl.mu.Lock()
	cl.cookies = cloneCookies(cookies)
	cl.refreshToken = ""
	cl.mu.Unlock()
	nav, err := cl.getNav(ctx)
	if err != nil {
		return err
	}
	if nav.Code == -101 || !nav.Data.IsLogin {
		return fmt.Errorf("Cookie 无效或已过期（登录校验失败），请重新从浏览器复制当前登录 Cookie")
	}
	fmt.Println("登录成功：" + userSummary(nav))
	if save {
		cl.mu.Lock()
		cl.override = false
		cl.mu.Unlock()
		created, err := cl.saveLoginAccount(nav, "")
		if err != nil {
			return fmt.Errorf("登录成功但保存配置失败: %w", err)
		}
		if created {
			fmt.Printf("已添加新账号（当前账号池 %d 个）\n", cl.AccountCount())
		} else {
			fmt.Println("账号信息已更新")
		}
		fmt.Println("Cookie 已保存到: " + cl.cfgPath)
	}
	return nil
}

func cmdLogin(ctx context.Context, cl *Client, forceQR bool, timeout time.Duration) error {
	if cl.hasLoginCookie() && !forceQR && cl.AccountCount() > 0 {
		nav, err := cl.getNav(ctx)
		if err == nil && nav.Data.IsLogin {
			fmt.Println("当前已登录：" + userSummary(nav))
			if cl.AccountCount() > 1 {
				fmt.Printf("已保存 %d 个账号（bilidl accounts 可查看/切换）\n", cl.AccountCount())
			}
			fmt.Println("添加或切换账号可运行: bilidl login --qr（或 --sms / --cookie-file），不同 UID 会自动加入账号池")
			return nil
		}
	}
	return runQRLogin(ctx, cl, timeout)
}

func runQRLogin(ctx context.Context, cl *Client, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	cl.beginLoginSession()
	qrCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var gen QRGenerateResp
	for attempt := 0; attempt < 2; attempt++ {
		if err := cl.apiGetJSON(qrCtx, "https://passport.bilibili.com/x/passport-login/web/qrcode/generate",
			nil, apiOpts{Referer: "https://passport.bilibili.com/", Timeout: 20 * time.Second}, &gen); err != nil {
			return err
		}
		if gen.Data.URL == "" || gen.Data.QRCodeKey == "" {
			return errors.New("扫码登录接口未返回二维码")
		}
		printQR(gen.Data.URL)
		fmt.Println("请使用哔哩哔哩手机客户端扫描上方二维码并确认登录")
		fmt.Println("二维码有效期约 180 秒，也可复制链接到手机打开: " + gen.Data.URL)
		fmt.Println()

		lastStatus := -1
		ticker := time.NewTicker(2 * time.Second)
		expired := false
		for {
			select {
			case <-qrCtx.Done():
				ticker.Stop()
				if errors.Is(qrCtx.Err(), context.DeadlineExceeded) {
					return errors.New("扫码登录超时，请重新运行 bilidl login")
				}
				return qrCtx.Err()
			case <-ticker.C:
				params := map[string]string{"qrcode_key": gen.Data.QRCodeKey}
				u := "https://passport.bilibili.com/x/passport-login/web/qrcode/poll?" + buildQuery(params)
				body, _, err := cl.doRequest(qrCtx, "GET", u, nil, apiOpts{Referer: "https://passport.bilibili.com/", Timeout: 15 * time.Second}, nil)
				if err != nil {
					fmt.Println("轮询网络异常，继续重试:", err)
					continue
				}
				var pr QRPollResp
				if err := json.Unmarshal(body, &pr); err != nil {
					continue
				}
				if pr.Code != 0 {
					fmt.Printf("扫码登录接口返回异常 (%d): %s\n", pr.Code, pr.Message)
					continue
				}
				switch pr.Data.Code {
				case 86101:
					if lastStatus != 86101 {
						fmt.Println("等待扫码…")
						lastStatus = 86101
					}
				case 86090:
					if lastStatus != 86090 {
						fmt.Println("已扫码，请在手机上点击确认登录…")
						lastStatus = 86090
					}
				case 86038:
					ticker.Stop()
					fmt.Println("二维码已过期，正在重新生成…")
					expired = true
				case 0:
					ticker.Stop()
					// Some clients receive login cookies via Set-Cookie (already captured);
					// fall back to query parameters in the redirect URL if needed.
					if pr.Data.URL != "" {
						if u, err := url.Parse(pr.Data.URL); err == nil {
							q := u.Query()
							fallback := map[string]string{}
							for _, k := range []string{"DedeUserID", "DedeUserID__ckMd5", "SESSDATA", "bili_jct"} {
								if v := q.Get(k); v != "" && cl.getCookie(k) == "" {
									if k == "SESSDATA" {
										if dec, err := url.QueryUnescape(v); err == nil {
											v = dec
										}
									}
									fallback[k] = v
								}
							}
							if len(fallback) > 0 {
								cl.setCookies(fallback)
							}
						}
					}
					var nav *NavResp
					if n, err := cl.getNav(qrCtx); err == nil && n != nil && n.Data.IsLogin {
						nav = n
					}
					created, err := cl.saveLoginAccount(nav, pr.Data.RefreshToken)
					if err != nil {
						return fmt.Errorf("登录成功但保存配置失败: %w", err)
					}
					if nav != nil {
						fmt.Println("扫码登录成功：" + userSummary(nav))
					} else {
						fmt.Println("扫码登录成功")
					}
					if created && cl.AccountCount() > 1 {
						fmt.Printf("已添加新账号（当前账号池 %d 个）\n", cl.AccountCount())
					}
					fmt.Println("Cookie 已保存到: " + cl.cfgPath)
					return nil
				default:
					if pr.Data.Code != lastStatus {
						fmt.Printf("扫码状态: code=%d %s\n", pr.Data.Code, pr.Data.Message)
						lastStatus = pr.Data.Code
					}
				}
			}
			if expired {
				break
			}
		}
	}
	return errors.New("二维码多次过期，扫码登录未完成")
}

func buildQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	// simple deterministic order
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, encodeURIComponent(k)+"="+encodeURIComponent(params[k]))
	}
	return strings.Join(parts, "&")
}

func printQR(content string) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return
	}
	bitmap := qr.Bitmap()
	for _, row := range bitmap {
		var sb strings.Builder
		for x := 0; x < len(row); {
			dark := row[x]
			j := x + 1
			for j < len(row) && row[j] == dark {
				j++
			}
			if dark {
				sb.WriteString("\x1b[40m")
			} else {
				sb.WriteString("\x1b[47m")
			}
			sb.WriteString(strings.Repeat("  ", j-x))
			x = j
		}
		sb.WriteString("\x1b[0m")
		fmt.Println(sb.String())
	}
}

func cmdStatus(ctx context.Context, cl *Client) error {
	fmt.Println("配置文件: " + cl.cfgPath)
	nav, err := cl.getNav(ctx)
	if err != nil {
		return err
	}
	if nav.Data.IsLogin {
		cl.SyncActiveProfile(nav)
	}
	fmt.Println("登录状态: " + userSummary(nav))
	accounts := cl.ListAccounts()
	if len(accounts) > 1 {
		fmt.Printf("账号池: %d 个（遇到风控会自动切换下一个账号）\n", len(accounts))
	}
	if nav.Data.IsLogin {
		if face := strings.TrimSpace(nav.Data.Face); face != "" {
			fmt.Println("头像: " + face)
		}
		vipText := "未开通"
		if nav.Data.VipStatus > 0 || nav.Data.VipType > 0 {
			vipText = "已开通"
			if nav.Data.VipLabel.Text != "" {
				vipText += " (" + nav.Data.VipLabel.Text + ")"
			}
		}
		fmt.Printf("大会员: %s\n", vipText)
		if cl.GetRefreshToken() != "" {
			var info CookieInfoResp
			err := cl.apiGetJSON(ctx, "https://passport.bilibili.com/x/passport-login/web/cookie/info",
				map[string]string{"csrf": cl.getCookie("bili_jct")},
				apiOpts{Referer: "https://www.bilibili.com/", Timeout: 15 * time.Second}, &info)
			if err == nil && info.Code == 0 {
				if info.Data.Refresh {
					fmt.Println("Cookie 状态: 建议刷新（运行 bilidl refresh-cookie）")
				} else {
					fmt.Println("Cookie 状态: 正常")
				}
			}
		} else {
			fmt.Println("Refresh Token: 未保存（通过扫码登录可获得自动刷新能力）")
		}
	}
	if ff, err := findFFmpeg(cl.ffmpeg); err == nil {
		fmt.Printf("ffmpeg: %s (%s)\n", ff, ffmpegVersion(ff))
	} else {
		fmt.Println("ffmpeg: 未找到（下载与混流必需，请先安装 ffmpeg 并加入 PATH）")
	}
	return nil
}

func cmdLogout(cl *Client, all bool) error {
	removed, next, err := cl.LogoutActive(all)
	if err != nil {
		return fmt.Errorf("清除登录信息失败: %w", err)
	}
	if all {
		if removed != "" {
			fmt.Printf("已退出全部账号（%s），本地 Cookie 与 Refresh Token 已清除\n", removed)
		} else {
			fmt.Println("已退出登录，本地 Cookie 与 Refresh Token 已清除")
		}
		return nil
	}
	if removed == "" {
		fmt.Println("已退出登录，本地 Cookie 与 Refresh Token 已清除")
		return nil
	}
	if next != "" {
		fmt.Printf("已退出账号: %s；已自动切换到: %s（剩余账号池 %d 个）\n", removed, next, cl.AccountCount())
	} else {
		fmt.Printf("已退出账号: %s，本地 Cookie 与 Refresh Token 已清除\n", removed)
	}
	return nil
}

// Cookie refresh flow (reference: docs/login/cookie_refresh.md).
const cookieRefreshPublicKey = `MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDLgd2OAkcGVtoE3ThUREbio0EgUc/prcajMKXvkCKFCWhJYJcLkcM2DKKcSeFpD/j6Boy538YXnR6VhcuUJOhH2x71nzPjfdTcqMz7djHum0qSZA0AyCBDABUqCrfNgCiJ00Ra7GmRj+YCK1NJEuewlb40JNrRuoEUXpabUzGB8QIDAQAB`

func makeCorrespondPath(tsMillis int64) (string, error) {
	der, _ := pem.Decode([]byte("-----BEGIN PUBLIC KEY-----\n" + cookieRefreshPublicKey + "\n-----END PUBLIC KEY-----"))
	if der == nil {
		return "", errors.New("解析刷新公钥失败")
	}
	pubAny, err := x509.ParsePKIXPublicKey(der.Bytes)
	if err != nil {
		return "", err
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return "", errors.New("公钥类型错误")
	}
	plain := []byte("refresh_" + strconv.FormatInt(tsMillis, 10))
	cipherText, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, plain, nil)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(cipherText), nil
}

var refreshCSRFRe = regexp.MustCompile(`id=["']1-name["'][^>]*>\s*([^<\s]+)`)

func cmdRefreshCookie(ctx context.Context, cl *Client) error {
	if !cl.hasLoginCookie() {
		return errors.New("当前未登录，请先运行 bilidl login")
	}
	csrf := cl.getCookie("bili_jct")
	var info CookieInfoResp
	if err := cl.apiGetJSON(ctx, "https://passport.bilibili.com/x/passport-login/web/cookie/info",
		map[string]string{"csrf": csrf}, apiOpts{Referer: "https://www.bilibili.com/", Timeout: 15 * time.Second}, &info); err != nil {
		return fmt.Errorf("查询 Cookie 刷新状态失败: %w", err)
	}
	if !info.Data.Refresh {
		fmt.Println("当前 Cookie 无需刷新")
		return nil
	}
	refreshToken := cl.GetRefreshToken()
	if refreshToken == "" {
		return errors.New("当前 Cookie 需要刷新，但本地没有 refresh_token（请重新扫码登录以获取）")
	}
	ts := info.Data.Timestamp
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	correspondPath, err := makeCorrespondPath(ts)
	if err != nil {
		return fmt.Errorf("生成 correspondPath 失败: %w", err)
	}
	body, _, err := cl.doRequest(ctx, "GET", "https://www.bilibili.com/correspond/1/"+correspondPath, nil,
		apiOpts{Referer: "https://www.bilibili.com/", Timeout: 20 * time.Second}, map[string]string{"Accept": "text/html,application/xhtml+xml"})
	if err != nil {
		return fmt.Errorf("获取 refresh_csrf 失败: %w", err)
	}
	m := refreshCSRFRe.FindSubmatch(body)
	if len(m) < 2 {
		return errors.New("未能从响应页面解析 refresh_csrf")
	}
	refreshCSRF := strings.TrimSpace(string(m[1]))
	form := url.Values{}
	form.Set("csrf", csrf)
	form.Set("refresh_csrf", refreshCSRF)
	form.Set("source", "main_web")
	form.Set("refresh_token", refreshToken)
	respBody, err := cl.apiPostForm(ctx, "https://passport.bilibili.com/x/passport-login/web/cookie/refresh", form,
		apiOpts{Referer: "https://www.bilibili.com/", Timeout: 20 * time.Second})
	if err != nil {
		return fmt.Errorf("刷新 Cookie 请求失败: %w", err)
	}
	var rr struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			RefreshToken string `json:"refresh_token"`
			Status       int    `json:"status"`
			Message      string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &rr); err != nil {
		return errors.New("刷新 Cookie 响应解析失败")
	}
	if rr.Code != 0 {
		return &APIError{Code: rr.Code, Message: rr.Message}
	}
	newCsrf := cl.getCookie("bili_jct")
	if newCsrf == "" {
		return errors.New("刷新成功但未获取到新的 bili_jct")
	}
	confirm := url.Values{}
	confirm.Set("csrf", newCsrf)
	confirm.Set("refresh_token", refreshToken)
	cbody, err := cl.apiPostForm(ctx, "https://passport.bilibili.com/x/passport-login/web/confirm/refresh", confirm,
		apiOpts{Referer: "https://www.bilibili.com/", Timeout: 20 * time.Second})
	if err != nil {
		return fmt.Errorf("确认刷新 Cookie 失败: %w", err)
	}
	var cr struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(cbody, &cr) == nil && cr.Code != 0 {
		return &APIError{Code: cr.Code, Message: cr.Message}
	}
	if rr.Data.RefreshToken != "" {
		cl.SetRefreshToken(rr.Data.RefreshToken)
	}
	if err := cl.saveConfig(); err != nil {
		return fmt.Errorf("Cookie 已刷新但保存失败: %w", err)
	}
	fmt.Println("Cookie 刷新成功，新 Cookie 与 Refresh Token 已保存")
	return nil
}

// readCookieStdin is a small helper for potential future use by callers wanting piped input.
func readCookieStdin() (string, error) {
	var sb strings.Builder
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		sb.WriteString(sc.Text())
		sb.WriteByte('\n')
	}
	return sb.String(), sc.Err()
}
