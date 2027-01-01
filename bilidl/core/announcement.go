package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// AnnouncementURL is the remote Markdown announcement shown by the desktop
// GUI on startup.
const AnnouncementURL = GitHubMirror + "https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement.md"

// AnnouncementAndroidURL is the remote Markdown announcement shown by the
// Android app on startup.
const AnnouncementAndroidURL = GitHubMirror + "https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement-android.md"

// announcementURL and announcementAndroidURL are variables so tests can point
// them at httptest servers.
var (
	announcementURL        = AnnouncementURL
	announcementAndroidURL = AnnouncementAndroidURL
)

// Announcement is the fetched announcement content together with the SHA-256
// of the exact response bytes. Clients persist the digest so the same notice
// can be suppressed after the user dismisses it until new content appears.
type Announcement struct {
	Content string `json:"content"`
	SHA256  string `json:"sha256"`
	URL     string `json:"url"`
}

// FetchAnnouncement downloads the desktop GUI Markdown announcement and
// returns its content and SHA-256 digest.
func FetchAnnouncement(ctx context.Context) (*Announcement, error) {
	return fetchAnnouncementFrom(ctx, announcementURL)
}

// FetchAndroidAnnouncement downloads the Android Markdown announcement and
// returns its content and SHA-256 digest.
func FetchAndroidAnnouncement(ctx context.Context) (*Announcement, error) {
	return fetchAnnouncementFrom(ctx, announcementAndroidURL)
}

func fetchAnnouncementFrom(ctx context.Context, targetURL string) (*Announcement, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("获取公告失败：%v", err)
	}
	req.Header.Set("User-Agent", "bili-dl-announcement")
	req.Header.Set("Accept", "text/markdown, text/plain, */*")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("获取公告失败：无法连接公告服务（%v）", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取公告失败：服务返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("获取公告失败：%v", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil, errors.New("公告内容为空")
	}
	sum := sha256.Sum256(data)
	return &Announcement{
		Content: string(data),
		SHA256:  hex.EncodeToString(sum[:]),
		URL:     targetURL,
	}, nil
}
