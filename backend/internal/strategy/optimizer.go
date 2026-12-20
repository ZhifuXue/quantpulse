package strategy

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

// BatchMetrics captures the independent, strictly disjoint backtest result of one chronological historical window.
type BatchMetrics struct {
	BatchIndex   int     `json:"batchIndex"`
	Label        string  `json:"label"`
	StartTime    string  `json:"startTime"`
	EndTime      string  `json:"endTime"`
	BarsCount    int     `json:"barsCount"`
	ReturnPct    float64 `json:"returnPct"`
	BenchmarkPct float64 `json:"benchmarkPct"`
	AlphaPct     float64 `json:"alphaPct"`
	MaxDDPct     float64 `json:"maxDrawdownPct"`
	SharpeRatio  float64 `json:"sharpeRatio"`
	WinRatePct   float64 `json:"winRatePct"`
	TotalTrades  int     `json:"totalTrades"`
}

// ExtremeRegimeMetrics captures independent stress-test results on one real historical extreme window.
type ExtremeRegimeMetrics struct {
	RegimeID       string  `json:"regimeId"` // crash | vol_shock | whipsaw | v_reversal | bull_impulse
	Label          string  `json:"label"`
	StartTime      string  `json:"startTime"`
	EndTime        string  `json:"endTime"`
	BarsCount      int     `json:"barsCount"`
	ReturnPct      float64 `json:"returnPct"`
	BenchmarkPct   float64 `json:"benchmarkPct"`
	CrisisAlphaPct float64 `json:"crisisAlphaPct"`
	MaxDDPct       float64 `json:"maxDrawdownPct"`
	WinRatePct     float64 `json:"winRatePct"`
	TotalTrades    int     `json:"totalTrades"`
	Survived       bool    `json:"survived"`
}

// MultiBatchReport summarizes full-history + 10-batch disjoint Walk-Forward + 5-regime extreme stress results.
type MultiBatchReport struct {
	Symbol               string                 `json:"symbol"`
	DisplayName          string                 `json:"displayName"`
	Market               types.MarketClass      `json:"market"`
	Interval             string                 `json:"interval"`
	DataSource           string                 `json:"dataSource"`
	TotalBars            int                    `json:"totalBars"`
	StrategyID           string                 `json:"strategyId"`
	StrategyName         string                 `json:"strategyName"`
	IsCustomScript       bool                   `json:"isCustomScript"`
	RiskLevel            int                    `json:"riskLevel"`
	NumBatches           int                    `json:"numBatches"`
	Full                 BacktestResult         `json:"full"`
	Batches              []BatchMetrics         `json:"batches"`
	PositiveBatches      int                    `json:"positiveBatches"`
	NonNegativeBatches   int                    `json:"nonNegativeBatches"`
	OutperformBatches    int                    `json:"outperformBatches"`
	BatchConsistencyPct  float64                `json:"batchConsistencyPct"`
	MedianBatchReturnPct float64                `json:"medianBatchReturnPct"`
	WorstBatchReturnPct  float64                `json:"worstBatchReturnPct"`
	BestBatchReturnPct   float64                `json:"bestBatchReturnPct"`
	WorstBatchDDPct      float64                `json:"worstBatchDdPct"`
	StressRegimes        []ExtremeRegimeMetrics `json:"stressRegimes"`
	ExtremeSurvivalPct   float64                `json:"extremeSurvivalPct"`
	CrisisAlphaPct       float64                `json:"crisisAlphaPct"`
	WorstExtremeDDPct    float64                `json:"worstExtremeDdPct"`
	SafetyGrade          string                 `json:"safetyGrade"`
	Score                float64                `json:"score"`
	PlainExplanation     string                 `json:"plainExplanation"`
	FusedGenes           []string               `json:"fusedGenes,omitempty"`
	SymbolArchetype      string                 `json:"symbolArchetype,omitempty"`
}

// CandidateIntervalsForMarket returns the empirically effective real timeframes evaluated per asset class.
func CandidateIntervalsForMarket(mkt types.MarketClass) []string {
	switch mkt {
	case types.MarketCNStock:
		return []string{"1d", "60m"}
	case types.MarketUSStock:
		return []string{"1d", "60m", "15m"}
	case types.MarketHKStock:
		return []string{"1d", "60m"}
	case types.MarketForex:
		return []string{"1d", "4h", "1h"}
	case types.MarketCrypto:
		return []string{"1d", "4h", "1h"}
	default:
		return []string{"1d", "60m"}
	}
}

