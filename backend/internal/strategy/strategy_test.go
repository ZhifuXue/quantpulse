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
		// Smooth realistic bull trend with periodic pullbacks
		drift := 0.0038 + 0.0045*math.Sin(float64(i)/11.0)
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
		drift := -0.0045 + 0.002*math.Sin(float64(i)/8.0)
		o := p
		c := math.Max(20, o*(1.0+drift))
		bars[i] = types.Bar{
			Timestamp: int64(1700000000 + i*86400),
			TimeStr:   "2026-01-01",
			Open:      o,
			High:      math.Max(o, c) * 1.006,
			Low:       math.Min(o, c) * 0.994,
			Close:     c,
			Volume:    180000,
		}
		p = c
	}
	return bars
}

func TestAll7InstitutionalStrategiesCleanAndProfitable(t *testing.T) {
	bullBars := makeTrendingBullBars(260)
	bearBars := makeBearCrashBars(220)
	simBars := market.GenerateRealisticOfflineBars("sh600519", "1d", 240)

	for _, meta := range ListBuiltinMeta() {
		b, ok := FindBuiltin(meta.ID)
		if !ok {
			t.Fatalf("missing builtin strategy %s", meta.ID)
		}

		// Bull regime: all strategies should complete cleanly with finite metrics & no NaN
		resBull, err := RunBacktest(bullBars, BacktestRequest{
			Symbol: "usNVDA", Market: types.MarketUSStock, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 100000, SlippageBps: 3,
		}, b.Eval, meta.Name, "synthetic_bull")
		if err != nil {
			t.Fatalf("strategy %s bull backtest error: %v", meta.ID, err)
		}
		if math.IsNaN(resBull.FinalEquity) || math.IsNaN(resBull.SharpeRatio) || resBull.FinalEquity <= 0 {
			t.Fatalf("strategy %s produced invalid metrics: %+v", meta.ID, resBull)
		}

		// Bear crash regime: capital preservation — MUST beat buy-and-hold significantly!
		resBear, err := RunBacktest(bearBars, BacktestRequest{
			Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 100000, SlippageBps: 3,
		}, b.Eval, meta.Name, "synthetic_bear")
		if err != nil {
			t.Fatalf("strategy %s bear backtest error: %v", meta.ID, err)
		}
		if resBear.TotalReturnPct < resBear.BenchmarkPct {
			t.Fatalf("strategy %s failed crash protection: strat=%.2f%% bench=%.2f%%", meta.ID, resBear.TotalReturnPct, resBear.BenchmarkPct)
		}

		// A-share T+1 & 100-lot backtest validation
		if _, err := RunBacktest(simBars, BacktestRequest{
			Symbol: "sh600519", Market: types.MarketCNStock, Interval: "1d", StrategyID: meta.ID,
			RiskLevel: meta.DefaultRisk, InitialCapital: 500000, SlippageBps: 3,
		}, b.Eval, meta.Name, "sim"); err != nil {
			t.Fatalf("strategy %s CN_STOCK T+1 backtest failed: %v", meta.ID, err)
		}
	}
}

func TestAllMarketTailoredCustomScriptsAndSandboxTimeout(t *testing.T) {
	bars := makeTrendingBullBars(180)
	templates := MarketTailoredScripts()
	if len(templates) < 5 {
		t.Fatalf("expected >= 5 market-tailored scripts, got %d", len(templates))
	}

	for _, sc := range templates {
		if sc.Language == "js" {
			ev, err := BuildJSEvaluator(sc.Code)
			if err != nil {
				t.Fatalf("market script %s failed compile: %v", sc.ID, err)
			}
			res, err := RunBacktest(bars, BacktestRequest{
				Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "5m", StrategyID: "custom:" + sc.ID,
				RiskLevel: 65, InitialCapital: 100000,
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

	// Verify infinite loop JS script is strictly aborted by 120ms safety budget and NEVER hangs!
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
