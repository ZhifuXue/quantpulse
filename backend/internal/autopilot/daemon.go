package autopilot

import (
	"context"
	"fmt"
	"log"
	"math"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"quantpulse/internal/ai"
	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/strategy"
	"quantpulse/internal/types"
)

// Daemon orchestrates 24/7 autonomous hosted quantitative trading across all configured bots.
type Daemon struct {
	mu       sync.RWMutex
	store    *store.Store
	router   *market.Router
	brokers  *broker.Registry
	guardian *risk.Guardian
	brain    *ai.Brain

	bots                     map[string]*types.BotInstance
	inFlight                 map[string]bool       // per-bot concurrency guard preventing CreateBot + ticker double-orders!
	lastMarketOpen           map[string]bool
	closedPlanBuilt          map[string]string     // botID -> closed-session key; once planned, zero polling until opening bell!
	stoppedDay               map[string]string     // botID -> YYYY-MM-DD (CST) when stopped out, prevents same-day revenge-trading
	lastOrderAt              map[string]int64      // botID -> unix sec of last submitted live order (prevents duplicate order while broker fills!)
	lastOrderSide            map[string]types.Side // botID -> side of last submitted live order
	lastAuditErrAt           map[string]int64      // botID|category -> unix sec of last WARN audit log (throttles repetitive intraday alerts)
	orderFailStreak          map[string]int        // botID -> consecutive order execution failure count
	orderBackoffUntil        map[string]int64      // botID -> unix sec until next automatic order retry
	brokerOrderBackoffUntil  map[string]int64      // brokerID -> unix sec shared backoff for desktop UI/elevation/lockout failures
	brokerOrderBackoffReason map[string]string     // brokerID -> last desktop UI/control failure reason

	opMu      sync.Mutex
	opCond    *sync.Cond
	activeOps int
	stopping  atomic.Bool

	stopCh   chan struct{}
	stopOnce sync.Once
	onEvent  func(topic string, payload any)
}

func NewDaemon(
	st *store.Store,
	router *market.Router,
	brokers *broker.Registry,
	guardian *risk.Guardian,
	brain *ai.Brain,
	onEvent func(topic string, payload any),
) *Daemon {
	d := &Daemon{
		store:                    st,
		router:                   router,
		brokers:                  brokers,
		guardian:                 guardian,
		brain:                    brain,
		bots:                     make(map[string]*types.BotInstance),
		inFlight:                 make(map[string]bool),
		lastMarketOpen:           make(map[string]bool),
		closedPlanBuilt:          make(map[string]string),
		stoppedDay:               make(map[string]string),
		lastOrderAt:              make(map[string]int64),
		lastOrderSide:            make(map[string]types.Side),
		lastAuditErrAt:           make(map[string]int64),
		orderFailStreak:          make(map[string]int),
		orderBackoffUntil:        make(map[string]int64),
		brokerOrderBackoffUntil:  make(map[string]int64),
		brokerOrderBackoffReason: make(map[string]string),
		stopCh:                   make(chan struct{}),
		onEvent:                  onEvent,
	}
	d.opCond = sync.NewCond(&d.opMu)

	snap := st.Snapshot()
	for i := range snap.Bots {
		b := snap.Bots[i]
		if b.Market == "" && b.Symbol != "" {
			b.Market = market.ClassifySymbol(b.Symbol)
		}
		if b.PollIntervalSec <= 0 {
			b.PollIntervalSec = strategy.ProfileForMarket(b.Market).RecommendedPollSec
		}
		sKey := symOrderKey(b.BrokerID, b.Symbol, b.Market)
		if b.StoppedDay != "" {
			d.stoppedDay[b.ID] = b.StoppedDay
			d.stoppedDay[sKey] = b.StoppedDay
		}
		if b.LastOrderAt > 0 {
			d.lastOrderAt[b.ID] = b.LastOrderAt
			d.lastOrderSide[b.ID] = b.LastOrderSide
			if b.LastOrderAt > d.lastOrderAt[sKey] {
				d.lastOrderAt[sKey] = b.LastOrderAt
				d.lastOrderSide[sKey] = b.LastOrderSide
			}
		}
		d.bots[b.ID] = &b
	}
	// Cross-check recent live orders in state.json so even an abrupt OS power loss right after an order
	// restores the exact duplicate-order cooldown on reboot!
	for _, o := range snap.Orders {
		if strings.EqualFold(o.BrokerID, "paper") {
			continue
		}
		if o.Status == types.OrderRejected || o.Status == types.OrderCanceled {
			continue
		}
		sKey := symOrderKey(o.BrokerID, o.Symbol, o.Market)
		if o.CreatedAt > d.lastOrderAt[sKey] {
			d.lastOrderAt[sKey] = o.CreatedAt
			d.lastOrderSide[sKey] = o.Side
		}
		if o.BotID != "" && o.CreatedAt > d.lastOrderAt[o.BotID] {
			d.lastOrderAt[o.BotID] = o.CreatedAt
			d.lastOrderSide[o.BotID] = o.Side
			if b, ok := d.bots[o.BotID]; ok {
				b.LastOrderAt = o.CreatedAt
				b.LastOrderSide = o.Side
			}
		}
	}
	return d
}

func symOrderKey(brokerID, symbol string, mkt types.MarketClass) string {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = "paper"
	}
	if mkt == "" {
		mkt = market.ClassifySymbol(symbol)
	}
	return bid + "|" + strings.ToLower(market.CanonicalSymbol(symbol, mkt))
}

func (d *Daemon) tryBeginOp() bool {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	if d.stopping.Load() {
		return false
	}
	d.activeOps++
	return true
}

func (d *Daemon) endOp() {
	d.opMu.Lock()
	d.activeOps--
	if d.activeOps <= 0 && d.opCond != nil {
		d.opCond.Broadcast()
	}
	d.opMu.Unlock()
}

func (d *Daemon) Start() {
	if !d.tryBeginOp() {
		return
	}
	go func() {
		defer d.endOp()
		// Immediate startup wake-up after 1.5s so persisted running trading tasks resume cleanly right after restart/update
		select {
		case <-time.After(1500 * time.Millisecond):
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						log.Printf("[daemon] recovered panic in startup pass: %v\n%s", rec, string(debug.Stack()))
					}
				}()
				d.runAllActive()
			}()
		case <-d.stopCh:
			return
		}

		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				func() {
					defer func() {
						if rec := recover(); rec != nil {
							log.Printf("[daemon] recovered panic in tick: %v\n%s", rec, string(debug.Stack()))
						}
					}()
					d.runAllActive()
				}()
			case <-d.stopCh:
				return
			}
		}
	}()
}

// Stop halts new bot passes and waits up to 5s for any in-flight broker order execution to finish
// committing its fill, TrailingStopPrice, and order log to state.json before OTA restart/shutdown!
func (d *Daemon) Stop() {
	d.stopOnce.Do(func() {
		d.opMu.Lock()
		d.stopping.Store(true)
		d.opMu.Unlock()
		close(d.stopCh)

		done := make(chan struct{})
		go func() {
			d.opMu.Lock()
			for d.activeOps > 0 {
				d.opCond.Wait()
			}
			d.opMu.Unlock()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
}

func (d *Daemon) ListBots() []types.BotInstance {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]types.BotInstance, 0, len(d.bots))
	for _, b := range d.bots {
		out = append(out, *b)
	}
	return out
}

type CreateBotRequest struct {
	Name            string  `json:"name"`
	BrokerID        string  `json:"brokerId"`
	Symbol          string  `json:"symbol"`
	DisplayName     string  `json:"displayName"`
	Interval        string  `json:"interval"`
	PollIntervalSec int     `json:"pollIntervalSec"`
	StrategyID      string  `json:"strategyId"`
	RiskLevel       int     `json:"riskLevel"`
	AllocatedCash   float64 `json:"allocatedCash"`
	UseAI           bool    `json:"useAi"`
	AutoStart       bool    `json:"autoStart"`
}

// CreateBot creates or in-place upserts the single authoritative bot for (BrokerID, CanonicalSymbol),
// preventing duplicate bots from fighting over the same stock while preserving TrailingStopPrice,
// StoppedDay, LastOrderAt, and LastExitBarTimestamp across strategy updates!
func (d *Daemon) CreateBot(req CreateBotRequest) (types.BotInstance, error) {
	if strings.TrimSpace(req.Symbol) == "" {
		return types.BotInstance{}, fmt.Errorf("请选择交易标的")
	}
	mkt := market.ClassifySymbol(req.Symbol)
	preset := strategy.ProfileForMarket(mkt)
	if req.BrokerID == "" {
		req.BrokerID = "paper"
	}
	if req.Interval == "" {
		req.Interval = preset.OptimalInterval
	}
	pollSec := req.PollIntervalSec
	if pollSec <= 0 {
		pollSec = preset.RecommendedPollSec
	}
	if req.StrategyID == "" {
		req.StrategyID = preset.RecommendedStrategy
	}
	if req.RiskLevel <= 0 || req.RiskLevel > 100 {
		req.RiskLevel = 88
	}
	if req.AllocatedCash <= 0 {
		req.AllocatedCash = 100000
	}
	now := time.Now().UTC()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("%s · %s (%s)", req.Symbol, req.StrategyID, req.Interval)
	}
	status := "paused"
	if req.AutoStart {
		status = "running"
	}
	reqCanon := market.CanonicalSymbol(req.Symbol, mkt)

	var out types.BotInstance
	upserted := false
	d.mu.Lock()
	for _, existing := range d.bots {
		if strings.EqualFold(existing.BrokerID, req.BrokerID) &&
			market.CanonicalSymbol(existing.Symbol, existing.Market) == reqCanon {
			existing.Name = name
			existing.Symbol = req.Symbol
			if strings.TrimSpace(req.DisplayName) != "" {
				existing.DisplayName = req.DisplayName
			}
			existing.Market = mkt
			existing.Interval = req.Interval
			existing.PollIntervalSec = pollSec
			existing.StrategyID = req.StrategyID
			existing.RiskLevel = req.RiskLevel
			existing.AllocatedCash = req.AllocatedCash
			existing.UseAI = req.UseAI
			existing.Status = status
			existing.LastError = ""
			existing.LastReason = fmt.Sprintf("策略参数已平滑热更新 (%s · %s/每%ds)，原有止损护盾与冷静期状态完整保留", req.StrategyID, req.Interval, pollSec)
			delete(d.closedPlanBuilt, existing.ID)
			out = *existing
			upserted = true
			break
		}
	}
	if !upserted {
		bot := &types.BotInstance{
			ID:              fmt.Sprintf("bot_%d", now.UnixNano()),
			Name:            name,
			BrokerID:        req.BrokerID,
			Symbol:          req.Symbol,
			DisplayName:     req.DisplayName,
			Market:          mkt,
			Interval:        req.Interval,
			PollIntervalSec: pollSec,
			StrategyID:      req.StrategyID,
			RiskLevel:       req.RiskLevel,
			AllocatedCash:   req.AllocatedCash,
			UseAI:           req.UseAI,
			Status:          status,
			LastSignal:      "INIT",
			LastReason:      fmt.Sprintf("已按 %s 最优频率 (%s / 每%ds巡检) 初始化托管机器人", preset.MarketName, req.Interval, pollSec),
			CreatedAt:       now.Unix(),
		}
		d.bots[bot.ID] = bot
		out = *bot
	}
	d.mu.Unlock()
	d.persistBots()
	if upserted {
		d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("平滑热更新托管策略：%s (%s @ %s, %s/%ds)", out.Name, out.Symbol, out.BrokerID, out.Interval, out.PollIntervalSec), "")
	} else {
		d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("新建全托管机器人：%s (%s @ %s, %s/%ds)", out.Name, out.Symbol, out.BrokerID, out.Interval, out.PollIntervalSec), "")
	}
	if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
	}

	if req.AutoStart {
		go func(id string) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("[daemon] recovered panic in initial RunBotOnce(%s): %v\n%s", id, rec, string(debug.Stack()))
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, _ = d.RunBotOnce(ctx, id)
		}(out.ID)
	}
	return out, nil
}

