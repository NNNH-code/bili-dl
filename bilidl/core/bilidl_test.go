package core

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWbiMixinKeyKnownVector(t *testing.T) {
	got := wbiMixinKey("7cd084941338484aae1ad9425b84077c", "4932caff0ff746eab6f01bf08b70ac45")
	want := "ea1db124af3c7062474693fa704f4ff8"
	if got != want {
		t.Fatalf("mixin key = %q, want %q", got, want)
	}
}

func TestEncWBIStructure(t *testing.T) {
	img := "7cd084941338484aae1ad9425b84077c"
	sub := "4932caff0ff746eab6f01bf08b70ac45"
	q := encWBI(map[string]string{"foo": "bar!*()'", "b": "a b"}, img, sub)
	parts := strings.Split(q, "&")
	if len(parts) < 4 {
		t.Fatalf("unexpected query: %s", q)
	}
	last := parts[len(parts)-1]
	if !strings.HasPrefix(last, "w_rid=") {
		t.Fatalf("w_rid should be last: %s", q)
	}
	base := strings.TrimSuffix(q, "&"+last)
	sum := md5.Sum([]byte(base + wbiMixinKey(img, sub)))
	if last != "w_rid="+hex.EncodeToString(sum[:]) {
		t.Fatalf("w_rid mismatch for query %s", q)
	}
	// Filtered chars should be absent and space should be %20.
	if strings.Contains(base, "!") || !strings.Contains(base, "a%20b") {
		t.Fatalf("unexpected filtering/encoding: %s", base)
	}
}

func TestParseQualityAndFallback(t *testing.T) {
	cases := map[string]int{
		"best": -1, "": -1, "8k": 127, "dolby": 126, "HDR": 125, "sdr": 122,
		"4k": 120, "1080p60": 116, "1080p+": 112, "1080p": 80, "720p60": 74,
		"720p": 64, "480p": 32, "360p": 16, "240p": 6, "125": 125,
	}
	for in, want := range cases {
		got, err := parseQuality(in)
		if err != nil || got != want {
			t.Errorf("parseQuality(%q) = %d,%v want %d", in, got, err, want)
		}
	}
	if _, err := parseQuality("not-a-quality"); err == nil {
		t.Error("expected error for unknown quality")
	}
	avail := []int{16, 32, 64, 80, 112, 120, 122, 125}
	if q, exact := selectQualityQN(avail, -1); q != 125 || !exact {
		t.Fatalf("best=%d exact=%v, want 125", q, exact)
	}
	if q, exact := selectQualityQN(avail, 80); q != 80 || !exact {
		t.Fatalf("80 -> %d exact=%v", q, exact)
	}
	if q, exact := selectQualityQN(avail, 116); q != 112 || exact {
		t.Fatalf("116 fallback -> %d exact=%v, want 112 false", q, exact)
	}
	if q, exact := selectQualityQN([]int{16, 32, 64}, 120); q != 64 || exact {
		t.Fatalf("4k fallback -> %d exact=%v, want 64 false", q, exact)
	}
}

func TestSelectVideoAndAudio(t *testing.T) {
	play := &PlayData{
		Dash: &DashData{
			Video: []DashStream{
				{ID: 80, Codecid: 7, Codecs: "avc1.64002a", Bandwidth: 2000, Width: 1920, Height: 1080, BaseURL: "v-avc"},
				{ID: 80, Codecid: 12, Codecs: "hev1.1.6", Bandwidth: 1000, Width: 1920, Height: 1080, BaseURL: "v-hevc"},
				{ID: 112, Codecid: 12, Codecs: "hev1.1.6", Bandwidth: 3000, Width: 1920, Height: 1080, BaseURL: "v112"},
			},
			Audio: []DashStream{
				{ID: 30280, Codecs: "mp4a.40.2", Bandwidth: 300, BaseURL: "a192"},
				{ID: 30216, Codecs: "mp4a.40.2", Bandwidth: 60, BaseURL: "a64"},
			},
		},
	}
	vc, err := selectVideo(play, "best", "auto")
	if err != nil || vc.QN != 112 || vc.Codec != "hevc" || vc.Stream.MainURL() != "v112" {
		t.Fatalf("best video = %+v err=%v", vc, err)
	}
	vc, err = selectVideo(play, "1080p", "hevc")
	if err != nil || vc.QN != 80 || vc.Codec != "hevc" || !vc.CodecExact {
		t.Fatalf("hevc 1080p = %+v err=%v", vc, err)
	}
	vc, err = selectVideo(play, "8k", "av1")
	if err != nil || vc.QN != 112 || vc.Codec != "hevc" || vc.QualityExact || vc.CodecExact {
		t.Fatalf("fallback video = %+v err=%v", vc, err)
	}
	ac, err := selectAudio(play, "auto")
	if err != nil || ac.Stream.ID != 30280 || ac.Kind != "normal" {
		t.Fatalf("auto audio = %+v err=%v", ac, err)
	}
	ac, err = selectAudio(play, "dolby")
	if err != nil || ac.Stream.ID != 30280 || ac.Warning == "" {
		t.Fatalf("dolby fallback = %+v err=%v", ac, err)
	}
	ac, err = selectAudio(play, "none")
	if err != nil || ac.Kind != "none" {
		t.Fatalf("none audio = %+v err=%v", ac, err)
	}
}

