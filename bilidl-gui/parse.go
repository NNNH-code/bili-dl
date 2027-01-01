package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---------- status ----------

type AccountStatus struct {
	LoggedIn    bool   `json:"logged_in"`
	Name        string `json:"name,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	Level       int    `json:"level,omitempty"`
	VIP         string `json:"vip,omitempty"`
	VIPText     string `json:"vip_text,omitempty"`
	CookieState string `json:"cookie_state,omitempty"`
}

type StatusInfo struct {
	OK            bool          `json:"ok"`
	Account       AccountStatus `json:"account"`
	ConfigPath    string        `json:"config_path"`
	FFmpegFound   bool          `json:"ffmpeg_found"`
	FFmpegVersion string        `json:"ffmpeg_version"`
	RefreshState  string        `json:"refresh_state,omitempty"`
	Error         string        `json:"error,omitempty"`
	Raw           string        `json:"raw,omitempty"`
}

var reStatusAccount = regexp.MustCompile(`^(.*?)（UID\s*\d+，Lv([0-9]+)，(.*?)）$`)

func parseStatus(raw string) StatusInfo {
	out := StatusInfo{}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	for _, line := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(stripANSI(line))
		switch {
		case strings.HasPrefix(t, "配置文件:"):
			out.ConfigPath = strings.TrimSpace(strings.TrimPrefix(t, "配置文件:"))
		case strings.HasPrefix(t, "登录状态:"):
			rest := strings.TrimSpace(strings.TrimPrefix(t, "登录状态:"))
			if strings.HasPrefix(rest, "未登录") {
				out.Account = AccountStatus{LoggedIn: false}
				continue
			}
			a := AccountStatus{LoggedIn: true}
			if m := reStatusAccount.FindStringSubmatch(rest); m != nil {
				a.Name = strings.TrimSpace(m[1])
				a.Level, _ = strconv.Atoi(m[2])
				a.VIP = strings.TrimSpace(m[3])
			} else {
				a.Name = rest
			}
			out.Account = a
		case strings.HasPrefix(t, "头像:"):
			out.Account.Avatar = strings.TrimSpace(strings.TrimPrefix(t, "头像:"))
		case strings.HasPrefix(t, "大会员:"):
			out.Account.VIPText = strings.TrimSpace(strings.TrimPrefix(t, "大会员:"))
		case strings.HasPrefix(t, "Cookie 状态:"):
			out.Account.CookieState = strings.TrimSpace(strings.TrimPrefix(t, "Cookie 状态:"))
		case strings.HasPrefix(t, "Refresh Token:"):
			out.RefreshState = strings.TrimSpace(strings.TrimPrefix(t, "Refresh Token:"))
		case strings.HasPrefix(t, "ffmpeg:"):
			rest := strings.TrimSpace(strings.TrimPrefix(t, "ffmpeg:"))
			if strings.Contains(rest, "未找到") {
				out.FFmpegFound = false
				out.FFmpegVersion = ""
			} else {
				out.FFmpegFound = true
				// "ffmpeg: /usr/bin/ffmpeg (6.1.1)" or "ffmpeg: D:\ffmpeg.exe (version ...)"
				if i := strings.LastIndex(rest, "("); i >= 0 && strings.HasSuffix(rest, ")") {
					out.FFmpegVersion = strings.TrimSpace(rest[i+1 : len(rest)-1])
				} else {
					out.FFmpegVersion = rest
				}
			}
		}
	}
	if out.Account.VIPText == "" && out.Account.VIP != "" {
		out.Account.VIPText = out.Account.VIP
	}
	return out
}

// ---------- info / formats ----------

type QualityOption struct {
	QN       int    `json:"qn"`
	Desc     string `json:"desc"`
	Selected bool   `json:"selected,omitempty"`
}

type InfoResult struct {
	OK          bool            `json:"ok"`
	Title       string          `json:"title,omitempty"`
	Type        string          `json:"type,omitempty"`
	Up          string          `json:"up,omitempty"`
	Desc        string          `json:"desc,omitempty"`
	LiveRoom    string          `json:"live_room,omitempty"`
	Items       []string        `json:"items,omitempty"`
	ItemCount   int             `json:"item_count,omitempty"`
	Qualities   []QualityOption `json:"qualities,omitempty"`
	DefaultBest string          `json:"default_best,omitempty"`
	SelectedQN  int             `json:"selected_qn,omitempty"`
	Error       string          `json:"error,omitempty"`
	Raw         string          `json:"raw,omitempty"`
}

type FormatsResult struct {
	OK         bool            `json:"ok"`
	Title      string          `json:"title,omitempty"`
	Type       string          `json:"type,omitempty"`
	Qualities  []QualityOption `json:"qualities,omitempty"`
	SelectedQN int             `json:"selected_qn,omitempty"`
	Error      string          `json:"error,omitempty"`
	Raw        string          `json:"raw,omitempty"`
}

var (
	reQualityLine  = regexp.MustCompile(`^\s*(→)?\s*qn=([0-9]+)\s+(.+?)\s*$`)
	reQualityPairs = regexp.MustCompile(`^qn=([0-9]+)\s+(.+)$`)
	reQNInline     = regexp.MustCompile(`qn=([0-9]+)`)
)

func parseQualityLine(line string) (QualityOption, bool) {
	m := reQualityLine.FindStringSubmatch(line)
	if m == nil {
		return QualityOption{}, false
	}
	qn, err := strconv.Atoi(m[2])
	if err != nil {
		return QualityOption{}, false
	}
	return QualityOption{QN: qn, Desc: strings.TrimSpace(m[3]), Selected: m[1] != ""}, true
}

func addQualityUnique(list []QualityOption, q QualityOption) []QualityOption {
	for i := range list {
		if list[i].QN == q.QN {
			if q.Selected {
				list[i].Selected = true
			}
			return list
		}
	}
	return append(list, q)
}

// isInfoItemLine reports whether a raw info line is one of the listed parts/episodes.
// Formats seen in the wild: "  P01 ...", "  EP01 ...", "  [1/47] EP01 ...".
func isInfoItemLine(clean string) bool {
	if !strings.HasPrefix(clean, "  ") || strings.HasPrefix(clean, "   ") {
		return false
	}
	t := strings.TrimSpace(clean)
	if strings.HasPrefix(t, "P") || strings.HasPrefix(t, "EP") {
		return true
	}
	if strings.HasPrefix(t, "[") {
		if i := strings.Index(t, "]"); i > 1 && i+1 < len(t) {
			return true
		}
	}
	return false
}

func parseInfo(raw string) InfoResult {
	out := InfoResult{}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	for _, line := range strings.Split(raw, "\n") {
		clean := stripANSI(line)
		t := strings.TrimSpace(clean)
		switch {
		case strings.HasPrefix(t, "标题:"):
			out.Title = strings.TrimSpace(strings.TrimPrefix(t, "标题:"))
		case strings.HasPrefix(t, "类型:"):
			out.Type = strings.TrimSpace(strings.TrimPrefix(t, "类型:"))
		case strings.HasPrefix(t, "UP主/主播:"):
			out.Up = strings.TrimSpace(strings.TrimPrefix(t, "UP主/主播:"))
		case strings.HasPrefix(t, "主播:"):
			if out.Up == "" {
				out.Up = strings.TrimSpace(strings.TrimPrefix(t, "主播:"))
			}
		case strings.HasPrefix(t, "简介:"):
			out.Desc = strings.TrimSpace(strings.TrimPrefix(t, "简介:"))
		case strings.HasPrefix(t, "直播间:"):
			out.LiveRoom = t
		case strings.HasPrefix(t, "可选条目:"):
			nStr := strings.TrimSpace(strings.TrimPrefix(t, "可选条目:"))
			if f := strings.Fields(nStr); len(f) > 0 {
				out.ItemCount, _ = strconv.Atoi(f[0])
			}
		case strings.HasPrefix(t, "可用清晰度"):
			if i := strings.Index(t, ":"); i >= 0 {
				rest := strings.TrimSpace(t[i+1:])
				for _, part := range strings.Split(rest, " / ") {
					part = strings.TrimSpace(part)
					if m := reQualityPairs.FindStringSubmatch(part); m != nil {
						qn, _ := strconv.Atoi(m[1])
						out.Qualities = addQualityUnique(out.Qualities, QualityOption{QN: qn, Desc: strings.TrimSpace(m[2])})
					}
				}
			}
		case strings.HasPrefix(t, "默认 best 选择:"):
			out.DefaultBest = strings.TrimSpace(strings.TrimPrefix(t, "默认 best 选择:"))
			if m := reQNInline.FindStringSubmatch(out.DefaultBest); m != nil {
				out.SelectedQN, _ = strconv.Atoi(m[1])
			}
		default:
			if isInfoItemLine(clean) {
				out.Items = append(out.Items, t)
				if out.ItemCount == 0 {
					out.ItemCount++
				}
			}
		}
	}
	if out.ItemCount == 0 && len(out.Items) > 0 {
		out.ItemCount = len(out.Items)
	}
	if out.SelectedQN > 0 {
		for i := range out.Qualities {
			if out.Qualities[i].QN == out.SelectedQN {
				out.Qualities[i].Selected = true
			}
		}
	} else if len(out.Qualities) > 0 {
		out.Qualities[0].Selected = true
		out.SelectedQN = out.Qualities[0].QN
	}
	return out
}

func parseFormats(raw string) FormatsResult {
	out := FormatsResult{}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	inQualities := false
	for _, line := range strings.Split(raw, "\n") {
		clean := stripANSI(line)
		t := strings.TrimSpace(clean)
		switch {
		case strings.HasPrefix(t, "标题:"):
			out.Title = strings.TrimSpace(strings.TrimPrefix(t, "标题:"))
		case strings.HasPrefix(t, "类型:"):
			out.Type = strings.TrimSpace(strings.TrimPrefix(t, "类型:"))
		}
		if strings.HasPrefix(t, "可用清晰度:") || strings.HasPrefix(t, "清晰度说明:") {
			inQualities = true
			continue
		}
		if inQualities {
			if q, ok := parseQualityLine(clean); ok {
				out.Qualities = addQualityUnique(out.Qualities, q)
				continue
			}
			if t == "" {
				if len(out.Qualities) > 0 {
					inQualities = false
				}
				continue
			}
			inQualities = false
		}
		if strings.HasPrefix(t, "选择预览:") {
			if m := reQNInline.FindStringSubmatch(t); m != nil {
				out.SelectedQN, _ = strconv.Atoi(m[1])
			}
		}
		if strings.HasPrefix(t, "默认 best 选择:") && out.SelectedQN == 0 {
			if m := reQNInline.FindStringSubmatch(t); m != nil {
				out.SelectedQN, _ = strconv.Atoi(m[1])
			}
		}
	}
	// Mark the selected quality.
	hasArrow := false
	for _, q := range out.Qualities {
		if q.Selected {
			hasArrow = true
			out.SelectedQN = q.QN
			break
		}
	}
	if !hasArrow && len(out.Qualities) > 0 {
		if out.SelectedQN == 0 {
			out.SelectedQN = out.Qualities[0].QN
		}
		for i := range out.Qualities {
			if out.Qualities[i].QN == out.SelectedQN {
				out.Qualities[i].Selected = true
				break
			}
		}
	}
	return out
}

// ---------- download request ----------

type DownloadRequest struct {
	Target        string `json:"target"`
	Title         string `json:"title"`
	Quality       string `json:"quality"`
	Codec         string `json:"codec"`
	Audio         string `json:"audio"`
	Part          string `json:"part"`
	All           bool   `json:"all"`
	IncludeExtras bool   `json:"include_extras"`
	AudioOnly     bool   `json:"audio_only"`
	Container     string `json:"container"`
	AudioFormat   string `json:"audio_format"`
	DanmakuFormat string `json:"danmaku_format"`
	Output        string `json:"output"`
	Subtitle      bool   `json:"subtitle"`
	SubLang       string `json:"sub_lang"`
	EmbedSubtitle bool   `json:"embed_subtitle"`
	Cover         bool   `json:"cover"`
	Danmaku       bool   `json:"danmaku"`
	SaveInfo      bool   `json:"save_info"`
	Jobs          int    `json:"jobs"`
	Retries       int    `json:"retries"`
	Overwrite     bool   `json:"overwrite"`
	KeepTemp      bool   `json:"keep_temp"`
	Duration      string `json:"duration"`
	LiveFormat    string `json:"live_format"`
	WaitLive      bool   `json:"wait_live"`
}

// deriveJobTitle returns a short display title for the download queue.
func deriveJobTitle(req DownloadRequest, targets []string) string {
	title := strings.TrimSpace(req.Title)
	if title == "" && len(targets) > 0 {
		title = targets[0]
		if len(targets) > 1 {
			title = fmt.Sprintf("%s 等 %d 个链接", targets[0], len(targets))
		}
	}
	title = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, title)
	title = strings.TrimSpace(title)
	if title == "" {
		return "下载任务"
	}
	return trimForUI(title, 140)
}

var qualityAliases = map[string]bool{}

func init() {
	for _, a := range strings.Fields(`best max 最高 自动 8k 8k超高清 8k超清 dolby dolbyvision 杜比 杜比视界
		hdr hdr真彩 hdrdolby 真彩 sdr sdr增强 sdr+ 4k 4k超清 4k超高清 1080p60 1080p60帧 1080p+60
		1080p+ 1080p高码率 1080pplus 1080p_plus smart 智能修复 1080p 1080p高清 1080
		720p60 720p60帧 720p 720p高清 720 480p 480p清晰 480 360p 360p流畅 360 240p 240p极速 240
		原画 2k 2k超清 bluray 蓝光 ultra 超清 hd 高清 smooth 流畅 全景声`) {
		qualityAliases[strings.ToLower(a)] = true
	}
}

var (
	rePartSpec   = regexp.MustCompile(`^[0-9]+(?:-[0-9]*)?(?:,[0-9]+(?:-[0-9]*)?)*$`)
	reAudioPref  = regexp.MustCompile(`^(?:auto|best|192k|132k|64k|dolby|hires|none|[0-9]{1,6})$`)
	reSubLang    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)
	reDigitsOnly = regexp.MustCompile(`^[0-9]+$`)
	reDuration   = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:ns|us|µs|ms|s|m|h)$`)
)

