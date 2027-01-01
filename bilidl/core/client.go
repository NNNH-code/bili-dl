package core

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

const (
	defaultUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	apiBase   = "https://api.bilibili.com"
)

var wbiMixinKeyEncTab = []int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

type GlobalFlags struct {
	NoUpdateCheck bool
	ConfigPath    string
	Cookie        string
	CookieFile    string
	Proxy         string
	FFmpeg        string
	UserAgent     string
	StopFile      string
	ProgressJSON  bool
}

type Client struct {
	mu            sync.RWMutex
	cookies       map[string]string
	accounts      []Account
	activeAccount string
	refreshToken  string
	override      bool
	noPersist     bool // task-local clone: never rewrite shared config.json
	saveMu        sync.Mutex
	rotateMu      sync.Mutex
	cfgPath       string
	settingsPath  string
	settings      settings.Settings
	ua            string
	proxy         string
	ffmpeg        string
	http          *http.Client
	paceMu        sync.Mutex
	lastRequest   time.Time
	speedLimitKB  int
	segments      int
	accountUses   map[string]int

	wbiMu  sync.Mutex
	imgKey string
	subKey string
	wbiAt  time.Time

	deviceMu    sync.Mutex
	deviceTried bool
}

type apiOpts struct {
	WBI     bool
	Referer string
	Timeout time.Duration
}

// portableConfigPath puts the config next to the bilidl executable, so the
// whole tool stays self-contained in one folder.
func portableConfigPath(exe string) string {
	return filepath.Join(filepath.Dir(exe), "config.json")
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".bilidl-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func userConfigPath() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "bili-dl", "config.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", "bili-dl", "config.json")
	}
	return ""
}

func defaultConfigPath() string {
	if p := os.Getenv("BILIDL_CONFIG"); p != "" {
		return p
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Dir(exe)
		// Keep the portable layout when the program folder is writable (the
		// normal case). Under Program Files / read-only media, fall back to the
		// per-user config directory instead of failing on every save.
		if dirWritable(dir) {
			return portableConfigPath(exe)
		}
		if p := userConfigPath(); p != "" {
			return p
		}
		return portableConfigPath(exe)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return filepath.Join(wd, "config.json")
	}
	if p := userConfigPath(); p != "" {
		return p
	}
	return "config.json"
}

func writeConfigFile(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(p, b, 0o600)
}

func loadConfig(p string) (*Config, error) {
	cfg := &Config{Cookies: map[string]string{}}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("配置文件格式错误 %s: %w", p, err)
	}
	normalizeConfig(cfg)
	return cfg, nil
}

func (c *Client) saveConfig() error {
	if c == nil || c.cfgPath == "" || c.noPersist {
		return nil
	}
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.Lock()
	if c.override {
		// One-off --cookie overrides must never overwrite saved accounts.
		c.mu.Unlock()
		return nil
	}
	idx := c.activeIndexLocked()
	if idx >= 0 {
		c.accounts[idx].Cookies = cloneCookies(c.cookies)
		c.accounts[idx].RefreshToken = c.refreshToken
		if c.accounts[idx].SavedAt == "" {
			c.accounts[idx].SavedAt = time.Now().Format(time.RFC3339)
		}
	}
	cfg := &Config{
		Accounts:      cloneAccounts(c.accounts),
		ActiveAccount: c.activeAccount,
		Cookies:       map[string]string{},
	}
	if idx >= 0 {
		a := c.accounts[idx]
		cfg.Cookies = cloneCookies(a.Cookies)
		cfg.RefreshToken = a.RefreshToken
		cfg.SavedAt = a.SavedAt
	}
	c.mu.Unlock()
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeConfigFile(c.cfgPath, b)
}

