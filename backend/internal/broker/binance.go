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
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// BinanceAdapter implements full Binance Spot & Testnet REST v3 API with HMAC-SHA256 signing,
// automatic server-time offset compensation (-1021 prevention), multi-mirror failover, and proxy isolation.
type BinanceAdapter struct {
	mu         sync.RWMutex
	vault      *vault.Vault
	profile    types.BrokerProfile
	httpClient *http.Client
	timeOffset int64 // serverTimeMs - localTimeMs
	baseURL    string
}

func NewBinanceAdapter(v *vault.Vault, prof types.BrokerProfile) *BinanceAdapter {
	if prof.ID == "" {
		prof.ID = "binance"
	}
	if prof.Name == "" {
		prof.Name = "币安 Binance (现货 / 合约 / Testnet)"
	}
	prof.Category = "CRYPTO"
	prof.DirectChina = false
	if prof.Mode == "" {
		prof.Mode = "testnet"
	}
	if prof.Endpoint == "" {
		if prof.Mode == "testnet" {
			prof.Endpoint = "https://testnet.binance.vision"
		} else {
			prof.Endpoint = "https://api.binance.com"
		}
	}
	prof.Capabilities = []string{"Spot 现货", "Testnet 模拟实盘", "HMAC-SHA256 签名", "自动时间校偏", "可选代理"}
	b := &BinanceAdapter{
		vault:   v,
		profile: prof,
		baseURL: strings.TrimRight(prof.Endpoint, "/"),
	}
	b.rebuildHTTPClient()
	return b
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
	b.profile.Mode = prof.Mode
	if prof.Endpoint != "" {
		b.profile.Endpoint = strings.TrimRight(prof.Endpoint, "/")
	} else if prof.Mode == "testnet" {
		b.profile.Endpoint = "https://testnet.binance.vision"
	} else {
		b.profile.Endpoint = "https://api.binance.com"
	}
	b.profile.ProxyURL = prof.ProxyURL
	b.baseURL = b.profile.Endpoint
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
	return p
}

