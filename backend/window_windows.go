//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/jchv/go-webview2"
)

var (
	winMu       sync.Mutex
	winWebView  webview2.WebView
	winFallback *exec.Cmd
)

func closePlatformNativeWindow() {
	winMu.Lock()
	w := winWebView
	cmd := winFallback
	winWebView = nil
	winFallback = nil
	winMu.Unlock()

	if w != nil {
		w.Dispatch(func() {
			w.Terminate()
		})
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func runPlatformNativeWindow(localURL string) {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "QuantPulse 脉动量化 — 全市场智能量化交易终端",
			Width:  1440,
			Height: 900,
			Center: true,
		},
	})
	if w != nil {
		winMu.Lock()
		winWebView = w
		winMu.Unlock()
		defer func() {
			winMu.Lock()
			winWebView = nil
			winMu.Unlock()
			w.Destroy()
		}()
		w.Navigate(localURL)
		w.Run()
		return
	}

	// Graceful fallback if WebView2 runtime is absent on stripped Windows systems
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, bin := range candidates {
		if bin != "" {
			if _, err := os.Stat(bin); err == nil {
				cmd := exec.Command(bin, "--app="+localURL, "--window-size=1440,900")
				if err := cmd.Start(); err == nil {
					winMu.Lock()
					winFallback = cmd
					winMu.Unlock()
					_ = cmd.Wait()
					winMu.Lock()
					winFallback = nil
					winMu.Unlock()
					return
				}
			}
		}
	}
}
