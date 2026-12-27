package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

// CryptoFXClient fetches real-time quotes, L5 order books, and K-lines for Crypto (Binance multi-mirror + OKX)
// and Forex / Precious Metals (XAUUSD, EURUSD, GBPUSD, USDJPY via Eastmoney/Sina direct & global mirrors).
type CryptoFXClient struct {
	mu             sync.RWMutex
	httpClient     *http.Client
	binanceMirrors []string
	okxBase        string
	emDirectClient *http.Client
}

func NewCryptoFXClient(proxyURL string) *CryptoFXClient {
	tr := &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	directTr := &http.Transport{
		Proxy:           nil,
		MaxIdleConns:    16,
		IdleConnTimeout: 60 * time.Second,
	}
	return &CryptoFXClient{
		httpClient: &http.Client{Transport: tr, Timeout: 8 * time.Second},
		binanceMirrors: []string{
			"https://data-api.binance.vision",
			"https://api.binance.com",
			"https://api1.binance.com",
			"https://api2.binance.com",
			"https://api3.binance.com",
			"https://api-gcp.binance.com",
		},
		okxBase:        "https://www.okx.com",
		emDirectClient: &http.Client{Transport: directTr, Timeout: 8 * time.Second},
	}
}

// Client returns the active overseas HTTP client safely under read lock.
func (c *CryptoFXClient) Client() *http.Client {
	c.mu.RLock()
	cl := c.httpClient
	c.mu.RUnlock()
	return cl
}

func (c *CryptoFXClient) SetProxy(proxyURL string) {
	tr := &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	c.mu.Lock()
	c.httpClient = &http.Client{Transport: tr, Timeout: 8 * time.Second}
	c.mu.Unlock()
}

func NormalizeCryptoSymbol(symbol string) string {
	s := strings.ToUpper(strings.TrimSpace(symbol))
	s = strings.ReplaceAll(s, "/", "")
	s = strings.ReplaceAll(s, "-", "")
	if !strings.HasSuffix(s, "USDT") && !strings.HasSuffix(s, "USDC") && !strings.HasSuffix(s, "BTC") {
		s += "USDT"
	}
	return s
}

func toOKXInstID(symbol string) string {
	s := NormalizeCryptoSymbol(symbol)
	if strings.HasSuffix(s, "USDT") {
		return strings.TrimSuffix(s, "USDT") + "-USDT"
	}
	if strings.HasSuffix(s, "USDC") {
		return strings.TrimSuffix(s, "USDC") + "-USDC"
	}
	return s
}

func (c *CryptoFXClient) FetchCryptoQuote(ctx context.Context, symbol, preferredSource string) (types.Quote, error) {
	sym := NormalizeCryptoSymbol(symbol)
	if preferredSource == "okx" {
		if q, err := c.fetchOKXQuote(ctx, sym); err == nil {
			return q, nil
		}
	}
	if q, err := c.fetchBinanceQuote(ctx, sym); err == nil {
		return q, nil
	}
	return c.fetchOKXQuote(ctx, sym)
}

