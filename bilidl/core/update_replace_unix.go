//go:build !windows

package core

import (
	"fmt"
	"os"
	"path/filepath"
)

// applyExecutableUpdate replaces a running executable on Unix-like systems.
// On POSIX systems rename(2) atomically replaces the directory entry while the
// old inode remains alive for the running process, so there is no window where
// the executable path is missing. The staged file is fsynced first so a crash
// cannot leave a zero-length/partial executable behind the rename.
func applyExecutableUpdate(exe, newPath string) error {
	if err := os.Chmod(newPath, 0o755); err != nil {
		return fmt.Errorf("设置新程序权限失败：%w", err)
	}
	f, err := os.OpenFile(newPath, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("打开新程序失败：%w", err)
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return fmt.Errorf("同步新程序失败：%w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭新程序失败：%w", closeErr)
	}
	if err := os.Rename(newPath, exe); err != nil {
		return fmt.Errorf("替换当前程序失败：%w", err)
	}
	if dir, err := os.Open(filepath.Dir(exe)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	// Legacy versions used a two-step rename with .old; clean up a stale backup
	// now that the atomic replacement succeeded.
	_ = os.Remove(exe + ".old")
	return nil
}

// recoverExecutableUpdate repairs a legacy two-step replacement interrupted
// between renaming the old binary and moving the new one into place.
func recoverExecutableUpdate(exe string) {
	old := exe + ".old"
	if _, err := os.Stat(exe); err == nil {
		// Live executable exists; a leftover .old is just a stale backup.
		if _, err := os.Stat(old); err == nil {
			_ = os.Remove(old)
		}
		return
	}
	if st, err := os.Stat(old); err == nil && !st.IsDir() && st.Size() > 0 {
		_ = os.Rename(old, exe)
	}
}
