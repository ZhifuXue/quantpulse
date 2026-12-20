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
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// OKXAdapter implements official OKX V5 REST API with HMAC-SHA256 Base64 signature,
// Passphrase auth, and Demo/Live switch (`x-simulated-trading: 1`).
type OKXAdapter struct {
	mu         sync.RWMutex
	vault      *vault.Vault
	profile    types.BrokerProfile
	httpClient *http.Client
	baseURL    string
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
	prof.Capabilities = []string{"OKX V5 统一账户", "现货/永续", "Demo模拟盘", "HMAC-Base64签名"}
	o := &OKXAdapter{
		vault:   v,
		profile: prof,
		baseURL: strings.TrimRight(prof.Endpoint, "/"),
	}
	o.rebuildClient()
	return o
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
	o.profile.Mode = prof.Mode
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
	return p
}

// SignOKX computes Base64(HMAC-SHA256(timestamp + method + requestPath + body, secret)).
func SignOKX(timestamp, method, reqPath, body, secret string) string {
	prehash := timestamp + strings.ToUpper(method) + reqPath + body
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(prehash))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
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
	isDemo := o.profile.Mode == "testnet"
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
		return nil, fmt.Errorf("okx HTTP %d: %s", resp.StatusCode, string(raw))
	}
	return raw, nil
}

func (o *OKXAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+"/api/v5/public/time", nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("okx time HTTP %d", resp.StatusCode)
	}
	lat := time.Since(start).Milliseconds()
	msg := fmt.Sprintf("OKX V5 节点连通正常，延迟 %dms", lat)
	o.mu.Lock()
	o.profile.Connected = true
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
			} `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return types.AccountSnapshot{}, err
	}
	if resp.Code != "0" {
		return types.AccountSnapshot{}, fmt.Errorf("okx err %s: %s", resp.Code, resp.Msg)
	}
	var eq, avail float64
	if len(resp.Data) > 0 {
		eq, _ = strconv.ParseFloat(resp.Data[0].TotalEq, 64)
		for _, d := range resp.Data[0].Details {
			if d.Ccy == "USDT" {
				avail, _ = strconv.ParseFloat(d.AvailBal, 64)
			}
		}
	}
	return types.AccountSnapshot{
		BrokerID:      "okx",
		BrokerName:    o.profile.Name,
		Mode:          o.profile.Mode,
		Currency:      "USDT",
		InitialEquity: eq,
		Cash:          avail,
		Equity:        eq,
		PeakEquity:    eq,
		BuyingPower:   avail,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (o *OKXAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	raw, err := o.signedRequest(ctx, http.MethodGet, "/api/v5/account/positions", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			InstID string `json:"instId"`
			Pos    string `json:"pos"`
			AvgPx  string `json:"avgPx"`
			Last   string `json:"last"`
			Upl    string `json:"upl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	var out []types.Position
	for _, p := range resp.Data {
		q, _ := strconv.ParseFloat(p.Pos, 64)
		if q == 0 {
			continue
		}
		avg, _ := strconv.ParseFloat(p.AvgPx, 64)
		last, _ := strconv.ParseFloat(p.Last, 64)
		upl, _ := strconv.ParseFloat(p.Upl, 64)
		out = append(out, types.Position{
			BrokerID:      "okx",
			Symbol:        strings.ReplaceAll(p.InstID, "-", ""),
			DisplayName:   p.InstID,
			Market:        types.MarketCrypto,
			Quantity:      q,
			AvailableQty:  q,
			AvgCost:       avg,
			CurrentPrice:  last,
			UnrealizedPnL: upl,
		})
	}
	return out, nil
}

func (o *OKXAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, _ float64) (types.Order, error) {
	instID := strings.ToUpper(req.Symbol)
	if !strings.Contains(instID, "-") && strings.HasSuffix(instID, "USDT") {
		instID = strings.TrimSuffix(instID, "USDT") + "-USDT"
	}
	ordType := "market"
	body := map[string]string{
		"instId":  instID,
		"tdMode":  "cash",
		"side":    strings.ToLower(string(req.Side)),
		"ordType": ordType,
		"sz":      strconv.FormatFloat(req.Quantity, 'f', -1, 64),
	}
	if req.Type == types.OrderLimit && req.Price > 0 {
		body["ordType"] = "limit"
		body["px"] = strconv.FormatFloat(req.Price, 'f', -1, 64)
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
	now := time.Now().UTC().Unix()
	return types.Order{
		ID:            ordID,
		ClientOrderID: req.ClientOrderID,
		BrokerID:      "okx",
		Symbol:        req.Symbol,
		Market:        types.MarketCrypto,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      req.Quantity,
		Price:         req.Price,
		Status:        types.OrderSubmitted,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func (o *OKXAdapter) CancelOrder(ctx context.Context, symbol, orderID string) error {
	instID := strings.ToUpper(symbol)
	if !strings.Contains(instID, "-") && strings.HasSuffix(instID, "USDT") {
		instID = strings.TrimSuffix(instID, "USDT") + "-USDT"
	}
	_, err := o.signedRequest(ctx, http.MethodPost, "/api/v5/trade/cancel-order", map[string]string{
		"instId": instID,
		"ordId":  orderID,
	})
	return err
}