func (c *CryptoFXClient) fetchBinanceQuote(ctx context.Context, sym string) (types.Quote, error) {
	var lastErr error
	for _, base := range c.binanceMirrors {
		start := time.Now()
		u := fmt.Sprintf("%s/api/v3/ticker/24hr?symbol=%s", base, url.QueryEscape(sym))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := c.Client().Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("binance %s HTTP %d", base, resp.StatusCode)
			continue
		}
		var t struct {
			Symbol             string `json:"symbol"`
			LastPrice          string `json:"lastPrice"`
			PrevClosePrice     string `json:"prevClosePrice"`
			OpenPrice          string `json:"openPrice"`
			HighPrice          string `json:"highPrice"`
			LowPrice           string `json:"lowPrice"`
			PriceChange        string `json:"priceChange"`
			PriceChangePercent string `json:"priceChangePercent"`
			Volume             string `json:"volume"`
			QuoteVolume        string `json:"quoteVolume"`
			BidPrice           string `json:"bidPrice"`
			BidQty             string `json:"bidQty"`
			AskPrice           string `json:"askPrice"`
			AskQty             string `json:"askQty"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			lastErr = err
			continue
		}
		price := parseFloat(t.LastPrice)
		if price <= 0 {
			lastErr = fmt.Errorf("zero binance price")
			continue
		}
		q := types.Quote{
			Symbol:      sym,
			DisplayName: strings.TrimSuffix(sym, "USDT") + "/USDT",
			Market:      types.MarketCrypto,
			Source:      "binance",
			DirectChina: false,
			Price:       price,
			PrevClose:   parseFloat(t.PrevClosePrice),
			Open:        parseFloat(t.OpenPrice),
			High:        parseFloat(t.HighPrice),
			Low:         parseFloat(t.LowPrice),
			Change:      parseFloat(t.PriceChange),
			ChangePct:   parseFloat(t.PriceChangePercent),
			Volume:      parseFloat(t.Volume),
			Turnover:    parseFloat(t.QuoteVolume),
			LatencyMs:   time.Since(start).Milliseconds(),
			UpdatedAt:   time.Now().UTC().Unix(),
			Currency:    "USDT",
		}
		if bp := parseFloat(t.BidPrice); bp > 0 {
			q.Bids = []types.Level{{Price: bp, Volume: parseFloat(t.BidQty)}}
		}
		if ap := parseFloat(t.AskPrice); ap > 0 {
			q.Asks = []types.Level{{Price: ap, Volume: parseFloat(t.AskQty)}}
		}
		// Opportunistically enrich L5 depth
		if depth, err := c.fetchBinanceDepth(ctx, base, sym); err == nil {
			q.Bids = depth.Bids
			q.Asks = depth.Asks
		}
		return q, nil
	}
	return types.Quote{}, lastErr
}

type depthBook struct {
	Bids []types.Level
	Asks []types.Level
}

func (c *CryptoFXClient) fetchBinanceDepth(ctx context.Context, base, sym string) (depthBook, error) {
	u := fmt.Sprintf("%s/api/v3/depth?symbol=%s&limit=5", base, url.QueryEscape(sym))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return depthBook{}, err
	}
	resp, err := c.Client().Do(req)
	if err != nil {
		return depthBook{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return depthBook{}, fmt.Errorf("depth HTTP %d", resp.StatusCode)
	}
	var d struct {
		Bids [][]string `json:"bids"`
		Asks [][]string `json:"asks"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&d); err != nil {
		return depthBook{}, err
	}
	var out depthBook
	for _, b := range d.Bids {
		if len(b) >= 2 {
			out.Bids = append(out.Bids, types.Level{Price: parseFloat(b[0]), Volume: parseFloat(b[1])})
		}
	}
	for _, a := range d.Asks {
		if len(a) >= 2 {
			out.Asks = append(out.Asks, types.Level{Price: parseFloat(a[0]), Volume: parseFloat(a[1])})
		}
	}
	return out, nil
}

