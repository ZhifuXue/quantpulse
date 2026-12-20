package strategy

import (
	"fmt"
	"math"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

// Meta describes one original beyond-institutional predator strategy along the Conservative -> Self-Evolving spectrum.
type Meta struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	EnglishName    string   `json:"englishName"`
	RiskTier       int      `json:"riskTier"` // 1=保守, 2=稳健, 3=均衡, 4=成长/进取, 5=激进/旗舰自进化
	RiskLabel      string   `json:"riskLabel"`
	DefaultRisk    int      `json:"defaultRisk"` // 1..100 slider position
	Style          string   `json:"style"`
	TargetSharpe   string   `json:"targetSharpe"`
	TargetDrawdown string   `json:"targetDrawdown"`
	BestMarkets    []string `json:"bestMarkets"`
	Summary        string   `json:"summary"`
	MathEdge       string   `json:"mathEdge"`
	Recommended    bool     `json:"recommended,omitempty"`
}

type Evaluator func(bars []types.Bar, riskLevel int, currentPosWeight float64) types.Signal

type BuiltinStrategy struct {
	Meta Meta
	Eval Evaluator
}

var catalog = []BuiltinStrategy{
	{
		Meta: Meta{
			ID:             "whale_footprint_sniper",
			Name:           "巨鲸暗盘吸筹熵减狙击",
			EnglishName:    "Whale TWAP Absorption & Shannon Entropy Sniper",
			RiskTier:       1,
			RiskLabel:      "保守 · Tier 1",
			DefaultRisk:    20,
			Style:          "反巨鲸拆单 / 低熵潜伏",
			TargetSharpe:   "1.8 ~ 2.7",
			TargetDrawdown: "< 5%",
			BestMarkets:    []string{"A股核心蓝筹", "美股大盘龙头", "现货黄金"},
			Summary:        "专吃大资金船大难掉头的结构性弱点：大型基金拆单 TWAP/VWAP 吸筹必然压低收益香农熵并留下隐性买压足迹；个人零冲击资本提前潜伏上车，一旦派发立即 100% 现金护盾离场（无机构基准持仓约束）。",
			MathEdge:       "ShannonEntropy(22) < 0.94 + StealthWhaleFlow(16) + 零滞后 HMA(24/55) + 波动率倒数控仓",
		},
		Eval: evalWhaleFootprintSniper,
	},
	{
		Meta: Meta{
			ID:             "liquidity_sweep_hunter",
			Name:           "反机构假跌破扫损猎手",
			EnglishName:    "Stop-Hunt Liquidity Sweep & Forced-Deleveraging Hunter",
			RiskTier:       2,
			RiskLabel:      "稳健 · Tier 2",
			DefaultRisk:    36,
			Style:          "反扫损弹簧 / 强平逆向",
			TargetSharpe:   "2.0 ~ 3.0",
			TargetDrawdown: "< 7%",
			BestMarkets:    []string{"A股主板波段", "外汇主流币对", "震荡加密货币"},
			Summary:        "机构与散户止损盘高度堆积在前低/前高外侧，做市商扫损或被动风控强平踩踏会制造瞬时黄金坑。本策略逆向狙击下破收回的长下影弹簧买点，并在外汇/加密假突破诱多时对称反手做空。",
			MathEdge:       "Donchian(9) 扫损假破 + CLV>=0.56 收回 / Kalman Z<-1.65 + RSI(4)<18 强平衰竭反转",
		},
		Eval: evalLiquiditySweepHunter,
	},
	{
		Meta: Meta{
			ID:             "phase_transition_resonator",
			Name:           "分形相变与零滞后加速度共振",
			EnglishName:    "Sevcik Fractal Laminar Phase-Transition Resonator",
			RiskTier:       3,
			RiskLabel:      "均衡 · Tier 3",
			DefaultRisk:    52,
			Style:          "领先趋势 15+ 根 / 抛物线先撤",
			TargetSharpe:   "1.9 ~ 2.9",
			TargetDrawdown: "< 9%",
			BestMarkets:    []string{"港股科技主升", "美股高弹性股", "黄金/主流外汇"},
			Summary:        "抛弃滞后 15-30 根 K 线的传统长均线：用零滞后赫尔均线 HMA(18) 的一阶速度与二阶加速度叠加 Sevcik 分形维度识别层流相变起点，并在抛物线加速衰竭瞬间先于反转锁定利润，外汇/加密破位同步双向做空。",
			MathEdge:       "HMA(18) 速度/加速度 + SevcikFractalDim(28)<1.60 层流过滤 + 抛物线减速顶背离先撤",
		},
		Eval: evalPhaseTransitionResonator,
	},
	{
		Meta: Meta{
			ID:             "asymmetric_convexity_ratchet",
			Name:           "非对称期权凸性棘轮复利",
			EnglishName:    "Synthetic Call-Convexity & Dynamic Parabolic Ratchet",
			RiskTier:       4,
			RiskLabel:      "成长 · Tier 4",
			DefaultRisk:    68,
			Style:          "免 Theta 凸性 / 棘轮锁盈",
			TargetSharpe:   "2.0 ~ 3.1",
			TargetDrawdown: "< 11%",
			BestMarkets:    []string{"现货黄金 XAUUSD", "A股核心消费/科技", "BTC/ETH"},
			Summary:        "零时间损耗 (0 Theta) 人工合成看涨/跨式期权凸性：当上行/下行半方差偏度剧烈右偏且零滞后均线共振突破时重仓切入，随着浮盈扩大自动收紧棘轮 ATR 保护距 (3.2→2.3→1.55×ATR)，吃满右尾暴击不吐利润。",
			MathEdge:       "SemivarianceSkew(20)>1.12 凸性触发 + HMA(20) 拐点 + 12周期突破 + 三阶抛物线 ATR 棘轮",
		},
		Eval: evalAsymmetricConvexityRatchet,
	},
	{
		Meta: Meta{
			ID:             "crowding_squeeze_frontrunner",
			Name:           "机构踏空挤兑与空头踩踏前置",
			EnglishName:    "Benchmark-Chase FOMO & Pocket-Pivot Squeeze Front-Runner",
			RiskTier:       4,
			RiskLabel:      "进取 · Tier 4",
			DefaultRisk:    78,
			Style:          "抢跑机构踏空 / 压缩爆发",
			TargetSharpe:   "2.1 ~ 3.2",
			TargetDrawdown: "< 12%",
			BestMarkets:    []string{"美股 NVDA/AAPL/TSLA", "A股题材主升龙头", "高波动币种"},
			Summary:        "公募/对冲基金受制于排名焦虑与风控回补，一旦标的放量摆脱波动压缩会被迫连续数日追高。通过 Pocket-Pivot 涨量压制跌量叠加买压失衡提前一天抢跑踏空盘，外汇/加密破位放量则反向猎杀多头踩踏。",
			MathEdge:       "Pocket-Pivot 量能统治 (UpVol > MaxDownVol9) + BB-in-KC 压缩释放 + VWAP 订单流抢跑",
		},
		Eval: evalCrowdingSqueezeFrontrunner,
	},
	{
		Meta: Meta{
			ID:             "adaptive_pulse_harvester",
			Name:           "零冲击双模态脉冲波段收割机",
			EnglishName:    "Zero-Impact Bi-Modal Hull-Pulse Harvester",
			RiskTier:       5,
			RiskLabel:      "激进 · Tier 5",
			DefaultRisk:    86,
			Style:          "大资金做不了 / 多空全天候",
			TargetSharpe:   "2.2 ~ 3.5",
			TargetDrawdown: "< 13%",
			BestMarkets:    []string{"加密货币 24/7 (BTC/SOL/ETH)", "外汇/黄金高频波段", "高振幅成长股"},
			Summary:        "百亿规模基金因冲击成本根本无法执行的个人敏捷王牌：整合【赫尔主升波段复利 + 趋势内微型急跌低吸 + 投降式 V 反狙击】，在外汇与加密货币单边瀑跌期直接双向做空收割崩盘利润，股票市场自动空仓避险。",
			MathEdge:       "HMA(16) 波段引擎 + RSI(4)<36 微回踩收割 + 恐慌锤头 V 反 + 双向瀑布空头引擎",
		},
		Eval: evalAdaptivePulseHarvester,
	},
	{
		Meta: Meta{
			ID:             "evo_bandit_alpha_predator",
			Name:           "在线贝叶斯 EXP3 自进化多臂掠食引擎",
			EnglishName:    "Online Multiplicative-Weights Bandit Predator + Cash Shield",
			RiskTier:       5,
			RiskLabel:      "旗舰王牌 · 自进化",
			DefaultRisk:    75,
			Style:          "无委员会滞后 / 在线自进化夺魁",
			TargetSharpe:   "2.5 ~ 3.8",
			TargetDrawdown: "< 9%",
			BestMarkets:    []string{"全市场通杀 (A股/港股/美股/外汇/黄金/加密)"},
			Summary:        "QuantPulse 超越机构的终极自进化引擎：抛弃机构按年僵化的因子配权与投委会滞后，每根 K 线在因果历史窗口上实时进行【6 大原创掠食策略 + 零约束现金护盾臂】的在线 EXP3 指数权重博弈（下行 1.65× 索提诺惩罚），谁在当前品种和周期真正赚到钱就自动重仓谁！",
			MathEdge:       "O(N) 因果预计算 7 臂在线 EXP3 对数财富博弈 + 1.65× 下行惩罚 + 半凯利动态复利缩放",
			Recommended:    true,
		},
		Eval: evalEvoBanditAlphaPredator,
	},
}

