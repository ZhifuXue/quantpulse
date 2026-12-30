package broker

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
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

func TestAll22CNBrokersAndRegionalDetection(t *testing.T) {
	// Every broker in CNBrokerCatalog must have a valid official PC download URL
	cat := CNBrokerCatalog()
	if len(cat) < 22 {
		t.Fatalf("expected >= 22 CN broker presets, got %d", len(cat))
	}
	for _, b := range cat {
		if b.OfficialDownloadURL == "" || (!strings.HasPrefix(b.OfficialDownloadURL, "https://") && !strings.HasPrefix(b.OfficialDownloadURL, "http://")) {
			t.Fatalf("broker %s (%s) missing valid OfficialDownloadURL: %q", b.ID, b.Name, b.OfficialDownloadURL)
		}
	}

	// Verify window/path detection + brand mapping across ALL 22 major + regional CN brokers
	majorCases := []struct {
		title  string
		path   string
		wantID string
	}{
		{"国投交易", `C:\Program Files (x86)\国投交易\Trade.exe`, "guotou"},
		{"安睿版V9", `D:\new_axzq\TdxW.exe`, "guotou"},
		{"国泰海通富易交易软件", `C:\gtja\Fuyi.exe`, "gtja"},
		{"国泰君安锐智版", `D:\rz_gtja\TdxW.exe`, "gtja"},
		{"通财PC独立交易", `C:\gtht\Tongcai.exe`, "gtja"},
		{"海通证券e海通财PC端", `D:\htsec\ehtc.exe`, "haitong"},
		{"中信证券至信新版", `D:\zhixin\TdxW.exe`, "citic"},
		{"至胜金融终端", `D:\citics\zhisheng.exe`, "citic"},
		{"招商证券智远一户通", `C:\cmschina\zd_zszq\TdxW.exe`, "cms"},
		{"中国银河证券海王星", `D:\chinastock\hwx\TdxW.exe`, "galaxy"},
		{"银河双子星金融终端", `D:\yh_szx\TdxW.exe`, "galaxy"},
		{"广发证券操盘手", `D:\gfzq\gf_cps.exe`, "gf"},
		{"广发易淘金PC版", `D:\gf\yitaojin.exe`, "gf"},
		{"广发至诚版", `D:\gfzq_zc\TdxW.exe`, "gf"},
		{"东方财富终端", `D:\eastmoney\swc8\mainfree.exe`, "dongcai"},
		{"东方财富独立交易端", `D:\eastmoney\emtrade.exe`, "dongcai"},
		{"华泰证券专业版Ⅲ", `D:\htsc\zd_htsc\TdxW.exe`, "huatai"},
		{"平安证券智投版", `D:\pingan\zhitou\TdxW.exe`, "pingan"},
		{"平安慧赢交易", `D:\pazq\huiying.exe`, "pingan"},
		{"国信金太阳智能版", `D:\guosen\jty\TdxW.exe`, "guosen"},
		{"国金证券独立下单", `D:\gjzq\xiadan.exe`, "gjzq"},
		{"中信建投蜻蜓点金", `D:\csc108\qtdj\TdxW.exe`, "csc"},
		{"方正证券小方PC端", `D:\foundersc\xiaofang.exe`, "founder"},
		{"金长江财智版", `D:\cjsc\jcj\TdxW.exe`, "cjsc"},
		{"申万宏源大赢家", `D:\swhy\dyj.exe`, "swhy"},
		{"光大证券金阳光", `D:\ebscn\jyg\TdxW.exe`, "ebscn"},
		{"兴业证券知己理财", `D:\xyzq\zhiji\TdxW.exe`, "xyzq"},
		{"中泰证券齐富通", `D:\zts\qft\TdxW.exe`, "zts"},
		{"东吴证券秀财", `D:\dwzq\xiucai\TdxW.exe`, "dwzq"},
		{"中金财富E财富", `D:\ciccwm\ecaifu.exe`, "cicc"},
	}
	for _, tc := range majorCases {
		if !IsLikelyCNBrokerWindow(tc.title, tc.path) {
			t.Fatalf("IsLikelyCNBrokerWindow(%q, %q) = false, want true", tc.title, tc.path)
		}
		preset, ok := DetectCNBrokerFromHint(tc.title + " " + tc.path)
		if !ok || preset.ID != tc.wantID {
			t.Fatalf("DetectCNBrokerFromHint(%q, %q) = (%v, %q), want %q", tc.title, tc.path, ok, preset.ID, tc.wantID)
		}
		if !BrokerHintMatchesWindow(tc.wantID, tc.title, tc.path) {
			t.Fatalf("BrokerHintMatchesWindow(%q, %q, %q) = false, want true", tc.wantID, tc.title, tc.path)
		}
	}

	// Universal multi-broker terminals (PTrade & 同花顺远航版) must be recognized as valid trading windows
	for _, univ := range []struct {
		title string
		path  string
	}{
		{"恒生PTrade量化终端", `D:\PTrade\PTrade.exe`},
		{"同花顺远航版", `C:\ths\hexin.exe`},
	} {
		if !IsLikelyCNBrokerWindow(univ.title, univ.path) {
			t.Fatalf("IsLikelyCNBrokerWindow(%q, %q) = false, want true", univ.title, univ.path)
		}
	}

	// Verify regional Chinese brokerages are also recognized AND resolved to their exact official name!
	regionalCases := []struct {
		title    string
		wantPart string
	}{
		{"东方赢家金融终端", "东方证券"},
		{"财通证券通达信", "财通证券"},
		{"浙商证券同花顺", "浙商证券"},
		{"国元点金交易", "国元证券"},
		{"华西证券华彩人生", "华西证券"},
		{"信达证券天下汇", "信达证券"},
	}
	for _, rc := range regionalCases {
		if !IsLikelyCNBrokerWindow(rc.title, "") {
			t.Fatalf("expected regional broker window %q to match IsLikelyCNBrokerWindow", rc.title)
		}
		if preset, ok := DetectCNBrokerFromHint(rc.title); !ok || !strings.Contains(preset.Name, rc.wantPart) {
			t.Fatalf("DetectCNBrokerFromHint(%q) = (%v, %q), want %q", rc.title, ok, preset.Name, rc.wantPart)
		}
	}

	// Verify BrokerHintMatchesWindow does NOT cross-match wrong broker
	if BrokerHintMatchesWindow("招商证券", "国投交易", `C:\国投交易\Trade.exe`) {
		t.Fatalf("expected BrokerHintMatchesWindow(招商证券, 国投交易) = false")
	}
	if !IsStandaloneModernTradeWindow("东方财富独立交易端", `D:\eastmoney\emtrade.exe`) {
		t.Fatalf("expected EastMoney standalone trade window to match IsStandaloneModernTradeWindow")
	}
	if !IsStandaloneModernTradeWindow("国泰海通富易交易软件", `C:\gtja\Fuyi.exe`) {
		t.Fatalf("expected GTHT Fuyi to match IsStandaloneModernTradeWindow")
	}
}