// InvalidateScriptCache wakes closed-market plan caches for any bot bound to custom:<scriptID>
// so user edits to a live custom script take effect on the very next pass.
func (d *Daemon) InvalidateScriptCache(scriptID string) {
	target := "custom:" + strings.TrimSpace(scriptID)
	d.mu.Lock()
	for id, b := range d.bots {
		if scriptID == "" || b.StrategyID == target {
			delete(d.closedPlanBuilt, id)
		}
	}
	d.mu.Unlock()
}

func (d *Daemon) SetBotStatus(id, status string) (types.BotInstance, error) {
	d.mu.Lock()
	b, ok := d.bots[id]
	if !ok {
		d.mu.Unlock()
		return types.BotInstance{}, fmt.Errorf("bot not found: %s", id)
	}
	b.Status = status
	if status == "running" {
		b.LastError = ""
	}
	cp := *b
	d.mu.Unlock()
	d.persistBots()
	d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("托管机器人 %s 状态切换为 %s", cp.Name, status), "")
	if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
	}
	return cp, nil
}

func (d *Daemon) DeleteBot(id string) error {
	d.mu.Lock()
	b, ok := d.bots[id]
	if !ok {
		d.mu.Unlock()
		return fmt.Errorf("bot not found: %s", id)
	}
	name := b.Name
	delete(d.bots, id)
	d.mu.Unlock()
	d.persistBots()
	d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("已移除托管机器人：%s", name), "")
	return nil
}

// EmergencyStopAll halts every running bot and activates the Risk Guardian Kill-Switch.
func (d *Daemon) EmergencyStopAll() {
	d.guardian.SetKillSwitch(true)
	d.mu.Lock()
	for _, b := range d.bots {
		if b.Status == "running" {
			b.Status = "halted"
			b.LastReason = "触发紧急一键全停熔断"
		}
	}
	d.mu.Unlock()
	d.persistBots()
	_ = d.store.Update(func(st *store.PersistedState) {
		st.RiskConfig.KillSwitchActive = true
	})
	d.store.AppendAudit("RISK", "RISK", "已触发紧急一键全停熔断：所有托管策略已挂起并禁止发单", "")
	if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
	}
}

// StopAllBots cleanly stops (pauses or removes) every quant bot WITHOUT locking out manual trading.
func (d *Daemon) StopAllBots(deleteAll bool) []types.BotInstance {
	d.mu.Lock()
	if deleteAll {
		d.bots = make(map[string]*types.BotInstance)
	} else {
		for _, b := range d.bots {
			if b.Status == "running" {
				b.Status = "paused"
				b.LastReason = "用户手动结束全部量化托管"
			}
		}
	}
	d.mu.Unlock()
	d.persistBots()
	list := d.ListBots()
	if deleteAll {
		d.store.AppendAudit("INFO", "BOT", "用户已手动结束并清空全部量化托管策略", "")
	} else {
		d.store.AppendAudit("INFO", "BOT", "用户已手动暂停全部量化托管策略（可随时手动买卖或重新开启）", "")
	}
	if d.onEvent != nil {
		d.onEvent("bots", list)
	}
	return list
}

// StopBotsForBroker stops (pauses or removes) quant bots strictly belonging to one broker account.
func (d *Daemon) StopBotsForBroker(brokerID string, deleteAll bool) []types.BotInstance {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		return d.StopAllBots(deleteAll)
	}
	d.mu.Lock()
	for id, b := range d.bots {
		bBid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bBid == "" {
			bBid = "paper"
		}
		if bBid != bid {
			continue
		}
		if deleteAll {
			delete(d.bots, id)
		} else if b.Status == "running" {
			b.Status = "paused"
			b.LastReason = "用户手动结束当前账户量化托管"
		}
	}
	d.mu.Unlock()
	d.persistBots()
	list := d.ListBots()
	if deleteAll {
		d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("用户已清空账户【%s】的量化托管策略", bid), "")
	} else {
		d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("用户已暂停账户【%s】的全部量化托管策略", bid), "")
	}
	if d.onEvent != nil {
		d.onEvent("bots", list)
	}
	return list
}

// PauseBotsForSymbol pauses any running bot watching a specific symbol (called when user manually sells/closes a holding).
func (d *Daemon) PauseBotsForSymbol(brokerID, symbol string) int {
	mkt := market.ClassifySymbol(symbol)
	targetCanon := market.CanonicalSymbol(symbol, mkt)
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	paused := 0
	d.mu.Lock()
	for _, b := range d.bots {
		if b.Status == "running" && market.CanonicalSymbol(b.Symbol, b.Market) == targetCanon && (bid == "" || strings.EqualFold(b.BrokerID, bid)) {
			b.Status = "paused"
			b.LastReason = "用户手动减仓/平仓，已自动暂停该股托管防止重复买入"
			paused++
		}
	}
	d.mu.Unlock()
	if paused > 0 {
		d.persistBots()
		if d.onEvent != nil {
			d.onEvent("bots", d.ListBots())
		}
	}
	return paused
}

// PausePaperBots pauses all running free-simulation ("paper") bots whenever the user switches to real trading
// so paper simulation trades never leak or keep firing in the background after real login.
func (d *Daemon) PausePaperBots() int {
	paused := 0
	d.mu.Lock()
	for _, b := range d.bots {
		if strings.EqualFold(b.BrokerID, "paper") && b.Status == "running" {
			b.Status = "paused"
			b.LastReason = "已切换到真实券商账户，自动暂停免费模拟盘策略"
			paused++
		}
	}
	d.mu.Unlock()
	if paused > 0 {
		d.persistBots()
		if d.onEvent != nil {
			d.onEvent("bots", d.ListBots())
		}
	}
	return paused
}

// ApplyRiskProfile immediately recalibrates all bots on brokerID (riskLevel & optimal lot-aware allocated budget)
// whenever the user flips the Homepage conservative / balanced / aggressive lever.
// Preserves exact equal split when every bot already affords >= 1 lot, and automatically water-fills 100-share floors
// whenever equal split would starve higher-priced stocks below 1 lot!
func (d *Daemon) ApplyRiskProfile(brokerID, riskProfile string, equity float64) []types.BotInstance {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	profLabel, riskLvl, deployPct, _, _ := RiskProfileParams(riskProfile)
	rcfg := d.guardian.Config()

	d.mu.Lock()
	var matched []*types.BotInstance
	for _, b := range d.bots {
		if bid == "" || strings.EqualFold(b.BrokerID, bid) {
			matched = append(matched, b)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Status != matched[j].Status {
			return matched[i].Status == "running"
		}
		if matched[i].CreatedAt != matched[j].CreatedAt {
			return matched[i].CreatedAt < matched[j].CreatedAt
		}
		return matched[i].ID < matched[j].ID
	})

	var optimal map[string]float64
	if equity > 0 && len(matched) > 0 {
		deployBudget := math.Round(equity * deployPct)
		if deployBudget <= 0 {
			deployBudget = equity
		}
		slots := make([]BudgetSlot, 0, len(matched))
		for i, b := range matched {
			minLot := 0.0
			if b.LastPrice > 0 {
				minLot, _ = MinLotCostForSymbol(b.Market, b.Symbol, b.BrokerID, b.LastPrice)
			}
			slots = append(slots, BudgetSlot{
				Key:        b.ID,
				Symbol:     b.Symbol,
				Name:       b.DisplayName,
				Market:     b.Market,
				MinLotCost: minLot,
				Priority:   i,
			})
		}
		optimal = ComputeOptimalLotBudgets(deployBudget, equity, rcfg.MaxSymbolExposurePct, slots)
	}

	for _, b := range matched {
		b.RiskLevel = riskLvl
		if optimal != nil {
			if newBud, ok := optimal[b.ID]; ok {
				b.AllocatedCash = newBud
			}
		}
		b.LastReason = fmt.Sprintf("已切换至【%s】防亏参数（仓位比例 %.0f%%，预算已按整手最优分配）", profLabel, deployPct*100)
		delete(d.closedPlanBuilt, b.ID)
	}
	d.mu.Unlock()

	d.persistBots()
	list := d.ListBots()
	if d.onEvent != nil {
		d.onEvent("bots", list)
	}
	return list
}

