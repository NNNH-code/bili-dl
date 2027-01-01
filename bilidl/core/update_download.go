package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ManualUpdateRequiredError means the release cannot be installed
// automatically (manual-update marker, missing matching asset, missing
// checksum, unsupported platform, or no write permission). URL points at the
// best mirrored direct asset link (or the original release page as a last resort).
type ManualUpdateRequiredError struct {
	URL    string
	Reason string
}

func (e *ManualUpdateRequiredError) Error() string {
	if e == nil {
		return "需要手动更新"
	}
	if e.Reason != "" && e.URL != "" {
		return e.Reason + "：" + e.URL
	}
	if e.Reason != "" {
		return e.Reason
	}
	return "需要手动更新"
}

// FindUpdateAsset returns the first asset whose base name matches one of the
// exact candidate names (case-insensitive). It returns nil when none exists.
func FindUpdateAsset(info *UpdateInfo, names ...string) *UpdateAsset {
	if info == nil || len(names) == 0 {
		return nil
	}
	for _, want := range names {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		for i := range info.Assets {
			a := &info.Assets[i]
			if strings.EqualFold(a.Name, want) || strings.EqualFold(filepath.Base(a.Name), filepath.Base(want)) {
				return a
			}
		}
	}
	return nil
}

// CLIUpdateAsset selects the release binary matching goos/goarch.
func CLIUpdateAsset(info *UpdateInfo) *UpdateAsset {
	return cliUpdateAssetFor(info, runtime.GOOS, runtime.GOARCH)
}

func cliUpdateAssetFor(info *UpdateInfo, goos, goarch string) *UpdateAsset {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	name := fmt.Sprintf("bilidl-%s-%s%s", goos, goarch, ext)
	return FindUpdateAsset(info, name)
}

// ManualUpdateURL returns the mirrored direct link for a selected asset, or
// the original release page URL when no asset is available. Release HTML pages
// cannot be proxied by the GitHub mirror, so only file links are mirrored.
func ManualUpdateURL(info *UpdateInfo, asset *UpdateAsset) string {
	if asset != nil && strings.TrimSpace(asset.DownloadURL) != "" {
		return mirrorGitHubURL(asset.DownloadURL)
	}
	if info != nil {
		return strings.TrimSpace(info.HTMLURL)
	}
	return ""
}

// maxUpdateDownloadSize bounds every automatic update download, regardless of
// what the manifest or HTTP headers claim, so a compromised transport cannot
// fill the disk before SHA-256 verification.
const maxUpdateDownloadSize int64 = 512 << 20 // 512 MiB