func newClient(ctx context.Context, f *GlobalFlags) (*Client, error) {
	cfgPath := f.ConfigPath
	if cfgPath == "" {
		cfgPath = defaultConfigPath()
	}
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return nil, err
	}
	settingsPath := settings.PathForConfig(cfgPath)
	st, err := settings.Load(settingsPath)
	if err != nil {
		return nil, err
	}

	ua := f.UserAgent
	if ua == "" {
		ua = strings.TrimSpace(st.Network.UserAgent)
	}
	if ua == "" {
		ua = defaultUA
	}
	proxyURL := strings.TrimSpace(f.Proxy)
	if proxyURL == "" {
		proxyURL = strings.TrimSpace(st.Network.Proxy)
	}
	ffmpeg := f.FFmpeg
	if ffmpeg == "" {
		ffmpeg = strings.TrimSpace(st.Advanced.FFmpeg)
	}

	connectTimeout := time.Duration(st.Network.ConnectTimeoutSec) * time.Second
	if connectTimeout <= 0 {
		connectTimeout = 15 * time.Second
	}
	readTimeout := time.Duration(st.Network.ReadTimeoutSec) * time.Second
	if readTimeout <= 0 {
		readTimeout = 45 * time.Second
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   connectTimeout,
		ResponseHeaderTimeout: readTimeout,
		ForceAttemptHTTP2:     true,
	}
	if proxyURL != "" {
		pu, err := url.Parse(proxyURL)
		if err != nil || pu.Scheme == "" || pu.Host == "" {
			return nil, fmt.Errorf("代理地址无效: %q（示例: http://127.0.0.1:7890）", proxyURL)
		}
		tr.Proxy = http.ProxyURL(pu)
	}

	c := &Client{
		cookies:       make(map[string]string),
		accounts:      cloneAccounts(cfg.Accounts),
		activeAccount: cfg.ActiveAccount,
		cfgPath:       cfgPath,
		settingsPath:  settingsPath,
		settings:      st,
		ua:            ua,
		proxy:         proxyURL,
		ffmpeg:        ffmpeg,
		http:          &http.Client{Transport: tr},
	}
	if idx := c.activeIndexLocked(); idx >= 0 {
		c.cookies = cloneCookies(c.accounts[idx].Cookies)
		c.refreshToken = c.accounts[idx].RefreshToken
	} else {
		for k, v := range cfg.Cookies {
			c.cookies[k] = v
		}
		c.refreshToken = cfg.RefreshToken
	}

	// Optional one-off cookie overrides. When provided, replace stored cookies entirely
	// so an old account's login cookies never mix with the supplied cookies.
	if f.Cookie != "" || f.CookieFile != "" {
		c.cookies = map[string]string{}
		c.refreshToken = ""
		c.activeAccount = ""
		c.override = true
	}
	if f.Cookie != "" {
		m, err := parseCookies(f.Cookie)
		if err != nil {
			return nil, fmt.Errorf("解析 --cookie 失败: %w", err)
		}
		for k, v := range m {
			c.cookies[k] = v
		}
	}
	if f.CookieFile != "" {
		b, err := os.ReadFile(f.CookieFile)
		if err != nil {
			return nil, fmt.Errorf("读取 --cookie-file 失败: %w", err)
		}
		m, err := parseCookies(string(b))
		if err != nil {
			return nil, fmt.Errorf("解析 --cookie-file 失败: %w", err)
		}
		for k, v := range m {
			c.cookies[k] = v
		}
	}

	// Anonymous device fingerprint cookies, harmless and useful for API access.
	_ = c.ensureDeviceCookies(ctx)
	return c, nil
}

func (c *Client) cookieHeader() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	keys := make([]string, 0, len(c.cookies))
	for k := range c.cookies {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+c.cookies[k])
	}
	return strings.Join(parts, "; ")
}

// cookieHeaderFor only attaches Bilibili cookies to bilibili.com API hosts.
// Third-party mirrors, CDNs and arbitrary hosts must never receive them.
func (c *Client) cookieHeaderFor(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "bilibili.com" && !strings.HasSuffix(host, ".bilibili.com") {
		return ""
	}
	return c.cookieHeader()
}

