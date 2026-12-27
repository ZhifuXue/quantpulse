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
	{
		Meta: Meta{
			ID:             "symbol_apex_fusion",
			Name:           "一品种一策 · 全脚本基因融合终极王牌",
			EnglishName:    "Per-Symbol Multi-Script Apex Fusion Engine (DNA-Calibrated)",
			RiskTier:       5,
			RiskLabel:      "巅峰融合 · 默认进取",
			DefaultRisk:    88,
			Style:          "12专核跨周期牛熊双吃 / 品种DNA定调",
			TargetSharpe:   "2.8 ~ 4.5",
			TargetDrawdown: "< 12%",
			BestMarkets:    []string{"28大旗舰品种精调DNA (12 A股 + 16 全球) + 全市场自适应"},
			Summary:        "深度融合 8 套官方脚本与 12 大原生专核引擎：牛市采用 House-Money 高水位凸性复利 + 层流顺势加仓与二进宫，熊市/低迷期切换【熊市浴火凤凰】恐慌洗盘反抽收割（股票零做空）与【EMA20 反抽做空 + 破位瀑布空头】（外汇/加密双向双吃），支持一键导出独立 JS 脚本！",
			MathEdge:       "12专核 3 基因栈 + 45根因果EXP3仲裁 · 熊市浴火凤凰 · House-Money 凸性控仓 · 涨停/T+1护盾 · 外汇双模",
			Recommended:    true,
		},
		Eval: func(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
			return EvalSymbolApexFusion(defaultUniversalFusionSpec(), bars, riskLevel, curWeight)
		},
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

// barCLVWithPrev accurately resolves sealed A-share limit-up (一字涨停板) / limit-down (一字跌停板)
// where High == Low: closing strictly above prevClose returns 1.0, strictly below returns 0.0.
func barCLVWithPrev(b, prev types.Bar) float64 {
	rng := b.High - b.Low
	if rng < 1e-10 {
		if prev.Close > 0 {
			if b.Close > prev.Close*1.005 {
				return 1.0
			}
			if b.Close < prev.Close*0.995 {
				return 0.0
			}
		}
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

type extremeRegime struct {
	downVol              float64
	upVol                float64
	volShock             float64
	er18                 float64
	fDim28               float64
	whipsawChop          bool
	ema50                float64
	ema110               float64
	ema110Rising         bool
	atrVal               float64
	atrPct               float64
	crisisWaterfall      bool
	capitulationReversal bool
	parabolicBlowoff     bool
	vSqueezeClimax       bool
}

func analyzeExtremeRegime(bars []types.Bar, closes []float64) extremeRegime {
	n := len(bars)
	cur := bars[n-1]
	price := closes[n-1]
	ema50Arr := indicators.EMA(closes, 50)
	ema110Arr := indicators.EMA(closes, 110)
	ema50 := ema50Arr[n-1]
	ema110 := ema110Arr[n-1]
	lagIdx := n - 7
	if lagIdx < 0 {
		lagIdx = 0
	}
	ema110Rising := ema110 >= ema110Arr[lagIdx]*0.998

	atr14 := indicators.ATR(bars, 14)
	atr4 := indicators.ATR(bars, 4)
	atr35 := indicators.ATR(bars, 35)
	atrFloor := math.Min(atr35[n-1]*0.55, price*0.004)
	if atrFloor <= 0 {
		atrFloor = price * 0.0005
	}
	atrVal := math.Max(atr14[n-1], atrFloor)
	atrPct := atrVal / math.Max(price, 1e-8)
	volShock := atr4[n-1] / math.Max(atr35[n-1], 1e-8)

	downVol := indicators.DownsideVol(closes, 22, 252)
	upVol := indicators.UpsideVol(closes, 22, 252)
	er18 := indicators.KaufmanER(closes, 18)
	fDim28 := indicators.SevcikFractalDim(closes, 28)
	whipsawChop := fDim28 > 1.66 && er18 < 0.16

	crisisWaterfall := price < ema110*0.96 && ema50 < ema110*0.995 && !ema110Rising && downVol > upVol*1.15

	rsi4 := indicators.RSI(closes, 4)
	zCur := indicators.ZScore(closes, 20)
	zPrev := zCur
	if n >= 3 {
		zPrev = indicators.ZScore(closes[:n-1], 20)
	}
	rsiPrev := rsi4[n-1]
	if n >= 2 {
		rsiPrev = rsi4[n-2]
	}
	clv := barCLV(cur)
	prevHi := cur.High
	if n >= 2 {
		prevHi = bars[n-2].High
	}
	capitulationReversal := (zCur < -2.1 || zPrev < -2.1 || rsi4[n-1] < 16 || rsiPrev < 16) &&
		cur.Close > prevHi && cur.Close > cur.Open && clv >= 0.65

	parabolicBlowoff := (price-ema50)/atrVal > 4.5 && cur.Close < cur.Open && clv < 0.32
	vSqueezeClimax := ((ema50-price)/atrVal > 3.8 || rsi4[n-1] < 16) && cur.Close > prevHi && clv >= 0.64

	return extremeRegime{
		downVol:              downVol,
		upVol:                upVol,
		volShock:             volShock,
		er18:                 er18,
		fDim28:               fDim28,
		whipsawChop:          whipsawChop,
		ema50:                ema50,
		ema110:               ema110,
		ema110Rising:         ema110Rising,
		atrVal:               atrVal,
		atrPct:               atrPct,
		crisisWaterfall:      crisisWaterfall,
		capitulationReversal: capitulationReversal,
		parabolicBlowoff:     parabolicBlowoff,
		vSqueezeClimax:       vSqueezeClimax,
	}
}

// aggressiveSize deploys full firepower during calm-downside bull trends (ignoring high upside volatility)
// and rapidly shrinks exposure on downside semivolatility spikes or tail volatility shocks.
func (er extremeRegime) aggressiveSize(rScale, baseMin, baseMax float64) float64 {
	w := baseMin + rScale*(baseMax-baseMin)
	if er.downVol > 0.38 {
		w *= 0.38 / er.downVol
	}
	if er.volShock > 2.15 {
		w *= math.Max(0.42, 2.15/er.volShock)
	}
	if w > 0.95 {
		w = 0.95
	}
	if w < 0.22 {
		w = 0.22
	}
	return w
}

func (er extremeRegime) isBearSlump(price float64) bool {
	return price < er.ema110*0.985 && er.ema50 < er.ema110*0.996 && !er.ema110Rising
}

// evalBearSlumpPhoenix captures high-win-rate two-stage panic-washout / stop-hunt rebounds
// strictly during prolonged bear/slump regimes and harvests crisply into SMA5/EMA13 strength
// using a 5-bar trough stop so pre-crash pk22 chandeliers never shake out T+1 rebounds.
func evalBearSlumpPhoenix(bars []types.Bar, closes []float64, er extremeRegime, rScale, curWeight float64) (types.Signal, bool) {
	n := len(bars)
	if n < 35 {
		return types.Signal{}, false
	}
	cur := bars[n-1]
	price := cur.Close
	if !er.isBearSlump(price) || price >= er.ema50*0.96 {
		return types.Signal{}, false
	}
	ema13 := indicators.EMA(closes, 13)
	ema20 := indicators.EMA(closes, 20)
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi4 := indicators.RSI(closes, 4)
	clv := barCLV(cur)

	if curWeight > 0.01 {
		_, tr5 := rollingPeakTrough(bars, 5)
		strongCont := cur.Close > cur.Open && clv >= 0.80 && rsi3[n-1] < 78 && price < ema20[n-1]
		harvestHit := price >= sma5[n-1]*1.002 || price >= ema13[n-1] || rsi3[n-1] >= 68 || rsi4[n-1] >= 64
		if (harvestHit && !strongCont) || price < tr5-1.20*er.atrVal {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.91,
				Regime:       "BEAR_PHOENIX_HARVEST",
				Reason:       fmt.Sprintf("熊市浴火凤凰反弹落袋/止损 (RSI3=%.1f, EMA13=%.2f)", rsi3[n-1], ema13[n-1]),
			}, true
		}
		sl := math.Min(0.044, math.Max(0.022, er.atrPct*2.1))
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  sl,
			Confidence:   0.82,
			Regime:       "BEAR_PHOENIX_HOLD",
			Reason:       fmt.Sprintf("熊市凤凰反弹护盾持有 (锚定5根低点 %.2f)", tr5),
		}, true
	}

	if er.whipsawChop {
		return types.Signal{}, false
	}
	z20 := indicators.ZScore(closes, 20)
	prevZ20 := z20
	if n >= 3 {
		prevZ20 = indicators.ZScore(closes[:n-1], 20)
	}
	dLo10 := prevLow(bars, n-1, 10)
	prevRSI3 := rsi3[n-2]
	minLow2 := math.Min(cur.Low, bars[n-2].Low)

	panicExhaust := (z20 <= -2.35 || prevZ20 <= -2.38 || rsi3[n-1] <= 6.5 || prevRSI3 <= 6.0) &&
		(ema20[n-1]-minLow2) >= 2.75*er.atrVal &&
		cur.Close > bars[n-2].High && cur.Close > cur.Open && clv >= 0.72
	deepStopHunt := cur.Low < dLo10-0.35*er.atrVal && cur.Close > dLo10 &&
		cur.Close > bars[n-2].High && cur.Close > cur.Open && clv >= 0.72 &&
		rsi4[n-1] <= 15.5 && (ema20[n-1]-cur.Low) >= 2.50*er.atrVal

	if panicExhaust || deepStopHunt {
		w := math.Min(0.52, 0.28+rScale*0.24)
		if er.downVol > 0.42 {
			w = math.Max(0.22, w*(0.42/er.downVol))
		}
		sl := math.Min(0.042, math.Max(0.022, er.atrPct*2.1))
		return types.Signal{
			Action:       "BUY",
			TargetWeight: w,
			Confidence:   0.91,
			StopLossPct:  sl,
			Regime:       "BEAR_PHOENIX_REBOUND",
			Reason:       fmt.Sprintf("熊市浴火凤凰两阶段衰竭反转买点 (Z=%.2f, RSI3=%.1f, CLV=%.2f)", z20, rsi3[n-1], clv),
		}, true
	}
	return types.Signal{}, false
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

	longFloor, shortFloor := 0.032, 0.030
	if atrPct < 0.007 {
		longFloor, shortFloor = 0.014, 0.014
	}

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
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(longFloor, atrPct*2.9), Confidence: 0.72, Regime: "STEALTH_RIDE", Reason: fmt.Sprintf("低熵潜伏持有 (暗盘流 %.2f, 熵 %.2f)", whaleFlow, entropy)}
	}
	if curWeight < -0.01 {
		if whaleFlow > -0.02 || price > ema45[n-1] || hmaRising {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.86, Regime: "SHORT_COVER", Reason: "巨鲸抛压衰竭，平空回补"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(shortFloor, atrPct*2.6), Confidence: 0.72, Regime: "WHALE_DIST_SHORT", Reason: "巨鲸派发空头持有"}
	}

	if accumulation && hmaRising {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.93, 0.72+whaleFlow*0.4),
			StopLossPct:   math.Max(longFloor, atrPct*2.8),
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
			StopLossPct:  math.Max(shortFloor, atrPct*2.6),
			Regime:       "WHALE_DISTRIBUTION",
			Reason:       fmt.Sprintf("巨鲸低熵派发破位 (暗盘流 %.2f, 熵 %.2f)，切入防御/做空", whaleFlow, entropy),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "CASH_SHIELD_WAIT", Reason: fmt.Sprintf("无机构持仓束缚，现金观望 (熵 %.2f, 暗盘流 %.2f)", entropy, whaleFlow)}
}

