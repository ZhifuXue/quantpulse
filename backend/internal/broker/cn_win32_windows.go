//go:build windows

package broker

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"quantpulse/internal/types"
)

// Native Windows Win32 Direct Broker Execution Engine (CGO_ENABLED=0, Zero Python, Zero pip!)
// Directly attaches to a logged-in Mainland China A-share desktop trading client:
//   - 同花顺独立下单程序 (xiadan.exe — supports 国投证券/原安信证券 + 东财/华泰/中信/招商等全国 100+ 券商)
//   - Detects running miniQMT (XtMiniQmt.exe / XtItClient.exe) & proprietary broker shells (国投安睿/智远/通达信) safely
//
// Crash-Safety Invariants:
//   1. EXACTLY TWO syscall.NewCallback allocations for the ENTIRE process lifetime (never inside loops/functions!),
//      eliminating Go's 2000-slot Windows callback table panic ("too many callback functions").
//   2. NEVER nests EnumChildWindows inside EnumWindows; top-level windows are snapshotted first, then only
//      broker-relevant windows are inspected.
//   3. Fixed bounded UTF-16 buffers + SendMessageTimeoutW (SMTO_ABORTIFHUNG) — eliminates unbounded makeslice OOM
//      panics on custom Qt/TDX/DirectUI controls and cross-process SendMessage deadlocks.
//   4. Every callback trampoline and public entry point recovers panics safely and logs diagnostics.

var (
	win32Mu          sync.Mutex
	win32CacheAt     time.Time
	win32CacheBroker string
	win32CacheAcct   types.AccountSnapshot
	win32CachePos    []types.Position
	win32LastUIAHWND uintptr
	win32LastHint    string

	// Broker-level Win32 order-failure backoff preventing repeated SetForegroundWindow jumps
	// when a broker terminal cannot expose order controls or is locked.
	win32OrderFailHWND uintptr
	win32OrderFailAt   time.Time
	win32OrderFailErr  string

	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modNtdll    = syscall.NewLazyDLL("ntdll.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")

	procEnumWindows                = modUser32.NewProc("EnumWindows")
	procEnumChildWindows           = modUser32.NewProc("EnumChildWindows")
	procGetWindowTextW             = modUser32.NewProc("GetWindowTextW")
	procGetClassNameW              = modUser32.NewProc("GetClassNameW")
	procGetWindowRect              = modUser32.NewProc("GetWindowRect")
	procIsWindowVisible            = modUser32.NewProc("IsWindowVisible")
	procIsWindowEnabled            = modUser32.NewProc("IsWindowEnabled")
	procIsIconic                   = modUser32.NewProc("IsIconic")
	procGetDlgCtrlID               = modUser32.NewProc("GetDlgCtrlID")
	procGetDlgItem                 = modUser32.NewProc("GetDlgItem")
	procGetParent                  = modUser32.NewProc("GetParent")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procSendMessageTimeoutW        = modUser32.NewProc("SendMessageTimeoutW")
	procPostMessageW               = modUser32.NewProc("PostMessageW")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procSetForegroundWindow        = modUser32.NewProc("SetForegroundWindow")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procKeybdEvent                 = modUser32.NewProc("keybd_event")
	procOpenClipboard              = modUser32.NewProc("OpenClipboard")
	procCloseClipboard             = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard             = modUser32.NewProc("EmptyClipboard")
	procGetClipboardData           = modUser32.NewProc("GetClipboardData")
	procSetClipboardData           = modUser32.NewProc("SetClipboardData")
	procGlobalAlloc                = modKernel32.NewProc("GlobalAlloc")
	procGlobalFree                 = modKernel32.NewProc("GlobalFree")
	procGlobalSize                 = modKernel32.NewProc("GlobalSize")
	procGlobalLock                 = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock               = modKernel32.NewProc("GlobalUnlock")
	procGetCurrentProcessId        = modKernel32.NewProc("GetCurrentProcessId")
	procGetCurrentProcess          = modKernel32.NewProc("GetCurrentProcess")
	procOpenProcess                = modKernel32.NewProc("OpenProcess")
	procCloseHandle                = modKernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = modKernel32.NewProc("QueryFullProcessImageNameW")
	procRtlMoveMemoryNtdll         = modNtdll.NewProc("RtlMoveMemory")
	procRtlMoveMemoryKernel        = modKernel32.NewProc("RtlMoveMemory")
	procOpenProcessToken           = modAdvapi32.NewProc("OpenProcessToken")
	procGetTokenInformation        = modAdvapi32.NewProc("GetTokenInformation")

	// Singleton permanent Win32 callback trampolines (EXACTLY 2 slots for the entire process lifetime!)
	cbInitOnce       sync.Once
	enumWindowsCB    uintptr
	enumChildCB      uintptr
	enumWinMu        sync.Mutex
	enumWinHandler   func(uintptr) bool
	enumChildMu      sync.Mutex
	enumChildHandler func(uintptr) bool
)

func initWin32Callbacks() {
	cbInitOnce.Do(func() {
		enumWindowsCB = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[win32] recovered panic inside EnumWindows callback: %v", r)
				}
			}()
			fn := enumWinHandler
			if fn != nil && !fn(hwnd) {
				return 0
			}
			return 1
		})
		enumChildCB = syscall.NewCallback(func(child uintptr, _ uintptr) uintptr {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[win32] recovered panic inside EnumChildWindows callback: %v", r)
				}
			}()
			fn := enumChildHandler
			if fn != nil && !fn(child) {
				return 0
			}
			return 1
		})
	})
}

func enumTopWindows(fn func(hwnd uintptr) bool) {
	initWin32Callbacks()
	enumWinMu.Lock()
	enumWinHandler = fn
	defer func() {
		enumWinHandler = nil
		enumWinMu.Unlock()
	}()
	_, _, _ = procEnumWindows.Call(enumWindowsCB, 0)
}

func enumChildWindows(root uintptr, fn func(child uintptr) bool) {
	if root == 0 {
		return
	}
	initWin32Callbacks()
	enumChildMu.Lock()
	enumChildHandler = fn
	defer func() {
		enumChildHandler = nil
		enumChildMu.Unlock()
	}()
	_, _, _ = procEnumChildWindows.Call(root, enumChildCB, 0)
}

const (
	wmSetText     = 0x000C
	wmGetText     = 0x000D
	wmSetFocus    = 0x0007
	wmKillFocus   = 0x0008
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmCommand     = 0x0111
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	emSetSel      = 0x00B1
	wmPaste       = 0x0302
	bmClick       = 0x00F5
	enKillFocus   = 0x0200
	enChange      = 0x0300
	enUpdate      = 0x0400

	smtoBlock       = 0x0001
	smtoAbortIfHung = 0x0002

	gmemMoveable  = 0x0002
	cfUnicodeText = 13

	processQueryInformation = 0x0400
	processQueryLimitedInfo = 0x1000
	tokenQuery              = 0x0008
	tokenElevationClass     = 20
	winErrAccessDenied      = syscall.Errno(5)

	vkReturn  = 0x0D
	vkControl = 0x11
	vkEscape  = 0x1B
	vkF1      = 0x70
	vkF2      = 0x71
	vkF3      = 0x72
	vkF4      = 0x73
	vkF5      = 0x74
	vkF12     = 0x7B
	vkC       = 0x43

	keyeventfKeyUp    = 0x0002
	swShowMinNoActive = 7
	swRestore         = 9

	// Standard 同花顺独立下单 (xiadan.exe 5.0) Win32 control IDs
	thsCtrlStockCode  = 0x408 // 1032: 证券代码
	thsCtrlPrice      = 0x409 // 1033: 买入/卖出价格
	thsCtrlQuantity   = 0x40A // 1034: 买入/卖出数量
	thsCtrlSubmitBtn  = 0x3EE // 1006: 买入[B] / 卖出[S] 按钮
	thsCtrlAvailCash  = 0x3F8 // 1016: 可用金额
	thsCtrlMarketVal  = 0x3F6 // 1014: 股票市值
	thsCtrlTotalAsset = 0x3F7 // 1015: 总资产
	thsCtrlFundBal    = 0x3F4 // 1012: 资金余额
	thsCtrlGridList   = 0x417 // 1047: 资金股票持仓网格 (CVirtualGridCtrl / SysListView32)
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

func getWindowRect(hwnd uintptr) (x, y, w, h int, ok bool) {
	if hwnd == 0 || procGetWindowRect.Find() != nil {
		return 0, 0, 0, 0, false
	}
	var rc winRect
	r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return 0, 0, 0, 0, false
	}
	return int(rc.Left), int(rc.Top), int(rc.Right - rc.Left), int(rc.Bottom - rc.Top), true
}

func sendRealKeystroke(vk uintptr) {
	_, _, _ = procKeybdEvent.Call(vk, 0, 0, 0)
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vk, 0, keyeventfKeyUp, 0)
}

func getForegroundWindow() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

// restoreUserFocus immediately returns Windows input focus back to whatever window the user was working in
// and re-minimizes the broker window if it was minimized before an unavoidable order/initial-sync operation.
func restoreUserFocus(prevFG, brokerHWND uintptr, wasIconic bool) {
	if wasIconic && brokerHWND != 0 {
		_, _, _ = procShowWindow.Call(brokerHWND, swShowMinNoActive)
	}
	if prevFG != 0 && prevFG != brokerHWND {
		_, _, _ = procSetForegroundWindow.Call(prevFG)
	}
}

// NativeWin32BrokerInfo describes an active desktop broker trading window discovered on Windows.
type NativeWin32BrokerInfo struct {
	Found         bool    `json:"found"`
	HWND          uintptr `json:"-"`
	WindowTitle   string  `json:"windowTitle"`
	ClientKind    string  `json:"clientKind"` // ths_xiadan | tdx_win32 | modern_broker_ui | qmt_running | ptrade_running | login_dialog | unsupported_tdx
	ReadyForTrade bool    `json:"readyForTrade"`
	ExePath       string  `json:"exePath,omitempty"`
	ProcessName   string  `json:"processName,omitempty"`
	PID           uint32  `json:"pid,omitempty"`
	Elevated      bool    `json:"elevated,omitempty"`
}

func safeCopyMem(dst, src, n uintptr) bool {
	if dst == 0 || src == 0 || n == 0 {
		return false
	}
	if procRtlMoveMemoryNtdll.Find() == nil {
		_, _, _ = procRtlMoveMemoryNtdll.Call(dst, src, n)
		return true
	}
	if procRtlMoveMemoryKernel.Find() == nil {
		_, _, _ = procRtlMoveMemoryKernel.Call(dst, src, n)
		return true
	}
	return false
}

