//go:build windows

package core

import (
	"os/exec"
	"os/user"
	"strings"
)

// hardenPrivateFile removes inherited ACLs and grants only the current user
// access. It is best-effort: on systems where icacls or the account name is
// unavailable the file is still protected by the per-user profile directory.
func hardenPrivateFile(path string) {
	u, err := user.Current()
	if err != nil || u.Username == "" {
		return
	}
	// Strip any domain prefix so icacls resolves the local account reliably.
	name := u.Username
	if i := strings.LastIndex(name, `\`); i >= 0 {
		name = name[i+1:]
	}
	cmd := exec.Command("icacls", path, "/inheritance:r", "/grant:r", name+":F")
	if err := cmd.Run(); err != nil {
		// Fallback to the SID, which is locale-independent.
		if u.Uid != "" {
			_ = exec.Command("icacls", path, "/inheritance:r", "/grant:r", "*"+u.Uid+":F").Run()
		}
	}
}