func splitTargets(s string) []string {
	// Share text copied from Bilibili contains title words and punctuation;
	// extract real links / IDs first so raw pasted share text also works.
	if extracted := extractBilibiliTargets(s); len(extracted) > 0 {
		return extracted
	}
	var out []string
	for _, t := range strings.Fields(strings.TrimSpace(s)) {
		t = strings.Trim(t, "\"'")
		t = strings.TrimSpace(t)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// buildDownloadArgs validates the UI request and builds the bilidl download argv.
// It returns the args (without the executable) and the resolved output path.
func buildDownloadArgs(req DownloadRequest, cliDir string) ([]string, string, error) {
	targets := splitTargets(req.Target)
	if len(targets) == 0 {
		return nil, "", errors.New("请先输入视频链接、BV 号、番剧/课程 ID 或直播间号")
	}
	if len(targets) > 30 {
		return nil, "", errors.New("一次最多下载 30 个链接")
	}
	for _, t := range targets {
		if strings.HasPrefix(t, "-") {
			return nil, "", fmt.Errorf("无效的链接/ID: %q", t)
		}
		if len(t) > 2048 {
			return nil, "", errors.New("链接过长")
		}
	}

	quality := "best"
	codec := "auto"
	if !req.AudioOnly {
		quality = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(req.Quality), " ", ""), "_", ""))
		if quality == "" {
			quality = "best"
		}
		if _, err := strconv.Atoi(quality); err != nil && !qualityAliases[quality] {
			return nil, "", fmt.Errorf("不支持的画质: %q", req.Quality)
		}

		codec = strings.ToLower(strings.TrimSpace(req.Codec))
		if codec == "" {
			codec = "auto"
		}
		switch codec {
		case "auto", "avc", "hevc", "av1":
		default:
			return nil, "", fmt.Errorf("不支持的编码: %q", req.Codec)
		}
	}

	container := strings.ToLower(strings.TrimSpace(req.Container))
	if container == "" {
		container = "mp4"
	}
	if container != "mp4" && container != "mkv" {
		return nil, "", errors.New("输出容器仅支持 mp4 或 mkv")
	}
	audioFormat := strings.ToLower(strings.TrimSpace(req.AudioFormat))
	switch audioFormat {
	case "", "m4a", "flac", "mp3", "aac", "wav":
	default:
		return nil, "", errors.New("音频格式仅支持自动 / m4a / flac / mp3 / aac / wav")
	}
	danmakuFormat := strings.ToLower(strings.TrimSpace(req.DanmakuFormat))
	if danmakuFormat == "" {
		danmakuFormat = "xml"
	}
	if danmakuFormat != "xml" && danmakuFormat != "ass" {
		return nil, "", errors.New("弹幕格式仅支持 xml 或 ass")
	}

	audio := strings.ToLower(strings.TrimSpace(req.Audio))
	if audio == "" {
		audio = "auto"
	}
	if !reAudioPref.MatchString(audio) {
		return nil, "", fmt.Errorf("不支持的音轨选项: %q", req.Audio)
	}
	if req.AudioOnly {
		if audio == "none" {
			return nil, "", errors.New("不下载视频时必须保留音频，音轨不能选 none")
		}
		// 仅音频模式没有视频可内嵌，也不应下载视频弹幕。
		req.EmbedSubtitle = false
		req.Danmaku = false
	}

	part := strings.TrimSpace(req.Part)
	if !req.All && part != "" && !rePartSpec.MatchString(part) {
		return nil, "", errors.New("选集格式示例：2、3-5、1,3-5、2-")
	}
	if req.All {
		part = ""
	}

	out := strings.TrimSpace(req.Output)
	if out == "" {
		out = "downloads"
	}
	if strings.ContainsRune(out, 0) || len(out) > 500 {
		return nil, "", errors.New("输出目录无效")
	}
	if !isAbsPath(out) {
		out = joinPath(cliDir, out)
	}
	out = cleanPath(out)

	jobs := req.Jobs
	if jobs == 0 {
		jobs = 1
	}
	if jobs < 1 || jobs > 8 {
		return nil, "", errors.New("并发数需在 1–8 之间")
	}
	retries := req.Retries
	if retries < 0 || retries > 10 {
		return nil, "", errors.New("重试次数需在 0–10 之间")
	}

	subLang := strings.TrimSpace(req.SubLang)
	if subLang != "" && !reSubLang.MatchString(subLang) {
		return nil, "", errors.New("字幕语言格式无效，如 zh-CN / en-US / all")
	}

	duration := strings.ToLower(strings.TrimSpace(req.Duration))
	if duration == "0" || duration == "" {
		duration = ""
	} else {
		if reDigitsOnly.MatchString(duration) {
			duration += "s"
		}
		if !reDuration.MatchString(duration) {
			return nil, "", errors.New("录制时长格式示例：30s、5m、1h；留空或 0 表示手动停止")
		}
		d, err := time.ParseDuration(duration)
		if err != nil || d <= 0 || d > 24*time.Hour {
			return nil, "", errors.New("录制时长需大于 0 且不超过 24h")
		}
	}

	liveFormat := strings.ToLower(strings.TrimSpace(req.LiveFormat))
	if liveFormat == "" {
		liveFormat = "ts"
	}
	if liveFormat != "ts" && liveFormat != "flv" {
		return nil, "", errors.New("直播临时格式仅支持 ts 或 flv")
	}

	args := []string{"download"}
	args = append(args, targets...)
	if req.AudioOnly {
		args = append(args, "--audio-only", "--audio", audio)
	} else {
		args = append(args, "-q", quality, "--codec", codec, "--audio", audio)
	}
	if req.All {
		args = append(args, "--all")
		if req.IncludeExtras {
			args = append(args, "--include-extras")
		}
	} else if part != "" {
		args = append(args, "-p", part)
	}
	args = append(args, "-o", out, "--container", container)
	if audioFormat != "" && req.AudioOnly {
		args = append(args, "--audio-format", audioFormat)
	}
	if req.Danmaku && danmakuFormat != "xml" {
		args = append(args, "--danmaku-format", danmakuFormat)
	}
	if req.Subtitle {
		args = append(args, "--subtitle")
	}
	if req.EmbedSubtitle {
		args = append(args, "--embed-subtitle")
	}
	if subLang != "" && (req.Subtitle || req.EmbedSubtitle) {
		args = append(args, "--sub-lang", subLang)
	}
	if req.Cover {
		args = append(args, "--cover")
	}
	if req.Danmaku {
		args = append(args, "--danmaku")
	}
	if req.SaveInfo {
		args = append(args, "--save-info")
	}
	args = append(args, "-j", strconv.Itoa(jobs), "--retries", strconv.Itoa(retries))
	if req.Overwrite {
		args = append(args, "--overwrite")
	}
	if req.KeepTemp {
		args = append(args, "--keep-temp")
	}
	if duration != "" {
		args = append(args, "--duration", duration)
	}
	if liveFormat != "ts" {
		args = append(args, "--live-format", liveFormat)
	}
	if req.WaitLive {
		args = append(args, "--wait-live")
	}
	return args, out, nil
}

func cleanANSI(s string) string { return stripANSI(s) }

func trimForUI(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes]) + "…"
}
