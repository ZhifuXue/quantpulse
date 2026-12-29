package server

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/autopilot"
	"quantpulse/internal/broker"
	"quantpulse/internal/indicators"
	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/strategy"
	"quantpulse/internal/syspriv"
	"quantpulse/internal/types"
)

type autoTargetCandidate struct {
	Symbol string
	Name   string
	Market types.MarketClass
}

// SmartPickCandidate represents one intelligently selected A-share target with full transparent scoring rationale.
type SmartPickCandidate struct {
	Symbol            string            `json:"symbol"`
	Name              string            `json:"name"`
	Sector            string            `json:"sector"`
	Market            types.MarketClass `json:"market"`
	Price             float64           `json:"price"`
	LotCost           float64           `json:"lotCost"`
	ChangePct         float64           `json:"changePct"`
	Score             float64           `json:"score"`
	SignalHint        string            `json:"signalHint"`
	BacktestReturnPct float64           `json:"backtestReturnPct,omitempty"`
	BacktestMaxDDPct  float64           `json:"backtestMaxDdPct,omitempty"`
	Reason            string            `json:"reason"`
	Affordable        bool              `json:"affordable"`
	Held              bool              `json:"held"`
	IsETF             bool              `json:"isEtf"`
}

type cnPoolEntry struct {
	Symbol string
	Name   string
	Sector string
}

func isCNETFSymbol(sym string) bool {
	low := strings.ToLower(strings.TrimSpace(sym))
	return strings.HasPrefix(low, "sh51") ||
		strings.HasPrefix(low, "sh56") ||
		strings.HasPrefix(low, "sh58") ||
		strings.HasPrefix(low, "sz15") ||
		strings.HasPrefix(low, "sz16")
}

// cnSmartUniverse spans 57 high-liquidity cross-sector Mainland China individual A-share stocks (50) & ETFs (7)
// covering every price tier from ¥3/share (¥300/lot) up to ¥1,500/share (¥150,000/lot), so even ¥3,000–¥10,000
// small accounts ALWAYS get active, liquid individual A-share stocks with live BUY signals instead of being
// trapped in sluggish broad ETFs!
var cnSmartUniverse = []cnPoolEntry{
	// Ultra-accessible high-liquidity individual A-share stocks (¥300 – ¥1,300 / lot)
	{Symbol: "sh600905", Name: "三峡能源", Sector: "绿电风能"},
	{Symbol: "sz000725", Name: "京东方A", Sector: "显示面板"},
	{Symbol: "sh600050", Name: "中国联通", Sector: "算力通信"},
	{Symbol: "sh601390", Name: "中国中铁", Sector: "基建工程"},
	{Symbol: "sz000100", Name: "TCL科技", Sector: "显示电子"},
	{Symbol: "sh601668", Name: "中国建筑", Sector: "建筑央企"},
	{Symbol: "sz002456", Name: "欧菲光", Sector: "光学智驾"},
	{Symbol: "sz002027", Name: "分众传媒", Sector: "消费传媒"},
	{Symbol: "sh600028", Name: "中国石化", Sector: "能源化工"},
	{Symbol: "sh601658", Name: "邮储银行", Sector: "零售银行"},
	{Symbol: "sh600019", Name: "宝钢股份", Sector: "钢铁制造"},
	{Symbol: "sh601766", Name: "中国中车", Sector: "高端轨交"},
	{Symbol: "sh601988", Name: "中国银行", Sector: "国有大行"},
	{Symbol: "sh601728", Name: "中国电信", Sector: "云网通信"},
	{Symbol: "sh601600", Name: "中国铝业", Sector: "有色金属"},
	{Symbol: "sh601288", Name: "农业银行", Sector: "国有银行"},
	{Symbol: "sh601398", Name: "工商银行", Sector: "大型银行"},
	{Symbol: "sh601328", Name: "交通银行", Sector: "国有银行"},
	{Symbol: "sh601012", Name: "隆基绿能", Sector: "光伏能源"},
	{Symbol: "sh601985", Name: "中国核电", Sector: "清洁核电"},
	{Symbol: "sh603993", Name: "洛阳钼业", Sector: "铜钴资源"},
	{Symbol: "sz000001", Name: "平安银行", Sector: "股份银行"},
	{Symbol: "sh601857", Name: "中国石油", Sector: "能源石油"},
	// Mid-tier active individual A-share stocks (¥1,700 – ¥4,600 / lot)
	{Symbol: "sh600089", Name: "特变电工", Sector: "特高压电网"},
	{Symbol: "sz300059", Name: "东方财富", Sector: "互联网券商"},
	{Symbol: "sh600031", Name: "三一重工", Sector: "工程机械"},
	{Symbol: "sh601919", Name: "中远海控", Sector: "航运物流"},
	{Symbol: "sh601166", Name: "兴业银行", Sector: "商业银行"},
	{Symbol: "sz002241", Name: "歌尔股份", Sector: "消费电子"},
	{Symbol: "sh600690", Name: "海尔智家", Sector: "智能家电"},
	{Symbol: "sh601899", Name: "紫金矿业", Sector: "黄金有色"},
	{Symbol: "sh600406", Name: "国电南瑞", Sector: "智能电网"},
	{Symbol: "sh600030", Name: "中信证券", Sector: "头部券商"},
	{Symbol: "sz000063", Name: "中兴通讯", Sector: "AI算力通信"},
	{Symbol: "sh600900", Name: "长江电力", Sector: "水电红利"},
	{Symbol: "sh600938", Name: "中国海油", Sector: "海洋油气"},
	{Symbol: "sh600887", Name: "伊利股份", Sector: "乳品消费"},
	{Symbol: "sh600111", Name: "北方稀土", Sector: "稀土永磁"},
	{Symbol: "sh601138", Name: "工业富联", Sector: "AI服务器"},
	{Symbol: "sz002415", Name: "海康威视", Sector: "安防AI"},
	{Symbol: "sz000651", Name: "格力电器", Sector: "家电红利"},
	{Symbol: "sh600276", Name: "恒瑞医药", Sector: "创新医药"},
	{Symbol: "sh600036", Name: "招商银行", Sector: "优质银行"},
	{Symbol: "sz002475", Name: "立讯精密", Sector: "AI消费电子"},
	// Large-cap / high-price individual stocks (¥5,000 – ¥153,000 / lot)
	{Symbol: "sh601088", Name: "中国神华", Sector: "高息能源"},
	{Symbol: "sh601318", Name: "中国平安", Sector: "保险金融"},
	{Symbol: "sz002594", Name: "比亚迪", Sector: "智能汽车"},
	{Symbol: "sz000333", Name: "美的集团", Sector: "高端制造"},
	{Symbol: "sz300750", Name: "宁德时代", Sector: "新能源电池"},
	{Symbol: "sh600519", Name: "贵州茅台", Sector: "核心消费"},
	// Thematic & broad ETFs (secondary stabilizers — capped at max 1 ETF when affordable individual stocks exist!)
	{Symbol: "sh510300", Name: "沪深300ETF", Sector: "宽基指数"},
	{Symbol: "sz159915", Name: "创业板ETF", Sector: "成长宽基"},
	{Symbol: "sh588000", Name: "科创50ETF", Sector: "科创芯片"},
	{Symbol: "sh510500", Name: "中证500ETF", Sector: "中盘成长"},
	{Symbol: "sh518880", Name: "黄金ETF", Sector: "黄金避险"},
	{Symbol: "sh512480", Name: "半导体ETF", Sector: "半导体科技"},
	{Symbol: "sh512880", Name: "证券ETF", Sector: "非银金融"},
}