func TestSRTFormatting(t *testing.T) {
	if got := srtTime(3723.456); got != "01:02:03,456" {
		t.Fatalf("srtTime = %q", got)
	}
	sb := &SubtitleBody{}
	sb.Body = append(sb.Body, struct {
		From    float64 `json:"from"`
		To      float64 `json:"to"`
		Content string  `json:"content"`
	}{1.2, 3.45, "你好\n世界"})
	got := subtitleToSRT(sb)
	want := "1\n00:00:01,200 --> 00:00:03,450\n你好\n世界\n\n"
	if got != want {
		t.Fatalf("srt=%q want %q", got, want)
	}
}

func TestSanitizeFilename(t *testing.T) {
	if got := sanitizeFilename(`a/b:c*?"<>|`); got != "a_b_c______" {
		t.Fatalf("sanitize = %q", got)
	}
	if got := sanitizeFilename("CON"); got != "_CON" {
		t.Fatalf("reserved = %q", got)
	}
	if got := sanitizeFilename("  hello.  "); got != "hello" {
		t.Fatalf("trim = %q", got)
	}
	if got := sanitizeFilename("中文 标题"); got != "中文 标题" {
		t.Fatalf("chinese = %q", got)
	}
}

func TestParseCookiesFormats(t *testing.T) {
	m, err := parseCookies("Cookie: SESSDATA=abc==; bili_jct=xyz; DedeUserID=123")
	if err != nil || m["SESSDATA"] != "abc==" || m["bili_jct"] != "xyz" || m["DedeUserID"] != "123" {
		t.Fatalf("header parse: %v %v", m, err)
	}
	m, err = parseCookies(`[{"name":"SESSDATA","value":"a"},{"name":"bili_jct","value":"b"}]`)
	if err != nil || m["SESSDATA"] != "a" || m["bili_jct"] != "b" {
		t.Fatalf("json array parse: %v %v", m, err)
	}
	m, err = parseCookies(`{"SESSDATA":"a","bili_jct":"b","n":42}`)
	if err != nil || m["SESSDATA"] != "a" || m["n"] != "42" {
		t.Fatalf("json object parse: %v %v", m, err)
	}
	netscape := "# Netscape HTTP Cookie File\n.bilibili.com\tTRUE\t/\tTRUE\t0\tSESSDATA\tabc\n.bilibili.com\tTRUE\t/\tTRUE\t0\tbili_jct\txyz\n"
	m, err = parseCookies(netscape)
	if err != nil || m["SESSDATA"] != "abc" || m["bili_jct"] != "xyz" {
		t.Fatalf("netscape parse: %v %v", m, err)
	}

	// Cookie-Editor / curl exports put HttpOnly cookies on "#HttpOnly_" lines.
	netscapeHTTPOnly := "# Netscape HTTP Cookie File\n" +
		"# https://curl.haxx.se/rfc/cookie_spec.html\n" +
		"#HttpOnly_.bilibili.com\tTRUE\t/\tTRUE\t2000000000\tSESSDATA\tabc%2Cdef%2A123\n" +
		"#HttpOnly_.bilibili.com\tTRUE\t/\tTRUE\t2000000000\tbili_jct\txyz789\n" +
		"#HttpOnly_.bilibili.com\tTRUE\t/\tTRUE\t2000000000\tDedeUserID\t1725148588\n" +
		".bilibili.com\tTRUE\t/\tFALSE\t2000000000\tCURRENT_QUALITY\t122\n" +
		"www.bilibili.com\tFALSE\t/\tFALSE\t2000000000\tassva5\tvalue with spaces\n" +
		".evilbilibili.com\tTRUE\t/\tFALSE\t2000000000\tleak\tnope\n" +
		".example.com\tTRUE\t/\tFALSE\t2000000000\tother\tnope\n" +
		".bilibili.com\tTRUE\t/\tFALSE\t1\texpired\told\n" +
		"# a normal comment\n" +
		"malformed line without tabs\n" +
		".bilibili.com\tMAYBE\t/\tFALSE\t1\tbadflag\tignored\n" +
		".bilibili.com\tTRUE\t/\tFALSE\tnotanumber\tbadtime\tignored\n"
	m, err = parseCookies(netscapeHTTPOnly)
	if err != nil {
		t.Fatalf("netscape httpOnly parse error: %v", err)
	}
	want := map[string]string{
		"SESSDATA":        "abc%2Cdef%2A123",
		"bili_jct":        "xyz789",
		"DedeUserID":      "1725148588",
		"CURRENT_QUALITY": "122",
		"assva5":          "value with spaces",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("httpOnly netscape %s = %q, want %q", k, m[k], v)
		}
	}
	if _, ok := m["badflag"]; ok {
		t.Error("badflag cookie should be ignored")
	}
	if _, ok := m["badtime"]; ok {
		t.Error("badtime cookie should be ignored")
	}
	if _, ok := m["leak"]; ok {
		t.Error("lookalike domain cookie must be ignored")
	}
	if _, ok := m["other"]; ok {
		t.Error("third-party domain cookie must be ignored")
	}
	if _, ok := m["expired"]; ok {
		t.Error("expired cookie must be ignored")
	}
	// CRLF exports and lowercase #httponly_ should also work.
	crlf := "# Netscape HTTP Cookie File\r\n#HttpOnly_.bilibili.com\tTRUE\t/\tTRUE\t0\tbili_jct\tcrlfval\r\n"
	m, err = parseCookies(crlf)
	if err != nil || m["bili_jct"] != "crlfval" {
		t.Fatalf("netscape CRLF parse: %v %v", m, err)
	}
	// Only HttpOnly cookies in the file should still be recognized.
	onlyHTTPOnly := "# Netscape HTTP Cookie File\n#HttpOnly_.bilibili.com\tTRUE\t/\tTRUE\t0\tSESSDATA\tonly\n"
	m, err = parseCookies(onlyHTTPOnly)
	if err != nil || m["SESSDATA"] != "only" {
		t.Fatalf("netscape only-HttpOnly parse: %v %v", m, err)
	}
}