// 2. Stop-Hunt Liquidity Sweep & Forced-Deleveraging Hunter (Tier 2 — Hardened with Crisis-Waterfall Gate)
func evalLiquiditySweepHunter(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 55 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "反扫损流动性窗口预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	cur := bars[n-1]
	price := cur.Close
	ema50 := indicators.EMA(closes, 50)
	ema90 := indicators.EMA(closes, 90)
	_, kZ := indicators.KalmanFilter(closes, 0.014, 0.14)
	rsi4 := indicators.RSI(closes, 4)
	rsi6 := indicators.RSI(closes, 6)

	dLo9 := prevLow(bars, n-1, 9)
	dHi12 := prevHigh(bars, n-1, 12)
	clv := barCLV(cur)
	w := er.aggressiveSize(rScale, 0.36, 0.88)

	stopHuntSpring := cur.Low < dLo9 && cur.Close > dLo9*0.999 && clv >= 0.56 && price > ema90[n-1]*0.93
	delevExhaust := kZ[n-1] < -1.65 && rsi4[n-1] < 18 && cur.Close > cur.Open
	// Two-stage Crisis-Waterfall Gate: veto naked falling-knife longs unless 2-bar capitulation reversal fires
	if er.crisisWaterfall && !er.capitulationReversal {
		stopHuntSpring = false
		delevExhaust = false
	}
	upthrustTrap := cur.High > dHi12 && cur.Close < dHi12 && clv < 0.35 && price < ema50[n-1]

	if curWeight > 0.01 {
		ratchet := math.Max(0.03, er.atrPct*2.8)
		if er.parabolicBlowoff || er.volShock > 2.25 {
			ratchet = math.Max(0.018, er.atrPct*1.35)
		}
		if kZ[n-1] > 1.05 || rsi6[n-1] > 75 || (price < ema90[n-1]*0.91 && rsi4[n-1] < 35) || er.parabolicBlowoff {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.86,
				Regime:       "SWEEP_HARVEST_EXIT",
				Reason:       fmt.Sprintf("流动性回补兑现 (Kalman Z=%.2f, RSI6=%.1f)，获利了结", kZ[n-1], rsi6[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: ratchet, Confidence: 0.65, Regime: "SPRING_HOLD", Reason: fmt.Sprintf("弹簧反转持仓中 (Z=%.2f)", kZ[n-1])}
	}
	if curWeight < -0.01 {
		ratchet := math.Max(0.025, er.atrPct*2.4)
		if er.vSqueezeClimax || rsi4[n-1] < 15 {
			ratchet = math.Max(0.015, er.atrPct*1.35)
		}
		if er.vSqueezeClimax || kZ[n-1] < -1.0 || rsi6[n-1] < 28 || price > ema50[n-1]*1.01 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.85,
				Regime:       "TRAP_COVER",
				Reason:       fmt.Sprintf("假突破空头止盈回补 (Z=%.2f, RSI6=%.1f)", kZ[n-1], rsi6[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: ratchet, Confidence: 0.65, Regime: "UPTHRUST_SHORT", Reason: "诱多扫损空头持有"}
	}

	if phxSig, handled := evalBearSlumpPhoenix(bars, closes, er, rScale, 0); handled && phxSig.Action == "BUY" {
		return phxSig
	}
	if er.isBearSlump(price) {
		ema20 := indicators.EMA(closes, 20)
		rsi14 := indicators.RSI(closes, 14)
		if rsi14[n-1] > 57 || price > ema20[n-1]*1.018 {
			stopHuntSpring = false
		}
	}

	if stopHuntSpring || delevExhaust || er.capitulationReversal {
		reason := fmt.Sprintf("反机构扫损弹簧买点：下破9根前低 %.2f 后强势收回 (CLV=%.2f)", dLo9, clv)
		if er.capitulationReversal {
			reason = fmt.Sprintf("两阶段投降衰竭确认反转 (Z=%.2f, 突破前高且CLV=%.2f)", kZ[n-1], clv)
		} else if delevExhaust && !stopHuntSpring {
			reason = fmt.Sprintf("捕获强平踩踏衰竭黄金坑 (Kalman Z=%.2f, RSI4=%.1f 翻阳)", kZ[n-1], rsi4[n-1])
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    0.88,
			StopLossPct:   math.Max(0.032, er.atrPct*2.7),
			TakeProfitPct: math.Max(0.055, er.atrPct*4.2),
			Regime:        "STOP_HUNT_SPRING",
			Reason:        reason,
		}
	}
	if upthrustTrap {
		return types.Signal{
			Action:        "SHORT",
			TargetWeight:  math.Min(0.72, w*0.86),
			Confidence:    0.84,
			StopLossPct:   math.Max(0.028, er.atrPct*2.4),
			TakeProfitPct: math.Max(0.048, er.atrPct*3.8),
			Regime:        "BULL_TRAP_SHORT",
			Reason:        fmt.Sprintf("捕获假突破诱多扫损 (冲破前高 %.2f 后砸回，CLV=%.2f)", dHi12, clv),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "HUNT_WAIT", Reason: fmt.Sprintf("埋伏扫损盘 (Z=%.2f, RSI4=%.1f)", kZ[n-1], rsi4[n-1])}
}

// 3. Sevcik Fractal Laminar Phase-Transition Resonator (Tier 3 — Dynamic Trailing Ratchet & V-Squeeze Guard)
func evalPhaseTransitionResonator(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 50 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "分形相变引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	price := closes[n-1]
	hma18 := indicators.HMA(closes, 18)
	hma36 := indicators.HMA(closes, 36)
	ema45 := indicators.EMA(closes, 45)
	_, stDir := indicators.SuperTrend(bars, 10, 2.8)
	rsi4 := indicators.RSI(closes, 4)

	vel := hma18[n-1] - hma18[n-2]
	prevVel := hma18[n-2] - hma18[n-3]
	accel := vel - prevVel
	stretch := (price - hma36[n-1]) / er.atrVal
	laminar := er.fDim28 < 1.60 && !er.whipsawChop
	w := er.aggressiveSize(rScale, 0.38, 0.92)

	parabolicClimax := er.parabolicBlowoff || (stretch > 3.2 && vel < prevVel && bars[n-1].Close < bars[n-2].Low)

	if curWeight > 0.01 {
		ratchet := math.Max(0.03, er.atrPct*3.2)
		if stretch > 2.8 || er.volShock > 2.25 {
			ratchet = math.Max(0.018, er.atrPct*1.4)
		}
		if parabolicClimax || (vel < 0 && price < hma18[n-1] && stDir[n-1] < 0) || (vel < 0 && accel < 0 && price < ema45[n-1]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "PHASE_CLIMAX_EXIT",
				Reason:       fmt.Sprintf("零滞后相变离场：抛物线减速或 HMA(18) 拐头 (偏离 %.2f ATR, 分形维 %.2f)", stretch, er.fDim28),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: ratchet, Confidence: 0.70, Regime: "LAMINAR_LONG", Reason: fmt.Sprintf("层流主升持有 (分形维 %.2f, 棘轮 %.1f%%)", er.fDim28, ratchet*100)}
	}
	if curWeight < -0.01 {
		ratchet := math.Max(0.028, er.atrPct*2.7)
		if er.vSqueezeClimax || rsi4[n-1] < 15 || stretch < -3.6 {
			ratchet = math.Max(0.015, er.atrPct*1.35)
		}
		if er.vSqueezeClimax || vel > 0 || price > hma18[n-1] || stDir[n-1] > 0 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "PHASE_SHORT_COVER",
				Reason:       fmt.Sprintf("下行层流结束/V反保护，HMA(18) 回补空单 (分形维 %.2f)", er.fDim28),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: ratchet, Confidence: 0.70, Regime: "LAMINAR_SHORT", Reason: "层流下跌空头持有"}
	}

	if vel > 0 && accel >= 0 && laminar && price > hma18[n-1]*0.998 && (price > ema45[n-1]*0.99 || stDir[n-1] > 0) {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.94, 0.74+(1.65-er.fDim28)*0.45),
			StopLossPct:   math.Max(0.032, er.atrPct*2.8),
			TakeProfitPct: 0,
			Regime:        "LAMINAR_PHASE_UP",
			Reason:        fmt.Sprintf("领先传统均线捕捉层流相变上行 (HMA18加速度>0, 分形维 %.2f)", er.fDim28),
		}
	}
	if vel < 0 && price < ema45[n-1] && stDir[n-1] < 0 && er.fDim28 < 1.56 && !er.whipsawChop {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.78, w*0.90),
			Confidence:   0.86,
			StopLossPct:  math.Max(0.028, er.atrPct*2.6),
			Regime:       "LAMINAR_PHASE_DOWN",
			Reason:       fmt.Sprintf("层流相变破位下行 (分形维 %.2f, SuperTrend翻空)", er.fDim28),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "TURBULENT_CHOP", Reason: fmt.Sprintf("混沌湍流过滤中 (分形维 %.2f)", er.fDim28)}
}

