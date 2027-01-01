package core

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

var qualityOrder = []int{127, 126, 125, 122, 120, 116, 112, 100, 80, 74, 64, 32, 16, 6}

var qualityNames = map[int]string{
	127: "8K 超高清",
	126: "杜比视界",
	125: "HDR 真彩",
	122: "SDR 增强",
	120: "4K 超清",
	116: "1080P 60帧",
	112: "1080P+ 高码率",
	100: "智能修复",
	80:  "1080P 高清",
	74:  "720P 60帧",
	64:  "720P 高清",
	32:  "480P 清晰",
	16:  "360P 流畅",
	6:   "240P 极速",
}

func qualityName(qn int) string {
	if n, ok := qualityNames[qn]; ok {
		return n
	}
	return fmt.Sprintf("未知画质(%d)", qn)
}

// parseQuality returns -1 for best, or a numeric qn.
func parseQuality(s string) (int, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	v = strings.ReplaceAll(v, " ", "")
	v = strings.ReplaceAll(v, "_", "")
	switch v {
	case "", "best", "max", "最高", "自动":
		return -1, nil
	case "8k", "8k超高清", "8k超清":
		return 127, nil
	case "dolby", "dolbyvision", "杜比", "杜比视界":
		return 126, nil
	case "hdr", "hdr真彩", "hdrdolby", "真彩":
		return 125, nil
	case "sdr", "sdr增强", "sdr+":
		return 122, nil
	case "4k", "4k超清", "4k超高清":
		return 120, nil
	case "1080p60", "1080p60帧", "1080p+60":
		return 116, nil
	case "1080p+", "1080p高码率", "1080pplus", "1080p_plus":
		return 112, nil
	case "smart", "智能修复":
		return 100, nil
	case "1080p", "1080p高清", "1080":
		return 80, nil
	case "720p60", "720p60帧":
		return 74, nil
	case "720p", "720p高清", "720":
		return 64, nil
	case "480p", "480p清晰", "480":
		return 32, nil
	case "360p", "360p流畅", "360":
		return 16, nil
	case "240p", "240p极速", "240":
		return 6, nil
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("无效画质: %q", s)
		}
		return n, nil
	}
	return 0, fmt.Errorf("不支持的画质 %q（可用: best/8k/dolby/hdr/sdr/4k/1080p60/1080p+/1080p/720p60/720p/480p/360p/240p 或 qn 数字）", s)
}

func qualityRank(qn int) int {
	for i, q := range qualityOrder {
		if q == qn {
			return i
		}
	}
	return -1
}

func availableQualities(play *PlayData) []int {
	seen := map[int]bool{}
	var vals []int
	add := func(q int) {
		if q > 0 && !seen[q] {
			seen[q] = true
			vals = append(vals, q)
		}
	}
	if play.Dash != nil {
		for _, v := range play.Dash.Video {
			add(v.ID)
		}
	}
	if len(vals) == 0 {
		for _, q := range play.AcceptQuality {
			add(q)
		}
	}
	if len(vals) == 0 && play.Quality > 0 {
		add(play.Quality)
	}
	sort.Slice(vals, func(i, j int) bool {
		ri, rj := qualityRank(vals[i]), qualityRank(vals[j])
		if ri >= 0 && rj >= 0 {
			return ri < rj
		}
		if ri >= 0 {
			return true
		}
		if rj >= 0 {
			return false
		}
		return vals[i] > vals[j]
	})
	return vals
}

func selectQualityQN(avail []int, requested int) (int, bool) {
	if len(avail) == 0 {
		return 0, false
	}
	if requested == -1 {
		for _, q := range qualityOrder {
			for _, a := range avail {
				if a == q {
					return q, true
				}
			}
		}
		maxQ := avail[0]
		for _, a := range avail {
			if a > maxQ {
				maxQ = a
			}
		}
		return maxQ, true
	}
	for _, a := range avail {
		if a == requested {
			return a, true
		}
	}
	reqRank := qualityRank(requested)
	if reqRank >= 0 {
		// Best available not higher than requested in quality order.
		for i := reqRank; i < len(qualityOrder); i++ {
			for _, a := range avail {
				if a == qualityOrder[i] {
					return a, false
				}
			}
		}
		// Otherwise highest available overall.
		best, _ := selectQualityQN(avail, -1)
		return best, false
	}
	// Unknown numeric qn: choose largest <= requested, else best.
	best := 0
	for _, a := range avail {
		if a <= requested && a > best {
			best = a
		}
	}
	if best == 0 {
		best, _ = selectQualityQN(avail, -1)
	}
	return best, false
}

