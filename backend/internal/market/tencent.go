package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// AggregateBars groups every `group` consecutive OHLCV bars into a higher-timeframe bar.
func AggregateBars(bars []types.Bar, group int) []types.Bar {
	if group <= 1 || len(bars) == 0 {
		return bars
	}
	out := make([]types.Bar, 0, (len(bars)+group-1)/group)
	for i := 0; i < len(bars); i += group {
		end := i + group
		if end > len(bars) {
			end = len(bars)
		}
		chunk := bars[i:end]
		hi, lo := chunk[0].High, chunk[0].Low
		vol := 0.0
		for _, b := range chunk {
			if b.High > hi {
				hi = b.High
			}
			if b.Low < lo {
				lo = b.Low
			}
			vol += b.Volume
		}
		out = append(out, types.Bar{
			Timestamp: chunk[len(chunk)-1].Timestamp,
			TimeStr:   chunk[len(chunk)-1].TimeStr,
			Open:      chunk[0].Open,
			High:      hi,
			Low:       lo,
			Close:     chunk[len(chunk)-1].Close,
			Volume:    vol,
		})
	}
	return out
}

func (c *TencentClient) FetchKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	if limit <= 0 {
		limit = 260
	}
	if limit > 3000 {
		limit = 3000
	}
	code, mkt := NormalizeTencentSymbol(symbol)

	// Handle 4h aggregation from 60m bars
	if interval == "4h" {
		need := limit * 4
		if (mkt == types.MarketUSStock || mkt == types.MarketHKStock) && limit > 250 {
			if need > 4000 {
				need = 4000
			}
			ySym := hkYahooTicker(code)
			if mkt == types.MarketUSStock {
				ySym = strings.TrimPrefix(strings.ToUpper(code), "US")
				if idx := strings.IndexByte(ySym, '.'); idx > 0 {
					ySym = ySym[:idx]
				}
			}
			if bars60, err := c.fetchYahooKlines(ctx, ySym, "60m", need); err == nil && len(bars60) >= 8 {
				agg := AggregateBars(bars60, 4)
				if len(agg) > limit {
					agg = agg[len(agg)-limit:]
				}
				return agg, nil
			}
		}
		if need > 2500 {
			need = 2500
		}
		bars60, err := c.FetchKlines(ctx, symbol, "60m", need)
		if err != nil || len(bars60) < 4 {
			return nil, err
		}
		agg := AggregateBars(bars60, 4)
		if len(agg) > limit {
			agg = agg[len(agg)-limit:]
		}
		return agg, nil
	}

	isMinute := interval == "1m" || interval == "5m" || interval == "15m" || interval == "30m" || interval == "60m" || interval == "1h"

	// CN & HK deep forward-adjusted daily (>640 bars):
	// For CN A-shares, prefer Zero-VPN Sina exact qfq.js daily feed (2 lightweight requests, immune to Tencent WAF 501)
	// with Tencent contiguous 2-year qfq chunks as backup.
	if mkt == types.MarketCNStock && !isMinute && (interval == "" || interval == "1d" || interval == "day") && limit > 640 {
		if bars, err := c.fetchSinaCNMinuteKlines(ctx, code, "1d", limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
		if bars, err := c.fetchTencentDeepDailyQFQ(ctx, code, mkt, limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
	}
	if mkt == types.MarketHKStock && !isMinute && (interval == "" || interval == "1d" || interval == "day") && limit > 640 {
		if bars, err := c.fetchTencentDeepDailyQFQ(ctx, code, mkt, limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
		if bars, err := c.fetchYahooKlines(ctx, hkYahooTicker(code), "1d", limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
	}

	// CN A-share deep intraday: Zero-VPN Sina direct JSON feed (up to 2500 bars)
	if mkt == types.MarketCNStock && isMinute && limit > 320 {
		if bars, err := c.fetchSinaCNMinuteKlines(ctx, code, interval, limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
	}

	// HK deep intraday (60m/1h): prefer Yahoo 730d (~5000 bars) when deep history requested
	if mkt == types.MarketHKStock && isMinute && limit > 640 {
		if bars, err := c.fetchYahooKlines(ctx, hkYahooTicker(code), interval, limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
	}

	// US intraday: prefer Yahoo 730d for deep 60m (>1000 bars), else try Zero-VPN Sina US minute API first
	if mkt == types.MarketUSStock && isMinute {
		ticker := strings.TrimPrefix(strings.ToUpper(code), "US")
		if idx := strings.IndexByte(ticker, '.'); idx > 0 {
			ticker = ticker[:idx]
		}
		if (interval == "60m" || interval == "1h") && limit > 1000 {
			if bars, err := c.fetchYahooKlines(ctx, ticker, interval, limit); err == nil && len(bars) >= 60 {
				return bars, nil
			}
		}
		if bars, err := c.fetchSinaUSMinuteKlines(ctx, ticker, interval, limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
		if bars, err := c.fetchYahooKlines(ctx, ticker, interval, limit); err == nil && len(bars) >= 30 {
			return bars, nil
		}
	}

	// US deep daily (>640 bars) via Yahoo Finance (10y/15y)
	if mkt == types.MarketUSStock && !isMinute && (interval == "" || interval == "1d" || interval == "day") && limit > 640 {
		ticker := strings.TrimPrefix(strings.ToUpper(code), "US")
		if idx := strings.IndexByte(ticker, '.'); idx > 0 {
			ticker = ticker[:idx]
		}
		if bars, err := c.fetchYahooKlines(ctx, ticker, "1d", limit); err == nil && len(bars) >= 60 {
			return bars, nil
		}
	}

	// Tencent US kline requires exchange suffix (.OQ for Nasdaq or .N for NYSE)
	candidates := []string{code}
	if mkt == types.MarketUSStock && !strings.Contains(code, ".") {
		candidates = []string{code + ".OQ", code + ".N", code + ".AM", code}
	}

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

	tcLimit := limit
	if !isMinute && tcLimit > 640 {
		tcLimit = 640
	}

	var lastErr error
	for _, cand := range candidates {
		var u string
		if isMinute {
			u = fmt.Sprintf("%s?param=%s,%s,,%d", c.mklineBase, url.QueryEscape(cand), tf, tcLimit)
		} else {
			u = fmt.Sprintf("%s?param=%s,%s,,,%d,qfq", c.klineBase, url.QueryEscape(cand), tf, tcLimit)
		}
		reqCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		bars, err := c.fetchTencentKlineURL(reqCtx, u, cand, tf)
		cancel()
		if err == nil && len(bars) > 0 {
			if mkt == types.MarketCNStock && isMinute && len(bars) < 60 {
				if sBars, serr := c.fetchSinaCNMinuteKlines(ctx, code, interval, limit); serr == nil && len(sBars) >= 60 {
					return sBars, nil
				}
			}
			return bars, nil
		}
		lastErr = err
	}

	// Fallbacks for CN minute/daily, HK daily/intraday, and US daily
	if mkt == types.MarketCNStock && isMinute {
		if bars, err := c.fetchSinaCNMinuteKlines(ctx, code, interval, limit); err == nil && len(bars) > 0 {
			return bars, nil
		}
	}
	if mkt == types.MarketCNStock && !isMinute && (interval == "" || interval == "1d" || interval == "day") {
		if bars, err := c.fetchSinaCNMinuteKlines(ctx, code, "1d", limit); err == nil && len(bars) > 0 {
			return bars, nil
		}
	}
	if mkt == types.MarketHKStock && !isMinute {
		uHK := fmt.Sprintf("https://ifzq.gtimg.cn/appstock/app/hkfqkline/get?param=%s,%s,,,%d,qfq", url.QueryEscape(code), tf, tcLimit)
		if bars, err := c.fetchTencentKlineURL(ctx, uHK, code, tf); err == nil && len(bars) > 0 {
			return bars, nil
		}
	}
	if mkt == types.MarketHKStock && isMinute {
		if bars, err := c.fetchYahooKlines(ctx, hkYahooTicker(code), interval, limit); err == nil && len(bars) > 0 {
			return bars, nil
		}
	}
	if mkt == types.MarketUSStock && !isMinute {
		ticker := strings.TrimPrefix(strings.ToUpper(code), "US")
		if idx := strings.IndexByte(ticker, '.'); idx > 0 {
			ticker = ticker[:idx]
		}
		if bars, err := c.fetchYahooKlines(ctx, ticker, "1d", limit); err == nil && len(bars) > 0 {
			return bars, nil
		}
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no tencent kline data for %s", symbol)
	}
	return nil, lastErr
}

func hkYahooTicker(code string) string {
	num := strings.TrimPrefix(strings.ToLower(code), "hk")
	num = strings.TrimLeft(num, "0")
	if num == "" {
		return "0000.HK"
	}
	for len(num) < 4 {
		num = "0" + num
	}
	return num + ".HK"
}

func (c *TencentClient) fetchTencentDeepDailyQFQ(ctx context.Context, code string, mkt types.MarketClass, limit int) ([]types.Bar, error) {
	nowYr := time.Now().Year()
	type chunk struct{ start, end string }
	chunks := make([]chunk, 0, 7)
	// Build contiguous 2-year date chunks backwards (each ~485 trading days < Tencent's 640-bar cap)
	for yr := nowYr; yr >= nowYr-12 && len(chunks) < 7; yr -= 2 {
		s := fmt.Sprintf("%d-01-01", yr-1)
		e := fmt.Sprintf("%d-12-31", yr)
		chunks = append(chunks, chunk{start: s, end: e})
	}
	gctx, gcancel := context.WithTimeout(ctx, 8500*time.Millisecond)
	defer gcancel()

	var mu sync.Mutex
	byDate := make(map[string]types.Bar, limit+200)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)

	for _, ch := range chunks {
		wg.Add(1)
		go func(ck chunk) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-gctx.Done():
				return
			}
			defer func() { <-sem }()

			u := fmt.Sprintf("%s?param=%s,day,%s,%s,640,qfq", c.klineBase, url.QueryEscape(code), ck.start, ck.end)
			cctx, ccancel := context.WithTimeout(gctx, 3200*time.Millisecond)
			bars, err := c.fetchTencentKlineURL(cctx, u, code, "day")
			ccancel()
			if (err != nil || len(bars) == 0) && gctx.Err() == nil {
				mirrorURL := fmt.Sprintf("https://ifzq.gtimg.cn/appstock/app/fqkline/get?param=%s,day,%s,%s,640,qfq", url.QueryEscape(code), ck.start, ck.end)
				if mkt == types.MarketHKStock {
					mirrorURL = fmt.Sprintf("https://ifzq.gtimg.cn/appstock/app/hkfqkline/get?param=%s,day,%s,%s,640,qfq", url.QueryEscape(code), ck.start, ck.end)
				}
				mctx, mcancel := context.WithTimeout(gctx, 2500*time.Millisecond)
				bars, err = c.fetchTencentKlineURL(mctx, mirrorURL, code, "day")
				mcancel()
			}
			if err != nil || len(bars) == 0 {
				return
			}
			mu.Lock()
			for _, b := range bars {
				if b.TimeStr != "" && b.Close > 0 {
					byDate[b.TimeStr] = b
				}
			}
			mu.Unlock()
		}(ch)
	}
	wg.Wait()
	if len(byDate) < 60 {
		return nil, fmt.Errorf("insufficient deep tencent qfq bars for %s: %d", code, len(byDate))
	}
	out := make([]types.Bar, 0, len(byDate))
	for _, b := range byDate {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Timestamp != out[j].Timestamp {
			return out[i].Timestamp < out[j].Timestamp
		}
		return out[i].TimeStr < out[j].TimeStr
	})
	if limit >= 1200 && len(out) < 600 {
		return nil, fmt.Errorf("truncated deep tencent qfq bars for %s: got %d (want >=600)", code, len(out))
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].Close > 0 && (out[i].Close-out[i-1].Close)/out[i-1].Close < -0.32 {
			return nil, fmt.Errorf("unadjusted split drop detected in tencent qfq bars for %s at %s", code, out[i].TimeStr)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (c *TencentClient) fetchSinaCNMinuteKlines(ctx context.Context, code, interval string, limit int) ([]types.Bar, error) {
	scale := "60"
	switch interval {
	case "", "1d", "day":
		scale = "240"
	case "5m":
		scale = "5"
	case "15m":
		scale = "15"
	case "30m":
		scale = "30"
	case "60m", "1h":
		scale = "60"
	case "1m":
		scale = "5"
	}
	if limit > 2500 {
		limit = 2500
	}
	u := fmt.Sprintf("https://money.finance.sina.com.cn/quotes_service/api/json_v2.php/CN_MarketData.getKLineData?symbol=%s&scale=%s&ma=no&datalen=%d",
		url.QueryEscape(code), scale, limit)
	var rows []struct {
		Day    string `json:"day"`
		Open   string `json:"open"`
		High   string `json:"high"`
		Low    string `json:"low"`
		Close  string `json:"close"`
		Volume string `json:"volume"`
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(180 * time.Millisecond):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
		req.Header.Set("Referer", "https://finance.sina.com.cn/")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("sina cn kline HTTP %d", resp.StatusCode)
			continue
		}
		rows = rows[:0]
		err = json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&rows)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if len(rows) > 0 {
			lastErr = nil
			break
		}
		lastErr = fmt.Errorf("empty sina cn minute rows for %s", code)
	}
	if lastErr != nil {
		return nil, lastErr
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
		return nil, fmt.Errorf("empty sina cn minute bars for %s", code)
	}
	if scale == "240" {
		applySinaQFQToDailyBars(ctx, c.httpClient, code, bars)
	}
	return bars, nil
}

type sinaQFQEntry struct {
	day    string
	factor float64
}

type cachedSinaQFQ struct {
	entries   []sinaQFQEntry
	expiresAt time.Time
}

var (
	sinaQFQMu    sync.RWMutex
	sinaQFQCache = make(map[string]cachedSinaQFQ)
)

// applySinaQFQToDailyBars fetches Sina's Zero-VPN exact forward-adjustment (前复权) factor table
// (cached 10m per symbol) and normalizes daily OHLCV bars to eliminate split/dividend cliffs.
func applySinaQFQToDailyBars(ctx context.Context, client *http.Client, code string, bars []types.Bar) {
	if len(bars) == 0 || code == "" {
		return
	}
	key := strings.ToLower(strings.TrimSpace(code))
	sinaQFQMu.RLock()
	cached, ok := sinaQFQCache[key]
	sinaQFQMu.RUnlock()

	var entries []sinaQFQEntry
	if ok && time.Now().Before(cached.expiresAt) {
		entries = cached.entries
	} else {
		u := fmt.Sprintf("https://finance.sina.com.cn/realstock/company/%s/qfq.js", url.PathEscape(key))
		var raw []byte
		fetched := false
		for attempt := 0; attempt < 2; attempt++ {
			if attempt > 0 {
				select {
				case <-time.After(150 * time.Millisecond):
				case <-ctx.Done():
					return
				}
			}
			fctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			req, err := http.NewRequestWithContext(fctx, http.MethodGet, u, nil)
			if err != nil {
				cancel()
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
			req.Header.Set("Referer", "https://finance.sina.com.cn/")
			resp, err := client.Do(req)
			if err != nil {
				cancel()
				continue
			}
			raw, err = io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			_ = resp.Body.Close()
			cancel()
			if err == nil && resp.StatusCode == http.StatusOK && len(raw) > 0 {
				fetched = true
				break
			}
		}
		if !fetched {
			return
		}
		txt := string(raw)
		sIdx := strings.IndexByte(txt, '{')
		eIdx := strings.LastIndexByte(txt, '}')
		if sIdx < 0 || eIdx <= sIdx {
			return
		}
		var payload struct {
			Data []struct {
				D string `json:"d"`
				F string `json:"f"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(txt[sIdx:eIdx+1]), &payload); err != nil {
			return
		}
		entries = make([]sinaQFQEntry, 0, len(payload.Data))
		for _, it := range payload.Data {
			fv := parseFloat(it.F)
			day := strings.TrimSpace(it.D)
			if len(day) >= 10 && fv > 0 {
				entries = append(entries, sinaQFQEntry{day: day[:10], factor: fv})
			}
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].day < entries[j].day
		})
		sinaQFQMu.Lock()
		sinaQFQCache[key] = cachedSinaQFQ{entries: entries, expiresAt: time.Now().Add(10 * time.Minute)}
		sinaQFQMu.Unlock()
	}
	if len(entries) == 0 {
		return
	}
	for i := range bars {
		day := bars[i].TimeStr
		if len(day) >= 10 {
			day = day[:10]
		}
		fv := entries[0].factor
		for _, e := range entries {
			if day >= e.day {
				fv = e.factor
			} else {
				break
			}
		}
		if fv > 0 && fv != 1.0 {
			bars[i].Open /= fv
			bars[i].High /= fv
			bars[i].Low /= fv
			bars[i].Close /= fv
			bars[i].Volume *= fv
		}
	}
}

func (c *TencentClient) fetchSinaUSMinuteKlines(ctx context.Context, ticker, interval string, limit int) ([]types.Bar, error) {
	tp := "60"
	switch interval {
	case "5m":
		tp = "5"
	case "15m":
		tp = "15"
	case "30m":
		tp = "30"
	case "60m", "1h":
		tp = "60"
	case "1m":
		tp = "5"
	}
	u := fmt.Sprintf("https://stock.finance.sina.com.cn/usstock/api/jsonp_v2.php/var%%20_us=/US_MinKService.getMinK?symbol=%s&type=%s&___qn=3",
		url.QueryEscape(strings.ToLower(ticker)), tp)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
	req.Header.Set("Referer", "https://finance.sina.com.cn/")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	txt := string(raw)
	sIdx := strings.IndexByte(txt, '[')
	eIdx := strings.LastIndexByte(txt, ']')
	if sIdx < 0 || eIdx <= sIdx {
		return nil, fmt.Errorf("invalid sina us minute jsonp for %s", ticker)
	}
	var rows []struct {
		D string `json:"d"`
		O string `json:"o"`
		H string `json:"h"`
		L string `json:"l"`
		C string `json:"c"`
		V string `json:"v"`
	}
	if err := json.Unmarshal([]byte(txt[sIdx:eIdx+1]), &rows); err != nil {
		return nil, err
	}
	start := 0
	if limit > 0 && len(rows) > limit {
		start = len(rows) - limit
	}
	bars := make([]types.Bar, 0, len(rows)-start)
	for _, r := range rows[start:] {
		cl := parseFloat(r.C)
		op := parseFloat(r.O)
		if cl <= 0 || op <= 0 {
			continue
		}
		bars = append(bars, types.Bar{
			Timestamp: parseFlexibleTime(r.D),
			TimeStr:   r.D,
			Open:      op,
			High:      parseFloat(r.H),
			Low:       parseFloat(r.L),
			Close:     cl,
			Volume:    parseFloat(r.V),
		})
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("empty sina us minute bars for %s", ticker)
	}
	return bars, nil
}

func (c *TencentClient) fetchYahooKlines(ctx context.Context, yahooSymbol, interval string, limit int) ([]types.Bar, error) {
	yhInt := "1d"
	rng := "5y"
	switch interval {
	case "5m":
		yhInt = "5m"
		rng = "60d"
	case "15m":
		yhInt = "15m"
		rng = "60d"
	case "30m":
		yhInt = "30m"
		rng = "60d"
	case "60m", "1h":
		yhInt = "60m"
		rng = "730d"
	default:
		yhInt = "1d"
		if limit > 2500 {
			rng = "15y"
		} else if limit > 1200 {
			rng = "10y"
		} else {
			rng = "5y"
		}
	}
	u := fmt.Sprintf("https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=%s&range=%s",
		url.QueryEscape(yahooSymbol), yhInt, rng)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse/1.0)")
	req.Header.Set("Referer", "https://finance.yahoo.com/")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("yahoo HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Chart struct {
			Result []struct {
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Open   []*float64 `json:"open"`
						High   []*float64 `json:"high"`
						Low    []*float64 `json:"low"`
						Close  []*float64 `json:"close"`
						Volume []*float64 `json:"volume"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Chart.Result) == 0 || len(payload.Chart.Result[0].Indicators.Quote) == 0 {
		return nil, fmt.Errorf("empty yahoo chart for %s", yahooSymbol)
	}
	res := payload.Chart.Result[0]
	q := res.Indicators.Quote[0]
	n := len(res.Timestamp)
	bars := make([]types.Bar, 0, n)
	for i := 0; i < n; i++ {
		if i >= len(q.Close) || i >= len(q.Open) || i >= len(q.High) || i >= len(q.Low) {
			break
		}
		if q.Close[i] == nil || q.Open[i] == nil || q.High[i] == nil || q.Low[i] == nil {
			continue
		}
		cl := *q.Close[i]
		if cl <= 0 {
			continue
		}
		vol := 1.0
		if i < len(q.Volume) && q.Volume[i] != nil && *q.Volume[i] > 0 {
			vol = *q.Volume[i]
		}
		ts := res.Timestamp[i]
		fmtStr := "2006-01-02 15:04"
		if yhInt == "1d" {
			fmtStr = "2006-01-02"
		}
		bars = append(bars, types.Bar{
			Timestamp: ts,
			TimeStr:   time.Unix(ts, 0).UTC().Format(fmtStr),
			Open:      *q.Open[i],
			High:      *q.High[i],
			Low:       *q.Low[i],
			Close:     cl,
			Volume:    vol,
		})
	}
	if limit > 0 && len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("empty yahoo bars for %s", yahooSymbol)
	}
	return bars, nil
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
