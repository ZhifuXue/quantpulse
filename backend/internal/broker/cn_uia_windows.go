//go:build windows

package broker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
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
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return outBuf.Bytes(), fmt.Errorf("Windows UIA 探测超时")
		}
		errMsg := strings.TrimSpace(errBuf.String())
		if errMsg != "" {
			errMsg = strings.ReplaceAll(errMsg, "\r", " ")
			errMsg = strings.ReplaceAll(errMsg, "\n", " ")
			if r := []rune(errMsg); len(r) > 160 {
				errMsg = string(r[:160]) + "..."
			}
			return outBuf.Bytes(), fmt.Errorf("%v (%s)", err, errMsg)
		}
		return outBuf.Bytes(), err
	}
	return outBuf.Bytes(), nil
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

type uiaProbeRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type uiaProbeEnvelope struct {
	Root  uiaProbeRect    `json:"root"`
	Nodes json.RawMessage `json:"nodes"`
}

// ProbeUIABrokerWindow walks the Windows UI Automation accessibility tree of a running broker window
// (full mode: portfolio summary + holdings grid + trade form) with zero runtime C# compilation (no csc.exe!),
// bounded live-tick-safe TreeWalker BFS, automatic RawViewWalker fallback, and Per-Monitor-V2 DPI rescaling in Go.
func ProbeUIABrokerWindow(ctx context.Context, hwnd uintptr) ([]UIANode, error) {
	return probeUIABrokerWindow(ctx, hwnd, false)
}

// ProbeUIATradeWindow performs a fast (~250-500ms) UIA BFS focused on the Buy/Sell order form and action buttons,
// skipping DataGrid/Table/List subtrees so live-ticking market quotes and holdings grids never stall order placement.
func ProbeUIATradeWindow(ctx context.Context, hwnd uintptr) ([]UIANode, error) {
	return probeUIABrokerWindow(ctx, hwnd, true)
}