func TestParseUIAPortfolio_EastMoneyAndGTHTFuyiLabels(t *testing.T) {
	// EastMoney / GTHT Fuyi alternative column & summary headers
	nodes := []UIANode{
		{ControlType: "Text", Name: "可买金额", X: 600, Y: 100, W: 70, H: 20},
		{ControlType: "Text", Name: "28500.50", X: 690, Y: 100, W: 90, H: 20},
		{ControlType: "Text", Name: "总资产", X: 600, Y: 130, W: 70, H: 20},
		{ControlType: "Text", Name: "38500.50", X: 690, Y: 130, W: 90, H: 20},
		{ControlType: "Text", Name: "股票市值", X: 600, Y: 160, W: 70, H: 20},
		{ControlType: "Text", Name: "10000.00", X: 690, Y: 160, W: 90, H: 20},
		{ControlType: "Text", Name: "参考浮盈", X: 600, Y: 190, W: 70, H: 20},
		{ControlType: "Text", Name: "420.00", X: 690, Y: 190, W: 90, H: 20},

		{ControlType: "HeaderItem", Name: "标的代码", X: 200, Y: 300, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "股票名称", X: 280, Y: 300, W: 90, H: 22},
		{ControlType: "HeaderItem", Name: "当前拥股", X: 380, Y: 300, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "可用股份", X: 460, Y: 300, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "保本价", X: 540, Y: 300, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "当前价", X: 620, Y: 300, W: 70, H: 22},
		{ControlType: "HeaderItem", Name: "最新市值", X: 700, Y: 300, W: 80, H: 22},
		{ControlType: "HeaderItem", Name: "浮动盈亏", X: 790, Y: 300, W: 80, H: 22},

		{ControlType: "Text", Name: "510300", X: 200, Y: 332, W: 70, H: 22},
		{ControlType: "Text", Name: "沪深300ETF", X: 280, Y: 332, W: 90, H: 22},
		{ControlType: "Text", Name: "2500", X: 380, Y: 332, W: 70, H: 22},
		{ControlType: "Text", Name: "2500", X: 460, Y: 332, W: 70, H: 22},
		{ControlType: "Text", Name: "3.832", X: 540, Y: 332, W: 70, H: 22},
		{ControlType: "Text", Name: "4.000", X: 620, Y: 332, W: 70, H: 22},
		{ControlType: "Text", Name: "10000.00", X: 700, Y: 332, W: 80, H: 22},
		{ControlType: "Text", Name: "420.00", X: 790, Y: 332, W: 80, H: 22},
	}

	if !IsUIAWindowLoggedIn(nodes) {
		t.Fatalf("expected IsUIAWindowLoggedIn = true for EastMoney/Fuyi layout")
	}
	cash, hasCash, mv, hasMV, eq, hasEq, unreal, pos := ParseUIAPortfolio("ths", nodes)
	if !hasCash || math.Abs(cash-28500.50) > 1e-6 {
		t.Fatalf("cash = (%v, %.2f), want 28500.50", hasCash, cash)
	}
	if !hasEq || math.Abs(eq-38500.50) > 1e-6 || !hasMV || math.Abs(mv-10000.00) > 1e-6 {
		t.Fatalf("equity/mv = (%.2f, %.2f), want (38500.50, 10000.00)", eq, mv)
	}
	if math.Abs(unreal-420.00) > 1e-6 {
		t.Fatalf("unreal = %.2f, want 420.00", unreal)
	}
	if len(pos) != 1 || pos[0].Symbol != "sh510300" || pos[0].Quantity != 2500 || math.Abs(pos[0].AvgCost-3.832) > 1e-6 {
		t.Fatalf("unexpected EastMoney/Fuyi position: %+v", pos)
	}
}

