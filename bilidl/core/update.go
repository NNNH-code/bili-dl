package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const updateRepo = "NNNH-code/bili-dl"

// GitHubMirror prefixes every remote GitHub request and release link so users
// without direct access to github.com can still fetch announcements and updates.
const GitHubMirror = "https://v4.gh-proxy.org/"

// ForceUpdateMarker marks a GitHub Release body as a mandatory update. Put it
// on its own line in the release notes; it is an HTML comment so it stays
// invisible in the rendered release page.
const ForceUpdateMarker = "<!-- bili-dl:force-update -->"

// ManualUpdateMarker marks a release that must be installed manually. Clients
// skip automatic download/replace and open the mirrored direct asset URL so the
// user can still download, install and replace files by hand.
const ManualUpdateMarker = "<!-- bili-dl:manual-update -->"

// githubDirectMode lets users opt out of the third-party mirror and connect to
// GitHub directly (set BILIDL_GITHUB_DIRECT=1). Default stays mirrored.
func githubDirectMode() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BILIDL_GITHUB_DIRECT")))
	return v == "1" || v == "true" || v == "yes"
}

func mirrorGitHubURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, GitHubMirror) {
		return s
	}
	if githubDirectMode() {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			switch strings.ToLower(u.Hostname()) {
			case "github.com", "api.github.com", "raw.githubusercontent.com",
				"objects.githubusercontent.com", "codeload.github.com", "gist.githubusercontent.com":
				if u.Scheme == "http" {
					u.Scheme = "https"
				}
				return u.String()
			}
		}
		return s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return raw
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "api.github.com", "raw.githubusercontent.com",
		"objects.githubusercontent.com", "codeload.github.com", "gist.githubusercontent.com":
		if u.Scheme == "http" {
			u.Scheme = "https"
		}
		return GitHubMirror + u.String()
	}
	return raw
}

type UpdateAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"url"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
}