func TestParseIndexSpec(t *testing.T) {
	sel, err := parseIndexSpec("1,3-5,3", 10)
	if err != nil || fmt.Sprint(sel) != "[1 3 4 5]" {
		t.Fatalf("sel=%v err=%v", sel, err)
	}
	sel, err = parseIndexSpec("8-", 10)
	if err != nil || fmt.Sprint(sel) != "[8 9 10]" {
		t.Fatalf("open range=%v err=%v", sel, err)
	}
	if _, err := parseIndexSpec("0", 10); err == nil {
		t.Error("expected error for 0")
	}
	if _, err := parseIndexSpec("9-12", 10); err == nil {
		t.Error("expected error for out of range")
	}
}

func TestCorrespondPath(t *testing.T) {
	p, err := makeCorrespondPath(1234567890123)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{256}$`).MatchString(p) {
		t.Fatalf("unexpected correspondPath length/content: len=%d", len(p))
	}
}

func TestDownloadResumeAndRetry(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 65536) // 1 MiB
	var failFirst int32 = 1
	var rangeSeen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&failFirst, -1) >= 0 {
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		rangeSeen.Store(r.Header.Get("Range"))
		start := 0
		if rh := r.Header.Get("Range"); strings.HasPrefix(rh, "bytes=") {
			spec := strings.TrimSuffix(strings.TrimPrefix(rh, "bytes="), "-")
			fmt.Sscanf(spec, "%d", &start)
			if start >= len(data) {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(data)))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)-start))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[start:])
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "file.bin")
	if err := os.WriteFile(dest+".part", data[:1000], 0o644); err != nil {
		t.Fatal(err)
	}
	cl := &Client{ua: "test", http: srv.Client()}
	if err := downloadFile(context.Background(), cl, []string{srv.URL}, dest, "", "test", 2, nil, progressRange{}); err != nil {
		t.Fatalf("download failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("content mismatch: got %d bytes", len(got))
	}
	if v, _ := rangeSeen.Load().(string); v != "bytes=1000-" {
		t.Fatalf("Range header = %q, want bytes=1000-", v)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part should be renamed away: %v", err)
	}
}

func TestReadDecodedDeflateRaw(t *testing.T) {
	// Verify raw deflate decoding helper indirectly with httptest + custom transport disabled compression.
	payload := []byte("<?xml version=\"1.0\"?><i><d>hi</d></i>")
	var buf bytes.Buffer
	// raw flate using compress/flate
	fw, _ := flate.NewWriter(&buf, flate.DefaultCompression)
	_, _ = fw.Write(payload)
	_ = fw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "deflate")
		w.Header().Set("Content-Type", "text/xml")
		_, _ = io.Copy(w, bytes.NewReader(buf.Bytes()))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := readDecodedBody(resp)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("decoded=%q err=%v", got, err)
	}
}

func TestLiveQualityAliasesAndSelection(t *testing.T) {
	q, _, err := parseLiveQN("蓝光", nil)
	if err != nil || q != 400 {
		t.Fatalf("蓝光 -> %d,%v", q, err)
	}
	q, _, err = parseLiveQN("best", nil)
	if err != nil || q != 10000 {
		t.Fatalf("best -> %d,%v", q, err)
	}
	play := &LivePlayURL{
		GQnDesc: []LiveQNDesc{{Qn: 10000, Desc: "原画"}, {Qn: 400, Desc: "蓝光"}},
		Stream: []LiveStream{
			{ProtocolName: "http_stream", Format: []LiveFormat{
				{FormatName: "flv", Codec: []LiveCodec{
					{CodecName: "avc", CurrentQN: 10000, AcceptQN: []int{10000, 400}, BaseURL: "/live/avc", URLInfo: []LiveURLInfo{{Host: "https://cdn.example"}}},
					{CodecName: "avc", CurrentQN: 400, AcceptQN: []int{400}, BaseURL: "/live/avc400", URLInfo: []LiveURLInfo{{Host: "https://cdn.example"}}},
					{CodecName: "hevc", CurrentQN: 400, AcceptQN: []int{400}, BaseURL: "/live/hevc", URLInfo: []LiveURLInfo{{Host: "https://cdn.example"}}},
				}},
			}},
		},
	}
	ch, err := selectLiveChoice(play, 10000, "auto")
	if err != nil || ch.URL != "https://cdn.example/live/avc" || ch.QN != 10000 || ch.Codec != "avc" {
		t.Fatalf("best live choice = %+v err=%v", ch, err)
	}
	ch, err = selectLiveChoice(play, 400, "auto")
	if err != nil || ch.URL != "https://cdn.example/live/avc400" || ch.QN != 400 || ch.Format != "flv" {
		t.Fatalf("400 live choice = %+v err=%v", ch, err)
	}
	ch, err = selectLiveChoice(play, 20000, "auto")
	if err != nil || ch.QN != 10000 || ch.Warning == "" {
		t.Fatalf("fallback live choice = %+v err=%v", ch, err)
	}
}

func TestUserSummaryReadsLevelInfo(t *testing.T) {
	var nav NavResp
	// Trimmed /x/web-interface/nav shape: no top-level "level", only level_info.current_level.
	if err := json.Unmarshal([]byte(`{"code":0,"data":{"isLogin":true,"uname":"tester","mid":42,"level_info":{"current_level":6},"vipStatus":1,"vipType":1,"vip_label":{"text":"大会员"}}}`), &nav); err != nil {
		t.Fatal(err)
	}
	got := userSummary(&nav)
	if !strings.Contains(got, "Lv6") || strings.Contains(got, "Lv0") {
		t.Fatalf("expected Lv6 in summary, got %q", got)
	}
	var legacy NavResp
	if err := json.Unmarshal([]byte(`{"code":0,"data":{"isLogin":true,"uname":"legacy","mid":7,"level":4}}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if got := userSummary(&legacy); !strings.Contains(got, "Lv4") {
		t.Fatalf("expected legacy fallback Lv4, got %q", got)
	}
}

