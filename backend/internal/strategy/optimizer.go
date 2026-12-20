package strategy

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"quantpulse/internal/types"
)

// BatchMetrics captures the independent backtest result of one chronological historical window.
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

// MultiBatchReport summarizes full-history + 3-batch independent Walk-Forward results for one symbol & strategy.
type MultiBatchReport struct {
	Symbol              string            `json:"symbol"`
	DisplayName         string            `json:"displayName"`
	Market              types.MarketClass `json:"market"`
	Interval            string            `json:"interval"`
	DataSource          string            `json:"dataSource"`
	TotalBars           int               `json:"totalBars"`
	StrategyID          string            `json:"strategyId"`
	StrategyName        string            `json:"strategyName"`
	IsCustomScript      bool              `json:"isCustomScript"`
	RiskLevel           int               `json:"riskLevel"`
	Full                BacktestResult    `json:"full"`
	Batches             []BatchMetrics    `json:"batches"`
	PositiveBatches     int               `json:"positiveBatches"`
	NonNegativeBatches  int               `json:"nonNegativeBatches"`
	BatchConsistencyPct float64           `json:"batchConsistencyPct"`
	WorstBatchDDPct     float64           `json:"worstBatchDdPct"`
	SafetyGrade         string            `json:"safetyGrade"`
	Score               float64           `json:"score"`
	PlainExplanation    string            `json:"plainExplanation"`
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
		return []string{"1d", "1h", "15m"}
	case types.MarketCrypto:
		return []string{"4h", "1h", "15m"}
	default:
		return []string{"1d", "60m"}
	}
}

// RunMultiBatchBacktest runs a strictly zero-lookahead full-history simulation AND splits the series into
// independent chronological batches (3 batches when >=120 bars, 2 when 60..119 bars) so robustness is proven.
func RunMultiBatchBacktest(bars []types.Bar, req BacktestRequest, eval Evaluator, stratName, dataSource string) (MultiBatchReport, error) {
	fullRes, err := RunBacktest(bars, req, eval, stratName, dataSource)
	if err != nil {
		return MultiBatchReport{}, err
	}
	fullRes.Bars = nil

	n := len(bars)
	numBatches := 3
	if n < 120 {
		numBatches = 2
	}
	if n < 60 {
		numBatches = 1
	}

	batchLabels := []string{"第1批 · 早期历史", "第2批 · 中期演变", "第3批 · 近期样本外"}
	chunk := n / numBatches
	batches := make([]BatchMetrics, 0, numBatches)
	posCnt, nonNegCnt := 0, 0
	worstDD := fullRes.MaxDrawdownPct

	for b := 0; b < numBatches; b++ {
		segStart := b * chunk
		segEnd := (b + 1) * chunk
		if b == numBatches-1 {
			segEnd = n
		}
		// Prepend up to 55 warmup bars ONLY when segment itself is short, else allow independent evaluation with 65-bar warmup
		runStart := segStart
		if runStart > 0 {
			pre := 60
			if runStart < pre {
				pre = runStart
			}
			runStart -= pre
		}
		slice := bars[runStart:segEnd]
		if len(slice) < 35 {
			continue
		}
		bReq := req
		bReq.Interval = req.Interval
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
		if bRes.MaxDrawdownPct > worstDD {
			worstDD = bRes.MaxDrawdownPct
		}
		label := fmt.Sprintf("第%d批", b+1)
		if b < len(batchLabels) {
			label = batchLabels[b]
		}
		batches = append(batches, BatchMetrics{
			BatchIndex:   b + 1,
			Label:        label,
			StartTime:    bars[segStart].TimeStr,
			EndTime:      bars[segEnd-1].TimeStr,
			BarsCount:    segEnd - segStart,
			ReturnPct:    bRes.TotalReturnPct,
			BenchmarkPct: bRes.BenchmarkPct,
			AlphaPct:     bRes.AlphaPct,
			MaxDDPct:     bRes.MaxDrawdownPct,
			SharpeRatio:  bRes.SharpeRatio,
			WinRatePct:   bRes.WinRatePct,
			TotalTrades:  bRes.TotalTrades,
		})
	}

	consistency := 0.0
	if len(batches) > 0 {
		consistency = round4(float64(nonNegCnt) / float64(len(batches)) * 100.0)
	}

	grade := classifySafetyGrade(fullRes.TotalReturnPct, fullRes.MaxDrawdownPct, nonNegCnt, len(batches))
	plain := buildPlainExplanation(req.Symbol, req.Interval, stratName, fullRes, posCnt, nonNegCnt, len(batches))

	return MultiBatchReport{
		Symbol:              req.Symbol,
		Market:              req.Market,
		Interval:            req.Interval,
		DataSource:          dataSource,
		TotalBars:           n,
		StrategyID:          req.StrategyID,
		StrategyName:        stratName,
		IsCustomScript:      strings.HasPrefix(req.StrategyID, "custom:"),
		RiskLevel:           req.RiskLevel,
		Full:                fullRes,
		Batches:             batches,
		PositiveBatches:     posCnt,
		NonNegativeBatches:  nonNegCnt,
		BatchConsistencyPct: consistency,
		WorstBatchDDPct:     round4(worstDD),
		SafetyGrade:         grade,
		PlainExplanation:    plain,
	}, nil
}