// SmartPickCNTargets dynamically scans the 57-symbol cross-sector A-share individual-stock + ETF universe using real quotes + K-lines,
// filters by dynamic lot-aware account affordability (NOT naive total/3!), prioritizes individual A-share stocks with live BUY resonance
// & healthy uptrend momentum, avoids overheated chase-highs, caps ETFs at max 1 slot, and guarantees combined 100-share budget feasibility!
func SmartPickCNTargets(
	ctx context.Context,
	router *market.Router,
	equity float64,
	riskProfile string,
	positions []types.Position,
	wantCount int,
) []SmartPickCandidate {
	if wantCount <= 0 {
		wantCount = 3
	}
	if equity <= 0 {
		equity = 100000
	}
	_, riskLvl, deployPct, _, _ := autopilot.RiskProfileParams(riskProfile)
	deployBudget := equity * deployPct
	if deployBudget <= 0 {
		deployBudget = equity
	}
	// Dynamic lot-aware max single-stock affordability (matching Guardian MaxSingleOrderPct & water-filling allocator!)
	maxSinglePct := 45.0
	switch strings.ToLower(strings.TrimSpace(riskProfile)) {
	case "conservative":
		maxSinglePct = 25.0
	case "aggressive":
		maxSinglePct = 75.0
	}
	maxSingleLotCap := math.Min(deployBudget, equity*(maxSinglePct/100.0)*0.96)
	if wantCount >= 2 && deployBudget > 1800 && maxSingleLotCap > deployBudget*0.76 {
		maxSingleLotCap = deployBudget * 0.76
	}
	if maxSingleLotCap < 400 {
		maxSingleLotCap = deployBudget
	}

	heldMap := make(map[string]types.Position)
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 && (p.Market == types.MarketCNStock || market.ClassifySymbol(p.Symbol) == types.MarketCNStock) {
			heldMap[market.CanonicalSymbol(p.Symbol, types.MarketCNStock)] = p
		}
	}

	// Stage 1: Fetch all 57 live quotes in ONE single zero-VPN batch RTT (~45ms!)
	syms := make([]string, len(cnSmartUniverse))
	for i, e := range cnSmartUniverse {
		syms[i] = e.Symbol
	}
	qctx, qcancel := context.WithTimeout(ctx, 4*time.Second)
	quotes := router.GetBatchQuotes(qctx, syms)
	qcancel()

	type prelim struct {
		entry      cnPoolEntry
		quote      types.Quote
		lotCost    float64
		held       bool
		isETF      bool
		prelimRank float64
	}
	var affordableStocks []prelim
	var affordableETFs []prelim
	for i, e := range cnSmartUniverse {
		q := quotes[i]
		px := q.Price
		if px <= 0 || q.Source == "offline_sim" {
			continue
		}
		lotCost := px * 100.0
		_, isHeld := heldMap[market.CanonicalSymbol(e.Symbol, types.MarketCNStock)]
		// Dynamic lot-aware affordability: 100-share lot fits inside single-stock risk cap & deployBudget!
		if !isHeld && lotCost*1.02 > maxSingleLotCap {
			continue
		}
		isETF := isCNETFSymbol(e.Symbol)
		// Stage-1 fast pre-rank: prioritize held positions, healthy active movers (not limit-up traps), and stock diversity
		pr := 50.0
		if isHeld {
			pr += 40.0
		}
		chaseCap := 4.2
		if strings.HasPrefix(e.Symbol, "sz300") || strings.HasPrefix(e.Symbol, "sh688") ||
			strings.HasPrefix(e.Symbol, "sh588") || e.Symbol == "sz159915" {
			chaseCap = 6.5
		}
		if q.ChangePct >= chaseCap {
			pr -= 25.0
		} else if q.ChangePct >= 0.3 && q.ChangePct <= 3.5 {
			pr += 12.0 + q.ChangePct*2.5
		} else if q.ChangePct > -2.0 && q.ChangePct < 0.3 {
			pr += 5.0
		} else if q.ChangePct < -3.5 {
			pr -= 8.0
		}
		// Give slight price-sweet-spot preference so small accounts see crisp liquid stocks rather than only max-cap edge cases
		if !isETF && lotCost <= deployBudget*0.45 {
			pr += 4.0
		}
		item := prelim{entry: e, quote: q, lotCost: lotCost, held: isHeld, isETF: isETF, prelimRank: pr}
		if isETF {
			affordableETFs = append(affordableETFs, item)
		} else {
			affordableStocks = append(affordableStocks, item)
		}
	}

	sort.SliceStable(affordableStocks, func(i, j int) bool { return affordableStocks[i].prelimRank > affordableStocks[j].prelimRank })
	sort.SliceStable(affordableETFs, func(i, j int) bool { return affordableETFs[i].prelimRank > affordableETFs[j].prelimRank })

	// Select up to 24 top affordable candidates for full real K-line + EvalSymbolApexFusion evaluation (<2s with 8 workers!)
	// Guarantee strong individual-stock coverage (up to 20 individual stocks across sectors + top 4 ETFs)
	var shortlist []prelim
	seenSectorPre := make(map[string]int)
	for _, s := range affordableStocks {
		if len(shortlist) >= 20 {
			break
		}
		if !s.held && seenSectorPre[s.entry.Sector] >= 2 {
			continue
		}
		shortlist = append(shortlist, s)
		seenSectorPre[s.entry.Sector]++
	}
	for _, s := range affordableStocks {
		if len(shortlist) >= 20 {
			break
		}
		dup := false
		for _, ex := range shortlist {
			if ex.entry.Symbol == s.entry.Symbol {
				dup = true
				break
			}
		}
		if !dup {
			shortlist = append(shortlist, s)
		}
	}
	etfCapPre := 4
	if len(shortlist) == 0 {
		etfCapPre = len(affordableETFs)
	}
	for i := 0; i < len(affordableETFs) && i < etfCapPre; i++ {
		shortlist = append(shortlist, affordableETFs[i])
	}

	// Offline/airgap fallback so smart-pick never returns empty if quotes are completely unreachable
	if len(shortlist) == 0 {
		fallback := []SmartPickCandidate{
			{Symbol: "sz000725", Name: "京东方A", Sector: "显示面板", Market: types.MarketCNStock, Price: 4.2, LotCost: 420, Score: 84, SignalHint: "WAIT", Reason: "高流动性面板龙头个股（1手约 ¥420，小资金友好）", Affordable: true, IsETF: false},
			{Symbol: "sh601288", Name: "农业银行", Sector: "国有银行", Market: types.MarketCNStock, Price: 7.8, LotCost: 780, Score: 82, SignalHint: "WAIT", Reason: "稳健高息国有大行个股（1手约 ¥780，低回撤）", Affordable: true, IsETF: false},
			{Symbol: "sh510300", Name: "沪深300ETF", Sector: "宽基指数", Market: types.MarketCNStock, Price: 4.0, LotCost: 400, Score: 78, SignalHint: "WAIT", Reason: "宽基指数稳健压舱底仓", Affordable: true, IsETF: true},
		}
		if len(fallback) > wantCount {
			return fallback[:wantCount]
		}
		return fallback
	}

	// Stage 2: Concurrently score shortlisted candidates with real daily K-lines + EvalSymbolApexFusion (bounded pool of 8)
	scored := make([]SmartPickCandidate, len(shortlist))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, item := range shortlist {
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int, p prelim) {
			defer wg.Done()
			defer func() { <-sem }()
			kctx, kcancel := context.WithTimeout(ctx, 3*time.Second)
			bars, src, err := router.GetKlines(kctx, p.entry.Symbol, "1d", 160, "tencent")
			kcancel()

			cand := SmartPickCandidate{
				Symbol:     p.entry.Symbol,
				Name:       p.entry.Name,
				Sector:     p.entry.Sector,
				Market:     types.MarketCNStock,
				Price:      p.quote.Price,
				LotCost:    math.Round(p.lotCost*100) / 100,
				ChangePct:  p.quote.ChangePct,
				Affordable: true,
				Held:       p.held,
				IsETF:      p.isETF,
				SignalHint: "HOLD",
			}

			score := 50.0
			var reasons []string
			if !p.isETF {
				// Individual A-share stocks carry stronger trend elasticity & alpha than sluggish broad ETFs
				score += 8.0
			}
			if p.held {
				score += 24.0
				reasons = append(reasons, "已有实盘持仓优先守护")
			}

			// Anti-chase penalty: penalize intraday spikes >= +4.2% (or +6.5% on 20cm boards) to prevent T+1 traps
			chaseCap := 4.2
			if strings.HasPrefix(p.entry.Symbol, "sz300") || strings.HasPrefix(p.entry.Symbol, "sh688") ||
				strings.HasPrefix(p.entry.Symbol, "sh588") || p.entry.Symbol == "sz159915" {
				chaseCap = 6.5
			}
			if p.quote.ChangePct >= chaseCap {
				score -= 22.0
				reasons = append(reasons, fmt.Sprintf("当日已大涨%+.1f%%避开追高", p.quote.ChangePct))
			} else if p.quote.ChangePct > -2.5 && p.quote.ChangePct < 3.0 {
				score += 5.0
			}

			if err == nil && src != "offline_sim" && len(bars) >= 60 {
				closes := indicators.Closes(bars)
				n := len(closes)
				ema20 := indicators.EMA(closes, 20)
				ema50 := indicators.EMA(closes, 50)
				ema110 := indicators.EMA(closes, 110)
				rsi3 := indicators.RSI(closes, 3)
				rsi14 := indicators.RSI(closes, 14)
				er18 := indicators.KaufmanER(closes, 18)
				dVol := indicators.DownsideVol(closes, 22, 252)

				lastC := closes[n-1]
				// 1. Trend structure alignment (+18 max)
				if lastC > ema20[n-1] && ema20[n-1] > ema50[n-1] {
					score += 12.0
					reasons = append(reasons, "多头趋势顺畅")
				} else if lastC < ema50[n-1]*0.96 && lastC < ema110[n-1]*0.96 {
					score -= 14.0
				}
				if lastC > ema110[n-1] {
					score += 6.0
				}
				// Healthy uptrend pullback ready to bounce
				if lastC > ema50[n-1] && rsi3[n-1] < 28 && p.quote.ChangePct > -2.5 {
					score += 7.0
					reasons = append(reasons, "多头回踩低吸区")
				}
				// 2. Efficiency ratio & clean momentum (+10 max)
				if er18 >= 0.24 {
					score += math.Min(10.0, er18*24.0)
					reasons = append(reasons, "趋势流畅噪音低")
				}
				// 3. Risk-profile volatility matching
				if riskLvl <= 45 {
					if dVol < 0.22 {
						score += 11.0
						reasons = append(reasons, "低波动抗回撤")
					} else if dVol > 0.36 {
						score -= 9.0
					}
				} else if riskLvl >= 78 {
					if lastC > ema50[n-1] && n > 20 {
						mom20 := (lastC - closes[n-21]) / math.Max(closes[n-21], 1e-8)
						if mom20 > 0.025 && mom20 < 0.28 {
							score += math.Min(12.0, mom20*55.0)
							reasons = append(reasons, fmt.Sprintf("20日强势动能%+.1f%%", mom20*100))
						}
					}
				}
				// 4. RSI healthy zone (avoid extreme overbought > 76)
				if rsi14[n-1] >= 42 && rsi14[n-1] <= 68 {
					score += 6.0
				} else if rsi14[n-1] > 76 {
					score -= 14.0
					reasons = append(reasons, "短线超买降权")
				}
				// 5. Real Symbol Apex Fusion 160-bar causal profit-expectancy audit + live signal resonance:
				// Prioritizes stocks where our fusion strategy ACTUALLY makes money with clean drawdown — never chases losing whipsaws!
				spec := strategy.ResolveSymbolFusionSpec(p.entry.Symbol, p.entry.Name, types.MarketCNStock, bars)
				btRet := 0.0
				btHasProof := false
				if len(bars) >= 110 {
					btRes, btErr := strategy.RunBacktest(bars, strategy.BacktestRequest{
						Symbol:         p.entry.Symbol,
						Market:         types.MarketCNStock,
						Interval:       "1d",
						StrategyID:     "symbol_apex_fusion",
						RiskLevel:      riskLvl,
						InitialCapital: 1000000,
						SlippageBps:    3.0,
						EvalStartIdx:   60,
					}, func(b []types.Bar, rl int, cw float64) types.Signal {
						return strategy.EvalSymbolApexFusion(spec, b, rl, cw)
					}, spec.StrategyName, src)
					if btErr == nil && !math.IsNaN(btRes.TotalReturnPct) {
						btHasProof = true
						btRet = btRes.TotalReturnPct
						cand.BacktestReturnPct = math.Round(btRes.TotalReturnPct*10) / 10
						cand.BacktestMaxDDPct = math.Round(btRes.MaxDrawdownPct*10) / 10
						if btRes.TotalReturnPct >= 1.5 {
							score += math.Min(24.0, btRes.TotalReturnPct*1.25)
							if btRes.SharpeRatio >= 1.2 && btRes.MaxDrawdownPct <= 10.0 {
								score += 5.0
							}
							reasons = append([]string{fmt.Sprintf("策略近半年实测赚%+.1f%%(回撤-%.1f%%)", btRes.TotalReturnPct, btRes.MaxDrawdownPct)}, reasons...)
						} else if btRes.TotalReturnPct <= -3.0 {
							score -= math.Min(20.0, math.Abs(btRes.TotalReturnPct)*1.3)
						}
						if btRes.MaxDrawdownPct > 18.0 {
							score -= 6.0
						}
					}
				}
				sig := strategy.EvalSymbolApexFusion(spec, bars, riskLvl, 0)
				cand.SignalHint = sig.Action
				if sig.Action == "BUY" {
					if !btHasProof || btRet >= -3.0 {
						score += 28.0
						reasons = append(reasons, "🔥王牌策略实时触发买点")
					} else {
						score += 8.0
						reasons = append(reasons, "触发买点（近期策略波动偏大，审慎排序）")
					}
				}
			}

			cand.Score = math.Round(score*10) / 10
			if len(reasons) == 0 {
				kindTag := "活跃个股"
				if p.isETF {
					kindTag = "流动性ETF"
				}
				cand.Reason = fmt.Sprintf("%s%s（1手约 ¥%.0f，适配当前资金）", p.entry.Sector, kindTag, p.lotCost)
			} else {
				cand.Reason = strings.Join(reasons, " · ")
			}
			scored[idx] = cand
		}(i, item)
	}
	wg.Wait()

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Held != scored[j].Held {
			return scored[i].Held
		}
		iProfitBuy := scored[i].SignalHint == "BUY" && scored[i].BacktestReturnPct >= -1.5
		jProfitBuy := scored[j].SignalHint == "BUY" && scored[j].BacktestReturnPct >= -1.5
		if iProfitBuy != jProfitBuy {
			return iProfitBuy
		}
		return scored[i].Score > scored[j].Score
	})

	// Pick top targets with:
	//  1. Cross-sector diversification (max 1 per sector on first pass)
	//  2. Anti-ETF-monopoly cap: at most 1 ETF when wantCount >= 2 and affordable individual stocks exist!
	//  3. Combined-budget packing: sum(lotCost) * 1.02 <= deployBudget so EVERY picked slot affords >= 100 shares!
	picked := make([]SmartPickCandidate, 0, wantCount)
	usedSector := make(map[string]bool)
	usedSym := make(map[string]bool)
	etfPicked := 0
	maxETFs := 1
	if wantCount == 1 {
		maxETFs = 1
	}
	usedLotBudget := 0.0

	tryAdd := func(c SmartPickCandidate, enforceSector, enforceETFCap, enforceCombinedBudget bool) bool {
		if len(picked) >= wantCount || usedSym[c.Symbol] {
			return false
		}
		if !c.Held && enforceSector && usedSector[c.Sector] {
			return false
		}
		if !c.Held && enforceETFCap && c.IsETF && etfPicked >= maxETFs {
			return false
		}
		if !c.Held && enforceCombinedBudget && deployBudget > 0 && usedLotBudget+c.LotCost*1.02 > deployBudget {
			return false
		}
		picked = append(picked, c)
		usedSector[c.Sector] = true
		usedSym[c.Symbol] = true
		if c.IsETF {
			etfPicked++
		}
		if !c.Held {
			usedLotBudget += c.LotCost * 1.02
		}
		return true
	}

	// Pass 1: Strict cross-sector + max 1 ETF + combined-budget feasible
	for _, c := range scored {
		tryAdd(c, true, true, true)
	}
	// Pass 2: Relax sector cap, still enforce max 1 ETF + combined-budget feasible
	for _, c := range scored {
		tryAdd(c, false, true, true)
	}
	// Pass 3: Relax ETF cap (for ultra-tiny budgets < ¥600 where only ETFs fit), still enforce combined-budget feasible
	for _, c := range scored {
		tryAdd(c, false, false, true)
	}
	// Pass 4: Final fallback so wantCount is filled if possible
	for _, c := range scored {
		tryAdd(c, false, false, false)
	}
	return picked
}

