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
	"sync/atomic"
	"testing"
	"time"

	"quantpulse/internal/risk"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestBinanceSpotAndFuturesPrecisionAndTimeRetry(t *testing.T) {
	var acctCalls atomic.Int32
	var lastOrderQuery string
	var lastOrderPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/time", "/fapi/v1/time":
			_ = json.NewEncoder(w).Encode(map[string]any{"serverTime": time.Now().UnixMilli()})
		case "/api/v3/ticker/price":
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{"symbol": "BTCUSDT", "price": "90000.00"},
				{"symbol": "ETHUSDT", "price": "3200.00"},
			})
		case "/api/v3/exchangeInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"symbols": []map[string]any{{
					"symbol": "BTCUSDT",
					"filters": []map[string]any{
						{"filterType": "LOT_SIZE", "stepSize": "0.00100000", "minQty": "0.00100000", "maxQty": "100.0"},
						{"filterType": "PRICE_FILTER", "tickSize": "0.10"},
						{"filterType": "NOTIONAL", "minNotional": "10.0"},
					},
				}},
			})
		case "/fapi/v1/exchangeInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"symbols": []map[string]any{{
					"symbol": "BTCUSDT",
					"filters": []map[string]any{
						{"filterType": "LOT_SIZE", "stepSize": "0.001", "minQty": "0.001", "maxQty": "50.0"},
						{"filterType": "PRICE_FILTER", "tickSize": "0.10"},
					},
				}},
			})
		case "/api/v3/account":
			// Simulate -1021 timestamp drift on the very first signed call to verify automatic re-sync & retry
			if acctCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":-1021,"msg":"Timestamp for this request is outside of the recvWindow."}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"canTrade": true,
				"balances": []map[string]string{
					{"asset": "USDT", "free": "10000.0", "locked": "0.0"},
					{"asset": "BTC", "free": "0.5", "locked": "0.0"},
				},
			})
		case "/api/v3/order", "/fapi/v1/order":
			lastOrderPath = r.URL.Path
			lastOrderQuery = r.URL.RawQuery
			if r.Method == http.MethodDelete {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "CANCELED"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"orderId":             987654,
				"clientOrderId":       "qp-1",
				"status":              "FILLED",
				"executedQty":         "0.123",
				"cummulativeQuoteQty": "11070.0",
				"price":               "90000.0",
			})
		case "/fapi/v2/account":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalWalletBalance":    "25000.0",
				"totalUnrealizedProfit": "1250.5",
				"totalMarginBalance":    "26250.5",
				"availableBalance":      "18000.0",
			})
		case "/fapi/v2/positionRisk":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"symbol":           "BTCUSDT",
				"positionAmt":      "-0.500",
				"entryPrice":       "92000.0",
				"markPrice":        "90000.0",
				"unRealizedProfit": "1000.0",
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	v, _ := vault.New(t.TempDir())
	_ = v.Set("broker.binance.apiKey", "test-bn-key")
	_ = v.Set("broker.binance.apiSecret", "test-bn-secret")
	ctx := context.Background()

	// 1. Spot mode: -1021 retry + full BTC/USDT equity valuation + LOT_SIZE/PRICE_FILTER quantization
	ad := NewBinanceAdapter(v, types.BrokerProfile{Mode: "live", Endpoint: srv.URL})
	acct, err := ad.GetAccount(ctx)
	if err != nil {
		t.Fatalf("Binance Spot GetAccount (-1021 retry) failed: %v", err)
	}
	// 10000 USDT + 0.5 BTC * 90000 = 55000 USDT!
	if math.Abs(acct.Equity-55000.0) > 1.0 || math.Abs(acct.MarketValue-45000.0) > 1.0 {
		t.Fatalf("expected Binance Spot equity=55000 (mv=45000), got equity=%.2f mv=%.2f", acct.Equity, acct.MarketValue)
	}
	pos, err := ad.GetPositions(ctx)
	if err != nil || len(pos) != 1 || math.Abs(pos[0].CurrentPrice-90000.0) > 0.1 || math.Abs(pos[0].MarketValue-45000.0) > 0.1 {
		t.Fatalf("expected valued BTC position, got err=%v pos=%+v", err, pos)
	}

	// Sub-notional order (< 10 USDT) must be rejected cleanly before hitting exchange
	if _, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTC/USDT", Side: types.SideBuy, Type: types.OrderLimit, Quantity: 0.001, Price: 5.0,
	}, 5.0); err == nil || !strings.Contains(err.Error(), "最小下单额") {
		t.Fatalf("expected MIN_NOTIONAL pre-check error, got %v", err)
	}

	// Quantized LIMIT order: qty 0.1239 -> 0.123, price 85123.47 -> 85123.5
	ord, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTC/USDT", Side: types.SideBuy, Type: types.OrderLimit, Quantity: 0.1239, Price: 85123.47,
	}, 85123.47)
	if err != nil || ord.ID != "987654" {
		t.Fatalf("Binance Spot PlaceOrder failed: err=%v ord=%+v", err, ord)
	}
	if !strings.Contains(lastOrderQuery, "quantity=0.123") || !strings.Contains(lastOrderQuery, "price=85123.5") {
		t.Fatalf("expected quantized qty=0.123 & price=85123.5, got query=%s", lastOrderQuery)
	}

	// 2. USDT-M Futures mode: negative short position + reduceOnly order + cancel
	ad.UpdateProfile(types.BrokerProfile{Enabled: true, Mode: "futures", Endpoint: srv.URL})
	facct, err := ad.GetAccount(ctx)
	if err != nil || math.Abs(facct.Equity-26250.5) > 0.1 {
		t.Fatalf("Binance Futures GetAccount failed: err=%v acct=%+v", err, facct)
	}
	fpos, err := ad.GetPositions(ctx)
	if err != nil || len(fpos) != 1 || fpos[0].Quantity != -0.5 {
		t.Fatalf("expected Binance Futures short -0.5 BTC, got err=%v pos=%+v", err, fpos)
	}
	if _, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTC-USDT", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.2509, ReduceOnly: true,
	}, 90000); err != nil {
		t.Fatalf("Binance Futures reduceOnly close failed: %v", err)
	}
	if lastOrderPath != "/fapi/v1/order" || !strings.Contains(lastOrderQuery, "reduceOnly=true") || !strings.Contains(lastOrderQuery, "quantity=0.25") {
		t.Fatalf("unexpected Binance Futures order path/query: path=%s query=%s", lastOrderPath, lastOrderQuery)
	}
	if err := ad.CancelOrder(ctx, "BTC/USDT", "987654"); err != nil {
		t.Fatalf("Binance Futures CancelOrder failed: %v", err)
	}
}

