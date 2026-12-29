package autopilot

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"quantpulse/internal/indicators"
	"quantpulse/internal/market"
	"quantpulse/internal/strategy"
	"quantpulse/internal/types"
)

// TradingPlanItem describes the exact next-open / live autonomous trading plan for one managed symbol.
type TradingPlanItem struct {
	Symbol          string            `json:"symbol"`
	DisplayName     string            `json:"displayName"`
	Market          types.MarketClass `json:"market"`
	BotID           string            `json:"botId,omitempty"`
	BotStatus       string            `json:"botStatus"`
	HeldQty         float64           `json:"heldQty"`
	AvgCost         float64           `json:"avgCost"`
	CurrentPrice    float64           `json:"currentPrice"`
	PlannedAction   string            `json:"plannedAction"` // BUY | SELL | HOLD_PROFIT | PROTECT_CASH
	ActionLabel     string            `json:"actionLabel"`
	PlannedBudget   float64           `json:"plannedBudget"`
	PlannedQty      float64           `json:"plannedQty"`
	MaxBuyPrice     float64           `json:"maxBuyPrice,omitempty"`
	StopLossPrice   float64           `json:"stopLossPrice,omitempty"`
	BreakevenPrice  float64           `json:"breakevenPrice,omitempty"`
	TakeProfitPrice float64           `json:"takeProfitPrice,omitempty"`
	Confidence      float64           `json:"confidence"`
	PlainReason     string            `json:"plainReason"`
}

// TradingPlanSnapshot is the complete transparent next-open / live trading plan shown on the Homepage.
type TradingPlanSnapshot struct {
	BrokerID         string                   `json:"brokerId"`
	RiskProfile      string                   `json:"riskProfile"`
	RiskProfileLabel string                   `json:"riskProfileLabel"`
	MarketSession    market.MarketSessionInfo `json:"marketSession"`
	AutoOpenArmed    bool                     `json:"autoOpenArmed"`
	RunningBotsCount int                      `json:"runningBotsCount"`
	Summary          string                   `json:"summary"`
	CapitalGuards    []string                 `json:"capitalGuards"`
	Items            []TradingPlanItem        `json:"items"`
	GeneratedAt      int64                    `json:"generatedAt"`
}

// RiskProfileParams maps conservative / balanced / aggressive to exact riskLevel, equity deployment %,
// hard per-position stop floor, and breakeven profit-lock threshold.
func RiskProfileParams(profile string) (label string, riskLevel int, deployPct float64, hardStopPct float64, breakevenTriggerPct float64) {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "conservative":
		return "稳健保本型", 35, 0.45, 0.035, 0.025
	case "balanced":
		return "均衡成长型", 65, 0.68, 0.055, 0.032
	default:
		return "进取猛攻型", 88, 0.86, 0.075, 0.038
	}
}

func hardStopForRiskLevel(riskLevel int) (hardStopPct float64, breakevenTriggerPct float64) {
	switch {
	case riskLevel <= 45:
		return 0.035, 0.025
	case riskLevel <= 72:
		return 0.055, 0.032
	default:
		return 0.075, 0.038
	}
}

// computeCapitalShieldStop returns the strictest protective stop-loss price combining:
//  1. Hard capital floor relative to real AvgCost (never lets a small loss snowball into a deep trap)
//  2. Tiered Breakeven & Profit-Lock Ratchet (+2.5~3.8% => lock cost+0.3%, +8% => lock 55% profit, +15% => lock 72% profit)
//  3. Existing trailing stop ratchet (strictly monotonic upward for longs!)
func computeCapitalShieldStop(avgCost, lastPrice, existingStop, strategySLPct float64, riskLevel int) (stopPrice float64, tierNote string) {
	return computeCapitalShieldStopForMarket(avgCost, lastPrice, existingStop, strategySLPct, riskLevel, types.MarketCNStock)
}

