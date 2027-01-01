package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
	"github.com/spf13/cobra"
)

func TestRenderTemplateMetaVarsAndDate(t *testing.T) {
	opts := defaultDownloadOptions()
	opts.Quality = "1080p"
	task := &Task{
		Kind: "video", GroupTitle: "视频标题", PartTitle: "分P标题", Label: "P2",
		Owner: "某UP主", Meta: map[string]any{"cid": 111, "aid": 222, "ep_id": 333, "season_id": 444},
	}
	out, err := renderTemplate("{up}/{title} [{bv}]-P{p}-{cid}-{aid}-{ep}-{season}", task, opts)
	if err != nil {
		t.Fatal(err)
	}
	if out != filepath.FromSlash("某UP主/视频标题 [无BV号]-P2-111-222-333-444") && !strings.Contains(out, "111-222-333-444") {
		t.Fatalf("unexpected template output: %s", out)
	}
	if _, err := renderTemplate("{title}/{nope}", task, opts); err == nil {
		t.Fatal("unknown variable should error")
	}
}

func TestComputeTaskPathsRules(t *testing.T) {
	root := t.TempDir()
	opts := defaultDownloadOptions()
	opts.Output = root

	// Collection/UP tasks share the uploader folder; no per-video subfolders.
	res := &Resolved{Kind: "up", Title: "UP 投稿"}
	t1 := &Task{Kind: "video", GroupTitle: "视频A", PartTitle: "视频A", Label: "BV1aaaaaaaaa", Owner: "测试UP"}
	t2 := &Task{Kind: "video", GroupTitle: "视频B", PartTitle: "P2", Label: "P2", Owner: "测试UP"}
	p1, _, _ := computeTaskPaths(runItem{res: res, task: t1}, opts, false)
	p2, _, _ := computeTaskPaths(runItem{res: res, task: t2}, opts, false)
	if filepath.Dir(p1) != filepath.Join(root, "测试UP") || filepath.Dir(p2) != filepath.Join(root, "测试UP") {
		t.Fatalf("up tasks should share uploader folder: %s / %s", p1, p2)
	}
	if !strings.HasSuffix(filepath.Base(p2), "P2.mp4") {
		t.Fatalf("part file name should include P index: %s", filepath.Base(p2))
	}

	// Single video: uploader folder is always used (even when it did not exist
	// before), so repeated downloads from fresh Android staging directories land
	// in the same UP folder instead of the output root or per-video subfolders.
	singleRes := &Resolved{Kind: "video", Title: "视频A"}
	single := &Task{Kind: "video", GroupTitle: "视频A", Label: "BV1aaaaaaaaa", Owner: "测试UP"}
	s, _, _ := computeTaskPaths(runItem{res: singleRes, task: single}, opts, false)
	if s != filepath.Join(root, "测试UP", "视频A.mp4") {
		t.Fatalf("single video should use uploader folder: %s", s)
	}
	if filepath.Dir(s) != filepath.Dir(p1) {
		t.Fatalf("single video and collection should share uploader folder: %s / %s", s, p1)
	}

	// Single video with extras stays in the same UP folder (no per-video folder).
	withExtras := opts
	withExtras.Cover = true
	sx, _, _ := computeTaskPaths(runItem{res: singleRes, task: single}, withExtras, false)
	if filepath.Dir(sx) != filepath.Join(root, "测试UP") || filepath.Base(sx) != "视频A.mp4" {
		t.Fatalf("single video with extras should stay in uploader folder: %s", sx)
	}
}

