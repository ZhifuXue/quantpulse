package autopilot

import (
	"context"
	"fmt"
	"log"
	"math"
	"runtime/debug"
	"strings"
	"sync"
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

	bots     map[string]*types.BotInstance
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
		store:    st,
		router:   router,
		brokers:  brokers,
		guardian: guardian,
		brain:    brain,
		bots:     make(map[string]*types.BotInstance),
		stopCh:   make(chan struct{}),
		onEvent:  onEvent,
	}
	snap := st.Snapshot()
	for i := range snap.Bots {
		b := snap.Bots[i]
		d.bots[b.ID] = &b
	}
	return d
}

func (d *Daemon) Start() {
	go func() {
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

func (d *Daemon) Stop() {
	d.stopOnce.Do(func() {
		close(d.stopCh)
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

	d.mu.Lock()
	d.bots[bot.ID] = bot
	d.mu.Unlock()
	d.persistBots()
	d.store.AppendAudit("INFO", "BOT", fmt.Sprintf("新建全托管机器人：%s (%s @ %s, %s/%ds)", bot.Name, bot.Symbol, bot.BrokerID, bot.Interval, bot.PollIntervalSec), "")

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
		}(bot.ID)
	}
	return *bot, nil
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

// PauseBotsForSymbol pauses any running bot watching a specific symbol (called when user manually sells/closes a holding).
func (d *Daemon) PauseBotsForSymbol(brokerID, symbol string) int {
	sym := strings.ToLower(strings.TrimSpace(symbol))
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	paused := 0
	d.mu.Lock()
	for _, b := range d.bots {
		if b.Status == "running" && strings.EqualFold(b.Symbol, sym) && (bid == "" || strings.EqualFold(b.BrokerID, bid)) {
			b.Status = "paused"
			b.LastReason = "用户手动平仓，已自动暂停该股托管防止重复买入"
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

func (d *Daemon) runAllActive() {
	if d.guardian.Config().KillSwitchActive {
		return
	}
	nowUnix := time.Now().UTC().Unix()
	d.mu.RLock()
	var ids []string
	for id, b := range d.bots {
		if b.Status != "running" {
			continue
		}
		cadence := int64(b.PollIntervalSec)
		if cadence <= 0 {
			cadence = 10
		}
		if nowUnix-b.LastRunAt >= cadence {
			ids = append(ids, id)
		}
	}
	d.mu.RUnlock()

	for _, id := range ids {
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		_, _ = d.RunBotOnce(ctx, id)
		cancel()
	}
}

// RunBotOnce executes one deterministic quant (+ optional AI) decision and guarded execution cycle for a bot.
func (d *Daemon) RunBotOnce(ctx context.Context, botID string) (types.BotInstance, error) {
	d.mu.RLock()
	bPtr, ok := d.bots[botID]
	if !ok {
		d.mu.RUnlock()
		return types.BotInstance{}, fmt.Errorf("bot not found: %s", botID)
	}
	bot := *bPtr
	d.mu.RUnlock()

	if d.guardian.Config().KillSwitchActive {
		return bot, fmt.Errorf("emergency kill-switch active")
	}

	preferredSrc := ""
	if bot.BrokerID == "tencent" || bot.BrokerID == "ths" || bot.BrokerID == "binance" || bot.BrokerID == "okx" {
		preferredSrc = bot.BrokerID
	}
	bars, _, err := d.router.GetKlines(ctx, bot.Symbol, bot.Interval, 240, preferredSrc)
	if err != nil || len(bars) < 25 {
		d.recordBotErr(botID, fmt.Sprintf("行情拉取不足: %v", err))
		return bot, err
	}
	q, _ := d.router.GetQuote(ctx, bot.Symbol, preferredSrc)
	lastPrice := q.Price
	if lastPrice <= 0 {
		lastPrice = bars[len(bars)-1].Close
	}

	// Mark paper or live-sync positions to live market price
	if bot.BrokerID == "paper" {
		d.brokers.Paper.MarkToMarket(map[string]float64{bot.Symbol: lastPrice})
	} else {
		d.brokers.MarkLiveSyncToMarket(bot.BrokerID, map[string]float64{bot.Symbol: lastPrice})
	}

	ad, err := d.brokers.Get(bot.BrokerID)
	if err != nil {
		d.recordBotErr(botID, "未找到对应交易账户，请检查账户设置")
		return bot, err
	}
	acct, err := ad.GetAccount(ctx)
	if err != nil && bot.BrokerID != "paper" {
		if d.brokers.TryAutoReconnect(ctx, bot.BrokerID) {
			if d.onEvent != nil {
				d.onEvent("brokers", d.brokers.ListProfiles())
			}
			acct, err = ad.GetAccount(ctx)
		}
	}
	if err != nil {
		d.recordBotErr(botID, "券商接口暂时离线，软件正在后台自动重连（请保持券商客户端处于登录状态）")
		return bot, err
	}
	var curQty float64
	var availQty float64
	if positions, perr := ad.GetPositions(ctx); perr == nil {
		for _, p := range positions {
			if strings.EqualFold(p.Symbol, bot.Symbol) {
				curQty = p.Quantity
				availQty = p.AvailableQty
				if availQty <= 0 && bot.Market != types.MarketCNStock {
					availQty = math.Abs(p.Quantity)
				}
				break
			}
		}
	}

	// Enforce live intra-poll TrailingStopPrice ratchet protection BEFORE strategy evaluation
	nextTrailingStop := bot.TrailingStopPrice
	if math.Abs(curQty) <= 1e-8 {
		nextTrailingStop = 0
	} else if nextTrailingStop > 0 {
		if curQty > 1e-8 && lastPrice <= nextTrailingStop {
			sellQty := curQty
			if bot.Market == types.MarketCNStock {
				sellQty = math.Min(curQty, availQty)
			}
			if sellQty > 1e-8 {
				_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_ts_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideSell,
					Type:          types.OrderMarket,
					Quantity:      sellQty,
					Price:         lastPrice,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        fmt.Sprintf("动态棘轮移动止损触发 (现价 %.4f <= 保护线 %.4f)", lastPrice, nextTrailingStop),
					ReduceOnly:    true,
				})
				if oerr == nil {
					now := time.Now().UTC().Unix()
					d.mu.Lock()
					if cur, exists := d.bots[botID]; exists {
						cur.CyclesRun++
						cur.TradesExecuted++
						cur.LastRunAt = now
						cur.LastPrice = lastPrice
						cur.TrailingStopPrice = 0
						cur.LastSignal = "CLOSE"
						cur.LastReason = fmt.Sprintf("动态棘轮保护线触发平仓 (%.4f <= %.4f)", lastPrice, nextTrailingStop)
						cur.LastError = ""
						bot = *cur
					}
					d.mu.Unlock()
					d.persistBots()
					if d.onEvent != nil {
						d.onEvent("bots", d.ListBots())
						if freshAcct, aerr := ad.GetAccount(ctx); aerr == nil {
							d.onEvent("account", freshAcct)
						}
						if freshPos, perr := ad.GetPositions(ctx); perr == nil {
							d.onEvent("positions", freshPos)
						}
						d.onEvent("orders", d.store.Snapshot().Orders)
					}
					return bot, nil
				}
			}
		} else if curQty < -1e-8 && lastPrice >= nextTrailingStop {
			_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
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
				now := time.Now().UTC().Unix()
				d.mu.Lock()
				if cur, exists := d.bots[botID]; exists {
					cur.CyclesRun++
					cur.TradesExecuted++
					cur.LastRunAt = now
					cur.LastPrice = lastPrice
					cur.TrailingStopPrice = 0
					cur.LastSignal = "CLOSE"
					cur.LastReason = fmt.Sprintf("空头动态棘轮保护线触发平空 (%.4f >= %.4f)", lastPrice, nextTrailingStop)
					cur.LastError = ""
					bot = *cur
				}
				d.mu.Unlock()
				d.persistBots()
				if d.onEvent != nil {
					d.onEvent("bots", d.ListBots())
					if freshAcct, aerr := ad.GetAccount(ctx); aerr == nil {
						d.onEvent("account", freshAcct)
					}
					if freshPos, perr := ad.GetPositions(ctx); perr == nil {
						d.onEvent("positions", freshPos)
					}
					d.onEvent("orders", d.store.Snapshot().Orders)
				}
				return bot, nil
			}
		}
	}

	budget := bot.AllocatedCash
	if budget <= 0 || budget > acct.Equity {
		budget = acct.Equity
	}
	curWeight := 0.0
	if budget > 0 {
		curWeight = (curQty * lastPrice) / budget
	}

	// Resolve strategy evaluator (built-in or custom JS/Python script)
	sig, evalErr := d.evaluateStrategy(ctx, bot, bars, curWeight)
	if evalErr != nil {
		d.recordBotErr(botID, evalErr.Error())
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
	sig = strategy.ApplyExtremeRiskGovernor(sig, bot.RiskLevel, curWeight, acct.DrawdownPct)

	// Honor user's high-firepower mode (RiskLevel >= 90): deploy fuller allocated budget on solid signals instead of tiny nibbles
	if bot.RiskLevel >= 90 && acct.DrawdownPct < 9.0 {
		if sig.Action == "BUY" && sig.TargetWeight > 0 && sig.TargetWeight < 0.85 {
			boosted := math.Max(sig.TargetWeight*1.45, 0.78)
			if boosted > 0.95 {
				boosted = 0.95
			}
			sig.TargetWeight = boosted
		} else if sig.Action == "SHORT" && math.Abs(sig.TargetWeight) > 0 && math.Abs(sig.TargetWeight) < 0.78 {
			boosted := math.Max(math.Abs(sig.TargetWeight)*1.35, 0.72)
			if boosted > 0.85 {
				boosted = 0.85
			}
			sig.TargetWeight = -boosted
		}
	}

	executed := false
	orderErrMsg := ""
	rcfg := d.guardian.Config()
	allowShort := (bot.Market == types.MarketForex || bot.Market == types.MarketCrypto) && rcfg.AllowShortSelling
	switch sig.Action {
	case "BUY":
		if curQty < -1e-8 {
			coverQty := -curQty
			if _, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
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
				executed = true
				curQty = 0
				nextTrailingStop = 0
			} else {
				orderErrMsg = oerr.Error()
			}
		}
		targetVal := budget * math.Min(0.96, math.Max(0.08, sig.TargetWeight))
		deltaVal := targetVal - curQty*lastPrice
		// Auto-fit deltaVal cleanly inside available buying power & risk caps so big orders fill maximally instead of bouncing!
		if acct.BuyingPower > 0 && deltaVal > acct.BuyingPower*0.992 {
			deltaVal = acct.BuyingPower * 0.992
		}
		eqBase := acct.Equity
		if eqBase <= 0 {
			eqBase = budget
		}
		if rcfg.MaxSingleOrderPct > 0 && eqBase > 0 {
			maxSingle := eqBase * (rcfg.MaxSingleOrderPct / 100.0) * 0.99
			if deltaVal > maxSingle {
				deltaVal = maxSingle
			}
		}
		if rcfg.MaxSymbolExposurePct > 0 && eqBase > 0 {
			maxAdd := eqBase*(rcfg.MaxSymbolExposurePct/100.0)*0.99 - curQty*lastPrice
			if deltaVal > maxAdd {
				deltaVal = maxAdd
			}
		}
		if deltaVal > budget*0.03 {
			qty := deltaVal / lastPrice
			switch bot.Market {
			case types.MarketCNStock:
				qty = math.Floor(qty/100.0) * 100.0
			case types.MarketHKStock:
				if qty >= 100 {
					qty = math.Floor(qty/100.0) * 100.0
				} else {
					qty = math.Floor(qty)
				}
			case types.MarketUSStock:
				qty = math.Floor(qty)
			default:
				qty = math.Round(qty*10000) / 10000
			}
			if qty > 0 {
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
				_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideBuy,
					Type:          types.OrderMarket,
					Quantity:      qty,
					Price:         lastPrice,
					StopLoss:      sl,
					TakeProfit:    tp,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        sig.Reason,
					AISummary:     aiSummary,
				})
				if oerr == nil {
					executed = true
					if sl > nextTrailingStop {
						nextTrailingStop = sl
					}
				} else {
					orderErrMsg = oerr.Error()
				}
			}
		} else if curQty > 1e-8 && sig.StopLossPct > 0 {
			candSL := lastPrice * (1.0 - sig.StopLossPct)
			if candSL > nextTrailingStop {
				nextTrailingStop = candSL
			}
		}
	case "CLOSE", "SELL":
		if curQty > 1e-8 {
			sellQty := curQty
			if sig.Action == "SELL" && sig.TargetWeight > 0.02 {
				keepQty := (budget * sig.TargetWeight) / lastPrice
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
					}
				} else {
					sellQty = 0
				}
			}
			if bot.Market == types.MarketCNStock && sellQty > availQty {
				sellQty = math.Floor(availQty/100.0) * 100.0
			}
			if sellQty <= 1e-8 && bot.Market == types.MarketCNStock && curQty >= 100 && availQty < 100 {
				sig.Reason = "触发卖出信号，受 A 股 T+1 规则限制（今日买入明日可卖），明日开盘自动执行"
			}
			if sellQty > 1e-8 {
				_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
					ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
					BrokerID:      bot.BrokerID,
					Symbol:        bot.Symbol,
					Market:        bot.Market,
					Side:          types.SideSell,
					Type:          types.OrderMarket,
					Quantity:      sellQty,
					Price:         lastPrice,
					StrategyID:    bot.StrategyID,
					BotID:         bot.ID,
					Reason:        sig.Reason,
					ReduceOnly:    true,
				})
				if oerr == nil {
					executed = true
					if sig.Action == "CLOSE" || sellQty >= curQty-1e-6 {
						nextTrailingStop = 0
					}
				} else {
					orderErrMsg = oerr.Error()
				}
			}
		} else if curQty < -1e-8 && sig.Action == "CLOSE" {
			coverQty := -curQty
			_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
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
				executed = true
				nextTrailingStop = 0
			} else {
				orderErrMsg = oerr.Error()
			}
		}
	case "SHORT":
		if curQty > 1e-8 {
			_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
				ClientOrderID: fmt.Sprintf("qp_%d", time.Now().UnixNano()),
				BrokerID:      bot.BrokerID,
				Symbol:        bot.Symbol,
				Market:        bot.Market,
				Side:          types.SideSell,
				Type:          types.OrderMarket,
				Quantity:      curQty,
				Price:         lastPrice,
				StrategyID:    bot.StrategyID,
				BotID:         bot.ID,
				Reason:        "避险平多: " + sig.Reason,
				ReduceOnly:    true,
			})
			if oerr == nil {
				executed = true
				curQty = 0
				nextTrailingStop = 0
			} else {
				orderErrMsg = oerr.Error()
			}
		}
		if allowShort {
			targetW := math.Min(0.88, math.Max(0.08, math.Abs(sig.TargetWeight)))
			curShortVal := math.Max(0, -curQty*lastPrice)
			deltaVal := budget*targetW - curShortVal
			if deltaVal > budget*0.03 && curShortVal+deltaVal <= budget*0.92 {
				shortQty := math.Round((deltaVal/lastPrice)*10000) / 10000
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
					_, _, oerr := d.brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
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
						executed = true
						if sl > 0 && (nextTrailingStop == 0 || sl < nextTrailingStop) {
							nextTrailingStop = sl
						}
					} else {
						orderErrMsg = oerr.Error()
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

	now := time.Now().UTC().Unix()
	d.mu.Lock()
	if cur, exists := d.bots[botID]; exists {
		cur.CyclesRun++
		cur.LastRunAt = now
		cur.LastPrice = lastPrice
		cur.TrailingStopPrice = nextTrailingStop
		cur.LastSignal = sig.Action
		cur.LastReason = sig.Reason
		cur.LastAIDecision = aiDec
		cur.LastError = orderErrMsg
		if executed {
			cur.TradesExecuted++
		}
		bot = *cur
	}
	d.mu.Unlock()
	d.persistBots()

	if d.onEvent != nil {
		d.onEvent("bots", d.ListBots())
		if executed {
			if freshAcct, aerr := ad.GetAccount(ctx); aerr == nil {
				d.onEvent("account", freshAcct)
			}
			if freshPos, perr := ad.GetPositions(ctx); perr == nil {
				d.onEvent("positions", freshPos)
			}
			d.onEvent("orders", d.store.Snapshot().Orders)
		}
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

func (d *Daemon) recordBotErr(botID, msg string) {
	d.mu.Lock()
	if b, ok := d.bots[botID]; ok {
		b.LastError = msg
		b.LastRunAt = time.Now().UTC().Unix()
	}
	d.mu.Unlock()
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
