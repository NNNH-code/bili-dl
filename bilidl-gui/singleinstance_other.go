//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func acquireSingleInstance() (release func(), alreadyRunning bool) {
	p := filepath.Join(os.TempDir(), "bili-dl-gui-single-instance.lock")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return func() {}, true
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, false
}
