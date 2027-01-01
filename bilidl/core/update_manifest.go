package core

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
)

// UpdateManifestPublicKeyB64 is the project's offline Ed25519 public key.
// Update metadata (including force-update flags, asset URLs and SHA-256
// digests) is accepted only when update-manifest.json carries a valid
// signature by the matching private key.
const UpdateManifestPublicKeyB64 = "WIhU3HsUXIyT3C2C2CuHqgJr9GIujKiZpocfCWN6jMs="

// updateManifestBase can be overridden in tests.
var (
	updateManifestBase               = "https://github.com/" + updateRepo + "/releases/latest/download/"
	updateManifestURL                = GitHubMirror + updateManifestBase + updatesign.ManifestName
	updateManifestSigURL             = GitHubMirror + updateManifestBase + updatesign.SigName
	updateManifestPublicKey          = mustUpdateManifestPublicKey(UpdateManifestPublicKeyB64)
	updateManifestMaxAssetSize int64 = 512 << 20 // 512 MiB hard cap per asset
)

func init() {
	if githubDirectMode() {
		updateManifestURL = updateManifestBase + updatesign.ManifestName
		updateManifestSigURL = updateManifestBase + updatesign.SigName
	}
}

func mustUpdateManifestPublicKey(b64 string) ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(key) != ed25519.PublicKeySize {
		panic("invalid embedded update manifest public key")
	}
	return ed25519.PublicKey(key)
}

func fetchUpdateManifestPart(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "bili-dl-update-check")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接更新服务（%v）", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("更新清单尚未发布，或仓库暂不可公开访问")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("检查更新请求过于频繁，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新服务返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("读取更新清单失败：%v", err)
	}
	if int64(len(data)) > limit {
		return nil, errors.New("更新清单超出大小上限")
	}
	return data, nil
}

func validSHA256Hex(s string) bool {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "sha256:")))
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func manifestAssetURL(raw, tag, name string) string {
	u := sanitizeAssetDownloadURL(raw)
	if u == "" {
		return ""
	}
	parsed, ok := validHTTPURL(u)
	if !ok || parsed == nil {
		return ""
	}
	prefix := "/" + updateRepo + "/releases/download/" + tag + "/"
	if !strings.HasPrefix(parsed.Path, prefix) || path.Base(parsed.Path) != name {
		return ""
	}
	return u
}

// CheckForUpdate fetches update-manifest.json and its detached Ed25519
// signature. It verifies the signature before trusting any field, including
// version, force-update flag, asset URLs and SHA-256 digests.
func CheckForUpdate(ctx context.Context, currentVersion string) (*UpdateInfo, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	raw, err := fetchUpdateManifestPart(ctx, client, updateManifestURL, updatesign.MaxManifest)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败：%w", err)
	}
	sigText, err := fetchUpdateManifestPart(ctx, client, updateManifestSigURL, updatesign.MaxSig)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败：%w", err)
	}
	if err := updatesign.Verify(updateManifestPublicKey, raw, string(sigText)); err != nil {
		return nil, fmt.Errorf("更新清单签名校验失败，已拒绝本次更新：%w", err)
	}
	var m updatesign.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("检查更新失败：更新清单数据格式异常")
	}
	if m.Schema != updatesign.Schema {
		return nil, fmt.Errorf("检查更新失败：不支持的更新清单版本 %d", m.Schema)
	}
	tag := strings.TrimSpace(m.TagName)
	ver := normalizeVersion(m.Version)
	if tag == "" {
		if ver == "" {
			return nil, errors.New("检查更新失败：更新清单缺少版本号")
		}
		tag = "v" + ver
	}
	if ver == "" {
		ver = normalizeVersion(tag)
	}
	if ver == "" || normalizeVersion(tag) != ver {
		return nil, errors.New("检查更新失败：更新清单版本与标签不一致")
	}
	cur := normalizeVersion(currentVersion)
	curIsPre := strings.Contains(cur, "-")
	manifestPrerelease := m.Prerelease || strings.Contains(tag, "-")
	if manifestPrerelease && !curIsPre {
		// Stable clients must never be offered or auto-installed a prerelease.
		return &UpdateInfo{
			CurrentVersion: cur, LatestVersion: ver, HasUpdate: false,
			TagName: tag, ReleaseName: m.ReleaseName,
			HTMLURL: sanitizeReleasePageURL(m.HTMLURL, tag),
			Notes:   "最新版本为预发布版本，已跳过。", PublishedAt: m.PublishedAt,
			Assets: []UpdateAsset{},
		}, nil
	}
	htmlURL := sanitizeReleasePageURL(m.HTMLURL, tag)
	if htmlURL == "" || (strings.TrimSpace(m.HTMLURL) != "" && htmlURL != strings.TrimSpace(m.HTMLURL)) {
		return nil, errors.New("更新清单中的发布页地址无效")
	}
	info := &UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  ver,
		HasUpdate:      compareVersions(tag, currentVersion) > 0,
		ForceUpdate:    m.ForceUpdate,
		ManualUpdate:   m.ManualUpdate,
		TagName:        tag,
		ReleaseName:    m.ReleaseName,
		HTMLURL:        htmlURL,
		Notes:          StripUpdateMarkers(m.Notes),
		PublishedAt:    m.PublishedAt,
		Assets:         make([]UpdateAsset, 0, len(m.Assets)),
	}
	seen := map[string]bool{}
	for _, a := range m.Assets {
		name := strings.TrimSpace(a.Name)
		if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return nil, fmt.Errorf("更新清单包含非法文件名 %q", a.Name)
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("更新清单包含重复文件 %q", name)
		}
		if !validSHA256Hex(a.SHA256) {
			return nil, fmt.Errorf("更新清单中 %s 缺少有效 SHA-256", name)
		}
		assetURL := manifestAssetURL(a.URL, tag, name)
		if assetURL == "" {
			return nil, fmt.Errorf("更新清单中 %s 的下载地址无效", name)
		}
		if a.Size < 0 || a.Size > updateManifestMaxAssetSize {
			return nil, fmt.Errorf("更新清单中 %s 的大小超出允许范围", name)
		}
		seen[strings.ToLower(name)] = true
		info.Assets = append(info.Assets, UpdateAsset{
			Name:        name,
			DownloadURL: mirrorGitHubURL(assetURL),
			Size:        a.Size,
			SHA256:      strings.ToLower(strings.TrimPrefix(strings.TrimSpace(a.SHA256), "sha256:")),
		})
	}
	return info, nil
}