func TestPortableConfigPath(t *testing.T) {
	exeDir := t.TempDir()
	exe := filepath.Join(exeDir, "bilidl.exe")
	if got, want := portableConfigPath(exe), filepath.Join(exeDir, "config.json"); got != want {
		t.Fatalf("portableConfigPath = %q, want %q", got, want)
	}
}

func TestNormalizeDownloadOptionsLogic(t *testing.T) {
	// Defaults should pass and be normalized.
	base := defaultDownloadOptions()
	if err := normalizeDownloadOptions(&base); err != nil {
		t.Fatalf("default options unexpected error: %v", err)
	}
	if base.LiveFormat != "ts" || base.Output != "downloads" || base.Quality != "best" {
		t.Fatalf("unexpected defaults: %+v", base)
	}

	cases := []struct {
		name string
		mod  func(*DownloadOptions)
		want string
	}{
		{"all and part", func(o *DownloadOptions) { o.All = true; o.PartSpec = "1-2" }, "--all 与 --part"},
		{"include extras without all", func(o *DownloadOptions) { o.IncludeExtras = true }, "--include-extras 需要与 --all"},
		{"sub lang without subtitle", func(o *DownloadOptions) { o.SubLang = "zh-CN" }, "--sub-lang 需要与"},
		{"audio only with none", func(o *DownloadOptions) { o.AudioOnly = true; o.Audio = "none" }, "--audio-only 不能与 --audio none"},
		{"audio only with no", func(o *DownloadOptions) { o.AudioOnly = true; o.Audio = "无" }, "--audio-only 不能与 --audio none"},
		{"audio only with embed subtitle", func(o *DownloadOptions) { o.AudioOnly = true; o.EmbedSubtitle = true }, "--audio-only 不能与 --embed-subtitle"},
		{"audio only with danmaku", func(o *DownloadOptions) { o.AudioOnly = true; o.Danmaku = true }, "--audio-only 不能与 --danmaku"},
		{"bad live format", func(o *DownloadOptions) { o.LiveFormat = "avi" }, "不支持的 --live-format"},
		{"bad audio", func(o *DownloadOptions) { o.Audio = "999x" }, "不支持的音轨选项"},
		{"bad codec", func(o *DownloadOptions) { o.Codec = "vp9" }, "不支持的编码"},
		{"negative duration", func(o *DownloadOptions) { o.Duration = -5 * time.Second }, "--duration 不能为负数"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := defaultDownloadOptions()
			tc.mod(&o)
			err := normalizeDownloadOptions(&o)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	valid := []struct {
		name string
		mod  func(*DownloadOptions)
	}{
		{"audio only with subtitle and cover", func(o *DownloadOptions) {
			o.AudioOnly = true
			o.Audio = "hires"
			o.Subtitle = true
			o.SubLang = "zh-CN"
			o.Cover = true
			o.SaveInfo = true
		}},
		{"embed only with lang", func(o *DownloadOptions) { o.EmbedSubtitle = true; o.SubLang = "all" }},
		{"all extras", func(o *DownloadOptions) { o.All = true; o.IncludeExtras = true }},
		{"audio none video only", func(o *DownloadOptions) { o.Audio = "none" }},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			o := defaultDownloadOptions()
			tc.mod(&o)
			if err := normalizeDownloadOptions(&o); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateDownloadOptionsForItems(t *testing.T) {
	vodItems := []runItem{{task: &Task{Kind: "video"}}}
	liveItems := []runItem{{task: &Task{Kind: "live"}}}
	mixedItems := []runItem{{task: &Task{Kind: "video"}}, {task: &Task{Kind: "live"}}}

	cases := []struct {
		name  string
		items []runItem
		mod   func(*DownloadOptions)
		want  string
	}{
		{"live audio only", liveItems, func(o *DownloadOptions) { o.AudioOnly = true }, "直播录制不支持仅音频"},
		{"live subtitle", liveItems, func(o *DownloadOptions) { o.Subtitle = true }, "直播录制不支持字幕"},
		{"live embed subtitle", liveItems, func(o *DownloadOptions) { o.EmbedSubtitle = true }, "直播录制不支持字幕"},
		{"live danmaku", liveItems, func(o *DownloadOptions) { o.Danmaku = true }, "直播录制不支持弹幕"},
		{"live all", liveItems, func(o *DownloadOptions) { o.All = true }, "直播录制不支持选集"},
		{"live part", liveItems, func(o *DownloadOptions) { o.PartSpec = "1" }, "直播录制不支持选集"},
		{"vod duration", vodItems, func(o *DownloadOptions) { o.Duration = 30 * time.Second }, "--duration 仅用于直播"},
		{"vod wait live", vodItems, func(o *DownloadOptions) { o.WaitLive = true; o.WaitLiveExplicit = true }, "--wait-live 仅用于直播"},
		{"vod live format flag", vodItems, func(o *DownloadOptions) { o.LiveFormatExplicit = true }, "--live-format 仅用于直播"},
		{"vod live format flv", vodItems, func(o *DownloadOptions) { o.LiveFormat = "flv"; o.LiveFormatExplicit = true }, "--live-format 仅用于直播"},
		{"mixed live-only flags rejected for live", mixedItems, func(o *DownloadOptions) { o.Subtitle = true }, "直播录制不支持字幕"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := defaultDownloadOptions()
			tc.mod(&o)
			if err := normalizeDownloadOptions(&o); err != nil {
				t.Fatalf("normalize failed too early: %v", err)
			}
			err := validateDownloadOptionsForItems(o, tc.items)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	// Valid combinations by content type.
	okCases := []struct {
		name  string
		items []runItem
		mod   func(*DownloadOptions)
	}{
		{"live with duration and cover", liveItems, func(o *DownloadOptions) {
			o.Duration = 30 * time.Second
			o.Cover = true
			o.LiveFormat = "flv"
			o.LiveFormatExplicit = true
		}},
		{"vod normal", vodItems, func(o *DownloadOptions) { o.Audio = "none" }},
		{"vod ignores settings live format", vodItems, func(o *DownloadOptions) { o.LiveFormat = "flv" }},
		{"vod ignores settings wait live", vodItems, func(o *DownloadOptions) { o.WaitLive = true }},
		{"vod audio only subtitle", vodItems, func(o *DownloadOptions) { o.AudioOnly = true; o.Subtitle = true; o.SubLang = "zh-CN" }},
		{"vod embed subtitle", vodItems, func(o *DownloadOptions) { o.EmbedSubtitle = true }},
		{"list formats ignores live-only flags", liveItems, func(o *DownloadOptions) { o.ListFormats = true; o.Subtitle = true; o.Duration = 10 * time.Second }},
		{"mixed with live-only flags allowed", mixedItems, func(o *DownloadOptions) { o.Duration = 30 * time.Second; o.WaitLive = true }},
	}
	for _, tc := range okCases {
		t.Run(tc.name, func(t *testing.T) {
			o := defaultDownloadOptions()
			tc.mod(&o)
			if err := normalizeDownloadOptions(&o); err != nil {
				t.Fatalf("normalize error: %v", err)
			}
			if err := validateDownloadOptionsForItems(o, tc.items); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestProgressEventsJSON(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	p := &downloadProgress{mode: "json"}
	p.resolving("正在解析视频信息…")
	p.itemsReady(2)
	p.itemStart(1, 2)
	fp := p.newFileProgress("视频 1080P AVC", progressRange{start: 0, end: 0.48}, 0, 1000)
	fp.report(500, true)
	fp.done()
	p.stage("merge", "正在使用 ffmpeg 混流…")
	p.itemDone()
	p.itemStart(2, 2)
	fp2 := p.newFileProgress("音频 192K", progressRange{start: 0.48, end: 0.95}, 0, 1000)
	fp2.report(1000, true)
	fp2.done()
	p.itemDone()
	p.allDone()
	_ = w.Close()
	os.Stdout = old
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()

	var events []progressEvent
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !strings.HasPrefix(line, progressMarker) {
			t.Fatalf("unexpected non-progress line: %q", line)
		}
		var ev progressEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, progressMarker)), &ev); err != nil {
			t.Fatalf("bad progress JSON %q: %v", line, err)
		}
		events = append(events, ev)
	}
	if len(events) < 6 {
		t.Fatalf("expected several progress events, got %d: %+v", len(events), events)
	}
	lastPct := -1
	sawDownload := false
	sawMerge := false
	for _, ev := range events {
		if ev.Stage == "download" {
			sawDownload = true
		}
		if ev.Stage == "merge" {
			sawMerge = true
		}
		if ev.Percent >= 0 {
			if ev.Percent < lastPct {
				t.Fatalf("percent went backwards: %d -> %d (%+v)", lastPct, ev.Percent, ev)
			}
			lastPct = ev.Percent
		}
	}
	if !sawDownload || !sawMerge {
		t.Fatalf("missing stages: download=%v merge=%v events=%+v", sawDownload, sawMerge, events)
	}
	if events[len(events)-1].Stage != "done" || events[len(events)-1].Percent != 100 || events[len(events)-1].Completed != 2 {
		t.Fatalf("unexpected final event: %+v", events[len(events)-1])
	}
	for _, ev := range events {
		if ev.Stage == "download" && ev.Label == "视频 1080P AVC" && ev.TotalBytes == 1000 && ev.Bytes > 0 {
			return
		}
	}
	t.Fatalf("missing video byte-progress event: %+v", events)
}

func TestSegmentedDownloadReportsProgress(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4*1024*1024/16) // 4 MiB -> 2 segments
	total := len(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rh := r.Header.Get("Range")
		if !strings.HasPrefix(rh, "bytes=") {
			http.Error(w, "range required", http.StatusBadRequest)
			return
		}
		spec := strings.TrimPrefix(rh, "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		if len(parts) != 2 {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		var start, end int
		fmt.Sscanf(parts[0], "%d", &start)
		if parts[1] == "" {
			end = total - 1
		} else {
			fmt.Sscanf(parts[1], "%d", &end)
		}
		if start < 0 || start >= total || end >= total || end < start {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		chunk := data[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(chunk)))
		w.WriteHeader(http.StatusPartialContent)
		fl, _ := w.(http.Flusher)
		for off := 0; off < len(chunk); off += 256 * 1024 {
			to := off + 256*1024
			if to > len(chunk) {
				to = len(chunk)
			}
			_, _ = w.Write(chunk[off:to])
			if fl != nil {
				fl.Flush()
			}
			// Space out progress events for the JSON throttler; skip tiny probe.
			if len(chunk) > 1<<20 {
				time.Sleep(140 * time.Millisecond)
			}
		}
	}))
	defer srv.Close()

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	var sb strings.Builder
	doneRead := make(chan struct{})
	go func() {
		b, _ := io.ReadAll(r)
		sb.Write(b)
		close(doneRead)
	}()

	dest := filepath.Join(t.TempDir(), "segmented.bin")
	cl := &Client{ua: "test", http: srv.Client(), segments: 2}
	p := &downloadProgress{mode: "json"}
	p.itemsReady(1)
	p.itemStart(1, 1)
	ok, derr := trySegmentedDownload(context.Background(), cl, []string{srv.URL}, dest, "", "视频 1080P", 1, p, progressRange{start: 0, end: 0.48})
	_ = w.Close()
	os.Stdout = old
	<-doneRead
	_ = r.Close()
	if derr != nil || !ok {
		t.Fatalf("segmented download ok=%v err=%v", ok, derr)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("segmented output mismatch: err=%v len=%d", err, len(got))
	}
	raw := sb.String()
	var percents []int
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, progressMarker) {
			continue
		}
		var ev progressEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, progressMarker)), &ev); err != nil {
			t.Fatalf("bad progress json: %v %q", err, line)
		}
		if ev.Stage == "download" {
			percents = append(percents, ev.Percent)
		}
	}
	if len(percents) < 3 {
		t.Fatalf("expected multiple download progress events, got %v (raw=%q)", percents, raw)
	}
	sawIntermediate := false
	for i, pct := range percents {
		if pct > 0 && pct < 48 {
			sawIntermediate = true
		}
		if i > 0 && pct < percents[i-1] {
			t.Fatalf("segmented percent went backwards: %v", percents)
		}
	}
	if !sawIntermediate {
		t.Fatalf("no intermediate segmented progress percent: %v", percents)
	}
	if percents[len(percents)-1] != 48 {
		t.Fatalf("final segmented percent = %v, want 48 (raw=%q)", percents, raw)
	}
}

