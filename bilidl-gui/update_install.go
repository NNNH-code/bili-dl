package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/core"
)

const (
	guiUpdateZipName   = "bilidl-gui-windows-amd64.zip"
	guiUpdateExeName   = "bilidl-gui-windows-amd64.exe"
	guiUpdateStageName = ".bilidl-update"

	maxUpdateZipEntries   = 2000
	maxUpdateZipFileSize  = 256 << 20 // 256 MiB per file
	maxUpdateZipTotalSize = 512 << 20 // 512 MiB unpacked total
)

// updateDownloadState is returned to the desktop frontend while it polls
// /api/update/status during an automatic update.
type updateDownloadState struct {
	Running    bool    `json:"running"`
	Ready      bool    `json:"ready"`
	Progress   float64 `json:"progress"` // 0-100, -1 when total size is unknown
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Status     string  `json:"status,omitempty"`
	Error      string  `json:"error,omitempty"`
	Version    string  `json:"version,omitempty"`
	Asset      string  `json:"asset,omitempty"`
	StagedDir  string  `json:"-"`
}

// planGUIUpdate decides whether this platform/release can be installed
// automatically. When it cannot, manualURL is the mirrored direct asset link
// (or the original release page when no GUI asset exists).
func planGUIUpdate(info *core.UpdateInfo) (*core.UpdateAsset, bool, string, string) {
	return planGUIUpdateFor(info, runtime.GOOS, runtime.GOARCH)
}

func planGUIUpdateFor(info *core.UpdateInfo, goos, goarch string) (*core.UpdateAsset, bool, string, string) {
	asset := core.FindUpdateAsset(info, guiUpdateZipName)
	if asset == nil {
		asset = core.FindUpdateAsset(info, guiUpdateExeName)
	}
	manualURL := core.ManualUpdateURL(info, asset)
	if info == nil {
		return nil, false, manualURL, "没有可用的更新信息"
	}
	if info.ManualUpdate {
		return asset, false, manualURL, "该版本标记为手动更新"
	}
	if goos != "windows" || goarch != "amd64" {
		return asset, false, manualURL, "当前平台没有可自动替换的 GUI 更新包"
	}
	if asset == nil {
		return nil, false, manualURL, "发布包中没有 GUI 更新文件"
	}
	if !strings.EqualFold(filepath.Ext(asset.Name), ".zip") {
		return asset, false, manualURL, "GUI 更新包不是 zip 压缩包"
	}
	if strings.TrimSpace(asset.SHA256) == "" {
		return asset, false, manualURL, "发布包未提供 SHA-256，无法安全自动更新"
	}
	return asset, true, manualURL, ""
}

func safeStageVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "update"
	}
	var b strings.Builder
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "update"
	}
	return b.String()
}

// extractUpdateZip safely unpacks a GUI release zip into destDir, rejecting
// path traversal entries and stripping directory modes from archive metadata.
func extractUpdateZip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开更新压缩包失败：%w", err)
	}
	defer r.Close()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("创建更新目录失败：%w", err)
	}
	cleanDest := filepath.Clean(destDir)
	var entries int
	var total uint64
	for _, f := range r.File {
		entries++
		if entries > maxUpdateZipEntries {
			return fmt.Errorf("更新压缩包条目过多（上限 %d）", maxUpdateZipEntries)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("更新压缩包不允许包含符号链接：%s", f.Name)
		}
		if f.UncompressedSize64 > maxUpdateZipFileSize || total+f.UncompressedSize64 > maxUpdateZipTotalSize {
			return fmt.Errorf("更新压缩包解压大小超出上限：%s", f.Name)
		}
		total += f.UncompressedSize64
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\x00") {
			return fmt.Errorf("更新压缩包包含非法路径：%s", f.Name)
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
			return fmt.Errorf("更新压缩包包含非法路径：%s", f.Name)
		}
		target := filepath.Join(cleanDest, clean)
		rel, err := filepath.Rel(cleanDest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("更新压缩包包含非法路径：%s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("创建更新子目录失败：%w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建更新子目录失败：%w", err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("读取更新文件失败：%w", err)
		}
		mode := os.FileMode(0o644)
		if strings.EqualFold(filepath.Ext(target), ".exe") {
			mode = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("写入更新文件失败：%w", err)
		}
		limit := int64(maxUpdateZipFileSize) + 1
		copied, copyErr := io.Copy(out, io.LimitReader(rc, limit))
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			_ = os.Remove(target)
			return fmt.Errorf("解压更新文件失败：%w", copyErr)
		}
		if copied > maxUpdateZipFileSize {
			_ = os.Remove(target)
			return fmt.Errorf("更新压缩包解压大小超出上限：%s", f.Name)
		}
		if closeErr != nil {
			return fmt.Errorf("写入更新文件失败：%w", closeErr)
		}
		_ = os.Chmod(target, mode)
	}
	return nil
}

