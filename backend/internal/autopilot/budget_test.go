package autopilot

import (
	"math"
	"testing"

	"quantpulse/internal/types"
)

func TestDynamicOptimalBudgetAllocationAndIdleCashBorrowing(t *testing.T) {
	// Scenario 1: Fast path preserves exact equal split when every slot already affords >= 1 lot
	eqSlots := []BudgetSlot{
		{Key: "b1", Symbol: "sh510300", Market: types.MarketCNStock, MinLotCost: 406, Priority: 0},
		{Key: "b2", Symbol: "sz159915", Market: types.MarketCNStock, MinLotCost: 225, Priority: 1},
	}
	eqOut := ComputeOptimalLotBudgets(45000, 100000, 45, eqSlots)
	if eqOut["b1"] != 22500 || eqOut["b2"] != 22500 {
		t.Fatalf("expected exact equal split 22500/22500 when all slots afford 1 lot, got %+v", eqOut)
	}

	// Scenario 2: Water-filling eliminates sub-100-share starvation when naive equal split would fail
	// Naive equal split of ¥6,000 / 3 = ¥2,000 starves sh600036 (¥3,857/lot)!
	// Optimal water-filling MUST fund sh600036 >= ¥3,857 AND keep both ETFs >= 1 lot with ~100% utilization!
	wfSlots := []BudgetSlot{
		{Key: "cmb", Symbol: "sh600036", Market: types.MarketCNStock, MinLotCost: 3857, Priority: 0},
		{Key: "hs300", Symbol: "sh510300", Market: types.MarketCNStock, MinLotCost: 403, Priority: 1},
		{Key: "sec", Symbol: "sh512880", Market: types.MarketCNStock, MinLotCost: 98, Priority: 2},
	}
	wfOut := ComputeOptimalLotBudgets(6000, 7000, 88, wfSlots)
	if wfOut["cmb"] < 3857 {
		t.Fatalf("expected sh600036 to receive >= 1 full lot (3857), got %.0f (%+v)", wfOut["cmb"], wfOut)
	}
	if wfOut["hs300"] < 403 || wfOut["sec"] < 98 {
		t.Fatalf("expected ETFs to remain >= 1 lot, got %+v", wfOut)
	}
	sumWF := wfOut["cmb"] + wfOut["hs300"] + wfOut["sec"]
	if math.Abs(sumWF-6000) > 3 {
		t.Fatalf("expected ~100%% budget utilization (~6000), got %.0f (%+v)", sumWF, wfOut)
	}
	// Max-min water-filling should lift the two ETFs evenly to ~¥1,071 each!
	if math.Abs(wfOut["hs300"]-wfOut["sec"]) > 2 {
		t.Fatalf("expected water-filled ETFs to be balanced, got hs300=%.0f sec=%.0f", wfOut["hs300"], wfOut["sec"])
	}

	// Scenario 3: Tight total budget packs MAXIMUM feasible tradable stocks instead of fragmenting
	// Total ¥4,500 across slots needing ¥4,000, ¥2,000, ¥400 -> equal split ¥1,500 only affords 1 stock;
	// optimal packing MUST fund the 2 feasible stocks (¥400 + ¥2,000) and water-fill the rest across them!
	tightSlots := []BudgetSlot{
		{Key: "heavy", Symbol: "sh601088", Market: types.MarketCNStock, MinLotCost: 4000, Priority: 0},
		{Key: "mid", Symbol: "sh600036", Market: types.MarketCNStock, MinLotCost: 2000, Priority: 1},
		{Key: "etf", Symbol: "sh510300", Market: types.MarketCNStock, MinLotCost: 400, Priority: 2},
	}
	tightOut := ComputeOptimalLotBudgets(4500, 5000, 88, tightSlots)
	tradableCount := 0
	for _, s := range tightSlots {
		if tightOut[s.Key] >= s.MinLotCost {
			tradableCount++
		}
	}
	if tradableCount < 2 {
		t.Fatalf("expected tight packing to make at least 2 stocks tradable, got %d (%+v)", tradableCount, tightOut)
	}

	// Scenario 4A: Real user screenshot reproduction (¥5,000 aggressive, 3 bots at ¥1,417 each, sh510300 ¥3.971)
	// Probe BUY targetWeight=0.25: static 1417*0.25 = ¥354 < ¥397.10 -> used to drop to qty=0!
	// With sibling idle cash (2834), dynamic idle-cash borrowing MUST deploy cleanly (>= 200 shares)!
	planBorrow := computeDynamicBuyPlan(
		types.MarketCNStock, "sh510300", "ths",
		0.25, 1417, 2834, 4300, 0,
		0, 3.971, 3.971,
		4943, 4943, 75, 88, false,
	)
	if planBorrow.Qty < 200 {
		t.Fatalf("expected dynamic idle-cash borrowing on ¥5k account to buy >= 200 shares, got %+v", planBorrow)
	}

	// Scenario 4B: Single bot (borrowableIdle = 0) with probe BUY targetWeight=0.25 (¥354 < ¥397.10)
	// Automatic 100-share floor top-up MUST promote to 100 shares cleanly!
	planTopUp := computeDynamicBuyPlan(
		types.MarketCNStock, "sh510300", "ths",
		0.25, 1417, 0, 4300, 0,
		0, 3.971, 3.971,
		4943, 4943, 75, 88, false,
	)
	if planTopUp.Qty != 100 || !planTopUp.ToppedUp1Lot {
		t.Fatalf("expected automatic 100-share floor top-up to buy 100 shares, got %+v", planTopUp)
	}

	// Scenario 5: Risk Guardian MUST NEVER be bypassed!
	// ¥6,000 conservative account (MaxSingleOrderPct = 25% -> max ¥1,477), stock minLot = ¥4,000
	planRiskBlocked := computeDynamicBuyPlan(
		types.MarketCNStock, "sh600036", "ths",
		0.80, 2000, 3000, 2700, 0,
		0, 40.0, 40.0,
		6000, 6000, 25, 45, false,
	)
	if planRiskBlocked.Qty != 0 || planRiskBlocked.CapCause != "RISK_CAP" {
		t.Fatalf("expected Risk Guardian cap to block 1-lot top-up (Qty=0, CapCause=RISK_CAP), got %+v", planRiskBlocked)
	}

	// Scenario 6: Portfolio deploy discipline when other positions are already open!
	// ¥10,000 conservative (deployPct=45% -> ¥4,500), already holding ¥4,000 -> only ¥500 deploy headroom left
	planDeployBlocked := computeDynamicBuyPlan(
		types.MarketCNStock, "sh600036", "ths",
		0.50, 1500, 0, 500, 4000,
		0, 20.0, 20.0,
		6000, 10000, 25, 45, false,
	)
	if planDeployBlocked.Qty != 0 || planDeployBlocked.CapCause != "DEPLOY_CAP" {
		t.Fatalf("expected portfolio deploy cap to block over-deployment when already invested, got %+v", planDeployBlocked)
	}

	// Scenario 7: Crypto $10 minimum notional guard prevents sub-$10 dust orders
	planCryptoDust := computeDynamicBuyPlan(
		types.MarketCrypto, "BTCUSDT", "binance",
		0.80, 50000, 0, 50000, 0,
		0, 95000.0, 95000.0,
		1.0, 1.0, 75, 88, false,
	)
	if planCryptoDust.Qty != 0 {
		t.Fatalf("expected $1 crypto buying power to yield Qty=0, got %+v", planCryptoDust)
	}
}