func TestPickBrokerLoginExecutableAndElevationError(t *testing.T) {
	scan := &LocalEnvScanResult{
		XiadanPaths: []string{
			`C:\同花顺\xiadan.exe`,
			`D:\国金证券\xiadan.exe`,
		},
		TDXPaths: []string{
			`C:\Program Files (x86)\国投交易\Trade.exe`,
			`D:\eastmoney\emtrade.exe`,
			`D:\cmschina\zd_zszq\TdxW.exe`,
		},
	}

	// Selecting 国金证券 should pick 国金's own xiadan.exe ahead of generic 同花顺 xiadan.exe
	gj := ResolveCNBroker("国金证券")
	if got := pickBrokerLoginExecutable(scan, gj); !strings.Contains(got, "国金证券") {
		t.Fatalf("pickBrokerLoginExecutable(国金证券) = %q, want 国金证券 xiadan.exe", got)
	}

	// Selecting 东方财富 should pick emtrade.exe (standalone matched client)
	dc := ResolveCNBroker("东方财富")
	if got := pickBrokerLoginExecutable(scan, dc); !strings.Contains(strings.ToLower(got), "emtrade.exe") {
		t.Fatalf("pickBrokerLoginExecutable(东方财富) = %q, want emtrade.exe", got)
	}

	// Selecting 国投证券 should pick 国投交易\Trade.exe
	gt := ResolveCNBroker("国投证券")
	if got := pickBrokerLoginExecutable(scan, gt); !strings.Contains(got, "国投交易") {
		t.Fatalf("pickBrokerLoginExecutable(国投证券) = %q, want 国投交易", got)
	}

	// ElevationRequiredError unwrapping through wrapped errors
	orig := &ElevationRequiredError{Target: "国泰海通富易", Reason: "需要管理员权限"}
	wrapped := fmt.Errorf("connect failed: %w", orig)
	unwrapped, ok := AsElevationRequired(wrapped)
	if !ok || unwrapped.Target != "国泰海通富易" || unwrapped.Reason != "需要管理员权限" {
		t.Fatalf("AsElevationRequired failed: ok=%v got=%+v", ok, unwrapped)
	}
}

