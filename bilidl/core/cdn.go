package core

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// PreferredCDNHosts is the ordered list of Bilibili's public CDN mirrors.
// Regular upos media URLs are first rewritten to these hosts; Bilibili's own
// returned URLs (usually PCDN/mcdn nodes) are only used when none of these work.
var PreferredCDNHosts = []string{
	"upos-sz-mirrorali.bilivideo.com",   // ali 阿里云
	"upos-sz-mirroralio1.bilivideo.com", // alio1 阿里云
	"upos-sz-mirrorcos.bilivideo.com",   // cos 腾讯云
	"upos-sz-mirrorcosb.bilivideo.com",  // coso1 腾讯云 VOD 加速
	"upos-sz-mirrorcoso2.bilivideo.com", // coso2 腾讯云
	"upos-sz-mirrorhw.bilivideo.com",    // hw 华为云
	"upos-sz-mirrorhwo1.bilivideo.com",  // hwo1 华为云
	"upos-sz-mirrorhwo2.bilivideo.com",  // hwo2 华为云
	"upos-sz-mirror08c.bilivideo.com",   // 08c 华为云
	"upos-sz-mirror08h.bilivideo.com",   // 08h 华为云
	"upos-sz-mirror08ct.bilivideo.com",  // 08ct 华为云
	"upos-tf-all-hw.bilivideo.com",      // tf_hw 华为云
	"upos-tf-all-tx.bilivideo.com",      // tf_tx 腾讯云
	"upos-hz-mirrorakam.akamaized.net",  // akamai 海外
	"upos-sz-mirroraliov.bilivideo.com", // aliov 阿里云海外
	"upos-sz-mirrorcosov.bilivideo.com", // cosov 腾讯云海外
	"upos-sz-mirrorhwov.bilivideo.com",  // hwov 华为云海外
	"cn-hk-eq-bcache-01.bilivideo.com",  // hk_bcache Bilibili 海外
	"upos-sz-estgoss.bilivideo.com",     // 阿里云 OSS
	"upos-sz-estgcos.bilivideo.com",     // 腾讯云 OSS
}

var preferredCDNHostSet = func() map[string]bool {
	m := make(map[string]bool, len(PreferredCDNHosts))
	for _, h := range PreferredCDNHosts {
		m[strings.ToLower(h)] = true
	}
	return m
}()

// isBilibiliMediaURL reports whether raw looks like a Bilibili upos media URL
// whose host can be swapped for a mirror host while keeping path + signature.
func isBilibiliMediaURL(raw string) bool {
	u, err := url.Parse(normalizeMediaURL(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if u.User != nil {
		return false
	}
	isBiliVideoHost := host == "bilivideo.com" || strings.HasSuffix(host, ".bilivideo.com")
	isAkamai := host == "upos-hz-mirrorakam.akamaized.net" || strings.HasSuffix(host, ".akamaized.net")
	if isBiliVideoHost || isAkamai {
		return true
	}
	if host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") {
		return strings.Contains(strings.ToLower(u.Path), "/upgcxcode/")
	}
	// Signed PCDN URLs sometimes use third-party edge hosts. Only rewrite them
	// when they carry the standard /upgcxcode/ path and signed query parameters;
	// arbitrary hosts are never treated as Bilibili media.
	q := u.Query()
	return (u.Scheme == "https" || u.Scheme == "http") &&
		strings.Contains(strings.ToLower(u.Path), "/upgcxcode/") &&
		q.Get("deadline") != "" && q.Get("sign") != ""
}

// splitCDNCandidates expands Bilibili media URLs into the preferred mirror
// list plus the original URLs as fallback. Non-Bilibili/test URLs are returned
// unchanged as fallback so local tests and unusual sources still work.
func splitCDNCandidates(urls []string) (preferred []string, fallback []string) {
	seenFallback := map[string]bool{}
	originals := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := normalizeMediaURL(raw)
		if u == "" || seenFallback[u] {
			continue
		}
		seenFallback[u] = true
		originals = append(originals, u)
	}
	seenPreferred := map[string]bool{}
	for _, host := range PreferredCDNHosts {
		for _, raw := range originals {
			if !isBilibiliMediaURL(raw) {
				continue
			}
			u, err := url.Parse(raw)
			if err != nil || u.Host == "" {
				continue
			}
			cp := *u
			cp.Scheme = "https"
			cp.Host = host
			cand := cp.String()
			if seenPreferred[cand] {
				continue
			}
			seenPreferred[cand] = true
			preferred = append(preferred, cand)
		}
	}
	for _, raw := range originals {
		// If the original URL already is one of the preferred mirrors, it is
		// already probed in the preferred stage; keep fallback for PCDN/others.
		if seenPreferred[raw] {
			continue
		}
		fallback = append(fallback, raw)
	}
	return preferred, fallback
}

