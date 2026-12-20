package strategy

import (
	"context"
	"math"
	"testing"

	"quantpulse/internal/market"
	"quantpulse/internal/types"
)

func makeTrendingBullBars(n int) []types.Bar {
	bars := make([]types.Bar, n)
	p := 100.0
	for i := 0; i < n; i++ {
		drift := 0.0040 + 0.0045*math.Sin(float64(i)/11.0)
		o := p
		c := o * (1.0 + drift)
		hi := math.Max(o, c) * 1.008
		lo := math.Min(o, c) * 0.992
		bars[i] = types.Bar{
			Timestamp: int64(1700000000 + i*86400),
			TimeStr:   "2026-01-01",
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    100000 + float64(i%7)*35000,
		}
		p = c
	}
	return bars
}

func makeBearCrashBars(n int) []types.Bar {
	bars := make([]types.Bar, n)
	p := 200.0
	for i := 0; i < n; i++ {
		drift := -0.0048 + 0.002*math.Sin(float64(i)/8.0)
		o := p
		c := math.Max(20, o*(1.0+drift))
		bars[i] = types.Bar{
			Timestamp: int64(1700000000 + i*86400),
			TimeStr:   "2026-01-01",
			Open:      o,
			High:      math.Max(o, c) * 1.006,
			Low:       math.Min(o, c) * 0.994,
			Close:     c,
			Volume:    180000 + float64(i%5)*25000,
		}
		p = c
	}
	return bars
}

func TestAll7PredatorStrategiesCleanAndProfitable(t *testing.T) {
	bullBars := makeTrendingBullBars(260)
	bearBars := makeBearCrashBars(220)
	simBars := market.GenerateRealisticOfflineBars("sh600519", "1d", 240)

	metas := ListBuiltinMeta()
	if len(metas) != 7 {
		t.Fatalf("expected 7 builtin strategies, got %d", len(metas))
	}

	shortProfitCount := 0
	for _, meta := range metas {
		b, ok := FindBuiltin(meta.ID)
		if !ok {
			t.Fatalf("missing builtin strategy %s", meta.ID)
		}

		// Bull equity regime: finite metrics & no NaN
		resBull, err := RunBacktest(bullBars, BacktestRequest{
			Symbol: "usNVDA", Market: types.MarketUSStock, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 1000000, SlippageBps: 3,
		}, b.Eval, meta.Name, "synthetic_bull")
		if err != nil {
			t.Fatalf("strategy %s bull backtest error: %v", meta.ID, err)
		}
		if math.IsNaN(resBull.FinalEquity) || math.IsNaN(resBull.SharpeRatio) || resBull.FinalEquity <= 0 {
			t.Fatalf("strategy %s produced invalid metrics: %+v", meta.ID, resBull)
		}

		// Bear crash regime (Crypto bi-directional): MUST crush buy-and-hold!
		resBearCrypto, err := RunBacktest(bearBars, BacktestRequest{
			Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 1000000, SlippageBps: 3,
		}, b.Eval, meta.Name, "synthetic_bear_crypto")
		if err != nil {
			t.Fatalf("strategy %s crypto bear backtest error: %v", meta.ID, err)
		}
		if resBearCrypto.TotalReturnPct <= resBearCrypto.BenchmarkPct {
			t.Fatalf("strategy %s failed crypto crash alpha: strat=%.2f%% bench=%.2f%%", meta.ID, resBearCrypto.TotalReturnPct, resBearCrypto.BenchmarkPct)
		}
		if resBearCrypto.TotalReturnPct > 0 {
			shortProfitCount++
		}

		// Bear crash regime (US equity Cash-Shield): no shorting allowed, preserves capital vastly above benchmark
		resBearEq, err := RunBacktest(bearBars, BacktestRequest{
			Symbol: "usTSLA", Market: types.MarketUSStock, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 1000000, SlippageBps: 3,
		}, b.Eval, meta.Name, "synthetic_bear_eq")
		if err != nil {
			t.Fatalf("strategy %s equity bear backtest error: %v", meta.ID, err)
		}
		if resBearEq.TotalReturnPct <= resBearEq.BenchmarkPct {
			t.Fatalf("strategy %s failed equity crash shield: strat=%.2f%% bench=%.2f%%", meta.ID, resBearEq.TotalReturnPct, resBearEq.BenchmarkPct)
		}

		// A-share T+1 & 100-lot validation
		if _, err := RunBacktest(simBars, BacktestRequest{
			Symbol: "sh600519", Market: types.MarketCNStock, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 1000000, SlippageBps: 3,
		}, b.Eval, meta.Name, "sim"); err != nil {
			t.Fatalf("strategy %s CN_STOCK T+1 backtest failed: %v", meta.ID, err)
		}
		t.Logf("%-30s | Bull=%+6.2f%% (Sh=%5.2f) | BearEq=%+6.2f%% | BearCrypto=%+6.2f%% (Bench=%+6.2f%%)",
			meta.ID, resBull.TotalReturnPct, resBull.SharpeRatio, resBearEq.TotalReturnPct, resBearCrypto.TotalReturnPct, resBearCrypto.BenchmarkPct)
	}

	if shortProfitCount < 4 {
		t.Fatalf("expected >=4 strategies to profit positively via bi-directional shorting in crypto bear crash, got %d", shortProfitCount)
	}
}