func defaultBatchCount(n int) int {
	switch {
	case n >= 600:
		return 10
	case n >= 400:
		return 8
	case n >= 240:
		return 6
	case n >= 120:
		return 4
	default:
		return 3
	}
}

type regimeWindow struct {
	id    string
	label string
	start int
	end   int
}

func detectExtremeWindows(bars []types.Bar) []regimeWindow {
	n := len(bars)
	if n < 50 {
		return nil
	}
	wLen := n / 28
	if wLen < 36 {
		wLen = 36
	}
	if wLen > 75 {
		wLen = 75
	}
	if wLen > n-5 {
		wLen = n - 5
	}

	closes := indicators.Closes(bars)
	atr := indicators.ATR(bars, 14)

	step := 3
	if n > 1200 {
		step = 5
	}
	if n > 2400 {
		step = 8
	}

	// Precompute cumulative path length and cumulative ATR% for O(1) window scans
	cumPath := make([]float64, n)
	cumATRPct := make([]float64, n)
	drop3 := make([]float64, n)
	for i := 1; i < n; i++ {
		cumPath[i] = cumPath[i-1] + math.Abs(closes[i]-closes[i-1])
		pct := atr[i] / math.Max(closes[i], 1e-8)
		cumATRPct[i] = cumATRPct[i-1] + pct
		if i >= 3 && closes[i-3] > 0 {
			drop3[i] = (closes[i] - closes[i-3]) / closes[i-3]
		}
	}

	// 1. Worst crash window (min benchmark return) & strongest bull_impulse window
	crashStart, crashRet := 0, 1e9
	bullStart, bullRet := 0, -1e9
	for s := 0; s <= n-wLen; s += step {
		e := s + wLen - 1
		if closes[s] <= 0 {
			continue
		}
		ret := (closes[e] - closes[s]) / closes[s]
		if ret < crashRet {
			crashRet = ret
			crashStart = s
		}
		if ret > bullRet {
			bullRet = ret
			bullStart = s
		}
	}

	// 2. Worst vol_shock window (flash drop + intra-window peak-to-trough drawdown, excluding huge rallies like IPO limit-up streaks)
	shockStart, shockScore := 0, 1e9
	shockFBStart, shockFBScore := 0, 1e9
	shockAnyStart, shockAnyScore := 0, 1e9
	for s := 0; s <= n-wLen; s += step {
		e := s + wLen - 1
		if closes[s] <= 0 {
			continue
		}
		worst3 := 0.0
		pk := closes[s]
		intraDD := 0.0
		for k := s; k <= e; k++ {
			if closes[k] > pk {
				pk = closes[k]
			}
			if pk > 0 {
				d := (closes[k] - pk) / pk
				if d < intraDD {
					intraDD = d
				}
			}
			if k >= s+3 && drop3[k] < worst3 {
				worst3 = drop3[k]
			}
		}
		netRet := (closes[e] - closes[s]) / closes[s]
		meanATR := (cumATRPct[e] - cumATRPct[s]) / float64(wLen)
		baseSc := worst3*1.6 + intraDD*0.9
		sc := baseSc - 1.0*meanATR
		if baseSc < shockAnyScore {
			shockAnyScore = baseSc
			shockAnyStart = s
		}
		if netRet <= 0.15 && baseSc < shockFBScore {
			shockFBScore = baseSc
			shockFBStart = s
		}
		if n >= 3*wLen && int(math.Abs(float64(s-crashStart))) < wLen/2 {
			continue
		}
		if worst3 <= -0.02 && netRet <= 0.12 && sc < shockScore {
			shockScore = sc
			shockStart = s
		}
	}
	if shockScore > 1e8 {
		if shockFBScore <= 1e8 {
			shockStart = shockFBStart
		} else {
			shockStart = shockAnyStart
		}
	}

	// 3. Highest sawtooth whipsaw chop window (prefer range-bound |netRet| <= 15%)
	whipStart, whipScore := 0, -1.0
	whipFBStart, whipFBScore := 0, -1.0
	for s := 0; s <= n-wLen; s += step {
		e := s + wLen - 1
		if closes[s] <= 0 {
			continue
		}
		pathLen := cumPath[e] - cumPath[s]
		netAbs := math.Abs(closes[e] - closes[s])
		netPct := netAbs / closes[s]
		sc := pathLen / (netAbs + 0.015*closes[s])
		if sc > whipFBScore {
			whipFBScore = sc
			whipFBStart = s
		}
		if netPct <= 0.15 && sc > whipScore {
			whipScore = sc
			whipStart = s
		}
	}
	if whipScore < 0 {
		whipStart = whipFBStart
	}

	// 4. Balanced sharp V-reversal / short-squeeze window (caps asymmetric bull runaway r2)
	vStart, vScore := 0, -1e9
	reboundStart, reboundScore := 0, -1e9
	half := wLen / 2
	for s := 0; s <= n-wLen; s += step {
		mid := s + half
		e := s + wLen - 1
		if closes[s] <= 0 || closes[mid] <= 0 {
			continue
		}
		r1 := (closes[mid] - closes[s]) / closes[s]
		r2 := (closes[e] - closes[mid]) / closes[mid]
		if r2 > reboundScore {
			reboundScore = r2
			reboundStart = s
		}
		if r1 < -0.03 && r2 > 0.03 {
			effR2 := math.Min(r2, 2.5*(-r1))
			sc := 2.0*math.Min(-r1, effR2) + 0.25*((-r1)+effR2)
			if sc > vScore {
				vScore = sc
				vStart = s
			}
		}
	}
	if vScore < -1e8 {
		vStart = reboundStart
	}

	return []regimeWindow{
		{id: "crash", label: "极端暴跌崩盘期", start: crashStart, end: crashStart + wLen},
		{id: "vol_shock", label: "闪崩插针波动期", start: shockStart, end: shockStart + wLen},
		{id: "whipsaw", label: "高波绞肉震荡期", start: whipStart, end: whipStart + wLen},
		{id: "v_reversal", label: "急跌V反逼空期", start: vStart, end: vStart + wLen},
		{id: "bull_impulse", label: "狂暴主升浪期", start: bullStart, end: bullStart + wLen},
	}
}

