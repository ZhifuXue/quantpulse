package autopilot

import (
	"context"
	"math"
	"testing"
	"time"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/strategy"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestComputeCapitalShieldStopRatchet(t *testing.T) {
	avg := 100.0

	// 1. Fresh entry at cost => conservative hard floor = -3.5% (96.5), balanced = -5.5% (94.5), aggressive = -7.5% (92.5)
	sCons, _ := computeCapitalShieldStop(avg, 100.0, 0, 0.08, 35)
	if math.Abs(sCons-96.5) > 0.01 {
		t.Fatalf("expected conservative hard stop floor 96.50, got %.4f", sCons)
	}
	sBal, _ := computeCapitalShieldStop(avg, 100.0, 0, 0.09, 65)
	if math.Abs(sBal-94.5) > 0.01 {
		t.Fatalf("expected balanced hard stop floor 94.50, got %.4f", sBal)
	}
	sAgg, _ := computeCapitalShieldStop(avg, 100.0, 0, 0.12, 88)
	if math.Abs(sAgg-92.5) > 0.01 {
		t.Fatalf("expected aggressive hard stop floor 92.50, got %.4f", sAgg)
	}

	// 2. Breakeven shield triggers once gain >= +3.2% (balanced) => locks >= avgCost * 1.003 (100.30)
	sBE, noteBE := computeCapitalShieldStop(avg, 103.5, sBal, 0.06, 65)
	if sBE < 100.30-0.01 {
		t.Fatalf("expected breakeven lock >= 100.30 at +3.5%% gain, got %.4f (note=%q)", sBE, noteBE)
	}

	// 3. Profit lock at +9% => locks 55% of gain (>= 104.95)
	sMid, _ := computeCapitalShieldStop(avg, 109.0, sBE, 0.06, 65)
	if sMid < 104.95-0.01 {
		t.Fatalf("expected 55%% profit lock >= 104.95 at +9%% gain, got %.4f", sMid)
	}

	// 4. High profit lock at +16% => locks 72% of gain (>= 111.52)
	sHigh, _ := computeCapitalShieldStop(avg, 116.0, sMid, 0.06, 65)
	if sHigh < 111.52-0.01 {
		t.Fatalf("expected 72%% profit lock >= 111.52 at +16%% gain, got %.4f", sHigh)
	}

	// 5. Monotonic ratchet: when price pulls back to 112.0, stop must NEVER move down below sHigh!
	sPullback, _ := computeCapitalShieldStop(avg, 112.0, sHigh, 0.06, 65)
	if sPullback < sHigh-1e-6 {
		t.Fatalf("stop moved downward on pullback: was %.4f now %.4f", sHigh, sPullback)
	}
}