func TestFindWin32OrderControls_THSHiddenTabsAndGuotouComboAndOwnerDrawn(t *testing.T) {
	// Case A: Standard THS xiadan.exe with HIDDEN controls from inactive tab + VISIBLE controls from active Buy tab
	thsCtrls := []Win32ChildCtrl{
		{HWND: 1001, ClassName: "Edit", CtrlID: 0x408, X: 200, Y: 100, W: 120, H: 24, Visible: false, Enabled: true},
		{HWND: 1002, ClassName: "Edit", CtrlID: 0x409, X: 200, Y: 140, W: 120, H: 24, Visible: false, Enabled: true},
		{HWND: 1003, ClassName: "Edit", CtrlID: 0x40A, X: 200, Y: 180, W: 120, H: 24, Visible: false, Enabled: true},
		{HWND: 1004, ClassName: "Button", Text: "卖出", CtrlID: 0x3EE, X: 220, Y: 240, W: 100, H: 32, Visible: false, Enabled: true},

		{HWND: 2001, ClassName: "Edit", CtrlID: 0x408, X: 200, Y: 100, W: 120, H: 24, Visible: true, Enabled: true},
		{HWND: 2002, ClassName: "Edit", CtrlID: 0x409, X: 200, Y: 140, W: 120, H: 24, Visible: true, Enabled: true},
		{HWND: 2003, ClassName: "Edit", CtrlID: 0x40A, X: 200, Y: 180, W: 120, H: 24, Visible: true, Enabled: true},
		{HWND: 2004, ClassName: "Button", Text: "买入", CtrlID: 0x3EE, X: 220, Y: 240, W: 100, H: 32, Visible: true, Enabled: true},
	}
	c, p, q, s, ok := FindWin32OrderControls(thsCtrls, types.SideBuy, 0, 1280)
	if !ok || c != 2001 || p != 2002 || q != 2003 || s != 2004 {
		t.Fatalf("THS visible-only lookup got (%d,%d,%d,%d,%v), want (2001,2002,2003,2004,true)", c, p, q, s, ok)
	}

	// Case B: 国投交易 / TDX layout with ComboBox + inner Edit, top 买入 tab (Y=145), and bottom 买入 submit button (Y=400)
	guotouWin32 := []Win32ChildCtrl{
		{HWND: 3001, ClassName: "Button", Text: "买入", X: 220, Y: 145, W: 100, H: 28, Visible: true, Enabled: true},
		{HWND: 3002, ClassName: "Button", Text: "卖出", X: 325, Y: 145, W: 100, H: 28, Visible: true, Enabled: true},
		{HWND: 3010, ClassName: "Static", Text: "证券代码", X: 220, Y: 195, W: 64, H: 22, Visible: true, Enabled: true},
		{HWND: 3011, ClassName: "ComboBox", X: 295, Y: 192, W: 150, H: 28, Visible: true, Enabled: true},
		{HWND: 3012, ParentHWND: 3011, ClassName: "Edit", X: 298, Y: 194, W: 120, H: 24, Visible: true, Enabled: true},
		{HWND: 3020, ClassName: "Static", Text: "限价市价", X: 220, Y: 255, W: 64, H: 22, Visible: true, Enabled: true},
		{HWND: 3021, ClassName: "TdxEdit", X: 295, Y: 252, W: 140, H: 28, Visible: true, Enabled: true},
		{HWND: 3030, ClassName: "Static", Text: "数量金额", X: 220, Y: 315, W: 64, H: 22, Visible: true, Enabled: true},
		{HWND: 3031, ClassName: "RichEdit20W", X: 295, Y: 312, W: 140, H: 28, Visible: true, Enabled: true},
		{HWND: 3040, ClassName: "Button", Text: "清除", X: 220, Y: 400, W: 70, H: 36, Visible: true, Enabled: true},
		{HWND: 3041, ClassName: "Button", Text: "买  入", X: 310, Y: 400, W: 130, H: 36, Visible: true, Enabled: true},
	}
	c, p, q, s, ok = FindWin32OrderControls(guotouWin32, types.SideBuy, 0, 1280)
	if !ok || c != 3012 || p != 3021 || q != 3031 || s != 3041 {
		t.Fatalf("Guotou Win32 spatial lookup got (%d,%d,%d,%d,%v), want (3012,3021,3031,3041,true)", c, p, q, s, ok)
	}

	// Case C: Owner-drawn labels on a centered/second-monitor window (winX=650, winW=1100!) + HiDPI 150%
	// with 4 visible Edits (1 top search bar + 3 order inputs with "-" spin button shifting X by +55px and gapY=145px)
	// AND owner-drawn empty-text red 买入 submit button right of 清除!
	guotouHiDPI := []Win32ChildCtrl{
		// Stray top-right Edit (4th Edit in window!)
		{HWND: 4099, ClassName: "Edit", X: 650 + 880, Y: 40, W: 150, H: 32, Visible: true, Enabled: true},
		// Top tabs above code input (must NOT be chosen as submit button!)
		{HWND: 4101, ClassName: "Button", Text: "买入", X: 650 + 220, Y: 140, W: 130, H: 38, Visible: true, Enabled: true},
		{HWND: 4102, ClassName: "Button", Text: "卖出", X: 650 + 360, Y: 140, W: 130, H: 38, Visible: true, Enabled: true},
		// 3 order Edit controls at 150% DPI (price & qty shifted right by +55px due to "-" spin button, gapY=145px!)
		{HWND: 4001, ClassName: "Edit", X: 650 + 300, Y: 220, W: 190, H: 40, Visible: true, Enabled: true},
		{HWND: 4002, ClassName: "Edit", X: 650 + 355, Y: 365, W: 145, H: 40, Visible: true, Enabled: true},
		{HWND: 4003, ClassName: "Edit", X: 650 + 355, Y: 510, W: 145, H: 40, Visible: true, Enabled: true},
		// Quick-ratio + Clear + Owner-drawn red Buy button (empty Win32 text!)
		{HWND: 4008, ClassName: "Button", Text: "全部", X: 650 + 220, Y: 580, W: 60, H: 30, Visible: true, Enabled: true},
		{HWND: 4009, ClassName: "Button", Text: "清除", X: 650 + 220, Y: 635, W: 95, H: 48, Visible: true, Enabled: true},
		{HWND: 4010, ClassName: "Button", Text: "", X: 650 + 330, Y: 635, W: 195, H: 48, Visible: true, Enabled: true},
	}
	c, p, q, s, ok = FindWin32OrderControls(guotouHiDPI, types.SideBuy, 650, 1100)
	if !ok || c != 4001 || p != 4002 || q != 4003 || s != 4010 {
		t.Fatalf("HiDPI centered Guotou owner-drawn lookup got (%d,%d,%d,%d,%v), want (4001,4002,4003,4010,true)", c, p, q, s, ok)
	}

	// Case D: Clickable Button toggles for 限价市价 & 数量金额 (国投交易 actual toggle labels!)
	guotouToggles := []Win32ChildCtrl{
		{HWND: 5001, ClassName: "Static", Text: "证券代码", X: 820, Y: 220, W: 90, H: 32, Visible: true, Enabled: true},
		{HWND: 5002, ClassName: "Edit", X: 930, Y: 218, W: 180, H: 38, Visible: true, Enabled: true},
		{HWND: 5003, ClassName: "Button", Text: "限价市价", X: 820, Y: 365, W: 90, H: 32, Visible: true, Enabled: true},
		{HWND: 5004, ClassName: "Edit", X: 965, Y: 363, W: 150, H: 38, Visible: true, Enabled: true},
		{HWND: 5005, ClassName: "Button", Text: "数量金额", X: 820, Y: 510, W: 90, H: 32, Visible: true, Enabled: true},
		{HWND: 5006, ClassName: "Edit", X: 965, Y: 508, W: 150, H: 38, Visible: true, Enabled: true},
		{HWND: 5007, ClassName: "Button", Text: "卖出", X: 940, Y: 620, W: 180, H: 46, Visible: true, Enabled: true},
	}
	c, p, q, s, ok = FindWin32OrderControls(guotouToggles, types.SideSell, 600, 1200)
	if !ok || c != 5002 || p != 5004 || q != 5006 || s != 5007 {
		t.Fatalf("Guotou Button-toggle label lookup got (%d,%d,%d,%d,%v), want (5002,5004,5006,5007,true)", c, p, q, s, ok)
	}

	// Verify FindWin32SideSwitchButton locates top 卖出 tab when switching sides
	tabH, _ := FindWin32SideSwitchButton(guotouHiDPI, types.SideSell, 220)
	if tabH != 4102 {
		t.Fatalf("FindWin32SideSwitchButton(SideSell) = %d, want 4102", tabH)
	}
}

