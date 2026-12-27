package syspriv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// PrivilegeStatus describes whether QuantPulse currently holds OS Administrator/root privileges
// and whether it can interactively request elevation from the user.
type PrivilegeStatus struct {
	OS         string `json:"os"`
	IsAdmin    bool   `json:"isAdmin"`
	CanElevate bool   `json:"canElevate"`
	Message    string `json:"message,omitempty"`
}

// ElevationResult reports the outcome of asking the operating system (Windows UAC / macOS) for admin privileges.
type ElevationResult struct {
	OK             bool   `json:"ok"`
	IsAdmin        bool   `json:"isAdmin"`
	Elevating      bool   `json:"elevating"`
	UserCancelled  bool   `json:"userCancelled,omitempty"`
	RequiresManual bool   `json:"requiresManual,omitempty"`
	Message        string `json:"message"`
}

// CurrentStatus returns the current process elevation status on Windows, macOS, or Linux.
func CurrentStatus() PrivilegeStatus {
	admin := IsCurrentProcessAdmin()
	canElev := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	msg := "当前为普通用户权限"
	if admin {
		if runtime.GOOS == "windows" {
			msg = "当前已以 Windows 管理员身份运行（支持接管所有管理员级券商客户端与系统目录热更新）"
		} else {
			msg = "当前已具备系统管理员权限"
		}
	} else if runtime.GOOS == "windows" {
		msg = "当前为普通用户权限（如券商客户端以管理员身份运行，将自动向您申请 Windows 管理员授权）"
	}
	return PrivilegeStatus{
		OS:         runtime.GOOS,
		IsAdmin:    admin,
		CanElevate: canElev,
		Message:    msg,
	}
}

// CanWriteDir verifies whether the current process has write permission in dir
// (e.g. detecting C:\Program Files\QuantPulse or /Applications write restrictions before OTA apply).
func CanWriteDir(dir string) bool {
	d := strings.TrimSpace(dir)
	if d == "" {
		return false
	}
	probe := filepath.Join(d, fmt.Sprintf(".qp-perm-probe-%d.tmp", os.Getpid()))
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return true
}

// FormatWindowsArg quotes a single argument safely for ShellExecuteW lpParameters.
func FormatWindowsArg(arg string) string {
	if arg == "" {
		return `""`
	}
	needsQuote := false
	for _, r := range arg {
		if r == ' ' || r == '\t' || r == '"' {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	bsCount := 0
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		if c == '\\' {
			bsCount++
			continue
		}
		if c == '"' {
			for j := 0; j < bsCount*2+1; j++ {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			bsCount = 0
			continue
		}
		for j := 0; j < bsCount; j++ {
			b.WriteByte('\\')
		}
		bsCount = 0
		b.WriteByte(c)
	}
	for j := 0; j < bsCount*2; j++ {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

// JoinWindowsArgs joins command-line arguments into a Windows-safe parameter string.
func JoinWindowsArgs(args []string) string {
	if len(args) == 0 {
		return ""
	}
	parts := make([]string, 0, len(args))
	for _, a := range args {
		parts = append(parts, FormatWindowsArg(a))
	}
	return strings.Join(parts, " ")
}
