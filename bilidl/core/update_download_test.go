package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIUpdateAssetSelection(t *testing.T) {
	info := &UpdateInfo{Assets: []UpdateAsset{
		{Name: "bilidl-windows-amd64.exe", DownloadURL: "https://example.com/win.exe"},
		{Name: "bilidl-linux-amd64", DownloadURL: "https://example.com/linux"},
		{Name: "bilidl-darwin-arm64", DownloadURL: "https://example.com/mac"},
	}}
	if a := cliUpdateAssetFor(info, "windows", "amd64"); a == nil || !strings.HasSuffix(a.Name, ".exe") {
		t.Fatalf("windows asset: %+v", a)
	}
	if a := cliUpdateAssetFor(info, "darwin", "arm64"); a == nil || a.Name != "bilidl-darwin-arm64" {
		t.Fatalf("darwin arm64 asset: %+v", a)
	}
	if a := cliUpdateAssetFor(info, "linux", "arm64"); a != nil {
		t.Fatalf("unexpected linux arm64 asset: %+v", a)
	}
	manual := ManualUpdateURL(info, cliUpdateAssetFor(info, "linux", "amd64"))
	if manual != "https://example.com/linux" {
		t.Fatalf("manual url = %q", manual)
	}
}

func TestDownloadUpdateAssetVerifiesSHA256(t *testing.T) {
	payload := []byte("new-bili-dl-binary")
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])
	var fail bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Length", "18")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "bilidl-new")
	asset := UpdateAsset{Name: "bilidl-linux-amd64", DownloadURL: srv.URL, Size: int64(len(payload)), SHA256: goodSHA}
	if err := DownloadUpdateAsset(context.Background(), asset, dest, nil); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded content mismatch: %q err=%v", got, err)
	}

	bad := asset
	bad.SHA256 = strings.Repeat("0", 64)
	badDest := filepath.Join(dir, "bad")
	if err := DownloadUpdateAsset(context.Background(), bad, badDest, nil); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("expected checksum failure, got %v", err)
	}
	if _, err := os.Stat(badDest); !os.IsNotExist(err) {
		t.Fatalf("bad download should not be moved into place")
	}
	if _, err := os.Stat(badDest + ".part"); !os.IsNotExist(err) {
		t.Fatalf("temporary file should be cleaned up")
	}

	missing := asset
	missing.SHA256 = ""
	if err := DownloadUpdateAsset(context.Background(), missing, dest+".2", nil); err == nil {
		t.Fatalf("missing checksum must fail")
	}

	fail = true
	httpDest := filepath.Join(dir, "http")
	if err := DownloadUpdateAsset(context.Background(), asset, httpDest, nil); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("expected HTTP failure, got %v", err)
	}
}

func TestInstallCLIUpdateManualFallback(t *testing.T) {
	info := &UpdateInfo{
		ManualUpdate: true,
		HTMLURL:      "https://example.com/release",
		Assets:       []UpdateAsset{{Name: "bilidl-linux-amd64", DownloadURL: "https://raw.githubusercontent.com/NNNH-code/bili-dl/main/x"}},
	}
	_, err := installCLIUpdate(context.Background(), info, nil)
	var manual *ManualUpdateRequiredError
	if !errors.As(err, &manual) {
		t.Fatalf("expected ManualUpdateRequiredError, got %v", err)
	}
	want := "https://v4.gh-proxy.org/https://raw.githubusercontent.com/NNNH-code/bili-dl/main/x"
	if manual.URL != want || !strings.Contains(manual.Reason, "手动更新") {
		t.Fatalf("manual = %+v", manual)
	}

	noSHA := &UpdateInfo{Assets: []UpdateAsset{{Name: "bilidl-" + runtime.GOOS + "-" + runtime.GOARCH + map[bool]string{true: ".exe", false: ""}[runtime.GOOS == "windows"], DownloadURL: "https://example.com/bin"}}}
	_, err = installCLIUpdate(context.Background(), noSHA, nil)
	if !errors.As(err, &manual) || !strings.Contains(manual.Reason, "SHA-256") {
		t.Fatalf("expected no-sha manual fallback, got %v", err)
	}
}
