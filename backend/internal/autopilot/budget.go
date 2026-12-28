package autopilot

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/types"
)

// BudgetSlot describes one strategy target participating in optimal lot-aware budget allocation.
type BudgetSlot struct {
	Key        string
	Symbol     string
	Name       string
	Market     types.MarketClass
	MinLotCost float64 // Minimum cost for 1 valid order lot (e.g. 100 shares * price * 1.015 for CN/HK)
	HeldValue  float64 // Current held market value on this symbol (preserved for guardianship)
	Priority   int     // Lower value = higher priority
}

// BudgetAllocationItem reports the before/after optimal budget result for one bot/symbol.
type BudgetAllocationItem struct {
	BotID      string  `json:"botId,omitempty"`
	Symbol     string  `json:"symbol"`
	Name       string  `json:"name"`
	OldBudget  float64 `json:"oldBudget"`
	NewBudget  float64 `json:"newBudget"`
	MinLotCost float64 `json:"minLotCost"`
	EstLots    int     `json:"estLots"`
	Affordable bool    `json:"affordable"`
	Note       string  `json:"note,omitempty"`
}

// BudgetOptimizeResult summarizes a one-click or automatic dynamic budget optimization pass.
type BudgetOptimizeResult struct {
	BrokerID       string                 `json:"brokerId"`
	TotalEquity    float64                `json:"totalEquity"`
	DeployBudget   float64                `json:"deployBudget"`
	UtilizedBudget float64                `json:"utilizedBudget"`
	UtilizationPct float64                `json:"utilizationPct"`
	TradableCount  int                    `json:"tradableCount"`
	TotalBots      int                    `json:"totalBots"`
	Summary        string                 `json:"summary"`
	Items          []BudgetAllocationItem `json:"items"`
}

// MinLotCostForSymbol computes the minimum capital needed to buy 1 valid exchange lot (with small fee/limit buffer).
func MinLotCostForSymbol(mkt types.MarketClass, symbol, brokerID string, price float64) (cost float64, unitLabel string) {
	if price <= 0 {
		return 0, ""
	}
	unit := types.BotUnitNotional(mkt, symbol, brokerID, price)
	if unit <= 0 {
		unit = price
	}
	switch mkt {
	case types.MarketCNStock, types.MarketHKStock:
		return math.Ceil(unit * 100.0 * 1.015), "100股(1手)"
	case types.MarketUSStock:
		return math.Ceil(unit * 1.01), "1股"
	case types.MarketForex:
		if strings.EqualFold(brokerID, "mt4") || strings.EqualFold(brokerID, "mt5") {
			return math.Ceil(unit * 0.01 * 1.02), "0.01手"
		}
		return math.Ceil(unit * 0.01 * 1.02), "0.01单位"
	default:
		return 10.0, "最小下单额"
	}
}

