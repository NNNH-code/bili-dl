package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	minSegmentedBytes = 2 * 1024 * 1024
	rangeProbeTimeout = 6 * time.Second
)

type rangeProbeResult struct {
	url   string
	total int64
}

// probeRangeURL checks one candidate URL with a small Range request. It is
// bounded by rangeProbeTimeout so a dead/misbehaving CDN mirror cannot stall
// the whole download.
func urlHost(rawURL string) string {
	s := normalizeMediaURL(rawURL)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

func probeRangeURL(ctx context.Context, cl *Client, rawURL, referer string) (int64, bool) {
	host := urlHost(rawURL)
	probeCtx, cancel := context.WithTimeout(ctx, rangeProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, normalizeMediaURL(rawURL), nil)
	if err != nil {
		return 0, false
	}
	applyMediaHeaders(req, cl, referer)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := cl.http.Do(req)
	if err != nil {
		logDebugf("分片探测失败（网络超时或错误）: %s", host)
		return 0, false
	}
	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		logDebugf("分片探测失败: %s 返回 HTTP %d", host, resp.StatusCode)
		return 0, false
	}
	total := parseContentRangeTotal(resp.Header.Get("Content-Range"))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4))
	resp.Body.Close()
	if total < minSegmentedBytes {
		logDebugf("分片探测跳过: %s 文件仅 %s", host, formatSize(total))
		return 0, false
	}
	logDebugf("分片探测成功: %s 支持 Range（%s）", host, formatSize(total))
	return total, true
}

// pickRangeURL probes all candidate URLs (primary + backups) in parallel and
// returns the first one that actually supports Range requests. Bilibili's
// primary mirrors (especially PCDN/mcdn nodes) sometimes hang or reject Range
// while a backup CDN URL works fine, so never rely on urls[0] alone.
func pickRangeCandidates(ctx context.Context, cl *Client, urls []string, referer string) ([]string, int64, bool) {
	preferred, fallback := splitCDNCandidates(urls)
	probeGroup := func(candidates []string) (string, int64, bool) {
		if len(candidates) == 0 {
			return "", 0, false
		}
		probeCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		ch := make(chan rangeProbeResult, len(candidates))
		for _, u := range candidates {
			go func(u string) {
				total, ok := probeRangeURL(probeCtx, cl, u, referer)
				if ok {
					ch <- rangeProbeResult{url: u, total: total}
					return
				}
				ch <- rangeProbeResult{}
			}(u)
		}
		for range candidates {
			r := <-ch
			if r.url != "" {
				cancel()
				return r.url, r.total, true
			}
		}
		return "", 0, false
	}
	// Prefer Bilibili's public CDN mirrors first; only fall back to the
	// PCDN/other URLs returned by the API when none of them works.
	if u, total, ok := probeGroup(preferred); ok {
		logDebugf("优选 CDN 可用: %s", urlHost(u))
		return buildCDNOrder(u, preferred, fallback), total, true
	}
	if len(preferred) > 0 {
		logDebugf("所有优选 CDN 均不可用，改用 B 站返回的地址（PCDN/其他）")
	}
	if u, total, ok := probeGroup(fallback); ok {
		return buildCDNOrder(u, nil, fallback), total, true
	}
	return nil, 0, false
}

// pickRangeURL probes candidates and returns the first URL that supports Range.
// Kept as a convenience wrapper around pickRangeCandidates.
func pickRangeURL(ctx context.Context, cl *Client, urls []string, referer string) (string, int64, bool) {
	ordered, total, ok := pickRangeCandidates(ctx, cl, urls, referer)
	if !ok || len(ordered) == 0 {
		return "", 0, false
	}
	return ordered[0], total, true
}

// segLayout records how a destination file was split so a later run only
// resumes segments when the layout matches; otherwise stale chunks are dropped.
type segLayout struct {
	Total int64 `json:"total"`
	Segs  int   `json:"segs"`
}

func segMetaPath(dest string) string { return dest + ".segmeta" }

func clearSegFiles(dest string) {
	matches, _ := filepath.Glob(dest + ".seg[0-9][0-9][0-9]")
	for _, m := range matches {
		_ = os.Remove(m)
	}
	_ = os.Remove(segMetaPath(dest))
	_ = os.Remove(dest + ".segpart")
}

func segLayoutMatches(dest string, total int64, segCount int) bool {
	b, err := os.ReadFile(segMetaPath(dest))
	if err != nil {
		return false
	}
	var m segLayout
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	return m.Total == total && m.Segs == segCount
}

func segmentHave(path string, length int64) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if st.Size() <= 0 || st.Size() > length {
		return 0
	}
	return st.Size()
}

