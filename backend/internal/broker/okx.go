package broker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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

type okxInstSpec struct {
	LotSz     float64
	TickSz    float64
	MinSz     float64
	CtVal     float64 // contract face value for SWAP (e.g. 0.01 BTC)
	FetchedAt time.Time
}

// OKXAdapter implements official OKX V5 REST API with HMAC-SHA256 Base64 signature,
// Passphrase auth, Spot + USDT-SWAP Perpetuals, Demo/Live (`x-simulated-trading: 1`),
// `tgtCcy: "base_ccy"` spot market-buy alignment, instrument precision quantization,
// combined Spot+SWAP position reporting, and native `attachAlgoOrds` stop-loss/take-profit.
type OKXAdapter struct {
	mu         sync.RWMutex
	vault      *vault.Vault
	profile    types.BrokerProfile
	httpClient *http.Client
	baseURL    string
	instCache  map[string]okxInstSpec
}

func NewOKXAdapter(v *vault.Vault, prof types.BrokerProfile) *OKXAdapter {
	if prof.ID == "" {
		prof.ID = "okx"
	}
	if prof.Name == "" {
		prof.Name = "欧易 OKX (V5 现货 / 永续 / 模拟盘)"
	}
	prof.Category = "CRYPTO"
	prof.DirectChina = false
	if prof.Mode == "" {
		prof.Mode = "testnet"
	}
	if prof.Endpoint == "" {
		prof.Endpoint = "https://www.okx.com"
	}
	prof.Capabilities = []string{"OKX V5 统一账户", "现货/USDT永续", "原生止盈止损", "精度自动对齐", "Demo模拟盘"}
	prof.Connected = false
	o := &OKXAdapter{
		vault:     v,
		profile:   prof,
		baseURL:   strings.TrimRight(prof.Endpoint, "/"),
		instCache: make(map[string]okxInstSpec),
	}
	o.rebuildClient()
	return o
}

func (o *OKXAdapter) SetConnectedState(ok bool, msg string) {
	o.mu.Lock()
	o.profile.Connected = ok
	if msg != "" {
		o.profile.StatusMessage = msg
	}
	o.mu.Unlock()
}

func (o *OKXAdapter) isFuturesLocked() bool {
	m := strings.ToLower(strings.TrimSpace(o.profile.Mode))
	return m == "futures" || m == "futures_testnet"
}

func (o *OKXAdapter) isDemoLocked() bool {
	m := strings.ToLower(strings.TrimSpace(o.profile.Mode))
	return m == "testnet" || m == "futures_testnet"
}

