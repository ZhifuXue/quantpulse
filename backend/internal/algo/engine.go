package algo

import (
	"context"
	"fmt"
	"log"
	"math"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
)

// PriceFetcher abstracts live price lookups so the engine can be tested deterministically without external network calls.
type PriceFetcher func(ctx context.Context, symbol string) (float64, error)

// Engine evaluates persistent institutional Smart Orders in the background:
//   - PRICE_ABOVE / PRICE_BELOW (价格突破/跌破条件单)
//   - TRAILING_TP / TRAILING_REBOUND (创高回落止盈 / 创低反弹抄底)
//   - GRID (高抛低吸循环自动网格交易)
//   - TWAP (机构大单算法拆单)
//   - SCHEDULED (定时条件委托，如 14:55 尾盘自动买/卖)
// Every triggered order passes strictly through Registry.ExecuteGuardedOrder (non-bypassable Risk Guardian).
type Engine struct {
	mu           sync.Mutex
	store        *store.Store
	router       *market.Router
	brokers      *broker.Registry
	broadcast    func(topic string, payload any)
	priceFetcher PriceFetcher
	nowFunc      func() time.Time

	running bool
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

func NewEngine(st *store.Store, router *market.Router, brokers *broker.Registry, broadcast func(string, any)) *Engine {
	e := &Engine{
		store:     st,
		router:    router,
		brokers:   brokers,
		broadcast: broadcast,
		nowFunc:   time.Now,
	}
	e.priceFetcher = func(ctx context.Context, sym string) (float64, error) {
		q, err := router.GetQuote(ctx, sym, "")
		if err != nil {
			return 0, err
		}
		return q.Price, nil
	}
	return e
}

// SetPriceFetcher overrides quote fetching (used by deterministic unit tests).
func (e *Engine) SetPriceFetcher(fn PriceFetcher) {
	e.mu.Lock()
	e.priceFetcher = fn
	e.mu.Unlock()
}

// SetNowFunc overrides wall-clock time (used by deterministic TWAP/SCHEDULED unit tests).
func (e *Engine) SetNowFunc(fn func() time.Time) {
	e.mu.Lock()
	e.nowFunc = fn
	e.mu.Unlock()
}

func (e *Engine) Start() {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return
	}
	e.running = true
	e.stopCh = make(chan struct{})
	stopCh := e.stopCh
	e.wg.Add(1)
	e.mu.Unlock()

	go func() {
		defer e.wg.Done()
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[algo] recovered panic in smart-order loop: %v\n%s", rec, string(debug.Stack()))
			}
		}()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				e.EvaluateOnce(ctx)
				cancel()
			}
		}
	}()
}

func (e *Engine) Stop() {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	e.running = false
	close(e.stopCh)
	e.mu.Unlock()
	e.wg.Wait()
}

func (e *Engine) List() []types.SmartOrder {
	snap := e.store.Snapshot()
	if snap.SmartOrders == nil {
		return []types.SmartOrder{}
	}
	return snap.SmartOrders
}