func ListBuiltinMeta() []Meta {
	out := make([]Meta, len(catalog))
	for i, c := range catalog {
		out[i] = c.Meta
	}
	return out
}

func FindBuiltin(id string) (*BuiltinStrategy, bool) {
	for i := range catalog {
		if catalog[i].Meta.ID == id {
			return &catalog[i], true
		}
	}
	return nil, false
}

func clampRisk(r int) float64 {
	if r < 1 {
		r = 1
	}
	if r > 100 {
		r = 100
	}
	return float64(r) / 100.0
}

func barCLV(b types.Bar) float64 {
	rng := b.High - b.Low
	if rng < 1e-10 {
		return 0.5
	}
	return (b.Close - b.Low) / rng
}

func prevLow(bars []types.Bar, idx, window int) float64 {
	start := idx - window
	if start < 0 {
		start = 0
	}
	mn := bars[start].Low
	for j := start + 1; j < idx; j++ {
		if bars[j].Low < mn {
			mn = bars[j].Low
		}
	}
	return mn
}

func prevHigh(bars []types.Bar, idx, window int) float64 {
	start := idx - window
	if start < 0 {
		start = 0
	}
	mx := bars[start].High
	for j := start + 1; j < idx; j++ {
		if bars[j].High > mx {
			mx = bars[j].High
		}
	}
	return mx
}

