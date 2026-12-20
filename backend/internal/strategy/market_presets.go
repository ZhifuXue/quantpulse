package strategy

import (
	"quantpulse/internal/types"
)

// MarketFrequencyProfile documents the exact microstructure and optimal trading cadence for each market.
type MarketFrequencyProfile struct {
	Market              types.MarketClass `json:"market"`
	MarketName          string            `json:"marketName"`
	TradingHours        string            `json:"tradingHours"`
	SettlementRule      string            `json:"settlementRule"`
	OptimalInterval     string            `json:"optimalInterval"`
	SupportedIntervals  []string          `json:"supportedIntervals"`
	RecommendedPollSec  int               `json:"recommendedPollSec"`
	RecommendedStrategy string            `json:"recommendedStrategy"`
	TailoredScriptID    string            `json:"tailoredScriptId"`
	FeeStructure        string            `json:"feeStructure"`
	CadenceRationale    string            `json:"cadenceRationale"`
}

func MarketFrequencyProfiles() []MarketFrequencyProfile {
	return []MarketFrequencyProfile{
		{
			Market:              types.MarketCNStock,
			MarketName:          "A股 (沪深京 · 腾讯自选股/同花顺免翻墙)",
			TradingHours:        "周一至周五 09:30-11:30, 13:00-15:00 (CST)",
			SettlementRule:      "T+1 交收 · 100股整手 · ±10%/20% 涨跌停",
			OptimalInterval:     "60m",
			SupportedIntervals:  []string{"60m", "1d", "30m"},
			RecommendedPollSec:  20,
			RecommendedStrategy: "evo_bandit_alpha_predator",
			TailoredScriptID:    "tpl_cn_ashare_t1_60m",
			FeeStructure:        "佣金 0.025% (最低¥5) + 卖出印花税 0.05% + 过户费 0.001%",
			CadenceRationale:    "受 T+1 锁仓与卖出印花税约束，60分钟/日线用巨鲸熵减吸筹 + 反扫损低吸波段 + 尾盘确认胜率与盈亏比最优，杜绝高频磨损。",
		},
		{
			Market:              types.MarketUSStock,
			MarketName:          "美股 (NASDAQ / NYSE · 腾讯直连/Alpaca)",
			TradingHours:        "周一至周五 09:30-16:00 (美东 ET) + 盘前盘后",
			SettlementRule:      "T+0 日内自由回转 · 支持碎股/1股 · 无涨跌停",
			OptimalInterval:     "15m",
			SupportedIntervals:  []string{"15m", "1h", "5m", "1d"},
			RecommendedPollSec:  10,
			RecommendedStrategy: "crowding_squeeze_frontrunner",
			TailoredScriptID:    "tpl_us_equity_t0_15m",
			FeeStructure:        "近零佣金 + 极低 SEC 规费 (约 0.003%)",
			CadenceRationale:    "美股 T+0 且机构流动性集中于开盘与午盘，15分钟用 HMA + 偏度凸性 + Pocket-Pivot 提前抢跑机构踏空盘。",
		},
		{
			Market:              types.MarketHKStock,
			MarketName:          "港股 (HKEX · 腾讯直连)",
			TradingHours:        "周一至周五 09:30-12:00, 13:00-16:00 (HKT)",
			SettlementRule:      "T+0 回转 · 每手按标的股数 · 无涨跌停",
			OptimalInterval:     "60m",
			SupportedIntervals:  []string{"60m", "1d", "30m"},
			RecommendedPollSec:  20,
			RecommendedStrategy: "phase_transition_resonator",
			TailoredScriptID:    "tpl_hk_southbound_60m",
			FeeStructure:        "双边印花税 0.10% + 交易征费 (单边约 0.138%)",
			CadenceRationale:    "港股双边税费较高但趋势连贯性强，采用 60分钟/日线 Sevcik 分形层流相变策略领先传统均线 15+ 根捕获大主升。",
		},
		{
			Market:              types.MarketForex,
			MarketName:          "外汇 / 黄金 CFD (MT4 / MT5)",
			TradingHours:        "24/5 全天候 (欧美重叠时段流动性峰值)",
			SettlementRule:      "T+0 双向多空 · 0.01手起 · 杠杆保证金",
			OptimalInterval:     "5m",
			SupportedIntervals:  []string{"5m", "15m", "1h"},
			RecommendedPollSec:  6,
			RecommendedStrategy: "asymmetric_convexity_ratchet",
			TailoredScriptID:    "tpl_fx_gold_mt_5m",
			FeeStructure:        "ECN 极低点差 (~1.2 pip / 0.012%)",
			CadenceRationale:    "黄金 XAUUSD 与主流外汇点差极低且 24/5 连续波动，5分钟/15分钟零滞后凸性偏度双向多空 + 棘轮锁盈效率极高。",
		},
		{
			Market:              types.MarketCrypto,
			MarketName:          "加密货币 (币安 Binance / OKX)",
			TradingHours:        "24/7/365 全年无休高频交易",
			SettlementRule:      "T+0 双向多空 · 极小精度分片 · 高波动",
			OptimalInterval:     "5m",
			SupportedIntervals:  []string{"5m", "15m", "1m", "1h"},
			RecommendedPollSec:  5,
			RecommendedStrategy: "adaptive_pulse_harvester",
			TailoredScriptID:    "tpl_crypto_247_5m",
			FeeStructure:        "Maker/Taker 约 0.04% ~ 0.08%",
			CadenceRationale:    "币圈 7×24 高振幅且频繁扫损插针，5分钟用双模态 HMA 脉冲 + 反扫损低吸 + 瀑布双向做空引擎全天候收割多空利润。",
		},
	}
}