// computeIdleBorrowPool sums unused AllocatedCash from currently flat (0-position) sibling bots on the same broker
// that haven't placed a recent BUY order, plus the remaining portfolio deploy headroom under the active risk profile.
func (d *Daemon) computeIdleBorrowPool(botID, brokerID string, positions []types.Position, eqBase float64) (borrowableIdle, accountDeployRemain, totalInvestedVal float64) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = "paper"
	}
	heldCanon := make(map[string]bool, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			heldCanon[market.CanonicalSymbol(p.Symbol, p.Market)] = true
			mv := p.MarketValue
			if mv <= 0 && p.CurrentPrice > 0 {
				mv = math.Abs(p.Quantity) * p.CurrentPrice
			}
			totalInvestedVal += mv
		}
	}

	nowSec := time.Now().UTC().Unix()
	d.mu.RLock()
	for id, other := range d.bots {
		if id == botID || other.Status != "running" {
			continue
		}
		oBid := strings.ToLower(strings.TrimSpace(other.BrokerID))
		if oBid == "" {
			oBid = "paper"
		}
		if oBid != bid {
			continue
		}
		if heldCanon[market.CanonicalSymbol(other.Symbol, other.Market)] {
			continue
		}
		// Never borrow from a sibling that submitted a BUY in the last 180s (order may still be filling)
		oSKey := symOrderKey(oBid, other.Symbol, other.Market)
		if (d.lastOrderSide[id] == types.SideBuy && nowSec-d.lastOrderAt[id] < 180) ||
			(d.lastOrderSide[oSKey] == types.SideBuy && nowSec-d.lastOrderAt[oSKey] < 180) {
			continue
		}
		if other.AllocatedCash > 0 {
			borrowableIdle += other.AllocatedCash
		}
	}
	d.mu.RUnlock()

	prof := d.store.Snapshot().Preferences.RiskProfile
	if prof == "" {
		prof = "balanced"
	}
	_, _, deployPct, _, _ := RiskProfileParams(prof)
	if eqBase > 0 && deployPct > 0 {
		accountDeployRemain = math.Max(0, eqBase*deployPct-totalInvestedVal)
	}
	return borrowableIdle, accountDeployRemain, totalInvestedVal
}

// syncDynamicBorrowedBudgets updates AllocatedCash across bots on brokerID after a dynamic idle-cash BUY succeeds,
// keeping the homepage "已买仓位 / 预算" bar honest (<= 100%) and reflecting the new live capital split.
func (d *Daemon) syncDynamicBorrowedBudgets(botID, brokerID string, usedVal float64, positions []types.Position) {
	if usedVal <= 0 {
		return
	}
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = "paper"
	}
	heldCanon := make(map[string]bool, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			heldCanon[market.CanonicalSymbol(p.Symbol, p.Market)] = true
		}
	}

	changed := false
	d.mu.Lock()
	cur, ok := d.bots[botID]
	if ok && usedVal > cur.AllocatedCash+1.0 {
		need := math.Ceil(usedVal - cur.AllocatedCash)
		var donors []*types.BotInstance
		donorTotal := 0.0
		for id, other := range d.bots {
			if id == botID || other.Status != "running" {
				continue
			}
			oBid := strings.ToLower(strings.TrimSpace(other.BrokerID))
			if oBid == "" {
				oBid = "paper"
			}
			if oBid != bid {
				continue
			}
			if heldCanon[market.CanonicalSymbol(other.Symbol, other.Market)] {
				continue
			}
			if other.AllocatedCash > 1.0 {
				donors = append(donors, other)
				donorTotal += other.AllocatedCash
			}
		}
		if donorTotal > 0 {
			takeTotal := math.Min(need, donorTotal)
			taken := 0.0
			for i, donor := range donors {
				share := math.Round(takeTotal * (donor.AllocatedCash / donorTotal))
				if i == len(donors)-1 {
					share = math.Round(takeTotal - taken)
				}
				if share > donor.AllocatedCash {
					share = donor.AllocatedCash
				}
				if share < 0 {
					share = 0
				}
				donor.AllocatedCash = math.Max(0, math.Round(donor.AllocatedCash-share))
				delete(d.closedPlanBuilt, donor.ID)
				taken += share
			}
		}
		cur.AllocatedCash = math.Round(usedVal)
		delete(d.closedPlanBuilt, cur.ID)
		changed = true
	}
	d.mu.Unlock()

	if changed {
		d.persistBots()
	}
}

func closedPlanKey(sess market.MarketSessionInfo, b *types.BotInstance) string {
	return fmt.Sprintf("%s|%s|%d|%d", sess.NextOpenLabel, b.StrategyID, b.RiskLevel, int(b.AllocatedCash))
}

func (d *Daemon) runAllActive() {
	if d.guardian.Config().KillSwitchActive {
		return
	}
	nowUTC := time.Now().UTC()
	nowUnix := nowUTC.Unix()

	d.mu.Lock()
	var ids []string
	for id, b := range d.bots {
		if b.Status != "running" || d.inFlight[id] {
			continue
		}
		cadence := int64(b.PollIntervalSec)
		if cadence <= 0 {
			cadence = 10
		}
		// Smart exchange-hours scheduling for EVERY symbol (A-share / HK / US / Forex / Crypto):
		//  - When the symbol's exchange is CLOSED: build the next-open plan ONCE, then SLEEP COMPLETELY
		//    (zero repetitive polling, zero broker window touch, zero wasted CPU/network!)
		//  - The EXACT second the exchange opens (CLOSED -> OPEN, e.g. 09:30 Beijing Time):
		//    clear sleep state and immediately wake up to execute without waiting!
		sess := market.MarketSessionAt(b.Market, nowUTC)
		prevOpen, known := d.lastMarketOpen[id]
		d.lastMarketOpen[id] = sess.IsOpen
		if sess.IsOpen {
			delete(d.closedPlanBuilt, id)
			if known && !prevOpen {
				ids = append(ids, id)
				continue
			}
		} else {
			key := closedPlanKey(sess, b)
			if d.closedPlanBuilt[id] == key && b.LastRunAt > 0 && strings.HasPrefix(b.LastSignal, "PLAN_") {
				// Already planned for this closed session — stay 100% silently asleep until opening bell!
				continue
			}
			// Guard against hammering even if quotes fail while offline/closed (at most once per 10 min on retry)
			if b.LastRunAt > 0 && nowUnix-b.LastRunAt < 600 && d.closedPlanBuilt[id] == key {
				continue
			}
			ids = append(ids, id)
			continue
		}
		if nowUnix-b.LastRunAt >= cadence {
			ids = append(ids, id)
		}
	}
	d.mu.Unlock()

	if len(ids) == 0 {
		return
	}
	// Run ready bots concurrently (bounded pool of 4) so opening-bell orders across multiple symbols don't queue serially!
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, id := range ids {
		sem <- struct{}{}
		wg.Add(1)
		go func(botID string) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("[daemon] recovered panic in RunBotOnce(%s): %v\n%s", botID, rec, string(debug.Stack()))
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 28*time.Second)
			defer cancel()
			_, _ = d.RunBotOnce(ctx, botID)
		}(id)
	}
	wg.Wait()
}

// cnClampedOrderSpec computes an exchange-safe marketable limit price for real A-share brokers so BUY/SELL sweeps
// fill immediately across top levels WITHOUT ever exceeding the exchange ±10%/±20%/±30% daily price limit!
func cnClampedOrderSpec(brokerID, symbol string, mkt types.MarketClass, side types.Side, lastPrice, prevClose float64) (types.OrderType, float64) {
	if mkt != types.MarketCNStock || strings.EqualFold(brokerID, "paper") || lastPrice <= 0 {
		return types.OrderMarket, lastPrice
	}
	low := strings.ToLower(market.CanonicalSymbol(symbol, types.MarketCNStock))
	isETF := strings.HasPrefix(low, "sh51") || strings.HasPrefix(low, "sh56") || strings.HasPrefix(low, "sh58") ||
		strings.HasPrefix(low, "sh50") || strings.HasPrefix(low, "sz15") || strings.HasPrefix(low, "sz16") || strings.HasPrefix(low, "sz18")
	tickMult := 100.0
	if isETF {
		tickMult = 1000.0
	}
	roundTick := func(v float64) float64 {
		return math.Round(v*tickMult) / tickMult
	}

	targetPx := lastPrice * 1.004
	if side == types.SideSell {
		targetPx = lastPrice * 0.996
	}
	if prevClose > 0 {
		limPct := risk.CNBoardLimitPct(low)
		// Auto-detect 20% board if live price already moved beyond ±10.2%
		if math.Abs(lastPrice-prevClose)/prevClose > 0.102 && limPct < 0.20 {
			limPct = 0.20
		}
		limitUp := math.Floor(prevClose*(1.0+limPct)*tickMult+1e-6) / tickMult
		limitDown := math.Ceil(prevClose*(1.0-limPct)*tickMult-1e-6) / tickMult
		if targetPx > limitUp {
			targetPx = limitUp
		}
		if targetPx < limitDown {
			targetPx = limitDown
		}
	}
	px := roundTick(targetPx)
	if px <= 0 {
		px = roundTick(lastPrice)
	}
	return types.OrderLimit, px
}

func (d *Daemon) canSubmitLiveOrder(botID, brokerID, symbol string, mkt types.MarketClass, side types.Side, cooldownSec int64) bool {
	if strings.EqualFold(brokerID, "paper") {
		return true
	}
	now := time.Now().UTC().Unix()
	sKey := symOrderKey(brokerID, symbol, mkt)
	d.mu.RLock()
	lastAt := d.lastOrderAt[botID]
	lastSide := d.lastOrderSide[botID]
	symAt := d.lastOrderAt[sKey]
	symSide := d.lastOrderSide[sKey]
	d.mu.RUnlock()
	if lastAt > 0 && lastSide == side && now-lastAt < cooldownSec {
		return false
	}
	if symAt > 0 && symSide == side && now-symAt < cooldownSec {
		return false
	}
	// Block stacking duplicate orders while a resting unfilled order (<180s) already exists on this symbol
	targetCanon := market.CanonicalSymbol(symbol, mkt)
	for _, o := range d.store.Snapshot().Orders {
		if !strings.EqualFold(o.BrokerID, brokerID) {
			continue
		}
		if o.Status != types.OrderSubmitted && o.Status != types.OrderPartial {
			continue
		}
		if now-o.CreatedAt > 180 {
			continue
		}
		if market.CanonicalSymbol(o.Symbol, o.Market) == targetCanon {
			return false
		}
	}
	return true
}

func (d *Daemon) recordLiveOrder(botID, brokerID, symbol string, mkt types.MarketClass, side types.Side) {
	if strings.EqualFold(brokerID, "paper") {
		return
	}
	now := time.Now().UTC().Unix()
	sKey := symOrderKey(brokerID, symbol, mkt)
	d.mu.Lock()
	d.lastOrderAt[botID] = now
	d.lastOrderSide[botID] = side
	d.lastOrderAt[sKey] = now
	d.lastOrderSide[sKey] = side
	if cur, ok := d.bots[botID]; ok {
		cur.LastOrderAt = now
		cur.LastOrderSide = side
	}
	d.mu.Unlock()
}

