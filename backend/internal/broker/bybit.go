package broker

import (
	"bytes"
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

type bybitInstSpec struct {
	QtyStep   float64
	MinQty    float64
	MaxQty    float64
	TickSize  float64
	FetchedAt time.Time
}

// BybitAdapter implements official Bybit V5 Unified Trading Account REST API
// supporting Spot & USDT Linear Perpetuals across Live and Testnet, HMAC-SHA256 signing,
// automatic server-time sync, instrument precision quantization, and native SL/TP.
type BybitAdapter struct {
	mu         sync.RWMutex
	vault      *vault.Vault
	profile    types.BrokerProfile
	httpClient *http.Client
	timeOffset int64
	timeSynced bool
	baseURL    string
	instCache  map[string]bybitInstSpec
}

func bybitDefaultEndpoint(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "testnet", "futures_testnet":
		return "https://api-testnet.bybit.com"
	default:
		return "https://api.bybit.com"
	}
}

func NewBybitAdapter(v *vault.Vault, prof types.BrokerProfile) *BybitAdapter {
	if prof.ID == "" {
		prof.ID = "bybit"
	}
	if prof.Name == "" {
		prof.Name = "Bybit V5 统一账户 (现货 / USDT永续 / Testnet)"
	}
	prof.Category = "CRYPTO"
	prof.DirectChina = false
	if prof.Mode == "" {
		prof.Mode = "testnet"
	}
	if prof.Endpoint == "" {
		prof.Endpoint = bybitDefaultEndpoint(prof.Mode)
	}
	prof.Capabilities = []string{"Bybit V5 统一账户", "现货/USDT永续", "原生止盈止损", "精度自动对齐", "Testnet 模拟实盘"}
	prof.Connected = false
	b := &BybitAdapter{
		vault:     v,
		profile:   prof,
		baseURL:   strings.TrimRight(prof.Endpoint, "/"),
		instCache: make(map[string]bybitInstSpec),
	}
	b.rebuildClient()
	return b
}

func (b *BybitAdapter) SetConnectedState(ok bool, msg string) {
	b.mu.Lock()
	b.profile.Connected = ok
	if msg != "" {
		b.profile.StatusMessage = msg
	}
	b.mu.Unlock()
}

func (b *BybitAdapter) categoryLocked() string {
	m := strings.ToLower(strings.TrimSpace(b.profile.Mode))
	if m == "futures" || m == "futures_testnet" {
		return "linear"
	}
	return "spot"
}

