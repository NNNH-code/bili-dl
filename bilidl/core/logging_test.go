package core

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
)

func captureStdout(t *testing.T, level string, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	restore := setLogLevel(level)
	var wg sync.WaitGroup
	var sb strings.Builder
	wg.Add(1)
	go func() {
		defer wg.Done()
		b, _ := io.ReadAll(r)
		sb.Write(b)
	}()
	fn()
	restore()
	_ = w.Close()
	os.Stdout = old
	wg.Wait()
	_ = r.Close()
	return sb.String()
}

func TestLogLevelFiltering(t *testing.T) {
	emit := func() {
		logDebugf("调试信息")
		logInfoln("普通信息")
		// Indented title/path text containing severity words must stay info.
		logInfof("  标题里的 警告 和 失败 只是内容\n")
		logWarnf("warn: 空间不足\n")
		logErrorf("error: 示例错误\n")
		logInfoln("提示: 画质回退")
	}

	info := captureStdout(t, "info", emit)
	if strings.Contains(info, "调试信息") || !strings.Contains(info, "普通信息") || !strings.Contains(info, "标题里的 警告") || !strings.Contains(info, "warn: 空间不足") || !strings.Contains(info, "error: 示例错误") {
		t.Fatalf("info output = %q", info)
	}

	debug := captureStdout(t, "debug", emit)
	if !strings.Contains(debug, "[debug] 调试信息") || !strings.Contains(debug, "普通信息") {
		t.Fatalf("debug output = %q", debug)
	}

	warn := captureStdout(t, "warn", emit)
	if strings.Contains(warn, "普通信息") || strings.Contains(warn, "调试信息") || strings.Contains(warn, "标题里的 警告") {
		t.Fatalf("warn output leaked info: %q", warn)
	}
	if !strings.Contains(warn, "warn: 空间不足") || !strings.Contains(warn, "error: 示例错误") || strings.Contains(warn, "提示: 画质回退") {
		t.Fatalf("warn output wrong: %q", warn)
	}

	errOut := captureStdout(t, "error", emit)
	if strings.Contains(errOut, "warn: 空间不足") || strings.Contains(errOut, "普通信息") || strings.Contains(errOut, "提示:") {
		t.Fatalf("error output leaked warn/info: %q", errOut)
	}
	if !strings.Contains(errOut, "error: 示例错误") {
		t.Fatalf("error output missing error: %q", errOut)
	}
}

func TestClassifyLogTextOnlyPrefixes(t *testing.T) {
	cases := []struct {
		text string
		want int32
	}{
		{"正在下载 error 合集/第1集.mp4\n", levelInfo},
		{"下载失败重试中：标题含失败两个字\n", levelInfo},
		{"[warn] 下载失败后已重试\n", levelWarn},
		{"  warn: 空间不足\n", levelWarn},
		{"错误: 请求超时\n", levelError},
		{"Error opening input: No such file\n", levelError},
		{"warning: dropping frame\n", levelWarn},
		{"[debug] 细节\n", levelDebug},
	}
	for _, c := range cases {
		if got := classifyLogText(c.text); got != c.want {
			t.Fatalf("classifyLogText(%q) = %d, want %d", c.text, got, c.want)
		}
	}
}

func TestLogLevelKeepsProgressJSON(t *testing.T) {
	p := &downloadProgress{mode: "json", item: 1, total: 1}
	out := captureStdout(t, "error", func() {
		logInfoln("普通信息应被过滤")
		p.emitEvent(progressEvent{Stage: "download", Label: "下载", Percent: 50}, true)
	})
	if strings.Contains(out, "普通信息") {
		t.Fatalf("info leaked: %q", out)
	}
	if !strings.Contains(out, progressMarker) || !strings.Contains(out, `"stage":"download"`) {
		t.Fatalf("progress marker missing: %q", out)
	}
}

func TestLogFilterWriter(t *testing.T) {
	restore := setLogLevel("warn")
	defer restore()
	var buf bytes.Buffer
	w := newLogFilterWriter(&buf)
	_, _ = w.Write([]byte("frame= 10 time=00:00:01\r"))
	_, _ = w.Write([]byte("Error opening input: No such file\n"))
	_, _ = w.Write([]byte("warning: dropping frame\n"))
	_, _ = w.Write([]byte("frame= 20 time=00:00:02\r"))
	got := buf.String()
	if strings.Contains(got, "frame=") {
		t.Fatalf("info frames leaked: %q", got)
	}
	if !strings.Contains(got, "Error opening input") || !strings.Contains(got, "warning: dropping frame") {
		t.Fatalf("warn/error lines missing: %q", got)
	}

	restore()
	restoreInfo := setLogLevel("info")
	defer restoreInfo()
	buf.Reset()
	w = newLogFilterWriter(&buf)
	_, _ = w.Write([]byte("frame= 1 time=00:00:01\rraw-info\n"))
	if buf.String() != "frame= 1 time=00:00:01\rraw-info\n" {
		t.Fatalf("info should pass through raw: %q", buf.String())
	}
}