func TestOKXSpotBaseCcyAndSwapPositionsAndAttachAlgo(t *testing.T) {
	var lastOrderBody map[string]any
	var lastSimHeader string
	var postCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v5/public/time":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": []map[string]string{{"ts": "1766700000000"}}})
		case "/api/v5/public/instruments":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "0",
				"data": []map[string]string{{"lotSz": "0.001", "tickSz": "0.1", "minSz": "0.001", "ctVal": "0.01"}},
			})
		case "/api/v5/account/balance":
			if r.Header.Get("OK-ACCESS-PASSPHRASE") != "good-pass" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":"50113","msg":"Invalid passphrase"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "0",
				"data": []map[string]any{{
					"totalEq": "22000.0",
					"details": []map[string]string{
						{"ccy": "USDT", "availBal": "10000.0", "eq": "10000.0", "eqUsd": "10000.0"},
						{"ccy": "ETH", "availBal": "4.0", "eq": "4.0", "eqUsd": "12000.0", "accAvgPx": "2800.0", "spotUpl": "800.0"},
					},
				}},
			})
		case "/api/v5/account/positions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "0",
				"data": []map[string]string{{
					"instId": "BTC-USDT-SWAP", "pos": "10", "availPos": "10", "avgPx": "88000", "last": "90000", "upl": "200", "uplRatio": "0.02", "notionalUsd": "9000",
				}},
			})
		case "/api/v5/trade/order":
			postCount.Add(1)
			lastSimHeader = r.Header.Get("x-simulated-trading")
			lastOrderBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&lastOrderBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "0",
				"data": []map[string]string{{"ordId": "OKX-7711", "sCode": "0", "sMsg": ""}},
			})
		case "/api/v5/trade/cancel-order":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": []map[string]string{{"ordId": "OKX-7711", "sCode": "0"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	v, _ := vault.New(t.TempDir())
	_ = v.Set("broker.okx.apiKey", "okx-k")
	_ = v.Set("broker.okx.apiSecret", "okx-s")
	_ = v.Set("broker.okx.passphrase", "wrong-pass")
	ctx := context.Background()

	ad := NewOKXAdapter(v, types.BrokerProfile{Mode: "live", Endpoint: srv.URL})
	// Wrong passphrase MUST fail TestConnectivity
	if _, _, err := ad.TestConnectivity(ctx); err == nil {
		t.Fatalf("expected OKX TestConnectivity to fail on invalid passphrase")
	}

	_ = v.Set("broker.okx.passphrase", "good-pass")
	if _, _, err := ad.TestConnectivity(ctx); err != nil {
		t.Fatalf("expected OKX TestConnectivity to succeed with valid passphrase, got %v", err)
	}

	// Combined Spot + SWAP positions must BOTH be returned!
	pos, err := ad.GetPositions(ctx)
	if err != nil || len(pos) != 2 {
		t.Fatalf("expected 2 OKX positions (SWAP BTC + Spot ETH), got err=%v pos=%+v", err, pos)
	}

	// DryRun must NOT hit /api/v5/trade/order
	dryOrd, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTCUSDT", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.15, DryRun: true,
	}, 90000)
	if err != nil || postCount.Load() != 0 || !strings.HasPrefix(dryOrd.ID, "OKX-DRY-") {
		t.Fatalf("OKX DryRun leaked or failed: err=%v posts=%d ord=%+v", err, postCount.Load(), dryOrd)
	}

	// Spot market BUY MUST include tgtCcy="base_ccy" and attachAlgoOrds for SL/TP!
	ord, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTCUSDT", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.1258, StopLoss: 84000, TakeProfit: 98000,
	}, 90000)
	if err != nil || ord.ID != "OKX-7711" {
		t.Fatalf("OKX Spot PlaceOrder failed: err=%v ord=%+v", err, ord)
	}
	if lastOrderBody["tgtCcy"] != "base_ccy" || lastOrderBody["sz"] != "0.125" || lastOrderBody["instId"] != "BTC-USDT" {
		t.Fatalf("CRITICAL OKX spot buy payload mismatch: %+v", lastOrderBody)
	}
	if _, hasAlgo := lastOrderBody["attachAlgoOrds"]; !hasAlgo {
		t.Fatalf("expected attachAlgoOrds in OKX order payload, got %+v", lastOrderBody)
	}

	// Futures Demo mode: BTC-USDT-SWAP, tdMode=cross, reduceOnly=true, x-simulated-trading=1
	ad.UpdateProfile(types.BrokerProfile{Enabled: true, Mode: "futures_testnet", Endpoint: srv.URL})
	if _, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTCUSDT", Side: types.SideSell, Type: types.OrderMarket, Quantity: 5, ReduceOnly: true,
	}, 90000); err != nil {
		t.Fatalf("OKX SWAP PlaceOrder failed: %v", err)
	}
	if lastSimHeader != "1" || lastOrderBody["instId"] != "BTC-USDT-SWAP" || lastOrderBody["tdMode"] != "cross" || lastOrderBody["reduceOnly"] != true {
		t.Fatalf("unexpected OKX SWAP demo payload: sim=%q body=%+v", lastSimHeader, lastOrderBody)
	}
}