func TestInspectWin32PopupControls_CustomMFCDialogs(t *testing.T) {
	// 1. Custom MFC/TDX order confirmation popup -> confirm!
	confirmCtrls := []Win32ChildCtrl{
		{HWND: 6001, ClassName: "Static", Text: "买入委托确认：601919 价格 19.24 数量 100股", Visible: true, Enabled: true},
		{HWND: 6002, ClassName: "Button", Text: "确 认", Visible: true, Enabled: true},
		{HWND: 6003, ClassName: "Button", Text: "取 消", Visible: true, Enabled: true},
	}
	act, reason, h, _ := InspectWin32PopupControls("委托确认", confirmCtrls)
	if act != "confirm" || reason != "" || h != 6002 {
		t.Fatalf("InspectWin32PopupControls confirm got (%q,%q,%d), want (confirm,'',6002)", act, reason, h)
	}

	// 2. Rejection popup -> reject + dismiss button (NEVER confirms!)
	rejectCtrls := []Win32ChildCtrl{
		{HWND: 6011, ClassName: "Static", Text: "委托失败：可用资金不足", Visible: true, Enabled: true},
		{HWND: 6012, ClassName: "Button", Text: "确定", Visible: true, Enabled: true},
	}
	act, reason, h, _ = InspectWin32PopupControls("提示", rejectCtrls)
	if act != "reject" || !strings.Contains(reason, "可用资金不足") || h != 6012 {
		t.Fatalf("InspectWin32PopupControls reject got (%q,%q,%d), want reject/6012", act, reason, h)
	}

	// 3. Full detached trade frame containing 账户简况 must NEVER be treated as a popup!
	mainFrameCtrls := []Win32ChildCtrl{
		{HWND: 6021, ClassName: "Static", Text: "账户简况", Visible: true, Enabled: true},
		{HWND: 6022, ClassName: "Button", Text: "确认", Visible: true, Enabled: true},
	}
	if act, _, _, _ = InspectWin32PopupControls("国投交易", mainFrameCtrls); act != "none" {
		t.Fatalf("expected detached trade panel InspectWin32PopupControls = none, got %q", act)
	}
}