func TestSegmentedDownloadFallsBackToWorkingMirror(t *testing.T) {
	data := bytes.Repeat([]byte("abcdefgh"), 4*1024*1024/8) // 4 MiB
	total := len(data)
	// Primary mirror hangs on every request until the client gives up.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	// Backup mirror supports Range properly.
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rh := strings.TrimPrefix(r.Header.Get("Range"), "bytes=")
		parts := strings.SplitN(rh, "-", 2)
		var start, end int
		fmt.Sscanf(parts[0], "%d", &start)
		if len(parts) < 2 || parts[1] == "" {
			end = total - 1
		} else {
			fmt.Sscanf(parts[1], "%d", &end)
		}
		if start < 0 || end >= total || end < start {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
	defer fast.Close()

	dest := filepath.Join(t.TempDir(), "mirror.bin")
	cl := &Client{ua: "test", http: fast.Client(), segments: 2}
	// The slow server must be probed with the same client; use a client that can reach both.
	cl.http = &http.Client{Timeout: 30 * time.Second}
	start := time.Now()
	ok, err := trySegmentedDownload(context.Background(), cl, []string{slow.URL, fast.URL}, dest, "", "视频", 0, nil, progressRange{start: 0, end: 1})
	if err != nil || !ok {
		t.Fatalf("segmented download via backup mirror: ok=%v err=%v", ok, err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("backup mirror was not selected promptly, took %v", elapsed)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("mirror output mismatch: err=%v len=%d", err, len(got))
	}
}

func TestSingleStreamKeepsPartOnCancelAndResumes(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 2*1024*1024/16) // 2 MiB
	const slowBytes = 1 << 20
	var phase atomic.Int32
	var rangeSeen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		if phase.Load() == 0 {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data[:slowBytes])
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
			return
		}
		rangeSeen.Store(r.Header.Get("Range"))
		start := 0
		if rh := r.Header.Get("Range"); strings.HasPrefix(rh, "bytes=") {
			fmt.Sscanf(strings.TrimSuffix(strings.TrimPrefix(rh, "bytes="), "-"), "%d", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)-start))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[start:])
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "single.bin")
	cl := &Client{ua: "test", http: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- downloadFile(ctx, cl, []string{srv.URL}, dest, "", "test", 0, nil, progressRange{})
	}()
	part := dest + ".part"
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := os.Stat(part); err == nil && st.Size() >= slowBytes {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	st, err := os.Stat(part)
	if err != nil || st.Size() < slowBytes {
		cancel()
		t.Fatalf("partial file was not written before cancel: err=%v size=%v", err, func() int64 {
			if st != nil {
				return st.Size()
			}
			return -1
		}())
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "context canceled") {
			t.Fatalf("expected canceled download, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("download did not stop after cancel")
	}
	st, err = os.Stat(part)
	if err != nil {
		t.Fatalf("single-stream partial file was deleted on stop: %v", err)
	}
	partSize := st.Size()

	phase.Store(1)
	if err := downloadFile(context.Background(), cl, []string{srv.URL}, dest, "", "test", 0, nil, progressRange{}); err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("resumed content mismatch: err=%v len=%d", err, len(got))
	}
	if v, _ := rangeSeen.Load().(string); v != fmt.Sprintf("bytes=%d-", partSize) {
		t.Fatalf("Range header = %q, want bytes=%d-", v, partSize)
	}
}

