package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// installCLIUpdateFn is replaceable in tests so update prompt tests never hit
// the network or touch the test binary.
var installCLIUpdateFn = installCLIUpdate

const cliUpdateTimeout = 15 * time.Minute

// printUpdateDetails prints the release summary shared by `bilidl update` and
// the automatic startup update check.
func printUpdateDetails(w io.Writer, info *UpdateInfo) {
	if info == nil {
		return
	}
	fmt.Fprintf(w, "当前版本: %s\n最新版本: %s\n", info.CurrentVersion, info.LatestVersion)
	if !info.HasUpdate {
		fmt.Fprintln(w, "当前已是最新版本。")
		return
	}
	fmt.Fprintf(w, "发现新版本: %s", info.LatestVersion)
	if info.TagName != "" && info.TagName != info.LatestVersion {
		fmt.Fprintf(w, "（%s）", info.TagName)
	}
	fmt.Fprintln(w)
	if info.ForceUpdate {
		fmt.Fprintln(w, "更新类型: 强制更新（不可取消）")
	}
	if info.ManualUpdate {
		fmt.Fprintln(w, "更新方式: 手动更新（无法自动替换，请下载后手动安装/覆盖文件）")
	}
	if info.ReleaseName != "" {
		fmt.Fprintf(w, "发布标题: %s\n", info.ReleaseName)
	}
	if info.HTMLURL != "" {
		fmt.Fprintf(w, "发布页: %s\n", info.HTMLURL)
	}
	if notes := StripUpdateMarkers(info.Notes); notes != "" {
		fmt.Fprintf(w, "更新说明:\n%s\n", notes)
	}
	if len(info.Assets) > 0 {
		fmt.Fprintln(w, "下载文件:")
		for _, a := range info.Assets {
			sz := ""
			if a.Size > 0 {
				sz = fmt.Sprintf(" (%.1f MB)", float64(a.Size)/1048576.0)
			}
			fmt.Fprintf(w, "  - %s%s\n    %s\n", a.Name, sz, a.DownloadURL)
			if a.SHA256 != "" {
				fmt.Fprintf(w, "    SHA-256: %s\n", a.SHA256)
			}
		}
	}
}

// shouldSkipAutoUpdateCheck avoids adding startup latency to help/version
// output, the update command itself, and GUI-spawned hidden CLI processes.
func noUpdateCheckEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BILIDL_NO_UPDATE_CHECK")))
	return v == "1" || v == "true" || v == "yes"
}

func shouldSkipAutoUpdateCheck(root *cobra.Command, args []string) bool {
	if len(args) == 0 || noUpdateCheckEnv() {
		return true
	}
	for _, a := range args {
		switch a {
		case "--help", "-h", "--version", "--progress-json", "--stop-file", "--no-update-check":
			return true
		}
		if strings.HasPrefix(a, "--stop-file=") || strings.HasPrefix(a, "--no-update-check=") {
			return true
		}
	}
	if root == nil {
		return true
	}
	cmd, _, err := root.Find(args)
	if err != nil || cmd == nil || cmd == root {
		return true
	}
	switch cmd.Name() {
	case "update", "version", "help", "completion":
		return true
	}
	return false
}

func stdinIsTerminal() bool {
	in, err := os.Stdin.Stat()
	if err != nil || in.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	// Piped/redirected stdout is a script or GUI capture; never mix an
	// interactive update prompt into machine-readable output.
	out, err := os.Stdout.Stat()
	return err == nil && out.Mode()&os.ModeCharDevice != 0
}

func confirmUpdatePrompt(r io.Reader) bool {
	line, _ := bufio.NewReader(r).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "是", "更新":
		return true
	default:
		return false
	}
}

