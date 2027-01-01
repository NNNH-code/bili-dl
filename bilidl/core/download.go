package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

type DownloadOptions struct {
	All           bool
	PartSpec      string
	IncludeExtras bool
	Quality       string
	Codec         string
	Audio         string
	AudioOnly     bool
	Container     string
	AudioFormat   string
	Output        string
	Subtitle      bool
	SubLang       string
	EmbedSubtitle bool
	Cover         bool
	Danmaku       bool
	SaveInfo      bool
	ListFormats   bool
	Jobs          int
	Retries       int
	Overwrite     bool
	KeepTemp      bool
	Duration      time.Duration
	LiveFormat    string
	WaitLive      bool
	// WaitLiveExplicit marks --wait-live as explicitly requested (not merely a
	// default loaded from settings.json), so VOD downloads can ignore the
	// global live preference instead of failing validation.
	WaitLiveExplicit bool

	// Naming / storage defaults (settings.json)
	Template      string
	FolderMode    string
	Conflict      string
	Dedupe        bool
	TempDir       string
	DanmakuFormat string

	// Tuning defaults (settings.json)
	Segments          int
	SpeedLimitKB      int
	DiskWarnGB        int
	TimeoutSec        int
	NoQualityFallback bool

	// Live defaults (settings.json)
	SegmentMinutes  int
	PollIntervalSec int
	StopOnError     bool

	// SuppressWebhook lets an embedding frontend (Android) publish files to
	// scoped storage first and send the webhook with final public paths.
	SuppressWebhook bool

	// DeferDedupe keeps successfully downloaded tasks in a pending list instead
	// of immediately marking them downloaded. Embedding frontends commit them
	// only after publishing files to public storage.
	DeferDedupe   bool
	onTaskSuccess func(*Task, string)
	onTaskSkipped func(*Task, string)

	// 供选项联动校验使用：记录用户是否显式传了某个默认值相同的参数。
	LiveFormatExplicit bool
	QualityExplicit    bool
	CodecExplicit      bool

	// claims reserves final output paths across concurrent workers.
	claims *pathClaimer
}

type pathClaimer struct {
	mu   sync.Mutex
	used map[string]bool
}

func newPathClaimer() *pathClaimer { return &pathClaimer{used: map[string]bool{}} }

func (c *pathClaimer) claim(path string) string {
	if c == nil {
		return path
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.used[path] {
		c.used[path] = true
		return path
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 1; i < 10000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !c.used[cand] {
			c.used[cand] = true
			return cand
		}
	}
	cand := fmt.Sprintf("%s (%d)%s", stem, time.Now().UnixNano(), ext)
	c.used[cand] = true
	return cand
}

func defaultDownloadOptions() DownloadOptions {
	return DownloadOptions{
		Quality:         "best",
		Codec:           "auto",
		Audio:           "auto",
		Output:          "downloads",
		Jobs:            1,
		Retries:         3,
		LiveFormat:      "ts",
		Template:        "",
		FolderMode:      "uploader",
		Conflict:        "skip",
		DanmakuFormat:   "xml",
		Segments:        1,
		SpeedLimitKB:    0,
		DiskWarnGB:      2,
		TimeoutSec:      45,
		PollIntervalSec: 10,
	}
}

var reBVIDFind = regexp.MustCompile(`BV[0-9A-Za-z]{10}`)

func jsonUnmarshal(b []byte, v any) error {
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("解析 JSON 失败: %w", err)
	}
	return nil
}

func jsonMarshalIndent(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ---------- ffmpeg ----------

func findFFmpeg(configured string) (string, error) {
	name := strings.TrimSpace(configured)
	if name == "" {
		name = "ffmpeg"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("未找到 ffmpeg（可执行文件: %s）", name)
	}
	return p, nil
}

func ffmpegVersion(ff string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ff, "-version").Output()
	if err != nil {
		return "版本未知"
	}
	line := strings.SplitN(string(out), "\n", 2)[0]
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "ffmpeg version ") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			return fields[2]
		}
	}
	return truncRunes(line, 60)
}

func ffmpegMissingHelp() string {
	return "ffmpeg 是本工具的必需依赖，请先安装并加入 PATH：\n" +
		"  Windows: winget install Gyan.FFmpeg  （或 choco install ffmpeg / scoop install ffmpeg）\n" +
		"  macOS:   brew install ffmpeg\n" +
		"  Ubuntu:  sudo apt install ffmpeg\n" +
		"安装后运行 `ffmpeg -version` 验证；也可用 --ffmpeg 指定完整路径。"
}

func requireFFmpeg(configured string) (string, error) {
	ff, err := findFFmpeg(configured)
	if err != nil {
		return "", errors.New(err.Error() + "\n" + ffmpegMissingHelp())
	}
	return ff, nil
}

