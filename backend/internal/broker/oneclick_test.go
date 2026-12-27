package broker

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestCNBrokerCatalogIncludesGuotouAndAliases(t *testing.T) {
	cat := CNBrokerCatalog()
	if len(cat) < 20 {
		t.Fatalf("expected >= 20 CN broker presets, got %d", len(cat))
	}
	if cat[0].ID != "guotou" || !cat[0].Featured || !strings.Contains(cat[0].Name, "国投证券") {
		t.Fatalf("expected guotou featured first, got %+v", cat[0])
	}

	for _, query := range []string{"guotou", "国投证券", "安信证券", "国投交易", "安翼", "安睿版", "SDIC", "Essence"} {
		got := ResolveCNBroker(query)
		if got.ID != "guotou" {
			t.Fatalf("ResolveCNBroker(%q) = %s (%s), want guotou", query, got.ID, got.Name)
		}
	}

	for _, query := range []string{"招商证券", "智远一户通", "智远"} {
		if cms := ResolveCNBroker(query); cms.ID != "cms" {
			t.Fatalf("ResolveCNBroker(%q) = %s, want cms", query, cms.ID)
		}
	}
	if custom := ResolveCNBroker("某地方特色证券"); custom.ID != "custom_cn" || custom.Name != "某地方特色证券" {
		t.Fatalf("expected custom_cn fallback for unknown broker, got %+v", custom)
	}
}