func TestFindUIATradeTargets_GuotouDirectUIAndOwnerDrawnAndSideSwitch(t *testing.T) {
	// Case A: 国投交易 dark-skin using DirectUI Custom/Pane controls with ValuePattern/Focusable
	directUI := []UIANode{
		{ControlType: "Custom", Name: "买入", X: 220, Y: 145, W: 100, H: 28},
		{ControlType: "Custom", Name: "卖出", X: 325, Y: 145, W: 100, H: 28},
		{ControlType: "Text", Name: "证券代码", X: 220, Y: 195, W: 64, H: 22},
		{ControlType: "Custom", Name: "", AutomationID: "duiCode", X: 295, Y: 192, W: 180, H: 28, HasValuePattern: true, Focusable: true},
		{ControlType: "Text", Name: "限价市价", X: 220, Y: 255, W: 64, H: 22},
		{ControlType: "Pane", Name: "", AutomationID: "duiPrice", X: 295, Y: 252, W: 180, H: 28, Focusable: true},
		{ControlType: "Text", Name: "数量金额", X: 220, Y: 315, W: 64, H: 22},
		{ControlType: "Custom", Name: "", AutomationID: "duiQty", X: 295, Y: 312, W: 180, H: 28, HasValuePattern: true},
		{ControlType: "Custom", Name: "买入", AutomationID: "duiBuySubmit", X: 310, Y: 400, W: 140, H: 38, HasInvokePattern: true},
	}
	codeN, priceN, qtyN, submitN, ok := FindUIATradeTargets(directUI, types.SideBuy)
	if !ok {
		t.Fatalf("expected DirectUI FindUIATradeTargets = true")
	}
	if codeN.AutomationID != "duiCode" || priceN.AutomationID != "duiPrice" || qtyN.AutomationID != "duiQty" || submitN.AutomationID != "duiBuySubmit" {
		t.Fatalf("unexpected DirectUI targets: code=%s price=%s qty=%s submit=%s", codeN.AutomationID, priceN.AutomationID, qtyN.AutomationID, submitN.AutomationID)
	}
	// Wide 180px composite input should shift click X slightly left of center (~0.42*W) to avoid right-side "股东▾" / "+ 股"
	cx, cy := UIAClickPointForInput(priceN)
	if cx != 295+76 || cy != 252+14 {
		t.Fatalf("UIAClickPointForInput(180px) = (%d,%d), want (%d,%d)", cx, cy, 295+76, 252+14)
	}

	// Switching to SideSell when currently on Buy card: FindUIATradeTargets returns false, FindUIASideSwitchTab locates top 卖出 tab!
	if _, _, _, _, sellOK := FindUIATradeTargets(directUI, types.SideSell); sellOK {
		t.Fatalf("expected SideSell FindUIATradeTargets = false while on Buy card")
	}
	tabN, tabOK := FindUIASideSwitchTab(directUI, types.SideSell, codeN.Y)
	if !tabOK || tabN.Name != "卖出" || tabN.Y != 145 {
		t.Fatalf("FindUIASideSwitchTab(SideSell) = (%v, %+v), want top 卖出 tab at Y=145", tabOK, tabN)
	}

	// Case B: Owner-drawn inputs where UIA exposes only the 3 aligned labels + bottom red 买入 button
	ownerDrawnUIA := []UIANode{
		{ControlType: "Text", Name: "证券代码", X: 220, Y: 195, W: 64, H: 22},
		{ControlType: "Text", Name: "限价市价", X: 220, Y: 255, W: 64, H: 22},
		{ControlType: "Text", Name: "数量金额", X: 220, Y: 315, W: 64, H: 22},
		{ControlType: "Custom", Name: "买入", X: 310, Y: 400, W: 140, H: 38},
	}
	c2, p2, q2, s2, ok2 := FindUIATradeTargets(ownerDrawnUIA, types.SideBuy)
	if !ok2 || c2.X <= 284 || p2.Y != 255 || q2.Y != 315 || s2.Y != 400 {
		t.Fatalf("Owner-drawn UIA label-anchor fallback failed: ok=%v c=%+v p=%+v q=%+v s=%+v", ok2, c2, p2, q2, s2)
	}
}

