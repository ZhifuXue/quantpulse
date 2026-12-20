package broker

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestBinanceOfficialHMACVector(t *testing.T) {
	// Official Binance API documentation test vector
	query := "symbol=LTCBTC&side=BUY&type=LIMIT&timeInForce=GTC&quantity=1&price=0.1&recvWindow=5000&timestamp=1499827319559"
	secret := "NhqPtmdSJYdKjVHjA7PZj4Mge3R5YNiP1e3UZjInClVN65XAbvqqM6A7H5fATj0j"
	expected := "c8db56825ae71d6d79447849e617115f4a920fa2acdcab2b053c4b2838bd6b71"
	got := SignBinanceQuery(query, secret)
	if got != expected {
		t.Fatalf("Binance HMAC mismatch:\ngot:  %s\nwant: %s", got, expected)
	}
}

func TestOKXSignatureNonEmpty(t *testing.T) {
	sig := SignOKX("2026-12-20T00:00:00.000Z", "POST", "/api/v5/trade/order", `{"instId":"BTC-USDT"}`, "test-secret")
	if len(sig) < 32 {
		t.Fatalf("unexpected OKX base64 HMAC signature: %q", sig)
	}
}

func TestPaperBrokerDoubleEntryAccountingAndTPlus1(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	pb := NewPaperBroker(st)
	ctx := context.Background()

	// Buy 200 shares of A-share sh600519 @ 1500
	ord, err := pb.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 200,
	}, 1500)
	if err != nil || ord.Status != types.OrderFilled {
		t.Fatalf("paper buy failed: %v %+v", err, ord)
	}
	pos := pb.GetPosition("sh600519")
	if pos == nil || pos.Quantity != 200 || pos.AvailableQty != 0 {
		t.Fatalf("expected T+1 locked 200 shares (avail 0), got %+v", pos)
	}

	// Execute 50 roundtrip Crypto trades and assert Cash + MarketValue == Equity invariant
	for i := 0; i < 50; i++ {
		pxBuy := 80000.0 + float64(i)*120.0
		pxSell := pxBuy * 1.012
		if _, err := pb.PlaceOrder(ctx, types.OrderRequest{
			Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.25,
		}, pxBuy); err != nil {
			t.Fatalf("crypto buy %d failed: %v", i, err)
		}
		if _, err := pb.PlaceOrder(ctx, types.OrderRequest{
			Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideSell, Type: types.OrderMarket, Quantity: 0.25,
		}, pxSell); err != nil {
			t.Fatalf("crypto sell %d failed: %v", i, err)
		}
	}

	acct := pb.MarkToMarket(map[string]float64{"sh600519": 1545.0})
	if math.Abs((acct.Cash+acct.MarketValue)-acct.Equity) > 0.01 {
		t.Fatalf("double-entry accounting violated: cash=%.4f mv=%.4f eq=%.4f", acct.Cash, acct.MarketValue, acct.Equity)
	}
	if acct.Equity <= acct.InitialEquity {
		t.Fatalf("expected profitable net equity after winning trades, got %.2f", acct.Equity)
	}
}

func TestMT5LocalBridgeRoundtrip(t *testing.T) {
	mockBridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "terminal": "MetaTrader 5 Mock"})
		case "/account":
			_ = json.NewEncoder(w).Encode(types.AccountSnapshot{Currency: "USD", Cash: 50000, Equity: 52000, BuyingPower: 48000})
		case "/positions":
			_ = json.NewEncoder(w).Encode([]types.Position{})
		case "/order":
			var req types.OrderRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(types.Order{
				ID: "MT5-88001", Symbol: req.Symbol, Side: req.Side, Quantity: req.Quantity, AvgFillPrice: 2655.4, Status: types.OrderFilled,
			})
		}
	}))
	defer mockBridge.Close()

	dir := t.TempDir()
	st, _ := store.New(dir)
	v, _ := vault.New(dir)
	router := market.NewRouter("")
	guard := risk.NewGuardian(types.DefaultRiskConfig())
	reg := NewRegistry(st, v, router, guard)

	_, err := reg.Configure("mt5", BrokerUpdatePayload{
		Enabled:  true,
		Mode:     "bridge",
		Endpoint: mockBridge.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	ad, _ := reg.Get("mt5")
	_, msg, err := ad.TestConnectivity(context.Background())
	if err != nil {
		t.Fatalf("MT5 bridge health failed: %v", err)
	}
	if msg == "" {
		t.Fatal("expected non-empty MT5 bridge health message")
	}

	ord, riskRes, err := reg.ExecuteGuardedOrder(context.Background(), types.OrderRequest{
		BrokerID: "mt5", Symbol: "XAUUSD", Market: types.MarketForex, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 1.0, Price: 2655.0,
	})
	if err != nil || !riskRes.Allowed || ord.ID != "MT5-88001" {
		t.Fatalf("MT5 guarded bridge order failed: err=%v risk=%+v ord=%+v", err, riskRes, ord)
	}
}