func (d *Daemon) canExecuteBotOrder(botID string) bool {
	if d.stopping.Load() || d.guardian.Config().KillSwitchActive {
		return false
	}
	d.mu.RLock()
	b, ok := d.bots[botID]
	running := ok && b.Status == "running"
	d.mu.RUnlock()
	return running
}

// ResetBrokerOrderBackoff clears automatic order-error cooldowns for brokerID (or all brokers when empty)
// and resets the native Windows Win32 per-HWND backoff (called on broker reconnect/refresh).
func (d *Daemon) ResetBrokerOrderBackoff(brokerID string) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	d.mu.Lock()
	if bid == "" {
		clear(d.orderFailStreak)
		clear(d.orderBackoffUntil)
		clear(d.brokerOrderBackoffUntil)
		clear(d.brokerOrderBackoffReason)
	} else {
		delete(d.brokerOrderBackoffUntil, bid)
		delete(d.brokerOrderBackoffReason, bid)
		for id, b := range d.bots {
			if strings.EqualFold(strings.TrimSpace(b.BrokerID), bid) {
				delete(d.orderFailStreak, id)
				delete(d.orderBackoffUntil, id)
			}
		}
	}
	d.mu.Unlock()
	if bid == "" || bid == "ths" || bid == "tencent" {
		broker.ResetNativeWin32OrderBackoff()
	}
}

func isDesktopUIBrokerOrderErr(brokerID string, err error) bool {
	if err == nil {
		return false
	}
	if _, isElev := broker.AsElevationRequired(err); isElev {
		return true
	}
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid != "ths" && bid != "tencent" {
		return false
	}
	msg := err.Error()
	for _, kw := range []string{
		"控件", "UIA", "管理员", "加密自绘", "置前", "锁定", "登录框", "行情页",
		"交易窗口", "交易面板", "剪贴板", "探测超时", "系统拦截", "禁用状态", "无法自动下单",
	} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

func (d *Daemon) recordOrderErrorBackoff(botID, brokerID string, err error) {
	if err == nil {
		return
	}
	now := time.Now().UTC().Unix()
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	d.mu.Lock()
	streak := d.orderFailStreak[botID] + 1
	d.orderFailStreak[botID] = streak
	waitSec := int64(45)
	switch {
	case streak >= 3:
		waitSec = 300
	case streak == 2:
		waitSec = 120
	}
	if isDesktopUIBrokerOrderErr(bid, err) {
		if waitSec < 180 {
			waitSec = 180
		}
		if bid != "" {
			d.brokerOrderBackoffUntil[bid] = now + 180
			d.brokerOrderBackoffReason[bid] = err.Error()
		}
	}
	d.orderBackoffUntil[botID] = now + waitSec
	d.mu.Unlock()
	d.appendThrottledBotAudit(botID, "ORDER_ERR", "WARN", fmt.Sprintf("下单受阻（自动冷静 %ds 后复测）：%v", waitSec, err))
}

func (d *Daemon) clearOrderErrorBackoff(botID, brokerID string) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	d.mu.Lock()
	delete(d.orderFailStreak, botID)
	delete(d.orderBackoffUntil, botID)
	if bid != "" {
		delete(d.brokerOrderBackoffUntil, bid)
		delete(d.brokerOrderBackoffReason, bid)
	}
	d.mu.Unlock()
}

func (d *Daemon) checkOrderErrorBackoff(ctx context.Context, botID, brokerID string) (int64, string) {
	if broker.IsManualOrderRetry(ctx) {
		d.clearOrderErrorBackoff(botID, brokerID)
		return 0, ""
	}
	now := time.Now().UTC().Unix()
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	d.mu.RLock()
	defer d.mu.RUnlock()
	var bestWait int64
	var reason string
	if bid != "" {
		if until := d.brokerOrderBackoffUntil[bid]; until > now {
			bestWait = until - now
			reason = d.brokerOrderBackoffReason[bid]
		}
	}
	if until := d.orderBackoffUntil[botID]; until > now {
		if w := until - now; w > bestWait {
			bestWait = w
		}
		if reason == "" {
			if cur, ok := d.bots[botID]; ok {
				if cur.LastIssueReason != "" {
					reason = cur.LastIssueReason
				} else {
					reason = cur.LastError
				}
			}
		}
	}
	return bestWait, reason
}

