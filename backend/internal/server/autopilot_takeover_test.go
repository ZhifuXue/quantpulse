package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"quantpulse/internal/autopilot"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
)

func TestPickZeroEffortTargetsByMarketAndBudget(t *testing.T) {
	ctx := context.Background()
	// 1. Small retail A-share account (¥5,000) with 1 real holding: takes over holding first + affordable broad ETFs!
	retailAcct := &types.AccountSnapshot{BrokerID: "ths", Cash: 5000, Equity: 5314}
	retailPos := []types.Position{
		{BrokerID: "ths", Symbol: "sz159698", DisplayName: "粮食ETF鹏华", Market: types.MarketCNStock, Quantity: 400},
	}
	retailTargets := pickZeroEffortTargets(ctx, nil, "ths", "balanced", retailAcct, retailPos)
	if len(retailTargets) != 3 {
		t.Fatalf("expected 3 targets for retail A-share, got %d (%+v)", len(retailTargets), retailTargets)
	}
	if retailTargets[0].Symbol != "sz159698" {
		t.Fatalf("expected existing real holding sz159698 prioritized first, got %+v", retailTargets[0])
	}
	if retailTargets[1].Symbol != "sh510300" || retailTargets[2].Symbol != "sz159915" {
		t.Fatalf("expected affordable ETFs sh510300 & sz159915 fallback when router is nil, got %+v", retailTargets)
	}

	// 2. Large A-share account (>= ¥60,000) with no positions (nil router uses fallback; live router tests dynamic cross-sector selection!)
	bigAcct := &types.AccountSnapshot{BrokerID: "ths", Cash: 300000, Equity: 300000}
	bigTargets := pickZeroEffortTargets(ctx, nil, "ths", "balanced", bigAcct, nil)
	if len(bigTargets) != 3 || bigTargets[0].Symbol != "sh510300" {
		t.Fatalf("unexpected fallback A-share targets: %+v", bigTargets)
	}

	// 3. MT5 / Alpaca / Binance market-matched leaders
	if mt := pickZeroEffortTargets(ctx, nil, "mt5", "balanced", nil, nil); len(mt) != 3 || mt[0].Symbol != "XAUUSD" {
		t.Fatalf("unexpected MT5 targets: %+v", mt)
	}
	if us := pickZeroEffortTargets(ctx, nil, "alpaca", "balanced", nil, nil); len(us) != 3 || us[0].Symbol != "NVDA" {
		t.Fatalf("unexpected Alpaca targets: %+v", us)
	}
	if cr := pickZeroEffortTargets(ctx, nil, "binance", "balanced", nil, nil); len(cr) != 3 || cr[0].Symbol != "BTCUSDT" {
		t.Fatalf("unexpected Binance targets: %+v", cr)
	}
}