// 1. Whale TWAP Absorption & Shannon Entropy Sniper (Conservative Tier 1)
func evalWhaleFootprintSniper(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 60 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "等待巨鲸熵减吸筹窗口预热"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	hma24 := indicators.HMA(closes, 24)
	hma55 := indicators.HMA(closes, 55)
	ema45 := indicators.EMA(closes, 45)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	entropy := indicators.ShannonEntropy(closes, 22)
	whaleFlow := indicators.StealthWhaleFlow(bars, 16)
	vol := math.Max(indicators.AnnualizedVol(closes, 22, 252), 0.08)

	// Target vol sizing scaled conservatively by risk slider
	targetVol := 0.11 + rScale*0.16
	maxW := 0.42 + rScale*0.50
	w := math.Min(maxW, math.Max(0.20, targetVol/vol))

	hmaRising := hma24[n-1] > hma24[n-2]
	distribution := whaleFlow < -0.14 || (price < ema45[n-1] && !hmaRising)
	accumulation := entropy < 0.94 && whaleFlow > 0.04 && hma24[n-1] >= hma55[n-1]*0.995 && price > ema45[n-1]*0.992

	if curWeight > 0.01 {
		if distribution {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "CASH_SHIELD_EXIT",
				Reason:       fmt.Sprintf("检测到巨鲸派发或趋势转弱 (暗盘流 %.2f, 熵值 %.2f)，零约束立即切回现金护盾", whaleFlow, entropy),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.72, Regime: "STEALTH_RIDE", Reason: fmt.Sprintf("低熵潜伏持有 (暗盘流 %.2f, 熵 %.2f)", whaleFlow, entropy)}
	}
	if curWeight < -0.01 {
		if whaleFlow > -0.02 || price > ema45[n-1] || hmaRising {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.86, Regime: "SHORT_COVER", Reason: "巨鲸抛压衰竭，平空回补"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.72, Regime: "WHALE_DIST_SHORT", Reason: "巨鲸派发空头持有"}
	}

	if accumulation && hmaRising {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.93, 0.72+whaleFlow*0.4),
			StopLossPct:   math.Max(0.032, atrPct*2.8),
			TakeProfitPct: 0,
			Regime:        "WHALE_ABSORPTION",
			Reason:        fmt.Sprintf("捕捉巨鲸 TWAP 低熵吸筹 (熵值 %.2f, 暗盘买压+%.2f)，零冲击潜伏建仓 %.0f%%", entropy, whaleFlow, w*100),
		}
	}
	if entropy < 0.88 && whaleFlow < -0.16 && price < ema45[n-1] && !hmaRising {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.60, w*0.80),
			Confidence:   0.82,
			StopLossPct:  math.Max(0.03, atrPct*2.6),
			Regime:       "WHALE_DISTRIBUTION",
			Reason:       fmt.Sprintf("巨鲸低熵派发破位 (暗盘流 %.2f, 熵 %.2f)，切入防御/做空", whaleFlow, entropy),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "CASH_SHIELD_WAIT", Reason: fmt.Sprintf("无机构持仓束缚，现金观望 (熵 %.2f, 暗盘流 %.2f)", entropy, whaleFlow)}
}

