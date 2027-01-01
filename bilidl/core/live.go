package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type LiveChoice struct {
	URL        string
	Protocol   string
	Format     string
	Codec      string
	QN         int
	QNName     string
	StreamTTL  int
	ExactQN    bool
	ExactCodec bool
	Warning    string
}

func parseLiveQN(s string, qnDescs []LiveQNDesc) (int, string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	v = strings.ReplaceAll(v, " ", "")
	switch v {
	case "", "best", "max", "最高", "自动", "原画":
		return 10000, "原画", nil
	case "dolby", "杜比", "全景声":
		return 30000, "杜比", nil
	case "4k", "4k超清":
		return 20000, "4K", nil
	case "2k", "2k超清":
		return 15000, "2K", nil
	case "bluray", "蓝光":
		return 400, "蓝光", nil
	case "ultra", "超清":
		return 250, "超清", nil
	case "hd", "高清":
		return 150, "高清", nil
	case "smooth", "流畅":
		return 80, "流畅", nil
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		for _, d := range qnDescs {
			if d.Qn == n && d.Desc != "" {
				return n, d.Desc, nil
			}
		}
		return n, fmt.Sprintf("qn=%d", n), nil
	}
	return 0, "", fmt.Errorf("不支持的直播清晰度 %q（可用: best/原画/dolby/4k/2k/bluray/ultra/hd/smooth 或 qn 数值，如 10000/400/250）", s)
}

func liveQNDesc(qn int, descs []LiveQNDesc) string {
	for _, d := range descs {
		if d.Qn == qn {
			return nonEmpty(d.Desc, fmt.Sprintf("qn=%d", qn))
		}
	}
	switch qn {
	case 30000:
		return "杜比"
	case 20000:
		return "4K"
	case 15000:
		return "2K"
	case 10000:
		return "原画"
	case 400:
		return "蓝光"
	case 250:
		return "超清"
	case 150:
		return "高清"
	case 80:
		return "流畅"
	}
	return fmt.Sprintf("qn=%d", qn)
}

func liveAvailableQNs(play *LivePlayURL) []int {
	seen := map[int]bool{}
	for _, s := range play.Stream {
		for _, f := range s.Format {
			for _, c := range f.Codec {
				if c.CurrentQN > 0 {
					seen[c.CurrentQN] = true
				}
				for _, q := range c.AcceptQN {
					if q > 0 {
						seen[q] = true
					}
				}
			}
		}
	}
	for _, d := range play.GQnDesc {
		if d.Qn > 0 && !seen[d.Qn] {
			// Only include descs that are likely achievable; keep them for display.
		}
	}
	var out []int
	for q := range seen {
		out = append(out, q)
	}
	// numeric descending: 30000 > 20000 > 15000 > 10000 > 400 > 250 > 150 > 80
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] > out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func liveHasQN(c LiveCodec, qn int) bool {
	if c.CurrentQN == qn {
		return true
	}
	for _, q := range c.AcceptQN {
		if q == qn {
			return true
		}
	}
	return false
}

