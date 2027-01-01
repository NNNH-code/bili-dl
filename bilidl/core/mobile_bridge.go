package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// This file exposes a small, stable facade for non-CLI frontends (notably the
// Android gomobile binding). It reuses the exact same core logic as the CLI.

// NewClientForMobile creates a Client bound to an explicit config and ffmpeg path.
func NewClientForMobile(ctx context.Context, configPath, ffmpegPath string) (*Client, error) {
	return newClient(ctx, &GlobalFlags{ConfigPath: configPath, FFmpeg: ffmpegPath})
}

// DefaultDownloadOptions returns the CLI defaults for a download request.
func DefaultDownloadOptions() DownloadOptions { return defaultDownloadOptions() }

// DeferredTask describes a successfully downloaded task whose history entry is
// waiting for the embedding frontend to publish its output file. OutputPath is
// the staging file path chosen by the core and mirrors the relative path under
// the host's public output directory.
type DeferredTask struct {
	Task       *Task
	OutputPath string
	Skipped    bool
}

// RunDownload executes a download using the core pipeline.
// RunDownloadWithDeferredHistory is RunDownload for embedding frontends that
// confirm history marking only after publishing files to public storage.
func RunDownloadWithDeferredHistory(ctx context.Context, cl *Client, inputs []string, opts DownloadOptions) ([]DeferredTask, error) {
	opts.DeferDedupe = true
	var mu sync.Mutex
	var completed []DeferredTask
	opts.onTaskSuccess = func(t *Task, outputPath string) {
		if t == nil {
			return
		}
		mu.Lock()
		completed = append(completed, DeferredTask{Task: t, OutputPath: outputPath})
		mu.Unlock()
	}
	opts.onTaskSkipped = func(t *Task, outputPath string) {
		if t == nil {
			return
		}
		mu.Lock()
		completed = append(completed, DeferredTask{Task: t, OutputPath: outputPath, Skipped: true})
		mu.Unlock()
	}
	err := RunDownload(ctx, cl, inputs, opts)
	mu.Lock()
	out := append([]DeferredTask(nil), completed...)
	mu.Unlock()
	return out, err
}

// MarkPublishedTask records a deferred task as downloaded after the host
// published it. outPath is the public absolute path when the host can verify
// it; pass an empty string when verification is unavailable.
func MarkPublishedTask(cl *Client, task *Task, outPath string) {
	if cl == nil || task == nil {
		return
	}
	cl.markPublished(task, outPath)
}

func RunDownload(ctx context.Context, cl *Client, inputs []string, opts DownloadOptions) error {
	return runDownload(ctx, cl, inputs, opts)
}

// ImportCookieString parses raw cookie text (header / JSON / Netscape cookies.txt),
// validates it against Bilibili, and saves the login cookies.
func ImportCookieString(ctx context.Context, cl *Client, raw string) error {
	m, err := parseCookies(raw)
	if err != nil {
		return err
	}
	return importCookies(ctx, cl, m, true)
}

// Logout clears stored cookies and refresh token.
func Logout(cl *Client) error { return cmdLogout(cl, false) }

// RefreshCookie attempts the web cookie refresh flow.
func RefreshCookie(ctx context.Context, cl *Client) error { return cmdRefreshCookie(ctx, cl) }

// FetchNav returns the current login/navigation info.
func FetchNav(ctx context.Context, cl *Client) (*NavResp, error) { return cl.getNav(ctx) }

// NewLoginCaptcha requests a Geetest challenge for SMS login.
func NewLoginCaptcha(ctx context.Context, cl *Client) (*LoginCaptcha, error) {
	return requestLoginCaptcha(ctx, cl)
}

// SendSMSCode sends the login SMS using a completed Geetest validate/seccode.
func SendSMSCode(ctx context.Context, cl *Client, cid int, tel, token, challenge, validate, seccode string) (string, error) {
	return sendSMSCode(ctx, cl, cid, tel, &LoginCaptcha{Type: "geetest", Token: token, Challenge: challenge}, validate, seccode)
}

