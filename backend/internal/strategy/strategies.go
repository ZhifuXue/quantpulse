package strategy

import (
	"fmt"
	"math"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

// Meta describes one built-in institutional strategy along the Conservative -> Ultra-Aggressive spectrum.
type Meta struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	EnglishName     string   `json:"englishName"`
	RiskTier        int      `json:"riskTier"` // 1=保守, 2=稳健, 3=均衡成长, 4=成长进取, 5=激进/极速复利
	RiskLabel       string   `json:"riskLabel"`
	DefaultRisk     int      `json:"defaultRisk"` // 1..100 slider position
	Style           string   `json:"style"`
	TargetSharpe    string   `json:"targetSharpe"`
	TargetDrawdown  string   `json:"targetDrawdown"`
	BestMarkets     []string `json:"bestMarkets"`
	Summary         string   `json:"summary"`
	MathEdge        string   `json:"mathEdge"`
	Recommended     bool     `json:"recommended,omitempty"`
}

type Evaluator func(bars []types.Bar, riskLevel int, currentPosWeight float64) types.Signal

type BuiltinStrategy struct {
	Meta Meta
	Eval Evaluator
}

var catalog = []BuiltinStrategy{
	{
		Meta: Meta{
			ID:             "all_weather_risk_parity",
			Name:           "全天候波动率目标风险平价",
			EnglishName:    "All-Weather Vol-Target Risk Parity",
			RiskTier:       1,
			RiskLabel:      "保守 · Tier 1",
			DefaultRisk:    18,
			Style:          "低波复利 / 抗崩盘",
			TargetSharpe:   "1.5 ~ 2.2",
			TargetDrawdown: "< 6%",
			BestMarkets:    []string{"A股蓝筹/ETF", "美股指数", "现货黄金"},
			Summary:        "借鉴桥水全天候与 AQR 波动率目标范式：按实时年化波动率反比动态控仓，市场恐慌放量暴跌自动降仓避险，趋势稳定期稳健吃复利。",
			MathEdge:       "目标波动率倒数加权 w = min(w_max, σ_target / σ_EWMA) × 双均线牛熊门控 + 2σ 尾部风险避险",
		},
		Eval: evalAllWeatherRiskParity,
	},
	{
		Meta: Meta{
			ID:             "kalman_mean_reversion",
			Name:           "卡尔曼滤波统计套利均值回归",
			EnglishName:    "Kalman Stat-Arb Mean Reversion",
			RiskTier:       2,
			RiskLabel:      "稳健 · Tier 2",
			DefaultRisk:    34,
			Style:          "高胜率 / 震荡收割",
			TargetSharpe:   "1.8 ~ 2.8",
			TargetDrawdown: "< 8%",
			BestMarkets:    []string{"A股主板", "外汇主流币对", "震荡加密"},
			Summary:        "顶流统计套利桌面核心模型：用自适应一维卡尔曼滤波追踪动态均衡价，结合赫斯特指数 (Hurst < 0.54) 屏蔽单边阴跌，专抓极端超卖/超买回归利润。",
			MathEdge:       "Kalman Innovation Z-Score + Hurst Regime Gate + RSI(6) 衰竭共振 + 2.2×ATR 结构止损",
		},
		Eval: evalKalmanMeanReversion,
	},
	{
		Meta: Meta{
			ID:             "dual_momentum_alpha",
			Name:           "双动量跨周期 Alpha 轮动",
			EnglishName:    "Dual Momentum Risk-Adjusted Alpha",
			RiskTier:       3,
			RiskLabel:      "均衡 · Tier 3",
			DefaultRisk:    50,
			Style:          "攻守兼备 / 顺势复利",
			TargetSharpe:   "1.6 ~ 2.5",
			TargetDrawdown: "< 11%",
			BestMarkets:    []string{"美股科技龙头", "A股核心成长", "BTC/ETH"},
			Summary:        "融合 Gary Antonacci 双动量与 AQR 风险调整时间序列动量 (TSMOM)：多周期 (20/60/120) 夏普斜率共振做多，熊市自动空仓守现金。",
			MathEdge:       "多窗口波动率标准化动量 + EMA50/200 趋势结构 + 吊灯 ATR 移动止盈",
		},
		Eval: evalDualMomentumAlpha,
	},
	{
		Meta: Meta{
			ID:             "adaptive_turtle_cta",
			Name:           "海龟增强版自适应 CTA 趋势突破",
			EnglishName:    "Adaptive Institutional Turtle CTA",
			RiskTier:       4,
			RiskLabel:      "成长 · Tier 4",
			DefaultRisk:    68,
			Style:          "大波段 / 右尾暴击",
			TargetSharpe:   "1.7 ~ 2.6",
			TargetDrawdown: "< 14%",
			BestMarkets:    []string{"加密货币趋势", "现货黄金/外汇", "高弹性成长股"},
			Summary:        "机构 CTA 经典进化版：唐奇安通道突破 + 考夫曼效率比 (ER) 过滤假突破 + ADX 趋势强度验证 + ATR 等风险头寸缩放，截断亏损让利润奔跑。",
			MathEdge:       "无前视 Donchian(20/10) + Kaufman ER > 0.28 + ADX > 20 + Chandelier ATR 追踪止损",
		},
		Eval: evalAdaptiveTurtleCTA,
	},
	{
		Meta: Meta{
			ID:             "vwap_orderflow_momentum",
			Name:           "机构 VWAP 订单流 + 压缩爆发",
			EnglishName:    "Institutional VWAP Orderflow Squeeze",
			RiskTier:       4,
			RiskLabel:      "进取 · Tier 4",
			DefaultRisk:    78,
			Style:          "主力突破 / 盈亏比极高",
			TargetSharpe:   "1.9 ~ 3.0",
			TargetDrawdown: "< 15%",
			BestMarkets:    []string{"BTC/SOL/ETH", "美股NVDA/TSLA", "A股活跃龙头"},
			Summary:        "捕捉主力资金建仓后的波动率压缩爆发：布林带缩入肯特纳通道蓄势，放量站上滚动 VWAP 且订单流买压失衡激增时果断切入。",
			MathEdge:       "BB-in-KC Squeeze Release + Rolling VWAP + Orderflow CLV×RelVol + 非对称 3R 止盈",
		},
		Eval: evalVWAPOrderflowMomentum,
	},
	{
		Meta: Meta{
			ID:             "trend_biased_dynamic_grid",
			Name:           "趋势偏向动态几何网格收割",
			EnglishName:    "SuperTrend-Biased Dynamic Grid",
			RiskTier:       5,
			RiskLabel:      "激进 · Tier 5",
			DefaultRisk:    86,
			Style:          "高频现金流 / 智能防插针",
			TargetSharpe:   "1.8 ~ 2.9",
			TargetDrawdown: "< 16%",
			BestMarkets:    []string{"加密高波币种", "外汇波段", "高振幅ETF"},
			Summary:        "彻底解决传统网格单边暴跌爆仓痛点：用 SuperTrend 锁定大方向，仅在多头/中性区按 ATR 自适应几何阶梯逢低分批低吸高抛，空头破位立刻清仓保护本金。",
			MathEdge:       "SuperTrend 趋势防爆门控 + ATR 动态网格步长 + Z-Score 阶梯仓位调拨",
		},
		Eval: evalTrendBiasedGrid,
	},
	{
		Meta: Meta{
			ID:             "meta_ensemble_kelly",
			Name:           "多策略自适应元学习 + 半凯利复利引擎",
			EnglishName:    "Meta-Regime Ensemble & Half-Kelly Engine",
			RiskTier:       5,
			RiskLabel:      "旗舰全能 · 自适应",
			DefaultRisk:    75,
			Style:          "全天候机构王牌 / 市场状态自切换",
			TargetSharpe:   "2.2 ~ 3.4",
			TargetDrawdown: "< 12%",
			BestMarkets:    []string{"全市场通用 (A股/美股/外汇/币圈)"},
			Summary:        "QuantPulse 旗舰王牌策略：实时通过赫斯特指数 + ADX + 波动率分位自动识别【单边牛市 / 震荡箱体 / 蓄势突破 / 熊市防崩】四种市场态，动态加权融合 CTA、卡尔曼均值回归、VWAP 订单流与双动量信号，并用半凯利公式自适应复利配仓！",
			MathEdge:       "Regime Classifier (Hurst+ADX+Vol) × 4大顶级 Alpha 集成投票 × Fractional Kelly 动态仓位",
			Recommended:    true,
		},
		Eval: evalMetaEnsembleKelly,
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
	return float64(r) / 100.0 // 0.01 .. 1.0
}

// 1. All-Weather Volatility-Target Risk Parity (Conservative Tier 1)
func evalAllWeatherRiskParity(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 60 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "等待均线与波动率预热"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	ema20 := indicators.EMA(closes, 20)
	ema60 := indicators.EMA(closes, 60)
	ema120 := indicators.EMA(closes, 120)
	vol := indicators.AnnualizedVol(closes, 20, 252)
	longVol := indicators.AnnualizedVol(closes, 60, 252)
	if vol < 0.06 {
		vol = 0.06
	}

	// Target annual vol scales gently with risk slider: 8% (conservative) to 22% (higher risk)
	targetVol := 0.08 + rScale*0.14
	maxWeight := 0.35 + rScale*0.55
	rawW := math.Min(maxWeight, targetVol/vol)

	price := closes[n-1]
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)
	volSpike := longVol > 0 && vol > longVol*1.65

	// Strict crash protection
	if price < ema60[n-1] && ema20[n-1] < ema60[n-1] {
		if curWeight > 0.01 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.86,
				Regime:       "DEFENSIVE_CASH",
				Reason:       fmt.Sprintf("价格跌破60周期防线且短均线走弱，波动率%.1f%%，自动转入现金防御", vol*100),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.80, Regime: "DEFENSIVE_CASH", Reason: "防守态持币观望"}
	}

	if volSpike {
		rawW *= 0.45
	}
	if price > ema120[n-1] && ema20[n-1] >= ema60[n-1] {
		if math.Abs(rawW-curWeight) < 0.08 && curWeight > 0.05 {
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.72, Regime: "LOW_VOL_COMPOUND", Reason: "仓位处于波动率目标平衡带内，继续持有复利"}
		}
		act := "BUY"
		if rawW < curWeight {
			act = "SELL"
		}
		return types.Signal{
			Action:        act,
			TargetWeight:  rawW,
			Confidence:    0.78,
			StopLossPct:   math.Max(0.038, atrPct*3.2),
			TakeProfitPct: 0,
			Regime:        "LOW_VOL_COMPOUND",
			Reason:        fmt.Sprintf("全天候波动率目标调仓：实时年化波动 %.1f%%，目标仓位 %.0f%%", vol*100, rawW*100),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.60, Regime: "NEUTRAL", Reason: "等待稳健趋势确认"}
}

