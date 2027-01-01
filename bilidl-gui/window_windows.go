//go:build windows

package main

import (
	"errors"
	"os"
	"runtime"
	"strings"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type nativeWindowConfig struct {
	URL            string
	Title          string
	Width          uint
	Height         uint
	DataPath       string
	Debug          bool
	Maximize       bool
	MinimizeToTray func() bool
	Quit           <-chan struct{}
}

const webView2ClientGUID = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

func webView2RuntimeAvailable() bool {
	paths := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + webView2ClientGUID},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webView2ClientGUID},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + webView2ClientGUID},
	}
	for _, p := range paths {
		k, err := registry.OpenKey(p.root, p.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pv, _, err := k.GetStringValue("pv")
		_ = k.Close()
		if err == nil && strings.TrimSpace(pv) != "" && pv != "0.0.0.0" {
			return true
		}
	}
	return false
}

func runNativeWindow(cfg nativeWindowConfig) error {
	if !webView2RuntimeAvailable() {
		return errors.New("未检测到 WebView2 Runtime（Microsoft Edge WebView2）")
	}
	// Win32 windows and their message loop must live on the same OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if cfg.DataPath != "" {
		_ = os.MkdirAll(cfg.DataPath, 0o700)
	}
	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     cfg.Debug,
		DataPath:  cfg.DataPath,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  cfg.Title,
			Width:  cfg.Width,
			Height: cfg.Height,
			IconId: 1,
			Center: true,
		},
	})
	if wv == nil {
		return errors.New("WebView2 窗口创建失败")
	}
	if hwnd := uintptr(wv.Window()); hwnd != 0 {
		user32 := windows.NewLazySystemDLL("user32.dll")
		if cfg.Maximize {
			// 按设置启动最大化；关闭该选项时使用正常窗口。
			_, _, _ = user32.NewProc("ShowWindow").Call(hwnd, 3) // SW_MAXIMIZE
		} else {
			_, _, _ = user32.NewProc("ShowWindow").Call(hwnd, 1) // SW_SHOWNORMAL
		}
		_, _, _ = user32.NewProc("SetForegroundWindow").Call(hwnd)
		if cfg.MinimizeToTray != nil {
			installTrayMinimize(hwnd, cfg.MinimizeToTray)
		}
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-cfg.Quit:
			// Post WM_CLOSE to the window; the library's window procedure then
			// destroys the window and posts WM_QUIT on the UI thread itself.
			// (Calling Terminate() here would post WM_QUIT to this goroutine's
			// thread, which has no message loop, and the window would never close.)
			forceTrayQuit()
			wv.Destroy()
		case <-done:
		}
	}()
	wv.Navigate(cfg.URL)
	wv.Run()
	close(done)
	wv.Destroy()
	return nil
}
