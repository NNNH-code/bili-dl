package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseProgressLine(t *testing.T) {
	line := `@@BILIDL_PROGRESS@@{"stage":"download","label":"视频 1080P AVC","item":1,"total":2,"completed":0,"percent":42,"bytes":1234,"total_bytes":5000,"speed_bps":2048}`
	p, ok := parseProgressLine(line)
	if !ok {
		t.Fatal("expected valid progress line")
	}
	if p.Stage != "download" || p.Percent != 42 || p.Bytes != 1234 || p.TotalBytes != 5000 || p.SpeedBPS != 2048 {
		t.Fatalf("unexpected progress: %+v", p)
	}
	if _, ok := parseProgressLine("普通日志"); ok {
		t.Fatal("plain log must not parse as progress")
	}
	if _, ok := parseProgressLine("@@BILIDL_PROGRESS@@{bad json}"); ok {
		t.Fatal("malformed progress must not parse")
	}
}

func TestDeriveJobTitle(t *testing.T) {
	got := deriveJobTitle(DownloadRequest{Target: "BV1xx"}, strings.Fields("BV1xx"))
	if got != "BV1xx" {
		t.Fatalf("unexpected title: %q", got)
	}
	got = deriveJobTitle(DownloadRequest{Target: "a b", Title: "测试视频"}, strings.Fields("a b"))
	if got != "测试视频" {
		t.Fatalf("explicit title ignored: %q", got)
	}
	got = deriveJobTitle(DownloadRequest{}, strings.Fields("a b"))
	if !strings.Contains(got, "2 个链接") {
		t.Fatalf("multi-target title: %q", got)
	}
}

func TestJobQueueProgressAndCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "fake-bilidl.sh")
	script := `#!/bin/sh
echo "[1/1] 示例视频 — 第一段"
printf '@@BILIDL_PROGRESS@@{"stage":"download","label":"视频 1080P AVC","item":1,"total":1,"percent":25,"bytes":25,"total_bytes":100,"speed_bps":50}\n'
sleep 0.2
printf '@@BILIDL_PROGRESS@@{"stage":"done","label":"下载完成","item":1,"total":1,"completed":1,"percent":100}\n'
echo "完成: out.mp4 (1 MB)"
`
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	hub := newEventHub()
	mgr := newJobManager(hub)
	defer mgr.Shutdown(2 * time.Second)

	j1, err := mgr.Start(cli, dir, "任务一", dir, []string{"download", "a"}, []string{"download", "a"})
	if err != nil {
		t.Fatal(err)
	}
	j2, err := mgr.Start(cli, dir, "任务二", dir, []string{"download", "b"}, []string{"download", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if j1.Summary().Status != "running" {
		t.Fatalf("job1 should be running, got %+v", j1.Summary())
	}
	if j2.Summary().Status != "queued" {
		t.Fatalf("job2 should be queued, got %+v", j2.Summary())
	}
	if len(j1.args) == 0 || j1.args[len(j1.args)-1] != "--progress-json" {
		t.Fatalf("progress-json flag missing from actual args: %v", j1.args)
	}
	if strings.Contains(j1.Summary().Command, "--progress-json") {
		t.Fatalf("internal progress flag leaked into command preview: %s", j1.Summary().Command)
	}

	waitStatus := func(j *Job, want string) JobSummary {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			s := j.Summary()
			if s.Status == want {
				return s
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("job %s did not reach %s: %+v", j.id, want, j.Summary())
		return JobSummary{}
	}
	s1 := waitStatus(j1, "done")
	s2 := waitStatus(j2, "done")
	if s1.Progress == nil || s1.Progress.Percent != 100 || s1.Progress.Stage != "done" {
		t.Fatalf("job1 progress not recorded: %+v", s1.Progress)
	}
	if s2.Progress == nil || s2.Progress.Percent != 100 {
		t.Fatalf("job2 progress not recorded: %+v", s2.Progress)
	}
	if len(j1.Detail().Lines) == 0 {
		t.Fatal("expected log lines")
	}
	for _, line := range j1.Detail().Lines {
		if strings.HasPrefix(line, progressMarker) {
			t.Fatalf("progress marker leaked into log lines: %q", line)
		}
	}

	// Queued jobs can be cancelled without ever starting.
	slow := `#!/bin/sh
sleep 1
echo done
`
	slowCLI := filepath.Join(dir, "slow.sh")
	if err := os.WriteFile(slowCLI, []byte(slow), 0o755); err != nil {
		t.Fatal(err)
	}
	j3, err := mgr.Start(slowCLI, dir, "慢任务", dir, []string{"download", "c"}, []string{"download", "c"})
	if err != nil {
		t.Fatal(err)
	}
	j4, err := mgr.Start(slowCLI, dir, "排队任务", dir, []string{"download", "d"}, []string{"download", "d"})
	if err != nil {
		t.Fatal(err)
	}
	if !j4.Stop() {
		t.Fatal("cancelling queued job should succeed")
	}
	s4 := j4.Summary()
	if s4.Status != "stopped" || s4.ExitCode != 130 || s4.FinishedAt == nil {
		t.Fatalf("queued cancel status wrong: %+v", s4)
	}
	cancelled, err := mgr.Remove(j4.id)
	if err != nil || !cancelled {
		t.Fatalf("remove finished job failed: %v %v", cancelled, err)
	}
	_ = j3
}