func TestOneClickLiveSyncGuotouTPlus1Isolation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)
	ctx := context.Background()

	// Seed 国投证券 (安信证券) in 3-second zero-plugin live_sync mode with ¥200,000 cash + 1,000 pre-existing sh510300 shares.
	resp, err := reg.OneClickConnect(ctx, OneClickConnectRequest{
		BrokerID:     "ths",
		BrokerBrand:  "安信证券",
		ConnectStyle: "live_sync",
		InitialCash:  200000,
		Holdings: []LiveSyncHoldingInput{
			{Symbol: "sh510300", Quantity: 1000, AvgCost: 3.90},
		},
	})
	if err != nil {
		t.Fatalf("OneClickConnect live_sync failed: %v", err)
	}
	if !resp.OK || !resp.Connected || resp.ModeUsed != "live_sync" {
		t.Fatalf("unexpected live_sync connect response: %+v", resp)
	}
	if !strings.Contains(resp.BrokerLabel, "国投证券") {
		t.Fatalf("expected brokerLabel to resolve 安信证券 -> 国投证券, got %q", resp.BrokerLabel)
	}
	if resp.Account == nil || math.Abs(resp.Account.Cash-200000) > 0.01 || !strings.Contains(resp.Account.BrokerName, "国投证券") {
		t.Fatalf("unexpected live_sync account snapshot: %+v", resp.Account)
	}

	// Verify Paper broker remains completely untouched at ¥1,000,000.
	paperBefore, err := reg.Paper.GetAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(paperBefore.Cash-1000000) > 0.01 || math.Abs(paperBefore.Equity-1000000) > 0.01 {
		t.Fatalf("paper account was modified during live_sync setup: %+v", paperBefore)
	}

	// Verify pre-existing 1,000 shares are immediately sellable (AvailableQty == 1000).
	thsAd, err := reg.Get("ths")
	if err != nil {
		t.Fatal(err)
	}
	posList, err := thsAd.GetPositions(ctx)
	if err != nil || len(posList) != 1 || posList[0].Quantity != 1000 || posList[0].AvailableQty != 1000 {
		t.Fatalf("expected 1000 sellable seeded shares, got err=%v pos=%+v", err, posList)
	}

	// Buy 1,000 additional sh510300 shares on ths (live_sync): total must become 2,000 while AvailableQty stays 1,000 (T+1)!
	buyOrd, buyRisk, err := reg.ExecuteGuardedOrder(ctx, types.OrderRequest{
		BrokerID: "ths",
		Symbol:   "sh510300",
		Market:   types.MarketCNStock,
		Side:     types.SideBuy,
		Type:     types.OrderMarket,
		Quantity: 1000,
		Price:    4.00,
	})
	if err != nil || !buyRisk.Allowed || buyOrd.Status != types.OrderFilled {
		t.Fatalf("live_sync buy failed: err=%v risk=%+v ord=%+v", err, buyRisk, buyOrd)
	}

	posAfterBuy, err := thsAd.GetPositions(ctx)
	if err != nil || len(posAfterBuy) != 1 {
		t.Fatalf("expected 1 position after buy, got err=%v pos=%+v", err, posAfterBuy)
	}
	if posAfterBuy[0].Quantity != 2000 || posAfterBuy[0].AvailableQty != 1000 {
		t.Fatalf("T+1 invariant broken after buy: want Qty=2000 Avail=1000, got %+v", posAfterBuy[0])
	}

	// Verify Paper broker is STILL untouched at ¥1,000,000!
	paperAfter, _ := reg.Paper.GetAccount(ctx)
	if math.Abs(paperAfter.Cash-1000000) > 0.01 || math.Abs(paperAfter.Equity-1000000) > 0.01 {
		t.Fatalf("paper account leaked during live_sync order: %+v", paperAfter)
	}

	// Selling 1,000 pre-existing shares succeeds today.
	sellOrd, sellRisk, err := reg.ExecuteGuardedOrder(ctx, types.OrderRequest{
		BrokerID: "ths",
		Symbol:   "sh510300",
		Market:   types.MarketCNStock,
		Side:     types.SideSell,
		Type:     types.OrderMarket,
		Quantity: 1000,
		Price:    4.05,
	})
	if err != nil || !sellRisk.Allowed || sellOrd.Status != types.OrderFilled {
		t.Fatalf("selling pre-existing 1000 shares should succeed: err=%v risk=%+v ord=%+v", err, sellRisk, sellOrd)
	}

	// Attempting to sell the remaining 1,000 newly bought shares same-day MUST be blocked by RISK_T_PLUS_1!
	_, blockedRisk, blockedErr := reg.ExecuteGuardedOrder(ctx, types.OrderRequest{
		BrokerID: "ths",
		Symbol:   "sh510300",
		Market:   types.MarketCNStock,
		Side:     types.SideSell,
		Type:     types.OrderMarket,
		Quantity: 1000,
		Price:    4.05,
	})
	if blockedErr == nil || blockedRisk.Allowed || blockedRisk.RejectCode != "RISK_T_PLUS_1" {
		t.Fatalf("expected RISK_T_PLUS_1 block on same-day bought shares, got err=%v risk=%+v", blockedErr, blockedRisk)
	}
}

