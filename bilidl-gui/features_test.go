package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBuildDownloadArgsNewOptions(t *testing.T) {
	req := DownloadRequest{
		Target: "BV1xx", Quality: "1080p", Codec: "hevc", Audio: "192k",
		AudioOnly: true, Container: "mkv", AudioFormat: "flac", DanmakuFormat: "ass",
		Output: "/tmp/out", Jobs: 2, Retries: 1,
	}
	args, out, err := buildDownloadArgs(req, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	if out != "/tmp/out" {
		t.Fatalf("out = %s", out)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--audio-only", "--container mkv", "--audio-format flac"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in args: %s", want, joined)
		}
	}
	bad := req
	bad.Container = "avi"
	if _, _, err := buildDownloadArgs(bad, "/tmp"); err == nil {
		t.Fatal("invalid container should fail")
	}
	bad = req
	bad.AudioFormat = "ogg"
	if _, _, err := buildDownloadArgs(bad, "/tmp"); err == nil {
		t.Fatal("invalid audio format should fail")
	}
	bad = req
	bad.DanmakuFormat = "vtt"
	if _, _, err := buildDownloadArgs(bad, "/tmp"); err == nil {
		t.Fatal("invalid danmaku format should fail")
	}
	videoReq := DownloadRequest{Target: "BV1xx", Quality: "720p", Danmaku: true, DanmakuFormat: "ass", Container: "mkv"}
	args, _, err = buildDownloadArgs(videoReq, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "--container mkv") || !strings.Contains(joined, "--danmaku-format ass") || !strings.Contains(joined, "--danmaku") {
		t.Fatalf("video args missing new options: %s", joined)
	}
}

