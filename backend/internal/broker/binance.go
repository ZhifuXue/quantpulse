package broker

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

type binanceSymbolFilter struct {
	StepSize    float64
	MinQty      float64
	MaxQty      float64
	TickSize    float64
	MinNotional float64
	FetchedAt   time.Time
}

var binanceSpotMirrors = []string{
	"https://api.binance.com",
	"https://api1.binance.com",
	"https://api2.binance.com",
	"https://api3.binance.com",
	"https://api-gcp.binance.com",
}

// BinanceAdapter implements full Binance Spot (REST v3) & USDT-M Perpetual Futures (FAPI v1/v2) with:
// - Official HMAC-SHA256 signing
// - Automatic server-time offset compensation & -1021 transparent auto-retry
// - Live exchangeInfo LOT_SIZE / PRICE_FILTER / MIN_NOTIONAL quantization cache
// - Multi-mirror spot failover (api..api3/api-gcp) & proxy isolation
// - Full spot portfolio mark-to-market equity valuation via /api/v3/ticker/price
type BinanceAdapter struct {
	mu           sync.RWMutex
	vault        *vault.Vault
	profile      types.BrokerProfile
	httpClient   *http.Client
	timeOffset   int64 // serverTimeMs - localTimeMs
	timeSynced   bool
	baseURL      string
	filterCache  map[string]binanceSymbolFilter
}

func binanceDefaultEndpoint(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "testnet":
		return "https://testnet.binance.vision"
	case "futures":
		return "https://fapi.binance.com"
	case "futures_testnet":
		return "https://testnet.binancefuture.com"
	default:
		return "https://api.binance.com"
	}
}

func NewBinanceAdapter(v *vault.Vault, prof types.BrokerProfile) *BinanceAdapter {
	if prof.ID == "" {
		prof.ID = "binance"
	}
	if prof.Name == "" {
		prof.Name = "币安 Binance (现货 / U本位合约 / Testnet)"
	}
	prof.Category = "CRYPTO"
	prof.DirectChina = false
	if prof.Mode == "" {
		prof.Mode = "testnet"
	}
	if prof.Endpoint == "" {
		prof.Endpoint = binanceDefaultEndpoint(prof.Mode)
	}
	prof.Capabilities = []string{"Spot 现货", "USDT永续合约", "精度自动对齐", "多节点容灾", "时间校偏重发", "Testnet 模拟实盘"}
	prof.Connected = false
	b := &BinanceAdapter{
		vault:       v,
		profile:     prof,
		baseURL:     strings.TrimRight(prof.Endpoint, "/"),
		filterCache: make(map[string]binanceSymbolFilter),
	}
	b.rebuildHTTPClient()
	return b
}

func (b *BinanceAdapter) SetConnectedState(ok bool, msg string) {
	b.mu.Lock()
	b.profile.Connected = ok
	if msg != "" {
		b.profile.StatusMessage = msg
	}
	b.mu.Unlock()
}

func (b *BinanceAdapter) isFuturesLocked() bool {
	m := strings.ToLower(strings.TrimSpace(b.profile.Mode))
	return m == "futures" || m == "futures_testnet" ||
		strings.Contains(b.baseURL, "fapi.") || strings.Contains(b.baseURL, "binancefuture")
}