func TestNativeGoDirectMT4AndMT5FileBridgeZeroPython(t *testing.T) {
	dir := t.TempDir()
	commonDir := filepath.Join(dir, "Common", "Files")
	if err := os.MkdirAll(commonDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Write mock EA state files for BOTH MT4 and MT5 (zero Python / zero HTTP server running!)
	for _, tc := range []struct {
		ver      string
		stateFn  string
		cmdFn    string
		replyFn  string
		equity   float64
		fillPx   float64
		replyID  string
		brokerSy string
	}{
		{
			ver: "mt4", stateFn: "quantpulse_mt4_state.json", cmdFn: "quantpulse_mt4_cmd.json", replyFn: "quantpulse_mt4_reply.json",
			equity: 52500.50, fillPx: 2658.20, replyID: "MT4-NATIVE-101", brokerSy: "XAUUSDm",
		},
		{
			ver: "mt5", stateFn: "quantpulse_mt5_state.json", cmdFn: "quantpulse_mt5_cmd.txt", replyFn: "quantpulse_mt5_reply.json",
			equity: 68400.75, fillPx: 2659.80, replyID: "MT5-NATIVE-202", brokerSy: "XAUUSD.pro",
		},
	} {
		statePayload := map[string]any{
			"brokerId":      tc.ver,
			"currency":      "USD",
			"cash":          50000.0,
			"equity":        tc.equity,
			"buyingPower":   48000.0,
			"unrealizedPnl": tc.equity - 50000.0,
			"positions": []map[string]any{
				{
					"symbol":        tc.brokerSy,
					"quantity":      0.2,
					"avgCost":       2640.0,
					"currentPrice":  tc.fillPx,
					"unrealizedPnl": 360.0,
				},
			},
		}
		raw, _ := json.Marshal(statePayload)
		if err := os.WriteFile(filepath.Join(commonDir, tc.stateFn), raw, 0o644); err != nil {
			t.Fatal(err)
		}

		dataDir := filepath.Join(dir, "data_"+tc.ver)
		st, err := store.New(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		v, err := vault.New(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		router := market.NewRouter("")
		guard := risk.NewGuardian(types.DefaultRiskConfig())
		reg := NewRegistry(st, v, router, guard)
		ctx := context.Background()

		// Configure with unreachable localhost port + Meta["commonDir"] to prove pure native Go Common/Files IPC works!
		_, err = reg.Configure(tc.ver, BrokerUpdatePayload{
			Enabled:  true,
			Mode:     "bridge",
			Endpoint: "http://127.0.0.1:1",
			Meta:     map[string]string{"commonDir": commonDir},
		})
		if err != nil {
			t.Fatalf("%s Configure failed: %v", tc.ver, err)
		}

		ad, err := reg.Get(tc.ver)
		if err != nil {
			t.Fatal(err)
		}
		_, msg, err := ad.TestConnectivity(ctx)
		if err != nil || !strings.Contains(msg, "原生免 Python") {
			t.Fatalf("%s native TestConnectivity failed: err=%v msg=%q", tc.ver, err, msg)
		}
		acct, err := ad.GetAccount(ctx)
		if err != nil || math.Abs(acct.Equity-tc.equity) > 0.01 {
			t.Fatalf("%s native GetAccount failed: err=%v acct=%+v", tc.ver, err, acct)
		}
		pos, err := ad.GetPositions(ctx)
		wantCanon := CanonicalFXSymbol(tc.brokerSy)
		if err != nil || len(pos) != 1 || pos[0].Symbol != wantCanon || pos[0].DisplayName != tc.brokerSy {
			t.Fatalf("%s native GetPositions failed: err=%v wantCanon=%s wantDisp=%s pos=%+v", tc.ver, err, wantCanon, tc.brokerSy, pos)
		}

		// Spawn simulated MQL4/MQL5 EA goroutine watching cmdFn and writing replyFn.
		cmdPath := filepath.Join(commonDir, tc.cmdFn)
		replyPath := filepath.Join(commonDir, tc.replyFn)
		watchCtx, cancelWatch := context.WithTimeout(ctx, 20*time.Second)
		doneCh := make(chan string, 1)
		go func(wctx context.Context, cPath, rPath, rID, rSym string, rPx float64) {
			for {
				if cmdRaw, rerr := os.ReadFile(cPath); rerr == nil && len(cmdRaw) > 0 {
					_ = os.Remove(cPath)
					rep, _ := json.Marshal(map[string]any{
						"ok":           true,
						"id":           rID,
						"symbol":       rSym,
						"avgFillPrice": rPx,
					})
					_ = os.WriteFile(rPath, rep, 0o644)
					doneCh <- string(cmdRaw)
					return
				}
				select {
				case <-wctx.Done():
					doneCh <- ""
					return
				case <-time.After(15 * time.Millisecond):
				}
			}
		}(watchCtx, cmdPath, replyPath, tc.replyID, tc.brokerSy, tc.fillPx)

		ord, rRes, err := reg.ExecuteGuardedOrder(ctx, types.OrderRequest{
			BrokerID: tc.ver,
			Symbol:   "XAUUSD",
			Market:   types.MarketForex,
			Side:     types.SideBuy,
			Type:     types.OrderMarket,
			Quantity: 0.10,
			Price:    tc.fillPx,
		})
		cancelWatch()
		gotCmd := <-doneCh
		if err != nil || !rRes.Allowed || ord.Status != types.OrderFilled || ord.ID != tc.replyID || ord.Symbol != wantCanon {
			t.Fatalf("%s native file order failed: err=%v risk=%+v ord=%+v cmd=%q", tc.ver, err, rRes, ord, gotCmd)
		}
		if !strings.HasPrefix(gotCmd, "BUY|XAUUSD|0.10|") {
			t.Fatalf("%s unexpected EA command line: %q", tc.ver, gotCmd)
		}
	}
}

func TestSmartSecretCleanAndLocalProxyReachable(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`  API Key: "abc123_XYZ"  ` + "\n", "abc123_XYZ"},
		{`Secret Key: 'sec_9988'` + "\r\n", "sec_9988"},
		{"API_KEY=`key-with-backticks`", "key-with-backticks"},
		{"Passphrase: myPass\n123", "myPass123"},
		{"   ", ""},
	}
	for _, tc := range cases {
		if got := CleanSecretInput(tc.in); got != tc.want {
			t.Fatalf("CleanSecretInput(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Local mock HTTP proxy responds 200 OK to any proxied HTTP request without external internet dependency.
	mockProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("127.0.0.1"))
	}))
	defer mockProxy.Close()

	ctx := context.Background()
	if !testProxyReachable(ctx, mockProxy.URL, "http://example.invalid/ip") {
		t.Fatalf("expected mock HTTP proxy %s to be detected as reachable", mockProxy.URL)
	}
	if testProxyReachable(ctx, "http://127.0.0.1:1", "http://example.invalid/ip") {
		t.Fatal("expected dead port 127.0.0.1:1 to fail proxy reachability check")
	}
}