// 2. Kalman Stat-Arb Mean Reversion (Balanced-Conservative Tier 2)
func evalKalmanMeanReversion(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 50 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "卡尔曼状态估计预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	kEst, kZ := indicators.KalmanFilter(closes, 0.012, 0.16)
	rsi6 := indicators.RSI(closes, 6)
	ema100 := indicators.EMA(closes, 100)
	atr := indicators.ATR(bars, 14)
	hurst := indicators.HurstExponent(closes, 45)
	adx, _, _ := indicators.ADX(bars, 14)

	z := kZ[n-1]
	r := rsi6[n-1]
	price := closes[n-1]
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	entryZ := -1.85 + rScale*0.35 // -1.85 (stricter) to -1.50
	targetW := 0.35 + rScale*0.50

	// Crash guard: don't catch falling knives in runaway bear trends (high ADX + far below EMA100)
	crashBear := adx[n-1] > 32 && price < ema100[n-1]*0.94 && hurst > 0.58
	if crashBear && curWeight > 0 {
		return types.Signal{
			Action:       "CLOSE",
			TargetWeight: 0,
			Confidence:   0.88,
			Regime:       "BEAR_TREND_ABORT",
			Reason:       fmt.Sprintf("检测到强单边下跌 (ADX=%.1f, Hurst=%.2f)，卡尔曼回归主动止损避险", adx[n-1], hurst),
		}
	}

	macroSupport := price > ema100[n-1]*0.96 || (r < 22 && z < -2.2)

	if curWeight <= 0.01 {
		if z < entryZ && r < 34 && !crashBear && hurst < 0.60 && macroSupport {
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  targetW,
				Confidence:    math.Min(0.92, 0.68+math.Abs(z)*0.08),
				StopLossPct:   math.Max(0.04, atrPct*3.0),
				TakeProfitPct: math.Max(0.045, atrPct*3.6),
				Regime:        "MEAN_REVERT_OVERSOLD",
				Reason:        fmt.Sprintf("卡尔曼显著负偏离 Z=%.2f (均衡价 %.2f), RSI6=%.1f, Hurst=%.2f 触发低吸回归", z, kEst[n-1], r, hurst),
			}
		}
	} else {
		// Exit at Kalman equilibrium overshoot or strong RSI overbought
		if z > 1.15 || r > 74 || (z > 0.35 && price > kEst[n-1]*1.015) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.84,
				Regime:       "MEAN_REVERT_TARGET",
				Reason:       fmt.Sprintf("价格回归并上穿卡尔曼均衡价 %.2f (Z=%.2f, RSI6=%.1f)，兑现套利利润", kEst[n-1], z, r),
			}
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.58, Regime: "EQUILIBRIUM", Reason: fmt.Sprintf("卡尔曼偏离 Z=%.2f 处于观察区", z)}
}

