//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func newSysProcAttr() *syscall.SysProcAttr {
	// CREATE_NO_WINDOW avoids flashing console windows for the CLI child process.
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func configureHideWindow(cmd *exec.Cmd) {}

func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	cmd := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
	cmd.SysProcAttr = newSysProcAttr()
	_ = cmd.Run()
}

func openFolder(path string) error {
	cmd := exec.Command("explorer", path)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法打开目录: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func openBrowserURL(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = newSysProcAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

var (
	user32DLL      = windows.NewLazySystemDLL("user32.dll")
	procMessageBox = user32DLL.NewProc("MessageBoxW")
)

func showErrorDialog(title, message string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(message)
	_, _, _ = procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}
