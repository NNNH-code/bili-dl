//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestApplyExecutableUpdateUnix(t *testing.T) {
	if runtime.GOOS == "android" {
		t.Skip("not applicable on android")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "bilidl")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	newPath := exe + ".update"
	if err := os.WriteFile(newPath, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := applyExecutableUpdate(exe, newPath); err != nil {
		t.Fatalf("applyExecutableUpdate: %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != "new" {
		t.Fatalf("updated binary = %q err=%v", got, err)
	}
	st, err := os.Stat(exe)
	if err != nil || st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("updated binary should stay executable: %v", st.Mode())
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("staged file should be moved away")
	}
}
