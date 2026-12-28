package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// AlpacaAdapter implements US Equities trading via Alpaca v2 REST API (Paper & Live).
type AlpacaAdapter struct {
	mu         sync.RWMutex
	vault      *vault.Vault
	profile    types.BrokerProfile
	httpClient *http.Client
	baseURL    string
}

func NewAlpacaAdapter(v *vault.Vault, prof types.BrokerProfile) *AlpacaAdapter {
	if prof.ID == "" {
		prof.ID = "alpaca"
	}
	if prof.Name == "" {
		prof.Name = "美股直连 Alpaca (US Equities 零佣金 / Paper)"
	}
	prof.Category = "GLOBAL_EQUITY"
	prof.DirectChina = false
	if prof.Mode == "" {
		prof.Mode = "paper"
	}
	if prof.Endpoint == "" {
		if prof.Mode == "live" {
			prof.Endpoint = "https://api.alpaca.markets"
		} else {
			prof.Endpoint = "https://paper-api.alpaca.markets"
		}
	}
	prof.Capabilities = []string{"美股T+0", "碎股交易", "Paper模拟盘", "实盘免佣"}
	prof.Connected = false
	a := &AlpacaAdapter{
		vault:   v,
		profile: prof,
		baseURL: strings.TrimRight(prof.Endpoint, "/"),
	}
	a.rebuildClient()
	return a
}

func (a *AlpacaAdapter) SetConnectedState(ok bool, msg string) {
	a.mu.Lock()
	a.profile.Connected = ok
	if msg != "" {
		a.profile.StatusMessage = msg
	}
	a.mu.Unlock()
}

