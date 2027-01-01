//go:build windows

package main

import (
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	wmClose         = 0x0010
	wmCommand       = 0x0111
	wmUser          = 0x0400
	trayCallbackMsg = wmUser + 0x101
	wmLeftButtonUp  = 0x0202
	wmLButtonDblClk = 0x0203
	wmRightButtonUp = 0x0205
	nimAdd          = 0x00000000
	nimDelete       = 0x00000002
	nifMessage      = 0x00000001
	nifIcon         = 0x00000002
	nifTip          = 0x00000004
	mfString        = 0x00000000
	tpmRightButton  = 0x0002
	tpmBottomAlign  = 0x0020
	swHide          = 0
	swRestore       = 9
	trayMenuShowCmd = 1001
	trayMenuQuitCmd = 1002
)

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type pointWin struct {
	X, Y int32
}

type trayController struct {
	hwnd      uintptr
	origProc  uintptr
	shouldMin func() bool
	forceQuit atomic.Bool
	iconAdded atomic.Bool
	icon      uintptr
}

var activeTray *trayController
var trayProcCallback uintptr

var (
	user32Tray              = syscall.NewLazyDLL("user32.dll")
	shell32Tray             = syscall.NewLazyDLL("shell32.dll")
	kernel32Tray            = syscall.NewLazyDLL("kernel32.dll")
	procSetWindowLongPtrW   = user32Tray.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32Tray.NewProc("CallWindowProcW")
	procShowWindowTray      = user32Tray.NewProc("ShowWindow")
	procSetForegroundWindow = user32Tray.NewProc("SetForegroundWindow")
	procPostMessageW        = user32Tray.NewProc("PostMessageW")
	procGetCursorPos        = user32Tray.NewProc("GetCursorPos")
	procLoadIconW           = user32Tray.NewProc("LoadIconW")
	procGetModuleHandleW    = kernel32Tray.NewProc("GetModuleHandleW")
	procCreatePopupMenu     = user32Tray.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32Tray.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32Tray.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32Tray.NewProc("DestroyMenu")
	procShellNotifyIconW    = shell32Tray.NewProc("Shell_NotifyIconW")
)

var gwlpWndProc = ^uintptr(3)

func installTrayMinimize(hwnd uintptr, shouldMin func() bool) {
	if hwnd == 0 || shouldMin == nil {
		return
	}
	ctrl := &trayController{hwnd: hwnd, shouldMin: shouldMin}
	activeTray = ctrl
	trayProcCallback = syscall.NewCallback(trayWndProc)
	orig, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, trayProcCallback)
	ctrl.origProc = orig
}

func trayWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	c := activeTray
	if c == nil || c.origProc == 0 {
		return 0
	}
	switch uint32(msg) {
	case wmClose:
		if !c.forceQuit.Load() && c.shouldMin() {
			c.ensureIcon()
			_, _, _ = procShowWindowTray.Call(hwnd, swHide)
			return 0
		}
		return callOrigProc(c, hwnd, msg, wparam, lparam)
	case trayCallbackMsg:
		switch uint32(lparam) {
		case wmLeftButtonUp, wmLButtonDblClk:
			c.restore()
		case wmRightButtonUp:
			c.showMenu()
		}
		return 0
	case wmCommand:
		switch int(wparam & 0xFFFF) {
		case trayMenuShowCmd:
			c.restore()
			return 0
		case trayMenuQuitCmd:
			c.quit()
			return 0
		}
	}
	return callOrigProc(c, hwnd, msg, wparam, lparam)
}

func callOrigProc(c *trayController, hwnd, msg, wparam, lparam uintptr) uintptr {
	r, _, _ := procCallWindowProcW.Call(c.origProc, hwnd, msg, wparam, lparam)
	return r
}

func (c *trayController) ensureIcon() {
	if c.iconAdded.Load() {
		return
	}
	if c.icon == 0 {
		hInst, _, _ := procGetModuleHandleW.Call(0)
		icon, _, _ := procLoadIconW.Call(hInst, 1)
		if icon == 0 {
			icon, _, _ = procLoadIconW.Call(0, 32512) // IDI_APPLICATION
		}
		c.icon = icon
	}
	nid := notifyIconDataW{cbSize: uint32(unsafe.Sizeof(notifyIconDataW{}))}
	nid.hWnd = c.hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = trayCallbackMsg
	nid.hIcon = c.icon
	copyUTF16(nid.szTip[:], "bili-dl — 点击显示窗口")
	r, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r != 0 {
		c.iconAdded.Store(true)
	}
}

func (c *trayController) restore() {
	_, _, _ = procShowWindowTray.Call(c.hwnd, swRestore)
	_, _, _ = procSetForegroundWindow.Call(c.hwnd)
}

func (c *trayController) quit() {
	c.forceQuit.Store(true)
	c.removeIcon()
	_, _, _ = procPostMessageW.Call(c.hwnd, wmClose, 0, 0)
}

func (c *trayController) removeIcon() {
	if !c.iconAdded.Load() {
		return
	}
	nid := notifyIconDataW{cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})), hWnd: c.hwnd, uID: 1}
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	c.iconAdded.Store(false)
}

func (c *trayController) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	showText, _ := syscall.UTF16PtrFromString("显示主窗口")
	quitText, _ := syscall.UTF16PtrFromString("退出 bili-dl")
	_, _, _ = procAppendMenuW.Call(menu, mfString, trayMenuShowCmd, uintptr(unsafe.Pointer(showText)))
	_, _, _ = procAppendMenuW.Call(menu, mfString, trayMenuQuitCmd, uintptr(unsafe.Pointer(quitText)))
	var pt pointWin
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(c.hwnd)
	_, _, _ = procTrackPopupMenu.Call(menu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, c.hwnd, 0)
}

func copyUTF16(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// forceTrayQuit makes the next WM_CLOSE destroy the window instead of hiding
// it to the tray (used by the in-page Quit button and signals).
func forceTrayQuit() {
	if activeTray != nil {
		activeTray.forceQuit.Store(true)
	}
}