// RunBotOnce executes one deterministic quant (+ optional AI) decision and guarded execution cycle for a bot.
func (d *Daemon) RunBotOnce(ctx context.Context, botID string) (types.BotInstance, error) {
	if !d.tryBeginOp() {
		d.mu.RLock()
		var cp types.BotInstance
		if b, ok := d.bots[botID]; ok {
			cp = *b
		}
		d.mu.RUnlock()
		return cp, nil
	}
	defer d.endOp()

	d.mu.Lock()
	bPtr, ok := d.bots[botID]
	if !ok {
		d.mu.Unlock()
		return types.BotInstance{}, fmt.Errorf("bot not found: %s", botID)
	}
	if d.inFlight[botID] {
		cp := *bPtr
		d.mu.Unlock()
		return cp, nil
	}
	d.inFlight[botID] = true
	bot := *bPtr
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.inFlight, botID)
		d.mu.Unlock()
	}()

	if d.stopping.Load() || d.guardian.Config().KillSwitchActive {
		return bot, fmt.Errorf("emergency kill-switch or shutdown active")
	}

	// Determine exchange trading session FIRST so closed-market planning NEVER triggers desktop broker reconnects or focus stealing!
	sess := market.MarketSessionNow(bot.Market)
	isClosedLive := !sess.IsOpen
	isPaper := strings.EqualFold(bot.BrokerID, "paper")

	preferredSrc := ""
	if bot.BrokerID == "tencent" || bot.BrokerID == "ths" || bot.BrokerID == "binance" || bot.BrokerID == "okx" {
		preferredSrc = bot.BrokerID
	}
	bars, barSrc, err := d.router.GetKlines(ctx, bot.Symbol, bot.Interval, 240, preferredSrc)
	if err != nil || len(bars) < 25 {
		d.recordBotErrCat(botID, "DATA_ERROR", fmt.Sprintf("行情拉取不足: %v", err), isClosedLive)
		return bot, err
	}
	q, _ := d.router.GetQuote(ctx, bot.Symbol, preferredSrc)
	// CRITICAL SAFETY: NEVER evaluate or place real-money orders using synthetic offline_sim prices!
	if !isPaper && (barSrc == "offline_sim" || q.Source == "offline_sim") {
		d.recordBotErrCat(botID, "DATA_ERROR", "实时行情通道暂不可用（已拒绝使用离线仿真价格交易，待行情恢复自动继续）", isClosedLive)
		return bot, fmt.Errorf("live market data offline for %s", bot.Symbol)
	}
	lastPrice := q.Price
	if lastPrice <= 0 {
		lastPrice = bars[len(bars)-1].Close
	}
	if math.IsNaN(lastPrice) || math.IsInf(lastPrice, 0) || lastPrice <= 0 {
		d.recordBotErrCat(botID, "DATA_ERROR", "实时行情价格无效，跳过本次执行", isClosedLive)
		return bot, fmt.Errorf("invalid market price for %s", bot.Symbol)
	}

	// Mark paper or live-sync positions to live market price
	if isPaper {
		d.brokers.Paper.MarkToMarket(map[string]float64{bot.Symbol: lastPrice})
	} else {
		d.brokers.MarkLiveSyncToMarket(bot.BrokerID, map[string]float64{bot.Symbol: lastPrice})
	}

	ad, err := d.brokers.Get(bot.BrokerID)
	if err != nil {
		d.recordBotErrCat(botID, "BROKER_OFFLINE", "未找到对应交易账户，请检查账户设置", isClosedLive)
		return bot, err
	}
	// Routine polling reads use WithSilentWin32Read so flat accounts NEVER steal Windows focus every 45s;
	// actual order placement below still uses normal interactive ctx.
	readCtx := broker.WithSilentWin32Read(ctx)
	liveAccountFetched := false
	acct, err := ad.GetAccount(readCtx)
	if err == nil {
		liveAccountFetched = true
	} else if !isPaper {
		if elevErr, isElev := broker.AsElevationRequired(err); isElev {
			d.recordBotErrCat(botID, "BROKER_OFFLINE", elevErr.Reason, isClosedLive)
			if d.onEvent != nil {
				d.onEvent("privilegeRequired", map[string]any{
					"needsElevation": true,
					"target":         elevErr.Target,
					"reason":         elevErr.Reason,
					"source":         "autopilot",
				})
			}
			return bot, err
		}
		// Only attempt auto-reconnect while market is OPEN so closed-market sleep NEVER touches/wakes desktop brokerage windows!
		if !isClosedLive && d.brokers.TryAutoReconnect(readCtx, bot.BrokerID) {
			if d.onEvent != nil {
				d.onEvent("brokers", d.brokers.ListProfiles())
			}
			acct, err = ad.GetAccount(readCtx)
			if err == nil {
				liveAccountFetched = true
			}
		}
	}
	if err != nil {
		if elevErr, isElev := broker.AsElevationRequired(err); isElev {
			d.recordBotErrCat(botID, "BROKER_OFFLINE", elevErr.Reason, isClosedLive)
			if d.onEvent != nil {
				d.onEvent("privilegeRequired", map[string]any{
					"needsElevation": true,
					"target":         elevErr.Target,
					"reason":         elevErr.Reason,
					"source":         "autopilot",
				})
			}
			return bot, err
		}
		if isClosedLive {
			// When market is closed and desktop client isn't open yet, use persisted real account equity when available
			if cachedAcct, hasCached := d.store.Snapshot().LastDirectAccounts[strings.ToLower(bot.BrokerID)]; hasCached && cachedAcct.Equity > 0 {
				acct = cachedAcct
			} else {
				acct = types.AccountSnapshot{BrokerID: bot.BrokerID, Equity: bot.AllocatedCash, BuyingPower: bot.AllocatedCash}
			}
		} else {
			d.recordBotErrCat(botID, "BROKER_OFFLINE", fmt.Sprintf("券商接口暂时离线或未登录（%v），软件正在后台自动重连", err), false)
			return bot, err
		}
	}
	lastBarTS := bars[len(bars)-1].Timestamp
	sKey := symOrderKey(bot.BrokerID, bot.Symbol, bot.Market)
	var curQty float64
	var availQty float64
	var avgCost float64
	botCanon := market.CanonicalSymbol(bot.Symbol, bot.Market)
	positions, perr := ad.GetPositions(readCtx)
	if perr != nil && isClosedLive && !isPaper {
		snap := d.store.Snapshot()
		if cachedPos, hasPos := snap.LastDirectPositions[strings.ToLower(bot.BrokerID)]; hasPos {
			positions = cachedPos
			perr = nil
		} else if _, hasAcct := snap.LastDirectAccounts[strings.ToLower(bot.BrokerID)]; hasAcct {
			positions = []types.Position{}
			perr = nil
		} else if bot.TrailingStopPrice <= 0 {
			positions = []types.Position{}
			perr = nil
		}
	}
	if perr != nil {
		// CRITICAL SAFETY: NEVER proceed with curQty=0 when GetPositions fails!
		// Treating a transient position-read hiccup as curQty=0 would wipe TrailingStopPrice and cause double-BUYs.
		d.recordBotErrCat(botID, "BROKER_OFFLINE", "实盘持仓读取暂时异常，已跳过本轮执行以防重复买入或重置止损线（下轮自动恢复）", isClosedLive)
		return bot, perr
	}
	if liveAccountFetched && !isPaper && ad.Profile().Mode != "live_sync" {
		d.brokers.CacheLivePortfolio(bot.BrokerID, &acct, positions)
	}
	for _, p := range positions {
		if market.CanonicalSymbol(p.Symbol, p.Market) == botCanon {
			curQty = p.Quantity
			availQty = p.AvailableQty
			avgCost = p.AvgCost
			if availQty <= 0 && bot.Market != types.MarketCNStock {
				availQty = math.Abs(p.Quantity)
			}
			break
		}
	}

	budget := bot.AllocatedCash
	if budget <= 0 || (acct.Equity > 0 && budget > acct.Equity) {
		budget = acct.Equity
	}
	unitNotional := types.BotUnitNotional(bot.Market, bot.Symbol, bot.BrokerID, lastPrice)
	if unitNotional <= 0 {
		unitNotional = lastPrice
	}
	curWeight := 0.0
	if budget > 0 && unitNotional > 0 {
		curWeight = (curQty * unitNotional) / budget
	}

	// Enforce live cost-aware Tiered Breakeven, Profit-Lock & Hard Capital Floor BEFORE strategy evaluation!
	// Pass strategySLPct=0 here so the hard floor anchors cleanly to avgCost*(1-hardStopPct) instead of ratcheting
	// up a tight day-1 trailing stop from lastPrice that whipsaws healthy winners!
	nextTrailingStop := bot.TrailingStopPrice
	if math.Abs(curQty) <= 1e-8 {
		nextTrailingStop = 0
	} else if curQty > 1e-8 {
		shieldStop, shieldNote := computeCapitalShieldStopForMarket(avgCost, lastPrice, nextTrailingStop, 0, bot.RiskLevel, bot.Market)
		if shieldStop > 0 {
			nextTrailingStop = shieldStop
		}
		if !isClosedLive && nextTrailingStop > 0 && lastPrice <= nextTrailingStop {
			sellQty := curQty
			if bot.Market == types.MarketCNStock {
				sellQty = math.Min(curQty, availQty)
			}
			if sellQty > 1e-8 && d.canExecuteBotOrder(botID) && d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, 45) {
				if waitSec, bkReason := d.checkOrderErrorBackoff(ctx, botID, bot.BrokerID); waitSec > 0 {
					msg := fmt.Sprintf("止损平仓触发 · 上次下单受阻，自动冷静等待复测（剩余 %d 秒；点「立即检查」可立即重试）：%s", waitSec, bkReason)
					d.mu.Lock()
					if cur, exists := d.bots[botID]; exists {
						cur.LastRunAt = time.Now().UTC().Unix()
						cur.LastPrice = lastPrice
						cur.LastSignal = "CLOSE"
						cur.LastReason = msg
						cur.LastNoTradeCategory = "ORDER_ERROR"
						cur.LastNoTradeDetail = bkReason
						cur.LastError = bkReason
						bot = *cur
					}
					d.mu.Unlock()
					d.persistBots()
					return bot, nil
				}
				stopDesc := fmt.Sprintf("防亏本金保护线触发平仓 (现价 %.4f <= 保护线 %.4f)", lastPrice, nextTrailingStop)
				if shieldNote != "" {
					stopDesc = fmt.Sprintf("%s触发平仓 (现价 %.4f <= %.4f)", shieldNote, lastPrice, nextTrailingStop)
				}
				ordType, ordPx := cnClampedOrderSpec(bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, lastPrice, q.PrevClose)
				ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_ts_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideSell,
					Type:          ordType,
					Quantity:      sellQty,
					Price:         ordPx,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        stopDesc,
					ReduceOnly:    true,
				})
				if oerr == nil {
					d.clearOrderErrorBackoff(botID, bot.BrokerID)
					d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell)
					now := time.Now().UTC()
					dayKey := market.CurrentTradingDayKey(now)
					soldAll := sellQty >= curQty-1e-6 && (ord.Status == types.OrderFilled || ord.FilledQty >= sellQty-1e-6)
					d.mu.Lock()
					d.stoppedDay[botID] = dayKey
					d.stoppedDay[sKey] = dayKey
					if cur, exists := d.bots[botID]; exists {
						resetDailyTelemetryIfNeeded(cur, dayKey)
						cur.CyclesRun++
						cur.TodayOpenCycles++
						cur.TodaySellSignals++
						cur.TodayOrdersPlaced++
						cur.TradesExecuted++
						cur.LastRunAt = now.Unix()
						cur.LastPrice = lastPrice
						cur.StoppedDay = dayKey
						cur.LastExitBarTimestamp = lastBarTS
						// Only clear trailing stop once the ENTIRE position is confirmed sold (keep protecting partial T+1 remainder!)
						if soldAll {
							cur.TrailingStopPrice = 0
						} else {
							cur.TrailingStopPrice = nextTrailingStop
						}
						cur.LastSignal = "CLOSE"
						cur.LastReason = stopDesc
						cur.LastNoTradeCategory = "TRADED"
						cur.LastNoTradeDetail = stopDesc
						cur.LastError = ""
						bot = *cur
					}
					d.mu.Unlock()
					d.persistBots()
					freshAcct, aerr := ad.GetAccount(readCtx)
					freshPos, fperr := ad.GetPositions(readCtx)
					if !isPaper && aerr == nil && fperr == nil && ad.Profile().Mode != "live_sync" {
						d.brokers.CacheLivePortfolio(bot.BrokerID, &freshAcct, freshPos)
					}
					if d.onEvent != nil {
						d.onEvent("bots", d.ListBots())
						if aerr == nil {
							d.onEvent("account", freshAcct)
						}
						if fperr == nil {
							d.onEvent("positions", freshPos)
						}
						d.onEvent("orders", d.store.Snapshot().Orders)
					}
					return bot, nil
				} else {
					d.recordOrderErrorBackoff(botID, bot.BrokerID, oerr)
					d.recordBotErrCat(botID, "ORDER_ERROR", fmt.Sprintf("止损平仓触发但下单受阻：%v", oerr), false)
					return bot, oerr
				}
			}
		}
	} else if !isClosedLive && curQty < -1e-8 && nextTrailingStop > 0 && lastPrice >= nextTrailingStop {
		if d.canExecuteBotOrder(botID) && d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy, 45) {
			if waitSec, bkReason := d.checkOrderErrorBackoff(ctx, botID, bot.BrokerID); waitSec > 0 {
				msg := fmt.Sprintf("空头止损平仓触发 · 上次下单受阻，自动冷静等待复测（剩余 %d 秒）：%s", waitSec, bkReason)
				d.mu.Lock()
				if cur, exists := d.bots[botID]; exists {
					cur.LastRunAt = time.Now().UTC().Unix()
					cur.LastPrice = lastPrice
					cur.LastSignal = "CLOSE"
					cur.LastReason = msg
					cur.LastNoTradeCategory = "ORDER_ERROR"
					cur.LastNoTradeDetail = bkReason
					cur.LastError = bkReason
					bot = *cur
				}
				d.mu.Unlock()
				d.persistBots()
				return bot, nil
			}
			ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
				ClientOrderID: fmt.Sprintf("qp_ts_%d", time.Now().UnixNano()),
				BrokerID:      bot.BrokerID,
				Symbol:        bot.Symbol,
				Market:        bot.Market,
				Side:          types.SideBuy,
				Type:          types.OrderMarket,
				Quantity:      -curQty,
				Price:         lastPrice,
				StrategyID:    bot.StrategyID,
				BotID:         bot.ID,
				Reason:        fmt.Sprintf("空头动态棘轮止损触发 (现价 %.4f >= 保护线 %.4f)", lastPrice, nextTrailingStop),
				ReduceOnly:    true,
			})
			if oerr == nil {
				d.clearOrderErrorBackoff(botID, bot.BrokerID)
				d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy)
				now := time.Now().UTC()
				dayKey := market.CurrentTradingDayKey(now)
				d.mu.Lock()
				d.stoppedDay[botID] = dayKey
				d.stoppedDay[sKey] = dayKey
				if cur, exists := d.bots[botID]; exists {
					resetDailyTelemetryIfNeeded(cur, dayKey)
					cur.CyclesRun++
					cur.TodayOpenCycles++
					cur.TodaySellSignals++
					cur.TodayOrdersPlaced++
					cur.TradesExecuted++
					cur.LastRunAt = now.Unix()
					cur.LastPrice = lastPrice
					cur.StoppedDay = dayKey
					cur.LastExitBarTimestamp = lastBarTS
					if ord.Status == types.OrderFilled || ord.FilledQty >= -curQty-1e-6 {
						cur.TrailingStopPrice = 0
					} else {
						cur.TrailingStopPrice = nextTrailingStop
					}
					cur.LastSignal = "CLOSE"
					cur.LastReason = fmt.Sprintf("空头动态棘轮保护线触发平空 (%.4f >= %.4f)", lastPrice, nextTrailingStop)
					cur.LastNoTradeCategory = "TRADED"
					cur.LastNoTradeDetail = cur.LastReason
					cur.LastError = ""
					bot = *cur
				}
				d.mu.Unlock()
				d.persistBots()
				freshAcct, aerr := ad.GetAccount(readCtx)
				freshPos, fperr := ad.GetPositions(readCtx)
				if !isPaper && aerr == nil && fperr == nil && ad.Profile().Mode != "live_sync" {
					d.brokers.CacheLivePortfolio(bot.BrokerID, &freshAcct, freshPos)
				}
				if d.onEvent != nil {
					d.onEvent("bots", d.ListBots())
					if aerr == nil {
						d.onEvent("account", freshAcct)
					}
					if fperr == nil {
						d.onEvent("positions", freshPos)
					}
					d.onEvent("orders", d.store.Snapshot().Orders)
				}
				return bot, nil
			} else {
				d.recordOrderErrorBackoff(botID, bot.BrokerID, oerr)
				d.recordBotErrCat(botID, "ORDER_ERROR", fmt.Sprintf("空头止损平仓触发但下单受阻：%v", oerr), false)
				return bot, oerr
			}
		}
	}

	// Persist any ratcheted or recalibrated TrailingStopPrice BEFORE strategy/AI evaluation
	// so downstream script errors or AI timeouts never lose a profit-lock ratchet!
	if math.Abs(nextTrailingStop-bot.TrailingStopPrice) > 1e-9 {
		d.mu.Lock()
		if cur, exists := d.bots[botID]; exists {
			cur.TrailingStopPrice = nextTrailingStop
		}
		d.mu.Unlock()
		d.persistBots()
		bot.TrailingStopPrice = nextTrailingStop
	}

	// Resolve strategy evaluator (built-in or custom JS/Python script)
	sig, evalErr := d.evaluateStrategy(ctx, bot, bars, curWeight)
	if evalErr != nil {
		d.recordBotErrCat(botID, "DATA_ERROR", evalErr.Error(), isClosedLive)
		return bot, evalErr
	}

	// Optional AI Decision Brain Fusion
	var aiDec *types.AIDecision
	aiCfg := d.brain.Config()
	if bot.UseAI && aiCfg.Enabled && aiCfg.Mode != "off" {
		dec, _ := d.brain.Evaluate(ctx, ai.DecisionInput{
			Symbol:         bot.Symbol,
			Market:         bot.Market,
			Price:          lastPrice,
			ChangePct:      q.ChangePct,
			QuantSignal:    sig,
			PositionWeight: curWeight,
			Equity:         acct.Equity,
			DrawdownPct:    acct.DrawdownPct,
			RiskLevel:      bot.RiskLevel,
			RecentBars:     bars,
		})
		aiDec = &dec
		sig = d.brain.FuseSignal(sig, dec)
	}
	// Strictly align live sizing & stop-loss with the backtest-audited ApplyExtremeRiskGovernor (zero post-governor override!)
	sig = strategy.ApplyExtremeRiskGovernor(sig, bot.RiskLevel, curWeight, acct.DrawdownPct)

	// If exchange is currently CLOSED: arm next-open plan ONCE and enter silent sleep until opening bell!
	if isClosedLive {
		planSig := "PLAN_HOLD"
		planDesc := fmt.Sprintf("🌙 休市智能休眠（不巡检不打扰）· 已预约%s自动唤醒：空仓护盾观察，开盘后捕捉高胜率买点", sess.NextOpenLabel)
		if curQty > 1e-8 && (sig.Action == "CLOSE" || sig.Action == "SELL") {
			planSig = "PLAN_SELL"
			planDesc = fmt.Sprintf("🌙 休市智能休眠（不巡检不打扰）· 已预约%s自动卖出锁定收益（%s）", sess.NextOpenLabel, plainSignalText(sig.Reason))
		} else if curQty > 1e-8 {
			planSig = "PLAN_HOLD"
			planDesc = fmt.Sprintf("🌙 休市智能休眠（不巡检不打扰）· 已预约%s自动守护持仓（保护止损线 %.3f）", sess.NextOpenLabel, nextTrailingStop)
		} else if sig.Action == "BUY" {
			planSig = "PLAN_BUY"
			planDesc = fmt.Sprintf("🌙 休市智能休眠（不巡检不打扰）· 已预约%s自动逢低买入（限价防追高 %.3f，止损保护 -%.1f%%）",
				sess.NextOpenLabel, lastPrice*1.038, math.Max(3.5, sig.StopLossPct*100))
		}
		now := time.Now().UTC().Unix()
		d.mu.Lock()
		if cur, exists := d.bots[botID]; exists {
			cur.LastRunAt = now
			cur.LastPrice = lastPrice
			cur.TrailingStopPrice = nextTrailingStop
			cur.LastSignal = planSig
			cur.LastReason = planDesc
			cur.LastNoTradeCategory = "MARKET_CLOSED"
			cur.LastNoTradeDetail = planDesc
			cur.LastError = ""
			d.closedPlanBuilt[botID] = closedPlanKey(sess, cur)
			bot = *cur
		}
		d.mu.Unlock()
		d.persistBots()
		if d.onEvent != nil {
			d.onEvent("bots", d.ListBots())
		}
		return bot, nil
	}

	rawAction := sig.Action
	shieldBlocked := false
	skipCategory := ""
	skipDetail := ""

	// Anti-Loss Shield #3, #4, #5 & #6 on live BUY entries:
	//  - Opening-bell 90s call-auction noise shield (09:30:00–09:31:30 CST for CN/HK BUY only; stop-loss SELLs still run at 09:30:00!)
	//  - Same-day post-stop-loss cooldown (bot-level AND symbol-level — survives bot recreation!)
	//  - Same-bar re-entry churn guard (never buy back on the exact same K-line bar after exiting!)
	//  - Opening/intraday A-share chase-high veto (+4.2% main board / +6.5% 20cm board)
	if sig.Action == "BUY" && curQty <= 1e-8 {
		nowUTC := time.Now().UTC()
		todayKey := market.CurrentTradingDayKey(nowUTC)
		d.mu.RLock()
		stoppedBot := d.stoppedDay[botID]
		stoppedSym := d.stoppedDay[sKey]
		d.mu.RUnlock()
		if market.IsInOpeningNoiseWindow(bot.Market, nowUTC) {
			shieldBlocked = true
			sig.Action = "HOLD"
			sig.TargetWeight = 0
			sig.Reason = "🛡️ 开盘90秒集合竞价稳态保护：等待 09:31:30 价格稳定后自动逢低买入（止损单不受影响）"
		} else if stoppedBot == todayKey || stoppedSym == todayKey {
			shieldBlocked = true
			sig.Action = "HOLD"
			sig.TargetWeight = 0
			sig.Reason = "🛡️ 防亏冷静期：该标的今日已触发止损离场，当日暂停重复买入，明日开盘自动恢复"
		} else if lastBarTS > 0 && bot.LastExitBarTimestamp == lastBarTS {
			shieldBlocked = true
			sig.Action = "HOLD"
			sig.TargetWeight = 0
			sig.Reason = "🛡️ 防同周期反复磨损：本根K线刚完成平仓，等待下一根新K线确认后再评估建仓"
		} else if bot.Market == types.MarketCNStock && q.ChangePct > 0 {
			lowSym := strings.ToLower(botCanon)
			chaseLimit := 4.2
			if risk.CNBoardLimitPct(lowSym) >= 0.19 {
				chaseLimit = 6.5
			}
			if q.ChangePct >= chaseLimit {
				shieldBlocked = true
				sig.Action = "HOLD"
				sig.TargetWeight = 0
				sig.Reason = fmt.Sprintf("🛡️ 防追高护盾：当前已大涨 +%.2f%%，为防高开回落受 T+1 限制被套，放弃追高等待回踩", q.ChangePct)
			}
		}
		if shieldBlocked {
			skipCategory = "RISK_OR_SHIELD"
			skipDetail = sig.Reason
		}
	}

	executed := false
	exitedOnBar := false
	orderErrMsg := ""
	orderBackoffWait := int64(0)
	orderBackoffReason := ""
	rcfg := d.guardian.Config()
	allowShort := (bot.Market == types.MarketForex || bot.Market == types.MarketCrypto) && rcfg.AllowShortSelling
	isMTLot := bot.Market == types.MarketForex && (strings.EqualFold(bot.BrokerID, "mt4") || strings.EqualFold(bot.BrokerID, "mt5"))

	handleOrderErr := func(oerr error) {
		if oerr == nil {
			return
		}
		orderErrMsg = oerr.Error()
		d.recordOrderErrorBackoff(botID, bot.BrokerID, oerr)
		if elevErr, isElev := broker.AsElevationRequired(oerr); isElev && d.onEvent != nil {
			d.onEvent("privilegeRequired", map[string]any{
				"needsElevation": true,
				"target":         elevErr.Target,
				"reason":         elevErr.Reason,
				"source":         "autopilot_order",
			})
		}
	}

	if sig.Action == "BUY" || sig.Action == "CLOSE" || sig.Action == "SELL" || sig.Action == "SHORT" {
		if waitSec, bkReason := d.checkOrderErrorBackoff(ctx, botID, bot.BrokerID); waitSec > 0 {
			orderBackoffWait = waitSec
			orderBackoffReason = bkReason
			actCN := "买入"
			switch sig.Action {
			case "CLOSE", "SELL":
				actCN = "卖出"
			case "SHORT":
				actCN = "避险平多/做空"
			}
			sig.Reason = fmt.Sprintf("策略触发%s · 上次下单受阻，自动冷静等待复测（剩余 %d 秒；点「立即检查」可立即重试）", actCN, waitSec)
		}
	}

	if orderBackoffWait == 0 {
		switch sig.Action {
		case "BUY":
			if !d.canExecuteBotOrder(botID) {
				break
			}
			if !d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy, 60) {
				sig.Reason = "🛡️ 防重复委托锁：存在近期已提交或未成交委托，等待券商回报同步，绝不重复买入"
				skipCategory = "RISK_OR_SHIELD"
				skipDetail = sig.Reason
				break
			}
			if curQty < -1e-8 {
				coverQty := -curQty
				if ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideBuy,
					Type:          types.OrderMarket,
					Quantity:      coverQty,
					Price:         lastPrice,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        "平空翻多: " + sig.Reason,
					ReduceOnly:    true,
				}); oerr == nil {
					d.clearOrderErrorBackoff(botID, bot.BrokerID)
					d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy)
					executed = true
					if ord.Status == types.OrderFilled || ord.FilledQty >= coverQty-1e-6 {
						curQty = 0
						nextTrailingStop = 0
					}
				} else {
					handleOrderErr(oerr)
				}
			}
			eqBase := acct.Equity
			if eqBase <= 0 {
				eqBase = budget
			}
			ordType, ordPx := cnClampedOrderSpec(bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy, lastPrice, q.PrevClose)
			sizingPx := lastPrice
			if ordType == types.OrderLimit && ordPx > sizingPx {
				sizingPx = ordPx
			}
			sizingUnit := types.BotUnitNotional(bot.Market, bot.Symbol, bot.BrokerID, sizingPx)
			if sizingUnit <= 0 {
				sizingUnit = sizingPx
			}
			borrowableIdle, accountDeployRemain, totalInvestedVal := d.computeIdleBorrowPool(botID, bot.BrokerID, positions, eqBase)
			buyPlan := computeDynamicBuyPlan(
				bot.Market, bot.Symbol, bot.BrokerID,
				sig.TargetWeight, budget, borrowableIdle, accountDeployRemain, totalInvestedVal,
				curQty, unitNotional, sizingUnit,
				acct.BuyingPower, eqBase, rcfg.MaxSingleOrderPct, rcfg.MaxSymbolExposurePct, isMTLot,
			)
			shouldPlaceBuy := buyPlan.Qty > 0 && (curQty <= 1e-8 || buyPlan.DeltaVal > budget*0.03)
			if orderErrMsg == "" && shouldPlaceBuy && d.canExecuteBotOrder(botID) {
				if buyPlan.AdjustNote != "" {
					sig.Reason = sig.Reason + " · " + buyPlan.AdjustNote
				}
				var sl, tp float64
				if sig.StopLossPct > 0 {
					sl = lastPrice * (1.0 - sig.StopLossPct)
				}
				if sig.TakeProfitPct > 0 {
					tp = lastPrice * (1.0 + sig.TakeProfitPct)
				}
				aiSummary := ""
				if aiDec != nil {
					aiSummary = aiDec.Reasoning
				}
				ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideBuy,
					Type:          ordType,
					Quantity:      buyPlan.Qty,
					Price:         ordPx,
					StopLoss:      sl,
					TakeProfit:    tp,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        sig.Reason,
					AISummary:     aiSummary,
				})
				if oerr == nil {
					d.clearOrderErrorBackoff(botID, bot.BrokerID)
					d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy)
					executed = true
					if buyPlan.BorrowedIdle > 10 || buyPlan.ToppedUp1Lot {
						d.syncDynamicBorrowedBudgets(botID, bot.BrokerID, curQty*unitNotional+buyPlan.Qty*sizingUnit, positions)
						if buyPlan.AdjustNote != "" {
							d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("[%s] %s", bot.Symbol, buyPlan.AdjustNote),
								fmt.Sprintf("qty=%.2f borrowed=%.0f toppedUp=%v", buyPlan.Qty, buyPlan.BorrowedIdle, buyPlan.ToppedUp1Lot))
						}
					}
					// Anchor trailing stop to real AvgFillPrice when available!
					anchorPx := lastPrice
					if ord.AvgFillPrice > 0 {
						anchorPx = ord.AvgFillPrice
					}
					if sig.StopLossPct > 0 {
						filledSL := anchorPx * (1.0 - sig.StopLossPct)
						if filledSL > nextTrailingStop {
							nextTrailingStop = filledSL
						}
					}
				} else {
					handleOrderErr(oerr)
				}
			} else if orderErrMsg == "" && curQty > 1e-8 {
				skipCategory = "HOLDING_PROTECT"
				skipDetail = "已按目标仓位满配持有，继续移动止盈保护，暂无需加仓"
				if sig.StopLossPct > 0 {
					candSL := lastPrice * (1.0 - sig.StopLossPct)
					if candSL > nextTrailingStop {
						nextTrailingStop = candSL
					}
				}
			} else if orderErrMsg == "" {
				// NEVER silently drop a BUY signal when even dynamic borrowing cannot afford 1 minimum lot!
				skipCategory = "INSUFFICIENT_LOT"
				switch buyPlan.CapCause {
				case "RISK_CAP":
					skipDetail = fmt.Sprintf("策略触发买点，但 %s 约需 ¥%.0f，超过当前风控单笔/单票上限（¥%.0f），为严守本金风控暂未下单；可切换进取档或换低价 ETF",
						buyPlan.LotLabel, buyPlan.MinLotCost, math.Max(0, buyPlan.MaxAllowed))
				case "DEPLOY_CAP":
					skipDetail = fmt.Sprintf("策略触发买点，但账户已有持仓接近当前档位总仓位上限（剩余可用额度不足 %s ¥%.0f），暂不加仓以免超配",
						buyPlan.LotLabel, buyPlan.MinLotCost)
				default:
					skipDetail = fmt.Sprintf("策略触发买点，已尝试动态调配账户闲置资金，但总可用买力仍不足买入 %s（约需 ¥%.0f，当前最大可配 ¥%.0f），已跳过下单以免废单",
						buyPlan.LotLabel, buyPlan.MinLotCost, math.Max(0, buyPlan.MaxAllowed))
				}
				sig.Reason = skipDetail
				d.appendThrottledBotAudit(botID, "INSUFFICIENT_LOT", "WARN", fmt.Sprintf("[%s] %s", bot.Symbol, skipDetail))
			}
		case "CLOSE", "SELL":
			if !d.canExecuteBotOrder(botID) {
				break
			}
			if curQty > 1e-8 {
				if !d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, 45) {
					sig.Reason = "🛡️ 防重复委托锁：45 秒内已有未完成卖出委托，等待券商回报同步"
					break
				}
				sellQty := curQty
				if sig.Action == "SELL" && sig.TargetWeight > 0.02 && unitNotional > 0 {
					keepQty := (budget * sig.TargetWeight) / unitNotional
					if keepQty < curQty {
						sellQty = curQty - keepQty
						switch bot.Market {
						case types.MarketCNStock:
							sellQty = math.Floor(sellQty/100.0) * 100.0
						case types.MarketHKStock:
							if sellQty >= 100 {
								sellQty = math.Floor(sellQty/100.0) * 100.0
							} else {
								sellQty = math.Floor(sellQty)
							}
						case types.MarketUSStock:
							sellQty = math.Floor(sellQty)
						case types.MarketForex:
							if isMTLot {
								sellQty = math.Floor(sellQty*100.0) / 100.0
							}
						}
					} else {
						sellQty = 0
					}
				}
				if bot.Market == types.MarketCNStock && sellQty >= availQty {
					// A-share odd-lot rule: selling ALL available shares (including e.g. 150 or 50 odd-lot shares) is 100% valid!
					sellQty = availQty
				}
				if sellQty <= 1e-8 && bot.Market == types.MarketCNStock && curQty > 0 && availQty <= 1e-8 {
					sig.Reason = "触发卖出信号，受 A 股 T+1 规则限制（今日买入明日可卖），明日开盘自动执行"
					skipCategory = "RISK_OR_SHIELD"
					skipDetail = sig.Reason
				}
				if sellQty > 1e-8 {
					ordType, ordPx := cnClampedOrderSpec(bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, lastPrice, q.PrevClose)
					ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
						ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
						BrokerID:      bot.BrokerID,
						Symbol:        bot.Symbol,
						Market:        bot.Market,
						Side:          types.SideSell,
						Type:          ordType,
						Quantity:      sellQty,
						Price:         ordPx,
						StrategyID:    bot.StrategyID,
						BotID:         bot.ID,
						Reason:        sig.Reason,
						ReduceOnly:    true,
					})
					if oerr == nil {
						d.clearOrderErrorBackoff(botID, bot.BrokerID)
						d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell)
						executed = true
						exitedOnBar = true
						if sellQty >= curQty-1e-6 && (ord.Status == types.OrderFilled || ord.FilledQty >= sellQty-1e-6) {
							nextTrailingStop = 0
						}
					} else {
						handleOrderErr(oerr)
					}
				}
			} else if curQty < -1e-8 && sig.Action == "CLOSE" {
				if !d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy, 45) {
					sig.Reason = "🛡️ 防重复委托锁：45 秒内已有平空回补委托，等待券商回报同步"
					skipCategory = "RISK_OR_SHIELD"
					skipDetail = sig.Reason
					break
				}
				coverQty := -curQty
				ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideBuy,
					Type:          types.OrderMarket,
					Quantity:      coverQty,
					Price:         lastPrice,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        "平空回补: " + sig.Reason,
					ReduceOnly:    true,
				})
				if oerr == nil {
					d.clearOrderErrorBackoff(botID, bot.BrokerID)
					d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideBuy)
					executed = true
					exitedOnBar = true
					if ord.Status == types.OrderFilled || ord.FilledQty >= coverQty-1e-6 {
						nextTrailingStop = 0
					}
				} else {
					handleOrderErr(oerr)
				}
			}
		case "SHORT":
			if !d.canExecuteBotOrder(botID) {
				break
			}
			if curQty > 1e-8 {
				if !d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, 45) {
					sig.Reason = "🛡️ 防重复委托锁：45 秒内已有避险平多委托，等待券商回报同步"
					skipCategory = "RISK_OR_SHIELD"
					skipDetail = sig.Reason
					break
				}
				sellQty := curQty
				if bot.Market == types.MarketCNStock {
					sellQty = math.Min(curQty, availQty)
				}
				if sellQty <= 1e-8 && bot.Market == types.MarketCNStock && availQty <= 1e-8 {
					sig.Reason = "触发避险平多信号，受 A 股 T+1 规则限制，明日开盘自动执行"
					skipCategory = "RISK_OR_SHIELD"
					skipDetail = sig.Reason
					break
				}
				if sellQty > 1e-8 {
					ordType, ordPx := cnClampedOrderSpec(bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, lastPrice, q.PrevClose)
					ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
						ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
						BrokerID:      bot.BrokerID,
						Symbol:        bot.Symbol,
						Market:        bot.Market,
						Side:          types.SideSell,
						Type:          ordType,
						Quantity:      sellQty,
						Price:         ordPx,
						StrategyID:    bot.StrategyID,
						BotID:         bot.ID,
						Reason:        "避险平多: " + sig.Reason,
						ReduceOnly:    true,
					})
					if oerr == nil {
						d.clearOrderErrorBackoff(botID, bot.BrokerID)
						d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell)
						executed = true
						exitedOnBar = true
						if sellQty >= curQty-1e-6 && (ord.Status == types.OrderFilled || ord.FilledQty >= sellQty-1e-6) {
							curQty = 0
							nextTrailingStop = 0
						}
					} else {
						handleOrderErr(oerr)
					}
				}
			}
			if orderErrMsg == "" && allowShort && d.canSubmitLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell, 60) {
				targetW := math.Min(0.88, math.Max(0.08, math.Abs(sig.TargetWeight)))
				curShortVal := math.Max(0, -curQty*unitNotional)
				deltaVal := budget*targetW - curShortVal
				if deltaVal > budget*0.03 && curShortVal+deltaVal <= budget*0.92 && unitNotional > 0 {
					rawShort := deltaVal / unitNotional
					var shortQty float64
					if isMTLot {
						shortQty = math.Floor(rawShort*100.0) / 100.0
					} else {
						shortQty = math.Round(rawShort*10000) / 10000
					}
					if shortQty > 0 {
						var sl, tp float64
						if sig.StopLossPct > 0 {
							sl = lastPrice * (1.0 + sig.StopLossPct)
						}
						if sig.TakeProfitPct > 0 {
							tp = lastPrice * (1.0 - sig.TakeProfitPct)
						}
						aiSummary := ""
						if aiDec != nil {
							aiSummary = aiDec.Reasoning
						}
						ord, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
							ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
							BrokerID:      bot.BrokerID,
							Symbol:        bot.Symbol,
							Market:        bot.Market,
							Side:          types.SideSell,
							Type:          types.OrderMarket,
							Quantity:      shortQty,
							Price:         lastPrice,
							StopLoss:      sl,
							TakeProfit:    tp,
							StrategyID:    bot.StrategyID,
							BotID:         bot.ID,
							Reason:        "[双向做空] " + sig.Reason,
							AISummary:     aiSummary,
						})
						if oerr == nil {
							d.clearOrderErrorBackoff(botID, bot.BrokerID)
							d.recordLiveOrder(botID, bot.BrokerID, bot.Symbol, bot.Market, types.SideSell)
							executed = true
							anchorPx := lastPrice
							if ord.AvgFillPrice > 0 {
								anchorPx = ord.AvgFillPrice
							}
							if sig.StopLossPct > 0 {
								filledSL := anchorPx * (1.0 + sig.StopLossPct)
								if nextTrailingStop == 0 || filledSL < nextTrailingStop {
									nextTrailingStop = filledSL
								}
							}
						} else {
							handleOrderErr(oerr)
						}
					}
				} else if curQty < -1e-8 && sig.StopLossPct > 0 {
					candSL := lastPrice * (1.0 + sig.StopLossPct)
					if nextTrailingStop == 0 || candSL < nextTrailingStop {
						nextTrailingStop = candSL
					}
				}
			}
		case "HOLD":
			if sig.StopLossPct > 0 {
				if curQty > 1e-8 {
					candSL := lastPrice * (1.0 - sig.StopLossPct)
					if candSL > nextTrailingStop {
						nextTrailingStop = candSL
					}
				} else if curQty < -1e-8 {
					candSL := lastPrice * (1.0 + sig.StopLossPct)
					if nextTrailingStop == 0 || candSL < nextTrailingStop {
						nextTrailingStop = candSL
					}
				}
			}
		}
	}

	nowTime := time.Now().UTC()
	now := nowTime.Unix()
	todayKey := market.CurrentTradingDayKey(nowTime)
	plainWhy := PlainSignalReason(sig.Reason)
	d.mu.Lock()
	if cur, exists := d.bots[botID]; exists {
		resetDailyTelemetryIfNeeded(cur, todayKey)
		cur.CyclesRun++
		cur.TodayOpenCycles++
		switch rawAction {
		case "BUY":
			cur.TodayBuySignals++
		case "SELL", "CLOSE", "SHORT":
			cur.TodaySellSignals++
		default:
			cur.TodayHoldCycles++
		}
		cur.LastRunAt = now
		cur.LastPrice = lastPrice
		cur.TrailingStopPrice = nextTrailingStop
		cur.LastSignal = sig.Action
		cur.LastReason = plainWhy
		cur.LastAIDecision = aiDec
		if orderBackoffWait > 0 {
			if orderBackoffReason != "" {
				cur.LastError = orderBackoffReason
			}
		} else {
			cur.LastError = orderErrMsg
		}
		if exitedOnBar {
			cur.LastExitBarTimestamp = lastBarTS
		}
		switch {
		case executed:
			cur.TradesExecuted++
			cur.TodayOrdersPlaced++
			cur.LastNoTradeCategory = "TRADED"
			cur.LastNoTradeDetail = "已自动提交委托：" + plainWhy
		case orderErrMsg != "":
			cur.TodayErrorCycles++
			cur.LastNoTradeCategory = "ORDER_ERROR"
			cur.LastNoTradeDetail = orderErrMsg
			cur.LastIssueAt = now
			cur.LastIssueReason = orderErrMsg
		case orderBackoffWait > 0:
			cur.LastNoTradeCategory = "ORDER_ERROR"
			if orderBackoffReason != "" {
				cur.LastNoTradeDetail = orderBackoffReason
				cur.LastIssueReason = orderBackoffReason
			} else {
				cur.LastNoTradeDetail = plainWhy
			}
		case shieldBlocked || skipCategory == "RISK_OR_SHIELD" || skipCategory == "INSUFFICIENT_LOT":
			cur.TodaySkippedCycles++
			if skipCategory == "" {
				skipCategory = "RISK_OR_SHIELD"
			}
			if skipDetail == "" {
				skipDetail = plainWhy
			}
			cur.LastNoTradeCategory = skipCategory
			cur.LastNoTradeDetail = skipDetail
			cur.LastIssueAt = now
			cur.LastIssueReason = skipDetail
		case skipCategory == "HOLDING_PROTECT" || curQty > 1e-8:
			cur.LastNoTradeCategory = "HOLDING_PROTECT"
			if skipDetail != "" {
				cur.LastNoTradeDetail = skipDetail
			} else {
				cur.LastNoTradeDetail = "持仓守护中：" + plainWhy
			}
		default:
			cur.LastNoTradeCategory = "WAITING_SIGNAL"
			cur.LastNoTradeDetail = plainWhy
		}
		bot = *cur
	}
	d.mu.Unlock()
	d.persistBots()

	if executed {
		freshAcct, aerr := ad.GetAccount(readCtx)
		freshPos, fperr := ad.GetPositions(readCtx)
		if !isPaper && aerr == nil && fperr == nil && ad.Profile().Mode != "live_sync" {
			d.brokers.CacheLivePortfolio(bot.BrokerID, &freshAcct, freshPos)
		}
		if d.onEvent != nil {
			d.onEvent("bots", d.ListBots())
			if aerr == nil {
				d.onEvent("account", freshAcct)
			}
			if fperr == nil {
				d.onEvent("positions", freshPos)
			}
			d.onEvent("orders", d.store.Snapshot().Orders)
		}
	} else if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
	}
	return bot, nil
}