// EvaluateExtremeRegimes independently backtests the 5 auto-detected extreme historical windows
// with causal indicator warmup so zero trades leak across windows.
func EvaluateExtremeRegimes(bars []types.Bar, req BacktestRequest, eval Evaluator, stratName, dataSource string) ([]ExtremeRegimeMetrics, float64, float64, float64) {
	windows := detectExtremeWindows(bars)
	if len(windows) == 0 {
		return nil, 100.0, 0.0, 0.0
	}
	out := make([]ExtremeRegimeMetrics, 0, len(windows))
	hostileTotal, hostileSurvived := 0, 0
	alphaSum := 0.0
	worstDD := 0.0

	for _, w := range windows {
		segStart := w.start
		segEnd := w.end
		if segEnd > len(bars) {
			segEnd = len(bars)
		}
		if segEnd-segStart < 20 {
			continue
		}
		warmStart := segStart - 130
		if warmStart < 0 {
			warmStart = 0
		}
		bReq := req
		bReq.EvalStartIdx = segStart - warmStart
		bRes, err := RunBacktest(bars[warmStart:segEnd], bReq, eval, stratName, dataSource)
		if err != nil {
			continue
		}
		alpha := bRes.TotalReturnPct - bRes.BenchmarkPct
		effBench := bRes.BenchmarkPct
		if w.id == "v_reversal" && effBench > 18.0 {
			effBench = 18.0
		}
		effAlpha := bRes.TotalReturnPct - effBench
		isHostile := w.id != "bull_impulse"
		survived := bRes.MaxDrawdownPct <= 14.5 && (bRes.TotalReturnPct >= -4.0 || alpha >= 8.0)
		if !isHostile {
			survived = bRes.TotalReturnPct >= 0 || bRes.MaxDrawdownPct <= 10.0
		} else {
			hostileTotal++
			if survived {
				hostileSurvived++
			}
			alphaSum += effAlpha
		}
		if bRes.MaxDrawdownPct > worstDD {
			worstDD = bRes.MaxDrawdownPct
		}
		out = append(out, ExtremeRegimeMetrics{
			RegimeID:       w.id,
			Label:          w.label,
			StartTime:      bars[segStart].TimeStr,
			EndTime:        bars[segEnd-1].TimeStr,
			BarsCount:      segEnd - segStart,
			ReturnPct:      bRes.TotalReturnPct,
			BenchmarkPct:   bRes.BenchmarkPct,
			CrisisAlphaPct: round4(effAlpha),
			MaxDDPct:       bRes.MaxDrawdownPct,
			WinRatePct:     bRes.WinRatePct,
			TotalTrades:    bRes.TotalTrades,
			Survived:       survived,
		})
	}

	survPct := 100.0
	crisisAlpha := 0.0
	if hostileTotal > 0 {
		survPct = round4(float64(hostileSurvived) / float64(hostileTotal) * 100.0)
		crisisAlpha = round4(alphaSum / float64(hostileTotal))
	}
	return out, survPct, crisisAlpha, round4(worstDD)
}

