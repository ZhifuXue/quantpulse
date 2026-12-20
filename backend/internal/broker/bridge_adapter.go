package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/market"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// LocalBridgeAdapter powers:
// 1. 腾讯自选股 (tencent) — Zero-VPN Mainland China direct real-time feed + optional QMT/miniQMT local bridge or managed simulation
// 2. 同花顺 (ths) — Zero-VPN Mainland China direct feed + 同花顺独立下单 (xiadan.exe) / SuperMind / QMT local bridge
// 3. MetaTrader 4 (mt4) — Native bidirectional HTTP/JSON bridge to bundled QuantPulse_MT4_Bridge.mq4 EA
// 4. MetaTrader 5 (mt5) — Native bidirectional HTTP/JSON bridge to bundled QuantPulse_MT5_Bridge.mq5 EA / Python MetaTrader5 bridge
type LocalBridgeAdapter struct {
	mu           sync.RWMutex
	id           string
	vault        *vault.Vault
	profile      types.BrokerProfile
	httpClient   *http.Client
	marketRouter *market.Router
	paper        *PaperBroker
}

func NewLocalBridgeAdapter(id string, v *vault.Vault, router *market.Router, paper *PaperBroker, saved types.BrokerProfile) *LocalBridgeAdapter {
	prof := defaultBridgeProfile(id)
	if saved.Endpoint != "" {
		prof.Endpoint = saved.Endpoint
	}
	if saved.Mode != "" {
		prof.Mode = saved.Mode
	}
	if saved.AccountID != "" {
		prof.AccountID = saved.AccountID
	}
	prof.Enabled = saved.Enabled || id == "tencent" || id == "ths"

	// Localhost bridge & direct China traffic NEVER go through an overseas proxy.
	tr := &http.Transport{
		Proxy:           nil,
		MaxIdleConns:    16,
		IdleConnTimeout: 60 * time.Second,
	}
	return &LocalBridgeAdapter{
		id:           id,
		vault:        v,
		profile:      prof,
		httpClient:   &http.Client{Transport: tr, Timeout: 6 * time.Second},
		marketRouter: router,
		paper:        paper,
	}
}

func defaultBridgeProfile(id string) types.BrokerProfile {
	switch id {
	case "tencent":
		return types.BrokerProfile{
			ID:           "tencent",
			Name:         "腾讯自选股 / 腾讯财经 (免翻墙直连 · A股/港股/美股)",
			Category:     "CN_DIRECT",
			DirectChina:  true,
			Enabled:      true,
			Connected:    true,
			Mode:         "paper", // "paper" (zero-VPN live quotes + local sim) or "bridge" (live QMT/broker gateway)
			Endpoint:     "http://127.0.0.1:18666",
			Capabilities: []string{"免翻墙直连", "A股L5五档", "港美股直连", "自选股同步", "QMT实盘桥接"},
			StatusMessage: "国内腾讯云直连行情已就绪，支持零翻墙毫秒级行情与托管模拟/QMT实盘桥接",
		}
	case "ths":
		return types.BrokerProfile{
			ID:           "ths",
			Name:         "同花顺 / 券商独立下单 (免翻墙直连 · A股/ETF/可转债)",
			Category:     "CN_DIRECT",
			DirectChina:  true,
			Enabled:      true,
			Connected:    true,
			Mode:         "paper", // "paper" or "bridge" (xiadan.exe / miniQMT)
			Endpoint:     "http://127.0.0.1:18668",
			Capabilities: []string{"免翻墙直连", "A股T+1风控", ".blk自选导入", "同花顺xiadan实盘桥接", "miniQMT桥接"},
			StatusMessage: "国内同花顺/东财双路冗余直连已就绪，支持一键导出本地实盘下单桥接脚本",
		}
	case "mt4":
		return types.BrokerProfile{
			ID:           "mt4",
			Name:         "MetaTrader 4 (外汇 / 黄金 / 指数 CFD · 附官方EA)",
			Category:     "FOREX_CFD",
			DirectChina:  true,
			Enabled:      true,
			Connected:    false,
			Mode:         "bridge",
			Endpoint:     "http://127.0.0.1:18674",
			Capabilities: []string{"MT4 EA直连", "XAUUSD/EURUSD", "双向多空", "SL/TP自动保护", "魔术码隔离"},
			StatusMessage: "内置 QuantPulse_MT4_Bridge.mq4，拖入 MT4 Experts 目录即可零延迟实盘托管",
		}
	default:
		return types.BrokerProfile{
			ID:           "mt5",
			Name:         "MetaTrader 5 (外汇 / 黄金 / 期货 · EA+Python双桥接)",
			Category:     "FOREX_CFD",
			DirectChina:  true,
			Enabled:      true,
			Connected:    false,
			Mode:         "bridge",
			Endpoint:     "http://127.0.0.1:18675",
			Capabilities: []string{"MT5 EA & Python直连", "对冲/净额双模式", "微秒Tick推送", "多品种手数换算"},
			StatusMessage: "内置 QuantPulse_MT5_Bridge.mq5 与 Python 桥接服务，启动即可连接 MT5 实盘",
		}
	}
}