func selectLiveChoice(play *LivePlayURL, requestedQN int, codecPref string) (*LiveChoice, error) {
	if play == nil || len(play.Stream) == 0 {
		return nil, errors.New("没有可用的直播流")
	}
	pref, err := normalizeCodecPref(codecPref)
	if err != nil {
		return nil, err
	}
	codecOrder := codecPreferenceOrder(pref)
	protoOrder := []string{"http_stream", "http_hls"}
	formatOrder := []string{"flv", "ts", "fmp4"}

	// Determine target qn among qualities actually present.
	var avail []int
	for _, s := range play.Stream {
		for _, f := range s.Format {
			for _, c := range f.Codec {
				if c.FullURL(true) != "" && (c.CurrentQN > 0 || len(c.AcceptQN) > 0) {
					q := c.CurrentQN
					if q == 0 && len(c.AcceptQN) > 0 {
						q = c.AcceptQN[0]
					}
					if q > 0 {
						avail = append(avail, q)
					}
				}
			}
		}
	}
	if len(avail) == 0 {
		return nil, errors.New("直播流信息为空（可能未开播或需要登录）")
	}
	// Live quality order is numeric descending (higher qn = higher quality).
	sortIntDescUnique := func(v []int) []int {
		seen := map[int]bool{}
		out := make([]int, 0, len(v))
		for _, x := range v {
			if !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
		for i := 0; i < len(out); i++ {
			for j := i + 1; j < len(out); j++ {
				if out[j] > out[i] {
					out[i], out[j] = out[j], out[i]
				}
			}
		}
		return out
	}
	avail = sortIntDescUnique(avail)
	target := requestedQN
	exactQN := true
	found := false
	for _, q := range avail {
		if q == requestedQN {
			found = true
			break
		}
	}
	if !found {
		// Pick highest available <= requested; if none, highest available overall.
		best := 0
		for _, q := range avail {
			if q <= requestedQN && q > best {
				best = q
			}
		}
		if best == 0 {
			best = avail[0]
		}
		target = best
		exactQN = false
	}

	var chosen *LiveChoice
	// Pass 0: exact target qn; Pass 1: codecs accepting target qn; Pass 2: any fallback
	// (e.g. preferred codec doesn't offer the chosen quality at this room).
	for pass := 0; pass < 3 && chosen == nil; pass++ {
		for _, proto := range protoOrder {
			for _, codecNamePref := range codecOrder {
				for _, formatName := range formatOrder {
					for _, s := range play.Stream {
						if s.ProtocolName != proto {
							continue
						}
						for _, f := range s.Format {
							if f.FormatName != formatName {
								continue
							}
							for _, c := range f.Codec {
								if liveCodecName(c) != codecNamePref {
									continue
								}
								u := c.FullURL(true)
								if u == "" {
									continue
								}
								if pass == 0 && c.CurrentQN != target {
									continue
								}
								if pass == 1 && target != 0 && !liveHasQN(c, target) && c.CurrentQN != target {
									continue
								}
								qn := c.CurrentQN
								if qn == 0 {
									qn = target
								}
								ttl := 0
								if len(c.URLInfo) > 0 {
									ttl = c.URLInfo[0].StreamTTL
								}
								exactCodec := liveCodecName(c) == pref || pref == "auto"
								chosen = &LiveChoice{
									URL:        u,
									Protocol:   proto,
									Format:     formatName,
									Codec:      liveCodecName(c),
									QN:         qn,
									QNName:     liveQNDesc(qn, play.GQnDesc),
									StreamTTL:  ttl,
									ExactQN:    exactQN && qn == requestedQN,
									ExactCodec: exactCodec,
								}
								break
							}
							if chosen != nil {
								break
							}
						}
						if chosen != nil {
							break
						}
					}
					if chosen != nil {
						break
					}
				}
				if chosen != nil {
					break
				}
			}
			if chosen != nil {
				break
			}
		}
	}
	if chosen == nil {
		return nil, errors.New("未找到可用的直播流地址")
	}
	if !chosen.ExactQN {
		chosen.Warning = fmt.Sprintf("请求清晰度 qn=%d 不可用，已回退到 qn=%d %s", requestedQN, chosen.QN, chosen.QNName)
	}
	return chosen, nil
}

func liveCodecName(c LiveCodec) string {
	switch strings.ToLower(strings.TrimSpace(c.CodecName)) {
	case "avc", "h264", "h.264":
		return "avc"
	case "hevc", "h265", "h.265":
		return "hevc"
	case "av1", "av01":
		return "av1"
	}
	return strings.ToLower(c.CodecName)
}

func printLiveFormats(ctx context.Context, cl *Client, res *Resolved, task *Task, opts DownloadOptions) error {
	lt := task.Live
	if lt == nil {
		return errors.New("直播信息为空")
	}
	if lt.Status == 0 && !opts.WaitLive {
		return errors.New("直播间当前未开播（可加 --wait-live 等待开播）")
	}
	qnReq, _, err := parseLiveQN(opts.Quality, nil)
	if err != nil {
		return err
	}
	if lt.Status == 0 && opts.WaitLive {
		if err := waitLiveOnline(ctx, cl, lt, opts.PollIntervalSec); err != nil {
			return err
		}
	}
	resp, err := fetchLivePlayInfo(ctx, cl, lt.RoomID, qnReq)
	if err != nil {
		return err
	}
	play := resp.Data.PlayurlInfo.Playurl
	logInfoln("标题: " + res.Title)
	logInfoln("类型: 直播")
	if lt.Anchor != "" {
		logInfoln("主播: " + lt.Anchor)
	}
	logInfof("直播间: %d | 状态: %s\n", lt.RoomID, liveStatusText(lt.Status))
	if len(play.GQnDesc) > 0 {
		logInfoln("清晰度说明:")
		for _, d := range play.GQnDesc {
			logInfof("  qn=%-5d %s\n", d.Qn, d.Desc)
		}
	}
	logInfoln("直播流:")
	seen := map[string]bool{}
	for _, s := range play.Stream {
		for _, f := range s.Format {
			for _, c := range f.Codec {
				key := fmt.Sprintf("%s|%s|%s|%d", s.ProtocolName, f.FormatName, liveCodecName(c), c.CurrentQN)
				if seen[key] {
					continue
				}
				seen[key] = true
				logInfof("  %s / %s / %s | current_qn=%d (%s) | accept_qn=%v | 可用地址=%d\n",
					s.ProtocolName, f.FormatName, strings.ToUpper(liveCodecName(c)), c.CurrentQN, liveQNDesc(c.CurrentQN, play.GQnDesc), c.AcceptQN, len(c.URLInfo))
			}
		}
	}
	choice, err := selectLiveChoice(play, qnReq, opts.Codec)
	if err != nil {
		return err
	}
	if choice.Warning != "" {
		logInfoln("提示: " + choice.Warning)
	}
	logInfof("选择预览: %s / %s / %s | qn=%d %s\n", choice.Protocol, choice.Format, strings.ToUpper(choice.Codec), choice.QN, choice.QNName)
	return nil
}

func waitLiveOnline(ctx context.Context, cl *Client, lt *LiveTask, pollSec int) error {
	if pollSec < 3 {
		pollSec = 10
	}
	logInfof("直播间未开播，等待开播（每 %d 秒检查一次，Ctrl+C 取消）…\n", pollSec)
	ticker := time.NewTicker(time.Duration(pollSec) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_, _, status, err := cl.getInfoByRoom(ctx, lt.RoomID)
			if err != nil {
				continue
			}
			if status == 1 || status == 2 {
				lt.Status = status
				logInfoln("检测到直播已开始: " + liveStatusText(status))
				return nil
			}
		}
	}
}