func TestSystemPrivilegeAndPostConnectAutoAutopilotAPI(t *testing.T) {
	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// 1. Verify /api/system/privilege returns valid privilege status
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/system/privilege", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/system/privilege HTTP %d: %s", w.Code, w.Body.String())
	}
	var privResp struct {
		OK        bool `json:"ok"`
		Privilege struct {
			OS      string `json:"os"`
			IsAdmin bool   `json:"isAdmin"`
		} `json:"privilege"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &privResp); err != nil || !privResp.OK || privResp.Privilege.OS == "" {
		t.Fatalf("unexpected privilege response: %s", w.Body.String())
	}

	// 2. Connect real broker (live_sync) with default autoStartAutopilot (omitted => true):
	//    must automatically start hosted full-autopilot bots AND take over user's real holdings!
	body := `{
		"brokerId": "ths",
		"brokerBrand": "国泰海通",
		"connectStyle": "live_sync",
		"initialCash": 30000,
		"holdings": [{"symbol": "sh510300", "quantity": 1000, "avgCost": 4.0}]
	}`
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewBufferString(body)))
	if w2.Code != http.StatusOK {
		t.Fatalf("POST /api/brokers/one-click-connect HTTP %d: %s", w2.Code, w2.Body.String())
	}
	var connResp struct {
		OK               bool                `json:"ok"`
		Connected        bool                `json:"connected"`
		AutopilotStarted bool                `json:"autopilotStarted"`
		AutopilotMessage string              `json:"autopilotMessage"`
		AutopilotBots    []types.BotInstance `json:"autopilotBots"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &connResp); err != nil {
		t.Fatalf("decode connect response: %v", err)
	}
	if !connResp.OK || !connResp.Connected {
		t.Fatalf("expected connected=true, got %+v", connResp)
	}
	if !connResp.AutopilotStarted || len(connResp.AutopilotBots) != 3 || connResp.AutopilotMessage == "" {
		t.Fatalf("expected zero-effort full autopilot auto-started with 3 bots, got %+v", connResp)
	}
	if connResp.AutopilotBots[0].StrategyID != "symbol_apex_fusion" || connResp.AutopilotBots[0].Status != "running" {
		t.Fatalf("expected running symbol_apex_fusion bot, got %+v", connResp.AutopilotBots[0])
	}
	if srv.Store.Snapshot().Preferences.DefaultBroker != "ths" {
		t.Fatalf("expected DefaultBroker switched to ths, got %q", srv.Store.Snapshot().Preferences.DefaultBroker)
	}

	// Clean up running bots before testing explicit opt-out
	cleanupBots := func() {
		for _, b := range srv.Daemon.ListBots() {
			_ = srv.Daemon.DeleteBot(b.ID)
		}
	}
	t.Cleanup(cleanupBots)
	cleanupBots()

	// 3. Explicit autoStartAutopilot: false must NOT auto-start bots
	bodyNoAuto := `{
		"brokerId": "ths",
		"brokerBrand": "华泰证券",
		"connectStyle": "live_sync",
		"initialCash": 50000,
		"autoStartAutopilot": false
	}`
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewBufferString(bodyNoAuto)))
	if w3.Code != http.StatusOK {
		t.Fatalf("POST one-click-connect opt-out HTTP %d: %s", w3.Code, w3.Body.String())
	}
	var noAutoResp struct {
		Connected        bool `json:"connected"`
		AutopilotStarted bool `json:"autopilotStarted"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &noAutoResp)
	if !noAutoResp.Connected || noAutoResp.AutopilotStarted {
		t.Fatalf("expected connected=true & autopilotStarted=false when explicitly disabled, got %+v", noAutoResp)
	}

	// 4. Kill-switch active must prevent AutoStartFullAutopilotForBroker from starting bots
	srv.Guardian.SetKillSwitch(true)
	bots, msg := srv.AutoStartFullAutopilotForBroker("ths", "华泰证券", &types.AccountSnapshot{BrokerID: "ths", Equity: 50000}, nil)
	if len(bots) != 0 || msg == "" {
		t.Fatalf("expected 0 bots and warning message under kill-switch, got len=%d msg=%q", len(bots), msg)
	}
}

func TestRiskProfileLeverPlanAndPaperIsolationAPI(t *testing.T) {
	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Seed a running paper simulation bot and a paper order to verify real login isolates them completely!
	wPaperBot := httptest.NewRecorder()
	h.ServeHTTP(wPaperBot, httptest.NewRequest(http.MethodPost, "/api/bots", bytes.NewBufferString(`{
		"name": "模拟盘茅台",
		"brokerId": "paper",
		"symbol": "sh600519",
		"strategyId": "symbol_apex_fusion",
		"riskLevel": 80,
		"allocatedCash": 200000,
		"autoStart": true
	}`)))
	if wPaperBot.Code != http.StatusOK {
		t.Fatalf("create paper bot failed: %d %s", wPaperBot.Code, wPaperBot.Body.String())
	}
	_ = srv.Store.Update(func(st *store.PersistedState) {
		st.Orders = append(st.Orders,
			types.Order{
				ID:       "ord-paper-1",
				BrokerID: "paper",
				Symbol:   "sh600519",
				Side:     "BUY",
				Quantity: 100,
				Price:    1500,
				Status:   "FILLED",
			},
			types.Order{
				ID:       "ord-ths-1",
				BrokerID: "ths",
				Symbol:   "sh510300",
				Side:     "BUY",
				Quantity: 1000,
				Price:    4.1,
				Status:   "FILLED",
			},
		)
	})

	// Connect real broker (ths): must auto-pause the paper bot AND start ths bots
	wConn := httptest.NewRecorder()
	h.ServeHTTP(wConn, httptest.NewRequest(http.MethodPost, "/api/brokers/one-click-connect", bytes.NewBufferString(`{
		"brokerId": "ths",
		"brokerBrand": "国投证券",
		"connectStyle": "live_sync",
		"initialCash": 50000,
		"holdings": [{"symbol": "sh510300", "quantity": 1000, "avgCost": 4.0}]
	}`)))
	if wConn.Code != http.StatusOK {
		t.Fatalf("connect ths failed: %d %s", wConn.Code, wConn.Body.String())
	}
	for _, b := range srv.Daemon.ListBots() {
		if b.BrokerID == "paper" && b.Status == "running" {
			t.Fatalf("paper simulation bot MUST be auto-paused after real broker login: %+v", b)
		}
	}

	// GET /api/portfolio?brokerId=ths must NEVER return paper orders!
	wPf := httptest.NewRecorder()
	h.ServeHTTP(wPf, httptest.NewRequest(http.MethodGet, "/api/portfolio?brokerId=ths", nil))
	if wPf.Code != http.StatusOK {
		t.Fatalf("GET /api/portfolio?brokerId=ths failed: %d %s", wPf.Code, wPf.Body.String())
	}
	var pfResp struct {
		OK     bool          `json:"ok"`
		Orders []types.Order `json:"orders"`
	}
	if err := json.Unmarshal(wPf.Body.Bytes(), &pfResp); err != nil {
		t.Fatal(err)
	}
	if len(pfResp.Orders) != 1 || pfResp.Orders[0].ID != "ord-ths-1" {
		t.Fatalf("expected strictly 1 ths order (zero paper leaks), got %+v", pfResp.Orders)
	}

	// POST /api/autopilot/risk-profile -> conservative updates RiskConfig, Preferences, ths bots, and returns plan!
	wRisk := httptest.NewRecorder()
	h.ServeHTTP(wRisk, httptest.NewRequest(http.MethodPost, "/api/autopilot/risk-profile", bytes.NewBufferString(`{
		"riskProfile": "conservative",
		"brokerId": "ths"
	}`)))
	if wRisk.Code != http.StatusOK {
		t.Fatalf("POST /api/autopilot/risk-profile failed: %d %s", wRisk.Code, wRisk.Body.String())
	}
	var riskResp struct {
		OK          bool             `json:"ok"`
		Preferences struct {
			RiskProfile string `json:"riskProfile"`
		} `json:"preferences"`
		Risk types.RiskConfig `json:"risk"`
		Plan struct {
			BrokerID         string   `json:"brokerId"`
			RiskProfile      string   `json:"riskProfile"`
			RiskProfileLabel string   `json:"riskProfileLabel"`
			AutoOpenArmed    bool     `json:"autoOpenArmed"`
			CapitalGuards    []string `json:"capitalGuards"`
			Items            []struct {
				Symbol string `json:"symbol"`
			} `json:"items"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(wRisk.Body.Bytes(), &riskResp); err != nil {
		t.Fatal(err)
	}
	if !riskResp.OK || riskResp.Preferences.RiskProfile != "conservative" || riskResp.Risk.MaxDrawdownPct != 5.0 {
		t.Fatalf("unexpected conservative risk response: %+v", riskResp)
	}
	if riskResp.Plan.BrokerID != "ths" || !riskResp.Plan.AutoOpenArmed || len(riskResp.Plan.CapitalGuards) < 4 || len(riskResp.Plan.Items) == 0 {
		t.Fatalf("unexpected trading plan snapshot: %+v", riskResp.Plan)
	}

	// GET /api/autopilot/plan?brokerId=ths returns the live trading plan directly
	wPlan := httptest.NewRecorder()
	h.ServeHTTP(wPlan, httptest.NewRequest(http.MethodGet, "/api/autopilot/plan?brokerId=ths", nil))
	if wPlan.Code != http.StatusOK {
		t.Fatalf("GET /api/autopilot/plan failed: %d %s", wPlan.Code, wPlan.Body.String())
	}
}