func TestSegmentedDownloadKeepsChunksOnCancelAndResumes(t *testing.T) {
	data := bytes.Repeat([]byte("abcdefgh"), 4*1024*1024/8) // 4 MiB -> 2 x 2 MiB
	total := len(data)
	const perSegSlow = 512 * 1024
	var phase atomic.Int32
	var mu sync.Mutex
	var resumedStarts []int
	parseRange := func(r *http.Request) (int, int) {
		rh := strings.TrimPrefix(r.Header.Get("Range"), "bytes=")
		parts := strings.SplitN(rh, "-", 2)
		var start, end int
		fmt.Sscanf(parts[0], "%d", &start)
		if len(parts) < 2 || parts[1] == "" {
			end = total - 1
		} else {
			fmt.Sscanf(parts[1], "%d", &end)
		}
		return start, end
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end := parseRange(r)
		if start == 0 && end == 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", total))
			w.Header().Set("Content-Length", "1")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[:1])
			return
		}
		if start < 0 || end >= total || end < start {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		if phase.Load() == 0 {
			_, _ = w.Write(data[start : start+perSegSlow])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done()
			return
		}
		mu.Lock()
		resumedStarts = append(resumedStarts, start)
		mu.Unlock()
		_, _ = w.Write(data[start : end+1])
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "segmented.bin")
	cl := &Client{ua: "test", http: srv.Client(), segments: 2}
	ctx, cancel := context.WithCancel(context.Background())
	type res struct {
		ok  bool
		err error
	}
	done := make(chan res, 1)
	go func() {
		ok, err := trySegmentedDownload(ctx, cl, []string{srv.URL}, dest, "", "视频", 0, nil, progressRange{})
		done <- res{ok, err}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s0, e0 := os.Stat(dest + ".seg000")
		s1, e1 := os.Stat(dest + ".seg001")
		if e0 == nil && e1 == nil && s0.Size() >= perSegSlow && s1.Size() >= perSegSlow {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, suffix := range []string{".seg000", ".seg001"} {
		st, err := os.Stat(dest + suffix)
		if err != nil || st.Size() < perSegSlow {
			cancel()
			t.Fatalf("segment %s was not written before cancel: err=%v", suffix, err)
		}
	}
	cancel()
	select {
	case r := <-done:
		if !r.ok || r.err == nil || !errors.Is(r.err, context.Canceled) {
			t.Fatalf("expected canceled segmented download, got ok=%v err=%v", r.ok, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("segmented download did not stop after cancel")
	}
	var segSizes []int64
	for _, suffix := range []string{".seg000", ".seg001"} {
		st, err := os.Stat(dest + suffix)
		if err != nil {
			t.Fatalf("segment %s was deleted on stop: %v", suffix, err)
		}
		segSizes = append(segSizes, st.Size())
	}
	if _, err := os.Stat(dest + ".segmeta"); err != nil {
		t.Fatalf("segment layout marker missing after stop: %v", err)
	}

	phase.Store(1)
	ok, err := trySegmentedDownload(context.Background(), cl, []string{srv.URL}, dest, "", "视频", 0, nil, progressRange{})
	if err != nil || !ok {
		t.Fatalf("segmented resume failed: ok=%v err=%v", ok, err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("segmented resumed content mismatch: err=%v len=%d", err, len(got))
	}
	mu.Lock()
	starts := append([]int(nil), resumedStarts...)
	mu.Unlock()
	half := total / 2
	want := map[int]bool{int(segSizes[0]): true, half + int(segSizes[1]): true}
	if len(starts) != 2 || !want[starts[0]] || !want[starts[1]] || starts[0] == starts[1] {
		t.Fatalf("resumed range starts = %v, want %v", starts, want)
	}
	if leftovers, _ := filepath.Glob(dest + ".seg*"); len(leftovers) > 0 {
		t.Fatalf("segment temp files left after success: %v", leftovers)
	}
}

func TestSegmentedDownloadHonorsSharedSpeedLimit(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4*1024*1024/16) // 4 MiB
	total := len(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rh := strings.TrimPrefix(r.Header.Get("Range"), "bytes=")
		parts := strings.SplitN(rh, "-", 2)
		var start, end int
		fmt.Sscanf(parts[0], "%d", &start)
		if len(parts) < 2 || parts[1] == "" {
			end = total - 1
		} else {
			fmt.Sscanf(parts[1], "%d", &end)
		}
		if start < 0 || end >= total || end < start {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "limited.bin")
	cl := &Client{ua: "test", http: srv.Client(), segments: 2, speedLimitKB: 4096} // 4 MiB/s aggregate => ~1s
	start := time.Now()
	ok, err := trySegmentedDownload(context.Background(), cl, []string{srv.URL}, dest, "", "视频", 0, nil, progressRange{})
	if err != nil || !ok {
		t.Fatalf("segmented download failed: ok=%v err=%v", ok, err)
	}
	elapsed := time.Since(start)
	if elapsed < 850*time.Millisecond {
		t.Fatalf("segmented download ignored shared speed limit: finished in %v, expected ~1s", elapsed)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("segmented download with speed limit took too long: %v", elapsed)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("limited output mismatch: err=%v len=%d", err, len(got))
	}
}