func TestRescaleUIANodesToPhysicalRect_150PctDPI(t *testing.T) {
	logical := []UIANode{
		{ControlType: "Edit", Name: "code", X: 200, Y: 150, W: 100, H: 20},
		{ControlType: "Button", Name: "买入", X: 300, Y: 350, W: 120, H: 30},
	}
	// Logical root rect (100, 50, 1280x720) -> Physical 150% DPI rect (150, 75, 1920x1080)
	scaled := RescaleUIANodesToPhysicalRect(logical, 100, 50, 1280, 720, 150, 75, 1920, 1080)
	if scaled[0].X != 300 || scaled[0].Y != 225 || scaled[0].W != 150 || scaled[0].H != 30 {
		t.Fatalf("scaled[0] = %+v, want X=300 Y=225 W=150 H=30", scaled[0])
	}
	if scaled[1].X != 450 || scaled[1].Y != 525 || scaled[1].W != 180 || scaled[1].H != 45 {
		t.Fatalf("scaled[1] = %+v, want X=450 Y=525 W=180 H=45", scaled[1])
	}
	// 1:1 DPI should remain unchanged
	same := RescaleUIANodesToPhysicalRect(logical, 100, 50, 1280, 720, 100, 50, 1280, 720)
	if same[0].X != 200 || same[0].W != 100 {
		t.Fatalf("1:1 DPI rescaling unexpectedly altered coords: %+v", same[0])
	}
}

