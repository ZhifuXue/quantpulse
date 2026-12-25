package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParsedHoldingItem represents a single holding extracted from freeform user paste (e.g. from 国投证券 App / 同花顺 / 微信 / 备忘录).
type ParsedHoldingItem struct {
	Symbol       string  `json:"symbol"`
	Name         string  `json:"name"`
	Quantity     float64 `json:"quantity"`
	AvgCost      float64 `json:"avgCost"`
	CurrentPrice float64 `json:"currentPrice"`
	SourceLine   string  `json:"sourceLine,omitempty"`
}

// ParseHoldingsResult returns recognized real holdings, optional detected available cash, and skipped notes.
type ParseHoldingsResult struct {
	Holdings     []ParsedHoldingItem `json:"holdings"`
	DetectedCash float64             `json:"detectedCash,omitempty"`
	HasCash      bool                `json:"hasCash"`
	SkippedLines []string            `json:"skippedLines,omitempty"`
	Message      string              `json:"message"`
}

var (
	reCode6       = regexp.MustCompile(`(?i)\b(?:sh|sz)?(\d{6})\b`)
	reCode5HK     = regexp.MustCompile(`(?i)\bhk(\d{5})\b`)
	reCode5HKBare = regexp.MustCompile(`\b(0\d{4})\b`)
	reCodeSym     = regexp.MustCompile(`(?i)\b(us[a-z]{1,6}|(?:BTC|ETH|SOL|BNB)USDT|XAUUSD|XAGUSD|EURUSD|GBPUSD|USDJPY|USDCNH)\b`)
	reNumberVal   = regexp.MustCompile(`(\d+(?:,\d{3})*(?:\.\d+)?)\s*(万)?`)
	reCNChars     = regexp.MustCompile(`[\p{Han}A-Za-z0-9]+`)
)

// Popular stock/ETF/asset aliases for instantaneous zero-latency offline & online recognition.
var commonSymbolAliases = []struct {
	symbol string
	name   string
	keys   []string
}{
	{"sh600519", "贵州茅台", []string{"贵州茅台", "茅台"}},
	{"sz300750", "宁德时代", []string{"宁德时代", "宁德"}},
	{"sz002594", "比亚迪", []string{"比亚迪"}},
	{"sh510300", "沪深300ETF", []string{"沪深300ETF", "沪深300", "300ETF", "300etf"}},
	{"sh510050", "上证50ETF", []string{"上证50ETF", "上证50", "50ETF"}},
	{"sh588000", "科创50ETF", []string{"科创50ETF", "科创50"}},
	{"sh601318", "中国平安", []string{"中国平安"}},
	{"sz000001", "平安银行", []string{"平安银行"}},
	{"sh600036", "招商银行", []string{"招商银行", "招行"}},
	{"sz000858", "五粮液", []string{"五粮液"}},
	{"sh600900", "长江电力", []string{"长江电力"}},
	{"sh601899", "紫金矿业", []string{"紫金矿业", "紫金"}},
	{"sz000333", "美的集团", []string{"美的集团", "美的"}},
	{"sh600276", "恒瑞医药", []string{"恒瑞医药", "恒瑞"}},
	{"sh601398", "工商银行", []string{"工商银行", "工行"}},
	{"sh600030", "中信证券", []string{"中信证券"}},
	{"sz300059", "东方财富", []string{"东方财富", "东财"}},
	{"hk00700", "腾讯控股", []string{"腾讯控股", "腾讯"}},
	{"hk09988", "阿里巴巴", []string{"阿里巴巴", "阿里"}},
	{"hk03690", "美团", []string{"美团"}},
	{"usNVDA", "英伟达 NVDA", []string{"英伟达", "NVDA", "nvda"}},
	{"usAAPL", "苹果 AAPL", []string{"苹果", "AAPL", "aapl"}},
	{"usTSLA", "特斯拉 TSLA", []string{"特斯拉", "TSLA", "tsla"}},
	{"usQQQ", "纳指100 QQQ", []string{"纳指100", "QQQ", "qqq"}},
	{"XAUUSD", "现货黄金", []string{"现货黄金", "黄金", "XAUUSD"}},
	{"BTCUSDT", "比特币", []string{"比特币", "BTC", "BTCUSDT"}},
	{"ETHUSDT", "以太坊", []string{"以太坊", "ETH", "ETHUSDT"}},
}