// ComputeOptimalLotBudgets distributes totalBudget across slots so that:
//  1. When equal split already affords >= 1 lot for every slot, it preserves clean balanced equal split.
//  2. When equal split would starve one or more higher-priced slots below 100 shares (1 lot),
//     it water-fills 1-lot floors first so every feasible stock can actually trade, then evenly water-fills
//     the remaining cash across funded slots (respecting per-symbol risk exposure cap) to maximize budget utilization!
//  3. When totalBudget is too tight to fund all slots at 1 lot each, it concentrates budget onto the maximum
//     feasible tradable set instead of fragmenting money into unusable sub-lot shards!
func ComputeOptimalLotBudgets(totalBudget, equity, maxSymbolExposurePct float64, slots []BudgetSlot) map[string]float64 {
	n := len(slots)
	out := make(map[string]float64, n)
	if n == 0 || totalBudget <= 0 {
		return out
	}

	slotCap := totalBudget
	if equity > 0 && maxSymbolExposurePct > 0 {
		riskCap := equity * (maxSymbolExposurePct / 100.0) * 0.985
		if riskCap > 0 && riskCap < slotCap {
			slotCap = riskCap
		}
	}

	// Fast path: if equal split already satisfies every slot's 1-lot floor and existing held value, keep exact equal split!
	eqShare := math.Round(totalBudget / float64(n))
	allFitEqual := eqShare > 0
	for _, s := range slots {
		if s.MinLotCost > 0 && eqShare < s.MinLotCost {
			allFitEqual = false
			break
		}
		if s.HeldValue > eqShare+1.0 {
			allFitEqual = false
			break
		}
	}
	if allFitEqual {
		for _, s := range slots {
			out[s.Key] = eqShare
		}
		return out
	}

	alloc := make([]float64, n)
	capFor := make([]float64, n)
	funded := make([]bool, n)
	remaining := totalBudget

	for i, s := range slots {
		c := slotCap
		if s.HeldValue > c {
			c = s.HeldValue
		}
		if c > totalBudget {
			c = totalBudget
		}
		capFor[i] = c
	}

	// Pass 1: Cover existing held positions first so guardianship never gets starved
	for i, s := range slots {
		if s.HeldValue > 1e-6 && remaining > 0 {
			need := math.Min(remaining, math.Max(s.HeldValue, math.Min(s.MinLotCost, capFor[i])))
			alloc[i] = math.Round(need)
			remaining -= alloc[i]
			funded[i] = true
		}
	}

	// Pass 2: Guarantee 1-lot floors for flat feasible slots
	type flatCand struct {
		idx      int
		minLot   float64
		priority int
	}
	var flats []flatCand
	sumFeasibleFloors := 0.0
	for i, s := range slots {
		if funded[i] {
			continue
		}
		floor := s.MinLotCost
		if floor <= 0 {
			floor = math.Min(500.0, totalBudget/float64(n))
		}
		if floor <= capFor[i]+1e-6 {
			flats = append(flats, flatCand{idx: i, minLot: floor, priority: s.Priority})
			sumFeasibleFloors += floor
		}
	}

	if sumFeasibleFloors <= remaining+1e-6 {
		// All feasible slots can afford >= 1 full lot simultaneously!
		for _, fc := range flats {
			alloc[fc.idx] = math.Ceil(fc.minLot)
			remaining -= alloc[fc.idx]
			funded[fc.idx] = true
		}
	} else {
		// Tight budget: pack the maximum number of tradable stocks (lowest lot cost first, tie-break by priority)
		// so we NEVER leave all slots stranded below 100 shares!
		sort.SliceStable(flats, func(a, b int) bool {
			if math.Abs(flats[a].minLot-flats[b].minLot) > 1.0 {
				return flats[a].minLot < flats[b].minLot
			}
			return flats[a].priority < flats[b].priority
		})
		for _, fc := range flats {
			if fc.minLot <= remaining+1e-6 {
				alloc[fc.idx] = math.Ceil(fc.minLot)
				remaining -= alloc[fc.idx]
				funded[fc.idx] = true
			}
		}
		// Edge case: if NO slot fit inside remaining (e.g. every single stock costs more than totalBudget),
		// fall back to equal split so budgets remain visible and transparent.
		anyFunded := false
		for _, f := range funded {
			if f {
				anyFunded = true
				break
			}
		}
		if !anyFunded {
			for _, s := range slots {
				out[s.Key] = eqShare
			}
			return out
		}
	}

	// Pass 3: Max-min water-filling of remaining cash across all funded slots (never exceeding capFor[i])
	// so every funded stock becomes as balanced as possible and total budget utilization approaches 100%!
	for remaining >= 1.0 {
		var active []int
		minAlloc := math.MaxFloat64
		for i := range slots {
			if funded[i] && alloc[i] < capFor[i]-0.5 {
				active = append(active, i)
				if alloc[i] < minAlloc {
					minAlloc = alloc[i]
				}
			}
		}
		if len(active) == 0 {
			break
		}
		// Find all active slots currently at the minimum water level, and the next level above them
		var lowest []int
		nextLevel := math.MaxFloat64
		for _, idx := range active {
			if alloc[idx] <= minAlloc+0.5 {
				lowest = append(lowest, idx)
				if capFor[idx] < nextLevel {
					nextLevel = capFor[idx]
				}
			} else if alloc[idx] < nextLevel {
				nextLevel = alloc[idx]
			}
		}
		if nextLevel == math.MaxFloat64 {
			break
		}
		stepPerSlot := nextLevel - minAlloc
		if stepPerSlot <= 0 {
			break
		}
		totalNeed := stepPerSlot * float64(len(lowest))
		if totalNeed > remaining {
			stepPerSlot = remaining / float64(len(lowest))
		}
		if stepPerSlot < 0.5 {
			// Give final fractional dollars to the first lowest slot with headroom
			alloc[lowest[0]] += remaining
			remaining = 0
			break
		}
		for _, idx := range lowest {
			add := math.Min(stepPerSlot, capFor[idx]-alloc[idx])
			alloc[idx] += add
			remaining -= add
		}
	}

	// Pass 4: If any funded slot has a tiny unused sub-lot tail while another funded slot can complete an extra lot,
	// snap cleanly toward integer lots for A-share/HK stocks!
	if remaining >= 1.0 {
		// If capFor prevented full deployment among funded slots, distribute any leftover to unfunded slots if possible
		for i := range slots {
			if !funded[i] && remaining >= 1.0 {
				give := math.Min(remaining, capFor[i])
				alloc[i] = math.Round(give)
				remaining -= alloc[i]
			}
		}
	}

	for i, s := range slots {
		out[s.Key] = math.Round(alloc[i])
	}
	return out
}

