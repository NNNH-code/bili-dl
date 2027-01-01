package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchAnnouncement(t *testing.T) {
	body := "# 公告\n\n- **重要** 更新\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing User-Agent")
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := announcementURL
	announcementURL = srv.URL
	defer func() { announcementURL = old }()

	got, err := FetchAnnouncement(context.Background())
	if err != nil {
		t.Fatalf("FetchAnnouncement: %v", err)
	}
	if got.Content != body {
		t.Fatalf("content mismatch: %q", got.Content)
	}
	sum := sha256.Sum256([]byte(body))
	if want := hex.EncodeToString(sum[:]); got.SHA256 != want {
		t.Fatalf("sha256 = %s, want %s", got.SHA256, want)
	}
	if got.URL != srv.URL {
		t.Fatalf("url = %s, want %s", got.URL, srv.URL)
	}
}

func TestFetchAnnouncementErrors(t *testing.T) {
	old := announcementURL
	defer func() { announcementURL = old }()

	announcementURL = "http://127.0.0.1:1/announcement.md"
	if _, err := FetchAnnouncement(context.Background()); err == nil || !strings.Contains(err.Error(), "无法连接") {
		t.Fatalf("expected connection error, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	announcementURL = srv.URL
	if _, err := FetchAnnouncement(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP error, got %v", err)
	}

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("  \n"))
	}))
	defer empty.Close()
	announcementURL = empty.URL
	if _, err := FetchAnnouncement(context.Background()); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("expected empty content error, got %v", err)
	}
}

func TestFetchAndroidAnnouncement(t *testing.T) {
	body := "# 安卓公告\n\n- 新版本 APK 已发布\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := announcementAndroidURL
	announcementAndroidURL = srv.URL
	defer func() { announcementAndroidURL = old }()

	got, err := FetchAndroidAnnouncement(context.Background())
	if err != nil {
		t.Fatalf("FetchAndroidAnnouncement: %v", err)
	}
	if got.Content != body || got.URL != srv.URL {
		t.Fatalf("unexpected announcement: %+v", got)
	}
}

func TestAnnouncementURLsUseProxyRawMain(t *testing.T) {
	if AnnouncementURL != "https://v4.gh-proxy.org/https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement.md" {
		t.Fatalf("unexpected announcement URL: %s", AnnouncementURL)
	}
	if AnnouncementAndroidURL != "https://v4.gh-proxy.org/https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement-android.md" {
		t.Fatalf("unexpected android announcement URL: %s", AnnouncementAndroidURL)
	}
}