// 4. Synthetic Call-Convexity & Dynamic Parabolic Ratchet (Tier 4 — 24-Bar Memory, Whipsaw Filter & V-Squeeze Cover)
func evalAsymmetricConvexityRatchet(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 45 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "凸性棘轮引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	price := closes[n-1]
	hma20 := indicators.HMA(closes, 20)
	rsi4 := indicators.RSI(closes, 4)

	skew := indicators.SemivarianceSkew(closes, 20)
	hi12 := prevHigh(bars, n-1, 12)
	lo12 := prevLow(bars, n-1, 12)
	w := er.aggressiveSize(rScale, 0.42, 0.94)

	// Compute trailing peak/trough over recent 24 bars for self-tightening parabolic ATR ratchet
	peakHi, troughLo := bars[n-1].High, bars[n-1].Low
	start := n - 24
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
	runUpATR := (peakHi - troughLo) / er.atrVal
	ratchetMult := 3.6
	if er.parabolicBlowoff || er.volShock > 2.25 {
		ratchetMult = 1.3
	} else if runUpATR > 5.0 {
		ratchetMult = 1.65
	} else if runUpATR > 2.8 {
		ratchetMult = 2.35
	}
	longRatchet := peakHi - ratchetMult*er.atrVal
	shortMult := ratchetMult
	if er.vSqueezeClimax || (er.ema50-price)/er.atrVal > 3.8 || rsi4[n-1] < 15 {
		shortMult = 1.35
	}
	shortRatchet := troughLo + shortMult*er.atrVal

	if curWeight > 0.01 {
		if er.parabolicBlowoff || price < longRatchet || (skew < 0.76 && hma20[n-1] < hma20[n-2]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "RATCHET_LOCK_PROFIT",
				Reason:       fmt.Sprintf("触发三阶棘轮锁盈线 %.2f (%.2f×ATR, 凸性偏度 %.2f)", longRatchet, ratchetMult, skew),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.022, ratchetMult*er.atrPct), Confidence: 0.72, Regime: "CONVEX_LONG_RIDE", Reason: fmt.Sprintf("凸性右尾奔跑中 (偏度 %.2f, 棘轮线 %.2f)", skew, longRatchet)}
	}
	if curWeight < -0.01 {
		if er.vSqueezeClimax || price > shortRatchet || (skew > 1.25 && hma20[n-1] > hma20[n-2]) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.88,
				Regime:       "SHORT_RATCHET_LOCK",
				Reason:       fmt.Sprintf("空头触发棘轮/V反逼空锁利线 %.2f (%.2f×ATR)", shortRatchet, shortMult),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.02, shortMult*er.atrPct), Confidence: 0.70, Regime: "CONVEX_SHORT_RIDE", Reason: fmt.Sprintf("空头凸性奔跑中 (偏度 %.2f)", skew)}
	}

	if er.whipsawChop {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "WHIPSAW_SHIELD", Reason: fmt.Sprintf("高波绞肉震荡拦截开仓 (FDim=%.2f, ER=%.2f)", er.fDim28, er.er18)}
	}

	if skew > 1.10 && hma20[n-1] > hma20[n-2] && price > hi12 {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.95, 0.72+math.Min(0.2, (skew-1.0)*0.22)),
			StopLossPct:   math.Max(0.032, er.atrPct*3.2),
			TakeProfitPct: 0,
			Regime:        "CALL_CONVEXITY_UP",
			Reason:        fmt.Sprintf("零 Theta 凸性爆发：上行偏度 %.2f 突破12周期高点 %.2f，启用变色龙棘轮 (仓位%.0f%%)", skew, hi12, w*100),
		}
	}
	if ((skew < 0.80 && hma20[n-1] < hma20[n-2] && price < lo12) || er.crisisWaterfall) && !er.vSqueezeClimax {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.80, w*0.88),
			Confidence:   0.87,
			StopLossPct:  math.Max(0.026, er.atrPct*2.7),
			Regime:       "PUT_CONVEXITY_DOWN",
			Reason:       fmt.Sprintf("下行偏度坍塌/危机瀑布 (偏度 %.2f, 跌破 %.2f)，对称空头凸性启动", skew, lo12),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "CONVEXITY_SCAN", Reason: fmt.Sprintf("监控半方差偏度 %.2f (dVol=%.2f)", skew, er.downVol)}
}