func TestSyncLiveHoldingsMultiStockAndLiveMTM(t *testing.T) {
	if got := NormalizeHoldingSymbol("600519"); got != "sh600519" {
		t.Fatalf("NormalizeHoldingSymbol(600519) = %q, want sh600519", got)
	}
	if got := NormalizeHoldingSymbol("300750"); got != "sz300750" {
		t.Fatalf("NormalizeHoldingSymbol(300750) = %q, want sz300750", got)
	}
	if got := NormalizeHoldingSymbol("00700"); got != "hk00700" {
		t.Fatalf("NormalizeHoldingSymbol(00700) = %q, want hk00700", got)
	}

	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)

	acct, pos, _, err := reg.SyncLiveHoldings(context.Background(), SyncLiveHoldingsRequest{
		BrokerID:    "ths",
		BrokerBrand: "国投证券",
		UpdateCash:  true,
		Cash:        150000,
		ReplaceAll:  true,
		Holdings: []LiveSyncHoldingInput{
			{Symbol: "510300", Quantity: 2000, AvgCost: 3.80},
			{Symbol: "000001", Quantity: 1000, AvgCost: 11.20},
		},
	})
	if err != nil {
		t.Fatalf("SyncLiveHoldings failed: %v", err)
	}
	if len(pos) != 2 || math.Abs(acct.Cash-150000) > 0.01 || !strings.Contains(acct.BrokerName, "国投证券") {
		t.Fatalf("unexpected synced real account: acct=%+v pos=%+v", acct, pos)
	}

	// Verify deterministic live Mark-To-Market recalculation
	mtmAcct, mtmPos, ok := reg.MarkLiveSyncToMarket("ths", map[string]float64{
		"sh510300": 4.30,  // +0.50 * 2000 = +1000
		"sz000001": 12.20, // +1.00 * 1000 = +1000
	})
	if !ok || len(mtmPos) != 2 {
		t.Fatalf("MarkLiveSyncToMarket failed: ok=%v pos=%+v", ok, mtmPos)
	}
	if math.Abs(mtmAcct.UnrealizedPnL-2000.0) > 0.01 || math.Abs(mtmAcct.TodayPnL-2000.0) > 0.01 {
		t.Fatalf("expected +2000.00 unrealized P&L, got %+v", mtmAcct)
	}
	wantEquity := 150000.0 + 2000*4.30 + 1000*12.20
	if math.Abs(mtmAcct.Equity-wantEquity) > 0.01 {
		t.Fatalf("expected equity %.2f, got %.2f", wantEquity, mtmAcct.Equity)
	}
}