func TestBybitV5SignatureSpotLinearAndCancel(t *testing.T) {
	sig := SignBybitV5("1766700000000", "bybit-key", "5000", `{"category":"spot"}`, "bybit-sec")
	if len(sig) != 64 {
		t.Fatalf("expected 64-char hex HMAC-SHA256 for Bybit V5, got %q", sig)
	}

	var lastCreateBody map[string]any
	var lastCancelBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v5/market/time":
			_ = json.NewEncoder(w).Encode(map[string]any{"retCode": 0, "time": time.Now().UnixMilli()})
		case "/v5/market/instruments-info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"retCode": 0,
				"result": map[string]any{
					"list": []map[string]any{{
						"lotSizeFilter": map[string]string{"qtyStep": "0.001", "minOrderQty": "0.001", "maxOrderQty": "100"},
						"priceFilter":   map[string]string{"tickSize": "0.1"},
					}},
				},
			})
		case "/v5/account/wallet-balance":
			if r.Header.Get("X-BAPI-SIGN-TYPE") != "2" || len(r.Header.Get("X-BAPI-SIGN")) != 64 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"retCode": 0,
				"result": map[string]any{
					"list": []map[string]any{{
						"totalEquity":           "31000.0",
						"totalWalletBalance":    "30000.0",
						"totalAvailableBalance": "15000.0",
						"totalPerpUPL":          "1000.0",
						"coin": []map[string]string{
							{"coin": "USDT", "walletBalance": "15000", "usdValue": "15000"},
							{"coin": "SOL", "walletBalance": "80", "availableToWithdraw": "80", "usdValue": "16000"},
						},
					}},
				},
			})
		case "/v5/position/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"retCode": 0,
				"result": map[string]any{
					"list": []map[string]string{{
						"symbol": "ETHUSDT", "side": "Sell", "size": "2.5", "avgPrice": "3300", "markPrice": "3100", "positionValue": "7750", "unrealisedPnl": "500",
					}},
				},
			})
		case "/v5/order/create":
			lastCreateBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&lastCreateBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"retCode": 0,
				"result":  map[string]string{"orderId": "BYB-9901", "orderLinkId": "cid-1"},
			})
		case "/v5/order/cancel":
			lastCancelBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&lastCancelBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"retCode": 0, "result": map[string]string{"orderId": "BYB-9901"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	v, _ := vault.New(t.TempDir())
	_ = v.Set("broker.bybit.apiKey", "bybit-key")
	_ = v.Set("broker.bybit.apiSecret", "bybit-sec")
	ctx := context.Background()

	ad := NewBybitAdapter(v, types.BrokerProfile{Mode: "live", Endpoint: srv.URL})
	if _, msg, err := ad.TestConnectivity(ctx); err != nil || !strings.Contains(msg, "31000.00") {
		t.Fatalf("Bybit TestConnectivity failed: err=%v msg=%q", err, msg)
	}
	spotPos, err := ad.GetPositions(ctx)
	if err != nil || len(spotPos) != 1 || spotPos[0].Symbol != "SOLUSDT" {
		t.Fatalf("Bybit Spot positions failed: err=%v pos=%+v", err, spotPos)
	}
	ord, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "BTC/USDT", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.2569, StopLoss: 85000, TakeProfit: 98000,
	}, 90000)
	if err != nil || ord.ID != "BYB-9901" {
		t.Fatalf("Bybit Spot PlaceOrder failed: err=%v ord=%+v", err, ord)
	}
	if lastCreateBody["category"] != "spot" || lastCreateBody["marketUnit"] != "baseCoin" || lastCreateBody["qty"] != "0.256" {
		t.Fatalf("unexpected Bybit Spot payload: %+v", lastCreateBody)
	}

	// Switch to Linear Perpetuals
	ad.UpdateProfile(types.BrokerProfile{Enabled: true, Mode: "futures", Endpoint: srv.URL})
	linPos, err := ad.GetPositions(ctx)
	if err != nil || len(linPos) != 1 || linPos[0].Quantity != -2.5 {
		t.Fatalf("expected Bybit Linear short -2.5 ETH, got err=%v pos=%+v", err, linPos)
	}
	if _, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "ETHUSDT", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 2.5, ReduceOnly: true,
	}, 3100); err != nil {
		t.Fatalf("Bybit Linear reduceOnly failed: %v", err)
	}
	if lastCreateBody["category"] != "linear" || lastCreateBody["reduceOnly"] != true {
		t.Fatalf("unexpected Bybit Linear payload: %+v", lastCreateBody)
	}
	if err := ad.CancelOrder(ctx, "ETHUSDT", "BYB-9901"); err != nil || lastCancelBody["category"] != "linear" {
		t.Fatalf("Bybit CancelOrder failed: err=%v body=%+v", err, lastCancelBody)
	}
}

