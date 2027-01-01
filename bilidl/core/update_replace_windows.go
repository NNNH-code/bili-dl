//go:build windows

package core

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// applyExecutableUpdate cannot overwrite the running .exe on Windows, so it
// writes a PowerShell helper that waits for this process to exit and then
// moves the downloaded binary over the original path. The helper uses
// ErrorActionPreference=Stop and records any failure in <exe>.update-failed;
// otherwise a locked/AV-blocked move would be silently followed by "updated".
func applyExecutableUpdate(exe, newPath string) error {
	scriptPath := exe + ".update.ps1"
	failedPath := exe + ".update-failed"
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
try { Wait-Process -Id %d -Timeout 60 } catch {}
Start-Sleep -Milliseconds 400
try {
  Move-Item -LiteralPath %s -Destination %s -Force
  Remove-Item -LiteralPath %s -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath %s -Force -ErrorAction SilentlyContinue
} catch {
  try { Set-Content -LiteralPath %s -Value $_.Exception.Message -Encoding UTF8 } catch {}
  exit 1
}
`, os.Getpid(), psQuote(newPath), psQuote(exe), psQuote(failedPath), psQuote(scriptPath), psQuote(failedPath))
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		return fmt.Errorf("写入更新脚本失败：%w", err)
	}
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		return fmt.Errorf("启动更新替换程序失败：%w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// recoverExecutableUpdate is Unix-only (atomic rename needs no repair).
func recoverExecutableUpdate(exe string) {}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