func TestParseHoldingsTextSilkySmartPaste(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.New(dir)
	v, _ := vault.New(dir)
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)

	messyPaste := `
可用资金：18.5万
贵州茅台 100股 成本1520
510300, 2,000, 3.85
平安银行(000001)  1000股  成本价11.20元
宁德时代 300 220.5
`
	res := reg.ParseHoldingsText(context.Background(), messyPaste)
	if !res.HasCash || math.Abs(res.DetectedCash-185000) > 0.01 {
		t.Fatalf("expected DetectedCash=185000, got hasCash=%v cash=%.2f", res.HasCash, res.DetectedCash)
	}
	if len(res.Holdings) != 4 {
		t.Fatalf("expected 4 parsed holdings, got %d: %+v", len(res.Holdings), res.Holdings)
	}
	bySym := map[string]ParsedHoldingItem{}
	for _, h := range res.Holdings {
		bySym[h.Symbol] = h
	}
	if h, ok := bySym["sh600519"]; !ok || h.Quantity != 100 || math.Abs(h.AvgCost-1520) > 0.01 {
		t.Fatalf("unexpected sh600519 parse: %+v", h)
	}
	if h, ok := bySym["sh510300"]; !ok || h.Quantity != 2000 || math.Abs(h.AvgCost-3.85) > 0.01 {
		t.Fatalf("unexpected sh510300 parse: %+v", h)
	}
	if h, ok := bySym["sz000001"]; !ok || h.Quantity != 1000 || math.Abs(h.AvgCost-11.20) > 0.01 {
		t.Fatalf("unexpected sz000001 parse: %+v", h)
	}
	if h, ok := bySym["sz300750"]; !ok || h.Quantity != 300 || math.Abs(h.AvgCost-220.5) > 0.01 {
		t.Fatalf("unexpected sz300750 parse: %+v", h)
	}
}

