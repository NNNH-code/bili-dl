package core

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// writeFileAtomic writes data to a temporary file in the same directory, fsyncs
// it and atomically replaces target. A failed write never destroys the previous
// file.
func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".bilidl-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if err := f.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writePrivateFileAtomic hardens permissions on Windows too when possible.
func writePrivateFileAtomic(target string, data []byte) error {
	if err := writeFileAtomic(target, data, 0o600); err != nil {
		return err
	}
	hardenPrivateFile(target)
	return nil
}

// runFFmpegAtomic writes FFmpeg output to a hidden temporary file with the same
// extension (so FFmpeg can infer the muxer), then atomically replaces finalPath
// only when FFmpeg exits successfully. On failure the partial output is removed
// and an existing finalPath is left untouched.
func runFFmpegAtomic(ctx context.Context, ff string, args []string, finalPath string) error {
	dir := filepath.Dir(finalPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ext := filepath.Ext(finalPath)
	base := strings.TrimSuffix(filepath.Base(finalPath), ext)
	tmpPath := filepath.Join(dir, fmt.Sprintf(".bilidl-partial-%d-%s%s", time.Now().UnixNano(), base, ext))
	_ = os.Remove(tmpPath)
	allArgs := append(append([]string{}, args...), tmpPath)
	if err := runFFmpeg(ctx, ff, allArgs); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	st, err := os.Stat(tmpPath)
	if err != nil || st.Size() == 0 {
		_ = os.Remove(tmpPath)
		if err != nil {
			return fmt.Errorf("ffmpeg 未生成输出文件: %w", err)
		}
		return fmt.Errorf("ffmpeg 生成了空输出文件")
	}
	if err := replaceFile(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("替换输出文件失败: %w", err)
	}
	return nil
}

func replaceFile(src, dst string) error {
	if f, err := os.Open(src); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	return os.Rename(src, dst)
}

// validHTTPURL reports whether raw is an http(s) URL with a host and no userinfo.
func validHTTPURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return nil, false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, false
	}
	return u, true
}

// sanitizeReleasePageURL keeps only the project's GitHub release HTML URL. The
// release page must never be proxied through the mirror and must never point to
// a non-GitHub host even if the update API response is tampered with.
func sanitizeReleasePageURL(raw, tag string) string {
	u, ok := validHTTPURL(raw)
	if ok && u.Scheme == "https" && strings.EqualFold(u.Hostname(), "github.com") {
		prefix := "/" + updateRepo + "/releases/"
		if strings.HasPrefix(u.Path, prefix) {
			return u.String()
		}
	}
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return ""
	}
	escaped := url.PathEscape(tag)
	return "https://github.com/" + updateRepo + "/releases/tag/" + escaped
}

// sanitizeAssetDownloadURL accepts only release asset links for this repository
// before they are passed to mirrorGitHubURL.
func sanitizeAssetDownloadURL(raw string) string {
	u, ok := validHTTPURL(raw)
	if !ok {
		return ""
	}
	if !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	prefix := "/" + updateRepo + "/releases/download/"
	if !strings.HasPrefix(u.Path, prefix) {
		return ""
	}
	if u.Scheme != "https" {
		u.Scheme = "https"
	}
	return u.String()
}

// drainAndClose drains a small body before closing so HTTP keep-alive works.
func drainAndClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64<<10))
	_ = body.Close()
}
