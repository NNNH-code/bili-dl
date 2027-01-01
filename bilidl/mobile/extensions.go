package mobile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/core"
	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

// loadSettingsForConfig reads settings.json next to the config file, merged
// onto built-in defaults.
func loadSettingsForConfig(configPath string) (settings.Settings, error) {
	return settings.Load(settings.PathForConfig(configPath))
}

// applySettingsToDownloadOptions mirrors core applyDownloadSettings so mobile
// jobs honour every settings.json default exactly like the CLI and desktop GUI.
func applySettingsToDownloadOptions(opts *core.DownloadOptions, st settings.Settings) {
	opts.All = st.Download.AllPages
	opts.Quality = st.Download.Quality
	opts.Codec = st.Download.Codec
	opts.Audio = st.Download.Audio
	opts.AudioOnly = st.Download.AudioOnly
	opts.Subtitle = st.Extras.Subtitle
	opts.EmbedSubtitle = st.Extras.EmbedSubtitle
	opts.Cover = st.Extras.Cover
	opts.Danmaku = st.Extras.Danmaku
	opts.SaveInfo = st.Extras.SaveInfo
	if strings.TrimSpace(st.Extras.SubLang) != "" && (opts.Subtitle || opts.EmbedSubtitle) {
		opts.SubLang = st.Extras.SubLang
	}
	opts.DanmakuFormat = st.Extras.DanmakuFormat
	opts.Jobs = st.Download.Jobs
	opts.Retries = st.Download.Retries
	opts.LiveFormat = st.Live.Format
	opts.WaitLive = st.Live.WaitLive
	opts.SegmentMinutes = st.Live.SegmentMinutes
	opts.PollIntervalSec = st.Live.PollIntervalSec
	opts.Template = st.Naming.Template
	opts.FolderMode = st.Naming.FolderMode
	opts.Conflict = st.Naming.Conflict
	opts.Overwrite = opts.Conflict == "overwrite"
	opts.Dedupe = st.Naming.Dedupe
	opts.TempDir = st.Naming.TempDir
	opts.Segments = st.Download.Segments
	opts.SpeedLimitKB = st.Download.SpeedLimitKB
	opts.DiskWarnGB = st.Download.DiskWarnGB
	opts.TimeoutSec = st.Download.TimeoutSec
	opts.NoQualityFallback = !st.Download.AutoQualityFallback
	opts.Container = st.Download.Container
	opts.AudioFormat = st.Download.AudioFormat
	opts.StopOnError = st.Download.StopOnError
}

// buildDownloadOptions merges settings.json defaults with a mobile task
// request and normalizes live/VOD-only fields in one place. Keeping this in the
// Go bridge ensures all clients (and older queued requests) get the same
// effective options before core validation runs.
func buildDownloadOptions(st settings.Settings, req downloadRequest) core.DownloadOptions {
	opts := core.DefaultDownloadOptions()
	applySettingsToDownloadOptions(&opts, st)
	applyDownloadRequest(&opts, req)
	opts.Output = req.OutputDir
	opts.SuppressWebhook = true
	if opts.AudioOnly {
		if opts.Audio == "none" || opts.Audio == "无" {
			opts.Audio = "auto"
		}
		opts.EmbedSubtitle = false
		opts.Danmaku = false
	}
	if req.IsLive {
		// Live tasks reject VOD-only switches; keep the request clean.
		opts.AudioOnly = false
		opts.Subtitle = false
		opts.EmbedSubtitle = false
		opts.Danmaku = false
		opts.IncludeExtras = false
		opts.All = false
		opts.PartSpec = ""
		opts.WaitLive = req.WaitLive != nil && *req.WaitLive
		opts.WaitLiveExplicit = opts.WaitLive
		if req.DurationSec > 0 {
			opts.Duration = time.Duration(req.DurationSec) * time.Second
		} else {
			opts.Duration = 0
		}
		if req.LiveFormat == nil {
			opts.LiveFormatExplicit = false
		}
	} else {
		// VOD downloads must never inherit live-only options from settings.json
		// or an older queued request that still carries live_format/wait_live.
		opts.Duration = 0
		opts.WaitLive = false
		opts.WaitLiveExplicit = false
		opts.LiveFormat = "ts"
		opts.LiveFormatExplicit = false
		if opts.All {
			opts.PartSpec = ""
		} else if len(req.TaskIndices) > 0 {
			opts.PartSpec = taskPartSpec(req.TaskIndices)
		} else if req.TaskIndex >= 0 {
			opts.PartSpec = strconv.Itoa(req.TaskIndex + 1)
		} else {
			opts.PartSpec = ""
		}
	}
	if !opts.Subtitle && !opts.EmbedSubtitle {
		opts.SubLang = ""
	}
	return opts
}