func TestSendTestWebhookAlert(t *testing.T) {
	received := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if b, ok := body["body"].(string); ok {
			received = b
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := SendTestWebhookAlert(context.Background(), srv.URL, "国投证券"); err != nil {
		t.Fatalf("SendTestWebhookAlert failed: %v", err)
	}
	if !strings.Contains(received, "国投证券") {
		t.Fatalf("expected webhook payload to include broker label, got %q", received)
	}
	if err := SendTestWebhookAlert(context.Background(), "not-a-url", "国投证券"); err == nil {
		t.Fatal("expected invalid URL to return error")
	}
}

func TestDirectAPIBrokerGatewayUnattendedExecution(t *testing.T) {
	const secret = "qp_guotou_live_token_2026"
	var orderPlaced bool
	var canceledID string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true,"mode":"qmt","brokerLabel":"国投证券"}`))
		case "/account":
			_, _ = w.Write([]byte(`{"currency":"CNY","cash":250000,"marketValue":150000,"equity":400000,"buyingPower":250000,"initialEquity":390000,"peakEquity":400000}`))
		case "/positions":
			_, _ = w.Write([]byte(`[{"brokerId":"ths","symbol":"sh510300","market":"CN_STOCK","quantity":10000,"availableQty":10000,"avgCost":3.80,"currentPrice":4.00,"marketValue":40000,"unrealizedPnl":2000}]`))
		case "/order":
			orderPlaced = true
			_, _ = w.Write([]byte(`{"id":"QMT-888001","symbol":"sh510300","side":"BUY","quantity":1000,"price":4.01,"avgFillPrice":4.01,"status":"SUBMITTED"}`))
		case "/cancel":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			canceledID = body["orderId"]
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)

	ctx := context.Background()
	res, err := reg.OneClickConnect(ctx, OneClickConnectRequest{
		BrokerID:     "ths",
		BrokerBrand:  "国投证券",
		ConnectStyle: "direct_api",
		Endpoint:     srv.URL,
		APIKey:       secret,
		AccountID:    "8801234567",
	})
	if err != nil || !res.OK || !res.Connected || res.ModeUsed != "bridge" {
		t.Fatalf("direct_api connect failed: err=%v res=%+v", err, res)
	}
	if res.Account == nil || math.Abs(res.Account.Equity-400000) > 0.01 {
		t.Fatalf("unexpected direct_api account equity: %+v", res.Account)
	}

	ad, _ := reg.Get("ths")
	pos, err := ad.GetPositions(ctx)
	if err != nil || len(pos) != 1 || pos[0].Symbol != "sh510300" || pos[0].Quantity != 10000 {
		t.Fatalf("unexpected direct_api positions: err=%v pos=%+v", err, pos)
	}

	ord, _, err := reg.ExecuteGuardedOrder(ctx, types.OrderRequest{
		BrokerID: "ths",
		Symbol:   "sh510300",
		Market:   types.MarketCNStock,
		Side:     types.SideBuy,
		Type:     types.OrderMarket,
		Quantity: 1000,
		Price:    4.01,
		Reason:   "无人值守自动托管买入测试",
	})
	if err != nil || !orderPlaced || ord.ID != "QMT-888001" {
		t.Fatalf("unattended direct_api order failed: err=%v placed=%v ord=%+v", err, orderPlaced, ord)
	}

	if err := ad.CancelOrder(ctx, "sh510300", "QMT-888001"); err != nil || canceledID != "QMT-888001" {
		t.Fatalf("direct_api cancel failed: err=%v canceledID=%q", err, canceledID)
	}
}

func TestLaunchBrokerLoginAutoAttach(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)
	defer reg.StopLoginWatch()

	// 1. When no local broker client is running, LaunchBrokerLogin returns verified official download URLs
	status := reg.LaunchBrokerLogin(context.Background(), "ths", "国投证券", "", "", nil)
	if status.Phase == "" || status.OfficialDownloadURL == "" || status.THSDownloadURL == "" {
		t.Fatalf("expected official & THS download URLs in LaunchBrokerLogin, got: %+v", status)
	}
	if !strings.Contains(status.OfficialDownloadURL, "essence.com.cn") {
		t.Fatalf("expected Guotou official download URL, got: %s", status.OfficialDownloadURL)
	}
	stopped := reg.StopLoginWatch()
	if stopped.Active {
		t.Fatalf("expected StopLoginWatch to deactivate watcher, got: %+v", stopped)
	}

	// 2. When a live broker gateway comes online at the endpoint, LaunchBrokerLogin connects immediately
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true,"mode":"qmt"}`))
		case "/account":
			_, _ = w.Write([]byte(`{"currency":"CNY","cash":500000,"equity":500000,"buyingPower":500000}`))
		case "/positions":
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	// Configure ths endpoint to our mock gateway so auto_pc probe discovers it immediately
	_, _ = reg.Configure("ths", BrokerUpdatePayload{Enabled: true, Mode: "bridge", Endpoint: srv.URL})
	connectedCh := make(chan LoginWatchStatus, 1)
	res := reg.LaunchBrokerLogin(context.Background(), "ths", "国投证券", "", srv.URL, func(s LoginWatchStatus, _ []types.BrokerProfile) {
		if s.Phase == "connected" {
			select {
			case connectedCh <- s:
			default:
			}
		}
	})
	if res.Phase != "connected" || res.Account == nil || math.Abs(res.Account.Equity-500000) > 0.01 {
		t.Fatalf("expected immediate auto-attach when gateway is online, got: %+v", res)
	}
}