func TestSettingsAPIReadWriteAndValidation(t *testing.T) {
	dir := t.TempDir()
	srv := &Server{cliDir: dir}
	req := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	w := httptest.NewRecorder()
	srv.handleSettings(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		OK       bool           `json:"ok"`
		Path     string         `json:"path"`
		Settings map[string]any `json:"settings"`
		Defaults map[string]any `json:"defaults"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !got.OK || got.Settings == nil || got.Defaults == nil {
		t.Fatalf("bad GET response: %v %s", err, w.Body.String())
	}
	if filepath.Dir(got.Path) != dir {
		t.Fatalf("settings path = %s, want under %s", got.Path, dir)
	}

	// Load settings, modify a few fields, POST it back.
	st, err := srv.loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	st.General.Theme = "dark"
	st.Download.Quality = "1080p"
	st.Download.Container = "mkv"
	st.Naming.Template = "{up}/{title}"
	st.Naming.Conflict = "rename"
	st.Presets = nil
	if err := st.SavePreset("高画质"); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"settings": st})
	req = httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleSettings(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST status = %d: %s", w.Code, w.Body.String())
	}
	reloaded, err := srv.loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.General.Theme != "dark" || reloaded.Download.Quality != "1080p" || reloaded.Download.Container != "mkv" || reloaded.Naming.Conflict != "rename" || len(reloaded.Presets) != 1 {
		t.Fatalf("settings not persisted: %+v", reloaded)
	}

	// Invalid settings must be rejected without overwriting the file.
	reloaded.Download.Jobs = 99
	body, _ = json.Marshal(map[string]any{"settings": reloaded})
	req = httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleSettings(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid POST status = %d: %s", w.Code, w.Body.String())
	}
	after, _ := srv.loadSettings()
	if after.Download.Jobs == 99 {
		t.Fatal("invalid settings overwrote the file")
	}
}

func TestQueuePersistAndRestore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-bilidl.sh")
	script := "#!/bin/sh\nsleep 1\necho done\n"
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	hub := newEventHub()
	mgr := newJobManager(hub)
	mgr.storeDir = dir
	if _, err := mgr.Start(cli, dir, "持久化任务", dir, []string{"download", "BV1xx"}, []string{"download", "BV1xx"}); err != nil {
		t.Fatal(err)
	}
	waitFor := func(cond func() bool) bool {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return true
			}
			time.Sleep(30 * time.Millisecond)
		}
		return false
	}
	queuePath := filepath.Join(dir, "queue.json")
	if !waitFor(func() bool { _, err := os.Stat(queuePath); return err == nil }) {
		t.Fatal("queue.json was not written after enqueue")
	}
	// Simulate a second launch: a fresh manager restores the busy queue.
	mgr2 := newJobManager(newEventHub())
	mgr2.storeDir = dir
	defer mgr2.Shutdown(2 * time.Second)
	defer mgr.Shutdown(2 * time.Second)
	restored := mgr2.Restore(cli, dir)
	if restored != 1 {
		t.Fatalf("restored = %d, want 1", restored)
	}
	jobs := mgr2.Jobs()
	if len(jobs) != 1 || !strings.Contains(jobs[0].Title, "已恢复") {
		t.Fatalf("restored jobs unexpected: %+v", jobs)
	}
	if !waitFor(func() bool {
		found := false
		for _, j := range mgr2.Jobs() {
			if j.Status == "done" {
				found = true
			}
		}
		return found
	}) {
		t.Fatalf("restored job did not finish: %+v", mgr2.Jobs())
	}
	// A finished queue is cleaned up.
	if !waitFor(func() bool {
		b, err := os.ReadFile(queuePath)
		if err != nil {
			return true
		}
		return strings.TrimSpace(string(b)) == "[]"
	}) {
		b, _ := os.ReadFile(queuePath)
		t.Fatalf("queue.json not cleared after finish: %s", string(b))
	}
}

func TestJobFinalizingDetection(t *testing.T) {
	j := &Job{lines: []string{"正在下载…"}}
	if j.isFinalizingLocked() {
		t.Fatal("normal log must not be treated as finalizing")
	}
	j.lines = append(j.lines, "  收到中断信号，正在结束录制…", "  正在调用 ffmpeg 封装分段 1/2…")
	if !j.isFinalizingLocked() {
		t.Fatal("finalizing log should keep the job alive during remux")
	}
	j2 := &Job{progress: &Progress{Stage: "merge"}}
	if !j2.isFinalizingLocked() {
		t.Fatal("merge progress stage should be treated as finalizing")
	}
}

func TestArgsLookLikeLive(t *testing.T) {
	liveCases := [][]string{
		{"download", "live:22102223", "-q", "best"},
		{"download", "https://live.bilibili.com/22102223", "-o", "out"},
		{"download", "22102223", "-o", "out"},
		{"download", "BV1xx", "--wait-live"},
		{"download", "BV1xx", "--duration", "30s"},
	}
	for _, args := range liveCases {
		if !argsLookLikeLive(args) {
			t.Fatalf("expected live args: %v", args)
		}
	}
	nonLive := [][]string{
		{"download", "BV1GJ411x7h7", "-q", "1080p", "-o", "out", "-j", "2"},
		{"download", "fav:3487600088", "-o", "out"},
		{"download", "up:158597454", "-p", "1-5"},
	}
	for _, args := range nonLive {
		if argsLookLikeLive(args) {
			t.Fatalf("expected non-live args: %v", args)
		}
	}
}

func TestLiveJobsAreNotPersistedOrRestored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-bilidl.sh")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nsleep 1\necho done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := newJobManager(newEventHub())
	mgr.storeDir = dir
	defer mgr.Shutdown(2 * time.Second)
	if _, err := mgr.Start(cli, dir, "直播录制", dir, []string{"download", "live:22102223", "-o", dir}, []string{"download", "live:22102223", "-o", dir}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "queue.json")); err == nil && strings.Contains(string(b), "live:22102223") {
		t.Fatalf("live job must not be persisted for auto-resume: %s", string(b))
	}

	// A queue left by an older version with a live job must also be skipped.
	legacy := `[{"id":"abc","title":"直播录制","output":"` + dir + `","args":["download","live:22102223","-o","` + dir + `"],"created_at":"2026-12-23T23:00:00+08:00"}]`
	if err := os.WriteFile(filepath.Join(dir, "queue.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr2 := newJobManager(newEventHub())
	mgr2.storeDir = dir
	defer mgr2.Shutdown(time.Second)
	if restored := mgr2.Restore(cli, dir); restored != 0 {
		t.Fatalf("live job restored = %d, want 0", restored)
	}
	if len(mgr2.Jobs()) != 0 {
		t.Fatalf("no job should start for live restore: %+v", mgr2.Jobs())
	}
}