// ParseHoldingsText parses messy copy-pasted holdings from broker mobile apps (国投证券/同花顺/东财/备忘录/微信)
// into structured, live-priced holdings + optional available cash in one click.
func (r *Registry) ParseHoldingsText(ctx context.Context, rawText string) ParseHoldingsResult {
	res := ParseHoldingsResult{
		Holdings:     []ParsedHoldingItem{},
		SkippedLines: []string{},
	}
	text := strings.ReplaceAll(rawText, "\r\n", "\n")
	text = strings.ReplaceAll(text, "；", "\n")
	text = strings.ReplaceAll(text, ";", "\n")
	lines := strings.Split(text, "\n")

	seenIdx := make(map[string]int)

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		// 1. Check if this line specifies available cash ("可用资金 180000" / "现金: 15万" / "余额 50,000")
		if isCashLine(line) {
			if val, ok := extractFirstAmount(line); ok && val >= 0 {
				res.DetectedCash = val
				res.HasCash = true
				continue
			}
		}

		// 2. Identify stock symbol + display name from code OR Chinese alias OR live search
		sym, name, stripped := r.extractSymbolFromLine(ctx, line)
		if sym == "" {
			res.SkippedLines = append(res.SkippedLines, line)
			continue
		}

		// 3. Extract numeric tokens (quantity & optional cost price) from the remaining portion of the line
		qty, cost := extractQtyAndCost(stripped)
		if qty <= 0 {
			res.SkippedLines = append(res.SkippedLines, line)
			continue
		}

		key := strings.ToLower(sym)
		if idx, exists := seenIdx[key]; exists {
			// Merge duplicate stock line cleanly (weighted avg cost)
			prev := res.Holdings[idx]
			totalQ := prev.Quantity + qty
			if cost > 0 && prev.AvgCost > 0 {
				prev.AvgCost = (prev.AvgCost*prev.Quantity + cost*qty) / totalQ
			} else if cost > 0 {
				prev.AvgCost = cost
			}
			prev.Quantity = totalQ
			res.Holdings[idx] = prev
			continue
		}
		seenIdx[key] = len(res.Holdings)
		res.Holdings = append(res.Holdings, ParsedHoldingItem{
			Symbol:     sym,
			Name:       name,
			Quantity:   qty,
			AvgCost:    cost,
			SourceLine: line,
		})
	}

	// 4. Batch-enrich all parsed holdings with real-time prices & authoritative Chinese names
	if len(res.Holdings) > 0 && r.router != nil {
		syms := make([]string, len(res.Holdings))
		for i, h := range res.Holdings {
			syms[i] = h.Symbol
		}
		qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		quotes := r.router.GetBatchQuotes(qctx, syms)
		cancel()
		qmap := make(map[string]struct {
			px   float64
			name string
		}, len(quotes))
		for _, q := range quotes {
			qmap[strings.ToLower(q.Symbol)] = struct {
				px   float64
				name string
			}{px: q.Price, name: q.DisplayName}
		}
		for i := range res.Holdings {
			if hit, ok := qmap[strings.ToLower(res.Holdings[i].Symbol)]; ok {
				if hit.px > 0 {
					res.Holdings[i].CurrentPrice = hit.px
					if res.Holdings[i].AvgCost <= 0 {
						res.Holdings[i].AvgCost = hit.px
					}
				}
				if hit.name != "" && (res.Holdings[i].Name == "" || res.Holdings[i].Name == res.Holdings[i].Symbol) {
					res.Holdings[i].Name = hit.name
				}
			}
		}
	}

	if len(res.Holdings) == 0 && !res.HasCash {
		res.Message = "未能从粘贴内容中识别出股票或资金，可以按「股票名 股数 成本价」每行一条粘贴，例如：贵州茅台 100 1520"
	} else {
		var parts []string
		if len(res.Holdings) > 0 {
			parts = append(parts, fmt.Sprintf("识别出 %d 只持仓股票", len(res.Holdings)))
		}
		if res.HasCash {
			parts = append(parts, fmt.Sprintf("可用资金 ¥%.0f", res.DetectedCash))
		}
		res.Message = "✅ 智能识别成功：" + strings.Join(parts, "，") + "！核对无误后点下方按钮即可保存。"
	}
	return res
}

func isCashLine(line string) bool {
	if reCode6.MatchString(line) || reCode5HK.MatchString(line) || reCode5HKBare.MatchString(line) || reCodeSym.MatchString(line) {
		return false
	}
	for _, kw := range []string{"可用资金", "可用余额", "可用金额", "现金", "资金余额", "账户余额", "余额"} {
		if strings.Contains(line, kw) {
			return true
		}
	}
	return false
}

func extractFirstAmount(line string) (float64, bool) {
	m := reNumberVal.FindStringSubmatch(line)
	if len(m) < 2 {
		return 0, false
	}
	clean := strings.ReplaceAll(m[1], ",", "")
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0, false
	}
	if len(m) >= 3 && m[2] == "万" {
		v *= 10000
	}
	return v, true
}

