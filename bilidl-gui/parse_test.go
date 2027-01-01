package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseStatusLoggedIn(t *testing.T) {
	raw := `配置文件: C:\Users\demo\Downloads\bilidl\config.json
登录状态: 测试用户（UID 123456，Lv6，大会员）
头像: https://i0.hdslb.com/bfs/face/test-avatar.jpg
大会员: 已开通 (大会员)
Refresh Token: 未保存（通过扫码登录可获得自动刷新能力）
ffmpeg: C:\ffmpeg\bin\ffmpeg.exe (6.1.1-full_build-www.gyan.dev)
`
	st := parseStatus(raw)
	if !st.Account.LoggedIn {
		t.Fatal("expected logged in")
	}
	if st.Account.Name != "测试用户" {
		t.Fatalf("unexpected name: %q", st.Account.Name)
	}
	if st.Account.Level != 6 {
		t.Fatalf("expected level 6 (not 0), got %d", st.Account.Level)
	}
	if st.Account.Avatar != "https://i0.hdslb.com/bfs/face/test-avatar.jpg" {
		t.Fatalf("unexpected avatar: %q", st.Account.Avatar)
	}
	if st.Account.VIP != "大会员" {
		t.Fatalf("unexpected vip: %q", st.Account.VIP)
	}
	if st.Account.VIPText != "已开通 (大会员)" {
		t.Fatalf("unexpected vip text: %q", st.Account.VIPText)
	}
	if !st.FFmpegFound || st.FFmpegVersion != "6.1.1-full_build-www.gyan.dev" {
		t.Fatalf("unexpected ffmpeg: %+v", st)
	}
	if !strings.HasSuffix(st.ConfigPath, `config.json`) {
		t.Fatalf("unexpected config path: %q", st.ConfigPath)
	}
}

func TestParseStatusGuest(t *testing.T) {
	raw := "配置文件: /opt/bilidl/config.json\n登录状态: 未登录（游客）\nffmpeg: 未找到（请安装 ffmpeg 并加入 PATH）\n"
	st := parseStatus(raw)
	if st.Account.LoggedIn {
		t.Fatal("guest should not be logged in")
	}
	if st.FFmpegFound {
		t.Fatal("ffmpeg should be missing")
	}
}

func TestParseInfoVideo(t *testing.T) {
	raw := `标题: 【官方 MV】示例视频
类型: 普通投稿视频
UP主/主播: 示例UP主
简介: -
可选条目: 1
  P01 示例视频 - 第一段
可用清晰度（该视频 / 当前账号）: qn=112 1080P 高码率 / qn=80 1080P 高清 / qn=64 720P 准高清
默认 best 选择: qn=112 1080P 高码率 | 1920x1080 | 25 fps | 编码=AVC
`
	info := parseInfo(raw)
	if info.Title != "【官方 MV】示例视频" || info.Type != "普通投稿视频" || info.Up != "示例UP主" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.ItemCount != 1 || len(info.Items) != 1 || info.Items[0] != "P01 示例视频 - 第一段" {
		t.Fatalf("unexpected items: count=%d items=%v", info.ItemCount, info.Items)
	}
	if len(info.Qualities) != 3 {
		t.Fatalf("expected 3 qualities, got %+v", info.Qualities)
	}
	if info.SelectedQN != 112 || !info.Qualities[0].Selected {
		t.Fatalf("expected default qn 112 selected: %+v", info)
	}
	want := "qn=112 1080P 高码率 | 1920x1080 | 25 fps | 编码=AVC"
	if info.DefaultBest != want {
		t.Fatalf("unexpected default best: %q", info.DefaultBest)
	}
}

