package broker

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// Registry manages all 8 institutional brokers and enforces Risk Guardian validation on every single order.
type Registry struct {
	mu          sync.RWMutex
	execLocksMu sync.Mutex
	execLocks   map[string]*sync.Mutex
	store       *store.Store
	vault       *vault.Vault
	router      *market.Router
	guardian    *risk.Guardian
	Paper       *PaperBroker
	supervisor  *BridgeSupervisor
	adapters    map[string]Adapter
}

func NewRegistry(st *store.Store, v *vault.Vault, router *market.Router, guardian *risk.Guardian) *Registry {
	paper := NewPaperBroker(st)
	snap := st.Snapshot()
	saved := snap.BrokerProfiles

	reg := &Registry{
		execLocks:  make(map[string]*sync.Mutex),
		store:      st,
		vault:      v,
		router:     router,
		guardian:   guardian,
		Paper:      paper,
		supervisor: NewBridgeSupervisor(st.DataDir()),
		adapters:   make(map[string]Adapter),
	}

	reg.adapters["paper"] = paper
	reg.adapters["tencent"] = NewLocalBridgeAdapter("tencent", st, v, router, paper, saved["tencent"])
	reg.adapters["ths"] = NewLocalBridgeAdapter("ths", st, v, router, paper, saved["ths"])
	reg.adapters["mt4"] = NewLocalBridgeAdapter("mt4", st, v, router, paper, saved["mt4"])
	reg.adapters["mt5"] = NewLocalBridgeAdapter("mt5", st, v, router, paper, saved["mt5"])
	reg.adapters["binance"] = NewBinanceAdapter(v, saved["binance"])
	reg.adapters["okx"] = NewOKXAdapter(v, saved["okx"])
	reg.adapters["bybit"] = NewBybitAdapter(v, saved["bybit"])
	reg.adapters["alpaca"] = NewAlpacaAdapter(v, saved["alpaca"])

	// Seed persisted Win32 stock holdings cache on cold startup so background reads stay 100% silent
	for _, cnID := range []string{"ths", "tencent"} {
		if cachedAcct, ok := snap.LastDirectAccounts[cnID]; ok {
			SeedNativeWin32Cache(cnID, cachedAcct, snap.LastDirectPositions[cnID])
		}
	}

	// Apply proxy to market crypto router if binance, okx, or bybit has one configured
	for _, cid := range []string{"binance", "okx", "bybit"} {
		if bp, ok := saved[cid]; ok && bp.ProxyURL != "" {
			router.CryptoFX.SetProxy(bp.ProxyURL)
			break
		}
	}
	return reg
}

func (r *Registry) SetEmbeddedBridges(files map[string]string) {
	if r.supervisor != nil {
		r.supervisor.SetEmbedded(files)
	}
}

func (r *Registry) StopManagedBridges() {
	if r.supervisor != nil {
		r.supervisor.StopAll()
	}
}

func (r *Registry) Get(id string) (Adapter, error) {
	if id == "" {
		id = "paper"
	}
	r.mu.RLock()
	a, ok := r.adapters[id]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown broker id: %s", id)
	}
	return a, nil
}

func (r *Registry) ListProfiles() []types.BrokerProfile {
	order := []string{"tencent", "ths", "mt4", "mt5", "binance", "okx", "bybit", "alpaca", "paper"}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]types.BrokerProfile, 0, len(r.adapters))
	seen := make(map[string]bool)
	for _, id := range order {
		if a, ok := r.adapters[id]; ok {
			out = append(out, a.Profile())
			seen[id] = true
		}
	}
	var extra []string
	for id := range r.adapters {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		out = append(out, r.adapters[id].Profile())
	}
	return out
}

type BrokerUpdatePayload struct {
	Enabled    bool              `json:"enabled"`
	Mode       string            `json:"mode"`
	Endpoint   string            `json:"endpoint"`
	ProxyURL   string            `json:"proxyUrl"`
	AccountID  string            `json:"accountId"`
	APIKey     string            `json:"apiKey,omitempty"`
	APISecret  string            `json:"apiSecret,omitempty"`
	Passphrase string            `json:"passphrase,omitempty"`
	Meta       map[string]string `json:"meta,omitempty"`
}

