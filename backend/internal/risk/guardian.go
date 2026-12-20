package risk

import (
	"fmt"
	"math"
	"sync"
	"time"

	"quantpulse/internal/types"
)

// Guardian enforces non-bypassable institutional pre-trade risk controls before ANY order reaches a broker.
type Guardian struct {
	mu           sync.Mutex
	cfg          types.RiskConfig
	orderTimes   []time.Time
}

func NewGuardian(cfg types.RiskConfig) *Guardian {
	return &Guardian{
		cfg:        cfg,
		orderTimes: make([]time.Time, 0, 64),
	}
}

func (g *Guardian) Config() types.RiskConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

func (g *Guardian) UpdateConfig(cfg types.RiskConfig) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = cfg
}

func (g *Guardian) SetKillSwitch(active bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg.KillSwitchActive = active
}

// Validate evaluates an order against every risk invariant.
// Risk-reducing orders (closing or trimming an existing position) are allowed even when daily-loss/exposure caps are hit,
// unless the hard Emergency Kill-Switch is active.
func (g *Guardian) Validate(
	req types.OrderRequest,
	acct types.AccountSnapshot,
	pos *types.Position,
	lastPrice float64,
) types.RiskCheckResult {
	g.mu.Lock()
	defer g.mu.Unlock()

	res := types.RiskCheckResult{Allowed: false}

	if g.cfg.KillSwitchActive {
		res.RejectCode = "RISK_KILL_SWITCH"
		res.RejectReason = "紧急风控熔断已激活：禁止任何委托下单，请先在风控中心解除熔断"
		return res
	}

	if math.IsNaN(req.Quantity) || math.IsInf(req.Quantity, 0) || req.Quantity <= 0 {
		res.RejectCode = "RISK_INVALID_QTY"
		res.RejectReason = "委托数量必须为正数且有效"
		return res
	}

	execPrice := req.Price
	if execPrice <= 0 {
		execPrice = lastPrice
	}
	if math.IsNaN(execPrice) || math.IsInf(execPrice, 0) || execPrice <= 0 {
		res.RejectCode = "RISK_INVALID_PRICE"
		res.RejectReason = "无法获取有效基准成交价格，已拦截委托"
		return res
	}

	// Fat-finger price deviation guard for LIMIT orders
	if req.Type == types.OrderLimit && req.Price > 0 && lastPrice > 0 && g.cfg.MaxPriceDeviationPct > 0 {
		devPct := math.Abs(req.Price-lastPrice) / lastPrice * 100.0
		if devPct > g.cfg.MaxPriceDeviationPct {
			res.RejectCode = "RISK_FAT_FINGER"
			res.RejectReason = fmt.Sprintf("防乌龙指拦截：限价 %.4f 偏离最新价 %.4f 达 %.2f%%（上限 %.2f%%）",
				req.Price, lastPrice, devPct, g.cfg.MaxPriceDeviationPct)
			return res
		}
	}

	// Sliding-window order storm limiter
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	kept := g.orderTimes[:0]
	for _, t := range g.orderTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	g.orderTimes = kept
	if g.cfg.MaxOrdersPerMinute > 0 && len(g.orderTimes) >= g.cfg.MaxOrdersPerMinute {
		res.RejectCode = "RISK_RATE_LIMIT"
		res.RejectReason = fmt.Sprintf("触发防高频风暴限流：60秒内委托次数已达上限 %d 次", g.cfg.MaxOrdersPerMinute)
		return res
	}

	qty := req.Quantity
	var curQty float64
	if pos != nil {
		curQty = pos.Quantity
	}

	// Determine whether this order strictly reduces existing risk exposure
	isReducing := req.ReduceOnly ||
		(req.Side == types.SideSell && curQty > 0 && qty <= curQty+1e-9) ||
		(req.Side == types.SideBuy && curQty < 0 && qty <= -curQty+1e-9)

	// A-share market-specific institutional rules (100-share lot size & T+1 sellable check)
	if req.Market == types.MarketCNStock {
		if req.Side == types.SideBuy {
			lots := math.Floor(qty / 100.0)
			if lots < 1 {
				res.RejectCode = "RISK_CN_LOT_SIZE"
				res.RejectReason = "A股买入委托必须为 100 股（1手）的整数倍"
				return res
			}
			normQty := lots * 100.0
			if normQty != qty {
				res.Warnings = append(res.Warnings, fmt.Sprintf("A股买入数量已自动向下取整至整手 %.0f 股", normQty))
				qty = normQty
			}
		} else {
			// Selling A-shares: cannot short sell and must obey T+1 available quantity
			if curQty <= 0 {
				res.RejectCode = "RISK_CN_NO_SHORT"
				res.RejectReason = "A股现货账户不支持裸卖空，当前无持仓"
				return res
			}
			avail := curQty
			if g.cfg.EnforceCN_TPlus1 && pos != nil {
				avail = pos.AvailableQty
			}
			if qty > avail+1e-9 {
				res.RejectCode = "RISK_T_PLUS_1"
				res.RejectReason = fmt.Sprintf("A股 T+1 拦截：当前可卖数量 %.0f 股（总持仓 %.0f 股，当日买入需次日方可卖出）", avail, curQty)
				return res
			}
		}
	} else {
		// Non-CN markets short-selling check
		if !g.cfg.AllowShortSelling && req.Side == types.SideSell && qty > curQty+1e-9 {
			res.RejectCode = "RISK_SHORT_DISABLED"
			res.RejectReason = "当前风控策略已禁止做空卖空"
			return res
		}
	}

	notional := qty * execPrice
	equity := acct.Equity
	if equity <= 0 {
		equity = acct.InitialEquity
	}
	if equity <= 0 {
		equity = 100000
	}

	if !isReducing {
		// Daily loss circuit breaker
		if g.cfg.MaxDailyLossPct > 0 && acct.TodayPnLPct <= -g.cfg.MaxDailyLossPct {
			res.RejectCode = "RISK_DAILY_LOSS_LIMIT"
			res.RejectReason = fmt.Sprintf("触发当日亏损熔断：当日盈亏 %.2f%% 已超阈值 -%.2f%%（仅允许平仓减仓）",
				acct.TodayPnLPct, g.cfg.MaxDailyLossPct)
			return res
		}
		// Max drawdown kill-switch
		if g.cfg.MaxDrawdownPct > 0 && acct.DrawdownPct >= g.cfg.MaxDrawdownPct {
			res.RejectCode = "RISK_MAX_DRAWDOWN"
			res.RejectReason = fmt.Sprintf("触发最大回撤保护：当前回撤 %.2f%% 已达上限 %.2f%%（仅允许平仓减仓）",
				acct.DrawdownPct, g.cfg.MaxDrawdownPct)
			return res
		}
		// Single order % of equity
		if g.cfg.MaxSingleOrderPct > 0 {
			orderPct := (notional / equity) * 100.0
			if orderPct > g.cfg.MaxSingleOrderPct+0.01 {
				res.RejectCode = "RISK_SINGLE_ORDER_LIMIT"
				res.RejectReason = fmt.Sprintf("单笔委托金额占比 %.2f%% 超过风控上限 %.2f%%",
					orderPct, g.cfg.MaxSingleOrderPct)
				return res
			}
		}
		// Total symbol exposure % of equity
		if g.cfg.MaxSymbolExposurePct > 0 {
			nextQty := curQty + qty
			if req.Side == types.SideSell {
				nextQty = curQty - qty
			}
			nextExposurePct := (math.Abs(nextQty) * execPrice / equity) * 100.0
			if nextExposurePct > g.cfg.MaxSymbolExposurePct+0.01 {
				res.RejectCode = "RISK_SYMBOL_EXPOSURE"
				res.RejectReason = fmt.Sprintf("单一标的持仓集中度将达 %.2f%%，超过风控上限 %.2f%%",
					nextExposurePct, g.cfg.MaxSymbolExposurePct)
				return res
			}
		}
		// Buying power check for long buys
		if req.Side == types.SideBuy && acct.BuyingPower > 0 && notional > acct.BuyingPower*1.001 {
			res.RejectCode = "RISK_INSUFFICIENT_FUNDS"
			res.RejectReason = fmt.Sprintf("可用资金不足：需 %.2f，可用 %.2f", notional, acct.BuyingPower)
			return res
		}
	}

	if !req.DryRun {
		g.orderTimes = append(g.orderTimes, now)
	}
	res.Allowed = true
	res.NormalizedQty = qty
	res.EstimatedCost = EstimateFee(req.Market, req.Side, notional)
	return res
}

// EstimateFee computes realistic broker + regulatory fees per market regime.
func EstimateFee(mkt types.MarketClass, side types.Side, notional float64) float64 {
	notional = math.Abs(notional)
	switch mkt {
	case types.MarketCNStock:
		comm := notional * 0.00025
		if comm < 5.0 {
			comm = 5.0
		}
		transfer := notional * 0.00001
		stamp := 0.0
		if side == types.SideSell {
			stamp = notional * 0.0005 // China 0.05% stamp duty (2023+ halved rate)
		}
		return comm + transfer + stamp
	case types.MarketHKStock:
		return math.Max(15.0, notional*0.00138)
	case types.MarketUSStock:
		fee := notional * 0.00005
		if side == types.SideSell {
			fee += notional * 0.0000278
		}
		return fee
	case types.MarketForex:
		return notional * 0.00012 // 1.2 pip ECN spread+commission equivalent
	case types.MarketCrypto:
		return notional * 0.0008 // Binance VIP0/BNB discounted fee
	default:
		return notional * 0.0003
	}
}