// dynamicBuyPlan encapsulates the live intraday buy-sizing decision with automatic idle-cash borrowing
// and 100-share (1-lot) minimum floor top-up so valid buy signals are NEVER wasted on small budgets!
type dynamicBuyPlan struct {
	TargetVal    float64
	DeltaVal     float64
	Qty          float64
	BorrowedIdle float64
	ToppedUp1Lot bool
	AdjustNote   string
	MinLotCost   float64
	LotLabel     string
	MaxAllowed   float64
	CapCause     string // "" | "BUYING_POWER" | "RISK_CAP" | "DEPLOY_CAP"
}

// computeDynamicBuyPlan calculates the optimal live BUY quantity for a bot by:
//  1. Computing base target order value from botBudget * targetWeight.
//  2. When other bots on the same broker are currently flat (idle cash), allowing the triggered stock
//     to dynamically utilize idle cash up to accountDeployRemain & Guardian risk caps!
//  3. When target order value falls below 1 minimum lot (e.g. 100 A-share shares), automatically topping
//     it up to 1 full lot whenever real BuyingPower & Guardian risk limits allow it!
func computeDynamicBuyPlan(
	mkt types.MarketClass,
	symbol, brokerID string,
	targetWeight float64,
	botBudget float64,
	borrowableIdle float64,
	accountDeployRemain float64,
	totalInvestedVal float64,
	curQty float64,
	unitNotional float64,
	sizingUnit float64,
	buyingPower float64,
	equityBase float64,
	maxSinglePct float64,
	maxSymbolPct float64,
	isMTLot bool,
) dynamicBuyPlan {
	clampedW := math.Min(0.96, math.Max(0.08, targetWeight))
	curVal := curQty * unitNotional

	// Maximum safely allowed order amount under real buying power and Guardian risk caps
	maxAllowed := math.MaxFloat64
	capCause := ""
	if buyingPower > 0 {
		safeBP := buyingPower * 0.985
		if mkt == types.MarketCNStock && safeBP > 50 {
			safeBP -= 10.0
		}
		if safeBP < maxAllowed {
			maxAllowed = safeBP
			capCause = "BUYING_POWER"
		}
	}
	if maxSinglePct > 0 && equityBase > 0 {
		maxSingle := equityBase * (maxSinglePct / 100.0) * 0.985
		if maxSingle < maxAllowed {
			maxAllowed = maxSingle
			capCause = "RISK_CAP"
		}
	}
	if maxSymbolPct > 0 && equityBase > 0 {
		maxAdd := equityBase*(maxSymbolPct/100.0)*0.985 - curVal
		if maxAdd < maxAllowed {
			maxAllowed = maxAdd
			capCause = "RISK_CAP"
		}
	}
	if maxAllowed == math.MaxFloat64 {
		maxAllowed = botBudget
	}
	if maxAllowed < 0 {
		maxAllowed = 0
	}

	// Minimum cost of 1 valid exchange lot
	minLotCost := sizingUnit
	lotLabel := "最小交易单位"
	switch mkt {
	case types.MarketCNStock, types.MarketHKStock:
		minLotCost = sizingUnit * 100.0
		lotLabel = "100股(1手)"
	case types.MarketUSStock:
		minLotCost = sizingUnit
		lotLabel = "1股"
	case types.MarketForex:
		if isMTLot {
			minLotCost = sizingUnit * 0.01
			lotLabel = "0.01手"
		}
	default:
		minLotCost = 10.0
		lotLabel = "最小下单额($10)"
	}

	// Step 1: Compute base delta from bot's own budget
	baseTarget := botBudget * clampedW
	deltaVal := baseTarget - curVal
	borrowed := 0.0
	toppedUp := false
	note := ""

	// Step 2: Dynamic Idle-Cash Optimization (when flat and other bots on the same broker hold idle cash)
	// Let the active BUY signal dynamically borrow idle cash up to accountDeployRemain & risk caps!
	if curQty <= 1e-8 && borrowableIdle > 1.0 && equityBase > 0 {
		dynPool := botBudget + borrowableIdle
		if accountDeployRemain > 0 && dynPool > accountDeployRemain {
			dynPool = accountDeployRemain
		}
		if dynPool > equityBase {
			dynPool = equityBase
		}
		if dynPool > botBudget {
			dynTarget := dynPool * clampedW
			if dynTarget > maxAllowed {
				dynTarget = maxAllowed
			}
			// Only borrow beyond botBudget when it meaningfully improves lot deployment or reaches 1 lot
			if dynTarget > deltaVal+minLotCost*0.5 || (deltaVal < minLotCost && dynTarget >= minLotCost) {
				if dynTarget > botBudget {
					borrowed = dynTarget - botBudget
				}
				deltaVal = dynTarget
			}
		}
	}

	// Clamp to real buying power and Guardian risk caps
	if deltaVal > maxAllowed {
		deltaVal = maxAllowed
		if deltaVal > botBudget {
			borrowed = deltaVal - botBudget
		} else {
			borrowed = 0
		}
	}

	// Step 3: Automatic 1-Lot (100-Share) Floor Top-Up!
	// If a fresh BUY signal wants to enter (curQty == 0) but deltaVal fell just short of 1 minimum lot
	// (e.g. ¥1,417 * 25% = ¥354 < ¥397 for 100 shares of sh510300, or ¥4,300 < ¥4,422 for 100 shares of sh600036),
	// automatically promote to 1 full lot whenever real BuyingPower & Guardian risk limits allow it!
	// If other positions are already open (totalInvestedVal > 0), also honor accountDeployRemain so portfolio caps hold.
	topUpAllowed := maxAllowed >= minLotCost*1.001
	if totalInvestedVal > 1.0 && accountDeployRemain >= 0 && minLotCost*1.001 > accountDeployRemain {
		topUpAllowed = false
		if maxAllowed >= minLotCost*1.001 {
			capCause = "DEPLOY_CAP"
		}
	}
	if curQty <= 1e-8 && minLotCost > 0 && deltaVal > 0 && deltaVal < minLotCost && topUpAllowed {
		deltaVal = minLotCost * 1.002
		if deltaVal > maxAllowed {
			deltaVal = maxAllowed
		}
		if deltaVal > botBudget {
			borrowed = deltaVal - botBudget
		}
		toppedUp = true
	}

	roundQty := func(val float64) float64 {
		if val <= 0 || sizingUnit <= 0 {
			return 0
		}
		raw := val / sizingUnit
		switch mkt {
		case types.MarketCNStock, types.MarketHKStock:
			return math.Floor(raw/100.0) * 100.0
		case types.MarketUSStock:
			return math.Floor(raw)
		case types.MarketForex:
			if isMTLot {
				return math.Floor(raw*100.0) / 100.0
			}
			return math.Round(raw*10000) / 10000
		default:
			if val < 10.0 {
				return 0
			}
			return math.Round(raw*10000) / 10000
		}
	}

	qty := roundQty(deltaVal)
	if toppedUp && qty > 0 {
		note = fmt.Sprintf("已自动动态调整预算补足 %s（动用 ¥%.0f）", lotLabel, qty*sizingUnit)
	} else if borrowed > 10 && qty > 0 {
		note = fmt.Sprintf("已动态借调账户闲置预算 ¥%.0f 最优建仓", borrowed)
	}

	return dynamicBuyPlan{
		TargetVal:    baseTarget,
		DeltaVal:     deltaVal,
		Qty:          qty,
		BorrowedIdle: borrowed,
		ToppedUp1Lot: toppedUp,
		AdjustNote:   note,
		MinLotCost:   minLotCost,
		LotLabel:     lotLabel,
		MaxAllowed:   maxAllowed,
		CapCause:     capCause,
	}
}

