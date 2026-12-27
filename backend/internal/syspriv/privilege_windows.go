//go:build windows

package syspriv

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	modAdvapi32Priv = syscall.NewLazyDLL("advapi32.dll")
	modKernel32Priv = syscall.NewLazyDLL("kernel32.dll")
	modShell32Priv  = syscall.NewLazyDLL("shell32.dll")

	procGetCurrentProcessPriv = modKernel32Priv.NewProc("GetCurrentProcess")
	procCloseHandlePriv       = modKernel32Priv.NewProc("CloseHandle")
	procOpenProcessTokenPriv  = modAdvapi32Priv.NewProc("OpenProcessToken")
	procGetTokenInfoPriv      = modAdvapi32Priv.NewProc("GetTokenInformation")
	procShellExecuteW         = modShell32Priv.NewProc("ShellExecuteW")
)

const (
	privTokenQuery          = 0x0008
	privTokenElevationClass = 20
	swShowNormal            = 1
	swHide                  = 0
	seErrAccessDenied       = 5
	errCancelled            = 1223
)

// IsCurrentProcessAdmin returns true if QuantPulse is currently running with an elevated Windows Administrator token.
func IsCurrentProcessAdmin() bool {
	if procGetCurrentProcessPriv.Find() != nil || procOpenProcessTokenPriv.Find() != nil || procGetTokenInfoPriv.Find() != nil {
		return false
	}
	hProc, _, _ := procGetCurrentProcessPriv.Call()
	if hProc == 0 {
		return false
	}
	var hToken uintptr
	r, _, _ := procOpenProcessTokenPriv.Call(hProc, uintptr(privTokenQuery), uintptr(unsafe.Pointer(&hToken)))
	if r == 0 || hToken == 0 {
		return false
	}
	defer procCloseHandlePriv.Call(hToken)

	var elev uint32
	var retLen uint32
	ok, _, _ := procGetTokenInfoPriv.Call(
		hToken,
		uintptr(privTokenElevationClass),
		uintptr(unsafe.Pointer(&elev)),
		uintptr(unsafe.Sizeof(elev)),
		uintptr(unsafe.Pointer(&retLen)),
	)
	return ok != 0 && elev != 0
}

// shellExecuteRunAs invokes the official Windows UAC prompt via ShellExecuteW("runas", ...).
// Returns (launched, userCancelled, err).
func shellExecuteRunAs(file, params, dir string, showCmd uintptr) (bool, bool, error) {
	if procShellExecuteW.Find() != nil {
		return false, false, fmt.Errorf("shell32.dll ShellExecuteW 不可用")
	}
	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return false, false, err
	}
	filePtr, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return false, false, err
	}
	var paramsPtr *uint16
	if strings.TrimSpace(params) != "" {
		paramsPtr, err = syscall.UTF16PtrFromString(params)
		if err != nil {
			return false, false, err
		}
	}
	var dirPtr *uint16
	if strings.TrimSpace(dir) != "" {
		dirPtr, err = syscall.UTF16PtrFromString(dir)
		if err != nil {
			return false, false, err
		}
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		showCmd,
	)
	if ret > 32 {
		return true, false, nil
	}
	if errno, ok := callErr.(syscall.Errno); ok && (errno == errCancelled || errno == seErrAccessDenied) {
		return false, true, nil
	}
	if ret == seErrAccessDenied {
		return false, true, nil
	}
	return false, false, fmt.Errorf("ShellExecuteW(runas) 返回码 %d (%v)", ret, callErr)
}

// RequestElevation asks the user via Windows native UAC ("runas") to relaunch QuantPulse as Administrator,
// passing --elevated-handoff so the new elevated instance seamlessly takes over the local port and closes the old window.
func RequestElevation(reason string, relaunchArgs []string, onApprovedExit func()) ElevationResult {
	if IsCurrentProcessAdmin() {
		return ElevationResult{
			OK:      true,
			IsAdmin: true,
			Message: "当前已经处于 Windows 管理员权限模式，无需重复申请。",
		}
	}
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return ElevationResult{
			OK:             false,
			RequiresManual: true,
			Message:        "无法定位当前程序路径，请右键点击 QuantPulse.exe 选择「以管理员身份运行」。",
		}
	}
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil && resolved != "" {
		exePath = resolved
	}

	args := make([]string, 0, len(relaunchArgs)+1)
	hasHandoff := false
	for _, a := range relaunchArgs {
		if a == "--elevated-handoff" || strings.HasPrefix(a, "--elevated-handoff=") {
			hasHandoff = true
		}
		args = append(args, a)
	}
	if !hasHandoff {
		args = append(args, "--elevated-handoff")
	}
	params := JoinWindowsArgs(args)

	launched, cancelled, serr := shellExecuteRunAs(exePath, params, filepath.Dir(exePath), swShowNormal)
	if launched {
		// Flush HTTP response to the UI first, then gracefully exit so the new elevated instance binds 127.0.0.1:18890 immediately.
		go func() {
			time.Sleep(450 * time.Millisecond)
			if onApprovedExit != nil {
				onApprovedExit()
			}
			os.Exit(0)
		}()
		return ElevationResult{
			OK:        true,
			IsAdmin:   false,
			Elevating: true,
			Message:   "✅ 已获得管理员授权！正在无缝重启并切换至管理员模式，请稍候 2 秒...",
		}
	}
	if cancelled {
		msg := "您取消了 Windows 管理员权限授权弹窗。"
		if strings.TrimSpace(reason) != "" {
			msg = fmt.Sprintf("您取消了管理员权限授权（%s）。您可以随时点击「申请管理员权限」重新弹出系统授权框。", reason)
		}
		return ElevationResult{
			OK:            false,
			IsAdmin:       false,
			UserCancelled: true,
			Message:       msg,
		}
	}
	return ElevationResult{
		OK:             false,
		IsAdmin:        false,
		RequiresManual: true,
		Message:        fmt.Sprintf("向系统申请管理员权限失败（%v），请关闭后右键点击 QuantPulse 选择「以管理员身份运行」。", serr),
	}
}

// RunElevatedPowerShellFile launches a PowerShell script via Windows native UAC ("runas"),
// used when OTA updating an app installed in a protected folder such as C:\Program Files\QuantPulse.
func RunElevatedPowerShellFile(scriptPath string) (launched bool, cancelled bool, err error) {
	params := JoinWindowsArgs([]string{
		"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-File", scriptPath,
	})
	return shellExecuteRunAs("powershell.exe", params, filepath.Dir(scriptPath), swHide)
}