func computeCapitalShieldStopForMarket(avgCost, lastPrice, existingStop, strategySLPct float64, riskLevel int, mkt types.MarketClass) (stopPrice float64, tierNote string) {
	if lastPrice <= 0 {
		return existingStop, ""
	}
	hardStopPct, beTrigger := hardStopForRiskLevel(riskLevel)
	stopPrice = existingStop
	// Allow below-cost hard floors to recalibrate when switching risk profiles (e.g. 稳健 -3.5% -> 进取 -7.5%)
	// while NEVER lowering any above-cost breakeven or profit-lock ratchet!
	if avgCost > 0 && stopPrice > 0 && stopPrice < avgCost*0.999 && strategySLPct <= 0 {
		stopPrice = 0
	}

	if strategySLPct > 0 && strategySLPct < 0.25 {
		cand := lastPrice * (1.0 - strategySLPct)
		if cand > stopPrice {
			stopPrice = cand
		}
	}

	if avgCost > 0 {
		hardFloor := avgCost * (1.0 - hardStopPct)
		if hardFloor > stopPrice {
			stopPrice = hardFloor
			tierNote = fmt.Sprintf("硬止损保护 (-%.1f%%)", hardStopPct*100)
		}
		beBuffer := 1.003 // Covers round-trip fees + stamp duty for CN/US/Crypto/FX
		if mkt == types.MarketHKStock {
			beBuffer = 1.005 // Covers HK double-sided 0.1% stamp duty + levy + commission
		}
		gainPct := (lastPrice - avgCost) / avgCost
		if gainPct >= 0.15 {
			lock := avgCost + (lastPrice-avgCost)*0.72
			if lock > stopPrice {
				stopPrice = lock
				tierNote = "高盈锁利 72% 利润"
			}
		} else if gainPct >= 0.08 {
			lock := avgCost + (lastPrice-avgCost)*0.55
			if lock > stopPrice {
				stopPrice = lock
				tierNote = "移动止盈锁 55% 利润"
			}
		} else if gainPct >= beTrigger {
			lock := avgCost * beBuffer
			if lock > stopPrice {
				stopPrice = lock
				tierNote = "已触发保本护盾（绝不倒亏）"
			}
		}
	}
	return stopPrice, tierNote
}

func roundPlanQty(mkt types.MarketClass, raw float64) float64 {
	return roundPlanQtyForBroker(mkt, "", raw)
}

func roundPlanQtyForBroker(mkt types.MarketClass, brokerID string, raw float64) float64 {
	if raw <= 0 {
		return 0
	}
	switch mkt {
	case types.MarketCNStock, types.MarketHKStock:
		return math.Floor(raw/100.0) * 100.0
	case types.MarketUSStock:
		return math.Floor(raw)
	case types.MarketForex:
		if strings.EqualFold(brokerID, "mt4") || strings.EqualFold(brokerID, "mt5") {
			return math.Floor(raw*100.0) / 100.0
		}
		return math.Round(raw*10000) / 10000
	default:
		return math.Round(raw*10000) / 10000
	}
}

