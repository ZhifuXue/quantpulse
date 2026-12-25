//go:build windows

package updater

import (
	"os/exec"
	"strings"
	"syscall"
)

const (
	winCreateNoWindow        = 0x08000000
	winCreateNewProcessGroup = 0x00000200
)

func configureSilentCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// configureDetachedUpdateCmd launches the Windows update helper in a separate hidden process group
// so exiting QuantPulse.exe or stopping its process never kills the installer/swapper mid-flight.
func configureDetachedUpdateCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: winCreateNewProcessGroup | winCreateNoWindow,
	}
}

// detectSystemHTTPProxy reads the Windows user system proxy (Clash/v2rayN/System Proxy mode) silently.
func detectSystemHTTPProxy() string {
	cmd := exec.Command("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`, "/v", "ProxyEnable")
	configureSilentCmd(cmd)
	out, err := cmd.Output()
	if err != nil || !strings.Contains(strings.ToLower(string(out)), "0x1") {
		return ""
	}
	cmd2 := exec.Command("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`, "/v", "ProxyServer")
	configureSilentCmd(cmd2)
	out2, err := cmd2.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out2), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "ProxyServer") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		raw := strings.TrimSpace(fields[len(fields)-1])
		// Handle per-protocol syntax like "http=127.0.0.1:7890;https=127.0.0.1:7890"
		if strings.Contains(raw, "=") {
			for _, part := range strings.Split(raw, ";") {
				kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
				if len(kv) == 2 && (strings.EqualFold(kv[0], "https") || strings.EqualFold(kv[0], "http")) {
					raw = strings.TrimSpace(kv[1])
					break
				}
			}
		}
		if raw == "" {
			return ""
		}
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		return raw
	}
	return ""
}
