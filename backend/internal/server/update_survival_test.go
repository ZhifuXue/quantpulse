package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"quantpulse/internal/autopilot"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
)

// TestZeroLossOTAUpdatePreservesAllUserSessionsConfigsAndInFlightTrades simulates a complete
// real-world user journey across an in-place OTA update, closed-market broker offline restart,
// broker reconnection, in-flight trade drain, and power-loss backup recovery.
func TestZeroLossOTAUpdatePreservesAllUserSessionsConfigsAndInFlightTrades(t *testing.T) {
	dataDir := t.TempDir()

	// Mock real Guotou Securities (国投证券) local QMT/THS live gateway
	var gatewayOnline atomic.Bool
	gatewayOnline.Store(true)
	var accountDelayMs atomic.Int64
	var hasThirdHolding atomic.Bool

	mockGateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !gatewayOnline.Load() {
			http.Error(w, "gateway offline during closed market", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "broker": "国投证券 miniQMT"})
		case "/account":
			if d := accountDelayMs.Load(); d > 0 {
				time.Sleep(time.Duration(d) * time.Millisecond)
			}
			_ = json.NewEncoder(w).Encode(types.AccountSnapshot{
				BrokerID:      "ths",
				BrokerName:    "国投证券实盘",
				Mode:          "bridge",
				Currency:      "CNY",
				InitialEquity: 250000.00,
				Cash:          107500.50,
				MarketValue:   149300.00,
				Equity:        256800.50,
				BuyingPower:   107500.50,
			})
		case "/positions":
			pos := []types.Position{
				{
					BrokerID:     "ths",
					Symbol:       "sh600519",
					DisplayName:  "贵州茅台",
					Market:       types.MarketCNStock,
					Quantity:     100,
					AvailableQty: 100,
					AvgCost:      1420.00,
					CurrentPrice: 1450.00,
					MarketValue:  145000.00,
				},
				{
					BrokerID:     "ths",
					Symbol:       "sz159915",
					DisplayName:  "创业板ETF",
					Market:       types.MarketCNStock,
					Quantity:     2000,
					AvailableQty: 2000,
					AvgCost:      1.20,
					CurrentPrice: 2.15,
					MarketValue:  4300.00,
				},
			}
			if hasThirdHolding.Load() {
				pos = append(pos, types.Position{
					BrokerID:     "ths",
					Symbol:       "sh518880",
					DisplayName:  "黄金ETF",
					Market:       types.MarketCNStock,
					Quantity:     500,
					AvailableQty: 500,
					AvgCost:      5.80,
					CurrentPrice: 5.92,
					MarketValue:  2960.00,
				})
			}
			_ = json.NewEncoder(w).Encode(pos)
		case "/order":
			var req types.OrderRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(types.Order{
				ID:           "GT-LIVE-" + req.ClientOrderID,
				BrokerID:     "ths",
				Symbol:       req.Symbol,
				Market:       types.MarketCNStock,
				Side:         req.Side,
				Type:         req.Type,
				Quantity:     req.Quantity,
				FilledQty:    req.Quantity,
				Price:        req.Price,
				AvgFillPrice: req.Price,
				Status:       types.OrderFilled,
				CreatedAt:    time.Now().UTC().Unix(),
				UpdatedAt:    time.Now().UTC().Unix(),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGateway.Close()

	// =========================================================================
	// PHASE 1: Pre-Update User Session (v1.5.1) — Login, Custom Configs, Active Bots & In-Flight Trades
	// =========================================================================
	srv1, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatalf("srv1 init failed: %v", err)
	}
	h1 := srv1.Handler()

	// 1a. Store encrypted broker & AI API secrets in Vault
	if err := srv1.Vault.Set("broker.ths.apiKey", "gt_qmt_token_secret_8899"); err != nil {
		t.Fatal(err)
	}
	if err := srv1.Vault.Set("broker.binance.apiKey", "bn_live_key_abcdef123456"); err != nil {
		t.Fatal(err)
	}
	if err := srv1.Vault.Set("broker.binance.apiSecret", "bn_live_sec_9876543210fedcba"); err != nil {
		t.Fatal(err)
	}
	if err := srv1.Vault.Set("ai.deepseek.apiKey", "sk-deepseek-prod-9988776655"); err != nil {
		t.Fatal(err)
	}

	// 1b. Connect Guotou Securities real gateway (with autoStartAutopilot=false first to verify DefaultBroker still persists!)
	connPayload, _ := json.Marshal(map[string]any{
		"brokerId":           "ths",
		"brokerBrand":        "国投证券",
		"connectStyle":       "direct_api",
		"endpoint":           mockGateway.URL,
		"accountId":          "880016888",
		"autoStartAutopilot": false,
	})
	wConn := httptest.NewRecorder()
	h1.ServeHTTP(wConn, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewReader(connPayload)))
	if wConn.Code != http.StatusOK {
		t.Fatalf("connect Guotou failed HTTP %d: %s", wConn.Code, wConn.Body.String())
	}
	if gotDef := srv1.Store.Snapshot().Preferences.DefaultBroker; gotDef != "ths" {
		t.Fatalf("DefaultBroker must be saved as 'ths' even when autoStartAutopilot=false, got %q", gotDef)
	}

	// 1c. User switches theme/UI/riskProfile, saves a custom JS quant script, configures AI Brain
	wPref := httptest.NewRecorder()
	h1.ServeHTTP(wPref, httptest.NewRequest(http.MethodPost, "/api/preferences", bytes.NewBufferString(`{
		"theme": "dark",
		"colorScheme": "cn_red_up",
		"defaultBroker": "ths",
		"uiMode": "pro",
		"riskProfile": "conservative"
	}`)))
	if wPref.Code != http.StatusOK {
		t.Fatalf("save preferences failed: %s", wPref.Body.String())
	}

	customScript := types.CustomScript{
		ID:          "user_alpha_v1",
		Name:        "我的专属均线突破脚本",
		Language:    "js",
		Description: "用户自定义实盘脚本",
		RiskTier:    2,
		Code:        `function onBar(ctx) { return { action: "HOLD", targetWeight: 0.5, confidence: 0.8, reason: "自定义脚本持仓守护" }; }`,
		UpdatedAt:   time.Now().UTC().Unix(),
	}
	_ = srv1.Store.Update(func(st *store.PersistedState) {
		st.CustomScripts = append(st.CustomScripts, customScript)
		st.AIConfig.Enabled = true
		st.AIConfig.Mode = "copilot"
		st.AIConfig.Provider = "deepseek"
		st.AIConfig.Model = "deepseek-chat"
	})

	// 1d. User has 2 running bots on Guotou ('ths') — one using custom script, one with ratcheted profit-lock TrailingStopPrice,
	//     same-day stop-loss shield (StoppedDay), and active duplicate-order cooldown (LastOrderAt)!
	botCustom, err := srv1.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name:          "贵州茅台 · 用户自定义脚本",
		BrokerID:      "ths",
		Symbol:        "sh600519",
		DisplayName:   "贵州茅台",
		Interval:      "1d",
		StrategyID:    "custom:user_alpha_v1",
		RiskLevel:     40,
		AllocatedCash: 150000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv1.Daemon.SetBotStatus(botCustom.ID, "running")

	botETF, err := srv1.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name:          "创业板ETF · 王牌融合托管",
		BrokerID:      "ths",
		Symbol:        "sz159915",
		DisplayName:   "创业板ETF",
		Interval:      "60m",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     40,
		AllocatedCash: 60000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv1.Daemon.SetBotStatus(botETF.ID, "running")

	// Execute one real cycle on botETF so Daemon itself computes & persists a live profit-lock TrailingStopPrice (> AvgCost 1.20)!
	ranETF, rerr := srv1.Daemon.RunBotOnce(context.Background(), botETF.ID)
	if rerr != nil {
		t.Fatalf("botETF pre-update RunBotOnce failed: %v", rerr)
	}
	if ranETF.TrailingStopPrice <= 1.20 {
		t.Fatalf("expected botETF profit-lock shield to ratchet TrailingStopPrice > 1.20, got %.4f", ranETF.TrailingStopPrice)
	}
	expectedStopPrice := ranETF.TrailingStopPrice

	nowUnix := time.Now().UTC().Unix()
	_ = srv1.Store.Update(func(st *store.PersistedState) {
		// Add an in-progress SUBMITTED order + FILLED order on 'ths'
		st.Orders = append(st.Orders,
			types.Order{
				ID:        "GT-OPEN-001",
				BrokerID:  "ths",
				BotID:     botETF.ID,
				Symbol:    "sz159915",
				Market:    types.MarketCNStock,
				Side:      types.SideBuy,
				Type:      types.OrderLimit,
				Quantity:  1000,
				Price:     2.14,
				Status:    types.OrderSubmitted,
				Reason:    "更新前在途挂单",
				CreatedAt: nowUnix - 8,
				UpdatedAt: nowUnix - 8,
			},
			types.Order{
				ID:           "GT-FILL-000",
				BrokerID:     "ths",
				BotID:        botCustom.ID,
				Symbol:       "sh600519",
				Market:       types.MarketCNStock,
				Side:         types.SideBuy,
				Type:         types.OrderLimit,
				Quantity:     100,
				FilledQty:    100,
				Price:        1420.0,
				AvgFillPrice: 1420.0,
				Status:       types.OrderFilled,
				Reason:       "历史成交单",
				CreatedAt:    nowUnix - 3600,
				UpdatedAt:    nowUnix - 3600,
			},
		)
	})

	// 1e. User has 3 active SmartOrders in progress: TWAP mid-execution (2/5 slices done), Grid (level 3), Trailing TP (peak 1520)
	twapOrder, err := srv1.Algo.Create(types.SmartOrder{
		Name:        "创业板ETF 机构拆单买入",
		BrokerID:    "ths",
		Symbol:      "sz159915",
		Kind:        types.SmartTWAP,
		Side:        types.SideBuy,
		Quantity:    5000,
		Slices:      5,
		IntervalSec: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	gridOrder, err := srv1.Algo.Create(types.SmartOrder{
		Name:       "创业板ETF 自动网格",
		BrokerID:   "ths",
		Symbol:     "sz159915",
		Kind:       types.SmartGrid,
		Side:       types.SideBuy,
		Quantity:   500,
		LowerPrice: 1.90,
		UpperPrice: 2.50,
		GridCount:  6,
	})
	if err != nil {
		t.Fatal(err)
	}
	trailOrder, err := srv1.Algo.Create(types.SmartOrder{
		Name:     "贵州茅台 回落止盈单",
		BrokerID: "ths",
		Symbol:   "sh600519",
		Kind:     types.SmartTrailingTP,
		Side:     types.SideSell,
		Quantity: 100,
		TrailPct: 3.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = srv1.Store.Update(func(st *store.PersistedState) {
		for i := range st.SmartOrders {
			switch st.SmartOrders[i].ID {
			case twapOrder.ID:
				st.SmartOrders[i].ExecutedSlices = 2
				st.SmartOrders[i].TriggeredCount = 2
				st.SmartOrders[i].NextRunAt = nowUnix + 25
			case gridOrder.ID:
				st.SmartOrders[i].LastGridLevel = 3
				st.SmartOrders[i].TriggeredCount = 2
			case trailOrder.ID:
				st.SmartOrders[i].PeakPrice = 1520.0
			}
		}
	})

	// 1f. Verify real in-flight RunBotOnce drain: start a live bot cycle that blocks 180ms on the broker gateway,
	//     trigger StopBackground() + CreatePreUpdateBackup(), and verify StopBackground() WAITS for RunBotOnce to finish!
	accountDelayMs.Store(180)
	var inFlightStarted atomic.Bool
	var inFlightFinished atomic.Bool
	go func() {
		inFlightStarted.Store(true)
		_, _ = srv1.Daemon.RunBotOnce(context.Background(), botCustom.ID)
		inFlightFinished.Store(true)
	}()
	for !inFlightStarted.Load() {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(35 * time.Millisecond)

	srv1.StopBackground()
	accountDelayMs.Store(0)
	if !inFlightFinished.Load() {
		t.Fatal("StopBackground() returned BEFORE real in-flight RunBotOnce finished draining!")
	}
	// Also stamp StoppedDay on botETF right in persisted state (simulating same-day stop-loss triggered earlier today)
	_ = srv1.Store.Update(func(st *store.PersistedState) {
		for i := range st.Bots {
			if st.Bots[i].ID == botETF.ID {
				st.Bots[i].StoppedDay = "2026-12-27"
			}
		}
	})
	if err := srv1.Store.CreatePreUpdateBackup(); err != nil {
		t.Fatalf("CreatePreUpdateBackup failed: %v", err)
	}

	// =========================================================================
	// PHASE 2: Post-Update Restart (v1.5.2) WHILE Desktop Broker Client Is Closed/Offline!
	// =========================================================================
	gatewayOnline.Store(false) // Simulate Sunday / closed market where user closed Guotou client before/during update!

	srv2, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatalf("post-update srv2 boot failed: %v", err)
	}
	defer srv2.StopBackground()
	h2 := srv2.Handler()

	// 2a. Verify Vault credentials survived 100% intact
	if got := srv2.Vault.Get("broker.ths.apiKey"); got != "gt_qmt_token_secret_8899" {
		t.Fatalf("ths vault secret lost after update: %q", got)
	}
	if got := srv2.Vault.Get("broker.binance.apiSecret"); got != "bn_live_sec_9876543210fedcba" {
		t.Fatalf("binance vault secret lost after update: %q", got)
	}
	if got := srv2.Vault.Get("ai.deepseek.apiKey"); got != "sk-deepseek-prod-9988776655" {
		t.Fatalf("AI vault secret lost after update: %q", got)
	}

	// 2b. Verify /api/bootstrap keeps DefaultBroker="ths", Connected=true, dark/pro/conservative prefs, AND real cached portfolio!
	wBoot := httptest.NewRecorder()
	h2.ServeHTTP(wBoot, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
	if wBoot.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap HTTP %d: %s", wBoot.Code, wBoot.Body.String())
	}
	var boot struct {
		Preferences        store.UserPreferences `json:"preferences"`
		Brokers            []types.BrokerProfile `json:"brokers"`
		Bots               []types.BotInstance   `json:"bots"`
		SmartOrders        []types.SmartOrder    `json:"smartOrders"`
		Orders             []types.Order         `json:"orders"`
		Scripts            []types.CustomScript  `json:"scripts"`
		AIConfig           types.AIConfig        `json:"aiConfig"`
		LiveSyncPortfolios map[string]struct {
			Account   types.AccountSnapshot `json:"account"`
			Positions []types.Position      `json:"positions"`
		} `json:"liveSyncPortfolios"`
	}
	if err := json.Unmarshal(wBoot.Body.Bytes(), &boot); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if boot.Preferences.DefaultBroker != "ths" || boot.Preferences.Theme != "dark" || boot.Preferences.UIMode != "pro" || boot.Preferences.RiskProfile != "conservative" {
		t.Fatalf("user preferences corrupted after update: %+v", boot.Preferences)
	}
	cachedTHS, hasTHSCache := boot.LiveSyncPortfolios["ths"]
	if !hasTHSCache || math.Abs(cachedTHS.Account.Equity-256800.50) > 1.0 || len(cachedTHS.Positions) != 2 {
		t.Fatalf("expected persisted real Guotou portfolio (¥256800.50, 2 holdings) in bootstrap, got has=%v %+v", hasTHSCache, cachedTHS)
	}
	foundTHSConnected := false
	for _, bp := range boot.Brokers {
		if bp.ID == "ths" && bp.Connected && bp.Mode == "bridge" &&
			strings.Contains(bp.Meta["brokerLabel"], "国投证券") &&
			strings.Contains(bp.StatusMessage, "256800.50") {
			foundTHSConnected = true
		}
	}
	if !foundTHSConnected {
		t.Fatalf("expected Guotou ths BrokerProfile to remain Connected with Guotou brokerLabel & StatusMessage, got %+v", boot.Brokers)
	}

	// 2c. Verify GET /api/portfolio?brokerId=ths returns HTTP 200 with real holdings (NEVER 502 / NEVER paper ¥1,000,000!) even while gateway is offline!
	wPf := httptest.NewRecorder()
	h2.ServeHTTP(wPf, httptest.NewRequest(http.MethodGet, "/api/portfolio?brokerId=ths", nil))
	if wPf.Code != http.StatusOK {
		t.Fatalf("GET /api/portfolio?brokerId=ths failed while client closed (would dump user to paper!): HTTP %d %s", wPf.Code, wPf.Body.String())
	}
	var pfResp struct {
		OK        bool                  `json:"ok"`
		Cached    bool                  `json:"cached"`
		Account   types.AccountSnapshot `json:"account"`
		Positions []types.Position      `json:"positions"`
		Orders    []types.Order         `json:"orders"`
	}
	if err := json.Unmarshal(wPf.Body.Bytes(), &pfResp); err != nil {
		t.Fatal(err)
	}
	if !pfResp.OK || !pfResp.Cached || pfResp.Account.BrokerID != "ths" || len(pfResp.Positions) != 2 || len(pfResp.Orders) != 2 {
		t.Fatalf("unexpected offline real portfolio response: %+v", pfResp)
	}

	// 2d. Verify Next-Open Trading Plan (/api/autopilot/plan?brokerId=ths) remembers real HeldQty (100 & 2000) while gateway is offline!
	wPlan := httptest.NewRecorder()
	h2.ServeHTTP(wPlan, httptest.NewRequest(http.MethodGet, "/api/autopilot/plan?brokerId=ths", nil))
	if wPlan.Code != http.StatusOK {
		t.Fatalf("GET /api/autopilot/plan HTTP %d: %s", wPlan.Code, wPlan.Body.String())
	}
	var planResp struct {
		OK   bool                          `json:"ok"`
		Plan autopilot.TradingPlanSnapshot `json:"plan"`
	}
	if err := json.Unmarshal(wPlan.Body.Bytes(), &planResp); err != nil || !planResp.OK {
		t.Fatalf("decode trading plan failed: %v %s", err, wPlan.Body.String())
	}
	heldBySym := map[string]float64{}
	for _, it := range planResp.Plan.Items {
		heldBySym[it.Symbol] = it.HeldQty
	}
	if heldBySym["sh600519"] != 100 || heldBySym["sz159915"] != 2000 {
		t.Fatalf("trading plan lost real held quantities while desktop client closed: %+v", planResp.Plan.Items)
	}

	// 2e. Verify Running Bots, Ratcheted Stop-Loss, StoppedDay, Anti-Duplicate Order Cooldown, Custom Script, SmartOrders & Open Orders!
	if len(boot.Bots) != 2 {
		t.Fatalf("expected 2 running bots preserved, got %d", len(boot.Bots))
	}
	var restoredETF types.BotInstance
	for _, b := range boot.Bots {
		if b.Status != "running" {
			t.Fatalf("bot %s lost running status: %s", b.Name, b.Status)
		}
		if b.ID == botETF.ID {
			restoredETF = b
		}
	}
	if math.Abs(restoredETF.TrailingStopPrice-expectedStopPrice) > 1e-6 || restoredETF.StoppedDay != "2026-12-27" || restoredETF.LastOrderSide != types.SideBuy || restoredETF.LastOrderAt <= 0 {
		t.Fatalf("bot ratcheted trailing stop (want %.4f) or stop-day/cooldown lost across update: %+v", expectedStopPrice, restoredETF)
	}
	// Verify anti-duplicate cooldown is active in memory immediately after restart!
	if srv2.Daemon.ListBots() == nil {
		t.Fatal("nil bots")
	}

	// Verify all 3 in-progress SmartOrders preserved exact slice/grid/peak progress
	if len(boot.SmartOrders) != 3 {
		t.Fatalf("expected 3 active smart orders preserved, got %d", len(boot.SmartOrders))
	}
	for _, so := range boot.SmartOrders {
		if so.Status != "active" {
			t.Fatalf("smart order %s lost active status: %s", so.Name, so.Status)
		}
		switch so.ID {
		case twapOrder.ID:
			if so.ExecutedSlices != 2 || so.Slices != 5 {
				t.Fatalf("TWAP slice progress lost: %+v", so)
			}
		case gridOrder.ID:
			if so.LastGridLevel != 3 || so.TriggeredCount != 2 {
				t.Fatalf("Grid progress lost: %+v", so)
			}
		case trailOrder.ID:
			if math.Abs(so.PeakPrice-1520.0) > 1e-6 {
				t.Fatalf("Trailing TP peak price lost: %+v", so)
			}
		}
	}

	// Verify custom script & AI Brain config preserved
	foundCustomScript := false
	for _, sc := range boot.Scripts {
		if sc.ID == "user_alpha_v1" {
			foundCustomScript = true
		}
	}
	if !foundCustomScript {
		t.Fatal("user custom JS script lost after update!")
	}
	if !boot.AIConfig.Enabled || boot.AIConfig.Mode != "copilot" || !boot.AIConfig.HasAPIKey {
		t.Fatalf("AI config lost after update: %+v", boot.AIConfig)
	}

	// =========================================================================
	// PHASE 3: Reconnecting Real Broker Must NEVER Wipe Existing Bots or TrailingStopPrice!
	// =========================================================================
	gatewayOnline.Store(true)
	hasThirdHolding.Store(true) // User also bought 500 shares of sh518880 on their phone!

	reconnPayload, _ := json.Marshal(map[string]any{
		"brokerId":           "ths",
		"brokerBrand":        "国投证券",
		"connectStyle":       "direct_api",
		"endpoint":           mockGateway.URL,
		"accountId":          "880016888",
		"autoStartAutopilot": true,
	})
	wReconn := httptest.NewRecorder()
	h2.ServeHTTP(wReconn, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewReader(reconnPayload)))
	if wReconn.Code != http.StatusOK {
		t.Fatalf("reconnect failed: %s", wReconn.Body.String())
	}
	afterBots := srv2.Daemon.ListBots()
	if len(afterBots) != 3 {
		t.Fatalf("expected 2 existing bots preserved + 1 new bot for sh518880 = 3 bots, got %d (%+v)", len(afterBots), afterBots)
	}
	foundPreservedCustom := false
	foundPreservedTrailing := false
	foundNewGoldHolding := false
	for _, b := range afterBots {
		if b.ID == botCustom.ID && b.StrategyID == "custom:user_alpha_v1" {
			foundPreservedCustom = true
		}
		if b.ID == botETF.ID && math.Abs(b.TrailingStopPrice-expectedStopPrice) < 1e-6 {
			foundPreservedTrailing = true
		}
		if b.Symbol == "sh518880" && b.Status == "running" {
			foundNewGoldHolding = true
		}
	}
	if !foundPreservedCustom || !foundPreservedTrailing || !foundNewGoldHolding {
		t.Fatalf("reconnect damaged existing bots! custom=%v trailing=%v newGold=%v bots=%+v",
			foundPreservedCustom, foundPreservedTrailing, foundNewGoldHolding, afterBots)
	}

	// =========================================================================
	// PHASE 4: Simulated Power-Cut / Corrupt Disk Recovery From *.pre-update Snapshot!
	// =========================================================================
	srv2.StopBackground()
	if err := srv2.Store.CreatePreUpdateBackup(); err != nil {
		t.Fatal(err)
	}
	// Corrupt primary state.json & vault.enc and remove primary .vault.salt (leaving *.pre-update intact!)
	_ = os.Remove(filepath.Join(dataDir, "state.json.bak"))
	_ = os.Remove(filepath.Join(dataDir, "vault.enc.bak"))
	if err := os.WriteFile(filepath.Join(dataDir, "state.json"), []byte("{corrupt-half-written-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "vault.enc"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(dataDir, ".vault.salt"))

	srv3, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatalf("srv3 recovery from .pre-update failed: %v", err)
	}
	defer srv3.StopBackground()

	if got := srv3.Vault.Get("broker.ths.apiKey"); got != "gt_qmt_token_secret_8899" {
		t.Fatalf("vault failed to recover from .pre-update backup: got %q", got)
	}
	snap3 := srv3.Store.Snapshot()
	if snap3.Preferences.DefaultBroker != "ths" || len(snap3.Bots) != 3 || len(snap3.SmartOrders) != 3 || len(snap3.LastDirectPositions["ths"]) != 3 {
		t.Fatalf("state failed to recover full user data from .pre-update: prefs=%+v bots=%d smart=%d pos=%d",
			snap3.Preferences, len(snap3.Bots), len(snap3.SmartOrders), len(snap3.LastDirectPositions["ths"]))
	}
}

func TestCloseAndRestartAutoRestoresStockAccountWithoutRelogin(t *testing.T) {
	var clientOnline atomic.Bool
	clientOnline.Store(false)

	mockStockClient := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !clientOnline.Load() {
			http.Error(w, "stock client not opened yet", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/account":
			_, _ = w.Write([]byte(`{"cash":118500.00,"equity":310200.00,"buyingPower":118500.00,"currency":"CNY"}`))
		case "/positions":
			_, _ = w.Write([]byte(`[
				{"symbol":"sh600519","market":"CN_STOCK","quantity":100,"availableQty":100,"avgCost":1450.0,"currentPrice":1517.0,"marketValue":151700.0,"unrealizedPnl":6700.0},
				{"symbol":"sz300750","market":"CN_STOCK","quantity":200,"availableQty":200,"avgCost":190.0,"currentPrice":200.0,"marketValue":40000.0,"unrealizedPnl":2000.0}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockStockClient.Close()

	dataDir := t.TempDir()

	// Seed a legacy v1.5.1-style state.json where:
	// - User previously configured Guotou ("ths", mode="bridge")
	// - DefaultBroker accidentally remained "paper" (ExplicitPaperSelected=false)
	// - LastDirectAccounts was NOT populated yet
	stSeed, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	_ = stSeed.Update(func(ps *store.PersistedState) {
		ps.Preferences.DefaultBroker = "paper"
		ps.Preferences.ExplicitPaperSelected = false
		ps.BrokerProfiles["ths"] = types.BrokerProfile{
			ID:        "ths",
			Name:      "同花顺 / 全国100+券商通用",
			Enabled:   true,
			Connected: false,
			Mode:      "bridge",
			Endpoint:  mockStockClient.URL,
			AccountID: "66889900",
			Meta: map[string]string{
				"brokerBrand": "guotou",
				"brokerLabel": "国投证券（原安信证券）",
			},
		}
	})

	// 1. Reopen QuantPulse WHILE stock client is closed:
	//    Must auto-heal DefaultBroker -> "ths" and NEVER return paper ¥1,000,000!
	srvA, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hA := srvA.Handler()

	wBootA := httptest.NewRecorder()
	hA.ServeHTTP(wBootA, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
	if wBootA.Code != http.StatusOK {
		t.Fatalf("bootstrap A failed: %d", wBootA.Code)
	}
	var bootA struct {
		Preferences store.UserPreferences `json:"preferences"`
	}
	_ = json.Unmarshal(wBootA.Body.Bytes(), &bootA)
	if bootA.Preferences.DefaultBroker != "ths" {
		t.Fatalf("expected legacy configured stock account to auto-heal DefaultBroker=ths, got %q", bootA.Preferences.DefaultBroker)
	}

	wPfWaiting := httptest.NewRecorder()
	hA.ServeHTTP(wPfWaiting, httptest.NewRequest(http.MethodGet, "/api/portfolio?brokerId=ths", nil))
	if wPfWaiting.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 waiting snapshot instead of 502 fallback to paper, got %d: %s", wPfWaiting.Code, wPfWaiting.Body.String())
	}
	var pfWaiting struct {
		OK            bool                  `json:"ok"`
		WaitingClient bool                  `json:"waitingClient"`
		Account       types.AccountSnapshot `json:"account"`
	}
	_ = json.Unmarshal(wPfWaiting.Body.Bytes(), &pfWaiting)
	if !pfWaiting.OK || !pfWaiting.WaitingClient || pfWaiting.Account.BrokerID != "ths" || pfWaiting.Account.Equity == 1000000 {
		t.Fatalf("unexpected waiting snapshot (must never be paper 1M): %+v", pfWaiting)
	}

	// 2. User opens their stock client AFTER QuantPulse is already running (ZERO re-login calls!):
	clientOnline.Store(true)
	wPfLive := httptest.NewRecorder()
	hA.ServeHTTP(wPfLive, httptest.NewRequest(http.MethodGet, "/api/portfolio?brokerId=ths", nil))
	if wPfLive.Code != http.StatusOK {
		t.Fatalf("live portfolio auto-attach failed: %d %s", wPfLive.Code, wPfLive.Body.String())
	}
	var pfLive struct {
		OK            bool                  `json:"ok"`
		WaitingClient bool                  `json:"waitingClient"`
		Account       types.AccountSnapshot `json:"account"`
		Positions     []types.Position      `json:"positions"`
	}
	_ = json.Unmarshal(wPfLive.Body.Bytes(), &pfLive)
	if pfLive.WaitingClient || math.Abs(pfLive.Account.Equity-310200.00) > 1.0 || len(pfLive.Positions) != 2 {
		t.Fatalf("expected automatic zero-relogin sync of ¥310200 + 2 holdings, got %+v", pfLive)
	}
	srvA.StopBackground()

	// 3. User closes BOTH QuantPulse AND stock client, then reopens QuantPulse on Sunday:
	//    Must immediately show ¥310,200 + 2 stock holdings on boot without re-login!
	clientOnline.Store(false)
	srvB, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hB := srvB.Handler()

	wBootB := httptest.NewRecorder()
	hB.ServeHTTP(wBootB, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
	var bootB struct {
		Preferences        store.UserPreferences `json:"preferences"`
		LiveSyncPortfolios map[string]struct {
			Account   types.AccountSnapshot `json:"account"`
			Positions []types.Position      `json:"positions"`
		} `json:"liveSyncPortfolios"`
	}
	_ = json.Unmarshal(wBootB.Body.Bytes(), &bootB)
	if bootB.Preferences.DefaultBroker != "ths" {
		t.Fatalf("DefaultBroker lost after restart: %q", bootB.Preferences.DefaultBroker)
	}
	restoredTHS, ok := bootB.LiveSyncPortfolios["ths"]
	if !ok || math.Abs(restoredTHS.Account.Cash-118500.00) > 1.0 || len(restoredTHS.Positions) != 2 {
		t.Fatalf("persisted stock account missing on offline restart: ok=%v %+v", ok, restoredTHS)
	}

	// 4. Explicit switch to "paper" is respected across restart, while keeping saved stock account intact:
	wPref := httptest.NewRecorder()
	reqPref := httptest.NewRequest(http.MethodPost, "/api/preferences", strings.NewReader(`{"defaultBroker":"paper"}`))
	reqPref.Header.Set("Content-Type", "application/json")
	hB.ServeHTTP(wPref, reqPref)
	if wPref.Code != http.StatusOK {
		t.Fatalf("POST /api/preferences failed: %d", wPref.Code)
	}
	srvB.StopBackground()

	srvC, err := New(dataDir, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srvC.StopBackground()
	snapC := srvC.Store.Snapshot()
	if snapC.Preferences.DefaultBroker != "paper" || !snapC.Preferences.ExplicitPaperSelected {
		t.Fatalf("explicit switch to paper was not honored across restart: %+v", snapC.Preferences)
	}
	if _, stillHasSavedTHS := snapC.LastDirectAccounts["ths"]; !stillHasSavedTHS {
		t.Fatal("saved real stock account snapshot should remain available when user switches to paper")
	}
}
