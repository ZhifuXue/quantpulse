package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// LocalBridgeAdapter powers:
// 1. 腾讯自选股 (tencent) — Zero-VPN Mainland China direct real-time feed + QMT bridge OR zero-plugin live_sync
// 2. 同花顺 / 全券商 (ths) — Zero-VPN Mainland China direct feed + 同花顺/miniQMT/通用券商(含国投证券) bridge OR zero-plugin live_sync
// 3. MetaTrader 4 (mt4) — Native Go zero-Python Common/Files IPC + HTTP bridge to QuantPulse_MT4_Bridge.mq4
// 4. MetaTrader 5 (mt5) — Native Go zero-Python Common/Files IPC + HTTP/Python bridge to QuantPulse_MT5_Bridge.mq5
type LocalBridgeAdapter struct {
	mu           sync.RWMutex
	id           string
	store        *store.Store
	vault        *vault.Vault
	profile      types.BrokerProfile
	httpClient   *http.Client
	marketRouter *market.Router
	paper        *PaperBroker
}

func NewLocalBridgeAdapter(id string, st *store.Store, v *vault.Vault, router *market.Router, paper *PaperBroker, saved types.BrokerProfile) *LocalBridgeAdapter {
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
	if len(saved.Meta) > 0 {
		prof.Meta = make(map[string]string, len(saved.Meta))
		for k, val := range saved.Meta {
			prof.Meta[k] = val
		}
	}
	if saved.Mode != "" && saved.Mode != "paper" {
		if saved.Mode == "live_sync" {
			prof.Connected = true
			if saved.StatusMessage != "" {
				prof.StatusMessage = saved.StatusMessage
			}
		} else {
			// External direct broker (native_win32 / bridge): NEVER claim Connected=true on cold boot
			// until verified live in this process so users always see honest login/online status!
			prof.Connected = false
			prof.StatusMessage = "正在检测券商交易端登录在线状态..."
		}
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
		store:        st,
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
			ID:            "tencent",
			Name:          "腾讯自选股 / 腾讯财经 (免翻墙直连 · A股/港股/美股)",
			Category:      "CN_DIRECT",
			DirectChina:   true,
			Enabled:       true,
			Connected:     true,
			Mode:          "paper",
			Endpoint:      "http://127.0.0.1:18666",
			Capabilities:  []string{"免翻墙直连", "A股L5五档", "港美股直连", "QMT自动桥接", "全券商免客户端同步"},
			StatusMessage: "国内腾讯云直连行情已就绪，支持一键自动连接 QMT 或 3 秒免客户端实盘同步",
		}
	case "ths":
		return types.BrokerProfile{
			ID:            "ths",
			Name:          "同花顺 / 全国100+券商通用 (免翻墙 · 含国投/华泰/中信/东财)",
			Category:      "CN_DIRECT",
			DirectChina:   true,
			Enabled:       true,
			Connected:     true,
			Mode:          "paper",
			Endpoint:      "http://127.0.0.1:18668",
			Capabilities:  []string{"免翻墙直连", "全国100+券商通用", "国投/原安信专用适配", ".blk自选导入", "免客户端3秒同步"},
			StatusMessage: "国内同花顺/东财双路免翻墙直连已就绪，支持一键接入国投证券等全国全部券商",
		}
	case "mt4":
		return types.BrokerProfile{
			ID:            "mt4",
			Name:          "MetaTrader 4 (外汇 / 黄金 · 原生免Python直连)",
			Category:      "FOREX_CFD",
			DirectChina:   true,
			Enabled:       true,
			Connected:     false,
			Mode:          "bridge",
			Endpoint:      "http://127.0.0.1:18674",
			Capabilities:  []string{"原生免Python直连", "一键装EA", "XAUUSD后缀自适应", "双向多空", "魔术码隔离"},
			StatusMessage: "支持软件内一键自动安装插件并原生直连（无需 Python / 黑框）",
		}
	default:
		return types.BrokerProfile{
			ID:            "mt5",
			Name:          "MetaTrader 5 (外汇 / 黄金 · 原生免Python+高速双通道)",
			Category:      "FOREX_CFD",
			DirectChina:   true,
			Enabled:       true,
			Connected:     false,
			Mode:          "bridge",
			Endpoint:      "http://127.0.0.1:18675",
			Capabilities:  []string{"原生免Python直连", "一键装EA", "XAUUSD后缀自适应", "对冲/净额双模式"},
			StatusMessage: "支持软件内一键自动安装插件并原生直连（无需 Python / 黑框）",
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
	if len(a.profile.Meta) > 0 {
		cp := make(map[string]string, len(a.profile.Meta))
		for k, v := range a.profile.Meta {
			cp[k] = v
		}
		p.Meta = cp
	}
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
	if prof.AccountID != "" {
		a.profile.AccountID = prof.AccountID
	}
	if len(prof.Meta) > 0 {
		if a.profile.Meta == nil {
			a.profile.Meta = make(map[string]string)
		}
		for k, v := range prof.Meta {
			a.profile.Meta[k] = v
		}
	}
}

func (a *LocalBridgeAdapter) metaVal(key string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.profile.Meta == nil {
		return ""
	}
	return a.profile.Meta[key]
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
	label := ""
	commonDir := ""
	if a.profile.Meta != nil {
		label = a.profile.Meta["brokerLabel"]
		commonDir = a.profile.Meta["commonDir"]
	}
	a.mu.RUnlock()

	if mode == "live_sync" {
		acct, _ := a.getLiveSyncAccount()
		lat := time.Since(start).Milliseconds()
		if lat <= 0 {
			lat = 1
		}
		title := label
		if title == "" {
			title = a.profile.Name
		}
		msg := fmt.Sprintf("【%s】免客户端实盘持仓同步在线（独立 T+1 账本 · 净值 %.2f %s · 可用 %.2f）", title, acct.Equity, acct.Currency, acct.Cash)
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	// For Tencent & THS, test direct zero-VPN China live market feed AND (when configured in direct mode) live trading session!
	if a.id == "tencent" {
		quotes, err := a.marketRouter.Tencent.FetchQuotes(ctx, []string{"sh600519", "usAAPL"})
		lat := time.Since(start).Milliseconds()
		if err != nil || len(quotes) == 0 {
			a.setConnected(false, lat, fmt.Sprintf("腾讯直连行情探针失败: %v", err))
			return lat, "", fmt.Errorf("腾讯直连行情探针失败: %v", err)
		}
		q := quotes["sh600519"]
		msg := fmt.Sprintf("免翻墙直连成功！腾讯财经实时行情延迟 %dms（贵州茅台 %.2f）", lat, q.Price)
		if mode == "bridge" {
			if _, berr := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr != nil {
				failMsg := fmt.Sprintf("本地实盘桥接 %s 未在线（请启动并登录 miniQMT / 券商网关）", endpoint)
				a.setConnected(false, lat, failMsg)
				return lat, "", fmt.Errorf("%s: %w", failMsg, berr)
			}
			if acct, aerr := a.GetAccount(ctx); aerr != nil {
				failMsg := fmt.Sprintf("券商网关在线但尚未获取到实盘登录态：%v", aerr)
				a.setConnected(false, lat, failMsg)
				return lat, "", aerr
			} else {
				msg += fmt.Sprintf(" + 本地 QMT 实盘已登录（总资产 ¥%.2f）", acct.Equity)
			}
		} else if mode == "native_win32" {
			info := DetectNativeWin32BrokerFor(label)
			if !info.Found {
				failMsg := "未检测到已打开并登录的券商桌面交易端窗口"
				a.setConnected(false, lat, failMsg)
				return lat, "", fmt.Errorf("%s", failMsg)
			}
			acct, pos, nerr := NativeWin32ReadPortfolio(ctx, a.id, label)
			if nerr != nil {
				a.setConnected(false, lat, nerr.Error())
				return lat, "", nerr
			}
			msg += fmt.Sprintf(" + 原生直连已接管【%s】（总资产 ¥%.2f · %d 只持仓）", info.WindowTitle, acct.Equity, len(pos))
		}
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	if a.id == "ths" {
		q, err := a.marketRouter.THS.FetchQuote(ctx, "sh600519")
		lat := time.Since(start).Milliseconds()
		if err != nil || q.Price <= 0 {
			a.setConnected(false, lat, fmt.Sprintf("同花顺/国内行情探针失败: %v", err))
			return lat, "", fmt.Errorf("同花顺/国内行情探针失败: %v", err)
		}
		msg := fmt.Sprintf("免翻墙直连成功！同花顺/国内行情通道延迟 %dms（%s %.2f）", lat, q.DisplayName, q.Price)
		if mode == "native_win32" {
			info := DetectNativeWin32BrokerFor(label)
			if !info.Found {
				failMsg := "未检测到运行中的券商交易端窗口，请先打开并登录您的券商客户端或免费同花顺电脑版"
				a.setConnected(false, lat, failMsg)
				return lat, "", fmt.Errorf("%s", failMsg)
			}
			acct, pos, nerr := NativeWin32ReadPortfolio(ctx, a.id, label)
			if nerr != nil {
				a.setConnected(false, lat, nerr.Error())
				return lat, "", nerr
			}
			msg += fmt.Sprintf(" + 原生免Python直连已接管【%s】（总资产 ¥%.2f · %d 只实盘持仓）", info.WindowTitle, acct.Equity, len(pos))
		} else if mode == "bridge" {
			if _, berr := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); berr != nil {
				failMsg := fmt.Sprintf("券商实盘网关 %s 暂未在线，请确认 miniQMT / 券商客户端已启动并登录", endpoint)
				a.setConnected(false, lat, failMsg)
				return lat, "", fmt.Errorf("%s: %w", failMsg, berr)
			}
			if acct, aerr := a.GetAccount(ctx); aerr != nil {
				failMsg := fmt.Sprintf("券商网关在线，但未获取到实盘登录态：%v", aerr)
				a.setConnected(false, lat, failMsg)
				return lat, "", aerr
			} else {
				msg += fmt.Sprintf(" + 券商官方实盘接口已登录（总资产 ¥%.2f）", acct.Equity)
			}
		}
		a.setConnected(true, lat, msg)
		return lat, msg, nil
	}

	// MT4 / MT5: check HTTP bridge (+ live /account!) first, then check fresh Native Go Common/Files IPC!
	if raw, err := a.bridgeRequest(ctx, http.MethodGet, "/health", nil); err == nil {
		if acct, aerr := a.GetAccount(ctx); aerr == nil {
			lat := time.Since(start).Milliseconds()
			msg := fmt.Sprintf("%s 本地实盘桥接已连通 (%s · 净值 %.2f %s)，延迟 %dms，响应: %s", strings.ToUpper(a.id), endpoint, acct.Equity, acct.Currency, lat, strings.TrimSpace(string(raw)))
			a.setConnected(true, lat, msg)
			return lat, msg, nil
		}
	}

	if dir, ready := FindActiveMTCommonDir(a.id, commonDir); ready {
		if acct, _, ferr := ReadMTStateFromFile(a.id, dir); ferr == nil {
			lat := time.Since(start).Milliseconds()
			if lat <= 0 {
				lat = 1
			}
			msg := fmt.Sprintf("%s 原生免 Python 通道已连通！账户净值 %.2f %s（零额外进程 · 自动适配品种后缀）", strings.ToUpper(a.id), acct.Equity, acct.Currency)
			a.setConnected(true, lat, msg)
			return lat, msg, nil
		}
	}

	// Probe FX direct quote feed so user knows quotes work even before attaching EA
	q, qerr := a.marketRouter.CryptoFX.FetchForexQuote(ctx, "XAUUSD")
	lat := time.Since(start).Milliseconds()
	if qerr == nil && q.Price > 0 {
		msg := fmt.Sprintf("外汇/黄金实时行情已就绪 (XAUUSD %.2f, %dms)；%s 实盘尚未挂载 EA（点「一键自动安装插件并原生直连」即可免 Python 连通）",
			q.Price, lat, strings.ToUpper(a.id))
		a.setConnected(mode == "paper", lat, msg)
		if mode == "paper" {
			return lat, msg, nil
		}
		return lat, "", fmt.Errorf("%s 终端尚未登录或未挂载实时 EA", strings.ToUpper(a.id))
	}
	a.setConnected(false, lat, fmt.Sprintf("%s 本地通道未就绪", strings.ToUpper(a.id)))
	return lat, "", fmt.Errorf("%s 本地通道未就绪，请在「连接券商」点击一键自动安装插件并原生直连", strings.ToUpper(a.id))
}

func (a *LocalBridgeAdapter) SetConnectedState(ok bool, msg string) {
	a.setConnected(ok, 0, msg)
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
	commonDir := ""
	label := ""
	if a.profile.Meta != nil {
		commonDir = a.profile.Meta["commonDir"]
		label = a.profile.Meta["brokerLabel"]
	}
	a.mu.RUnlock()

	if mode == "paper" {
		acct, err := a.paper.GetAccount(ctx)
		acct.BrokerID = a.id
		acct.BrokerName = a.profile.Name + " [本地仿真托管]"
		return acct, err
	}
	if mode == "live_sync" {
		return a.getLiveSyncAccount()
	}
	if mode == "native_win32" {
		acct, _, err := NativeWin32ReadPortfolio(ctx, a.id, label)
		return acct, err
	}

	raw, err := a.bridgeRequest(ctx, http.MethodGet, "/account", nil)
	if err != nil {
		if a.id == "mt4" || a.id == "mt5" {
			if dir, ready := FindActiveMTCommonDir(a.id, commonDir); ready {
				if acct, _, ferr := ReadMTStateFromFile(a.id, dir); ferr == nil {
					return acct, nil
				}
			}
		}
		return types.AccountSnapshot{}, fmt.Errorf("%s 桥接获取账户失败: %w", strings.ToUpper(a.id), err)
	}
	var acct types.AccountSnapshot
	if err := json.Unmarshal(raw, &acct); err != nil {
		return types.AccountSnapshot{}, err
	}
	acct.BrokerID = a.id
	if lbl := a.metaVal("brokerLabel"); lbl != "" {
		acct.BrokerName = lbl
	} else {
		acct.BrokerName = a.profile.Name
	}
	acct.Mode = "bridge"
	acct.UpdatedAt = time.Now().UTC().Unix()
	return acct, nil
}

func (a *LocalBridgeAdapter) GetPositions(ctx context.Context) ([]types.Position, error) {
	a.mu.RLock()
	mode := a.profile.Mode
	commonDir := ""
	label := ""
	if a.profile.Meta != nil {
		commonDir = a.profile.Meta["commonDir"]
		label = a.profile.Meta["brokerLabel"]
	}
	a.mu.RUnlock()

	if mode == "paper" {
		return a.paper.GetPositions(ctx)
	}
	if mode == "live_sync" {
		return a.getLiveSyncPositions(), nil
	}
	if mode == "native_win32" {
		_, pos, err := NativeWin32ReadPortfolio(ctx, a.id, label)
		return pos, err
	}

	raw, err := a.bridgeRequest(ctx, http.MethodGet, "/positions", nil)
	if err != nil {
		if a.id == "mt4" || a.id == "mt5" {
			if dir, ready := FindActiveMTCommonDir(a.id, commonDir); ready {
				if _, pos, ferr := ReadMTStateFromFile(a.id, dir); ferr == nil {
					return pos, nil
				}
			}
		}
		return nil, err
	}
	var out []types.Position
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if a.id == "mt4" || a.id == "mt5" {
		for i := range out {
			rawSym := out[i].Symbol
			if canon := CanonicalFXSymbol(rawSym); canon != "" && !strings.EqualFold(canon, rawSym) {
				if out[i].DisplayName == "" {
					out[i].DisplayName = rawSym
				}
				out[i].Symbol = canon
			}
		}
	}
	return out, nil
}

func (a *LocalBridgeAdapter) PlaceOrder(ctx context.Context, req types.OrderRequest, refPrice float64) (types.Order, error) {
	a.mu.RLock()
	mode := a.profile.Mode
	commonDir := ""
	webhook := ""
	brokerLabel := a.profile.Name
	if a.profile.Meta != nil {
		commonDir = a.profile.Meta["commonDir"]
		webhook = a.profile.Meta["webhookUrl"]
		if lbl := a.profile.Meta["brokerLabel"]; lbl != "" {
			brokerLabel = lbl
		}
	}
	a.mu.RUnlock()

	if mode == "paper" {
		ord, err := a.paper.PlaceOrder(ctx, req, refPrice)
		if err == nil {
			ord.BrokerID = a.id
		}
		return ord, err
	}
	if mode == "live_sync" {
		ord, err := a.placeLiveSyncOrder(req, refPrice)
		if err == nil && webhook != "" {
			DispatchWebhookAlert(webhook, brokerLabel, ord)
		}
		return ord, err
	}
	if mode == "native_win32" {
		return NativeWin32PlaceOrder(ctx, a.id, req, refPrice)
	}

	reqCopy := req
	if reqCopy.Price <= 0 && refPrice > 0 {
		reqCopy.Price = refPrice
	}
	raw, err := a.bridgeRequest(ctx, http.MethodPost, "/order", reqCopy)
	if err != nil {
		if a.id == "mt4" || a.id == "mt5" {
			if dir, ready := FindActiveMTCommonDir(a.id, commonDir); ready {
				return PlaceMTOrderViaFile(ctx, a.id, dir, reqCopy)
			}
		}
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
	if a.id == "mt4" || a.id == "mt5" {
		if canon := CanonicalFXSymbol(ord.Symbol); canon != "" {
			ord.Symbol = canon
		}
	}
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
	commonDir := ""
	if a.profile.Meta != nil {
		commonDir = a.profile.Meta["commonDir"]
	}
	a.mu.RUnlock()
	if mode == "paper" {
		return a.paper.CancelOrder(ctx, symbol, orderID)
	}
	if mode == "live_sync" {
		return nil
	}
	if mode == "native_win32" {
		return NativeWin32CancelOrder(ctx, a.id, symbol, orderID)
	}
	_, err := a.bridgeRequest(ctx, http.MethodPost, "/cancel", map[string]string{
		"symbol":  symbol,
		"orderId": orderID,
	})
	if err != nil && (a.id == "mt4" || a.id == "mt5") {
		if dir, ready := FindActiveMTCommonDir(a.id, commonDir); ready {
			return CancelMTOrderViaFile(ctx, a.id, dir, orderID)
		}
	}
	return err
}

// --- Isolated Zero-Plugin Real-Account Sync Ledger (live_sync) ---

func (a *LocalBridgeAdapter) getLiveSyncAccount() (types.AccountSnapshot, error) {
	snap := a.store.Snapshot()
	if acct, ok := snap.LiveSyncAccounts[a.id]; ok {
		return acct, nil
	}
	currency := "CNY"
	if a.id == "mt4" || a.id == "mt5" {
		currency = "USD"
	}
	lbl := a.metaVal("brokerLabel")
	if lbl == "" {
		lbl = a.profile.Name
	}
	return types.AccountSnapshot{
		BrokerID:      a.id,
		BrokerName:    lbl + " [免客户端实盘同步]",
		Mode:          "live_sync",
		Currency:      currency,
		InitialEquity: 100000,
		Cash:          100000,
		Equity:        100000,
		PeakEquity:    100000,
		BuyingPower:   100000,
		UpdatedAt:     time.Now().UTC().Unix(),
	}, nil
}

func (a *LocalBridgeAdapter) getLiveSyncPositions() []types.Position {
	snap := a.store.Snapshot()
	posMap := snap.LiveSyncPositions[a.id]
	if len(posMap) == 0 {
		return []types.Position{}
	}
	todayCN := shanghaiTodayStr()
	out := make([]types.Position, 0, len(posMap))
	for _, p := range posMap {
		if math.Abs(p.Quantity) < 1e-8 {
			continue
		}
		if p.Market == types.MarketCNStock && p.LastBuyDay != "" && p.LastBuyDay != todayCN {
			p.AvailableQty = p.Quantity
		}
		out = append(out, p)
	}
	return out
}

func (a *LocalBridgeAdapter) placeLiveSyncOrder(req types.OrderRequest, refPrice float64) (types.Order, error) {
	fillPx := refPrice
	if fillPx <= 0 {
		fillPx = req.Price
	}
	if fillPx <= 0 {
		return types.Order{}, fmt.Errorf("缺少有效行情参考价，无法同步实盘成交")
	}
	qty := req.Quantity
	if qty <= 0 {
		return types.Order{}, fmt.Errorf("委托数量必须大于 0")
	}

	commRate := 0.00025
	stampDuty := 0.0
	if req.Market == types.MarketCNStock {
		if req.Side == types.SideSell {
			stampDuty = 0.0005
		}
	} else if req.Market == types.MarketHKStock {
		commRate = 0.0005
		stampDuty = 0.001
	} else {
		commRate = 0.0004
	}
	notional := fillPx * qty
	fee := notional * (commRate + stampDuty)
	if req.Market == types.MarketCNStock && fee < 5.0 {
		fee = 5.0
	}

	todayCN := shanghaiTodayStr()
	now := time.Now().UTC().Unix()
	symKey := strings.ToLower(req.Symbol)
	var execErr error

	_ = a.store.Update(func(st *store.PersistedState) {
		if st.LiveSyncAccounts == nil {
			st.LiveSyncAccounts = make(map[string]types.AccountSnapshot)
		}
		if st.LiveSyncPositions == nil {
			st.LiveSyncPositions = make(map[string]map[string]types.Position)
		}
		acct, exists := st.LiveSyncAccounts[a.id]
		if !exists {
			acct, _ = a.getLiveSyncAccount()
		}
		posMap := st.LiveSyncPositions[a.id]
		if posMap == nil {
			posMap = make(map[string]types.Position)
			st.LiveSyncPositions[a.id] = posMap
		}

		pos, hasPos := posMap[symKey]
		if hasPos && pos.Market == types.MarketCNStock && pos.LastBuyDay != "" && pos.LastBuyDay != todayCN {
			pos.AvailableQty = pos.Quantity
		}

		if req.Side == types.SideBuy {
			cost := notional + fee
			if acct.Cash < cost-0.01 {
				execErr = fmt.Errorf("实盘同步账户可用资金不足（需 %.2f，可用 %.2f）", cost, acct.Cash)
				return
			}
			acct.Cash -= cost
			prevQty := pos.Quantity
			prevAvail := pos.AvailableQty
			newQty := prevQty + qty
			avg := fillPx
			if prevQty > 0 {
				avg = (pos.AvgCost*prevQty + fillPx*qty) / newQty
			}
			// A-share T+1: newly bought shares are locked until next trading day, while pre-existing shares stay sellable!
			avail := newQty
			if req.Market == types.MarketCNStock {
				avail = prevAvail
			}
			posMap[symKey] = types.Position{
				BrokerID:     a.id,
				Symbol:       req.Symbol,
				Market:       req.Market,
				Quantity:     newQty,
				AvailableQty: avail,
				AvgCost:      avg,
				CurrentPrice: fillPx,
				MarketValue:  newQty * fillPx,
				OpenedAt:     now,
				LastBuyDay:   todayCN,
			}
		} else {
			if !hasPos || pos.Quantity < qty-1e-6 {
				execErr = fmt.Errorf("实盘同步账户持仓不足（欲卖 %.2f，持有 %.2f）", qty, pos.Quantity)
				return
			}
			if req.Market == types.MarketCNStock && pos.AvailableQty < qty-1e-6 {
				execErr = fmt.Errorf("A股 T+1 限制：今日可用卖出数量 %.0f 股，不足 %.0f 股", pos.AvailableQty, qty)
				return
			}
			proceeds := notional - fee
			acct.Cash += proceeds
			realized := (fillPx - pos.AvgCost) * qty - fee
			acct.RealizedPnL += realized
			remQty := pos.Quantity - qty
			remAvail := math.Max(0, pos.AvailableQty-qty)
			if remQty < 1e-6 {
				delete(posMap, symKey)
			} else {
				pos.Quantity = remQty
				pos.AvailableQty = remAvail
				pos.CurrentPrice = fillPx
				pos.MarketValue = remQty * fillPx
				posMap[symKey] = pos
			}
		}

		mv := 0.0
		unreal := 0.0
		for k, p := range posMap {
			if p.CurrentPrice <= 0 {
				p.CurrentPrice = p.AvgCost
			}
			p.MarketValue = p.Quantity * p.CurrentPrice
			p.UnrealizedPnL = (p.CurrentPrice - p.AvgCost) * p.Quantity
			posMap[k] = p
			mv += p.MarketValue
			unreal += p.UnrealizedPnL
		}
		acct.MarketValue = mv
		acct.UnrealizedPnL = unreal
		acct.Equity = acct.Cash + mv
		acct.BuyingPower = acct.Cash
		if acct.Equity > acct.PeakEquity {
			acct.PeakEquity = acct.Equity
		}
		if acct.PeakEquity > 0 {
			acct.DrawdownPct = math.Max(0, (acct.PeakEquity-acct.Equity)/acct.PeakEquity*100.0)
		}
		acct.UpdatedAt = now
		st.LiveSyncAccounts[a.id] = acct
	})

	if execErr != nil {
		return types.Order{}, execErr
	}
	return types.Order{
		ID:            fmt.Sprintf("SYNC-%s-%d", strings.ToUpper(a.id), time.Now().UnixNano()),
		ClientOrderID: req.ClientOrderID,
		BrokerID:      a.id,
		Symbol:        req.Symbol,
		Market:        req.Market,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      qty,
		FilledQty:     qty,
		Price:         fillPx,
		AvgFillPrice:  fillPx,
		Commission:    fee,
		StopLoss:      req.StopLoss,
		TakeProfit:    req.TakeProfit,
		Status:        types.OrderFilled,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		AISummary:     req.AISummary,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func shanghaiTodayStr() string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02")
	}
	return time.Now().In(loc).Format("2006-01-02")
}