func codecName(cid int, codecs string) string {
	l := strings.ToLower(codecs)
	switch {
	case cid == 7 || strings.HasPrefix(l, "avc"):
		return "avc"
	case cid == 12 || strings.HasPrefix(l, "hev") || strings.HasPrefix(l, "hvc"):
		return "hevc"
	case cid == 13 || strings.HasPrefix(l, "av01") || strings.HasPrefix(l, "av1"):
		return "av1"
	}
	if strings.Contains(l, "avc") {
		return "avc"
	}
	if strings.Contains(l, "hev") || strings.Contains(l, "hvc") {
		return "hevc"
	}
	if strings.Contains(l, "av01") {
		return "av1"
	}
	switch {
	case strings.HasPrefix(l, "mp4a") || strings.Contains(l, "aac"):
		return "aac"
	case strings.HasPrefix(l, "ec-3") || strings.HasPrefix(l, "eac3"):
		return "eac3"
	case strings.HasPrefix(l, "flac"):
		return "flac"
	case strings.HasPrefix(l, "opus"):
		return "opus"
	}
	return fmt.Sprintf("codec%d", cid)
}

func normalizeCodecPref(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto", "自动":
		return "auto", nil
	case "avc", "h264", "h.264", "x264":
		return "avc", nil
	case "hevc", "h265", "h.265", "x265":
		return "hevc", nil
	case "av1", "av01":
		return "av1", nil
	default:
		return "", fmt.Errorf("不支持的编码偏好 %q（可用: auto/avc/hevc/av1）", s)
	}
}

func codecPreferenceOrder(pref string) []string {
	switch pref {
	case "avc":
		return []string{"avc", "hevc", "av1"}
	case "hevc":
		return []string{"hevc", "avc", "av1"}
	case "av1":
		return []string{"av1", "avc", "hevc"}
	default:
		return []string{"avc", "hevc", "av1"}
	}
}

type VideoChoice struct {
	Stream       DashStream
	QN           int
	QualityExact bool
	Codec        string
	CodecExact   bool
}