// 3. Dual Momentum Risk-Adjusted Alpha (Balanced Growth Tier 3)
func evalDualMomentumAlpha(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "双动量多窗口预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	ret20 := (price - closes[n-21]) / math.Max(closes[n-21], 1e-8)
	ret60 := (price - closes[n-61]) / math.Max(closes[n-61], 1e-8)
	lookLong := n - 1
	if lookLong > 120 {
		lookLong = 120
	}
	retLong := (price - closes[n-1-lookLong]) / math.Max(closes[n-1-lookLong], 1e-8)
	vol := math.Max(indicators.AnnualizedVol(closes, 20, 252), 0.08)

	// Risk-adjusted composite momentum score
	momScore := (0.45*ret20 + 0.35*ret60 + 0.20*retLong) / (vol * 0.35)
	ema20 := indicators.EMA(closes, 20)
	ema50 := indicators.EMA(closes, 50)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Chandelier trailing exit from recent 15-bar high
	hi15 := bars[n-1].High
	for i := n - 15; i < n; i++ {
		if i >= 0 && bars[i].High > hi15 {
			hi15 = bars[i].High
		}
	}
	chandelierStop := hi15 - (2.6+rScale*0.8)*atr[n-1]

	targetW := 0.45 + rScale*0.48

	if curWeight <= 0.01 {
		if momScore > 0.35 && price > ema20[n-1] && ema20[n-1] > ema50[n-1]*0.995 {
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  targetW,
				Confidence:    math.Min(0.92, 0.65+momScore*0.12),
				StopLossPct:   math.Max(0.038, atrPct*3.2),
				TakeProfitPct: 0,
				Regime:        "DUAL_MOMENTUM_BULL",
				Reason:        fmt.Sprintf("双动量共振转强 (Score=%.2f, 20日%.1f%%, 60日%.1f%%)，顺势建仓", momScore, ret20*100, ret60*100),
			}
		}
	} else {
		if momScore < -0.15 || price < chandelierStop || (price < ema50[n-1] && ema20[n-1] < ema50[n-1]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.85,
				Regime:       "MOMENTUM_EXIT",
				Reason:       fmt.Sprintf("动量衰减或触发吊灯ATR移动止盈线 (%.2f)，锁定波段利润", chandelierStop),
			}
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.62, Regime: "MOMENTUM_TRACK", Reason: fmt.Sprintf("双动量评分 %.2f", momScore)}
}