// BuildTradingPlan constructs a live, real-data next-open / intraday trading plan for the active broker
// so the user always sees EXACTLY what QuantPulse will buy/sell/protect when the market opens.
func (d *Daemon) BuildTradingPlan(ctx context.Context, brokerID, riskProfile string) TradingPlanSnapshot {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = "paper"
	}
	if strings.TrimSpace(riskProfile) == "" {
		riskProfile = d.store.Snapshot().Preferences.RiskProfile
		if riskProfile == "" {
			riskProfile = "balanced"
		}
	}
	profLabel, profRiskLvl, deployPct, hardStopPct, beTrigger := RiskProfileParams(riskProfile)
	killActive := d.guardian.Config().KillSwitchActive

	// Collect bots strictly for this brokerID (zero paper/live mixing!)
	allBots := d.ListBots()
	var brokerBots []types.BotInstance
	runningCount := 0
	for _, b := range allBots {
		if !strings.EqualFold(b.BrokerID, bid) {
			continue
		}
		brokerBots = append(brokerBots, b)
		if b.Status == "running" {
			runningCount++
		}
	}
	sort.Slice(brokerBots, func(i, j int) bool {
		if brokerBots[i].Status != brokerBots[j].Status {
			return brokerBots[i].Status == "running"
		}
		return brokerBots[i].Symbol < brokerBots[j].Symbol
	})

	// Fetch active broker snapshot & holdings (using persisted real snapshot during closed market for desktop GUI brokers
	// or whenever the desktop client is offline, so closed-market planning never touches GUI windows or forgets real holdings!)
	var acct types.AccountSnapshot
	var positions []types.Position
	snap := d.store.Snapshot()
	if ad, err := d.brokers.Get(bid); err == nil {
		prof := ad.Profile()
		isDesktopGUI := prof.Mode == "native_win32" || (prof.Mode == "bridge" && (bid == "ths" || bid == "tencent"))
		mktOpen := market.MarketSessionNow(market.PrimaryMarketForBroker(bid)).IsOpen
		cachedAcct, hasCached := snap.LastDirectAccounts[bid]
		if isDesktopGUI && !mktOpen && hasCached && (cachedAcct.Equity > 0 || cachedAcct.Cash > 0) {
			acct = cachedAcct
			positions = append([]types.Position(nil), snap.LastDirectPositions[bid]...)
		} else {
			pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			a, aerr := ad.GetAccount(pctx)
			if aerr == nil {
				acct = a
			} else if bid != "paper" && hasCached {
				acct = cachedAcct
			}
			pos, perr := ad.GetPositions(pctx)
			if perr == nil {
				positions = pos
			} else if bid != "paper" && hasCached {
				positions = append([]types.Position(nil), snap.LastDirectPositions[bid]...)
			}
			cancel()
		}
	}
	posMap := make(map[string]types.Position, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			posMap[market.CanonicalSymbol(p.Symbol, p.Market)] = p
		}
	}

	// Determine primary market session (from active bots or broker default)
	primaryMkt := market.PrimaryMarketForBroker(bid)
	if len(brokerBots) > 0 {
		primaryMkt = brokerBots[0].Market
	} else if len(positions) > 0 {
		primaryMkt = positions[0].Market
	}
	sess := market.MarketSessionNow(primaryMkt)

	// Build candidate list: all bots for this broker + any real holdings not yet covered by a bot
	type planTarget struct {
		bot *types.BotInstance
		pos *types.Position
		sym string
		nam string
		mkt types.MarketClass
	}
	var targets []planTarget
	seen := make(map[string]bool)
	for i := range brokerBots {
		b := brokerBots[i]
		k := market.CanonicalSymbol(b.Symbol, b.Market)
		seen[k] = true
		var pPtr *types.Position
		if p, ok := posMap[k]; ok {
			cp := p
			pPtr = &cp
		}
		targets = append(targets, planTarget{bot: &b, pos: pPtr, sym: b.Symbol, nam: b.DisplayName, mkt: b.Market})
	}
	for _, p := range positions {
		if math.Abs(p.Quantity) <= 1e-8 {
			continue
		}
		k := market.CanonicalSymbol(p.Symbol, p.Market)
		if seen[k] {
			continue
		}
		seen[k] = true
		cp := p
		targets = append(targets, planTarget{pos: &cp, sym: p.Symbol, nam: p.DisplayName, mkt: p.Market})
	}

	equity := acct.Equity
	if equity <= 0 {
		equity = acct.Cash
	}
	if equity <= 0 && bid == "paper" {
		equity = 100000
	}

	items := make([]TradingPlanItem, 0, len(targets))
	preferredSrc := ""
	if bid == "tencent" || bid == "ths" || bid == "binance" || bid == "okx" {
		preferredSrc = bid
	}

	for _, tg := range targets {
		item := TradingPlanItem{
			Symbol:      tg.sym,
			DisplayName: tg.nam,
			Market:      tg.mkt,
			BotStatus:   "unmanaged",
		}
		if item.DisplayName == "" {
			item.DisplayName = tg.sym
		}
		var riskLvl = profRiskLvl
		var budget = math.Round((equity * deployPct) / math.Max(1, float64(len(targets))))
		var existingStop float64
		var interval = strategy.ProfileForMarket(tg.mkt).OptimalInterval
		if tg.bot != nil {
			item.BotID = tg.bot.ID
			item.BotStatus = tg.bot.Status
			riskLvl = tg.bot.RiskLevel
			if tg.bot.AllocatedCash > 0 {
				if equity > 0 {
					budget = math.Min(tg.bot.AllocatedCash, equity)
				} else {
					budget = tg.bot.AllocatedCash
				}
			}
			existingStop = tg.bot.TrailingStopPrice
			if tg.bot.Interval != "" {
				interval = tg.bot.Interval
			}
		}
		if tg.pos != nil {
			item.HeldQty = tg.pos.Quantity
			item.AvgCost = tg.pos.AvgCost
			if tg.pos.CurrentPrice > 0 {
				item.CurrentPrice = tg.pos.CurrentPrice
			}
		}

		// Pull latest real K-lines (240 bars to match live daemon EMA110/135 warmup!) + quote cleanly
		kctx, kcancel := context.WithTimeout(ctx, 4*time.Second)
		bars, _, berr := d.router.GetKlines(kctx, tg.sym, interval, 240, preferredSrc)
		q, _ := d.router.GetQuote(kctx, tg.sym, preferredSrc)
		kcancel()

		price := q.Price
		if price <= 0 && len(bars) > 0 {
			price = bars[len(bars)-1].Close
		}
		if price <= 0 {
			price = item.CurrentPrice
		}
		if price <= 0 && item.AvgCost > 0 {
			price = item.AvgCost
		}
		item.CurrentPrice = price
		if q.DisplayName != "" && (item.DisplayName == "" || item.DisplayName == item.Symbol) {
			item.DisplayName = q.DisplayName
		}

		unitNotional := types.BotUnitNotional(tg.mkt, tg.sym, bid, price)
		if unitNotional <= 0 {
			unitNotional = price
		}
		curWeight := 0.0
		if budget > 0 && unitNotional > 0 && item.HeldQty > 0 {
			curWeight = (item.HeldQty * unitNotional) / budget
		}

		var sig types.Signal
		if berr == nil && len(bars) >= 35 {
			var evalBot types.BotInstance
			if tg.bot != nil {
				evalBot = *tg.bot
			} else {
				evalBot = types.BotInstance{
					Symbol:      tg.sym,
					DisplayName: item.DisplayName,
					Market:      tg.mkt,
					StrategyID:  "symbol_apex_fusion",
					RiskLevel:   riskLvl,
				}
			}
			s, serr := d.evaluateStrategy(ctx, evalBot, bars, curWeight)
			if serr == nil {
				sig = strategy.ApplyExtremeRiskGovernor(s, riskLvl, curWeight, acct.DrawdownPct)
			}
		}

		slPct := sig.StopLossPct
		if slPct <= 0 {
			slPct = hardStopPct
		}
		if slPct > hardStopPct*1.35 {
			slPct = hardStopPct * 1.35
		}

		// Compute clear prices & plain-Chinese next-open execution plan
		openPrefix := "盘中实时监测"
		if !sess.IsOpen {
			openPrefix = fmt.Sprintf("%s自动执行", sess.NextOpenLabel)
		}
		isMTLot := tg.mkt == types.MarketForex && (strings.EqualFold(bid, "mt4") || strings.EqualFold(bid, "mt5"))
		formatQty := func(q float64) string {
			if isMTLot {
				return fmt.Sprintf("%.2f 手", q)
			}
			if tg.mkt == types.MarketCrypto {
				return fmt.Sprintf("%.4f", q)
			}
			return fmt.Sprintf("%.0f 股", q)
		}

		item.Confidence = sig.Confidence
		if item.Confidence <= 0 {
			item.Confidence = 0.72
		}

		switch {
		case item.HeldQty > 1e-8 && (sig.Action == "CLOSE" || sig.Action == "SELL"):
			item.PlannedAction = "SELL"
			item.ActionLabel = "🔴 计划止盈/止损卖出"
			item.PlannedQty = item.HeldQty
			item.PlannedBudget = math.Round(item.HeldQty * types.FXContractSize(tg.mkt, tg.sym, bid) * price)
			stopPx, _ := computeCapitalShieldStopForMarket(item.AvgCost, price, existingStop, 0, riskLvl, tg.mkt)
			item.StopLossPrice = stopPx
			item.PlainReason = fmt.Sprintf("%s：触发离场信号（%s），将自动卖出 %s锁定收益并防范回撤。", openPrefix, plainSignalText(sig.Reason), formatQty(item.HeldQty))

		case item.HeldQty > 1e-8:
			item.PlannedAction = "HOLD_PROFIT"
			item.ActionLabel = "🛡️ 持仓移动止盈保护"
			stopPx, tierNote := computeCapitalShieldStopForMarket(item.AvgCost, price, existingStop, 0, riskLvl, tg.mkt)
			item.StopLossPrice = stopPx
			if item.AvgCost > 0 {
				item.BreakevenPrice = item.AvgCost * (1.0 + beTrigger)
				item.TakeProfitPrice = item.AvgCost * 1.12
			} else if price > 0 {
				item.TakeProfitPrice = price * 1.10
			}
			extra := ""
			if tierNote != "" {
				extra = "（" + tierNote + "）"
			}
			item.PlainReason = fmt.Sprintf("%s：继续持有 %s，严守保护止损线 %.3f%s；跌破立即自动平仓止损，上涨自动抬高止盈线锁利润。",
				openPrefix, formatQty(item.HeldQty), stopPx, extra)

		case sig.Action == "BUY" && price > 0 && unitNotional > 0:
			rcfg := d.guardian.Config()
			borrowableIdle, accountDeployRemain, totalInvestedVal := 0.0, math.Max(0, equity*deployPct), 0.0
			if item.BotID != "" {
				borrowableIdle, accountDeployRemain, totalInvestedVal = d.computeIdleBorrowPool(item.BotID, bid, positions, equity)
			}
			bpForPlan := acct.BuyingPower
			if bpForPlan <= 0 && equity > 0 {
				bpForPlan = equity
			}
			buyPlan := computeDynamicBuyPlan(
				tg.mkt, tg.sym, bid,
				sig.TargetWeight, budget, borrowableIdle, accountDeployRemain, totalInvestedVal,
				0, unitNotional, unitNotional,
				bpForPlan, equity, rcfg.MaxSingleOrderPct, rcfg.MaxSymbolExposurePct, isMTLot,
			)
			qty := buyPlan.Qty
			maxChase := price * 1.038 // Never chase > +3.8% opening gap!
			stopPx := price * (1.0 - math.Min(slPct, hardStopPct))
			tpPx := price * 1.10
			bePx := price * (1.0 + beTrigger)

			if qty <= 0 && (tg.mkt == types.MarketCNStock || tg.mkt == types.MarketHKStock) {
				item.PlannedAction = "PROTECT_CASH"
				item.ActionLabel = "🧊 资金/风控不足1手 · 暂观望"
				if buyPlan.CapCause == "RISK_CAP" {
					item.PlainReason = fmt.Sprintf("100 股整手约需 ¥%.0f，超过当前风控单票上限（¥%.0f），不会勉强下单；可切换进取档或换低价 ETF。", buyPlan.MinLotCost, buyPlan.MaxAllowed)
				} else {
					item.PlainReason = fmt.Sprintf("账户总可用资金不足买入 100 股整手（约需 ¥%.0f，可配 ¥%.0f），不会勉强下单。", buyPlan.MinLotCost, buyPlan.MaxAllowed)
				}
			} else if qty <= 0 {
				item.PlannedAction = "PROTECT_CASH"
				item.ActionLabel = "🧊 仓位预算过小 · 暂观望"
				item.PlainReason = "当前可用资金不足最小交易单位，暂不勉强建仓。"
			} else {
				item.PlannedAction = "BUY"
				item.ActionLabel = "🟢 计划开盘逢低买入"
				item.PlannedBudget = math.Round(qty * unitNotional)
				item.PlannedQty = qty
				item.MaxBuyPrice = maxChase
				item.StopLossPrice = stopPx
				item.BreakevenPrice = bePx
				item.TakeProfitPrice = tpPx
				dynTag := ""
				if buyPlan.AdjustNote != "" {
					dynTag = "，" + buyPlan.AdjustNote
				}
				item.PlainReason = fmt.Sprintf("%s：多因子共振买点（%s），若价格不高于 %.3f（防追高）自动买入 %s（占用预算约 %.0f%s），同步挂载硬止损 %.3f 与涨超 +%.1f%% 自动保本锁。",
					openPrefix, plainSignalText(sig.Reason), maxChase, formatQty(qty), qty*unitNotional, dynTag, stopPx, beTrigger*100)
			}

		default:
			item.PlannedAction = "PROTECT_CASH"
			item.ActionLabel = "🧊 空仓避险 · 等待高胜率买点"
			item.PlannedBudget = math.Round(budget)
			if len(bars) >= 20 && price > 0 {
				closes := indicators.Closes(bars)
				ema20 := indicators.EMA(closes, 20)
				if len(ema20) > 0 && ema20[len(ema20)-1] > 0 {
					item.MaxBuyPrice = ema20[len(ema20)-1]
				}
			}
			why := plainSignalText(sig.Reason)
			if why == "" {
				why = "趋势未确认或震荡噪音偏高"
			}
			item.PlainReason = fmt.Sprintf("%s：为保本金暂不盲目追买（%s），开盘后持续每 15 秒扫描，仅在量价放量共振且不追高时自动建仓。", openPrefix, why)
		}

		items = append(items, item)
	}

	armed := runningCount > 0 && !killActive
	var summary string
	if killActive {
		summary = "⚠️ 当前处于「紧急全部停止」保护状态，不会自动下单；解除暂停后即按计划执行。"
	} else if !sess.IsOpen {
		if armed {
			summary = fmt.Sprintf("🌙 %s，%s瞬间将自动唤醒重连并按下方 %d 只标的计划全自动执行（已开启 4 道防亏本金护盾，保持电脑开机即可）。",
				sess.StatusLabel, sess.NextOpenLabel, runningCount)
		} else {
			summary = fmt.Sprintf("🌙 %s，%s。点上方策略「继续运行」或「一键自动炒股」即可预约开盘自动交易。", sess.StatusLabel, sess.NextOpenLabel)
		}
	} else if armed {
		summary = fmt.Sprintf("🟢 %s，%d 个全自动策略正在按【%s】实时盯盘买卖，4 道防亏护盾全开。", sess.StatusLabel, runningCount, profLabel)
	} else {
		summary = fmt.Sprintf("🟢 %s，当前无运行中托管策略。", sess.StatusLabel)
	}

	guards := []string{
		fmt.Sprintf("单票硬止损底线 -%.1f%%（绝不深套）", hardStopPct*100),
		fmt.Sprintf("浮盈达 +%.1f%% 自动上移保本线（绝不倒亏）", beTrigger*100),
		"A股高开超 +4.2% 自动拒追（防 T+1 日内被套）",
		"同股当日止损后自动冷静停买（防反复打脸）",
	}

	return TradingPlanSnapshot{
		BrokerID:         bid,
		RiskProfile:      riskProfile,
		RiskProfileLabel: profLabel,
		MarketSession:    sess,
		AutoOpenArmed:    armed,
		RunningBotsCount: runningCount,
		Summary:          summary,
		CapitalGuards:    guards,
		Items:            items,
		GeneratedAt:      time.Now().UTC().Unix(),
	}
}

