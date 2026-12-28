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
	Symbol     string            `json:"symbol"`
	Name       string            `json:"name"`
	Sector     string            `json:"sector"`
	Market     types.MarketClass `json:"market"`
	Price      float64           `json:"price"`
	LotCost    float64           `json:"lotCost"`
	ChangePct  float64           `json:"changePct"`
	Score      float64           `json:"score"`
	SignalHint string            `json:"signalHint"`
	Reason     string            `json:"reason"`
	Affordable bool              `json:"affordable"`
	Held       bool              `json:"held"`
}

type cnPoolEntry struct {
	Symbol string
	Name   string
	Sector string
}

// cnSmartUniverse spans 18 high-liquidity cross-sector Mainland China stocks & ETFs across Main Board,
// ChiNext, STAR Market, and broad/thematic ETFs (from ¥1/share ETFs up to ¥1500/share giants) so the
// smart selector picks purely by real-time multi-factor score + account affordability — NEVER hardcoded "蓝筹/龙头" buckets!
var cnSmartUniverse = []cnPoolEntry{
	{Symbol: "sh510300", Name: "沪深300ETF", Sector: "宽基指数"},
	{Symbol: "sz159915", Name: "创业板ETF", Sector: "成长宽基"},
	{Symbol: "sh588000", Name: "科创50ETF", Sector: "科创芯片"},
	{Symbol: "sh510500", Name: "中证500ETF", Sector: "中盘成长"},
	{Symbol: "sh518880", Name: "黄金ETF", Sector: "黄金避险"},
	{Symbol: "sh512480", Name: "半导体ETF", Sector: "半导体科技"},
	{Symbol: "sh512880", Name: "证券ETF", Sector: "非银金融"},
	{Symbol: "sz300750", Name: "宁德时代", Sector: "新能源电池"},
	{Symbol: "sz002594", Name: "比亚迪", Sector: "智能汽车"},
	{Symbol: "sh600036", Name: "招商银行", Sector: "优质银行"},
	{Symbol: "sh601318", Name: "中国平安", Sector: "保险金融"},
	{Symbol: "sh601899", Name: "紫金矿业", Sector: "黄金有色"},
	{Symbol: "sz000333", Name: "美的集团", Sector: "高端制造"},
	{Symbol: "sh600900", Name: "长江电力", Sector: "公用红利"},
	{Symbol: "sh600276", Name: "恒瑞医药", Sector: "创新医药"},
	{Symbol: "sh601088", Name: "中国神华", Sector: "高息能源"},
	{Symbol: "sz002475", Name: "立讯精密", Sector: "AI消费电子"},
	{Symbol: "sh600519", Name: "贵州茅台", Sector: "核心消费"},
}

