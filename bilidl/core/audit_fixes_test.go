package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCookieHeaderOnlyForBilibiliHosts(t *testing.T) {
	cl := &Client{cookies: map[string]string{"SESSDATA": "secret", "bili_jct": "token"}}
	if got := cl.cookieHeaderFor("https://api.bilibili.com/x/web-interface/nav"); !strings.Contains(got, "SESSDATA=secret") {
		t.Fatalf("bilibili API should receive cookies, got %q", got)
	}
	for _, raw := range []string{
		"https://upos-sz-mirrorali.bilivideo.com/upgcxcode/x.mp4",
		"https://notbilibili.com/x",
		"https://bilibili.com.evil.example/x",
		"https://v4.gh-proxy.org/https://api.bilibili.com/x",
	} {
		if got := cl.cookieHeaderFor(raw); got != "" {
			t.Fatalf("cookie leaked to %s: %q", raw, got)
		}
	}
}

func TestParseCookiesFiltersForeignDomains(t *testing.T) {
	raw := `[
		{"name":"SESSDATA","value":"ok","domain":".bilibili.com"},
		{"name":"github_session","value":"no","domain":".github.com"},
		{"name":"lookalike","value":"no","domain":"bilibili.com.evil.test"}
	]`
	m, err := parseCookies(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m["SESSDATA"] != "ok" || len(m) != 1 {
		t.Fatalf("got cookies %#v, want only bilibili SESSDATA", m)
	}
	if _, err := parseCookies(`[{"name":"sid","value":"x","domain":".example.com"}]`); err == nil {
		t.Fatal("foreign-only export should be rejected")
	}
}

func TestShortURLRejectsForeignRedirect(t *testing.T) {
	cl := &Client{ua: "test", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"https://evil.example/video/BV1xx411c7mD"}},
			Body:       ioNopCloser(""),
			Request:    r,
		}, nil
	})}}
	_, err := resolveShortURL(context.Background(), cl, "https://b23.tv/abc")
	if err == nil || !strings.Contains(err.Error(), "不允许") {
		t.Fatalf("foreign redirect should be rejected, got %v", err)
	}
	if !isAllowedShortHop(mustURL(t, "https://www.bilibili.com/video/BV1xx411c7mD")) {
		t.Fatal("bilibili target should be allowed")
	}
	if isAllowedShortHop(mustURL(t, "http://www.bilibili.com/video/BV1xx411c7mD")) {
		t.Fatal("plain http target must not be allowed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type nopReadCloser struct{ *strings.Reader }

func (nopReadCloser) Close() error { return nil }

func ioNopCloser(s string) nopReadCloser { return nopReadCloser{strings.NewReader(s)} }

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestRunFFmpegAtomicPreservesOldFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	final := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(final, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake-ffmpeg.sh")
	script := "#!/bin/sh\nout=\"\"\nfor a in \"$@\"; do out=\"$a\"; done\nif [ \"$FAKE_FAIL\" = 1 ]; then printf partial > \"$out\"; exit 1; fi\nprintf new > \"$out\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_FAIL", "1")
	err := runFFmpegAtomic(context.Background(), fake, nil, final)
	if err == nil {
		t.Fatal("expected failure")
	}
	b, _ := os.ReadFile(final)
	if string(b) != "old" {
		t.Fatalf("old output was destroyed: %q", b)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".bilidl-partial-*"))
	if len(matches) != 0 {
		t.Fatalf("temporary output left behind: %v", matches)
	}
	t.Setenv("FAKE_FAIL", "0")
	if err := runFFmpegAtomic(context.Background(), fake, nil, final); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(final)
	if string(b) != "new" {
		t.Fatalf("successful output not committed: %q", b)
	}
}

func TestParseAndValidateContentRange(t *testing.T) {
	cr := parseContentRange("bytes 100-199/500")
	if !cr.Valid || cr.Start != 100 || cr.End != 199 || cr.Total != 500 {
		t.Fatalf("unexpected range: %+v", cr)
	}
	for _, bad := range []string{"", "bytes */500", "bytes 20-10/500", "bytes 0-500/500", "bytes 0-9/*"} {
		if parseContentRange(bad).Valid {
			t.Fatalf("range %q should be invalid", bad)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 1-4/10")
		w.Header().Set("Content-Length", "4")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("xxxx"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	part := filepath.Join(dir, "f.bin.part")
	if err := os.WriteFile(part, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	cl := &Client{http: srv.Client(), ua: "test"}
	err := downloadFile(context.Background(), cl, []string{srv.URL + "/f"}, filepath.Join(dir, "f.bin"), "", "test", 0, nil, progressRange{start: 0, end: 1})
	if err == nil {
		t.Fatal("mismatched Content-Range should fail")
	}
	if _, statErr := os.Stat(part); !os.IsNotExist(statErr) {
		t.Fatalf("mismatched partial file should be removed, stat err=%v", statErr)
	}
}

func TestDefaultNamingAndTempFingerprintIsolateVideos(t *testing.T) {
	root := t.TempDir()
	opts := defaultDownloadOptions()
	opts.Output = root
	res := &Resolved{Kind: "video", Title: "同名标题"}
	mk := func(bv string) *Task {
		return &Task{Kind: "video", GroupTitle: "同名标题", PartTitle: "同名标题", Label: bv, Meta: map[string]any{"bvid": bv}}
	}
	p1, _, tmp1 := computeTaskPaths(runItem{res: res, task: mk("BV1aaaaaaaaa")}, opts, false)
	p2, _, tmp2 := computeTaskPaths(runItem{res: res, task: mk("BV1bbbbbbbbb")}, opts, false)
	if p1 == p2 || !strings.Contains(filepath.Base(p1), "BV1aaaaaaaaa") || !strings.Contains(filepath.Base(p2), "BV1bbbbbbbbb") {
		t.Fatalf("same-title videos should include their BV identity: %s / %s", p1, p2)
	}
	if tmp1 == tmp2 {
		t.Fatalf("different videos must not share temp dir: %s", tmp1)
	}
	hi := opts
	hi.Quality = "1080p"
	_, _, tmpHi := computeTaskPaths(runItem{res: res, task: mk("BV1aaaaaaaaa")}, hi, false)
	if tmpHi == tmp1 {
		t.Fatalf("quality change should use a fresh temp dir: %s", tmpHi)
	}
}

func TestConcurrentProgressAggregatesActiveItems(t *testing.T) {
	p := &downloadProgress{mode: "json", active: map[int]float64{}}
	p.total = 2
	f1 := p.newFileProgress("v1", progressRange{start: 0, end: 1, item: 1}, 0, 100)
	f1.report(50, true)
	p.item = 2
	f2 := p.newFileProgress("v2", progressRange{start: 0, end: 1, item: 2}, 0, 100)
	f2.report(50, true)
	p.mu.Lock()
	got := p.overallMultiLocked(2, 0.5)
	p.mu.Unlock()
	if got != 50 {
		t.Fatalf("two half-done items should report 50%%, got %d", got)
	}
	p.itemDoneFor(1)
	p.mu.Lock()
	got = p.overallMultiLocked(2, 0.5)
	p.mu.Unlock()
	if got != 75 {
		t.Fatalf("one done + one half-done should report 75%%, got %d", got)
	}
	_ = time.Now()
}
