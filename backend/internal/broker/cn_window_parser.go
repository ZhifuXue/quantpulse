package broker

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"quantpulse/internal/types"
)

// UIANode represents a single control node extracted from a modern Windows desktop broker UI
// (Qt5/Qt6, DirectUI, WPF, Chromium/CEF, or Win32) via Windows UI Automation.
type UIANode struct {
	ControlType      string `json:"t"`
	Name             string `json:"n"`
	Value            string `json:"v,omitempty"`
	AutomationID     string `json:"id,omitempty"`
	X                int    `json:"x"`
	Y                int    `json:"y"`
	W                int    `json:"w"`
	H                int    `json:"h"`
	Focusable        bool   `json:"f,omitempty"`
	HasValuePattern  bool   `json:"vp,omitempty"`
	HasInvokePattern bool   `json:"ip,omitempty"`
}

// Win32ChildCtrl captures one enumerated Win32 child HWND with its screen bounding rect and visibility
// for spatial & class-aware broker order panel discovery (pure Go, zero PowerShell).
type Win32ChildCtrl struct {
	HWND       uintptr
	ParentHWND uintptr
	ClassName  string
	Text       string
	CtrlID     int
	X          int
	Y          int
	W          int
	H          int
	Visible    bool
	Enabled    bool
}

// InstalledBrokerEntry describes a trading client discovered from Windows Registry or Start Menu.
type InstalledBrokerEntry struct {
	DisplayName string `json:"displayName"`
	ExePath     string `json:"exePath"`
	InstallDir  string `json:"installDir"`
}

var reUIACode6 = regexp.MustCompile(`\b(?:sh|sz|bj)?([0-9]{6})\b`)

type uiaRowItem struct {
	x    int
	text string
}

// ElevationRequiredError indicates that the target desktop broker window or protected directory
// requires OS Administrator privileges (e.g. Windows UIPI blocks non-admin access to an elevated broker client).
type ElevationRequiredError struct {
	Target string
	Reason string
}

func (e *ElevationRequiredError) Error() string {
	if e == nil {
		return ""
	}
	return e.Reason
}

// AsElevationRequired checks whether an error (possibly wrapped) indicates missing OS Administrator privileges.
func AsElevationRequired(err error) (*ElevationRequiredError, bool) {
	if err == nil {
		return nil, false
	}
	if e, ok := err.(*ElevationRequiredError); ok {
		return e, true
	}
	type unwrapper interface{ Unwrap() error }
	cur := err
	for cur != nil {
		if e, ok := cur.(*ElevationRequiredError); ok {
			return e, true
		}
		u, ok := cur.(unwrapper)
		if !ok {
			break
		}
		cur = u.Unwrap()
	}
	return nil, false
}

// IsIgnoredNonBrokerExe excludes browsers, shells, chat tools, IDEs, and QuantPulse itself
// so a browser tab titled "国投证券官网" or "富易下载" is never mistaken for a native trading terminal.
func IsIgnoredNonBrokerExe(base string) bool {
	base = strings.ToLower(strings.TrimSpace(base))
	switch base {
	case "chrome.exe", "msedge.exe", "firefox.exe", "opera.exe", "brave.exe", "360se.exe", "360chrome.exe",
		"qqbrowser.exe", "sogouexplorer.exe", "iexplore.exe", "explorer.exe", "wechat.exe", "weixin.exe", "qq.exe",
		"dingtalk.exe", "feishu.exe", "lark.exe", "code.exe", "cursor.exe", "cmd.exe", "powershell.exe", "pwsh.exe",
		"windowsterminal.exe", "notepad.exe", "taskmgr.exe", "applicationframehost.exe", "shellexperiencehost.exe",
		"searchhost.exe", "startmenuexperiencehost.exe", "textinputhost.exe", "quantpulse.exe",
		"msiexec.exe", "unins000.exe", "uninstall.exe", "setup.exe", "installer.exe":
		return true
	}
	return strings.HasPrefix(base, "quantpulse-") || strings.HasPrefix(base, "uninst")
}

