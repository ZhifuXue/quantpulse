package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"quantpulse/internal/autopilot"
	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
)

func TestTradeHealthDiagnosticsAndSilentSkipElimination(t *testing.T) {
	var gatewayOnline atomic.Bool
	gatewayOnline.Store(true)
	var cashCents atomic.Int64
	cashCents.Store(10000000) // ¥100,000.00

	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !gatewayOnline.Load() {
			http.Error(w, "broker client logged out", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		cash := float64(cashCents.Load()) / 100.0
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/account":
			_ = json.NewEncoder(w).Encode(types.AccountSnapshot{
				BrokerID:    "ths",
				BrokerName:  "国投证券实盘",
				Mode:        "bridge",
				Currency:    "CNY",
				Cash:        cash,
				Equity:      cash,
				BuyingPower: cash,
			})
		case "/positions":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.StopBackground()
	h := srv.Handler()

	// Connect live broker 'ths'
	connPayload, _ := json.Marshal(map[string]any{
		"brokerId":           "ths",
		"brokerBrand":        "国投证券",
		"connectStyle":       "direct_api",
		"endpoint":           mockGW.URL,
		"accountId":          "88009911",
		"autoStartAutopilot": false,
	})
	wConn := httptest.NewRecorder()
	h.ServeHTTP(wConn, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewReader(connPayload)))
	if wConn.Code != http.StatusOK {
		t.Fatalf("connect failed: %d %s", wConn.Code, wConn.Body.String())
	}

	getHealth := func(probe bool) types.TradeHealthReport {
		t.Helper()
		u := "/api/diagnostics/trade-health?brokerId=ths"
		if probe {
			u += "&probe=1"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d %s", u, w.Code, w.Body.String())
		}
		var resp struct {
			OK     bool                    `json:"ok"`
			Health types.TradeHealthReport `json:"health"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.OK {
			t.Fatalf("decode trade-health failed: %v %s", err, w.Body.String())
		}
		return resp.Health
	}

	// 1. 0 bots running -> warning_idle
	hIdle := getHealth(false)
	if hIdle.Verdict != "warning_idle" || hIdle.TotalRunningBots != 0 {
		t.Fatalf("expected warning_idle when 0 bots running, got %+v", hIdle)
	}

	// 2. Healthy waiting: 1 running affordable A-share bot with today's open-market cycles & 0 errors -> healthy_waiting
	botETF, err := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name:          "沪深300ETF · 托管",
		BrokerID:      "ths",
		Symbol:        "sh510300",
		DisplayName:   "沪深300ETF",
		Interval:      "1d",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     65,
		AllocatedCash: 50000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv.Daemon.SetBotStatus(botETF.ID, "running")
	todayKey := market.CurrentTradingDayKey(time.Now().UTC())
	_ = srv.Store.Update(func(st *store.PersistedState) {
		for i := range st.Bots {
			if st.Bots[i].ID == botETF.ID {
				st.Bots[i].TelemetryDay = todayKey
				st.Bots[i].TodayOpenCycles = 240
				st.Bots[i].TodayHoldCycles = 240
				st.Bots[i].LastPrice = 4.0
				st.Bots[i].LastNoTradeCategory = "WAITING_SIGNAL"
				st.Bots[i].LastNoTradeDetail = "今日走势以横盘或偏弱震荡为主，未出现放量突破或超卖低吸买点，继续空仓等待"
			}
		}
	})
	// Reload daemon state cleanly so in-memory bot reflects persisted telemetry
	srv.Daemon = autopilot.NewDaemon(srv.Store, srv.Router, srv.Brokers, srv.Guardian, srv.Brain, srv.Broadcast)
	hHealthy := getHealth(true)
	if hHealthy.Verdict != "healthy_waiting" || hHealthy.TodayOpenCycles != 240 || hHealthy.TodayErrorCycles != 0 {
		t.Fatalf("expected healthy_waiting with 240 open cycles & 0 errors, got verdict=%s open=%d err=%d checks=%+v",
			hHealthy.Verdict, hHealthy.TodayOpenCycles, hHealthy.TodayErrorCycles, hHealthy.Checks)
	}

	// 3. Unaffordable A-share stock (sh600519 ~ ¥150k/lot on ¥50k budget) -> warning_skipped!
	botMoutai, err := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name:          "贵州茅台 · 测试",
		BrokerID:      "ths",
		Symbol:        "sh600519",
		DisplayName:   "贵州茅台",
		Interval:      "1d",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     65,
		AllocatedCash: 30000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv.Daemon.SetBotStatus(botMoutai.ID, "running")
	hAfford := getHealth(true)
	if hAfford.Verdict != "warning_skipped" {
		t.Fatalf("expected warning_skipped when sh600519 100-share lot exceeds budget, got %s (%s)", hAfford.Verdict, hAfford.Headline)
	}
	_ = srv.Daemon.DeleteBot(botMoutai.ID)

	// 4. Live 24/7 bot: verify BUY signal with insufficient buying power NEVER silently drops,
	//    and intraday broker errors SURVIVE a subsequent HOLD cycle!
	buyScript := types.CustomScript{
		ID:       "test_always_buy",
		Name:     "Always BUY test",
		Language: "js",
		Code:     `function onBar(ctx){ return { action: "BUY", targetWeight: 0.8, confidence: 0.9, reason: "测试触发买点" }; }`,
	}
	holdScript := types.CustomScript{
		ID:       "test_always_hold",
		Name:     "Always HOLD test",
		Language: "js",
		Code:     `function onBar(ctx){ return { action: "HOLD", targetWeight: 0, confidence: 0.7, reason: "测试正常观望" }; }`,
	}
	_ = srv.Store.Update(func(st *store.PersistedState) {
		st.CustomScripts = append(st.CustomScripts, buyScript, holdScript)
	})

	// Set tiny cash (¥1) so BUY deltaVal is below 3% of budget -> must record INSUFFICIENT_LOT, NOT silently drop!
	cashCents.Store(100) // ¥1.00
	botBTC, err := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name:          "BTC · 买力不足不静默测试",
		BrokerID:      "ths",
		Symbol:        "BTCUSDT",
		DisplayName:   "比特币",
		Interval:      "1d",
		StrategyID:    "custom:test_always_buy",
		RiskLevel:     70,
		AllocatedCash: 50000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv.Daemon.SetBotStatus(botBTC.ID, "running")
	ranSkip, rerr := srv.Daemon.RunBotOnce(context.Background(), botBTC.ID)
	if rerr != nil {
		t.Fatalf("RunBotOnce tiny-cash failed unexpectedly: %v", rerr)
	}
	if ranSkip.TodayBuySignals != 1 || ranSkip.TodaySkippedCycles != 1 || ranSkip.LastNoTradeCategory != "INSUFFICIENT_LOT" || ranSkip.LastIssueReason == "" {
		t.Fatalf("expected BUY signal with tiny buyingPower to record INSUFFICIENT_LOT telemetry instead of silent drop, got %+v", ranSkip)
	}

	// Simulate broker going offline during open market -> records TodayErrorCycles=1 & LastIssueReason
	gatewayOnline.Store(false)
	_, errOffline := srv.Daemon.RunBotOnce(context.Background(), botBTC.ID)
	if errOffline == nil {
		t.Fatal("expected RunBotOnce to error while gateway is offline")
	}

	// Now gateway recovers and strategy switches to HOLD -> LastIssueReason & TodayErrorCycles MUST SURVIVE!
	gatewayOnline.Store(true)
	cashCents.Store(10000000)
	_, err = srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		BrokerID:      "ths",
		Symbol:        "BTCUSDT",
		Interval:      "1d",
		StrategyID:    "custom:test_always_hold",
		RiskLevel:     70,
		AllocatedCash: 50000,
		AutoStart:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	ranHold, herr := srv.Daemon.RunBotOnce(context.Background(), botBTC.ID)
	if herr != nil {
		t.Fatalf("RunBotOnce HOLD recovery failed: %v", herr)
	}
	if ranHold.TodayErrorCycles < 1 || ranHold.LastIssueReason == "" {
		t.Fatalf("intraday error telemetry was wiped by subsequent HOLD tick! got errCycles=%d lastIssue=%q",
			ranHold.TodayErrorCycles, ranHold.LastIssueReason)
	}
	hAfterErr := getHealth(true)
	if hAfterErr.Verdict != "error_blocked" || hAfterErr.TodayErrorCycles < 1 {
		t.Fatalf("expected error_blocked verdict when intraday errors occurred with 0 orders placed, got %s (err=%d)",
			hAfterErr.Verdict, hAfterErr.TodayErrorCycles)
	}

	// 5. Kill-switch active -> error_blocked with unlock_risk action
	srv.Guardian.SetKillSwitch(true)
	hKill := getHealth(false)
	if hKill.Verdict != "error_blocked" || hKill.ActionType != "unlock_risk" || !strings.Contains(hKill.Headline, "紧急全部停止") {
		t.Fatalf("expected error_blocked + unlock_risk when kill-switch active, got %+v", hKill)
	}
}

func TestRebalanceBudgetsAPIAndHealthResolution(t *testing.T) {
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/account":
			_ = json.NewEncoder(w).Encode(types.AccountSnapshot{
				BrokerID:    "ths",
				BrokerName:  "国投证券实盘",
				Mode:        "bridge",
				Currency:    "CNY",
				Cash:        10000,
				Equity:      10000,
				BuyingPower: 10000,
			})
		case "/positions":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.StopBackground()
	h := srv.Handler()

	// Connect mock broker and switch to aggressive (86% deploy = ¥8,600, MaxSingleOrder=75%, MaxSymbol=88%)
	connPayload, _ := json.Marshal(map[string]any{
		"brokerId":           "ths",
		"brokerBrand":        "国投证券",
		"connectStyle":       "direct_api",
		"endpoint":           mockGW.URL,
		"accountId":          "88009922",
		"autoStartAutopilot": false,
	})
	wConn := httptest.NewRecorder()
	h.ServeHTTP(wConn, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewReader(connPayload)))
	if wConn.Code != http.StatusOK {
		t.Fatalf("connect failed: %d %s", wConn.Code, wConn.Body.String())
	}
	riskPayload, _ := json.Marshal(map[string]any{"brokerId": "ths", "riskProfile": "aggressive"})
	wRisk := httptest.NewRecorder()
	h.ServeHTTP(wRisk, httptest.NewRequest(http.MethodPost, "/api/autopilot/risk-profile", bytes.NewReader(riskPayload)))
	if wRisk.Code != http.StatusOK {
		t.Fatalf("set risk profile failed: %d %s", wRisk.Code, wRisk.Body.String())
	}

	// Create 3 bots with intentionally starved naive equal budgets (¥2,867 each) where sh600036 @ ¥44 needs ~¥4,466/lot!
	bCMB, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "招商银行", BrokerID: "ths", Symbol: "sh600036", DisplayName: "招商银行",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 2867, AutoStart: false,
	})
	bHS, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "沪深300ETF", BrokerID: "ths", Symbol: "sh510300", DisplayName: "沪深300ETF",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 2867, AutoStart: false,
	})
	bCYB, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "创业板ETF", BrokerID: "ths", Symbol: "sz159915", DisplayName: "创业板ETF",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 2867, AutoStart: false,
	})
	_, _ = srv.Daemon.SetBotStatus(bCMB.ID, "running")
	_, _ = srv.Daemon.SetBotStatus(bHS.ID, "running")
	_, _ = srv.Daemon.SetBotStatus(bCYB.ID, "running")

	todayKey := market.CurrentTradingDayKey(time.Now().UTC())
	_ = srv.Store.Update(func(st *store.PersistedState) {
		for i := range st.Bots {
			st.Bots[i].TelemetryDay = todayKey
			st.Bots[i].TodayOpenCycles = 120
			st.Bots[i].TodayHoldCycles = 120
			switch st.Bots[i].Symbol {
			case "sh600036":
				st.Bots[i].LastPrice = 44.0
			case "sh510300":
				st.Bots[i].LastPrice = 4.0
			case "sz159915":
				st.Bots[i].LastPrice = 2.2
			}
		}
	})
	srv.Daemon = autopilot.NewDaemon(srv.Store, srv.Router, srv.Brokers, srv.Guardian, srv.Brain, srv.Broadcast)

	// 1. Before rebalance: Trade-Health MUST diagnose fixable slot imbalance with actionType == "optimize_budget"
	wH1 := httptest.NewRecorder()
	h.ServeHTTP(wH1, httptest.NewRequest(http.MethodGet, "/api/diagnostics/trade-health?brokerId=ths", nil))
	var hResp1 struct {
		OK     bool                    `json:"ok"`
		Health types.TradeHealthReport `json:"health"`
	}
	if err := json.Unmarshal(wH1.Body.Bytes(), &hResp1); err != nil || !hResp1.OK {
		t.Fatalf("health before rebalance failed: %v %s", err, wH1.Body.String())
	}
	if hResp1.Health.ActionType != "optimize_budget" {
		t.Fatalf("expected actionType=optimize_budget before rebalance, got %s (verdict=%s headline=%s)",
			hResp1.Health.ActionType, hResp1.Health.Verdict, hResp1.Health.Headline)
	}

	// 2. Call POST /api/autopilot/rebalance-budgets -> must water-fill all 3 slots to >= 1 full lot!
	rebPayload, _ := json.Marshal(map[string]any{"brokerId": "ths", "riskProfile": "aggressive"})
	wReb := httptest.NewRecorder()
	h.ServeHTTP(wReb, httptest.NewRequest(http.MethodPost, "/api/autopilot/rebalance-budgets", bytes.NewReader(rebPayload)))
	if wReb.Code != http.StatusOK {
		t.Fatalf("rebalance-budgets failed: %d %s", wReb.Code, wReb.Body.String())
	}
	var rebResp struct {
		OK     bool                           `json:"ok"`
		Result autopilot.BudgetOptimizeResult `json:"result"`
		Bots   []types.BotInstance            `json:"bots"`
	}
	if err := json.Unmarshal(wReb.Body.Bytes(), &rebResp); err != nil || !rebResp.OK {
		t.Fatalf("decode rebalance-budgets failed: %v %s", err, wReb.Body.String())
	}
	if rebResp.Result.TradableCount != 3 || rebResp.Result.UtilizationPct < 99.0 {
		t.Fatalf("expected all 3 bots tradable with >=99%% utilization, got %+v", rebResp.Result)
	}
	for _, b := range rebResp.Bots {
		if b.Symbol == "sh600036" && b.AllocatedCash < 4466 {
			t.Fatalf("expected sh600036 rebalanced budget >= 4466 (100 shares), got %.0f", b.AllocatedCash)
		}
	}

	// 3. After rebalance: Trade-Health MUST clear optimize_budget and report healthy_waiting!
	wH2 := httptest.NewRecorder()
	h.ServeHTTP(wH2, httptest.NewRequest(http.MethodGet, "/api/diagnostics/trade-health?brokerId=ths", nil))
	var hResp2 struct {
		OK     bool                    `json:"ok"`
		Health types.TradeHealthReport `json:"health"`
	}
	if err := json.Unmarshal(wH2.Body.Bytes(), &hResp2); err != nil || !hResp2.OK {
		t.Fatalf("health after rebalance failed: %v %s", err, wH2.Body.String())
	}
	if hResp2.Health.Verdict != "healthy_waiting" || hResp2.Health.ActionType == "optimize_budget" {
		t.Fatalf("expected healthy_waiting after rebalance, got verdict=%s action=%s headline=%s",
			hResp2.Health.Verdict, hResp2.Health.ActionType, hResp2.Health.Headline)
	}
}