// RunMultiBatchBacktest runs a strictly zero-lookahead full-history simulation, partitions the series into
// up to 10 strictly disjoint chronological Walk-Forward batches (causal warmup via EvalStartIdx), AND
// stress-tests 5 auto-detected extreme historical regimes (crash, vol_shock, whipsaw, v_reversal, bull_impulse).
func RunMultiBatchBacktest(bars []types.Bar, req BacktestRequest, eval Evaluator, stratName, dataSource string) (MultiBatchReport, error) {
	fullReq := req
	fullReq.EvalStartIdx = 0
	fullRes, err := RunBacktest(bars, fullReq, eval, stratName, dataSource)
	if err != nil {
		return MultiBatchReport{}, err
	}
	fullRes.Bars = nil

	n := len(bars)
	numBatches := req.NumBatches
	if numBatches <= 0 {
		numBatches = defaultBatchCount(n)
	}
	if numBatches > 12 {
		numBatches = 12
	}
	if numBatches < 1 {
		numBatches = 1
	}

	initWarmup := 0
	if n >= 300 {
		initWarmup = n / 10
		if initWarmup > 110 {
			initWarmup = 110
		}
	}
	evalTotal := n - initWarmup
	chunk := evalTotal / numBatches
	if chunk < 18 {
		numBatches = evalTotal / 18
		if numBatches < 1 {
			numBatches = 1
		}
		chunk = evalTotal / numBatches
	}

	batches := make([]BatchMetrics, 0, numBatches)
	batchRets := make([]float64, 0, numBatches)
	posCnt, nonNegCnt, outPerfCnt := 0, 0, 0
	worstDD := fullRes.MaxDrawdownPct
	worstRet, bestRet := 0.0, 0.0

	for b := 0; b < numBatches; b++ {
		segStart := initWarmup + b*chunk
		segEnd := initWarmup + (b+1)*chunk
		if b == numBatches-1 {
			segEnd = n
		}
		if segEnd-segStart < 16 {
			continue
		}
		warmStart := segStart - 130
		if warmStart < 0 {
			warmStart = 0
		}
		slice := bars[warmStart:segEnd]
		bReq := req
		bReq.Interval = req.Interval
		bReq.EvalStartIdx = segStart - warmStart
		bRes, berr := RunBacktest(slice, bReq, eval, stratName, dataSource)
		if berr != nil {
			continue
		}
		if bRes.TotalReturnPct > 0 {
			posCnt++
		}
		if bRes.TotalReturnPct >= -0.05 {
			nonNegCnt++
		}
		if bRes.TotalReturnPct >= bRes.BenchmarkPct {
			outPerfCnt++
		}
		if bRes.MaxDrawdownPct > worstDD {
			worstDD = bRes.MaxDrawdownPct
		}
		if len(batchRets) == 0 || bRes.TotalReturnPct < worstRet {
			worstRet = bRes.TotalReturnPct
		}
		if len(batchRets) == 0 || bRes.TotalReturnPct > bestRet {
			bestRet = bRes.TotalReturnPct
		}
		batchRets = append(batchRets, bRes.TotalReturnPct)

		label := fmt.Sprintf("第%d批", b+1)
		if b == numBatches-1 {
			label = fmt.Sprintf("第%d批 · 近期样本外", b+1)
		}
		batches = append(batches, BatchMetrics{
			BatchIndex:   b + 1,
			Label:        label,
			StartTime:    bars[segStart].TimeStr,
			EndTime:      bars[segEnd-1].TimeStr,
			BarsCount:    segEnd - segStart,
			ReturnPct:    bRes.TotalReturnPct,
			BenchmarkPct: bRes.BenchmarkPct,
			AlphaPct:     round4(bRes.TotalReturnPct - bRes.BenchmarkPct),
			MaxDDPct:     bRes.MaxDrawdownPct,
			SharpeRatio:  bRes.SharpeRatio,
			WinRatePct:   bRes.WinRatePct,
			TotalTrades:  bRes.TotalTrades,
		})
	}

	medianRet := 0.0
	if len(batchRets) > 0 {
		sorted := append([]float64(nil), batchRets...)
		sort.Float64s(sorted)
		mid := len(sorted) / 2
		if len(sorted)%2 == 0 {
			medianRet = (sorted[mid-1] + sorted[mid]) * 0.5
		} else {
			medianRet = sorted[mid]
		}
	}

	consistency := 0.0
	if len(batches) > 0 {
		consistency = round4(float64(nonNegCnt) / float64(len(batches)) * 100.0)
	}

	stressRegimes, survPct, crisisAlpha, worstExtremeDD := EvaluateExtremeRegimes(bars, req, eval, stratName, dataSource)

	grade := classifySafetyGrade(fullRes.TotalReturnPct, fullRes.MaxDrawdownPct, nonNegCnt, len(batches), survPct, worstExtremeDD)
	plain := buildPlainExplanation(req.Symbol, req.Interval, stratName, fullRes, posCnt, nonNegCnt, len(batches), survPct, crisisAlpha, worstExtremeDD)

	return MultiBatchReport{
		Symbol:               req.Symbol,
		Market:               req.Market,
		Interval:             req.Interval,
		DataSource:           dataSource,
		TotalBars:            n,
		StrategyID:           req.StrategyID,
		StrategyName:         stratName,
		IsCustomScript:       strings.HasPrefix(req.StrategyID, "custom:"),
		RiskLevel:            req.RiskLevel,
		NumBatches:           len(batches),
		Full:                 fullRes,
		Batches:              batches,
		PositiveBatches:      posCnt,
		NonNegativeBatches:   nonNegCnt,
		OutperformBatches:    outPerfCnt,
		BatchConsistencyPct:  consistency,
		MedianBatchReturnPct: round4(medianRet),
		WorstBatchReturnPct:  round4(worstRet),
		BestBatchReturnPct:   round4(bestRet),
		WorstBatchDDPct:      round4(worstDD),
		StressRegimes:        stressRegimes,
		ExtremeSurvivalPct:   survPct,
		CrisisAlphaPct:       crisisAlpha,
		WorstExtremeDDPct:    worstExtremeDD,
		SafetyGrade:          grade,
		PlainExplanation:     plain,
	}, nil
}