type UpdateInfo struct {
	CurrentVersion string        `json:"current_version"`
	LatestVersion  string        `json:"latest_version"`
	HasUpdate      bool          `json:"has_update"`
	ForceUpdate    bool          `json:"force_update"`
	ManualUpdate   bool          `json:"manual_update"`
	TagName        string        `json:"tag_name"`
	ReleaseName    string        `json:"release_name"`
	HTMLURL        string        `json:"html_url"`
	Notes          string        `json:"notes"`
	PublishedAt    string        `json:"published_at"`
	Assets         []UpdateAsset `json:"assets"`
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	HTMLURL     string `json:"html_url"`
	Body        string `json:"body"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

// releaseHasMarker reports whether body contains marker on a line of its own.
// Requiring a whole line avoids triggering on release notes that merely mention
// the marker text.
func releaseHasMarker(body, marker string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), strings.TrimSpace(marker)) {
			return true
		}
	}
	return false
}

// releaseForcesUpdate reports whether body contains the force-update marker on
// a line of its own.
func releaseForcesUpdate(body string) bool {
	return releaseHasMarker(body, ForceUpdateMarker)
}

// releaseRequiresManualUpdate reports whether body contains the manual-update
// marker on a line of its own.
func releaseRequiresManualUpdate(body string) bool {
	return releaseHasMarker(body, ManualUpdateMarker)
}

// StripUpdateMarkers removes the hidden force/manual update marker lines before
// release notes are displayed to users.
func StripUpdateMarkers(notes string) string {
	lines := strings.Split(notes, "\n")
	kept := lines[:0]
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.EqualFold(trimmed, ForceUpdateMarker) || strings.EqualFold(trimmed, ManualUpdateMarker) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	return v
}

// compareVersions returns >0 when a is newer than b, <0 when older, 0 equal.
// Numeric dotted segments are compared first; a release outranks a pre-release
// with the same numeric version ("0.2.0" > "0.2.0-beta.1").
func compareVersions(a, b string) int {
	na, pa := splitPrerelease(normalizeVersion(a))
	nb, pb := splitPrerelease(normalizeVersion(b))
	as := strings.Split(na, ".")
	bs := strings.Split(nb, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var ai, bi int
		if i < len(as) {
			ai, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bi, _ = strconv.Atoi(bs[i])
		}
		if ai > bi {
			return 1
		}
		if ai < bi {
			return -1
		}
	}
	if pa == "" && pb != "" {
		return 1
	}
	if pa != "" && pb == "" {
		return -1
	}
	return comparePrerelease(pa, pb)
}

// comparePrerelease follows SemVer precedence: dot-separated identifiers are
// compared numerically when both are numeric, numeric identifiers have lower
// precedence than alphanumeric ones, and a longer identifier list wins when
// all shared identifiers are equal.
func comparePrerelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		ai, aerr := strconv.Atoi(as[i])
		bi, berr := strconv.Atoi(bs[i])
		if aerr == nil && berr == nil {
			if ai > bi {
				return 1
			}
			if ai < bi {
				return -1
			}
			continue
		}
		if aerr == nil {
			return -1
		}
		if berr == nil {
			return 1
		}
		if c := strings.Compare(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return 0
}

func splitPrerelease(v string) (string, string) {
	if i := strings.IndexAny(v, "-"); i >= 0 {
		return v[:i], v[i+1:]
	}
	return v, ""
}

// VerifyFileSHA256 computes the SHA-256 of path and compares it with expected.
// expected may be empty, or prefixed with "sha256:".
func VerifyFileSHA256(path, expected string) (actual string, match bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("打开文件失败：%w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false, fmt.Errorf("读取文件失败：%w", err)
	}
	actual = hex.EncodeToString(h.Sum(nil))
	exp := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expected), "sha256:")))
	if exp == "" {
		return actual, false, nil
	}
	return actual, actual == exp, nil
}

// FindUpdateAssetSHA256 returns the recorded digest for assetName from info.
func FindUpdateAssetSHA256(info *UpdateInfo, assetName string) string {
	if info == nil {
		return ""
	}
	base := filepath.Base(assetName)
	for _, a := range info.Assets {
		if strings.EqualFold(a.Name, base) || strings.EqualFold(filepath.Base(a.Name), base) {
			return a.SHA256
		}
	}
	return ""
}

func newUpdateCmd() *cobra.Command {
	var expectedSHA string
	var install bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "检查新版本，或校验已下载发布文件的 SHA-256",
		Long: `检查签名更新清单是否有新版本，并列出各平台下载文件与 SHA-256。

子命令:
  bilidl update                         检查更新
  bilidl update --install               下载、校验并自动替换当前 CLI
  bilidl update verify <文件> [--sha256 <期望值>]
                                        计算文件 SHA-256 并校验；不填 --sha256 时
                                        自动使用签名更新清单中同名文件的摘要`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("未知参数: %s（校验文件请使用 bilidl update verify <文件>）", args[0])
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			info, err := CheckForUpdate(ctx, version)
			if err != nil {
				return err
			}
			printUpdateDetails(cmd.OutOrStdout(), info)
			if install && info.HasUpdate {
				return performCLIUpdate(info, cmd.OutOrStdout())
			}
			return nil
		},
	}
	verify := &cobra.Command{
		Use:   "verify <文件>",
		Short: "校验下载文件的 SHA-256",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]
			expected := strings.TrimSpace(expectedSHA)
			if expected == "" {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				info, err := CheckForUpdate(ctx, version)
				if err != nil {
					return fmt.Errorf("未能获取最新版本摘要，请用 --sha256 手动指定: %w", err)
				}
				expected = FindUpdateAssetSHA256(info, path)
				if expected == "" {
					return errors.New("最新 Release 中没有该文件的 SHA-256 记录，请用 --sha256 手动指定")
				}
			}
			actual, match, err := VerifyFileSHA256(path, expected)
			if err != nil {
				return err
			}
			fmt.Printf("文件: %s\nSHA-256: %s\n期望值: %s\n", path, actual, strings.TrimPrefix(strings.ToLower(strings.TrimSpace(expected)), "sha256:"))
			if !match {
				return errors.New("校验失败：文件 SHA-256 不匹配，请重新下载")
			}
			fmt.Println("校验通过：文件完整。")
			return nil
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "下载并自动替换当前 CLI 程序；无法自动替换时输出手动下载直链")
	verify.Flags().StringVar(&expectedSHA, "sha256", "", "期望的 SHA-256（可带 sha256: 前缀）")
	cmd.AddCommand(verify)
	return cmd
}
