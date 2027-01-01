package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var reANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	return reANSI.ReplaceAllString(s, "")
}

func isAbsPath(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	// Allow Windows-style paths even when handling input on another OS (unit tests).
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return false
}

func joinPath(dir, name string) string {
	if strings.Contains(dir, "\\") || (len(dir) >= 2 && dir[1] == ':') {
		sep := "\\"
		return strings.TrimRight(dir, "\\/") + sep + strings.TrimLeft(name, "\\/")
	}
	return filepath.Join(dir, name)
}

func cleanPath(p string) string {
	if len(p) >= 2 && p[1] == ':' {
		// Preserve Windows-style paths in cross-platform tests.
		return strings.TrimRight(p, "\\/")
	}
	return filepath.Clean(p)
}

// formatCommand renders a copy-safe, non-executable preview. Arguments are
// JSON-encoded rather than shell-quoted, so URLs containing &, |, ;, $ or
// backticks can never turn a copied preview into shell commands.
func formatCommand(name string, args []string) string {
	b, err := json.Marshal(args)
	if err != nil {
		return name + " []"
	}
	return name + " " + string(b)
}

// formatShellArgv is only for tests/diagnostics that explicitly need a POSIX
// single-quoted argv representation. It is never shown as a copyable command.
func formatPOSIXArgv(name string, args []string) string {
	quote := func(arg string) string {
		return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}
	parts := []string{quote(name)}
	for _, a := range args {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ")
}

// lineWriter splits an io stream into lines and forwards complete lines.
type lineWriter struct {
	mu  sync.Mutex
	buf string
	fn  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf += string(p)
	for {
		i := strings.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSuffix(w.buf[:i], "\r")
		w.buf = w.buf[i+1:]
		if w.fn != nil {
			w.fn(line)
		}
	}
	return len(p), nil
}

func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf != "" {
		line := strings.TrimSuffix(w.buf, "\r")
		w.buf = ""
		if w.fn != nil {
			w.fn(line)
		}
	}
}

type cliRunResult struct {
	Raw      string
	ExitCode int
	Err      error
}

// runCLI executes bilidl synchronously and streams lines as they arrive.
// appendNoUpdateCheck appends the hidden --no-update-check flag after the CLI
// arguments so the subcommand stays first (scripts/tests rely on that order).
func appendNoUpdateCheck(args []string) []string {
	out := make([]string, 0, len(args)+1)
	out = append(out, args...)
	out = append(out, "--no-update-check")
	return out
}

func runCLI(ctx context.Context, cliPath, cliDir string, args []string, timeout time.Duration, onLine func(string)) cliRunResult {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	// GUI-spawned CLI processes must never run the interactive startup update
	// check: it pollutes captured stdout and makes ordinary UI actions wait on
	// the network or fail under a forced update.
	cmd := exec.CommandContext(ctx, cliPath, appendNoUpdateCheck(args)...)
	cmd.Dir = cliDir
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "BILIDL_NO_UPDATE_CHECK=1")
	cmd.SysProcAttr = newSysProcAttr()
	configureHideWindow(cmd)

	var mu sync.Mutex
	var raw strings.Builder
	emit := func(line string) {
		mu.Lock()
		raw.WriteString(line)
		raw.WriteByte('\n')
		fn := onLine
		mu.Unlock()
		if fn != nil {
			fn(line)
		}
	}
	outW := &lineWriter{fn: emit}
	errW := &lineWriter{fn: emit}
	cmd.Stdout = outW
	cmd.Stderr = errW

	startErr := cmd.Start()
	if startErr != nil {
		return cliRunResult{Raw: "", ExitCode: -1, Err: startErr}
	}
	waitErr := cmd.Wait()
	outW.Flush()
	errW.Flush()

	mu.Lock()
	rawStr := raw.String()
	mu.Unlock()

	res := cliRunResult{Raw: rawStr}
	if waitErr == nil {
		return res
	}
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		res.ExitCode = ee.ExitCode()
		return res
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.ExitCode = -1
		res.Err = errors.New("命令执行超时")
		return res
	}
	if ctx.Err() != nil {
		res.ExitCode = 130
		return res
	}
	res.ExitCode = -1
	res.Err = waitErr
	return res
}

func lastMeaningfulLine(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(stripANSI(lines[i]))
		if t == "" {
			continue
		}
		t = strings.TrimPrefix(t, "错误:")
		t = strings.TrimSpace(t)
		if t != "" {
			return trimForUI(t, 240)
		}
	}
	return ""
}

func findCLI(override string) (string, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", err
		}
		if st, err := os.Stat(abs); err != nil || st.IsDir() {
			return "", fmt.Errorf("找不到 bilidl CLI: %s", override)
		}
		return abs, nil
	}
	if env := strings.TrimSpace(os.Getenv("BILIDL_CLI")); env != "" {
		return findCLI(env)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(exeDir, "bilidl.exe"),
		filepath.Join(exeDir, "bilidl-windows-amd64.exe"),
		filepath.Join(exeDir, "bilidl"),
		filepath.Join(exeDir, "bilidl-linux-amd64"),
		filepath.Join(exeDir, "..", "bilidl", "bilidl.exe"),
		filepath.Join(exeDir, "..", "bilidl", "bilidl"),
		filepath.Join(exeDir, "..", "dist", "bilidl-linux-amd64"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			abs, _ := filepath.Abs(c)
			return abs, nil
		}
	}
	return "", fmt.Errorf("未找到 bilidl 可执行文件；请把 bilidl-gui 和 bilidl 放在同一目录，或用 --cli 指定路径")
}

// ensureDir creates a directory if needed.
func ensureDir(p string) error {
	return os.MkdirAll(p, 0o755)
}
