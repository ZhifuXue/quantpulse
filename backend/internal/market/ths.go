package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"quantpulse/internal/types"
)

// THSClient provides ZERO-VPN Mainland China market quotes & K-lines tailored for
// 同花顺 (10jqka) users with automatic domestic CDN failover (Eastmoney Push2 + Sina Finance).
type THSClient struct {
	httpClient *http.Client
	emQuoteURL string
	emKlineURL string
	sinaURL    string
}

func NewTHSClient() *THSClient {
	tr := &http.Transport{
		Proxy:               nil, // Strict Mainland China Direct Route — NO VPN required
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	return &THSClient{
		httpClient: &http.Client{Transport: tr, Timeout: 8 * time.Second},
		emQuoteURL: "https://push2.eastmoney.com/api/qt/stock/get",
		emKlineURL: "https://push2his.eastmoney.com/api/qt/stock/kline/get",
		sinaURL:    "https://hq.sinajs.cn/list=",
	}
}

// toEastmoneySecID maps sh600519 -> "1.600519", sz000001 -> "0.000001", hk00700 -> "116.00700".
func toEastmoneySecID(symbol string) (string, types.MarketClass, bool) {
	code, mkt := NormalizeTencentSymbol(symbol)
	switch {
	case strings.HasPrefix(code, "sh"):
		return "1." + code[2:], types.MarketCNStock, true
	case strings.HasPrefix(code, "sz"), strings.HasPrefix(code, "bj"):
		return "0." + code[2:], types.MarketCNStock, true
	case strings.HasPrefix(code, "hk"):
		return "116." + code[2:], types.MarketHKStock, true
	default:
		return "", mkt, false
	}
}

// FetchQuote fetches a live domestic quote via Eastmoney Push2 (same domestic L1/L5 feed tier as THS),
// with instant fallback to Sina domestic CDN.
func (c *THSClient) FetchQuote(ctx context.Context, symbol string) (types.Quote, error) {
	if q, err := c.fetchEastmoneyQuote(ctx, symbol); err == nil && q.Price > 0 {
		return q, nil
	}
	return c.fetchSinaQuote(ctx, symbol)
}

func (c *THSClient) fetchEastmoneyQuote(ctx context.Context, symbol string) (types.Quote, error) {
	secid, mkt, ok := toEastmoneySecID(symbol)
	if !ok {
		return types.Quote{}, fmt.Errorf("unsupported THS/Eastmoney symbol: %s", symbol)
	}
	u := fmt.Sprintf("%s?fltt=2&invt=2&secid=%s&fields=f43,f44,f45,f46,f47,f48,f57,f58,f60,f169,f170,f19,f20,f17,f18,f15,f16,f13,f14,f11,f12,f39,f40,f37,f38,f35,f36,f33,f34,f31,f32", c.emQuoteURL, secid)
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return types.Quote{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-THS/1.0)")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return types.Quote{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return types.Quote{}, fmt.Errorf("eastmoney HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return types.Quote{}, err
	}
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Data == nil {
		return types.Quote{}, fmt.Errorf("empty eastmoney quote for %s", symbol)
	}
	d := payload.Data
	num := func(k string) float64 {
		v, ok := d[k]
		if !ok || v == nil {
			return 0
		}
		switch t := v.(type) {
		case float64:
			return t
		case string:
			return parseFloat(t)
		default:
			return 0
		}
	}
	str := func(k string) string {
		if v, ok := d[k].(string); ok {
			return v
		}
		return ""
	}
	price := num("f43")
	prevClose := num("f60")
	if price <= 0 {
		price = prevClose
	}
	if price <= 0 {
		return types.Quote{}, fmt.Errorf("zero price for %s", symbol)
	}
	change := num("f169")
	changePct := num("f170")
	if change == 0 && prevClose > 0 {
		change = price - prevClose
		changePct = (change / prevClose) * 100
	}

	var bids, asks []types.Level
	bidPairs := [][2]string{{"f19", "f20"}, {"f17", "f18"}, {"f15", "f16"}, {"f13", "f14"}, {"f11", "f12"}}
	askPairs := [][2]string{{"f39", "f40"}, {"f37", "f38"}, {"f35", "f36"}, {"f33", "f34"}, {"f31", "f32"}}
	for _, p := range bidPairs {
		if bp := num(p[0]); bp > 0 {
			bids = append(bids, types.Level{Price: bp, Volume: num(p[1])})
		}
	}
	for _, p := range askPairs {
		if ap := num(p[0]); ap > 0 {
			asks = append(asks, types.Level{Price: ap, Volume: num(p[1])})
		}
	}

	currency := "CNY"
	if mkt == types.MarketHKStock {
		currency = "HKD"
	}
	return types.Quote{
		Symbol:      symbol,
		DisplayName: str("f58"),
		Market:      mkt,
		Source:      "ths",
		DirectChina: true,
		Price:       price,
		PrevClose:   prevClose,
		Open:        num("f46"),
		High:        num("f44"),
		Low:         num("f45"),
		Change:      change,
		ChangePct:   changePct,
		Volume:      num("f47"),
		Turnover:    num("f48"),
		Bids:        bids,
		Asks:        asks,
		LatencyMs:   time.Since(start).Milliseconds(),
		UpdatedAt:   time.Now().UTC().Unix(),
		Currency:    currency,
	}, nil
}