func (a *AlpacaAdapter) rebuildClient() {
	tr := &http.Transport{MaxIdleConns: 16, IdleConnTimeout: 60 * time.Second}
	if strings.TrimSpace(a.profile.ProxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(a.profile.ProxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	a.httpClient = &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func (a *AlpacaAdapter) UpdateProfile(prof types.BrokerProfile) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.profile.Enabled = prof.Enabled
	if prof.Mode != "" {
		a.profile.Mode = prof.Mode
	}
	if prof.AccountID != "" {
		a.profile.AccountID = prof.AccountID
	}
	if prof.Meta != nil {
		if a.profile.Meta == nil {
			a.profile.Meta = make(map[string]string, len(prof.Meta))
		}
		for k, v := range prof.Meta {
			a.profile.Meta[k] = v
		}
	}
	if prof.Endpoint != "" {
		a.profile.Endpoint = strings.TrimRight(prof.Endpoint, "/")
	} else if a.profile.Mode == "live" {
		a.profile.Endpoint = "https://api.alpaca.markets"
	} else {
		a.profile.Endpoint = "https://paper-api.alpaca.markets"
	}
	a.profile.ProxyURL = prof.ProxyURL
	a.baseURL = a.profile.Endpoint
	a.rebuildClient()
}

func (a *AlpacaAdapter) ID() string { return "alpaca" }

func (a *AlpacaAdapter) Profile() types.BrokerProfile {
	a.mu.RLock()
	defer a.mu.RUnlock()
	p := a.profile
	p.HasAPIKey = a.vault.Has("broker.alpaca.apiKey")
	p.APIKeyMasked = a.vault.Masked("broker.alpaca.apiKey")
	p.HasSecret = a.vault.Has("broker.alpaca.apiSecret")
	return p
}

func (a *AlpacaAdapter) doReq(ctx context.Context, method, path string, payload any) ([]byte, error) {
	key := a.vault.Get("broker.alpaca.apiKey")
	sec := a.vault.Get("broker.alpaca.apiSecret")
	if key == "" || sec == "" {
		return nil, errors.New("请先配置 Alpaca APCA-API-KEY-ID 与 Secret Key")
	}
	var reader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	a.mu.RLock()
	base := a.baseURL
	client := a.httpClient
	a.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("APCA-API-KEY-ID", key)
	req.Header.Set("APCA-API-SECRET-KEY", sec)
	req.Header.Set("Content-Type", "application/json")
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
		return nil, fmt.Errorf("alpaca HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (a *AlpacaAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
	start := time.Now()
	if _, err := a.GetAccount(ctx); err != nil {
		a.SetConnectedState(false, "Alpaca 连接失败: "+err.Error())
		return 0, "", err
	}
	lat := time.Since(start).Milliseconds()
	a.mu.Lock()
	msg := fmt.Sprintf("Alpaca 美股账户 (%s) 鉴权连通正常，延迟 %dms", a.profile.Mode, lat)
	a.profile.Connected = true
	a.profile.LatencyMs = lat
	a.profile.LastCheckAt = time.Now().UTC().Unix()
	a.profile.StatusMessage = msg
	a.mu.Unlock()
	return lat, msg, nil
}

func (a *AlpacaAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
	raw, err := a.doReq(ctx, http.MethodGet, "/v2/account", nil)
	if err != nil {
		return types.AccountSnapshot{}, err
	}
	var resp struct {
		Cash        string `json:"cash"`
		Equity      string `json:"equity"`
		BuyingPower string `json:"buying_power"`
		LastEquity  string `json:"last_equity"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.AccountSnapshot{}, err
	}
	cash, _ := strconv.ParseFloat(resp.Cash, 64)
	eq, _ := strconv.ParseFloat(resp.Equity, 64)
	bp, _ := strconv.ParseFloat(resp.BuyingPower, 64)
	lastEq, _ := strconv.ParseFloat(resp.LastEquity, 64)
	today := eq - lastEq
	todayPct := 0.0
	if lastEq > 0 {
		todayPct = today / lastEq * 100
	}
	a.mu.RLock()
	name := a.profile.Name
	mode := a.profile.Mode
	a.mu.RUnlock()
	return types.AccountSnapshot{
		BrokerID:      "alpaca",
		BrokerName:    name,
		Mode:          mode,
		Currency:      "USD",
		InitialEquity: lastEq,
		Cash:          cash,
		Equity:        eq,
		TodayPnL:      today,
		TodayPnLPct:   todayPct,
		PeakEquity:    eq,
		BuyingPower:   bp,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (a *AlpacaAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	raw, err := a.doReq(ctx, http.MethodGet, "/v2/positions", nil)
	if err != nil {
		return nil, err
	}
	var resp []struct {
		Symbol        string `json:"symbol"`
		Qty           string `json:"qty"`
		AvgEntryPrice string `json:"avg_entry_price"`
		CurrentPrice  string `json:"current_price"`
		MarketValue   string `json:"market_value"`
		UnrealizedPL  string `json:"unrealized_pl"`
		UnrealizedPC  string `json:"unrealized_plpc"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make([]types.Position, 0, len(resp))
	for _, p := range resp {
		q, _ := strconv.ParseFloat(p.Qty, 64)
		avg, _ := strconv.ParseFloat(p.AvgEntryPrice, 64)
		cur, _ := strconv.ParseFloat(p.CurrentPrice, 64)
		mv, _ := strconv.ParseFloat(p.MarketValue, 64)
		upl, _ := strconv.ParseFloat(p.UnrealizedPL, 64)
		upc, _ := strconv.ParseFloat(p.UnrealizedPC, 64)
		out = append(out, types.Position{
			BrokerID:      "alpaca",
			Symbol:        "us" + strings.ToUpper(p.Symbol),
			DisplayName:   strings.ToUpper(p.Symbol),
			Market:        types.MarketUSStock,
			Quantity:      q,
			AvailableQty:  q,
			AvgCost:       avg,
			CurrentPrice:  cur,
			MarketValue:   mv,
			UnrealizedPnL: upl,
			UnrealizedPct: upc * 100,
		})
	}
	return out, nil
}

func normalizeAlpacaSymbol(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "us") && len(s) > 2 && s[2] >= 'A' && s[2] <= 'Z' {
		s = s[2:]
	}
	up := strings.ToUpper(s)
	up = strings.TrimPrefix(up, "US.")
	return up
}

func (a *AlpacaAdapter) cancelOpenOrdersForSymbol(ctx context.Context, sym string) {
	raw, err := a.doReq(ctx, http.MethodGet, "/v2/orders?status=open&symbols="+url.QueryEscape(sym), nil)
	if err != nil {
		return
	}
	var openOrds []struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &openOrds) != nil || len(openOrds) == 0 {
		return
	}
	for _, o := range openOrds {
		if o.ID != "" {
			_, _ = a.doReq(ctx, http.MethodDelete, "/v2/orders/"+o.ID, nil)
		}
	}
	time.Sleep(150 * time.Millisecond)
}

func (a *AlpacaAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, _ float64) (types.Order, error) {
	sym := normalizeAlpacaSymbol(req.Symbol)
	now := time.Now().UTC().Unix()
	if req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("AL-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "alpaca",
			Symbol:        req.Symbol,
			Market:        types.MarketUSStock,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      req.Quantity,
			Price:         req.Price,
			StopLoss:      req.StopLoss,
			TakeProfit:    req.TakeProfit,
			Status:        types.OrderSubmitted,
			Reason:        "Alpaca 美股 Dry-Run 风控预检通过",
			CreatedAt:     now,
			UpdatedAt:     now,
		}, nil
	}

	ordType := "market"
	payload := map[string]any{
		"symbol":        sym,
		"qty":           strconv.FormatFloat(req.Quantity, 'f', -1, 64),
		"side":          strings.ToLower(string(req.Side)),
		"type":          ordType,
		"time_in_force": "day",
	}
	if req.ClientOrderID != "" {
		payload["client_order_id"] = req.ClientOrderID
	}
	if req.Type == types.OrderLimit && req.Price > 0 {
		payload["type"] = "limit"
		payload["limit_price"] = strconv.FormatFloat(req.Price, 'f', 2, 64)
	}
	// Only attach exchange-side bracket/OTO legs on manual orders (req.BotID == "") so autonomous Daemon
	// ratcheted exits are never blocked by locked OTO child shares!
	isWholeShares := req.Quantity >= 1 && (req.Quantity-float64(int64(req.Quantity))) < 1e-6
	if req.BotID == "" && isWholeShares && req.StopLoss > 0 && req.TakeProfit > 0 {
		payload["order_class"] = "bracket"
		payload["take_profit"] = map[string]string{"limit_price": strconv.FormatFloat(req.TakeProfit, 'f', 2, 64)}
		payload["stop_loss"] = map[string]string{"stop_price": strconv.FormatFloat(req.StopLoss, 'f', 2, 64)}
	} else if req.BotID == "" && isWholeShares && (req.StopLoss > 0 || req.TakeProfit > 0) {
		payload["order_class"] = "oto"
		if req.TakeProfit > 0 {
			payload["take_profit"] = map[string]string{"limit_price": strconv.FormatFloat(req.TakeProfit, 'f', 2, 64)}
		} else {
			payload["stop_loss"] = map[string]string{"stop_price": strconv.FormatFloat(req.StopLoss, 'f', 2, 64)}
		}
	}
	raw, err := a.doReq(ctx, http.MethodPost, "/v2/orders", payload)
	if err != nil && (req.ReduceOnly || req.Side == types.SideSell) && strings.Contains(strings.ToLower(err.Error()), "insufficient qty available") {
		// Auto-cancel resting open orders locking this symbol's shares and retry exit once
		a.cancelOpenOrdersForSymbol(ctx, sym)
		if req.ClientOrderID != "" {
			payload["client_order_id"] = req.ClientOrderID + "_r1"
		}
		raw, err = a.doReq(ctx, http.MethodPost, "/v2/orders", payload)
	}
	if err != nil {
		return types.Order{}, err
	}
	var resp struct {
		ID             string `json:"id"`
		ClientOrderID  string `json:"client_order_id"`
		Status         string `json:"status"`
		FilledQty      string `json:"filled_qty"`
		FilledAvgPrice string `json:"filled_avg_price"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.Order{}, err
	}
	fq, _ := strconv.ParseFloat(resp.FilledQty, 64)
	fp, _ := strconv.ParseFloat(resp.FilledAvgPrice, 64)
	st := types.OrderSubmitted
	switch resp.Status {
	case "filled":
		st = types.OrderFilled
	case "partially_filled":
		st = types.OrderPartial
	case "canceled", "expired":
		st = types.OrderCanceled
	case "rejected":
		st = types.OrderRejected
	}
	return types.Order{
		ID:            resp.ID,
		ClientOrderID: resp.ClientOrderID,
		BrokerID:      "alpaca",
		Symbol:        req.Symbol,
		Market:        types.MarketUSStock,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      req.Quantity,
		FilledQty:     fq,
		Price:         req.Price,
		AvgFillPrice:  fp,
		StopLoss:      req.StopLoss,
		TakeProfit:    req.TakeProfit,
		Status:        st,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func (a *AlpacaAdapter) CancelOrder(ctx context.Context, _, orderID string) error {
	_, err := a.doReq(ctx, http.MethodDelete, "/v2/orders/"+orderID, nil)
	return err
}
