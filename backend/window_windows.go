//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"quantpulse/internal/syspriv"
)

const winMainTitle = "QuantPulse 脉动量化 — 全市场智能量化交易终端"

var (
	winMu       sync.Mutex
	winWebView  webview2.WebView
	winFallback *exec.Cmd

	winUser32            = windows.NewLazySystemDLL("user32.dll")
	winKernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemMetrics = winUser32.NewProc("GetSystemMetrics")
	procMessageBoxW      = winUser32.NewProc("MessageBoxW")
	procFindWindowW      = winUser32.NewProc("FindWindowW")
	procShowWindowMain   = winUser32.NewProc("ShowWindow")
	procSetForeground    = winUser32.NewProc("SetForegroundWindow")
	procIsIconicMain     = winUser32.NewProc("IsIconic")
	procSetDllDirectoryW = winKernel32.NewProc("SetDllDirectoryW")
)

const (
	winSMCxScreen = 0
	winSMCyScreen = 1
	winSWMaximize = 3
	winSWRestore  = 9
	winMBIconErr  = 0x00000010
)

func showFatalPlatformError(title, msg string) {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(msg)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), winMBIconErr)
}

func tryFocusExistingWindow() bool {
	titlePtr, err := windows.UTF16PtrFromString(winMainTitle)
	if err != nil {
		return false
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd == 0 {
		return false
	}
	if iconic, _, _ := procIsIconicMain.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindowMain.Call(hwnd, winSWRestore)
	}
	_, _, _ = procSetForeground.Call(hwnd)
	return true
}

func closePlatformNativeWindow() {
	winMu.Lock()
	w := winWebView
	cmd := winFallback
	winWebView = nil
	winFallback = nil
	winMu.Unlock()

	if w != nil {
		done := make(chan struct{})
		w.Dispatch(func() {
			w.Terminate()
			close(done)
		})
		select {
		case <-done:
			time.Sleep(180 * time.Millisecond)
		case <-time.After(600 * time.Millisecond):
		}
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// preloadWebView2LoaderOnDisk extracts Microsoft's WebView2Loader.dll to a clean on-disk folder
// and loads it via standard LoadLibrary so go-webview2 NEVER falls back to in-memory reflective DLL loading
// (which Windows Defender / 360 / 火绒 / HVCI / ACG can block or terminate).
func preloadWebView2LoaderOnDisk(dataDir string) error {
	if len(webviewloader.WebView2Loader) == 0 {
		return fmt.Errorf("embedded WebView2Loader.dll empty")
	}
	dirs := []string{}
	if dataDir != "" {
		dirs = append(dirs, filepath.Join(dataDir, "bin"))
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		dirs = append(dirs, filepath.Join(localApp, "QuantPulse", "bin"))
	}
	dirs = append(dirs, filepath.Join(os.TempDir(), "quantpulse-bin"))

	var lastErr error
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			lastErr = err
			continue
		}
		dllPath := filepath.Join(dir, "WebView2Loader.dll")
		needWrite := true
		if st, err := os.Stat(dllPath); err == nil && st.Size() == int64(len(webviewloader.WebView2Loader)) {
			needWrite = false
		}
		if needWrite {
			tmpPath := dllPath + ".tmp"
			if err := os.WriteFile(tmpPath, webviewloader.WebView2Loader, 0o755); err != nil {
				lastErr = err
				continue
			}
			if err := os.Rename(tmpPath, dllPath); err != nil {
				_ = os.Remove(tmpPath)
				// If DLL already exists and is locked by another instance, try loading it directly
				if _, serr := os.Stat(dllPath); serr != nil {
					lastErr = err
					continue
				}
			}
		}
		if dirPtr, err := windows.UTF16PtrFromString(dir); err == nil {
			_, _, _ = procSetDllDirectoryW.Call(uintptr(unsafe.Pointer(dirPtr)))
		}
		if _, err := windows.LoadLibrary(dllPath); err == nil {
			log.Printf("[win] Loaded WebView2Loader.dll cleanly from disk: %s", dllPath)
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

func isWinProcessElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

func resolveWritableWebViewDataDir(dataDir string) string {
	// CRITICAL: Microsoft Edge WebView2 refuses to share a single UserDataFolder between
	// elevated (Admin) and non-elevated processes! Isolate by elevation level so post-update
	// and post-UAC relaunches NEVER fail to open the window.
	sub := "webview2"
	if isWinProcessElevated() {
		sub = "webview2-admin"
	}
	candidates := []string{}
	if dataDir != "" {
		candidates = append(candidates, filepath.Join(dataDir, sub))
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "QuantPulse", sub))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "quantpulse-"+sub))

	for _, dir := range candidates {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			continue
		}
		probe := filepath.Join(dir, ".write_probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o644); err == nil {
			_ = os.Remove(probe)
			return dir
		}
	}
	return ""
}

