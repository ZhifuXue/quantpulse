//go:build linux

package main

import (
	"fmt"
	"os/exec"
)

func closePlatformNativeWindow() {}

func runPlatformNativeWindow(localURL string) {
	for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
		if path, err := exec.LookPath(bin); err == nil {
			cmd := exec.Command(path, "--app="+localURL, "--window-size=1440,900")
			if err := cmd.Run(); err == nil {
				return
			}
		}
	}
	fmt.Printf("QuantPulse listening at %s (press Ctrl+C to stop)\n", localURL)
	select {}
}