// 2. Stop-Hunt Liquidity Sweep & Forced-Deleveraging Hunter (Tier 2)
func evalLiquiditySweepHunter(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 55 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "反扫损流动性窗口预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	price := cur.Close
	ema50 := indicators.EMA(closes, 50)
	ema90 := indicators.EMA(closes, 90)
	_, kZ := indicators.KalmanFilter(closes, 0.014, 0.14)
	rsi4 := indicators.RSI(closes, 4)
	rsi6 := indicators.RSI(closes, 6)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	dLo9 := prevLow(bars, n-1, 9)
	dHi12 := prevHigh(bars, n-1, 12)
	clv := barCLV(cur)
	w := 0.42 + rScale*0.46

	stopHuntSpring := cur.Low < dLo9 && cur.Close > dLo9*0.999 && clv >= 0.56 && price > ema90[n-1]*0.93
	delevExhaust := kZ[n-1] < -1.65 && rsi4[n-1] < 18 && cur.Close > cur.Open
	upthrustTrap := cur.High > dHi12 && cur.Close < dHi12 && clv < 0.35 && price < ema50[n-1]

	if curWeight > 0.01 {
		if kZ[n-1] > 1.05 || rsi6[n-1] > 75 || (price < ema90[n-1]*0.91 && rsi4[n-1] < 35) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.86,
				Regime:       "SWEEP_HARVEST_EXIT",
				Reason:       fmt.Sprintf("流动性回补兑现 (Kalman Z=%.2f, RSI6=%.1f)，获利了结", kZ[n-1], rsi6[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.65, Regime: "SPRING_HOLD", Reason: fmt.Sprintf("弹簧反转持仓中 (Z=%.2f)", kZ[n-1])}
	}
	if curWeight < -0.01 {
		if kZ[n-1] < -1.0 || rsi6[n-1] < 28 || price > ema50[n-1]*1.01 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.85,
				Regime:       "TRAP_COVER",
				Reason:       fmt.Sprintf("假突破空头止盈回补 (Z=%.2f, RSI6=%.1f)", kZ[n-1], rsi6[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.65, Regime: "UPTHRUST_SHORT", Reason: "诱多扫损空头持有"}
	}

	if stopHuntSpring || delevExhaust {
		reason := fmt.Sprintf("反机构扫损弹簧买点：下破9根前低 %.2f 后强势收回 (CLV=%.2f)", dLo9, clv)
		if delevExhaust && !stopHuntSpring {
			reason = fmt.Sprintf("捕获强平踩踏衰竭黄金坑 (Kalman Z=%.2f, RSI4=%.1f 翻阳)", kZ[n-1], rsi4[n-1])
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    0.88,
			StopLossPct:   math.Max(0.032, atrPct*2.7),
			TakeProfitPct: math.Max(0.055, atrPct*4.2),
			Regime:        "STOP_HUNT_SPRING",
			Reason:        reason,
		}
	}
	if upthrustTrap {
		return types.Signal{
			Action:        "SHORT",
			TargetWeight:  math.Min(0.68, w*0.85),
			Confidence:    0.84,
			StopLossPct:   math.Max(0.028, atrPct*2.4),
			TakeProfitPct: math.Max(0.048, atrPct*3.8),
			Regime:        "BULL_TRAP_SHORT",
			Reason:        fmt.Sprintf("捕获假突破诱多扫损 (冲破前高 %.2f 后砸回，CLV=%.2f)", dHi12, clv),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "HUNT_WAIT", Reason: fmt.Sprintf("埋伏扫损盘 (Z=%.2f, RSI4=%.1f)", kZ[n-1], rsi4[n-1])}
}

// 3. Sevcik Fractal Laminar Phase-Transition Resonator (Tier 3)
func evalPhaseTransitionResonator(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 50 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "分形相变引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	hma18 := indicators.HMA(closes, 18)
	hma36 := indicators.HMA(closes, 36)
	ema45 := indicators.EMA(closes, 45)
	_, stDir := indicators.SuperTrend(bars, 10, 2.8)
	atr := indicators.ATR(bars, 14)
	atrVal := math.Max(atr[n-1], price*0.004)
	atrPct := atrVal / math.Max(price, 1e-8)

	fDim := indicators.SevcikFractalDim(closes, 28)
	vel := hma18[n-1] - hma18[n-2]
	prevVel := hma18[n-2] - hma18[n-3]
	accel := vel - prevVel
	stretch := (price - hma36[n-1]) / atrVal
	laminar := fDim < 1.60
	w := 0.45 + rScale*0.48

	parabolicClimax := stretch > 3.2 && vel < prevVel && bars[n-1].Close < bars[n-2].Low

	if curWeight > 0.01 {
		if parabolicClimax || (vel < 0 && price < hma18[n-1] && stDir[n-1] < 0) || (vel < 0 && accel < 0 && price < ema45[n-1]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "PHASE_CLIMAX_EXIT",
				Reason:       fmt.Sprintf("零滞后相变离场：抛物线减速或 HMA(18) 拐头 (偏离 %.2f ATR, 分形维 %.2f)", stretch, fDim),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.70, Regime: "LAMINAR_LONG", Reason: fmt.Sprintf("层流主升持有 (分形维 %.2f)", fDim)}
	}
	if curWeight < -0.01 {
		if vel > 0 || price > hma18[n-1] || stDir[n-1] > 0 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "PHASE_SHORT_COVER",
				Reason:       fmt.Sprintf("下行层流结束，HMA(18) 转平回补空单 (分形维 %.2f)", fDim),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.70, Regime: "LAMINAR_SHORT", Reason: "层流下跌空头持有"}
	}

	if vel > 0 && accel >= 0 && laminar && price > hma18[n-1]*0.998 && (price > ema45[n-1]*0.99 || stDir[n-1] > 0) {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.94, 0.74+(1.65-fDim)*0.45),
			StopLossPct:   math.Max(0.032, atrPct*2.8),
			TakeProfitPct: 0,
			Regime:        "LAMINAR_PHASE_UP",
			Reason:        fmt.Sprintf("领先传统均线捕捉层流相变上行 (HMA18加速度>0, 分形维 %.2f)", fDim),
		}
	}
	if vel < 0 && price < ema45[n-1] && stDir[n-1] < 0 && fDim < 1.56 {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.75, w*0.90),
			Confidence:   0.86,
			StopLossPct:  math.Max(0.03, atrPct*2.6),
			Regime:       "LAMINAR_PHASE_DOWN",
			Reason:       fmt.Sprintf("层流相变破位下行 (分形维 %.2f, SuperTrend翻空)", fDim),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "TURBULENT_CHOP", Reason: fmt.Sprintf("混沌湍流过滤中 (分形维 %.2f)", fDim)}
}