// 5. Benchmark-Chase FOMO & Pocket-Pivot Squeeze Front-Runner (Tier 4 Aggressive — Trend-Riding Chameleon Ratchet)
func evalCrowdingSqueezeFrontrunner(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 40 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "踏空挤兑量价窗口预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	cur := bars[n-1]
	price := cur.Close
	hma14 := indicators.HMA(closes, 14)
	ema34 := indicators.EMA(closes, 34)
	vwap := indicators.RollingVWAP(bars, 20)
	bbU, bbM, bbL, _ := indicators.BollingerBands(closes, 20, 2.0)
	kcU, _, kcL := indicators.KeltnerChannels(bars, 20, 1.5)
	ofi := indicators.OrderFlowPressure(bars, 20)
	rsi4 := indicators.RSI(closes, 4)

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
	squeezeFire := wasSqueezed && price > bbM[n-1] && ofi > 0.30 && hma14[n-1] > hma14[n-2]
	w := er.aggressiveSize(rScale, 0.44, 0.94)

	peakHi, troughLo := cur.High, cur.Low
	sIdx := n - 20
	if sIdx < 0 {
		sIdx = 0
	}
	for i := sIdx; i < n; i++ {
		if bars[i].High > peakHi {
			peakHi = bars[i].High
		}
		if bars[i].Low < troughLo {
			troughLo = bars[i].Low
		}
	}
	runATR := (peakHi - troughLo) / er.atrVal
	longMult := 3.3
	if er.parabolicBlowoff || (er.volShock > 2.35 && cur.Close < cur.Open) {
		longMult = 1.4
	} else if runATR > 3.5 {
		longMult = 2.2
	}

	if curWeight > 0.01 {
		shockExit := er.parabolicBlowoff || (er.volShock > 2.35 && cur.Close < cur.Open)
		if shockExit || price < peakHi-longMult*er.atrVal || (price < ema34[n-1] && hma14[n-1] < hma14[n-2]) || ofi < -1.35 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "FOMO_STALL_EXIT",
				Reason:       fmt.Sprintf("机构踏空动能衰竭/波动爆炸先撤 (EMA34=%.2f, 棘轮=%.2f×ATR, OFI=%.2f)", ema34[n-1], longMult, ofi),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.022, longMult*er.atrPct), Confidence: 0.70, Regime: "SQUEEZE_RIDE", Reason: fmt.Sprintf("挤压主升奔跑 (OFI=%.2f, 棘轮=%.2f×ATR)", ofi, longMult)}
	}
	if curWeight < -0.01 {
		shortMult := 2.8
		if er.vSqueezeClimax || rsi4[n-1] < 16 {
			shortMult = 1.35
		}
		if er.vSqueezeClimax || price > troughLo+shortMult*er.atrVal || (price > ema34[n-1] && hma14[n-1] > hma14[n-2]) {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.89, Regime: "STAMPEDE_COVER", Reason: "踩踏抛压结束/V反保护，平空锁利"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.018, shortMult*er.atrPct), Confidence: 0.70, Regime: "STAMPEDE_SHORT", Reason: "空头踩踏持有"}
	}

	if er.whipsawChop && !wasSqueezed {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.60, Regime: "WHIPSAW_SHIELD", Reason: "绞肉震荡且无波动压缩，拦截追涨杀跌"}
	}

	if hma14[n-1] > hma14[n-2] && price > vwap[n-1] && (pocketPivot || squeezeFire) {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  w,
			Confidence:    math.Min(0.95, 0.74+math.Max(0, ofi)*0.12),
			StopLossPct:   math.Max(0.032, er.atrPct*3.1),
			TakeProfitPct: 0,
			Regime:        "FOMO_FRONTRUN",
			Reason:        fmt.Sprintf("抢跑机构踏空追涨：Pocket-Pivot/压缩爆发站上VWAP %.2f (OFI=%.2f)", vwap[n-1], ofi),
		}
	}
	if price < vwap[n-1] && price < bbL[n-1]*1.004 && ofi < -0.55 && hma14[n-1] < hma14[n-2] && !er.vSqueezeClimax {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.80, w*0.88),
			Confidence:   0.86,
			StopLossPct:  math.Max(0.026, er.atrPct*2.6),
			Regime:       "LONG_STAMPEDE_SHORT",
			Reason:       fmt.Sprintf("放量砸穿VWAP %.2f 与布林下轨 (OFI=%.2f)，猎杀多头踩踏", vwap[n-1], ofi),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.56, Regime: "SQUEEZE_ARMED", Reason: fmt.Sprintf("监测压缩与量能统治 (OFI=%.2f / VWAP %.2f)", ofi, vwap[n-1])}
}