// probeMirrorURL checks a preferred mirror with a tiny Range request. It accepts
// both 206 and 200 (some mirrors ignore Range but are still downloadable).
func probeMirrorURL(ctx context.Context, cl *Client, rawURL, referer string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, rangeProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, normalizeMediaURL(rawURL), nil)
	if err != nil {
		return false
	}
	applyMediaHeaders(req, cl, referer)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := cl.http.Do(req)
	if err != nil {
		return false
	}
	ok := resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusOK
	if ok {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4))
	}
	resp.Body.Close()
	return ok
}

// pickStreamURL probes preferred mirrors in parallel and returns the first that
// responds, so a single-stream download does not waste the full timeout on a
// dead CDN host. ok=false means fall back to Bilibili's returned URLs.
func pickStreamURL(ctx context.Context, cl *Client, candidates []string, referer string) (string, bool) {
	if len(candidates) == 0 {
		return "", false
	}
	probeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		url string
		ok  bool
	}
	ch := make(chan result, len(candidates))
	for _, u := range candidates {
		go func(u string) {
			ch <- result{url: u, ok: probeMirrorURL(probeCtx, cl, u, referer)}
		}(u)
	}
	for range candidates {
		r := <-ch
		if r.ok {
			cancel()
			logDebugf("优选 CDN 可用: %s", urlHost(r.url))
			return r.url, true
		}
	}
	return "", false
}

// preferredStreamURL returns a working preferred mirror URL for single-stream
// fallback, if any preferred mirror is reachable.
func preferredStreamURL(ctx context.Context, cl *Client, urls []string, referer string) string {
	preferred, _ := splitCDNCandidates(urls)
	if len(preferred) == 0 {
		return ""
	}
	u, ok := pickStreamURL(ctx, cl, preferred, referer)
	if !ok {
		logDebugf("所有优选 CDN 均不可用，改用 B 站返回的地址（PCDN/其他）")
		return ""
	}
	return u
}

// orderedStreamURLs builds the single-stream attempt order. The first entry is
// the mirror that actually passed the probe, followed by Bilibili's original
// URLs (so a mirror that dies mid-transfer falls back quickly) and then the
// remaining preferred mirrors as extra retry candidates. If no preferred mirror
// responded, the original URLs are returned in their original order.
func orderedStreamURLs(ctx context.Context, cl *Client, urls []string, referer string) []string {
	preferred, fallback := splitCDNCandidates(urls)
	if len(preferred) == 0 {
		return append([]string{}, urls...)
	}
	chosen, ok := pickStreamURL(ctx, cl, preferred, referer)
	if !ok {
		logDebugf("所有优选 CDN 均不可用，改用 B 站返回的地址（PCDN/其他）")
		if len(fallback) > 0 {
			return fallback
		}
		return append([]string{}, urls...)
	}
	return buildCDNOrder(chosen, preferred, fallback)
}

// buildCDNOrder places the mirror that passed probing first, then Bilibili's
// returned URLs as the immediate fallback, then the remaining mirrors as extra
// retry candidates.
func buildCDNOrder(chosen string, preferred, fallback []string) []string {
	seen := make(map[string]bool, len(preferred)+len(fallback)+1)
	out := make([]string, 0, len(preferred)+len(fallback))
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	add(chosen)
	for _, u := range fallback {
		add(u)
	}
	for _, u := range preferred {
		add(u)
	}
	return out
}
