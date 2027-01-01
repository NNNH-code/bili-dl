// Command sign-update-manifest builds update-manifest.json from release files
// and signs it with the project's offline Ed25519 key.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
)

var defaultAssets = []string{
	"bilidl-windows-amd64.exe",
	"bilidl-linux-amd64",
	"bilidl-darwin-amd64",
	"bilidl-darwin-arm64",
	"bilidl-gui-windows-amd64.exe",
	"bilidl-gui-windows-amd64.zip",
	"bilidl-android-arm64.apk",
	"bilidl-android-x86_64.apk",
}

func main() {
	dir := flag.String("dir", "release", "directory containing release assets")
	version := flag.String("version", "", "version without leading v, e.g. 0.0.5")
	tag := flag.String("tag", "", "release tag, default v<version>")
	name := flag.String("release-name", "", "release title")
	notesFile := flag.String("notes-file", "", "file containing release notes (markdown)")
	htmlURL := flag.String("html-url", "", "release page URL, default GitHub tag URL")
	baseURL := flag.String("base-url", "", "release asset base URL, default https://github.com/NNNH-code/bili-dl/releases/download/<tag>")
	outDir := flag.String("out-dir", "", "output directory, default same as -dir")
	published := flag.String("published-at", "", "RFC3339 timestamp, default now UTC")
	assetsFlag := flag.String("assets", "", "comma-separated asset names, default standard release set (all must exist in -dir)")
	force := flag.Bool("force", false, "mark as force update")
	manual := flag.Bool("manual", false, "mark as manual update")
	pre := flag.Bool("prerelease", false, "mark as prerelease")
	keyEnv := flag.String("key-env", "UPDATE_SIGNING_KEY", "environment variable holding base64 Ed25519 seed")
	keyFile := flag.String("key-file", "", "file holding the private key (overrides -key-env)")
	flag.Parse()

	v := strings.TrimPrefix(strings.TrimSpace(*version), "v")
	if v == "" {
		fmt.Fprintln(os.Stderr, "missing -version")
		os.Exit(2)
	}
	t := strings.TrimSpace(*tag)
	if t == "" {
		t = "v" + v
	}
	html := strings.TrimSpace(*htmlURL)
	if html == "" {
		html = "https://github.com/NNNH-code/bili-dl/releases/tag/" + url.PathEscape(t)
	}
	base := strings.TrimSpace(*baseURL)
	if base == "" {
		base = "https://github.com/NNNH-code/bili-dl/releases/download/" + url.PathEscape(t)
	}
	base = strings.TrimRight(base, "/")
	ts := strings.TrimSpace(*published)
	if ts == "" {
		ts = time.Now().UTC().Format(time.RFC3339)
	}
	notes := ""
	if strings.TrimSpace(*notesFile) != "" {
		b, err := os.ReadFile(*notesFile)
		if err != nil {
			fatal(err)
		}
		notes = string(b)
	}
	keyRaw := ""
	if strings.TrimSpace(*keyFile) != "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			fatal(err)
		}
		keyRaw = string(b)
	} else {
		keyRaw = os.Getenv(*keyEnv)
	}
	seed, err := updatesign.DecodeSeed(keyRaw)
	if err != nil {
		fatal(fmt.Errorf("%s: %w", *keyEnv, err))
	}

	var names []string
	if strings.TrimSpace(*assetsFlag) != "" {
		for _, n := range strings.Split(*assetsFlag, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
		}
	} else {
		var missing []string
		for _, n := range defaultAssets {
			if st, err := os.Stat(filepath.Join(*dir, n)); err == nil && !st.IsDir() {
				names = append(names, n)
			} else {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			fatal(fmt.Errorf("missing standard release assets in %s: %s (build them or pass -assets explicitly)", *dir, strings.Join(missing, ", ")))
		}
	}
	if len(names) == 0 {
		fatal(fmt.Errorf("no release assets found in %s", *dir))
	}
	m := updatesign.Manifest{
		Schema:       updatesign.Schema,
		Version:      v,
		TagName:      t,
		ReleaseName:  strings.TrimSpace(*name),
		Prerelease:   *pre,
		ForceUpdate:  *force,
		ManualUpdate: *manual,
		HTMLURL:      html,
		Notes:        notes,
		PublishedAt:  ts,
	}
	for _, n := range names {
		if filepath.Base(n) != n || strings.ContainsAny(n, `/\`) {
			fatal(fmt.Errorf("invalid asset name %q", n))
		}
		p := filepath.Join(*dir, n)
		f, err := os.Open(p)
		if err != nil {
			fatal(err)
		}
		h := sha256.New()
		size, copyErr := io.Copy(h, f)
		_ = f.Close()
		if copyErr != nil {
			fatal(copyErr)
		}
		m.Assets = append(m.Assets, updatesign.Asset{
			Name:   n,
			URL:    base + "/" + n,
			Size:   size,
			SHA256: hex.EncodeToString(h.Sum(nil)),
		})
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fatal(err)
	}
	raw = append(raw, '\n')
	sig, err := updatesign.Sign(seed, raw)
	if err != nil {
		fatal(err)
	}
	out := strings.TrimSpace(*outDir)
	if out == "" {
		out = *dir
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, updatesign.ManifestName), raw, 0o644); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, updatesign.SigName), []byte(sig), 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("signed update manifest %s (%d assets)\n", t, len(m.Assets))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "sign-update-manifest:", err)
	os.Exit(1)
}