func (r *Registry) Configure(id string, p BrokerUpdatePayload) (types.BrokerProfile, error) {
	a, err := r.Get(id)
	if err != nil {
		return types.BrokerProfile{}, err
	}
	if strings.TrimSpace(p.APIKey) != "" {
		if err := r.vault.Set("broker."+id+".apiKey", strings.TrimSpace(p.APIKey)); err != nil {
			return types.BrokerProfile{}, err
		}
	}
	if strings.TrimSpace(p.APISecret) != "" {
		if err := r.vault.Set("broker."+id+".apiSecret", strings.TrimSpace(p.APISecret)); err != nil {
			return types.BrokerProfile{}, err
		}
	}
	if strings.TrimSpace(p.Passphrase) != "" {
		if err := r.vault.Set("broker."+id+".passphrase", strings.TrimSpace(p.Passphrase)); err != nil {
			return types.BrokerProfile{}, err
		}
	}

	prof := types.BrokerProfile{
		ID:        id,
		Enabled:   p.Enabled,
		Mode:      p.Mode,
		Endpoint:  strings.TrimSpace(p.Endpoint),
		ProxyURL:  strings.TrimSpace(p.ProxyURL),
		AccountID: strings.TrimSpace(p.AccountID),
		Meta:      p.Meta,
	}

	switch ad := a.(type) {
	case *BinanceAdapter:
		ad.UpdateProfile(prof)
		r.router.CryptoFX.SetProxy(prof.ProxyURL)
	case *OKXAdapter:
		ad.UpdateProfile(prof)
		r.router.CryptoFX.SetProxy(prof.ProxyURL)
	case *BybitAdapter:
		ad.UpdateProfile(prof)
		r.router.CryptoFX.SetProxy(prof.ProxyURL)
	case *AlpacaAdapter:
		ad.UpdateProfile(prof)
	case *LocalBridgeAdapter:
		ad.UpdateProfile(prof)
	}

	updated := a.Profile()
	_ = r.store.Update(func(st *store.PersistedState) {
		if st.BrokerProfiles == nil {
			st.BrokerProfiles = make(map[string]types.BrokerProfile)
		}
		st.BrokerProfiles[id] = updated
	})
	r.store.AppendAudit("INFO", "BROKER", fmt.Sprintf("已更新交易接口配置：%s (%s)", updated.Name, updated.Mode), "")
	return updated, nil
}

// IsDirectExternalBroker returns true if prof represents a configured external direct broker
// (including Alpaca Paper API with an API key, as well as live/testnet/futures/bridge/native_win32).
func IsDirectExternalBroker(prof types.BrokerProfile) bool {
	if prof.ID == "" || strings.EqualFold(prof.ID, "paper") {
		return false
	}
	switch prof.Mode {
	case "live", "testnet", "futures", "futures_testnet", "bridge", "native_win32":
		if (prof.ID == "mt4" || prof.ID == "mt5") && !prof.Connected && len(prof.Meta) == 0 && prof.AccountID == "" {
			return false
		}
		if (prof.ID == "binance" || prof.ID == "okx" || prof.ID == "bybit") && !prof.Enabled && !prof.HasAPIKey && !prof.Connected {
			return false
		}
		return true
	case "paper":
		return strings.EqualFold(prof.ID, "alpaca") && prof.HasAPIKey
	default:
		return false
	}
}

// IsConfiguredRealBroker returns true if the user has logged into or configured this non-paper broker
// (including direct external brokers AND zero-client live_sync accounts), excluding unconfigured defaults.
func IsConfiguredRealBroker(prof types.BrokerProfile) bool {
	if prof.ID == "" || strings.EqualFold(prof.ID, "paper") {
		return false
	}
	if prof.Mode == "live_sync" {
		return true
	}
	return IsDirectExternalBroker(prof)
}