func TestParseInfoBangumiItems(t *testing.T) {
	raw := `标题: 示例番剧
类型: 番剧/影视
简介: 测试简介
可选条目: 3
  [1/3] EP01 第一集
  [2/3] EP02 第二集
  [3/3] EP03 第三集
可用清晰度（该视频 / 当前账号）: qn=125 HDR 真彩 / qn=120 4K 超高清 / qn=112 1080P 高码率
默认 best 选择: qn=125 HDR 真彩 | 3840x2160 | 23.976 fps | 编码=HEVC
`
	info := parseInfo(raw)
	if info.ItemCount != 3 || len(info.Items) != 3 {
		t.Fatalf("expected 3 bangumi items, got count=%d items=%v", info.ItemCount, info.Items)
	}
	if !strings.HasPrefix(info.Items[1], "[2/3] EP02") {
		t.Fatalf("unexpected item: %q", info.Items[1])
	}
	if info.SelectedQN != 125 || len(info.Qualities) != 3 {
		t.Fatalf("unexpected qualities: %+v", info)
	}
}

func TestParseInfoKeepsAllItems(t *testing.T) {
	var b strings.Builder
	b.WriteString("标题: 大收藏夹\n类型: 收藏夹\n可选条目: 120\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&b, "  [%d/120] 视频 %d [BV1%09d]\n", i, i, i)
	}
	info := parseInfo(b.String())
	if info.ItemCount != 120 || len(info.Items) != 120 {
		t.Fatalf("expected 120 items, got count=%d items=%d", info.ItemCount, len(info.Items))
	}
}

func TestParseFormatsDoesNotLeakTracks(t *testing.T) {
	raw := `共 1 个条目，列出格式信息（不会下载）：

标题: 示例视频 [P01] 标题
可用清晰度:
  → qn=112 1080P 高码率
    qn=80  1080P 高清
    qn=64  720P 准高清
视频轨 (6 种组合):
  → qn=112 1080P 高码率 | AVC | 1920x1080 | 25 fps | 5.25 Mbps
    qn=112 1080P 高码率 | HEVC | 1920x1080 | 25 fps | 1.34 Mbps
    qn=80 1080P 高清 | AVC | 1920x1080 | 25 fps | 2.63 Mbps
音频轨:
  → id=30280 192K | aac | 203 kbps | audio/mp4
`
	f := parseFormats(raw)
	if f.Title == "" || !strings.Contains(f.Title, "示例视频") {
		t.Fatalf("unexpected title: %q", f.Title)
	}
	if len(f.Qualities) != 3 {
		t.Fatalf("expected exactly 3 quality rows, got %+v", f.Qualities)
	}
	if f.SelectedQN != 112 || !f.Qualities[0].Selected {
		t.Fatalf("unexpected selected: %+v", f)
	}
}

func TestBuildDownloadArgs(t *testing.T) {
	req := DownloadRequest{
		Target:        "BV1GJ411x7h7\nhttps://www.bilibili.com/video/BV1xx411c7mD",
		Quality:       "best",
		Codec:         "auto",
		Audio:         "192k",
		Output:        "downloads",
		All:           true,
		IncludeExtras: true,
		Subtitle:      true,
		EmbedSubtitle: true,
		SubLang:       "zh-CN",
		Cover:         true,
		Danmaku:       true,
		SaveInfo:      true,
		Jobs:          2,
		Retries:       3,
		Duration:      "30",
		LiveFormat:    "flv",
		WaitLive:      true,
	}
	args, out, err := buildDownloadArgs(req, `C:\Users\demo\Downloads\bilidl`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != `C:\Users\demo\Downloads\bilidl\downloads` {
		t.Fatalf("unexpected output dir: %q", out)
	}
	cmd := formatCommand("bilidl", args)
	if !strings.HasPrefix(cmd, `bilidl ["download","BV1GJ411x7h7","https://www.bilibili.com/video/BV1xx411c7mD"`) {
		t.Fatalf("unexpected safe preview prefix: %s", cmd)
	}
	for _, want := range []string{
		`"-q","best"`, `"--codec","auto"`, `"--audio","192k"`, `"--all"`, `"--include-extras"`,
		`"-o","C:\\Users\\demo\\Downloads\\bilidl\\downloads"`,
		`"--subtitle"`, `"--embed-subtitle"`, `"--sub-lang","zh-CN"`, `"--cover"`, `"--danmaku"`, `"--save-info"`,
		`"-j","2"`, `"--retries","3"`, `"--duration","30s"`, `"--live-format","flv"`, `"--wait-live"`,
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("preview missing %q:\n%s", want, cmd)
		}
	}
	if strings.Contains(cmd, " -p ") || strings.Contains(cmd, "--stop-file") {
		t.Errorf("unexpected -p/--stop-file in preview: %s", cmd)
	}
}