func classifySafetyGrade(retPct, ddPct float64, nonNeg, total int, extremeSurvPct, worstExtremeDD float64) string {
	ratio := 0.0
	if total > 0 {
		ratio = float64(nonNeg) / float64(total)
	}
	switch {
	case retPct >= 0 && ddPct <= 8.0 && ratio >= 0.80 && extremeSurvPct >= 100.0 && worstExtremeDD <= 10.5:
		return "S+级 · 极端免疫全能王"
	case retPct >= 0 && ddPct <= 6.5 && ratio >= 0.70 && extremeSurvPct >= 75.0:
		return "S级 · 极低回撤稳健"
	case retPct >= 0 && ddPct <= 14.5 && extremeSurvPct >= 75.0:
		return "A级 · 攻守兼备优选"
	case retPct >= -2.0 && ddPct <= 8.5 && extremeSurvPct >= 75.0:
		return "A-级 · 熊市防崩护盾"
	default:
		return "B级 · 进取趋势弹性"
	}
}

func buildPlainExplanation(symbol, interval, stratName string, full BacktestResult, pos, nonNeg, total int, survPct, crisisAlpha, worstExtremeDD float64) string {
	if full.TotalTrades == 0 {
		return fmt.Sprintf("经 %d 批独立真数据盲测与 5 大极端行情压测，%s 当前处于弱势/震荡期，【%s (%s)】自动启动现金护盾（最大回撤 0.00%%，危机超额 %+.2f%%）。", total, symbol, stratName, interval, crisisAlpha)
	}
	return fmt.Sprintf("经 %d 批严格独立回测（%d/%d 批未亏，%d 批盈利）+ 5 大极端行情压测（抗压通过率 %.0f%%，危机超额 Alpha %+.2f%%，极端最深回撤 -%.2f%%）：%s 在 %s 周期搭配【%s】全周期收益 %+.2f%%（基准 %+.2f%%），最大回撤 -%.2f%%，胜率 %.1f%%。",
		total, nonNeg, total, pos, survPct, crisisAlpha, worstExtremeDD, symbol, interval, stratName, full.TotalReturnPct, full.BenchmarkPct, full.MaxDrawdownPct, full.WinRatePct)
}