func TestSecurityCORSAndSmartPickAPI(t *testing.T) {
	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// 1. Cross-origin browser request from untrusted origin MUST be rejected with 403 Forbidden (anti-CSRF)
	evilReq := httptest.NewRequest(http.MethodPost, "/api/orders", bytes.NewBufferString(`{"brokerId":"paper","symbol":"usAAPL","side":"BUY","quantity":1}`))
	evilReq.Header.Set("Origin", "https://evil.example")
	wEvil := httptest.NewRecorder()
	h.ServeHTTP(wEvil, evilReq)
	if wEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for untrusted Origin, got %d %s", wEvil.Code, wEvil.Body.String())
	}

	// 2. Loopback origin MUST be allowed and echoed
	localReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	localReq.Header.Set("Origin", "http://127.0.0.1:18890")
	wLocal := httptest.NewRecorder()
	h.ServeHTTP(wLocal, localReq)
	if wLocal.Code != http.StatusOK || wLocal.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:18890" {
		t.Fatalf("expected 200 OK with echoed loopback CORS, got %d hdr=%q", wLocal.Code, wLocal.Header().Get("Access-Control-Allow-Origin"))
	}

	// 3. POST /api/risk MUST NOT clear active KillSwitchActive and MUST clamp out-of-range numeric values
	srv.Guardian.SetKillSwitch(true)
	wRisk := httptest.NewRecorder()
	h.ServeHTTP(wRisk, httptest.NewRequest(http.MethodPost, "/api/risk", bytes.NewBufferString(`{"killSwitchActive":false,"maxSingleOrderPct":-5,"maxDrawdownPct":999}`)))
	if wRisk.Code != http.StatusOK {
		t.Fatalf("POST /api/risk HTTP %d: %s", wRisk.Code, wRisk.Body.String())
	}
	cfg := srv.Guardian.Config()
	if !cfg.KillSwitchActive {
		t.Fatalf("POST /api/risk MUST NOT clear KillSwitchActive!")
	}
	if cfg.MaxSingleOrderPct != 1.0 || cfg.MaxDrawdownPct != 60.0 {
		t.Fatalf("expected clamped risk limits (1.0 / 60.0), got %+v", cfg)
	}

	// 4. POST /api/autopilot/one-click MUST reject with 423 Locked while KillSwitchActive == true
	wLocked := httptest.NewRecorder()
	h.ServeHTTP(wLocked, httptest.NewRequest(http.MethodPost, "/api/autopilot/one-click", bytes.NewBufferString(`{"brokerId":"paper","riskProfile":"balanced"}`)))
	if wLocked.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked under KillSwitchActive, got %d %s", wLocked.Code, wLocked.Body.String())
	}

	// 5. GET /api/autopilot/smart-pick returns 3 cross-sector affordable A-share targets
	wPick := httptest.NewRecorder()
	h.ServeHTTP(wPick, httptest.NewRequest(http.MethodGet, "/api/autopilot/smart-pick?brokerId=paper&riskProfile=balanced&capital=30000&count=3", nil))
	if wPick.Code != http.StatusOK {
		t.Fatalf("GET /api/autopilot/smart-pick HTTP %d: %s", wPick.Code, wPick.Body.String())
	}
	var pickResp struct {
		OK         bool                 `json:"ok"`
		Candidates []SmartPickCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(wPick.Body.Bytes(), &pickResp); err != nil || !pickResp.OK || len(pickResp.Candidates) != 3 {
		t.Fatalf("unexpected smart-pick response: %s", wPick.Body.String())
	}
	for _, c := range pickResp.Candidates {
		if c.LotCost > 30000 {
			t.Fatalf("smart-pick exceeded capital affordability cap: %+v", c)
		}
	}
}

