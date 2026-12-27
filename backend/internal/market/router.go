package market

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

type cachedQuote struct {
	q         types.Quote
	expiresAt time.Time
}

type cachedBars struct {
	bars      []types.Bar
	src       string
	expiresAt time.Time
}

// Router unifies all domestic zero-VPN (Tencent/THS/Eastmoney) and global (Binance/OKX/FX) feeds
// with high-performance micro-caching so UI + dozens of autopilot bots share one coalesced feed.
type Router struct {
	Tencent  *TencentClient
	THS      *THSClient
	CryptoFX *CryptoFXClient

	mu         sync.RWMutex
	quoteCache map[string]cachedQuote
	barCache   map[string]cachedBars
	newsCache  map[string]cachedNews
}

func NewRouter(proxyURL string) *Router {
	return &Router{
		Tencent:    NewTencentClient(),
		THS:        NewTHSClient(),
		CryptoFX:   NewCryptoFXClient(proxyURL),
		quoteCache: make(map[string]cachedQuote),
		barCache:   make(map[string]cachedBars),
		newsCache:  make(map[string]cachedNews),
	}
}

// ClassifySymbol deterministically identifies the asset class of any symbol string.
func ClassifySymbol(symbol string) types.MarketClass {
	s := strings.TrimSpace(symbol)
	up := strings.ToUpper(s)
	low := strings.ToLower(s)

	if strings.HasPrefix(low, "sh") || strings.HasPrefix(low, "sz") || strings.HasPrefix(low, "bj") ||
		strings.HasSuffix(up, ".SH") || strings.HasSuffix(up, ".SZ") || strings.HasSuffix(up, ".BJ") ||
		(len(s) == 6 && isAllDigits(s)) {
		return types.MarketCNStock
	}
	if strings.HasPrefix(low, "hk") || strings.HasSuffix(up, ".HK") || (len(s) == 5 && isAllDigits(s)) {
		return types.MarketHKStock
	}
	clean := strings.ReplaceAll(strings.ReplaceAll(up, "/", ""), "-", "")
	if _, isFX := fxEastmoneySecIDs[clean]; isFX {
		return types.MarketForex
	}
	if len(clean) == 6 && (strings.HasPrefix(clean, "EUR") || strings.HasPrefix(clean, "GBP") ||
		strings.HasPrefix(clean, "USD") || strings.HasPrefix(clean, "AUD") || strings.HasPrefix(clean, "XAU") || strings.HasPrefix(clean, "XAG")) {
		return types.MarketForex
	}
	if strings.HasSuffix(clean, "USDT") || strings.HasSuffix(clean, "USDC") || strings.HasSuffix(clean, "BUSD") ||
		clean == "BTC" || clean == "ETH" || clean == "SOL" || clean == "BNB" {
		return types.MarketCrypto
	}
	return types.MarketUSStock
}