// FetchAnnouncement downloads the Android Markdown announcement and returns
// its content together with the SHA-256 digest of the response bytes.
func FetchAnnouncement() string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	a, err := core.FetchAndroidAnnouncement(ctx)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "announcement": a})
}

// CheckUpdate queries GitHub Releases for a newer bili-dl version.
func CheckUpdate(currentVersion string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	info, err := core.CheckForUpdate(ctx, currentVersion)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "info": info})
}

// ---------- Settings ----------

// SettingsGet returns the current settings, built-in defaults and file path.
func SettingsGet(configPath string) string {
	path := settings.PathForConfig(configPath)
	st, err := settings.Load(path)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{
		"ok":       true,
		"path":     path,
		"settings": st,
		"defaults": settings.Defaults(),
	})
}

// SettingsSave validates and atomically writes the whole settings JSON.
func SettingsSave(configPath, ffmpegPath, settingsJSON string) string {
	var st settings.Settings
	if err := json.Unmarshal([]byte(settingsJSON), &st); err != nil {
		return failMsg("设置格式错误: " + err.Error())
	}
	path := settings.PathForConfig(configPath)
	if err := settings.Save(path, st); err != nil {
		return fail(err)
	}
	norm, err := settings.Load(path)
	if err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{
		"ok":       true,
		"path":     path,
		"settings": norm,
		"defaults": settings.Defaults(),
		"message":  "设置已保存",
	})
}

// DiagnosticsExport writes a sanitized diagnostics report (no cookies; proxy
// credentials masked) and returns its path and text.
func DiagnosticsExport(configPath, ffmpegPath, outDir, logsDir, recentJSON string) string {
	st, err := settings.Load(settings.PathForConfig(configPath))
	if err != nil {
		return fail(err)
	}
	var sb strings.Builder
	sb.WriteString("bili-dl 诊断信息\n")
	sb.WriteString("生成时间: " + time.Now().Format(time.RFC3339) + "\n")
	sb.WriteString("Android 版本: " + mobileVersion + "\n")
	sb.WriteString("平台: " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	sb.WriteString("配置目录: " + filepath.Dir(configPath) + "\n")
	sb.WriteString("配置文件: " + configPath + "\n")
	sb.WriteString("设置文件: " + settings.PathForConfig(configPath) + "\n")
	sb.WriteString("日志目录: " + logsDir + "\n")
	sb.WriteString("ffmpeg: " + strings.TrimSpace(ffmpegPath) + "\n")
	sb.WriteString("\n--- 设置（代理凭据已脱敏，不含 Cookie） ---\n")
	b, _ := json.MarshalIndent(settings.Masked(st), "", "  ")
	sb.Write(b)
	sb.WriteString("\n\n--- 最近任务 ---\n")
	recent := strings.TrimSpace(recentJSON)
	if recent != "" {
		var lines []string
		if json.Unmarshal([]byte(recent), &lines) == nil {
			for _, line := range lines {
				sb.WriteString(line + "\n")
			}
		} else {
			sb.WriteString(recent + "\n")
		}
	}
	if strings.TrimSpace(outDir) == "" {
		outDir = filepath.Join(filepath.Dir(configPath), "diagnostics")
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return fail(err)
	}
	outPath := filepath.Join(outDir, "bili-dl-diagnostics-"+time.Now().Format("20060102-150405")+".txt")
	text := sb.String()
	if err := os.WriteFile(outPath, []byte(text), 0o600); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "path": outPath, "text": text})
}