// PersistAdapterState saves the adapter's current runtime profile (including Connected, LatencyMs & StatusMessage)
// into state.json so post-update restarts retain the exact broker connection state and label.
func (r *Registry) PersistAdapterState(id string) types.BrokerProfile {
	bid := strings.ToLower(strings.TrimSpace(id))
	if bid == "" || bid == "paper" {
		return types.BrokerProfile{}
	}
	a, err := r.Get(bid)
	if err != nil {
		return types.BrokerProfile{}
	}
	prof := a.Profile()
	_ = r.store.Update(func(st *store.PersistedState) {
		if st.BrokerProfiles == nil {
			st.BrokerProfiles = make(map[string]types.BrokerProfile)
		}
		st.BrokerProfiles[bid] = prof
	})
	return prof
}

// MarkDisconnected flips a live broker adapter's Connected state to false when login/heartbeat drops
// while preserving its Mode, Endpoint, Meta, and offline cached portfolio snapshot.
func (r *Registry) MarkDisconnected(id, reason string) types.BrokerProfile {
	bid := strings.ToLower(strings.TrimSpace(id))
	if bid == "" || bid == "paper" {
		return types.BrokerProfile{}
	}
	a, err := r.Get(bid)
	if err != nil {
		return types.BrokerProfile{}
	}
	if a.Profile().Mode == "live_sync" {
		return a.Profile()
	}
	msg := strings.TrimSpace(reason)
	if msg == "" {
		msg = "实盘连接暂未在线，等待券商客户端登录或恢复连接"
	}
	switch ad := a.(type) {
	case *LocalBridgeAdapter:
		ad.SetConnectedState(false, msg)
	case *BinanceAdapter:
		ad.SetConnectedState(false, msg)
	case *OKXAdapter:
		ad.SetConnectedState(false, msg)
	case *BybitAdapter:
		ad.SetConnectedState(false, msg)
	case *AlpacaAdapter:
		ad.SetConnectedState(false, msg)
	}
	return r.PersistAdapterState(bid)
}

// MarkConnected flips a live broker adapter's Connected state to true after a verified live GetAccount/TestConnectivity pass.
func (r *Registry) MarkConnected(id, msg string) types.BrokerProfile {
	bid := strings.ToLower(strings.TrimSpace(id))
	if bid == "" || bid == "paper" {
		return types.BrokerProfile{}
	}
	a, err := r.Get(bid)
	if err != nil {
		return types.BrokerProfile{}
	}
	switch ad := a.(type) {
	case *LocalBridgeAdapter:
		ad.SetConnectedState(true, msg)
	case *BinanceAdapter:
		ad.SetConnectedState(true, msg)
	case *OKXAdapter:
		ad.SetConnectedState(true, msg)
	case *BybitAdapter:
		ad.SetConnectedState(true, msg)
	case *AlpacaAdapter:
		ad.SetConnectedState(true, msg)
	}
	return r.PersistAdapterState(bid)
}

func (r *Registry) brokerExecLock(brokerID string) *sync.Mutex {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = "paper"
	}
	r.execLocksMu.Lock()
	defer r.execLocksMu.Unlock()
	if r.execLocks == nil {
		r.execLocks = make(map[string]*sync.Mutex)
	}
	lk, ok := r.execLocks[bid]
	if !ok {
		lk = &sync.Mutex{}
		r.execLocks[bid] = lk
	}
	return lk
}

// CacheLivePortfolio stores the latest verified real-broker AccountSnapshot and Positions into durable storage.
func (r *Registry) CacheLivePortfolio(id string, acct *types.AccountSnapshot, positions []types.Position) {
	bid := strings.ToLower(strings.TrimSpace(id))
	if bid == "" || bid == "paper" {
		return
	}
	if acct != nil && acct.Equity > 0 {
		enriched := r.EnrichLiveAccountMetrics(bid, *acct)
		acct = &enriched
	}
	r.store.CacheDirectPortfolio(bid, acct, positions)
}