// rateLimiter shares one average-speed budget across all segment workers so
// parallel Range downloads still honour the user's per-file speed limit.
type rateLimiter struct {
	bps   float64
	mu    sync.Mutex
	start time.Time
	bytes int64
}

func newRateLimiter(limitKB int) *rateLimiter {
	if limitKB <= 0 {
		return nil
	}
	return &rateLimiter{bps: float64(limitKB) * 1024, start: time.Now()}
}

func (l *rateLimiter) wait(ctx context.Context, n int64) error {
	if l == nil || n <= 0 {
		return nil
	}
	l.mu.Lock()
	l.bytes += n
	delay := time.Duration(float64(l.bytes)/l.bps*float64(time.Second)) - time.Since(l.start)
	l.mu.Unlock()
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// trySegmentedDownload downloads dest using parallel HTTP Range requests when
// a candidate URL supports ranges. ok=false means "fall back to the normal
// single stream path" (small file, no range support, etc.).
func trySegmentedDownload(ctx context.Context, cl *Client, urls []string, dest, referer, label string, retries int, progress *downloadProgress, rng progressRange) (ok bool, err error) {
	segCount := cl.segments
	if segCount <= 1 {
		return false, nil
	}
	candidateURLs, total, found := pickRangeCandidates(ctx, cl, urls, referer)
	if !found || len(candidateURLs) == 0 {
		return false, nil // let the regular path handle non-Range downloads/errors
	}
	if int64(segCount) > total/minSegmentedBytes {
		segCount = int(total / minSegmentedBytes)
	}
	if segCount <= 1 {
		return false, nil
	}
	if retries < 0 {
		retries = 0
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return true, err
	}
	// Reuse segment files only when they were produced with the exact same
	// layout; otherwise they are stale/unsafe and must be discarded.
	if segLayoutMatches(dest, total, segCount) {
		_ = os.Remove(dest + ".segpart")
	} else {
		clearSegFiles(dest)
		meta, _ := json.Marshal(segLayout{Total: total, Segs: segCount})
		if err := os.WriteFile(segMetaPath(dest), meta, 0o644); err != nil {
			return true, err
		}
	}
	chunk := total / int64(segCount)
	type seg struct {
		idx        int
		start, end int64
		path       string
	}
	segs := make([]seg, 0, segCount)
	for i := 0; i < segCount; i++ {
		start := int64(i) * chunk
		end := start + chunk - 1
		if i == segCount-1 {
			end = total - 1
		}
		segs = append(segs, seg{idx: i, start: start, end: end, path: fmt.Sprintf("%s.seg%03d", dest, i)})
	}
	segBytes := make([]int64, len(segs))
	var resumed int64
	for _, s := range segs {
		length := s.end - s.start + 1
		if have := segmentHave(s.path, length); have > 0 {
			segBytes[s.idx] = have
			resumed += have
		}
	}
	if resumed > 0 {
		logDebugf("分片续传: %s 已有 %s / %s", label, formatSize(resumed), formatSize(total))
	}
	segCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	// Aggregate progress across all range workers so the GUI/CLI progress bar
	// moves smoothly instead of staying at 0% until concatenation finishes.
	var fp *fileProgress
	if progress != nil && progress.mode != "" {
		fp = progress.newFileProgress(label, rng, 0, total)
	}
	if fp != nil && resumed > 0 {
		fp.report(resumed, false)
	}
	updateProgress := func(idx int, cur int64, force bool) {
		mu.Lock()
		segBytes[idx] = cur
		var sum int64
		for _, b := range segBytes {
			sum += b
		}
		if fp != nil {
			fp.report(sum, force)
		}
		mu.Unlock()
	}
	limiter := newRateLimiter(cl.speedLimitKB)
	for _, s := range segs {
		wg.Add(1)
		go func(s seg) {
			defer wg.Done()
			length := s.end - s.start + 1
			var lastErr error
			for attempt := 0; attempt <= retries; attempt++ {
				if segCtx.Err() != nil {
					lastErr = segCtx.Err()
					break
				}
				have := segmentHave(s.path, length)
				updateProgress(s.idx, have, false)
				attemptWritten := have
				candURL := candidateURLs[attempt%len(candidateURLs)]
				written, e := fetchRange(segCtx, cl, candURL, s.start, s.end, s.path, referer, limiter, func(n int64) {
					attemptWritten += n
					updateProgress(s.idx, attemptWritten, false)
				})
				if e == nil && written == length {
					updateProgress(s.idx, length, true)
					return
				}
				if e == nil {
					e = fmt.Errorf("分段 %d 长度不完整: %d/%d", s.idx+1, written, length)
				}
				lastErr = e
				// Keep partial segment bytes so the next attempt or next run can
				// resume instead of wiping progress on stop/network failure.
				if segCtx.Err() != nil {
					break
				}
				if attempt < retries {
					wait := time.NewTimer(cl.retryWait(attempt + 1))
					select {
					case <-segCtx.Done():
						wait.Stop()
					case <-wait.C:
					}
				}
			}
			mu.Lock()
			if firstErr == nil {
				firstErr = lastErr
			}
			mu.Unlock()
			cancel()
		}(s)
	}
	wg.Wait()
	if firstErr != nil {
		// Deliberately keep all segment files and the layout marker: the user
		// stopped or the network failed mid-way, and rerunning resumes.
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		return true, fmt.Errorf("%s 分片下载失败: %w", label, firstErr)
	}
	if fp != nil {
		fp.report(total, true)
	}
	// Concatenate segment files into one output file. Segment files are only
	// removed after the final rename succeeds.
	tmpOut := dest + ".segpart"
	out, err := os.Create(tmpOut)
	if err != nil {
		return true, err
	}
	for _, s := range segs {
		in, err := os.Open(s.path)
		if err != nil {
			out.Close()
			return true, err
		}
		_, cpErr := io.Copy(out, in)
		in.Close()
		if cpErr != nil {
			out.Close()
			return true, cpErr
		}
	}
	if err := out.Close(); err != nil {
		return true, err
	}
	if err := os.Rename(tmpOut, dest); err != nil {
		return true, err
	}
	for _, s := range segs {
		_ = os.Remove(s.path)
	}
	_ = os.Remove(dest + ".segpart")
	_ = os.Remove(segMetaPath(dest))
	if fp != nil {
		fp.report(total, true)
		fp.done()
	}
	logInfof("  分片下载完成: %s（%d 分片，%s）\n", label, segCount, formatSize(total))
	return true, nil
}

func applyMediaHeaders(req *http.Request, cl *Client, referer string) {
	req.Header.Set("User-Agent", cl.ua)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
}

// fetchRange downloads [start,end] into outPath, appending to any valid
// partial bytes already present there. It returns the segment's final size on
// disk (existing bytes + newly written bytes).
func fetchRange(ctx context.Context, cl *Client, url string, start, end int64, outPath, referer string, limiter *rateLimiter, onProgress func(int64)) (int64, error) {
	length := end - start + 1
	var have int64
	if st, err := os.Stat(outPath); err == nil {
		have = st.Size()
		if have > length {
			_ = os.Remove(outPath)
			have = 0
		}
	}
	if have == length {
		return length, nil
	}
	reqStart := start + have
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return have, err
	}
	applyMediaHeaders(req, cl, referer)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", reqStart, end))
	resp, err := cl.http.Do(req)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		// Our partial file does not match the remote range; drop it so the next
		// attempt starts that segment from zero.
		_ = os.Remove(outPath)
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return 0, fmt.Errorf("HTTP 416 %s", strings.TrimSpace(string(b)))
	}
	if resp.StatusCode != http.StatusPartialContent {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return have, fmt.Errorf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	cr := parseContentRange(resp.Header.Get("Content-Range"))
	if !cr.Valid || cr.Start != reqStart || cr.End != end || cr.Total < end+1 {
		_ = os.Remove(outPath)
		return 0, fmt.Errorf("Content-Range 与请求区间不一致: 请求 %d-%d，返回 %q", reqStart, end, resp.Header.Get("Content-Range"))
	}
	if resp.ContentLength >= 0 && resp.ContentLength != end-reqStart+1 {
		_ = os.Remove(outPath)
		return 0, fmt.Errorf("Content-Length 与区间长度不一致: %d != %d", resp.ContentLength, end-reqStart+1)
	}
	flags := os.O_CREATE | os.O_WRONLY
	if have > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(outPath, flags, 0o644)
	if err != nil {
		return have, err
	}
	buf := make([]byte, 256*1024)
	written := have
	var cpErr error
	for {
		nr, rerr := resp.Body.Read(buf)
		if nr > 0 {
			nw, werr := f.Write(buf[:nr])
			if nw > 0 {
				written += int64(nw)
				if onProgress != nil {
					onProgress(int64(nw))
				}
			}
			if werr != nil {
				cpErr = werr
				break
			}
			if nr != nw {
				cpErr = io.ErrShortWrite
				break
			}
			if lerr := limiter.wait(ctx, int64(nw)); lerr != nil {
				cpErr = lerr
				break
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				cpErr = rerr
			}
			break
		}
	}
	closeErr := f.Close()
	if cpErr != nil {
		return written, cpErr
	}
	if closeErr != nil {
		return written, closeErr
	}
	if written != length {
		return written, fmt.Errorf("分段长度不完整: %d/%d", written, length)
	}
	return written, nil
}