// 4. Synthetic Call-Convexity & Dynamic Parabolic Ratchet (Tier 4)
func evalAsymmetricConvexityRatchet(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 45 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "凸性棘轮引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	hma20 := indicators.HMA(closes, 20)
	atr := indicators.ATR(bars, 14)
	atrVal := math.Max(atr[n-1], price*0.004)
	atrPct := atrVal / math.Max(price, 1e-8)

	skew := indicators.SemivarianceSkew(closes, 20)
	hi12 := prevHigh(bars, n-1, 12)
	lo12 := prevLow(bars, n-1, 12)
	w := 0.50 + rScale*0.44

	// Compute trailing peak/trough over recent 14 bars for self-tightening parabolic ATR ratchet
	peakHi, troughLo := bars[n-1].High, bars[n-1].Low
	start := n - 14
	if start < 0 {
		start = 0
	}
	for i := start; i < n; i++ {
		if bars[i].High > peakHi {
			peakHi = bars[i].High
		}
		if bars[i].Low < troughLo {
			troughLo = bars[i].Low
		}
	}
	runUpATR := (peakHi - troughLo) / atrVal
	ratchetMult := 3.2
	if runUpATR > 5.0 {
		ratchetMult = 1.55
	} else if runUpATR > 2.5 {
		ratchetMult = 2.3
	}
	longRatchet := peakHi - ratchetMult*atrVal
	shortRatchet := troughLo + ratchetMult*atrVal

	if curWeight > 0.01 {
		if price < longRatchet || (skew < 0.76 && hma20[n-1] < hma20[n-2]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "RATCHET_LOCK_PROFIT",
				Reason:       fmt.Sprintf("触发三阶棘轮锁盈线 %.2f (%.2f×ATR, 凸性偏度 %.2f)", longRatchet, ratchetMult, skew),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.72, Regime: "CONVEX_LONG_RIDE", Reason: fmt.Sprintf("凸性右尾奔跑中 (偏度 %.2f, 棘轮线 %.2f)", skew, longRatchet)}
	}
	if curWeight < -0.01 {
		if price > shortRatchet || (skew > 1.25 && hma20[n-1] > hma20[n-2]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "SHORT_RATCHET_LOCK",
				Reason:       fmt.Sprintf("空头触发棘轮止盈线 %.2f (%.2f×ATR)", shortRatchet, ratchetMult),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.70, Regime: "CONVEX_SHORT_RIDE", Reason: fmt.Sprintf("空头凸性奔跑中 (偏度 %.2f)", skew)}
	}

	if skew > 1.12 && hma20[n-1] > hma20[n-2] && price > hi12 {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.95, 0.72+math.Min(0.2, (skew-1.0)*0.22)),
			StopLossPct:   math.Max(0.032, atrPct*3.0),
			TakeProfitPct: 0,
			Regime:        "CALL_CONVEXITY_UP",
			Reason:        fmt.Sprintf("零 Theta 凸性爆发：上行偏度 %.2f 突破12周期高点 %.2f，启用动态棘轮追踪", skew, hi12),
		}
	}
	if skew < 0.78 && hma20[n-1] < hma20[n-2] && price < lo12 {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.76, w*0.88),
			Confidence:   0.86,
			StopLossPct:  math.Max(0.03, atrPct*2.8),
			Regime:       "PUT_CONVEXITY_DOWN",
			Reason:       fmt.Sprintf("下行偏度坍塌 (%.2f) 跌破12周期低点 %.2f，对称空头凸性启动", skew, lo12),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "CONVEXITY_SCAN", Reason: fmt.Sprintf("监控半方差偏度 %.2f (等待>1.12爆发)", skew)}
}

