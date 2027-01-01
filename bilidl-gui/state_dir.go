package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

// stateDir returns the writable directory used for all GUI persisted state:
// settings, queue snapshots, logs, subscriptions, announcement state,
// live-roots.json and diagnostics. Normally this is cliDir (portable layout);
// if the install directory is read-only (e.g. Program Files, /opt), fall back
// to the same per-user config directory the CLI uses, then the cache directory.
func (s *Server) stateDir() string {
	s.stateDirOnce.Do(func() {
		s.stateDirCache = pickWritableStateDir(s.cliDir)
	})
	return s.stateDirCache
}

func pickWritableStateDir(primary string) string {
	fallbacks := []string{}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		fallbacks = append(fallbacks, filepath.Join(base, "bili-dl"))
	}
	if base, err := os.UserCacheDir(); err == nil && base != "" {
		cache := filepath.Join(base, "bili-dl")
		if len(fallbacks) == 0 || fallbacks[0] != cache {
			fallbacks = append(fallbacks, cache)
		}
	}
	for _, dir := range append([]string{primary}, fallbacks...) {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		f, err := os.CreateTemp(dir, ".bilidl-write-*")
		if err != nil {
			continue
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return dir
	}
	return primary
}

// configPathForCLIDir resolves config.json using the same portable-first,
// per-user-config fallback order as the CLI, honoring BILIDL_CONFIG.
func configPathForCLIDir(cliDir string) string {
	if env := strings.TrimSpace(os.Getenv("BILIDL_CONFIG")); env != "" {
		return env
	}
	return filepath.Join(pickWritableStateDir(cliDir), "config.json")
}

func settingsPathForCLIDir(cliDir string) string {
	return settings.PathForConfig(configPathForCLIDir(cliDir))
}

// defaultDownloadsDir is a writable default output directory when cliDir is
// read-only; portable installs keep the traditional <cliDir>/downloads path.
func (s *Server) defaultDownloadsDir() string {
	state := s.stateDir()
	if samePath(state, s.cliDir) {
		return filepath.Join(s.cliDir, "downloads")
	}
	return filepath.Join(state, "downloads")
}
