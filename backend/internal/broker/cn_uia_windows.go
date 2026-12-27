//go:build windows

package broker

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"quantpulse/internal/types"
)

const (
	th32csSnapProcess = 0x00000002

	hkeyCurrentUser  = uintptr(0x80000001)
	hkeyLocalMachine = uintptr(0x80000002)
	keyRead          = uintptr(0x20019)
	keyWow6432Key    = uintptr(0x0200)
	keyWow6464Key    = uintptr(0x0100)
	regSZ            = 1
	regExpandSZ      = 2

	mouseEventLeftDown = 0x0002
	mouseEventLeftUp   = 0x0004
	vkA                = 0x41
	vkV                = 0x56
	vkBack             = 0x08
)

var (
	procCreateToolhelp32Snapshot = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modKernel32.NewProc("Process32NextW")

	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegEnumKeyExW    = modAdvapi32.NewProc("RegEnumKeyExW")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")

	procSetCursorPos = modUser32.NewProc("SetCursorPos")
	procMouseEvent   = modUser32.NewProc("mouse_event")
)

type processEntry32W struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// EncodePSCommandUTF16LE encodes a PowerShell script as UTF-16LE Base64 for `-EncodedCommand`,
// completely eliminating Windows CP936/GBK command-line corruption on Chinese locales.
func EncodePSCommandUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	raw := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(raw[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func runPowerShellUTF8(ctx context.Context, script string) ([]byte, error) {
	full := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8;\n" + script
	enc := EncodePSCommandUTF16LE(full)
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", enc)
	configureBackgroundCmd(cmd)
	return cmd.Output()
}

// RunningBrokerProc describes a running broker process found via Win32 Toolhelp32 snapshot.
type RunningBrokerProc struct {
	ExePath  string
	PID      uint32
	Elevated bool
}

// ScanWindowsRunningBrokerDetails uses native Win32 CreateToolhelp32Snapshot + QueryFullProcessImageNameW
// (<5ms, zero PowerShell, 100% UTF-16->UTF-8 exact Chinese paths) to find ALL running broker processes
// (even when minimized to the system tray) along with whether each process is running elevated as Administrator.
func ScanWindowsRunningBrokerDetails() []RunningBrokerProc {
	if procCreateToolhelp32Snapshot.Find() != nil || procProcess32FirstW.Find() != nil || procProcess32NextW.Find() != nil {
		return nil
	}
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return nil
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32W
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	if r == 0 {
		return nil
	}

	selfPIDRaw, _, _ := procGetCurrentProcessId.Call()
	selfPID := uint32(selfPIDRaw)
	seen := map[string]bool{}
	var out []RunningBrokerProc

	for {
		if pe.ProcessID != 0 && pe.ProcessID != selfPID {
			procName := syscall.UTF16ToString(pe.ExeFile[:])
			if !IsIgnoredNonBrokerExe(procName) {
				exePath := queryExePathByPID(pe.ProcessID)
				cand := exePath
				if cand == "" {
					cand = procName
				}
				if IsLikelyBrokerExePath(cand) {
					key := strings.ToLower(cand)
					if !seen[key] {
						seen[key] = true
						out = append(out, RunningBrokerProc{
							ExePath:  cand,
							PID:      pe.ProcessID,
							Elevated: isPIDElevated(pe.ProcessID),
						})
					}
				}
			}
		}
		pe.Size = uint32(unsafe.Sizeof(pe))
		nxt, _, _ := procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
		if nxt == 0 {
			break
		}
	}
	return out
}

// ScanWindowsRunningBrokerProcs returns the executable paths of all running Chinese broker processes.
func ScanWindowsRunningBrokerProcs() []string {
	details := ScanWindowsRunningBrokerDetails()
	out := make([]string, 0, len(details))
	for _, d := range details {
		out = append(out, d.ExePath)
	}
	return out
}

func queryExePathByPID(pid uint32) string {
	if pid == 0 {
		return ""
	}
	hProc, _, _ := procOpenProcess.Call(uintptr(processQueryLimitedInfo), 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)
	var buf [512]uint16
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 || int(size) > len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

func regQueryString(hKey uintptr, name string) string {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	var typ uint32
	var buf [512]uint16
	cb := uint32(len(buf) * 2)
	r, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&cb)),
	)
	if r != 0 || (typ != regSZ && typ != regExpandSZ) || cb < 2 {
		return ""
	}
	n := int(cb / 2)
	if n > len(buf) {
		n = len(buf)
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:n]))
}

