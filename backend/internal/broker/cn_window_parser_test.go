package broker

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"testing"
	"unicode/utf16"

	"quantpulse/internal/types"
)

func TestIsLikelyCNBrokerWindowAndExePath(t *testing.T) {
	mustMatch := []struct {
		title string
		path  string
	}{
		{"国投交易", `C:\Program Files (x86)\国投交易\Trade.exe`},
		{"国投交易", ""},
		{"国投交易 - 普通交易", `D:\SDIC\Client.exe`},
		{"安翼金融终端V8", `D:\Anyi\Main.exe`},
		{"国投证券通达信客户端", `C:\new_axzq\TdxW.exe`},
		{"", `D:\gtzq\Tc.exe`},
		{"网上股票交易系统5.0", `C:\同花顺软件\同花顺\xiadan.exe`},
		{"东方财富证券", `D:\EastMoney\mainfree.exe`},
		{"迅投极速交易终端 miniQMT", `C:\国投QMT\bin.x64\XtMiniQmt.exe`},
	}
	for _, tc := range mustMatch {
		if !IsLikelyCNBrokerWindow(tc.title, tc.path) {
			t.Fatalf("expected IsLikelyCNBrokerWindow(%q, %q) = true", tc.title, tc.path)
		}
	}

	mustReject := []struct {
		title string
		path  string
	}{
		{"国投证券官网 - Google Chrome", `C:\Program Files\Google\Chrome\Application\chrome.exe`},
		{"国投交易 - Microsoft Edge", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`},
		{"QuantPulse 脉动量化 — 国投证券", `C:\QuantPulse\QuantPulse.exe`},
		{"QuantPulse 脉动量化 — 国投交易", ""},
		{"记事本", `C:\Windows\System32\notepad.exe`},
	}
	for _, tc := range mustReject {
		if IsLikelyCNBrokerWindow(tc.title, tc.path) {
			t.Fatalf("expected IsLikelyCNBrokerWindow(%q, %q) = false", tc.title, tc.path)
		}
	}

	// DetectCNBrokerFromHint must map 国投交易 & 安翼 directly to guotou
	for _, hint := range []string{"国投交易", "安翼金融终端V8", `C:\new_axzq\TdxW.exe`, `D:\gtzq\Trade.exe`} {
		preset, ok := DetectCNBrokerFromHint(hint)
		if !ok || preset.ID != "guotou" {
			t.Fatalf("DetectCNBrokerFromHint(%q) = (%v, %q), want guotou", hint, ok, preset.ID)
		}
	}

	if !IsLikelyBrokerExePath(`C:\Program Files (x86)\国投交易\Trade.exe`) {
		t.Fatalf("expected 国投交易 Trade.exe to be accepted by IsLikelyBrokerExePath")
	}
	if IsLikelyBrokerExePath(`C:\Program Files (x86)\国投交易\QtWebEngineProcess_helper.exe`) {
		t.Fatalf("expected helper subprocess to be excluded by IsLikelyBrokerExePath")
	}
}

func TestParseUIAPortfolio_GuotouJiaoyiExactLayout(t *testing.T) {
	// Exact layout & numbers from the real Windows 国投交易 (安翼独立交易) client screenshot!
	nodes := []UIANode{
		// Left sidebar
		{ControlType: "Text", Name: "买入[F1]", X: 30, Y: 160, W: 80, H: 24},
		{ControlType: "Text", Name: "卖出[F2]", X: 30, Y: 195, W: 80, H: 24},
		{ControlType: "Text", Name: "撤单[F3]", X: 30, Y: 230, W: 80, H: 24},
		{ControlType: "Text", Name: "持仓/查询[F4]", X: 30, Y: 265, W: 100, H: 24},

		// Center order panel
		{ControlType: "Button", Name: "买入", X: 220, Y: 145, W: 100, H: 28}, // Top tab
		{ControlType: "Button", Name: "卖出", X: 325, Y: 145, W: 100, H: 28},
		{ControlType: "Text", Name: "证券代码", X: 220, Y: 195, W: 64, H: 22},
		{ControlType: "Edit", Name: "", AutomationID: "editCode", X: 295, Y: 192, W: 140, H: 28},
		{ControlType: "Text", Name: "限价市价", X: 220, Y: 255, W: 64, H: 22},
		{ControlType: "Edit", Name: "", AutomationID: "editPrice", X: 295, Y: 252, W: 140, H: 28},
		{ControlType: "Text", Name: "数量金额", X: 220, Y: 315, W: 64, H: 22},
		{ControlType: "Edit", Name: "", AutomationID: "editQty", X: 295, Y: 312, W: 140, H: 28},
		{ControlType: "Button", Name: "买入", X: 310, Y: 400, W: 130, H: 36}, // Actual submit button below qty!

		// Right-hand 账户简况 panel (spatial same-row key/value pairs)
		{ControlType: "Text", Name: "账户简况", X: 640, Y: 145, W: 70, H: 20},
		{ControlType: "Text", Name: "余额", X: 640, Y: 185, W: 40, H: 20},
		{ControlType: "Text", Name: "5000.60", X: 705, Y: 185, W: 75, H: 20},
		{ControlType: "Text", Name: "可用", X: 640, Y: 215, W: 40, H: 20},
		{ControlType: "Text", Name: "5000.60", X: 705, Y: 215, W: 75, H: 20},
		{ControlType: "Text", Name: "资产", X: 640, Y: 245, W: 40, H: 20},
		{ControlType: "Text", Name: "5314.60", X: 705, Y: 245, W: 75, H: 20},
		{ControlType: "Text", Name: "市值", X: 640, Y: 275, W: 40, H: 20},
		{ControlType: "Text", Name: "314.00", X: 705, Y: 275, W: 75, H: 20},
		{ControlType: "Text", Name: "盈亏", X: 640, Y: 305, W: 40, H: 20},
		{ControlType: "Text", Name: "-148.20", X: 705, Y: 305, W: 75, H: 20},
		{ControlType: "Text", Name: "仓位", X: 640, Y: 335, W: 40, H: 20},
		{ControlType: "Text", Name: "5.91%", X: 705, Y: 335, W: 75, H: 20},

		// Bottom holdings table buttons + headers + row
		{ControlType: "Button", Name: "撤买", X: 645, Y: 452, W: 48, H: 24},
		{ControlType: "Button", Name: "撤卖", X: 700, Y: 452, W: 48, H: 24},
		{ControlType: "Button", Name: "全撤", X: 755, Y: 452, W: 48, H: 24},

		{ControlType: "HeaderItem", Name: "市场", X: 250, Y: 490, W: 60, H: 22},
		{ControlType: "HeaderItem", Name: "证券代码", X: 330, Y: 490, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "证券名称", X: 410, Y: 490, W: 90, H: 22},
		{ControlType: "HeaderItem", Name: "证券总额", X: 510, Y: 490, W: 65, H: 22},
		{ControlType: "HeaderItem", Name: "可用数量", X: 585, Y: 490, W: 65, H: 22},
		{ControlType: "HeaderItem", Name: "参考成本价", X: 660, Y: 490, W: 75, H: 22},
		{ControlType: "HeaderItem", Name: "最新价", X: 745, Y: 490, W: 60, H: 22},
		{ControlType: "HeaderItem", Name: "总市值", X: 815, Y: 490, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "参考盈亏", X: 895, Y: 490, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "参考盈亏率", X: 975, Y: 490, W: 75, H: 22},

		{ControlType: "Text", Name: "深圳A", X: 250, Y: 522, W: 60, H: 22},
		{ControlType: "Text", Name: "159698", X: 330, Y: 522, W: 70, H: 22},
		{ControlType: "Text", Name: "粮食ETF鹏华", X: 410, Y: 522, W: 90, H: 22},
		{ControlType: "Text", Name: "400", X: 510, Y: 522, W: 65, H: 22},
		{ControlType: "Text", Name: "400", X: 585, Y: 522, W: 65, H: 22},
		{ControlType: "Text", Name: "1.156", X: 660, Y: 522, W: 75, H: 22},
		{ControlType: "Text", Name: "0.785", X: 745, Y: 522, W: 60, H: 22},
		{ControlType: "Text", Name: "314.00", X: 815, Y: 522, W: 70, H: 22},
		{ControlType: "Text", Name: "-148.20", X: 895, Y: 522, W: 70, H: 22},
		{ControlType: "Text", Name: "-32.06%", X: 975, Y: 522, W: 75, H: 22},
	}

	if !IsUIAWindowLoggedIn(nodes) {
		t.Fatalf("expected IsUIAWindowLoggedIn = true for 国投交易")
	}

	cash, hasCash, mv, hasMV, eq, hasEq, unreal, pos := ParseUIAPortfolio("ths", nodes)
	if !hasCash || math.Abs(cash-5000.60) > 1e-6 {
		t.Fatalf("cash = (%v, %.2f), want 5000.60", hasCash, cash)
	}
	if !hasEq || math.Abs(eq-5314.60) > 1e-6 {
		t.Fatalf("equity = (%v, %.2f), want 5314.60", hasEq, eq)
	}
	if !hasMV || math.Abs(mv-314.00) > 1e-6 {
		t.Fatalf("mv = (%v, %.2f), want 314.00", hasMV, mv)
	}
	if math.Abs(unreal-(-148.20)) > 1e-6 {
		t.Fatalf("unreal = %.2f, want -148.20", unreal)
	}
	if len(pos) != 1 {
		t.Fatalf("len(positions) = %d, want 1 (%+v)", len(pos), pos)
	}
	p := pos[0]
	if p.Symbol != "sz159698" || p.DisplayName != "粮食ETF鹏华" || p.Quantity != 400 || p.AvailableQty != 400 {
		t.Fatalf("unexpected position: %+v", p)
	}
	if math.Abs(p.AvgCost-1.156) > 1e-6 || math.Abs(p.CurrentPrice-0.785) > 1e-6 || math.Abs(p.MarketValue-314.00) > 1e-6 {
		t.Fatalf("unexpected position prices: %+v", p)
	}

	// Verify trade targets pick the actual bottom submit button (Y=400), NOT the top tab button (Y=145)!
	codeN, priceN, qtyN, submitN, ok := FindUIATradeTargets(nodes, types.SideBuy)
	if !ok {
		t.Fatalf("FindUIATradeTargets failed")
	}
	if codeN.AutomationID != "editCode" || priceN.AutomationID != "editPrice" || qtyN.AutomationID != "editQty" {
		t.Fatalf("unexpected edit targets: code=%s price=%s qty=%s", codeN.AutomationID, priceN.AutomationID, qtyN.AutomationID)
	}
	if submitN.Y != 400 {
		t.Fatalf("expected submit button at Y=400 (below qty), got Y=%d", submitN.Y)
	}

	cancelN, cok := FindUIACancelTarget(nodes)
	if !cok || cancelN.Name != "全撤" {
		t.Fatalf("expected cancel button 全撤, got (%v, %+v)", cok, cancelN)
	}
}

func TestParseWin32HoldingsTSV_GuotouColumnsAndETFPriceFormat(t *testing.T) {
	tsv := "市场\t证券代码\t证券名称\t证券总额\t可用数量\t参考成本价\t最新价\t总市值\t参考盈亏\t参考盈亏率\n" +
		"深圳A\t159698\t粮食ETF鹏华\t400\t400\t1.156\t0.785\t314.00\t-148.20\t-32.06%\n"
	pos := ParseWin32HoldingsTSV("ths", tsv)
	if len(pos) != 1 || pos[0].Symbol != "sz159698" || pos[0].Quantity != 400 || pos[0].DisplayName != "粮食ETF鹏华" {
		t.Fatalf("ParseWin32HoldingsTSV failed: %+v", pos)
	}

	if got := FormatCNOrderPrice("159698", 0.7854); got != "0.785" {
		t.Fatalf("ETF price format = %q, want 0.785", got)
	}
	if got := FormatCNOrderPrice("510300", 4.1234); got != "4.123" {
		t.Fatalf("SH ETF price format = %q, want 4.123", got)
	}
	if got := FormatCNOrderPrice("600519", 1531.345); got != "1531.35" {
		t.Fatalf("A-share stock price format = %q, want 1531.35", got)
	}

	// Verify UTF-16LE Base64 PowerShell command encoding round-trips Chinese intact
	orig := `Write-Output "国投交易"`
	enc := EncodePSCommandUTF16LE(orig)
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw)%2 != 0 {
		t.Fatalf("invalid UTF-16LE base64: %v", err)
	}
	u16 := make([]uint16, len(raw)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	if decoded := string(utf16.Decode(u16)); decoded != orig {
		t.Fatalf("UTF-16LE roundtrip = %q, want %q", decoded, orig)
	}
}