func TestSmallAccountIndividualStocksAndOpportunityRotation(t *testing.T) {
	// Mock live broker with ¥5,000 cash (exact user scenario!) + 1 real held position (sh601288 农业银行 100股)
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
				Cash:        4200,
				MarketValue: 800,
				Equity:      5000,
				BuyingPower: 4200,
			})
		case "/positions":
			_ = json.NewEncoder(w).Encode([]types.Position{
				{
					BrokerID:     "ths",
					Symbol:       "sh601288",
					DisplayName:  "农业银行",
					Market:       types.MarketCNStock,
					Quantity:     100,
					AvailableQty: 100,
					AvgCost:      7.60,
					CurrentPrice: 7.80,
					MarketValue:  780,
				},
			})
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

	// 1. SmartPickCNTargets on ¥5,000 aggressive account MUST pick >= 2 real individual A-share stocks (NOT 3 ETFs!)
	wPick5k := httptest.NewRecorder()
	h.ServeHTTP(wPick5k, httptest.NewRequest(http.MethodGet, "/api/autopilot/smart-pick?brokerId=paper&riskProfile=aggressive&capital=5000&count=3", nil))
	if wPick5k.Code != http.StatusOK {
		t.Fatalf("smart-pick ¥5k HTTP %d: %s", wPick5k.Code, wPick5k.Body.String())
	}
	var p5k struct {
		OK         bool                 `json:"ok"`
		Candidates []SmartPickCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(wPick5k.Body.Bytes(), &p5k); err != nil || !p5k.OK || len(p5k.Candidates) != 3 {
		t.Fatalf("unexpected ¥5k smart-pick response: %s", wPick5k.Body.String())
	}
	indivCount := 0
	for _, c := range p5k.Candidates {
		if !c.IsETF {
			indivCount++
		}
		if c.LotCost*1.02 > 4300 {
			t.Fatalf("¥5k pick lotCost %.0f exceeds ¥4,300 deploy budget: %+v", c.LotCost, c)
		}
	}
	if indivCount < 2 {
		t.Fatalf("expected >= 2 individual A-share stocks on ¥5,000 account (anti-ETF-monopoly), got %d: %+v", indivCount, p5k.Candidates)
	}
	t.Logf("¥5,000 smart-pick selected %d/3 individual A-share stocks: %+v", indivCount, p5k.Candidates)

	// 2. Connect mock ¥5,000 broker, seed 3 stagnant flat ETF bots + 1 held stock bot (sh601288)
	connPayload, _ := json.Marshal(map[string]any{
		"brokerId":           "ths",
		"brokerBrand":        "国投证券",
		"connectStyle":       "direct_api",
		"endpoint":           mockGW.URL,
		"accountId":          "88005000",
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
		t.Fatalf("risk profile failed: %d %s", wRisk.Code, wRisk.Body.String())
	}

	bHeld, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "农业银行 · 持仓护航", BrokerID: "ths", Symbol: "sh601288", DisplayName: "农业银行",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 1000, AutoStart: false,
	})
	bETF1, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "证券ETF", BrokerID: "ths", Symbol: "sh512880", DisplayName: "证券ETF",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 1100, AutoStart: false,
	})
	bETF2, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "沪深300ETF", BrokerID: "ths", Symbol: "sh510300", DisplayName: "沪深300ETF",
		Interval: "1d", StrategyID: "symbol_apex_fusion", RiskLevel: 88, AllocatedCash: 1100, AutoStart: false,
	})
	bETF3, _ := srv.Daemon.CreateBot(autopilot.CreateBotRequest{
		Name: "创业板ETF", BrokerID: "ths", Symbol: "sz159915", DisplayName: "创业板ETF",
		Interval: "1d", StrategyID: "whale_footprint_sniper", RiskLevel: 88, AllocatedCash: 1100, AutoStart: false,
	})
	for _, id := range []string{bHeld.ID, bETF1.ID, bETF2.ID, bETF3.ID} {
		_, _ = srv.Daemon.SetBotStatus(id, "running")
	}

	// 3. Call POST /api/autopilot/rotate-opportunities -> MUST rotate flat ETFs to individual stocks AND protect held sh601288!
	rotPayload, _ := json.Marshal(map[string]any{"brokerId": "ths", "riskProfile": "aggressive"})
	wRot := httptest.NewRecorder()
	h.ServeHTTP(wRot, httptest.NewRequest(http.MethodPost, "/api/autopilot/rotate-opportunities", bytes.NewReader(rotPayload)))
	if wRot.Code != http.StatusOK {
		t.Fatalf("rotate-opportunities HTTP %d: %s", wRot.Code, wRot.Body.String())
	}
	var rotResp struct {
		OK     bool                      `json:"ok"`
		Result OpportunityRotationResult `json:"result"`
		Bots   []types.BotInstance       `json:"bots"`
	}
	if err := json.Unmarshal(wRot.Body.Bytes(), &rotResp); err != nil || !rotResp.OK {
		t.Fatalf("decode rotate-opportunities failed: %v %s", err, wRot.Body.String())
	}
	if rotResp.Result.ProtectedHeld != 1 {
		t.Fatalf("expected 1 held position strictly protected, got %+v", rotResp.Result)
	}
	if rotResp.Result.RotatedCount < 2 {
		t.Fatalf("expected >= 2 flat ETF bots rotated into individual stocks, got %+v", rotResp.Result)
	}
	heldStillPresent := false
	newIndivStocks := 0
	for _, b := range rotResp.Bots {
		if b.BrokerID != "ths" {
			continue
		}
		if b.Symbol == "sh601288" {
			heldStillPresent = true
		} else if !isCNETFSymbol(b.Symbol) {
			newIndivStocks++
		}
	}
	if !heldStillPresent {
		t.Fatalf("CRITICAL: held position bot sh601288 was deleted during rotation! bots=%+v", rotResp.Bots)
	}
	if newIndivStocks < 2 {
		t.Fatalf("expected >= 2 rotated individual A-share stock bots on ths, got %d (swaps=%+v)", newIndivStocks, rotResp.Result.Swaps)
	}
	t.Logf("Rotation summary: %s", rotResp.Result.Summary)
}