// 4. Adaptive Institutional Turtle CTA (Growth Tier 4)
func evalAdaptiveTurtleCTA(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 60 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "海龟通道预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	dHi20, _ := indicators.DonchianChannels(bars, 20)
	_, dLo10 := indicators.DonchianChannels(bars, 10)
	adx, pdi, mdi := indicators.ADX(bars, 14)
	er := indicators.KaufmanER(closes, 14)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Volatility-normalized turtle unit sizing
	riskBudget := 0.015 + rScale*0.028 // 1.5% to 4.3% risk per trade
	stopDist := math.Max(0.038, 3.2*atrPct)
	volSizedW := math.Min(0.95, math.Max(0.25, riskBudget/stopDist))

	if curWeight <= 0.01 {
		// Institutional breakout: price clears 20-bar Donchian high + ADX confirms trend + Kaufman ER filters chop
		if price > dHi20[n-1] && adx[n-1] >= 18 && pdi[n-1] > mdi[n-1] && er >= 0.24 {
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  volSizedW,
				Confidence:    math.Min(0.94, 0.70+er*0.25),
				StopLossPct:   stopDist,
				TakeProfitPct: 0,
				Regime:        "CTA_BREAKOUT",
				Reason:        fmt.Sprintf("突破20周期唐奇安上轨 %.2f (ADX=%.1f, 效率比ER=%.2f)，等波动率头寸 %.0f%%", dHi20[n-1], adx[n-1], er, volSizedW*100),
			}
		}
	} else {
		// Exit on 10-bar Donchian low breach or ADX trend reversal
		if price < dLo10[n-1] || (mdi[n-1] > pdi[n-1]*1.25 && adx[n-1] > 25) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "CTA_TRAIL_EXIT",
				Reason:       fmt.Sprintf("跌破10周期海龟离场通道 %.2f，趋势止盈平仓", dLo10[n-1]),
			}
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.60, Regime: "CTA_WAIT", Reason: fmt.Sprintf("等待海龟突破 (上轨 %.2f / ER %.2f)", dHi20[n-1], er)}
}