func TestPausePaperBotsAndApplyRiskProfileAndScopedStop(t *testing.T) {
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
	guard := risk.NewGuardian(st.Snapshot().RiskConfig)
	reg := broker.NewRegistry(st, v, router, guard)
	d := NewDaemon(st, router, reg, guard, nil, nil)

	// Create 1 paper bot and 2 ths live bots
	paperBot, err := d.CreateBot(CreateBotRequest{
		Name:          "模拟盘测试",
		BrokerID:      "paper",
		Symbol:        "sh600519",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     85,
		AllocatedCash: 200000,
		AutoStart:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	liveBot1, err := d.CreateBot(CreateBotRequest{
		Name:          "国投实盘1",
		BrokerID:      "ths",
		Symbol:        "sh510300",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     88,
		AllocatedCash: 40000,
		AutoStart:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	liveBot2, err := d.CreateBot(CreateBotRequest{
		Name:          "国投实盘2",
		BrokerID:      "ths",
		Symbol:        "sz159915",
		StrategyID:    "symbol_apex_fusion",
		RiskLevel:     88,
		AllocatedCash: 40000,
		AutoStart:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. PausePaperBots pauses paperBot ONLY, leaving ths bots running
	paused := d.PausePaperBots()
	if paused != 1 {
		t.Fatalf("expected 1 paper bot paused, got %d", paused)
	}
	for _, b := range d.ListBots() {
		if b.ID == paperBot.ID && b.Status != "paused" {
			t.Fatalf("paper bot should be paused, got %s", b.Status)
		}
		if (b.ID == liveBot1.ID || b.ID == liveBot2.ID) && b.Status != "running" {
			t.Fatalf("ths bot %s should still be running, got %s", b.ID, b.Status)
		}
	}

	// 2. ApplyRiskProfile("ths", "conservative", 100000) updates ths bots to riskLevel=35 and 45% equity / 2 = 22500 each, without touching paperBot!
	bots := d.ApplyRiskProfile("ths", "conservative", 100000)
	for _, b := range bots {
		if b.ID == paperBot.ID && b.RiskLevel != 85 {
			t.Fatalf("paperBot riskLevel should remain 85, got %d", b.RiskLevel)
		}
		if b.BrokerID == "ths" {
			if b.RiskLevel != 35 || math.Abs(b.AllocatedCash-22500) > 1 {
				t.Fatalf("expected ths bot riskLevel=35 cash=22500, got risk=%d cash=%.2f", b.RiskLevel, b.AllocatedCash)
			}
		}
	}

	// 3. StopBotsForBroker("ths", false) pauses ths bots only; paperBot stays paused (not deleted)
	d.StopBotsForBroker("ths", false)
	for _, b := range d.ListBots() {
		if b.BrokerID == "ths" && b.Status != "paused" {
			t.Fatalf("expected ths bot paused, got %s", b.Status)
		}
	}
	if len(d.ListBots()) != 3 {
		t.Fatalf("expected 3 bots still retained, got %d", len(d.ListBots()))
	}
	// Delete only ths bots => paperBot remains untouched
	d.StopBotsForBroker("ths", true)
	remaining := d.ListBots()
	if len(remaining) != 1 || remaining[0].ID != paperBot.ID {
		t.Fatalf("expected only paperBot left after scoped delete, got %+v", remaining)
	}
}

func TestLiveMultiMarketRiskProfileAudit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live multi-market audit in short mode")
	}
	r := market.NewRouter("")
	syms := []struct {
		sym  string
		name string
		mkt  types.MarketClass
	}{
		{"sh510300", "沪深300ETF", types.MarketCNStock},
		{"sz159915", "创业板ETF", types.MarketCNStock},
		{"sh588000", "科创50ETF", types.MarketCNStock},
		{"sh600519", "贵州茅台", types.MarketCNStock},
		{"sz300750", "宁德时代", types.MarketCNStock},
		{"sz002594", "比亚迪", types.MarketCNStock},
		{"sh601318", "中国平安", types.MarketCNStock},
		{"hk00700", "腾讯控股", types.MarketHKStock},
		{"usNVDA", "英伟达", types.MarketUSStock},
		{"BTCUSDT", "比特币", types.MarketCrypto},
	}
	profiles := []struct {
		name string
		lvl  int
	}{
		{"稳健(35)", 35},
		{"均衡(65)", 65},
		{"进取(88)", 88},
	}

	for _, s := range syms {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		bars, src, err := r.GetKlines(ctx, s.sym, "1d", 2400, "")
		cancel()
		if err != nil || len(bars) < 200 {
			t.Logf("%-10s %-10s | FETCH SKIP: err=%v bars=%d", s.sym, s.name, err, len(bars))
			continue
		}
		ev, _, _, _, err := strategy.ResolveStrategyEvaluator("symbol_apex_fusion", s.sym, s.name, s.mkt, bars, nil)
		if err != nil {
			t.Fatalf("resolve evaluator %s: %v", s.sym, err)
		}
		for _, p := range profiles {
			rep, err := strategy.RunMultiBatchBacktest(bars, strategy.BacktestRequest{
				Symbol:         s.sym,
				Market:         s.mkt,
				Interval:       "1d",
				StrategyID:     "symbol_apex_fusion",
				RiskLevel:      p.lvl,
				InitialCapital: 100000,
			}, ev, "symbol_apex_fusion", src)
			if err != nil {
				t.Fatalf("backtest %s/%s: %v", s.sym, p.name, err)
			}
			f := rep.Full
			t.Logf("%-9s %-8s [%s %d bars] | %-7s | Ret=%+7.2f%% Bench=%+7.2f%% Alpha=%+7.2f%% | DD=-%5.2f%% | Win=%4.1f%% PF=%.2f | Sh=%5.2f | Trd=%3d | ExtSurv=%.0f%%",
				s.sym, s.name, src, len(bars), p.name, f.TotalReturnPct, f.BenchmarkPct, f.AlphaPct, f.MaxDrawdownPct, f.WinRatePct, f.ProfitFactor, f.SharpeRatio, f.TotalTrades, rep.ExtremeSurvivalPct)
			if p.lvl == 35 && f.MaxDrawdownPct > 18.0 {
				t.Errorf("%s conservative MaxDD too high: -%.2f%%", s.sym, f.MaxDrawdownPct)
			}
		}
	}
}