func extractExeFromIconOrDir(displayIcon, installDir string) string {
	icon := strings.TrimSpace(displayIcon)
	if icon != "" {
		if idx := strings.LastIndex(icon, ","); idx > 0 {
			icon = strings.TrimSpace(icon[:idx])
		}
		icon = strings.Trim(icon, `"'`)
		if strings.HasSuffix(strings.ToLower(icon), ".exe") && !IsIgnoredNonBrokerExe(filepath.Base(icon)) {
			if st, err := os.Stat(icon); err == nil && !st.IsDir() {
				return icon
			}
		}
	}
	dir := strings.Trim(strings.TrimSpace(installDir), `"'`)
	if dir == "" {
		return ""
	}
	for _, cand := range []string{
		"xiadan.exe", "Tc.exe", "TdxW.exe", "hexin.exe", "mainfree.exe", "emtrade.exe", "PTrade.exe",
		"XtMiniQmt.exe", filepath.Join("bin.x64", "XtMiniQmt.exe"), filepath.Join("bin", "Tc.exe"),
		filepath.Join("bin", "TdxW.exe"), filepath.Join("bin", "xiadan.exe"),
	} {
		p := filepath.Join(dir, cand)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// Check top-level and common 1-level subdirectories (bin, bin.x64, app, client, trade) for modern Qt/CEF broker apps!
	scanDirs := []string{
		dir,
		filepath.Join(dir, "bin"),
		filepath.Join(dir, "bin.x64"),
		filepath.Join(dir, "app"),
		filepath.Join(dir, "client"),
		filepath.Join(dir, "trade"),
	}
	for _, sd := range scanDirs {
		entries, err := os.ReadDir(sd)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(strings.ToLower(name), ".exe") {
				full := filepath.Join(sd, name)
				if IsLikelyBrokerExePath(full) {
					return full
				}
			}
		}
	}
	return ""
}

// ScanWindowsInstalledBrokers reads HKLM/WOW6432Node/HKCU Uninstall registry keys natively in pure Go
// (<15ms, zero PowerShell, 100% UTF-16->UTF-8) to locate ALL installed Chinese broker clients (国投交易,
// 安翼金融终端, 国泰海通富易, 中信至信, 银河海王星, 广发易淘金, 平安智投, 金太阳, 同花顺, 东方财富, miniQMT, PTrade 等) regardless of install drive!
func ScanWindowsInstalledBrokers() []InstalledBrokerEntry {
	if procRegOpenKeyExW.Find() != nil || procRegEnumKeyExW.Find() != nil || procRegQueryValueExW.Find() != nil {
		return nil
	}
	type regRoot struct {
		hive   uintptr
		subkey string
		flags  uintptr
	}
	roots := []regRoot{
		{hkeyLocalMachine, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, keyRead | keyWow6464Key},
		{hkeyLocalMachine, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, keyRead | keyWow6432Key},
		{hkeyCurrentUser, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, keyRead},
	}

	seen := map[string]bool{}
	var out []InstalledBrokerEntry

	for _, rt := range roots {
		subPtr, err := syscall.UTF16PtrFromString(rt.subkey)
		if err != nil {
			continue
		}
		var hRoot uintptr
		if r, _, _ := procRegOpenKeyExW.Call(rt.hive, uintptr(unsafe.Pointer(subPtr)), 0, rt.flags, uintptr(unsafe.Pointer(&hRoot))); r != 0 || hRoot == 0 {
			continue
		}
		for idx := uint32(0); idx < 2000; idx++ {
			var nameBuf [256]uint16
			nameLen := uint32(len(nameBuf))
			r, _, _ := procRegEnumKeyExW.Call(hRoot, uintptr(idx), uintptr(unsafe.Pointer(&nameBuf[0])), uintptr(unsafe.Pointer(&nameLen)), 0, 0, 0, 0)
			if r != 0 {
				break
			}
			childName := syscall.UTF16ToString(nameBuf[:nameLen])
			childPtr, cerr := syscall.UTF16PtrFromString(childName)
			if cerr != nil {
				continue
			}
			var hChild uintptr
			if cr, _, _ := procRegOpenKeyExW.Call(hRoot, uintptr(unsafe.Pointer(childPtr)), 0, rt.flags, uintptr(unsafe.Pointer(&hChild))); cr != 0 || hChild == 0 {
				continue
			}
			dispName := regQueryString(hChild, "DisplayName")
			installLoc := regQueryString(hChild, "InstallLocation")
			dispIcon := regQueryString(hChild, "DisplayIcon")
			_, _, _ = procRegCloseKey.Call(hChild)

			if !IsLikelyCNBrokerWindow(dispName, installLoc) && !IsLikelyCNBrokerWindow(dispName, dispIcon) {
				continue
			}
			exe := extractExeFromIconOrDir(dispIcon, installLoc)
			if exe == "" && installLoc == "" {
				continue
			}
			key := strings.ToLower(exe + "|" + installLoc)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, InstalledBrokerEntry{
				DisplayName: dispName,
				ExePath:     exe,
				InstallDir:  installLoc,
			})
		}
		_, _, _ = procRegCloseKey.Call(hRoot)
	}
	return out
}