func (c *Client) getCookie(k string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cookies[k]
}

func (c *Client) hasLoginCookie() bool {
	return c.getCookie("SESSDATA") != "" && c.getCookie("bili_jct") != ""
}

// CloneForTask creates a task-local client with an independent cookie/account
// snapshot. Concurrent downloads therefore never rotate or overwrite each
// other's active account; account switches stay local to the task.
func (c *Client) CloneForTask() *Client {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	uses := make(map[string]int, len(c.accountUses))
	for k, v := range c.accountUses {
		uses[k] = v
	}
	return &Client{
		cookies:       cloneCookies(c.cookies),
		accounts:      cloneAccounts(c.accounts),
		activeAccount: c.activeAccount,
		refreshToken:  c.refreshToken,
		override:      c.override,
		noPersist:     true,
		cfgPath:       c.cfgPath,
		settingsPath:  c.settingsPath,
		settings:      c.settings,
		ua:            c.ua,
		proxy:         c.proxy,
		ffmpeg:        c.ffmpeg,
		http:          c.http,
		speedLimitKB:  c.speedLimitKB,
		segments:      c.segments,
		accountUses:   uses,
	}
}

func (c *Client) snapshotCookies() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]string, len(c.cookies))
	for k, v := range c.cookies {
		out[k] = v
	}
	return out
}

func (c *Client) setCookies(m map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range m {
		c.cookies[k] = v
	}
}

func (c *Client) updateCookiesFromResponse(resp *http.Response) bool {
	changed := false
	for _, ck := range resp.Cookies() {
		if ck.Name == "" {
			continue
		}
		c.mu.Lock()
		c.cookies[ck.Name] = ck.Value
		c.mu.Unlock()
		changed = true
	}
	return changed
}

