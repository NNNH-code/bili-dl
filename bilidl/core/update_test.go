package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
)

// withSignedUpdateServer starts an httptest server serving a signed manifest
// and overrides the package-level trusted key and URLs for the test duration.
// mutate, when non-nil, can alter the manifest bytes after signing to simulate
// a malicious mirror.
func withSignedUpdateServer(t *testing.T, m updatesign.Manifest, mutate func([]byte) []byte) *httptest.Server {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := updatesign.Sign(priv.Seed(), raw)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-manifest.json":
			if mutate != nil {
				_, _ = w.Write(mutate(raw))
				return
			}
			_, _ = w.Write(raw)
		case "/update-manifest.sig":
			_, _ = w.Write([]byte(sig))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldPub, oldManifest, oldSig := updateManifestPublicKey, updateManifestURL, updateManifestSigURL
	updateManifestPublicKey = pub
	updateManifestURL = srv.URL + "/update-manifest.json"
	updateManifestSigURL = srv.URL + "/update-manifest.sig"
	t.Cleanup(func() {
		updateManifestPublicKey, updateManifestURL, updateManifestSigURL = oldPub, oldManifest, oldSig
	})
	return srv
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.0.2", "0.0.1", 1},
		{"0.0.1", "v0.0.1", 0},
		{"0.0.10", "0.0.2", 1},
		{"0.2.0", "0.2.0-beta.1", 1},
		{"0.2.0-beta.1", "0.1.9", 1},
		{"0.0.1", "0.0.2", -1},
		{"v1.0", "1.0.0", 0},
	}
	for _, tc := range cases {
		got := compareVersions(tc.a, tc.b)
		if got < 0 {
			got = -1
		} else if got > 0 {
			got = 1
		}
		if got != tc.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckForUpdate(t *testing.T) {
	m := updatesign.Manifest{
		Schema: updatesign.Schema, Version: "0.1.0", TagName: "v0.1.0",
		ReleaseName: "bili-dl 0.1.0", HTMLURL: "https://github.com/NNNH-code/bili-dl/releases/tag/v0.1.0",
		Notes: "新版本说明", PublishedAt: "2026-12-24T00:00:00Z",
		Assets: []updatesign.Asset{
			{Name: "bilidl-android-v0.1.0-arm64.apk", URL: "https://github.com/NNNH-code/bili-dl/releases/download/v0.1.0/bilidl-android-v0.1.0-arm64.apk", Size: 123, SHA256: strings.Repeat("a", 64)},
		},
	}
	withSignedUpdateServer(t, m, nil)

	info, err := CheckForUpdate(context.Background(), "v0.0.1")
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "0.1.0" || info.CurrentVersion != "0.0.1" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if len(info.Assets) != 1 || info.Assets[0].SHA256 != strings.Repeat("a", 64) {
		t.Fatalf("asset digest: %+v", info.Assets)
	}
	if info.Assets[0].DownloadURL != mirrorGitHubURL(m.Assets[0].URL) {
		t.Fatalf("download URL should be mirrored: %q", info.Assets[0].DownloadURL)
	}
	// Same version is not an update.
	same, err := CheckForUpdate(context.Background(), "0.1.0")
	if err != nil || same.HasUpdate {
		t.Fatalf("same version: %+v err=%v", same, err)
	}
}

func TestCheckForUpdateRejectsTamperedManifest(t *testing.T) {
	m := updatesign.Manifest{Schema: updatesign.Schema, Version: "0.9.0", TagName: "v0.9.0", ForceUpdate: true}
	// Mirror swaps manifest contents after signing: signature must be rejected.
	withSignedUpdateServer(t, m, func(raw []byte) []byte {
		return []byte(strings.Replace(string(raw), "0.9.0", "9.9.9", 1))
	})
	if info, err := CheckForUpdate(context.Background(), "0.0.1"); err == nil {
		t.Fatalf("tampered manifest must be rejected, got %+v", info)
	}
}

func TestCheckForUpdateRejectsWrongKey(t *testing.T) {
	m := updatesign.Manifest{Schema: updatesign.Schema, Version: "0.9.0", TagName: "v0.9.0", ForceUpdate: true}
	srv := withSignedUpdateServer(t, m, nil)
	_ = srv
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := updateManifestPublicKey
	updateManifestPublicKey = otherPub
	defer func() { updateManifestPublicKey = old }()
	if info, err := CheckForUpdate(context.Background(), "0.0.1"); err == nil {
		t.Fatalf("manifest signed by another key must be rejected, got %+v", info)
	}
}

func TestCheckForUpdateSkipsPrerelease(t *testing.T) {
	m := updatesign.Manifest{Schema: updatesign.Schema, Version: "0.2.0-beta.1", TagName: "v0.2.0-beta.1", Prerelease: true}
	withSignedUpdateServer(t, m, nil)
	info, err := CheckForUpdate(context.Background(), "0.1.0")
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if info.HasUpdate || len(info.Assets) != 0 {
		t.Fatalf("stable client must skip prerelease: %+v", info)
	}
	// Existing prerelease users may upgrade along the prerelease channel.
	pre, err := CheckForUpdate(context.Background(), "0.2.0-alpha.1")
	if err != nil || !pre.HasUpdate {
		t.Fatalf("prerelease client should see newer beta: %+v err=%v", pre, err)
	}

	// Even if the signer forgot -prerelease, a hyphenated tag/version must be
	// treated as prerelease and never pushed to stable clients.
	unsignedFlag := updatesign.Manifest{
		Schema: updatesign.Schema, Version: "0.3.0-rc.1", TagName: "v0.3.0-rc.1",
		Prerelease: false, ForceUpdate: true,
	}
	withSignedUpdateServer(t, unsignedFlag, nil)
	guarded, err := CheckForUpdate(context.Background(), "0.1.0")
	if err != nil {
		t.Fatalf("CheckForUpdate hyphenated prerelease: %v", err)
	}
	if guarded.HasUpdate || guarded.ForceUpdate || len(guarded.Assets) != 0 {
		t.Fatalf("stable client must skip hyphenated prerelease even without flag: %+v", guarded)
	}
}

func TestComparePrereleaseOrdering(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta.11", "1.0.0-beta.2", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0+build1", "1.0.0", 0},
	}
	for _, tc := range cases {
		got := compareVersions(tc.a, tc.b)
		if (got < 0 && tc.want >= 0) || (got > 0 && tc.want <= 0) || (got == 0 && tc.want != 0) {
			t.Errorf("compareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestVerifyFileSHA256(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "file.bin")
	if err := os.WriteFile(p, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	actual, match, err := VerifyFileSHA256(p, "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824")
	if err != nil || !match {
		t.Fatalf("match=%v err=%v actual=%s", match, err, actual)
	}
	_, match, err = VerifyFileSHA256(p, "deadbeef")
	if err != nil || match {
		t.Fatalf("expected mismatch, match=%v err=%v", match, err)
	}
}