func runFFmpeg(ctx context.Context, ff string, args []string) error {
	logDebugf("执行 ffmpeg: %s %s", ff, strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, ff, append([]string{"-y", "-hide_banner", "-loglevel", "error", "-nostdin"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 1500 {
			msg = msg[len(msg)-1500:]
		}
		if msg != "" {
			return fmt.Errorf("ffmpeg 执行失败: %v: %s", err, msg)
		}
		return fmt.Errorf("ffmpeg 执行失败: %w", err)
	}
	return nil
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// ---------- Download engine ----------

func normalizeMediaURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return u
}

type contentRange struct {
	Start, End, Total int64
	Valid             bool
}

// parseContentRange parses "bytes start-end/total" strictly.
func parseContentRange(v string) contentRange {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(strings.ToLower(v), "bytes ") {
		return contentRange{}
	}
	rest := strings.TrimSpace(v[len("bytes "):])
	slash := strings.IndexByte(rest, '/')
	dash := strings.IndexByte(rest, '-')
	if slash <= 0 || dash <= 0 || dash > slash {
		return contentRange{}
	}
	start, err1 := strconv.ParseInt(strings.TrimSpace(rest[:dash]), 10, 64)
	end, err2 := strconv.ParseInt(strings.TrimSpace(rest[dash+1:slash]), 10, 64)
	total, err3 := strconv.ParseInt(strings.TrimSpace(rest[slash+1:]), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || start < 0 || end < start || total <= end {
		return contentRange{}
	}
	return contentRange{Start: start, End: end, Total: total, Valid: true}
}

func parseContentRangeTotal(v string) int64 {
	if cr := parseContentRange(v); cr.Valid {
		return cr.Total
	}
	// bytes 100-199/2000
	if v == "" {
		return 0
	}
	parts := strings.SplitN(v, "/", 2)
	if len(parts) != 2 {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// downloadFile downloads urls into dest with resume support (.part) and retries.
func downloadFile(ctx context.Context, cl *Client, urls []string, dest, referer, label string, retries int, progress *downloadProgress, rng progressRange) error {
	if len(urls) == 0 {
		return fmt.Errorf("%s: 下载地址为空", label)
	}
	if st, err := os.Stat(dest); err == nil && st.Size() > 0 {
		return nil // already downloaded in temp dir
	}
	if retries < 0 {
		retries = 0
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := dest + ".part"
	if cl != nil && cl.segments > 1 {
		if ok, err := trySegmentedDownload(ctx, cl, urls, dest, referer, label, retries, progress, rng); ok {
			if err != nil {
				return err
			}
			return nil
		}
	}

	// Prefer a reachable public CDN mirror; if none responds in the probe
	// window, fall back to Bilibili's returned URLs (PCDN/others) in order.
	streamURLs := orderedStreamURLs(ctx, cl, urls, referer)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	var lastErr error
	attempts := retries + 1
	for attempt := 0; attempt < attempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logDebugf("%s: 第 %d/%d 次尝试", label, attempt+1, attempts)
		rawURL := normalizeMediaURL(streamURLs[attempt%len(streamURLs)])
		err := downloadOnce(ctx, cl, rawURL, part, referer, label, progress, rng)
		if err == nil {
			if err := os.Rename(part, dest); err != nil {
				return fmt.Errorf("重命名下载文件失败: %w", err)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = err
		// Risk-control/expired-login errors won't fix themselves with the same
		// account; let the outer failover wrapper rotate accounts immediately.
		if cl != nil && cl.hasAlternateAccount() && IsAccountFailoverError(err) {
			break
		}
		if attempt+1 < attempts {
			wait := cl.retryWait(attempt + 1)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	return fmt.Errorf("%s 下载失败（已重试 %d 次）: %w", label, retries, lastErr)
}

func downloadOnce(ctx context.Context, cl *Client, rawURL, partPath, referer, label string, progress *downloadProgress, rng progressRange) error {
	var offset int64
	if st, err := os.Stat(partPath); err == nil {
		offset = st.Size()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", cl.ua)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if offset > 0 {
		logDebugf("%s: 从 %s 处断点续传", label, formatSize(offset))
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		// If server says our range is beyond EOF, re-check whether the part is already complete.
		if offset > 0 {
			if cr := parseContentRange(resp.Header.Get("Content-Range")); cr.Valid && offset >= cr.Total {
				return nil
			}
			// Corrupt / stale part: truncate and retry.
			_ = os.Remove(partPath)
			return errors.New("服务器返回 416，已清理临时文件，将重试")
		}
		return errors.New("HTTP 416")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	flags := os.O_CREATE | os.O_WRONLY
	appendMode := false
	var total int64
	if resp.StatusCode == http.StatusPartialContent {
		cr := parseContentRange(resp.Header.Get("Content-Range"))
		if !cr.Valid {
			_ = os.Remove(partPath)
			return fmt.Errorf("服务器返回了无效的 Content-Range: %q", resp.Header.Get("Content-Range"))
		}
		if offset > 0 {
			if cr.Start != offset {
				// Range mismatch: never append bytes belonging to a different offset.
				_ = os.Remove(partPath)
				return fmt.Errorf("断点续传区间不匹配: 期望从 %d 开始，服务器返回 %d-%d", offset, cr.Start, cr.End)
			}
			if cr.Total <= offset {
				return nil
			}
			flags |= os.O_APPEND
			appendMode = true
		} else {
			if cr.Start != 0 {
				_ = os.Remove(partPath)
				return fmt.Errorf("服务器返回的分片起始位置不是 0: %d", cr.Start)
			}
			flags |= os.O_TRUNC
		}
		total = cr.Total
		expectedLen := cr.End - cr.Start + 1
		if resp.ContentLength >= 0 && resp.ContentLength != expectedLen {
			_ = os.Remove(partPath)
			return fmt.Errorf("Content-Length 与 Content-Range 不一致: %d != %d", resp.ContentLength, expectedLen)
		}
		if !appendMode {
			offset = 0
		}
	} else {
		// 200 ignores Range (or was a normal first request): always restart at 0.
		flags |= os.O_TRUNC
		offset = 0
		if resp.ContentLength >= 0 {
			total = resp.ContentLength
		}
	}
	if appendMode && total > 0 && offset >= total {
		// Already complete.
		return nil
	}

	f, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		return err
	}
	fp := progress.newFileProgress(label, rng, offset, total)
	buf := make([]byte, 256*1024)
	written := int64(0)
	var copyErr error
	started := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			written += int64(n)
			fp.report(offset+written, false)
			if limitKB := cl.speedLimitKB; limitKB > 0 {
				allowed := time.Duration(float64(written)/float64(limitKB*1024)*float64(time.Second)) - time.Since(started)
				if allowed > 0 {
					timer := time.NewTimer(allowed)
					select {
					case <-ctx.Done():
						timer.Stop()
						copyErr = ctx.Err()
					case <-timer.C:
					}
					if copyErr != nil {
						break
					}
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				copyErr = rerr
			}
			break
		}
	}
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if resp.ContentLength >= 0 && written != resp.ContentLength {
		return fmt.Errorf("下载不完整: 收到 %d / %d 字节", written, resp.ContentLength)
	}
	if total > 0 && offset+written != total {
		// Keep the partial file so a later retry can resume, but do not treat it
		// as a completed stream.
		return fmt.Errorf("下载长度不一致: 已写入 %d / %d 字节", offset+written, total)
	}
	if offset+written == 0 {
		return errors.New("下载内容为空")
	}
	if fp != nil {
		fp.cur = offset + written
		fp.done()
	}
	return nil
}

// ---------- Filenames ----------

// Keep names below common 255-byte filename limits (Chinese chars are 3 bytes
// in UTF-8). Leave room for a ".mp4" extension and conflict suffixes.
const maxFilenameBytes = 200

// truncateFilenameBytes removes whole runes from the end until s fits in
// maxBytes, never splitting a UTF-8 character or leaving a trailing ". ".
func truncateFilenameBytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	for len(s) > maxBytes {
		r := []rune(s)
		if len(r) <= 1 {
			return ""
		}
		s = strings.TrimRight(string(r[:len(r)-1]), ". ")
	}
	return s
}

func sanitizeFilename(s string) string {
	s = strings.TrimSpace(s)
	repl := strings.NewReplacer(
		"<", "_", ">", "_", ":", "_", `"`, "_", "/", "_", `\`, "_", "|", "_", "?", "_", "*", "_",
		"\n", " ", "\r", " ", "\t", " ",
	)
	s = repl.Replace(s)
	var sb strings.Builder
	for _, r := range s {
		if r < 32 || r == 127 {
			continue
		}
		sb.WriteRune(r)
	}
	s = strings.Join(strings.Fields(sb.String()), " ")
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return "untitled"
	}
	upper := strings.ToUpper(s)
	base := upper
	if i := strings.Index(upper, "."); i >= 0 {
		base = upper[:i]
	}
	reserved := map[string]bool{
		"CON": true, "PRN": true, "AUX": true, "NUL": true,
		"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
		"COM6": true, "COM7": true, "COM8": true, "COM9": true,
		"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
		"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	}
	if reserved[base] {
		s = "_" + s
	}
	s = truncateFilenameBytes(s, maxFilenameBytes)
	if s == "" {
		return "untitled"
	}
	return s
}

func isMediaExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".mkv", ".m4v", ".mov", ".m4a", ".flac", ".mp3", ".aac", ".wav", ".ts", ".flv":
		return true
	}
	return false
}

// audioCodecArgs returns ffmpeg output mapping/codec args for an audio-only output path.
func audioCodecArgs(outPath string) []string {
	switch strings.ToLower(filepath.Ext(outPath)) {
	case ".flac":
		return []string{"-vn", "-c:a", "flac"}
	case ".mp3":
		return []string{"-vn", "-c:a", "libmp3lame", "-b:a", "320k"}
	case ".wav":
		return []string{"-vn", "-c:a", "pcm_s16le"}
	case ".aac":
		return []string{"-vn", "-c:a", "aac", "-b:a", "256k"}
	default:
		return []string{"-vn", "-c:a", "copy"}
	}
}

// taskIdentity returns a stable identifier (BV/av/cid) so same-title videos do
// not collide in the default naming scheme or share temp directories.
func taskIdentity(task *Task) string {
	if task == nil {
		return ""
	}
	if task.Meta != nil {
		if v := strings.TrimSpace(fmt.Sprintf("%v", task.Meta["bvid"])); v != "" && v != "<nil>" {
			return v
		}
		if v := metaInt64(task.Meta, "aid"); v > 0 {
			return "av" + strconv.FormatInt(v, 10)
		}
		if v := metaInt64(task.Meta, "cid"); v > 0 {
			return "cid" + strconv.FormatInt(v, 10)
		}
	}
	if task.Kind == "live" && task.Live != nil {
		return fmt.Sprintf("live-%d", task.Live.RoomID)
	}
	if strings.TrimSpace(task.PageURL) != "" {
		sum := sha256.Sum256([]byte(task.PageURL))
		return "u" + hex.EncodeToString(sum[:4])
	}
	return ""
}

func appendTaskIdentity(name string, task *Task) string {
	rawID := strings.TrimSpace(taskIdentity(task))
	if rawID == "" {
		return name
	}
	id := truncateFilenameBytes(sanitizeFilename(rawID), 80)
	if id == "" {
		return name
	}
	if strings.Contains(strings.ToLower(name), strings.ToLower(id)) {
		return name
	}
	// Truncate the title before adding the identity suffix so the BV/av/cid
	// suffix itself is never cut off by the 200-byte limit.
	suffix := " [" + id + "]"
	base := sanitizeFilename(name)
	base = truncateFilenameBytes(base, maxFilenameBytes-len(suffix))
	if base == "" {
		base = "untitled"
	}
	return base + suffix
}

// composeLabeledName builds a multi-part name while reserving room for both
// the part label (e.g. " - P02") and the trailing "[BV...]" identity. Long
// titles / part titles are truncated instead of the label or BV suffix.
func composeLabeledName(group, label, part string, task *Task) string {
	group = strings.TrimSpace(group)
	label = strings.TrimSpace(label)
	part = strings.TrimSpace(part)
	if label == "" {
		s := group
		if part != "" && !strings.EqualFold(part, group) {
			s = group + " - " + part
		}
		return appendTaskIdentity(sanitizeFilename(s), task)
	}
	id := ""
	if rawID := strings.TrimSpace(taskIdentity(task)); rawID != "" {
		id = truncateFilenameBytes(sanitizeFilename(rawID), 80)
	}
	suffixLen := 0
	if id != "" {
		suffixLen = len(" [" + id + "]")
	}
	label = truncateFilenameBytes(sanitizeFilename(label), 32)
	labelPart := " - " + label
	headBudget := maxFilenameBytes - suffixLen - len(labelPart)
	if headBudget < 1 {
		headBudget = 1
	}
	head := truncateFilenameBytes(sanitizeFilename(group), headBudget)
	if head == "" {
		head = "untitled"
	}
	s := head + labelPart
	if part != "" && !strings.EqualFold(part, group) {
		remaining := maxFilenameBytes - suffixLen - len(s) - 1 // one space before part title
		if remaining > 0 {
			p := truncateFilenameBytes(sanitizeFilename(part), remaining)
			if p != "" {
				s += " " + p
			}
		}
	}
	return appendTaskIdentity(s, task)
}

func baseNameForTask(task *Task) string {
	group := strings.TrimSpace(task.GroupTitle)
	part := strings.TrimSpace(task.PartTitle)
	switch task.Kind {
	case "video":
		if task.TotalInSet > 1 {
			return composeLabeledName(group, task.Label, part, task)
		}
		if part != "" && !strings.EqualFold(part, group) {
			return appendTaskIdentity(sanitizeFilename(group+" - "+part), task)
		}
		return appendTaskIdentity(sanitizeFilename(group), task)
	case "bangumi", "cheese":
		return composeLabeledName(group, task.Label, part, task)
	}
	return sanitizeFilename(group)
}

// selectionFingerprint ties a temporary directory to the video identity and
// stream selection. Retrying after changing quality/codec/audio/container uses
// a fresh temp directory instead of reusing stale .m4s/.part files.
func selectionFingerprint(task *Task, opts DownloadOptions) string {
	raw := strings.Join([]string{
		taskIdentity(task),
		strings.ToLower(strings.TrimSpace(opts.Quality)),
		strings.ToLower(strings.TrimSpace(opts.Codec)),
		strings.ToLower(strings.TrimSpace(opts.Audio)),
		fmt.Sprintf("ao=%t", opts.AudioOnly),
		strings.ToLower(strings.TrimSpace(opts.Container)),
		strings.ToLower(strings.TrimSpace(opts.AudioFormat)),
		strings.ToLower(strings.TrimSpace(opts.FolderMode)),
	}, "|")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func tempDirFor(baseDir, stem string, opts DownloadOptions, task *Task) string {
	fp := selectionFingerprint(task, opts)
	name := sanitizeFilename(stem) + "-" + fp[:12]
	if strings.TrimSpace(opts.TempDir) != "" {
		return filepath.Join(opts.TempDir, name)
	}
	return filepath.Join(baseDir, ".bilidl-tmp", name)
}

// prepareTempDir verifies/reset the temp manifest so a directory created for a
// different fingerprint is never reused.
func prepareTempDir(tmpDir string, task *Task, opts DownloadOptions) error {
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	manifest := map[string]any{
		"fingerprint": selectionFingerprint(task, opts),
		"identity":    taskIdentity(task),
		"quality":     opts.Quality,
		"codec":       opts.Codec,
		"audio":       opts.Audio,
		"audio_only":  opts.AudioOnly,
		"container":   opts.Container,
	}
	mp := filepath.Join(tmpDir, ".bilidl-manifest.json")
	if b, err := os.ReadFile(mp); err == nil {
		var old map[string]any
		if json.Unmarshal(b, &old) == nil {
			if fmt.Sprint(old["fingerprint"]) == fmt.Sprint(manifest["fingerprint"]) {
				return nil
			}
		}
		entries, _ := os.ReadDir(tmpDir)
		for _, e := range entries {
			if e.Name() != ".bilidl-manifest.json" {
				_ = os.RemoveAll(filepath.Join(tmpDir, e.Name()))
			}
		}
	}
	b, _ := json.MarshalIndent(manifest, "", "  ")
	return writeFileAtomic(mp, append(b, '\n'), 0o644)
}

func metaInt64(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}

// ---------- Extras: subtitles, cover, danmaku, metadata ----------

type extrasResult struct {
	embedSubtitle string
	savedFiles    []string
}

func prepareExtras(ctx context.Context, cl *Client, task *Task, basePath string, opts DownloadOptions, progress *downloadProgress) extrasResult {
	var out extrasResult
	needSubs := opts.Subtitle || opts.EmbedSubtitle
	if progress != nil && (needSubs || opts.Cover || opts.Danmaku) {
		progress.stage("extras", "获取字幕 / 封面 / 弹幕…")
	}
	var subtitleFiles []struct {
		path string
		lan  string
	}
	if needSubs {
		if task.FetchSubs == nil {
			logInfoln("  字幕: 当前内容类型不支持字幕获取")
		} else {
			subs, err := task.FetchSubs(ctx)
			if err != nil {
				logInfof("  字幕: 获取字幕列表失败: %v\n", err)
			} else if len(subs) == 0 {
				logInfoln("  字幕: 该视频没有可用字幕")
			} else {
				sel := selectSubtitles(subs, opts.SubLang)
				if len(sel) == 0 {
					var langs []string
					for _, s := range subs {
						langs = append(langs, s.Lan+"("+s.LanDoc+")")
					}
					logInfof("  字幕: 未找到匹配语言 %q；可用: %s\n", opts.SubLang, strings.Join(langs, ", "))
				}
				for _, s := range sel {
					sb, err := fetchSubtitleBody(ctx, cl, s.SubtitleURL, task.PageURL)
					if err != nil {
						logInfof("  字幕: 下载 %s 失败: %v\n", s.Lan, err)
						continue
					}
					srt := subtitleToSRT(sb)
					if strings.TrimSpace(srt) == "" {
						logInfof("  字幕: %s 内容为空，跳过\n", s.Lan)
						continue
					}
					name := basePath + ".srt"
					if len(sel) > 1 {
						name = basePath + "." + sanitizeFilename(nonEmpty(s.Lan, "sub")) + ".srt"
					}
					if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
						logInfof("  字幕: 保存失败: %v\n", err)
						continue
					}
					if err := os.WriteFile(name, []byte(srt), 0o644); err != nil {
						logInfof("  字幕: 保存失败: %v\n", err)
						continue
					}
					logInfof("  字幕已保存: %s（%s / %s）\n", name, s.Lan, s.LanDoc)
					subtitleFiles = append(subtitleFiles, struct {
						path string
						lan  string
					}{name, s.Lan})
					out.savedFiles = append(out.savedFiles, name)
				}
			}
		}
	}
	if opts.EmbedSubtitle && len(subtitleFiles) > 0 {
		out.embedSubtitle = subtitleFiles[0].path
	}

	if opts.Cover && task.Cover != "" {
		ext := ".jpg"
		if u, err := url.Parse(task.Cover); err == nil {
			switch strings.ToLower(filepath.Ext(u.Path)) {
			case ".png":
				ext = ".png"
			case ".webp":
				ext = ".webp"
			case ".jpeg", ".jpg":
				ext = ".jpg"
			}
		}
		coverPath := basePath + ext
		b, err := cl.fetchBytesNoCookie(ctx, task.Cover, task.PageURL, nil)
		if err != nil {
			logInfof("  封面: 下载失败: %v\n", err)
		} else if err := os.WriteFile(coverPath, b, 0o644); err != nil {
			logInfof("  封面: 保存失败: %v\n", err)
		} else {
			logInfoln("  封面已保存: " + coverPath)
			out.savedFiles = append(out.savedFiles, coverPath)
		}
	} else if opts.Cover && task.Cover == "" {
		logInfoln("  封面: 该内容没有封面地址")
	}

	if opts.Danmaku {
		cid := metaInt64(task.Meta, "cid")
		if cid <= 0 {
			logInfoln("  弹幕: 当前内容没有 cid，无法获取弹幕")
		} else {
			xmlBytes, err := cl.fetchDanmakuXML(ctx, cid, task.PageURL)
			if err != nil {
				logInfof("  弹幕: 下载失败: %v\n", err)
			} else if strings.EqualFold(opts.DanmakuFormat, "ass") {
				dmPath := basePath + ".ass"
				assBytes := danmakuXMLToASS(xmlBytes)
				if err := os.WriteFile(dmPath, assBytes, 0o644); err != nil {
					logInfof("  弹幕: 保存失败: %v\n", err)
				} else {
					logInfof("  弹幕已保存: %s（ASS，%s）\n", dmPath, formatSize(int64(len(assBytes))))
					out.savedFiles = append(out.savedFiles, dmPath)
				}
			} else {
				dmPath := basePath + ".xml"
				if err := os.WriteFile(dmPath, xmlBytes, 0o644); err != nil {
					logInfof("  弹幕: 保存失败: %v\n", err)
				} else {
					logInfof("  弹幕已保存: %s（XML，%s）\n", dmPath, formatSize(int64(len(xmlBytes))))
					out.savedFiles = append(out.savedFiles, dmPath)
				}
			}
		}
	}
	return out
}

func writeInfoJSON(task *Task, play *PlayData, outPath, finalPath string, extra map[string]any, opts DownloadOptions) error {
	info := map[string]any{
		"type":        task.Kind,
		"title":       task.GroupTitle,
		"label":       task.Label,
		"part_title":  task.PartTitle,
		"owner":       task.Owner,
		"page_url":    task.PageURL,
		"output_file": finalPath,
	}
	if task.Meta != nil {
		info["meta"] = task.Meta
	}
	if play != nil {
		if vc, err := selectVideo(play, opts.Quality, opts.Codec); err == nil {
			info["selected_quality"] = map[string]any{
				"qn":         vc.QN,
				"name":       qualityName(vc.QN),
				"codec":      vc.Codec,
				"width":      vc.Stream.Width,
				"height":     vc.Stream.Height,
				"frame_rate": vc.Stream.FPS(),
				"bandwidth":  vc.Stream.Bandwidth,
				"size":       vc.Stream.Size,
			}
		}
		if ac, err := selectAudio(play, opts.Audio); err == nil && ac.Kind != "none" {
			info["selected_audio"] = map[string]any{
				"id":        ac.Stream.ID,
				"label":     ac.Label,
				"codec":     codecName(ac.Stream.Codecid, ac.Stream.Codecs),
				"bandwidth": ac.Stream.Bandwidth,
			}
		}
		info["available_qualities"] = availableQualities(play)
		info["is_preview"] = play.IsPreview != 0
		info["is_drm"] = play.IsDRM
	}
	for k, v := range extra {
		info[k] = v
	}
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, append(b, '\n'), 0o644)
}

// ---------- Output path planning ----------

type runItem struct {
	index   int
	total   int
	res     *Resolved
	task    *Task
	baseDir string
	outcome *itemOutcome
}

// itemOutcome records where a task's output was written so completion
// webhooks can include the real path and status instead of only counts.
type itemOutcome struct {
	Paths           []string
	Skipped         bool
	Finished        bool
	Succeeded       bool
	LiveDurationSec int64
}

func setItemOutcome(it runItem, paths []string, skipped bool) {
	if it.outcome == nil {
		return
	}
	it.outcome.Paths = append([]string{}, paths...)
	it.outcome.Skipped = skipped
}

func setItemLiveDuration(it runItem, seconds int64) {
	if it.outcome != nil && seconds > 0 {
		it.outcome.LiveDurationSec = seconds
	}
}

func planOutput(opts DownloadOptions, items []runItem) (explicitFile bool, err error) {
	out := strings.TrimSpace(opts.Output)
	if out == "" {
		out = "downloads"
	}
	ext := strings.ToLower(filepath.Ext(out))
	explicitFile = isMediaExt(ext)
	if explicitFile && len(items) > 1 {
		return true, fmt.Errorf("-o %q 是单个文件路径，但本次选中了 %d 个条目；请改为输出目录，或只选择一项", opts.Output, len(items))
	}
	return explicitFile, nil
}

func hasExtrasFiles(opts DownloadOptions) bool {
	return opts.Subtitle || opts.EmbedSubtitle || opts.Cover || opts.Danmaku || opts.SaveInfo
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func templateMetaNumber(task *Task, keys ...string) string {
	if task == nil || task.Meta == nil {
		return ""
	}
	for _, k := range keys {
		if v := metaInt64(task.Meta, k); v > 0 {
			return strconv.FormatInt(v, 10)
		}
		if raw, ok := task.Meta[k]; ok {
			if sv := strings.TrimSpace(fmt.Sprintf("%v", raw)); sv != "" && sv != "<nil>" && sv != "0" {
				return sv
			}
		}
	}
	return ""
}

func templatePageNumber(task *Task) string {
	for i := len(task.Label) - 1; i >= 0; i-- {
		if task.Label[i] < '0' || task.Label[i] > '9' {
			if i == len(task.Label)-1 {
				break
			}
			trimmed := strings.TrimLeft(task.Label[i+1:], "0")
			if trimmed == "" {
				return "0"
			}
			return trimmed
		}
	}
	var digits strings.Builder
	for _, r := range task.Label {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	if digits.Len() > 0 {
		return digits.String()
	}
	return "1"
}

func templateBV(task *Task) string {
	if task.Meta != nil {
		if v, ok := task.Meta["bvid"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if m := reBVIDFind.FindString(task.PageURL); m != "" {
		return m
	}
	return ""
}

func templateDate(task *Task) string {
	if task.Meta != nil {
		if ts := metaInt64(task.Meta, "pubdate"); ts > 0 {
			return time.Unix(ts, 0).Format("20060102")
		}
		if ts := metaInt64(task.Meta, "ctime"); ts > 0 {
			return time.Unix(ts, 0).Format("20060102")
		}
	}
	return time.Now().Format("20060102")
}

// renderTemplate turns a naming template into a cleaned relative path (without
// extension). Variables are sanitized per segment; "/" separates directories.
func renderTemplate(tpl string, task *Task, opts DownloadOptions) (string, error) {
	tpl = strings.TrimSpace(tpl)
	if tpl == "" {
		return "", nil
	}
	part := strings.TrimSpace(task.PartTitle)
	if strings.EqualFold(part, strings.TrimSpace(task.GroupTitle)) {
		part = ""
	}
	vars := map[string]string{
		"title":   task.GroupTitle,
		"part":    part,
		"p":       templatePageNumber(task),
		"label":   task.Label,
		"bv":      templateBV(task),
		"bvid":    templateBV(task),
		"up":      task.Owner,
		"owner":   task.Owner,
		"date":    templateDate(task),
		"quality": strings.ToLower(strings.TrimSpace(opts.Quality)),
		"type":    task.Kind,
		"cid":     templateMetaNumber(task, "cid"),
		"aid":     templateMetaNumber(task, "aid"),
		"ep":      templateMetaNumber(task, "ep_id", "ep"),
		"season":  templateMetaNumber(task, "season_id", "season"),
	}
	var sb strings.Builder
	for i := 0; i < len(tpl); i++ {
		if tpl[i] != '{' {
			sb.WriteByte(tpl[i])
			continue
		}
		end := strings.IndexByte(tpl[i+1:], '}')
		if end < 0 {
			return "", fmt.Errorf("命名模板存在未闭合的 {")
		}
		raw := strings.TrimSpace(tpl[i+1 : i+1+end])
		name := raw
		if k := strings.IndexByte(name, ':'); k >= 0 {
			name = name[:k]
		}
		v, ok := vars[name]
		if !ok {
			return "", fmt.Errorf("未知模板变量 {%s}", name)
		}
		sb.WriteString(v)
		i += end + 1
	}
	rendered := sb.String()
	// Clean each path segment independently. Empty variable values can collapse a
	// segment (e.g. "{up}/{title}" with no uploader) — drop empty segments.
	parts := strings.Split(rendered, "/")
	cleaned := make([]string, 0, len(parts))
	for _, seg := range parts {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		cleaned = append(cleaned, sanitizeFilename(seg))
	}
	if len(cleaned) == 0 {
		return "", errors.New("命名模板渲染结果为空")
	}
	return filepath.FromSlash(strings.Join(cleaned, "/")), nil
}

func uniquePathForRename(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 1; i < 10000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s (%d)%s", stem, time.Now().UnixNano(), ext)
}

func computeTaskPaths(item runItem, opts DownloadOptions, explicitFile bool) (finalPath, basePath, tmpDir string) {
	task := item.task
	baseName := baseNameForTask(task)
	if explicitFile {
		finalPath = opts.Output
		dir := filepath.Dir(finalPath)
		stem := strings.TrimSuffix(filepath.Base(finalPath), filepath.Ext(finalPath))
		basePath = filepath.Join(dir, stem)
		tmpDir = tempDirFor(dir, stem, opts, task)
		return
	}
	outRoot := strings.TrimSpace(opts.Output)
	if outRoot == "" {
		outRoot = "downloads"
	}
	ext := ".mp4"
	if opts.Container == "mkv" {
		ext = ".mkv"
	}
	if opts.AudioOnly {
		ext = ".m4a"
		if opts.AudioFormat != "" {
			ext = "." + opts.AudioFormat
		}
	}
	baseDir := outRoot
	if tpl := strings.TrimSpace(opts.Template); tpl != "" {
		if rel, err := renderTemplate(tpl, task, opts); err == nil && rel != "" {
			// Template controls the relative path; the last segment is the filename
			// stem and everything before it is its directory under outRoot.
			finalPath = filepath.Join(outRoot, rel+ext)
			// A template ending in a variable may include path separators; use the
			// full relative path as the stem when it has no explicit filename part.
			baseDir = filepath.Dir(finalPath)
			baseName = strings.TrimSuffix(filepath.Base(finalPath), ext)
			basePath = filepath.Join(baseDir, baseName)
			tmpDir = tempDirFor(baseDir, baseName, opts, task)
			return
		}
	}
	isCollection := len(item.res.Tasks) > 1 || item.res.Kind == "up" || item.res.Kind == "fav"
	owner := sanitizeFilename(strings.TrimSpace(task.Owner))
	if owner == "untitled" {
		owner = ""
	}
	sourceDir := sanitizeFilename(strings.TrimSpace(item.res.Title))
	if opts.FolderMode == "uploader" && owner != "" {
		// Always group by uploader, including single videos, so repeated
		// downloads land in the same UP folder even when each Android task uses
		// a fresh staging directory (and never creates per-video subfolders).
		baseDir = filepath.Join(outRoot, owner)
	} else if isCollection {
		// No uploader information (or source mode): group by collection title.
		baseDir = filepath.Join(outRoot, sourceDir)
	}
	if baseDir == outRoot && !isCollection && hasExtrasFiles(opts) && !opts.AudioOnly {
		// A single video with attached files gets its own folder so the video and
		// its subtitles/cover/danmaku/metadata stay together.
		stem := baseName
		if stem == "" || stem == owner {
			stem = sourceDir
		}
		folder := strings.TrimSpace(task.GroupTitle)
		if folder == "" {
			folder = stem
		}
		baseDir = filepath.Join(outRoot, sanitizeFilename(folder))
	}
	// Fallback for unexpected empty owner: keep single video directly in root.
	finalPath = filepath.Join(baseDir, baseName+ext)
	basePath = filepath.Join(baseDir, baseName)
	tmpDir = tempDirFor(baseDir, baseName, opts, task)
	return
}

// ---------- Task processing ----------

func processItem(ctx context.Context, cl *Client, item runItem, opts DownloadOptions, explicitFile bool, progress *downloadProgress) error {
	if item.outcome != nil {
		defer func() { item.outcome.Finished = true }()
	}
	if item.task.Kind == "live" {
		return processLiveItem(ctx, cl, item, opts, explicitFile, progress)
	}
	play, err := item.task.Fetch(ctx)
	if err != nil {
		return err
	}
	if _, err := parseQuality(opts.Quality); err != nil {
		return err
	}
	if opts.ListFormats {
		printPlayFormats(item.res, item.task, play, opts)
		logInfoln()
		return nil
	}
	if play.IsDRM {
		return errors.New("该内容受 DRM 保护，本工具不提供 DRM 破解/解密下载")
	}
	if play.IsPreview != 0 {
		logInfoln("  警告: 当前账号仅能获取试看片段（可能需要大会员/购买），将继续下载可用片段")
	}
	if opts.AudioOnly {
		hasDashAudio := play.Dash != nil && (len(play.Dash.Audio) > 0 ||
			(play.Dash.Dolby != nil && len(play.Dash.Dolby.Audio) > 0) ||
			(play.Dash.Flac != nil && play.Dash.Flac.Audio.MainURL() != ""))
		if !hasDashAudio && len(play.SegmentURLs()) == 0 {
			return errors.New("该内容没有可下载的音频轨")
		}
	}

	if opts.Dedupe && !opts.Overwrite && !opts.ListFormats && cl.isDownloaded(item.task) {
		fp, _, _ := computeTaskPaths(item, opts, explicitFile)
		setItemOutcome(item, []string{fp}, true)
		if opts.onTaskSkipped != nil {
			opts.onTaskSkipped(item.task, fp)
		}
		logInfof("已下载过，跳过: %s（已下载去重）\n", item.task.GroupTitle)
		return nil
	}
	finalPath, basePath, tmpDir := computeTaskPaths(item, opts, explicitFile)
	logDebugf("任务输出: %s | 临时目录: %s", finalPath, tmpDir)
	if opts.AudioOnly && !explicitFile {
		if ac, err := selectAudio(play, opts.Audio); err == nil && ac.Kind == "hires" && opts.AudioFormat == "" {
			finalPath = strings.TrimSuffix(finalPath, ".m4a") + ".flac"
			basePath = strings.TrimSuffix(finalPath, filepath.Ext(finalPath))
		}
	}
	if opts.AudioOnly && explicitFile && !isMediaExt(filepath.Ext(finalPath)) {
		return fmt.Errorf("无效的输出文件扩展名: %s", finalPath)
	}
	if _, err := os.Stat(finalPath); err == nil {
		switch opts.Conflict {
		case "overwrite":
			// handled below after directories are ready
		case "rename":
			finalPath = uniquePathForRename(finalPath)
			ext := filepath.Ext(finalPath)
			basePath = strings.TrimSuffix(finalPath, ext)
			stem := strings.TrimSuffix(filepath.Base(finalPath), ext)
			tmpDir = tempDirFor(filepath.Dir(finalPath), stem, opts, item.task)
			logInfof("  目标已存在，重命名为: %s\n", filepath.Base(finalPath))
		default:
			setItemOutcome(item, []string{finalPath}, true)
			logInfof("已存在，跳过: %s（使用 --overwrite 覆盖，或在设置中修改冲突处理）\n", finalPath)
			return nil
		}
	}

	if opts.claims != nil {
		claimed := opts.claims.claim(finalPath)
		if claimed != finalPath {
			finalPath = claimed
			ext := filepath.Ext(finalPath)
			basePath = strings.TrimSuffix(finalPath, ext)
			stem := strings.TrimSuffix(filepath.Base(finalPath), ext)
			tmpDir = tempDirFor(filepath.Dir(finalPath), stem, opts, item.task)
			logInfof("  并发任务目标冲突，自动重命名为: %s\n", filepath.Base(finalPath))
		}
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return err
	}
	if opts.DiskWarnGB > 0 {
		checkDiskSpace(filepath.Dir(finalPath), opts.DiskWarnGB)
	}
	if err := prepareTempDir(tmpDir, item.task, opts); err != nil {
		return err
	}
	cleanup := func() {
		if !opts.KeepTemp {
			_ = os.RemoveAll(tmpDir)
			_ = os.Remove(filepath.Dir(tmpDir)) // remove .bilidl-tmp if empty
		}
	}
	success := false
	defer func() {
		if success {
			if opts.Dedupe {
				if opts.DeferDedupe {
					if opts.onTaskSuccess != nil {
						opts.onTaskSuccess(item.task, finalPath)
					}
				} else {
					cl.markDownloaded(item.task, finalPath)
				}
			}
			cleanup()
		}
	}()

	// Subtitles/cover/danmaku are prepared before muxing so embedded subtitles can be used.
	extras := prepareExtras(ctx, cl, item.task, basePath, opts, progress)

	// Branch 1: DASH streams.
	hasDashVideo := play.Dash != nil && len(play.Dash.Video) > 0
	if opts.AudioOnly && play.Dash != nil && (len(play.Dash.Audio) > 0 || play.Dash.Dolby != nil || play.Dash.Flac != nil) {
		ac, err := selectAudio(play, opts.Audio)
		if err != nil {
			return err
		}
		if ac.Kind == "none" {
			return errors.New("--audio-only 不能与 --audio none 同时使用")
		}
		if ac.Warning != "" {
			logInfoln("  提示: " + ac.Warning)
		}
		outPath := finalPath
		logInfof("  音频: %s（id=%d, %s, %s）\n", ac.Label, ac.Stream.ID, strings.ToUpper(codecName(ac.Stream.Codecid, ac.Stream.Codecs)), formatBitrate(ac.Stream.Bandwidth))
		audioPath := filepath.Join(tmpDir, "audio.m4s")
		if err := downloadFile(ctx, cl, ac.Stream.URLs(), audioPath, item.task.PageURL, "音频 "+ac.Label, opts.Retries, progress, progressRange{start: 0, end: 0.95, item: item.index}); err != nil {
			return err
		}
		args := []string{"-i", audioPath}
		args = append(args, audioCodecArgs(outPath)...)
		if ext := strings.ToLower(filepath.Ext(outPath)); ext == ".m4a" {
			args = append(args, "-movflags", "+faststart")
		}
		progress.stage("merge", "正在转换音频…")
		if err := runFFmpegAtomic(ctx, cl.ffmpeg, args, outPath); err != nil {
			return err
		}
		if opts.SaveInfo {
			_ = writeInfoJSON(item.task, play, basePath+".json", outPath, map[string]any{"subtitles": extras.savedFiles, "audio_only": true}, opts)
		}
		setItemOutcome(item, []string{outPath}, false)
		logInfof("完成: %s (%s)\n", outPath, fileSizeString(outPath))
		success = true
		return nil
	}

	if hasDashVideo {
		vc, err := selectVideo(play, opts.Quality, opts.Codec)
		if err != nil {
			return err
		}
		if !vc.QualityExact {
			if opts.NoQualityFallback && strings.ToLower(strings.TrimSpace(opts.Quality)) != "best" && strings.ToLower(strings.TrimSpace(opts.Quality)) != "max" {
				return fmt.Errorf("请求的画质 %q 不可用，且已关闭自动清晰度回退（可用: %s）", opts.Quality, availableQualitiesSummary(play))
			}
			logInfof("  提示: 请求画质 %q 不可用，已回退到 qn=%d %s\n", opts.Quality, vc.QN, qualityDescription(play, vc.QN))
		}
		if !vc.CodecExact {
			logInfof("  提示: 请求编码 %q 不可用，已回退到 %s\n", opts.Codec, strings.ToUpper(vc.Codec))
		}
		ac, aerr := selectAudio(play, opts.Audio)
		if aerr != nil {
			// No audio is acceptable (video-only); but if user asked for a specific track, surface it.
			if strings.ToLower(strings.TrimSpace(opts.Audio)) != "none" && strings.ToLower(strings.TrimSpace(opts.Audio)) != "auto" {
				return aerr
			}
			ac = &AudioChoice{Kind: "none", Label: "无"}
		}
		if ac.Warning != "" {
			logInfoln("  提示: " + ac.Warning)
		}
		logInfof("  画质: qn=%d %s | %dx%d | %s fps | %s | 编码=%s\n", vc.QN, qualityDescription(play, vc.QN), vc.Stream.Width, vc.Stream.Height, vc.Stream.FPS(), formatBitrate(vc.Stream.Bandwidth), strings.ToUpper(vc.Codec))
		if ac.Kind != "none" {
			logInfof("  音频: %s（id=%d, %s, %s）\n", ac.Label, ac.Stream.ID, strings.ToUpper(codecName(ac.Stream.Codecid, ac.Stream.Codecs)), formatBitrate(ac.Stream.Bandwidth))
		}

		videoPath := filepath.Join(tmpDir, "video.m4s")
		hasAudio := ac.Kind != "none" && ac.Stream.MainURL() != ""
		videoRange := progressRange{start: 0, end: 0.95, item: item.index}
		if hasAudio {
			videoRange = progressRange{start: 0, end: 0.48, item: item.index}
		}
		if err := downloadFile(ctx, cl, vc.Stream.URLs(), videoPath, item.task.PageURL, "视频 "+qualityName(vc.QN)+" "+strings.ToUpper(vc.Codec), opts.Retries, progress, videoRange); err != nil {
			return err
		}
		audioPath := ""
		if hasAudio {
			audioPath = filepath.Join(tmpDir, "audio.m4s")
			if err := downloadFile(ctx, cl, ac.Stream.URLs(), audioPath, item.task.PageURL, "音频 "+ac.Label, opts.Retries, progress, progressRange{start: 0.48, end: 0.95, item: item.index}); err != nil {
				return err
			}
		}

		args := []string{"-i", videoPath}
		maps := []string{"-map", "0:v:0"}
		nextInput := 1
		if audioPath != "" {
			args = append(args, "-i", audioPath)
			maps = append(maps, "-map", fmt.Sprintf("%d:a:0", nextInput))
			nextInput++
		}
		embedPath := ""
		if opts.EmbedSubtitle && extras.embedSubtitle != "" {
			embedPath = extras.embedSubtitle
			args = append(args, "-i", embedPath)
			maps = append(maps, "-map", fmt.Sprintf("%d:s:0", nextInput))
		}
		args = append(args, maps...)
		args = append(args, "-c:v", "copy")
		if audioPath != "" {
			args = append(args, "-c:a", "copy")
		}
		outExt := strings.ToLower(filepath.Ext(finalPath))
		if embedPath != "" {
			if outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov" {
				args = append(args, "-c:s", "mov_text", "-metadata:s:s:0", "language=chi")
			} else {
				args = append(args, "-c:s", "srt", "-metadata:s:s:0", "language=chi")
			}
		}
		if vc.Codec == "hevc" && (outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov") {
			args = append(args, "-tag:v", "hvc1")
		}
		if outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov" || outExt == ".m4a" {
			args = append(args, "-movflags", "+faststart")
		}
		logInfoln("  正在使用 ffmpeg 混流…")
		progress.stage("merge", "正在使用 ffmpeg 混流…")
		if err := runFFmpegAtomic(ctx, cl.ffmpeg, args, finalPath); err != nil {
			return err
		}
		if opts.SaveInfo {
			extra := map[string]any{"subtitles": extras.savedFiles}
			if embedPath != "" {
				extra["embedded_subtitle"] = true
			}
			_ = writeInfoJSON(item.task, play, basePath+".json", finalPath, extra, opts)
		}
		setItemOutcome(item, []string{finalPath}, false)
		logInfof("完成: %s (%s)\n", finalPath, fileSizeString(finalPath))
		success = true
		return nil
	}

	// Branch 2: durl MP4/FLV segments.
	segs := play.SegmentURLs()
	if len(segs) > 0 {
		outPath := finalPath
		var stdout bytes.Buffer
		var segFiles []string
		for i, seg := range segs {
			urls := []string{seg.URL}
			for _, b := range seg.BackupURL {
				if b != "" {
					urls = append(urls, b)
				}
			}
			segPath := filepath.Join(tmpDir, fmt.Sprintf("seg_%03d.m4s", i+1))
			label := fmt.Sprintf("分段 %d/%d", i+1, len(segs))
			segRange := progressRange{start: 0.95 * float64(i) / float64(len(segs)), end: 0.95 * float64(i+1) / float64(len(segs)), item: item.index}
			if err := downloadFile(ctx, cl, urls, segPath, item.task.PageURL, label, opts.Retries, progress, segRange); err != nil {
				return err
			}
			segFiles = append(segFiles, segPath)
			fmt.Fprintf(&stdout, "%s: %s\n", label, formatSize(seg.Size))
		}
		concatPath := filepath.Join(tmpDir, "concat.txt")
		var cb strings.Builder
		for _, f := range segFiles {
			abs, err := filepath.Abs(f)
			if err != nil {
				abs = f
			}
			esc := strings.ReplaceAll(filepath.ToSlash(abs), "'", `'\''`)
			cb.WriteString("file '" + esc + "'\n")
		}
		if err := os.WriteFile(concatPath, []byte(cb.String()), 0o644); err != nil {
			return err
		}
		logInfof("  流格式: MP4/FLV 分段（共 %d 段，qn=%d %s）\n", len(segs), play.Quality, qualityDescription(play, play.Quality))
		progress.stage("merge", "正在合并分段并封装…")
		args := []string{"-f", "concat", "-safe", "0", "-i", concatPath}
		if opts.AudioOnly {
			args = append(args, audioCodecArgs(outPath)...)
			if strings.ToLower(filepath.Ext(outPath)) == ".m4a" {
				args = append(args, "-movflags", "+faststart")
			}
			if err := runFFmpegAtomic(ctx, cl.ffmpeg, args, outPath); err != nil {
				return err
			}
		} else {
			maps := []string{"-map", "0:v:0", "-map", "0:a:0?"}
			embedPath := ""
			outExt := strings.ToLower(filepath.Ext(outPath))
			if opts.EmbedSubtitle && extras.embedSubtitle != "" {
				embedPath = extras.embedSubtitle
				args = append(args, "-i", embedPath)
				maps = append(maps, "-map", "1:s:0")
			}
			args = append(args, maps...)
			args = append(args, "-c:v", "copy", "-c:a", "copy")
			if embedPath != "" {
				if outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov" {
					args = append(args, "-c:s", "mov_text", "-metadata:s:s:0", "language=chi")
				} else {
					args = append(args, "-c:s", "srt", "-metadata:s:s:0", "language=chi")
				}
			}
			if outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov" || outExt == ".m4a" {
				args = append(args, "-movflags", "+faststart")
			}
			if err := runFFmpegAtomic(ctx, cl.ffmpeg, args, outPath); err != nil {
				return err
			}
		}
		if outPath != finalPath {
			// explicit audio-only extension mismatch handled above; nothing else.
		}
		if opts.SaveInfo {
			extra := map[string]any{"subtitles": extras.savedFiles, "segments": len(segs)}
			if opts.AudioOnly {
				extra["audio_only"] = true
			}
			_ = writeInfoJSON(item.task, play, basePath+".json", outPath, extra, opts)
		}
		setItemOutcome(item, []string{outPath}, false)
		logInfof("完成: %s (%s)\n", outPath, fileSizeString(outPath))
		success = true
		return nil
	}

	return errors.New("未找到可下载的视频流（DASH 与分段均为空，可能需要登录/大会员或该内容受地区/版权限制）")
}

func fileSizeString(p string) string {
	if st, err := os.Stat(p); err == nil {
		return formatSize(st.Size())
	}
	return "未知大小"
}

// ---------- Batch run ----------

func isNoAudioPref(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "none", "no", "无":
		return true
	}
	return false
}

// normalizeDownloadOptions 统一默认值，并拦截彼此矛盾或缺少前置选项的参数组合。
func normalizeDownloadOptions(opts *DownloadOptions) error {
	if opts.Jobs < 1 {
		opts.Jobs = 1
	}
	if opts.Retries < 0 {
		opts.Retries = 0
	}
	if opts.Template != "" {
		if err := settings.ValidateTemplate(opts.Template); err != nil {
			return fmt.Errorf("命名模板无效: %w", err)
		}
	}
	switch strings.ToLower(strings.TrimSpace(opts.FolderMode)) {
	case "", "uploader":
		opts.FolderMode = "uploader"
	case "source":
		opts.FolderMode = "source"
	default:
		return fmt.Errorf("不支持的文件夹模式 %q（可用: uploader / source）", opts.FolderMode)
	}
	if opts.Conflict == "" {
		if opts.Overwrite {
			opts.Conflict = "overwrite"
		} else {
			opts.Conflict = "skip"
		}
	}
	switch strings.ToLower(strings.TrimSpace(opts.Conflict)) {
	case "skip":
		opts.Conflict = "skip"
	case "rename":
		opts.Conflict = "rename"
	case "overwrite":
		opts.Conflict = "overwrite"
		opts.Overwrite = true
	default:
		return fmt.Errorf("不支持的冲突处理策略 %q（可用: skip / rename / overwrite）", opts.Conflict)
	}
	if opts.Overwrite {
		opts.Conflict = "overwrite"
	}
	switch strings.ToLower(strings.TrimSpace(opts.Container)) {
	case "", "mp4":
		opts.Container = "mp4"
	case "mkv":
		opts.Container = "mkv"
	default:
		return fmt.Errorf("不支持的输出容器 %q（可用: mp4 / mkv）", opts.Container)
	}
	opts.AudioFormat = strings.ToLower(strings.TrimSpace(opts.AudioFormat))
	switch opts.AudioFormat {
	case "", "m4a", "flac", "mp3", "aac", "wav":
	default:
		return fmt.Errorf("不支持的音频格式 %q（可用: auto/m4a/flac/mp3/aac/wav）", opts.AudioFormat)
	}
	switch strings.ToLower(strings.TrimSpace(opts.DanmakuFormat)) {
	case "", "xml":
		opts.DanmakuFormat = "xml"
	case "ass":
		opts.DanmakuFormat = "ass"
	default:
		return fmt.Errorf("不支持的弹幕格式 %q（可用: xml / ass）", opts.DanmakuFormat)
	}
	if opts.Segments <= 0 {
		opts.Segments = 1
	}
	if opts.Segments > 16 {
		opts.Segments = 16
	}
	if opts.SpeedLimitKB < 0 {
		opts.SpeedLimitKB = 0
	}
	if opts.DiskWarnGB < 0 {
		opts.DiskWarnGB = 0
	}
	if opts.PollIntervalSec <= 0 {
		opts.PollIntervalSec = 10
	}
	if opts.Quality == "" {
		opts.Quality = "best"
	}
	if opts.Codec == "" {
		opts.Codec = "auto"
	}
	if opts.Audio == "" {
		opts.Audio = "auto"
	}
	if opts.Output == "" {
		opts.Output = "downloads"
	}
	// Quality aliases differ for VOD (qn 120=4K) and live (qn 20000=4K), so each
	// item validates opts.Quality with the parser appropriate to its content type.
	if _, err := normalizeCodecPref(opts.Codec); err != nil {
		return err
	}
	if err := validateAudioPref(opts.Audio); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(opts.LiveFormat)) {
	case "", "ts":
		opts.LiveFormat = "ts"
	case "flv":
		opts.LiveFormat = "flv"
	case "mp4":
		// mp4 is only a final container; record via MPEG-TS and remux to the requested output path.
		opts.LiveFormat = "ts"
	default:
		return fmt.Errorf("不支持的 --live-format %q（可用: ts / flv）", opts.LiveFormat)
	}

	if opts.All && strings.TrimSpace(opts.PartSpec) != "" {
		return errors.New("--all 与 --part 不能同时使用")
	}
	if opts.IncludeExtras && !opts.All {
		return errors.New("--include-extras 需要与 --all 一起使用")
	}
	if strings.TrimSpace(opts.SubLang) != "" && !opts.Subtitle && !opts.EmbedSubtitle {
		return errors.New("--sub-lang 需要与 --subtitle 或 --embed-subtitle 一起使用")
	}
	if opts.AudioOnly {
		if isNoAudioPref(opts.Audio) {
			return errors.New("--audio-only 不能与 --audio none 同时使用")
		}
		if opts.EmbedSubtitle {
			return errors.New("--audio-only 不能与 --embed-subtitle 同时使用（仅音频没有视频可内嵌字幕，可改用 --subtitle 保存 SRT）")
		}
		if opts.Danmaku {
			return errors.New("--audio-only 不能与 --danmaku 同时使用（仅音频模式不下载弹幕）")
		}
		if opts.QualityExplicit || opts.CodecExplicit {
			logInfoln("提示: --audio-only 模式下 -q / --codec 不生效，已忽略画质与编码偏好")
		}
	}
	if opts.Duration < 0 {
		return errors.New("--duration 不能为负数（0 或留空表示录到手动停止）")
	}
	return nil
}

// validateDownloadOptionsForItems 根据解析出的内容类型（直播 / 点播）检查选项适用范围。
func validateDownloadOptionsForItems(opts DownloadOptions, items []runItem) error {
	if opts.ListFormats {
		return nil
	}
	hasLive, hasVOD := false, false
	for _, it := range items {
		if it.task != nil && it.task.Kind == "live" {
			hasLive = true
		} else {
			hasVOD = true
		}
	}
	if hasLive {
		switch {
		case opts.AudioOnly:
			return errors.New("直播录制不支持仅音频（--audio-only）")
		case opts.Subtitle || opts.EmbedSubtitle:
			return errors.New("直播录制不支持字幕（--subtitle / --embed-subtitle）")
		case opts.Danmaku:
			return errors.New("直播录制不支持弹幕（--danmaku）")
		case opts.All || strings.TrimSpace(opts.PartSpec) != "" || opts.IncludeExtras:
			return errors.New("直播录制不支持选集/全集/花絮（--all / --part / --include-extras）")
		}
		if hasVOD && (opts.Duration > 0 || opts.WaitLive || opts.LiveFormatExplicit) {
			logInfoln("提示: 直播专属选项（--duration / --live-format / --wait-live）仅作用于直播任务")
		}
	}
	if hasVOD && !hasLive {
		var bad []string
		if opts.Duration > 0 {
			bad = append(bad, "--duration")
		}
		if opts.WaitLive && opts.WaitLiveExplicit {
			bad = append(bad, "--wait-live")
		}
		if opts.LiveFormatExplicit {
			bad = append(bad, "--live-format")
		}
		if len(bad) > 0 {
			return fmt.Errorf("%s 仅用于直播录制；下载普通视频/番剧/课程请去掉这些选项", strings.Join(bad, "、"))
		}
	}
	return nil
}

func runDownload(ctx context.Context, cl *Client, inputs []string, opts DownloadOptions) error {
	if len(inputs) == 0 {
		return errors.New("请至少提供一个视频链接/BV号/番剧或课程链接/直播间号")
	}
	if err := normalizeDownloadOptions(&opts); err != nil {
		return err
	}
	if cl != nil {
		restoreLog := setLogLevel(cl.settings.Advanced.LogLevel)
		defer restoreLog()
		if opts.SuppressWebhook {
			oldURL := cl.settings.General.WebhookURL
			cl.settings.General.WebhookURL = ""
			defer func() { cl.settings.General.WebhookURL = oldURL }()
		}
		logDebugf("运行参数: 输出=%s 并发=%d 重试=%d 画质=%s 编码=%s 音轨=%s 模板=%q 文件夹=%s 冲突=%s 容器=%s 直播格式=%s",
			opts.Output, opts.Jobs, opts.Retries, opts.Quality, opts.Codec, opts.Audio, opts.Template, opts.FolderMode, opts.Conflict, opts.Container, opts.LiveFormat)
	}
	if cl != nil {
		cl.speedLimitKB = opts.SpeedLimitKB
		if opts.Segments > 0 {
			cl.segments = opts.Segments
		}
		if opts.TimeoutSec > 0 {
			cl.settings.Network.ReadTimeoutSec = opts.TimeoutSec
			if tr, ok := cl.http.Transport.(*http.Transport); ok {
				cp := tr.Clone()
				cp.ResponseHeaderTimeout = time.Duration(opts.TimeoutSec) * time.Second
				cl.http = &http.Client{Transport: cp, Jar: cl.http.Jar, CheckRedirect: cl.http.CheckRedirect}
			}
		}
	}

	opts.claims = newPathClaimer()
	progress := newDownloadProgress(opts.Jobs, opts.ListFormats)
	if !opts.ListFormats {
		progress.resolving("正在解析视频信息…")
	}

	if !opts.ListFormats {
		ff, err := requireFFmpeg(cl.ffmpeg)
		if err != nil {
			return err
		}
		cl.ffmpeg = ff
	} else {
		// formats/list-formats does not need ffmpeg.
		if ff, err := findFFmpeg(cl.ffmpeg); err == nil {
			cl.ffmpeg = ff
		}
	}

	resolveOpts := ResolveOptions{
		All:           opts.All,
		PartSpec:      opts.PartSpec,
		IncludeExtra:  opts.IncludeExtras,
		CollectionAll: !opts.ListFormats,
	}
	var items []runItem
	for _, in := range inputs {
		var res *Resolved
		err := RunWithAccountFailover(ctx, cl, func() error {
			var e error
			res, e = ResolveTarget(ctx, cl, in, resolveOpts)
			return e
		})
		if err != nil {
			return fmt.Errorf("%s: %w", in, err)
		}
		for _, t := range res.Tasks {
			items = append(items, runItem{res: res, task: t})
		}
	}
	if len(items) == 0 {
		return errors.New("没有匹配的可下载条目")
	}
	logDebugf("解析完成: 共 %d 个可下载条目", len(items))
	if err := validateDownloadOptionsForItems(opts, items); err != nil {
		return err
	}
	explicitFile, err := planOutput(opts, items)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].index = i + 1
		items[i].total = len(items)
		items[i].outcome = &itemOutcome{}
	}
	if opts.ListFormats {
		logInfof("共 %d 个条目，列出格式信息（不会下载）：\n\n", len(items))
	}

	jobs := opts.Jobs
	if jobs > len(items) {
		jobs = len(items)
	}
	if !opts.ListFormats {
		progress.itemsReady(len(items))
	}

	runOne := func(it runItem) error {
		if !opts.ListFormats {
			title := strings.TrimSpace(it.task.Label + " " + it.task.PartTitle)
			if it.task.PartTitle == "" || it.task.PartTitle == it.task.GroupTitle {
				title = it.task.Label
			}
			logInfof("[%d/%d] %s — %s\n", it.index, it.total, it.task.GroupTitle, title)
			progress.itemStart(it.index, it.total)
		}
		taskClient := cl
		if opts.Jobs > 1 && cl != nil {
			taskClient = cl.CloneForTask()
		}
		err := RunWithAccountFailover(ctx, taskClient, func() error {
			return processItem(ctx, taskClient, it, opts, explicitFile, progress)
		})
		if err != nil {
			return err
		}
		if it.outcome != nil {
			it.outcome.Succeeded = true
		}
		if !opts.ListFormats {
			progress.itemDoneFor(it.index)
		}
		return nil
	}

	type failItem struct {
		item runItem
		err  error
	}
	var failures []failItem
	if jobs <= 1 {
		for _, it := range items {
			if ctx.Err() != nil {
				break
			}
			if err := runOne(it); err != nil {
				if ctx.Err() != nil {
					break
				}
				failures = append(failures, failItem{it, err})
				logInfof("  [失败] %v\n", err)
				if opts.StopOnError {
					sendDownloadWebhook(cl, false, buildWebhookItems(items, map[int]string{it.index: err.Error()}), len(items), 1, err.Error())
					return fmt.Errorf("已停止后续条目（遇到错误即停止）: %w", err)
				}
			}
		}
	} else {
		ch := make(chan runItem)
		var mu sync.Mutex
		var wg sync.WaitGroup
		var stopFlag atomic.Bool
		for w := 0; w < jobs; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for it := range ch {
					if ctx.Err() != nil || (opts.StopOnError && stopFlag.Load()) {
						continue
					}
					if err := runOne(it); err != nil {
						if ctx.Err() != nil {
							continue
						}
						mu.Lock()
						failures = append(failures, failItem{it, err})
						mu.Unlock()
						logInfof("  [失败] %s: %v\n", it.task.GroupTitle+" "+it.task.Label, err)
						if opts.StopOnError {
							stopFlag.Store(true)
						}
					}
				}
			}()
		}
		for _, it := range items {
			if ctx.Err() != nil {
				break
			}
			ch <- it
		}
		close(ch)
		wg.Wait()
	}

	if ctx.Err() != nil {
		// A manual live stop cancels the context after ffmpeg has finalized the
		// recording. The live item still finished successfully, so send its
		// completion webhook before returning the canceled status.
		if !opts.ListFormats && allItemsSucceeded(items) {
			progress.allDone()
			sendDownloadWebhook(cl, true, buildWebhookItems(items, nil), len(items), 0, "")
		}
		return ctx.Err()
	}
	if len(failures) > 0 {
		if len(items) == 1 {
			sendDownloadWebhook(cl, false, buildWebhookItems(items, map[int]string{failures[0].item.index: failures[0].err.Error()}), 1, 1, failures[0].err.Error())
			return failures[0].err
		}
		// Keep deterministic order in summary.
		sort.Slice(failures, func(i, j int) bool { return failures[i].item.index < failures[j].item.index })
		var parts []string
		for _, f := range failures {
			parts = append(parts, fmt.Sprintf("#%d %s: %v", f.item.index, f.item.task.GroupTitle, f.err))
		}
		err := fmt.Errorf("%d/%d 项失败:\n  %s", len(failures), len(items), strings.Join(parts, "\n  "))
		errMap := map[int]string{}
		for _, f := range failures {
			errMap[f.item.index] = f.err.Error()
		}
		sendDownloadWebhook(cl, false, buildWebhookItems(items, errMap), len(items), len(failures), err.Error())
		return err
	}
	if !opts.ListFormats {
		progress.allDone()
		if len(items) > 1 {
			logInfof("全部完成：共 %d 项\n", len(items))
		}
		if len(inputs) > 0 {
			sendDownloadWebhook(cl, true, buildWebhookItems(items, nil), len(items), 0, "")
		}
	}
	return nil
}

func allItemsSucceeded(items []runItem) bool {
	if len(items) == 0 {
		return false
	}
	for _, it := range items {
		if it.outcome == nil || !it.outcome.Finished || !it.outcome.Succeeded {
			return false
		}
	}
	return true
}

func validateAudioPref(s string) error {
	p := strings.ToLower(strings.TrimSpace(s))
	if p == "" || p == "auto" || p == "best" || p == "自动" || p == "最高" || p == "none" || p == "no" || p == "无" ||
		p == "dolby" || p == "杜比" || p == "全景声" || p == "hires" || p == "hi-res" || p == "flac" || p == "无损" ||
		p == "192k" || p == "132k" || p == "64k" || p == "30280" || p == "30232" || p == "30216" {
		return nil
	}
	if _, err := strconv.Atoi(p); err == nil {
		return nil
	}
	return fmt.Errorf("不支持的音轨选项 %q（可用: auto/best/192k/132k/64k/dolby/hires/none 或音轨 id）", s)
}

func availableQualitiesSummary(play *PlayData) string {
	qs := availableQualities(play)
	if len(qs) == 0 {
		return "未知"
	}
	parts := make([]string, 0, len(qs))
	for _, q := range qs {
		parts = append(parts, fmt.Sprintf("%s(qn=%d)", qualityName(q), q))
	}
	return strings.Join(parts, "、")
}