func selectVideo(play *PlayData, qualityFlag, codecPref string) (*VideoChoice, error) {
	if play == nil || play.Dash == nil || len(play.Dash.Video) == 0 {
		return nil, errors.New("没有可用的 DASH 视频轨")
	}
	reqQN, err := parseQuality(qualityFlag)
	if err != nil {
		return nil, err
	}
	avail := availableQualities(play)
	qn, exact := selectQualityQN(avail, reqQN)
	var candidates []DashStream
	for _, v := range play.Dash.Video {
		if v.ID == qn && v.MainURL() != "" {
			candidates = append(candidates, v)
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("画质 qn=%d 没有可用视频轨", qn)
	}
	pref, err := normalizeCodecPref(codecPref)
	if err != nil {
		return nil, err
	}
	order := codecPreferenceOrder(pref)
	var chosen *DashStream
	codecExact := true
	for oi, want := range order {
		var best *DashStream
		for i := range candidates {
			if codecName(candidates[i].Codecid, candidates[i].Codecs) == want {
				if best == nil || candidates[i].Bandwidth > best.Bandwidth {
					best = &candidates[i]
				}
			}
		}
		if best != nil {
			chosen = best
			if oi > 0 && pref != "auto" {
				codecExact = false
			}
			break
		}
	}
	if chosen == nil {
		// Unknown codecid fallback: pick highest bandwidth.
		best := candidates[0]
		for _, c := range candidates[1:] {
			if c.Bandwidth > best.Bandwidth {
				best = c
			}
		}
		chosen = &best
		codecExact = false
	}
	return &VideoChoice{
		Stream:       *chosen,
		QN:           qn,
		QualityExact: exact,
		Codec:        codecName(chosen.Codecid, chosen.Codecs),
		CodecExact:   codecExact,
	}, nil
}

func audioName(s DashStream) string {
	switch s.ID {
	case 30216:
		return "64K"
	case 30232:
		return "132K"
	case 30280:
		return "192K"
	case 30250:
		return "杜比全景声"
	case 30251:
		return "Hi-Res 无损"
	}
	return fmt.Sprintf("音轨 %d", s.ID)
}

type AudioChoice struct {
	Stream  DashStream
	Kind    string // normal | dolby | hires | none
	Label   string
	Warning string
}

func selectAudio(play *PlayData, pref string) (*AudioChoice, error) {
	p := strings.ToLower(strings.TrimSpace(pref))
	if p == "none" || p == "no" || p == "无" {
		return &AudioChoice{Kind: "none", Label: "无音频"}, nil
	}
	if play == nil || play.Dash == nil {
		return nil, errors.New("没有可用的音频轨")
	}
	normals := play.Dash.Audio
	var dolby []DashStream
	if play.Dash.Dolby != nil {
		dolby = play.Dash.Dolby.Audio
	}
	var hires *DashStream
	if play.Dash.Flac != nil && play.Dash.Flac.Audio.MainURL() != "" {
		a := play.Dash.Flac.Audio
		hires = &a
	}
	bestNormal := func() *DashStream {
		if len(normals) == 0 {
			return nil
		}
		best := normals[0]
		for _, a := range normals[1:] {
			if a.Bandwidth > best.Bandwidth {
				best = a
			}
		}
		return &best
	}
	if p == "" || p == "auto" || p == "best" || p == "自动" || p == "最高" {
		if b := bestNormal(); b != nil {
			return &AudioChoice{Stream: *b, Kind: "normal", Label: audioName(*b)}, nil
		}
		if len(dolby) > 0 {
			return &AudioChoice{Stream: dolby[0], Kind: "dolby", Label: audioName(dolby[0])}, nil
		}
		if hires != nil {
			return &AudioChoice{Stream: *hires, Kind: "hires", Label: audioName(*hires)}, nil
		}
		return nil, errors.New("该视频没有音频轨")
	}
	if p == "dolby" || p == "杜比" || p == "全景声" {
		if len(dolby) > 0 && dolby[0].MainURL() != "" {
			return &AudioChoice{Stream: dolby[0], Kind: "dolby", Label: audioName(dolby[0])}, nil
		}
		if b := bestNormal(); b != nil {
			return &AudioChoice{Stream: *b, Kind: "normal", Label: audioName(*b), Warning: "该视频没有杜比音轨，已回退到普通音轨"}, nil
		}
		return nil, errors.New("该视频没有杜比音轨，也没有普通音轨")
	}
	if p == "hires" || p == "hi-res" || p == "flac" || p == "无损" || p == "hiress" {
		if hires != nil {
			return &AudioChoice{Stream: *hires, Kind: "hires", Label: audioName(*hires)}, nil
		}
		if b := bestNormal(); b != nil {
			return &AudioChoice{Stream: *b, Kind: "normal", Label: audioName(*b), Warning: "该视频没有 Hi-Res 无损音轨，已回退到普通音轨"}, nil
		}
		return nil, errors.New("该视频没有 Hi-Res 音轨，也没有普通音轨")
	}
	wantID := 0
	switch p {
	case "64k", "30216":
		wantID = 30216
	case "132k", "30232":
		wantID = 30232
	case "192k", "30280":
		wantID = 30280
	default:
		if n, err := strconv.Atoi(p); err == nil {
			wantID = n
		} else {
			return nil, fmt.Errorf("不支持的音轨选项 %q（可用: auto/best/192k/132k/64k/dolby/hires/none 或音轨 id）", pref)
		}
	}
	for _, a := range normals {
		if a.ID == wantID && a.MainURL() != "" {
			return &AudioChoice{Stream: a, Kind: "normal", Label: audioName(a)}, nil
		}
	}
	if b := bestNormal(); b != nil {
		return &AudioChoice{Stream: *b, Kind: "normal", Label: audioName(*b), Warning: fmt.Sprintf("音轨 %d 不可用，已回退到 %s", wantID, audioName(*b))}, nil
	}
	return nil, fmt.Errorf("音轨 %d 不可用", wantID)
}

func formatBitrate(bw int64) string {
	if bw <= 0 {
		return "-"
	}
	if bw >= 1_000_000 {
		return fmt.Sprintf("%.2f Mbps", float64(bw)/1_000_000)
	}
	return fmt.Sprintf("%d kbps", bw/1000)
}

func formatSize(n int64) string {
	if n <= 0 {
		return "-"
	}
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)
	switch {
	case n >= GB:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(GB))
	case n >= MB:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(MB))
	case n >= KB:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(KB))
	}
	return fmt.Sprintf("%d B", n)
}