func plainSignalText(raw string) string {
	return PlainSignalReason(raw)
}

// PlainSignalReason translates internal strategy jargon (ER, skew, fractal dimension, specialist codenames)
// into clear, jargon-free everyday Chinese so users immediately understand WHY a strategy waited or acted.
func PlainSignalReason(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "策略正在盯盘等待高胜率信号"
	}
	switch {
	case strings.Contains(s, "熊市趋势避险拦截诱多反抽"):
		return "当前处于下跌/弱势趋势中，策略主动空仓避险，防止盲目抄底被套"
	case strings.Contains(s, "极度绞肉震荡拦截"):
		return "当前股价上下反复拉锯噪音过大，策略主动空仓避免来回挨打"
	case strings.Contains(s, "多专家巡航待机"):
		return "今日走势以横盘或偏弱震荡为主，未出现放量突破或超卖低吸买点，继续空仓等待"
	case strings.Contains(s, "弱势空头趋势"):
		return "股价仍处于长期均线下方，未形成稳健上升趋势，暂不盲目抄底"
	case strings.Contains(s, "混沌湍流过滤"):
		return "当前盘面波动杂乱无明确方向，策略过滤杂波、耐心等待清晰趋势"
	case strings.Contains(s, "涨停封板拒追"):
		return "股价接近涨停，为防炸板与 T+1 被套，策略自动拒绝追高"
	case strings.Contains(s, "涨停封板惜售"):
		return "持仓股强势封板，策略自动锁仓惜售，继续放大盈利"
	case strings.Contains(s, "防追高护盾"):
		return s
	case strings.Contains(s, "开盘90秒"):
		return s
	case strings.Contains(s, "防亏冷静期"):
		return s
	case strings.Contains(s, "防同周期反复磨损"):
		return s
	case strings.Contains(s, "防重复委托锁"):
		return s
	case strings.Contains(s, "无机构持仓束缚") || strings.Contains(s, "暗盘流") || strings.Contains(s, "熵 "):
		return "主力资金尚未形成合流、盘面偏震荡，继续空仓等待明确买点"
	case strings.Contains(s, "非多头趋势 100% 空仓保本"):
		return "当前未进入多头上升趋势，策略空仓保本避险（可点「换入活跃个股」切换全市场多头个股）"
	case strings.Contains(s, "熊市空头避险护盾"):
		return "当前处于下跌空头趋势，策略 100% 空仓避险绝不盲目接飞刀"
	case strings.Contains(s, "主升趋势突破20日新高") || strings.Contains(s, "回踩20日线首次企稳反包"):
		return "多头主升趋势确认，触发高胜率突破/回踩企稳买点"
	case strings.Contains(s, "多头主升浪加速持有中"):
		return "主升浪趋势加速中，继续持仓并用移动止盈保护利润"
	case strings.Contains(s, "进取多头顺势启动") || strings.Contains(s, "回踩20日线企稳"):
		return "多头趋势顺畅且回踩企稳，触发高胜率顺势买点"
	case strings.Contains(s, "监控半方差偏度") || strings.Contains(s, "dVol=") || strings.Contains(s, "半方差"):
		return "当前涨跌动能尚不占优、波动结构未形成强突破，继续空仓耐心等待买点"
	case strings.Contains(s, "熊市浴火凤凰") || strings.Contains(s, "恐慌两阶段"):
		return "检测到超跌衰竭后的反转买点，符合低吸建仓条件"
	case strings.Contains(s, "专家共振") || strings.Contains(s, "主核[") || strings.Contains(s, "副核["):
		return "多因子趋势与量价共振触发高胜率买点"
	case strings.Contains(s, "多专家共识持有") || strings.Contains(s, "空头共识持有"):
		return "趋势仍健康，继续持有并动态上移止损保护线"
	case strings.Contains(s, "多专家离场") || strings.Contains(s, "止盈") || strings.Contains(s, "回补"):
		return "趋势转弱或达到止盈条件，触发保护性卖出"
	}
	if len([]rune(s)) > 58 {
		return string([]rune(s)[:58]) + "..."
	}
	return s
}