// VerifySMSLogin submits the SMS code and saves cookies on success.
func VerifySMSLogin(ctx context.Context, cl *Client, cid int, tel, code, captchaKey string) (*NavResp, error) {
	return verifySMSLogin(ctx, cl, cid, tel, code, captchaKey)
}

// QRCodeGenerate requests a login QR code URL and polling key.
func QRCodeGenerate(ctx context.Context, cl *Client) (string, string, error) {
	var gen QRGenerateResp
	if err := cl.apiGetJSON(ctx, "https://passport.bilibili.com/x/passport-login/web/qrcode/generate",
		nil, apiOpts{Referer: "https://passport.bilibili.com/", Timeout: 20 * time.Second}, &gen); err != nil {
		return "", "", err
	}
	if gen.Data.URL == "" || gen.Data.QRCodeKey == "" {
		return "", "", errors.New("扫码登录接口未返回二维码")
	}
	return gen.Data.URL, gen.Data.QRCodeKey, nil
}

// QRCodePoll performs one poll of a QR login and persists cookies once confirmed.
// Status values: 0 success, 86101 waiting, 86090 scanned, 86038 expired.
func QRCodePoll(ctx context.Context, cl *Client, qrKey string) (int, string, error) {
	cl.beginLoginSession()
	u := "https://passport.bilibili.com/x/passport-login/web/qrcode/poll?" + buildQuery(map[string]string{"qrcode_key": qrKey})
	body, _, err := cl.doRequest(ctx, "GET", u, nil, apiOpts{Referer: "https://passport.bilibili.com/", Timeout: 15 * time.Second}, nil)
	if err != nil {
		return -1, "", err
	}
	var pr QRPollResp
	if err := json.Unmarshal(body, &pr); err != nil {
		return -1, "", fmt.Errorf("解析扫码状态失败: %w", err)
	}
	if pr.Code != 0 {
		return -1, "", &APIError{Code: pr.Code, Message: nonEmpty(pr.Message, "扫码登录接口异常")}
	}
	switch pr.Data.Code {
	case 86101:
		return 86101, "等待扫码", nil
	case 86090:
		return 86090, "已扫码，请在手机上确认登录", nil
	case 86038:
		return 86038, "二维码已过期", nil
	case 0:
		if pr.Data.URL != "" {
			if pu, err := url.Parse(pr.Data.URL); err == nil {
				q := pu.Query()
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
		nav, err := cl.getNav(ctx)
		if err != nil {
			return -1, "", fmt.Errorf("扫码成功但校验登录状态失败: %w", err)
		}
		if nav == nil || !nav.Data.IsLogin {
			return -1, "", errors.New("扫码成功但未获取到有效登录态")
		}
		if _, err := cl.saveLoginAccount(nav, pr.Data.RefreshToken); err != nil {
			return -1, "", fmt.Errorf("登录成功但保存配置失败: %w", err)
		}
		return 0, userSummary(nav), nil
	default:
		return pr.Data.Code, nonEmpty(pr.Data.Message, "等待登录"), nil
	}
}

// QualityInfo describes one actually-available video quality for the probe UI.
type QualityInfo struct {
	QN        int    `json:"qn"`
	Name      string `json:"name"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	FPS       string `json:"fps,omitempty"`
	Codec     string `json:"codec,omitempty"`
	Bandwidth int64  `json:"bandwidth,omitempty"`
}

// BuildQualities lists qualities actually present in the play response, highest first.
func BuildQualities(play *PlayData) []QualityInfo {
	if play == nil {
		return nil
	}
	avail := availableQualities(play)
	out := make([]QualityInfo, 0, len(avail))
	for _, q := range avail {
		qi := QualityInfo{QN: q, Name: qualityDescription(play, q)}
		if vc, err := selectVideo(play, strconv.Itoa(q), "auto"); err == nil {
			qi.Width = vc.Stream.Width
			qi.Height = vc.Stream.Height
			qi.FPS = vc.Stream.FPS()
			qi.Codec = strings.ToUpper(vc.Codec)
			qi.Bandwidth = vc.Stream.Bandwidth
		}
		out = append(out, qi)
	}
	return out
}

// FFmpegVersionForMobile locates the configured ffmpeg and returns "path (version)".
func FFmpegVersionForMobile(cl *Client) (string, error) {
	ff, err := findFFmpeg(cl.ffmpeg)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s (%s)", ff, ffmpegVersion(ff)), nil
}

// LiveQualitiesForMobile lists the live qualities actually available to this
// client for a live room, highest first. It requests the highest tier first so
// the API reveals the account's real ceiling (for example 原画 / 蓝光 / 超清).
func LiveQualitiesForMobile(ctx context.Context, cl *Client, lt *LiveTask) ([]QualityInfo, error) {
	if lt == nil {
		return nil, errors.New("直播信息为空")
	}
	if lt.Status == 0 {
		return nil, errors.New("直播间当前未开播")
	}
	resp, err := fetchLivePlayInfo(ctx, cl, lt.RoomID, 30000)
	if err != nil {
		return nil, err
	}
	if resp.Data.PlayurlInfo == nil || resp.Data.PlayurlInfo.Playurl == nil {
		return nil, errors.New("未获取到直播流信息")
	}
	play := resp.Data.PlayurlInfo.Playurl
	urlOK := func(c LiveCodec) bool { return strings.TrimSpace(c.FullURL(true)) != "" }
	maxCurrent := 0
	for _, s := range play.Stream {
		for _, f := range s.Format {
			for _, c := range f.Codec {
				if urlOK(c) && c.CurrentQN > maxCurrent {
					maxCurrent = c.CurrentQN
				}
			}
		}
	}
	if maxCurrent == 0 {
		return nil, errors.New("直播流信息为空（可能未开播或需要登录）")
	}
	qset := map[int]bool{}
	for _, s := range play.Stream {
		for _, f := range s.Format {
			for _, c := range f.Codec {
				if !urlOK(c) {
					continue
				}
				if c.CurrentQN > 0 && c.CurrentQN <= maxCurrent {
					qset[c.CurrentQN] = true
				}
				for _, q := range c.AcceptQN {
					if q > 0 && q <= maxCurrent {
						qset[q] = true
					}
				}
			}
		}
	}
	qns := make([]int, 0, len(qset))
	for q := range qset {
		qns = append(qns, q)
	}
	for i := 0; i < len(qns); i++ {
		for j := i + 1; j < len(qns); j++ {
			if qns[j] > qns[i] {
				qns[i], qns[j] = qns[j], qns[i]
			}
		}
	}
	out := make([]QualityInfo, 0, len(qns))
	for _, q := range qns {
		codec := ""
		for _, pref := range []string{"avc", "hevc", "av1"} {
			found := false
			for _, s := range play.Stream {
				for _, f := range s.Format {
					for _, c := range f.Codec {
						if urlOK(c) && liveCodecName(c) == pref && liveHasQN(c, q) {
							found = true
							break
						}
					}
					if found {
						break
					}
				}
				if found {
					break
				}
			}
			if found {
				codec = strings.ToUpper(pref)
				break
			}
		}
		if codec == "" {
			continue
		}
		out = append(out, QualityInfo{QN: q, Name: liveQNDesc(q, play.GQnDesc), Codec: codec})
	}
	if len(out) == 0 {
		return nil, errors.New("未找到可用的直播清晰度")
	}
	return out, nil
}

// PostWebhookForMobile posts a JSON webhook payload using the client's
// configured HTTP client (honouring proxy / UA settings). The payload is built
// by the mobile frontend so it can report final public storage paths.
func PostWebhookForMobile(ctx context.Context, cl *Client, payload []byte) error {
	if cl == nil {
		return errors.New("客户端为空")
	}
	url := strings.TrimSpace(cl.settings.General.WebhookURL)
	if url == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("Webhook 请求创建失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "bili-dl")
	client := cl.http
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Webhook 发送失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Webhook 服务器返回 HTTP %d", resp.StatusCode)
	}
	return nil
}