// ---------- Links / batch cookies ----------

var (
	reTextURL      = regexp.MustCompile(`https?://[^\s"'<>，。；、）)】]+`)
	reBareBV       = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{10})\b`)
	reBareAV       = regexp.MustCompile(`(?i)\b(av\d+)\b`)
	reBareEP       = regexp.MustCompile(`(?i)\b(ep\d+)\b`)
	reBareSS       = regexp.MustCompile(`(?i)\b(ss\d+)\b`)
	reBareCheese   = regexp.MustCompile(`(?i)\b(cheese:(?:ep|ss)\d+)\b`)
	reDirectPrefix = regexp.MustCompile(`(?i)^(?:up|space|fav|favlist|season|live):[0-9:A-Za-z_-]+$`)
	reDigitsOnly   = regexp.MustCompile(`^[0-9]+$`)
)

func isBilibiliHostText(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") {
		return true
	}
	for _, h := range []string{"b23.tv", "bili2233.cn", "bili22.cn", "bili33.cn"} {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

func trimLinkPunct(s string) string {
	return strings.TrimRight(s, ".,;:!?)]}，。；：！？）】”’'\"")
}

func extractTargets(text string) []string {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if text == "" {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		key := strings.ToLower(v)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, v)
	}
	var allURLs []string
	for _, m := range reTextURL.FindAllString(text, -1) {
		u := trimLinkPunct(m)
		if isBilibiliHostText(u) {
			allURLs = append(allURLs, u)
		}
	}
	joinedURLs := strings.ToLower(strings.Join(allURLs, " "))
	for _, tok := range strings.Fields(text) {
		if urls := reTextURL.FindAllString(tok, -1); len(urls) > 0 {
			for _, m := range urls {
				u := trimLinkPunct(m)
				if isBilibiliHostText(u) {
					add(u)
				}
			}
			continue
		}
		clean := strings.Trim(tok, "\"'，。；、）】)([")
		if clean == "" {
			continue
		}
		if reDirectPrefix.MatchString(clean) {
			add(clean)
			continue
		}
		if m := reBareBV.FindString(clean); m != "" {
			id := "BV" + m[2:]
			if !strings.Contains(joinedURLs, strings.ToLower(id)) {
				add(id)
			}
			continue
		}
		matched := false
		for _, re := range []*regexp.Regexp{reBareAV, reBareEP, reBareSS} {
			if m := re.FindString(clean); m != "" {
				id := strings.ToLower(m)
				if !strings.Contains(joinedURLs, id) {
					add(id)
				}
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		if m := reBareCheese.FindString(clean); m != "" {
			add(strings.ToLower(m))
		}
	}
	if len(out) == 0 && reDigitsOnly.MatchString(text) {
		add(text)
	}
	return out
}

// ExtractTargets extracts Bilibili links / IDs from arbitrary text such as a
// copied share message, preserving order and deduplicating.
func ExtractTargets(text string) string {
	targets := extractTargets(text)
	if targets == nil {
		targets = []string{}
	}
	return mustJSON(map[string]any{"ok": true, "targets": targets})
}

func splitJSONCookieRecords(raw string) []string {
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &arr); err != nil || len(arr) < 2 {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, elem := range arr {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(elem, &obj); err != nil {
			return nil
		}
		// Cookie-Editor format: [{"name":"SESSDATA","value":"..."}, ...] is one account.
		if _, hasName := obj["name"]; hasName {
			if _, hasValue := obj["value"]; hasValue {
				return nil
			}
		}
		out = append(out, string(elem))
	}
	return out
}

func splitCookieRecords(content string) []string {
	raw := strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		if json.Valid([]byte(raw)) {
			if recs := splitJSONCookieRecords(raw); len(recs) > 1 {
				return recs
			}
			return []string{raw}
		}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var blocks [][]string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		body := strings.TrimSpace(strings.Join(cur, "\n"))
		cur = nil
		if body != "" {
			blocks = append(blocks, []string{body})
		}
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "---" || t == "—" || t == "===" {
			flush()
			continue
		}
		if t == "" && len(cur) > 0 {
			joined := strings.Join(cur, "\n")
			if !strings.Contains(joined, "\t") {
				flush()
				continue
			}
		}
		cur = append(cur, line)
	}
	flush()
	var out []string
	for _, b := range blocks {
		body := strings.TrimSpace(strings.Join(b, "\n"))
		if body == "" {
			continue
		}
		low := strings.ToLower(body)
		hasCookie := strings.Contains(low, "sessdata=") || strings.Contains(low, "\tsessdata\t") ||
			strings.Contains(low, "dedeuserid=") || strings.Contains(low, "bili_jct=") ||
			(strings.HasPrefix(body, "{") && strings.Contains(low, "sessdata"))
		if hasCookie || len(blocks) == 1 {
			out = append(out, body)
		}
	}
	if len(out) == 0 {
		return []string{raw}
	}
	return out
}

// ImportCookiesBatch splits pasted cookie text into multiple accounts and
// imports them one by one (max 50), returning per-item results.
func ImportCookiesBatch(configPath, ffmpegPath, content string) string {
	records := splitCookieRecords(content)
	if len(records) == 0 {
		return failMsg("Cookie 内容为空")
	}
	if len(records) > 50 {
		return failMsg("一次最多导入 50 个账号的 Cookie")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return fail(err)
	}
	type reply struct {
		Index int    `json:"index"`
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	results := make([]reply, 0, len(records))
	okCount := 0
	for i, rec := range records {
		rctx, rcancel := context.WithTimeout(context.Background(), 35*time.Second)
		e := core.ImportCookieString(rctx, cl, rec)
		rcancel()
		if e != nil {
			results = append(results, reply{Index: i + 1, OK: false, Error: e.Error()})
			continue
		}
		okCount++
		results = append(results, reply{Index: i + 1, OK: true})
	}
	out := map[string]any{
		"ok":        true,
		"total":     len(records),
		"succeeded": okCount,
		"failed":    len(records) - okCount,
		"results":   results,
	}
	for k, v := range statusPayload(context.Background(), cl) {
		if k != "ok" {
			out[k] = v
		}
	}
	if okCount == 0 {
		out["ok"] = false
		out["error"] = "没有成功导入任何账号"
	}
	return mustJSON(out)
}

// ---------- Subscriptions ----------

const maxSubSeen = 5000
const maxSubEnqueuePerCheck = 30

type mobileSubListEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	BVID  string `json:"bvid,omitempty"`
}

type mobileSubscription struct {
	ID           string    `json:"id"`
	Target       string    `json:"target"`
	Title        string    `json:"title"`
	Kind         string    `json:"kind"`
	IntervalMin  int       `json:"interval_min"`
	Enabled      bool      `json:"enabled"`
	Seen         []string  `json:"seen"`
	LastChecked  time.Time `json:"last_checked"`
	LastStatus   string    `json:"last_status"`
	LastError    string    `json:"last_error,omitempty"`
	LastNewCount int       `json:"last_new_count,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type mobileSubFile struct {
	Version       int                   `json:"version"`
	Subscriptions []*mobileSubscription `json:"subscriptions"`
}