func probeUIABrokerWindow(ctx context.Context, hwnd uintptr, tradeOnly bool) ([]UIANode, error) {
	if hwnd == 0 {
		return nil, fmt.Errorf("无效窗口句柄")
	}
	timeout := 11000 * time.Millisecond
	if tradeOnly {
		timeout = 9500 * time.Millisecond
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	skipHeavy := "$false"
	maxVis, maxEmit, maxDepth := 1800, 1400, 14
	if tradeOnly {
		skipHeavy = "$true"
		maxVis, maxEmit, maxDepth = 300, 220, 10
	}

	psScript := fmt.Sprintf(`
$ErrorActionPreference = 'SilentlyContinue'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$root = [System.Windows.Automation.AutomationElement]::FromHandle([IntPtr]%d)
if ($null -eq $root) { Write-Output '{"root":{"x":0,"y":0,"w":0,"h":0},"nodes":[]}'; exit 0 }
$rootRect = @{ x=0; y=0; w=0; h=0 }
try {
  $rrc = $root.Current.BoundingRectangle
  if (-not $rrc.IsEmpty -and -not [Double]::IsInfinity($rrc.X) -and -not [Double]::IsNaN($rrc.X)) {
    $rootRect = @{ x=[int][Math]::Round($rrc.X); y=[int][Math]::Round($rrc.Y); w=[int][Math]::Round($rrc.Width); h=[int][Math]::Round($rrc.Height) }
  }
} catch {}

$cr = New-Object System.Windows.Automation.CacheRequest
$cr.TreeScope = [System.Windows.Automation.TreeScope]::Element
$cr.Add([System.Windows.Automation.AutomationElement]::ControlTypeProperty)
$cr.Add([System.Windows.Automation.AutomationElement]::NameProperty)
$cr.Add([System.Windows.Automation.AutomationElement]::AutomationIdProperty)
$cr.Add([System.Windows.Automation.AutomationElement]::BoundingRectangleProperty)
$cr.Add([System.Windows.Automation.AutomationElement]::IsKeyboardFocusableProperty)

$out = New-Object System.Collections.Generic.List[object]
$interactiveTypes = @('Edit','ComboBox','Spinner','Document','Custom','Pane','Button','TabItem')

function Invoke-UiaWalk($walker, [int]$maxV, [int]$maxE, [int]$maxD, [bool]$skipHeavyGrids) {
  $q = New-Object System.Collections.Queue
  $q.Enqueue(@($root, 0))
  $visited = 0
  $scope = $cr.Activate()
  try {
    while ($q.Count -gt 0 -and $visited -lt $maxV -and $out.Count -lt $maxE) {
      $pair = $q.Dequeue()
      $cur = $pair[0]
      $depth = [int]$pair[1]
      $child = $null
      try { $child = $walker.GetFirstChild($cur) } catch { $child = $null }
      while ($null -ne $child -and $visited -lt $maxV -and $out.Count -lt $maxE) {
        $visited++
        $ct = ''
        $nm = ''
        $aid = ''
        $val = ''
        $foc = $false
        $hasVP = $false
        $hasIP = $false
        $x = 0; $y = 0; $w = 0; $h = 0
        $skipSub = $false
        try {
          $ct = $child.Cached.ControlType.ProgrammaticName -replace '^ControlType\.', ''
          $nm = [string]$child.Cached.Name
          $aid = [string]$child.Cached.AutomationId
          $foc = [bool]$child.Cached.IsKeyboardFocusable
          if ($ct -eq 'MenuBar' -or $ct -eq 'ScrollBar' -or $ct -eq 'TitleBar' -or $ct -eq 'StatusBar') {
            $skipSub = $true
          } elseif ($skipHeavyGrids -and ($ct -eq 'DataGrid' -or $ct -eq 'Table' -or $ct -eq 'List')) {
            $skipSub = $true
          }
          $rc = $child.Cached.BoundingRectangle
          if (-not $rc.IsEmpty -and -not [Double]::IsInfinity($rc.X) -and -not [Double]::IsNaN($rc.X)) {
            $x = [int][Math]::Round($rc.X)
            $y = [int][Math]::Round($rc.Y)
            $w = [int][Math]::Round($rc.Width)
            $h = [int][Math]::Round($rc.Height)
          }
          if ($ct -eq 'Edit' -or $ct -eq 'ComboBox' -or $ct -eq 'Spinner' -or $ct -eq 'Document' -or ($foc -and ($ct -eq 'Custom' -or $ct -eq 'Pane'))) {
            try {
              $vp = $null
              if ($child.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$vp) -and $null -ne $vp) {
                $hasVP = $true
                $val = [string]$vp.Current.Value
              }
            } catch {}
          }
          if ($ct -eq 'Button' -or ($interactiveTypes -contains $ct -and -not [string]::IsNullOrWhiteSpace($nm))) {
            if ($ct -eq 'Button') { $hasIP = $true }
          }
          $keep = (-not [string]::IsNullOrWhiteSpace($nm)) -or (-not [string]::IsNullOrWhiteSpace($val)) -or $hasVP -or $hasIP -or $foc -or ($ct -eq 'Edit') -or ($ct -eq 'Button') -or ($ct -eq 'ComboBox') -or ($ct -eq 'Spinner')
          if ($keep -and -not ($ct -eq 'ScrollBar' -or $ct -eq 'Thumb')) {
            $out.Add([PSCustomObject]@{ t=$ct; n=$nm; v=$val; id=$aid; x=$x; y=$y; w=$w; h=$h; f=$foc; vp=$hasVP; ip=$hasIP }) | Out-Null
          }
        } catch {}
        if (-not $skipSub -and $depth -lt $maxD) {
          $q.Enqueue(@($child, ($depth + 1)))
        }
        try { $child = $walker.GetNextSibling($child) } catch { $child = $null }
      }
    }
  } finally {
    if ($null -ne $scope) { $scope.Dispose() }
  }
}

Invoke-UiaWalk ([System.Windows.Automation.TreeWalker]::ControlViewWalker) %d %d %d %s
if ($out.Count -lt 4) {
  Invoke-UiaWalk ([System.Windows.Automation.TreeWalker]::RawViewWalker) 260 180 10 %s
}

$res = @{ root=$rootRect; nodes=@($out.ToArray()) }
$res | ConvertTo-Json -Compress -Depth 4
`, uint64(hwnd), maxVis, maxEmit, maxDepth, skipHeavy, skipHeavy)

	raw, err := runPowerShellUTF8(pctx, psScript)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "[]" {
		return nil, nil
	}
	if idx := strings.Index(trimmed, "{"); idx > 0 {
		trimmed = trimmed[idx:]
	}

	var env uiaProbeEnvelope
	if jerr := json.Unmarshal([]byte(trimmed), &env); jerr != nil {
		return nil, fmt.Errorf("解析 UIA 控件树失败: %w", jerr)
	}
	nodesRaw := strings.TrimSpace(string(env.Nodes))
	if nodesRaw == "" || nodesRaw == "null" || nodesRaw == "[]" {
		return nil, nil
	}
	var nodes []UIANode
	if strings.HasPrefix(nodesRaw, "{") {
		var single UIANode
		if jerr := json.Unmarshal([]byte(nodesRaw), &single); jerr != nil {
			return nil, jerr
		}
		nodes = []UIANode{single}
	} else {
		if jerr := json.Unmarshal([]byte(nodesRaw), &nodes); jerr != nil {
			return nil, jerr
		}
	}

	// Rescale coordinates from PowerShell logical DPI space onto Go's Per-Monitor-V2 physical GetWindowRect!
	if physX, physY, physW, physH, okRect := getWindowRect(hwnd); okRect && env.Root.W > 0 && env.Root.H > 0 {
		nodes = RescaleUIANodesToPhysicalRect(nodes, env.Root.X, env.Root.Y, env.Root.W, env.Root.H, physX, physY, physW, physH)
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
	cx, cy := UIAClickPointForInput(n)
	clickScreenPoint(cx, cy)
	time.Sleep(65 * time.Millisecond)
	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		return fmt.Errorf("券商交易窗口失去焦点，已中止本次输入")
	}
	sendCtrlKey(vkA)
	time.Sleep(35 * time.Millisecond)
	_, _, _ = procKeybdEvent.Call(vkBack, 0, 0, 0)
	_, _, _ = procKeybdEvent.Call(vkBack, 0, keyeventfKeyUp, 0)
	time.Sleep(35 * time.Millisecond)
	sendCtrlKey(vkV)
	time.Sleep(85 * time.Millisecond)
	return nil
}

// PlaceOrderViaUIA fills code/price/quantity and clicks Buy/Sell inside modern Qt/DirectUI/CEF broker windows.
func PlaceOrderViaUIA(ctx context.Context, hwnd uintptr, brokerPID uint32, winTitle string, side types.Side, code6, priceStr, qtyStr string) (string, error) {
	return PlaceOrderViaUIAWithNodes(ctx, hwnd, brokerPID, winTitle, side, code6, priceStr, qtyStr, nil, "", nil)
}

// PlaceOrderViaUIAWithNodes executes an order via Windows UI Automation using optional silently pre-probed nodes,
// supports automatic Buy/Sell side-tab switching, DPI-accurate input clicks, PID-scoped popup confirmation
// (supporting classic #32770, Qt/DirectUI top-level popups, and in-window overlays), and honest diagnostic errors.
func PlaceOrderViaUIAWithNodes(
	ctx context.Context,
	hwnd uintptr,
	brokerPID uint32,
	winTitle string,
	side types.Side,
	code6, priceStr, qtyStr string,
	preNodes []UIANode,
	win32Diag string,
	preProbeErr error,
) (string, error) {
	nodes := preNodes
	probeErr := preProbeErr
	if len(nodes) == 0 && probeErr == nil {
		nodes, probeErr = ProbeUIATradeWindow(ctx, hwnd)
	}
	if len(nodes) == 0 {
		if probeErr != nil {
			diag := ""
			if win32Diag != "" {
				diag = "；Win32可见控件=" + win32Diag
			}
			return "", fmt.Errorf("探测【%s】下单控件时异常（%v%s），已暂停重复跳转防打扰；请保持客户端处于「普通交易→买入/卖出」页面，或改用免费同花顺电脑版 / miniQMT 稳定全自动托管", winTitle, probeErr, diag)
		}
		diag := ""
		if win32Diag != "" {
			diag = "，Win32可见控件=" + win32Diag
		}
		return "", fmt.Errorf("未从【%s】读取到可交互的现代界面控件（UIA节点=0%s；该客户端可能采用了加密自绘保护或需要管理员权限，建议改用免费同花顺电脑版登录同一资金账号或开通 miniQMT）", winTitle, diag)
	}

	codeNode, priceNode, qtyNode, submitNode, ok := FindUIATradeTargets(nodes, side)
	if !ok {
		// If the panel is currently on the opposite side tab (e.g. 买入 tab when we need SELL, or 持仓 tab),
		// switch side tab ONCE and re-probe!
		approxCodeY := 0
		if codeNode != nil {
			approxCodeY = codeNode.Y
		}
		if tabNode, hasTab := FindUIASideSwitchTab(nodes, side, approxCodeY); hasTab {
			if !isForegroundOwnedByPID(hwnd, brokerPID) {
				_, _, _ = procSetForegroundWindow.Call(hwnd)
				time.Sleep(150 * time.Millisecond)
			}
			if isForegroundOwnedByPID(hwnd, brokerPID) {
				clickScreenPoint(tabNode.X+tabNode.W/2, tabNode.Y+tabNode.H/2)
				time.Sleep(260 * time.Millisecond)
				if freshNodes, ferr := ProbeUIATradeWindow(ctx, hwnd); ferr == nil && len(freshNodes) > 0 {
					nodes = freshNodes
					codeNode, priceNode, qtyNode, submitNode, ok = FindUIATradeTargets(nodes, side)
				}
			}
		}
	}
	if !ok {
		missing := []string{}
		if codeNode == nil {
			missing = append(missing, "证券代码框")
		}
		if priceNode == nil {
			missing = append(missing, "委托价格框")
		}
		if qtyNode == nil {
			missing = append(missing, "委托数量框")
		}
		if submitNode == nil {
			missing = append(missing, "买入/卖出下单按钮")
		}
		return "", fmt.Errorf("已在【%s】识别到 %d 个界面元素，但仍缺少 %s（请确认客户端停留在「普通交易 → 买入/卖出」页面，或改用免费同花顺电脑版 / miniQMT）", winTitle, len(nodes), strings.Join(missing, "、"))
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
	time.Sleep(280 * time.Millisecond)
	if err := fillUIANodeText(hwnd, brokerPID, priceNode, priceStr); err != nil {
		return "", err
	}
	time.Sleep(120 * time.Millisecond)
	if err := fillUIANodeText(hwnd, brokerPID, qtyNode, qtyStr); err != nil {
		return "", err
	}
	time.Sleep(120 * time.Millisecond)

	if !isForegroundOwnedByPID(hwnd, brokerPID) {
		return "", fmt.Errorf("提交前券商窗口【%s】失去焦点，已安全中止点击", winTitle)
	}
	// Click submit button at its center coordinate
	clickScreenPoint(submitNode.X+submitNode.W/2, submitNode.Y+submitNode.H/2)
	rejectReason := autoConfirmPopupDialogs(ctx, hwnd, brokerPID, winTitle, true)
	return rejectReason, nil
}

// CancelOrderViaUIA locates and clicks the 全撤 / 撤单 button in modern Qt/DirectUI/CEF broker windows.
func CancelOrderViaUIA(ctx context.Context, hwnd uintptr, brokerPID uint32, winTitle string) (string, error) {
	nodes, err := ProbeUIATradeWindow(ctx, hwnd)
	if err != nil {
		return "", fmt.Errorf("探测【%s】撤单控件失败（%v）", winTitle, err)
	}
	if len(nodes) == 0 {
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
	return autoConfirmPopupDialogs(ctx, hwnd, brokerPID, winTitle, true), nil
}