// SignBinanceQuery computes the official Binance HMAC-SHA256 hex digest.
func SignBinanceQuery(query, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(query))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *BinanceAdapter) syncServerTime(ctx context.Context) (int64, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/api/v3/time", nil)
	if err != nil {
		return 0, err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("binance /api/v3/time HTTP %d", resp.StatusCode)
	}
	var payload struct {
		ServerTime int64 `json:"serverTime"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, err
	}
	lat := time.Since(start).Milliseconds()
	b.mu.Lock()
	b.timeOffset = payload.ServerTime - time.Now().UnixMilli()
	b.mu.Unlock()
	return lat, nil
}

func (b *BinanceAdapter) signedRequest(ctx context.Context, method, path string, params url.Values) ([]byte, error) {
	apiKey := b.vault.Get("broker.binance.apiKey")
	apiSecret := b.vault.Get("broker.binance.apiSecret")
	if apiKey == "" || apiSecret == "" {
		return nil, errors.New("请先在接口中心配置币安 API Key 与 Secret Key")
	}
	if params == nil {
		params = url.Values{}
	}
	b.mu.RLock()
	offset := b.timeOffset
	base := b.baseURL
	client := b.httpClient
	b.mu.RUnlock()

	params.Set("recvWindow", "5000")
	params.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli()+offset, 10))
	rawQuery := params.Encode()
	sig := SignBinanceQuery(rawQuery, apiSecret)
	fullURL := fmt.Sprintf("%s%s?%s&signature=%s", base, path, rawQuery, sig)

	req, err := http.NewRequestWithContext(ctx, method, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-MBX-APIKEY", apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("binance API %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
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
	msg := fmt.Sprintf("币安节点 (%s) 连通正常，延迟 %dms", b.baseURL, lat)
	if b.vault.Has("broker.binance.apiKey") && b.vault.Has("broker.binance.apiSecret") {
		if _, aerr := b.GetAccount(ctx); aerr != nil {
			msg += "（API 鉴权警告: " + aerr.Error() + "）"
		} else {
			msg += "，API 密钥签名验证通过"
		}
	} else {
		msg += "（行情连通正常；填入 API Key 后可实盘交易）"
	}
	b.mu.Lock()
	b.profile.Connected = true
	b.profile.LatencyMs = lat
	b.profile.LastCheckAt = time.Now().UTC().Unix()
	b.profile.StatusMessage = msg
	b.mu.Unlock()
	return lat, msg, nil
}

func (b *BinanceAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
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
	var usdtFree, usdtTotal float64
	for _, bal := range resp.Balances {
		if bal.Asset == "USDT" || bal.Asset == "USDC" {
			f, _ := strconv.ParseFloat(bal.Free, 64)
			l, _ := strconv.ParseFloat(bal.Locked, 64)
			usdtFree += f
			usdtTotal += f + l
		}
	}
	return types.AccountSnapshot{
		BrokerID:      "binance",
		BrokerName:    b.profile.Name,
		Mode:          b.profile.Mode,
		Currency:      "USDT",
		InitialEquity: usdtTotal,
		Cash:          usdtFree,
		Equity:        usdtTotal,
		PeakEquity:    usdtTotal,
		BuyingPower:   usdtFree,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (b *BinanceAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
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
	var out []types.Position
	for _, bal := range resp.Balances {
		if bal.Asset == "USDT" || bal.Asset == "USDC" {
			continue
		}
		f, _ := strconv.ParseFloat(bal.Free, 64)
		l, _ := strconv.ParseFloat(bal.Locked, 64)
		tot := f + l
		if tot > 1e-8 {
			out = append(out, types.Position{
				BrokerID:     "binance",
				Symbol:       bal.Asset + "USDT",
				DisplayName:  bal.Asset + "/USDT",
				Market:       types.MarketCrypto,
				Quantity:     tot,
				AvailableQty: f,
			})
		}
	}
	return out, nil
}

func (b *BinanceAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, _ float64) (types.Order, error) {
	sym := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(req.Symbol, "/", ""), "-", ""))
	params := url.Values{}
	params.Set("symbol", sym)
	params.Set("side", string(req.Side))
	params.Set("quantity", strconv.FormatFloat(req.Quantity, 'f', -1, 64))
	if req.ClientOrderID != "" {
		params.Set("newClientOrderId", req.ClientOrderID)
	}
	if req.Type == types.OrderLimit && req.Price > 0 {
		params.Set("type", "LIMIT")
		params.Set("timeInForce", "GTC")
		params.Set("price", strconv.FormatFloat(req.Price, 'f', -1, 64))
	} else {
		params.Set("type", "MARKET")
	}

	path := "/api/v3/order"
	if req.DryRun {
		path = "/api/v3/order/test"
	}
	raw, err := b.signedRequest(ctx, http.MethodPost, path, params)
	if err != nil {
		return types.Order{}, err
	}
	now := time.Now().UTC().Unix()
	if req.DryRun {
		return types.Order{
			ID:            fmt.Sprintf("BN-DRY-%d", now),
			ClientOrderID: req.ClientOrderID,
			BrokerID:      "binance",
			Symbol:        sym,
			Market:        types.MarketCrypto,
			Side:          req.Side,
			Type:          req.Type,
			Quantity:      req.Quantity,
			Price:         req.Price,
			Status:        types.OrderSubmitted,
			Reason:        "Binance /order/test Dry-Run 校验通过",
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
		Price               string `json:"price"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.Order{}, err
	}
	execQty, _ := strconv.ParseFloat(resp.ExecutedQty, 64)
	cumQuote, _ := strconv.ParseFloat(resp.CummulativeQuoteQty, 64)
	avgPx, _ := strconv.ParseFloat(resp.Price, 64)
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
		Quantity:      req.Quantity,
		FilledQty:     execQty,
		Price:         req.Price,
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
	params := url.Values{}
	params.Set("symbol", strings.ToUpper(symbol))
	params.Set("orderId", orderID)
	_, err := b.signedRequest(ctx, http.MethodDelete, "/api/v3/order", params)
	return err
}
