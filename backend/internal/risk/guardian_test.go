package risk

import (
	"testing"

	"quantpulse/internal/types"
)

func TestGuardianStrictBlocks(t *testing.T) {
	cfg := types.DefaultRiskConfig()
	g := NewGuardian(cfg)
	acct := types.AccountSnapshot{
		InitialEquity: 1000000,
		Cash:          1000000,
		Equity:        1000000,
		BuyingPower:   1000000,
		PeakEquity:    1000000,
	}

	// 1. A-share odd lot buy auto-rounds down to 100-share lots; <100 rejected
	res := g.Validate(types.OrderRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 50,
	}, acct, nil, 1500)
	if res.Allowed || res.RejectCode != "RISK_CN_LOT_SIZE" {
		t.Fatalf("expected RISK_CN_LOT_SIZE for 50 shares, got %+v", res)
	}

	res = g.Validate(types.OrderRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 145, DryRun: true,
	}, acct, nil, 1500)
	if !res.Allowed || res.NormalizedQty != 100 {
		t.Fatalf("expected normalized 100 shares, got %+v", res)
	}

	// 2. A-share T+1 block when AvailableQty == 0
	posCN := &types.Position{Symbol: "sh600519", Market: types.MarketCNStock, Quantity: 100, AvailableQty: 0}
	res = g.Validate(types.OrderRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Side: types.SideSell, Type: types.OrderMarket, Quantity: 100,
	}, acct, posCN, 1500)
	if res.Allowed || res.RejectCode != "RISK_T_PLUS_1" {
		t.Fatalf("expected RISK_T_PLUS_1 block, got %+v", res)
	}

	// 3. Fat-finger limit price guard (>5% deviation)
	res = g.Validate(types.OrderRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideBuy, Type: types.OrderLimit, Quantity: 0.5, Price: 120000,
	}, acct, nil, 85000)
	if res.Allowed || res.RejectCode != "RISK_FAT_FINGER" {
		t.Fatalf("expected RISK_FAT_FINGER block, got %+v", res)
	}

	// 4. Single order > 25% equity rejected
	res = g.Validate(types.OrderRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 5.0,
	}, acct, nil, 80000) // 400k = 40% > 25%
	if res.Allowed || res.RejectCode != "RISK_SINGLE_ORDER_LIMIT" {
		t.Fatalf("expected RISK_SINGLE_ORDER_LIMIT, got %+v", res)
	}

	// 5. Daily loss limit blocks new buys, but STILL ALLOWS closing/reducing risk!
	lossAcct := acct
	lossAcct.TodayPnLPct = -4.2
	res = g.Validate(types.OrderRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 0.5,
	}, lossAcct, nil, 80000)
	if res.Allowed || res.RejectCode != "RISK_DAILY_LOSS_LIMIT" {
		t.Fatalf("expected RISK_DAILY_LOSS_LIMIT for new buy, got %+v", res)
	}

	posBTC := &types.Position{Symbol: "BTCUSDT", Market: types.MarketCrypto, Quantity: 1.0, AvailableQty: 1.0}
	res = g.Validate(types.OrderRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideSell, Type: types.OrderMarket, Quantity: 1.0, ReduceOnly: true, DryRun: true,
	}, lossAcct, posBTC, 80000)
	if !res.Allowed {
		t.Fatalf("expected reduce-only close to pass during daily loss halt, got %+v", res)
	}

	// 6. Hard Emergency Kill-Switch blocks EVERYTHING
	g.SetKillSwitch(true)
	res = g.Validate(types.OrderRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Side: types.SideSell, Type: types.OrderMarket, Quantity: 1.0, ReduceOnly: true,
	}, acct, posBTC, 80000)
	if res.Allowed || res.RejectCode != "RISK_KILL_SWITCH" {
		t.Fatalf("expected RISK_KILL_SWITCH to block everything, got %+v", res)
	}
	g.SetKillSwitch(false)

	// 7. Storm rate limiter
	g.UpdateConfig(types.RiskConfig{MaxOrdersPerMinute: 3, MaxSingleOrderPct: 50, MaxSymbolExposurePct: 80})
	for i := 0; i < 3; i++ {
		r := g.Validate(types.OrderRequest{
			Symbol: "usAAPL", Market: types.MarketUSStock, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 10,
		}, acct, nil, 200)
		if !r.Allowed {
			t.Fatalf("order %d should pass: %+v", i, r)
		}
	}
	r4 := g.Validate(types.OrderRequest{
		Symbol: "usAAPL", Market: types.MarketUSStock, Side: types.SideBuy, Type: types.OrderMarket, Quantity: 10,
	}, acct, nil, 200)
	if r4.Allowed || r4.RejectCode != "RISK_RATE_LIMIT" {
		t.Fatalf("4th order should hit RISK_RATE_LIMIT, got %+v", r4)
	}
}