func (a *LocalBridgeAdapter) ID() string { return a.id }

func (a *LocalBridgeAdapter) Profile() types.BrokerProfile {
	a.mu.RLock()
	defer a.mu.RUnlock()
	p := a.profile
	p.HasAPIKey = a.vault.Has("broker." + a.id + ".apiKey")
	p.APIKeyMasked = a.vault.Masked("broker." + a.id + ".apiKey")
	return p
}

func (a *LocalBridgeAdapter) UpdateProfile(prof types.BrokerProfile) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.profile.Enabled = prof.Enabled
	if prof.Mode != "" {
		a.profile.Mode = prof.Mode
	}
	if prof.Endpoint != "" {
		a.profile.Endpoint = strings.TrimRight(prof.Endpoint, "/")
	}
	a.profile.AccountID = prof.AccountID
}

func (a *LocalBridgeAdapter) bridgeRequest(ctx context.Context, method, path string, payload any) ([]byte, error) {
	a.mu.RLock()
	endpoint := strings.TrimRight(a.profile.Endpoint, "/")
	a.mu.RUnlock()
	if endpoint == "" {
		return nil, fmt.Errorf("%s bridge endpoint not configured", a.id)
	}
	var reader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := a.vault.Get("broker." + a.id + ".apiKey"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s bridge HTTP %d: %s", a.id, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (a *LocalBridgeAdapter) TestConnectivity(ctx context.Context) (int64, string, error) {
	start := time.Now()
	a.mu.RLock()
	mode := a.profile.Mode
	endpoint := a.profile.Endpoint
	a.mu.RUnlock()

	// For Tencent & THS, ALWAYS test direct zero-VPN China live market feed first!
	if a.id == "tencent" {
		quotes, err := a.marketRouter.Tencent.FetchQuotes(ctx, []string{"sh600519", "usAAPL"})
		lat := time.Since(start).Milliseconds()
		if err != nil || len(quotes) == 0 {
			return lat, "", fmt.Errorf("腾讯直连行情探针失败: %v", err)
		}
		q := quotes["sh600519"]
		msg := fmt.Sprintf("免翻墙直连成功！腾讯财经实时行情延迟 %dms（贵州茅台 %.2f）", lat, q.Price)
		if mode == "bridge" {
			if _, berr := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
				msg += " + 本地 QMT 实盘桥接已在线"
			} else {
				msg += "（提示：本地实盘桥接 " + endpoint + " 未启动，下单前请运行桥接脚本或切回模拟托管）"
			}
		}
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	if a.id == "ths" {
		q, err := a.marketRouter.THS.FetchQuote(ctx, "sh600519")
		lat := time.Since(start).Milliseconds()
		if err != nil || q.Price <= 0 {
			return lat, "", fmt.Errorf("同花顺/国内行情探针失败: %v", err)
		}
		msg := fmt.Sprintf("免翻墙直连成功！同花顺/国内行情通道延迟 %dms（%s %.2f）", lat, q.DisplayName, q.Price)
		if mode == "bridge" {
			if _, berr := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr == nil {
				msg += " + 同花顺 xiadan/QMT 实盘桥接已在线"
			} else {
				msg += "（提示：本地桥接服务 " + endpoint + " 未启动，可点击右侧导出桥接脚本一键启动）"
			}
		}
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	// MT4 / MT5: check local EA/Python bridge first; if offline, still check FX direct quote health
	if raw, err := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); err == nil {
		lat := time.Since(start).Milliseconds()
		msg := fmt.Sprintf("%s 本地实盘桥接已连通 (%s)，延迟 %dms，响应: %s", strings.ToUpper(a.id), endpoint, lat, strings.TrimSpace(string(raw)))
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	// Probe FX direct quote feed so user knows quotes work even before attaching EA
	q, qerr := a.marketRouter.CryptoFX.FetchForexQuote(ctx, "XAUUSD")
	lat := time.Since(start).Milliseconds()
	if qerr == nil && q.Price > 0 {
		msg := fmt.Sprintf("外汇/黄金实时行情已就绪 (XAUUSD %.2f, %dms)；%s 本地实盘桥接 (%s) 待启动（支持模拟托管或挂载内置 EA 实盘）",
			q.Price, lat, strings.ToUpper(a.id), endpoint)
		a.setConnected(mode == "paper", lat, msg)
		return lat, msg, nil
	}
	return lat, "", fmt.Errorf("%s 桥接端口 %s 未监听，请启动内置 EA 或切换为托管模拟模式", strings.ToUpper(a.id), endpoint)
}

func (a *LocalBridgeAdapter) setConnected(ok bool, lat int64, msg string) {
	a.mu.Lock()
	a.profile.Connected = ok
	a.profile.LatencyMs = lat
	a.profile.LastCheckAt = time.Now().UTC().Unix()
	a.profile.StatusMessage = msg
	a.mu.Unlock()
}

func (a *LocalBridgeAdapter) GetAccount(ctx context.Context) (types.AccountSnapshot, error) {
	a.mu.RLock()
	mode := a.profile.Mode
	a.mu.RUnlock()
	if mode == "paper" {
		acct, err := a.paper.GetAccount(ctx)
		acct.BrokerID = a.id
		acct.BrokerName = a.profile.Name + " [本地仿真托管]"
		return acct, err
	}
	raw, err := a.bridgeRequest(ctx, http.MethodGet, "/account", nil)
	if err != nil {
		return types.AccountSnapshot{}, fmt.Errorf("%s 桥接获取账户失败: %w", strings.ToUpper(a.id), err)
	}
	var acct types.AccountSnapshot
	if err := json.Unmarshal(raw, &acct); err != nil {
		return types.AccountSnapshot{}, err
	}
	acct.BrokerID = a.id
	acct.BrokerName = a.profile.Name
	acct.Mode = "bridge"
	acct.UpdatedAt = time.Now().UTC().Unix()
	return acct, nil
}

func (a *LocalBridgeAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	a.mu.RLock()
	mode := a.profile.Mode
	a.mu.RUnlock()
	if mode == "paper" {
		return a.paper.GetPositions(ctx)
	}
	raw, err := a.bridgeRequest(ctx, http.MethodGet, "/positions", nil)
	if err != nil {
		return nil, err
	}
	var out []types.Position
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *LocalBridgeAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, refPrice float64) (types.Order, error) {
	a.mu.RLock()
	mode := a.profile.Mode
	a.mu.RUnlock()
	if mode == "paper" {
		ord, err := a.paper.PlaceOrder(ctx, req, refPrice)
		if err == nil {
			ord.BrokerID = a.id
		}
		return ord, err
	}
	raw, err := a.bridgeRequest(ctx, http.MethodPost, "/order", req)
	if err != nil {
		return types.Order{}, fmt.Errorf("%s 桥接下单失败: %w", strings.ToUpper(a.id), err)
	}
	var ord types.Order
	if err := json.Unmarshal(raw, &ord); err != nil {
		return types.Order{}, err
	}
	if ord.ID == "" {
		ord.ID = fmt.Sprintf("%s-%d", strings.ToUpper(a.id), time.Now().UnixNano())
	}
	ord.BrokerID = a.id
	if ord.Status == "" {
		ord.Status = types.OrderSubmitted
	}
	now := time.Now().UTC().Unix()
	if ord.CreatedAt == 0 {
		ord.CreatedAt = now
	}
	ord.UpdatedAt = now
	return ord, nil
}

func (a *LocalBridgeAdapter) CancelOrder(ctx context.Context, symbol, orderID string) error {
	a.mu.RLock()
	mode := a.profile.Mode
	a.mu.RUnlock()
	if mode == "paper" {
		return a.paper.CancelOrder(ctx, symbol, orderID)
	}
	_, err := a.bridgeRequest(ctx, http.MethodPost, "/cancel", map[string]string{
		"symbol":  symbol,
		"orderId": orderID,
	})
	return err
}
