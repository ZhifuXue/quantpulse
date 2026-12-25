//go:build linux

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func showFatalPlatformError(title, msg string) {
	log.Printf("FATAL [%s]: %s", title, msg)
}

func tryFocusExistingWindow() bool {
	return false
}

func closePlatformNativeWindow() {}

func runPlatformNativeWindow(localURL, dataDir string) {
	profileDir := filepath.Join(dataDir, "browser-profile")
	if dataDir == "" {
		profileDir = filepath.Join(os.TempDir(), "quantpulse-browser-profile")
	}
	_ = os.MkdirAll(profileDir, 0o755)

	for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
		if path, err := exec.LookPath(bin); err == nil {
			started := time.Now()
			cmd := exec.Command(
				path,
				"--app="+localURL,
				"--user-data-dir="+profileDir,
				"--window-size=1280,820",
				"--no-first-run",
				"--no-default-browser-check",
			)
			if err := cmd.Run(); err == nil {
				if time.Since(started) < 3*time.Second {
					select {}
				}
				return
			}
		}
	}
	if xdg, err := exec.LookPath("xdg-open"); err == nil {
		_ = exec.Command(xdg, localURL).Start()
	}
	fmt.Printf("QuantPulse listening at %s (press Ctrl+C to stop)\n", localURL)
	select {}
}
