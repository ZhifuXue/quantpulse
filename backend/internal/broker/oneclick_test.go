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

	for _, query := range []string{"guotou", "国投证券", "安信证券", "智远一户通", "SDIC", "Essence"} {
		got := ResolveCNBroker(query)
		if got.ID != "guotou" {
			t.Fatalf("ResolveCNBroker(%q) = %s (%s), want guotou", query, got.ID, got.Name)
		}
	}

	if cms := ResolveCNBroker("招商证券"); cms.ID != "cms" {
		t.Fatalf("ResolveCNBroker(招商证券) = %s, want cms", cms.ID)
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
		if err != nil || len(pos) != 1 || pos[0].Symbol != tc.brokerSy {
			t.Fatalf("%s native GetPositions failed: err=%v pos=%+v", tc.ver, err, pos)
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
		if err != nil || !rRes.Allowed || ord.Status != types.OrderFilled || ord.ID != tc.replyID || ord.Symbol != tc.brokerSy {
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