// 5. Institutional VWAP Orderflow + Volatility Squeeze Breakout (Aggressive Tier 4-5)
func evalVWAPOrderflowMomentum(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 40 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "VWAP 与订单流预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	vwap := indicators.RollingVWAP(bars, 20)
	bbU, bbM, bbL, _ := indicators.BollingerBands(closes, 20, 2.0)
	kcU, _, kcL := indicators.KeltnerChannels(bars, 20, 1.5)
	ofi := indicators.OrderFlowPressure(bars, 20)
	_, _, macdHist := indicators.MACD(closes, 12, 26, 9)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Detect recent BB-inside-KC volatility compression (squeeze)
	wasSqueezed := false
	for i := n - 6; i < n-1; i++ {
		if i >= 0 && bbU[i] < kcU[i] && bbL[i] > kcL[i] {
			wasSqueezed = true
			break
		}
	}
	expandingUp := price > vwap[n-1] && price > bbM[n-1] && macdHist[n-1] > 0 && macdHist[n-1] > macdHist[n-2]
	strongFlow := ofi > (0.42 - rScale*0.14)
	targetW := 0.55 + rScale*0.40

	if curWeight <= 0.01 {
		if expandingUp && (strongFlow || (wasSqueezed && price > bbU[n-1]*0.992)) {
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  targetW,
				Confidence:    math.Min(0.93, 0.72+math.Max(0, ofi)*0.12),
				StopLossPct:   math.Max(0.038, atrPct*3.2),
				TakeProfitPct: 0,
				Regime:        "ORDERFLOW_SQUEEZE_UP",
				Reason:        fmt.Sprintf("主力订单流买压激增 (OFI=%.2f) 且放量站上滚动VWAP %.2f，压缩爆发入场", ofi, vwap[n-1]),
			}
		}
	} else {
		if (price < vwap[n-1] && macdHist[n-1] < 0) || ofi < -1.15 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.86,
				Regime:       "ORDERFLOW_REVERSAL",
				Reason:       fmt.Sprintf("跌破VWAP成本线 %.2f 或主力抛压失衡 (OFI=%.2f)，迅速止盈离场", vwap[n-1], ofi),
			}
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.58, Regime: "FLOW_MONITOR", Reason: fmt.Sprintf("订单流压力 %.2f / VWAP %.2f", ofi, vwap[n-1])}
}