func (d *Daemon) evaluateStrategy(ctx context.Context, bot types.BotInstance, bars []types.Bar, curWeight float64) (types.Signal, error) {
	if strings.HasPrefix(bot.StrategyID, "fusion:") || bot.StrategyID == "symbol_apex_fusion" {
		targetSym := bot.Symbol
		if strings.HasPrefix(bot.StrategyID, "fusion:") {
			if raw := strings.TrimPrefix(bot.StrategyID, "fusion:"); raw != "" {
				targetSym = raw
			}
		}
		spec := strategy.ResolveSymbolFusionSpec(targetSym, bot.DisplayName, bot.Market, bars)
		return strategy.EvalSymbolApexFusion(spec, bars, bot.RiskLevel, curWeight), nil
	}
	if strings.HasPrefix(bot.StrategyID, "custom:") {
		scriptID := strings.TrimPrefix(bot.StrategyID, "custom:")
		snap := d.store.Snapshot()
		for _, sc := range snap.CustomScripts {
			if sc.ID == scriptID {
				if sc.Language == "python" {
					return strategy.RunPythonStrategySingle(ctx, sc.Code, bars, bot.RiskLevel, curWeight)
				}
				ev, err := strategy.BuildJSEvaluator(sc.Code)
				if err != nil {
					return types.Signal{}, err
				}
				return ev(bars, bot.RiskLevel, curWeight), nil
			}
		}
		return types.Signal{}, fmt.Errorf("未找到自定义脚本: %s", scriptID)
	}
	builtin, ok := strategy.FindBuiltin(bot.StrategyID)
	if !ok {
		return types.Signal{}, fmt.Errorf("未知策略ID: %s", bot.StrategyID)
	}
	return builtin.Eval(bars, bot.RiskLevel, curWeight), nil
}