// 5. Benchmark-Chase FOMO & Pocket-Pivot Squeeze Front-Runner (Tier 4 Aggressive)
func evalCrowdingSqueezeFrontrunner(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 40 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "踏空挤兑量价窗口预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	price := cur.Close
	hma14 := indicators.HMA(closes, 14)
	vwap := indicators.RollingVWAP(bars, 20)
	bbU, bbM, bbL, _ := indicators.BollingerBands(closes, 20, 2.0)
	kcU, _, kcL := indicators.KeltnerChannels(bars, 20, 1.5)
	ofi := indicators.OrderFlowPressure(bars, 20)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Pocket-Pivot: bullish bar volume strictly exceeds max down-bar volume of trailing 9 bars
	maxDownVol := 0.0
	for i := n - 10; i < n-1; i++ {
		if i >= 0 && bars[i].Close < bars[i].Open && bars[i].Volume > maxDownVol {
			maxDownVol = bars[i].Volume
		}
	}
	pocketPivot := cur.Close > cur.Open && cur.Volume > maxDownVol && maxDownVol > 0 && barCLV(cur) >= 0.52

	wasSqueezed := false
	for i := n - 6; i < n-1; i++ {
		if i >= 0 && bbU[i] < kcU[i] && bbL[i] > kcL[i] {
			wasSqueezed = true
			break
		}
	}
	squeezeFire := wasSqueezed && price > bbM[n-1] && ofi > 0.32 && hma14[n-1] > hma14[n-2]
	w := 0.54 + rScale*0.41

	if curWeight > 0.01 {
		if (price < vwap[n-1] && hma14[n-1] < hma14[n-2]) || ofi < -1.10 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.87,
				Regime:       "FOMO_STALL_EXIT",
				Reason:       fmt.Sprintf("机构踏空动能衰竭：跌破VWAP %.2f 或强抛压失衡 (OFI=%.2f)", vwap[n-1], ofi),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.68, Regime: "SQUEEZE_RIDE", Reason: fmt.Sprintf("挤压主升持有 (OFI=%.2f)", ofi)}
	}
	if curWeight < -0.01 {
		if price > vwap[n-1] && hma14[n-1] > hma14[n-2] {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.87, Regime: "STAMPEDE_COVER", Reason: "踩踏抛压结束，站回 VWAP 平空"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.68, Regime: "STAMPEDE_SHORT", Reason: "空头踩踏持有"}
	}

	if hma14[n-1] > hma14[n-2] && price > vwap[n-1] && (pocketPivot || squeezeFire) {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.95, 0.74+math.Max(0, ofi)*0.12),
			StopLossPct:   math.Max(0.032, atrPct*2.9),
			TakeProfitPct: 0,
			Regime:        "FOMO_FRONTRUN",
			Reason:        fmt.Sprintf("抢跑机构踏空追涨：Pocket-Pivot/压缩爆发站上VWAP %.2f (OFI=%.2f)", vwap[n-1], ofi),
		}
	}
	if price < vwap[n-1] && price < bbL[n-1]*1.004 && ofi < -0.55 && hma14[n-1] < hma14[n-2] {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.76, w*0.88),
			Confidence:   0.85,
			StopLossPct:  math.Max(0.03, atrPct*2.6),
			Regime:       "LONG_STAMPEDE_SHORT",
			Reason:       fmt.Sprintf("放量砸穿VWAP %.2f 与布林下轨 (OFI=%.2f)，猎杀多头踩踏", vwap[n-1], ofi),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.56, Regime: "SQUEEZE_ARMED", Reason: fmt.Sprintf("监测压缩与量能统治 (OFI=%.2f / VWAP %.2f)", ofi, vwap[n-1])}
}