// CanonicalSymbol normalizes any broker/feed symbol representation into a stable lowercase key
// so position matching never fails across formats (e.g. "600519" vs "sh600519" vs "600519.SH",
// "usNVDA" vs "NVDA", "BTC/USDT" vs "BTCUSDT", "XAUUSDm" vs "XAUUSD").
func CanonicalSymbol(symbol string, mkt types.MarketClass) string {
	s := strings.TrimSpace(symbol)
	if s == "" {
		return ""
	}
	if mkt == "" {
		mkt = ClassifySymbol(s)
	}
	low := strings.ToLower(s)
	up := strings.ToUpper(s)
	switch mkt {
	case types.MarketCNStock:
		if strings.HasSuffix(low, ".sh") {
			return "sh" + strings.TrimSuffix(low, ".sh")
		}
		if strings.HasSuffix(low, ".sz") {
			return "sz" + strings.TrimSuffix(low, ".sz")
		}
		if strings.HasSuffix(low, ".bj") {
			return "bj" + strings.TrimSuffix(low, ".bj")
		}
		if (strings.HasPrefix(low, "sh") || strings.HasPrefix(low, "sz") || strings.HasPrefix(low, "bj")) && len(low) >= 8 {
			return low[:8]
		}
		if len(low) == 6 && isAllDigits(low) {
			if strings.HasPrefix(low, "6") || strings.HasPrefix(low, "5") {
				return "sh" + low
			}
			if strings.HasPrefix(low, "8") || strings.HasPrefix(low, "4") || strings.HasPrefix(low, "9") {
				return "bj" + low
			}
			return "sz" + low
		}
		return low
	case types.MarketHKStock:
		num := strings.TrimSuffix(low, ".hk")
		num = strings.TrimPrefix(num, "hk")
		for len(num) > 0 && len(num) < 5 && isAllDigits(num) {
			num = "0" + num
		}
		return "hk" + num
	case types.MarketUSStock:
		t := up
		if strings.HasPrefix(t, "US.") {
			t = t[3:]
		} else if strings.HasPrefix(s, "us") && len(s) > 2 && s[2] >= 'A' && s[2] <= 'Z' {
			t = strings.ToUpper(s[2:])
		}
		for _, suf := range []string{".OQ", ".N", ".US", ".P", ".AM", ".K"} {
			if strings.HasSuffix(t, suf) {
				t = strings.TrimSuffix(t, suf)
				break
			}
		}
		return strings.ToLower(t)
	case types.MarketForex:
		clean := strings.ReplaceAll(strings.ReplaceAll(up, "/", ""), "-", "")
		if idx := strings.IndexByte(clean, '.'); idx > 0 {
			clean = clean[:idx]
		}
		if len(clean) == 7 && (strings.HasSuffix(clean, "M") || strings.HasSuffix(clean, "C") || strings.HasSuffix(clean, "E")) {
			base := clean[:6]
			if _, ok := fxEastmoneySecIDs[base]; ok || strings.HasPrefix(base, "XAU") || strings.HasPrefix(base, "XAG") ||
				strings.HasPrefix(base, "EUR") || strings.HasPrefix(base, "GBP") || strings.HasPrefix(base, "USD") || strings.HasPrefix(base, "AUD") {
				clean = base
			}
		}
		return strings.ToLower(clean)
	case types.MarketCrypto:
		clean := strings.ReplaceAll(strings.ReplaceAll(up, "/", ""), "-", "")
		clean = strings.TrimSuffix(clean, "SWAP")
		clean = strings.TrimSuffix(clean, "PERP")
		if !strings.HasSuffix(clean, "USDT") && !strings.HasSuffix(clean, "USDC") && !strings.HasSuffix(clean, "BUSD") && !strings.HasSuffix(clean, "USD") {
			if clean == "BTC" || clean == "ETH" || clean == "SOL" || clean == "BNB" {
				clean += "USDT"
			}
		}
		return strings.ToLower(clean)
	default:
		return low
	}
}