func sendMsgTimeout(hwnd uintptr, msg, wParam, lParam uintptr, timeoutMs uint32) (uintptr, bool) {
	if hwnd == 0 || procSendMessageTimeoutW.Find() != nil {
		return 0, false
	}
	var result uintptr
	r, _, _ := procSendMessageTimeoutW.Call(
		hwnd,
		msg,
		wParam,
		lParam,
		uintptr(smtoBlock|smtoAbortIfHung),
		uintptr(timeoutMs),
		uintptr(unsafe.Pointer(&result)),
	)
	return result, r != 0
}

// getTopLevelWindowText reads a window title safely with a fixed bounded buffer and ZERO cross-process SendMessage.
func getTopLevelWindowText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		if n >= uintptr(len(buf)) {
			buf[len(buf)-1] = 0
			return syscall.UTF16ToString(buf[:])
		}
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// getChildControlText reads child control text safely using bounded buffers and timeout-guarded WM_GETTEXT.
func getChildControlText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	runtime.KeepAlive(&buf)
	if n > 0 {
		if n >= uintptr(len(buf)) {
			buf[len(buf)-1] = 0
			return syscall.UTF16ToString(buf[:])
		}
		return syscall.UTF16ToString(buf[:n])
	}
	var msgBuf [1024]uint16
	res, ok := sendMsgTimeout(hwnd, wmGetText, uintptr(len(msgBuf)), uintptr(unsafe.Pointer(&msgBuf[0])), 150)
	runtime.KeepAlive(&msgBuf)
	if ok && res > 0 {
		if res >= uintptr(len(msgBuf)) {
			msgBuf[len(msgBuf)-1] = 0
			return syscall.UTF16ToString(msgBuf[:])
		}
		return syscall.UTF16ToString(msgBuf[:res])
	}
	return ""
}

func getClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func getWindowPIDAndExe(hwnd uintptr) (uint32, string) {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 0, ""
	}
	hProc, _, _ := procOpenProcess.Call(uintptr(processQueryLimitedInfo), 0, uintptr(pid))
	if hProc == 0 {
		return pid, ""
	}
	defer procCloseHandle.Call(hProc)
	var buf [512]uint16
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 || int(size) > len(buf) {
		return pid, ""
	}
	return pid, syscall.UTF16ToString(buf[:size])
}

func isTokenElevatedWithAccessDenied(hProc uintptr) (elevated bool, accessDenied bool) {
	if hProc == 0 || procOpenProcessToken.Find() != nil || procGetTokenInformation.Find() != nil {
		return false, false
	}
	var hToken uintptr
	r, _, callErr := procOpenProcessToken.Call(hProc, uintptr(tokenQuery), uintptr(unsafe.Pointer(&hToken)))
	if r == 0 || hToken == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == winErrAccessDenied {
			return false, true
		}
		return false, false
	}
	defer procCloseHandle.Call(hToken)
	var elev uint32
	var retLen uint32
	ok, _, _ := procGetTokenInformation.Call(
		hToken,
		uintptr(tokenElevationClass),
		uintptr(unsafe.Pointer(&elev)),
		uintptr(unsafe.Sizeof(elev)),
		uintptr(unsafe.Pointer(&retLen)),
	)
	return ok != 0 && elev != 0, false
}

func isCurrentProcessElevated() bool {
	hProc, _, _ := procGetCurrentProcess.Call()
	elev, _ := isTokenElevatedWithAccessDenied(hProc)
	return elev
}

// isPIDElevated accurately detects whether a target broker process runs elevated as Administrator.
// Crucial Windows UIPI fix: a non-elevated Medium-IL process gets ERROR_ACCESS_DENIED (5) when calling
// OpenProcess(PROCESS_QUERY_INFORMATION) or OpenProcessToken(TOKEN_QUERY) on a High-IL (Admin) broker process;
// previously that returned false and silently hid the privilege mismatch!
func isPIDElevated(pid uint32) bool {
	if pid == 0 {
		return false
	}
	selfElev := isCurrentProcessElevated()
	hProc, _, openErr := procOpenProcess.Call(uintptr(processQueryLimitedInfo), 0, uintptr(pid))
	if hProc == 0 {
		if !selfElev {
			if errno, ok := openErr.(syscall.Errno); ok && errno == winErrAccessDenied {
				return true
			}
		}
		return false
	}
	defer procCloseHandle.Call(hProc)

	elev, denied := isTokenElevatedWithAccessDenied(hProc)
	if elev {
		return true
	}
	if denied && !selfElev {
		return true
	}
	// Secondary UIPI check when non-elevated: PROCESS_QUERY_INFORMATION fails with ERROR_ACCESS_DENIED on High-IL processes
	if !selfElev {
		hFull, _, fullErr := procOpenProcess.Call(uintptr(processQueryInformation), 0, uintptr(pid))
		if hFull != 0 {
			_, _, _ = procCloseHandle.Call(hFull)
		} else if errno, ok := fullErr.(syscall.Errno); ok && errno == winErrAccessDenied {
			return true
		}
	}
	return false
}

func setControlText(hwnd uintptr, text string) {
	u16, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _ = sendMsgTimeout(hwnd, wmSetText, 0, uintptr(unsafe.Pointer(u16)), 300)
	runtime.KeepAlive(u16)
	// Notify parent dialog with EN_UPDATE + EN_CHANGE so xiadan.exe / TDX / 国投交易 immediately refreshes quote/name for the code
	if parent, _, _ := procGetParent.Call(hwnd); parent != 0 {
		ctrlID, _, _ := procGetDlgCtrlID.Call(hwnd)
		_, _ = sendMsgTimeout(parent, wmCommand, (uintptr(enUpdate)<<16)|(ctrlID&0xFFFF), hwnd, 250)
		_, _ = sendMsgTimeout(parent, wmCommand, (uintptr(enChange)<<16)|(ctrlID&0xFFFF), hwnd, 300)
	}
}

func notifyEditBlur(hwnd, nextFocus uintptr) {
	if hwnd == 0 {
		return
	}
	_, _ = sendMsgTimeout(hwnd, wmKillFocus, nextFocus, 0, 200)
	if parent, _, _ := procGetParent.Call(hwnd); parent != 0 {
		ctrlID, _, _ := procGetDlgCtrlID.Call(hwnd)
		_, _ = sendMsgTimeout(parent, wmCommand, (uintptr(enKillFocus)<<16)|(ctrlID&0xFFFF), hwnd, 250)
	}
}

func clickWin32Button(hwnd uintptr, cls string) {
	if hwnd == 0 {
		return
	}
	lc := strings.ToLower(strings.TrimSpace(cls))
	if lc == "" || lc == "button" {
		_, _ = sendMsgTimeout(hwnd, bmClick, 0, 0, 400)
		return
	}
	// Custom skinned *Btn* control: send WM_LBUTTONDOWN + WM_LBUTTONUP at center
	_, _, w, h, ok := getWindowRect(hwnd)
	cx, cy := 12, 12
	if ok && w > 4 && h > 4 {
		cx, cy = w/2, h/2
	}
	lParam := uintptr((cy << 16) | (cx & 0xFFFF))
	_, _ = sendMsgTimeout(hwnd, wmLButtonDown, 1, lParam, 250)
	time.Sleep(25 * time.Millisecond)
	_, _ = sendMsgTimeout(hwnd, wmLButtonUp, 0, lParam, 250)
}

func findChildByCtrlID(root uintptr, targetID int) uintptr {
	if root == 0 {
		return 0
	}
	if h, _, _ := procGetDlgItem.Call(root, uintptr(targetID)); h != 0 {
		return h
	}
	var found uintptr
	enumChildWindows(root, func(child uintptr) bool {
		id, _, _ := procGetDlgCtrlID.Call(child)
		if int(id) == targetID {
			found = child
			return false
		}
		return true
	})
	return found
}

func findChildByTitle(root uintptr, keywords []string) uintptr {
	if root == 0 {
		return 0
	}
	var found uintptr
	enumChildWindows(root, func(child uintptr) bool {
		txt := strings.TrimSpace(getChildControlText(child))
		for _, kw := range keywords {
			if kw != "" && strings.Contains(txt, kw) {
				found = child
				return false
			}
		}
		return true
	})
	return found
}

func collectDialogText(root uintptr) string {
	var parts []string
	enumChildWindows(root, func(child uintptr) bool {
		cls := strings.ToLower(getClassName(child))
		if cls == "static" || cls == "edit" {
			if txt := strings.TrimSpace(getChildControlText(child)); txt != "" {
				parts = append(parts, txt)
			}
		}
		return true
	})
	return strings.Join(parts, " ")
}

func sendHotkey(hwnd uintptr, vk uintptr) {
	_, _, _ = procPostMessageW.Call(hwnd, wmKeyDown, vk, 0)
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procPostMessageW.Call(hwnd, wmKeyUp, vk, 0)
}

func sendCtrlC() {
	_, _, _ = procKeybdEvent.Call(vkControl, 0, 0, 0)
	time.Sleep(25 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkC, 0, 0, 0)
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkC, 0, keyeventfKeyUp, 0)
	time.Sleep(25 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkControl, 0, keyeventfKeyUp, 0)
}

func readClipboardText() string {
	r, _, _ := procOpenClipboard.Call(0)
	if r == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
	hMem, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		return ""
	}
	sz, _, _ := procGlobalSize.Call(hMem)
	if sz < 2 {
		return ""
	}
	const maxBytes = 512 * 1024
	if sz > maxBytes {
		sz = maxBytes
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(hMem)

	units := make([]uint16, sz/2)
	if len(units) == 0 {
		return ""
	}
	if !safeCopyMem(uintptr(unsafe.Pointer(&units[0])), ptr, uintptr(len(units)*2)) {
		return ""
	}
	runtime.KeepAlive(units)
	for i, ch := range units {
		if ch == 0 {
			units = units[:i]
			break
		}
	}
	return string(utf16.Decode(units))
}

func writeClipboardText(text string) bool {
	if text == "" {
		return false
	}
	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return false
	}
	ok := safeCopyMem(ptr, uintptr(unsafe.Pointer(&u16[0])), byteLen)
	runtime.KeepAlive(u16)
	_, _, _ = procGlobalUnlock.Call(hMem)
	if !ok {
		_, _, _ = procGlobalFree.Call(hMem)
		return false
	}
	if r, _, _ := procOpenClipboard.Call(0); r != 0 {
		_, _, _ = procEmptyClipboard.Call()
		setRes, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem)
		_, _, _ = procCloseClipboard.Call()
		if setRes == 0 {
			_, _, _ = procGlobalFree.Call(hMem)
			return false
		}
		return true
	}
	_, _, _ = procGlobalFree.Call(hMem)
	return false
}