func riskLevelsForProfile(profile string) (levels []int, ddWeight, ddCap float64) {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "conservative":
		return []int{24, 40}, 3.8, 5.5
	case "balanced":
		return []int{45, 68}, 2.6, 9.5
	default: // "aggressive" (default highest-yield cross-cycle mode)
		return []int{62, 88}, 2.15, 14.5
	}
}

// ComputeReportScore scores a single MultiBatchReport under the given risk profile.
func ComputeReportScore(rep MultiBatchReport, riskProfile string) float64 {
	if strings.TrimSpace(riskProfile) == "" {
		riskProfile = "aggressive"
	}
	_, ddWeight, ddCap := riskLevelsForProfile(riskProfile)
	return round4(scoreMultiBatch(rep, riskProfile, ddWeight, ddCap))
}

type optTask struct {
	interval        string
	bars            []types.Bar
	source          string
	strategyID      string
	stratName       string
	eval            Evaluator
	riskLevel       int
	fusedGenes      []string
	symbolArchetype string
}

// OptimizeForSymbol evaluates all 8 built-in predator strategies (with per-symbol DNA calibration
// on symbol_apex_fusion) and all applicable JS scripts across every real timeframe in `barsByInterval`
// using 10-batch disjoint Walk-Forward + 5-regime extreme scoring.
func OptimizeForSymbol(
	barsByInterval map[string][]types.Bar,
	sources map[string]string,
	symbol, displayName string,
	mkt types.MarketClass,
	riskProfile string,
	scripts []types.CustomScript,
) (MultiBatchReport, []MultiBatchReport, error) {
	levels, ddWeight, ddCap := riskLevelsForProfile(riskProfile)

	var sampleBars []types.Bar
	if b1d, ok := barsByInterval["1d"]; ok && len(b1d) >= 30 {
		sampleBars = b1d
	} else {
		for _, bs := range barsByInterval {
			if len(bs) >= 30 {
				sampleBars = bs
				break
			}
		}
	}
	fusionSpec := ResolveSymbolFusionSpec(symbol, displayName, mkt, sampleBars)
	fusionEval := func(b []types.Bar, rl int, cw float64) types.Signal {
		return EvalSymbolApexFusion(fusionSpec, b, rl, cw)
	}

	type compiledScript struct {
		id   string
		name string
		eval Evaluator
	}
	compiled := make([]compiledScript, 0, len(scripts))
	for _, sc := range scripts {
		if sc.Language != "js" {
			continue
		}
		ev, err := BuildJSEvaluator(sc.Code)
		if err != nil {
			continue
		}
		compiled = append(compiled, compiledScript{
			id:   "custom:" + sc.ID,
			name: sc.Name,
			eval: ev,
		})
	}

	builtins := ListBuiltinMeta()
	tasks := make([]optTask, 0, len(barsByInterval)*(len(builtins)+len(compiled))*len(levels)+len(barsByInterval))
	for iv, bars := range barsByInterval {
		if len(bars) < 40 {
			continue
		}
		src := sources[iv]
		for _, m := range builtins {
			if m.ID == "symbol_apex_fusion" {
				for _, rl := range levels {
					tasks = append(tasks, optTask{
						interval:        iv,
						bars:            bars,
						source:          src,
						strategyID:      fusionSpec.StrategyID,
						stratName:       fusionSpec.StrategyName,
						eval:            fusionEval,
						riskLevel:       rl,
						fusedGenes:      fusionSpec.FusedGenes,
						symbolArchetype: fusionSpec.ArchetypeLabel,
					})
				}
				continue
			}
			b, ok := FindBuiltin(m.ID)
			if !ok {
				continue
			}
			for _, rl := range levels {
				tasks = append(tasks, optTask{
					interval:   iv,
					bars:       bars,
					source:     src,
					strategyID: m.ID,
					stratName:  m.Name,
					eval:       b.Eval,
					riskLevel:  rl,
				})
			}
		}
		for _, cs := range compiled {
			if !scriptAppliesToMarket(cs.id, mkt) {
				continue
			}
			for _, rl := range levels {
				tasks = append(tasks, optTask{
					interval:   iv,
					bars:       bars,
					source:     src,
					strategyID: cs.id,
					stratName:  cs.name,
					eval:       cs.eval,
					riskLevel:  rl,
				})
			}
		}
	}

	if len(tasks) == 0 {
		return MultiBatchReport{}, nil, fmt.Errorf("未获取到 %s 的足够真实历史 K 线数据", symbol)
	}

	workers := 8
	if len(tasks) < workers {
		workers = len(tasks)
	}
	taskCh := make(chan optTask, len(tasks))
	resCh := make(chan MultiBatchReport, len(tasks))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range taskCh {
				rep, err := RunMultiBatchBacktest(t.bars, BacktestRequest{
					Symbol:         symbol,
					Market:         mkt,
					Interval:       t.interval,
					StrategyID:     t.strategyID,
					RiskLevel:      t.riskLevel,
					InitialCapital: 1000000,
					SlippageBps:    3.0,
				}, t.eval, t.stratName, t.source)
				if err != nil {
					continue
				}
				rep.DisplayName = displayName
				rep.FusedGenes = t.fusedGenes
				rep.SymbolArchetype = t.symbolArchetype
				rep.Score = round4(scoreMultiBatch(rep, riskProfile, ddWeight, ddCap))
				resCh <- rep
			}
		}()
	}
	for _, t := range tasks {
		taskCh <- t
	}
	close(taskCh)
	wg.Wait()
	close(resCh)

	all := make([]MultiBatchReport, 0, len(tasks))
	for r := range resCh {
		all = append(all, r)
	}
	if len(all) == 0 {
		return MultiBatchReport{}, nil, fmt.Errorf("多批次寻优无有效结果: %s", symbol)
	}

	sort.Slice(all, func(i, j int) bool {
		return all[i].Score > all[j].Score
	})

	seen := make(map[string]bool)
	top := make([]MultiBatchReport, 0, 5)
	for _, r := range all {
		if seen[r.StrategyID] {
			continue
		}
		seen[r.StrategyID] = true
		top = append(top, r)
		if len(top) >= 5 {
			break
		}
	}
	return all[0], top, nil
}