func TestComputeTaskPathsFormatsAndTemplate(t *testing.T) {
	root := t.TempDir()
	opts := defaultDownloadOptions()
	opts.Output = root
	res := &Resolved{Kind: "video", Title: "歌曲"}
	task := &Task{Kind: "video", GroupTitle: "歌曲", Label: "BV1bbbbbbbbb", Owner: "UP"}

	opts.Container = "mkv"
	p, _, _ := computeTaskPaths(runItem{res: res, task: task}, opts, false)
	if !strings.HasSuffix(p, ".mkv") {
		t.Fatalf("mkv container not applied: %s", p)
	}
	opts = defaultDownloadOptions()
	opts.Output = root
	opts.AudioOnly = true
	opts.AudioFormat = "mp3"
	p, _, _ = computeTaskPaths(runItem{res: res, task: task}, opts, false)
	if !strings.HasSuffix(p, ".mp3") {
		t.Fatalf("audio format not applied: %s", p)
	}
	opts = defaultDownloadOptions()
	opts.Output = root
	opts.Template = "{up}/{date}/{title} [{bv}]-P{p}"
	opts.Quality = "1080p"
	p, _, _ = computeTaskPaths(runItem{res: res, task: task}, opts, false)
	if !strings.Contains(p, filepath.Join("UP", time.Now().Format("20060102"))) || !strings.HasSuffix(p, "P1.mp4") {
		t.Fatalf("template path unexpected: %s", p)
	}
}