func TestAlpacaBracketAndDryRun(t *testing.T) {
	var postCount atomic.Int32
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/orders" && r.Method == http.MethodPost:
			postCount.Add(1)
			lastBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "alp-001", "status": "filled", "filled_qty": "10", "filled_avg_price": "135.50",
			})
		case strings.HasPrefix(r.URL.Path, "/v2/orders/") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	v, _ := vault.New(t.TempDir())
	_ = v.Set("broker.alpaca.apiKey", "apca-k")
	_ = v.Set("broker.alpaca.apiSecret", "apca-s")
	ad := NewAlpacaAdapter(v, types.BrokerProfile{Mode: "paper", Endpoint: srv.URL})
	ctx := context.Background()

	if _, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "usNVDA", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 10, DryRun: true,
	}, 135.5); err != nil || postCount.Load() != 0 {
		t.Fatalf("Alpaca DryRun failed or posted: err=%v posts=%d", err, postCount.Load())
	}

	ord, err := ad.PlaceOrder(ctx, types.OrderRequest{
		Symbol: "usNVDA", Side: types.SideBuy, Type: types.OrderMarket, Quantity: 10, StopLoss: 125.0, TakeProfit: 155.0,
	}, 135.5)
	if err != nil || ord.ID != "alp-001" || lastBody["order_class"] != "bracket" {
		t.Fatalf("Alpaca bracket order failed: err=%v ord=%+v body=%+v", err, ord, lastBody)
	}
	if err := ad.CancelOrder(ctx, "usNVDA", "alp-001"); err != nil {
		t.Fatalf("Alpaca CancelOrder failed: %v", err)
	}
}