func (e *Engine) Create(o types.SmartOrder) (types.SmartOrder, error) {
	o.Symbol = strings.TrimSpace(o.Symbol)
	if o.Symbol == "" {
		return types.SmartOrder{}, fmt.Errorf("请选择或输入标的股票/合约代码")
	}
	if o.BrokerID == "" {
		o.BrokerID = "paper"
	}
	if o.Market == "" {
		o.Market = market.ClassifySymbol(o.Symbol)
	}
	if o.Kind == "" {
		o.Kind = types.SmartPriceAbove
	}
	if o.Side == "" {
		if o.Kind == types.SmartTrailingTP {
			o.Side = types.SideSell
		} else {
			o.Side = types.SideBuy
		}
	}
	switch o.Kind {
	case types.SmartPriceAbove, types.SmartPriceBelow:
		if o.TriggerPrice <= 0 {
			return types.SmartOrder{}, fmt.Errorf("请填写有效的触发价格")
		}
	case types.SmartTrailingTP, types.SmartTrailingRebound:
		if o.TrailPct <= 0 || o.TrailPct >= 50 {
			return types.SmartOrder{}, fmt.Errorf("回落/反弹幅度需在 0.1%% ~ 49%% 之间")
		}
	case types.SmartGrid:
		if o.LowerPrice <= 0 || o.UpperPrice <= o.LowerPrice {
			return types.SmartOrder{}, fmt.Errorf("网格价格区间无效：上限价必须大于下限价")
		}
		if o.GridCount < 2 {
			o.GridCount = 6
		}
		if o.GridCount > 60 {
			o.GridCount = 60
		}
		o.LastGridLevel = -1
	case types.SmartTWAP:
		if o.Quantity <= 0 {
			return types.SmartOrder{}, fmt.Errorf("TWAP 拆单必须填写总委托数量")
		}
		if o.Slices < 2 {
			o.Slices = 5
		}
		if o.Slices > 100 {
			o.Slices = 100
		}
		if o.IntervalSec < 5 {
			o.IntervalSec = 10
		}
	case types.SmartScheduled:
		o.ScheduleTime = strings.TrimSpace(o.ScheduleTime)
		if len(o.ScheduleTime) != 5 || o.ScheduleTime[2] != ':' {
			return types.SmartOrder{}, fmt.Errorf("定时时间格式必须为 HH:MM（例如 14:55）")
		}
	default:
		return types.SmartOrder{}, fmt.Errorf("不支持的条件单类型: %s", o.Kind)
	}
	if o.Quantity <= 0 && o.OrderAmount <= 0 {
		return types.SmartOrder{}, fmt.Errorf("请填写单次委托数量或委托金额")
	}

	now := e.now().UTC().Unix()
	o.ID = fmt.Sprintf("so_%d", time.Now().UnixNano())
	o.Status = "active"
	if o.Name == "" {
		o.Name = defaultSmartOrderName(o)
	}
	o.CreatedAt = now
	o.UpdatedAt = now
	if o.Kind == types.SmartTWAP {
		o.NextRunAt = now
	}
	if o.Kind != types.SmartGrid {
		o.LastGridLevel = -1
	}

	_ = e.store.Update(func(st *store.PersistedState) {
		st.SmartOrders = append([]types.SmartOrder{o}, st.SmartOrders...)
		if len(st.SmartOrders) > 200 {
			st.SmartOrders = st.SmartOrders[:200]
		}
	})
	e.store.AppendAudit("INFO", "ORDER", fmt.Sprintf("已创建智能条件单：%s (%s)", o.Name, o.Symbol), string(o.Kind))
	e.emit("smartOrders", e.List())
	return o, nil
}

func (e *Engine) SetStatus(id, action string) (types.SmartOrder, error) {
	var updated types.SmartOrder
	found := false
	_ = e.store.Update(func(st *store.PersistedState) {
		for i := range st.SmartOrders {
			if st.SmartOrders[i].ID == id {
				found = true
				switch strings.ToLower(strings.TrimSpace(action)) {
				case "pause", "stop":
					st.SmartOrders[i].Status = "paused"
				case "resume", "start":
					st.SmartOrders[i].Status = "active"
					if st.SmartOrders[i].Kind == types.SmartTWAP && st.SmartOrders[i].NextRunAt == 0 {
						st.SmartOrders[i].NextRunAt = e.now().UTC().Unix()
					}
				}
				st.SmartOrders[i].UpdatedAt = e.now().UTC().Unix()
				updated = st.SmartOrders[i]
				break
			}
		}
	})
	if !found {
		return types.SmartOrder{}, fmt.Errorf("未找到条件单: %s", id)
	}
	e.emit("smartOrders", e.List())
	return updated, nil
}

func (e *Engine) Delete(id string) error {
	_ = e.store.Update(func(st *store.PersistedState) {
		kept := st.SmartOrders[:0]
		for _, o := range st.SmartOrders {
			if o.ID != id {
				kept = append(kept, o)
			}
		}
		st.SmartOrders = kept
	})
	e.emit("smartOrders", e.List())
	return nil
}