func (o *OKXAdapter) rebuildClient() {
	tr := &http.Transport{MaxIdleConns: 16, IdleConnTimeout: 60 * time.Second}
	if strings.TrimSpace(o.profile.ProxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(o.profile.ProxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	o.httpClient = &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func (o *OKXAdapter) UpdateProfile(prof types.BrokerProfile) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.profile.Enabled = prof.Enabled
	if prof.Mode != "" {
		o.profile.Mode = prof.Mode
	}
	if prof.AccountID != "" {
		o.profile.AccountID = prof.AccountID
	}
	if len(prof.Meta) > 0 {
		if o.profile.Meta == nil {
			o.profile.Meta = make(map[string]string, len(prof.Meta))
		}
		for k, v := range prof.Meta {
			o.profile.Meta[k] = v
		}
	}
	if prof.Endpoint != "" {
		o.profile.Endpoint = strings.TrimRight(prof.Endpoint, "/")
		o.baseURL = o.profile.Endpoint
	}
	o.profile.ProxyURL = prof.ProxyURL
	o.rebuildClient()
}

func (o *OKXAdapter) ID() string { return "okx" }

func (o *OKXAdapter) Profile() types.BrokerProfile {
	o.mu.RLock()
	defer o.mu.RUnlock()
	p := o.profile
	p.HasAPIKey = o.vault.Has("broker.okx.apiKey")
	p.APIKeyMasked = o.vault.Masked("broker.okx.apiKey")
	p.HasSecret = o.vault.Has("broker.okx.apiSecret")
	p.HasPassphrase = o.vault.Has("broker.okx.passphrase")
	if len(o.profile.Meta) > 0 {
		cp := make(map[string]string, len(o.profile.Meta))
		for k, v := range o.profile.Meta {
			cp[k] = v
		}
		p.Meta = cp
	}
	return p
}

// SignOKX computes Base64(HMAC-SHA256(timestamp + method + requestPath + body, secret)).
func SignOKX(timestamp, method, reqPath, body, secret string) string {
	prehash := timestamp + strings.ToUpper(method) + reqPath + body
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(prehash))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func formatOKXInstID(symbol string, isSwap bool) string {
	s := strings.ToUpper(strings.TrimSpace(symbol))
	s = strings.ReplaceAll(s, "/", "-")
	if isSwap {
		if strings.HasSuffix(s, "-SWAP") {
			return s
		}
		if !strings.Contains(s, "-") && strings.HasSuffix(s, "USDT") {
			return strings.TrimSuffix(s, "USDT") + "-USDT-SWAP"
		}
		return s + "-SWAP"
	}
	s = strings.TrimSuffix(s, "-SWAP")
	if !strings.Contains(s, "-") && strings.HasSuffix(s, "USDT") {
		return strings.TrimSuffix(s, "USDT") + "-USDT"
	}
	return s
}

func (o *OKXAdapter) signedRequest(ctx context.Context, method, reqPath string, payload any) ([]byte, error) {
	key := o.vault.Get("broker.okx.apiKey")
	sec := o.vault.Get("broker.okx.apiSecret")
	pass := o.vault.Get("broker.okx.passphrase")
	if key == "" || sec == "" || pass == "" {
		return nil, errors.New("请先配置 OKX API Key、Secret 与 Passphrase")
	}
	var bodyStr string
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyStr = string(b)
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	sig := SignOKX(ts, method, reqPath, bodyStr, sec)

	o.mu.RLock()
	base := o.baseURL
	client := o.httpClient
	isDemo := o.isDemoLocked()
	o.mu.RUnlock()

	var reader io.Reader
	if bodyStr != "" {
		reader = bytes.NewBufferString(bodyStr)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+reqPath, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("OK-ACCESS-KEY", key)
	req.Header.Set("OK-ACCESS-SIGN", sig)
	req.Header.Set("OK-ACCESS-TIMESTAMP", ts)
	req.Header.Set("OK-ACCESS-PASSPHRASE", pass)
	if isDemo {
		req.Header.Set("x-simulated-trading", "1")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("okx HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (o *OKXAdapter) fetchInstrumentSpec(ctx context.Context, instID string, isSwap bool) (okxInstSpec, error) {
	o.mu.RLock()
	cached, ok := o.instCache[instID]
	base := o.baseURL
	client := o.httpClient
	o.mu.RUnlock()
	if ok && time.Since(cached.FetchedAt) < 30*time.Minute {
		return cached, nil
	}
	instType := "SPOT"
	if isSwap {
		instType = "SWAP"
	}
	u := fmt.Sprintf("%s/api/v5/public/instruments?instType=%s&instId=%s", base, instType, url.QueryEscape(instID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return okxInstSpec{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return okxInstSpec{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return okxInstSpec{}, fmt.Errorf("okx instruments HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Code string `json:"code"`
		Data []struct {
			LotSz  string `json:"lotSz"`
			TickSz string `json:"tickSz"`
			MinSz  string `json:"minSz"`
			CtVal  string `json:"ctVal"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return okxInstSpec{}, err
	}
	if payload.Code != "0" || len(payload.Data) == 0 {
		return okxInstSpec{}, fmt.Errorf("未找到 OKX 交易对 %s", instID)
	}
	d := payload.Data[0]
	spec := okxInstSpec{FetchedAt: time.Now()}
	spec.LotSz, _ = strconv.ParseFloat(d.LotSz, 64)
	spec.TickSz, _ = strconv.ParseFloat(d.TickSz, 64)
	spec.MinSz, _ = strconv.ParseFloat(d.MinSz, 64)
	spec.CtVal, _ = strconv.ParseFloat(d.CtVal, 64)
	o.mu.Lock()
	o.instCache[instID] = spec
	o.mu.Unlock()
	return spec, nil
}

func (o *OKXAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
	start := time.Now()
	o.mu.RLock()
	base := o.baseURL
	client := o.httpClient
	fut := o.isFuturesLocked()
	demo := o.isDemoLocked()
	o.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v5/public/time", nil)
	if err != nil {
		o.SetConnectedState(false, "连接失败: "+err.Error())
		return 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		o.SetConnectedState(false, "连接失败: "+err.Error())
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		ferr := fmt.Errorf("okx time HTTP %d", resp.StatusCode)
		o.SetConnectedState(false, "连接失败: "+ferr.Error())
		return 0, "", ferr
	}
	lat := time.Since(start).Milliseconds()
	modeLabel := "现货"
	if fut {
		modeLabel = "USDT永续"
	}
	if demo {
		modeLabel += "模拟盘"
	}
	msg := fmt.Sprintf("OKX V5 (%s) 节点连通正常，延迟 %dms", modeLabel, lat)
	hasKeys := o.vault.Has("broker.okx.apiKey") && o.vault.Has("broker.okx.apiSecret") && o.vault.Has("broker.okx.passphrase")
	if hasKeys {
		acct, aerr := o.GetAccount(ctx)
		if aerr != nil {
			o.mu.Lock()
			o.profile.Connected = false
			o.profile.StatusMessage = "OKX 鉴权失败: " + aerr.Error()
			o.mu.Unlock()
			return lat, "", aerr
		}
		msg += fmt.Sprintf("，API 密钥鉴权通过（账户净值 %.2f USDT）", acct.Equity)
	}
	o.mu.Lock()
	o.profile.Connected = hasKeys
	o.profile.LatencyMs = lat
	o.profile.LastCheckAt = time.Now().UTC().Unix()
	o.profile.StatusMessage = msg
	o.mu.Unlock()
	return lat, msg, nil
}

func (o *OKXAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
	raw, err := o.signedRequest(ctx, http.MethodGet, "/api/v5/account/balance", nil)
	if err != nil {
		return types.AccountSnapshot{}, err
	}
	var resp struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
		Data []struct {
			TotalEq string `json:"totalEq"`
			Details []struct {
				Ccy      string `json:"ccy"`
				AvailBal string `json:"availBal"`
				EqUsd    string `json:"eqUsd"`
				Upl      string `json:"upl"`
			} `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.AccountSnapshot{}, err
	}
	if resp.Code != "0" {
		return types.AccountSnapshot{}, fmt.Errorf("okx err %s: %s", resp.Code, resp.Msg)
	}
	var eq, avail, nonStableMV, upl float64
	if len(resp.Data) > 0 {
		eq, _ = strconv.ParseFloat(resp.Data[0].TotalEq, 64)
		for _, d := range resp.Data[0].Details {
			if u, _ := strconv.ParseFloat(d.Upl, 64); u != 0 {
				upl += u
			}
			if d.Ccy == "USDT" || d.Ccy == "USDC" {
				a, _ := strconv.ParseFloat(d.AvailBal, 64)
				avail += a
			} else {
				usd, _ := strconv.ParseFloat(d.EqUsd, 64)
				nonStableMV += usd
			}
		}
	}
	o.mu.RLock()
	profName := o.profile.Name
	profMode := o.profile.Mode
	o.mu.RUnlock()
	return types.AccountSnapshot{
		BrokerID:      "okx",
		BrokerName:    profName,
		Mode:          profMode,
		Currency:      "USDT",
		InitialEquity: eq,
		Cash:          avail,
		MarketValue:   nonStableMV,
		Equity:        eq,
		UnrealizedPnL: upl,
		PeakEquity:    eq,
		BuyingPower:   avail,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (o *OKXAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	var out []types.Position
	seen := make(map[string]bool)

	// 1. Margin / SWAP perpetual positions from /api/v5/account/positions
	if raw, err := o.signedRequest(ctx, http.MethodGet, "/api/v5/account/positions", nil); err == nil {
		var resp struct {
			Code string `json:"code"`
			Data []struct {
				InstID   string `json:"instId"`
				Pos      string `json:"pos"`
				AvailPos string `json:"availPos"`
				AvgPx    string `json:"avgPx"`
				Last     string `json:"last"`
				Upl      string `json:"upl"`
				UplRatio string `json:"uplRatio"`
				Notional string `json:"notionalUsd"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &resp) == nil && resp.Code == "0" {
			for _, p := range resp.Data {
				q, _ := strconv.ParseFloat(p.Pos, 64)
				if math.Abs(q) <= 1e-8 {
					continue
				}
				avail, _ := strconv.ParseFloat(p.AvailPos, 64)
				if avail == 0 {
					avail = math.Abs(q)
				}
				if strings.HasSuffix(strings.ToUpper(p.InstID), "-SWAP") {
					if spec, serr := o.fetchInstrumentSpec(ctx, p.InstID, true); serr == nil && spec.CtVal > 0 {
						q *= spec.CtVal
						avail *= spec.CtVal
					}
				}
				avg, _ := strconv.ParseFloat(p.AvgPx, 64)
				last, _ := strconv.ParseFloat(p.Last, 64)
				upl, _ := strconv.ParseFloat(p.Upl, 64)
				upct, _ := strconv.ParseFloat(p.UplRatio, 64)
				mv, _ := strconv.ParseFloat(p.Notional, 64)
				if mv == 0 {
					mv = math.Abs(q) * last
				}
				sym := strings.ReplaceAll(strings.TrimSuffix(strings.ToUpper(p.InstID), "-SWAP"), "-", "")
				seen[sym+":SWAP"] = true
				out = append(out, types.Position{
					BrokerID:      "okx",
					Symbol:        sym,
					DisplayName:   p.InstID,
					Market:        types.MarketCrypto,
					Quantity:      q,
					AvailableQty:  avail,
					AvgCost:       avg,
					CurrentPrice:  last,
					MarketValue:   mv,
					UnrealizedPnL: upl,
					UnrealizedPct: upct * 100,
				})
			}
		}
	}

	// 2. Spot coin holdings from /api/v5/account/balance details[] (critical for Spot accounts!)
	balRaw, err := o.signedRequest(ctx, http.MethodGet, "/api/v5/account/balance", nil)
	if err != nil {
		if len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
	var balResp struct {
		Code string `json:"code"`
		Data []struct {
			Details []struct {
				Ccy      string `json:"ccy"`
				Eq       string `json:"eq"`
				AvailBal string `json:"availBal"`
				EqUsd    string `json:"eqUsd"`
				AccAvgPx string `json:"accAvgPx"`
				SpotUpl  string `json:"spotUpl"`
			} `json:"details"`
		} `json:"data"`
	}
	if json.Unmarshal(balRaw, &balResp) == nil && balResp.Code == "0" && len(balResp.Data) > 0 {
		for _, d := range balResp.Data[0].Details {
			ccy := strings.ToUpper(d.Ccy)
			if ccy == "" || ccy == "USDT" || ccy == "USDC" {
				continue
			}
			qty, _ := strconv.ParseFloat(d.Eq, 64)
			if qty <= 1e-8 {
				continue
			}
			eqUsd, _ := strconv.ParseFloat(d.EqUsd, 64)
			if eqUsd > 0 && eqUsd < 0.01 {
				continue // skip dust
			}
			avail, _ := strconv.ParseFloat(d.AvailBal, 64)
			curPx := 0.0
			if eqUsd > 0 && qty > 0 {
				curPx = eqUsd / qty
			}
			avgCost, _ := strconv.ParseFloat(d.AccAvgPx, 64)
			upl, _ := strconv.ParseFloat(d.SpotUpl, 64)
			sym := ccy + "USDT"
			if seen[sym+":SWAP"] {
				continue
			}
			out = append(out, types.Position{
				BrokerID:      "okx",
				Symbol:        sym,
				DisplayName:   ccy + "/USDT",
				Market:        types.MarketCrypto,
				Quantity:      qty,
				AvailableQty:  avail,
				AvgCost:       avgCost,
				CurrentPrice:  curPx,
				MarketValue:   eqUsd,
				UnrealizedPnL: upl,
			})
		}
	}
	return out, nil
}

func (o *OKXAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, _ float64) (types.Order, error) {
	o.mu.RLock()
	isSwap := o.isFuturesLocked()
	o.mu.RUnlock()

	instID := formatOKXInstID(req.Symbol, isSwap)
	qty := req.Quantity
	qtyStr := strconv.FormatFloat(qty, 'f', -1, 64)
	px := req.Price
	pxStr := ""
	var tickSz float64

	if spec, serr := o.fetchInstrumentSpec(ctx, instID, isSwap); serr == nil {
		tickSz = spec.TickSz
		orderQty := req.Quantity
		if isSwap && spec.CtVal > 0 {
			orderQty = req.Quantity / spec.CtVal
		}
		var qerr error
		var contractOrCoinQty float64
		contractOrCoinQty, qtyStr, qerr = formatBrokerQty(instID, orderQty, spec.LotSz, spec.MinSz, 0)
		if qerr != nil {
			return types.Order{}, qerr
		}
		if isSwap && spec.CtVal > 0 {
			qty = contractOrCoinQty * spec.CtVal
		} else {
			qty = contractOrCoinQty
		}
		if req.Type == types.OrderLimit && req.Price > 0 {
			px, pxStr = quantizeStep(req.Price, spec.TickSz, true)
		}
	} else if req.Type == types.OrderLimit && req.Price > 0 {
		pxStr = strconv.FormatFloat(req.Price, 'f', -1, 64)
	}

	now := time.Now().UTC().Unix()
	if req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("OKX-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "okx",
			Symbol:        req.Symbol,
			Market:        types.MarketCrypto,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      qty,
			Price:         px,
			Status:        types.OrderSubmitted,
			Reason:        fmt.Sprintf("OKX V5 (%s) Dry-Run 精度与风控校验通过", instID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}, nil
	}

	tdMode := "cash"
	if isSwap {
		tdMode = "cross"
	}
	ordType := "market"
	body := map[string]any{
		"instId":  instID,
		"tdMode":  tdMode,
		"side":    strings.ToLower(string(req.Side)),
		"ordType": ordType,
		"sz":      qtyStr,
	}
	if req.ClientOrderID != "" {
		// OKX clOrdId allows max 32 alphanumeric chars
		cleanCID := strings.ReplaceAll(strings.ReplaceAll(req.ClientOrderID, "-", ""), "_", "")
		if len(cleanCID) > 32 {
			cleanCID = cleanCID[:32]
		}
		if cleanCID != "" {
			body["clOrdId"] = cleanCID
		}
	}
	if req.Type == types.OrderLimit && px > 0 {
		body["ordType"] = "limit"
		body["px"] = pxStr
	} else if !isSwap {
		// CRITICAL OKX V5 SPOT FIX: market buy defaults sz to quote_ccy (USDT) unless tgtCcy=base_ccy is specified!
		body["tgtCcy"] = "base_ccy"
	}
	if isSwap && req.ReduceOnly {
		body["reduceOnly"] = true
	}
	if req.StopLoss > 0 || req.TakeProfit > 0 {
		algo := map[string]string{}
		if req.TakeProfit > 0 {
			tpStr := strconv.FormatFloat(req.TakeProfit, 'f', -1, 64)
			if tickSz > 0 {
				_, tpStr = quantizeStep(req.TakeProfit, tickSz, true)
			}
			algo["tpTriggerPx"] = tpStr
			algo["tpOrdPx"] = "-1"
		}
		if req.StopLoss > 0 {
			slStr := strconv.FormatFloat(req.StopLoss, 'f', -1, 64)
			if tickSz > 0 {
				_, slStr = quantizeStep(req.StopLoss, tickSz, true)
			}
			algo["slTriggerPx"] = slStr
			algo["slOrdPx"] = "-1"
		}
		body["attachAlgoOrds"] = []map[string]string{algo}
	}

	raw, err := o.signedRequest(ctx, http.MethodPost, "/api/v5/trade/order", body)
	if err != nil {
		return types.Order{}, err
	}
	var resp struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
		Data []struct {
			OrdID string `json:"ordId"`
			SCode string `json:"sCode"`
			SMsg  string `json:"sMsg"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.Order{}, err
	}
	if resp.Code != "0" || (len(resp.Data) > 0 && resp.Data[0].SCode != "0") {
		msg := resp.Msg
		if len(resp.Data) > 0 && resp.Data[0].SMsg != "" {
			msg = resp.Data[0].SMsg
		}
		return types.Order{}, fmt.Errorf("okx order rejected: %s", msg)
	}
	ordID := ""
	if len(resp.Data) > 0 {
		ordID = resp.Data[0].OrdID
	}
	return types.Order{
		ID:            ordID,
		ClientOrderID: req.ClientOrderID,
		BrokerID:      "okx",
		Symbol:        req.Symbol,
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

func (o *OKXAdapter) CancelOrder(ctx context.Context, symbol, orderID string) error {
	o.mu.RLock()
	isSwap := o.isFuturesLocked()
	o.mu.RUnlock()
	instID := formatOKXInstID(symbol, isSwap)
	raw, err := o.signedRequest(ctx, http.MethodPost, "/api/v5/trade/cancel-order", map[string]string{
		"instId": instID,
		"ordId":  orderID,
	})
	if err != nil {
		return err
	}
	var resp struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(raw, &resp) == nil && resp.Code != "0" {
		return fmt.Errorf("okx cancel err %s: %s", resp.Code, resp.Msg)
	}
	return nil
}