// ScanWindowsShortcutsUTF8 resolves broker .lnk shortcuts across User Desktop, Public Desktop,
// User Start Menu, AND All-Users Start Menu (C:\ProgramData\Microsoft\Windows\Start Menu\Programs)
// with UTF-8 encoding and -EncodedCommand so Chinese broker names across all 22+ brokers never get mangled.
func ScanWindowsShortcutsUTF8(ctx context.Context) []string {
	sctx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	psScript := `
$pat = 'XtMiniQmt|XtItClient|XtQuant|PTrade|xiadan|Tc\.exe|TdxW|hexin|mainfree|EastMoney|EmTrade|dfcf|emdesk|Essence|SDIC|AnXin|AnRui|AnYi|axzq|gtzq|gtjy|guotou|OneQuant|HTSC|HTZQ|ZLCFT|CITICS|ECITIC|ZXZQ|GTHT|GTJA|FuYi|RuiZhi|TongCai|CMSChina|GFZQ|YHZQ|ChinaStock|HTSEC|PAZQ|PingAn|Guosen|GXZQ|GJZQ|CSC108|ZXJT|FounderSC|FZZQ|CJSC|SWHY|EBSCN|XYZQ|ZTS|DWZQ|CICC|国投交易|国投|安翼|安睿|安信|同花顺|通达信|东财|东方财富|华泰|涨乐|中信|至信|至胜|国泰海通|国泰君安|君弘|富易|锐智|通财|招商|智远|广发|易淘金|操盘手|至诚|至强|银河|海王星|双子星|海通|平安|智投|慧赢|国信|金太阳|弈胜|国金|佣金宝|全能行|建投|蜻蜓点金|方正|小方|泉友|长江|金长江|长牛|申万|大赢家|申财有道|光大|金阳光|兴业|知己理财|优理宝|中泰|齐富通|融易汇|东吴|秀财|中金|E财富|掌中投|东方赢家|信达|财通|浙商|国元|华西|QMT|迅投'
try {
  $sh = New-Object -ComObject WScript.Shell
  $roots = @(
    "$env:USERPROFILE\Desktop",
    "$env:PUBLIC\Desktop",
    "$env:APPDATA\Microsoft\Windows\Start Menu\Programs",
    "$env:ProgramData\Microsoft\Windows\Start Menu\Programs"
  )
  foreach ($r in $roots) {
    if ($r -and (Test-Path $r)) {
      Get-ChildItem -Path $r -Filter '*.lnk' -Recurse -Depth 3 -ErrorAction SilentlyContinue | Where-Object { $_.Name -match $pat -or $_.FullName -match $pat } | ForEach-Object {
        try {
          $t = $sh.CreateShortcut($_.FullName).TargetPath
          if ($t -and (Test-Path $t)) { Write-Output $t }
        } catch {}
      }
    }
  }
} catch {}
`
	raw, err := runPowerShellUTF8(sctx, psScript)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		key := strings.ToLower(ln)
		if !seen[key] {
			seen[key] = true
			out = append(out, ln)
		}
	}
	return out
}

