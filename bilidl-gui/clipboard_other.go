//go:build !windows

package main

import "errors"

func readClipboardText() (string, error) {
	return "", errors.New("当前平台不支持剪贴板监听")
}