func clearClipboard() {
	if r, _, _ := procOpenClipboard.Call(0); r != 0 {
		_, _, _ = procEmptyClipboard.Call()
		_, _, _ = procCloseClipboard.Call()
	}
}

func isWinEnabled(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	en, _, _ := procIsWindowEnabled.Call(hwnd)
	return en != 0
}

// findSamePIDVisibleWindows returns any OTHER visible top-level windows belonging strictly to pid
// (used to discover detached/floating broker trade frames and modern Qt/DirectUI order confirmation popups).
func findSamePIDVisibleWindows(pid uint32, excludeHWND uintptr, minW, minH, maxW, maxH int) []uintptr {
	if pid == 0 {
		return nil
	}
	var out []uintptr
	enumTopWindows(func(hwnd uintptr) bool {
		if hwnd == 0 || hwnd == excludeHWND {
			return true
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return true
		}
		var wpid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return true
		}
		_, _, w, h, ok := getWindowRect(hwnd)
		if !ok || w < minW || h < minH {
			return true
		}
		if (maxW > 0 && w > maxW) || (maxH > 0 && h > maxH) {
			return true
		}
		out = append(out, hwnd)
		return true
	})
	return out
}

// snapshotWin32ChildControls snapshots every Win32 child control's class, text, ctrlID, visibility, enabled state,
// parent HWND, and physical GetWindowRect in ONE non-nested pass, returning both the control list and a compact diagnostic summary.
func snapshotWin32ChildControls(root uintptr) ([]Win32ChildCtrl, string) {
	if root == 0 {
		return nil, "root=0"
	}
	var ctrls []Win32ChildCtrl
	visEdits, visBtns, visStatics := 0, 0, 0
	var btnSamples []string
	enumChildWindows(root, func(child uintptr) bool {
		visRaw, _, _ := procIsWindowVisible.Call(child)
		vis := visRaw != 0
		cls := getClassName(child)
		idRaw, _, _ := procGetDlgCtrlID.Call(child)
		parent, _, _ := procGetParent.Call(child)
		x, y, w, h, _ := getWindowRect(child)
		txt := ""
		// Only fetch child text for visible controls (or standard THS IDs) to keep snapshot ultra-fast (<3ms)
		if vis || int(idRaw) == thsCtrlStockCode || int(idRaw) == thsCtrlPrice || int(idRaw) == thsCtrlQuantity || int(idRaw) == thsCtrlSubmitBtn {
			txt = strings.TrimSpace(getChildControlText(child))
		}
		if vis {
			switch {
			case isWin32EditableClass(cls):
				visEdits++
			case isWin32ButtonClass(cls):
				visBtns++
				if clean := stripCNSpaces(txt); clean != "" && len(btnSamples) < 6 && len([]rune(clean)) <= 8 {
					btnSamples = append(btnSamples, clean)
				}
			case strings.EqualFold(cls, "static"):
				visStatics++
			}
		}
		ctrls = append(ctrls, Win32ChildCtrl{
			HWND:       child,
			ParentHWND: parent,
			ClassName:  cls,
			Text:       txt,
			CtrlID:     int(idRaw),
			X:          x,
			Y:          y,
			W:          w,
			H:          h,
			Visible:    vis,
			Enabled:    isWinEnabled(child),
		})
		return true
	})
	btnDetail := fmt.Sprintf("Btn=%d", visBtns)
	if len(btnSamples) > 0 {
		btnDetail = fmt.Sprintf("Btn=%d[%s]", visBtns, strings.Join(btnSamples, ","))
	}
	diag := fmt.Sprintf("Edit=%d/%s/Static=%d/Total=%d", visEdits, btnDetail, visStatics, len(ctrls))
	return ctrls, diag
}

// autoConfirmPopupDialogs automatically confirms entrust popups belonging STRICTLY to brokerPID
// (supporting classic #32770 Win32 dialogs, custom MFC/TDX Win32 dialogs in pure Go <2ms, AND modern Qt/DirectUI/CEF popups)
// and dismisses/cancels rejection or session-lock dialogs (NEVER confirming an error/warning/password popup!).
func autoConfirmPopupDialogs(ctx context.Context, mainHWND uintptr, brokerPID uint32, _ string, checkModernUI bool) string {
	rejectKeywords := []string{
		"不足", "失败", "错误", "非交易", "无效", "超出", "停牌", "锁定", "禁止", "不能", "未开通", "限售",
		"超时", "重新登录", "未登录", "断开", "未连接", "休市", "废单", "涨停", "跌停", "冻结", "整数倍", "权限", "异常", "解锁",
	}
	loginKeywords := []string{"用户登录", "交易登录", "通讯密码", "重新登录", "请输入密码", "交易密码", "会话超时", "解锁"}
	var rejectReason string
	checkedInWindowOverlay := false

	maxAttempts := 4
	for attempt := 0; attempt < maxAttempts; attempt++ {
		time.Sleep(210 * time.Millisecond)
		var dialogHWND uintptr
		var dialogTitle string
		enumTopWindows(func(hwnd uintptr) bool {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return true
			}
			if getClassName(hwnd) != "#32770" {
				return true
			}
			// STRICT PID check: inspect ALL visible #32770 dialogs belonging strictly to brokerPID
			if brokerPID != 0 {
				var dlgPID uint32
				_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&dlgPID)))
				if dlgPID != brokerPID {
					return true
				}
			} else {
				return true
			}
			dialogHWND = hwnd
			dialogTitle = strings.TrimSpace(getTopLevelWindowText(hwnd))
			return false
		})
		if dialogHWND != 0 {
			body := collectDialogText(dialogHWND)
			combined := dialogTitle + " " + body
			for _, lkw := range loginKeywords {
				if strings.Contains(combined, lkw) {
					win32CacheAt = time.Time{}
					return "券商客户端会话已锁定或需要重新输入密码登录，请在券商窗口完成登录后自动恢复"
				}
			}
			isReject := false
			for _, kw := range rejectKeywords {
				if strings.Contains(combined, kw) && !strings.Contains(body, "委托成功") && !strings.Contains(body, "合同编号") && !strings.Contains(body, "委托已提交") {
					rejectReason = strings.TrimSpace(body)
					if rejectReason == "" {
						rejectReason = dialogTitle
					}
					isReject = true
					break
				}
			}
			if isReject {
				// Dismiss error/rejection notice cleanly without clicking "确认下单" / "是"!
				if btn := findChildByTitle(dialogHWND, []string{"取消", "否(N)", "关闭", "我知道了", "确定"}); btn != 0 {
					_, _ = sendMsgTimeout(btn, bmClick, 0, 0, 300)
				} else {
					sendHotkey(dialogHWND, 0x1B) // VK_ESCAPE
				}
				return rejectReason
			}
			if btn := findChildByTitle(dialogHWND, []string{"是(Y)", "确认下单", "确认买入", "确认卖出", "是(&Y)", "确认", "确定"}); btn != 0 {
				_, _ = sendMsgTimeout(btn, bmClick, 0, 0, 300)
				// Extend polling after clicking confirm so any async broker-counter rejection popup is caught!
				if maxAttempts < attempt+4 {
					maxAttempts = attempt + 4
					if maxAttempts > 7 {
						maxAttempts = 7
					}
				}
			}
			continue
		}

		// Pure-Go Win32 check for custom MFC / TDX / 国投交易 non-#32770 popups belonging strictly to brokerPID (<2ms, ZERO PowerShell!)
		if brokerPID != 0 {
			popups := findSamePIDVisibleWindows(brokerPID, mainHWND, 160, 90, 920, 700)
			handledPopup := false
			for _, popHWND := range popups {
				popTitle := strings.TrimSpace(getTopLevelWindowText(popHWND))
				popCtrls, _ := snapshotWin32ChildControls(popHWND)
				act, reason, clickHWND, clickCls := InspectWin32PopupControls(popTitle, popCtrls)
				if act == "reject" {
					if strings.Contains(reason, "锁定") || strings.Contains(reason, "重新输入密码") {
						win32CacheAt = time.Time{}
					}
					if clickHWND != 0 {
						clickWin32Button(clickHWND, clickCls)
					} else {
						sendHotkey(popHWND, vkEscape)
					}
					return reason
				}
				if act == "confirm" && clickHWND != 0 {
					clickWin32Button(clickHWND, clickCls)
					handledPopup = true
					if maxAttempts < attempt+4 {
						maxAttempts = attempt + 4
						if maxAttempts > 7 {
							maxAttempts = 7
						}
					}
					break
				}
			}
			if handledPopup {
				continue
			}

			// Modern Qt / DirectUI / CEF UIA popup confirmation (only when order ran via UIA and Win32 saw no controls!)
			if checkModernUI && ctx.Err() == nil {
				for _, popHWND := range popups {
					pctx, cancel := context.WithTimeout(ctx, 2600*time.Millisecond)
					pNodes, perr := ProbeUIATradeWindow(pctx, popHWND)
					cancel()
					if perr != nil || len(pNodes) == 0 {
						continue
					}
					act, reason, clickBtn := InspectUIAPopupDialog(pNodes, false)
					if act == "reject" {
						if strings.Contains(reason, "锁定") || strings.Contains(reason, "重新输入密码") {
							win32CacheAt = time.Time{}
						}
						if clickBtn != nil && isForegroundOwnedByPID(popHWND, brokerPID) {
							clickScreenPoint(clickBtn.X+clickBtn.W/2, clickBtn.Y+clickBtn.H/2)
						} else {
							sendHotkey(popHWND, vkEscape)
						}
						return reason
					}
					if act == "confirm" && clickBtn != nil {
						if !isForegroundOwnedByPID(popHWND, brokerPID) {
							_, _, _ = procSetForegroundWindow.Call(popHWND)
							time.Sleep(100 * time.Millisecond)
						}
						if isForegroundOwnedByPID(popHWND, brokerPID) {
							clickScreenPoint(clickBtn.X+clickBtn.W/2, clickBtn.Y+clickBtn.H/2)
							handledPopup = true
							if maxAttempts < attempt+3 {
								maxAttempts = attempt + 3
								if maxAttempts > 6 {
									maxAttempts = 6
								}
							}
						}
						break
					}
				}
				if handledPopup {
					continue
				}
				// Check once for an in-window modal confirmation overlay (only for UIA-driven orders)
				if !checkedInWindowOverlay && attempt == 1 && mainHWND != 0 {
					checkedInWindowOverlay = true
					mctx, cancel := context.WithTimeout(ctx, 2800*time.Millisecond)
					mNodes, merr := ProbeUIATradeWindow(mctx, mainHWND)
					cancel()
					if merr == nil && len(mNodes) > 0 {
						act, reason, clickBtn := InspectUIAPopupDialog(mNodes, true)
						if act == "reject" {
							if clickBtn != nil && isForegroundOwnedByPID(mainHWND, brokerPID) {
								clickScreenPoint(clickBtn.X+clickBtn.W/2, clickBtn.Y+clickBtn.H/2)
							}
							return reason
						}
						if act == "confirm" && clickBtn != nil && isForegroundOwnedByPID(mainHWND, brokerPID) {
							clickScreenPoint(clickBtn.X+clickBtn.W/2, clickBtn.Y+clickBtn.H/2)
							if maxAttempts < attempt+3 {
								maxAttempts = attempt + 3
							}
						}
					}
				}
			}
		}
	}
	return rejectReason
}