func ProfileForMarket(mkt types.MarketClass) MarketFrequencyProfile {
	for _, p := range MarketFrequencyProfiles() {
		if p.Market == mkt {
			return p
		}
	}
	return MarketFrequencyProfiles()[0]
}

// MarketTailoredScripts returns dedicated production-ready JS + Python strategies custom-engineered
// with anti-institutional signal processing for each market's exact trading frequency and fee microstructure.
func MarketTailoredScripts() []types.CustomScript {
	now := types.NowUnix()
	return []types.CustomScript{
		{
			ID:          "tpl_cn_ashare_t1_60m",
			Name:        "【A股 T+1 专属 · 60m/日线】巨鲸暗盘熵减吸筹 + 反扫损波段",
			Language:    "js",
			RiskTier:    2,
			Description: "专为 A股 T+1、100股整手、0.05% 卖出印花税定制：利用香农熵 (entropy) + 巨鲸暗盘流 (whaleFlow) + 零滞后 HMA 识别机构拆单潜伏区，防追高炸板并无约束现金护盾避险。",
			UpdatedAt:   now,
			Code: `// 【A股 T+1 反机构潜伏脚本】推荐周期：60m 或 1d | 适用：腾讯自选股 / 同花顺免翻墙接口
// 核心优势：捕捉大资金 TWAP 拆单引发的熵减与隐性买压，规避 T+1 高频磨损与追高炸板
function onBar(ctx) {
  if (ctx.barCount < 60) return { action: "HOLD", reason: "A股熵减与暗盘指标预热中" };

  const hma20 = ctx.ta.hma(20);
  const hma50 = ctx.ta.hma(50);
  const entropy = ctx.ta.entropy(22);
  const whale = ctx.ta.whaleFlow(16);
  const kf = ctx.ta.kalman();
  const rsi6 = ctx.ta.rsi(6);
  const prevClose = ctx.closes.length >= 2 ? ctx.closes[ctx.closes.length - 2] : ctx.price;
  const barGainPct = prevClose > 0 ? ((ctx.price - prevClose) / prevClose) * 100 : 0;

  const weight = Math.min(0.80, 0.28 + (ctx.riskLevel / 100) * 0.52);

  if (ctx.positionWeight <= 0.01) {
    // 低熵暗盘吸筹潜伏（过滤涨幅 > 7.5% 防追高炸板）
    const whaleEntry = entropy < 0.94 && whale > 0.05 && hma20 > hma50 * 0.996 && barGainPct > -1.5 && barGainPct < 7.5;
    // 反机构扫损强平黄金坑
    const sweepDip = kf.zscore < -1.55 && rsi6 < 28 && ctx.price >= ctx.open;
    if (whaleEntry || sweepDip) {
      return {
        action: "BUY",
        weight: weight,
        confidence: whaleEntry ? 0.88 : 0.84,
        stopLossPct: 0.042,
        takeProfitPct: 0.16,
        reason: whaleEntry
          ? "A股巨鲸暗盘低熵吸筹 (熵=" + entropy.toFixed(2) + ", 暗盘流=" + whale.toFixed(2) + ")"
          : "A股反扫损黄金坑低吸 (Z=" + kf.zscore.toFixed(2) + ", RSI6=" + rsi6.toFixed(1) + ")"
      };
    }
  } else {
    // 暗盘明显派发或情绪极致过热，立即切回现金护盾（无机构持仓限制）
    if (whale < -0.16 || (ctx.price < hma50 && whale < -0.05) || (kf.zscore > 1.9 && rsi6 > 82)) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.90,
        reason: "A股暗盘派发或过热 (暗盘流=" + whale.toFixed(2) + ", RSI6=" + rsi6.toFixed(1) + ")，现金护盾锁利"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "A股低换手潜伏持有 (T+1友好)" };
}
`,
		},
		{
			ID:          "tpl_us_equity_t0_15m",
			Name:        "【美股 T+0 专属 · 15m/1h】抢跑机构踏空 + 半方差凸性突破",
			Language:    "js",
			RiskTier:    4,
			Description: "专为美股 T+0、近零佣金高趋势弹性定制（NVDA/AAPL/TSLA）：结合零滞后 HMA + 半方差偏度 (skew) + 暗盘买压抢跑机构踏空追涨盘，破锚秒级无损撤离。",
			UpdatedAt:   now,
			Code: `// 【美股 T+0 反机构抢跑脚本】推荐周期：15m 或 1h | 适用：腾讯美股直连 / Alpaca
// 核心优势：用半方差右偏凸性与暗盘流提前抢跑公募/对冲基金数日的踏空回补盘
function onBar(ctx) {
  if (ctx.barCount < 45) return { action: "HOLD", reason: "美股 15m 凸性指标预热" };

  const vwap = ctx.ta.vwap(20);
  const hma16 = ctx.ta.hma(16);
  const hma36 = ctx.ta.hma(36);
  const skew = ctx.ta.skew(20);
  const whale = ctx.ta.whaleFlow(12);
  const fDim = ctx.ta.fractalDim(26);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.015;
  const weight = Math.min(0.92, 0.38 + (ctx.riskLevel / 100) * 0.54);

  if (ctx.positionWeight <= 0.01) {
    if (ctx.price > vwap && hma16 > hma36 && skew > 1.08 && whale > 0.04 && fDim < 1.62) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.90,
        stopLossPct: Math.max(0.018, atrPct * 1.9),
        takeProfitPct: Math.max(0.07, atrPct * 6.0),
        reason: "美股15m抢跑机构踏空 (凸性偏度=" + skew.toFixed(2) + ", 分形维=" + fDim.toFixed(2) + ")"
      };
    }
  } else {
    if ((ctx.price < vwap * 0.996 && hma16 < hma36) || skew < 0.72) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.90,
        reason: "美股T+0凸性衰减破VWAP(" + vwap.toFixed(2) + ")，秒级切回现金"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "美股凸性波段巡航 (skew=" + skew.toFixed(2) + ")" };
}
`,
		},
		{
			ID:          "tpl_fx_gold_mt_5m",
			Name:        "【外汇/黄金 MT4·MT5 专属 · 5m/15m】分形层流相变双向多空",
			Language:    "js",
			RiskTier:    4,
			Description: "专为现货黄金 XAUUSD、EURUSD 等 MT4/MT5 低点差 24/5 市场定制：支持双向做多/做空 (SHORT)，利用 HMA + 分形维度 + 偏度凸性吃满双向单边瀑布。",
			UpdatedAt:   now,
			Code: `// 【外汇 / 黄金 MT4·MT5 双向多空专属脚本】推荐周期：5m 或 15m | 支持 SHORT 双向做空
// 核心优势：领先滞后均线捕捉 Sevcik 分形层流相变，涨跌双吃
function onBar(ctx) {
  if (ctx.barCount < 45) return { action: "HOLD", reason: "外汇5m分形相变预热中" };

  const hma16 = ctx.ta.hma(16);
  const ema40 = ctx.ta.ema(40);
  const fDim = ctx.ta.fractalDim(28);
  const skew = ctx.ta.skew(18);
  const st = ctx.ta.supertrend(10, 2.4);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.004;
  const weight = Math.min(0.80, 0.28 + (ctx.riskLevel / 100) * 0.50);

  if (ctx.positionWeight <= 0.01 && ctx.positionWeight >= -0.01) {
    if (st.dir === 1 && hma16 > ema40 && fDim < 1.58 && skew > 1.06) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.89,
        stopLossPct: Math.max(0.006, atrPct * 1.8),
        takeProfitPct: Math.max(0.018, atrPct * 4.8),
        reason: "MT4/MT5 层流上行相变 (分形维=" + fDim.toFixed(2) + ", 偏度=" + skew.toFixed(2) + ")"
      };
    }
    if (st.dir === -1 && hma16 < ema40 && fDim < 1.56 && skew < 0.86) {
      return {
        action: "SHORT",
        weight: weight * 0.9,
        confidence: 0.88,
        stopLossPct: Math.max(0.006, atrPct * 1.8),
        takeProfitPct: Math.max(0.018, atrPct * 4.6),
        reason: "MT4/MT5 层流下行相变做空 (分形维=" + fDim.toFixed(2) + ", 偏度=" + skew.toFixed(2) + ")"
      };
    }
  } else if (ctx.positionWeight > 0.01 && (st.dir === -1 || skew < 0.78)) {
    return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "黄金/外汇多单层流结束锁利" };
  } else if (ctx.positionWeight < -0.01 && (st.dir === 1 || skew > 1.24)) {
    return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "黄金/外汇空单回补锁利" };
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "MT4/MT5 双向层流监控中" };
}
`,
		},
		{
			ID:          "tpl_crypto_247_5m",
			Name:        "【币圈 24/7 专属 · 5m/15m】零冲击双模态脉冲 + 瀑布双向收割",
			Language:    "js",
			RiskTier:    5,
			Description: "专为币安 / OKX 7×24 高波动市场定制（BTC/ETH/SOL）：主升用 HMA 脉冲复利与微回踩低吸，恐慌暴跌自动双向做空 (SHORT) 收割瀑布利润！",
			UpdatedAt:   now,
			Code: `// 【加密货币 24/7 双向脉冲收割脚本】推荐周期：5m 或 15m | 适用：币安 / OKX
// 核心优势：大资金做不了的零冲击双模态切换 — 疯牛脉冲复利，暴跌反手做空吃瀑布
function onBar(ctx) {
  if (ctx.barCount < 50) return { action: "HOLD", reason: "币圈 5m 脉冲引擎预热" };

  const hma16 = ctx.ta.hma(16);
  const ema38 = ctx.ta.ema(38);
  const st = ctx.ta.supertrend(10, 2.5);
  const kf = ctx.ta.kalman();
  const rsi4 = ctx.ta.rsi(4);
  const fDim = ctx.ta.fractalDim(26);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.012;
  const maxW = Math.min(0.82, 0.35 + (ctx.riskLevel / 100) * 0.47);

  // 极端投降式 V 反狙击
  const vBounce = rsi4 < 14 && ctx.price > ctx.open;
  if (vBounce && ctx.positionWeight <= 0.01) {
    return {
      action: "BUY",
      weight: maxW * 0.85,
      confidence: 0.91,
      stopLossPct: Math.max(0.016, atrPct * 2.1),
      takeProfitPct: Math.max(0.045, atrPct * 5.0),
      reason: "币圈强平投降 V 反狙击 (RSI4=" + rsi4.toFixed(1) + ")"
    };
  }

  if (ctx.positionWeight <= 0.01 && ctx.positionWeight >= -0.01) {
    if (st.dir === 1 && hma16 > ema38 && (ctx.price > hma16 * 0.996 || rsi4 < 35)) {
      return {
        action: "BUY",
        weight: maxW,
        confidence: 0.89,
        stopLossPct: Math.max(0.015, atrPct * 2.2),
        takeProfitPct: Math.max(0.06, atrPct * 6.5),
        reason: "币圈5m零冲击脉冲做多 (HMA16=" + hma16.toFixed(1) + ", 分形维=" + fDim.toFixed(2) + ")"
      };
    }
    if (st.dir === -1 && hma16 < ema38 && fDim < 1.60 && ctx.price < ema38) {
      return {
        action: "SHORT",
        weight: maxW * 0.90,
        confidence: 0.88,
        stopLossPct: Math.max(0.015, atrPct * 2.2),
        takeProfitPct: Math.max(0.055, atrPct * 6.0),
        reason: "币圈5m瀑布急跌双向做空收割 (分形维=" + fDim.toFixed(2) + ", Z=" + kf.zscore.toFixed(2) + ")"
      };
    }
  } else if (ctx.positionWeight > 0.01 && st.dir === -1 && ctx.price < ema38) {
    return { action: "SHORT", weight: maxW * 0.85, confidence: 0.92, reason: "币圈破位反手做空防插针并收割跌幅" };
  } else if (ctx.positionWeight < -0.01 && (st.dir === 1 || ctx.price > hma16)) {
    return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "币圈瀑布衰竭平空锁利" };
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "币圈7×24双向脉冲监控 (RSI4=" + rsi4.toFixed(1) + ")" };
}
`,
		},
		{
			ID:          "tpl_hk_southbound_60m",
			Name:        "【港股 T+0 专属 · 60m/日线】分形层流低换手主升浪",
			Language:    "js",
			RiskTier:    3,
			Description: "专为港股双边高印花税 (0.1%) 定制：用 Sevcik 分形维度 + 暗盘资金流过滤震荡毛刺，仅在层流主升确认时出手覆盖双边税费。",
			UpdatedAt:   now,
			Code: `// 【港股低换手分形层流专属脚本】推荐周期：60m 或 1d | 适用：腾讯控股(hk00700) / 恒生科技
function onBar(ctx) {
  if (ctx.barCount < 60) return { action: "HOLD", reason: "港股层流指标预热" };

  const hma22 = ctx.ta.hma(22);
  const ema55 = ctx.ta.ema(55);
  const fDim = ctx.ta.fractalDim(30);
  const whale = ctx.ta.whaleFlow(16);
  const st = ctx.ta.supertrend(12, 3.0);
  const weight = Math.min(0.85, 0.32 + (ctx.riskLevel / 100) * 0.50);

  if (ctx.positionWeight <= 0.01) {
    if (st.dir === 1 && hma22 > ema55 && fDim < 1.56 && whale > 0.05) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.88,
        stopLossPct: 0.052,
        takeProfitPct: 0.22,
        reason: "港股60m分形层流确认 (分形维=" + fDim.toFixed(2) + ", 暗盘流=" + whale.toFixed(2) + ")"
      };
    }
  } else {
    if (st.dir === -1 && ctx.price < ema55) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.89,
        reason: "港股层流破位，低换手锁利切回现金"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "港股层流趋势持有中" };
}
`,
		},
		{
			ID:          "tpl_python_multi_market",
			Name:        "【全市场 Python 3 模板】反机构自适应动量与回撤护盾 (Python)",
			Language:    "python",
			RiskTier:    3,
			Description: "本地 Python 3 策略示例，支持零约束现金护盾与 FX/Crypto 双向做空，可直接扩展 numpy/pandas/scikit-learn 因子模型。",
			UpdatedAt:   now,
			Code: `# QuantPulse 本地 Python 3 反机构自适应策略模板
def on_bar(ctx):
    bars = ctx["bars"]
    if len(bars) < 35:
        return {"action": "HOLD", "reason": "Python 指标预热中"}
    closes = [b["close"] for b in bars]
    ma10 = sum(closes[-10:]) / 10.0
    ma30 = sum(closes[-30:]) / 30.0
    # Volume-weighted CLV stealth flow proxy
    num = sum((((b["close"] - b["low"]) - (b["high"] - b["close"])) / max(b["high"] - b["low"], 1e-9)) * max(b.get("volume", 1.0), 1.0) for b in bars[-12:])
    den = sum(max(b.get("volume", 1.0), 1.0) for b in bars[-12:])
    whale_flow = num / den if den > 0 else 0.0
    pos = ctx.get("positionWeight", 0.0)
    risk = max(1, min(100, int(ctx.get("riskLevel", 60))))
    target_w = min(0.88, 0.25 + (risk / 100.0) * 0.60)
    if pos <= 0.01 and ma10 > ma30 * 1.003 and whale_flow > 0.04:
        return {
            "action": "BUY",
            "weight": target_w,
            "confidence": 0.85,
            "stopLossPct": 0.04,
            "takeProfitPct": 0.16,
            "reason": f"Python 暗盘买压({whale_flow:.2f}) + 均线加速做多"
        }
    if pos > 0.01 and (ma10 < ma30 * 0.996 or whale_flow < -0.15):
        return {"action": "CLOSE", "weight": 0.0, "confidence": 0.88, "reason": "Python 暗盘派发切回现金护盾"}
    return {"action": "HOLD", "weight": pos, "reason": f"Python 巡航中 (暗盘流={whale_flow:.2f})"}
`,
		},
	}
}