// SmartPickCNTargets dynamically scans the cross-sector A-share liquid universe using real quotes + K-lines,
// filters strictly by real account affordability (100-share lot <= per-slot budget), avoids overheated chase-highs,
// ranks by real trend/momentum/low-drawdown/strategy-signal score, and enforces cross-sector diversification!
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
	perSlotBudget := deployBudget / float64(wantCount)
	if perSlotBudget < 500 {
		perSlotBudget = deployBudget
	}

	heldMap := make(map[string]types.Position)
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 && (p.Market == types.MarketCNStock || market.ClassifySymbol(p.Symbol) == types.MarketCNStock) {
			heldMap[market.CanonicalSymbol(p.Symbol, types.MarketCNStock)] = p
		}
	}

	// Build batch quote request across the entire 18-symbol cross-sector pool in one single zero-VPN RTT
	syms := make([]string, len(cnSmartUniverse))
	for i, e := range cnSmartUniverse {
		syms[i] = e.Symbol
	}
	qctx, qcancel := context.WithTimeout(ctx, 4*time.Second)
	quotes := router.GetBatchQuotes(qctx, syms)
	qcancel()

	type prelim struct {
		entry   cnPoolEntry
		quote   types.Quote
		lotCost float64
		held    bool
	}
	var affordable []prelim
	for i, e := range cnSmartUniverse {
		q := quotes[i]
		px := q.Price
		if px <= 0 || q.Source == "offline_sim" {
			// Skip unavailable/simulated quotes when online data exists
			continue
		}
		lotCost := px * 100.0
		_, isHeld := heldMap[market.CanonicalSymbol(e.Symbol, types.MarketCNStock)]
		// Strict affordability: at least 1 lot (100 shares) must fit inside per-slot budget (with 2% fee/limit headroom)
		if !isHeld && lotCost*1.02 > perSlotBudget {
			continue
		}
		affordable = append(affordable, prelim{entry: e, quote: q, lotCost: lotCost, held: isHeld})
	}

	// Offline/airgap fallback so smart-pick never returns empty if quotes are completely unreachable
	if len(affordable) == 0 {
		fallback := []SmartPickCandidate{
			{Symbol: "sh510300", Name: "沪深300ETF", Sector: "宽基指数", Market: types.MarketCNStock, Price: 4.0, LotCost: 400, Score: 82, SignalHint: "WAIT", Reason: "跨板块流动性优选（低门槛全资金段适配）", Affordable: true},
			{Symbol: "sz159915", Name: "创业板ETF", Sector: "成长宽基", Market: types.MarketCNStock, Price: 2.2, LotCost: 220, Score: 80, SignalHint: "WAIT", Reason: "成长弹性指数（20cm 波动趋势捕捉）", Affordable: true},
			{Symbol: "sh518880", Name: "黄金ETF", Sector: "黄金避险", Market: types.MarketCNStock, Price: 6.0, LotCost: 600, Score: 78, SignalHint: "WAIT", Reason: "宏观避险低回撤对冲资产", Affordable: true},
		}
		if len(fallback) > wantCount {
			return fallback[:wantCount]
		}
		return fallback
	}

	// Concurrently score every affordable candidate with real daily K-lines (bounded pool of 6, <2.5s total!)
	scored := make([]SmartPickCandidate, len(affordable))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, item := range affordable {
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
				SignalHint: "HOLD",
			}

			score := 50.0
			var reasons []string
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
			} else if p.quote.ChangePct > -2.5 && p.quote.ChangePct < 2.8 {
				score += 5.0
			}

			if err == nil && src != "offline_sim" && len(bars) >= 60 {
				closes := indicators.Closes(bars)
				n := len(closes)
				ema20 := indicators.EMA(closes, 20)
				ema50 := indicators.EMA(closes, 50)
				ema110 := indicators.EMA(closes, 110)
				rsi14 := indicators.RSI(closes, 14)
				er18 := indicators.KaufmanER(closes, 18)
				dVol := indicators.DownsideVol(closes, 22, 252)

				lastC := closes[n-1]
				// 1. Trend structure alignment (+18 max)
				if lastC > ema20[n-1] && ema20[n-1] > ema50[n-1] {
					score += 12.0
					reasons = append(reasons, "多头趋势顺畅")
				} else if lastC < ema50[n-1]*0.96 && lastC < ema110[n-1]*0.96 {
					score -= 12.0
				}
				if lastC > ema110[n-1] {
					score += 6.0
				}
				// 2. Efficiency ratio & clean momentum (+10 max)
				if er18 >= 0.25 {
					score += math.Min(10.0, er18*24.0)
					reasons = append(reasons, "趋势流畅噪音低")
				}
				// 3. Risk-profile volatility matching
				if riskLvl <= 45 {
					// Conservative strongly prefers low downside volatility & clean trend
					if dVol < 0.22 {
						score += 11.0
						reasons = append(reasons, "低波动抗回撤")
					} else if dVol > 0.36 {
						score -= 9.0
					}
				} else if riskLvl >= 78 {
					// Aggressive rewards high-beta momentum inside uptrends
					if lastC > ema50[n-1] && n > 20 {
						mom20 := (lastC - closes[n-21]) / math.Max(closes[n-21], 1e-8)
						if mom20 > 0.03 && mom20 < 0.28 {
							score += math.Min(12.0, mom20*55.0)
							reasons = append(reasons, fmt.Sprintf("20日强势动能%+.1f%%", mom20*100))
						}
					}
				}
				// 4. RSI healthy zone (avoid extreme overbought > 76)
				if rsi14[n-1] >= 42 && rsi14[n-1] <= 66 {
					score += 6.0
				} else if rsi14[n-1] > 76 {
					score -= 14.0
					reasons = append(reasons, "短线超买降权")
				}
				// 5. Real Symbol Apex Fusion live signal resonance (+16 for BUY!)
				spec := strategy.ResolveSymbolFusionSpec(p.entry.Symbol, p.entry.Name, types.MarketCNStock, bars)
				sig := strategy.EvalSymbolApexFusion(spec, bars, riskLvl, 0)
				cand.SignalHint = sig.Action
				if sig.Action == "BUY" {
					score += 16.0
					reasons = append(reasons, "王牌策略已触发买点共振")
				}
			}

			cand.Score = math.Round(score*10) / 10
			if len(reasons) == 0 {
				cand.Reason = fmt.Sprintf("%s核心高流动性标的（1手约 ¥%.0f，适配当前资金）", p.entry.Sector, p.lotCost)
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
		return scored[i].Score > scored[j].Score
	})

	// Pick top targets with cross-sector diversification (max 1 per sector on first pass)
	picked := make([]SmartPickCandidate, 0, wantCount)
	usedSector := make(map[string]bool)
	usedSym := make(map[string]bool)
	for _, c := range scored {
		if len(picked) >= wantCount {
			break
		}
		if !c.Held && usedSector[c.Sector] {
			continue
		}
		picked = append(picked, c)
		usedSector[c.Sector] = true
		usedSym[c.Symbol] = true
	}
	for _, c := range scored {
		if len(picked) >= wantCount {
			break
		}
		if usedSym[c.Symbol] {
			continue
		}
		picked = append(picked, c)
		usedSym[c.Symbol] = true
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