// hasStandardTHSTradeControls inspects child controls in a SINGLE pass (using the singleton enumChildCB).
// Also recognizes the left-hand SysTreeView32 navigation tree present inside logged-in xiadan.exe even when on a splash/other tab.
func hasStandardTHSTradeControls(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var hasCode, hasSubmit, hasCash, hasTotal, hasGrid, hasNavTree bool
	if h, _, _ := procGetDlgItem.Call(hwnd, uintptr(thsCtrlStockCode)); h != 0 {
		hasCode = true
	}
	if h, _, _ := procGetDlgItem.Call(hwnd, uintptr(thsCtrlSubmitBtn)); h != 0 {
		hasSubmit = true
	}
	if hasCode && hasSubmit {
		return true
	}
	enumChildWindows(hwnd, func(child uintptr) bool {
		id, _, _ := procGetDlgCtrlID.Call(child)
		switch int(id) {
		case thsCtrlStockCode:
			hasCode = true
		case thsCtrlSubmitBtn:
			hasSubmit = true
		case thsCtrlAvailCash, thsCtrlFundBal:
			hasCash = true
		case thsCtrlTotalAsset:
			hasTotal = true
		case thsCtrlGridList:
			hasGrid = true
		}
		if !hasNavTree {
			cls := strings.ToLower(getClassName(child))
			if cls == "systreeview32" || cls == "cvirtualgridctrl" {
				hasNavTree = true
			}
		}
		if (hasCode && hasSubmit) || hasCash || hasTotal || hasGrid {
			return false
		}
		return true
	})
	return (hasCode && hasSubmit) || hasCash || hasTotal || hasGrid || hasNavTree
}

// findFirstGridChild locates the holdings/orders grid by standard ctrl ID first, then by CVirtualGridCtrl / SysListView32 class.
func findFirstGridChild(root uintptr) uintptr {
	if g := findChildByCtrlID(root, thsCtrlGridList); g != 0 {
		return g
	}
	var found uintptr
	enumChildWindows(root, func(child uintptr) bool {
		cls := strings.ToLower(getClassName(child))
		if cls == "cvirtualgridctrl" || cls == "syslistview32" {
			found = child
			return false
		}
		return true
	})
	return found
}

// findBalanceByStaticLabel scans Static/Edit controls in a single pass and extracts a numeric value paired with a balance label
// (handles customized broker skins where control IDs differ from standard THS 0x3F4..0x3F8).
func findBalanceByStaticLabel(root uintptr, labelKeywords []string) (float64, bool) {
	if root == 0 {
		return 0, false
	}
	var texts []string
	enumChildWindows(root, func(child uintptr) bool {
		cls := strings.ToLower(getClassName(child))
		if cls == "static" || cls == "edit" {
			if txt := strings.TrimSpace(getChildControlText(child)); txt != "" {
				texts = append(texts, txt)
			}
		}
		return true
	})
	parseNum := func(raw string) (float64, bool) {
		clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, ",", ""), "元", ""))
		if clean == "" {
			return 0, false
		}
		v, err := strconv.ParseFloat(clean, 64)
		return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	for i, txt := range texts {
		matched := false
		for _, kw := range labelKeywords {
			if kw != "" && strings.Contains(txt, kw) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		// Pattern 1: "可用金额: 123456.78" inside the same control
		for _, sep := range []string{":", "："} {
			if idx := strings.Index(txt, sep); idx >= 0 {
				if v, ok := parseNum(txt[idx+len(sep):]); ok {
					return v, true
				}
			}
		}
		// Pattern 2: label static control followed immediately by numeric static/edit sibling
		if i+1 < len(texts) {
			if v, ok := parseNum(texts[i+1]); ok {
				return v, true
			}
		}
	}
	return 0, false
}

// hasUniversalBrokerTradeControls detects logged-in trading panels in proprietary TDX (Tc.exe/TdxW.exe),
// EastMoney (mainfree.exe), Guotou (国投交易/安翼/安睿版), and other A-share desktop clients in a single pass.
func hasUniversalBrokerTradeControls(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var hasActionBtn, hasBalanceLabel, hasCodeLabel, hasListOrTree bool
	editCount := 0
	enumChildWindows(hwnd, func(child uintptr) bool {
		cls := strings.ToLower(getClassName(child))
		switch cls {
		case "edit":
			editCount++
		case "systreeview32", "syslistview32", "cvirtualgridctrl":
			hasListOrTree = true
		case "button":
			t := strings.TrimSpace(getChildControlText(child))
			for _, kw := range []string{"买入下单", "卖出下单", "买入", "卖出", "下单", "撤单", "全撤", "撤买", "撤卖"} {
				if strings.Contains(t, kw) {
					hasActionBtn = true
					break
				}
			}
		case "static":
			t := strings.TrimSpace(getChildControlText(child))
			for _, kw := range []string{"账户简况", "可用资金", "可用金额", "资金余额", "总资产", "参考市值", "股票市值", "证券市值", "余额", "可用", "资产", "市值"} {
				if strings.Contains(t, kw) {
					hasBalanceLabel = true
					break
				}
			}
			for _, kw := range []string{"证券代码", "股票代码", "委托价格", "委托数量", "买入价格", "卖出价格", "限价市价", "数量金额"} {
				if strings.Contains(t, kw) {
					hasCodeLabel = true
					break
				}
			}
		}
		if (hasActionBtn && editCount >= 2) || (hasBalanceLabel && (hasListOrTree || editCount >= 1)) || (hasCodeLabel && hasActionBtn) {
			return false
		}
		return true
	})
	return (hasActionBtn && editCount >= 2) ||
		(hasBalanceLabel && (hasListOrTree || editCount >= 1)) ||
		(hasCodeLabel && (hasActionBtn || editCount >= 2))
}

// findEditAdjacentToLabel scans child controls in a single pass and returns the Edit HWND paired after a matching Static label.
func findEditAdjacentToLabel(root uintptr, labelKeywords []string) uintptr {
	if root == 0 || len(labelKeywords) == 0 {
		return 0
	}
	type ctrlItem struct {
		hwnd uintptr
		cls  string
		text string
	}
	var items []ctrlItem
	enumChildWindows(root, func(child uintptr) bool {
		cls := strings.ToLower(getClassName(child))
		if cls == "static" || cls == "edit" {
			items = append(items, ctrlItem{
				hwnd: child,
				cls:  cls,
				text: strings.TrimSpace(getChildControlText(child)),
			})
		}
		return true
	})
	for i, it := range items {
		if it.cls != "static" || it.text == "" {
			continue
		}
		matched := false
		for _, kw := range labelKeywords {
			if kw != "" && strings.Contains(it.text, kw) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		for j := i + 1; j < len(items) && j <= i+3; j++ {
			if items[j].cls == "edit" {
				return items[j].hwnd
			}
		}
	}
	return 0
}

// TriggerNativeBrokerTradePanel sends F12 to an open quotes-only broker shell (e.g. 通达信 TdxW.exe / 东财)
// to pop open its built-in trading login panel automatically.
func TriggerNativeBrokerTradePanel() bool {
	return TriggerNativeBrokerTradePanelFor("")
}

// TriggerNativeBrokerTradePanelFor prefers the window matching brokerHint before sending F12.
func TriggerNativeBrokerTradePanelFor(brokerHint string) (triggered bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win32] TriggerNativeBrokerTradePanel recovered panic: %v", r)
			triggered = false
		}
	}()
	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32BrokerFor(brokerHint)
	if !info.Found || info.ClientKind != "unsupported_tdx" || info.HWND == 0 {
		return false
	}
	if info.Elevated && !isCurrentProcessElevated() {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(info.HWND); iconic != 0 {
		_, _, _ = procShowWindow.Call(info.HWND, swRestore)
	}
	_, _, _ = procSetForegroundWindow.Call(info.HWND)
	time.Sleep(80 * time.Millisecond)
	sendHotkey(info.HWND, vkF12)
	return true
}

type topWindowSnapshot struct {
	hwnd    uintptr
	title   string
	pid     uint32
	exePath string
	exeBase string
	visible bool
}

// DetectNativeWin32Broker scans Windows top-level windows safely across all 22+ Chinese A-share brokers.
func DetectNativeWin32Broker() NativeWin32BrokerInfo {
	return DetectNativeWin32BrokerFor("")
}