func (r *Router) GetQuote(ctx context.Context, symbol, preferredSource string) (types.Quote, error) {
	key := symbol + "|" + preferredSource
	r.mu.RLock()
	if c, ok := r.quoteCache[key]; ok && time.Now().Before(c.expiresAt) {
		r.mu.RUnlock()
		return c.q, nil
	}
	r.mu.RUnlock()

	mkt := ClassifySymbol(symbol)
	var q types.Quote
	var err error

	switch mkt {
	case types.MarketCNStock, types.MarketHKStock:
		if preferredSource == "ths" {
			q, err = r.THS.FetchQuote(ctx, symbol)
			if err != nil {
				if m, terr := r.Tencent.FetchQuotes(ctx, []string{symbol}); terr == nil {
					if v, ok := m[symbol]; ok {
						q, err = v, nil
					}
				}
			}
		} else {
			if m, terr := r.Tencent.FetchQuotes(ctx, []string{symbol}); terr == nil {
				if v, ok := m[symbol]; ok {
					q, err = v, nil
				} else {
					err = fmt.Errorf("tencent quote not found for %s", symbol)
				}
			} else {
				err = terr
			}
			if err != nil {
				q, err = r.THS.FetchQuote(ctx, symbol)
			}
		}
	case types.MarketUSStock:
		if m, terr := r.Tencent.FetchQuotes(ctx, []string{symbol}); terr == nil {
			if v, ok := m[symbol]; ok {
				q, err = v, nil
			} else {
				err = fmt.Errorf("us quote not found")
			}
		} else {
			err = terr
		}
	case types.MarketForex:
		q, err = r.CryptoFX.FetchForexQuote(ctx, symbol)
	case types.MarketCrypto:
		q, err = r.CryptoFX.FetchCryptoQuote(ctx, symbol, preferredSource)
	}

	if err != nil {
		// Offline fallback clearly marked as offline_sim so UI never hangs in airgapped environments
		q = syntheticFallbackQuote(symbol, mkt)
	} else {
		now := time.Now()
		r.mu.Lock()
		if len(r.quoteCache) >= 512 {
			for k, v := range r.quoteCache {
				if now.After(v.expiresAt) {
					delete(r.quoteCache, k)
				}
			}
			if len(r.quoteCache) >= 512 {
				r.quoteCache = make(map[string]cachedQuote, 64)
			}
		}
		r.quoteCache[key] = cachedQuote{q: q, expiresAt: now.Add(1500 * time.Millisecond)}
		r.mu.Unlock()
	}
	return q, nil
}

// GetBatchQuotes batches all Tencent-eligible symbols into a single TCP round-trip
// and concurrently fetches FX/Crypto symbols for ultra-fast watchlist updates.
func (r *Router) GetBatchQuotes(ctx context.Context, symbols []string) []types.Quote {
	out := make([]types.Quote, len(symbols))
	var tencentIdx []int
	var tencentSyms []string
	var otherIdx []int

	for i, s := range symbols {
		mkt := ClassifySymbol(s)
		if mkt == types.MarketCNStock || mkt == types.MarketHKStock || mkt == types.MarketUSStock {
			tencentIdx = append(tencentIdx, i)
			tencentSyms = append(tencentSyms, s)
		} else {
			otherIdx = append(otherIdx, i)
		}
	}

	var wg sync.WaitGroup
	if len(tencentSyms) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := r.Tencent.FetchQuotes(ctx, tencentSyms)
			for k, idx := range tencentIdx {
				sym := symbols[idx]
				if err == nil {
					if q, ok := m[sym]; ok {
						out[idx] = q
						r.mu.Lock()
						r.quoteCache[sym+"|"] = cachedQuote{q: q, expiresAt: time.Now().Add(1500 * time.Millisecond)}
						r.mu.Unlock()
						continue
					}
				}
				_ = k
				q, _ := r.GetQuote(ctx, sym, "ths")
				out[idx] = q
			}
		}()
	}

	for _, idx := range otherIdx {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q, _ := r.GetQuote(ctx, symbols[i], "")
			out[i] = q
		}(idx)
	}
	wg.Wait()
	return out
}

