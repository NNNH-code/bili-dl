package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

var version = "0.0.10"

//go:embed web/index.html web/app.css web/app.js
var webFS embed.FS

type appOptions struct {
	cliPath string
	browser bool
	debug   bool
	width   uint
	height  uint
}

func main() {
	var opt appOptions
	flag.StringVar(&opt.cliPath, "cli", os.Getenv("BILIDL_CLI"), "bilidl CLI 可执行文件路径（默认查找同目录的 bilidl.exe）")
	flag.BoolVar(&opt.browser, "browser", false, "强制用默认浏览器打开界面（不使用 WebView2 窗口）")
	flag.BoolVar(&opt.debug, "debug", false, "启用 WebView2 开发者工具")
	flag.UintVar(&opt.width, "width", 1160, "初始窗口宽度")
	flag.UintVar(&opt.height, "height", 760, "初始窗口高度")
	flag.Parse()

	if err := runApp(opt); err != nil {
		showErrorDialog("bilidl 下载器", err.Error())
		fmt.Fprintln(os.Stderr, "bilidl-gui:", err)
		os.Exit(1)
	}
}

func runApp(opt appOptions) error {
	cliPath, err := findCLI(opt.cliPath)
	if err != nil {
		return err
	}
	cliDir := filepath.Dir(cliPath)
	settingsPath := settingsPathForCLIDir(cliDir)
	st, stErr := settings.Load(settingsPath)
	if stErr != nil {
		log.Printf("读取设置失败，使用默认值: %v", stErr)
		st = settings.Defaults()
	}
	if st.General.SingleInstance {
		release, running := acquireSingleInstance()
		if running {
			showErrorDialog("bili-dl", "bili-dl 已经在运行，请使用已打开的窗口。\n（可在设置 → 常规中关闭“单实例”选项）")
			return nil
		}
		defer release()
	}
	srv := newServer(cliPath, webFS, version)
	srv.StartBackground()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("启动本地服务失败: %w", err)
	}
	addr := "http://" + ln.Addr().String()
	uiURL := srv.URL(addr)

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	quitCh := make(chan struct{})
	var quitOnce sync.Once
	requestQuit := func() {
		quitOnce.Do(func() { close(quitCh) })
	}
	srv.onQuit = requestQuit
	srv.quitting.Store(false)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sigCh:
			requestQuit()
		case <-quitCh:
		}
	}()

	shutdown := func() {
		srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = httpSrv.Shutdown(ctx)
		cancel()
	}

	if runtime.GOOS == "windows" && !opt.browser {
		dataPath := filepath.Join(pickWritableStateDir(filepath.Dir(cliPath)), "gui-webview2-data")
		err := runNativeWindow(nativeWindowConfig{
			URL:            uiURL,
			Title:          "bilidl 下载器",
			Width:          opt.width,
			Height:         opt.height,
			DataPath:       dataPath,
			Debug:          opt.debug,
			Maximize:       st.General.StartMaximized,
			MinimizeToTray: func() bool { cur, err := settings.Load(settingsPath); return err == nil && cur.General.MinimizeToTray },
			Quit:           quitCh,
		})
		if err == nil {
			shutdown()
			return nil
		}
		log.Printf("WebView2 不可用，回退到默认浏览器: %v", err)
		// Fallback to browser below.
	}

	if err := openBrowserURL(uiURL); err != nil {
		shutdown()
		return fmt.Errorf("WebView2 不可用，且无法自动打开浏览器，请手动访问: %s", uiURL)
	}
	fmt.Fprintf(os.Stderr, "bilidl-gui %s 已启动: %s\n", version, uiURL)
	if runtime.GOOS == "windows" {
		// In GUI-subsystem builds there is no console; errors are shown in the page.
		// Also show a dialog when WebView2 was unavailable so users know why a browser opened.
	}

	select {
	case <-quitCh:
	case err := <-serveErr:
		shutdown()
		return err
	}
	shutdown()
	return nil
}
