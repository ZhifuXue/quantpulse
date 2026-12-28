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