// OptimizeBrokerBudgets dynamically recalculates optimal lot-aware AllocatedCash across all bots on brokerID
// using live equity, held positions, live prices, and Guardian risk caps — eliminating dead sub-100-share budgets!
func (d *Daemon) OptimizeBrokerBudgets(ctx context.Context, brokerID, riskProfile string) (BudgetOptimizeResult, []types.BotInstance, error) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = strings.ToLower(strings.TrimSpace(d.store.Snapshot().Preferences.DefaultBroker))
	}
	if bid == "" {
		bid = "paper"
	}
	if strings.TrimSpace(riskProfile) == "" {
		riskProfile = d.store.Snapshot().Preferences.RiskProfile
		if riskProfile == "" {
			riskProfile = "balanced"
		}
	}
	_, _, deployPct, _, _ := RiskProfileParams(riskProfile)
	rcfg := d.guardian.Config()

	snap := d.store.Snapshot()
	var acct types.AccountSnapshot
	var positions []types.Position
	if ad, err := d.brokers.Get(bid); err == nil {
		qctx, cancel := context.WithTimeout(broker.WithSilentWin32Read(ctx), 4*time.Second)
		if a, aerr := ad.GetAccount(qctx); aerr == nil {
			acct = a
		} else if cached, ok := snap.LastDirectAccounts[bid]; ok {
			acct = cached
		}
		if pos, perr := ad.GetPositions(qctx); perr == nil {
			positions = pos
		} else if cachedPos, ok := snap.LastDirectPositions[bid]; ok {
			positions = cachedPos
		}
		cancel()
	}
	equity := acct.Equity
	if equity <= 0 {
		equity = acct.Cash
	}
	if equity <= 0 && bid == "paper" {
		equity = 100000
	}
	if equity <= 0 {
		return BudgetOptimizeResult{}, d.ListBots(), fmt.Errorf("暂未获取到账户总资产，请先刷新或连接券商账户后再重算预算")
	}

	posValByCanon := make(map[string]float64, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			c := market.CanonicalSymbol(p.Symbol, p.Market)
			mv := p.MarketValue
			if mv <= 0 && p.CurrentPrice > 0 {
				mv = math.Abs(p.Quantity) * p.CurrentPrice
			}
			posValByCanon[c] = mv
		}
	}

	d.mu.RLock()
	var matched []types.BotInstance
	for _, b := range d.bots {
		bBid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bBid == "" {
			bBid = "paper"
		}
		if bBid == bid {
			matched = append(matched, *b)
		}
	}
	d.mu.RUnlock()

	if len(matched) == 0 {
		return BudgetOptimizeResult{
			BrokerID:    bid,
			TotalEquity: equity,
			Summary:     "当前账户暂无托管策略，无需重算预算",
		}, d.ListBots(), nil
	}

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Status != matched[j].Status {
			return matched[i].Status == "running"
		}
		return matched[i].CreatedAt < matched[j].CreatedAt
	})

	deployBudget := math.Round(equity * deployPct)
	if deployBudget <= 0 {
		deployBudget = equity
	}
	preferredSrc := ""
	if bid == "tencent" || bid == "ths" || bid == "binance" || bid == "okx" {
		preferredSrc = bid
	}

	slots := make([]BudgetSlot, 0, len(matched))
	prices := make(map[string]float64, len(matched))
	for i, b := range matched {
		px := b.LastPrice
		if px <= 0 {
			qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if q, qerr := d.router.GetQuote(qctx, b.Symbol, preferredSrc); qerr == nil && q.Price > 0 {
				px = q.Price
			}
			cancel()
		}
		prices[b.ID] = px
		minLot, _ := MinLotCostForSymbol(b.Market, b.Symbol, bid, px)
		canon := market.CanonicalSymbol(b.Symbol, b.Market)
		slots = append(slots, BudgetSlot{
			Key:        b.ID,
			Symbol:     b.Symbol,
			Name:       b.DisplayName,
			Market:     b.Market,
			MinLotCost: minLot,
			HeldValue:  posValByCanon[canon],
			Priority:   i,
		})
	}

	optimal := ComputeOptimalLotBudgets(deployBudget, equity, rcfg.MaxSymbolExposurePct, slots)

	items := make([]BudgetAllocationItem, 0, len(matched))
	tradable := 0
	utilized := 0.0

	d.mu.Lock()
	for i, b := range matched {
		newBud := optimal[b.ID]
		minLot := slots[i].MinLotCost
		affordable := minLot <= 0 || newBud >= minLot || slots[i].HeldValue > 0
		estLots := 0
		if minLot > 0 && newBud >= minLot {
			estLots = int(math.Floor(newBud / minLot))
		}
		note := "已按整手最优配额"
		if affordable {
			tradable++
			utilized += newBud
			if estLots > 0 && (b.Market == types.MarketCNStock || b.Market == types.MarketHKStock) {
				note = fmt.Sprintf("可买 %d 手（%d 股）", estLots, estLots*100)
			}
		} else {
			note = fmt.Sprintf("单手需 ¥%.0f 超出当前总可用预算/风控上限，建议换低价 ETF", minLot)
		}
		if cur, ok := d.bots[b.ID]; ok {
			cur.AllocatedCash = newBud
			if prices[b.ID] > 0 && cur.LastPrice <= 0 {
				cur.LastPrice = prices[b.ID]
			}
			delete(d.closedPlanBuilt, b.ID)
		}
		items = append(items, BudgetAllocationItem{
			BotID:      b.ID,
			Symbol:     b.Symbol,
			Name:       b.DisplayName,
			OldBudget:  b.AllocatedCash,
			NewBudget:  newBud,
			MinLotCost: minLot,
			EstLots:    estLots,
			Affordable: affordable,
			Note:       note,
		})
	}
	d.mu.Unlock()
	d.persistBots()

	allBots := d.ListBots()
	if d.onEvent != nil {
		d.onEvent("bots", allBots)
	}
	utilPct := 0.0
	if deployBudget > 0 {
		utilPct = math.Min(100, math.Round((utilized/deployBudget)*1000)/10)
	}
	summary := fmt.Sprintf("已动态最优重算 %d 只标的预算（总可用预算 ¥%.0f，%d/%d 只满足整手建仓，资金利用率 %.0f%%；盘中触发买点还将自动借调空仓标的的闲置资金补足整手）",
		len(matched), deployBudget, tradable, len(matched), utilPct)
	d.store.AppendAudit("INFO", "BOT", summary, fmt.Sprintf("broker=%s deploy=%.0f tradable=%d/%d", bid, deployBudget, tradable, len(matched)))

	return BudgetOptimizeResult{
		BrokerID:       bid,
		TotalEquity:    equity,
		DeployBudget:   deployBudget,
		UtilizedBudget: utilized,
		UtilizationPct: utilPct,
		TradableCount:  tradable,
		TotalBots:      len(matched),
		Summary:        summary,
		Items:          items,
	}, allBots, nil
}
