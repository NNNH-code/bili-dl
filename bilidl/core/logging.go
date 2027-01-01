package core

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

// Log levels for advanced.log_level. The filter applies to download / live
// task output (CLI and GUI job logs); command results like `settings --json`,
// `info` and `formats` are not suppressed. Structured progress lines emitted
// for the GUI always pass through.
const (
	levelDebug int32 = iota
	levelInfo
	levelWarn
	levelError
)

var (
	globalLogLevel atomic.Int32
	logWriteMu     sync.Mutex
	logHookMu      sync.RWMutex
	logHook        func(string)
)

func init() {
	globalLogLevel.Store(levelInfo)
}

func parseLogLevel(s string) int32 {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return levelDebug
	case "warn", "warning":
		return levelWarn
	case "error":
		return levelError
	default:
		return levelInfo
	}
}

func currentLogLevel() int32 {
	return globalLogLevel.Load()
}

// setLogLevel installs a level for the current download and returns a restore
// function. Normal CLI runs have one download at a time.
func setLogLevel(s string) func() {
	old := globalLogLevel.Swap(parseLogLevel(s))
	return func() { globalLogLevel.Store(old) }
}

// classifyLogText upgrades plain lines to warn/error only when the line
// starts with an explicit severity marker. Substring matching was unsafe:
// video titles, file paths or URLs containing "error"/"失败"/"警告" were
// misclassified and could be dropped by a warn/error level filter.
func classifyLogText(text string) int32 {
	t := strings.ToLower(strings.TrimSpace(strings.TrimLeft(text, "\r")))
	if t == "" {
		return levelInfo
	}
	if strings.HasPrefix(t, "[debug]") {
		return levelDebug
	}
	errorPrefixes := []string{
		"[error]", "[fatal]", "error:", "error：", "error ", "fatal:", "panic:",
		"[失败]", "失败:", "失败：", "失败（", "失败(", "错误:", "错误：",
	}
	for _, p := range errorPrefixes {
		if strings.HasPrefix(t, p) {
			return levelError
		}
	}
	warnPrefixes := []string{
		"[warn]", "[warning]", "warn:", "warn：", "warn ", "warning:", "warning：", "warning ",
		"警告:", "警告：", "警告 ", "skip:", "跳过:", "跳过：",
	}
	for _, p := range warnPrefixes {
		if strings.HasPrefix(t, p) {
			return levelWarn
		}
	}
	return levelInfo
}

// SetLogHook installs a process-wide listener for filtered task log text
// (used by the mobile binding to show and persist per-job logs). Pass nil to clear.
func SetLogHook(fn func(string)) {
	logHookMu.Lock()
	logHook = fn
	logHookMu.Unlock()
}

func emitLogHook(text string) {
	if text == "" {
		return
	}
	logHookMu.RLock()
	fn := logHook
	logHookMu.RUnlock()
	if fn != nil {
		fn(text)
	}
}

func writeLog(base int32, text string) {
	if text == "" {
		return
	}
	level := base
	if base != levelDebug {
		if detected := classifyLogText(text); detected > level {
			level = detected
		}
	}
	if level < currentLogLevel() {
		return
	}
	logWriteMu.Lock()
	_, _ = fmt.Fprint(os.Stdout, text)
	emitLogHook(text)
	logWriteMu.Unlock()
}

func logInfof(format string, args ...any) {
	writeLog(levelInfo, fmt.Sprintf(format, args...))
}

func logInfoln(args ...any) {
	writeLog(levelInfo, fmt.Sprintln(args...))
}

func logInfo(args ...any) {
	writeLog(levelInfo, fmt.Sprint(args...))
}

func logWarnf(format string, args ...any) {
	writeLog(levelWarn, fmt.Sprintf(format, args...))
}

func logErrorf(format string, args ...any) {
	writeLog(levelError, fmt.Sprintf(format, args...))
}

func logDebugf(format string, args ...any) {
	if currentLogLevel() > levelDebug {
		return
	}
	writeLog(levelDebug, "[debug] "+fmt.Sprintf(format, args...)+"\n")
}

// logFilterWriter filters raw subprocess output (ffmpeg live recording) when
// the configured level is warn/error. At debug/info it passes bytes through
// unchanged so live progress remains smooth.
type logFilterWriter struct {
	dst io.Writer
	mu  sync.Mutex
	buf []byte
}

func newLogFilterWriter(dst io.Writer) io.Writer {
	return &logFilterWriter{dst: dst}
}

func (w *logFilterWriter) Write(p []byte) (int, error) {
	if currentLogLevel() <= levelInfo {
		emitLogHook(string(p))
		return w.dst.Write(p)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := -1
		for i, b := range w.buf {
			if b == '\n' || b == '\r' {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		line := string(w.buf[:idx])
		w.buf = w.buf[idx+1:]
		if strings.TrimSpace(line) != "" && classifyLogText(line) >= currentLogLevel() {
			_, _ = fmt.Fprintln(w.dst, line)
			emitLogHook(line + "\n")
		}
	}
	// Avoid unbounded buffering if a subprocess writes a very long line
	// (e.g. carriage-return-only stats without newlines).
	if len(w.buf) > 64*1024 {
		line := string(w.buf)
		w.buf = w.buf[:0]
		if strings.TrimSpace(line) != "" && classifyLogText(line) >= currentLogLevel() {
			_, _ = fmt.Fprintln(w.dst, line)
			emitLogHook(line + "\n")
		}
	}
	return len(p), nil
}