func (c *THSClient) fetchSinaQuote(ctx context.Context, symbol string) (types.Quote, error) {
	code, mkt := NormalizeTencentSymbol(symbol)
	if mkt != types.MarketCNStock {
		return types.Quote{}, fmt.Errorf("sina fallback only for CN stocks: %s", symbol)
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.sinaURL+code, nil)
	if err != nil {
		return types.Quote{}, err
	}
	req.Header.Set("Referer", "https://finance.sina.com.cn/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-THS/1.0)")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return types.Quote{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return types.Quote{}, err
	}
	body := decodeGBK(raw)
	i1 := strings.IndexByte(body, '"')
	i2 := strings.LastIndexByte(body, '"')
	if i1 < 0 || i2 <= i1 {
		return types.Quote{}, fmt.Errorf("invalid sina payload")
	}
	cols := strings.Split(body[i1+1:i2], ",")
	if len(cols) < 30 {
		return types.Quote{}, fmt.Errorf("short sina payload")
	}
	price := parseFloat(cols[3])
	prev := parseFloat(cols[2])
	if price <= 0 {
		price = prev
	}
	change := price - prev
	changePct := 0.0
	if prev > 0 {
		changePct = (change / prev) * 100
	}
	return types.Quote{
		Symbol:      symbol,
		DisplayName: cols[0],
		Market:      mkt,
		Source:      "ths",
		DirectChina: true,
		Price:       price,
		PrevClose:   prev,
		Open:        parseFloat(cols[1]),
		High:        parseFloat(cols[4]),
		Low:         parseFloat(cols[5]),
		Change:      change,
		ChangePct:   changePct,
		Volume:      parseFloat(cols[8]) / 100,
		Turnover:    parseFloat(cols[9]),
		LatencyMs:   time.Since(start).Milliseconds(),
		UpdatedAt:   time.Now().UTC().Unix(),
		Currency:    "CNY",
	}, nil
}