type mobileSubView struct {
	ID              string `json:"id"`
	Target          string `json:"target"`
	Title           string `json:"title"`
	Kind            string `json:"kind"`
	IntervalMin     int    `json:"interval_min"`
	Enabled         bool   `json:"enabled"`
	SeenCount       int    `json:"seen_count"`
	LastCheckedUnix int64  `json:"last_checked_unix"`
	LastStatus      string `json:"last_status"`
	LastError       string `json:"last_error,omitempty"`
	LastNewCount    int    `json:"last_new_count,omitempty"`
	CreatedAtUnix   int64  `json:"created_at_unix"`
}

var subsMu sync.Mutex

func subsPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "subscriptions.json")
}

func loadSubsLocked(configPath string) *mobileSubFile {
	f := &mobileSubFile{Version: 1}
	b, err := os.ReadFile(subsPath(configPath))
	if err != nil {
		return f
	}
	var parsed mobileSubFile
	if json.Unmarshal(b, &parsed) != nil {
		return f
	}
	for _, s := range parsed.Subscriptions {
		if s == nil || s.ID == "" || strings.TrimSpace(s.Target) == "" {
			continue
		}
		if s.IntervalMin < 1 {
			s.IntervalMin = 30
		}
		f.Subscriptions = append(f.Subscriptions, s)
	}
	return f
}

