//go:build windows

package broker

import (
	"context"
	"fmt"
	"math"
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
//   - 券商独立下单端 / 通达信交易端 (Tc.exe / TdxW.exe)
//
// Reads live cash & holdings directly from Win32 controls/grid and dispatches unattended BUY/SELL orders.

var (
	win32Mu sync.Mutex

	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procEnumChildWindows         = modUser32.NewProc("EnumChildWindows")
	procGetWindowTextW           = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = modUser32.NewProc("GetWindowTextLengthW")
	procGetClassNameW            = modUser32.NewProc("GetClassNameW")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procGetDlgCtrlID             = modUser32.NewProc("GetDlgCtrlID")
	procGetDlgItem               = modUser32.NewProc("GetDlgItem")
	procSendMessageW             = modUser32.NewProc("SendMessageW")
	procPostMessageW             = modUser32.NewProc("PostMessageW")
	procSetForegroundWindow      = modUser32.NewProc("SetForegroundWindow")
	procShowWindow               = modUser32.NewProc("ShowWindow")
	procKeybdEvent               = modUser32.NewProc("keybd_event")
	procOpenClipboard            = modUser32.NewProc("OpenClipboard")
	procCloseClipboard           = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard           = modUser32.NewProc("EmptyClipboard")
	procGetClipboardData         = modUser32.NewProc("GetClipboardData")
	procGlobalLock               = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock             = modKernel32.NewProc("GlobalUnlock")
)

const (
	wmGetText       = 0x000D
	wmGetTextLength = 0x000E
	wmSetText       = 0x000C
	wmKeyDown       = 0x0100
	wmKeyUp         = 0x0101
	wmCommand       = 0x0111
	bmClick         = 0x00F5

	vkReturn  = 0x0D
	vkControl = 0x11
	vkF1      = 0x70
	vkF2      = 0x71
	vkF3      = 0x72
	vkF4      = 0x73
	vkF5      = 0x74
	vkC       = 0x43

	keyeventfKeyUp = 0x0002
	swRestore      = 9
	cfUnicodeText  = 13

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

// NativeWin32BrokerInfo describes an active logged-in desktop broker trading window discovered on Windows.
type NativeWin32BrokerInfo struct {
	Found       bool   `json:"found"`
	HWND        uintptr `json:"-"`
	WindowTitle string `json:"windowTitle"`
	ClientKind  string `json:"clientKind"` // ths_xiadan | tdx_client
}

func getWindowText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		// Fallback to WM_GETTEXT for child edit/static controls
		n, _, _ = procSendMessageW.Call(hwnd, wmGetTextLength, 0, 0)
		if n == 0 {
			return ""
		}
		buf := make([]uint16, n+2)
		procSendMessageW.Call(hwnd, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
		return syscall.UTF16ToString(buf)
	}
	buf := make([]uint16, n+2)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func getClassName(hwnd uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func setControlText(hwnd uintptr, text string) {
	u16, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	procSendMessageW.Call(hwnd, wmSetText, 0, uintptr(unsafe.Pointer(u16)))
}

func findChildByCtrlID(root uintptr, targetID int) uintptr {
	if h, _, _ := procGetDlgItem.Call(root, uintptr(targetID)); h != 0 {
		return h
	}
	var found uintptr
	cb := syscall.NewCallback(func(child uintptr, _ uintptr) uintptr {
		id, _, _ := procGetDlgCtrlID.Call(child)
		if int(id) == targetID {
			found = child
			return 0
		}
		return 1
	})
	procEnumChildWindows.Call(root, cb, 0)
	return found
}

func findChildByTitle(root uintptr, keywords []string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(child uintptr, _ uintptr) uintptr {
		txt := strings.TrimSpace(getWindowText(child))
		for _, kw := range keywords {
			if kw != "" && strings.Contains(txt, kw) {
				found = child
				return 0
			}
		}
		return 1
	})
	procEnumChildWindows.Call(root, cb, 0)
	return found
}

func sendHotkey(hwnd uintptr, vk uintptr) {
	procPostMessageW.Call(hwnd, wmKeyDown, vk, 0)
	time.Sleep(35 * time.Millisecond)
	procPostMessageW.Call(hwnd, wmKeyUp, vk, 0)
}

func sendCtrlC() {
	procKeybdEvent.Call(vkControl, 0, 0, 0)
	time.Sleep(25 * time.Millisecond)
	procKeybdEvent.Call(vkC, 0, 0, 0)
	time.Sleep(35 * time.Millisecond)
	procKeybdEvent.Call(vkC, 0, keyeventfKeyUp, 0)
	time.Sleep(25 * time.Millisecond)
	procKeybdEvent.Call(vkControl, 0, keyeventfKeyUp, 0)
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
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(hMem)

	// Read null-terminated UTF-16 string safely (max 512 KB)
	const maxUnits = 262144
	var units []uint16
	for i := 0; i < maxUnits; i++ {
		ch := *(*uint16)(unsafe.Pointer(ptr + uintptr(i)*2))
		if ch == 0 {
			break
		}
		units = append(units, ch)
	}
	return string(utf16.Decode(units))
}

func clearClipboard() {
	if r, _, _ := procOpenClipboard.Call(0); r != 0 {
		procEmptyClipboard.Call()
		procCloseClipboard.Call()
	}
}

func autoConfirmPopupDialogs(parentTitle string) {
	// Dismiss standard broker entrust confirmation / notification dialogs automatically
	for attempt := 0; attempt < 4; attempt++ {
		time.Sleep(180 * time.Millisecond)
		var dialogHWND uintptr
		cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return 1
			}
			cls := getClassName(hwnd)
			title := strings.TrimSpace(getWindowText(hwnd))
			if cls == "#32770" && (strings.Contains(title, "委托") || strings.Contains(title, "提示") || strings.Contains(title, "确认") || title == "" || title == parentTitle) {
				dialogHWND = hwnd
				return 0
			}
			return 1
		})
		procEnumWindows.Call(cb, 0)
		if dialogHWND == 0 {
			continue
		}
		if btn := findChildByTitle(dialogHWND, []string{"是(Y)", "确定", "确认", "是(&Y)"}); btn != 0 {
			procSendMessageW.Call(btn, bmClick, 0, 0)
		} else {
			sendHotkey(dialogHWND, vkReturn)
		}
	}
}