func (b *BybitAdapter) rebuildClient() {
	tr := &http.Transport{MaxIdleConns: 16, IdleConnTimeout: 60 * time.Second}
	if strings.TrimSpace(b.profile.ProxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(b.profile.ProxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	b.httpClient = &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func (b *BybitAdapter) UpdateProfile(prof types.BrokerProfile) {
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
		b.profile.Endpoint = bybitDefaultEndpoint(b.profile.Mode)
	}
	b.profile.ProxyURL = prof.ProxyURL
	if b.baseURL != b.profile.Endpoint {
		b.baseURL = b.profile.Endpoint
		b.timeSynced = false
		b.instCache = make(map[string]bybitInstSpec)
	}
	b.rebuildClient()
}

func (b *BybitAdapter) ID() string { return "bybit" }

func (b *BybitAdapter) Profile() types.BrokerProfile {
	b.mu.RLock()
	defer b.mu.RUnlock()
	p := b.profile
	p.HasAPIKey = b.vault.Has("broker.bybit.apiKey")
	p.APIKeyMasked = b.vault.Masked("broker.bybit.apiKey")
	p.HasSecret = b.vault.Has("broker.bybit.apiSecret")
	return p
}

// SignBybitV5 computes hex(HMAC-SHA256(timestampMs + apiKey + recvWindow + queryOrBody, secret)).
func SignBybitV5(timestampMs, apiKey, recvWindow, payload, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestampMs + apiKey + recvWindow + payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *BybitAdapter) syncServerTime(ctx context.Context) (int64, error) {
	b.mu.RLock()
	base := b.baseURL
	client := b.httpClient
	b.mu.RUnlock()

	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v5/market/time", nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("bybit /v5/market/time HTTP %d", resp.StatusCode)
	}
	var payload struct {
		RetCode int `json:"retCode"`
		Result  struct {
			TimeSecond string `json:"timeSecond"`
			TimeNano   string `json:"timeNano"`
		} `json:"result"`
		Time int64 `json:"time"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, err
	}
	srvMs := payload.Time
	if srvMs <= 0 && payload.Result.TimeSecond != "" {
		if sec, err := strconv.ParseInt(payload.Result.TimeSecond, 10, 64); err == nil {
			srvMs = sec * 1000
		}
	}
	lat := time.Since(start).Milliseconds()
	if srvMs > 0 {
		b.mu.Lock()
		b.timeOffset = srvMs - time.Now().UnixMilli()
		b.timeSynced = true
		b.mu.Unlock()
	}
	return lat, nil
}

func (b *BybitAdapter) signedRequest(ctx context.Context, method, path string, query url.Values, bodyObj any) ([]byte, error) {
	apiKey := b.vault.Get("broker.bybit.apiKey")
	apiSecret := b.vault.Get("broker.bybit.apiSecret")
	if apiKey == "" || apiSecret == "" {
		return nil, errors.New("请先在接口中心配置 Bybit API Key 与 Secret Key")
	}

	b.mu.RLock()
	synced := b.timeSynced
	b.mu.RUnlock()
	if !synced {
		_, _ = b.syncServerTime(ctx)
	}

	var bodyStr string
	if bodyObj != nil {
		raw, err := json.Marshal(bodyObj)
		if err != nil {
			return nil, err
		}
		bodyStr = string(raw)
	}
	queryStr := ""
	if query != nil {
		queryStr = query.Encode()
	}

	doOnce := func() ([]byte, int, error) {
		b.mu.RLock()
		offset := b.timeOffset
		base := b.baseURL
		client := b.httpClient
		b.mu.RUnlock()

		ts := strconv.FormatInt(time.Now().UnixMilli()+offset, 10)
		recvWin := "5000"
		signPayload := queryStr
		if method == http.MethodPost {
			signPayload = bodyStr
		}
		sig := SignBybitV5(ts, apiKey, recvWin, signPayload, apiSecret)

		fullURL := base + path
		if queryStr != "" {
			fullURL += "?" + queryStr
		}
		var reader io.Reader
		if bodyStr != "" {
			reader = bytes.NewBufferString(bodyStr)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-BAPI-API-KEY", apiKey)
		req.Header.Set("X-BAPI-SIGN", sig)
		req.Header.Set("X-BAPI-SIGN-TYPE", "2")
		req.Header.Set("X-BAPI-TIMESTAMP", ts)
		req.Header.Set("X-BAPI-RECV-WINDOW", recvWin)

		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		return raw, resp.StatusCode, err
	}

	raw, status, err := doOnce()
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(raw), `"retCode":10002`) {
		if _, serr := b.syncServerTime(ctx); serr == nil {
			raw, status, err = doOnce()
			if err != nil {
				return nil, err
			}
		}
	}
	if status >= 400 {
		return nil, fmt.Errorf("bybit HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var env struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
	}
	if json.Unmarshal(raw, &env) == nil && env.RetCode != 0 {
		return nil, fmt.Errorf("bybit err %d: %s", env.RetCode, env.RetMsg)
	}
	return raw, nil
}

func (b *BybitAdapter) fetchInstrumentSpec(ctx context.Context, category, sym string) (bybitInstSpec, error) {
	key := category + ":" + sym
	b.mu.RLock()
	cached, ok := b.instCache[key]
	base := b.baseURL
	client := b.httpClient
	b.mu.RUnlock()
	if ok && time.Since(cached.FetchedAt) < 30*time.Minute {
		return cached, nil
	}
	u := fmt.Sprintf("%s/v5/market/instruments-info?category=%s&symbol=%s", base, url.QueryEscape(category), url.QueryEscape(sym))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return bybitInstSpec{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return bybitInstSpec{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return bybitInstSpec{}, fmt.Errorf("bybit instruments-info HTTP %d", resp.StatusCode)
	}
	var payload struct {
		RetCode int `json:"retCode"`
		Result  struct {
			List []struct {
				LotSizeFilter struct {
					BasePrecision string `json:"basePrecision"`
					QtyStep       string `json:"qtyStep"`
					MinOrderQty   string `json:"minOrderQty"`
					MaxOrderQty   string `json:"maxOrderQty"`
				} `json:"lotSizeFilter"`
				PriceFilter struct {
					TickSize string `json:"tickSize"`
				} `json:"priceFilter"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return bybitInstSpec{}, err
	}
	if payload.RetCode != 0 || len(payload.Result.List) == 0 {
		return bybitInstSpec{}, fmt.Errorf("未在 Bybit 找到交易对 %s", sym)
	}
	item := payload.Result.List[0]
	spec := bybitInstSpec{FetchedAt: time.Now()}
	if item.LotSizeFilter.QtyStep != "" {
		spec.QtyStep, _ = strconv.ParseFloat(item.LotSizeFilter.QtyStep, 64)
	} else {
		spec.QtyStep, _ = strconv.ParseFloat(item.LotSizeFilter.BasePrecision, 64)
	}
	spec.MinQty, _ = strconv.ParseFloat(item.LotSizeFilter.MinOrderQty, 64)
	spec.MaxQty, _ = strconv.ParseFloat(item.LotSizeFilter.MaxOrderQty, 64)
	spec.TickSize, _ = strconv.ParseFloat(item.PriceFilter.TickSize, 64)

	b.mu.Lock()
	b.instCache[key] = spec
	b.mu.Unlock()
	return spec, nil
}

func (b *BybitAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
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
	cat := b.categoryLocked()
	b.mu.RUnlock()
	modeLabel := "现货"
	if cat == "linear" {
		modeLabel = "USDT永续"
	}
	msg := fmt.Sprintf("Bybit V5 (%s · %s) 连通正常，延迟 %dms", modeLabel, base, lat)
	hasKeys := b.vault.Has("broker.bybit.apiKey") && b.vault.Has("broker.bybit.apiSecret")
	if hasKeys {
		acct, aerr := b.GetAccount(ctx)
		if aerr != nil {
			b.mu.Lock()
			b.profile.Connected = false
			b.profile.StatusMessage = "Bybit 鉴权失败: " + aerr.Error()
			b.mu.Unlock()
			return lat, "", aerr
		}
		msg += fmt.Sprintf("，API 密钥验证通过（总资产 %.2f USDT）", acct.Equity)
	}
	b.mu.Lock()
	b.profile.Connected = hasKeys
	b.profile.LatencyMs = lat
	b.profile.LastCheckAt = time.Now().UTC().Unix()
	b.profile.StatusMessage = msg
	b.mu.Unlock()
	return lat, msg, nil
}

func (b *BybitAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
	q := url.Values{}
	q.Set("accountType", "UNIFIED")
	raw, err := b.signedRequest(ctx, http.MethodGet, "/v5/account/wallet-balance", q, nil)
	if err != nil {
		return types.AccountSnapshot{}, err
	}
	var resp struct {
		Result struct {
			List []struct {
				TotalEquity           string `json:"totalEquity"`
				TotalWalletBalance    string `json:"totalWalletBalance"`
				TotalAvailableBalance string `json:"totalAvailableBalance"`
				TotalPerpUPL          string `json:"totalPerpUPL"`
				Coin                  []struct {
					Coin          string `json:"coin"`
					WalletBalance string `json:"walletBalance"`
					UsdValue      string `json:"usdValue"`
				} `json:"coin"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.AccountSnapshot{}, err
	}
	var eq, wallet, avail, upl, nonStableMV float64
	if len(resp.Result.List) > 0 {
		w := resp.Result.List[0]
		eq, _ = strconv.ParseFloat(w.TotalEquity, 64)
		wallet, _ = strconv.ParseFloat(w.TotalWalletBalance, 64)
		avail, _ = strconv.ParseFloat(w.TotalAvailableBalance, 64)
		upl, _ = strconv.ParseFloat(w.TotalPerpUPL, 64)
		for _, c := range w.Coin {
			if c.Coin != "USDT" && c.Coin != "USDC" {
				usd, _ := strconv.ParseFloat(c.UsdValue, 64)
				nonStableMV += usd
			}
		}
	}
	b.mu.RLock()
	profName := b.profile.Name
	profMode := b.profile.Mode
	b.mu.RUnlock()
	return types.AccountSnapshot{
		BrokerID:      "bybit",
		BrokerName:    profName,
		Mode:          profMode,
		Currency:      "USDT",
		InitialEquity: wallet,
		Cash:          avail,
		MarketValue:   nonStableMV,
		Equity:        eq,
		UnrealizedPnL: upl,
		PeakEquity:    math.Max(wallet, eq),
		BuyingPower:   avail,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (b *BybitAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	b.mu.RLock()
	cat := b.categoryLocked()
	b.mu.RUnlock()

	if cat == "linear" {
		q := url.Values{}
		q.Set("category", "linear")
		q.Set("settleCoin", "USDT")
		raw, err := b.signedRequest(ctx, http.MethodGet, "/v5/position/list", q, nil)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Result struct {
				List []struct {
					Symbol        string `json:"symbol"`
					Side          string `json:"side"` // Buy | Sell
					Size          string `json:"size"`
					AvgPrice      string `json:"avgPrice"`
					MarkPrice     string `json:"markPrice"`
					PositionValue string `json:"positionValue"`
					UnrealisedPnl string `json:"unrealisedPnl"`
				} `json:"list"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, err
		}
		var out []types.Position
		for _, p := range resp.Result.List {
			sz, _ := strconv.ParseFloat(p.Size, 64)
			if sz <= 1e-8 {
				continue
			}
			qty := sz
			if strings.EqualFold(p.Side, "Sell") {
				qty = -sz
			}
			avg, _ := strconv.ParseFloat(p.AvgPrice, 64)
			mark, _ := strconv.ParseFloat(p.MarkPrice, 64)
			mv, _ := strconv.ParseFloat(p.PositionValue, 64)
			upl, _ := strconv.ParseFloat(p.UnrealisedPnl, 64)
			out = append(out, types.Position{
				BrokerID:      "bybit",
				Symbol:        strings.ToUpper(p.Symbol),
				DisplayName:   strings.ToUpper(p.Symbol) + " 永续",
				Market:        types.MarketCrypto,
				Quantity:      qty,
				AvailableQty:  sz,
				AvgCost:       avg,
				CurrentPrice:  mark,
				MarketValue:   mv,
				UnrealizedPnL: upl,
			})
		}
		return out, nil
	}

	// Spot holdings via UNIFIED wallet balance coins
	q := url.Values{}
	q.Set("accountType", "UNIFIED")
	raw, err := b.signedRequest(ctx, http.MethodGet, "/v5/account/wallet-balance", q, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			List []struct {
				Coin []struct {
					Coin          string `json:"coin"`
					WalletBalance string `json:"walletBalance"`
					AvailableToW  string `json:"availableToWithdraw"`
					UsdValue      string `json:"usdValue"`
				} `json:"coin"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	var out []types.Position
	if len(resp.Result.List) > 0 {
		for _, c := range resp.Result.List[0].Coin {
			ccy := strings.ToUpper(c.Coin)
			if ccy == "" || ccy == "USDT" || ccy == "USDC" {
				continue
			}
			qty, _ := strconv.ParseFloat(c.WalletBalance, 64)
			if qty <= 1e-8 {
				continue
			}
			usd, _ := strconv.ParseFloat(c.UsdValue, 64)
			if usd > 0 && usd < 0.01 {
				continue
			}
			avail, _ := strconv.ParseFloat(c.AvailableToW, 64)
			if avail == 0 {
				avail = qty
			}
			curPx := 0.0
			if usd > 0 {
				curPx = usd / qty
			}
			out = append(out, types.Position{
				BrokerID:     "bybit",
				Symbol:       ccy + "USDT",
				DisplayName:  ccy + "/USDT",
				Market:       types.MarketCrypto,
				Quantity:     qty,
				AvailableQty: avail,
				CurrentPrice: curPx,
				MarketValue:  usd,
			})
		}
	}
	return out, nil
}

func (b *BybitAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, _ float64) (types.Order, error) {
	b.mu.RLock()
	cat := b.categoryLocked()
	b.mu.RUnlock()

	sym := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(req.Symbol, "/", ""), "-", ""))
	qty := req.Quantity
	qtyStr := strconv.FormatFloat(qty, 'f', -1, 64)
	px := req.Price
	pxStr := ""

	var tickSize float64
	if spec, serr := b.fetchInstrumentSpec(ctx, cat, sym); serr == nil {
		tickSize = spec.TickSize
		var qerr error
		qty, qtyStr, qerr = formatBrokerQty(sym, req.Quantity, spec.QtyStep, spec.MinQty, spec.MaxQty)
		if qerr != nil {
			return types.Order{}, qerr
		}
		if req.Type == types.OrderLimit && req.Price > 0 {
			px, pxStr = quantizeStep(req.Price, spec.TickSize, true)
		}
	} else if req.Type == types.OrderLimit && req.Price > 0 {
		pxStr = strconv.FormatFloat(req.Price, 'f', -1, 64)
	}

	now := time.Now().UTC().Unix()
	if req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("BYB-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "bybit",
			Symbol:        sym,
			Market:        types.MarketCrypto,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      qty,
			Price:         px,
			Status:        types.OrderSubmitted,
			Reason:        fmt.Sprintf("Bybit V5 (%s) Dry-Run 精度与风控校验通过", cat),
			CreatedAt:     now,
			UpdatedAt:     now,
		}, nil
	}

	side := "Buy"
	if req.Side == types.SideSell {
		side = "Sell"
	}
	body := map[string]any{
		"category":  cat,
		"symbol":    sym,
		"side":      side,
		"orderType": "Market",
		"qty":       qtyStr,
	}
	if req.Type == types.OrderLimit && px > 0 {
		body["orderType"] = "Limit"
		body["price"] = pxStr
		body["timeInForce"] = "GTC"
	} else if cat == "spot" {
		// Force baseCoin quantity semantics for Bybit V5 spot market buy
		body["marketUnit"] = "baseCoin"
	}
	if cat == "linear" && req.ReduceOnly {
		body["reduceOnly"] = true
	}
	if req.StopLoss > 0 {
		slStr := strconv.FormatFloat(req.StopLoss, 'f', -1, 64)
		if tickSize > 0 {
			_, slStr = quantizeStep(req.StopLoss, tickSize, true)
		}
		body["stopLoss"] = slStr
	}
	if req.TakeProfit > 0 {
		tpStr := strconv.FormatFloat(req.TakeProfit, 'f', -1, 64)
		if tickSize > 0 {
			_, tpStr = quantizeStep(req.TakeProfit, tickSize, true)
		}
		body["takeProfit"] = tpStr
	}
	if req.ClientOrderID != "" {
		cid := req.ClientOrderID
		if len(cid) > 36 {
			cid = cid[:36]
		}
		body["orderLinkId"] = cid
	}

	raw, err := b.signedRequest(ctx, http.MethodPost, "/v5/order/create", nil, body)
	if err != nil {
		return types.Order{}, err
	}
	var resp struct {
		Result struct {
			OrderID     string `json:"orderId"`
			OrderLinkID string `json:"orderLinkId"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.Order{}, err
	}
	return types.Order{
		ID:            resp.Result.OrderID,
		ClientOrderID: resp.Result.OrderLinkID,
		BrokerID:      "bybit",
		Symbol:        sym,
		Market:        types.MarketCrypto,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      qty,
		Price:         px,
		StopLoss:      req.StopLoss,
		TakeProfit:    req.TakeProfit,
		Status:        types.OrderSubmitted,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func (b *BybitAdapter) CancelOrder(ctx context.Context, symbol, orderID string) error {
	b.mu.RLock()
	cat := b.categoryLocked()
	b.mu.RUnlock()
	sym := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(symbol, "/", ""), "-", ""))
	_, err := b.signedRequest(ctx, http.MethodPost, "/v5/order/cancel", nil, map[string]string{
		"category": cat,
		"symbol":   sym,
		"orderId":  orderID,
	})
	return err
}