func (b *BinanceAdapter) rebuildHTTPClient() {
	tr := &http.Transport{
		MaxIdleConns:    16,
		IdleConnTimeout: 60 * time.Second,
	}
	if strings.TrimSpace(b.profile.ProxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(b.profile.ProxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	b.httpClient = &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func (b *BinanceAdapter) UpdateProfile(prof types.BrokerProfile) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.profile.Enabled = prof.Enabled
	if prof.Mode != "" {
		b.profile.Mode = prof.Mode
	}
	if prof.AccountID != "" {
		b.profile.AccountID = prof.AccountID
	}
	if len(prof.Meta) > 0 {
		if b.profile.Meta == nil {
			b.profile.Meta = make(map[string]string, len(prof.Meta))
		}
		for k, v := range prof.Meta {
			b.profile.Meta[k] = v
		}
	}
	if prof.Endpoint != "" {
		b.profile.Endpoint = strings.TrimRight(prof.Endpoint, "/")
	} else {
		b.profile.Endpoint = binanceDefaultEndpoint(b.profile.Mode)
	}
	b.profile.ProxyURL = prof.ProxyURL
	if b.baseURL != b.profile.Endpoint {
		b.baseURL = b.profile.Endpoint
		b.timeSynced = false
		b.filterCache = make(map[string]binanceSymbolFilter)
	}
	b.rebuildHTTPClient()
}

func (b *BinanceAdapter) ID() string { return "binance" }

func (b *BinanceAdapter) Profile() types.BrokerProfile {
	b.mu.RLock()
	defer b.mu.RUnlock()
	p := b.profile
	p.HasAPIKey = b.vault.Has("broker.binance.apiKey")
	p.APIKeyMasked = b.vault.Masked("broker.binance.apiKey")
	p.HasSecret = b.vault.Has("broker.binance.apiSecret")
	if len(b.profile.Meta) > 0 {
		cp := make(map[string]string, len(b.profile.Meta))
		for k, v := range b.profile.Meta {
			cp[k] = v
		}
		p.Meta = cp
	}
	return p
}

// SignBinanceQuery computes the official Binance HMAC-SHA256 hex digest.
func SignBinanceQuery(query, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(query))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *BinanceAdapter) candidateBases() []string {
	b.mu.RLock()
	base := b.baseURL
	fut := b.isFuturesLocked()
	b.mu.RUnlock()
	if !fut && (base == "https://api.binance.com" || base == "https://api1.binance.com") {
		return binanceSpotMirrors
	}
	return []string{base}
}

func (b *BinanceAdapter) syncServerTime(ctx context.Context) (int64, error) {
	b.mu.RLock()
	fut := b.isFuturesLocked()
	client := b.httpClient
	b.mu.RUnlock()

	timePath := "/api/v3/time"
	if fut {
		timePath = "/fapi/v1/time"
	}

	var lastErr error
	for _, cand := range b.candidateBases() {
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cand+timePath, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		var payload struct {
			ServerTime int64 `json:"serverTime"`
		}
		status := resp.StatusCode
		decErr := json.NewDecoder(resp.Body).Decode(&payload)
		resp.Body.Close()
		if status != http.StatusOK || decErr != nil || payload.ServerTime <= 0 {
			lastErr = fmt.Errorf("binance %s HTTP %d", timePath, status)
			continue
		}
		lat := time.Since(start).Milliseconds()
		b.mu.Lock()
		b.timeOffset = payload.ServerTime - time.Now().UnixMilli()
		b.timeSynced = true
		b.baseURL = cand
		b.mu.Unlock()
		return lat, nil
	}
	return 0, lastErr
}

func (b *BinanceAdapter) signedRequest(ctx context.Context, method, path string, params url.Values) ([]byte, error) {
	apiKey := b.vault.Get("broker.binance.apiKey")
	apiSecret := b.vault.Get("broker.binance.apiSecret")
	if apiKey == "" || apiSecret == "" {
		return nil, errors.New("请先在接口中心配置币安 API Key 与 Secret Key")
	}

	b.mu.RLock()
	synced := b.timeSynced
	b.mu.RUnlock()
	if !synced {
		_, _ = b.syncServerTime(ctx)
	}

	doOnce := func() ([]byte, int, error) {
		p := url.Values{}
		for k, vs := range params {
			cp := make([]string, len(vs))
			copy(cp, vs)
			p[k] = cp
		}
		b.mu.RLock()
		offset := b.timeOffset
		base := b.baseURL
		client := b.httpClient
		b.mu.RUnlock()

		p.Set("recvWindow", "5000")
		p.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli()+offset, 10))
		rawQuery := p.Encode()
		sig := SignBinanceQuery(rawQuery, apiSecret)
		fullURL := fmt.Sprintf("%s%s?%s&signature=%s", base, path, rawQuery, sig)

		req, err := http.NewRequestWithContext(ctx, method, fullURL, nil)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("X-MBX-APIKEY", apiKey)
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return body, resp.StatusCode, nil
	}

	body, status, err := doOnce()
	if err != nil {
		return nil, err
	}
	// Transparent -1021 timestamp drift recovery: re-sync clock and retry once
	if status >= 400 && strings.Contains(string(body), "-1021") {
		if _, serr := b.syncServerTime(ctx); serr == nil {
			body, status, err = doOnce()
			if err != nil {
				return nil, err
			}
		}
	}
	if status >= 400 {
		return nil, fmt.Errorf("binance API %d: %s", status, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func (b *BinanceAdapter) fetchSymbolFilter(ctx context.Context, sym string) (binanceSymbolFilter, error) {
	b.mu.RLock()
	cached, ok := b.filterCache[sym]
	fut := b.isFuturesLocked()
	base := b.baseURL
	client := b.httpClient
	b.mu.RUnlock()
	if ok && time.Since(cached.FetchedAt) < 30*time.Minute {
		return cached, nil
	}

	endpoint := base + "/api/v3/exchangeInfo?symbol=" + url.QueryEscape(sym)
	if fut {
		endpoint = base + "/fapi/v1/exchangeInfo"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return binanceSymbolFilter{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return binanceSymbolFilter{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return binanceSymbolFilter{}, fmt.Errorf("exchangeInfo HTTP %d", resp.StatusCode)
	}
	var info struct {
		Symbols []struct {
			Symbol  string `json:"symbol"`
			Filters []struct {
				FilterType  string `json:"filterType"`
				StepSize    string `json:"stepSize"`
				MinQty      string `json:"minQty"`
				MaxQty      string `json:"maxQty"`
				TickSize    string `json:"tickSize"`
				MinNotional string `json:"minNotional"`
				Notional    string `json:"notional"`
			} `json:"filters"`
		} `json:"symbols"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return binanceSymbolFilter{}, err
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range info.Symbols {
		f := binanceSymbolFilter{FetchedAt: now}
		for _, flt := range s.Filters {
			switch flt.FilterType {
			case "LOT_SIZE":
				f.StepSize, _ = strconv.ParseFloat(flt.StepSize, 64)
				f.MinQty, _ = strconv.ParseFloat(flt.MinQty, 64)
				f.MaxQty, _ = strconv.ParseFloat(flt.MaxQty, 64)
			case "PRICE_FILTER":
				f.TickSize, _ = strconv.ParseFloat(flt.TickSize, 64)
			case "MIN_NOTIONAL", "NOTIONAL":
				if v, _ := strconv.ParseFloat(flt.MinNotional, 64); v > 0 {
					f.MinNotional = v
				} else if v, _ := strconv.ParseFloat(flt.Notional, 64); v > 0 {
					f.MinNotional = v
				}
			}
		}
		b.filterCache[strings.ToUpper(s.Symbol)] = f
	}
	if found, exists := b.filterCache[sym]; exists {
		return found, nil
	}
	return binanceSymbolFilter{}, fmt.Errorf("未在币安找到交易对 %s", sym)
}

func (b *BinanceAdapter) fetchSpotPriceMap(ctx context.Context) map[string]float64 {
	b.mu.RLock()
	base := b.baseURL
	client := b.httpClient
	b.mu.RUnlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v3/ticker/price", nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var ticks []struct {
		Symbol string `json:"symbol"`
		Price  string `json:"price"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ticks); err != nil {
		return nil
	}
	out := make(map[string]float64, len(ticks))
	for _, t := range ticks {
		if px, err := strconv.ParseFloat(t.Price, 64); err == nil && px > 0 {
			out[strings.ToUpper(t.Symbol)] = px
		}
	}
	return out
}

func (b *BinanceAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
	lat, err := b.syncServerTime(ctx)
	if err != nil {
		b.mu.Lock()
		b.profile.Connected = false
		b.profile.StatusMessage = "连接失败: " + err.Error()
		b.mu.Unlock()
		return 0, "", err
	}
	b.mu.RLock()
	base := b.baseURL
	fut := b.isFuturesLocked()
	b.mu.RUnlock()
	modeCN := "现货"
	if fut {
		modeCN = "USDT永续合约"
	}
	msg := fmt.Sprintf("币安%s节点 (%s) 连通正常，延迟 %dms", modeCN, base, lat)
	hasKeys := b.vault.Has("broker.binance.apiKey") && b.vault.Has("broker.binance.apiSecret")
	if hasKeys {
		acct, aerr := b.GetAccount(ctx)
		if aerr != nil {
			b.mu.Lock()
			b.profile.Connected = false
			b.profile.StatusMessage = "鉴权失败: " + aerr.Error()
			b.mu.Unlock()
			return lat, "", aerr
		}
		msg += fmt.Sprintf("，API 密钥验证通过（总资产 %.2f USDT）", acct.Equity)
	} else {
		msg += "（行情连通正常；填入 API Key 后可实盘交易）"
	}
	b.mu.Lock()
	b.profile.Connected = hasKeys
	b.profile.LatencyMs = lat
	b.profile.LastCheckAt = time.Now().UTC().Unix()
	b.profile.StatusMessage = msg
	b.mu.Unlock()
	return lat, msg, nil
}

func (b *BinanceAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
	b.mu.RLock()
	fut := b.isFuturesLocked()
	profName := b.profile.Name
	profMode := b.profile.Mode
	b.mu.RUnlock()

	if fut {
		raw, err := b.signedRequest(ctx, http.MethodGet, "/fapi/v2/account", nil)
		if err != nil {
			return types.AccountSnapshot{}, err
		}
		var resp struct {
			TotalWalletBalance    string `json:"totalWalletBalance"`
			TotalUnrealizedProfit string `json:"totalUnrealizedProfit"`
			TotalMarginBalance    string `json:"totalMarginBalance"`
			AvailableBalance      string `json:"availableBalance"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return types.AccountSnapshot{}, err
		}
		wallet, _ := strconv.ParseFloat(resp.TotalWalletBalance, 64)
		upl, _ := strconv.ParseFloat(resp.TotalUnrealizedProfit, 64)
		eq, _ := strconv.ParseFloat(resp.TotalMarginBalance, 64)
		avail, _ := strconv.ParseFloat(resp.AvailableBalance, 64)
		if eq == 0 && wallet > 0 {
			eq = wallet + upl
		}
		return types.AccountSnapshot{
			BrokerID:      "binance",
			BrokerName:    profName,
			Mode:          profMode,
			Currency:      "USDT",
			InitialEquity: wallet,
			Cash:          avail,
			Equity:        eq,
			UnrealizedPnL: upl,
			PeakEquity:    math.Max(wallet, eq),
			BuyingPower:   avail,
			UpdatedAt:     time.Now().UTC().Unix(),
		}, nil
	}

	raw, err := b.signedRequest(ctx, http.MethodGet, "/api/v3/account", nil)
	if err != nil {
		return types.AccountSnapshot{}, err
	}
	var resp struct {
		CanTrade bool `json:"canTrade"`
		Balances []struct {
			Asset  string `json:"asset"`
			Free   string `json:"free"`
			Locked string `json:"locked"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.AccountSnapshot{}, err
	}
	var usdtFree, usdtTotal, nonStableMV float64
	type coinHold struct {
		asset string
		total float64
	}
	var coins []coinHold
	for _, bal := range resp.Balances {
		f, _ := strconv.ParseFloat(bal.Free, 64)
		l, _ := strconv.ParseFloat(bal.Locked, 64)
		tot := f + l
		if tot <= 1e-8 {
			continue
		}
		if bal.Asset == "USDT" || bal.Asset == "USDC" || bal.Asset == "FDUSD" {
			usdtFree += f
			usdtTotal += tot
		} else {
			coins = append(coins, coinHold{asset: bal.Asset, total: tot})
		}
	}
	if len(coins) > 0 {
		pxMap := b.fetchSpotPriceMap(ctx)
		for _, c := range coins {
			if px := pxMap[c.asset+"USDT"]; px > 0 {
				nonStableMV += c.total * px
			}
		}
	}
	totalEq := usdtTotal + nonStableMV
	return types.AccountSnapshot{
		BrokerID:      "binance",
		BrokerName:    profName,
		Mode:          profMode,
		Currency:      "USDT",
		InitialEquity: totalEq,
		Cash:          usdtFree,
		MarketValue:   nonStableMV,
		Equity:        totalEq,
		PeakEquity:    totalEq,
		BuyingPower:   usdtFree,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (b *BinanceAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	b.mu.RLock()
	fut := b.isFuturesLocked()
	b.mu.RUnlock()

	if fut {
		raw, err := b.signedRequest(ctx, http.MethodGet, "/fapi/v2/positionRisk", nil)
		if err != nil {
			return nil, err
		}
		var rows []struct {
			Symbol           string `json:"symbol"`
			PositionAmt      string `json:"positionAmt"`
			EntryPrice       string `json:"entryPrice"`
			MarkPrice        string `json:"markPrice"`
			UnRealizedProfit string `json:"unRealizedProfit"`
		}
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
		var out []types.Position
		for _, r := range rows {
			qty, _ := strconv.ParseFloat(r.PositionAmt, 64)
			if math.Abs(qty) <= 1e-8 {
				continue
			}
			avg, _ := strconv.ParseFloat(r.EntryPrice, 64)
			mark, _ := strconv.ParseFloat(r.MarkPrice, 64)
			upl, _ := strconv.ParseFloat(r.UnRealizedProfit, 64)
			mv := math.Abs(qty) * mark
			upct := 0.0
			if avg > 0 && math.Abs(qty) > 0 {
				upct = upl / (avg * math.Abs(qty)) * 100
			}
			out = append(out, types.Position{
				BrokerID:      "binance",
				Symbol:        strings.ToUpper(r.Symbol),
				DisplayName:   strings.ToUpper(r.Symbol) + " 永续",
				Market:        types.MarketCrypto,
				Quantity:      qty,
				AvailableQty:  math.Abs(qty),
				AvgCost:       avg,
				CurrentPrice:  mark,
				MarketValue:   mv,
				UnrealizedPnL: upl,
				UnrealizedPct: upct,
			})
		}
		return out, nil
	}

	raw, err := b.signedRequest(ctx, http.MethodGet, "/api/v3/account", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Balances []struct {
			Asset  string `json:"asset"`
			Free   string `json:"free"`
			Locked string `json:"locked"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	pxMap := b.fetchSpotPriceMap(ctx)
	var out []types.Position
	for _, bal := range resp.Balances {
		if bal.Asset == "USDT" || bal.Asset == "USDC" || bal.Asset == "FDUSD" {
			continue
		}
		f, _ := strconv.ParseFloat(bal.Free, 64)
		l, _ := strconv.ParseFloat(bal.Locked, 64)
		tot := f + l
		if tot > 1e-8 {
			sym := bal.Asset + "USDT"
			curPx := pxMap[sym]
			mv := tot * curPx
			if curPx > 0 && mv < 0.01 {
				continue // skip sub-cent dust balances
			}
			out = append(out, types.Position{
				BrokerID:     "binance",
				Symbol:       sym,
				DisplayName:  bal.Asset + "/USDT",
				Market:       types.MarketCrypto,
				Quantity:     tot,
				AvailableQty: f,
				CurrentPrice: curPx,
				MarketValue:  mv,
			})
		}
	}
	return out, nil
}

func (b *BinanceAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, refPrice float64) (types.Order, error) {
	b.mu.RLock()
	fut := b.isFuturesLocked()
	b.mu.RUnlock()

	sym := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(req.Symbol, "/", ""), "-", ""))
	qty := req.Quantity
	qtyStr := strconv.FormatFloat(qty, 'f', -1, 64)
	px := req.Price
	pxStr := ""

	// Align quantity & limit price strictly to Binance LOT_SIZE / PRICE_FILTER / MIN_NOTIONAL
	if flt, ferr := b.fetchSymbolFilter(ctx, sym); ferr == nil {
		var qerr error
		qty, qtyStr, qerr = formatBrokerQty(sym, req.Quantity, flt.StepSize, flt.MinQty, flt.MaxQty)
		if qerr != nil {
			return types.Order{}, qerr
		}
		if req.Type == types.OrderLimit && req.Price > 0 {
			px, pxStr = quantizeStep(req.Price, flt.TickSize, true)
		}
		checkPx := px
		if checkPx <= 0 {
			checkPx = refPrice
		}
		if flt.MinNotional > 0 && checkPx > 0 && !req.ReduceOnly && qty*checkPx+1e-9 < flt.MinNotional {
			return types.Order{}, fmt.Errorf("币安 %s 委托金额 %.2f USDT 低于最小下单额 %.2f USDT", sym, qty*checkPx, flt.MinNotional)
		}
	} else if req.Type == types.OrderLimit && req.Price > 0 {
		pxStr = strconv.FormatFloat(req.Price, 'f', -1, 64)
	}

	params := url.Values{}
	params.Set("symbol", sym)
	params.Set("side", string(req.Side))
	params.Set("quantity", qtyStr)
	if req.ClientOrderID != "" {
		params.Set("newClientOrderId", req.ClientOrderID)
	}
	if req.Type == types.OrderLimit && px > 0 {
		params.Set("type", "LIMIT")
		params.Set("timeInForce", "GTC")
		params.Set("price", pxStr)
	} else {
		params.Set("type", "MARKET")
	}
	if fut && req.ReduceOnly {
		params.Set("reduceOnly", "true")
	}

	now := time.Now().UTC().Unix()
	if fut && req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("BN-FUT-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "binance",
			Symbol:        sym,
			Market:        types.MarketCrypto,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      qty,
			Price:         px,
			Status:        types.OrderSubmitted,
			Reason:        "币安 U 本位永续 Dry-Run 精度与风控校验通过",
			CreatedAt:     now,
			UpdatedAt:     now,
		}, nil
	}

	path := "/api/v3/order"
	if fut {
		path = "/fapi/v1/order"
	} else if req.DryRun {
		path = "/api/v3/order/test"
	}
	raw, err := b.signedRequest(ctx, http.MethodPost, path, params)
	if err != nil {
		return types.Order{}, err
	}
	if req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("BN-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "binance",
			Symbol:        sym,
			Market:        types.MarketCrypto,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      qty,
			Price:         px,
			Status:        types.OrderSubmitted,
			Reason:        "币安 /order/test Dry-Run 校验通过",
			CreatedAt:     now,
			UpdatedAt:     now,
		}, nil
	}
	var resp struct {
		OrderID             int64  `json:"orderId"`
		ClientOrderID       string `json:"clientOrderId"`
		Status              string `json:"status"`
		ExecutedQty         string `json:"executedQty"`
		CummulativeQuoteQty string `json:"cummulativeQuoteQty"`
		CumQuote            string `json:"cumQuote"`
		AvgPrice            string `json:"avgPrice"`
		Price               string `json:"price"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.Order{}, err
	}
	execQty, _ := strconv.ParseFloat(resp.ExecutedQty, 64)
	cumQuote, _ := strconv.ParseFloat(resp.CummulativeQuoteQty, 64)
	if cumQuote == 0 {
		cumQuote, _ = strconv.ParseFloat(resp.CumQuote, 64)
	}
	avgPx, _ := strconv.ParseFloat(resp.AvgPrice, 64)
	if avgPx == 0 {
		avgPx, _ = strconv.ParseFloat(resp.Price, 64)
	}
	if execQty > 0 && cumQuote > 0 {
		avgPx = cumQuote / execQty
	}
	status := types.OrderSubmitted
	switch resp.Status {
	case "FILLED":
		status = types.OrderFilled
	case "PARTIALLY_FILLED":
		status = types.OrderPartial
	case "CANCELED":
		status = types.OrderCanceled
	case "REJECTED":
		status = types.OrderRejected
	}
	return types.Order{
		ID:            strconv.FormatInt(resp.OrderID, 10),
		ClientOrderID: resp.ClientOrderID,
		BrokerID:      "binance",
		Symbol:        sym,
		Market:        types.MarketCrypto,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      qty,
		FilledQty:     execQty,
		Price:         px,
		AvgFillPrice:  avgPx,
		Status:        status,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func (b *BinanceAdapter) CancelOrder(ctx context.Context, symbol, orderID string) error {
	b.mu.RLock()
	fut := b.isFuturesLocked()
	b.mu.RUnlock()
	sym := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(symbol, "/", ""), "-", ""))
	params := url.Values{}
	params.Set("symbol", sym)
	params.Set("orderId", orderID)
	path := "/api/v3/order"
	if fut {
		path = "/fapi/v1/order"
	}
	_, err := b.signedRequest(ctx, http.MethodDelete, path, params)
	return err
}