// DetectNativeWin32Broker scans visible Windows top-level windows for a logged-in 同花顺 (xiadan.exe) or 券商通达信 trading terminal.
func DetectNativeWin32Broker() NativeWin32BrokerInfo {
	var best NativeWin32BrokerInfo
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		title := strings.TrimSpace(getWindowText(hwnd))
		if title == "" {
			return 1
		}
		if strings.Contains(title, "网上股票交易系统") || strings.Contains(title, "同花顺") && strings.Contains(title, "交易") {
			best = NativeWin32BrokerInfo{Found: true, HWND: hwnd, WindowTitle: title, ClientKind: "ths_xiadan"}
			return 0
		}
		if strings.Contains(title, "通达信网上交易") || strings.Contains(title, "智远一户通") || strings.Contains(title, "国投证券") && strings.Contains(title, "交易") {
			if !best.Found {
				best = NativeWin32BrokerInfo{Found: true, HWND: hwnd, WindowTitle: title, ClientKind: "tdx_client"}
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return best
}

// NativeWin32ReadPortfolio reads real cash, total equity, and live stock positions directly from the active Windows broker client.
func NativeWin32ReadPortfolio(ctx context.Context, brokerID, brokerLabel string) (types.AccountSnapshot, []types.Position, error) {
	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32Broker()
	if !info.Found {
		return types.AccountSnapshot{}, nil, fmt.Errorf("未检测到已登录的同花顺/券商独立下单窗口，请先打开并登录您的券商交易端（如免费同花顺电脑版登录国投证券）")
	}

	procShowWindow.Call(info.HWND, swRestore)
	procSetForegroundWindow.Call(info.HWND)
	sendHotkey(info.HWND, vkF4) // F4 = 资金股票
	time.Sleep(180 * time.Millisecond)
	sendHotkey(info.HWND, vkF5) // F5 = 刷新真实资金与持仓
	time.Sleep(260 * time.Millisecond)

	parseCtrlFloat := func(ctrlID int) float64 {
		h := findChildByCtrlID(info.HWND, ctrlID)
		if h == 0 {
			return 0
		}
		txt := strings.ReplaceAll(strings.TrimSpace(getWindowText(h)), ",", "")
		v, _ := strconv.ParseFloat(txt, 64)
		return v
	}

	cash := parseCtrlFloat(thsCtrlAvailCash)
	if cash <= 0 {
		cash = parseCtrlFloat(thsCtrlFundBal)
	}
	mv := parseCtrlFloat(thsCtrlMarketVal)
	equity := parseCtrlFloat(thsCtrlTotalAsset)

	// Read holdings grid via Ctrl+C on the grid control (zero Python / zero OCR)
	var positions []types.Position
	if grid := findChildByCtrlID(info.HWND, thsCtrlGridList); grid != 0 {
		clearClipboard()
		procSetForegroundWindow.Call(info.HWND)
		procSendMessageW.Call(grid, 0x0007 /* WM_SETFOCUS */, 0, 0)
		time.Sleep(90 * time.Millisecond)
		sendCtrlC()
		time.Sleep(200 * time.Millisecond)
		tsv := readClipboardText()
		positions = parseWin32HoldingsTSV(brokerID, tsv)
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
		brokerLabel = info.WindowTitle
	}
	var unreal float64
	for _, p := range positions {
		unreal += p.UnrealizedPnL
	}
	acct := types.AccountSnapshot{
		BrokerID:      brokerID,
		BrokerName:    brokerLabel + " [原生直连实盘]",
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
	return acct, positions, nil
}

// NativeWin32PlaceOrder executes an unattended real A-share BUY/SELL order directly via Windows broker controls.
func NativeWin32PlaceOrder(ctx context.Context, brokerID string, req types.OrderRequest, refPrice float64) (types.Order, error) {
	win32Mu.Lock()
	defer win32Mu.Unlock()

	info := DetectNativeWin32Broker()
	if !info.Found {
		return types.Order{}, fmt.Errorf("未检测到已登录的同花顺/券商独立下单窗口，无法自动下单")
	}

	sym := strings.ToLower(strings.TrimSpace(req.Symbol))
	code6 := sym
	if len(code6) > 6 {
		code6 = code6[len(code6)-6:]
	}
	qty := math.Floor(req.Quantity/100.0) * 100.0
	if qty < 100 {
		return types.Order{}, fmt.Errorf("A股实盘最小委托数量为 100 股（当前 %.0f 股）", req.Quantity)
	}

	// For unattended MARKET execution on A-share desktop terminals, apply aggressive 0.5% marketable limit price so order fills immediately
	px := req.Price
	if px <= 0 {
		px = refPrice
	}
	if req.Type == types.OrderMarket && px > 0 {
		if req.Side == types.SideBuy {
			px = math.Round(px*1.005*100) / 100
		} else {
			px = math.Round(px*0.995*100) / 100
		}
	}
	if px <= 0 {
		return types.Order{}, fmt.Errorf("缺少有效委托参考价，无法提交实盘委托")
	}

	procShowWindow.Call(info.HWND, swRestore)
	procSetForegroundWindow.Call(info.HWND)
	if req.Side == types.SideBuy {
		sendHotkey(info.HWND, vkF1) // F1 买入
	} else {
		sendHotkey(info.HWND, vkF2) // F2 卖出
	}
	time.Sleep(200 * time.Millisecond)

	codeEdit := findChildByCtrlID(info.HWND, thsCtrlStockCode)
	priceEdit := findChildByCtrlID(info.HWND, thsCtrlPrice)
	qtyEdit := findChildByCtrlID(info.HWND, thsCtrlQuantity)
	submitBtn := findChildByCtrlID(info.HWND, thsCtrlSubmitBtn)
	if codeEdit == 0 || priceEdit == 0 || qtyEdit == 0 || submitBtn == 0 {
		return types.Order{}, fmt.Errorf("当前券商下单窗口控件未处于交易面板（请保持同花顺独立下单处于主界面且未锁屏）")
	}

	setControlText(codeEdit, code6)
	time.Sleep(180 * time.Millisecond)
	setControlText(priceEdit, fmt.Sprintf("%.2f", px))
	time.Sleep(90 * time.Millisecond)
	setControlText(qtyEdit, fmt.Sprintf("%.0f", qty))
	time.Sleep(90 * time.Millisecond)
	procSendMessageW.Call(submitBtn, bmClick, 0, 0)

	// Automatically confirm the entrust popup & dismiss completion alert (zero human clicks!)
	autoConfirmPopupDialogs(info.WindowTitle)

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
		AvgFillPrice:  px,
		Status:        types.OrderSubmitted,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func parseWin32HoldingsTSV(brokerID, tsv string) []types.Position {
	lines := strings.Split(strings.ReplaceAll(tsv, "\r\n", "\n"), "\n")
	if len(lines) < 2 {
		return []types.Position{}
	}
	headers := strings.Split(strings.TrimSpace(lines[0]), "\t")
	colIdx := func(names ...string) int {
		for i, h := range headers {
			ht := strings.TrimSpace(h)
			for _, n := range names {
				if strings.Contains(ht, n) {
					return i
				}
			}
		}
		return -1
	}
	iCode := colIdx("证券代码", "股票代码", "代码")
	iQty := colIdx("股票余额", "当前持仓", "持仓数量", "证券数量")
	iAvail := colIdx("可用余额", "可用数量", "可卖数量")
	iCost := colIdx("成本价", "参考成本")
	iPrice := colIdx("市价", "当前价", "最新价")
	iMV := colIdx("市值", "最新市值")
	if iCode < 0 || iQty < 0 {
		return []types.Position{}
	}

	var out []types.Position
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		getCol := func(idx int) string {
			if idx < 0 || idx >= len(cols) {
				return ""
			}
			return strings.TrimSpace(cols[idx])
		}
		rawCode := getCol(iCode)
		if len(rawCode) < 6 {
			continue
		}
		sym := NormalizeHoldingSymbol(rawCode)
		qty, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iQty), ",", ""), 64)
		if qty <= 0 {
			continue
		}
		avail, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iAvail), ",", ""), 64)
		cost, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iCost), ",", ""), 64)
		price, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iPrice), ",", ""), 64)
		mv, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iMV), ",", ""), 64)
		if mv <= 0 && price > 0 {
			mv = qty * price
		}
		out = append(out, types.Position{
			BrokerID:      brokerID,
			Symbol:        sym,
			Market:        types.MarketCNStock,
			Quantity:      qty,
			AvailableQty:  avail,
			AvgCost:       cost,
			CurrentPrice:  price,
			MarketValue:   mv,
			UnrealizedPnL: (price - cost) * qty,
		})
	}
	return out
}