func TestSmartConnectAndAutoReconnectSelfHealing(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)
	defer reg.StopLoginWatch()

	var authed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"ok":true,"mode":"qmt"}`))
		case "/account":
			if !authed {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"not logged in yet"}`))
				return
			}
			_, _ = w.Write([]byte(`{"currency":"CNY","cash":380000,"equity":620000,"marketValue":240000,"buyingPower":380000}`))
		case "/positions":
			if !authed {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`[{"brokerId":"ths","symbol":"sh600519","market":"CN_STOCK","quantity":100,"availableQty":100,"avgCost":1500,"currentPrice":1600,"marketValue":160000,"unrealizedPnl":10000}]`))
		}
	}))
	defer srv.Close()

	// 1. Half-logged-in gateway (/health ok, /account 503) MUST NOT fake-connect!
	authed = false
	res1, err := reg.SmartConnect(context.Background(), OneClickConnectRequest{
		BrokerID:    "ths",
		BrokerBrand: "国投证券",
		Endpoint:    srv.URL,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Connected {
		t.Fatalf("expected SmartConnect to refuse fake-connect when /account fails, got %+v", res1)
	}
	reg.StopLoginWatch()

	// 2. Once logged in, SmartConnect succeeds and returns real equity & positions
	authed = true
	res2, err := reg.SmartConnect(context.Background(), OneClickConnectRequest{
		BrokerID:     "ths",
		BrokerBrand:  "国投证券",
		ConnectStyle: "direct_api",
		Endpoint:     srv.URL,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Connected || res2.Account == nil || math.Abs(res2.Account.Equity-620000) > 0.01 || len(res2.Positions) != 1 {
		t.Fatalf("expected verified SmartConnect with equity 620000 and 1 position, got %+v", res2)
	}

	// 3. Simulate transient drop -> TryAutoReconnect heals it cleanly
	if ad, aerr := reg.Get("ths"); aerr == nil {
		if lb, ok := ad.(*LocalBridgeAdapter); ok {
			lb.setConnected(false, 0, "simulated drop")
		}
	}
	// Reset cooldown map so test runs deterministically
	autoReconnectMu.Lock()
	delete(autoReconnectLast, "ths")
	autoReconnectMu.Unlock()

	if !reg.TryAutoReconnect(context.Background(), "ths") {
		t.Fatalf("expected TryAutoReconnect to self-heal live gateway")
	}
	ad, _ := reg.Get("ths")
	if !ad.Profile().Connected {
		t.Fatalf("expected ths broker profile to be connected after TryAutoReconnect")
	}
}

func TestWindowsWin32CrashSafetyInvariantsAndGuotouPicker(t *testing.T) {
	// 1. Static safety audit on cn_win32_windows.go:
	//    - MUST allocate at most 2 singleton syscall.NewCallback slots (never inside loops/per-call -> prevents Go's 2000-slot Windows crash!)
	//    - MUST NOT use blocking SendMessageW or unbounded wmGetTextLength allocation
	raw, err := os.ReadFile("cn_win32_windows.go")
	if err != nil {
		t.Fatalf("failed to read cn_win32_windows.go: %v", err)
	}
	src := string(raw)
	if cnt := strings.Count(src, "syscall.NewCallback("); cnt != 2 {
		t.Fatalf("cn_win32_windows.go must allocate exactly 2 singleton syscall.NewCallback slots (got %d) to prevent Windows 2000-callback panic", cnt)
	}
	if !strings.Contains(src, "cbInitOnce.Do(") {
		t.Fatalf("cn_win32_windows.go must guard syscall.NewCallback inside sync.Once")
	}
	if strings.Contains(src, "procSendMessageW") || strings.Contains(src, "wmGetTextLength") {
		t.Fatalf("cn_win32_windows.go must use bounded buffers + SendMessageTimeoutW, never blocking SendMessageW or unbounded wmGetTextLength")
	}

	// 2. pickBrokerLoginExecutable launches matched Tc.exe (independent trade client) over TdxW.exe when only TDX/broker clients exist
	preset := ResolveCNBroker("国投证券")
	tdxOnlyScan := &LocalEnvScanResult{
		OS:       "windows",
		TDXPaths: []string{`D:\国投证券安睿版\TdxW.exe`, `D:\安信证券\Tc.exe`},
	}
	if picked := pickBrokerLoginExecutable(tdxOnlyScan, preset); picked != `D:\安信证券\Tc.exe` {
		t.Fatalf("expected pickBrokerLoginExecutable to prefer matched Tc.exe over TdxW.exe, got %q", picked)
	}
	tdxwOnlyScan := &LocalEnvScanResult{
		OS:       "windows",
		TDXPaths: []string{`D:\国投证券安睿版\TdxW.exe`},
	}
	if picked := pickBrokerLoginExecutable(tdxwOnlyScan, preset); picked != `D:\国投证券安睿版\TdxW.exe` {
		t.Fatalf("expected pickBrokerLoginExecutable to launch installed TdxW.exe, got %q", picked)
	}

	// 3. Universal 同花顺 xiadan.exe should still be preferred over TDX when no QMT is installed
	thsScan := &LocalEnvScanResult{
		OS:          "windows",
		XiadanPaths: []string{`C:\同花顺软件\同花顺\xiadan.exe`},
		TDXPaths:    []string{`D:\国投证券安睿版\TdxW.exe`},
	}
	if picked := pickBrokerLoginExecutable(thsScan, preset); picked != `C:\同花顺软件\同花顺\xiadan.exe` {
		t.Fatalf("expected xiadan.exe to be selected, got %q", picked)
	}
}

func TestAutoDetectMajorCNBrokersAndCancelOrder(t *testing.T) {
	// 1. Auto-detect major A-share brokers from window titles and exe paths
	cases := []struct {
		title string
		path  string
		want  string
	}{
		{"国投证券网上交易系统5.0", `D:\SDIC\xiadan.exe`, "guotou"},
		{"东方财富证券 PC 交易端", `C:\EastMoney\mainfree.exe`, "dongcai"},
		{"华泰证券涨乐财富通", `D:\HTZQ\xiadan.exe`, "huatai"},
		{"中信证券至信全能版", `C:\CITICS\xiadan.exe`, "citic"},
		{"招商证券智远一户通", `D:\CMS\TdxW.exe`, "cms"},
		{"中国银河证券双子星", `D:\YHZQ\xiadan.exe`, "galaxy"},
		{"国泰君安君弘交易", `C:\GTJA\xiadan.exe`, "gtja"},
	}
	for _, tc := range cases {
		got, ok := DetectCNBrokerFromHint(tc.title, tc.path)
		if !ok || got.ID != tc.want {
			t.Fatalf("DetectCNBrokerFromHint(%q, %q) = (%v, %s), want %s", tc.title, tc.path, ok, got.ID, tc.want)
		}
	}

	// 2. Registry.CancelOrder cancels a pending/submitted order cleanly and rejects cancelling already-filled orders
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(st, v, market.NewRouter(""), risk.NewGuardian(types.DefaultRiskConfig()))

	pendingID := "ORD-PENDING-1"
	filledID := "ORD-FILLED-1"
	_ = st.Update(func(ps *store.PersistedState) {
		ps.Orders = []types.Order{
			{ID: pendingID, BrokerID: "paper", Symbol: "sh600519", Side: types.SideBuy, Quantity: 100, Price: 1500, Status: types.OrderSubmitted},
			{ID: filledID, BrokerID: "paper", Symbol: "usAAPL", Side: types.SideBuy, Quantity: 10, Price: 230, Status: types.OrderFilled},
		}
	})

	canceled, err := reg.CancelOrder(context.Background(), "paper", "sh600519", pendingID)
	if err != nil || canceled.Status != types.OrderCanceled {
		t.Fatalf("expected pending order to be canceled, got err=%v ord=%+v", err, canceled)
	}
	if _, err := reg.CancelOrder(context.Background(), "paper", "usAAPL", filledID); err == nil {
		t.Fatalf("expected error when cancelling an already-filled order")
	}
}