func resetDailyTelemetryIfNeeded(b *types.BotInstance, dayKey string) {
	if b.TelemetryDay == dayKey {
		return
	}
	b.TelemetryDay = dayKey
	b.TodayOpenCycles = 0
	b.TodayHoldCycles = 0
	b.TodayBuySignals = 0
	b.TodaySellSignals = 0
	b.TodaySkippedCycles = 0
	b.TodayErrorCycles = 0
	b.TodayOrdersPlaced = 0
	b.LastIssueAt = 0
	b.LastIssueReason = ""
}

func (d *Daemon) appendThrottledBotAudit(botID, category, level, msg string) {
	now := time.Now().UTC().Unix()
	key := botID + "|" + category
	d.mu.Lock()
	last := d.lastAuditErrAt[key]
	if now-last < 600 {
		d.mu.Unlock()
		return
	}
	d.lastAuditErrAt[key] = now
	d.mu.Unlock()
	d.store.AppendAudit(level, "BOT", msg, category)
}

func (d *Daemon) recordBotErr(botID, msg string) {
	d.recordBotErrCat(botID, "ORDER_ERROR", msg, false)
}

func (d *Daemon) recordBotErrCat(botID, category, msg string, isClosedLive bool) {
	nowTime := time.Now().UTC()
	now := nowTime.Unix()
	todayKey := market.CurrentTradingDayKey(nowTime)
	sym := ""
	d.mu.Lock()
	if b, ok := d.bots[botID]; ok {
		sym = b.Symbol
		b.LastError = msg
		b.LastRunAt = now
		b.LastNoTradeCategory = category
		b.LastNoTradeDetail = msg
		if !isClosedLive {
			resetDailyTelemetryIfNeeded(b, todayKey)
			b.TodayOpenCycles++
			b.TodayErrorCycles++
			b.LastIssueAt = now
			b.LastIssueReason = msg
		}
	}
	d.mu.Unlock()
	if !isClosedLive {
		d.appendThrottledBotAudit(botID, category, "ERROR", fmt.Sprintf("[%s] %s", sym, msg))
	}
	d.persistBots()
	if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
	}
}

func (d *Daemon) persistBots() {
	list := d.ListBots()
	_ = d.store.Update(func(st *store.PersistedState) {
		st.Bots = list
	})
}