func scriptAppliesToMarket(strategyID string, mkt types.MarketClass) bool {
	if !strings.HasPrefix(strategyID, "custom:tpl_") {
		return true // Always evaluate user-authored scripts
	}
	switch strategyID {
	case "custom:tpl_universal_low_dd_spring", "custom:tpl_aggressive_extreme_alpha":
		return true
	case "custom:tpl_cn_ashare_t1_60m":
		return mkt == types.MarketCNStock
	case "custom:tpl_us_equity_t0_15m":
		return mkt == types.MarketUSStock
	case "custom:tpl_hk_southbound_60m":
		return mkt == types.MarketHKStock
	case "custom:tpl_fx_gold_mt_5m":
		return mkt == types.MarketForex
	case "custom:tpl_crypto_247_5m":
		return mkt == types.MarketCrypto
	default:
		return false
	}
}

func scoreMultiBatch(rep MultiBatchReport, profile string, ddWeight, ddCap float64) float64 {
	full := rep.Full
	oosRet := 0.0
	if len(rep.Batches) > 0 {
		oosRet = rep.Batches[len(rep.Batches)-1].ReturnPct
	}

	// Smoothly log-scale huge multi-year returns above +200% so extreme survival still matters
	retScore := full.TotalReturnPct
	if retScore > 200.0 {
		retScore = 200.0 + 80.0*math.Log1p((retScore-200.0)/100.0)
	}

	bullRet, bullBench := 0.0, 0.0
	for _, sr := range rep.StressRegimes {
		if sr.RegimeID == "bull_impulse" {
			bullRet = sr.ReturnPct
			bullBench = sr.BenchmarkPct
		}
	}

	bullScore := bullRet
	if bullScore > 80.0 {
		bullScore = 80.0 + 35.0*math.Log1p((bullScore-80.0)/50.0)
	}

	batchBlowupPen := 0.0
	for _, b := range rep.Batches {
		if b.ReturnPct < -10.0 {
			batchBlowupPen += (-b.ReturnPct - 10.0) * 3.0
		} else if b.ReturnPct < 0 {
			batchBlowupPen += -b.ReturnPct * 1.15
		}
	}

	ddCapPen := 0.0
	if full.MaxDrawdownPct > ddCap {
		ex := full.MaxDrawdownPct - ddCap
		ddCapPen = ex*7.5 + ex*ex*0.65
		if full.MaxDrawdownPct > 17.5 {
			ddCapPen += 140.0
		}
	}
	extremeDDPen := 0.0
	if rep.WorstExtremeDDPct > 13.5 {
		exE := rep.WorstExtremeDDPct - 13.5
		extremeDDPen = exE*8.0 + exE*exE*0.70
	}
	lowSurvPen := 0.0
	if rep.ExtremeSurvivalPct < 75.0 {
		lowSurvPen = (75.0 - rep.ExtremeSurvivalPct) * 1.25
	}

	sortino := math.Max(-3.0, math.Min(5.0, full.SortinoRatio))
	calmar := math.Max(-2.0, math.Min(6.0, full.CalmarRatio))
	posRatio := 0.0
	outPerfRatio := 0.0
	if len(rep.Batches) > 0 {
		posRatio = float64(rep.PositiveBatches) / float64(len(rep.Batches))
		outPerfRatio = float64(rep.OutperformBatches) / float64(len(rep.Batches))
	}

	crisisAlphaCapped := math.Max(-40.0, math.Min(80.0, rep.CrisisAlphaPct))
	idlePen := 0.0
	if full.TotalTrades == 0 && bullBench > 12.0 {
		idlePen = 35.0
	} else if full.TotalReturnPct < 1.5 && bullBench > 3.0 {
		idlePen = 14.0
	}

	negRetPen := 0.0
	if full.TotalReturnPct <= 0 {
		negRetPen = 22.0 - full.TotalReturnPct*2.0
	}

	bearCycleBonus := 0.0
	for _, b := range rep.Batches {
		if b.BenchmarkPct < -5.0 {
			if b.ReturnPct > 0.15 {
				bearCycleBonus += 4.5 + math.Min(10.0, b.ReturnPct*0.40)
			} else if b.ReturnPct >= -0.05 && b.ReturnPct <= 0.15 {
				bearCycleBonus += 3.0
			} else if b.ReturnPct < -2.0 {
				bearCycleBonus -= (-b.ReturnPct - 2.0) * 1.60
			}
		}
	}

	if strings.EqualFold(profile, "aggressive") {
		activeBonus := 0.0
		if full.TotalTrades >= 8 && full.TotalReturnPct > 5.0 {
			activeBonus = 12.0
		}
		return retScore*1.05 +
			bullScore*0.55 +
			oosRet*0.85 +
			rep.MedianBatchReturnPct*2.4 +
			sortino*4.2 +
			calmar*3.8 +
			posRatio*26.0 +
			outPerfRatio*14.0 +
			crisisAlphaCapped*0.65 +
			rep.ExtremeSurvivalPct*0.85 +
			activeBonus +
			bearCycleBonus -
			full.MaxDrawdownPct*ddWeight -
			ddCapPen -
			extremeDDPen -
			lowSurvPen -
			batchBlowupPen -
			idlePen -
			negRetPen
	}

	activeBonus := 0.0
	if full.TotalTrades >= 4 && full.TotalReturnPct > 0.5 && oosRet >= -1.0 {
		activeBonus = 8.0
	}
	sharpe := math.Max(-3.0, math.Min(4.0, full.SharpeRatio))
	return retScore*0.85 +
		oosRet*1.1 +
		rep.MedianBatchReturnPct*2.2 +
		sharpe*3.8 +
		sortino*2.5 +
		posRatio*28.0 +
		crisisAlphaCapped*0.50 +
		rep.ExtremeSurvivalPct*0.38 +
		full.WinRatePct*0.06 +
		activeBonus +
		bearCycleBonus -
		full.MaxDrawdownPct*ddWeight -
		ddCapPen -
		extremeDDPen -
		lowSurvPen -
		batchBlowupPen -
		idlePen -
		negRetPen
}
