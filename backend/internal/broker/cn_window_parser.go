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
	ControlType  string `json:"t"`
	Name         string `json:"n"`
	Value        string `json:"v,omitempty"`
	AutomationID string `json:"id,omitempty"`
	X            int    `json:"x"`
	Y            int    `json:"y"`
	W            int    `json:"w"`
	H            int    `json:"h"`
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

// FindUIATradeTargets locates the 3 order inputs (stock code, price, quantity) and the submit button
// inside a modern desktop broker UI (国投交易/安翼, 国泰海通富易, 东财, 华泰, 中信至信, 银河海王星, 广发易淘金, 平安智投, 金太阳, 同花顺新版) via label + spatial matching.
func FindUIATradeTargets(nodes []UIANode, side types.Side) (codeNode, priceNode, qtyNode, submitNode *UIANode, ok bool) {
	var edits []int
	var buttons []int
	for i, n := range nodes {
		lt := strings.ToLower(n.ControlType)
		if lt == "edit" || lt == "combobox" || lt == "spinner" {
			edits = append(edits, i)
		} else if lt == "button" {
			buttons = append(buttons, i)
		}
	}

	findEditByLabel := func(keywords []string) *UIANode {
		// Pass 1: Edit node's own Name or AutomationID matches
		for _, ei := range edits {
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
			for _, ei := range edits {
				e := nodes[ei]
				ecy := e.Y + e.H/2
				dy := ecy - cy
				if dy < 0 {
					dy = -dy
				}
				dx := e.X - n.X
				if dy <= 28 && dx >= -10 && dx < 320 {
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

	codeNode = findEditByLabel([]string{"证券代码", "股票代码", "标的代码", "代码"})
	if side == types.SideBuy {
		priceNode = findEditByLabel([]string{"买入价格", "限价市价", "委托价格", "价格"})
		qtyNode = findEditByLabel([]string{"买入数量", "数量金额", "委托数量", "买入股数", "股数", "数量"})
	} else {
		priceNode = findEditByLabel([]string{"卖出价格", "限价市价", "委托价格", "价格"})
		qtyNode = findEditByLabel([]string{"卖出数量", "数量金额", "委托数量", "卖出股数", "股数", "数量"})
	}

	// Submit button: prefer the prominent bottom action button (Y below qtyNode when multiple "买入" tabs exist!)
	wantBtns := []string{"买入下单", "确认买入", "立即买入", "买入(B)", "买入", "下单"}
	if side == types.SideSell {
		wantBtns = []string{"卖出下单", "确认卖出", "立即卖出", "卖出(S)", "卖出", "下单"}
	}
	bestBtnIdx := -1
	bestScore := -1
	for _, bi := range buttons {
		b := nodes[bi]
		name := strings.TrimSpace(b.Name)
		if name == "" || strings.Contains(name, "[F1]") || strings.Contains(name, "[F2]") || strings.Contains(name, "撤") {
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
			score += 50
		}
		if b.W >= 80 {
			score += 10
		}
		if score > bestScore {
			bestScore = score
			bestBtnIdx = bi
		}
	}
	if bestBtnIdx >= 0 {
		cp := nodes[bestBtnIdx]
		submitNode = &cp
	}

	ok = codeNode != nil && priceNode != nil && qtyNode != nil && submitNode != nil
	return
}

// FindUIACancelTarget locates the cancel-all / cancel button (全撤 / 一键全撤 / 撤单) in a modern desktop broker UI.
func FindUIACancelTarget(nodes []UIANode) (*UIANode, bool) {
	for _, want := range []string{"一键全撤", "全部撤单", "全撤", "撤单(Z)", "撤单"} {
		for _, n := range nodes {
			if strings.ToLower(n.ControlType) != "button" {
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