func TestBuildDownloadArgsQualityAndValidation(t *testing.T) {
	base := DownloadRequest{Target: "BV1GJ411x7h7", Quality: "80", Codec: "hevc", Audio: "auto", Output: "out", Jobs: 1, LiveFormat: "ts"}
	args, out, err := buildDownloadArgs(base, "/opt/bilidl")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "/opt/bilidl/out" {
		t.Fatalf("unexpected out: %q", out)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-q 80") || !strings.Contains(joined, "--codec hevc") {
		t.Fatalf("unexpected args: %v", args)
	}

	cases := []struct {
		name string
		mod  func(*DownloadRequest)
		want string
	}{
		{"empty target", func(r *DownloadRequest) { r.Target = "  " }, "请先输入"},
		{"dash target", func(r *DownloadRequest) { r.Target = "-bad" }, "无效的链接"},
		{"bad quality", func(r *DownloadRequest) { r.Quality = "magic" }, "不支持的画质"},
		{"bad part", func(r *DownloadRequest) { r.Part = "1;rm" }, "选集格式"},
		{"bad duration", func(r *DownloadRequest) { r.Duration = "abc" }, "录制时长"},
		{"bad jobs", func(r *DownloadRequest) { r.Jobs = 99 }, "并发数"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.mod(&r)
			_, _, err := buildDownloadArgs(r, "/opt/bilidl")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestBuildDownloadArgsAudioOnly(t *testing.T) {
	req := DownloadRequest{
		Target:        "BV1GJ411x7h7",
		Quality:       "not-used",
		Codec:         "not-used",
		Audio:         "hires",
		AudioOnly:     true,
		Output:        "downloads",
		Subtitle:      true,
		SubLang:       "zh-CN",
		EmbedSubtitle: true,
		Danmaku:       true,
		Cover:         true,
		Jobs:          1,
		LiveFormat:    "ts",
	}
	args, out, err := buildDownloadArgs(req, "/opt/bilidl")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "/opt/bilidl/downloads" {
		t.Fatalf("unexpected output dir: %q", out)
	}
	cmd := formatCommand("bilidl", args)
	for _, want := range []string{
		`"download","BV1GJ411x7h7","--audio-only","--audio","hires"`,
		`"--subtitle"`, `"--sub-lang","zh-CN"`, `"--cover"`,
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("preview missing %q:\n%s", want, cmd)
		}
	}
	for _, unwanted := range []string{`"-q"`, `"--codec"`, `"--embed-subtitle"`, `"--danmaku"`} {
		if strings.Contains(cmd, unwanted) {
			t.Errorf("audio-only preview should not contain %q:\n%s", unwanted, cmd)
		}
	}

	bad := req
	bad.Audio = "none"
	_, _, err = buildDownloadArgs(bad, "/opt/bilidl")
	if err == nil || !strings.Contains(err.Error(), "必须保留音频") {
		t.Fatalf("expected audio-only + none error, got %v", err)
	}
}

func TestFormatCommandQuoting(t *testing.T) {
	got := formatCommand("bilidl", []string{"download", "BV1xx411c7mD", "-o", `C:\Users\demo\My Videos`})
	want := `bilidl ["download","BV1xx411c7mD","-o","C:\\Users\\demo\\My Videos"]`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// A URL containing shell metacharacters stays inside a JSON string instead
	// of becoming an unquoted shell command.
	evil := formatCommand("bilidl", []string{"download", "https://example.com/?a=1&b=$(id);calc"})
	if strings.HasPrefix(evil, "bilidl download") || strings.Contains(evil, " && ") {
		t.Fatalf("preview must not look like a shell command: %s", evil)
	}
	if !strings.Contains(evil, `"https://example.com/?a=1\u0026b=$(id);calc"`) {
		t.Fatalf("URL should be JSON-encoded: %s", evil)
	}
}

func TestSplitTargets(t *testing.T) {
	got := splitTargets("  BV1GJ411x7h7\n'ep341310'  \"https://b23.tv/abc\"  ")
	if len(got) != 3 || got[1] != "ep341310" || got[2] != "https://b23.tv/abc" {
		t.Fatalf("unexpected targets: %#v", got)
	}
}

func TestIsInfoItemLine(t *testing.T) {
	yes := []string{"  P01 title", "  EP01 title", "  [1/47] EP01 title"}
	for _, l := range yes {
		if !isInfoItemLine(l) {
			t.Errorf("expected item line: %q", l)
		}
	}
	no := []string{"标题: x", "   P01 too indented", "  [bad]", "  [1] "}
	for _, l := range no {
		if isInfoItemLine(l) {
			t.Errorf("unexpected item line: %q", l)
		}
	}
}

func TestNormalizeAvatarURL(t *testing.T) {
	good := map[string]string{
		"https://i0.hdslb.com/bfs/face/abc.jpg":          "https://i0.hdslb.com/bfs/face/abc.jpg",
		"http://i1.hdslb.com/bfs/face/abc.webp":          "https://i1.hdslb.com/bfs/face/abc.webp",
		"//i2.hdslb.com/bfs/face/abc.png":                "https://i2.hdslb.com/bfs/face/abc.png",
		"https://i0.hdslb.com/bfs/face/abc.jpg#fragment": "https://i0.hdslb.com/bfs/face/abc.jpg",
		"https://www.bilibili.com/avatar.jpg":            "https://www.bilibili.com/avatar.jpg",
	}
	for in, want := range good {
		got, err := normalizeAvatarURL(in)
		if err != nil || got != want {
			t.Errorf("normalizeAvatarURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"",
		"not a url",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"https://evil.com/avatar.jpg",
		"https://hdslb.com.evil.com/a.jpg",
		"https://evil-hdslb.com/a.jpg",
		"https://user:pass@i0.hdslb.com/a.jpg",
		"https://i0.hdslb.com.evil.com/a.jpg",
	}
	for _, in := range bad {
		if got, err := normalizeAvatarURL(in); err == nil {
			t.Errorf("normalizeAvatarURL(%q) unexpectedly succeeded: %q", in, got)
		}
	}
}

func TestBuildDownloadArgsContractLiveOnlyFlags(t *testing.T) {
	// VOD request (even with the live fields defaulted like JS sends) must
	// never produce --live-format / --wait-live / --duration arguments.
	vod := DownloadRequest{
		Target: "BV1YHU5zNEcc", Quality: "best", Codec: "auto", Audio: "auto",
		Container: "mp4", Output: "/tmp/out", Jobs: 1, Retries: 3,
		LiveFormat: "ts", WaitLive: false,
	}
	args, _, err := buildDownloadArgs(vod, "/tmp")
	if err != nil {
		t.Fatalf("VOD args error: %v", err)
	}
	for _, a := range args {
		if a == "--live-format" || a == "--wait-live" || a == "--duration" {
			t.Fatalf("VOD args leaked live-only flag: %v", args)
		}
	}

	// Live request passes live-only flags explicitly.
	live := DownloadRequest{
		Target: "https://live.bilibili.com/1", Quality: "best", Codec: "auto", Audio: "auto",
		Container: "mp4", Output: "/tmp/out", Jobs: 1, Retries: 3,
		LiveFormat: "flv", WaitLive: true, Duration: "30s",
	}
	args, _, err = buildDownloadArgs(live, "/tmp")
	if err != nil {
		t.Fatalf("live args error: %v", err)
	}
	joined := " " + strings.Join(args, " ") + " "
	for _, want := range []string{"--live-format flv", "--wait-live", "--duration 30s"} {
		if !strings.Contains(joined, " "+want+" ") {
			t.Fatalf("live args missing %q: %v", want, args)
		}
	}
}