func saveSubsLocked(configPath string, f *mobileSubFile) error {
	path := subsPath(configPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f.Version = 1
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	return nil
}

func subView(s *mobileSubscription) mobileSubView {
	v := mobileSubView{
		ID: s.ID, Target: s.Target, Title: s.Title, Kind: s.Kind,
		IntervalMin: s.IntervalMin, Enabled: s.Enabled, SeenCount: len(s.Seen),
		LastStatus: s.LastStatus, LastError: s.LastError, LastNewCount: s.LastNewCount,
		CreatedAtUnix: s.CreatedAt.Unix(),
	}
	if !s.LastChecked.IsZero() {
		v.LastCheckedUnix = s.LastChecked.Unix()
	}
	return v
}

func subViewsLocked(f *mobileSubFile) []mobileSubView {
	out := make([]mobileSubView, 0, len(f.Subscriptions))
	for _, s := range f.Subscriptions {
		out = append(out, subView(s))
	}
	return out
}

func randomHexID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func resolveSubEntries(ctx context.Context, configPath, ffmpegPath, target string) (string, string, []mobileSubListEntry, error) {
	cl, err := newClient(ctx, configPath, ffmpegPath)
	if err != nil {
		return "", "", nil, err
	}
	var res *core.Resolved
	if err := core.RunWithAccountFailover(ctx, cl, func() error {
		var e error
		res, e = core.ResolveTarget(ctx, cl, target, core.ResolveOptions{All: true})
		return e
	}); err != nil {
		return "", "", nil, err
	}
	if res == nil || len(res.Tasks) == 0 {
		return "", "", nil, errors.New("未解析到任何视频条目")
	}
	entries := make([]mobileSubListEntry, 0, len(res.Tasks))
	seen := map[string]bool{}
	for _, t := range res.Tasks {
		if t == nil {
			continue
		}
		bv := taskBVID(t)
		id := bv
		if id == "" {
			if t.Meta != nil {
				for _, key := range []string{"bvid", "aid", "ep_id", "season_id", "id"} {
					if v, ok := t.Meta[key]; ok {
						s := strings.TrimSpace(fmt.Sprintf("%v", v))
						if s != "" && s != "<nil>" {
							if key == "bvid" && !strings.HasPrefix(strings.ToLower(s), "bv") {
								s = "BV" + s
							}
							id = s
							break
						}
					}
				}
			}
		}
		if id == "" {
			id = strings.TrimSpace(t.Label)
		}
		if id == "" {
			id = taskPageURL(t)
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		title := strings.TrimSpace(t.GroupTitle)
		if title == "" {
			title = strings.TrimSpace(t.PartTitle)
		}
		if title == "" {
			title = strings.TrimSpace(t.Label)
		}
		if title == "" {
			title = id
		}
		u := taskPageURL(t)
		if u == "" {
			u = target
		}
		entries = append(entries, mobileSubListEntry{ID: id, Title: title, URL: u, BVID: bv})
	}
	if len(entries) == 0 {
		return "", "", nil, errors.New("未解析到任何视频条目")
	}
	return res.Title, res.Kind, entries, nil
}

// SubsList returns all saved subscriptions.
func SubsList(configPath string) string {
	subsMu.Lock()
	defer subsMu.Unlock()
	f := loadSubsLocked(configPath)
	return mustJSON(map[string]any{"ok": true, "subscriptions": subViewsLocked(f), "path": subsPath(configPath)})
}

// SubsAdd resolves the target's current entries as the baseline and saves a
// new enabled subscription.
func SubsAdd(configPath, ffmpegPath, target string, intervalMin int) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return failMsg("请输入 UP 主空间、收藏夹或合集链接")
	}
	if len(target) > 2048 || strings.HasPrefix(target, "-") || strings.ContainsAny(target, "\r\n\x00") {
		return failMsg("链接格式无效")
	}
	if intervalMin == 0 {
		intervalMin = 30
	}
	if intervalMin < 1 || intervalMin > 10080 {
		return failMsg("检查间隔需在 1–10080 分钟之间")
	}
	subsMu.Lock()
	f := loadSubsLocked(configPath)
	for _, s := range f.Subscriptions {
		if strings.EqualFold(strings.TrimSpace(s.Target), target) {
			subsMu.Unlock()
			return failMsg("该订阅已存在")
		}
	}
	subsMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	title, kind, entries, err := resolveSubEntries(ctx, configPath, ffmpegPath, target)
	if err != nil {
		return failMsg("解析订阅失败：" + err.Error())
	}
	seen := make([]string, 0, len(entries))
	for _, e := range entries {
		seen = append(seen, e.ID)
	}
	if title == "" {
		title = target
	}
	now := time.Now()
	sub := &mobileSubscription{
		ID: randomHexID(4), Target: target, Title: title, Kind: kind,
		IntervalMin: intervalMin, Enabled: true, Seen: seen,
		LastChecked: now,
		LastStatus:  fmt.Sprintf("已记录 %d 个现有视频，之后出现新视频会自动下载", len(seen)),
		CreatedAt:   now,
	}
	subsMu.Lock()
	f = loadSubsLocked(configPath)
	for _, s := range f.Subscriptions {
		if strings.EqualFold(strings.TrimSpace(s.Target), target) {
			subsMu.Unlock()
			return failMsg("该订阅已存在")
		}
	}
	f.Subscriptions = append(f.Subscriptions, sub)
	if err := saveSubsLocked(configPath, f); err != nil {
		subsMu.Unlock()
		return failMsg("保存订阅失败：" + err.Error())
	}
	views := subViewsLocked(f)
	subsMu.Unlock()
	return mustJSON(map[string]any{"ok": true, "subscription": subView(sub), "subscriptions": views})
}

