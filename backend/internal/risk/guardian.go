package risk

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

// Guardian enforces non-bypassable institutional pre-trade risk controls before ANY order reaches a broker.
type Guardian struct {
	mu         sync.Mutex
	cfg        types.RiskConfig
	orderTimes []time.Time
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
// Risk-reducing orders (closing or trimming an existing position) are allowed even when daily-loss/exposure/rate caps are hit,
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
	if math.IsNaN(req.StopLoss) || math.IsInf(req.StopLoss, 0) || req.StopLoss < 0 ||
		math.IsNaN(req.TakeProfit) || math.IsInf(req.TakeProfit, 0) || req.TakeProfit < 0 {
		res.RejectCode = "RISK_INVALID_SL_TP"
		res.RejectReason = "止损价或止盈价包含非法数值（NaN/Inf/负数），已拦截委托"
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

	qty := req.Quantity
	var curQty float64
	if pos != nil {
		curQty = pos.Quantity
	}

	// Strictly verify whether this order genuinely reduces an existing position (never blindly trust req.ReduceOnly!)
	genuinelyReduces := (req.Side == types.SideSell && curQty > 1e-9 && qty <= curQty+1e-9) ||
		(req.Side == types.SideBuy && curQty < -1e-9 && qty <= -curQty+1e-9)
	if req.ReduceOnly && !genuinelyReduces {
		res.RejectCode = "RISK_REDUCE_ONLY_NO_POSITION"
		res.RejectReason = "只减仓(ReduceOnly)委托被拦截：当前无对应方向的持仓可平，或减仓数量大于现有持仓"
		return res
	}
	isReducing := genuinelyReduces

	// Sliding-window order storm limiter (emergency risk-reducing exits are NEVER blocked by order-rate caps!)
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	kept := g.orderTimes[:0]
	for _, t := range g.orderTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	g.orderTimes = kept
	if !isReducing && g.cfg.MaxOrdersPerMinute > 0 && len(g.orderTimes) >= g.cfg.MaxOrdersPerMinute {
		res.RejectCode = "RISK_RATE_LIMIT"
		res.RejectReason = fmt.Sprintf("触发防高频风暴限流：60秒内委托次数已达上限 %d 次", g.cfg.MaxOrdersPerMinute)
		return res
	}

	// A-share market-specific institutional rules (100-share buy lot, odd-lot full sell, & T+1 sellable check)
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
			// Selling A-shares: cannot short sell and must obey T+1 available quantity.
			// Odd-lot rule (零股卖出): selling entire available position (even odd-lot like 50 or 150) is valid;
			// partial sells must be a positive multiple of 100 shares!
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
			isFullSell := math.Abs(qty-avail) < 1e-6
			if !isFullSell && math.Mod(qty, 100.0) > 1e-6 {
				if avail < 100 {
					res.Warnings = append(res.Warnings, fmt.Sprintf("A股零股（不足100股）须一次性全额卖出，已自动调整为全卖 %.0f 股", avail))
					qty = avail
				} else {
					normQty := math.Floor(qty/100.0) * 100.0
					if normQty < 100 {
						res.RejectCode = "RISK_CN_ODD_LOT_PARTIAL"
						res.RejectReason = fmt.Sprintf("A股部分卖出必须为 100 股整手（当前可卖 %.0f 股，如需卖出零股请选择全仓卖出）", avail)
						return res
					}
					res.Warnings = append(res.Warnings, fmt.Sprintf("A股部分卖出已自动对齐整手 %.0f 股（如需卖出零股请选择全仓卖出）", normQty))
					qty = normQty
				}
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

	unitNotional := types.GuardianUnitNotional(req.Market, req.Symbol, req.BrokerID, execPrice)
	if unitNotional <= 0 {
		unitNotional = execPrice
	}
	notional := qty * unitNotional
	estFee := EstimateFeeForSymbol(req.Market, req.Symbol, req.Side, notional)
	equity := acct.Equity
	if equity <= 0 {
		equity = acct.InitialEquity
	}

	if !isReducing {
		if equity <= 0 {
			res.RejectCode = "RISK_INVALID_EQUITY"
			res.RejectReason = "账户总资产为 0 或尚未同步完成，禁止开新仓（请先确认券商账户余额同步成功）"
			return res
		}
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
			nextExposurePct := (math.Abs(nextQty) * unitNotional / equity) * 100.0
			if nextExposurePct > g.cfg.MaxSymbolExposurePct+0.01 {
				res.RejectCode = "RISK_SYMBOL_EXPOSURE"
				res.RejectReason = fmt.Sprintf("单一标的持仓集中度将达 %.2f%%，超过风控上限 %.2f%%",
					nextExposurePct, g.cfg.MaxSymbolExposurePct)
				return res
			}
		}
		// Strict fail-closed buying power check for long buys (including estimated broker fee!)
		if req.Side == types.SideBuy {
			bp := acct.BuyingPower
			if bp <= 0 && acct.Cash > 0 {
				bp = acct.Cash
			}
			if bp <= 0 || notional+estFee > bp*1.001 {
				res.RejectCode = "RISK_INSUFFICIENT_FUNDS"
				res.RejectReason = fmt.Sprintf("可用资金不足：含费用需 %.2f，当前可用 %.2f", notional+estFee, bp)
				return res
			}
		}
	}

	if !req.DryRun && !isReducing {
		g.orderTimes = append(g.orderTimes, now)
	}
	res.Allowed = true
	res.NormalizedQty = qty
	res.EstimatedCost = estFee
	return res
}

func isCNETFSymbol(symbol string) bool {
	code := extractCNCode6(symbol)
	if len(code) != 6 {
		return false
	}
	p2 := code[:2]
	return p2 == "51" || p2 == "56" || p2 == "58" || p2 == "50" || p2 == "15" || p2 == "16" || p2 == "18"
}

func extractCNCode6(symbol string) string {
	s := strings.ToLower(strings.TrimSpace(symbol))
	s = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, ".sh"), ".sz"), ".bj")
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(s, "sh"), "sz"), "bj")
	if len(s) == 6 {
		return s
	}
	if len(s) > 6 {
		return s[len(s)-6:]
	}
	return s
}

