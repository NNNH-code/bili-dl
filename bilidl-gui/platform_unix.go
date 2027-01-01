//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

func newSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

func configureHideWindow(cmd *exec.Cmd) {}

func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

func openFolder(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法打开目录: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func openBrowserURL(url string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", url)
	} else {
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func showErrorDialog(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}

type nativeWindowConfig struct {
	URL            string
	Title          string
	Width          uint
	Height         uint
	DataPath       string
	Debug          bool
	Maximize       bool
	MinimizeToTray func() bool
	Quit           <-chan struct{}
}

func runNativeWindow(cfg nativeWindowConfig) error {
	return errors.New("WebView2 窗口仅支持 Windows，已改用默认浏览器打开")
}