// SubsSet updates a subscription's enabled flag and (when > 0) interval.
func SubsSet(configPath, id string, enabled bool, intervalMin int) string {
	subsMu.Lock()
	defer subsMu.Unlock()
	f := loadSubsLocked(configPath)
	var target *mobileSubscription
	for _, s := range f.Subscriptions {
		if s.ID == id {
			target = s
			break
		}
	}
	if target == nil {
		return failMsg("订阅不存在")
	}
	if intervalMin > 0 {
		if intervalMin < 1 || intervalMin > 10080 {
			return failMsg("检查间隔需在 1–10080 分钟之间")
		}
		target.IntervalMin = intervalMin
	}
	target.Enabled = enabled
	if err := saveSubsLocked(configPath, f); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "subscription": subView(target), "subscriptions": subViewsLocked(f)})
}

// SubsDelete removes a subscription.
func SubsDelete(configPath, id string) string {
	subsMu.Lock()
	defer subsMu.Unlock()
	f := loadSubsLocked(configPath)
	out := make([]*mobileSubscription, 0, len(f.Subscriptions))
	found := false
	for _, s := range f.Subscriptions {
		if s.ID == id {
			found = true
			continue
		}
		out = append(out, s)
	}
	if !found {
		return failMsg("订阅不存在")
	}
	f.Subscriptions = out
	if err := saveSubsLocked(configPath, f); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "subscriptions": subViewsLocked(f)})
}