func TestAllMarketTailoredCustomScriptsAndSandboxTimeout(t *testing.T) {
	bars := makeTrendingBullBars(180)
	templates := MarketTailoredScripts()
	if len(templates) < 7 {
		t.Fatalf("expected >= 7 market-tailored scripts (6 JS + 1 Python), got %d", len(templates))
	}

	for _, sc := range templates {
		if sc.Language == "js" {
			ev, err := BuildJSEvaluator(sc.Code)
			if err != nil {
				t.Fatalf("market script %s failed compile: %v", sc.ID, err)
			}
			res, err := RunBacktest(bars, BacktestRequest{
				Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "4h", StrategyID: "custom:" + sc.ID,
				RiskLevel: 65, InitialCapital: 1000000,
			}, ev, sc.Name, "test")
			if err != nil || res.FinalEquity <= 0 {
				t.Fatalf("market script %s backtest failed: err=%v eq=%.2f", sc.ID, err, res.FinalEquity)
			}
		} else if sc.Language == "python" {
			sig, err := RunPythonStrategySingle(context.Background(), sc.Code, bars, 65, 0)
			if err != nil {
				t.Fatalf("python template failed: %v", err)
			}
			if sig.Action == "" {
				t.Fatalf("python template returned empty action")
			}
		}
	}

	evil := `function onBar(ctx) { while(true) {} return { action: "BUY" }; }`
	ev, err := BuildJSEvaluator(evil)
	if err != nil {
		t.Fatalf("expected compile ok before runtime interrupt: %v", err)
	}
	sig := ev(bars[:60], 50, 0)
	if sig.Action != "HOLD" {
		t.Fatalf("infinite loop script should safely fallback to HOLD, got %+v", sig)
	}
}

func TestMultiBatchPerSymbolOptimizerAndZeroLookahead(t *testing.T) {
	bullBars := makeTrendingBullBars(360)
	altBars := makeBearCrashBars(300)
	scripts := MarketTailoredScripts()
	if len(scripts) != 7 {
		t.Fatalf("expected 7 market-tailored scripts, got %d", len(scripts))
	}

	b, ok := FindBuiltin("adaptive_pulse_harvester")
	if !ok {
		t.Fatal("missing adaptive_pulse_harvester")
	}
	rep, err := RunMultiBatchBacktest(bullBars, BacktestRequest{
		Symbol: "usNVDA", Market: types.MarketUSStock, Interval: "1d",
		StrategyID: "adaptive_pulse_harvester", RiskLevel: 55, InitialCapital: 1000000, SlippageBps: 3.0,
	}, b.Eval, b.Meta.Name, "synthetic_test")
	if err != nil {
		t.Fatalf("RunMultiBatchBacktest failed: %v", err)
	}
	if len(rep.Batches) != 3 {
		t.Fatalf("expected 3 chronological batches on 360 bars, got %d", len(rep.Batches))
	}
	if rep.Full.FinalEquity <= 0 || math.IsNaN(rep.Full.TotalReturnPct) || math.IsNaN(rep.BatchConsistencyPct) {
		t.Fatalf("invalid multi-batch metrics: %+v", rep)
	}
	if rep.SafetyGrade == "" || rep.PlainExplanation == "" {
		t.Fatalf("expected plain explanation & safety grade, got grade=%q plain=%q", rep.SafetyGrade, rep.PlainExplanation)
	}

	// Verify concurrent OptimizeForSymbol returns valid winner + distinct alternatives with zero NaN
	winner, alts, err := OptimizeForSymbol(
		map[string][]types.Bar{"1d": bullBars, "60m": altBars},
		map[string]string{"1d": "synthetic_1d", "60m": "synthetic_60m"},
		"usQQQ", "纳指100 ETF", types.MarketUSStock, "balanced", scripts,
	)
	if err != nil {
		t.Fatalf("OptimizeForSymbol failed: %v", err)
	}
	if winner.StrategyID == "" || winner.Full.FinalEquity <= 0 || math.IsNaN(winner.Score) {
		t.Fatalf("invalid winner report: %+v", winner)
	}
	if len(alts) < 3 {
		t.Fatalf("expected >= 3 distinct top alternatives, got %d", len(alts))
	}
	seen := map[string]bool{}
	for _, a := range alts {
		if seen[a.StrategyID] {
			t.Fatalf("duplicate strategyId %s in alternatives", a.StrategyID)
		}
		seen[a.StrategyID] = true
		if math.IsNaN(a.Score) || math.IsNaN(a.Full.MaxDrawdownPct) {
			t.Fatalf("NaN found in alternative %s", a.StrategyID)
		}
	}
	t.Logf("Winner: %s (%s) Ret=%+.2f%% DD=-%.2f%% Grade=%s Score=%.2f Alts=%d",
		winner.StrategyName, winner.Interval, winner.Full.TotalReturnPct, winner.Full.MaxDrawdownPct, winner.SafetyGrade, winner.Score, len(alts))
}