func (s *Server) updateSnapshot() updateDownloadState {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	return s.update
}

func (s *Server) resetUpdateIfVersionChanged(version string) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	if s.update.Running {
		return
	}
	if s.update.Version != "" && s.update.Version != version {
		s.update = updateDownloadState{}
	}
}

func (s *Server) setUpdateProgress(done, total int64) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	s.update.Downloaded = done
	s.update.Total = total
	if total > 0 {
		s.update.Progress = float64(done) * 100 / float64(total)
		if s.update.Progress > 100 {
			s.update.Progress = 100
		}
		s.update.Status = fmt.Sprintf("正在下载更新包… %.1f MB / %.1f MB", float64(done)/1048576.0, float64(total)/1048576.0)
	} else {
		s.update.Progress = -1
		s.update.Status = fmt.Sprintf("正在下载更新包… %.1f MB", float64(done)/1048576.0)
	}
}

func (s *Server) failUpdate(err error) {
	msg := "自动更新失败"
	if err != nil {
		msg = err.Error()
	}
	s.updateMu.Lock()
	s.update.Running = false
	s.update.Ready = false
	s.update.Error = msg
	s.update.Status = msg
	s.update.StagedDir = ""
	s.updateMu.Unlock()
}

func (s *Server) runGUIUpdate(info *core.UpdateInfo, asset *core.UpdateAsset) {
	workDir := filepath.Join(s.cliDir, guiUpdateStageName)
	_ = os.RemoveAll(workDir)
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		s.failUpdate(fmt.Errorf("创建更新目录失败：%w", err))
		return
	}
	pkgPath := filepath.Join(workDir, "package.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	lastPct := -1
	err := core.DownloadUpdateAsset(ctx, *asset, pkgPath, func(done, total int64) {
		pct := -1
		if total > 0 {
			pct = int(float64(done) * 100 / float64(total))
		}
		if pct == lastPct && pct >= 0 && pct < 100 {
			return
		}
		lastPct = pct
		s.setUpdateProgress(done, total)
	})
	if err != nil {
		_ = os.RemoveAll(workDir)
		s.failUpdate(err)
		return
	}
	s.updateMu.Lock()
	s.update.Progress = 100
	s.update.Status = "下载与 SHA-256 校验完成，正在解压更新包…"
	s.updateMu.Unlock()
	stageDir := filepath.Join(workDir, "stage-"+safeStageVersion(info.LatestVersion))
	if err := os.RemoveAll(stageDir); err != nil {
		s.failUpdate(fmt.Errorf("清理旧更新目录失败：%w", err))
		return
	}
	if err := extractUpdateZip(pkgPath, stageDir); err != nil {
		s.failUpdate(err)
		return
	}
	if _, err := os.Stat(filepath.Join(stageDir, "bilidl-gui.exe")); err != nil {
		s.failUpdate(errors.New("更新压缩包缺少 bilidl-gui.exe"))
		return
	}
	_ = os.Remove(pkgPath)
	s.updateMu.Lock()
	s.update.Running = false
	s.update.Ready = true
	s.update.Error = ""
	s.update.Progress = 100
	s.update.Status = "更新包已下载、校验并解压完成，重启后自动替换文件"
	s.update.Version = info.LatestVersion
	s.update.Asset = asset.Name
	s.update.StagedDir = stageDir
	s.updateMu.Unlock()
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// buildApplyScript creates the PowerShell helper that waits for the GUI
// process to exit, copies staged binaries into place (via .pending files),
// starts the new GUI and cleans up the staging directory.
func buildApplyScript(waitPID int, stageDir, destDir, guiExe string, files []string) string {
	var quoted []string
	for _, f := range files {
		quoted = append(quoted, psQuote(f))
	}
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$stage = %s
$dest = %s
$gui = %s
$files = @(%s)
try { Wait-Process -Id %d -Timeout 60 -ErrorAction SilentlyContinue } catch {}
Start-Sleep -Milliseconds 600
$existed = @()
try {
  foreach ($name in $files) {
    Copy-Item -LiteralPath (Join-Path $stage $name) -Destination (Join-Path $dest ($name + '.pending')) -Force
  }
  foreach ($name in $files) {
    $target = Join-Path $dest $name
    if (Test-Path -LiteralPath $target) {
      $existed += $name
      Copy-Item -LiteralPath $target -Destination ($target + '.bak-update') -Force
    }
  }
  foreach ($name in $files) {
    Move-Item -LiteralPath (Join-Path $dest ($name + '.pending')) -Destination (Join-Path $dest $name) -Force
  }
  foreach ($name in $files) {
    Remove-Item -LiteralPath (Join-Path $dest ($name + '.bak-update')) -Force -ErrorAction SilentlyContinue
  }
  Start-Process -FilePath $gui -WorkingDirectory $dest
  Start-Sleep -Milliseconds 1200
  Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
} catch {
  $reason = $_.Exception.Message
  foreach ($name in $files) {
    $target = Join-Path $dest $name
    $bak = $target + '.bak-update'
    if (Test-Path -LiteralPath $bak) {
      try { Copy-Item -LiteralPath $bak -Destination $target -Force } catch {}
      Remove-Item -LiteralPath $bak -Force -ErrorAction SilentlyContinue
    } elseif ($existed -notcontains $name) {
      # Only remove files this update created; an original that was never
      # backed up (failure happened earlier) must be left untouched.
      Remove-Item -LiteralPath $target -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath ($target + '.pending') -Force -ErrorAction SilentlyContinue
  }
  try { Set-Content -LiteralPath (Join-Path $dest 'update-apply-failed.txt') -Value $reason -Encoding UTF8 } catch {}
  try { Start-Process -FilePath $gui -WorkingDirectory $dest } catch {}
}
`, psQuote(stageDir), psQuote(destDir), psQuote(guiExe), strings.Join(quoted, ", "), waitPID)
}

func scheduleGUIUpdateApply(stageDir, destDir, guiExe string) error {
	files := make([]string, 0, 2)
	for _, name := range []string{"bilidl-gui.exe", "bilidl.exe"} {
		if st, err := os.Stat(filepath.Join(stageDir, name)); err == nil && !st.IsDir() {
			files = append(files, name)
		}
	}
	if len(files) == 0 || files[0] != "bilidl-gui.exe" {
		return errors.New("更新目录中缺少 bilidl-gui.exe")
	}
	scriptPath := filepath.Join(stageDir, "apply-update.ps1")
	script := buildApplyScript(os.Getpid(), stageDir, destDir, guiExe, files)
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		return fmt.Errorf("写入更新替换脚本失败：%w", err)
	}
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", scriptPath)
	cmd.Dir = destDir
	cmd.SysProcAttr = newSysProcAttr()
	configureHideWindow(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		return fmt.Errorf("启动更新替换程序失败：%w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// consumeUpdateApplyFailure reads and removes the marker written by the
// Windows update helper when replacing files or relaunching failed.
func consumeUpdateApplyFailure(cliDir string) string {
	path := filepath.Join(cliDir, "update-apply-failed.txt")
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	_ = os.Remove(path)
	msg := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	runes := []rune(msg)
	if len(runes) > 500 {
		msg = string(runes[:500]) + "…"
	}
	return msg
}