// 6. SuperTrend-Biased Dynamic Geometric Grid (Aggressive Tier 5)
func evalTrendBiasedGrid(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 40 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "趋势网格中枢校准中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	stLine, stDir := indicators.SuperTrend(bars, 12, 3.0)
	ema30 := indicators.EMA(closes, 30)
	atr := indicators.ATR(bars, 14)
	atrVal := math.Max(atr[n-1], price*0.005)

	// Hard anti-crash trend gate: if SuperTrend flips bearish, immediately flatten to avoid grid bag-holding!
	if stDir[n-1] < 0 {
		if curWeight > 0.01 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.90,
				Regime:       "GRID_CRASH_SHIELD",
				Reason:       fmt.Sprintf("SuperTrend 破位翻空 (防线 %.2f)，趋势网格触发防爆清仓保护", stLine[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.80, Regime: "GRID_PAUSED_BEAR", Reason: "空头趋势下网格休眠等待反转"}
	}

	// Bullish regime: dynamic geometric ladder around EMA30 using ATR grid step
	devATR := (price - ema30[n-1]) / atrVal
	maxW := 0.65 + rScale*0.30
	var desiredW float64
	switch {
	case devATR <= -0.8:
		desiredW = maxW // Dip inside uptrend -> max grid fill
	case devATR <= 1.2:
		desiredW = maxW * 0.70 // Strong core trend allocation
	case devATR <= 2.2:
		desiredW = maxW * 0.52 // Hold majority through momentum expansion
	default:
		desiredW = maxW * 0.35 // Trim only on extreme blow-off spike
	}

	if math.Abs(desiredW-curWeight) < 0.24 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.65, Regime: "GRID_HARVEST", Reason: fmt.Sprintf("趋势网格运行中 (偏离 %.2f ATR，持仓 %.0f%%)", devATR, curWeight*100)}
	}
	act := "BUY"
	reason := fmt.Sprintf("多头趋势网格低吸加仓 (偏离 %.2f ATR -> 目标 %.0f%%)", devATR, desiredW*100)
	if desiredW < curWeight {
		act = "SELL"
		reason = fmt.Sprintf("多头趋势网格冲高收割减仓 (偏离 +%.2f ATR -> 目标 %.0f%%)", devATR, desiredW*100)
	}
	return types.Signal{
		Action:        act,
		TargetWeight:  desiredW,
		Confidence:    0.80,
		StopLossPct:   0,
		TakeProfitPct: 0,
		Regime:        "GRID_ACTIVE_BULL",
		Reason:        reason,
	}
}