func (c *CryptoFXClient) fetchOKXQuote(ctx context.Context, sym string) (types.Quote, error) {
	instID := toOKXInstID(sym)
	start := time.Now()
	u := fmt.Sprintf("%s/api/v5/market/ticker?instId=%s", c.okxBase, url.QueryEscape(instID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return types.Quote{}, err
	}
	resp, err := c.Client().Do(req)
	if err != nil {
		return types.Quote{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return types.Quote{}, fmt.Errorf("okx HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Code string `json:"code"`
		Data []struct {
			InstID  string `json:"instId"`
			Last    string `json:"last"`
			Open24h string `json:"open24h"`
			High24h string `json:"high24h"`
			Low24h  string `json:"low24h"`
			Vol24h  string `json:"vol24h"`
			VolCcy  string `json:"volCcy24h"`
			BidPx   string `json:"bidPx"`
			BidSz   string `json:"bidSz"`
			AskPx   string `json:"askPx"`
			AskSz   string `json:"askSz"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(&payload); err != nil {
		return types.Quote{}, err
	}
	if len(payload.Data) == 0 {
		return types.Quote{}, fmt.Errorf("empty okx data")
	}
	d := payload.Data[0]
	price := parseFloat(d.Last)
	open := parseFloat(d.Open24h)
	chg := price - open
	chgPct := 0.0
	if open > 0 {
		chgPct = (chg / open) * 100
	}
	return types.Quote{
		Symbol:      sym,
		DisplayName: instID,
		Market:      types.MarketCrypto,
		Source:      "okx",
		DirectChina: false,
		Price:       price,
		PrevClose:   open,
		Open:        open,
		High:        parseFloat(d.High24h),
		Low:         parseFloat(d.Low24h),
		Change:      chg,
		ChangePct:   chgPct,
		Volume:      parseFloat(d.Vol24h),
		Turnover:    parseFloat(d.VolCcy),
		Bids:        []types.Level{{Price: parseFloat(d.BidPx), Volume: parseFloat(d.BidSz)}},
		Asks:        []types.Level{{Price: parseFloat(d.AskPx), Volume: parseFloat(d.AskSz)}},
		LatencyMs:   time.Since(start).Milliseconds(),
		UpdatedAt:   time.Now().UTC().Unix(),
		Currency:    "USDT",
	}, nil
}

func (c *CryptoFXClient) FetchCryptoKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	sym := NormalizeCryptoSymbol(symbol)
	if limit <= 0 {
		limit = 300
	} else if limit > 3000 {
		limit = 3000
	}
	bnInt := interval
	switch interval {
	case "60m":
		bnInt = "1h"
	case "day":
		bnInt = "1d"
	case "week":
		bnInt = "1w"
	}
	for _, base := range c.binanceMirrors {
		bars, err := c.fetchBinanceKlinesPaged(ctx, base, sym, bnInt, limit)
		if err == nil && len(bars) > 0 {
			return bars, nil
		}
	}
	return c.fetchOKXKlines(ctx, sym, bnInt, limit)
}

func (c *CryptoFXClient) fetchBinanceKlinesPaged(ctx context.Context, base, sym, bnInt string, limit int) ([]types.Bar, error) {
	pages := (limit + 999) / 1000
	if pages > 3 {
		pages = 3
	}
	var endMs int64
	seen := make(map[int64]types.Bar, limit)
	for p := 0; p < pages; p++ {
		pageLim := limit - len(seen)
		if pageLim <= 0 {
			break
		}
		if pageLim > 1000 {
			pageLim = 1000
		}
		u := fmt.Sprintf("%s/api/v3/klines?symbol=%s&interval=%s&limit=%d", base, url.QueryEscape(sym), url.QueryEscape(bnInt), pageLim)
		if endMs > 0 {
			u += fmt.Sprintf("&endTime=%d", endMs)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			if len(seen) > 0 {
				break
			}
			return nil, err
		}
		resp, err := c.Client().Do(req)
		if err != nil {
			if len(seen) > 0 {
				break
			}
			return nil, err
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK {
			if len(seen) > 0 {
				break
			}
			return nil, fmt.Errorf("binance klines HTTP %d", resp.StatusCode)
		}
		var rows [][]json.RawMessage
		if err := json.Unmarshal(raw, &rows); err != nil {
			if len(seen) > 0 {
				break
			}
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		earliestMs := int64(0)
		for _, r := range rows {
			if len(r) < 6 {
				continue
			}
			openMs := int64(parseRawFloat(r[0]))
			if earliestMs == 0 || openMs < earliestMs {
				earliestMs = openMs
			}
			ts := openMs / 1000
			seen[ts] = types.Bar{
				Timestamp: ts,
				TimeStr:   time.Unix(ts, 0).UTC().Format("2006-01-02 15:04"),
				Open:      parseRawFloat(r[1]),
				High:      parseRawFloat(r[2]),
				Low:       parseRawFloat(r[3]),
				Close:     parseRawFloat(r[4]),
				Volume:    parseRawFloat(r[5]),
			}
		}
		if len(rows) < 1000 || earliestMs <= 1 {
			break
		}
		endMs = earliestMs - 1
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("empty binance klines for %s", sym)
	}
	bars := make([]types.Bar, 0, len(seen))
	for _, b := range seen {
		bars = append(bars, b)
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Timestamp < bars[j].Timestamp })
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return bars, nil
}

func (c *CryptoFXClient) fetchOKXKlines(ctx context.Context, sym, interval string, limit int) ([]types.Bar, error) {
	instID := toOKXInstID(sym)
	okxBar := "1D"
	switch interval {
	case "1m":
		okxBar = "1m"
	case "5m":
		okxBar = "5m"
	case "15m":
		okxBar = "15m"
	case "30m":
		okxBar = "30m"
	case "1h", "60m":
		okxBar = "1H"
	case "4h":
		okxBar = "4H"
	case "1d", "day":
		okxBar = "1D"
	}
	if limit <= 0 {
		limit = 300
	} else if limit > 1200 {
		limit = 1200
	}
	pages := (limit + 299) / 300
	if pages > 4 {
		pages = 4
	}
	seen := make(map[int64]types.Bar, limit)
	afterMs := int64(0)
	for p := 0; p < pages; p++ {
		pageLim := 300
		if rem := limit - len(seen); rem < pageLim {
			pageLim = rem
		}
		if pageLim <= 0 {
			break
		}
		u := fmt.Sprintf("%s/api/v5/market/candles?instId=%s&bar=%s&limit=%d", c.okxBase, url.QueryEscape(instID), okxBar, pageLim)
		if afterMs > 0 {
			u += fmt.Sprintf("&after=%d", afterMs)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			if len(seen) > 0 {
				break
			}
			return nil, err
		}
		resp, err := c.Client().Do(req)
		if err != nil {
			if len(seen) > 0 {
				break
			}
			return nil, err
		}
		var payload struct {
			Data [][]string `json:"data"`
		}
		derr := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&payload)
		resp.Body.Close()
		if derr != nil || len(payload.Data) == 0 {
			break
		}
		earliestMs := int64(0)
		for _, r := range payload.Data {
			if len(r) < 6 {
				continue
			}
			ms := int64(parseFloat(r[0]))
			if earliestMs == 0 || ms < earliestMs {
				earliestMs = ms
			}
			ts := ms / 1000
			seen[ts] = types.Bar{
				Timestamp: ts,
				TimeStr:   time.Unix(ts, 0).UTC().Format("2006-01-02 15:04"),
				Open:      parseFloat(r[1]),
				High:      parseFloat(r[2]),
				Low:       parseFloat(r[3]),
				Close:     parseFloat(r[4]),
				Volume:    parseFloat(r[5]),
			}
		}
		if len(payload.Data) < 300 || earliestMs <= 1 {
			break
		}
		afterMs = earliestMs
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("empty okx candles")
	}
	bars := make([]types.Bar, 0, len(seen))
	for _, b := range seen {
		bars = append(bars, b)
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Timestamp < bars[j].Timestamp })
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return bars, nil
}

// Forex/Gold domestic-accessible Eastmoney secid map (works directly in China without VPN too!)
var fxEastmoneySecIDs = map[string]struct {
	secid string
	name  string
}{
	"XAUUSD": {"122.XAU", "现货黄金 XAU/USD"},
	"XAGUSD": {"122.XAG", "现货白银 XAG/USD"},
	"EURUSD": {"119.EURUSD", "欧元/美元 EUR/USD"},
	"GBPUSD": {"119.GBPUSD", "英镑/美元 GBP/USD"},
	"USDJPY": {"119.USDJPY", "美元/日元 USD/JPY"},
	"USDCNH": {"133.USDCNH", "离岸人民币 USD/CNH"},
	"AUDUSD": {"119.AUDUSD", "澳元/美元 AUD/USD"},
	"USDCHF": {"119.USDCHF", "美元/瑞郎 USD/CHF"},
}

func (c *CryptoFXClient) FetchForexQuote(ctx context.Context, symbol string) (types.Quote, error) {
	sym := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(symbol, "/", "")))
	meta, ok := fxEastmoneySecIDs[sym]
	if !ok {
		meta = struct {
			secid string
			name  string
		}{secid: "119." + sym, name: sym}
	}
	start := time.Now()
	u := fmt.Sprintf("https://push2.eastmoney.com/api/qt/stock/get?fltt=2&invt=2&secid=%s&fields=f43,f44,f45,f46,f47,f58,f60,f169,f170", meta.secid)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return types.Quote{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	resp, err := c.emDirectClient.Do(req)
	if err != nil {
		return types.Quote{}, err
	}
	defer resp.Body.Close()
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&payload); err != nil || payload.Data == nil {
		return types.Quote{}, fmt.Errorf("fx quote unavailable for %s", sym)
	}
	d := payload.Data
	num := func(k string) float64 {
		if v, ok := d[k].(float64); ok {
			return v
		}
		return 0
	}
	price := num("f43")
	prev := num("f60")
	if price <= 0 {
		price = prev
	}
	if price <= 0 {
		return types.Quote{}, fmt.Errorf("zero fx price for %s", sym)
	}
	chg := num("f169")
	chgPct := num("f170")
	if chg == 0 && prev > 0 {
		chg = price - prev
		chgPct = (chg / prev) * 100
	}
	// Typical ECN spread simulation for bid/ask display if raw book absent
	spread := price * 0.00012
	if strings.HasPrefix(sym, "XAU") {
		spread = 0.25
	}
	return types.Quote{
		Symbol:      sym,
		DisplayName: meta.name,
		Market:      types.MarketForex,
		Source:      "mt5",
		DirectChina: true,
		Price:       price,
		PrevClose:   prev,
		Open:        num("f46"),
		High:        num("f44"),
		Low:         num("f45"),
		Change:      chg,
		ChangePct:   chgPct,
		Volume:      num("f47"),
		Bids:        []types.Level{{Price: roundPrice(price - spread/2, 5), Volume: 100}},
		Asks:        []types.Level{{Price: roundPrice(price + spread/2, 5), Volume: 100}},
		LatencyMs:   time.Since(start).Milliseconds(),
		UpdatedAt:   time.Now().UTC().Unix(),
		Currency:    "USD",
	}, nil
}

func (c *CryptoFXClient) FetchForexKlines(ctx context.Context, symbol, interval string, limit int) ([]types.Bar, error) {
	sym := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(symbol, "/", "")))
	meta, ok := fxEastmoneySecIDs[sym]
	if !ok {
		meta.secid = "119." + sym
	}
	if limit <= 0 {
		limit = 260
	}
	if limit > 3000 {
		limit = 3000
	}
	isFXIntraday := interval == "1h" || interval == "60m" || interval == "4h"
	isMajorFX := sym == "EURUSD" || sym == "USDJPY" || sym == "GBPUSD" || sym == "AUDUSD" || sym == "USDCHF" || sym == "USDCNH"
	if isFXIntraday && limit > 1050 && isMajorFX {
		if yBars, yerr := c.fetchYahooFXKlines(ctx, sym+"=X", interval, limit); yerr == nil && len(yBars) >= 200 {
			return yBars, nil
		}
	}
	if interval == "4h" {
		need := limit * 4
		if need > 3000 {
			need = 3000
		}
		bars60, err := c.FetchForexKlines(ctx, symbol, "60m", need)
		if err != nil || len(bars60) < 4 {
			return nil, err
		}
		agg := AggregateBars(bars60, 4)
		if len(agg) > limit {
			agg = agg[len(agg)-limit:]
		}
		return agg, nil
	}
	klt := "101"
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
	}
	u := fmt.Sprintf("https://push2his.eastmoney.com/api/qt/stock/kline/get?secid=%s&fields1=f1,f2,f3,f4,f5,f6&fields2=f51,f52,f53,f54,f55,f56&klt=%s&fqt=0&end=20500101&lmt=%d", meta.secid, klt, limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	resp, err := c.emDirectClient.Do(req)
	if err == nil {
		defer resp.Body.Close()
		var payload struct {
			Data struct {
				Klines []string `json:"klines"`
			} `json:"data"`
		}
		if derr := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&payload); derr == nil && len(payload.Data.Klines) > 0 {
			bars := make([]types.Bar, 0, len(payload.Data.Klines))
			for _, row := range payload.Data.Klines {
				p := strings.Split(row, ",")
				if len(p) < 6 {
					continue
				}
				cl := parseFloat(p[2])
				if cl <= 0 {
					continue
				}
				bars = append(bars, types.Bar{
					Timestamp: parseFlexibleTime(p[0]),
					TimeStr:   p[0],
					Open:      parseFloat(p[1]),
					High:      parseFloat(p[3]),
					Low:       parseFloat(p[4]),
					Close:     cl,
					Volume:    parseFloat(p[5]),
				})
			}
			if len(bars) > 0 {
				return bars, nil
			}
		}
	}

	bars, err := c.fetchSinaForexOrGoldKlines(ctx, sym, interval, limit)
	if err != nil || len(bars) < 60 || (limit > 1050 && len(bars) < 600) {
		if yBars, yerr := c.fetchYahooFXKlines(ctx, fxYahooTicker(sym), interval, limit); yerr == nil && len(yBars) > len(bars) {
			return yBars, nil
		}
	}
	return bars, err
}

func fxYahooTicker(sym string) string {
	switch strings.ToUpper(strings.TrimSpace(sym)) {
	case "XAUUSD":
		return "GC=F"
	case "XAGUSD":
		return "SI=F"
	case "USDJPY":
		return "JPY=X"
	default:
		return strings.ToUpper(strings.TrimSpace(sym)) + "=X"
	}
}

func (c *CryptoFXClient) fetchYahooFXKlines(ctx context.Context, yahooSymbol, interval string, limit int) ([]types.Bar, error) {
	need := limit
	yhInt := "60m"
	rng := "730d"
	timeFmt := "2006-01-02 15:04"
	switch interval {
	case "", "1d", "day":
		yhInt = "1d"
		rng = "10y"
		if limit > 2500 {
			rng = "15y"
		}
		timeFmt = "2006-01-02"
	case "1w", "week":
		yhInt = "1wk"
		rng = "10y"
		timeFmt = "2006-01-02"
	case "15m":
		yhInt = "15m"
		rng = "60d"
	case "5m", "1m":
		yhInt = "5m"
		rng = "60d"
	default:
		yhInt = "60m"
		rng = "730d"
		if interval == "4h" {
			need = limit * 4
			if need > 10000 {
				need = 10000
			}
		}
	}
	u := fmt.Sprintf("https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=%s&range=%s",
		url.QueryEscape(yahooSymbol), yhInt, rng)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
	req.Header.Set("Referer", "https://finance.yahoo.com/")
	resp, err := c.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("yahoo fx HTTP %d", resp.StatusCode)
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
		return nil, fmt.Errorf("empty yahoo fx chart for %s", yahooSymbol)
	}
	res := payload.Chart.Result[0]
	q := res.Indicators.Quote[0]
	bars := make([]types.Bar, 0, len(res.Timestamp))
	for i, ts := range res.Timestamp {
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
		vol := 1000.0
		if i < len(q.Volume) && q.Volume[i] != nil && *q.Volume[i] > 0 {
			vol = *q.Volume[i]
		}
		bars = append(bars, types.Bar{
			Timestamp: ts,
			TimeStr:   time.Unix(ts, 0).UTC().Format(timeFmt),
			Open:      *q.Open[i],
			High:      *q.High[i],
			Low:       *q.Low[i],
			Close:     cl,
			Volume:    vol,
		})
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("empty yahoo fx bars for %s", yahooSymbol)
	}
	if interval == "4h" {
		if len(bars) > need {
			bars = bars[len(bars)-need:]
		}
		bars = AggregateBars(bars, 4)
	}
	if limit > 0 && len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return bars, nil
}

func (c *CryptoFXClient) fetchSinaForexOrGoldKlines(ctx context.Context, sym, interval string, limit int) ([]types.Bar, error) {
	if limit <= 0 {
		limit = 260
	}
	if limit > 3000 {
		limit = 3000
	}
	if interval == "4h" {
		need := limit * 4
		if need > 3000 {
			need = 3000
		}
		bars60, err := c.fetchSinaForexOrGoldKlines(ctx, sym, "60m", need)
		if err != nil || len(bars60) < 4 {
			return nil, err
		}
		agg := AggregateBars(bars60, 4)
		if len(agg) > limit {
			agg = agg[len(agg)-limit:]
		}
		return agg, nil
	}
	isDaily := interval == "" || interval == "1d" || interval == "day" || interval == "1w" || interval == "week"

	// Gold / Silver
	if sym == "XAUUSD" || sym == "XAGUSD" {
		if isDaily {
			metalSym := "XAU"
			if sym == "XAGUSD" {
				metalSym = "XAG"
			}
			u := "https://stock2.finance.sina.com.cn/futures/api/jsonp.php/var%20_xau=/GlobalFuturesService.getGlobalFuturesDailyKLine?symbol=" + metalSym
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
			req.Header.Set("Referer", "https://finance.sina.com.cn/")
			resp, err := c.emDirectClient.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			if err != nil {
				return nil, err
			}
			text := string(raw)
			sIdx := strings.IndexByte(text, '[')
			eIdx := strings.LastIndexByte(text, ']')
			if sIdx < 0 || eIdx <= sIdx {
				return nil, fmt.Errorf("invalid sina %s daily jsonp", metalSym)
			}
			var rows []struct {
				Date   string `json:"date"`
				Open   string `json:"open"`
				High   string `json:"high"`
				Low    string `json:"low"`
				Close  string `json:"close"`
				Volume string `json:"volume"`
			}
			if err := json.Unmarshal([]byte(text[sIdx:eIdx+1]), &rows); err != nil {
				return nil, err
			}
			start := 0
			if len(rows) > limit {
				start = len(rows) - limit
			}
			bars := make([]types.Bar, 0, len(rows)-start)
			for _, r := range rows[start:] {
				cl := parseFloat(r.Close)
				if cl <= 0 {
					continue
				}
				bars = append(bars, types.Bar{
					Timestamp: parseFlexibleTime(r.Date),
					TimeStr:   r.Date,
					Open:      parseFloat(r.Open),
					High:      parseFloat(r.High),
					Low:       parseFloat(r.Low),
					Close:     cl,
					Volume:    parseFloat(r.Volume),
				})
			}
			if len(bars) == 0 {
				return nil, fmt.Errorf("empty sina %s daily bars", metalSym)
			}
			return bars, nil
		}
		// Intraday XAUUSD fallback to 1:1 physical gold token PAXGUSDT
		if sym == "XAUUSD" {
			return c.FetchCryptoKlines(ctx, "PAXGUSDT", interval, limit)
		}
		return nil, fmt.Errorf("unsupported intraday feed for %s", sym)
	}

	// Major FX pairs via Sina Zero-VPN Forex Service
	sinaSym := "fx_s" + strings.ToLower(sym)
	if !isDaily {
		scale := "60"
		switch interval {
		case "5m":
			scale = "5"
		case "15m":
			scale = "15"
		case "30m":
			scale = "30"
		case "1h", "60m":
			scale = "60"
		case "1m":
			scale = "5"
		}
		u := fmt.Sprintf("https://vip.stock.finance.sina.com.cn/forex/api/jsonp.php/var%%20_fx=/NewForexService.getMinKline?symbol=%s&scale=%s&datalen=%d", sinaSym, scale, limit)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
		req.Header.Set("Referer", "https://finance.sina.com.cn/")
		resp, err := c.emDirectClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if err != nil {
			return nil, err
		}
		text := string(raw)
		sIdx := strings.IndexByte(text, '[')
		eIdx := strings.LastIndexByte(text, ']')
		if sIdx < 0 || eIdx <= sIdx {
			return nil, fmt.Errorf("invalid sina fx intraday jsonp for %s", sym)
		}
		var rows []struct {
			D string `json:"d"`
			O string `json:"o"`
			L string `json:"l"`
			H string `json:"h"`
			C string `json:"c"`
		}
		if err := json.Unmarshal([]byte(text[sIdx:eIdx+1]), &rows); err != nil {
			return nil, err
		}
		bars := make([]types.Bar, 0, len(rows))
		for _, r := range rows {
			cl := parseFloat(r.C)
			if cl <= 0 {
				continue
			}
			bars = append(bars, types.Bar{
				Timestamp: parseFlexibleTime(r.D),
				TimeStr:   r.D,
				Open:      parseFloat(r.O),
				High:      parseFloat(r.H),
				Low:       parseFloat(r.L),
				Close:     cl,
				Volume:    1000,
			})
		}
		if len(bars) == 0 {
			return nil, fmt.Errorf("empty sina fx intraday bars for %s", sym)
		}
		return bars, nil
	}

	// Daily FX via Sina
	u := "https://vip.stock.finance.sina.com.cn/forex/api/jsonp.php/var%20_fx=/NewForexService.getDayKLine?symbol=" + sinaSym
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (QuantPulse-FX/1.0)")
	req.Header.Set("Referer", "https://finance.sina.com.cn/")
	resp, err := c.emDirectClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	text := string(raw)
	p1 := strings.Index(text, `("`)
	p2 := strings.LastIndex(text, `")`)
	if p1 < 0 || p2 <= p1+2 {
		return nil, fmt.Errorf("invalid sina fx daily jsonp for %s", sym)
	}
	allRows := strings.Split(text[p1+2:p2], "|")
	nonEmpty := make([]string, 0, len(allRows))
	for _, row := range allRows {
		row = strings.TrimSpace(row)
		if row != "" {
			nonEmpty = append(nonEmpty, row)
		}
	}
	start := 0
	if len(nonEmpty) > limit {
		start = len(nonEmpty) - limit
	}
	bars := make([]types.Bar, 0, len(nonEmpty)-start)
	for _, row := range nonEmpty[start:] {
		p := strings.Split(row, ",")
		if len(p) < 5 {
			continue
		}
		// Sina FX format: YYYY-MM-DD,open,low,high,close
		cl := parseFloat(p[4])
		if cl <= 0 {
			continue
		}
		bars = append(bars, types.Bar{
			Timestamp: parseFlexibleTime(p[0]),
			TimeStr:   p[0],
			Open:      parseFloat(p[1]),
			Low:       parseFloat(p[2]),
			High:      parseFloat(p[3]),
			Close:     cl,
			Volume:    1000,
		})
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("empty sina fx daily bars for %s", sym)
	}
	return bars, nil
}

func roundPrice(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}