// EstimateFeeForSymbol computes realistic broker + regulatory fees per market & instrument (exempting CN ETFs from stamp duty & transfer fee).
func EstimateFeeForSymbol(mkt types.MarketClass, symbol string, side types.Side, notional float64) float64 {
	notional = math.Abs(notional)
	if mkt == types.MarketCNStock && isCNETFSymbol(symbol) {
		comm := notional * 0.00025
		if comm < 1.0 {
			comm = 1.0 // Many brokers waive ¥5 min on ETFs (or ¥1-5); stamp duty & transfer fee are strictly 0 for CN ETFs
		}
		return comm
	}
	return EstimateFee(mkt, side, notional)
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

// CNBoardLimitPct returns the official Mainland China daily price-limit ratio for a symbol:
// ±20% for ChiNext (300/301), STAR Market (688/689), and STAR/ChiNext ETFs (588xxx/159915/159949),
// ±30% for BSE (43/83/87/88/92), ±10% for Main Board & standard ETFs.
func CNBoardLimitPct(symbol string) float64 {
	s := extractCNCode6(symbol)
	if len(s) != 6 {
		return 0.10
	}
	prefix2 := s[:2]
	prefix3 := s[:3]
	if prefix3 == "300" || prefix3 == "301" || prefix3 == "688" || prefix3 == "689" ||
		prefix3 == "588" || s == "159915" || s == "159949" {
		return 0.20
	}
	if prefix2 == "43" || prefix2 == "83" || prefix2 == "87" || prefix2 == "88" || prefix2 == "92" {
		return 0.30
	}
	return 0.10
}

// CheckCNPriceLimit validates a LIMIT order price against prevClose ± board limit (10%/20%/30%) with 0.001 ETF tick support.
func CheckCNPriceLimit(symbol string, limitPrice, prevClose float64) (bool, float64, float64, string) {
	if limitPrice <= 0 || prevClose <= 0 {
		return true, 0, 0, ""
	}
	pct := CNBoardLimitPct(symbol)
	isETF := isCNETFSymbol(symbol)
	tickMult := 100.0
	eps := 0.005
	if isETF {
		tickMult = 1000.0
		eps = 0.0005
	}
	upper := math.Round(prevClose*(1.0+pct)*tickMult) / tickMult
	lower := math.Round(prevClose*(1.0-pct)*tickMult) / tickMult
	if limitPrice > upper+eps {
		return false, lower, upper, fmt.Sprintf("A股涨跌停校验拦截：限价 %.3f 超过该板块涨停价 %.3f（±%.0f%%）", limitPrice, upper, pct*100)
	}
	if limitPrice < lower-eps {
		return false, lower, upper, fmt.Sprintf("A股涨跌停校验拦截：限价 %.3f 低于该板块跌停价 %.3f（±%.0f%%）", limitPrice, lower, pct*100)
	}
	return true, lower, upper, ""
}