func (r *Registry) extractSymbolFromLine(ctx context.Context, line string) (string, string, string) {
	// Priority 1: Explicit known FX / Crypto / US code (e.g., BTCUSDT, XAUUSD, usNVDA)
	if loc := reCodeSym.FindStringIndex(line); loc != nil {
		tok := line[loc[0]:loc[1]]
		sym := NormalizeHoldingSymbol(tok)
		stripped := line[:loc[0]] + " " + line[loc[1]:]
		return sym, lookupAliasName(sym), stripped
	}
	// Priority 2: Explicit HK code (hk00700)
	if loc := reCode5HK.FindStringIndex(line); loc != nil {
		tok := line[loc[0]:loc[1]]
		sym := NormalizeHoldingSymbol(tok)
		stripped := line[:loc[0]] + " " + line[loc[1]:]
		return sym, lookupAliasName(sym), stripped
	}
	// Priority 3: 6-digit A-share / ETF code (sh600519, 510300, 000001)
	if loc := reCode6.FindStringIndex(line); loc != nil {
		tok := line[loc[0]:loc[1]]
		sym := NormalizeHoldingSymbol(tok)
		stripped := line[:loc[0]] + " " + line[loc[1]:]
		return sym, lookupAliasName(sym), stripped
	}
	// Priority 3b: Bare leading-zero 5-digit HK stock code (e.g. 00700, 09988, 03690)
	if loc := reCode5HKBare.FindStringIndex(line); loc != nil {
		tok := line[loc[0]:loc[1]]
		sym := NormalizeHoldingSymbol(tok)
		stripped := line[:loc[0]] + " " + line[loc[1]:]
		return sym, lookupAliasName(sym), stripped
	}
	// Priority 4: Built-in popular Chinese stock/ETF/asset aliases
	for _, item := range commonSymbolAliases {
		for _, k := range item.keys {
			if idx := strings.Index(line, k); idx >= 0 {
				stripped := line[:idx] + " " + line[idx+len(k):]
				return item.symbol, item.name, stripped
			}
		}
	}
	// Priority 5: Live Tencent/Router Chinese stock name search on the first non-numeric Chinese/Alpha token
	if r.router != nil {
		tokens := reCNChars.FindAllString(line, 4)
		for _, tok := range tokens {
			if _, err := strconv.ParseFloat(tok, 64); err == nil {
				continue
			}
			if tok == "成本" || tok == "成本价" || tok == "持股" || tok == "股" || tok == "元" {
				continue
			}
			sctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			hits := r.router.Search(sctx, tok)
			cancel()
			if len(hits) > 0 {
				idx := strings.Index(line, tok)
				stripped := line
				if idx >= 0 {
					stripped = line[:idx] + " " + line[idx+len(tok):]
				}
				return hits[0].Symbol, hits[0].Name, stripped
			}
		}
	}
	return "", "", line
}

func lookupAliasName(sym string) string {
	low := strings.ToLower(sym)
	for _, item := range commonSymbolAliases {
		if strings.ToLower(item.symbol) == low {
			return item.name
		}
	}
	return sym
}

func extractQtyAndCost(stripped string) (float64, float64) {
	// Strip noise words that attach to numbers (e.g. "100股", "成本价1520元", "均价:11.2")
	matches := reNumberVal.FindAllStringSubmatch(stripped, 6)
	var nums []float64
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		clean := strings.ReplaceAll(m[1], ",", "")
		v, err := strconv.ParseFloat(clean, 64)
		if err != nil || v <= 0 {
			continue
		}
		if len(m) >= 3 && m[2] == "万" {
			v *= 10000
		}
		nums = append(nums, v)
	}
	if len(nums) == 0 {
		return 0, 0
	}
	if len(nums) == 1 {
		return nums[0], 0
	}
	// Heuristic: if first number has decimals and second is a clean >=100 integer multiple of 100, user pasted "cost qty"
	if nums[0] != float64(int64(nums[0])) && nums[1] >= 100 && int64(nums[1])%100 == 0 {
		return nums[1], nums[0]
	}
	return nums[0], nums[1]
}

// SendTestWebhookAlert synchronously sends a friendly test notification to WeChat Work / DingTalk / Feishu / Bark
// so the user can verify their phone actually buzzes in 1 second.
func SendTestWebhookAlert(ctx context.Context, webhookURL, brokerLabel string) error {
	u := strings.TrimSpace(webhookURL)
	if u == "" {
		return fmt.Errorf("请先粘贴企业微信、钉钉、飞书或 Bark 的机器人提醒地址")
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("提醒地址格式不正确，需要以 https:// 或 http:// 开头")
	}
	if strings.TrimSpace(brokerLabel) == "" {
		brokerLabel = "我的实仓"
	}
	text := fmt.Sprintf("[QuantPulse 脉动量化 · 测试成功] 您的手机买卖提醒已连通（账户：%s）！策略发现买点或卖点时会第一时间通知您。", brokerLabel)
	payload := map[string]any{
		"msgtype":  "text",
		"msg_type": "text",
		"title":    "QuantPulse 手机提醒测试成功",
		"body":     text,
		"text":     map[string]string{"content": text},
		"content":  map[string]string{"text": text},
	}
	raw, _ := json.Marshal(payload)
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("创建请求失败：%v", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("发送失败，请检查地址或网络：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("对方服务器返回状态码 %d，请检查提醒地址是否复制完整", resp.StatusCode)
	}
	return nil
}
