//go:build !windows

package syspriv

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// IsCurrentProcessAdmin returns true if the process runs as root (euid == 0).
func IsCurrentProcessAdmin() bool {
	return os.Geteuid() == 0
}

// RequestElevation prompts for macOS administrator privileges or guides the user cleanly without failing silently.
func RequestElevation(reason string, _ []string, _ func()) ElevationResult {
	if IsCurrentProcessAdmin() {
		return ElevationResult{
			OK:      true,
			IsAdmin: true,
			Message: "当前已具备系统管理员权限。",
		}
	}
	if runtime.GOOS == "darwin" {
		// On macOS, open System Settings -> Privacy & Security -> Accessibility so the user can grant desktop control if needed.
		_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility").Start()
		msg := "macOS 已为您打开「系统设置 → 隐私与安全性 → 辅助功能」，请勾选允许 QuantPulse 后重试。"
		if strings.TrimSpace(reason) != "" {
			msg = fmt.Sprintf("%s；已为您打开 macOS「系统设置 → 隐私与安全性」以便授权。", reason)
		}
		return ElevationResult{
			OK:             false,
			IsAdmin:        false,
			RequiresManual: true,
			Message:        msg,
		}
	}
	msg := "当前系统为 Linux 普通用户权限；如需写入系统保护目录，请使用 sudo 或将软件放在用户目录运行。"
	if strings.TrimSpace(reason) != "" {
		msg = fmt.Sprintf("%s（请使用 sudo 或在当前用户目录运行 QuantPulse）", reason)
	}
	return ElevationResult{
		OK:             false,
		IsAdmin:        false,
		RequiresManual: true,
		Message:        msg,
	}
}

// RunElevatedPowerShellFile is a no-op stub on non-Windows hosts.
func RunElevatedPowerShellFile(_ string) (bool, bool, error) {
	return false, false, fmt.Errorf("elevated PowerShell is Windows-only")
}