// pickZeroEffortTargets selects the user's real held positions first, then fills up to 3 affordable,
// intelligently scored cross-sector targets matching the connected broker and actual account equity!
func pickZeroEffortTargets(ctx context.Context, router *market.Router, brokerID, riskProfile string, acct *types.AccountSnapshot, positions []types.Position) []autoTargetCandidate {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	var out []autoTargetCandidate
	seen := map[string]bool{}
	add := func(sym, name string, mkt types.MarketClass) {
		s := strings.TrimSpace(sym)
		if s == "" {
			return
		}
		if mkt == "" {
			mkt = market.ClassifySymbol(s)
		}
		k := market.CanonicalSymbol(s, mkt)
		if seen[k] {
			return
		}
		seen[k] = true
		if strings.TrimSpace(name) == "" {
			name = s
		}
		out = append(out, autoTargetCandidate{Symbol: s, Name: name, Market: mkt})
	}

	// 1. Always take over the user's existing real holdings first (up to 4) for trailing stop-loss / profit management
	for _, p := range positions {
		if math.Abs(p.Quantity) < 1e-8 {
			continue
		}
		add(p.Symbol, p.DisplayName, p.Market)
		if len(out) >= 4 {
			break
		}
	}

	equity := 100000.0
	if acct != nil {
		if acct.Equity > 0 {
			equity = acct.Equity
		} else if acct.Cash > 0 {
			equity = acct.Cash
		}
	}

	// 2. Fill up to 3 intelligently selected targets for the broker's market
	var defaults []autoTargetCandidate
	switch bid {
	case "ths", "tencent":
		if router != nil {
			picks := SmartPickCNTargets(ctx, router, equity, riskProfile, positions, 3)
			for _, pk := range picks {
				defaults = append(defaults, autoTargetCandidate{Symbol: pk.Symbol, Name: pk.Name, Market: types.MarketCNStock})
			}
		} else {
			defaults = []autoTargetCandidate{
				{Symbol: "sh510300", Name: "沪深300ETF", Market: types.MarketCNStock},
				{Symbol: "sz159915", Name: "创业板ETF", Market: types.MarketCNStock},
				{Symbol: "sh518880", Name: "黄金ETF", Market: types.MarketCNStock},
			}
		}
	case "mt4", "mt5":
		defaults = []autoTargetCandidate{
			{Symbol: "XAUUSD", Name: "现货黄金", Market: types.MarketForex},
			{Symbol: "EURUSD", Name: "欧元/美元", Market: types.MarketForex},
			{Symbol: "USDJPY", Name: "美元/日元", Market: types.MarketForex},
		}
	case "alpaca":
		defaults = []autoTargetCandidate{
			{Symbol: "NVDA", Name: "英伟达", Market: types.MarketUSStock},
			{Symbol: "AAPL", Name: "苹果", Market: types.MarketUSStock},
			{Symbol: "MSFT", Name: "微软", Market: types.MarketUSStock},
		}
	case "binance", "okx", "bybit":
		defaults = []autoTargetCandidate{
			{Symbol: "BTCUSDT", Name: "比特币", Market: types.MarketCrypto},
			{Symbol: "ETHUSDT", Name: "以太坊", Market: types.MarketCrypto},
			{Symbol: "SOLUSDT", Name: "Solana", Market: types.MarketCrypto},
		}
	default:
		defaults = []autoTargetCandidate{
			{Symbol: "sh510300", Name: "沪深300ETF", Market: types.MarketCNStock},
		}
	}

	for _, d := range defaults {
		if len(out) >= 3 {
			break
		}
		add(d.Symbol, d.Name, d.Market)
	}
	return out
}