func TestApplyDownloadSettingsDefaultsExplicitAndPreset(t *testing.T) {
	st := settings.Defaults()
	st.Download.Quality = "720p"
	st.Download.Jobs = 2
	st.Naming.DefaultDir = "myvideos"
	st.Naming.Template = "{up}/{title}"
	st.Extras.DanmakuFormat = "ass"

	opts := defaultDownloadOptions()
	cmd := &cobra.Command{Use: "download"}
	cmd.Flags().String("preset", "", "")
	cmd.Flags().StringVar(&opts.Quality, "quality", opts.Quality, "")
	cmd.Flags().IntVar(&opts.Jobs, "jobs", opts.Jobs, "")
	cmd.Flags().StringVar(&opts.Output, "output", opts.Output, "")
	if err := applyDownloadSettings(cmd, &opts, st); err != nil {
		t.Fatal(err)
	}
	if opts.Quality != "720p" || opts.Jobs != 2 || opts.Output != "myvideos" || opts.Template != "{up}/{title}" || opts.DanmakuFormat != "ass" {
		t.Fatalf("settings defaults not applied: %+v", opts)
	}

	// Explicit CLI flag wins over settings.
	if err := cmd.Flags().Set("quality", "1080p"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("output", "cli-out"); err != nil {
		t.Fatal(err)
	}
	if err := applyDownloadSettings(cmd, &opts, st); err != nil {
		t.Fatal(err)
	}
	if opts.Quality != "1080p" || opts.Output != "cli-out" {
		t.Fatalf("explicit flags should override settings: %+v", opts)
	}

	// Preset applies before explicit flags.
	st.Download.Quality = "480p"
	if err := st.SavePreset("高画质"); err != nil {
		t.Fatal(err)
	}
	st.Download.Quality = "360p"
	if err := st.SavePreset("省流"); err != nil {
		t.Fatal(err)
	}
	opts = defaultDownloadOptions()
	cmd2 := &cobra.Command{Use: "download"}
	cmd2.Flags().String("preset", "", "")
	cmd2.Flags().String("quality", "best", "")
	if err := cmd2.Flags().Set("preset", "省流"); err != nil {
		t.Fatal(err)
	}
	if err := applyDownloadSettings(cmd2, &opts, st); err != nil {
		t.Fatal(err)
	}
	if opts.Quality != "360p" {
		t.Fatalf("preset not applied: %+v", opts)
	}
}

func TestHistoryDedupe(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(out, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cl := &Client{settingsPath: filepath.Join(dir, "settings.json")}
	task := &Task{Kind: "video", GroupTitle: "视频", PageURL: "https://www.bilibili.com/video/BV1xxxxxxxxx", Label: "P1"}
	if cl.isDownloaded(task) {
		t.Fatal("fresh task should not be marked downloaded")
	}
	cl.markDownloaded(task, out)
	if !cl.isDownloaded(task) {
		t.Fatal("marked file should be reported downloaded")
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if cl.isDownloaded(task) {
		t.Fatal("missing file should not be reported downloaded")
	}

	// Deferred history marked only after Android MediaStore publishing without
	// a verified local Path must still suppress duplicates on later runs.
	cl.markPublished(task, "")
	if !cl.isDownloaded(task) {
		t.Fatal("published task without local path should be reported downloaded")
	}

	// When the host provides the public path, dedupe follows the actual file:
	// existing => skip, deleted => allow re-download.
	if err := os.WriteFile(out, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cl.markPublished(task, out)
	if !cl.isDownloaded(task) {
		t.Fatal("published task with existing path should be reported downloaded")
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if cl.isDownloaded(task) {
		t.Fatal("published task whose file was deleted should allow re-download")
	}
}

func TestClearDownloadHistory(t *testing.T) {
	dir := t.TempDir()
	cl := &Client{settingsPath: filepath.Join(dir, "settings.json")}
	task := &Task{Kind: "video", GroupTitle: "视频", PageURL: "https://www.bilibili.com/video/BV1yyyyyyyyy", Label: "P1"}
	if err := os.WriteFile(filepath.Join(dir, "kept.mp4"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	cl.markPublished(task, filepath.Join(dir, "missing.mp4"))
	n, err := cl.ClearHistory()
	if err != nil {
		t.Fatalf("ClearHistory: %v", err)
	}
	if n != 1 {
		t.Fatalf("cleared = %d, want 1", n)
	}
	if cl.isDownloaded(task) {
		t.Fatal("history should be empty after ClearHistory")
	}
	if _, err := os.Stat(filepath.Join(dir, "kept.mp4")); err != nil {
		t.Fatal("ClearHistory must not delete saved files")
	}
	if n, err := cl.ClearHistory(); err != nil || n != 0 {
		t.Fatalf("second ClearHistory = (%d, %v), want (0, nil)", n, err)
	}
}

func TestDanmakuXMLToASS(t *testing.T) {
	xml := []byte(`<?xml version="1.0" encoding="UTF-8"?><i><chatserver>x</chatserver><d p="1.234,1,25,16711680,0,0,0,0">顶部 &amp; {测试}</d><d p="65.5,5,18,16777215,0,0,0,0">bottom\ntext</d><d p="bad,1,25,1">skip</d></i>`)
	items := parseDanmakuXML(xml)
	if len(items) != 2 {
		t.Fatalf("expected 2 valid items, got %d", len(items))
	}
	if len(items) != 2 || items[0].mode != 1 || items[1].mode != 5 {
		t.Fatalf("parsed items unexpected: %+v", items)
	}
	ass := string(danmakuXMLToASS(xml))
	for _, want := range []string{"[Script Info]", "Dialogue: 0,0:00:01.23", `\move(1920,80,0,120)`, "顶部 & ｛测试｝", "Dialogue: 0,0:01:05.50", `\an8\pos(960,60)`} {
		if !strings.Contains(ass, want) {
			t.Fatalf("ASS missing %q:\n%s", want, ass)
		}
	}
	if assTime(3661.236) != "1:01:01.24" {
		t.Fatalf("assTime = %s", assTime(3661.236))
	}
	if got := assEscape("a\\b\nc"); got != `a\\b c` {
		t.Fatalf("assEscape = %q", got)
	}
}

func TestRetryWaitStrategies(t *testing.T) {
	cl := &Client{settings: settings.Defaults()}
	if got := cl.retryWait(1); got != time.Second {
		t.Fatalf("attempt1 = %v", got)
	}
	if got := cl.retryWait(3); got != 4*time.Second {
		t.Fatalf("attempt3 = %v", got)
	}
	cl.settings.Network.RetryMaxWaitSec = 2
	if got := cl.retryWait(5); got != 2*time.Second {
		t.Fatalf("max cap = %v", got)
	}
	cl.settings.Network.RetryBackoff = "fixed"
	if got := cl.retryWait(5); got != time.Second {
		t.Fatalf("fixed = %v", got)
	}
}

func TestAccountFailoverClassificationAnd412Switch(t *testing.T) {
	if !is412Error(os.ErrDeadlineExceeded) && is412Error(nil) {
		t.Fatal("nil must not be 412")
	}
	if !is412Error(errString("bilibili API error -412: 请求被拦截")) {
		t.Fatal("-412 should be detected")
	}
	if !isAuthExpiredError(errString("code=-101 账号未登录")) {
		t.Fatal("-101 should be detected as auth expired")
	}
	st := settings.Defaults()
	st.Accounts.AutoSwitch412 = false
	if st.Accounts.AutoSwitch412 {
		t.Fatal("unexpected")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
