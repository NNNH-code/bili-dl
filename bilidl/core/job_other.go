//go:build !windows

package core

// initKillOnCloseJob is Windows-only; on Unix the CLI and GUI use process
// groups/signals to stop recordings.
func initKillOnCloseJob() {}