func processLiveItem(ctx context.Context, cl *Client, item runItem, opts DownloadOptions, explicitFile bool, progress *downloadProgress) error {
	lt := item.task.Live
	if lt == nil {
		return errors.New("直播信息为空")
	}
	if opts.ListFormats {
		if err := printLiveFormats(ctx, cl, item.res, item.task, opts); err != nil {
			return err
		}
		logInfoln()
		return nil
	}
	if lt.Status == 0 {
		if !opts.WaitLive {
			return errors.New("主播未开播；稍后再试，或加 --wait-live 等待开播")
		}
		progress.stage("preparing", "正在等待直播开播…")
		// Refresh status while waiting.
		if err := waitLiveOnline(ctx, cl, lt, opts.PollIntervalSec); err != nil {
			return err
		}
	}
	qnReq, _, err := parseLiveQN(opts.Quality, nil)
	if err != nil {
		return err
	}
	// First query; if requested qn isn't available the API still returns lower current_qn streams.
	resp, err := fetchLivePlayInfo(ctx, cl, lt.RoomID, qnReq)
	if err != nil {
		return err
	}
	play := resp.Data.PlayurlInfo.Playurl
	choice, err := selectLiveChoice(play, qnReq, opts.Codec)
	if err != nil {
		return err
	}
	logDebugf("直播流选择: qn=%d %s | %s/%s/%s", choice.QN, choice.QNName, choice.Protocol, choice.Format, strings.ToUpper(choice.Codec))
	if choice.Warning != "" {
		logInfoln("  提示: " + choice.Warning)
	}
	if !choice.ExactCodec {
		logInfof("  提示: 请求编码 %q 不可用，已回退到 %s\n", opts.Codec, strings.ToUpper(choice.Codec))
	}

	// Determine output path.
	now := time.Now()
	var finalPath, basePath, tmpDir string
	if explicitFile {
		finalPath = opts.Output
		dir := filepath.Dir(finalPath)
		stem := strings.TrimSuffix(filepath.Base(finalPath), filepath.Ext(finalPath))
		basePath = filepath.Join(dir, stem)
		tmpDir = filepath.Join(dir, ".bilidl-tmp", sanitizeFilename(stem))
	} else {
		outRoot := strings.TrimSpace(opts.Output)
		if outRoot == "" {
			outRoot = "downloads"
		}
		anchor := lt.Anchor
		if anchor == "" {
			anchor = fmt.Sprintf("uid%d", lt.UID)
		}
		stem := fmt.Sprintf("live_%s_%d_%s", sanitizeFilename(truncRunes(anchor, 24)), lt.RoomID, now.Format("20060102-150405"))
		finalPath = filepath.Join(outRoot, stem+".mp4")
		if _, err := os.Stat(finalPath); err == nil {
			// extremely unlikely same-second collision; add suffix
			finalPath = filepath.Join(outRoot, stem+"_"+strconv.FormatInt(now.UnixNano()%1000, 10)+".mp4")
		}
		basePath = filepath.Join(outRoot, stem)
		tmpDir = filepath.Join(outRoot, ".bilidl-tmp", stem)
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	used := false
	defer func() {
		if used && !opts.KeepTemp {
			_ = os.RemoveAll(tmpDir)
			_ = os.Remove(filepath.Dir(tmpDir))
		}
	}()

	if st, err := os.Stat(finalPath); err == nil && st.Size() > 0 && !opts.Overwrite {
		setItemOutcome(item, []string{finalPath}, true)
		logInfof("已存在，跳过: %s（使用 --overwrite 覆盖）\n", finalPath)
		return nil
	}
	logInfof("  清晰度: qn=%d %s | 流: %s/%s/%s\n", choice.QN, choice.QNName, choice.Protocol, choice.Format, strings.ToUpper(choice.Codec))
	if opts.Duration > 0 {
		logInfof("  录制: %s（时长 %s）\n", finalPath, opts.Duration)
	} else {
		logInfof("  录制: %s（按 Ctrl+C 结束录制）\n", finalPath)
	}

	// Optional cover download (live event cover).
	if opts.Cover && item.task.Cover != "" {
		ext := ".jpg"
		if strings.HasSuffix(strings.ToLower(strings.Split(item.task.Cover, "?")[0]), ".png") {
			ext = ".png"
		}
		coverPath := basePath + ext
		if b, err := cl.fetchBytesNoCookie(ctx, item.task.Cover, item.task.PageURL, nil); err == nil {
			if os.WriteFile(coverPath, b, 0o644) == nil {
				logInfoln("  封面已保存: " + coverPath)
			}
		} else {
			logInfof("  封面: 下载失败: %v\n", err)
		}
	}

	recExt := ".ts"
	muxer := "mpegts"
	if opts.LiveFormat == "flv" {
		recExt = ".flv"
		muxer = "flv"
	}
	useSegment := opts.SegmentMinutes > 0 && !explicitFile
	recPath := filepath.Join(tmpDir, "record"+recExt)
	recPattern := filepath.Join(tmpDir, "record%03d"+recExt)

	headers := fmt.Sprintf("Referer: %s\r\nOrigin: https://live.bilibili.com\r\n", lt.PageURL)
	args := []string{
		"-y", "-hide_banner", "-loglevel", "warning", "-stats",
		"-user_agent", cl.ua,
		"-headers", headers,
		"-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5",
		"-i", choice.URL,
	}
	if opts.Duration > 0 {
		args = append(args, "-t", strconv.FormatFloat(opts.Duration.Seconds(), 'f', -1, 64))
	}
	if useSegment {
		args = append(args, "-c", "copy", "-f", "segment",
			"-segment_time", strconv.Itoa(opts.SegmentMinutes*60),
			"-reset_timestamps", "1", "-segment_format", muxer, recPattern)
		logInfof("  分段录制: 每 %d 分钟一段\n", opts.SegmentMinutes)
	} else {
		args = append(args, "-c", "copy", "-f", muxer, recPath)
	}

	cmd := exec.Command(cl.ffmpeg, args...)
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("创建 ffmpeg 控制管道失败: %w", err)
	}
	cmd.Stdout = newLogFilterWriter(os.Stdout)
	cmd.Stderr = newLogFilterWriter(os.Stderr)
	cmd.Stdin = stdinR
	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return fmt.Errorf("启动 ffmpeg 录制失败: %w", err)
	}
	_ = stdinR.Close() // child owns its dup; close parent copy
	defer stdinW.Close()
	recStart := time.Now()
	stopTick := make(chan struct{})
	if progress != nil && progress.jsonEnabled() {
		progress.liveUpdate(0, 0, opts.Duration, true)
		go func() {
			ticker := time.NewTicker(400 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopTick:
					return
				case <-ticker.C:
					var size int64
					if useSegment {
						if files, _ := filepath.Glob(strings.ReplaceAll(recPattern, "%03d", "*")); len(files) > 0 {
							for _, f := range files {
								if st, err := os.Stat(f); err == nil {
									size += st.Size()
								}
							}
						}
					} else if st, err := os.Stat(recPath); err == nil {
						size = st.Size()
					}
					progress.liveUpdate(size, time.Since(recStart), opts.Duration, false)
				}
			}
		}()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var runErr error
	interrupted := false
	select {
	case runErr = <-done:
		// ffmpeg exited on its own (duration reached or stream ended).
	case <-ctx.Done():
		interrupted = true
		logInfoln("\n  收到中断信号，正在结束录制…")
		// ffmpeg 的交互命令 q 在 Windows 与 Unix 上都能让它写完文件尾并正常退出；
		// Process.Signal(os.Interrupt) 在 Windows 上不支持，之前会白等 8 秒后被强杀。
		_, werr := stdinW.WriteString("q\n")
		_ = stdinW.Close()
		if werr != nil {
			_ = cmd.Process.Signal(os.Interrupt)
		}
		select {
		case runErr = <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			runErr = <-done
		}
	}
	if progress != nil && progress.jsonEnabled() {
		close(stopTick)
	}
	_ = interrupted

	if useSegment {
		files, _ := filepath.Glob(strings.ReplaceAll(recPattern, "%03d", "*"))
		sort.Strings(files)
		var total int64
		for _, f := range files {
			if st, err := os.Stat(f); err == nil {
				total += st.Size()
			}
		}
		if len(files) == 0 || total == 0 {
			if runErr != nil && !interrupted {
				return fmt.Errorf("录制失败: %v", runErr)
			}
			return errors.New("录制未产生有效文件（可能直播流不可用或立刻中断）")
		}
		finalExt := strings.ToLower(filepath.Ext(finalPath))
		stem := strings.TrimSuffix(finalPath, filepath.Ext(finalPath))
		var outputs []string
		for i, f := range files {
			outPath := fmt.Sprintf("%s_part%03d%s", stem, i+1, filepath.Ext(finalPath))
			if _, err := os.Stat(outPath); err == nil && !opts.Overwrite {
				outPath = uniquePathForRename(outPath)
			}
			if finalExt == recExt && (finalExt == ".ts" || finalExt == ".flv") {
				if err := os.Rename(f, outPath); err != nil {
					return fmt.Errorf("移动分段录制文件失败: %w", err)
				}
			} else {
				logInfof("  正在调用 ffmpeg 封装分段 %d/%d…\n", i+1, len(files))
				rargs := []string{"-y", "-i", f, "-c", "copy"}
				if finalExt == ".mp4" || finalExt == ".m4v" || finalExt == ".mov" {
					rargs = append(rargs, "-movflags", "+faststart")
				}
				if err := runFFmpegAtomic(context.Background(), cl.ffmpeg, rargs, outPath); err != nil {
					return fmt.Errorf("封装分段 %d 失败: %w（原始录制保留在 %s）", i+1, err, f)
				}
			}
			outputs = append(outputs, outPath)
			setItemOutcome(item, outputs, false)
			logInfof("完成: %s (%s)\n", outPath, fileSizeString(outPath))
		}
		if opts.SaveInfo {
			info := map[string]any{
				"type": "live", "title": lt.Title, "anchor": lt.Anchor,
				"room_id": lt.RoomID, "uid": lt.UID, "page_url": lt.PageURL,
				"output_files": outputs, "segments": len(outputs),
				"quality_qn": choice.QN, "quality_name": choice.QNName,
			}
			if b, err := jsonMarshalIndent(info); err == nil {
				_ = os.WriteFile(basePath+".json", b, 0o644)
			}
		}
		setItemOutcome(item, outputs, false)
		setItemLiveDuration(item, int64(time.Since(recStart).Seconds()))
		used = true
		return nil
	}
	st, statErr := os.Stat(recPath)
	if statErr != nil || st.Size() == 0 {
		if runErr != nil && !interrupted {
			return fmt.Errorf("录制失败: %v", runErr)
		}
		return errors.New("录制未产生有效文件（可能直播流不可用或立刻中断）")
	}
	if runErr != nil && !interrupted {
		logInfof("  警告: ffmpeg 退出异常（%v），尝试封装已录制内容\n", runErr)
	}

	// Post-process: rename if extension matches, otherwise remux/copy to final container.
	finalExt := strings.ToLower(filepath.Ext(finalPath))
	if finalExt == recExt && (finalExt == ".ts" || finalExt == ".flv") {
		if err := os.Rename(recPath, finalPath); err != nil {
			return fmt.Errorf("移动录制文件失败: %w", err)
		}
	} else {
		logInfof("  录制已结束（%s），正在调用 ffmpeg 封装为 %s…\n", fileSizeString(recPath), strings.ToUpper(strings.TrimPrefix(finalExt, ".")))
		progress.stage("merge", "正在封装录制文件…")
		remuxCtx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		rargs := []string{"-i", recPath, "-c", "copy"}
		if finalExt == ".mp4" || finalExt == ".m4v" || finalExt == ".mov" {
			rargs = append(rargs, "-movflags", "+faststart")
		}
		if err := runFFmpegAtomic(remuxCtx, cl.ffmpeg, rargs, finalPath); err != nil {
			return fmt.Errorf("封装录制文件失败: %w（原始录制保留在 %s）", err, recPath)
		}
	}
	if opts.SaveInfo {
		info := map[string]any{
			"type":         "live",
			"title":        lt.Title,
			"anchor":       lt.Anchor,
			"room_id":      lt.RoomID,
			"uid":          lt.UID,
			"live_time":    lt.LiveTime,
			"area":         lt.Area,
			"page_url":     lt.PageURL,
			"output_file":  finalPath,
			"quality_qn":   choice.QN,
			"quality_name": choice.QNName,
			"protocol":     choice.Protocol,
			"format":       choice.Format,
			"codec":        choice.Codec,
			"duration_sec": opts.Duration.Seconds(),
		}
		if b, err := jsonMarshalIndent(info); err == nil {
			_ = os.WriteFile(basePath+".json", b, 0o644)
		}
	}
	setItemOutcome(item, []string{finalPath}, false)
	setItemLiveDuration(item, int64(time.Since(recStart).Seconds()))
	used = true
	logInfof("完成: %s (%s)\n", finalPath, fileSizeString(finalPath))
	return nil
}