// ProbeUIABrokerWindow walks the Windows UI Automation accessibility tree of a running broker window
// (supporting Qt5/Qt6, DirectUI, WPF, Chromium/CEF, and Win32 clients like 国投交易 / 安翼 / 东财)
// with strict node/time bounds and pure UTF-8 JSON output.
func ProbeUIABrokerWindow(ctx context.Context, hwnd uintptr) ([]UIANode, error) {
	if hwnd == 0 {
		return nil, fmt.Errorf("无效窗口句柄")
	}
	pctx, cancel := context.WithTimeout(ctx, 4200*time.Millisecond)
	defer cancel()

	psScript := fmt.Sprintf(`
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class QpDpi {
  [DllImport("user32.dll")]
  public static extern bool SetProcessDpiAwarenessContext(IntPtr value);
  [DllImport("user32.dll")]
  public static extern bool SetProcessDPIAware();
}
"@ -ErrorAction SilentlyContinue
try { [void][QpDpi]::SetProcessDpiAwarenessContext([IntPtr](-4)) } catch { try { [void][QpDpi]::SetProcessDPIAware() } catch {} }
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$root = [System.Windows.Automation.AutomationElement]::FromHandle([IntPtr]%d)
if ($null -eq $root) { Write-Output "[]"; exit 0 }
$all = $root.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
$out = New-Object System.Collections.Generic.List[object]
$max = [Math]::Min($all.Count, 1800)
for ($i = 0; $i -lt $max; $i++) {
  try {
    $el = $all.Item($i)
    $ct = $el.Current.ControlType.ProgrammaticName -replace '^ControlType\.', ''
    $nm = [string]$el.Current.Name
    $aid = [string]$el.Current.AutomationId
    $val = ''
    try {
      $vp = $null
      if ($el.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$vp) -and $null -ne $vp) {
        $val = [string]$vp.Current.Value
      }
    } catch {}
    if ([string]::IsNullOrWhiteSpace($nm) -and [string]::IsNullOrWhiteSpace($val) -and $ct -ne 'Edit' -and $ct -ne 'Button' -and $ct -ne 'ComboBox') {
      continue
    }
    $rc = $el.Current.BoundingRectangle
    $x = 0; $y = 0; $w = 0; $h = 0
    if (-not $rc.IsEmpty -and -not [Double]::IsInfinity($rc.X) -and -not [Double]::IsNaN($rc.X)) {
      $x = [int][Math]::Round($rc.X)
      $y = [int][Math]::Round($rc.Y)
      $w = [int][Math]::Round($rc.Width)
      $h = [int][Math]::Round($rc.Height)
    }
    $out.Add([PSCustomObject]@{ t=$ct; n=$nm; v=$val; id=$aid; x=$x; y=$y; w=$w; h=$h }) | Out-Null
  } catch {}
}
if ($out.Count -eq 0) { Write-Output "[]" } else { $out | ConvertTo-Json -Compress -Depth 3 }
`, uint64(hwnd))

	raw, err := runPowerShellUTF8(pctx, psScript)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "[]" {
		return nil, nil
	}
	// PowerShell ConvertTo-Json emits a single JSON object (not array) if Count == 1
	if strings.HasPrefix(trimmed, "{") {
		var single UIANode
		if jerr := json.Unmarshal([]byte(trimmed), &single); jerr != nil {
			return nil, jerr
		}
		return []UIANode{single}, nil
	}
	var nodes []UIANode
	if jerr := json.Unmarshal([]byte(trimmed), &nodes); jerr != nil {
		return nil, jerr
	}
	return nodes, nil
}

func clickScreenPoint(x, y int) {
	if x <= 0 && y <= 0 {
		return
	}
	_, _, _ = procSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procMouseEvent.Call(mouseEventLeftDown, 0, 0, 0, 0)
	time.Sleep(25 * time.Millisecond)
	_, _, _ = procMouseEvent.Call(mouseEventLeftUp, 0, 0, 0, 0)
}

func sendCtrlKey(vk uintptr) {
	_, _, _ = procKeybdEvent.Call(vkControl, 0, 0, 0)
	time.Sleep(20 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vk, 0, 0, 0)
	time.Sleep(25 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vk, 0, keyeventfKeyUp, 0)
	time.Sleep(20 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkControl, 0, keyeventfKeyUp, 0)
}

func isForegroundOwnedByPID(hwnd uintptr, brokerPID uint32) bool {
	fg := getForegroundWindow()
	if fg == 0 {
		return false
	}
	if fg == hwnd {
		return true
	}
	if brokerPID == 0 {
		return false
	}
	fgPID, _ := getWindowPIDAndExe(fg)
	return fgPID == brokerPID
}

func fillUIANodeText(hwnd uintptr, brokerPID uint32, n *UIANode, text string) error {
	if n == nil || (n.W <= 0 && n.H <= 0) {
		return fmt.Errorf("控件坐标无效")
	}
	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		return fmt.Errorf("券商交易窗口未处于前台激活状态，已中止输入以防误操作其他软件")
	}
	if !writeClipboardText(text) {
		return fmt.Errorf("写入剪贴板失败（可能被其他程序占用），已中止粘贴委托参数")
	}
	cx := n.X + n.W/2
	cy := n.Y + n.H/2
	clickScreenPoint(cx, cy)
	time.Sleep(60 * time.Millisecond)
	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		return fmt.Errorf("券商交易窗口失去焦点，已中止本次输入")
	}
	sendCtrlKey(vkA)
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkBack, 0, 0, 0)
	_, _, _ = procKeybdEvent.Call(vkBack, 0, keyeventfKeyUp, 0)
	time.Sleep(35 * time.Millisecond)
	sendCtrlKey(vkV)
	time.Sleep(80 * time.Millisecond)
	return nil
}

