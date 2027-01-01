// Package mobile is the gomobile binding layer for the bilidl Android app.
// Every exported function accepts and returns JSON strings so the Kotlin side
// stays thin and the Go core remains the single source of truth.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/core"
)

const mobileVersion = "0.0.10"

func init() {
	// FFmpeg's OpenSSL backend uses the system CA directory on Android. Point
	// OpenSSL at the platform trust store so HTTPS live streams verify cleanly.
	if runtime.GOOS == "android" {
		if os.Getenv("SSL_CERT_DIR") == "" {
			_ = os.Setenv("SSL_CERT_DIR", "/system/etc/security/cacerts")
		}
	}
}

// Version returns the app/core version.
func Version() string { return mobileVersion }

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"ok":false,"error":"JSON 编码失败"}`
	}
	return string(b)
}

func fail(err error) string {
	return mustJSON(map[string]any{"ok": false, "error": err.Error()})
}

func failMsg(msg string) string {
	return mustJSON(map[string]any{"ok": false, "error": msg})
}

func newClient(ctx context.Context, configPath, ffmpegPath string) (*core.Client, error) {
	if strings.TrimSpace(configPath) == "" {
		return nil, errors.New("缺少配置文件路径")
	}
	if strings.TrimSpace(ffmpegPath) == "" {
		ffmpegPath = "ffmpeg"
	}
	return core.NewClientForMobile(ctx, configPath, ffmpegPath)
}

func statusPayload(ctx context.Context, cl *core.Client) map[string]any {
	out := map[string]any{"ok": true, "logged_in": false}
	nav, err := core.FetchNav(ctx, cl)
	if err != nil {
		out["nav_error"] = err.Error()
	} else if nav != nil && nav.Data.IsLogin {
		core.SyncProfileFromNav(cl, nav)
		d := nav.Data
		level := d.LevelInfo.CurrentLevel
		if level <= 0 {
			level = d.Level
		}
		vip := "普通用户"
		if d.VipStatus > 0 || d.VipType > 0 {
			vip = "大会员"
			if d.VipLabel.Text != "" && d.VipLabel.Text != "大会员" {
				vip += "（" + d.VipLabel.Text + "）"
			}
		}
		out["logged_in"] = true
		out["uname"] = d.Uname
		out["mid"] = d.Mid
		out["level"] = level
		out["vip"] = vip
		out["face"] = d.Face
		out["summary"] = fmt.Sprintf("%s（UID %d，Lv%d，%s）", d.Uname, d.Mid, level, vip)
	}
	if ff, err := findFFmpegForStatus(cl); err == nil {
		out["ffmpeg_ok"] = true
		out["ffmpeg_version"] = ff
	} else {
		out["ffmpeg_ok"] = false
	}
	accountList := make([]map[string]any, 0)
	for _, a := range cl.ListAccounts() {
		accountList = append(accountList, map[string]any{
			"id": a.ID, "name": a.Name, "label": a.Label, "active": a.Active,
			"logged_in": a.LoggedIn, "has_refresh": a.HasRefresh, "saved_at": a.SavedAt,
		})
	}
	activeID, activeLabel := cl.ActiveAccountIdentity()
	out["accounts"] = accountList
	out["active_account"] = activeID
	out["active_label"] = activeLabel
	return out
}

// findFFmpegForStatus probes the configured ffmpeg and returns its version.
func findFFmpegForStatus(cl *core.Client) (string, error) {
	// Use a dedicated helper in core; see core/mobile_bridge.go.
	return core.FFmpegVersionForMobile(cl)
}

// Status reports login state, user profile and ffmpeg availability.
func Status(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	out["version"] = mobileVersion
	if ff, err := core.FFmpegVersionForMobile(cl); err == nil {
		out["ffmpeg_path"] = ff
	}
	return mustJSON(out)
}

// ImportCookie validates raw cookie text (Cookie header / JSON / Netscape cookies.txt) and saves it.
func ImportCookie(configPath, ffmpegPath, raw string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if strings.TrimSpace(raw) == "" {
		return failMsg("Cookie 内容为空")
	}
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	if err := core.ImportCookieString(ctx, cl, raw); err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	return mustJSON(out)
}

// Logout clears saved login cookies.
func Logout(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	if err := core.Logout(cl); err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	out["message"] = "已退出登录"
	return mustJSON(out)
}

// ListAccounts returns cookie-free metadata for every saved account.
func ListAccounts(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	raw, err := cl.AccountsJSON()
	if err != nil {
		return fail(err)
	}
	return raw
}

// UseAccount switches the active account by UID, 1-based index, or exact name.
func UseAccount(configPath, ffmpegPath, ref string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	info, err := cl.UseAccountRef(ref)
	if err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	out["message"] = "已切换到 " + info.Label
	return mustJSON(out)
}

// RemoveAccount deletes an account from the local account pool.
func RemoveAccount(configPath, ffmpegPath, ref string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	removed, next, err := cl.RemoveAccountRef(ref)
	if err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	msg := "已删除账号：" + removed
	if next != "" {
		msg += "；当前账号：" + next
	}
	out["message"] = msg
	return mustJSON(out)
}

// LogoutAll clears every saved account and refresh token.
func LogoutAll(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	if _, _, err := cl.LogoutActive(true); err != nil {
		return fail(err)
	}
	out := statusPayload(ctx, cl)
	out["message"] = "已清除全部账号"
	return mustJSON(out)
}

// RefreshCookie refreshes the web cookie using the saved refresh token.
func RefreshCookie(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	if err := core.RefreshCookie(ctx, cl); err != nil {
		return fail(err)
	}
	return mustJSON(statusPayload(ctx, cl))
}

// QRStart generates a login QR code URL and polling key.
func QRStart(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	u, key, err := core.QRCodeGenerate(ctx, cl)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "url": u, "key": key, "expires_in": 180})
}

// QRPoll polls the QR login state once; on success cookies are saved.
func QRPoll(configPath, ffmpegPath, key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	st, msg, err := core.QRCodePoll(ctx, cl, key)
	if err != nil {
		return fail(err)
	}
	out := map[string]any{"ok": true, "status": st, "message": msg, "logged_in": st == 0}
	if st == 0 {
		stOut := statusPayload(ctx, cl)
		for k, v := range stOut {
			if k != "ok" {
				out[k] = v
			}
		}
	}
	return mustJSON(out)
}

// SMSCaptcha requests a Geetest challenge for SMS login.
func SMSCaptcha(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	cap, err := core.NewLoginCaptcha(ctx, cl)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{
		"ok":        true,
		"type":      cap.Type,
		"token":     cap.Token,
		"gt":        cap.GT,
		"challenge": cap.Challenge,
	})
}

// SMSSend sends an SMS login code after Geetest validation.
func SMSSend(configPath, ffmpegPath, phone, cidStr, token, challenge, validate, seccode string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cid, err := strconv.Atoi(strings.TrimSpace(cidStr))
	if err != nil || cid <= 0 {
		return failMsg("国家/地区代码无效")
	}
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return failMsg("请输入手机号")
	}
	if strings.TrimSpace(validate) == "" || strings.TrimSpace(seccode) == "" {
		return failMsg("人机验证未完成，请重试")
	}
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	key, err := core.SendSMSCode(ctx, cl, cid, phone, token, challenge, validate, seccode)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "captcha_key": key, "message": "验证码已发送，请注意查收"})
}

// SMSVerify verifies the SMS code and saves login cookies.
func SMSVerify(configPath, ffmpegPath, phone, cidStr, code, captchaKey string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cid, err := strconv.Atoi(strings.TrimSpace(cidStr))
	if err != nil || cid <= 0 {
		return failMsg("国家/地区代码无效")
	}
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	nav, err := core.VerifySMSLogin(ctx, cl, cid, strings.TrimSpace(phone), strings.TrimSpace(code), captchaKey)
	if err != nil {
		return fail(err)
	}
	out := map[string]any{"ok": true}
	if nav != nil && nav.Data.IsLogin {
		out["uname"] = nav.Data.Uname
		out["mid"] = nav.Data.Mid
	}
	stOut := statusPayload(ctx, cl)
	for k, v := range stOut {
		if k != "ok" {
			out[k] = v
		}
	}
	out["message"] = "登录成功"
	return mustJSON(out)
}

type pageInfo struct {
	Index     int    `json:"index"`
	Label     string `json:"label"`
	PartTitle string `json:"part_title"`
	Title     string `json:"title"`
	Duration  string `json:"duration,omitempty"`
	BVID      string `json:"bvid,omitempty"`
	URL       string `json:"url,omitempty"`
}

func taskBVID(t *core.Task) string {
	if t == nil || t.Meta == nil {
		return ""
	}
	if v, ok := t.Meta["bvid"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func taskPageURL(t *core.Task) string {
	if t == nil {
		return ""
	}
	u := strings.TrimSpace(t.PageURL)
	if u != "" {
		return u
	}
	if bv := taskBVID(t); bv != "" {
		return "https://www.bilibili.com/video/" + bv
	}
	return ""
}

// Probe resolves a target and returns metadata plus qualities actually available
// for the selected page (so the UI never shows qualities the video doesn't have).
func Probe(configPath, ffmpegPath, input string, taskIndex int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	input = strings.TrimSpace(input)
	if input == "" {
		return failMsg("请输入视频链接、BV号/av号、番剧或课程链接")
	}
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	var all *core.Resolved
	if err := core.RunWithAccountFailover(ctx, cl, func() error {
		var e error
		all, e = core.ResolveTarget(ctx, cl, input, core.ResolveOptions{All: true})
		return e
	}); err != nil {
		return fail(err)
	}
	if len(all.Tasks) == 0 {
		return failMsg("没有找到可下载的内容")
	}
	defaultIdx := 0
	var pref *core.Resolved
	if err := core.RunWithAccountFailover(ctx, cl, func() error {
		var e error
		pref, e = core.ResolveTarget(ctx, cl, input, core.ResolveOptions{})
		return e
	}); err == nil && pref != nil && len(pref.Tasks) > 0 {
		want := pref.Tasks[0].PageURL
		for i, t := range all.Tasks {
			if t.PageURL == want {
				defaultIdx = i
				break
			}
		}
	}
	if taskIndex < 0 {
		taskIndex = defaultIdx
	}
	if taskIndex >= len(all.Tasks) {
		return failMsg("所选分P不存在")
	}
	task := all.Tasks[taskIndex]
	pages := make([]pageInfo, 0, len(all.Tasks))
	for i, t := range all.Tasks {
		title := t.GroupTitle
		if all.Kind == "up" || all.Kind == "fav" {
			if t.Label != "" {
				title = t.GroupTitle + "  ·  " + t.Label
			}
		} else if t.Label != "" && t.PartTitle != "" && t.PartTitle != t.GroupTitle {
			title = t.Label + " · " + t.PartTitle
		} else if t.Label != "" {
			title = t.Label + " · " + t.GroupTitle
		}
		dur := ""
		if t.Meta != nil {
			if v, ok := t.Meta["duration"]; ok {
				dur = fmt.Sprintf("%v", v)
			}
		}
		pages = append(pages, pageInfo{
			Index: i, Label: t.Label, PartTitle: t.PartTitle, Title: title, Duration: dur,
			BVID: taskBVID(t), URL: taskPageURL(t),
		})
	}
	out := map[string]any{
		"ok":          true,
		"kind":        all.Kind,
		"title":       all.Title,
		"owner":       all.Owner,
		"cover":       all.Cover,
		"desc":        all.Desc,
		"pages":       pages,
		"task_index":  taskIndex,
		"is_live":     task.Kind == "live",
		"total_pages": len(all.Tasks),
		"bvid":        taskBVID(task),
		"page_url":    taskPageURL(task),
	}
	if task.Live != nil {
		out["live_room_id"] = task.Live.RoomID
		out["live_anchor"] = task.Live.Anchor
		out["live_title"] = task.Live.Title
	}
	if task.Kind == "live" {
		out["is_live"] = true
		out["supported"] = false
		if task.Live != nil && task.Live.Status == 0 {
			out["qualities"] = []any{}
			out["notice"] = "主播当前未开播，开播后再点解析即可录制直播"
			return mustJSON(out)
		}
		if task.Live == nil {
			out["qualities"] = []any{}
			out["notice"] = "直播信息为空，无法录制"
			return mustJSON(out)
		}
		var liveQualities []core.QualityInfo
		lqErr := core.RunWithAccountFailover(ctx, cl, func() error {
			var e error
			liveQualities, e = core.LiveQualitiesForMobile(ctx, cl, task.Live)
			return e
		})
		if lqErr != nil {
			out["qualities"] = []any{}
			out["notice"] = "读取直播流失败：" + lqErr.Error()
			return mustJSON(out)
		}
		notices := []string{
			"直播将实时录制，清晰度按当前账号实际可用直播流显示；不限时长时会一直录制，点「取消」可结束并保存已录制部分",
		}
		out["qualities"] = liveQualities
		out["recommended_qn"] = liveQualities[0].QN
		out["notices"] = notices
		out["supported"] = true
		out["is_drm"] = false
		out["is_preview"] = false
		out["duration_ms"] = 0
		return mustJSON(out)
	}
	if task.Fetch == nil {
		return failMsg("当前内容类型暂不支持解析播放信息")
	}
	var play *core.PlayData
	if err := core.RunWithAccountFailover(ctx, cl, func() error {
		var e error
		play, e = task.Fetch(ctx)
		return e
	}); err != nil {
		return fail(err)
	}
	qualities := core.BuildQualities(play)
	notices := []string{}
	if play.IsDRM {
		notices = append(notices, "该内容受 DRM 保护，无法下载加密流")
		out["supported"] = false
	} else {
		out["supported"] = true
	}
	if play.IsPreview != 0 {
		notices = append(notices, "当前账号仅能获取试看片段（可能需要大会员或购买）")
	}
	if len(qualities) == 0 && !play.IsDRM {
		notices = append(notices, "该视频没有可用的 DASH 清晰度列表，将按接口默认画质下载")
	}
	rec := 0
	if len(qualities) > 0 {
		rec = qualities[0].QN
	}
	out["qualities"] = qualities
	out["recommended_qn"] = rec
	out["is_drm"] = play.IsDRM
	out["is_preview"] = play.IsPreview
	out["duration_ms"] = play.Timelength
	out["notices"] = notices
	return mustJSON(out)
}

// ---------- Download job manager ----------

type downloadRequest struct {
	Input       string `json:"input"`
	TaskIndex   int    `json:"task_index"`
	TaskIndices []int  `json:"task_indices"`
	OutputDir   string `json:"output_dir"`
	LogDir      string `json:"log_dir"`
	DurationSec int    `json:"duration_sec"`
	IsLive      bool   `json:"is_live"`

	All               *bool   `json:"all"`
	IncludeExtras     *bool   `json:"include_extras"`
	AudioOnly         *bool   `json:"audio_only"`
	Quality           *string `json:"quality"`
	Codec             *string `json:"codec"`
	Audio             *string `json:"audio"`
	Container         *string `json:"container"`
	AudioFormat       *string `json:"audio_format"`
	Subtitle          *bool   `json:"subtitle"`
	SubLang           *string `json:"sub_lang"`
	EmbedSubtitle     *bool   `json:"embed_subtitle"`
	Cover             *bool   `json:"cover"`
	Danmaku           *bool   `json:"danmaku"`
	DanmakuFormat     *string `json:"danmaku_format"`
	SaveInfo          *bool   `json:"save_info"`
	Jobs              *int    `json:"jobs"`
	Retries           *int    `json:"retries"`
	Conflict          *string `json:"conflict"`
	Overwrite         *bool   `json:"overwrite"`
	KeepTemp          *bool   `json:"keep_temp"`
	Template          *string `json:"template"`
	FolderMode        *string `json:"folder_mode"`
	Dedupe            *bool   `json:"dedupe"`
	DeferDedupe       *bool   `json:"defer_dedupe"`
	TempDir           *string `json:"temp_dir"`
	Segments          *int    `json:"segments"`
	SpeedLimitKB      *int    `json:"speed_limit_kb"`
	DiskWarnGB        *int    `json:"disk_warn_gb"`
	TimeoutSec        *int    `json:"timeout_sec"`
	NoQualityFallback *bool   `json:"no_quality_fallback"`
	StopOnError       *bool   `json:"stop_on_error"`
	LiveFormat        *string `json:"live_format"`
	WaitLive          *bool   `json:"wait_live"`
	SegmentMinutes    *int    `json:"segment_minutes"`
	PollIntervalSec   *int    `json:"poll_interval_sec"`
}

type pendingPublishedTask struct {
	task *core.Task
	rel  string
}

type downloadJob struct {
	mu         sync.Mutex
	id         string
	state      string // running | done | failed | cancelled
	stage      string
	label      string
	percent    int
	item       int
	total      int
	bytes      int64
	totalBytes int64
	speedBPS   int64
	elapsedMS  int64
	totalMS    int64
	errMsg     string
	output     string
	outputDir  string
	logPath    string
	logMem     strings.Builder
	started    time.Time
	cancel     context.CancelFunc

	pendingTasks  []pendingPublishedTask
	dedupeSkipped bool
	configPath    string
	ffmpegPath    string
}

var (
	jobsMu     sync.Mutex
	jobs       = map[string]*downloadJob{}
	jobCounter int
	activeJob  string
)

func (j *downloadJob) appendLog(text string) {
	if text == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.logMem.Len() > 256*1024 {
		b := j.logMem.String()
		j.logMem.Reset()
		j.logMem.WriteString(b[len(b)-128*1024:])
	}
	j.logMem.WriteString(text)
	if j.logPath != "" {
		f, err := os.OpenFile(j.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = f.WriteString(text)
			_ = f.Close()
		}
	}
}

func (j *downloadJob) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{
		"ok":             true,
		"job_id":         j.id,
		"state":          j.state,
		"stage":          j.stage,
		"label":          j.label,
		"percent":        j.percent,
		"item":           j.item,
		"total":          j.total,
		"bytes":          j.bytes,
		"total_bytes":    j.totalBytes,
		"speed_bps":      j.speedBPS,
		"elapsed_ms":     j.elapsedMS,
		"total_ms":       j.totalMS,
		"error":          j.errMsg,
		"output":         j.output,
		"output_dir":     j.outputDir,
		"log_path":       j.logPath,
		"done":           j.state != "running",
		"failed":         j.state == "failed",
		"cancelled":      j.state == "cancelled",
		"dedupe_skipped": j.dedupeSkipped,
	}
}

// taskPartSpec converts zero-based task indices into the core -p syntax,
// e.g. [0 2 3 4 7] -> "1,3-5,8". Indices are sorted, deduplicated and
// compressed into ranges so the mobile multi-select list works with the
// same selection parser as the CLI and desktop GUI.
func taskPartSpec(indices []int) string {
	seen := map[int]bool{}
	nums := make([]int, 0, len(indices))
	for _, idx := range indices {
		if idx < 0 || seen[idx] {
			continue
		}
		seen[idx] = true
		nums = append(nums, idx+1)
	}
	sort.Ints(nums)
	var parts []string
	for i := 0; i < len(nums); {
		j := i
		for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(nums[i]))
		} else {
			parts = append(parts, strconv.Itoa(nums[i])+"-"+strconv.Itoa(nums[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

func applyDownloadRequest(opts *core.DownloadOptions, req downloadRequest) {
	if req.All != nil {
		opts.All = *req.All
	}
	if req.IncludeExtras != nil {
		opts.IncludeExtras = *req.IncludeExtras
	}
	if req.AudioOnly != nil {
		opts.AudioOnly = *req.AudioOnly
	}
	if req.Quality != nil {
		opts.Quality = strings.TrimSpace(*req.Quality)
	}
	if req.Codec != nil {
		opts.Codec = strings.TrimSpace(*req.Codec)
	}
	if req.Audio != nil {
		opts.Audio = strings.TrimSpace(*req.Audio)
	}
	if req.Container != nil {
		opts.Container = strings.TrimSpace(*req.Container)
	}
	if req.AudioFormat != nil {
		opts.AudioFormat = strings.TrimSpace(*req.AudioFormat)
	}
	if req.Subtitle != nil {
		opts.Subtitle = *req.Subtitle
	}
	if req.SubLang != nil {
		opts.SubLang = strings.TrimSpace(*req.SubLang)
	}
	if req.EmbedSubtitle != nil {
		opts.EmbedSubtitle = *req.EmbedSubtitle
	}
	if req.Cover != nil {
		opts.Cover = *req.Cover
	}
	if req.Danmaku != nil {
		opts.Danmaku = *req.Danmaku
	}
	if req.DanmakuFormat != nil {
		opts.DanmakuFormat = strings.TrimSpace(*req.DanmakuFormat)
	}
	if req.SaveInfo != nil {
		opts.SaveInfo = *req.SaveInfo
	}
	if req.Jobs != nil {
		opts.Jobs = *req.Jobs
	}
	if req.Retries != nil {
		opts.Retries = *req.Retries
	}
	if req.Conflict != nil {
		opts.Conflict = strings.ToLower(strings.TrimSpace(*req.Conflict))
	}
	if req.Overwrite != nil {
		opts.Overwrite = *req.Overwrite
		if *req.Overwrite {
			opts.Conflict = "overwrite"
		} else if req.Conflict == nil {
			opts.Conflict = "skip"
		}
	}
	if req.KeepTemp != nil {
		opts.KeepTemp = *req.KeepTemp
	}
	if req.Template != nil {
		opts.Template = *req.Template
	}
	if req.FolderMode != nil {
		opts.FolderMode = strings.TrimSpace(*req.FolderMode)
	}
	if req.Dedupe != nil {
		opts.Dedupe = *req.Dedupe
	}
	if req.DeferDedupe != nil {
		opts.DeferDedupe = *req.DeferDedupe
	}
	if req.TempDir != nil {
		opts.TempDir = strings.TrimSpace(*req.TempDir)
	}
	if req.Segments != nil {
		opts.Segments = *req.Segments
	}
	if req.SpeedLimitKB != nil {
		opts.SpeedLimitKB = *req.SpeedLimitKB
	}
	if req.DiskWarnGB != nil {
		opts.DiskWarnGB = *req.DiskWarnGB
	}
	if req.TimeoutSec != nil {
		opts.TimeoutSec = *req.TimeoutSec
	}
	if req.NoQualityFallback != nil {
		opts.NoQualityFallback = *req.NoQualityFallback
	}
	if req.StopOnError != nil {
		opts.StopOnError = *req.StopOnError
	}
	if req.LiveFormat != nil {
		opts.LiveFormat = strings.ToLower(strings.TrimSpace(*req.LiveFormat))
		opts.LiveFormatExplicit = opts.LiveFormat != ""
	}
	if req.WaitLive != nil {
		opts.WaitLive = *req.WaitLive
		opts.WaitLiveExplicit = *req.WaitLive
	}
	if req.SegmentMinutes != nil {
		opts.SegmentMinutes = *req.SegmentMinutes
	}
	if req.PollIntervalSec != nil {
		opts.PollIntervalSec = *req.PollIntervalSec
	}
}

// StartDownload starts one background download job and returns its job_id.
// Only one job is active at a time; the UI queue keeps pending items.
func StartDownload(configPath, ffmpegPath, requestJSON string) string {
	var req downloadRequest
	if err := json.Unmarshal([]byte(requestJSON), &req); err != nil {
		return failMsg("下载参数格式错误")
	}
	req.Input = strings.TrimSpace(req.Input)
	if req.Input == "" {
		return failMsg("请输入要下载的视频链接或 BV 号")
	}
	if strings.TrimSpace(req.OutputDir) == "" {
		return failMsg("缺少下载目录")
	}

	jobsMu.Lock()
	if activeJob != "" {
		if j, ok := jobs[activeJob]; ok {
			j.mu.Lock()
			running := j.state == "running"
			j.mu.Unlock()
			if running {
				jobsMu.Unlock()
				return failMsg("已有下载任务正在进行，请等待完成或先取消")
			}
		}
	}
	jobCounter++
	id := fmt.Sprintf("job-%d-%d", time.Now().UnixMilli(), jobCounter)
	ctx, cancel := context.WithCancel(context.Background())
	j := &downloadJob{
		id: id, state: "running", stage: "resolving", label: "正在准备下载…",
		percent: 0, outputDir: req.OutputDir, started: time.Now(), cancel: cancel,
		configPath: configPath, ffmpegPath: ffmpegPath,
	}
	if dir := strings.TrimSpace(req.LogDir); dir != "" {
		if os.MkdirAll(dir, 0o700) == nil {
			j.logPath = filepath.Join(dir, id+".log")
		}
	}
	jobs[id] = j
	activeJob = id
	jobsMu.Unlock()

	go func() {
		defer cancel()
		cl, err := newClient(ctx, configPath, ffmpegPath)
		if err == nil {
			st, stErr := loadSettingsForConfig(configPath)
			if stErr != nil {
				err = stErr
			} else {
				opts := buildDownloadOptions(st, req)
				core.SetLogHook(func(text string) { j.appendLog(text) })
				defer core.SetLogHook(nil)
				core.SetProgressHook(func(eventJSON string) {
					var ev struct {
						Stage      string `json:"stage"`
						Label      string `json:"label"`
						Item       int    `json:"item"`
						Total      int    `json:"total"`
						Percent    int    `json:"percent"`
						Bytes      int64  `json:"bytes"`
						TotalBytes int64  `json:"total_bytes"`
						SpeedBPS   int64  `json:"speed_bps"`
						ElapsedMS  int64  `json:"elapsed_ms"`
						TotalMS    int64  `json:"total_ms"`
					}
					if json.Unmarshal([]byte(eventJSON), &ev) != nil {
						return
					}
					j.mu.Lock()
					if ev.Stage != "" {
						j.stage = ev.Stage
					}
					if ev.Label != "" {
						j.label = ev.Label
					}
					if ev.Item > 0 {
						j.item = ev.Item
					}
					if ev.Total > 0 {
						j.total = ev.Total
					}
					if ev.Percent >= 0 {
						j.percent = ev.Percent
					}
					if ev.Bytes > 0 {
						j.bytes = ev.Bytes
					}
					if ev.TotalBytes > 0 {
						j.totalBytes = ev.TotalBytes
					}
					if ev.SpeedBPS > 0 {
						j.speedBPS = ev.SpeedBPS
					}
					if ev.ElapsedMS > 0 {
						j.elapsedMS = ev.ElapsedMS
					}
					if ev.TotalMS > 0 {
						j.totalMS = ev.TotalMS
					}
					j.mu.Unlock()
				})
				if opts.DeferDedupe {
					var completed []core.DeferredTask
					completed, err = core.RunDownloadWithDeferredHistory(ctx, cl, []string{req.Input}, opts)
					if err == nil && len(completed) > 0 {
						pending := make([]pendingPublishedTask, 0, len(completed))
						skipped := 0
						for _, item := range completed {
							if item.Task == nil {
								continue
							}
							if item.Skipped {
								// Already recorded in history; nothing was staged and
								// there is nothing to publish.
								skipped++
								continue
							}
							rel := ""
							if item.OutputPath != "" {
								if r, relErr := filepath.Rel(req.OutputDir, item.OutputPath); relErr == nil && r != "." && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
									rel = filepath.ToSlash(r)
								}
							}
							pending = append(pending, pendingPublishedTask{task: item.Task, rel: rel})
						}
						if skipped > 0 || len(pending) > 0 {
							j.mu.Lock()
							j.pendingTasks = append(j.pendingTasks, pending...)
							j.dedupeSkipped = skipped > 0 && len(pending) == 0
							j.mu.Unlock()
						}
					}
				} else {
					err = core.RunDownload(ctx, cl, []string{req.Input}, opts)
				}
				core.SetProgressHook(nil)
				core.SetLogHook(nil)
			}
		}
		j.mu.Lock()
		if err != nil {
			if errors.Is(err, context.Canceled) {
				j.state = "cancelled"
				j.stage = "cancelled"
				j.label = "已取消"
			} else {
				j.state = "failed"
				j.stage = "error"
				j.errMsg = err.Error()
				j.label = "下载失败"
			}
		} else {
			j.state = "done"
			j.stage = "done"
			j.label = "下载完成"
			j.percent = 100
			j.output = findNewestMedia(req.OutputDir, j.started)
		}
		j.mu.Unlock()
		jobsMu.Lock()
		if activeJob == id {
			activeJob = ""
		}
		jobsMu.Unlock()
	}()
	return mustJSON(map[string]any{"ok": true, "job_id": id})
}

// PollJob returns the live snapshot of a download job.
func PollJob(jobID string) string {
	jobsMu.Lock()
	j, ok := jobs[jobID]
	jobsMu.Unlock()
	if !ok {
		return failMsg("任务不存在")
	}
	return mustJSON(j.snapshot())
}

// CancelJob cancels a running job; partial temp files are kept by the core.
func CancelJob(jobID string) string {
	jobsMu.Lock()
	j, ok := jobs[jobID]
	jobsMu.Unlock()
	if !ok {
		return failMsg("任务不存在")
	}
	j.mu.Lock()
	state := j.state
	cancel := j.cancel
	j.mu.Unlock()
	if state == "running" && cancel != nil {
		cancel()
	}
	return mustJSON(j.snapshot())
}

// CommitHistory marks tasks from a deferred-dedupe job as downloaded after the
// Android client successfully published their files to public storage.
// publishedJSON maps each task's staging-relative output path to the actual
// public absolute path; it may be empty when the host cannot verify paths.
func CommitHistory(jobID, publishedJSON string) string {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return failMsg("缺少任务 ID")
	}
	published := map[string]string{}
	if strings.TrimSpace(publishedJSON) != "" {
		if err := json.Unmarshal([]byte(publishedJSON), &published); err != nil {
			return failMsg("发布路径格式错误: " + err.Error())
		}
	}
	jobsMu.Lock()
	j, ok := jobs[jobID]
	jobsMu.Unlock()
	if !ok {
		// Jobs from a previous process are already gone; the files were
		// published, so treat the confirmation as best-effort success.
		return mustJSON(map[string]any{"ok": true, "committed": 0})
	}
	j.mu.Lock()
	tasks := append([]pendingPublishedTask(nil), j.pendingTasks...)
	cfg, ff := j.configPath, j.ffmpegPath
	j.mu.Unlock()
	if len(tasks) == 0 {
		return mustJSON(map[string]any{"ok": true, "committed": 0})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := newClient(ctx, cfg, ff)
	if err != nil {
		return failMsg("提交下载历史失败: " + err.Error())
	}
	for _, item := range tasks {
		outPath := ""
		if item.rel != "" {
			outPath = strings.TrimSpace(published[item.rel])
		}
		core.MarkPublishedTask(cl, item.task, outPath)
	}
	j.mu.Lock()
	j.pendingTasks = nil
	j.mu.Unlock()
	return mustJSON(map[string]any{"ok": true, "committed": len(tasks)})
}

// ClearHistory clears downloaded-history records used for dedupe. Files
// already saved to public storage are unaffected.
func ClearHistory(configPath, ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return failMsg("清除下载历史失败: " + err.Error())
	}
	n, err := cl.ClearHistory()
	if err != nil {
		return failMsg("清除下载历史失败: " + err.Error())
	}
	return mustJSON(map[string]any{"ok": true, "cleared": n})
}

// JobLog returns the task log text starting at byte offset. When the job is
// no longer in memory (for example after an app restart), it reads the
// persisted <logDir>/<jobID>.log file.
func validJobID(jobID string) bool {
	if jobID == "" || len(jobID) > 128 || jobID == "." || jobID == ".." {
		return false
	}
	for _, c := range jobID {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return !strings.Contains(jobID, "..")
}

func JobLog(jobID, logDir string, offset int) string {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return failMsg("缺少任务 ID")
	}
	// jobID is used as a file name below; reject path separators / ".." so a
	// tampered value cannot read arbitrary *.log files outside logDir.
	if !validJobID(jobID) {
		return failMsg("任务 ID 非法")
	}
	if offset < 0 {
		offset = 0
	}
	var data []byte
	jobsMu.Lock()
	j, ok := jobs[jobID]
	jobsMu.Unlock()
	if ok {
		j.mu.Lock()
		path := j.logPath
		mem := j.logMem.String()
		state := j.state
		j.mu.Unlock()
		if path != "" {
			if b, err := os.ReadFile(path); err == nil {
				data = b
			}
		}
		if len(data) == 0 && mem != "" {
			data = []byte(mem)
		}
		if offset > len(data) {
			offset = len(data)
		}
		return mustJSON(map[string]any{
			"ok": true, "text": string(data[offset:]), "offset": len(data),
			"done": state != "running",
		})
	}
	path := filepath.Join(strings.TrimSpace(logDir), jobID+".log")
	if logDir != "" {
		if b, err := os.ReadFile(path); err == nil {
			data = b
		}
	}
	if offset > len(data) {
		offset = len(data)
	}
	return mustJSON(map[string]any{
		"ok": true, "text": string(data[offset:]), "offset": len(data),
		"done": true,
	})
}

// ActiveJobInfo reports whether a download job is currently running.
func ActiveJobInfo() string {
	jobsMu.Lock()
	id := activeJob
	jobsMu.Unlock()
	running := false
	if id != "" {
		jobsMu.Lock()
		j := jobs[id]
		jobsMu.Unlock()
		if j != nil {
			j.mu.Lock()
			running = j.state == "running"
			j.mu.Unlock()
		}
	}
	return mustJSON(map[string]any{"ok": true, "active": running, "job_id": id})
}

// SendWebhook posts a prebuilt JSON payload to general.webhook_url using the
// configured proxy/UA. Mobile builds the payload after publishing files so its
// paths point at the final public Download/bilidl location.
func SendWebhook(configPath, ffmpegPath, payloadJSON string) string {
	if strings.TrimSpace(payloadJSON) == "" {
		return failMsg("Webhook 内容为空")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	if err := core.PostWebhookForMobile(ctx, cl, []byte(payloadJSON)); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true})
}

func findNewestMedia(dir string, since time.Time) string {
	var bestPath string
	var bestTime time.Time
	threshold := since.Add(-2 * time.Second)
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".mp4", ".mkv", ".m4a", ".flac", ".mp3", ".wav", ".aac", ".ts", ".flv", ".mov", ".webm":
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().Before(threshold) {
			return nil
		}
		if bestPath == "" || info.ModTime().After(bestTime) {
			bestPath = path
			bestTime = info.ModTime()
		}
		return nil
	})
	return bestPath
}