func safeWindowDimensions() (width, height uint, center bool) {
	swRaw, _, _ := procGetSystemMetrics.Call(winSMCxScreen)
	shRaw, _, _ := procGetSystemMetrics.Call(winSMCyScreen)
	sw := int(swRaw)
	sh := int(shRaw)
	if sw <= 0 || sh <= 0 {
		return 1280, 760, false
	}
	// Generous restore-down size (92% x 88% of physical screen, uncapped for 2K/4K PerMonitorV2 displays)
	w := sw * 92 / 100
	h := sh * 88 / 100
	if w < 860 {
		w = sw - 24
	}
	if h < 580 {
		h = sh - 48
	}
	if w < 640 {
		w = 640
	}
	if h < 480 {
		h = 480
	}
	// CRITICAL: go-webview2 computes (uint(screenWidth)-windowWidth)/2; ensure strictly <= screen to prevent unsigned underflow!
	if w >= sw {
		w = sw
	}
	if h >= sh {
		h = sh
	}
	return uint(w), uint(h), w < sw && h < sh
}

func tryRunWebView2(localURL, dataDir string) (ran bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win] WebView2 recovered panic, falling back to browser mode: %v\n%s", r, string(debug.Stack()))
			ran = false
		}
	}()

	// LockOSThread + STA COM initialization required by Win32 window + Edge WebView2 COM apartment
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	comInited := false
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		comInited = true
	}
	if comInited {
		defer windows.CoUninitialize()
	}

	if err := preloadWebView2LoaderOnDisk(dataDir); err != nil {
		log.Printf("[win] WebView2Loader disk preload note: %v (will check runtime availability)", err)
	}

	// Pre-flight check BEFORE creating Win32 window so missing WebView2 runtime NEVER triggers go-webview2's log.Fatalf!
	ver, err := webviewloader.GetInstalledVersion()
	if err != nil || ver == "" {
		log.Printf("[win] WebView2 Runtime unavailable (ver=%q err=%v); switching seamlessly to standalone browser window", ver, err)
		return false
	}
	log.Printf("[win] Detected Microsoft Edge WebView2 Runtime v%s", ver)

	wvDataDir := resolveWritableWebViewDataDir(dataDir)
	if wvDataDir == "" {
		log.Printf("[win] Could not find writable WebView2 DataPath; switching to browser fallback")
		return false
	}

	winW, winH, shouldCenter := safeWindowDimensions()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  wvDataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  winMainTitle,
			Width:  winW,
			Height: winH,
			IconId: 1,
			Center: shouldCenter,
		},
	})
	if w == nil {
		log.Printf("[win] webview2.NewWithOptions returned nil; switching to browser fallback")
		return false
	}

	// Always maximize immediately on Windows launch so 1080p/2K/4K displays open full-screen out of the box
	if hwnd := uintptr(w.Window()); hwnd != 0 {
		_, _, _ = procShowWindowMain.Call(hwnd, winSWMaximize)
	}
	w.Dispatch(func() {
		if hwnd := uintptr(w.Window()); hwnd != 0 {
			_, _, _ = procShowWindowMain.Call(hwnd, winSWMaximize)
		}
	})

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
	return true
}

func runPlatformNativeWindow(localURL, dataDir string) {
	if tryRunWebView2(localURL, dataDir) {
		return
	}

	// Tier 2: Dedicated standalone Edge/Chrome App Window with isolated --user-data-dir
	// Separate elevated vs non-elevated profile folders so Admin relaunch NEVER collides with a locked non-admin profile!
	profName := "browser-profile"
	if syspriv.IsCurrentProcessAdmin() {
		profName = "browser-profile-admin"
	}
	profileDir := filepath.Join(dataDir, profName)
	if dataDir == "" {
		profileDir = filepath.Join(os.TempDir(), "quantpulse-"+profName)
	}
	_ = os.MkdirAll(profileDir, 0o755)

	pf86 := os.Getenv("ProgramFiles(x86)")
	pf := os.Getenv("ProgramFiles")
	localApp := os.Getenv("LOCALAPPDATA")
	candidates := []string{
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(localApp, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(localApp, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
		filepath.Join(localApp, "360Chrome", "Chrome", "Application", "360chrome.exe"),
	}
	for _, bin := range candidates {
		if bin == "" || filepath.Dir(bin) == "." {
			continue
		}
		if st, err := os.Stat(bin); err == nil && !st.IsDir() {
			log.Printf("[win] Launching standalone maximized browser app window: %s", bin)
			started := time.Now()
			cmd := exec.Command(
				bin,
				"--app="+localURL,
				"--user-data-dir="+profileDir,
				"--start-maximized",
				"--no-first-run",
				"--no-default-browser-check",
			)
			if err := cmd.Start(); err == nil {
				winMu.Lock()
				winFallback = cmd
				winMu.Unlock()
				_ = cmd.Wait()
				winMu.Lock()
				winFallback = nil
				winMu.Unlock()
				// If browser handed off to an existing process in <3s, keep the local server alive!
				if time.Since(started) < 3*time.Second {
					log.Printf("[win] Browser process handed off quickly; keeping local QuantPulse server alive at %s", localURL)
					select {}
				}
				return
			}
		}
	}

	// Tier 3: Open Windows system default browser (Firefox / QQ / Quark / etc.) and keep local server alive!
	log.Printf("[win] Opening system default browser for %s", localURL)
	_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", localURL).Start()
	select {}
}