// EnrichLiveAccountMetrics tracks persistent per-broker PeakEquity & CST day-start equity so Guardian
// daily-loss and max-drawdown circuit breakers actively protect EVERY live broker (Binance/OKX/Bybit/Alpaca/THS/MT4/MT5)!
func (r *Registry) EnrichLiveAccountMetrics(brokerID string, acct types.AccountSnapshot) types.AccountSnapshot {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" || acct.Equity <= 0 {
		return acct
	}
	todayKey := market.CurrentTradingDayKey(time.Now().UTC())
	var peak, dayStart float64
	_ = r.store.Update(func(st *store.PersistedState) {
		if st.BrokerPeakEquity == nil {
			st.BrokerPeakEquity = make(map[string]float64)
		}
		if st.BrokerDayStart == nil {
			st.BrokerDayStart = make(map[string]float64)
		}
		if st.BrokerDayKey != todayKey {
			st.BrokerDayKey = todayKey
			st.BrokerDayStart = make(map[string]float64)
		}
		peak = st.BrokerPeakEquity[bid]
		if acct.PeakEquity > peak {
			peak = acct.PeakEquity
		}
		if acct.Equity > peak {
			peak = acct.Equity
		}
		st.BrokerPeakEquity[bid] = peak

		dayStart = st.BrokerDayStart[bid]
		if dayStart <= 0 {
			if acct.InitialEquity > 0 && bid == "alpaca" {
				dayStart = acct.InitialEquity
			} else {
				dayStart = acct.Equity
			}
			st.BrokerDayStart[bid] = dayStart
		}
	})
	acct.PeakEquity = peak
	if peak > 0 && acct.Equity < peak {
		dd := (peak - acct.Equity) / peak * 100.0
		if dd > acct.DrawdownPct {
			acct.DrawdownPct = dd
		}
	}
	if dayStart > 0 && acct.TodayPnLPct == 0 && acct.TodayPnL == 0 {
		acct.TodayPnL = acct.Equity - dayStart
		acct.TodayPnLPct = (acct.TodayPnL / dayStart) * 100.0
	}
	return acct
}