// IsLikelyCNBrokerWindow checks BOTH the window title AND full executable path (including parent folder!)
// across ALL 22+ mainstream and regional Chinese A-share brokerage PC clients (国投交易/安翼, 国泰海通富易/锐智/通财,
// 东方财富终端/独立交易端, 华泰专业版/Matic, 中信至信/至胜, 银河海王星/双子星, 广发易淘金/操盘手/至诚/至强,
// 招商智远一户通, 平安智投/慧赢, 国信金太阳/弈胜, 国金佣金宝/全能行, 方正小方/泉友, 长江金长江/长牛,
// 申万宏源大赢家/申财有道, 光大金阳光, 兴业知己理财/优理宝, 中泰齐富通/融易汇, 东吴秀财, 中金E财富, 同花顺, 通达信, QMT, PTrade).
func IsLikelyCNBrokerWindow(title, exePath string) bool {
	normPath := strings.ReplaceAll(strings.TrimSpace(exePath), `\`, "/")
	base := strings.ToLower(filepath.Base(normPath))
	if base != "" && base != "." && base != "/" && IsIgnoredNonBrokerExe(base) {
		return false
	}

	lowPath := strings.ToLower(normPath)
	if lowPath != "" {
		for _, tok := range []string{
			// Universal / Quant terminals
			"xiadan", "hexin", "10jqka", "xtminiqmt", "xtitclient", "xtquant", "ptrade", "hs_pb",
			"tdxw", "tc.exe", "new_tdx", "tdx_", "_tdx", "tdx.",
			// Top 22+ major broker ASCII/Pinyin install folders & executables
			"essence", "sdic", "anxin", "anrui", "anyi", "axzq", "gtzq", "gtjy", "guotou", "onequant",
			"mainfree", "eastmoney", "emtrade", "dfcf", "emdesk", "choice",
			"htsc", "htzq", "zlcft", "zd_htzq", "matic", "mquant",
			"citics", "ecitic", "zxzq", "zd_zxzq", "zxzqzs",
			"gtht", "gtja", "htsec", "fuyi", "ruizhi", "tongcai",
			"cmschina", "zszq", "zyyht",
			"gfzq", "ytj", "gf_tdx",
			"yhzq", "chinastock", "hwx", "szx",
			"pazq", "pingan",
			"guosen", "gxzq", "jty", "iquant",
			"gjzq", "yongjinbao",
			"csc108", "zxjt", "qtdj",
			"foundersc", "fzzq", "xiaofang",
			"cjsc", "cjzq", "95579",
			"swhy", "swhysc", "swzq",
			"ebscn", "gdzq",
			"xyzq", "zhiji",
			"zts", "ztzq", "smartx",
			"dwzq", "dwstock",
			"cicc", "ciccwm", "zjcf", "ecaifu",
			// Regional broker folders
			"dfzq", "cindasc", "ctsec", "gyzq", "hx168", "swsc", "nesc", "hazq", "stocke",
			"glsc", "hfzq", "sxzq", "cfzq", "west95582", "ghzq", "njzq", "fcsc", "chinalin",
			"gszq", "dxzq", "cgws", "dgzq", "tfzq", "bocichina", "tebon",
			// Chinese folder/exe tokens
			"国投交易", "国投证券", "安翼", "安睿", "安信证券", "同花顺", "通达信", "东方财富", "东财",
			"华泰证券", "涨乐", "中信证券", "至信", "至胜", "国泰海通", "国泰君安", "富易", "锐智", "通财", "君弘",
			"招商证券", "智远一户通", "广发证券", "易淘金", "操盘手", "银河证券", "海王星", "双子星",
			"海通证券", "e海通财", "平安证券", "智投版", "慧赢", "国信证券", "金太阳", "国金证券", "佣金宝", "全能行",
			"中信建投", "蜻蜓点金", "方正证券", "小方", "长江证券", "金长江", "申万宏源", "大赢家", "申财有道",
			"光大证券", "金阳光", "兴业证券", "知己理财", "优理宝", "中泰证券", "齐富通", "融易汇",
			"东吴证券", "秀财", "中金财富", "e财富", "东方赢家", "迅投", "恒生pb",
		} {
			if strings.Contains(lowPath, tok) {
				return true
			}
		}
	}

	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	// Never match our own browser/native window title even if exePath wasn't readable
	if strings.Contains(t, "QuantPulse") || strings.Contains(t, "脉动量化") {
		return false
	}
	lowTitle := strings.ToLower(t)
	for _, kw := range []string{
		// Guotou / Anxin
		"国投交易", "国投证券", "国投安信", "安翼", "安睿", "安信证券", "安信独立",
		// Generic trading window titles across all brokers
		"网上股票交易", "核新网上交易", "独立交易", "独立下单", "独立委托", "单独委托",
		"网上交易", "委托交易", "证券交易", "股票交易", "普通交易",
		// Universal shells
		"同花顺", "通达信", "远航版",
		// Major broker brands & PC product titles
		"东方财富", "choice金融终端",
		"华泰证券", "涨乐", "华泰matic",
		"中信证券", "信e投", "至信新版", "至信全能", "至胜金融终端",
		"国泰海通", "国泰君安", "君弘", "富易", "锐智版", "銳智版", "通财pc",
		"招商证券", "智远一户通",
		"广发证券", "易淘金", "广发操盘手", "至诚版", "至强版", "淘金终端",
		"银河证券", "海王星", "双子星", "银河水星", "银河tdc",
		"海通证券", "e海通财",
		"平安证券", "智投版", "慧赢",
		"国信证券", "金太阳", "国信弈胜", "tradestation", "iquant",
		"国金证券", "佣金宝", "全能行",
		"中信建投", "蜻蜓点金",
		"方正证券", "小方", "泉友",
		"长江证券", "金长江", "财智版", "汇智版", "长牛股票", "长江e号",
		"申万宏源", "大赢家", "申财有道", "赢家理财",
		"光大证券", "金阳光", "阳光极速",
		"兴业证券", "知己理财", "优理宝",
		"中泰证券", "齐富通", "融易汇", "smartx", "中泰xtp",
		"东吴证券", "秀财",
		"中金财富", "e财富", "掌中投",
		// Regional broker names & flagship PC product titles
		"东方证券", "东方赢家", "信达证券", "天下汇", "财通证券", "财达证券", "国元证券", "国元点金",
		"华西证券", "华彩人生", "西南证券", "东北证券", "华安证券", "徽赢", "浙商证券", "浙商汇金",
		"国联证券", "华福证券", "山西证券", "财信证券", "西部证券", "华鑫证券", "鑫管家", "国海证券",
		"南京证券", "第一创业", "华林证券", "国盛证券", "东兴证券", "长城证券", "东莞证券", "天风证券", "中银证券", "德邦证券",
		// Quant / Login dialogs
		"qmt", "miniqmt", "迅投", "ptrade", "恒生pb", "onequant", "源达量化",
		"交易登录", "用户登录", "核新登录", "资金账号登录", "普通交易登录", "安全登录",
	} {
		if strings.Contains(lowTitle, kw) {
			return true
		}
	}
	return false
}

// BrokerHintMatchesWindow returns true when a running window's title or executable path belongs to the
// user's selected brokerHint (used to prioritize the user's chosen broker when multiple terminals are open).
func BrokerHintMatchesWindow(brokerHint, title, exePath string) bool {
	hint := strings.TrimSpace(brokerHint)
	if hint == "" || strings.EqualFold(hint, "auto") || hint == "自动识别" {
		return false
	}
	preset := ResolveCNBroker(hint)
	combined := strings.ToLower(strings.TrimSpace(title + " " + strings.ReplaceAll(exePath, `\`, "/")))
	if combined == "" {
		return false
	}
	tokens := make([]string, 0, len(preset.Aliases)+len(preset.TDXKeywords)+len(preset.QMTKeywords)+3)
	tokens = append(tokens, preset.ShortName, preset.Name, hint)
	tokens = append(tokens, preset.Aliases...)
	tokens = append(tokens, preset.TDXKeywords...)
	tokens = append(tokens, preset.QMTKeywords...)
	for _, tok := range tokens {
		lt := strings.ToLower(strings.TrimSpace(tok))
		if len([]rune(lt)) >= 2 && strings.Contains(combined, lt) {
			return true
		}
	}
	return false
}

// IsStandaloneModernTradeWindow returns true for dedicated standalone modern trade windows across all brokers
// (e.g. 国投交易/安翼, 东财独立交易端 emtrade, 通财PC独立交易, 海王星单独委托, 双子星独立交易, 小方独立委托, 核新独立下单)
// that use Qt/DirectUI/CEF controls read via UI Automation rather than classic Win32 Edit/Static children.
func IsStandaloneModernTradeWindow(title, exePath string) bool {
	normPath := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(exePath), `\`, "/"))
	base := filepath.Base(normPath)
	// Pure quotes shells default to integrated-quotes probe (still UIA-probed if user opened F12 trade panel!)
	if base == "hexin.exe" || base == "tdxw.exe" {
		return false
	}
	lowTitle := strings.ToLower(strings.TrimSpace(title))
	for _, kw := range []string{
		"独立交易", "独立下单", "独立委托", "单独委托", "普通交易", "国投交易", "安翼",
		"交易终端", "交易软件", "网上交易", "委托交易", "证券交易", "股票交易",
		"富易", "通财pc", "广发操盘手", "e财富",
	} {
		if strings.Contains(lowTitle, kw) {
			return true
		}
	}
	for _, pkw := range []string{"国投交易", "anyi", "gtjy", "emtrade", "fuyi", "tongcai", "trade.exe", "wt.exe", "tc.exe"} {
		if strings.Contains(normPath, pkw) {
			return true
		}
	}
	return false
}

// IsLikelyBrokerExePath returns true if a Windows executable path belongs to a Chinese A-share broker client
// (used during process, Registry, and shortcut scans so custom-named broker launchers are never dropped).
func IsLikelyBrokerExePath(exePath string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(exePath), `\`, "/")
	if norm == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(norm))
	if !strings.HasSuffix(base, ".exe") || IsIgnoredNonBrokerExe(base) {
		return false
	}
	// Skip updater / crashpad / webview helper processes inside broker folders
	for _, skip := range []string{"update", "upgrade", "crash", "helper", "render", "gpu", "utility", "uninst", "install", "setup", "cefsub", "qtwebengine", "dump", "report", "service", "daemon", "cef"} {
		if strings.Contains(base, skip) {
			return false
		}
	}
	return IsLikelyCNBrokerWindow("", norm)
}

// FormatCNOrderPrice formats A-share prices with market-accurate tick precision:
// ETF/LOF/Fund codes (15xxxx, 16xxxx, 18xxxx, 50xxxx, 51xxxx, 52xxxx, 56xxxx, 58xxxx) use 0.001 (3 decimals);
// regular A-share stocks use 0.01 (2 decimals).
func FormatCNOrderPrice(code6 string, px float64) string {
	c := strings.TrimSpace(code6)
	if len(c) > 6 {
		c = c[len(c)-6:]
	}
	for _, pref := range []string{"15", "16", "18", "50", "51", "52", "56", "58"} {
		if strings.HasPrefix(c, pref) {
			return fmt.Sprintf("%.3f", px)
		}
	}
	return fmt.Sprintf("%.2f", px)
}

func parseCNFloatToken(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" || s == "---" {
		return 0, false
	}
	clean := strings.NewReplacer(",", "", "元", "", "￥", "", "¥", "", " ", "").Replace(s)
	if strings.HasSuffix(clean, "%") {
		return 0, false
	}
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func nodeText(n UIANode) string {
	if s := strings.TrimSpace(n.Value); s != "" {
		return s
	}
	return strings.TrimSpace(n.Name)
}

// IsUIAWindowLoggedIn returns true if the UI Automation node tree shows an active logged-in trading interface
// across 国投交易/安翼, 国泰海通富易, 东财, 华泰, 中信至信, 银河海王星, 广发易淘金, 平安智投, 金太阳, 同花顺, and 通达信.
func IsUIAWindowLoggedIn(nodes []UIANode) bool {
	if len(nodes) == 0 {
		return false
	}
	var hasAcctSummary, hasTradeInput, hasTradeAction, hasHoldingsTab bool
	for _, n := range nodes {
		txt := strings.TrimSpace(n.Name + " " + n.Value)
		if txt == "" {
			continue
		}
		if strings.Contains(txt, "账户简况") || strings.Contains(txt, "可用资金") || strings.Contains(txt, "可用金额") ||
			strings.Contains(txt, "可买金额") || strings.Contains(txt, "总资产") || strings.Contains(txt, "资金余额") ||
			strings.Contains(txt, "资产总值") || strings.Contains(txt, "当前余额") {
			hasAcctSummary = true
		}
		if strings.Contains(txt, "证券代码") || strings.Contains(txt, "股票代码") || strings.Contains(txt, "标的代码") ||
			strings.Contains(txt, "限价市价") || strings.Contains(txt, "数量金额") ||
			strings.Contains(txt, "委托价格") || strings.Contains(txt, "委托数量") ||
			strings.Contains(txt, "买入价格") || strings.Contains(txt, "卖出价格") {
			hasTradeInput = true
		}
		if strings.Contains(txt, "买入[F1]") || strings.Contains(txt, "卖出[F2]") || strings.Contains(txt, "撤单[F3]") ||
			strings.Contains(txt, "买入下单") || strings.Contains(txt, "卖出下单") || strings.Contains(txt, "确认买入") ||
			strings.Contains(txt, "确认卖出") || strings.Contains(txt, "全撤") || strings.Contains(txt, "一键全撤") {
			hasTradeAction = true
		}
		if strings.Contains(txt, "证券总额") || strings.Contains(txt, "可用数量") || strings.Contains(txt, "参考成本价") ||
			strings.Contains(txt, "持仓/查询") || strings.Contains(txt, "股票余额") || strings.Contains(txt, "当前拥股") ||
			strings.Contains(txt, "股份余额") || strings.Contains(txt, "保本价") {
			hasHoldingsTab = true
		}
	}
	hits := 0
	for _, b := range []bool{hasAcctSummary, hasTradeInput, hasTradeAction, hasHoldingsTab} {
		if b {
			hits++
		}
	}
	return hits >= 2
}

// ParseUIAPortfolio extracts live account balances (cash, market value, total equity, unrealized PnL)
// and stock/ETF positions from Windows UI Automation nodes — supporting modern broker UIs like 国投交易 (安翼),
// 东方财富, 华泰, 同花顺新版, and 通达信.
func ParseUIAPortfolio(brokerID string, nodes []UIANode) (cash float64, hasCash bool, mv float64, hasMV bool, equity float64, hasEq bool, unreal float64, positions []types.Position) {
	if len(nodes) == 0 {
		return
	}

	// 1. Extract balance metrics by exact/prefix label match (same-node, spatial same-row, or adjacent node)
	extractMetric := func(exactLabels, containsLabels []string) (float64, bool) {
		for i, n := range nodes {
			t := strings.TrimSpace(n.Name)
			if t == "" {
				continue
			}
			matched := false
			for _, ex := range exactLabels {
				if t == ex || strings.HasPrefix(t, ex+":") || strings.HasPrefix(t, ex+"：") {
					matched = true
					break
				}
			}
			if !matched {
				for _, kw := range containsLabels {
					if kw != "" && strings.Contains(t, kw) && len([]rune(t)) <= 24 {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}

			// 1a. Inline value in same node: "可用: 5000.60" or Value property
			if v, ok := parseCNFloatToken(n.Value); ok {
				return v, true
			}
			for _, sep := range []string{":", "：", " "} {
				if idx := strings.Index(t, sep); idx >= 0 {
					if v, ok := parseCNFloatToken(t[idx+len(sep):]); ok {
						return v, true
					}
				}
			}

			// 1b. Spatial same-row neighbor directly to the right (handles 国投交易 账户简况 right-aligned column!)
			if n.W > 0 && n.H > 0 {
				bestDX := 999999
				bestVal := 0.0
				foundSpatial := false
				cy := n.Y + n.H/2
				for j, cand := range nodes {
					if j == i {
						continue
					}
					if cand.W == 0 && cand.H == 0 {
						continue
					}
					candCY := cand.Y + cand.H/2
					dy := candCY - cy
					if dy < 0 {
						dy = -dy
					}
					dx := cand.X - n.X
					if dy <= 16 && dx > 4 && dx < 320 && dx < bestDX {
						if v, ok := parseCNFloatToken(nodeText(cand)); ok {
							bestDX = dx
							bestVal = v
							foundSpatial = true
						}
					}
				}
				if foundSpatial {
					return bestVal, true
				}
			}

			// 1c. Sequential next sibling node (e.g. ["可用", "5000.60"])
			for j := i + 1; j < len(nodes) && j <= i+2; j++ {
				if v, ok := parseCNFloatToken(nodeText(nodes[j])); ok {
					return v, true
				}
			}
		}
		return 0, false
	}

	cash, hasCash = extractMetric(
		[]string{"可用", "可用资金", "可用金额", "可买金额", "余额", "资金余额", "当前余额"},
		[]string{"可用资金", "可用金额", "可买金额", "资金余额", "可取资金", "当前余额"},
	)
	equity, hasEq = extractMetric(
		[]string{"资产", "总资产", "资产总值", "参考总资产"},
		[]string{"总资产", "资产总值", "参考总资产"},
	)
	mv, hasMV = extractMetric(
		[]string{"市值", "总市值", "股票市值", "参考市值", "证券市值"},
		[]string{"股票市值", "参考市值", "证券市值", "最新市值", "总市值"},
	)
	if u, ok := extractMetric([]string{"盈亏", "参考盈亏", "持仓盈亏", "参考浮盈", "浮动盈亏"}, []string{"参考盈亏", "持仓盈亏", "浮动盈亏", "参考浮盈"}); ok {
		unreal = u
	}

	// 2. Extract holdings rows: first check for TSV/CSV text inside any single node, then group row nodes by Y coordinate!
	seenSym := map[string]bool{}
	addPos := func(p types.Position) {
		key := strings.ToLower(p.Symbol)
		if key == "" || p.Quantity <= 0 || seenSym[key] {
			return
		}
		seenSym[key] = true
		positions = append(positions, p)
	}

	// 2a. Check if any DataItem / ListItem node already encodes an entire row in Name or Value (common in Qt/WPF/WinForms grids!)
	for _, n := range nodes {
		lowT := strings.ToLower(n.ControlType)
		if lowT == "dataitem" || lowT == "listitem" || lowT == "treeitem" {
			raw := strings.TrimSpace(n.Name + "\t" + n.Value)
			if p, ok := parseSingleHoldingRowTokens(brokerID, splitRowTokens(raw)); ok {
				addPos(p)
			}
		}
	}

	// 2b. Group table cell/text nodes by visual row (Y coordinate within ±12px)
	type visualRow struct {
		y     int
		items []uiaRowItem
	}
	var rows []visualRow
	for _, n := range nodes {
		txt := nodeText(n)
		if txt == "" || (n.W == 0 && n.H == 0) {
			continue
		}
		cy := n.Y + n.H/2
		placed := false
		for ri := range rows {
			dy := rows[ri].y - cy
			if dy < 0 {
				dy = -dy
			}
			if dy <= 12 {
				rows[ri].items = append(rows[ri].items, uiaRowItem{x: n.X, text: txt})
				placed = true
				break
			}
		}
		if !placed {
			rows = append(rows, visualRow{y: cy, items: []uiaRowItem{{x: n.X, text: txt}}})
		}
	}

	// Detect optional column header X positions for ultra-accurate column mapping across 国投/东财/富易/同花顺/通达信!
	colX := map[string]int{}
	headerY := -1
	for _, r := range rows {
		hits := 0
		for _, it := range r.items {
			if strings.Contains(it.text, "证券代码") || strings.Contains(it.text, "股票代码") || strings.Contains(it.text, "标的代码") ||
				strings.Contains(it.text, "证券总额") || strings.Contains(it.text, "股票余额") || strings.Contains(it.text, "股份余额") ||
				strings.Contains(it.text, "当前拥股") || strings.Contains(it.text, "当前持仓") || strings.Contains(it.text, "持仓数量") ||
				strings.Contains(it.text, "参考成本") || strings.Contains(it.text, "保本价") || strings.Contains(it.text, "买入均价") ||
				strings.Contains(it.text, "最新价") || strings.Contains(it.text, "总市值") || strings.Contains(it.text, "可用数量") ||
				strings.Contains(it.text, "可用余额") || strings.Contains(it.text, "可卖数量") {
				hits++
			}
		}
		if hits >= 3 {
			headerY = r.y
			for _, it := range r.items {
				t := strings.TrimSpace(it.text)
				switch {
				case strings.Contains(t, "代码"):
					colX["code"] = it.x
				case strings.Contains(t, "名称"):
					colX["name"] = it.x
				case strings.Contains(t, "证券总额") || strings.Contains(t, "股票余额") || strings.Contains(t, "股份余额") ||
					strings.Contains(t, "当前拥股") || strings.Contains(t, "当前持仓") || strings.Contains(t, "持仓数量") ||
					strings.Contains(t, "证券数量") || strings.Contains(t, "当前余额"):
					colX["qty"] = it.x
				case strings.Contains(t, "可用") || strings.Contains(t, "可卖"):
					colX["avail"] = it.x
				case strings.Contains(t, "成本") || strings.Contains(t, "保本") || strings.Contains(t, "均价"):
					colX["cost"] = it.x
				case strings.Contains(t, "最新价") || strings.Contains(t, "当前价") || strings.Contains(t, "市价"):
					colX["price"] = it.x
				case strings.Contains(t, "市值"):
					colX["mv"] = it.x
				case (strings.Contains(t, "盈亏") || strings.Contains(t, "浮盈")) && !strings.Contains(t, "率") && !strings.Contains(t, "比"):
					colX["pnl"] = it.x
				}
			}
			break
		}
	}

	for _, r := range rows {
		if headerY >= 0 && r.y <= headerY+6 {
			continue
		}
		sort.Slice(r.items, func(i, j int) bool { return r.items[i].x < r.items[j].x })
		// If we discovered header X coordinates, map each cell to nearest column!
		if len(colX) >= 3 {
			if p, ok := parseHoldingRowByHeaderX(brokerID, r.items, colX); ok {
				addPos(p)
				continue
			}
		}
		toks := make([]string, 0, len(r.items))
		for _, it := range r.items {
			toks = append(toks, it.text)
		}
		if p, ok := parseSingleHoldingRowTokens(brokerID, toks); ok {
			addPos(p)
		}
	}

	if mv <= 0 && len(positions) > 0 {
		for _, p := range positions {
			mv += p.MarketValue
		}
		if mv > 0 {
			hasMV = true
		}
	}
	if !hasEq && (hasCash || hasMV) {
		equity = cash + mv
		hasEq = equity > 0
	}
	if unreal == 0 && len(positions) > 0 {
		for _, p := range positions {
			unreal += p.UnrealizedPnL
		}
	}
	return
}

func parseHoldingRowByHeaderX(brokerID string, items []uiaRowItem, colX map[string]int) (types.Position, bool) {
	vals := map[string]string{}
	for _, it := range items {
		bestCol := ""
		bestDist := 999999
		for col, cx := range colX {
			d := it.x - cx
			if d < 0 {
				d = -d
			}
			if d < bestDist && d <= 90 {
				bestDist = d
				bestCol = col
			}
		}
		if bestCol != "" {
			if _, exists := vals[bestCol]; !exists {
				vals[bestCol] = strings.TrimSpace(it.text)
			}
		}
	}
	codeRaw := vals["code"]
	m := reUIACode6.FindStringSubmatch(codeRaw)
	if len(m) < 2 {
		return types.Position{}, false
	}
	qty, ok := parseCNFloatToken(vals["qty"])
	if !ok || qty <= 0 {
		return types.Position{}, false
	}
	avail, hasAvail := parseCNFloatToken(vals["avail"])
	if !hasAvail {
		if _, colPresent := colX["avail"]; !colPresent {
			avail = qty
		}
	}
	cost, _ := parseCNFloatToken(vals["cost"])
	price, _ := parseCNFloatToken(vals["price"])
	mv, _ := parseCNFloatToken(vals["mv"])
	pnl, hasPnl := parseCNFloatToken(vals["pnl"])
	if mv <= 0 && price > 0 {
		mv = qty * price
	}
	if !hasPnl && price > 0 && cost > 0 {
		pnl = (price - cost) * qty
	}
	pct := 0.0
	if cost > 0 && price > 0 {
		pct = ((price - cost) / cost) * 100.0
	}
	return types.Position{
		BrokerID:      brokerID,
		Symbol:        NormalizeHoldingSymbol(m[1]),
		DisplayName:   strings.TrimSpace(vals["name"]),
		Market:        types.MarketCNStock,
		Quantity:      qty,
		AvailableQty:  avail,
		AvgCost:       cost,
		CurrentPrice:  price,
		MarketValue:   mv,
		UnrealizedPnL: pnl,
		UnrealizedPct: pct,
	}, true
}

func splitRowTokens(raw string) []string {
	raw = strings.ReplaceAll(raw, "\t", " ")
	raw = strings.ReplaceAll(raw, "|", " ")
	return strings.Fields(raw)
}

func parseSingleHoldingRowTokens(brokerID string, toks []string) (types.Position, bool) {
	codeIdx := -1
	code6 := ""
	for i, t := range toks {
		if m := reUIACode6.FindStringSubmatch(strings.TrimSpace(t)); len(m) >= 2 && isLikelyCNAssetCode6(m[1]) {
			codeIdx = i
			code6 = m[1]
			break
		}
	}
	if codeIdx < 0 {
		return types.Position{}, false
	}
	name := ""
	var nums []float64
	for i := codeIdx + 1; i < len(toks); i++ {
		tok := strings.TrimSpace(toks[i])
		if tok == "" {
			continue
		}
		if v, ok := parseCNFloatToken(tok); ok {
			nums = append(nums, v)
		} else if name == "" && !strings.HasSuffix(tok, "%") && tok != "深圳A" && tok != "上海A" && tok != "沪A" && tok != "深A" {
			name = tok
		}
	}
	if len(nums) < 3 {
		return types.Position{}, false
	}
	// Standard CN broker grid order after code & name: [qty, avail, cost, price, mv, pnl]
	qty := nums[0]
	if qty <= 0 || math.Mod(qty, 1) != 0 {
		return types.Position{}, false
	}
	avail := qty
	cost := 0.0
	price := 0.0
	mv := 0.0
	pnl := 0.0
	if len(nums) >= 5 && nums[1] >= 0 && nums[1] <= qty && math.Mod(nums[1], 1) == 0 {
		avail = nums[1]
		cost = nums[2]
		price = nums[3]
		mv = nums[4]
		if len(nums) >= 6 {
			pnl = nums[5]
		}
	} else {
		cost = nums[1]
		price = nums[2]
		if len(nums) >= 4 {
			mv = nums[3]
		}
	}
	if mv <= 0 && price > 0 {
		mv = qty * price
	}
	if pnl == 0 && price > 0 && cost > 0 {
		pnl = (price - cost) * qty
	}
	pct := 0.0
	if cost > 0 && price > 0 {
		pct = ((price - cost) / cost) * 100.0
	}
	return types.Position{
		BrokerID:      brokerID,
		Symbol:        NormalizeHoldingSymbol(code6),
		DisplayName:   name,
		Market:        types.MarketCNStock,
		Quantity:      qty,
		AvailableQty:  avail,
		AvgCost:       cost,
		CurrentPrice:  price,
		MarketValue:   mv,
		UnrealizedPnL: pnl,
		UnrealizedPct: pct,
	}, true
}

func isLikelyCNAssetCode6(code6 string) bool {
	if len(code6) != 6 {
		return false
	}
	for _, pref := range []string{"00", "30", "60", "68", "15", "16", "18", "50", "51", "52", "56", "58", "43", "83", "87", "92"} {
		if strings.HasPrefix(code6, pref) {
			return true
		}
	}
	return false
}

// RescaleUIANodesToPhysicalRect maps UIA node coordinates from PowerShell's logical DPI coordinate space
// directly onto the exact Per-Monitor-V2 physical window rect obtained by Go's GetWindowRect(hwnd),
// completely eliminating runtime C# compilation (`Add-Type -TypeDefinition` / csc.exe) on Windows!
func RescaleUIANodesToPhysicalRect(nodes []UIANode, psRootX, psRootY, psRootW, psRootH, physX, physY, physW, physH int) []UIANode {
	if len(nodes) == 0 || psRootW <= 0 || psRootH <= 0 || physW <= 0 || physH <= 0 {
		return nodes
	}
	sx := float64(physW) / float64(psRootW)
	sy := float64(physH) / float64(psRootH)
	// Skip rescaling if already 1:1 physical coordinates (within 2% tolerance)
	if math.Abs(sx-1.0) < 0.02 && math.Abs(sy-1.0) < 0.02 && absInt(physX-psRootX) <= 4 && absInt(physY-psRootY) <= 4 {
		return nodes
	}
	out := make([]UIANode, len(nodes))
	for i, n := range nodes {
		cp := n
		if cp.W > 0 || cp.H > 0 {
			cp.X = physX + int(math.Round(float64(cp.X-psRootX)*sx))
			cp.Y = physY + int(math.Round(float64(cp.Y-psRootY)*sy))
			cp.W = int(math.Round(float64(cp.W) * sx))
			cp.H = int(math.Round(float64(cp.H) * sy))
		}
		out[i] = cp
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func isWin32EditableClass(cls string) bool {
	c := strings.ToLower(strings.TrimSpace(cls))
	if c == "" {
		return false
	}
	switch c {
	case "edit", "richedit", "richedit20w", "richedit20a", "richedit50w", "combobox", "comboboxex32",
		"tdxedit", "atl:edit", "qlineedit", "dui_edit", "wedit", "superedit", "maskededit":
		return true
	}
	return strings.Contains(c, "edit") || strings.Contains(c, "combobox")
}

func isWin32ButtonClass(cls string) bool {
	c := strings.ToLower(strings.TrimSpace(cls))
	return c == "button" || strings.Contains(c, "button") || strings.Contains(c, "btn")
}

func stripCNSpaces(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u3000", " ")), "")
}

// FindWin32OrderControls locates the 3 visible order input controls (code, price, quantity) and the Buy/Sell
// submit button using visible-only filtering, standard THS IDs, window-relative HiDPI spatial label-to-right matching
// (including clickable Button toggles such as 国投交易's 限价市价/数量金额), partial-label recovery,
// best-aligned 3-row Edit stack fallback, and bottom submit button matching (including spaced or owner-drawn red buttons next to 清除).
func FindWin32OrderControls(ctrls []Win32ChildCtrl, side types.Side, winX, winW int) (codeHWND, priceHWND, qtyHWND, submitHWND uintptr, ok bool) {
	// Filter to visible controls only (eliminates hidden controls on inactive Sell/Cancel/Market tabs!)
	vis := make([]Win32ChildCtrl, 0, len(ctrls))
	for _, c := range ctrls {
		if c.Visible && c.HWND != 0 {
			vis = append(vis, c)
		}
	}
	if len(vis) == 0 {
		return 0, 0, 0, 0, false
	}

	// Build parent->inner Edit map so ComboBox resolves to its actual editable child Edit HWND
	comboInnerEdit := make(map[uintptr]uintptr)
	for _, c := range vis {
		if strings.ToLower(strings.TrimSpace(c.ClassName)) == "edit" && c.ParentHWND != 0 {
			comboInnerEdit[c.ParentHWND] = c.HWND
		}
	}
	resolveEditable := func(c Win32ChildCtrl) uintptr {
		if strings.Contains(strings.ToLower(c.ClassName), "combo") {
			if inner, exists := comboInnerEdit[c.HWND]; exists && inner != 0 {
				return inner
			}
		}
		return c.HWND
	}

	// Pass 1: Standard 同花顺 xiadan.exe visible control IDs (0x408, 0x409, 0x40A, 0x3EE)
	for _, c := range vis {
		switch c.CtrlID {
		case 0x408:
			if codeHWND == 0 {
				codeHWND = resolveEditable(c)
			}
		case 0x409:
			if priceHWND == 0 {
				priceHWND = resolveEditable(c)
			}
		case 0x40A:
			if qtyHWND == 0 {
				qtyHWND = resolveEditable(c)
			}
		case 0x3EE:
			if submitHWND == 0 {
				submitHWND = c.HWND
			}
		}
	}
	if codeHWND != 0 && priceHWND != 0 && qtyHWND != 0 && submitHWND != 0 {
		return codeHWND, priceHWND, qtyHWND, submitHWND, true
	}

	var edits []Win32ChildCtrl
	var labels []Win32ChildCtrl
	var buttons []Win32ChildCtrl
	for _, c := range vis {
		if c.W <= 0 || c.H <= 0 {
			continue
		}
		if isWin32EditableClass(c.ClassName) {
			// Skip outer ComboBox if its inner visible Edit is already in vis (avoid duplicates)
			if strings.Contains(strings.ToLower(c.ClassName), "combo") && comboInnerEdit[c.HWND] != 0 {
				continue
			}
			edits = append(edits, c)
		} else {
			if isWin32ButtonClass(c.ClassName) {
				buttons = append(buttons, c)
			}
			// Include ANY visible non-Edit control with text (Static AND clickable Button toggles like 限价市价 / 数量金额!)
			if stripCNSpaces(c.Text) != "" {
				labels = append(labels, c)
			}
		}
	}

	isInOrderRegion := func(c Win32ChildCtrl) bool {
		if winW <= 0 {
			return true
		}
		relX := c.X - winX
		// Order panel sits within the left/center 78% of the window (using window-relative X, safe on any monitor!)
		return relX >= -20 && relX <= int(float64(winW)*0.78)
	}

	findEditByLabel := func(keywords []string, used map[uintptr]bool) (Win32ChildCtrl, bool) {
		// Pass 2: Spatial right-hand match (immune to Z-order mismatch, spin buttons, HiDPI, or Button-toggle labels!)
		for _, lb := range labels {
			t := stripCNSpaces(lb.Text)
			if t == "" || len([]rune(t)) > 16 {
				continue
			}
			matched := false
			for _, kw := range keywords {
				if kw != "" && strings.Contains(t, kw) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			lcy := lb.Y + lb.H/2
			bestIdx := -1
			bestScore := 999999
			for ei, ed := range edits {
				h := resolveEditable(ed)
				if used[h] || ed.W < 30 || ed.H < 10 || ed.H > 96 {
					continue
				}
				ecy := ed.Y + ed.H/2
				dy := absInt(ecy - lcy)
				dx := ed.X - lb.X
				if dy <= 48 && dx >= -16 && dx <= 540 {
					sc := dy*4 + dx
					if sc < bestScore {
						bestScore = sc
						bestIdx = ei
					}
				}
			}
			if bestIdx >= 0 {
				return edits[bestIdx], true
			}
		}
		return Win32ChildCtrl{}, false
	}

	used := make(map[uintptr]bool)
	var codeCtrl, priceCtrl, qtyCtrl Win32ChildCtrl
	hasCode, hasPrice, hasQty := false, false, false

	if c, okC := findEditByLabel([]string{"证券代码", "股票代码", "标的代码", "代码"}, used); okC {
		codeCtrl, hasCode = c, true
		used[resolveEditable(c)] = true
	}
	priceKWs := []string{"买入价格", "限价市价", "委托价格", "限价", "市价", "价格"}
	qtyKWs := []string{"买入数量", "数量金额", "委托数量", "买入股数", "股数", "数量"}
	if side == types.SideSell {
		priceKWs = []string{"卖出价格", "限价市价", "委托价格", "限价", "市价", "价格"}
		qtyKWs = []string{"卖出数量", "数量金额", "委托数量", "卖出股数", "股数", "数量"}
	}
	if p, okP := findEditByLabel(priceKWs, used); okP {
		priceCtrl, hasPrice = p, true
		used[resolveEditable(p)] = true
	}
	if q, okQ := findEditByLabel(qtyKWs, used); okQ {
		qtyCtrl, hasQty = q, true
		used[resolveEditable(q)] = true
	}

	// Pass 3a: Partial-label recovery — if codeCtrl was anchored by label (e.g. 证券代码 Static)
	// while price/qty labels are owner-drawn or custom widgets, locate the 2 stacked Edits directly beneath codeCtrl!
	if hasCode && (!hasPrice || !hasQty) {
		var below []Win32ChildCtrl
		for _, ed := range edits {
			h := resolveEditable(ed)
			if h == resolveEditable(codeCtrl) {
				continue
			}
			if ed.W >= 36 && ed.W <= 560 && ed.H >= 12 && ed.H <= 96 &&
				ed.Y > codeCtrl.Y+12 && ed.Y <= codeCtrl.Y+420 &&
				absInt(ed.X-codeCtrl.X) <= 130 {
				below = append(below, ed)
			}
		}
		sort.SliceStable(below, func(i, j int) bool {
			if below[i].Y != below[j].Y {
				return below[i].Y < below[j].Y
			}
			return below[i].X < below[j].X
		})
		if !hasPrice && !hasQty && len(below) >= 2 {
			priceCtrl, hasPrice = below[0], true
			qtyCtrl, hasQty = below[1], true
		} else if !hasPrice && hasQty {
			for _, ed := range below {
				if ed.Y < qtyCtrl.Y && resolveEditable(ed) != resolveEditable(qtyCtrl) {
					priceCtrl, hasPrice = ed, true
					break
				}
			}
		} else if hasPrice && !hasQty {
			for _, ed := range below {
				if ed.Y > priceCtrl.Y && resolveEditable(ed) != resolveEditable(priceCtrl) {
					qtyCtrl, hasQty = ed, true
					break
				}
			}
		}
	}

	// Pass 3b: Full 3-row vertical Edit stack fallback (handles owner-drawn labels AND HiDPI + left "-" spin button offset!)
	if (!hasCode || !hasPrice || !hasQty) && len(edits) >= 3 {
		var cand []Win32ChildCtrl
		for _, ed := range edits {
			if ed.W >= 40 && ed.W <= 560 && ed.H >= 12 && ed.H <= 96 && isInOrderRegion(ed) {
				cand = append(cand, ed)
			}
		}
		sort.SliceStable(cand, func(i, j int) bool {
			if cand[i].Y != cand[j].Y {
				return cand[i].Y < cand[j].Y
			}
			return cand[i].X < cand[j].X
		})
		bestPenalty := 999999
		var bestStack [3]Win32ChildCtrl
		foundStack := false
		for i := 0; i < len(cand); i++ {
			for j := i + 1; j < len(cand); j++ {
				gap1 := cand[j].Y - cand[i].Y
				if gap1 < 16 || gap1 > 240 || absInt(cand[j].X-cand[i].X) > 120 {
					continue
				}
				for k := j + 1; k < len(cand); k++ {
					gap2 := cand[k].Y - cand[j].Y
					if gap2 < 16 || gap2 > 240 || absInt(cand[k].X-cand[j].X) > 120 || absInt(cand[k].X-cand[i].X) > 120 {
						continue
					}
					// Prefer evenly spaced, well-aligned 3-row order stack over stray top search bars!
					pen := absInt(gap1-gap2)*3 + absInt(cand[j].X-cand[k].X)*2 + absInt(cand[i].X-cand[j].X)
					if pen < bestPenalty {
						bestPenalty = pen
						bestStack = [3]Win32ChildCtrl{cand[i], cand[j], cand[k]}
						foundStack = true
					}
				}
			}
		}
		if foundStack {
			codeCtrl, priceCtrl, qtyCtrl = bestStack[0], bestStack[1], bestStack[2]
			hasCode, hasPrice, hasQty = true, true, true
		}
	}

	if hasCode {
		codeHWND = resolveEditable(codeCtrl)
	}
	if hasPrice {
		priceHWND = resolveEditable(priceCtrl)
	}
	if hasQty {
		qtyHWND = resolveEditable(qtyCtrl)
	}

	// Pass 4: Exact Submit Button Matching (visible button strictly BELOW codeCtrl, strongly preferring below qtyCtrl!)
	wantBtns := []string{"买入下单", "确认买入", "立即买入", "买入(B)", "买入[B]", "买入", "下单"}
	if side == types.SideSell {
		wantBtns = []string{"卖出下单", "确认卖出", "立即卖出", "卖出(S)", "卖出[S]", "卖出", "下单"}
	}
	bestBtnScore := -1
	var clearBtn *Win32ChildCtrl
	for i := range buttons {
		b := buttons[i]
		name := stripCNSpaces(b.Text)
		if name == "清除" || name == "重置" || name == "清空" {
			cp := b
			clearBtn = &cp
		}
		if name == "" || strings.Contains(name, "[F1]") || strings.Contains(name, "[F2]") || strings.Contains(name, "撤") || strings.Contains(name, "清除") || strings.Contains(name, "重置") {
			continue
		}
		// Never mistake a top 买入/卖出 tab above 证券代码 for the submit button!
		if hasCode && b.Y < codeCtrl.Y {
			continue
		}
		sc := 0
		for prio, kw := range wantBtns {
			if name == kw {
				sc = 100 - prio*10
				break
			}
			if strings.Contains(name, kw) && len([]rune(name)) <= 8 {
				sc = 60 - prio*10
				break
			}
		}
		if sc == 0 {
			continue
		}
		if hasQty && b.Y >= qtyCtrl.Y+qtyCtrl.H-12 {
			sc += 80
		}
		if clearBtn != nil && absInt(b.Y-clearBtn.Y) <= 24 && b.X > clearBtn.X {
			sc += 40
		}
		if hasCode && absInt(b.X-codeCtrl.X) <= 260 {
			sc += 20
		}
		if b.W >= 72 {
			sc += 12
		}
		if sc > bestBtnScore {
			bestBtnScore = sc
			submitHWND = b.HWND
		}
	}

	// Pass 4b: Owner-drawn (BS_OWNERDRAW) prominent action button fallback directly below qtyCtrl
	// (handles dark-skinned MFC/TDX clients like 国投交易 where the red 买入 / blue 卖出 button paints its own label!)
	if submitHWND == 0 && hasCode && hasPrice && hasQty {
		bestOwnerScore := -1
		for _, b := range buttons {
			if !b.Enabled || b.W < 76 || b.H < 22 || b.H > 96 {
				continue
			}
			name := stripCNSpaces(b.Text)
			// Skip buttons with unrelated non-empty text (like 清除, 全部, 1/2, 撤买, 撤卖, 全撤)
			if name != "" {
				continue
			}
			if b.Y < qtyCtrl.Y+qtyCtrl.H-6 || b.Y > qtyCtrl.Y+300 {
				continue
			}
			if b.X < codeCtrl.X-180 || b.X > codeCtrl.X+codeCtrl.W+220 {
				continue
			}
			sc := b.W
			if clearBtn != nil && absInt(b.Y-clearBtn.Y) <= 28 && b.X > clearBtn.X {
				sc += 400
			}
			if sc > bestOwnerScore {
				bestOwnerScore = sc
				submitHWND = b.HWND
			}
		}
	}

	ok = codeHWND != 0 && priceHWND != 0 && qtyHWND != 0 && submitHWND != 0
	return
}

// FindWin32SideSwitchButton locates a visible top "买入"/"卖出" tab or left sidebar "买入[F1]"/"卖出[F2]"
// Win32 control when the broker panel needs to switch sides before submitting an order.
func FindWin32SideSwitchButton(ctrls []Win32ChildCtrl, side types.Side, codeY int) (uintptr, string) {
	tabWord := "买入"
	hotkeyWord := "买入[F1]"
	if side == types.SideSell {
		tabWord = "卖出"
		hotkeyWord = "卖出[F2]"
	}
	var bestHWND uintptr
	var bestCls string
	bestScore := -1
	for _, c := range ctrls {
		if !c.Visible || !c.Enabled || c.HWND == 0 || c.W <= 0 || c.H <= 0 {
			continue
		}
		t := stripCNSpaces(c.Text)
		if t == "" || strings.Contains(t, "撤") {
			continue
		}
		sc := 0
		if strings.Contains(t, hotkeyWord) {
			sc = 90
		} else if t == tabWord {
			if codeY > 0 && c.Y < codeY {
				sc = 120
			} else if codeY == 0 && isWin32ButtonClass(c.ClassName) {
				sc = 60
			}
		}
		if sc > bestScore {
			bestScore = sc
			bestHWND = c.HWND
			bestCls = c.ClassName
		}
	}
	return bestHWND, bestCls
}

// InspectWin32PopupControls classifies a separate visible Win32 popup window belonging strictly to brokerPID
// (both standard #32770 dialogs AND custom MFC/TDX/安翼 dialog classes) in pure Go with zero PowerShell.
func InspectWin32PopupControls(dialogTitle string, ctrls []Win32ChildCtrl) (action string, reason string, clickHWND uintptr, clickClass string) {
	loginKeywords := []string{"用户登录", "交易登录", "通讯密码", "重新登录", "请输入密码", "交易密码", "会话超时", "界面锁定", "解锁"}
	rejectKeywords := []string{
		"不足", "失败", "错误", "非交易", "无效", "超出", "停牌", "锁定", "禁止", "不能", "未开通", "限售",
		"超时", "重新登录", "未登录", "断开", "未连接", "休市", "废单", "涨停", "跌停", "冻结", "整数倍", "权限", "异常", "解锁",
	}

	var texts []string
	if t := strings.TrimSpace(dialogTitle); t != "" {
		texts = append(texts, t)
	}
	var visBtns []Win32ChildCtrl
	for _, c := range ctrls {
		if !c.Visible || c.HWND == 0 {
			continue
		}
		if isWin32ButtonClass(c.ClassName) {
			visBtns = append(visBtns, c)
		}
		if txt := strings.TrimSpace(c.Text); txt != "" && !isWin32ButtonClass(c.ClassName) {
			texts = append(texts, txt)
		}
	}
	if len(texts) == 0 && len(visBtns) == 0 {
		return "none", "", 0, ""
	}
	combined := strings.Join(texts, " ")
	// Never mistake a detached main trading panel for a popup dialog!
	if strings.Contains(combined, "账户简况") || strings.Contains(combined, "持仓/查询") || strings.Contains(combined, "证券总额") {
		return "none", "", 0, ""
	}

	findBtn := func(keywords []string) (uintptr, string) {
		for _, kw := range keywords {
			for _, b := range visBtns {
				if !b.Enabled {
					continue
				}
				name := stripCNSpaces(b.Text)
				if name == kw || (strings.Contains(name, kw) && len([]rune(name)) <= 8) {
					return b.HWND, b.ClassName
				}
			}
		}
		return 0, ""
	}

	for _, lkw := range loginKeywords {
		if strings.Contains(combined, lkw) {
			return "reject", "券商客户端会话已锁定或需要重新输入密码登录，请在券商窗口完成登录后自动恢复", 0, ""
		}
	}

	hasSuccessHint := strings.Contains(combined, "委托成功") || strings.Contains(combined, "合同编号") || strings.Contains(combined, "委托已提交")
	if !hasSuccessHint {
		for _, rkw := range rejectKeywords {
			if strings.Contains(combined, rkw) {
				bestMsg := ""
				for _, seg := range texts {
					if strings.Contains(seg, rkw) && len([]rune(seg)) > len([]rune(bestMsg)) && len([]rune(seg)) <= 140 {
						bestMsg = seg
					}
				}
				if bestMsg == "" {
					bestMsg = combined
				}
				h, cls := findBtn([]string{"取消", "否(N)", "关闭", "我知道了", "确定", "好的"})
				return "reject", strings.TrimSpace(bestMsg), h, cls
			}
		}
	}

	hasOrderContext := hasSuccessHint || strings.Contains(combined, "委托") || strings.Contains(combined, "买入") ||
		strings.Contains(combined, "卖出") || strings.Contains(combined, "确认") ||
		strings.Contains(combined, "数量") || strings.Contains(combined, "价格") || strings.Contains(combined, "提示")
	if hasOrderContext {
		if h, cls := findBtn([]string{"是(Y)", "确认下单", "确认买入", "确认卖出", "确定买入", "确定卖出", "是(&Y)", "确认", "确定", "是", "我知道了"}); h != 0 {
			return "confirm", "", h, cls
		}
	}
	return "none", "", 0, ""
}

// FindUIASideSwitchTab locates the top "买入"/"卖出" tab or left sidebar "买入[F1]"/"卖出[F2]" node
// when a modern broker UI is currently showing the opposite side's order panel.
func FindUIASideSwitchTab(nodes []UIANode, side types.Side, codeNodeY int) (*UIANode, bool) {
	tabWord := "买入"
	hotkeyWord := "买入[F1]"
	if side == types.SideSell {
		tabWord = "卖出"
		hotkeyWord = "卖出[F2]"
	}
	var best *UIANode
	bestScore := -1
	for i := range nodes {
		n := nodes[i]
		if n.W <= 0 || n.H <= 0 {
			continue
		}
		t := strings.TrimSpace(n.Name)
		if t == "" || strings.Contains(t, "撤") {
			continue
		}
		sc := 0
		if strings.Contains(t, hotkeyWord) {
			sc = 90
		} else if t == tabWord {
			// Top side tab sits above codeNodeY (or near the upper half of the order card)
			if codeNodeY > 0 && n.Y < codeNodeY {
				sc = 110
			} else if codeNodeY == 0 {
				sc = 60
			}
		}
		if sc > bestScore {
			bestScore = sc
			cp := n
			best = &cp
		}
	}
	return best, best != nil
}

// FindUIATradeTargets locates the 3 order inputs (stock code, price, quantity) and the submit button
// inside a modern desktop broker UI (国投交易/安翼, 国泰海通富易, 东财, 华泰, 中信至信, 银河海王星, 广发易淘金, 平安智投, 金太阳, 同花顺新版)
// via standard Edit/ComboBox/Spinner matching, DirectUI Custom/Document/Pane matching, and verified label-to-right spatial fallback.
func FindUIATradeTargets(nodes []UIANode, side types.Side) (codeNode, priceNode, qtyNode, submitNode *UIANode, ok bool) {
	var edits []int
	var softInputs []int
	var buttons []int
	var softButtons []int
	for i, n := range nodes {
		lt := strings.ToLower(n.ControlType)
		switch lt {
		case "edit", "combobox", "spinner", "document":
			edits = append(edits, i)
		case "button":
			buttons = append(buttons, i)
		case "custom", "pane":
			if n.W >= 45 && n.W <= 420 && n.H >= 14 && n.H <= 60 {
				if n.HasValuePattern || n.Focusable {
					edits = append(edits, i)
				} else {
					softInputs = append(softInputs, i)
				}
			}
			if n.W >= 36 && n.H >= 18 && strings.TrimSpace(n.Name) != "" {
				softButtons = append(softButtons, i)
			}
		case "text", "listitem":
			if n.W >= 36 && n.H >= 18 && strings.TrimSpace(n.Name) != "" {
				softButtons = append(softButtons, i)
			}
		}
	}

	findLabelNode := func(keywords []string) *UIANode {
		for _, n := range nodes {
			if n.W <= 0 && n.H <= 0 {
				continue
			}
			t := strings.TrimSpace(n.Name)
			if t == "" || len([]rune(t)) > 16 {
				continue
			}
			for _, kw := range keywords {
				if kw != "" && strings.Contains(t, kw) {
					cp := n
					return &cp
				}
			}
		}
		return nil
	}

	findInputByLabel := func(keywords []string, pool []int) *UIANode {
		// Pass 1: Input node's own Name or AutomationID matches
		for _, ei := range pool {
			comb := nodes[ei].Name + " " + nodes[ei].AutomationID
			for _, kw := range keywords {
				if kw != "" && strings.Contains(comb, kw) {
					cp := nodes[ei]
					return &cp
				}
			}
		}
		// Pass 2: Spatial match directly to the right of a matching Text/Label node
		for _, n := range nodes {
			if n.W == 0 && n.H == 0 {
				continue
			}
			t := strings.TrimSpace(n.Name)
			matched := false
			for _, kw := range keywords {
				if kw != "" && strings.Contains(t, kw) && len([]rune(t)) <= 16 {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			cy := n.Y + n.H/2
			bestIdx := -1
			bestDist := 999999
			for _, ei := range pool {
				e := nodes[ei]
				if e.W <= 0 || e.H <= 0 {
					continue
				}
				ecy := e.Y + e.H/2
				dy := absInt(ecy - cy)
				dx := e.X - n.X
				if dy <= 30 && dx >= -10 && dx < 360 {
					score := dy*4 + dx
					if score < bestDist {
						bestDist = score
						bestIdx = ei
					}
				}
			}
			if bestIdx >= 0 {
				cp := nodes[bestIdx]
				return &cp
			}
		}
		return nil
	}

	codeKWs := []string{"证券代码", "股票代码", "标的代码", "代码"}
	priceKWs := []string{"买入价格", "限价市价", "委托价格", "价格"}
	qtyKWs := []string{"买入数量", "数量金额", "委托数量", "买入股数", "股数", "数量"}
	if side == types.SideSell {
		priceKWs = []string{"卖出价格", "限价市价", "委托价格", "价格"}
		qtyKWs = []string{"卖出数量", "数量金额", "委托数量", "卖出股数", "股数", "数量"}
	}

	codeNode = findInputByLabel(codeKWs, edits)
	priceNode = findInputByLabel(priceKWs, edits)
	qtyNode = findInputByLabel(qtyKWs, edits)

	// Secondary pass: custom DirectUI/Qt container inputs (Custom/Pane) sitting right of labels
	if codeNode == nil && len(softInputs) > 0 {
		codeNode = findInputByLabel(codeKWs, softInputs)
	}
	if priceNode == nil && len(softInputs) > 0 {
		priceNode = findInputByLabel(priceKWs, softInputs)
	}
	if qtyNode == nil && len(softInputs) > 0 {
		qtyNode = findInputByLabel(qtyKWs, softInputs)
	}

	// Verified Label-Anchor Fallback for owner-drawn DirectUI panels (e.g. 国投交易 dark skin where
	// UIA exposes the 3 exact aligned labels 证券代码 / 限价市价 / 数量金额 + bottom 买入/卖出 button,
	// while custom-drawn input boxes sit immediately to the right of each label!)
	if codeNode == nil || priceNode == nil || qtyNode == nil {
		lbCode := findLabelNode([]string{"证券代码", "股票代码", "标的代码"})
		lbPrice := findLabelNode([]string{"限价市价", "买入价格", "卖出价格", "委托价格"})
		lbQty := findLabelNode([]string{"数量金额", "买入数量", "卖出数量", "委托数量"})
		if lbCode != nil && lbPrice != nil && lbQty != nil &&
			absInt(lbCode.X-lbPrice.X) <= 32 && absInt(lbPrice.X-lbQty.X) <= 32 &&
			lbCode.Y < lbPrice.Y && lbPrice.Y < lbQty.Y && (lbQty.Y-lbCode.Y) <= 320 {
			makeRightBox := func(lb *UIANode) *UIANode {
				h := lb.H
				if h < 22 {
					h = 26
				}
				gap := lb.W / 2
				if gap < 28 {
					gap = 28
				}
				boxW := (lb.W * 3) / 2
				if boxW < 96 {
					boxW = 96
				}
				return &UIANode{
					ControlType: "Custom",
					Name:        lb.Name + "_input",
					X:           lb.X + lb.W + gap,
					Y:           lb.Y,
					W:           boxW,
					H:           h,
				}
			}
			if codeNode == nil {
				codeNode = makeRightBox(lbCode)
			}
			if priceNode == nil {
				priceNode = makeRightBox(lbPrice)
			}
			if qtyNode == nil {
				qtyNode = makeRightBox(lbQty)
			}
		}
	}

	// Submit button: prefer prominent bottom action button (Y below qtyNode when multiple "买入" tabs exist!)
	wantBtns := []string{"买入下单", "确认买入", "立即买入", "买入(B)", "买入", "下单"}
	if side == types.SideSell {
		wantBtns = []string{"卖出下单", "确认卖出", "立即卖出", "卖出(S)", "卖出", "下单"}
	}
	scoreButtonPool := func(pool []int, requireBelowQty bool) *UIANode {
		bestBtnIdx := -1
		bestScore := -1
		for _, bi := range pool {
			b := nodes[bi]
			if b.W <= 0 || b.H <= 0 {
				continue
			}
			name := strings.TrimSpace(b.Name)
			if name == "" || strings.Contains(name, "[F1]") || strings.Contains(name, "[F2]") || strings.Contains(name, "撤") || strings.Contains(name, "清除") {
				continue
			}
			if requireBelowQty && qtyNode != nil && b.Y <= qtyNode.Y {
				continue
			}
			score := 0
			for prio, kw := range wantBtns {
				if name == kw {
					score = 100 - prio*10
					break
				}
				if strings.Contains(name, kw) && len([]rune(name)) <= 8 {
					score = 60 - prio*10
					break
				}
			}
			if score == 0 {
				continue
			}
			// In 国投交易/东财/富易, there is a top tab "买入" AND a big bottom button "买入" below 数量; prefer the one below qtyNode!
			if qtyNode != nil && b.Y > qtyNode.Y {
				score += 60
			} else if codeNode != nil && b.Y < codeNode.Y {
				// Do NOT pick a top tab sitting above 证券代码 as the submit button!
				continue
			}
			if b.W >= 80 {
				score += 12
			}
			if b.HasInvokePattern {
				score += 10
			}
			if score > bestScore {
				bestScore = score
				bestBtnIdx = bi
			}
		}
		if bestBtnIdx >= 0 {
			cp := nodes[bestBtnIdx]
			return &cp
		}
		return nil
	}

	submitNode = scoreButtonPool(buttons, false)
	if submitNode == nil && len(softButtons) > 0 {
		submitNode = scoreButtonPool(softButtons, true)
	}

	ok = codeNode != nil && priceNode != nil && qtyNode != nil && submitNode != nil
	return
}

// FindUIACancelTarget locates the cancel-all / cancel button (全撤 / 一键全撤 / 撤单) in a modern desktop broker UI.
func FindUIACancelTarget(nodes []UIANode) (*UIANode, bool) {
	for _, want := range []string{"一键全撤", "全部撤单", "全撤", "撤单(Z)", "撤单"} {
		for _, n := range nodes {
			lt := strings.ToLower(n.ControlType)
			if lt != "button" && lt != "custom" && lt != "text" {
				continue
			}
			t := strings.TrimSpace(n.Name)
			if t == want || (strings.Contains(t, want) && !strings.Contains(t, "[F3]")) {
				cp := n
				return &cp, true
			}
		}
	}
	return nil, false
}

// UIAClickPointForInput computes a safe click coordinate inside an input box, shifting slightly left of center
// on wide composite boxes (>= 130px) so broker widgets with right-hand "股东▾" or "+ / 股 / 🔒" controls
// always receive focus inside the editable text area rather than triggering a dropdown or spin button.
func UIAClickPointForInput(n *UIANode) (int, int) {
	if n == nil || (n.W <= 0 && n.H <= 0) {
		return 0, 0
	}
	cx := n.X + n.W/2
	if n.W >= 130 {
		cx = n.X + int(math.Round(float64(n.W)*0.42))
	}
	cy := n.Y + n.H/2
	return cx, cy
}

// InspectUIAPopupDialog classifies a modern Qt/DirectUI/CEF popup (or in-window modal overlay when inWindowOverlay=true)
// belonging to a broker process into:
//   - "reject": error, rejection, or session-lock/password prompt (NEVER confirms; returns reason + safe dismiss button if any)
//   - "confirm": clean order confirmation dialog (returns the exact confirm button to click)
//   - "none": no actionable confirmation or rejection dialog detected
func InspectUIAPopupDialog(nodes []UIANode, inWindowOverlay bool) (action string, reason string, clickNode *UIANode) {
	if len(nodes) == 0 {
		return "none", "", nil
	}
	loginKeywords := []string{"用户登录", "交易登录", "通讯密码", "重新登录", "请输入密码", "交易密码", "会话超时", "界面锁定", "解锁"}
	rejectKeywords := []string{
		"不足", "失败", "错误", "非交易", "无效", "超出", "停牌", "锁定", "禁止", "不能", "未开通", "限售",
		"超时", "重新登录", "未登录", "断开", "未连接", "休市", "废单", "涨停", "跌停", "冻结", "整数倍", "权限", "异常", "解锁",
	}

	var texts []string
	for _, n := range nodes {
		if t := strings.TrimSpace(n.Name); t != "" {
			texts = append(texts, t)
		}
		if v := strings.TrimSpace(n.Value); v != "" && v != strings.TrimSpace(n.Name) {
			texts = append(texts, v)
		}
	}
	combined := strings.Join(texts, " ")

	findBtn := func(keywords []string) *UIANode {
		for _, kw := range keywords {
			for i := range nodes {
				n := nodes[i]
				if n.W <= 0 || n.H <= 0 {
					continue
				}
				lt := strings.ToLower(n.ControlType)
				if lt != "button" && lt != "custom" && lt != "pane" && lt != "text" {
					continue
				}
				t := strings.TrimSpace(n.Name)
				if t == kw || (strings.Contains(t, kw) && len([]rune(t)) <= 8) {
					cp := n
					return &cp
				}
			}
		}
		return nil
	}

	for _, lkw := range loginKeywords {
		if strings.Contains(combined, lkw) {
			return "reject", "券商客户端会话已锁定或需要重新输入密码登录，请在券商窗口完成登录后自动恢复", nil
		}
	}

	hasSuccessHint := strings.Contains(combined, "委托成功") || strings.Contains(combined, "合同编号") || strings.Contains(combined, "委托已提交")
	if !hasSuccessHint {
		for _, rkw := range rejectKeywords {
			if strings.Contains(combined, rkw) {
				// Pick the most descriptive sentence containing the rejection keyword
				bestMsg := ""
				for _, seg := range texts {
					if strings.Contains(seg, rkw) && len([]rune(seg)) > len([]rune(bestMsg)) && len([]rune(seg)) <= 120 {
						bestMsg = seg
					}
				}
				if bestMsg == "" {
					bestMsg = combined
					if len([]rune(bestMsg)) > 120 {
						bestMsg = string([]rune(bestMsg)[:120])
					}
				}
				dismiss := findBtn([]string{"取消", "否(N)", "关闭", "我知道了", "确定", "好的"})
				return "reject", strings.TrimSpace(bestMsg), dismiss
			}
		}
	}

	if inWindowOverlay {
		// Inside the main broker window, require explicit modal confirmation wording or explicit confirmation button title
		// so we never click unrelated buttons on the main trading screen!
		if btn := findBtn([]string{"确认买入", "确认卖出", "确认下单", "确定买入", "确定卖出", "确认委托", "继续委托"}); btn != nil {
			return "confirm", "", btn
		}
		hasModalPrompt := strings.Contains(combined, "委托确认") || strings.Contains(combined, "买入确认") ||
			strings.Contains(combined, "卖出确认") || strings.Contains(combined, "是否确认") ||
			strings.Contains(combined, "确认要买入") || strings.Contains(combined, "确认要卖出") ||
			strings.Contains(combined, "交易确认") || hasSuccessHint
		if hasModalPrompt {
			if btn := findBtn([]string{"是(Y)", "是(&Y)", "确认", "确定", "我知道了"}); btn != nil {
				return "confirm", "", btn
			}
		}
		return "none", "", nil
	}

	// Separate top-level dialog belonging strictly to brokerPID (never mistake a full detached trade window for a popup!)
	if strings.Contains(combined, "账户简况") || strings.Contains(combined, "持仓/查询") || strings.Contains(combined, "证券总额") {
		return "none", "", nil
	}
	hasOrderContext := hasSuccessHint || strings.Contains(combined, "委托") || strings.Contains(combined, "买入") ||
		strings.Contains(combined, "卖出") || strings.Contains(combined, "确认") ||
		strings.Contains(combined, "数量") || strings.Contains(combined, "价格") || strings.Contains(combined, "提示")
	if hasOrderContext {
		if btn := findBtn([]string{"是(Y)", "确认下单", "确认买入", "确认卖出", "确定买入", "确定卖出", "是(&Y)", "确认", "确定", "是", "我知道了"}); btn != nil {
			return "confirm", "", btn
		}
	}
	return "none", "", nil
}

// ParseWin32HoldingsTSV parses tab-separated holdings copied from THS xiadan.exe, TDX, EastMoney, Fuyi, or 国投交易 tables.
func ParseWin32HoldingsTSV(brokerID, tsv string) []types.Position {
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
	iCode := colIdx("证券代码", "股票代码", "标的代码", "代码")
	iName := colIdx("证券名称", "股票名称", "名称")
	iQty := colIdx("证券总额", "股票余额", "当前拥股", "当前持仓", "持仓数量", "证券数量", "股份余额", "当前余额")
	iAvail := colIdx("可用数量", "可用余额", "可卖数量", "可用股份", "可用")
	iCost := colIdx("参考成本价", "成本价", "保本价", "买入均价", "参考成本", "成本")
	iPrice := colIdx("最新价", "市价", "当前价")
	iMV := colIdx("总市值", "最新市值", "市值", "参考市值")
	iPnL := colIdx("参考盈亏", "参考浮盈", "浮动盈亏", "盈亏")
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
		avail := qty
		if iAvail >= 0 {
			avail, _ = strconv.ParseFloat(strings.ReplaceAll(getCol(iAvail), ",", ""), 64)
		}
		cost, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iCost), ",", ""), 64)
		price, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iPrice), ",", ""), 64)
		mv, _ := strconv.ParseFloat(strings.ReplaceAll(getCol(iMV), ",", ""), 64)
		if mv <= 0 && price > 0 {
			mv = qty * price
		}
		unreal := (price - cost) * qty
		if iPnL >= 0 {
			if parsedPnl, ok := parseCNFloatToken(getCol(iPnL)); ok {
				unreal = parsedPnl
			}
		}
		unrealPct := 0.0
		if cost > 0 && price > 0 {
			unrealPct = ((price - cost) / cost) * 100.0
		}
		out = append(out, types.Position{
			BrokerID:      brokerID,
			Symbol:        sym,
			DisplayName:   getCol(iName),
			Market:        types.MarketCNStock,
			Quantity:      qty,
			AvailableQty:  avail,
			AvgCost:       cost,
			CurrentPrice:  price,
			MarketValue:   mv,
			UnrealizedPnL: unreal,
			UnrealizedPct: unrealPct,
		})
	}
	return out
}