func formatDuration(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func qualityDescription(play *PlayData, qn int) string {
	if play != nil {
		for _, sf := range play.SupportFormats {
			if sf.Quality == qn {
				if sf.Description != "" {
					return sf.Description
				}
				if sf.DisplayDesc != "" {
					return sf.DisplayDesc
				}
			}
		}
		if len(play.AcceptQuality) == len(play.AcceptDesc) {
			for i, q := range play.AcceptQuality {
				if q == qn && play.AcceptDesc[i] != "" {
					return play.AcceptDesc[i]
				}
			}
		}
	}
	return qualityName(qn)
}

func printQuickQualitySummary(play *PlayData) {
	if play == nil || play.IsDRM {
		return
	}
	avail := availableQualities(play)
	if len(avail) == 0 {
		return
	}
	var names []string
	for _, q := range avail {
		names = append(names, fmt.Sprintf("qn=%d %s", q, qualityDescription(play, q)))
	}
	fmt.Println("可用清晰度（该视频 / 当前账号）: " + strings.Join(names, " / "))
	if vc, err := selectVideo(play, "best", "auto"); err == nil {
		fmt.Printf("默认 best 选择: qn=%d %s | %dx%d | %s fps | 编码=%s\n", vc.QN, qualityDescription(play, vc.QN), vc.Stream.Width, vc.Stream.Height, vc.Stream.FPS(), strings.ToUpper(vc.Codec))
	} else if len(play.SegmentURLs()) > 0 {
		fmt.Printf("默认 best 选择: qn=%d %s（MP4/FLV 分段流，共 %d 段）\n", play.Quality, qualityDescription(play, play.Quality), len(play.SegmentURLs()))
	}
	if play.IsPreview != 0 {
		fmt.Println("提示: 当前账号仅能获取试看片段（可能需要大会员/购买）")
	}
}

func printPlayFormats(res *Resolved, task *Task, play *PlayData, opts DownloadOptions) {
	title := task.GroupTitle
	if task.Label != "" {
		title += " [" + task.Label + "]"
	}
	if task.PartTitle != "" && task.PartTitle != task.GroupTitle {
		title += " " + task.PartTitle
	}
	fmt.Println("标题: " + title)
	if play.IsDRM {
		fmt.Println("警告: 该内容受 DRM 保护，本工具不支持下载加密 DRM 流")
	}
	if play.IsPreview != 0 {
		fmt.Println("警告: 当前账号只能获取试看片段（is_preview=1），完整内容可能需要大会员/购买")
	}
	avail := availableQualities(play)
	fmt.Println("可用清晰度:")
	for _, q := range avail {
		mark := " "
		if vc, err := selectVideo(play, opts.Quality, opts.Codec); err == nil && vc.QN == q {
			mark = "→"
		} else if play.Dash == nil && play.Quality == q {
			mark = "→"
		}
		fmt.Printf("  %s qn=%-3d %s\n", mark, q, qualityDescription(play, q))
	}
	if play.Dash != nil && len(play.Dash.Video) > 0 {
		// Deduplicate by (qn, codec) keeping highest bandwidth.
		type key struct {
			qn    int
			codec string
		}
		best := map[key]DashStream{}
		for _, v := range play.Dash.Video {
			if v.MainURL() == "" {
				continue
			}
			k := key{v.ID, codecName(v.Codecid, v.Codecs)}
			cur, ok := best[k]
			if !ok || v.Bandwidth > cur.Bandwidth {
				best[k] = v
			}
		}
		keys := make([]key, 0, len(best))
		for k := range best {
			keys = append(keys, k)
		}
		codecRank := func(c string) int {
			switch c {
			case "avc":
				return 0
			case "hevc":
				return 1
			case "av1":
				return 2
			}
			return 9
		}
		sort.Slice(keys, func(i, j int) bool {
			ri, rj := qualityRank(keys[i].qn), qualityRank(keys[j].qn)
			if ri < 0 {
				ri = 99
			}
			if rj < 0 {
				rj = 99
			}
			if ri != rj {
				return ri < rj
			}
			if keys[i].qn != keys[j].qn {
				return keys[i].qn > keys[j].qn
			}
			return codecRank(keys[i].codec) < codecRank(keys[j].codec)
		})
		vc, _ := selectVideo(play, opts.Quality, opts.Codec)
		fmt.Printf("视频轨 (%d 种组合):\n", len(keys))
		for _, k := range keys {
			s := best[k]
			mark := " "
			if vc != nil && vc.QN == s.ID && vc.Codec == k.codec {
				mark = "→"
			}
			sizeStr := ""
			if s.Size > 0 {
				sizeStr = " · " + formatSize(s.Size)
			}
			fmt.Printf("  %s qn=%d %s | %s | %dx%d | %s fps | %s%s\n",
				mark, s.ID, qualityDescription(play, s.ID), strings.ToUpper(k.codec),
				s.Width, s.Height, s.FPS(), formatBitrate(s.Bandwidth), sizeStr)
		}
	}
	printAudioFormats(play, opts.Audio)
	if play.Dash == nil {
		segs := play.SegmentURLs()
		if len(segs) > 0 {
			fmt.Printf("流格式: DASH 不可用，将使用 MP4/FLV 分段下载（共 %d 段，qn=%d）\n", len(segs), play.Quality)
			var total int64
			for _, s := range segs {
				total += s.Size
			}
			if total > 0 {
				fmt.Println("分段总大小: " + formatSize(total))
			}
		} else {
			fmt.Println("未找到可下载的视频流")
		}
	}
	if vc, err := selectVideo(play, opts.Quality, opts.Codec); err == nil {
		if !vc.QualityExact {
			fmt.Printf("选择预览: 请求画质 qn=%s 不可用，将回退到 qn=%d %s\n", opts.Quality, vc.QN, qualityDescription(play, vc.QN))
		}
		if !vc.CodecExact {
			fmt.Printf("选择预览: 请求编码 %s 不可用，将回退到 %s\n", opts.Codec, strings.ToUpper(vc.Codec))
		}
	}
}

func printAudioFormats(play *PlayData, audioPref string) {
	if play == nil || play.Dash == nil {
		return
	}
	ac, err := selectAudio(play, audioPref)
	if err != nil {
		fmt.Println("音频轨: 无")
		return
	}
	if ac.Kind == "none" {
		fmt.Println("音频轨: 已选择无音频")
		return
	}
	fmt.Printf("音频轨:\n")
	seen := map[int]bool{}
	var normals []DashStream
	for _, a := range play.Dash.Audio {
		if a.MainURL() == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		normals = append(normals, a)
	}
	sort.Slice(normals, func(i, j int) bool { return normals[i].Bandwidth > normals[j].Bandwidth })
	for _, a := range normals {
		mark := " "
		if ac.Kind == "normal" && ac.Stream.ID == a.ID {
			mark = "→"
		}
		fmt.Printf("  %s id=%d %s | %s | %s | %s\n", mark, a.ID, audioName(a), codecName(a.Codecid, a.Codecs), formatBitrate(a.Bandwidth), a.Mime())
	}
	if play.Dash.Dolby != nil {
		for _, a := range play.Dash.Dolby.Audio {
			if a.MainURL() == "" {
				continue
			}
			mark := " "
			if ac.Kind == "dolby" && ac.Stream.ID == a.ID {
				mark = "→"
			}
			fmt.Printf("  %s id=%d 杜比全景声 | %s | %s | %s\n", mark, a.ID, codecName(a.Codecid, a.Codecs), formatBitrate(a.Bandwidth), a.Mime())
		}
	}
	if play.Dash.Flac != nil && play.Dash.Flac.Audio.MainURL() != "" {
		a := play.Dash.Flac.Audio
		mark := " "
		if ac.Kind == "hires" {
			mark = "→"
		}
		fmt.Printf("  %s id=%d Hi-Res 无损 | %s | %s | %s\n", mark, a.ID, codecName(a.Codecid, a.Codecs), formatBitrate(a.Bandwidth), a.Mime())
	}
	if ac.Warning != "" {
		fmt.Println("提示: " + ac.Warning)
	}
}

// ---------- Subtitles ----------

var defaultSubtitleOrder = []string{"zh-CN", "zh-Hans", "zh-Hant", "zh-TW", "ai-zh", "zh"}

func selectSubtitles(subs []SubtitleItem, pref string) []SubtitleItem {
	if len(subs) == 0 {
		return nil
	}
	p := strings.TrimSpace(pref)
	if strings.EqualFold(p, "all") {
		return subs
	}
	if p != "" {
		for _, s := range subs {
			if strings.EqualFold(s.Lan, p) || strings.EqualFold(s.LanDoc, p) {
				return []SubtitleItem{s}
			}
		}
		for _, s := range subs {
			if strings.Contains(strings.ToLower(s.Lan), strings.ToLower(p)) || strings.Contains(s.LanDoc, p) {
				return []SubtitleItem{s}
			}
		}
		return nil
	}
	for _, want := range defaultSubtitleOrder {
		for _, s := range subs {
			if strings.EqualFold(s.Lan, want) {
				return []SubtitleItem{s}
			}
		}
	}
	for _, s := range subs {
		l := strings.ToLower(s.Lan)
		if strings.HasPrefix(l, "zh") || strings.Contains(s.LanDoc, "中文") {
			return []SubtitleItem{s}
		}
	}
	return []SubtitleItem{subs[0]}
}

func srtTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	ms := int64(math.Round(sec * 1000))
	h := ms / 3_600_000
	ms %= 3_600_000
	m := ms / 60_000
	ms %= 60_000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func subtitleToSRT(sb *SubtitleBody) string {
	if sb == nil {
		return ""
	}
	var b strings.Builder
	idx := 1
	for _, line := range sb.Body {
		content := strings.TrimSpace(line.Content)
		content = strings.ReplaceAll(content, "\r\n", "\n")
		content = strings.ReplaceAll(content, "\r", "\n")
		if content == "" {
			continue
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", idx, srtTime(line.From), srtTime(line.To), content)
		idx++
	}
	return b.String()
}

// ---------- No-cookie HTTP helpers (CDN, subtitles, covers, danmaku) ----------

const maxDecodedBodySize = 64 << 20

func readLimitedBody(r io.Reader) ([]byte, error) {
	out, err := io.ReadAll(io.LimitReader(r, maxDecodedBodySize+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxDecodedBodySize {
		return nil, errors.New("HTTP 响应解压后超过 64 MiB 上限")
	}
	return out, nil
}

func readDecodedBody(resp *http.Response) ([]byte, error) {
	enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	switch enc {
	case "gzip":
		gr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gr.Close()
		return readLimitedBody(gr)
	case "deflate":
		// Some Bilibili endpoints send raw DEFLATE (no zlib header).
		buf, err := readLimitedBody(resp.Body)
		if err != nil {
			return nil, err
		}
		if zr, err := zlib.NewReader(bytes.NewReader(buf)); err == nil {
			defer zr.Close()
			if out, err := readLimitedBody(zr); err == nil {
				return out, nil
			}
		}
		fr := flate.NewReader(bytes.NewReader(buf))
		defer fr.Close()
		return readLimitedBody(fr)
	}
	return readLimitedBody(resp.Body)
}

func (c *Client) fetchBytesNoCookie(ctx context.Context, rawURL, referer string, extra map[string]string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, sanitizeURL(rawURL))
	}
	return readDecodedBody(resp)
}

func fetchSubtitleBody(ctx context.Context, cl *Client, rawURL, referer string) (*SubtitleBody, error) {
	u := ensureHTTPS(rawURL)
	body, err := cl.fetchBytesNoCookie(ctx, u, referer, nil)
	if err != nil {
		return nil, err
	}
	var sb SubtitleBody
	if err := jsonUnmarshal(body, &sb); err != nil {
		return nil, err
	}
	return &sb, nil
}

func (c *Client) fetchDanmakuXML(ctx context.Context, cid int64, referer string) ([]byte, error) {
	u := fmt.Sprintf("https://comment.bilibili.com/%d.xml", cid)
	body, err := c.fetchBytesNoCookie(ctx, u, referer, nil)
	if err != nil {
		return nil, err
	}
	// Basic sanity check for XML.
	if len(body) == 0 || !strings.Contains(string(body[:min(len(body), 1024)]), "<?xml") {
		return nil, errors.New("弹幕响应不是有效的 XML")
	}
	return body, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