func TestInspectUIAPopupDialog_ConfirmRejectAndFullPanelGuard(t *testing.T) {
	// 1. Clean Qt/DirectUI order confirmation dialog -> confirm!
	confirmDlg := []UIANode{
		{ControlType: "Text", Name: "委托确认", X: 400, Y: 300, W: 100, H: 22},
		{ControlType: "Text", Name: "买入 601166 价格 20.49 数量 100股", X: 400, Y: 340, W: 260, H: 22},
		{ControlType: "Button", Name: "确认买入", X: 420, Y: 400, W: 90, H: 30},
		{ControlType: "Button", Name: "取消", X: 530, Y: 400, W: 80, H: 30},
	}
	act, reason, btn := InspectUIAPopupDialog(confirmDlg, false)
	if act != "confirm" || reason != "" || btn == nil || btn.Name != "确认买入" {
		t.Fatalf("confirm dialog got (%q, %q, %+v), want confirm/确认买入", act, reason, btn)
	}

	// 2. Broker rejection notice -> reject + dismiss button (NEVER confirm!)
	rejectDlg := []UIANode{
		{ControlType: "Text", Name: "委托失败：可用资金不足，本次需 2049.00 元", X: 400, Y: 340, W: 280, H: 22},
		{ControlType: "Button", Name: "确定", X: 460, Y: 400, W: 80, H: 30},
	}
	act, reason, btn = InspectUIAPopupDialog(rejectDlg, false)
	if act != "reject" || !strings.Contains(reason, "可用资金不足") || btn == nil || btn.Name != "确定" {
		t.Fatalf("reject dialog got (%q, %q, %+v), want reject with 资金不足", act, reason, btn)
	}

	// 3. In-window overlay safety: normal main trade panel without explicit confirmation modal returns "none"
	normalMain := []UIANode{
		{ControlType: "Text", Name: "证券代码", X: 220, Y: 195, W: 64, H: 22},
		{ControlType: "Button", Name: "买入", X: 310, Y: 400, W: 140, H: 38},
		{ControlType: "Button", Name: "确定", X: 800, Y: 40, W: 60, H: 24},
	}
	if act, _, _ = InspectUIAPopupDialog(normalMain, true); act != "none" {
		t.Fatalf("expected normal main panel inWindowOverlay = none, got %q", act)
	}

	// 4. Separate detached full trading panel containing 账户简况 MUST NOT be mistaken for a popup dialog!
	detachedPanel := []UIANode{
		{ControlType: "Text", Name: "账户简况", X: 640, Y: 145, W: 70, H: 20},
		{ControlType: "Button", Name: "确认", X: 310, Y: 400, W: 100, H: 30},
	}
	if act, _, _ = InspectUIAPopupDialog(detachedPanel, false); act != "none" {
		t.Fatalf("expected detached trade panel = none, got %q", act)
	}
}


