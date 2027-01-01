//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const singleInstanceMutexName = `Local\bili-dl-gui-single-instance`

var (
	kernel32Single          = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW        = kernel32Single.NewProc("CreateMutexW")
	procCloseHandleSingle   = kernel32Single.NewProc("CloseHandle")
	singleInstanceMutexHndl uintptr
)

// acquireSingleInstance returns alreadyRunning=true when another bili-dl GUI
// instance is active in the current user session.
func acquireSingleInstance() (release func(), alreadyRunning bool) {
	name, _ := syscall.UTF16PtrFromString(singleInstanceMutexName)
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return func() {}, false
	}
	if errno, ok := err.(syscall.Errno); ok && errno == 183 { // ERROR_ALREADY_EXISTS
		_, _, _ = procCloseHandleSingle.Call(h)
		return func() {}, true
	}
	singleInstanceMutexHndl = h
	return func() {
		if singleInstanceMutexHndl != 0 {
			_, _, _ = procCloseHandleSingle.Call(singleInstanceMutexHndl)
			singleInstanceMutexHndl = 0
		}
	}, false
}