func (r *Router) GetKlines(ctx context.Context, symbol, interval string, limit int, preferredSource string) ([]types.Bar, string, error) {
	if interval == "" {
		interval = "1d"
	}
	if limit <= 0 {
		limit = 240
	}
	cacheKey := fmt.Sprintf("%s|%s|%d|%s", symbol, interval, limit, preferredSource)
	ttl := 10 * time.Second
	if interval == "1d" || interval == "1w" {
		ttl = 45 * time.Second
	}
	r.mu.RLock()
	if c, ok := r.barCache[cacheKey]; ok && time.Now().Before(c.expiresAt) {
		r.mu.RUnlock()
		cachedSrc := c.src
		if cachedSrc == "" {
			cachedSrc = "cache"
		}
		return c.bars, cachedSrc, nil
	}
	r.mu.RUnlock()

	mkt := ClassifySymbol(symbol)
	var bars []types.Bar
	var src string
	var err error

	switch mkt {
	case types.MarketCNStock, types.MarketHKStock:
		if preferredSource == "ths" {
			bars, err = r.THS.FetchKlines(ctx, symbol, interval, limit)
			src = "ths"
			if err != nil {
				bars, err = r.Tencent.FetchKlines(ctx, symbol, interval, limit)
				src = "tencent"
			}
		} else {
			bars, err = r.Tencent.FetchKlines(ctx, symbol, interval, limit)
			src = "tencent"
			if err != nil {
				bars, err = r.THS.FetchKlines(ctx, symbol, interval, limit)
				src = "ths"
			}
		}
	case types.MarketUSStock:
		bars, err = r.Tencent.FetchKlines(ctx, symbol, interval, limit)
		src = "tencent"
	case types.MarketForex:
		bars, err = r.CryptoFX.FetchForexKlines(ctx, symbol, interval, limit)
		src = "mt5"
	case types.MarketCrypto:
		bars, err = r.CryptoFX.FetchCryptoKlines(ctx, symbol, interval, limit)
		src = "binance"
	}

	if err != nil || len(bars) < 5 {
		bars = GenerateRealisticOfflineBars(symbol, interval, limit)
		src = "offline_sim"
		return bars, src, nil
	}

	now := time.Now()
	r.mu.Lock()
	if len(r.barCache) >= 256 {
		for k, v := range r.barCache {
			if now.After(v.expiresAt) {
				delete(r.barCache, k)
			}
		}
		if len(r.barCache) >= 256 {
			r.barCache = make(map[string]cachedBars, 32)
		}
	}
	r.barCache[cacheKey] = cachedBars{bars: bars, src: src, expiresAt: now.Add(ttl)}
	r.mu.Unlock()
	return bars, src, nil
}