// performCLIUpdate downloads, verifies and replaces the current CLI binary.
// When automatic replacement is impossible it prints the mirrored direct link
// for a manual download/overwrite and returns nil so callers can still finish
// the update flow (forced updates exit with a non-zero command status).
func performCLIUpdate(info *UpdateInfo, out io.Writer) error {
	if info == nil {
		return errors.New("没有可用的更新信息")
	}
	if out == nil {
		out = io.Discard
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliUpdateTimeout)
	defer cancel()
	fmt.Fprintf(out, "正在下载并自动更新到 v%s…\n", info.LatestVersion)
	path, err := installCLIUpdateFn(ctx, info, out)
	if err != nil {
		var manual *ManualUpdateRequiredError
		if errors.As(err, &manual) {
			fmt.Fprintf(out, "当前更新无法自动安装：%s\n请手动下载并替换当前程序：\n  %s\n", manual.Reason, manual.URL)
			return nil
		}
		return fmt.Errorf("自动更新失败：%w", err)
	}
	if runtime.GOOS == "windows" {
		fmt.Fprintf(out, "已启动 v%s 的更新替换程序：%s\n", info.LatestVersion, path)
		fmt.Fprintln(out, "当前进程退出后才会完成替换，请重新运行命令；若替换失败会在程序旁生成 .update-failed 标记，下次启动会提示原因。")
		return nil
	}
	fmt.Fprintf(out, "已更新到 v%s，程序文件已替换：%s\n", info.LatestVersion, path)
	return nil
}

// reportPreviousUpdateFailure surfaces a failed Windows helper replacement on
// the next launch instead of silently leaving the old binary in place.
func reportPreviousUpdateFailure(exe string) {
	marker := exe + ".update-failed"
	b, err := os.ReadFile(marker)
	if err != nil {
		return
	}
	msg := strings.TrimSpace(string(b))
	if msg == "" {
		msg = "未知错误"
	}
	fmt.Fprintf(os.Stderr, "警告：上次自动更新替换失败（%s）。\n请手动下载新版本并覆盖：%s\n", msg, exe)
	_ = os.Remove(marker)
}

// handleAvailableUpdate decides whether the process must exit after finding a
// new version and performs the automatic download/replace when accepted. Forced
// updates have no cancel path; ordinary updates can be declined so the current
// command continues.
func handleAvailableUpdate(info *UpdateInfo, interactive bool, in io.Reader, stdout, stderr io.Writer) (exit bool, code int) {
	if info == nil || !info.HasUpdate {
		return false, 0
	}
	if info.ForceUpdate {
		fmt.Fprintf(stderr, "\n[强制更新] 当前版本 v%s 已停止支持，必须更新到 v%s 后才能继续使用。\n\n", info.CurrentVersion, info.LatestVersion)
		printUpdateDetails(stderr, info)
		fmt.Fprintln(stderr)
		if err := performCLIUpdate(info, stderr); err != nil {
			fmt.Fprintln(stderr, err)
		} else {
			fmt.Fprintln(stderr, "请更新后重新运行命令。")
		}
		return true, 1
	}
	if !interactive {
		fmt.Fprintf(stderr, "提示：发现新版本 v%s（当前 v%s），运行 bilidl update --install 可自动更新。\n", info.LatestVersion, info.CurrentVersion)
		return false, 0
	}
	fmt.Fprintf(stdout, "\n发现新版本 v%s（当前 v%s）。是否立即下载并自动更新？[y/N] ", info.LatestVersion, info.CurrentVersion)
	if confirmUpdatePrompt(in) {
		fmt.Fprintln(stdout)
		printUpdateDetails(stdout, info)
		fmt.Fprintln(stdout)
		if err := performCLIUpdate(info, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return true, 1
		}
		fmt.Fprintln(stdout, "\n更新流程已完成，请重新运行刚才的命令。")
		return true, 0
	}
	fmt.Fprintln(stdout, "已取消更新，继续执行当前命令。")
	return false, 0
}

// autoCheckUpdate checks GitHub Releases before running a CLI command. Network
// failures are ignored so offline or rate-limited environments keep working.
func autoCheckUpdate(root *cobra.Command) {
	if shouldSkipAutoUpdateCheck(root, os.Args[1:]) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	info, err := CheckForUpdate(ctx, version)
	if err != nil || info == nil || !info.HasUpdate {
		return
	}
	if exit, code := handleAvailableUpdate(info, stdinIsTerminal(), os.Stdin, os.Stdout, os.Stderr); exit {
		os.Exit(code)
	}
}