// SubsCheck fetches the current list for a subscription and returns up to 30
// unseen entries. It does not mutate Seen; call SubsAck after queueing them.
func SubsCheck(configPath, ffmpegPath, id string) string {
	subsMu.Lock()
	f := loadSubsLocked(configPath)
	var sub *mobileSubscription
	for _, s := range f.Subscriptions {
		if s.ID == id {
			sub = s
			break
		}
	}
	var target string
	var seen map[string]bool
	if sub != nil {
		target = sub.Target
		seen = make(map[string]bool, len(sub.Seen))
		for _, x := range sub.Seen {
			seen[x] = true
		}
	}
	subsMu.Unlock()
	if sub == nil {
		return failMsg("订阅不存在")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	title, kind, entries, err := resolveSubEntries(ctx, configPath, ffmpegPath, target)
	if err != nil {
		subsMu.Lock()
		if f2 := loadSubsLocked(configPath); f2 != nil {
			for _, s := range f2.Subscriptions {
				if s.ID == id {
					s.LastChecked = time.Now()
					s.LastError = err.Error()
					s.LastStatus = "检查失败：" + err.Error()
					s.LastNewCount = 0
					_ = saveSubsLocked(configPath, f2)
					break
				}
			}
		}
		subsMu.Unlock()
		return failMsg("检查失败：" + err.Error())
	}
	fresh := make([]mobileSubListEntry, 0)
	totalFresh := 0
	for _, e := range entries {
		if seen[e.ID] {
			continue
		}
		totalFresh++
		if len(fresh) < maxSubEnqueuePerCheck {
			fresh = append(fresh, e)
		}
	}
	return mustJSON(map[string]any{
		"ok": true, "id": id, "title": title, "kind": kind,
		"new_items": fresh, "total_fresh": totalFresh,
		"truncated": totalFresh > len(fresh),
	})
}

// SubsAck marks the given entry IDs as seen and updates the check result.
func SubsAck(configPath, id, idsJSON, status string) string {
	var ids []string
	if err := json.Unmarshal([]byte(idsJSON), &ids); err != nil {
		return failMsg("条目列表格式错误")
	}
	subsMu.Lock()
	defer subsMu.Unlock()
	f := loadSubsLocked(configPath)
	var sub *mobileSubscription
	for _, s := range f.Subscriptions {
		if s.ID == id {
			sub = s
			break
		}
	}
	if sub == nil {
		return failMsg("订阅不存在")
	}
	seen := make(map[string]bool, len(sub.Seen))
	for _, x := range sub.Seen {
		seen[x] = true
	}
	added := 0
	for _, x := range ids {
		x = strings.TrimSpace(x)
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		sub.Seen = append(sub.Seen, x)
		added++
	}
	if len(sub.Seen) > maxSubSeen {
		sub.Seen = sub.Seen[len(sub.Seen)-maxSubSeen:]
	}
	sub.LastChecked = time.Now()
	sub.LastError = ""
	sub.LastNewCount = added
	if strings.TrimSpace(status) != "" {
		sub.LastStatus = status
	} else if added > 0 {
		sub.LastStatus = fmt.Sprintf("发现 %d 个新视频，已加入下载队列", added)
	} else {
		sub.LastStatus = "已检查，无更新"
	}
	if err := saveSubsLocked(configPath, f); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "subscription": subView(sub), "subscriptions": subViewsLocked(f)})
}

// SubsTouch records a completed check without new entries (or an error).
func SubsTouch(configPath, id, errMsg string) string {
	subsMu.Lock()
	defer subsMu.Unlock()
	f := loadSubsLocked(configPath)
	var sub *mobileSubscription
	for _, s := range f.Subscriptions {
		if s.ID == id {
			sub = s
			break
		}
	}
	if sub == nil {
		return failMsg("订阅不存在")
	}
	sub.LastChecked = time.Now()
	sub.LastNewCount = 0
	if strings.TrimSpace(errMsg) != "" {
		sub.LastError = errMsg
		sub.LastStatus = "检查失败：" + errMsg
	} else {
		sub.LastError = ""
		sub.LastStatus = "已检查，无更新"
	}
	if err := saveSubsLocked(configPath, f); err != nil {
		return fail(err)
	}
	return mustJSON(map[string]any{"ok": true, "subscription": subView(sub), "subscriptions": subViewsLocked(f)})
}