func (r *Router) Search(ctx context.Context, query string) []types.SearchResult {
	q := strings.TrimSpace(query)
	up := strings.ToUpper(q)
	var out []types.SearchResult

	// Built-in quick matches for popular Crypto & FX symbols
	builtins := []types.SearchResult{
		{Symbol: "BTCUSDT", Name: "比特币 BTC/USDT", Market: types.MarketCrypto, Source: "binance", DirectChina: false},
		{Symbol: "ETHUSDT", Name: "以太坊 ETH/USDT", Market: types.MarketCrypto, Source: "binance", DirectChina: false},
		{Symbol: "SOLUSDT", Name: "Solana SOL/USDT", Market: types.MarketCrypto, Source: "okx", DirectChina: false},
		{Symbol: "BNBUSDT", Name: "币安币 BNB/USDT", Market: types.MarketCrypto, Source: "binance", DirectChina: false},
		{Symbol: "XAUUSD", Name: "现货黄金 XAU/USD", Market: types.MarketForex, Source: "mt5", DirectChina: true},
		{Symbol: "XAGUSD", Name: "现货白银 XAG/USD", Market: types.MarketForex, Source: "mt5", DirectChina: true},
		{Symbol: "EURUSD", Name: "欧元/美元 EUR/USD", Market: types.MarketForex, Source: "mt4", DirectChina: true},
		{Symbol: "GBPUSD", Name: "英镑/美元 GBP/USD", Market: types.MarketForex, Source: "mt4", DirectChina: true},
		{Symbol: "USDJPY", Name: "美元/日元 USD/JPY", Market: types.MarketForex, Source: "mt4", DirectChina: true},
		{Symbol: "USDCNH", Name: "离岸人民币 USD/CNH", Market: types.MarketForex, Source: "mt5", DirectChina: true},
	}
	for _, b := range builtins {
		if q == "" || strings.Contains(strings.ToUpper(b.Symbol), up) || strings.Contains(strings.ToUpper(b.Name), up) {
			out = append(out, b)
		}
	}
	if q != "" {
		if res, err := r.Tencent.Search(ctx, q); err == nil {
			out = append(res, out...)
		}
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

// GenerateRealisticOfflineBars generates deterministic multi-regime OHLCV bars ONLY when
// completely airgapped/offline or during unit-test backtesting.
func GenerateRealisticOfflineBars(symbol, interval string, count int) []types.Bar {
	if count <= 0 {
		count = 240
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(symbol))
	seed := h.Sum64()

	basePrice := 100.0
	volScale := 0.016
	switch {
	case strings.Contains(strings.ToUpper(symbol), "BTC"):
		basePrice = 84000
		volScale = 0.028
	case strings.Contains(strings.ToUpper(symbol), "ETH"):
		basePrice = 3100
		volScale = 0.032
	case strings.Contains(strings.ToUpper(symbol), "XAU"):
		basePrice = 2650
		volScale = 0.011
	case strings.Contains(strings.ToUpper(symbol), "EURUSD"):
		basePrice = 1.085
		volScale = 0.005
	case strings.Contains(symbol, "600519"):
		basePrice = 1520
		volScale = 0.017
	case strings.Contains(strings.ToUpper(symbol), "NVDA"):
		basePrice = 135
		volScale = 0.029
	}

	stepSec := int64(86400)
	switch interval {
	case "1m":
		stepSec = 60
		volScale *= 0.12
	case "5m":
		stepSec = 300
		volScale *= 0.25
	case "15m":
		stepSec = 900
		volScale *= 0.4
	case "1h", "60m":
		stepSec = 3600
		volScale *= 0.65
	}

	now := time.Now().UTC().Unix()
	start := now - int64(count)*stepSec
	price := basePrice
	bars := make([]types.Bar, 0, count)
	x := seed | 1
	nextRand := func() float64 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return float64(x%10000)/5000.0 - 1.0
	}

	for i := 0; i < count; i++ {
		// Realistic multi-regime drift (trending phases + oscillating phases)
		regimeWave := 0.0022 * math.Sin(float64(i)/26.0)
		noise := nextRand() * volScale
		ret := regimeWave + noise
		openP := price
		closeP := openP * (1.0 + ret)
		if closeP < basePrice*0.2 {
			closeP = basePrice * 0.2
		}
		hi := math.Max(openP, closeP) * (1.0 + math.Abs(nextRand())*volScale*0.45)
		lo := math.Min(openP, closeP) * (1.0 - math.Abs(nextRand())*volScale*0.45)
		ts := start + int64(i)*stepSec
		bars = append(bars, types.Bar{
			Timestamp: ts,
			TimeStr:   time.Unix(ts, 0).UTC().Format("2006-01-02 15:04"),
			Open:      roundPrice(openP, 4),
			High:      roundPrice(hi, 4),
			Low:       roundPrice(lo, 4),
			Close:     roundPrice(closeP, 4),
			Volume:    math.Round((120000 + math.Abs(ret)*25000000) * (0.7 + 0.6*math.Abs(nextRand()))),
		})
		price = closeP
	}
	return bars
}

func syntheticFallbackQuote(symbol string, mkt types.MarketClass) types.Quote {
	bars := GenerateRealisticOfflineBars(symbol, "1d", 10)
	last := bars[len(bars)-1]
	prev := bars[len(bars)-2].Close
	chg := last.Close - prev
	chgPct := 0.0
	if prev > 0 {
		chgPct = (chg / prev) * 100
	}
	currency := "USD"
	switch mkt {
	case types.MarketCNStock:
		currency = "CNY"
	case types.MarketHKStock:
		currency = "HKD"
	}
	return types.Quote{
		Symbol:      symbol,
		DisplayName: symbol + " (离线仿真)",
		Market:      mkt,
		Source:      "offline_sim",
		DirectChina: mkt == types.MarketCNStock || mkt == types.MarketHKStock,
		Price:       last.Close,
		PrevClose:   prev,
		Open:        last.Open,
		High:        last.High,
		Low:         last.Low,
		Change:      roundPrice(chg, 4),
		ChangePct:   roundPrice(chgPct, 2),
		Volume:      last.Volume,
		UpdatedAt:   time.Now().UTC().Unix(),
		Currency:    currency,
	}
}