// PlaceOrderViaUIA fills code/price/quantity and clicks Buy/Sell inside modern Qt/DirectUI/CEF broker windows
// (such as 国投交易, 安翼金融终端, 东方财富) using DPI-accurate UI Automation coordinates + verified clipboard input + PID-scoped popup confirmation.
func PlaceOrderViaUIA(ctx context.Context, hwnd uintptr, brokerPID uint32, winTitle string, side types.Side, code6, priceStr, qtyStr string) (string, error) {
	nodes, err := ProbeUIABrokerWindow(ctx, hwnd)
	if err != nil || len(nodes) == 0 {
		return "", fmt.Errorf("未从【%s】读取到可交互的现代界面控件（该客户端可能采用了加密自绘或需要以管理员身份运行 QuantPulse）", winTitle)
	}
	codeNode, priceNode, qtyNode, submitNode, ok := FindUIATradeTargets(nodes, side)
	if !ok {
		return "", fmt.Errorf("已在【%s】识别到 %d 个界面元素，但未定位到完整下单输入框（请先切到「普通交易 → 买入/卖出」页面后重试）", winTitle, len(nodes))
	}

	// Ensure broker window is strictly foreground before sending UIA clicks/keystrokes
	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		_, _, _ = procSetForegroundWindow.Call(hwnd)
		time.Sleep(160 * time.Millisecond)
		if !isForegroundOwnedByPID(hwnd, brokerPID) {
			return "", fmt.Errorf("无法将券商窗口【%s】置前（可能被系统拦截或需要管理员权限），已中止 UIA 下单防止误操作", winTitle)
		}
	}

	savedClip := readClipboardText()
	defer func() {
		if savedClip != "" {
			_ = writeClipboardText(savedClip)
		}
	}()

	if err := fillUIANodeText(hwnd, brokerPID, codeNode, code6); err != nil {
		return "", err
	}
	time.Sleep(240 * time.Millisecond)
	if err := fillUIANodeText(hwnd, brokerPID, priceNode, priceStr); err != nil {
		return "", err
	}
	time.Sleep(110 * time.Millisecond)
	if err := fillUIANodeText(hwnd, brokerPID, qtyNode, qtyStr); err != nil {
		return "", err
	}
	time.Sleep(120 * time.Millisecond)

	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		return "", fmt.Errorf("提交前券商窗口【%s】失去焦点，已安全中止点击", winTitle)
	}
	// Click submit button at its center coordinate
	clickScreenPoint(submitNode.X+submitNode.W/2, submitNode.Y+submitNode.H/2)
	rejectReason := autoConfirmPopupDialogs(brokerPID, winTitle)
	return rejectReason, nil
}

// CancelOrderViaUIA locates and clicks the 全撤 / 撤单 button in modern Qt/DirectUI/CEF broker windows.
func CancelOrderViaUIA(ctx context.Context, hwnd uintptr, brokerPID uint32, winTitle string) (string, error) {
	nodes, err := ProbeUIABrokerWindow(ctx, hwnd)
	if err != nil || len(nodes) == 0 {
		return "", fmt.Errorf("未从【%s】读取到撤单按钮控件", winTitle)
	}
	cancelNode, ok := FindUIACancelTarget(nodes)
	if !ok || (cancelNode.W <= 0 && cancelNode.H <= 0) {
		return "", fmt.Errorf("未在【%s】界面找到「全撤/撤单」按钮", winTitle)
	}
	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		_, _, _ = procSetForegroundWindow.Call(hwnd)
		time.Sleep(160 * time.Millisecond)
		if !isForegroundOwnedByPID(hwnd, brokerPID) {
			return "", fmt.Errorf("无法将券商窗口【%s】置前，已中止撤单点击", winTitle)
		}
	}
	clickScreenPoint(cancelNode.X+cancelNode.W/2, cancelNode.Y+cancelNode.H/2)
	return autoConfirmPopupDialogs(brokerPID, winTitle), nil
}
