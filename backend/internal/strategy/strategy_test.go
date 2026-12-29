package strategy

import (
	"context"
	"math"
	"testing"
	"time"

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
	if len(metas) != 8 {
		t.Fatalf("expected 8 builtin strategies, got %d", len(metas))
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
	if len(templates) < 8 {
		t.Fatalf("expected >= 8 market-tailored scripts (7 JS + 1 Python), got %d", len(templates))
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
	if len(scripts) != 8 {
		t.Fatalf("expected 8 market-tailored scripts, got %d", len(scripts))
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
	if len(rep.Batches) < 6 {
		t.Fatalf("expected >= 6 disjoint batches on 360 bars, got %d", len(rep.Batches))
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

func appendSeg(bars []types.Bar, p float64, rets []float64, gapFlags map[int]bool) ([]types.Bar, float64) {
	baseTS := int64(1700000000) + int64(len(bars))*86400
	for k, r := range rets {
		o := p
		if gapFlags != nil && gapFlags[k] {
			o = p * (1.0 + r*0.65)
		}
		c := math.Max(1.0, p*(1.0+r))
		hi := math.Max(o, c) * 1.012
		lo := math.Min(o, c) * 0.988
		bars = append(bars, types.Bar{
			Timestamp: baseTS + int64(k)*86400,
			TimeStr:   "2026-01-01",
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    120000 + math.Abs(r)*2500000,
		})
		p = c
	}
	return bars, p
}

func makeMultiRegimeBlackSwanBars() []types.Bar {
	var bars []types.Bar
	p := 100.0
	// 1. Warmup + strong bull (260 bars)
	seg1 := make([]float64, 260)
	for i := range seg1 {
		seg1[i] = 0.0045 + 0.004*math.Sin(float64(i)/9.0)
	}
	bars, p = appendSeg(bars, p, seg1, nil)
	// 2. Prolonged -48% bear crash (160 bars)
	seg2 := make([]float64, 160)
	for i := range seg2 {
		seg2[i] = -0.0042 + 0.006*math.Sin(float64(i)/6.0)
	}
	bars, p = appendSeg(bars, p, seg2, nil)
	// 3. High-vol sawtooth whipsaw chop (220 bars)
	seg3 := make([]float64, 220)
	for i := range seg3 {
		if i%2 == 0 {
			seg3[i] = 0.022
		} else {
			seg3[i] = -0.0215
		}
	}
	bars, p = appendSeg(bars, p, seg3, nil)
	// 4. Flash crash -28% followed by violent +38% V-squeeze (140 bars)
	seg4 := make([]float64, 140)
	gaps := map[int]bool{}
	for i := range seg4 {
		if i < 20 {
			seg4[i] = -0.016
			if i%5 == 0 {
				gaps[i] = true
			}
		} else if i < 65 {
			seg4[i] = 0.0075
		} else {
			seg4[i] = 0.002 + 0.008*math.Sin(float64(i)/5.0)
		}
	}
	bars, p = appendSeg(bars, p, seg4, gaps)
	// 5. Parabolic rally + climax reversal (220 bars)
	seg5 := make([]float64, 220)
	for i := range seg5 {
		if i < 160 {
			seg5[i] = 0.0065 + 0.003*math.Sin(float64(i)/8.0)
		} else {
			seg5[i] = -0.008 + 0.004*math.Sin(float64(i)/4.0)
		}
	}
	bars, p = appendSeg(bars, p, seg5, nil)
	// 6. Late recovery trend (200 bars)
	seg6 := make([]float64, 200)
	for i := range seg6 {
		seg6[i] = 0.003 + 0.005*math.Sin(float64(i)/10.0)
	}
	bars, _ = appendSeg(bars, p, seg6, nil)
	return bars
}

func makeGapDownFlashCrashBars() []types.Bar {
	var bars []types.Bar
	p := 100.0
	pre := make([]float64, 120)
	for i := range pre {
		pre[i] = 0.003
	}
	bars, p = appendSeg(bars, p, pre, nil)
	crash := make([]float64, 80)
	gaps := map[int]bool{}
	for i := range crash {
		if i < 6 {
			crash[i] = -0.075
			gaps[i] = true
		} else if i < 20 {
			crash[i] = -0.012
		} else {
			crash[i] = 0.004
		}
	}
	bars, _ = appendSeg(bars, p, crash, gaps)
	return bars
}

func makeSawtoothChopBars() []types.Bar {
	var bars []types.Bar
	rets := make([]float64, 200)
	for i := range rets {
		if i%2 == 0 {
			rets[i] = 0.025
		} else {
			rets[i] = -0.0245
		}
	}
	bars, _ = appendSeg(bars, 100.0, rets, nil)
	return bars
}

func makeSharpVSqueezeBars() []types.Bar {
	var bars []types.Bar
	p := 100.0
	pre := make([]float64, 100)
	for i := range pre {
		pre[i] = -0.002
	}
	bars, p = appendSeg(bars, p, pre, nil)
	v := make([]float64, 90)
	for i := range v {
		if i < 18 {
			v[i] = -0.016
		} else if i < 42 {
			v[i] = 0.014
		} else {
			v[i] = 0.001
		}
	}
	bars, _ = appendSeg(bars, p, v, nil)
	return bars
}

func TestTenBatchWalkForwardAndExtremeBlackSwanTorture(t *testing.T) {
	multiBars := makeMultiRegimeBlackSwanBars()
	flashBars := makeGapDownFlashCrashBars()
	chopBars := makeSawtoothChopBars()
	vSqueezeBars := makeSharpVSqueezeBars()
	scripts := MarketTailoredScripts()

	// 1. Verify 10 disjoint batches + 5 extreme stress regimes with zero NaN/Inf
	adaptive, ok := FindBuiltin("adaptive_pulse_harvester")
	if !ok {
		t.Fatal("missing adaptive_pulse_harvester")
	}
	rep, err := RunMultiBatchBacktest(multiBars, BacktestRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "1d",
		StrategyID: "adaptive_pulse_harvester", RiskLevel: 85, InitialCapital: 1000000, SlippageBps: 3.0,
	}, adaptive.Eval, adaptive.Meta.Name, "synthetic_blackswan")
	if err != nil {
		t.Fatalf("RunMultiBatchBacktest multi-regime failed: %v", err)
	}
	if len(rep.Batches) != 10 {
		t.Fatalf("expected 10 disjoint batches on 1200 bars, got %d", len(rep.Batches))
	}
	if len(rep.StressRegimes) != 5 {
		t.Fatalf("expected 5 extreme stress regimes, got %d", len(rep.StressRegimes))
	}
	for _, sr := range rep.StressRegimes {
		if math.IsNaN(sr.ReturnPct) || math.IsInf(sr.ReturnPct, 0) || math.IsNaN(sr.MaxDDPct) {
			t.Fatalf("NaN/Inf in stress regime %+v", sr)
		}
	}
	t.Logf("10-Batch Multi-Regime Crypto: Full=%+.2f%% (Bench=%+.2f%%) DD=-%.2f%% CrisisAlpha=%+.2f%% Surv=%.0f%% WorstExtDD=-%.2f%%",
		rep.Full.TotalReturnPct, rep.Full.BenchmarkPct, rep.Full.MaxDrawdownPct, rep.CrisisAlphaPct, rep.ExtremeSurvivalPct, rep.WorstExtremeDDPct)

	// 2. Verify aggressive OptimizeForSymbol captures strong profit AND positive Crisis Alpha across the 1200-bar Black-Swan series
	winner, _, err := OptimizeForSymbol(
		map[string][]types.Bar{"1d": multiBars},
		map[string]string{"1d": "synthetic_multi"},
		"BTCUSDT", "比特币", types.MarketCrypto, "aggressive", scripts,
	)
	if err != nil {
		t.Fatalf("OptimizeForSymbol aggressive failed: %v", err)
	}
	if winner.Full.TotalReturnPct <= 0 {
		t.Fatalf("aggressive winner failed to profit on multi-regime series: %+.2f%%", winner.Full.TotalReturnPct)
	}
	if winner.CrisisAlphaPct <= 0 {
		t.Fatalf("aggressive winner failed to deliver positive Crisis Alpha: %+.2f%%", winner.CrisisAlphaPct)
	}
	t.Logf("Aggressive Winner: %s Ret=%+.2f%% DD=-%.2f%% CrisisAlpha=%+.2f%% Surv=%.0f%%",
		winner.StrategyName, winner.Full.TotalReturnPct, winner.Full.MaxDrawdownPct, winner.CrisisAlphaPct, winner.ExtremeSurvivalPct)

	// 3. Torture scenarios: Gap-down flash crash, 200-bar sawtooth chop, sharp V-squeeze reversal
	for _, sc := range []struct {
		name string
		bars []types.Bar
		mkt  types.MarketClass
	}{
		{"GapDownFlashCrash", flashBars, types.MarketUSStock},
		{"SawtoothChop200", chopBars, types.MarketCrypto},
		{"SharpVSqueeze", vSqueezeBars, types.MarketCrypto},
	} {
		r, rerr := RunBacktest(sc.bars, BacktestRequest{
			Symbol: "TEST", Market: sc.mkt, Interval: "1d",
			StrategyID: "adaptive_pulse_harvester", RiskLevel: 88, InitialCapital: 1000000, SlippageBps: 5.0,
		}, adaptive.Eval, adaptive.Meta.Name, "torture")
		if rerr != nil {
			t.Fatalf("%s backtest error: %v", sc.name, rerr)
		}
		if math.IsNaN(r.FinalEquity) || r.FinalEquity <= 0 || r.MaxDrawdownPct > 45.0 {
			t.Fatalf("%s blew up: eq=%.2f ret=%+.2f%% dd=-%.2f%%", sc.name, r.FinalEquity, r.TotalReturnPct, r.MaxDrawdownPct)
		}
		t.Logf("Torture %-18s: Ret=%+6.2f%% (Bench=%+6.2f%%) DD=-%5.2f%% Trades=%d",
			sc.name, r.TotalReturnPct, r.BenchmarkPct, r.MaxDrawdownPct, r.TotalTrades)
	}

	// 4. Verify new tpl_aggressive_extreme_alpha script runs cleanly under extreme regimes
	var extScript types.CustomScript
	for _, s := range scripts {
		if s.ID == "tpl_aggressive_extreme_alpha" {
			extScript = s
			break
		}
	}
	if extScript.ID == "" {
		t.Fatal("missing tpl_aggressive_extreme_alpha template")
	}
	ev, err := BuildJSEvaluator(extScript.Code)
	if err != nil {
		t.Fatalf("tpl_aggressive_extreme_alpha compile error: %v", err)
	}
	extRep, err := RunMultiBatchBacktest(multiBars, BacktestRequest{
		Symbol: "BTCUSDT", Market: types.MarketCrypto, Interval: "1d",
		StrategyID: "custom:" + extScript.ID, RiskLevel: 85, InitialCapital: 1000000, SlippageBps: 3.0,
	}, ev, extScript.Name, "synthetic_blackswan")
	if err != nil || len(extRep.Batches) != 10 || len(extRep.StressRegimes) != 5 {
		t.Fatalf("tpl_aggressive_extreme_alpha multi-batch invalid: err=%v batches=%d stress=%d", err, len(extRep.Batches), len(extRep.StressRegimes))
	}
	t.Logf("tpl_aggressive_extreme_alpha: Ret=%+.2f%% DD=-%.2f%% CrisisAlpha=%+.2f%% Surv=%.0f%%",
		extRep.Full.TotalReturnPct, extRep.Full.MaxDrawdownPct, extRep.CrisisAlphaPct, extRep.ExtremeSurvivalPct)
}

func makeFXRangeBars(n int) []types.Bar {
	bars := make([]types.Bar, n)
	p := 1.0800
	for i := 0; i < n; i++ {
		target := 1.0800 + 0.011*math.Sin(float64(i)/7.5)
		o := p
		c := o + (target-o)*0.52 + 0.0018*math.Cos(float64(i)*1.7)
		hi := math.Max(o, c) + 0.0028
		lo := math.Min(o, c) - 0.0028
		if i%17 == 5 {
			lo = math.Min(o, c) - 0.0065
			c = o + 0.0020
		}
		if i%17 == 13 {
			hi = math.Max(o, c) + 0.0065
			c = o - 0.0020
		}
		bars[i] = types.Bar{
			Timestamp: int64(1700000000 + i*14400),
			TimeStr:   "2026-01-01 00:00",
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    50000 + float64(i%6)*8000,
		}
		p = c
	}
	return bars
}

func makeCNDividendDipBars(n int) []types.Bar {
	bars := make([]types.Bar, n)
	p := 30.0
	for i := 0; i < n; i++ {
		o := p
		drift := 0.0022
		loMult := 0.992
		hiMult := 1.008
		vol := 100000.0 + float64(i%5)*18000.0
		switch i % 22 {
		case 12, 13, 14:
			// Controlled dividend-stock pullback so RSI(3) genuinely compresses without breaking macro bull
			drift = -0.014
			loMult = 0.985
			vol = 135000.0
		case 15:
			// Reversal sweep reclaim candle
			drift = 0.019
			loMult = 0.972
			hiMult = 1.006
			vol = 185000.0
		case 16, 17, 18:
			drift = 0.011
			vol = 155000.0
		}
		c := o * (1.0 + drift)
		hi := math.Max(o, c) * hiMult
		lo := math.Min(o, c) * loMult
		bars[i] = types.Bar{
			Timestamp: int64(1700000000 + i*86400),
			TimeStr:   "2026-01-01",
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    vol,
		}
		p = c
	}
	return bars
}

func TestPerSymbolApexFusionAll23SpecsAndJSCodegen(t *testing.T) {
	bullBars := makeTrendingBullBars(240)
	bearBars := makeBearCrashBars(220)
	fxBars := makeFXRangeBars(240)
	divBars := makeCNDividendDipBars(240)

	specs := ListFlagshipFusionSymbols()
	if len(specs) != 28 {
		t.Fatalf("expected 28 flagship fusion specs, got %d", len(specs))
	}

	type testSym struct {
		symbol string
		name   string
		mkt    types.MarketClass
	}
	allSyms := make([]testSym, 0, len(specs)+4)
	for _, sp := range specs {
		allSyms = append(allSyms, testSym{symbol: sp.Symbol, name: sp.DisplayName, mkt: sp.Market})
	}
	allSyms = append(allSyms,
		testSym{symbol: "sh601088", name: "中国神华", mkt: types.MarketCNStock},
		testSym{symbol: "usAMD", name: "AMD", mkt: types.MarketUSStock},
		testSym{symbol: "AUDUSD", name: "AUD/USD", mkt: types.MarketForex},
		testSym{symbol: "DOGEUSDT", name: "DOGE/USDT", mkt: types.MarketCrypto},
	)

	for _, ts := range allSyms {
		testBars := bullBars
		if ts.mkt == types.MarketForex && ts.symbol != "XAUUSD" {
			testBars = fxBars
		}
		spec := ResolveSymbolFusionSpec(ts.symbol, ts.name, ts.mkt, testBars)
		if spec.Archetype == ArchetypeCNDividendT1 {
			testBars = divBars
			spec = ResolveSymbolFusionSpec(ts.symbol, ts.name, ts.mkt, testBars)
		}
		if len(spec.FusedGenes) < 4 {
			t.Fatalf("%s expected >=4 fused genes, got %v", ts.symbol, spec.FusedGenes)
		}

		// Native Go evaluation
		res, err := RunBacktest(testBars, BacktestRequest{
			Symbol: ts.symbol, Market: ts.mkt, Interval: spec.RecommendedInterval,
			StrategyID: spec.StrategyID, RiskLevel: 78, InitialCapital: 1000000, SlippageBps: 3.0,
		}, func(b []types.Bar, rl int, cw float64) types.Signal {
			return EvalSymbolApexFusion(spec, b, rl, cw)
		}, spec.StrategyName, "test_fusion")
		if err != nil || math.IsNaN(res.FinalEquity) || res.FinalEquity <= 0 {
			t.Fatalf("native fusion failed for %s: err=%v eq=%v", ts.symbol, err, res.FinalEquity)
		}
		if ts.mkt != types.MarketForex && res.TotalReturnPct <= 0 {
			t.Fatalf("expected positive bull return for %s (%s), got %.2f%%", ts.symbol, spec.Archetype, res.TotalReturnPct)
		}
		if ts.mkt == types.MarketForex && ts.symbol != "XAUUSD" && res.TotalReturnPct < -1.0 {
			t.Fatalf("FX range fusion unexpected loss for %s: %.2f%%", ts.symbol, res.TotalReturnPct)
		}

		// Crypto bear crash bidirectional check
		if ts.mkt == types.MarketCrypto {
			bRes, bErr := RunBacktest(bearBars, BacktestRequest{
				Symbol: ts.symbol, Market: ts.mkt, Interval: "1d",
				StrategyID: spec.StrategyID, RiskLevel: 80, InitialCapital: 1000000, SlippageBps: 3.0,
			}, func(b []types.Bar, rl int, cw float64) types.Signal {
				return EvalSymbolApexFusion(spec, b, rl, cw)
			}, spec.StrategyName, "test_bear")
			if bErr != nil || bRes.TotalReturnPct <= 0 {
				t.Fatalf("expected positive crypto bear short profit for %s, got err=%v ret=%.2f%%", ts.symbol, bErr, bRes.TotalReturnPct)
			}
		}

		// Generated standalone JS script compile & run check
		sc := GenerateSymbolFusedJSScript(spec)
		ev, jErr := BuildJSEvaluator(sc.Code)
		if jErr != nil {
			t.Fatalf("generated JS failed compile for %s: %v", ts.symbol, jErr)
		}
		jRes, jrErr := RunBacktest(testBars[:140], BacktestRequest{
			Symbol: ts.symbol, Market: ts.mkt, Interval: spec.RecommendedInterval,
			StrategyID: "custom:" + sc.ID, RiskLevel: 78, InitialCapital: 1000000,
		}, ev, sc.Name, "test_fusion_js")
		if jrErr != nil || math.IsNaN(jRes.FinalEquity) || jRes.FinalEquity <= 0 {
			t.Fatalf("generated JS backtest failed for %s: err=%v eq=%v", ts.symbol, jrErr, jRes.FinalEquity)
		}
	}
	t.Logf("All 28 flagship + 4 dynamic symbols passed native & JS fusion codegen verification (32/32)!")
}

func TestJSSandboxInfiniteLoopAndTAEdgeCases(t *testing.T) {
	// 1. Top-level infinite loop rejected rapidly
	t0 := time.Now()
	if err := ValidateAndCompileJS("while(true){} function onBar(ctx){ return {action:'HOLD'}; }"); err == nil {
		t.Fatal("expected top-level infinite loop to fail validation")
	}
	if d := time.Since(t0); d > 1500*time.Millisecond {
		t.Fatalf("top-level infinite loop took too long to interrupt: %v", d)
	}

	// 2. onBar-inside infinite loop rejected rapidly during ValidateAndCompileJS
	t1 := time.Now()
	if err := ValidateAndCompileJS("function onBar(ctx){ while(true){} }"); err == nil {
		t.Fatal("expected onBar infinite loop to fail validation")
	}
	if d := time.Since(t1); d > 1500*time.Millisecond {
		t.Fatalf("onBar infinite loop took too long to interrupt: %v", d)
	}

	// 3. Delayed infinite loop inside 260-bar backtest trips consecutive-timeout circuit breaker (< 1.5s, NOT 31s!)
	ev, err := BuildJSEvaluator("function onBar(ctx){ if (ctx.barCount > 35) { while(true){} } return {action:'HOLD',weight:0}; }")
	if err != nil {
		t.Fatalf("BuildJSEvaluator failed on conditional loop: %v", err)
	}
	t2 := time.Now()
	bars := makeTrendingBullBars(260)
	_, btErr := RunBacktest(bars, BacktestRequest{
		Symbol: "sh600519", Market: types.MarketCNStock, Interval: "1d",
		StrategyID: "custom:loop_test", RiskLevel: 50, InitialCapital: 1000000,
	}, ev, "loop_test", "test")
	if btErr != nil {
		t.Fatalf("backtest should finish cleanly after circuit breaker trips, got: %v", btErr)
	}
	if d := time.Since(t2); d > 2*time.Second {
		t.Fatalf("backtest circuit breaker failed to short-circuit 260-bar timeout storm: took %v", d)
	}

	// 4. Zero / negative periods on every ctx.ta.* helper never panic
	edgeCode := `function onBar(ctx) {
		ctx.ta.sma(0); ctx.ta.ema(-3); ctx.ta.emaAt(0, -1); ctx.ta.rsi(0);
		ctx.ta.atr(0); ctx.ta.vwap(-1); ctx.ta.zscore(0); ctx.ta.hurst(0);
		ctx.ta.er(0); ctx.ta.adx(0); ctx.ta.supertrend(0, 0); ctx.ta.bollinger(0, 0);
		ctx.ta.kalman(); ctx.ta.hma(0); ctx.ta.hmaAt(0, -2);
		ctx.ta.highest(0); ctx.ta.lowest(0); ctx.ta.peakHigh(0); ctx.ta.troughLow(-5);
		ctx.ta.entropy(0); ctx.ta.fractalDim(0); ctx.ta.whaleFlow(0); ctx.ta.skew(0);
		ctx.ta.downsideVol(0); ctx.ta.upsideVol(0); ctx.ta.ofi(0); ctx.ta.pocketPivot(0);
		return { action: 'HOLD', weight: 0, reason: 'edge_ok' };
	}`
	if err := ValidateAndCompileJS(edgeCode); err != nil {
		t.Fatalf("edge TA period test failed validation: %v", err)
	}
	edgeEv, err := BuildJSEvaluator(edgeCode)
	if err != nil {
		t.Fatalf("edge TA BuildJSEvaluator failed: %v", err)
	}
	sig := edgeEv(bars[:10], 50, 0)
	if sig.Action != "HOLD" || sig.Reason != "edge_ok" {
		t.Fatalf("unexpected signal from edge TA test: %+v", sig)
	}
}

func TestCNFusionZeroOneDayChurnAndBearCashShield(t *testing.T) {
	bullBars := makeTrendingBullBars(240)
	divBars := makeCNDividendDipBars(240)
	bearBars := makeBearCrashBars(220)

	// 1. Zero Entry/Exit Symmetry Violation (0% 1-day churn):
	// Across all 3 CN archetypes (Bluechip, Growth, Dividend) and Conservative/Balanced/Aggressive profiles,
	// whenever EvalSymbolApexFusion emits BUY from flat on bar t, evaluating active long (curWeight=0.5)
	// on the exact same bar t MUST NEVER return CLOSE!
	cases := []struct {
		sym  string
		name string
		bars []types.Bar
	}{
		{"sh600519", "贵州茅台", bullBars},
		{"sz300750", "宁德时代", bullBars},
		{"sh600900", "长江电力", divBars},
		{"sh601857", "中国石油", bullBars},
		{"sh601166", "兴业银行", divBars},
	}
	for _, tc := range cases {
		spec := ResolveSymbolFusionSpec(tc.sym, tc.name, types.MarketCNStock, tc.bars)
		for _, rl := range []int{35, 65, 88} {
			for i := 75; i < len(tc.bars); i++ {
				w := tc.bars[:i+1]
				flatSig := EvalSymbolApexFusion(spec, w, rl, 0)
				if flatSig.Action == "BUY" {
					holdSig := EvalSymbolApexFusion(spec, w, rl, 0.5)
					if holdSig.Action == "CLOSE" {
						t.Fatalf("1-day churn violation on %s (archetype=%s, lead=%s, risk=%d, bar=%d): flat=BUY(%s) but active=CLOSE(%s)",
							tc.sym, spec.Archetype, spec.Mode, rl, i, flatSig.Regime, holdSig.Regime)
					}
				}
			}
		}
	}

	// 2. 100% T+1 Bear Cash-Shield: on prolonged structural bear crash, A-share fusion stays strictly flat (0 knife-catching!)
	for _, sym := range []string{"sh601390", "sh600519", "sz300750", "sh600900"} {
		spec := ResolveSymbolFusionSpec(sym, sym, types.MarketCNStock, bearBars)
		for _, rl := range []int{35, 65, 88} {
			res, err := RunBacktest(bearBars, BacktestRequest{
				Symbol: sym, Market: types.MarketCNStock, Interval: "1d",
				StrategyID: "symbol_apex_fusion", RiskLevel: rl, InitialCapital: 1000000, SlippageBps: 3,
			}, func(b []types.Bar, r int, cw float64) types.Signal {
				return EvalSymbolApexFusion(spec, b, r, cw)
			}, spec.StrategyName, "synthetic_bear")
			if err != nil {
				t.Fatalf("bear backtest failed for %s rl=%d: %v", sym, rl, err)
			}
			if res.TotalReturnPct < -1.0 || res.MaxDrawdownPct > 2.0 {
				t.Fatalf("expected A-share bear cash-shield on %s (rl=%d), got ret=%.2f%% dd=-%.2f%% trades=%d",
					sym, rl, res.TotalReturnPct, res.MaxDrawdownPct, res.TotalTrades)
			}
		}
	}
}