func (e *Engine) now() time.Time {
	e.mu.Lock()
	fn := e.nowFunc
	e.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (e *Engine) emit(topic string, payload any) {
	if e.broadcast != nil {
		e.broadcast(topic, payload)
	}
}

// EvaluateOnce scans all active Smart Orders and triggers any satisfied conditions.
func (e *Engine) EvaluateOnce(ctx context.Context) {
	orders := e.List()
	hasActive := false
	for _, o := range orders {
		if o.Status == "active" {
			hasActive = true
			break
		}
	}
	if !hasActive {
		return
	}

	e.mu.Lock()
	fetcher := e.priceFetcher
	e.mu.Unlock()

	nowT := e.now()
	nowUnix := nowT.UTC().Unix()
	cnLoc := time.FixedZone("Asia/Shanghai", 8*3600)
	nowHHMM := nowT.In(cnLoc).Format("15:04")

	priceCache := make(map[string]float64)
	getPrice := func(sym string) float64 {
		k := strings.ToLower(sym)
		if px, ok := priceCache[k]; ok {
			return px
		}
		px, err := fetcher(ctx, sym)
		if err == nil && px > 0 {
			priceCache[k] = px
			return px
		}
		return 0
	}

	changed := false
	executedAny := false
	var activeBrokerID string

	for _, o := range orders {
		if o.Status != "active" {
			continue
		}
		px := getPrice(o.Symbol)
		if px <= 0 {
			continue
		}

		var fire bool
		var fireSide types.Side
		var fireQty float64
		var fireReason string
		var markCompleted bool
		updated := o
		updated.LastPrice = px

		switch o.Kind {
		case types.SmartPriceAbove:
			if px >= o.TriggerPrice {
				fire = true
				fireSide = o.Side
				fireQty = computeOrderQty(o, px)
				fireReason = fmt.Sprintf("条件单涨破 %.4f 触发（现价 %.4f）", o.TriggerPrice, px)
				markCompleted = true
			}

		case types.SmartPriceBelow:
			if px <= o.TriggerPrice {
				fire = true
				fireSide = o.Side
				fireQty = computeOrderQty(o, px)
				fireReason = fmt.Sprintf("条件单跌破 %.4f 触发（现价 %.4f）", o.TriggerPrice, px)
				markCompleted = true
			}

		case types.SmartTrailingTP:
			if px > updated.PeakPrice {
				updated.PeakPrice = px
				changed = true
			}
			armed := o.TriggerPrice <= 0 || updated.PeakPrice >= o.TriggerPrice
			if armed && updated.PeakPrice > 0 {
				stopLine := updated.PeakPrice * (1.0 - o.TrailPct/100.0)
				if px <= stopLine {
					fire = true
					fireSide = types.SideSell
					fireQty = computeOrderQty(o, px)
					fireReason = fmt.Sprintf("回落止盈触发：高点 %.4f 回撤 %.2f%% 至 %.4f", updated.PeakPrice, o.TrailPct, px)
					markCompleted = true
				}
			}

		case types.SmartTrailingRebound:
			if updated.PeakPrice <= 0 || px < updated.PeakPrice {
				updated.PeakPrice = px
				changed = true
			}
			armed := o.TriggerPrice <= 0 || updated.PeakPrice <= o.TriggerPrice
			if armed && updated.PeakPrice > 0 {
				buyLine := updated.PeakPrice * (1.0 + o.TrailPct/100.0)
				if px >= buyLine {
					fire = true
					fireSide = types.SideBuy
					fireQty = computeOrderQty(o, px)
					fireReason = fmt.Sprintf("反弹抄底触发：低点 %.4f 反弹 %.2f%% 至 %.4f", updated.PeakPrice, o.TrailPct, px)
					markCompleted = true
				}
			}

		case types.SmartGrid:
			step := (o.UpperPrice - o.LowerPrice) / float64(o.GridCount)
			if step > 0 {
				lvl := int(math.Floor((px - o.LowerPrice) / step))
				if lvl < 0 {
					lvl = 0
				}
				if lvl > o.GridCount {
					lvl = o.GridCount
				}
				if o.LastGridLevel < 0 {
					updated.LastGridLevel = lvl
					updated.LastNote = fmt.Sprintf("网格已锚定第 %d/%d 格（步长 %.4f）", lvl, o.GridCount, step)
					changed = true
				} else if lvl < o.LastGridLevel {
					fire = true
					fireSide = types.SideBuy
					fireQty = computeOrderQty(o, px)
					fireReason = fmt.Sprintf("网格低吸：跌穿第 %d → %d 格（现价 %.4f）", o.LastGridLevel, lvl, px)
					updated.LastGridLevel = lvl
				} else if lvl > o.LastGridLevel {
					fire = true
					fireSide = types.SideSell
					fireQty = computeOrderQty(o, px)
					fireReason = fmt.Sprintf("网格高抛：涨破第 %d → %d 格（现价 %.4f）", o.LastGridLevel, lvl, px)
					updated.LastGridLevel = lvl
				}
			}

		case types.SmartTWAP:
			if o.ExecutedSlices >= o.Slices {
				updated.Status = "completed"
				changed = true
			} else if nowUnix >= o.NextRunAt {
				remSlices := o.Slices - o.ExecutedSlices
				perSlice := o.Quantity / float64(o.Slices)
				if o.Market == types.MarketCNStock {
					perSlice = math.Floor(perSlice/100.0) * 100.0
					if perSlice < 100 {
						perSlice = 100
					}
					if remSlices == 1 {
						doneQty := perSlice * float64(o.ExecutedSlices)
						left := o.Quantity - doneQty
						if left >= 100 {
							perSlice = math.Floor(left/100.0) * 100.0
						}
					}
				}
				fire = true
				fireSide = o.Side
				fireQty = perSlice
				fireReason = fmt.Sprintf("TWAP 算法拆单第 %d/%d 批（现价 %.4f）", o.ExecutedSlices+1, o.Slices, px)
				updated.ExecutedSlices = o.ExecutedSlices + 1
				updated.NextRunAt = nowUnix + int64(o.IntervalSec)
				if updated.ExecutedSlices >= o.Slices {
					markCompleted = true
				}
			}

		case types.SmartScheduled:
			if nowHHMM == o.ScheduleTime {
				fire = true
				fireSide = o.Side
				fireQty = computeOrderQty(o, px)
				fireReason = fmt.Sprintf("定时委托 %s 触发（现价 %.4f）", o.ScheduleTime, px)
				markCompleted = true
			}
		}

		if fire && fireQty > 0 {
			req := types.OrderRequest{
				ClientOrderID: fmt.Sprintf("SO-%s-%d", o.ID, nowUnix),
				BrokerID:      o.BrokerID,
				Symbol:        o.Symbol,
				Market:        o.Market,
				Side:          fireSide,
				Type:          types.OrderMarket,
				Quantity:      fireQty,
				Price:         px,
				ReduceOnly:    fireSide == types.SideSell && (o.Market == types.MarketForex || o.Kind == types.SmartTrailingTP),
				Reason:        fireReason,
			}
			ord, _, err := e.brokers.ExecuteGuardedOrder(ctx, req)
			if err != nil {
				updated.LastNote = fmt.Sprintf("触发后被风控或通道拦截：%v", err)
				// Grid & TWAP stay alive so transient T+1/funds checks don't kill a recurring grid; single-shot keeps retrying or reports note
				if o.Kind == types.SmartGrid {
					// Revert grid anchor so it can retry cleanly once position/funds allow
					updated.LastGridLevel = o.LastGridLevel
				}
			} else {
				executedAny = true
				activeBrokerID = o.BrokerID
				updated.TriggeredCount++
				updated.LastNote = fmt.Sprintf("✅ %s（成交单号 %s）", fireReason, ord.ID)
				if markCompleted {
					updated.Status = "completed"
				}
			}
			updated.UpdatedAt = nowUnix
			changed = true
		}

		if changed {
			e.saveSmartOrder(updated)
		}
	}

	if changed {
		e.emit("smartOrders", e.List())
	}
	if executedAny {
		snap := e.store.Snapshot()
		e.emit("orders", snap.Orders)
		if ad, err := e.brokers.Get(activeBrokerID); err == nil {
			if acct, aerr := ad.GetAccount(ctx); aerr == nil {
				e.emit("account", acct)
			}
			if pos, perr := ad.GetPositions(ctx); perr == nil {
				e.emit("positions", pos)
			}
		}
	}
}

func (e *Engine) saveSmartOrder(updated types.SmartOrder) {
	_ = e.store.Update(func(st *store.PersistedState) {
		for i := range st.SmartOrders {
			if st.SmartOrders[i].ID == updated.ID {
				st.SmartOrders[i] = updated
				return
			}
		}
	})
}

func computeOrderQty(o types.SmartOrder, price float64) float64 {
	qty := o.Quantity
	if qty <= 0 && o.OrderAmount > 0 && price > 0 {
		qty = o.OrderAmount / price
	}
	if o.Market == types.MarketCNStock {
		qty = math.Floor(qty/100.0) * 100.0
		if qty < 100 && o.Side == types.SideBuy {
			qty = 100
		}
	} else if o.Market == types.MarketHKStock {
		qty = math.Max(1, math.Floor(qty))
	} else if o.Market == types.MarketForex {
		qty = math.Max(0.01, math.Round(qty*100.0)/100.0)
	}
	return qty
}

func defaultSmartOrderName(o types.SmartOrder) string {
	switch o.Kind {
	case types.SmartPriceAbove:
		return fmt.Sprintf("突破 %.2f 触发", o.TriggerPrice)
	case types.SmartPriceBelow:
		return fmt.Sprintf("跌破 %.2f 触发", o.TriggerPrice)
	case types.SmartTrailingTP:
		return fmt.Sprintf("创高回落 %.1f%% 止盈", o.TrailPct)
	case types.SmartTrailingRebound:
		return fmt.Sprintf("创低反弹 %.1f%% 抄底", o.TrailPct)
	case types.SmartGrid:
		return fmt.Sprintf("自动网格 [%.2f~%.2f · %d格]", o.LowerPrice, o.UpperPrice, o.GridCount)
	case types.SmartTWAP:
		return fmt.Sprintf("TWAP 拆单 %d 批", o.Slices)
	case types.SmartScheduled:
		return fmt.Sprintf("定时 %s 自动委托", o.ScheduleTime)
	default:
		return "智能条件单"
	}
}