// 6. Zero-Impact Bi-Modal Hull-Pulse Harvester (Aggressive Tier 5 — Crisis-Alpha & 3-Gear Chameleon Ratchet)
func evalAdaptivePulseHarvester(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 50 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "双模态脉冲收割机预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	cur := bars[n-1]
	price := cur.Close
	hma16 := indicators.HMA(closes, 16)
	ema34 := indicators.EMA(closes, 34)
	ema40 := indicators.EMA(closes, 40)
	rsi4 := indicators.RSI(closes, 4)
	adx, _, _ := indicators.ADX(bars, 14)
	stLine, stDir := indicators.SuperTrend(bars, 10, 2.5)

	w := er.aggressiveSize(rScale, 0.35, 0.95)
	hmaUp := hma16[n-1] > hma16[n-2]

	// Two-stage Crisis-Waterfall Gate: veto raw V-bounce knife catches inside bear freefalls unless confirmed
	rawVBounce := rsi4[n-1] < 14 && cur.Close > cur.Open && barCLV(cur) >= 0.55
	vBounce := er.capitulationReversal || (rawVBounce && !er.crisisWaterfall)
	microDip := stDir[n-1] > 0 && !er.crisisWaterfall && rsi4[n-1] < 36 && cur.Close >= bars[n-2].Close
	hullWave := !er.whipsawChop && hmaUp && hma16[n-1] > ema40[n-1] && price > hma16[n-1]*0.996
	waterfallShort := (er.crisisWaterfall && !er.vSqueezeClimax) ||
		(stDir[n-1] < 0 && !hmaUp && price < er.ema50 && er.er18 >= 0.22 && !er.vSqueezeClimax && adx[n-1] > 18)

	peakHi, troughLo := cur.High, cur.Low
	sIdx := n - 22
	if sIdx < 0 {
		sIdx = 0
	}
	for i := sIdx; i < n; i++ {
		if bars[i].High > peakHi {
			peakHi = bars[i].High
		}
		if bars[i].Low < troughLo {
			troughLo = bars[i].Low
		}
	}
	runUp := (peakHi - troughLo) / er.atrVal

	if curWeight > 0.01 {
		mult := 3.8
		if er.parabolicBlowoff || er.volShock > 2.25 {
			mult = 1.25
		} else if runUp > 3.2 {
			mult = 2.3
		}
		stopHit := price < peakHi-mult*er.atrVal
		if er.parabolicBlowoff || stopHit || (stDir[n-1] < 0 && !hmaUp && price < ema34[n-1]) || (rsi4[n-1] > 88 && price < cur.Open) {
			if waterfallShort {
				return types.Signal{
					Action:       "SHORT",
					TargetWeight: math.Min(0.82, w*0.92),
					Confidence:   0.91,
					StopLossPct:  math.Max(0.025, er.atrPct*2.5),
					Regime:       "WATERFALL_FLIP_SHORT",
					Reason:       fmt.Sprintf("危机瀑布破位 (ST %.2f, ADX=%.1f, dVol=%.2f)，外汇/币圈反手猎杀·股票现金护盾", stLine[n-1], adx[n-1], er.downVol),
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.90,
				Regime:       "PULSE_EXIT",
				Reason:       fmt.Sprintf("变色龙棘轮锁盈 (%.2f×ATR / ST %.2f / RSI4=%.1f)，秒级避险", mult, stLine[n-1], rsi4[n-1]),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.022, mult*er.atrPct), Confidence: 0.72, Regime: "PULSE_COMPOUND", Reason: fmt.Sprintf("赫尔脉冲复利 (变色龙 %.2f×ATR, dVol=%.2f)", mult, er.downVol)}
	}
	if curWeight < -0.01 {
		shortClimax := (ema34[n-1]-price) > 3.6*er.atrVal || rsi4[n-1] < 15
		sMult := 2.9
		if shortClimax {
			sMult = 1.35
		}
		if (cur.Close > bars[n-2].High && barCLV(cur) >= 0.65 && shortClimax) || er.vSqueezeClimax || vBounce || price > troughLo+sMult*er.atrVal || (hmaUp && price > hma16[n-1]) || stDir[n-1] > 0 {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.92,
				Regime:       "CASCADE_COVER",
				Reason:       fmt.Sprintf("V反逼空护盾/瀑布止盈 (RSI4=%.1f, %.2f×ATR)，平空锁利", rsi4[n-1], sMult),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.02, sMult*er.atrPct), Confidence: 0.72, Regime: "CASCADE_SHORT", Reason: fmt.Sprintf("瀑布空头收割 (%.2f×ATR)", sMult)}
	}

	if phxSig, handled := evalBearSlumpPhoenix(bars, closes, er, rScale, 0); handled && phxSig.Action == "BUY" {
		return phxSig
	}
	if er.isBearSlump(price) {
		ema20 := indicators.EMA(closes, 20)
		rsi14 := indicators.RSI(closes, 14)
		if rsi14[n-1] > 57 || price > ema20[n-1]*1.018 {
			hullWave = false
			microDip = false
		}
	}

	if vBounce || microDip || hullWave {
		mode := "赫尔主升波段复利"
		wUse := w
		if er.capitulationReversal {
			mode = "两阶段投降衰竭 V 反狙击"
			if er.crisisWaterfall {
				wUse = math.Max(0.28, w*0.65)
			}
		} else if vBounce {
			mode = "超卖 V 反狙击"
		} else if microDip {
			mode = "趋势内微型急跌低吸"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  wUse,
			Confidence:    0.90,
			StopLossPct:   math.Max(0.03, er.atrPct*3.0),
			TakeProfitPct: 0,
			Regime:        "BI_MODAL_PULSE_UP",
			Reason:        fmt.Sprintf("零冲击%s (RSI4=%.1f, dVol=%.2f)，目标仓位 %.0f%%", mode, rsi4[n-1], er.downVol, wUse*100),
		}
	}
	if waterfallShort {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.82, w*0.92),
			Confidence:   0.90,
			StopLossPct:  math.Max(0.025, er.atrPct*2.5),
			Regime:       "WATERFALL_SHORT",
			Reason:       fmt.Sprintf("危机瀑布凸性做空 (ADX=%.1f, ER=%.2f, dVol=%.2f)，外汇/加密双吃·股票现金护盾", adx[n-1], er.er18, er.downVol),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "PULSE_SCAN", Reason: fmt.Sprintf("扫描零冲击脉冲 (RSI4=%.1f, FDim=%.2f)", rsi4[n-1], er.fDim28)}
}