func (c *Client) ensureDeviceCookies(ctx context.Context) error {
	if c.getCookie("buvid3") != "" {
		return nil
	}
	c.deviceMu.Lock()
	defer c.deviceMu.Unlock()
	if c.deviceTried || c.getCookie("buvid3") != "" {
		return nil
	}
	c.deviceTried = true
	body, _, err := c.doRequest(ctx, "GET", "https://api.bilibili.com/x/frontend/finger/spi", nil, apiOpts{WBI: false, Timeout: 15 * time.Second}, nil)
	if err != nil {
		return err
	}
	var r struct {
		Code int `json:"code"`
		Data struct {
			B3 string `json:"b_3"`
			B4 string `json:"b_4"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &r) == nil && r.Code == 0 {
		m := map[string]string{}
		if r.Data.B3 != "" {
			m["buvid3"] = r.Data.B3
		}
		if r.Data.B4 != "" {
			m["buvid4"] = r.Data.B4
		}
		if _, ok := m["b_nut"]; !ok {
			m["b_nut"] = strconv.FormatInt(time.Now().Unix(), 10)
		}
		c.setCookies(m)
	}
	return nil
}

func (c *Client) waitRequestInterval(ctx context.Context) error {
	minMS := c.settings.Network.RequestIntervalMinMS
	maxMS := c.settings.Network.RequestIntervalMaxMS
	if maxMS < minMS {
		maxMS = minMS
	}
	if maxMS <= 0 {
		return nil
	}
	interval := time.Duration(minMS) * time.Millisecond
	if maxMS > minMS {
		interval += time.Duration(rand.Int63n(int64(maxMS-minMS)+1)) * time.Millisecond
	}
	if interval <= 0 {
		return nil
	}
	c.paceMu.Lock()
	now := time.Now()
	slot := now
	if !c.lastRequest.IsZero() && c.lastRequest.After(now) {
		slot = c.lastRequest
	}
	wait := slot.Add(interval).Sub(now)
	c.lastRequest = slot.Add(interval)
	c.paceMu.Unlock()
	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// retryWait returns the delay before retry number attempt (1-based).
func (c *Client) retryWait(attempt int) time.Duration {
	maxWait := time.Duration(c.settings.Network.RetryMaxWaitSec) * time.Second
	if maxWait <= 0 {
		maxWait = 10 * time.Second
	}
	var wait time.Duration
	if strings.EqualFold(c.settings.Network.RetryBackoff, "fixed") {
		wait = time.Second
	} else {
		wait = time.Second << min(attempt-1, 5)
	}
	if wait > maxWait {
		wait = maxWait
	}
	if wait <= 0 {
		wait = time.Second
	}
	return wait
}

func (c *Client) doRequest(ctx context.Context, method, rawURL string, form url.Values, opts apiOpts, extraHeaders map[string]string) ([]byte, http.Header, error) {
	if err := c.waitRequestInterval(ctx); err != nil {
		return nil, nil, err
	}
	timeout := opts.Timeout
	if timeout == 0 {
		if sec := c.settings.Network.ReadTimeoutSec; sec > 0 {
			timeout = time.Duration(sec) * time.Second
		} else {
			timeout = 30 * time.Second
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	referer := opts.Referer
	if referer == "" {
		referer = "https://www.bilibili.com/"
	}
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", "https://www.bilibili.com")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if ck := c.cookieHeaderFor(rawURL); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, fmt.Errorf("请求超时: %s", sanitizeURL(rawURL))
		}
		return nil, nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()
	c.updateCookiesFromResponse(resp)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.Header, fmt.Errorf("HTTP %d: %s", resp.StatusCode, sanitizeURL(rawURL))
	}
	return body, resp.Header, nil
}

func sanitizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery = ""
	return u.String()
}

// apiGetJSON calls a Bilibili JSON API and decodes it into out, checking top-level code.
func (c *Client) apiGetJSON(ctx context.Context, rawURL string, params map[string]string, opts apiOpts, out any) error {
	body, err := c.apiGetRaw(ctx, rawURL, params, opts)
	if err != nil {
		return err
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("解析响应 JSON 失败: %w", err)
	}
	if env.Code != 0 {
		msg := nonEmpty(env.Message, env.Msg, "未知错误")
		return &APIError{Code: env.Code, Message: msg, URL: sanitizeURL(rawURL)}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("解析响应 JSON 失败: %w", err)
		}
	}
	return nil
}

func (c *Client) apiGetRaw(ctx context.Context, rawURL string, params map[string]string, opts apiOpts) ([]byte, error) {
	query := ""
	if opts.WBI {
		if err := c.ensureWbi(ctx); err != nil {
			return nil, fmt.Errorf("获取 WBI 签名密钥失败: %w", err)
		}
		c.wbiMu.Lock()
		imgKey, subKey := c.imgKey, c.subKey
		c.wbiMu.Unlock()
		query = encWBI(params, imgKey, subKey)
	} else if len(params) > 0 {
		keys := make([]string, 0, len(params))
		for k := range params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, encodeURIComponent(k)+"="+encodeURIComponent(params[k]))
		}
		query = strings.Join(parts, "&")
	}
	u := rawURL
	if query != "" {
		if strings.Contains(u, "?") {
			u += "&" + query
		} else {
			u += "?" + query
		}
	}
	body, _, err := c.doRequest(ctx, "GET", u, nil, opts, nil)
	return body, err
}

func (c *Client) apiPostForm(ctx context.Context, rawURL string, form url.Values, opts apiOpts) ([]byte, error) {
	body, _, err := c.doRequest(ctx, "POST", rawURL, form, opts, map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
	})
	return body, err
}

func (c *Client) ensureWbi(ctx context.Context) error {
	c.wbiMu.Lock()
	if c.imgKey != "" && c.subKey != "" && time.Since(c.wbiAt) < time.Hour {
		c.wbiMu.Unlock()
		return nil
	}
	c.wbiMu.Unlock()

	body, _, err := c.doRequest(ctx, "GET", apiBase+"/x/web-interface/nav", nil, apiOpts{Timeout: 20 * time.Second}, nil)
	if err != nil {
		return err
	}
	var nav NavResp
	if err := json.Unmarshal(body, &nav); err != nil {
		return fmt.Errorf("解析 nav 响应失败: %w", err)
	}
	imgKey := wbiKeyFromURL(nav.Data.WbiImg.ImgURL)
	subKey := wbiKeyFromURL(nav.Data.WbiImg.SubURL)
	if imgKey == "" || subKey == "" {
		return fmt.Errorf("nav 响应未包含 WBI 密钥")
	}
	c.wbiMu.Lock()
	c.imgKey, c.subKey, c.wbiAt = imgKey, subKey, time.Now()
	c.wbiMu.Unlock()
	return nil
}

func wbiKeyFromURL(u string) string {
	if u == "" {
		return ""
	}
	base := path.Base(strings.Split(u, "?")[0])
	return strings.TrimSuffix(base, path.Ext(base))
}

func wbiMixinKey(imgKey, subKey string) string {
	raw := imgKey + subKey
	var sb strings.Builder
	for _, idx := range wbiMixinKeyEncTab {
		if idx >= 0 && idx < len(raw) {
			sb.WriteByte(raw[idx])
		}
	}
	s := sb.String()
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

// encWBI returns the URL query string with wts and w_rid appended.
func encWBI(params map[string]string, imgKey, subKey string) string {
	mixin := wbiMixinKey(imgKey, subKey)
	filtered := make(map[string]string, len(params)+1)
	for k, v := range params {
		if k == "w_rid" {
			continue
		}
		filtered[k] = strings.Map(func(r rune) rune {
			if strings.ContainsRune("!'()*", r) {
				return -1
			}
			return r
		}, v)
	}
	filtered["wts"] = strconv.FormatInt(time.Now().Unix(), 10)
	keys := make([]string, 0, len(filtered))
	for k := range filtered {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, encodeURIComponent(k)+"="+encodeURIComponent(filtered[k]))
	}
	query := strings.Join(parts, "&")
	sum := md5.Sum([]byte(query + mixin))
	return query + "&w_rid=" + hex.EncodeToString(sum[:])
}

// encodeURIComponent mimics JS encodeURIComponent: space -> %20, uppercase hex.
func encodeURIComponent(s string) string {
	e := url.QueryEscape(s)
	e = strings.ReplaceAll(e, "+", "%20")
	e = strings.ReplaceAll(e, "%7E", "~")
	return e
}

func (c *Client) getNav(ctx context.Context) (*NavResp, error) {
	body, _, err := c.doRequest(ctx, "GET", apiBase+"/x/web-interface/nav", nil, apiOpts{Timeout: 20 * time.Second}, nil)
	if err != nil {
		return nil, err
	}
	var nav NavResp
	if err := json.Unmarshal(body, &nav); err != nil {
		return nil, fmt.Errorf("解析 nav 响应失败: %w", err)
	}
	return &nav, nil
}

func (c *Client) getInfoByRoom(ctx context.Context, roomID int64) (string, string, int, error) {
	var resp LiveInfoByRoomResp
	err := c.apiGetJSON(ctx, "https://api.live.bilibili.com/xlive/web-room/v1/index/getInfoByRoom",
		map[string]string{"room_id": strconv.FormatInt(roomID, 10)},
		apiOpts{Referer: fmt.Sprintf("https://live.bilibili.com/%d", roomID)}, &resp)
	if err != nil {
		return "", "", 0, err
	}
	return resp.Data.AnchorInfo.BaseInfo.Uname, resp.Data.RoomInfo.Title, resp.Data.RoomInfo.LiveStatus, nil
}

func itoa(n int) string { return strconv.Itoa(n) }

func truncRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
