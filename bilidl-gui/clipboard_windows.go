//go:build windows

package main

import (
	"errors"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard     = user32.NewProc("OpenClipboard")
	procCloseClipboard    = user32.NewProc("CloseClipboard")
	procGetClipboardData  = user32.NewProc("GetClipboardData")
	procIsClipboardFormat = user32.NewProc("IsClipboardFormatAvailable")
	procGlobalLock        = kernel32.NewProc("GlobalLock")
	procGlobalUnlock      = kernel32.NewProc("GlobalUnlock")
	procGlobalSize        = kernel32.NewProc("GlobalSize")
)

const (
	cfUnicodeText  = 13
	maxClipboardCh = 1 << 18 // 262144 UTF-16 code units
)

func readClipboardText() (string, error) {
	if avail, _, _ := procIsClipboardFormat.Call(cfUnicodeText); avail == 0 {
		return "", nil
	}
	// Clipboard can be briefly locked by other processes; retry a few times.
	var opened uintptr
	for i := 0; i < 5; i++ {
		opened, _, _ = procOpenClipboard.Call(0)
		if opened != 0 {
			break
		}
		if i < 4 {
			time.Sleep(15 * time.Millisecond)
		}
	}
	if opened == 0 {
		return "", errors.New("剪贴板正被其他程序占用")
	}
	defer procCloseClipboard.Call()

	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return "", errors.New("无法读取剪贴板内容")
	}
	defer procGlobalUnlock.Call(h)

	sizeBytes, _, _ := procGlobalSize.Call(h)
	maxUnits := maxClipboardCh
	if sizeBytes > 0 {
		// Round down to whole UTF-16 code units and never read past the
		// clipboard allocation reported by GlobalSize.
		if bySize := int(sizeBytes / 2); bySize < maxUnits {
			maxUnits = bySize
		}
	}
	if maxUnits <= 0 {
		return "", nil
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(p)), maxUnits)
	n := 0
	for n < len(units) && units[n] != 0 {
		n++
	}
	if n == 0 {
		return "", nil
	}
	return syscall.UTF16ToString(units[:n]), nil
}