// ExecuteGuardedOrder runs non-bypassable Pre-Trade Risk Guardian validation BEFORE submitting to any broker,
// serialized per brokerID so concurrent bots can never double-spend available cash or double-open positions.
func (r *Registry) ExecuteGuardedOrder(ctx context.Context, req types.OrderRequest) (types.Order, types.RiskCheckResult, error) {
	if req.BrokerID == "" {
		req.BrokerID = "paper"
	}
	if req.Market == "" {
		req.Market = market.ClassifySymbol(req.Symbol)
	}
	if req.Type == "" {
		req.Type = types.OrderMarket
	}
	adapter, err := r.Get(req.BrokerID)
	if err != nil {
		return types.Order{}, types.RiskCheckResult{RejectCode: "BROKER_NOT_FOUND", RejectReason: err.Error()}, err
	}

	if !req.DryRun {
		execLock := r.brokerExecLock(req.BrokerID)
		execLock.Lock()
		defer execLock.Unlock()
	}

	// Fetch fresh live quote for fat-finger & notional validation
	preferredSrc := ""
	if req.BrokerID == "tencent" || req.BrokerID == "ths" || req.BrokerID == "binance" || req.BrokerID == "okx" {
		preferredSrc = req.BrokerID
	}
	q, _ := r.router.GetQuote(ctx, req.Symbol, preferredSrc)
	// CRITICAL SAFETY: NEVER submit real-broker orders using synthetic offline_sim fallback quotes!
	// Automated bots (BotID != "") and any order without an explicit reference price (req.Price <= 0)
	// must fail closed when live market data is unavailable.
	if !strings.EqualFold(req.BrokerID, "paper") && q.Source == "offline_sim" && (req.Price <= 0 || strings.TrimSpace(req.BotID) != "") {
		reason := fmt.Sprintf("实时行情源暂不可用（%s 返回离线仿真价），已拒绝向实盘账户提交委托", req.Symbol)
		res := types.RiskCheckResult{Allowed: false, RejectCode: "MARKET_DATA_OFFLINE", RejectReason: reason}
		r.store.AppendAudit("RISK", "RISK", fmt.Sprintf("拦截离线假价发单 %s %s", req.Side, req.Symbol), reason)
		return types.Order{
			BrokerID:     req.BrokerID,
			Symbol:       req.Symbol,
			Market:       req.Market,
			Side:         req.Side,
			Type:         req.Type,
			Quantity:     req.Quantity,
			Price:        req.Price,
			Status:       types.OrderRejected,
			ErrorMessage: reason,
			CreatedAt:    types.NowUnix(),
			UpdatedAt:    types.NowUnix(),
		}, res, fmt.Errorf("MARKET_DATA_OFFLINE: %s", reason)
	}
	lastPrice := q.Price
	if q.Source == "offline_sim" && req.Price > 0 {
		lastPrice = req.Price
	}
	if lastPrice <= 0 {
		lastPrice = req.Price
	}

	acct, err := adapter.GetAccount(ctx)
	if err != nil {
		r.MarkDisconnected(req.BrokerID, err.Error())
		return types.Order{}, types.RiskCheckResult{RejectCode: "ACCOUNT_FETCH_ERROR", RejectReason: err.Error()}, err
	}
	acct = r.EnrichLiveAccountMetrics(req.BrokerID, acct)

	// CRITICAL SAFETY: Fail closed if GetPositions errors out! Never treat an unreadable position table as curPos == nil / 0 qty.
	positions, perr := adapter.GetPositions(ctx)
	if perr != nil {
		reason := fmt.Sprintf("无法确认当前实盘持仓，已安全拦截委托以防重复下单：%v", perr)
		res := types.RiskCheckResult{Allowed: false, RejectCode: "POSITIONS_FETCH_ERROR", RejectReason: reason}
		r.store.AppendAudit("RISK", "RISK", fmt.Sprintf("持仓读取异常拦截 %s %s", req.Side, req.Symbol), reason)
		return types.Order{
			BrokerID:     req.BrokerID,
			Symbol:       req.Symbol,
			Market:       req.Market,
			Side:         req.Side,
			Type:         req.Type,
			Quantity:     req.Quantity,
			Price:        lastPrice,
			Status:       types.OrderRejected,
			ErrorMessage: reason,
			CreatedAt:    types.NowUnix(),
			UpdatedAt:    types.NowUnix(),
		}, res, fmt.Errorf("POSITIONS_FETCH_ERROR: %s", reason)
	}

	var curPos *types.Position
	reqCanon := market.CanonicalSymbol(req.Symbol, req.Market)
	for i := range positions {
		if market.CanonicalSymbol(positions[i].Symbol, positions[i].Market) == reqCanon {
			cp := positions[i]
			curPos = &cp
			break
		}
	}

	// Deduct recent (<45s) in-flight OrderSubmitted BUY notional on external brokers so back-to-back multi-bot
	// cycles never overspend BuyingPower before the desktop client / gateway updates its cash ledger.
	if !strings.EqualFold(req.BrokerID, "paper") && req.Side == types.SideBuy {
		nowUnix := types.NowUnix()
		snapOrders := r.store.Snapshot().Orders
		reserved := 0.0
		for _, o := range snapOrders {
			if !strings.EqualFold(o.BrokerID, req.BrokerID) || o.Side != types.SideBuy {
				continue
			}
			if o.Status != types.OrderSubmitted && o.Status != types.OrderPartial {
				continue
			}
			if nowUnix-o.CreatedAt > 45 {
				continue
			}
			refPx := o.Price
			if refPx <= 0 {
				refPx = o.AvgFillPrice
			}
			if refPx > 0 && o.Quantity > 0 {
				reserved += o.Quantity * types.GuardianUnitNotional(o.Market, o.Symbol, o.BrokerID, refPx)
			}
		}
		if reserved > 0 {
			if acct.BuyingPower > 0 {
				acct.BuyingPower = max(0, acct.BuyingPower-reserved)
			} else if acct.Cash > 0 {
				acct.BuyingPower = max(0, acct.Cash-reserved)
			}
		}
	}

	if req.Market == types.MarketCNStock && req.Type == types.OrderLimit && req.Price > 0 && q.PrevClose > 0 && q.Source != "offline_sim" {
		if ok, _, _, reason := risk.CheckCNPriceLimit(req.Symbol, req.Price, q.PrevClose); !ok {
			res := types.RiskCheckResult{Allowed: false, RejectCode: "RISK_CN_PRICE_LIMIT", RejectReason: reason}
			r.store.AppendAudit("RISK", "RISK", fmt.Sprintf("风控拦截 %s %s %.0f (RISK_CN_PRICE_LIMIT)", req.Side, req.Symbol, req.Quantity), reason)
			return types.Order{
				BrokerID:     req.BrokerID,
				Symbol:       req.Symbol,
				Market:       req.Market,
				Side:         req.Side,
				Type:         req.Type,
				Quantity:     req.Quantity,
				Price:        req.Price,
				Status:       types.OrderRejected,
				ErrorMessage: reason,
				CreatedAt:    types.NowUnix(),
				UpdatedAt:    types.NowUnix(),
			}, res, fmt.Errorf("RISK_CN_PRICE_LIMIT: %s", reason)
		}
	}

	riskRes := r.guardian.Validate(req, acct, curPos, lastPrice)
	if !riskRes.Allowed {
		r.store.AppendAudit("RISK", "RISK", fmt.Sprintf("风控拦截 %s %s %.4f (%s)", req.Side, req.Symbol, req.Quantity, riskRes.RejectCode), riskRes.RejectReason)
		return types.Order{
			BrokerID:     req.BrokerID,
			Symbol:       req.Symbol,
			Market:       req.Market,
			Side:         req.Side,
			Type:         req.Type,
			Quantity:     req.Quantity,
			Price:        lastPrice,
			Status:       types.OrderRejected,
			ErrorMessage: riskRes.RejectReason,
			CreatedAt:    types.NowUnix(),
			UpdatedAt:    types.NowUnix(),
		}, riskRes, fmt.Errorf("%s: %s", riskRes.RejectCode, riskRes.RejectReason)
	}

	req.Quantity = riskRes.NormalizedQty
	if req.DryRun {
		return types.Order{
			ID:        "DRY-RUN-OK",
			BrokerID:  req.BrokerID,
			Symbol:    req.Symbol,
			Market:    req.Market,
			Side:      req.Side,
			Type:      req.Type,
			Quantity:  req.Quantity,
			Price:     lastPrice,
			Status:    types.OrderNew,
			Reason:    "风控预检通过（Dry-Run 模拟未实际发单）",
			CreatedAt: types.NowUnix(),
			UpdatedAt: types.NowUnix(),
		}, riskRes, nil
	}

	sideCN := "买入"
	if req.Side == types.SideSell {
		sideCN = "卖出"
	}
	ord, err := adapter.PlaceOrder(ctx, req, lastPrice)
	if err != nil {
		r.store.AppendAudit("ERROR", "ORDER", fmt.Sprintf("委托失败 %s %s：%v", sideCN, req.Symbol, err), req.Reason)
		return ord, riskRes, err
	}

	// Non-paper brokers still record executed/rejected orders into local audit trail & order log
	if req.BrokerID != "paper" {
		_ = r.store.Update(func(st *store.PersistedState) {
			st.Orders = append([]types.Order{ord}, st.Orders...)
			if len(st.Orders) > 500 {
				st.Orders = st.Orders[:500]
			}
		})
	}
	brokerCN := adapter.Profile().Name
	if req.BrokerID == "paper" {
		brokerCN = "模拟盘"
	} else if brokerCN == "" {
		brokerCN = strings.ToUpper(req.BrokerID)
	}
	if ord.Status == types.OrderRejected || ord.Status == types.OrderCanceled {
		detail := strings.TrimSpace(ord.ErrorMessage)
		if detail == "" {
			detail = strings.TrimSpace(ord.Reason)
		}
		if detail == "" {
			detail = string(ord.Status)
		}
		r.store.AppendAudit("ERROR", "ORDER",
			fmt.Sprintf("[%s] 委托未成交（%s）%s %s 数量 %.4f：%s", brokerCN, ord.Status, sideCN, req.Symbol, req.Quantity, detail),
			req.Reason)
		return ord, riskRes, fmt.Errorf("券商未接受该笔委托 (%s): %s", ord.Status, detail)
	}
	statusCN := "委托已提交"
	switch ord.Status {
	case types.OrderFilled:
		statusCN = "已成交"
	case types.OrderPartial:
		statusCN = "部分成交"
	}
	dispPx := ord.AvgFillPrice
	if dispPx <= 0 {
		dispPx = ord.Price
	}
	if dispPx <= 0 {
		dispPx = lastPrice
	}
	r.store.AppendAudit("TRADE", "ORDER",
		fmt.Sprintf("[%s] %s %s 数量 %.4f @ %.4f（%s）", brokerCN, sideCN, req.Symbol, ord.Quantity, dispPx, statusCN),
		req.Reason)
	return ord, riskRes, nil
}