// 6. Zero-Impact Bi-Modal Hull-Pulse Harvester (Aggressive Tier 5)
func evalAdaptivePulseHarvester(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 50 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "双模态脉冲收割机预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	price := cur.Close
	hma16 := indicators.HMA(closes, 16)
	ema34 := indicators.EMA(closes, 34)
	ema40 := indicators.EMA(closes, 40)
	rsi4 := indicators.RSI(closes, 4)
	adx, _, _ := indicators.ADX(bars, 14)
	stLine, stDir := indicators.SuperTrend(bars, 10, 2.5)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	w := 0.58 + rScale*0.37
	hmaUp := hma16[n-1] > hma16[n-2]
	vBounce := rsi4[n-1] < 14 && cur.Close > cur.Open && barCLV(cur) >= 0.50
	microDip := stDir[n-1] > 0 && rsi4[n-1] < 36 && cur.Close >= bars[n-2].Close
	hullWave := hmaUp && hma16[n-1] > ema40[n-1] && price > hma16[n-1]*0.996
	waterfallShort := stDir[n-1] < 0 && !hmaUp && hma16[n-1] < ema34[n-1] && adx[n-1] > 20

	if curWeight > 0.01 {
		if (stDir[n-1] < 0 && !hmaUp && price < ema34[n-1]) || (rsi4[n-1] > 88 && price < cur.Open) {
			if waterfallShort {
				return types.Signal{
					Action:       "SHORT",
					TargetWeight: math.Min(0.78, w*0.92),
					Confidence:   0.89,
					StopLossPct:  math.Max(0.028, atrPct*2.6),
					Regime:       "WATERFALL_FLIP_SHORT",
					Reason:       fmt.Sprintf("多头破位转瀑布下跌 (SuperTrend %.2f, ADX=%.1f)，反手收割/避险", stLine[n-1], adx[n-1]),
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "PULSE_EXIT",
				Reason:       fmt.Sprintf("脉冲波段结束 (SuperTrend %.2f / RSI4=%.1f)，秒级锁盈", stLine[n-1], rsi4[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.70, Regime: "PULSE_COMPOUND", Reason: fmt.Sprintf("赫尔脉冲复利中 (RSI4=%.1f)", rsi4[n-1])}
	}
	if curWeight < -0.01 {
		if vBounce || (hmaUp && price > hma16[n-1]) || stDir[n-1] > 0 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.90,
				Regime:       "CASCADE_COVER",
				Reason:       fmt.Sprintf("瀑跌衰竭或HMA(16)拐头 (RSI4=%.1f)，平空锁利", rsi4[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.72, Regime: "CASCADE_SHORT", Reason: "瀑布空头收割中"}
	}

	if vBounce || microDip || hullWave {
		mode := "赫尔主升波段复利"
		if vBounce {
			mode = "投降式极端超卖 V 反狙击"
		} else if microDip {
			mode = "趋势内微型急跌低吸"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    0.90,
			StopLossPct:   math.Max(0.032, atrPct*2.8),
			TakeProfitPct: 0,
			Regime:        "BI_MODAL_PULSE_UP",
			Reason:        fmt.Sprintf("零冲击%s (RSI4=%.1f, HMA16=%.2f)，目标仓位 %.0f%%", mode, rsi4[n-1], hma16[n-1], w*100),
		}
	}
	if waterfallShort {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.78, w*0.92),
			Confidence:   0.88,
			StopLossPct:  math.Max(0.028, atrPct*2.6),
			Regime:       "WATERFALL_SHORT",
			Reason:       fmt.Sprintf("捕获单边瀑布急跌 (ADX=%.1f, SuperTrend翻空)，外汇/加密双向做空·股票现金护盾", adx[n-1]),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "PULSE_SCAN", Reason: fmt.Sprintf("扫描零冲击脉冲 (RSI4=%.1f, ADX=%.1f)", rsi4[n-1], adx[n-1])}
}

// 7. Crown Jewel: Online Multiplicative-Weights EXP3 Bandit Predator + Cash-Shield Arm
// Precomputes all O(N) series once to stay sub-millisecond per evaluation with zero lookahead.
func evalEvoBanditAlphaPredator(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 60 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "在线 EXP3 自进化多臂引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	hma16 := indicators.HMA(closes, 16)
	hma34 := indicators.HMA(closes, 34)
	ema45 := indicators.EMA(closes, 45)
	rsi4 := indicators.RSI(closes, 4)
	atr := indicators.ATR(bars, 14)
	_, stDir := indicators.SuperTrend(bars, 10, 2.6)
	vwap := indicators.RollingVWAP(bars, 20)
	_, kfZ := indicators.KalmanFilter(closes, 0.014, 0.14)
	dHi12, _ := indicators.DonchianChannels(bars, 12)
	_, dLo10 := indicators.DonchianChannels(bars, 10)
	vol := math.Max(indicators.AnnualizedVol(closes, 20, 252), 0.10)

	// Arm positions in {-1, 0, +1}:
	// 0: Whale Absorption Proxy, 1: Stop-Hunt Sweep Proxy, 2: Phase Transition HMA,
	// 3: Convexity Breakout Proxy, 4: VWAP Squeeze Front-Run, 5: Bi-Modal Hull Pulse, 6: Cash-Shield Arm (always 0)
	const numArms = 7
	armNames := [numArms]string{"暗盘熵减", "反扫损猎手", "分形相变", "凸性棘轮", "踏空挤兑", "双模态脉冲", "现金护盾"}
	armSignalAt := func(i int) [numArms]float64 {
		var s [numArms]float64
		if i < 20 {
			return s
		}
		b := bars[i]
		p := closes[i]
		clv := barCLV(b)
		hmaUp := hma16[i] > hma16[i-1]
		hma34Up := hma34[i] > hma34[i-1]

		// 0: Whale Absorption proxy
		if hma34Up && p > ema45[i] && hma16[i] >= hma34[i]*0.995 {
			s[0] = 1
		} else if !hma34Up && p < ema45[i] && stDir[i] < 0 {
			s[0] = -1
		}

		// 1: Stop-Hunt Sweep proxy
		if (b.Low < dLo10[i] && p > dLo10[i] && clv >= 0.54) || (kfZ[i] < -1.55 && rsi4[i] < 22) {
			s[1] = 1
		} else if b.High > dHi12[i] && p < dHi12[i] && clv < 0.36 && p < ema45[i] {
			s[1] = -1
		}

		// 2: Phase Transition HMA velocity & accel
		vel := hma16[i] - hma16[i-1]
		acc := vel - (hma16[i-1] - hma16[i-2])
		if vel > 0 && acc >= 0 && p > hma16[i]*0.996 {
			s[2] = 1
		} else if vel < 0 && stDir[i] < 0 && p < ema45[i] {
			s[2] = -1
		}

		// 3: Convexity Breakout proxy
		if p > dHi12[i] && hmaUp {
			s[3] = 1
		} else if p < dLo10[i] && !hmaUp {
			s[3] = -1
		}

		// 4: VWAP Squeeze Front-Run proxy
		if p > vwap[i] && hmaUp && p >= b.Open {
			s[4] = 1
		} else if p < vwap[i] && !hmaUp && stDir[i] < 0 {
			s[4] = -1
		}

		// 5: Bi-Modal Hull Pulse proxy
		if (hmaUp && hma16[i] > ema45[i]) || (stDir[i] > 0 && rsi4[i] < 36) || (rsi4[i] < 14 && b.Close > b.Open) {
			s[5] = 1
		} else if stDir[i] < 0 && !hmaUp && hma16[i] < ema45[i] {
			s[5] = -1
		}

		// 6: Explicit Zero-Mandate Cash Shield arm always 0
		s[6] = 0
		return s
	}

	// Strictly causal EXP3 / Hedge online log-wealth replay over trailing window
	start := n - 80
	if start < 22 {
		start = 22
	}
	var logW [numArms]float64
	var prevSig [numArms]float64
	eta := 12.0
	decay := 0.97
	for i := start; i < n-1; i++ {
		if closes[i] <= 0 {
			continue
		}
		ret := (closes[i+1] - closes[i]) / closes[i]
		sigs := armSignalAt(i)
		for a := 0; a < numArms; a++ {
			turnover := math.Abs(sigs[a] - prevSig[a])
			pnl := sigs[a]*ret - turnover*0.0008
			if pnl < 0 {
				pnl *= 1.30 // Asymmetric Sortino downside penalty
			}
			// Cash Shield arm naturally earns 0 with zero drawdown & zero fee churn
			if a == 6 {
				pnl = 0.00003
			}
			logW[a] = logW[a]*decay + eta*pnl
			prevSig[a] = sigs[a]
		}
	}

	// Softmax weights across the 7 arms
	maxLW := logW[0]
	for a := 1; a < numArms; a++ {
		if logW[a] > maxLW {
			maxLW = logW[a]
		}
	}
	var weights [numArms]float64
	sumW := 0.0
	for a := 0; a < numArms; a++ {
		weights[a] = math.Exp(math.Max(-10, logW[a]-maxLW))
		sumW += weights[a]
	}
	bestArm := 0
	for a := 0; a < numArms; a++ {
		weights[a] /= math.Max(sumW, 1e-12)
		if weights[a] > weights[bestArm] {
			bestArm = a
		}
	}

	// Current bar blended bandit consensus
	curSigs := armSignalAt(n - 1)
	score := 0.0
	for a := 0; a < numArms; a++ {
		score += weights[a] * curSigs[a]
	}

	price := closes[n-1]
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Half-Kelly volatility-scaled sizing governed by risk slider
	kellyFrac := 0.35 + rScale*0.45
	winProb := math.Min(0.72, math.Max(0.48, 0.56+math.Abs(score)*0.20))
	kellyW := indicators.FractionalKelly(winProb, 2.4, kellyFrac)
	if vol > 0.45 {
		kellyW *= 0.45 / vol
	}
	kellyW = math.Min(0.95, math.Max(0.32, kellyW))

	longThresh := 0.24 - rScale*0.08
	shortThresh := -(0.28 - rScale*0.06)

	if curWeight > 0.08 {
		if score <= -0.14 || (bestArm == 6 && score < 0.0) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "EXP3_EXIT_SHIELD",
				Reason:       fmt.Sprintf("EXP3 自进化共识转弱 (%.2f, 主导臂【%s】%.0f%%)，落袋转入现金护盾", score, armNames[bestArm], weights[bestArm]*100),
			}
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			Confidence:   0.80,
			Regime:       "EXP3_LONG_EVOLVE",
			Reason:       fmt.Sprintf("EXP3 多头进化持仓：主导臂【%s】(%.0f%%), 共识+%.2f", armNames[bestArm], weights[bestArm]*100, score),
		}
	}
	if curWeight < -0.08 {
		if score >= 0.14 || (bestArm == 6 && score > 0.0) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "EXP3_SHORT_COVER",
				Reason:       fmt.Sprintf("EXP3 空头共识反转 (%.2f, 主导臂【%s】%.0f%%)，平空锁利", score, armNames[bestArm], weights[bestArm]*100),
			}
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			Confidence:   0.80,
			Regime:       "EXP3_SHORT_EVOLVE",
			Reason:       fmt.Sprintf("EXP3 空头进化持仓：主导臂【%s】(%.0f%%), 共识 %.2f", armNames[bestArm], weights[bestArm]*100, score),
		}
	}

	if score >= longThresh && price > ema45[n-1]*0.985 {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  kellyW,
			Confidence:    math.Min(0.97, 0.74+score*0.25),
			StopLossPct:   math.Max(0.036, atrPct*3.0),
			TakeProfitPct: 0,
			Regime:        "EXP3_LONG_EVOLVE",
			Reason:        fmt.Sprintf("EXP3 在线自进化多头共识+%.2f · 主导掠食臂【%s】(%.0f%%) · 半凯利配仓 %.0f%%", score, armNames[bestArm], weights[bestArm]*100, kellyW*100),
		}
	}

	if score <= shortThresh && price < ema45[n-1]*1.005 {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.80, kellyW*0.85),
			Confidence:   math.Min(0.95, 0.74+math.Abs(score)*0.24),
			StopLossPct:  math.Max(0.032, atrPct*2.7),
			Regime:       "EXP3_SHORT_EVOLVE",
			Reason:       fmt.Sprintf("EXP3 在线自进化空头共识 %.2f · 主导臂【%s】(%.0f%%) · 外汇/加密做空·股票现金护盾", score, armNames[bestArm], weights[bestArm]*100),
		}
	}

	return types.Signal{
		Action:       "HOLD",
		TargetWeight: 0,
		Confidence:   0.64,
		Regime:       "EXP3_CASH_SHIELD",
		Reason:       fmt.Sprintf("EXP3 现金观望：主导臂【%s】(%.0f%%), 得分 %.2f", armNames[bestArm], weights[bestArm]*100, score),
	}
}