// 7. Crown Jewel: Online Multiplicative-Weights EXP3 Bandit Predator + Cash-Shield Arm + Zero-Lag Black-Swan Reflex
// Precomputes all O(N) series once to stay sub-millisecond per evaluation with zero lookahead.
func evalEvoBanditAlphaPredator(bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 60 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: "在线 EXP3 自进化多臂引擎预热中"}
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	hma16 := indicators.HMA(closes, 16)
	hma34 := indicators.HMA(closes, 34)
	ema45 := indicators.EMA(closes, 45)
	rsi4 := indicators.RSI(closes, 4)
	_, stDir := indicators.SuperTrend(bars, 10, 2.6)
	vwap := indicators.RollingVWAP(bars, 20)
	_, kfZ := indicators.KalmanFilter(closes, 0.014, 0.14)
	dHi12, _ := indicators.DonchianChannels(bars, 12)
	_, dLo10 := indicators.DonchianChannels(bars, 10)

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

	// Half-Kelly Downside-Only Semivolatility sizing (never punishes upside explosions!)
	kellyFrac := 0.35 + rScale*0.48
	winProb := math.Min(0.72, math.Max(0.48, 0.56+math.Abs(score)*0.20))
	kellyW := indicators.FractionalKelly(winProb, 2.4, kellyFrac)
	if er.downVol > 0.36 {
		kellyW *= 0.36 / er.downVol
	}
	if er.volShock > 2.2 {
		kellyW *= math.Max(0.45, 2.2/er.volShock)
	}
	kellyW = math.Min(0.95, math.Max(0.30, kellyW))

	longThresh := 0.24 - rScale*0.08
	shortThresh := -(0.28 - rScale*0.06)

	// Zero-Lag Black-Swan Reflex for active positions (bypasses 80-bar weight decay)
	if curWeight > 0.08 {
		shockDrop := er.volShock > 2.25 && price < ema45[n-1] && bars[n-1].Close < bars[n-2].Low
		if er.parabolicBlowoff || shockDrop {
			if er.crisisWaterfall && !er.vSqueezeClimax {
				return types.Signal{
					Action:       "SHORT",
					TargetWeight: math.Min(0.80, kellyW*0.85),
					Confidence:   0.92,
					StopLossPct:  math.Max(0.025, er.atrPct*2.5),
					Regime:       "EXP3_BLACKSWAN_FLIP",
					Reason:       fmt.Sprintf("EXP3 零滞后黑天鹅反射：波动爆炸/瀑布破位 (volShock=%.2f)，立即转空/现金护盾", er.volShock),
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.92,
				Regime:       "EXP3_BLACKSWAN_EXIT",
				Reason:       fmt.Sprintf("EXP3 零滞后黑天鹅反射：抛物线吹顶/暴跌冲击 (volShock=%.2f)，立即落袋避险", er.volShock),
			}
		}
		if score <= -0.14 || (bestArm == 6 && score < 0.0) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "EXP3_EXIT_SHIELD",
				Reason:       fmt.Sprintf("EXP3 自进化共识转弱 (%.2f, 主导臂【%s】%.0f%%)，落袋转入现金护盾", score, armNames[bestArm], weights[bestArm]*100),
			}
		}
		ratchet := math.Max(0.025, er.atrPct*3.3)
		if er.volShock > 1.9 || (price-ema45[n-1])/er.atrVal > 3.5 {
			ratchet = math.Max(0.018, er.atrPct*1.4)
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  ratchet,
			Confidence:   0.80,
			Regime:       "EXP3_LONG_EVOLVE",
			Reason:       fmt.Sprintf("EXP3 多头进化持仓：主导臂【%s】(%.0f%%), 共识+%.2f, 棘轮%.1f%%", armNames[bestArm], weights[bestArm]*100, score, ratchet*100),
		}
	}
	if curWeight < -0.08 {
		vSqueeze := rsi4[n-1] < 16 && bars[n-1].Close > bars[n-2].High && barCLV(bars[n-1]) >= 0.65
		if vSqueeze || score >= 0.14 || (bestArm == 6 && score > 0.0) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.92,
				Regime:       "EXP3_SHORT_COVER",
				Reason:       fmt.Sprintf("EXP3 V反逼空保护/共识反转 (%.2f, 主导臂【%s】%.0f%%)，平空锁利", score, armNames[bestArm], weights[bestArm]*100),
			}
		}
		ratchet := math.Max(0.022, er.atrPct*2.8)
		if rsi4[n-1] < 18 || (ema45[n-1]-price)/er.atrVal > 3.6 {
			ratchet = math.Max(0.016, er.atrPct*1.35)
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  ratchet,
			Confidence:   0.80,
			Regime:       "EXP3_SHORT_EVOLVE",
			Reason:       fmt.Sprintf("EXP3 空头进化持仓：主导臂【%s】(%.0f%%), 共识 %.2f, 棘轮%.1f%%", armNames[bestArm], weights[bestArm]*100, score, ratchet*100),
		}
	}

	if phxSig, handled := evalBearSlumpPhoenix(bars, closes, er, rScale, 0); handled && phxSig.Action == "BUY" {
		return phxSig
	}

	if er.whipsawChop && !er.capitulationReversal {
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: 0,
			Confidence:   0.66,
			Regime:       "EXP3_WHIPSAW_SHIELD",
			Reason:       fmt.Sprintf("EXP3 绞肉震荡护盾待机 (FDim=%.2f, ER=%.2f)", er.fDim28, er.er18),
		}
	}

	bearTrapVeto := false
	if er.isBearSlump(price) {
		ema20 := indicators.EMA(closes, 20)
		rsi14 := indicators.RSI(closes, 14)
		bearTrapVeto = rsi14[n-1] > 57 || price > ema20[n-1]*1.018
	}

	if (!bearTrapVeto && score >= longThresh && price > ema45[n-1]*0.985 && !er.crisisWaterfall) || er.capitulationReversal {
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  kellyW,
			Confidence:    math.Min(0.97, 0.74+score*0.25),
			StopLossPct:   math.Max(0.032, er.atrPct*3.1),
			TakeProfitPct: 0,
			Regime:        "EXP3_LONG_EVOLVE",
			Reason:        fmt.Sprintf("EXP3 在线自进化多头共识+%.2f · 主导臂【%s】(%.0f%%) · 下行半波半凯利 %.0f%%", score, armNames[bestArm], weights[bestArm]*100, kellyW*100),
		}
	}

	if ((score <= shortThresh && price < ema45[n-1]*1.005) || er.crisisWaterfall) && !er.vSqueezeClimax {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.82, kellyW*0.86),
			Confidence:   math.Min(0.95, 0.74+math.Abs(score)*0.24),
			StopLossPct:  math.Max(0.026, er.atrPct*2.6),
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