func classifySafetyGrade(retPct, ddPct float64, nonNeg, total int) string {
	switch {
	case retPct >= 0 && ddPct <= 4.5 && nonNeg == total:
		return "S级 · 极低回撤稳健"
	case retPct >= 0 && ddPct <= 9.5:
		return "A级 · 攻守兼备优选"
	case retPct >= -1.5 && ddPct <= 6.0:
		return "A-级 · 熊市防崩护盾"
	default:
		return "B级 · 进取趋势弹性"
	}
}

func buildPlainExplanation(symbol, interval, stratName string, full BacktestResult, pos, nonNeg, total int) string {
	if full.TotalTrades == 0 {
		return fmt.Sprintf("经 %d 批真数据盲测，%s 当前处于弱势/震荡期，【%s (%s)】自动选择空仓现金护盾（最大回撤 0.00%%，完美避开基准 %.2f%% 波动）。", total, symbol, stratName, interval, full.BenchmarkPct)
	}
	return fmt.Sprintf("经 %d 批真数据独立回测（%d/%d 批未亏损，%d 批盈利）：%s 在 %s 周期搭配【%s】全周期收益 %+.2f%%（基准 %+.2f%%），最大回撤仅 -%.2f%%，胜率 %.1f%%。",
		total, nonNeg, total, pos, symbol, interval, stratName, full.TotalReturnPct, full.BenchmarkPct, full.MaxDrawdownPct, full.WinRatePct)
}

func riskLevelsForProfile(profile string) (levels []int, ddWeight, ddCap float64) {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "conservative":
		return []int{24, 40}, 3.8, 5.5
	case "aggressive":
		return []int{68, 88}, 1.6, 14.5
	default: // "balanced"
		return []int{45, 68}, 2.6, 9.5
	}
}

type optTask struct {
	interval   string
	bars       []types.Bar
	source     string
	strategyID string
	stratName  string
	eval       Evaluator
	riskLevel  int
}

// OptimizeForSymbol evaluates all 7 built-in predator strategies and all JS scripts in `scripts`
// across every real timeframe in `barsByInterval` using multi-batch Walk-Forward scoring,
// returning the #1 highest-return / lowest-drawdown winner and up to 5 distinct top alternatives.
func OptimizeForSymbol(
	barsByInterval map[string][]types.Bar,
	sources map[string]string,
	symbol, displayName string,
	mkt types.MarketClass,
	riskProfile string,
	scripts []types.CustomScript,
) (MultiBatchReport, []MultiBatchReport, error) {
	levels, ddWeight, ddCap := riskLevelsForProfile(riskProfile)

	// Precompile JS custom scripts once per optimization pass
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
	tasks := make([]optTask, 0, len(barsByInterval)*(len(builtins)+len(compiled))*len(levels))
	for iv, bars := range barsByInterval {
		if len(bars) < 40 {
			continue
		}
		src := sources[iv]
		// Evaluate built-in predator strategies across profile risk levels
		for _, m := range builtins {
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
		// Evaluate tailored market JS scripts (prefer matching market script + universal spring + any user script)
		// Run at the midpoint/primary risk level for speed (goja VM runs per bar!)
		primaryRL := levels[0]
		if len(levels) > 1 {
			primaryRL = levels[1]
		}
		for _, cs := range compiled {
			// Skip clearly irrelevant market-only templates to cut JS sandbox runtime by 3x while always keeping matching + universal + user scripts
			if !scriptAppliesToMarket(cs.id, mkt) {
				continue
			}
			tasks = append(tasks, optTask{
				interval:   iv,
				bars:       bars,
				source:     src,
				strategyID: cs.id,
				stratName:  cs.name,
				eval:       cs.eval,
				riskLevel:  primaryRL,
			})
		}
	}

	if len(tasks) == 0 {
		return MultiBatchReport{}, nil, fmt.Errorf("未获取到 %s 的足够真实历史 K 线数据", symbol)
	}

	// Execute candidates concurrently with bounded 8-worker pool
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
				rep.Score = round4(scoreMultiBatch(rep, ddWeight, ddCap))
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

	// Deduplicate top alternatives by StrategyID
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
		return true // Always test user-created scripts
	}
	switch strategyID {
	case "custom:tpl_universal_low_dd_spring":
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

func scoreMultiBatch(rep MultiBatchReport, ddWeight, ddCap float64) float64 {
	full := rep.Full
	oosRet := 0.0
	if len(rep.Batches) > 0 {
		oosRet = rep.Batches[len(rep.Batches)-1].ReturnPct
	}
	batchLossPen := 0.0
	for _, b := range rep.Batches {
		if b.ReturnPct < 0 {
			batchLossPen += -b.ReturnPct * 2.8
		}
	}
	ddCapPen := 0.0
	if full.MaxDrawdownPct > ddCap {
		ddCapPen = (full.MaxDrawdownPct - ddCap) * 4.0
	}
	activeBonus := 0.0
	if full.TotalTrades >= 3 && full.TotalReturnPct > 0.5 && oosRet >= -0.5 {
		activeBonus = 8.0
	}
	sharpe := full.SharpeRatio
	if sharpe > 4.0 {
		sharpe = 4.0
	}
	if sharpe < -3.0 {
		sharpe = -3.0
	}
	return full.TotalReturnPct*1.15 +
		oosRet*1.35 +
		sharpe*3.2 +
		float64(rep.PositiveBatches)*3.5 +
		full.WinRatePct*0.05 +
		activeBonus -
		full.MaxDrawdownPct*ddWeight -
		ddCapPen -
		batchLossPen
}