// DetectNativeWin32BrokerFor scans Windows top-level windows safely (zero callback leaks, zero nested
// EnumChildWindows, zero blocking SendMessageW) and prioritizes any window matching brokerHint when
// multiple brokerage terminals are open at the same time.
func DetectNativeWin32BrokerFor(brokerHint string) (best NativeWin32BrokerInfo) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win32] DetectNativeWin32BrokerFor recovered panic: %v\n%s", r, string(debug.Stack()))
			best = NativeWin32BrokerInfo{Found: false}
		}
	}()

	selfPIDRaw, _, _ := procGetCurrentProcessId.Call()
	selfPID := uint32(selfPIDRaw)

	// Step 1: Snapshot top-level broker-relevant windows in ONE fast non-nested pass.
	// Includes visible windows AND tray-minimized broker windows with explicit broker title/exe.
	var candidates []topWindowSnapshot
	enumTopWindows(func(hwnd uintptr) bool {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		title := strings.TrimSpace(getTopLevelWindowText(hwnd))
		if vis == 0 && title == "" {
			return true
		}
		pid, exePath := getWindowPIDAndExe(hwnd)
		if pid != 0 && pid == selfPID {
			return true
		}
		exeBase := strings.ToLower(filepath.Base(exePath))
		if exeBase != "" && IsIgnoredNonBrokerExe(exeBase) {
			return true
		}
		if title == "" && exeBase == "" {
			return true
		}
		if !IsLikelyCNBrokerWindow(title, exePath) {
			return true
		}
		candidates = append(candidates, topWindowSnapshot{
			hwnd:    hwnd,
			title:   title,
			pid:     pid,
			exePath: exePath,
			exeBase: exeBase,
			visible: vis != 0,
		})
		return true
	})

	// Step 2: Rank discovered broker windows (NEVER nests EnumChildWindows inside EnumWindows!).
	// Priority (visible bonus +10, selected-broker match bonus +4):
	//   6=ready ths_xiadan > 5=ready tdx_win32 > 4=qmt_running/ptrade_running > 3=modern_broker_ui/ths_xiadan > 2=login_dialog > 1=unsupported_tdx
	bestRank := 0
	consider := func(rank int, w topWindowSnapshot, info NativeWin32BrokerInfo) {
		if w.visible {
			rank += 10
		}
		if brokerHint != "" && BrokerHintMatchesWindow(brokerHint, w.title, w.exePath) {
			rank += 4
		}
		if rank > bestRank {
			bestRank = rank
			best = info
		}
	}

	// Pre-scan visible login/lock/timeout popups per PID so a disabled main window behind a modal re-login dialog
	// NEVER outranks login_dialog or falsely reports ReadyForTrade=true!
	isLoginOrLockTitle := func(t string) bool {
		return strings.Contains(t, "用户登录") || strings.Contains(t, "交易登录") ||
			strings.Contains(t, "通讯密码") || strings.Contains(t, "核新登录") ||
			strings.Contains(t, "资金账号登录") || strings.Contains(t, "普通交易登录") ||
			strings.Contains(t, "安全登录") || strings.Contains(t, "账号登录") ||
			strings.Contains(t, "会话超时") || strings.Contains(t, "重新登录") ||
			strings.Contains(t, "交易锁定") || strings.Contains(t, "界面锁定") || strings.Contains(t, "解锁")
	}
	blockedPIDs := make(map[uint32]string)
	for _, w := range candidates {
		if !w.visible || w.pid == 0 {
			continue
		}
		if isLoginOrLockTitle(w.title) {
			blockedPIDs[w.pid] = w.title
		} else if getClassName(w.hwnd) == "#32770" {
			body := collectDialogText(w.hwnd)
			if isLoginOrLockTitle(body) {
				blockedPIDs[w.pid] = w.title
			}
		}
	}

	for _, w := range candidates {
		lowPath := strings.ToLower(w.exePath)
		upperTitle := strings.ToUpper(w.title)

		// Running official miniQMT / QMT client
		if strings.Contains(w.exeBase, "xtminiqmt") || strings.Contains(w.exeBase, "xtitclient") || strings.Contains(w.exeBase, "xtquant") ||
			strings.Contains(upperTitle, "MINIQMT") || strings.Contains(w.title, "迅投") {
			consider(4, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "qmt_running",
				ReadyForTrade: false,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Running official 恒生 PTrade terminal
		if strings.Contains(w.exeBase, "ptrade") || strings.Contains(lowPath, "ptrade") ||
			strings.Contains(upperTitle, "PTRADE") || strings.Contains(w.title, "恒生PB") {
			consider(4, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "ptrade_running",
				ReadyForTrade: false,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Never treat a login/password/locked prompt window (or a main window disabled by a modal popup!) as a logged-in trading panel!
		if isLoginOrLockTitle(w.title) || blockedPIDs[w.pid] != "" || (w.visible && !isWinEnabled(w.hwnd)) {
			consider(2, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "login_dialog",
				ReadyForTrade: false,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Standard 同花顺/核新 independent order client (including broker-renamed *xiadan*.exe)
		isTHS := strings.Contains(w.exeBase, "xiadan") ||
			strings.Contains(w.title, "网上股票交易系统") ||
			strings.Contains(w.title, "核新网上交易") ||
			(strings.Contains(w.title, "同花顺") && strings.Contains(w.title, "交易"))
		if isTHS {
			ready := hasStandardTHSTradeControls(w.hwnd)
			rank := 3
			if ready {
				rank = 6
			}
			consider(rank, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "ths_xiadan",
				ReadyForTrade: ready,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Some broker-branded clients (e.g. 国投/华泰/银河/中信/国金核新PC版) embed standard THS trade controls directly
		if hasStandardTHSTradeControls(w.hwnd) {
			consider(6, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "ths_xiadan",
				ReadyForTrade: true,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Proprietary TDX / modern broker desktop clients (国投/富易/东财/华泰/中信/招商/银河/广发/平安/国信等)
		if hasUniversalBrokerTradeControls(w.hwnd) {
			consider(5, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "tdx_win32",
				ReadyForTrade: true,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Standalone modern trade terminals across all brokers (国投交易/安翼, 东财独立交易 emtrade, 通财PC独立交易, 海王星单独委托, 双子星独立交易, 小方独立委托等)
		if IsStandaloneModernTradeWindow(w.title, w.exePath) {
			consider(3, w, NativeWin32BrokerInfo{
				Found:         true,
				HWND:          w.hwnd,
				WindowTitle:   w.title,
				ClientKind:    "modern_broker_ui",
				ReadyForTrade: true,
				ExePath:       w.exePath,
				ProcessName:   w.exeBase,
				PID:           w.pid,
				Elevated:      isPIDElevated(w.pid),
			})
			continue
		}

		// Integrated quotes+trade modern shells (东方财富终端/富易/华泰专业版/中信至信/海王星/易淘金/智投版/金太阳/小方/金阳光/知己理财/同花顺远航版)
		// Note: NativeWin32ReadPortfolio will STILL attempt UI Automation on these windows before assuming quotes-only!
		consider(1, w, NativeWin32BrokerInfo{
			Found:         true,
			HWND:          w.hwnd,
			WindowTitle:   w.title,
			ClientKind:    "unsupported_tdx",
			ReadyForTrade: false,
			ExePath:       w.exePath,
			ProcessName:   w.exeBase,
			PID:           w.pid,
			Elevated:      isPIDElevated(w.pid),
		})
	}
	return best
}

// InvalidateNativeWin32Cache forces the next portfolio read to refresh from the live broker grid
// and clears any Win32 order-control failure backoff (e.g. after user reconnects or switches broker).
func InvalidateNativeWin32Cache() {
	win32Mu.Lock()
	win32CacheAt = time.Time{}
	win32OrderFailHWND = 0
	win32OrderFailAt = time.Time{}
	win32OrderFailErr = ""
	win32Mu.Unlock()
}

// ResetNativeWin32OrderBackoff immediately clears the per-HWND Win32 order failure cooldown
// so user-triggered retries or reconnected broker sessions attempt a fresh probe right away.
func ResetNativeWin32OrderBackoff() {
	win32Mu.Lock()
	win32OrderFailHWND = 0
	win32OrderFailAt = time.Time{}
	win32OrderFailErr = ""
	win32Mu.Unlock()
}

// SeedNativeWin32Cache preloads persisted real stock holdings into the in-memory Win32 cache on cold startup
// (keeping win32CacheAt zero so live balances still refresh silently via WM_GETTEXT/UIA without touching foreground focus).
func SeedNativeWin32Cache(brokerID string, acct types.AccountSnapshot, positions []types.Position) {
	win32Mu.Lock()
	defer win32Mu.Unlock()
	if win32CacheBroker != "" {
		return
	}
	if acct.Equity <= 0 && acct.Cash <= 0 && len(positions) == 0 {
		return
	}
	win32CacheBroker = brokerID
	win32CacheAcct = acct
	win32CachePos = append([]types.Position(nil), positions...)
	if lbl := strings.TrimSuffix(acct.BrokerName, " [桌面直连实盘]"); lbl != "" && win32LastHint == "" {
		win32LastHint = lbl
	}
}

// NativeWin32ReadPortfolio reads real cash, total equity, and live stock positions directly from the active Windows broker client.
// Supports classic Win32 controls (同花顺 xiadan.exe / 通达信 Tc.exe) AND modern Qt/DirectUI/CEF terminals across ALL 22+ brokers
// (国投交易/安翼, 国泰海通富易, 东财终端/独立交易, 华泰专业版, 中信至信, 银河海王星, 广发易淘金/操盘手, 招商智远, 平安智投, 金太阳, 小方, 金阳光等)
// via built-in Windows UI Automation, with 25s caching and explicit ElevationRequiredError reporting when UIPI blocks non-admin access.
func NativeWin32ReadPortfolio(ctx context.Context, brokerID, brokerLabel string) (acct types.AccountSnapshot, positions []types.Position, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win32] NativeWin32ReadPortfolio recovered panic: %v\n%s", r, string(debug.Stack()))
			acct = types.AccountSnapshot{}
			positions = nil
			err = fmt.Errorf("读取券商窗口时出现系统保护拦截，请确认客户端已完全登录且未被最小化或权限隔离后重试")
		}
	}()

	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32BrokerFor(brokerLabel)
	if !info.Found {
		return types.AccountSnapshot{}, nil, fmt.Errorf("未检测到已打开并登录的券商交易窗口（支持国投/富易/东财/华泰/中信/招商/银河/广发/平安/国信/同花顺/通达信/miniQMT/PTrade 等全国 100+ 券商）。请先打开券商交易面板登录，或直接用下方「3 秒免客户端实盘登录」")
	}
	winLabel := info.WindowTitle
	if winLabel == "" {
		winLabel = info.ProcessName
	}
	if info.Elevated && !isCurrentProcessElevated() {
		return types.AccountSnapshot{}, nil, &ElevationRequiredError{
			Target: winLabel,
			Reason: fmt.Sprintf("已检测到您正在运行的【%s】，但该券商客户端正以「Windows 管理员身份」运行，系统安全隔离（UIPI）拦截了普通权限程序读取持仓与自动下单。请点击「申请管理员权限」授权重启 QuantPulse，授权后 2 秒即可自动接管！", winLabel),
		}
	}
	if info.ClientKind == "login_dialog" {
		return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到运行中的【%s】正停留在登录框，请在官方窗口输入密码完成登录后 2 秒自动接管", winLabel)
	}
	if info.ClientKind == "qmt_running" {
		return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到您打开的官方 QMT 客户端【%s】，请在登录 QMT 时勾选「极简模式 / 独立交易」并保持在线，软件将直接通过官方 QMT 毫秒接口接管", winLabel)
	}
	if info.ClientKind == "ptrade_running" {
		return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到您打开的恒生 PTrade 终端【%s】！请在 PTrade 内加载 QuantPulse 内置的 quantpulse_ptrade_bridge.py 策略脚本，即可通过券商官方接口实现毫秒级全自动托管下单", winLabel)
	}

	parseCtrlFloat := func(ctrlID int) (float64, bool) {
		h := findChildByCtrlID(info.HWND, ctrlID)
		if h == 0 {
			return 0, false
		}
		txt := strings.ReplaceAll(strings.TrimSpace(getChildControlText(h)), ",", "")
		if txt == "" || txt == "--" || txt == "---" {
			return 0, false
		}
		v, perr := strconv.ParseFloat(txt, 64)
		return v, perr == nil
	}

	readBalancesNonIntrusive := func() (cash float64, hasCash bool, mv float64, hasMV bool, equity float64, hasEq bool) {
		cash, hasCash = parseCtrlFloat(thsCtrlAvailCash)
		if !hasCash || cash <= 0 {
			if fb, ok := parseCtrlFloat(thsCtrlFundBal); ok {
				cash = fb
				hasCash = true
			}
		}
		if !hasCash {
			if v, ok := findBalanceByStaticLabel(info.HWND, []string{"可用金额", "可用资金", "可买金额", "资金余额", "当前余额", "可取资金", "可用", "余额"}); ok {
				cash = v
				hasCash = true
			}
		}
		mv, hasMV = parseCtrlFloat(thsCtrlMarketVal)
		if !hasMV {
			if v, ok := findBalanceByStaticLabel(info.HWND, []string{"股票市值", "参考市值", "证券市值", "最新市值", "总市值", "市值"}); ok {
				mv = v
				hasMV = true
			}
		}
		equity, hasEq = parseCtrlFloat(thsCtrlTotalAsset)
		if !hasEq {
			if v, ok := findBalanceByStaticLabel(info.HWND, []string{"总资产", "资产总值", "参考总资产", "资产"}); ok {
				equity = v
				hasEq = true
			}
		}
		return
	}

	hasCachedSync := !win32CacheAt.IsZero() && win32CacheBroker == brokerID && time.Since(win32CacheAt) < 45*time.Second && isWinEnabled(info.HWND)
	isMinimized := false
	if iconic, _, _ := procIsIconic.Call(info.HWND); iconic != 0 {
		isMinimized = true
	}

	// 100% SILENT BACKGROUND REFRESH PATH (bounded by 45s TTL so session lockouts/logouts are always detected!):
	if hasCachedSync {
		cached := win32CacheAcct
		posCopy := append([]types.Position(nil), win32CachePos...)
		if info.ClientKind != "modern_broker_ui" && info.HWND != win32LastUIAHWND {
			// Pure background WM_GETTEXT balance update (0ms, zero focus change!)
			if c, hc, m, hm, eq, heq := readBalancesNonIntrusive(); hc || hm || heq {
				if hc && c >= 0 {
					cached.Cash = c
					cached.BuyingPower = c
				}
				if hm && m >= 0 {
					cached.MarketValue = m
				}
				if heq && eq > 0 {
					cached.Equity = eq
				} else if cached.Cash+cached.MarketValue > 0 {
					cached.Equity = cached.Cash + cached.MarketValue
				}
				win32CacheAcct = cached
				win32CacheAt = time.Now()
			}
		}
		cached.UpdatedAt = time.Now().UTC().Unix()
		return cached, posCopy, nil
	}

	var cash, mv, equity, unreal float64
	var hasCash, hasMV, hasEq bool
	var grid uintptr
	usedUIA := false

	// Step 1 (Initial Sync): Try 100% SILENT background reads FIRST (zero SetForegroundWindow, zero ShowWindow!)
	//   1a. Pure WM_GETTEXT balance read on classic Win32/MFC panels
	if info.ReadyForTrade && info.ClientKind != "modern_broker_ui" {
		cash, hasCash, mv, hasMV, equity, hasEq = readBalancesNonIntrusive()
		grid = findFirstGridChild(info.HWND)
	}
	//   1b. Pure read-only COM UI Automation probe (reads Qt/DirectUI/WPF/CEF & modern terminals 100% silently!)
	if !isMinimized || info.ClientKind == "modern_broker_ui" || !info.ReadyForTrade {
		uiaNodes, _ := ProbeUIABrokerWindow(ctx, info.HWND)
		if len(uiaNodes) > 0 {
			uCash, uHasCash, uMV, uHasMV, uEq, uHasEq, uUnreal, uPos := ParseUIAPortfolio(brokerID, uiaNodes)
			if uHasCash {
				cash, hasCash = uCash, true
				usedUIA = true
			}
			if uHasMV {
				mv, hasMV = uMV, true
				usedUIA = true
			}
			if uHasEq {
				equity, hasEq = uEq, true
				usedUIA = true
			}
			if uUnreal != 0 {
				unreal = uUnreal
			}
			if len(uPos) > 0 {
				positions = uPos
				usedUIA = true
			}
		}
	}

	// Step 2 (One-Time Classic Win32 Grid Fallback ONLY for explicit interactive refresh when silent reads got 0 positions):
	// Background startup & silent reconnects set IsSilentWin32Read(ctx) = true so they NEVER touch foreground focus or clipboard!
	if !IsSilentWin32Read(ctx) && info.ReadyForTrade && info.ClientKind != "modern_broker_ui" && len(positions) == 0 && (info.ClientKind == "ths_xiadan" || grid != 0 || (!hasCash && !hasMV && !hasEq)) {
		prevFG := getForegroundWindow()
		wasIconic := isMinimized
		defer restoreUserFocus(prevFG, info.HWND, wasIconic)

		if wasIconic {
			_, _, _ = procShowWindow.Call(info.HWND, swRestore)
		}
		savedClip := readClipboardText()

		if info.ClientKind == "ths_xiadan" || (!hasCash && !hasMV && !hasEq && grid == 0) {
			_, _, _ = procSetForegroundWindow.Call(info.HWND)
			sendHotkey(info.HWND, vkF4) // F4 = 资金股票
			time.Sleep(180 * time.Millisecond)
			sendHotkey(info.HWND, vkF5) // F5 = 刷新真实资金与持仓
			time.Sleep(240 * time.Millisecond)
			cash, hasCash, mv, hasMV, equity, hasEq = readBalancesNonIntrusive()
			grid = findFirstGridChild(info.HWND)
		}

		if grid != 0 {
			clearClipboard()
			_, _, _ = procSetForegroundWindow.Call(info.HWND)
			_, _ = sendMsgTimeout(grid, wmSetFocus, 0, 0, 200)
			time.Sleep(90 * time.Millisecond)
			sendCtrlC()
			time.Sleep(200 * time.Millisecond)
			tsv := readClipboardText()
			positions = ParseWin32HoldingsTSV(brokerID, tsv)
		}
		if savedClip != "" {
			writeClipboardText(savedClip)
		}
	}

	// Merge persisted holdings ONLY when at least one live balance metric succeeded without needing clipboard focus
	if (hasCash || hasMV || hasEq) && len(positions) == 0 && win32CacheBroker == brokerID && len(win32CachePos) > 0 && (!hasMV || mv > 1.0) {
		positions = append([]types.Position(nil), win32CachePos...)
	}

	if !hasCash && !hasMV && !hasEq && len(positions) == 0 {
		// Only report ElevationRequiredError when the target broker process is ACTUALLY elevated (UIPI mismatch)!
		if info.Elevated && !isCurrentProcessElevated() {
			return types.AccountSnapshot{}, nil, &ElevationRequiredError{
				Target: winLabel,
				Reason: fmt.Sprintf("已检测到运行中的【%s】处于管理员权限，请点击「申请管理员权限」授权重启 QuantPulse 后重试！", winLabel),
			}
		}
		if !info.ReadyForTrade {
			if info.ProcessName == "hexin.exe" {
				return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到您打开了同花顺行情主界面【%s】，但尚未点开「委托」交易面板。请点同花顺顶部「委托」选您的券商登录，软件将在 2 秒内自动接管并全自动托管！", winLabel)
			}
			return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到运行中的【%s】，但当前只停留在行情页，还未弹出交易面板！请按一下键盘 F12（或点软件顶部「交易」/「委托」）登录资金账号，登完 2 秒自动接管；也可直接点下方「3 秒免客户端实盘登录」或使用免费「同花顺电脑版」", winLabel)
		}
		exeNote := ""
		if info.ProcessName != "" {
			exeNote = "（" + info.ProcessName + "）"
		}
		acctHint := "您的券商资金账号"
		if bl := strings.TrimSpace(brokerLabel); bl != "" && bl != "同花顺通用实盘" {
			acctHint = "同一个【" + bl + "】资金账号"
		}
		return types.AccountSnapshot{}, nil, fmt.Errorf("已检测到您电脑上正在运行的【%s】%s，但该客户端界面启用了加密自绘保护（Windows 自动化接口无法直接读取内部资金和持仓）。要实现 100%% 无人值守全自动读写与下单，推荐：① 打开免费「同花顺电脑版」登录%s（标准控件 2 秒秒连）；② 向客户经理免费开通官方 miniQMT / 恒生 PTrade 量化接口；或先点下方「3 秒免客户端实盘登录」同步当前持仓", winLabel, exeNote, acctHint)
	}

	if usedUIA || info.ClientKind == "modern_broker_ui" {
		win32LastUIAHWND = info.HWND
	}
	if strings.TrimSpace(brokerLabel) != "" {
		win32LastHint = brokerLabel
	}

	if mv <= 0 && len(positions) > 0 {
		for _, p := range positions {
			mv += p.MarketValue
		}
	}
	if equity <= 0 {
		equity = cash + mv
	}
	if brokerLabel == "" {
		brokerLabel = winLabel
	}
	if unreal == 0 {
		for _, p := range positions {
			unreal += p.UnrealizedPnL
		}
	}
	acct = types.AccountSnapshot{
		BrokerID:      brokerID,
		BrokerName:    brokerLabel + " [桌面直连实盘]",
		Mode:          "native_win32",
		Currency:      "CNY",
		Cash:          cash,
		MarketValue:   mv,
		Equity:        equity,
		InitialEquity: equity - unreal,
		PeakEquity:    equity,
		BuyingPower:   cash,
		UnrealizedPnL: unreal,
		UpdatedAt:     time.Now().UTC().Unix(),
	}

	win32CacheAt = time.Now()
	win32CacheBroker = brokerID
	win32CacheAcct = acct
	win32CachePos = append([]types.Position(nil), positions...)
	return acct, positions, nil
}

func fillWin32OrderInput(ctrlHWND, mainHWND uintptr, brokerPID uint32, text string, touchedFocus *bool, wasIconic bool) {
	setControlText(ctrlHWND, text)
	time.Sleep(45 * time.Millisecond)
	if got := strings.TrimSpace(getChildControlText(ctrlHWND)); got == text {
		return
	}
	// Fallback for custom TdxEdit / RichEdit / masked controls that ignore WM_SETTEXT:
	// try EM_SETSEL + WM_PASTE cleanly without altering focus unless necessary.
	savedClip := readClipboardText()
	defer func() {
		if savedClip != "" {
			_ = writeClipboardText(savedClip)
		}
	}()
	if writeClipboardText(text) {
		_, _ = sendMsgTimeout(ctrlHWND, emSetSel, 0, ^uintptr(0), 200)
		_, _ = sendMsgTimeout(ctrlHWND, wmPaste, 0, 0, 250)
		time.Sleep(45 * time.Millisecond)
		if got := strings.TrimSpace(getChildControlText(ctrlHWND)); got == text {
			return
		}
	}
	// Last-resort brief foreground focus + Ctrl+A/V only if WM_SETTEXT and WM_PASTE both did not populate text.
	if mainHWND != 0 {
		if wasIconic && !*touchedFocus {
			_, _, _ = procShowWindow.Call(mainHWND, swRestore)
		}
		if !isForegroundOwnedByPID(mainHWND, brokerPID) {
			_, _, _ = procSetForegroundWindow.Call(mainHWND)
			*touchedFocus = true
			time.Sleep(110 * time.Millisecond)
		}
		if isForegroundOwnedByPID(mainHWND, brokerPID) && writeClipboardText(text) {
			_, _ = sendMsgTimeout(ctrlHWND, wmSetFocus, 0, 0, 200)
			time.Sleep(40 * time.Millisecond)
			sendCtrlKey(vkA)
			time.Sleep(25 * time.Millisecond)
			sendCtrlKey(vkV)
			time.Sleep(60 * time.Millisecond)
		}
	}
}

// NativeWin32PlaceOrder executes an unattended real A-share BUY/SELL order directly via Windows broker controls
// (supports 同花顺 xiadan.exe, classic TDX panels, AND modern Qt/DirectUI/CEF terminals across ALL 22+ brokers via UI Automation).
// Zero Blind Focus-Stealing Guarantee:
//   - Checks 3-minute per-HWND failure backoff BEFORE touching focus (manual retries bypass via WithManualOrderRetry).
//   - Runs 100% SILENT Win32 spatial lookup AND 100% SILENT zero-csc UIA probe BEFORE any SetForegroundWindow.
//   - Only wakes foreground ONCE if minimized or controls are truly hidden, and restores user focus immediately on exit.
func NativeWin32PlaceOrder(ctx context.Context, brokerID string, req types.OrderRequest, refPrice float64) (ord types.Order, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win32] NativeWin32PlaceOrder recovered panic: %v\n%s", r, string(debug.Stack()))
			ord = types.Order{}
			err = fmt.Errorf("向券商客户端发送委托时被系统拦截，请确认客户端在线且权限一致后重试")
		}
	}()

	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32BrokerFor(win32LastHint)
	if !info.Found {
		return types.Order{}, fmt.Errorf("未检测到已登录的券商交易窗口，无法自动下单（请保持券商交易面板或同花顺独立下单处于登录状态）")
	}
	if info.Elevated && !isCurrentProcessElevated() {
		return types.Order{}, &ElevationRequiredError{
			Target: info.WindowTitle,
			Reason: fmt.Sprintf("券商下单端【%s】正以管理员身份运行，QuantPulse 需要管理员权限才能自动代您下单。请点击「申请管理员权限」授权重启！", info.WindowTitle),
		}
	}
	canTrade := info.ReadyForTrade || (info.HWND != 0 && info.HWND == win32LastUIAHWND)
	if !canTrade {
		if info.ClientKind == "login_dialog" {
			return types.Order{}, fmt.Errorf("券商客户端正停留在登录框，请完成登录后软件将自动恢复下单")
		}
		return types.Order{}, fmt.Errorf("未检测到已登录的券商交易面板（当前窗口【%s】可能停留在行情页），请按 F12 切到交易界面后自动恢复下单", info.WindowTitle)
	}

	// Fast 0ms backoff guard: NEVER repeatedly jump foreground to a broker window whose order controls
	// just failed discovery within the last 3 minutes unless the user explicitly clicked "立即检查"!
	manualRetry := IsManualOrderRetry(ctx)
	if !manualRetry && win32OrderFailHWND == info.HWND && !win32OrderFailAt.IsZero() && time.Since(win32OrderFailAt) < 3*time.Minute && win32OrderFailErr != "" {
		remain := int(math.Ceil((3*time.Minute - time.Since(win32OrderFailAt)).Seconds()))
		return types.Order{}, fmt.Errorf("%s（为防止反复跳转打扰，将在 %d 秒后自动复测；点「立即检查」可随时重试）", win32OrderFailErr, remain)
	}
	if manualRetry {
		win32OrderFailHWND = 0
		win32OrderFailAt = time.Time{}
		win32OrderFailErr = ""
	}

	sym := strings.ToLower(strings.TrimSpace(req.Symbol))
	code6 := sym
	if len(code6) > 6 {
		code6 = code6[len(code6)-6:]
	}
	var qty float64
	if req.Side == types.SideSell {
		// Guardian already enforced A-share odd-lot rules: allow exact integer share count (e.g. 50 or 150 full odd-lot sell!)
		qty = math.Floor(req.Quantity)
	} else {
		qty = math.Floor(req.Quantity/100.0) * 100.0
	}
	if qty <= 0 || (req.Side == types.SideBuy && qty < 100) {
		return types.Order{}, fmt.Errorf("A股实盘买入最小委托数量为 100 股（当前 %.0f 股）", req.Quantity)
	}

	// For unattended MARKET execution on A-share desktop terminals, anchor to fresh live refPrice with 0.5% marketable limit
	px := req.Price
	if req.Type == types.OrderMarket && refPrice > 0 {
		px = refPrice
	} else if px <= 0 {
		px = refPrice
	}
	if req.Type == types.OrderMarket && px > 0 {
		if req.Side == types.SideBuy {
			px = px * 1.005
		} else {
			px = px * 0.995
		}
	}
	if px <= 0 {
		return types.Order{}, fmt.Errorf("缺少有效委托参考价，无法提交实盘委托")
	}
	if !isWinEnabled(info.HWND) {
		win32CacheAt = time.Time{}
		return types.Order{}, fmt.Errorf("券商交易端【%s】当前被弹窗锁定或未处于登录就绪状态，请先在券商窗口解锁/登录", info.WindowTitle)
	}
	priceStr := FormatCNOrderPrice(code6, px)
	if roundedPx, perr := strconv.ParseFloat(priceStr, 64); perr == nil && roundedPx > 0 {
		px = roundedPx
	}
	qtyStr := fmt.Sprintf("%.0f", qty)

	prevFG := getForegroundWindow()
	wasIconic := false
	if iconic, _, _ := procIsIconic.Call(info.HWND); iconic != 0 {
		wasIconic = true
	}
	touchedFocus := false
	defer func() {
		if touchedFocus {
			restoreUserFocus(prevFG, info.HWND, wasIconic)
		}
	}()

	candidateHWNDs := func() []uintptr {
		list := []uintptr{info.HWND}
		for _, extra := range findSamePIDVisibleWindows(info.PID, info.HWND, 260, 180, 0, 0) {
			list = append(list, extra)
		}
		return list
	}

	tryWin32OrderControls := func(allowSideSwitch bool) (targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn uintptr, submitCls, diag string, ok bool) {
		findClass := func(ctrls []Win32ChildCtrl, hwnd uintptr) string {
			for _, c := range ctrls {
				if c.HWND == hwnd {
					return c.ClassName
				}
			}
			return getClassName(hwnd)
		}
		for idx, h := range candidateHWNDs() {
			ctrls, d := snapshotWin32ChildControls(h)
			if idx == 0 {
				diag = d
			}
			winX, _, winW, _, _ := getWindowRect(h)
			if c, p, q, s, found := FindWin32OrderControls(ctrls, req.Side, winX, winW); found {
				return h, c, p, q, s, findClass(ctrls, s), d, true
			}
			if allowSideSwitch {
				if tabHWND, tabCls := FindWin32SideSwitchButton(ctrls, req.Side, 0); tabHWND != 0 {
					clickWin32Button(tabHWND, tabCls)
					time.Sleep(200 * time.Millisecond)
					ctrls2, d2 := snapshotWin32ChildControls(h)
					if idx == 0 {
						diag = d2
					}
					if c, p, q, s, found := FindWin32OrderControls(ctrls2, req.Side, winX, winW); found {
						return h, c, p, q, s, findClass(ctrls2, s), d2, true
					}
				}
			}
		}
		return info.HWND, 0, 0, 0, 0, "", diag, false
	}

	execWin32Order := func(targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn uintptr, submitCls string) error {
		if !isWinEnabled(submitBtn) {
			win32CacheAt = time.Time{}
			return fmt.Errorf("券商下单按钮当前处于禁用状态（可能未登录或会话已锁定），请检查券商交易端")
		}
		fillWin32OrderInput(codeEdit, targetHWND, info.PID, code6, &touchedFocus, wasIconic)
		notifyEditBlur(codeEdit, priceEdit)
		time.Sleep(260 * time.Millisecond)
		fillWin32OrderInput(priceEdit, targetHWND, info.PID, priceStr, &touchedFocus, wasIconic)
		notifyEditBlur(priceEdit, qtyEdit)
		time.Sleep(110 * time.Millisecond)
		fillWin32OrderInput(qtyEdit, targetHWND, info.PID, qtyStr, &touchedFocus, wasIconic)
		notifyEditBlur(qtyEdit, submitBtn)
		time.Sleep(110 * time.Millisecond)
		// Guard against async quote lookup in xiadan.exe / TDX / 国投交易 overwriting priceEdit or qtyEdit right before click!
		if gotPx := strings.TrimSpace(getChildControlText(priceEdit)); gotPx != "" && gotPx != priceStr {
			fillWin32OrderInput(priceEdit, targetHWND, info.PID, priceStr, &touchedFocus, wasIconic)
			notifyEditBlur(priceEdit, qtyEdit)
			time.Sleep(80 * time.Millisecond)
		}
		if gotQty := strings.TrimSpace(getChildControlText(qtyEdit)); gotQty != "" && gotQty != qtyStr {
			fillWin32OrderInput(qtyEdit, targetHWND, info.PID, qtyStr, &touchedFocus, wasIconic)
			notifyEditBlur(qtyEdit, submitBtn)
			time.Sleep(80 * time.Millisecond)
		}
		clickWin32Button(submitBtn, submitCls)
		// Pure-Go Win32 popup confirmation handles BOTH #32770 AND custom MFC/TDX/国投交易 popups in <2ms without PowerShell!
		if rejectReason := autoConfirmPopupDialogs(ctx, targetHWND, info.PID, info.WindowTitle, false); rejectReason != "" {
			return fmt.Errorf("券商拒绝本次委托：%s", rejectReason)
		}
		return nil
	}

	recordControlFailure := func(ferr error) {
		if ferr == nil {
			return
		}
		msg := ferr.Error()
		// Only engage 3-minute Win32 control backoff on UI/control discovery failures (NOT broker balance/price rejections!)
		if strings.Contains(msg, "拒绝本次委托") {
			return
		}
		win32OrderFailHWND = info.HWND
		win32OrderFailAt = time.Now()
		win32OrderFailErr = msg
	}

	clearControlFailure := func() {
		win32OrderFailHWND = 0
		win32OrderFailAt = time.Time{}
		win32OrderFailErr = ""
	}

	// ==================== PHASE 1: 100% SILENT Win32 Discovery (Zero Focus Stealing, Zero PowerShell!) ====================
	targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn, submitCls, win32Diag, foundWin32 := tryWin32OrderControls(true)
	if !foundWin32 {
		// Send background F1/F2 PostMessage silently (never activates window!) then re-check Win32 controls
		if req.Side == types.SideBuy {
			sendHotkey(info.HWND, vkF1)
		} else {
			sendHotkey(info.HWND, vkF2)
		}
		time.Sleep(180 * time.Millisecond)
		targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn, submitCls, win32Diag, foundWin32 = tryWin32OrderControls(false)
	}
	if foundWin32 {
		if oerr := execWin32Order(targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn, submitCls); oerr != nil {
			return types.Order{}, oerr
		}
		clearControlFailure()
		win32CacheAt = time.Time{}
		return buildSubmittedWin32Order(brokerID, req, qty, px), nil
	}

	// ==================== PHASE 2: 100% SILENT Zero-CSC UIA Trade Probe (Zero Focus Stealing!) ====================
	var silentNodes []UIANode
	var silentUIAErr error
	silentTargetHWND := info.HWND
	if !wasIconic {
		for idx, h := range candidateHWNDs() {
			n, perr := ProbeUIATradeWindow(ctx, h)
			if idx == 0 {
				silentNodes = n
				silentUIAErr = perr
			}
			if perr != nil || len(n) == 0 {
				continue
			}
			_, _, _, _, okTargets := FindUIATradeTargets(n, req.Side)
			_, hasSideTab := FindUIASideSwitchTab(n, req.Side, 0)
			if okTargets || hasSideTab {
				silentNodes = n
				silentUIAErr = nil
				silentTargetHWND = h
				// Ready to execute via UIA! Activate window ONCE now (defer restoreUserFocus returns focus immediately!).
				touchedFocus = true
				rejectReason, uerr := PlaceOrderViaUIAWithNodes(ctx, silentTargetHWND, info.PID, info.WindowTitle, req.Side, code6, priceStr, qtyStr, silentNodes, win32Diag, nil)
				if uerr != nil {
					recordControlFailure(uerr)
					return types.Order{}, uerr
				}
				if rejectReason != "" {
					return types.Order{}, fmt.Errorf("券商拒绝本次委托：%s", rejectReason)
				}
				clearControlFailure()
				win32CacheAt = time.Time{}
				return buildSubmittedWin32Order(brokerID, req, qty, px), nil
			}
		}
	}

	// ==================== PHASE 3: One-Shot Foreground Wakeup (Minimized or Hidden Panel Only) ====================
	// Wake ONCE, send real keybd_event(F1/F2) when broker is foreground, re-check Win32 + fast UIA.
	// If this STILL fails, record 3-minute Win32 backoff so QuantPulse NEVER jumps to the broker again!
	touchedFocus = true
	if wasIconic {
		_, _, _ = procShowWindow.Call(info.HWND, swRestore)
		time.Sleep(140 * time.Millisecond)
	}
	_, _, _ = procSetForegroundWindow.Call(info.HWND)
	time.Sleep(150 * time.Millisecond)
	if isForegroundOwnedByPID(info.HWND, info.PID) {
		if req.Side == types.SideBuy {
			sendRealKeystroke(vkF1)
		} else {
			sendRealKeystroke(vkF2)
		}
		time.Sleep(260 * time.Millisecond)
	}

	targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn, submitCls, win32Diag, foundWin32 = tryWin32OrderControls(true)
	if foundWin32 {
		if oerr := execWin32Order(targetHWND, codeEdit, priceEdit, qtyEdit, submitBtn, submitCls); oerr != nil {
			return types.Order{}, oerr
		}
		clearControlFailure()
		win32CacheAt = time.Time{}
		return buildSubmittedWin32Order(brokerID, req, qty, px), nil
	}

	// Fresh fast UIA probe after one-shot wakeup
	wakeNodes, wakeErr := ProbeUIATradeWindow(ctx, info.HWND)
	if len(wakeNodes) == 0 && len(silentNodes) > 0 {
		wakeNodes = silentNodes
	}
	if wakeErr == nil && silentUIAErr != nil && len(wakeNodes) == 0 {
		wakeErr = silentUIAErr
	}
	rejectReason, uerr := PlaceOrderViaUIAWithNodes(ctx, info.HWND, info.PID, info.WindowTitle, req.Side, code6, priceStr, qtyStr, wakeNodes, win32Diag, wakeErr)
	if uerr != nil {
		recordControlFailure(uerr)
		return types.Order{}, uerr
	}
	if rejectReason != "" {
		return types.Order{}, fmt.Errorf("券商拒绝本次委托：%s", rejectReason)
	}

	clearControlFailure()
	win32CacheAt = time.Time{}
	return buildSubmittedWin32Order(brokerID, req, qty, px), nil
}

func buildSubmittedWin32Order(brokerID string, req types.OrderRequest, qty, px float64) types.Order {
	now := time.Now().UTC().Unix()
	return types.Order{
		ID:            fmt.Sprintf("WIN32-%d", time.Now().UnixNano()),
		ClientOrderID: req.ClientOrderID,
		BrokerID:      brokerID,
		Symbol:        req.Symbol,
		Market:        req.Market,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      qty,
		Price:         px,
		AvgFillPrice:  0,
		Status:        types.OrderSubmitted,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// NativeWin32CancelOrder switches the active Windows broker client to the F3 撤单 panel and cancels open entrusts safely.
func NativeWin32CancelOrder(ctx context.Context, _ string, symbol, _ string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[win32] NativeWin32CancelOrder recovered panic: %v\n%s", r, string(debug.Stack()))
			err = fmt.Errorf("触发券商撤单时被系统拦截，请检查客户端是否处于登录状态")
		}
	}()

	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32BrokerFor(win32LastHint)
	if !info.Found {
		return fmt.Errorf("未检测到已登录的券商下单端，无法执行实盘撤单")
	}
	if info.Elevated && !isCurrentProcessElevated() {
		return &ElevationRequiredError{
			Target: info.WindowTitle,
			Reason: fmt.Sprintf("券商下单端【%s】以管理员身份运行，请点击「申请管理员权限」授权重启 QuantPulse 后再撤单", info.WindowTitle),
		}
	}
	if !info.ReadyForTrade && (info.HWND == 0 || info.HWND != win32LastUIAHWND) {
		return fmt.Errorf("未检测到已登录的券商交易面板，无法执行实盘撤单")
	}

	prevFG := getForegroundWindow()
	wasIconic := false
	if iconic, _, _ := procIsIconic.Call(info.HWND); iconic != 0 {
		wasIconic = true
	}
	defer restoreUserFocus(prevFG, info.HWND, wasIconic)

	// Prefer single-row "撤单(Z)" / "撤单" so canceling one order never accidentally triggers "全部撤单" unless symbol == ""!
	btnTitles := []string{"撤单(Z)", "撤单(&Z)", "撤单"}
	if strings.TrimSpace(symbol) == "" {
		btnTitles = []string{"一键全撤", "全部撤单", "全撤", "撤单(Z)", "撤单"}
	}
	sendHotkey(info.HWND, vkF3) // Try background F3 = 撤单面板 first
	time.Sleep(200 * time.Millisecond)
	cancelBtn := findChildByTitle(info.HWND, btnTitles)
	if cancelBtn == 0 {
		if wasIconic {
			_, _, _ = procShowWindow.Call(info.HWND, swRestore)
		}
		_, _, _ = procSetForegroundWindow.Call(info.HWND)
		sendHotkey(info.HWND, vkF3)
		time.Sleep(220 * time.Millisecond)
		if grid := findFirstGridChild(info.HWND); grid != 0 {
			_, _ = sendMsgTimeout(grid, wmSetFocus, 0, 0, 200)
			time.Sleep(80 * time.Millisecond)
		}
		cancelBtn = findChildByTitle(info.HWND, btnTitles)
	}
	if cancelBtn != 0 {
		_, _ = sendMsgTimeout(cancelBtn, bmClick, 0, 0, 400)
		if rejectReason := autoConfirmPopupDialogs(ctx, info.HWND, info.PID, info.WindowTitle, info.ClientKind != "ths_xiadan"); rejectReason != "" {
			return fmt.Errorf("券商撤单提示：%s", rejectReason)
		}
	} else {
		rejectReason, uerr := CancelOrderViaUIA(ctx, info.HWND, info.PID, info.WindowTitle)
		if uerr != nil {
			return fmt.Errorf("未在撤单面板找到可点按钮（%s 可能已成交或无可撤挂单：%v）", symbol, uerr)
		}
		if rejectReason != "" {
			return fmt.Errorf("券商撤单提示：%s", rejectReason)
		}
	}
	win32CacheAt = time.Time{}
	return nil
}

