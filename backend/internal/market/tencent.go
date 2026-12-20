package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"quantpulse/internal/types"
)

// TencentClient provides ZERO-VPN direct Mainland China market quotes, L5 order books,
// real-time/historical K-lines, and symbol search via Tencent Finance (腾讯自选股 / gtimg.cn).
type TencentClient struct {
	httpClient *http.Client
	quoteBase  string
	klineBase  string
	mklineBase string
	searchBase string
}

// NewTencentClient constructs a direct-China client with Proxy explicitly disabled (Proxy: nil)
// so domestic Tencent CDN traffic never gets misrouted through an overseas proxy.
func NewTencentClient() *TencentClient {
	tr := &http.Transport{
		Proxy:               nil, // Direct Mainland China connection — NO VPN required
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	return &TencentClient{
		httpClient: &http.Client{Transport: tr, Timeout: 8 * time.Second},
		quoteBase:  "https://qt.gtimg.cn/q=",
		klineBase:  "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get",
		mklineBase: "https://ifzq.gtimg.cn/appstock/app/kline/mkline",
		searchBase: "https://smartbox.gtimg.cn/s3/",
	}
}

func decodeGBK(raw []byte) string {
	reader := transform.NewReader(bytes.NewReader(raw), simplifiedchinese.GBK.NewDecoder())
	out, err := io.ReadAll(reader)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

// NormalizeTencentSymbol turns inputs like "600519", "000001.SZ", "AAPL", "sh600519" into Tencent codes.
func NormalizeTencentSymbol(sym string) (string, types.MarketClass) {
	s := strings.TrimSpace(sym)
	low := strings.ToLower(s)

	if strings.HasPrefix(low, "sh") || strings.HasPrefix(low, "sz") || strings.HasPrefix(low, "bj") {
		return low, types.MarketCNStock
	}
	if strings.HasPrefix(low, "hk") {
		return low, types.MarketHKStock
	}
	if strings.HasPrefix(low, "us") {
		rest := strings.TrimPrefix(s[2:], ".")
		return "us" + strings.ToUpper(rest), types.MarketUSStock
	}
	// Handle 600519.SH / 000001.SZ
	if strings.HasSuffix(strings.ToUpper(s), ".SH") {
		return "sh" + strings.TrimSuffix(strings.ToUpper(s), ".SH"), types.MarketCNStock
	}
	if strings.HasSuffix(strings.ToUpper(s), ".SZ") {
		return "sz" + strings.TrimSuffix(strings.ToUpper(s), ".SZ"), types.MarketCNStock
	}
	if strings.HasSuffix(strings.ToUpper(s), ".BJ") {
		return "bj" + strings.TrimSuffix(strings.ToUpper(s), ".BJ"), types.MarketCNStock
	}
	if strings.HasSuffix(strings.ToUpper(s), ".HK") {
		return "hk" + strings.TrimSuffix(strings.ToUpper(s), ".HK"), types.MarketHKStock
	}
	// Pure 6-digit A-share code
	if len(s) == 6 && isAllDigits(s) {
		switch s[0] {
		case '6', '5', '9':
			return "sh" + s, types.MarketCNStock
		case '4', '8':
			return "bj" + s, types.MarketCNStock
		default:
			return "sz" + s, types.MarketCNStock
		}
	}
	// 5-digit HK stock code
	if len(s) == 5 && isAllDigits(s) {
		return "hk" + s, types.MarketHKStock
	}
	// US ticker like AAPL, NVDA, SPY
	return "us" + strings.ToUpper(s), types.MarketUSStock
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (c *TencentClient) FetchQuotes(ctx context.Context, symbols []string) (map[string]types.Quote, error) {
	if len(symbols) == 0 {
		return map[string]types.Quote{}, nil
	}
	origByCode := make(map[string]string, len(symbols))
	codes := make([]string, 0, len(symbols))
	for _, s := range symbols {
		code, _ := NormalizeTencentSymbol(s)
		if _, dup := origByCode[code]; !dup {
			origByCode[code] = s
			codes = append(codes, code)
		}
	}

	reqURL := c.quoteBase + strings.Join(codes, ",")
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
	req.Header.Set("Referer", "https://gu.qq.com/")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tencent quote HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	latency := time.Since(start).Milliseconds()
	body := decodeGBK(raw)

	result := make(map[string]types.Quote, len(codes))
	lines := strings.Split(body, ";")
	now := time.Now().UTC().Unix()

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "v_") {
			continue
		}
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx < 3 {
			continue
		}
		code := line[2:eqIdx]
		val := strings.Trim(line[eqIdx+1:], "\"' \r\n")
		parts := strings.Split(val, "~")
		if len(parts) < 35 {
			continue
		}
		price := parseFloat(parts[3])
		prevClose := parseFloat(parts[4])
		openPrice := parseFloat(parts[5])
		if price <= 0 && prevClose > 0 {
			price = prevClose
		}
		if price <= 0 {
			continue
		}

		_, mkt := NormalizeTencentSymbol(code)
		currency := "CNY"
		switch mkt {
		case types.MarketUSStock:
			currency = "USD"
		case types.MarketHKStock:
			currency = "HKD"
		}

		change := parseFloat(parts[31])
		changePct := parseFloat(parts[32])
		if change == 0 && prevClose > 0 {
			change = price - prevClose
			changePct = (change / prevClose) * 100
		}
		high := parseFloat(parts[33])
		low := parseFloat(parts[34])
		if high <= 0 {
			high = price
		}
		if low <= 0 {
			low = price
		}
		volume := parseFloat(parts[6])
		turnover := parseFloat(parts[37]) * 10000 // Tencent reports 万元 for CN stocks

		var bids, asks []types.Level
		if mkt == types.MarketCNStock && len(parts) >= 29 {
			for i := 0; i < 5; i++ {
				bp := parseFloat(parts[9+i*2])
				bv := parseFloat(parts[10+i*2])
				if bp > 0 {
					bids = append(bids, types.Level{Price: bp, Volume: bv})
				}
				ap := parseFloat(parts[19+i*2])
				av := parseFloat(parts[20+i*2])
				if ap > 0 {
					asks = append(asks, types.Level{Price: ap, Volume: av})
				}
			}
		}

		symKey := origByCode[code]
		if symKey == "" {
			symKey = code
		}
		q := types.Quote{
			Symbol:      symKey,
			DisplayName: strings.TrimSpace(parts[1]),
			Market:      mkt,
			Source:      "tencent",
			DirectChina: true,
			Price:       price,
			PrevClose:   prevClose,
			Open:        openPrice,
			High:        high,
			Low:         low,
			Change:      change,
			ChangePct:   changePct,
			Volume:      volume,
			Turnover:    turnover,
			Bids:        bids,
			Asks:        asks,
			LatencyMs:   latency,
			UpdatedAt:   now,
			Currency:    currency,
		}
		result[symKey] = q
		result[code] = q
	}
	return result, nil
}

func (c *TencentClient) FetchKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	if limit <= 0 || limit > 640 {
		limit = 240
	}
	code, mkt := NormalizeTencentSymbol(symbol)

	// Tencent US kline requires exchange suffix (.OQ for Nasdaq or .N for NYSE)
	candidates := []string{code}
	if mkt == types.MarketUSStock && !strings.Contains(code, ".") {
		candidates = []string{code + ".OQ", code + ".N", code + ".AM", code}
	}

	isMinute := interval == "1m" || interval == "5m" || interval == "15m" || interval == "30m" || interval == "60m" || interval == "1h"
	tf := "day"
	switch interval {
	case "1m":
		tf = "m1"
	case "5m":
		tf = "m5"
	case "15m":
		tf = "m15"
	case "30m":
		tf = "m30"
	case "60m", "1h":
		tf = "m60"
	case "1w", "week":
		tf = "week"
	case "1M", "month":
		tf = "month"
	default:
		tf = "day"
	}

	var lastErr error
	for _, cand := range candidates {
		var u string
		if isMinute {
			u = fmt.Sprintf("%s?param=%s,%s,,%d", c.mklineBase, url.QueryEscape(cand), tf, limit)
		} else {
			u = fmt.Sprintf("%s?param=%s,%s,,,%d,qfq", c.klineBase, url.QueryEscape(cand), tf, limit)
		}
		bars, err := c.fetchTencentKlineURL(ctx, u, cand, tf)
		if err == nil && len(bars) > 0 {
			return bars, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no tencent kline data for %s", symbol)
	}
	return nil, lastErr
}

func (c *TencentClient) fetchTencentKlineURL(ctx context.Context, u, code, tf string) ([]types.Bar, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
	req.Header.Set("Referer", "https://gu.qq.com/")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tencent kline HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Code int                        `json:"code"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	nodeRaw, ok := envelope.Data[code]
	if !ok {
		for _, v := range envelope.Data {
			nodeRaw = v
			ok = true
			break
		}
	}
	if !ok {
		return nil, fmt.Errorf("tencent kline missing symbol payload %s", code)
	}
	var node map[string]json.RawMessage
	if err := json.Unmarshal(nodeRaw, &node); err != nil {
		return nil, err
	}

	keysToTry := []string{"qfq" + tf, tf, "qfqday", "day", "m5", "m15", "m60", "m1"}
	var rowsRaw json.RawMessage
	for _, k := range keysToTry {
		if r, exists := node[k]; exists && len(r) > 2 {
			rowsRaw = r
			break
		}
	}
	if len(rowsRaw) == 0 {
		return nil, fmt.Errorf("tencent kline empty bars for %s", code)
	}

	var rows [][]json.RawMessage
	if err := json.Unmarshal(rowsRaw, &rows); err != nil {
		return nil, err
	}
	bars := make([]types.Bar, 0, len(rows))
	for _, r := range rows {
		if len(r) < 6 {
			continue
		}
		tsStr := unquoteRaw(r[0])
		openV := parseRawFloat(r[1])
		closeV := parseRawFloat(r[2])
		highV := parseRawFloat(r[3])
		lowV := parseRawFloat(r[4])
		volV := parseRawFloat(r[5])
		if closeV <= 0 || openV <= 0 {
			continue
		}
		ts := parseFlexibleTime(tsStr)
		bars = append(bars, types.Bar{
			Timestamp: ts,
			TimeStr:   tsStr,
			Open:      openV,
			High:      highV,
			Low:       lowV,
			Close:     closeV,
			Volume:    volV,
		})
	}
	return bars, nil
}

func (c *TencentClient) Search(ctx context.Context, query string) ([]types.SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	u := fmt.Sprintf("%s?v=2&q=%s&t=all", c.searchBase, url.QueryEscape(q))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	text := string(raw)
	// Response looks like: v_hint="sh~600519~\u8d35\u5dde\u8305\u53f0~gzmt~GP-A^..."
	start := strings.IndexByte(text, '"')
	end := strings.LastIndexByte(text, '"')
	if start < 0 || end <= start {
		return nil, nil
	}
	payload := text[start+1 : end]
	if unq, err := strconv.Unquote(`"` + payload + `"`); err == nil {
		payload = unq
	}
	items := strings.Split(payload, "^")
	out := make([]types.SearchResult, 0, len(items))
	for _, it := range items {
		cols := strings.Split(it, "~")
		if len(cols) < 3 {
			continue
		}
		mktCode := strings.ToLower(cols[0])
		code := cols[1]
		name := cols[2]
		var sym string
		var mc types.MarketClass
		switch mktCode {
		case "sh", "sz", "bj":
			sym = mktCode + code
			mc = types.MarketCNStock
		case "hk":
			sym = "hk" + code
			mc = types.MarketHKStock
		case "us":
			// Tencent returns e.g. "aapl.oq"
			base := strings.ToUpper(strings.Split(code, ".")[0])
			sym = "us" + base
			mc = types.MarketUSStock
		default:
			continue
		}
		out = append(out, types.SearchResult{
			Symbol:      sym,
			Name:        name,
			Market:      mc,
			Source:      "tencent",
			DirectChina: true,
		})
		if len(out) >= 15 {
			break
		}
	}
	return out, nil
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func unquoteRaw(r json.RawMessage) string {
	var s string
	if err := json.Unmarshal(r, &s); err == nil {
		return s
	}
	return strings.Trim(string(r), "\" ")
}

func parseRawFloat(r json.RawMessage) float64 {
	var f float64
	if err := json.Unmarshal(r, &f); err == nil {
		return f
	}
	return parseFloat(unquoteRaw(r))
}

func parseFlexibleTime(s string) int64 {
	s = strings.TrimSpace(s)
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"200601021504",
		"20060102",
	}
	loc := time.FixedZone("CST", 8*3600)
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t.UTC().Unix()
		}
	}
	return time.Now().UTC().Unix()
}