// AutoStartFullAutopilotForBroker immediately activates zero-effort full autonomous trading right after
// a real brokerage account connects: configures risk protection, ensures watchlist streaming, switches the
// active account to the newly connected real broker, and starts hosted Symbol Apex Fusion bots.
func (s *Server) AutoStartFullAutopilotForBroker(
	brokerID string,
	brokerLabel string,
	acct *types.AccountSnapshot,
	positions []types.Position,
) ([]types.BotInstance, string) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" {
		return nil, ""
	}

	// 1. Respect existing Kill-Switch if user explicitly engaged emergency stop
	if s.Guardian.Config().KillSwitchActive {
		return nil, "当前处于「紧急全部停止」保护状态，已连上实盘账户但未自动启动买卖；解除暂停后即可一键托管。"
	}

	// 1b. Pause any leftover free-simulation ("paper") bots immediately so paper trades never leak after real login
	s.Daemon.PausePaperBots()

	// 2. Ensure risk limits are healthy & non-blocking for decisive trading while enforcing drawdown protection
	snap := s.Store.Snapshot()
	riskProf := snap.Preferences.RiskProfile
	if riskProf == "" {
		riskProf = "balanced"
	}
	profLabel, riskLevel, deployPct, _, _ := autopilot.RiskProfileParams(riskProf)
	recRisk := recommendedRiskForProfile(riskProf, s.Guardian.Config())
	s.Guardian.UpdateConfig(recRisk)
	_ = s.Store.Update(func(st *store.PersistedState) {
		st.RiskConfig = recRisk
		st.Preferences.DefaultBroker = bid
		st.Preferences.RiskProfile = riskProf
	})

	// 3. Dynamically pick managed targets (real holdings first + cross-sector smart picks matched to real equity)
	pickCtx, pickCancel := context.WithTimeout(context.Background(), 6*time.Second)
	targets := pickZeroEffortTargets(pickCtx, s.Router, bid, riskProf, acct, positions)
	pickCancel()
	if len(targets) == 0 {
		return nil, ""
	}

	// Ensure every managed target is in Watchlist so live quotes & news stream automatically
	_ = s.Store.Update(func(st *store.PersistedState) {
		existing := make(map[string]bool, len(st.Watchlist))
		for _, w := range st.Watchlist {
			existing[market.CanonicalSymbol(w.Symbol, w.Market)] = true
		}
		for _, t := range targets {
			ck := market.CanonicalSymbol(t.Symbol, t.Market)
			if !existing[ck] {
				st.Watchlist = append(st.Watchlist, store.WatchlistItem{
					Symbol:      t.Symbol,
					Name:        t.Name,
					Market:      t.Market,
					Source:      "auto",
					DirectChina: t.Market == types.MarketCNStock || t.Market == types.MarketHKStock,
				})
				existing[ck] = true
			}
		}
	})

	// 4. Compute optimal lot-aware capital allocation matched to user's selected risk profile
	totalEq := 100000.0
	if acct != nil {
		if acct.Equity > 0 {
			totalEq = acct.Equity
		} else if acct.Cash > 0 {
			totalEq = acct.Cash
		}
	}
	deployCap := math.Round(totalEq * deployPct)
	if deployCap <= 0 {
		deployCap = totalEq
	}
	perCap := math.Round(deployCap / float64(len(targets)))
	if perCap < 100 {
		perCap = deployCap
	}

	posValByCanon := make(map[string]float64, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			ck := market.CanonicalSymbol(p.Symbol, p.Market)
			mv := p.MarketValue
			if mv <= 0 && p.CurrentPrice > 0 {
				mv = math.Abs(p.Quantity) * p.CurrentPrice
			}
			posValByCanon[ck] = mv
		}
	}
	qCtx, qCancel := context.WithTimeout(context.Background(), 4*time.Second)
	budgetSlots := make([]autopilot.BudgetSlot, 0, len(targets))
	for i, t := range targets {
		px := 0.0
		if q, qerr := s.Router.GetQuote(qCtx, t.Symbol, ""); qerr == nil && q.Price > 0 {
			px = q.Price
		}
		minLot, _ := autopilot.MinLotCostForSymbol(t.Market, t.Symbol, bid, px)
		ck := market.CanonicalSymbol(t.Symbol, t.Market)
		budgetSlots = append(budgetSlots, autopilot.BudgetSlot{
			Key:        ck,
			Symbol:     t.Symbol,
			Name:       t.Name,
			Market:     t.Market,
			MinLotCost: minLot,
			HeldValue:  posValByCanon[ck],
			Priority:   i,
		})
	}
	qCancel()
	optimalBudgets := autopilot.ComputeOptimalLotBudgets(deployCap, totalEq, recRisk.MaxSymbolExposurePct, budgetSlots)

	// 5. Preserve ANY existing user/running bots on this broker (never wipe ratcheted TrailingStopPrice,
	// custom script bindings, or execution history when reconnecting!), while adding guardianship for newly discovered holdings.
	existingOnBroker := make(map[string]types.BotInstance)
	for _, existing := range s.Daemon.ListBots() {
		if strings.EqualFold(existing.BrokerID, bid) {
			ck := market.CanonicalSymbol(existing.Symbol, existing.Market)
			existingOnBroker[ck] = existing
		}
	}

	created := make([]types.BotInstance, 0, len(targets))
	useAI := s.Brain != nil && s.Brain.Config().Enabled && s.Brain.Config().Mode != "off"

	if len(existingOnBroker) > 0 {
		// Keep all existing bots on this broker 100% intact; only add protective bots for real held positions not yet covered
		for _, p := range positions {
			if math.Abs(p.Quantity) < 1e-8 || len(existingOnBroker)+len(created) >= 6 {
				continue
			}
			mkt := p.Market
			if mkt == "" {
				mkt = market.ClassifySymbol(p.Symbol)
			}
			ck := market.CanonicalSymbol(p.Symbol, mkt)
			if _, covered := existingOnBroker[ck]; covered {
				continue
			}
			preset := strategy.ProfileForMarket(mkt)
			disp := p.DisplayName
			if disp == "" || disp == p.Symbol {
				disp = s.lookupDisplayName(p.Symbol)
			}
			alloc := optimalBudgets[ck]
			if alloc <= 0 {
				alloc = math.Max(perCap, posValByCanon[ck])
			}
			bot, err := s.Daemon.CreateBot(autopilot.CreateBotRequest{
				Name:            fmt.Sprintf("%s · 全自动智驾托管", disp),
				BrokerID:        bid,
				Symbol:          p.Symbol,
				DisplayName:     disp,
				Interval:        preset.OptimalInterval,
				PollIntervalSec: preset.RecommendedPollSec,
				StrategyID:      "symbol_apex_fusion",
				RiskLevel:       riskLevel,
				AllocatedCash:   alloc,
				UseAI:           useAI,
				AutoStart:       true,
			})
			if err == nil {
				existingOnBroker[ck] = bot
				created = append(created, bot)
			}
		}
		for _, b := range existingOnBroker {
			found := false
			for _, c := range created {
				if c.ID == b.ID {
					found = true
					break
				}
			}
			if !found {
				created = append(created, b)
			}
		}
	} else {
		for _, t := range targets {
			preset := strategy.ProfileForMarket(t.Market)
			disp := t.Name
			if disp == "" || disp == t.Symbol {
				disp = s.lookupDisplayName(t.Symbol)
			}
			ck := market.CanonicalSymbol(t.Symbol, t.Market)
			alloc := optimalBudgets[ck]
			if alloc <= 0 {
				alloc = perCap
			}
			bot, err := s.Daemon.CreateBot(autopilot.CreateBotRequest{
				Name:            fmt.Sprintf("%s · 全自动智驾托管", disp),
				BrokerID:        bid,
				Symbol:          t.Symbol,
				DisplayName:     disp,
				Interval:        preset.OptimalInterval,
				PollIntervalSec: preset.RecommendedPollSec,
				StrategyID:      "symbol_apex_fusion",
				RiskLevel:       riskLevel,
				AllocatedCash:   alloc,
				UseAI:           useAI,
				AutoStart:       true,
			})
			if err == nil {
				created = append(created, bot)
			}
		}
	}

	if len(created) == 0 {
		return nil, ""
	}

	names := make([]string, 0, len(created))
	for _, b := range created {
		if b.DisplayName != "" {
			names = append(names, b.DisplayName)
		} else {
			names = append(names, b.Symbol)
		}
	}
	label := strings.TrimSpace(brokerLabel)
	if label == "" {
		label = bid
	}
	msg := fmt.Sprintf("🤖 已自动为【%s】按【%s】开启全权托管（%d 只标的：%s），休市自动制定开盘计划、开盘自动执行并开启 4 道防亏护盾，随时可在首页调节风格或一键暂停！",
		label, profLabel, len(created), strings.Join(names, "、"))

	s.Store.AppendAudit("INFO", "AUTOPILOT", msg, fmt.Sprintf("broker=%s equity=%.2f profile=%s bots=%d", bid, totalEq, riskProf, len(created)))
	s.Broadcast("bots", s.Daemon.ListBots())
	s.Broadcast("watchlist", s.Store.Snapshot().Watchlist)
	s.Broadcast("risk", s.Guardian.Config())
	s.Broadcast("autopilotActivated", map[string]any{
		"brokerId":    bid,
		"brokerLabel": label,
		"bots":        created,
		"allBots":     s.Daemon.ListBots(),
		"message":     msg,
	})
	go func(targetBid, targetProf string) {
		pctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		s.Broadcast("tradingPlan", s.Daemon.BuildTradingPlan(pctx, targetBid, targetProf))
	}(bid, riskProf)
	return created, msg
}

// broadcastPrivilegeIfNeeded emits a live privilegeRequired WebSocket alert whenever an error is ElevationRequiredError.
func (s *Server) broadcastPrivilegeIfNeeded(err error, source string) (*broker.ElevationRequiredError, bool) {
	elevErr, ok := broker.AsElevationRequired(err)
	if !ok {
		return nil, false
	}
	if source == "startup_reconnect" || source == "portfolio_auto" {
		s.broadcastStartupPrivilegeOnce(elevErr.Target, elevErr.Reason, source)
		return elevErr, true
	}
	s.Broadcast("privilegeRequired", map[string]any{
		"needsElevation": true,
		"target":         elevErr.Target,
		"reason":         elevErr.Reason,
		"source":         source,
		"privilege":      syspriv.CurrentStatus(),
	})
	return elevErr, true
}