// DownloadUpdateAsset downloads an update asset into dest, streaming progress
// callbacks, and verifies its SHA-256 before atomically moving it into place.
// A missing checksum is rejected so auto-update never installs an unverified
// binary.
func DownloadUpdateAsset(ctx context.Context, asset UpdateAsset, dest string, progress func(downloaded, total int64)) error {
	if strings.TrimSpace(asset.DownloadURL) == "" {
		return errors.New("更新文件缺少下载地址")
	}
	expected := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(asset.SHA256), "sha256:")))
	if len(expected) != 64 {
		return errors.New("更新文件缺少有效的 SHA-256 摘要，无法自动校验")
	}
	if asset.Size < 0 || asset.Size > maxUpdateDownloadSize {
		return errors.New("更新文件大小超出允许上限（512 MiB）")
	}
	target := mirrorGitHubURL(asset.DownloadURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("创建更新下载请求失败：%w", err)
	}
	req.Header.Set("User-Agent", "bili-dl-updater")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	client := &http.Client{Transport: transport}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("创建更新目录失败：%w", err)
	}
	part := dest + ".part"
	_ = os.Remove(part)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("写入更新文件失败：%w", err)
	}
	total := resp.ContentLength
	if total > maxUpdateDownloadSize || (asset.Size > 0 && total > asset.Size) {
		_ = f.Close()
		_ = os.Remove(part)
		return errors.New("更新服务返回的文件大小异常，已中止下载")
	}
	if total <= 0 {
		total = asset.Size
	}
	limit := maxUpdateDownloadSize
	if asset.Size > 0 {
		limit = asset.Size
	} else if resp.ContentLength > 0 {
		limit = resp.ContentLength
	}
	var downloaded int64
	buf := make([]byte, 64*1024)
	writeErr := error(nil)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if downloaded+int64(n) > limit {
				writeErr = fmt.Errorf("更新文件超出预期大小（上限 %d 字节），已中止下载", limit)
				break
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				writeErr = fmt.Errorf("写入更新文件失败：%w", werr)
				break
			}
			downloaded += int64(n)
			if progress != nil {
				progress(downloaded, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			writeErr = fmt.Errorf("下载更新中断：%w", rerr)
			break
		}
	}
	closeErr := f.Close()
	if writeErr == nil && closeErr != nil {
		writeErr = fmt.Errorf("写入更新文件失败：%w", closeErr)
	}
	if writeErr == nil && asset.Size > 0 && downloaded != asset.Size {
		writeErr = fmt.Errorf("更新文件大小不一致：收到 %d 字节，清单声明 %d 字节", downloaded, asset.Size)
	}
	if writeErr != nil {
		_ = os.Remove(part)
		return writeErr
	}
	_, match, err := VerifyFileSHA256(part, expected)
	if err != nil {
		_ = os.Remove(part)
		return err
	}
	if !match {
		_ = os.Remove(part)
		return errors.New("更新包 SHA-256 校验失败，已删除下载文件")
	}
	_ = os.Remove(dest)
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return fmt.Errorf("保存更新文件失败：%w", err)
	}
	return nil
}

// installCLIUpdate downloads the matching CLI binary, verifies it and replaces
// the running executable. When automatic installation is impossible it returns
// a *ManualUpdateRequiredError carrying the mirrored direct URL.
func installCLIUpdate(ctx context.Context, info *UpdateInfo, progress io.Writer) (string, error) {
	if info == nil {
		return "", errors.New("没有可用的更新信息")
	}
	asset := CLIUpdateAsset(info)
	manualURL := ManualUpdateURL(info, asset)
	if info.ManualUpdate {
		return "", &ManualUpdateRequiredError{URL: manualURL, Reason: "该版本标记为手动更新"}
	}
	if asset == nil {
		return "", &ManualUpdateRequiredError{URL: manualURL, Reason: "当前平台没有可自动更新的文件"}
	}
	if strings.TrimSpace(asset.SHA256) == "" {
		return "", &ManualUpdateRequiredError{URL: manualURL, Reason: "发布包未提供 SHA-256，无法安全自动更新"}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前程序失败：%w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	if exe == "" {
		return "", errors.New("定位当前程序失败")
	}
	newPath := exe + ".update"
	if progress != nil {
		fmt.Fprintf(progress, "正在下载 v%s：%s\n", info.LatestVersion, asset.Name)
	}
	lastPct := -1
	err = DownloadUpdateAsset(ctx, *asset, newPath, func(done, total int64) {
		if progress == nil || total <= 0 {
			return
		}
		pct := int(done * 100 / total)
		if pct != lastPct && (pct == 100 || pct/5 != lastPct/5) {
			lastPct = pct
			fmt.Fprintf(progress, "  下载进度 %d%%\n", pct)
		}
	})
	if err != nil {
		_ = os.Remove(newPath)
		var pe *os.PathError
		if errors.As(err, &pe) && errors.Is(pe.Err, os.ErrPermission) {
			return "", &ManualUpdateRequiredError{URL: manualURL, Reason: "当前目录没有写入权限"}
		}
		return "", err
	}
	if err := applyExecutableUpdate(exe, newPath); err != nil {
		return "", err
	}
	return exe, nil
}