func (c *THSClient) FetchKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	secid, _, ok := toEastmoneySecID(symbol)
	if !ok {
		return nil, fmt.Errorf("unsupported THS kline symbol: %s", symbol)
	}
	if limit <= 0 {
		limit = 260
	}
	if limit > 3000 {
		limit = 3000
	}
	klt := "101" // daily
	switch interval {
	case "1m":
		klt = "1"
	case "5m":
		klt = "5"
	case "15m":
		klt = "15"
	case "30m":
		klt = "30"
	case "60m", "1h":
		klt = "60"
	case "1w", "week":
		klt = "102"
	case "1M", "month":
		klt = "103"
	}
	emCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s?secid=%s&fields1=f1,f2,f3,f4,f5,f6&fields2=f51,f52,f53,f54,f55,f56,f57&klt=%s&fqt=1&end=20500101&lmt=%d", c.emKlineURL, secid, klt, limit)
	req, err := http.NewRequestWithContext(emCtx, http.MethodGet, u, nil)
	if err != nil {
		if ctx.Err() == nil {
			if sBars, sErr := c.fetchSinaCNKlines(ctx, symbol, interval, limit); sErr == nil && len(sBars) > 0 {
				return sBars, nil
			}
		}
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-THS/1.0)")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			if sBars, sErr := c.fetchSinaCNKlines(ctx, symbol, interval, limit); sErr == nil && len(sBars) > 0 {
				return sBars, nil
			}
		}
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		if ctx.Err() == nil {
			if sBars, sErr := c.fetchSinaCNKlines(ctx, symbol, interval, limit); sErr == nil && len(sBars) > 0 {
				return sBars, nil
			}
		}
		return nil, err
	}
	var payload struct {
		Data struct {
			Klines []string `json:"klines"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		if ctx.Err() == nil {
			if sBars, sErr := c.fetchSinaCNKlines(ctx, symbol, interval, limit); sErr == nil && len(sBars) > 0 {
				return sBars, nil
			}
		}
		return nil, err
	}
	bars := make([]types.Bar, 0, len(payload.Data.Klines))
	for _, row := range payload.Data.Klines {
		parts := strings.Split(row, ",")
		if len(parts) < 6 {
			continue
		}
		o := parseFloat(parts[1])
		cl := parseFloat(parts[2])
		h := parseFloat(parts[3])
		l := parseFloat(parts[4])
		v := parseFloat(parts[5])
		var turn float64
		if len(parts) >= 7 {
			turn = parseFloat(parts[6])
		}
		if cl <= 0 {
			continue
		}
		bars = append(bars, types.Bar{
			Timestamp: parseFlexibleTime(parts[0]),
			TimeStr:   parts[0],
			Open:      o,
			High:      h,
			Low:       l,
			Close:     cl,
			Volume:    v,
			Turnover:  turn,
		})
	}
	if len(bars) == 0 {
		if ctx.Err() == nil {
			if sBars, sErr := c.fetchSinaCNKlines(ctx, symbol, interval, limit); sErr == nil && len(sBars) > 0 {
				return sBars, nil
			}
		}
		return nil, fmt.Errorf("empty THS/Eastmoney klines for %s", symbol)
	}
	return bars, nil
}

func (c *THSClient) fetchSinaCNKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	code, mkt := NormalizeTencentSymbol(symbol)
	if mkt != types.MarketCNStock {
		return nil, fmt.Errorf("sina cn kline fallback only for CN stocks: %s", symbol)
	}
	scale := "240"
	switch interval {
	case "", "1d", "day":
		scale = "240"
	case "1m", "5m":
		scale = "5"
	case "15m":
		scale = "15"
	case "30m":
		scale = "30"
	case "60m", "1h":
		scale = "60"
	default:
		scale = "240"
	}
	if limit <= 0 {
		limit = 260
	}
	if limit > 2500 {
		limit = 2500
	}
	u := fmt.Sprintf("https://money.finance.sina.com.cn/quotes_service/api/json_v2.php/CN_MarketData.getKLineData?symbol=%s&scale=%s&ma=no&datalen=%d",
		code, scale, limit)
	sCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(sCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-THS/1.0)")
	req.Header.Set("Referer", "https://finance.sina.com.cn/")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sina cn kline HTTP %d", resp.StatusCode)
	}
	var rows []struct {
		Day    string `json:"day"`
		Open   string `json:"open"`
		High   string `json:"high"`
		Low    string `json:"low"`
		Close  string `json:"close"`
		Volume string `json:"volume"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&rows); err != nil {
		return nil, err
	}
	bars := make([]types.Bar, 0, len(rows))
	for _, r := range rows {
		cl := parseFloat(r.Close)
		op := parseFloat(r.Open)
		if cl <= 0 || op <= 0 {
			continue
		}
		bars = append(bars, types.Bar{
			Timestamp: parseFlexibleTime(r.Day),
			TimeStr:   r.Day,
			Open:      op,
			High:      parseFloat(r.High),
			Low:       parseFloat(r.Low),
			Close:     cl,
			Volume:    parseFloat(r.Volume),
		})
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("empty sina cn klines for %s", symbol)
	}
	if scale == "240" {
		applySinaQFQToDailyBars(ctx, c.httpClient, code, bars)
	}
	return bars, nil
}

// ParseTHSBlockFile imports 同花顺 (.blk / .ebk / .txt) exported self-selected stock lists.
var reCNCode = regexp.MustCompile(`\b(?:[0163][0-9]{5}|[48][0-9]{5})\b`)

func ParseTHSBlockFile(content string) []string {
	matches := reCNCode.FindAllString(content, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		norm, _ := NormalizeTencentSymbol(m)
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}
