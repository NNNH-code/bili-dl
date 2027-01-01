//go:build !windows

package main

import "fmt"

func setAutoStart(enabled bool, exePath string) error {
	if !enabled {
		return nil
	}
	return fmt.Errorf("autostart is only available on Windows")
}