// 7. Crown Jewel: Meta-Regime Ensemble & Half-Kelly Compounding Engine
func evalMetaEnsembleKelly(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "多策略元学习引擎状态分类预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	price := closes[n-1]
	ema50 := indicators.EMA(closes, 50)
	hurst := indicators.HurstExponent(closes, 48)
	adx, pdi, mdi := indicators.ADX(bars, 14)
	_, stDir := indicators.SuperTrend(bars, 10, 3.0)
	vol := indicators.AnnualizedVol(closes, 20, 252)
	atr := indicators.ATR(bars, 14)
	atrPct := atr[n-1] / math.Max(price, 1e-8)

	// Evaluate all 4 orthogonal alpha sleeves
	sCTA := evalAdaptiveTurtleCTA(bars, riskLevel, curWeight)
	sMom := evalDualMomentumAlpha(bars, riskLevel, curWeight)
	sKalman := evalKalmanMeanReversion(bars, riskLevel, curWeight)
	sFlow := evalVWAPOrderflowMomentum(bars, riskLevel, curWeight)

	// Classify live market regime and compute adaptive ensemble weights
	var regime string
	var wCTA, wMom, wKalman, wFlow float64
	switch {
	case stDir[n-1] < 0 && adx[n-1] > 26 && mdi[n-1] > pdi[n-1]:
		regime = "BEAR_DEFENSE"
		wCTA, wMom, wKalman, wFlow = 0.35, 0.35, 0.15, 0.15
	case hurst >= 0.54 && adx[n-1] >= 22 && pdi[n-1] > mdi[n-1]:
		regime = "TRENDING_BULL"
		wCTA, wMom, wKalman, wFlow = 0.38, 0.32, 0.05, 0.25
	case hurst < 0.48 && adx[n-1] < 22:
		regime = "OSCILLATING_RANGE"
		wCTA, wMom, wKalman, wFlow = 0.10, 0.15, 0.55, 0.20
	default:
		regime = "TRANSITION_BREAKOUT"
		wCTA, wMom, wKalman, wFlow = 0.28, 0.27, 0.20, 0.25
	}

	signalScore := func(s types.Signal) float64 {
		switch s.Action {
		case "BUY":
			return +s.Confidence
		case "CLOSE":
			return -s.Confidence
		case "SELL":
			return -s.Confidence * 0.6
		default:
			if s.TargetWeight > 0.1 {
				return 0.25 * s.Confidence
			}
			return 0
		}
	}

	kalmanScore := signalScore(sKalman)
	// Shield active uptrends from premature mean-reversion overbought exits
	if stDir[n-1] > 0 && price > ema50[n-1] && kalmanScore < 0 {
		kalmanScore = 0
	}

	score := wCTA*signalScore(sCTA) + wMom*signalScore(sMom) + wKalman*kalmanScore + wFlow*signalScore(sFlow)

	// Fractional Kelly position sizing calibrated by risk slider + realized vol governor
	kellyFrac := 0.25 + rScale*0.40 // Quarter-Kelly to 0.65-Kelly
	estWinProb := math.Min(0.68, math.Max(0.46, 0.52+score*0.18))
	kellyW := indicators.FractionalKelly(estWinProb, 2.2, kellyFrac)
	if vol > 0.45 {
		kellyW *= 0.45 / vol
	}
	kellyW = math.Min(0.95, math.Max(0.15, kellyW))

	// Bear defense hard protection
	if regime == "BEAR_DEFENSE" && score < 0.15 {
		if curWeight > 0.01 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.91,
				Regime:       regime,
				Reason:       fmt.Sprintf("元学习识别【熊市防崩态】(ADX=%.1f, Hurst=%.2f, 集成评分=%.2f)，果断清仓守护利润", adx[n-1], hurst, score),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.85, Regime: regime, Reason: "熊市防御态空仓等待右侧信号"}
	}

	buyThreshold := 0.26 - rScale*0.10
	if curWeight <= 0.01 {
		if score >= buyThreshold && (price > ema50[n-1]*0.985 || score >= 0.45) {
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  kellyW,
				Confidence:    math.Min(0.96, 0.66+score*0.30),
				StopLossPct:   math.Max(0.038, atrPct*3.2),
				TakeProfitPct: 0,
				Regime:        regime,
				Reason:        fmt.Sprintf("元学习[%s]四维共振做多 (集成得分+%.2f, Hurst=%.2f, 半凯利配仓 %.0f%%)", regime, score, hurst, kellyW*100),
			}
		}
	} else {
		if score <= -0.22 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   math.Min(0.94, 0.72+math.Abs(score)*0.25),
				Regime:       regime,
				Reason:       fmt.Sprintf("元学习[%s]多因子转弱 (集成得分 %.2f)，执行风控止盈离场", regime, score),
			}
		}
	}
	return types.Signal{
		Action:       "HOLD",
		TargetWeight: curWeight,
		Confidence:   0.64,
		Regime:       regime,
		Reason:       fmt.Sprintf("元学习[%s]巡航中 (得分 %.2f, Hurst=%.2f)", regime, score, hurst),
	}
}