func TestMT4AndMT5HedgingCloseCancelAndSymbolNormalization(t *testing.T) {
	cases := map[string]string{
		"XAUUSDm":    "XAUUSD",
		"XAUUSD.pro": "XAUUSD",
		"GOLD.ecn":   "XAUUSD",
		"SILVER_i":   "XAGUSD",
		"EURUSDc":    "EURUSD",
		"USTEC.r":    "NAS100",
		"WTI-std":    "USOIL",
	}
	for raw, want := range cases {
		if got := CanonicalFXSymbol(raw); got != want {
			t.Fatalf("CanonicalFXSymbol(%q) = %q, want %q", raw, got, want)
		}
	}

	// Verify ReduceOnly sends CLOSE|... and CancelMTOrderViaFile sends CANCEL|...
	commonDir := t.TempDir()
	cmdPath := filepath.Join(commonDir, "quantpulse_mt5_cmd.txt")
	replyPath := filepath.Join(commonDir, "quantpulse_mt5_reply.json")

	// Spawn simulated MT5 EA handling 2 commands (CLOSE then CANCEL)
	seenCmds := make(chan string, 2)
	go func() {
		for i := 0; i < 2; i++ {
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				if raw, err := os.ReadFile(cmdPath); err == nil && len(raw) > 0 {
					_ = os.Remove(cmdPath)
					seenCmds <- string(raw)
					_ = os.WriteFile(replyPath, []byte(`{"ok":true,"id":"7788","symbol":"XAUUSDm","avgFillPrice":2665.5}`), 0o644)
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
		}
	}()

	ord, err := PlaceMTOrderViaFile(context.Background(), "mt5", commonDir, types.OrderRequest{
		Symbol: "XAUUSD", Market: types.MarketForex, Side: types.SideSell, Type: types.OrderMarket, Quantity: 0.25, ReduceOnly: true,
	})
	if err != nil || ord.Symbol != "XAUUSD" {
		t.Fatalf("MT5 Hedging CLOSE failed: err=%v ord=%+v", err, ord)
	}
	cmd1 := <-seenCmds
	if !strings.HasPrefix(cmd1, "CLOSE|XAUUSD|0.25") {
		t.Fatalf("expected CLOSE|XAUUSD|0.25..., got %q", cmd1)
	}

	if err := CancelMTOrderViaFile(context.Background(), "mt5", commonDir, "99881"); err != nil {
		t.Fatalf("MT5 CancelMTOrderViaFile failed: %v", err)
	}
	cmd2 := <-seenCmds
	if !strings.HasPrefix(cmd2, "CANCEL|99881|") {
		t.Fatalf("expected CANCEL|99881|..., got %q", cmd2)
	}
}

func TestRiskGuardianAShareOddLotAndPriceLimits(t *testing.T) {
	g := risk.NewGuardian(types.DefaultRiskConfig())
	acct := types.AccountSnapshot{Equity: 200000, Cash: 100000, BuyingPower: 100000}

	// Odd-lot full-position sell (e.g. holding 150 shares from stock dividend) MUST succeed
	pos := &types.Position{Symbol: "sh600519", Market: types.MarketCNStock, Quantity: 150, AvailableQty: 150}
	res := g.Validate(types.OrderRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Side: types.SideSell, Type: types.OrderMarket, Quantity: 150,
	}, acct, pos, 1500)
	if !res.Allowed || res.NormalizedQty != 150 {
		t.Fatalf("expected A-share odd-lot full sell (150) allowed, got %+v", res)
	}

	// Board price-limit checks: ±10% main board, ±20% ChiNext/STAR, ±30% BSE
	if ok, _, _, _ := risk.CheckCNPriceLimit("sh600519", 112.0, 100.0); ok {
		t.Fatalf("expected main board 112.0 (> +10%%) rejected")
	}
	if ok, _, _, _ := risk.CheckCNPriceLimit("sz300750", 119.5, 100.0); !ok {
		t.Fatalf("expected ChiNext 119.5 (within ±20%%) allowed")
	}
	if ok, _, _, _ := risk.CheckCNPriceLimit("sz300750", 121.0, 100.0); ok {
		t.Fatalf("expected ChiNext 121.0 (> +20%%) rejected")
	}
	if ok, _, _, _ := risk.CheckCNPriceLimit("bj832566", 129.0, 100.0); !ok {
		t.Fatalf("expected BSE 129.0 (within ±30%%) allowed")
	}
}
