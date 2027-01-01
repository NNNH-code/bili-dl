package core

import (
	"context"
	"strings"
	"testing"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
)

func TestGitHubMirrorDefaults(t *testing.T) {
	if GitHubMirror != "https://v4.gh-proxy.org/" {
		t.Fatalf("unexpected mirror: %q", GitHubMirror)
	}
	want := "https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.json"
	if updateManifestURL != want {
		t.Fatalf("update manifest URL not mirrored: %q", updateManifestURL)
	}
	if updateManifestSigURL != "https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.sig" {
		t.Fatalf("update manifest signature URL not mirrored: %q", updateManifestSigURL)
	}
}

func TestMirrorGitHubURL(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"https://api.github.com/repos/a/b/releases", "https://v4.gh-proxy.org/https://api.github.com/repos/a/b/releases"},
		{"https://github.com/a/b/releases/tag/v1", "https://v4.gh-proxy.org/https://github.com/a/b/releases/tag/v1"},
		{"http://github.com/a/b", "https://v4.gh-proxy.org/https://github.com/a/b"},
		{"https://raw.githubusercontent.com/a/b/main/x.md", "https://v4.gh-proxy.org/https://raw.githubusercontent.com/a/b/main/x.md"},
		{"https://v4.gh-proxy.org/https://github.com/a/b", "https://v4.gh-proxy.org/https://github.com/a/b"},
		{"https://example.com/file.zip", "https://example.com/file.zip"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := mirrorGitHubURL(tc.in); got != tc.want {
			t.Errorf("mirrorGitHubURL(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestCheckForUpdateMirrorsReleaseLinks(t *testing.T) {
	assetURL := "https://github.com/NNNH-code/bili-dl/releases/download/v0.0.3/bili-dl-v0.0.3-all-platforms.zip"
	withSignedUpdateServer(t, updatesign.Manifest{
		Schema: updatesign.Schema, Version: "0.0.3", TagName: "v0.0.3", ReleaseName: "bili-dl 0.0.3",
		HTMLURL: "https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.3",
		Notes:   "更新说明",
		Assets:  []updatesign.Asset{{Name: "bili-dl-v0.0.3-all-platforms.zip", URL: assetURL, Size: 10, SHA256: strings.Repeat("b", 64)}},
	}, nil)

	info, err := CheckForUpdate(context.Background(), "0.0.2")
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if info.HTMLURL != "https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.3" {
		t.Fatalf("release page should not be mirrored: html_url = %q", info.HTMLURL)
	}
	if len(info.Assets) != 1 || info.Assets[0].DownloadURL != "https://v4.gh-proxy.org/"+assetURL {
		t.Fatalf("asset download URL should be mirrored: %+v", info.Assets)
	}
	if got := ManualUpdateURL(info, nil); got != info.HTMLURL {
		t.Fatalf("release page fallback should stay unmirrored: %q", got)
	}
	if got := ManualUpdateURL(info, &info.Assets[0]); got != info.Assets[0].DownloadURL {
		t.Fatalf("asset manual URL should use mirrored direct link: %q", got)
	}
}