// CancelOrder cancels a single open/submitted order on its broker and marks it CANCELED in local order history.
func (r *Registry) CancelOrder(ctx context.Context, brokerID, symbol, orderID string) (types.Order, error) {
	oid := strings.TrimSpace(orderID)
	if oid == "" {
		return types.Order{}, fmt.Errorf("缺少订单编号，无法撤单")
	}
	snap := r.store.Snapshot()
	var found types.Order
	hasFound := false
	for _, o := range snap.Orders {
		if o.ID == oid {
			found = o
			hasFound = true
			break
		}
	}
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" && hasFound {
		bid = strings.ToLower(strings.TrimSpace(found.BrokerID))
	}
	if bid == "" {
		bid = "paper"
	}
	sym := strings.TrimSpace(symbol)
	if sym == "" && hasFound {
		sym = found.Symbol
	}

	if hasFound && found.Status == types.OrderFilled {
		return found, fmt.Errorf("该笔订单已全部成交，无法撤单（可直接点「平掉这笔」或「卖出平仓」）")
	}
	if hasFound && found.Status == types.OrderCanceled {
		return found, nil
	}

	ad, err := r.Get(bid)
	if err != nil {
		return types.Order{}, err
	}
	if err := ad.CancelOrder(ctx, sym, oid); err != nil {
		r.store.AppendAudit("ERROR", "ORDER", fmt.Sprintf("撤单失败 %s (%s)：%v", sym, oid, err), "")
		return types.Order{}, err
	}

	now := types.NowUnix()
	var updated types.Order
	_ = r.store.Update(func(st *store.PersistedState) {
		for i := range st.Orders {
			if st.Orders[i].ID == oid {
				st.Orders[i].Status = types.OrderCanceled
				st.Orders[i].UpdatedAt = now
				if st.Orders[i].Reason != "" {
					st.Orders[i].Reason += " · 用户手动撤单"
				} else {
					st.Orders[i].Reason = "用户手动撤单"
				}
				updated = st.Orders[i]
				break
			}
		}
	})
	if updated.ID == "" {
		updated = found
		updated.ID = oid
		updated.BrokerID = bid
		updated.Symbol = sym
		updated.Status = types.OrderCanceled
		updated.UpdatedAt = now
	}
	brokerCN := ad.Profile().Name
	if bid == "paper" {
		brokerCN = "模拟盘"
	}
	r.store.AppendAudit("TRADE", "ORDER", fmt.Sprintf("[%s] 已手动撤销订单 %s（单号 %s）", brokerCN, sym, oid), "")
	return updated, nil
}
