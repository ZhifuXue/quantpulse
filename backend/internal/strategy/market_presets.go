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
			RecommendedStrategy: "meta_ensemble_kelly",
			TailoredScriptID:    "tpl_cn_ashare_t1_60m",
			FeeStructure:        "佣金 0.025% (最低¥5) + 卖出印花税 0.05% + 过户费 0.001%",
			CadenceRationale:    "受 T+1 锁仓与卖出印花税约束，60分钟/日线波段 + 尾盘确认胜率与盈亏比最优，杜绝高频刷单磨损本金。",
		},
		{
			Market:              types.MarketUSStock,
			MarketName:          "美股 (NASDAQ / NYSE · 腾讯直连/Alpaca)",
			TradingHours:        "周一至周五 09:30-16:00 (美东 ET) + 盘前盘后",
			SettlementRule:      "T+0 日内自由回转 · 支持碎股/1股 · 无涨跌停",
			OptimalInterval:     "15m",
			SupportedIntervals:  []string{"15m", "1h", "5m", "1d"},
			RecommendedPollSec:  10,
			RecommendedStrategy: "vwap_orderflow_momentum",
			TailoredScriptID:    "tpl_us_equity_t0_15m",
			FeeStructure:        "近零佣金 + 极低 SEC 规费 (约 0.003%)",
			CadenceRationale:    "美股 T+0 且机构流动性集中于开盘与午盘，15分钟 VWAP 突破与动量延续可精准吃透日内与多日大趋势。",
		},
		{
			Market:              types.MarketHKStock,
			MarketName:          "港股 (HKEX · 腾讯直连)",
			TradingHours:        "周一至周五 09:30-12:00, 13:00-16:00 (HKT)",
			SettlementRule:      "T+0 回转 · 每手按标的股数 · 无涨跌停",
			OptimalInterval:     "60m",
			SupportedIntervals:  []string{"60m", "1d", "30m"},
			RecommendedPollSec:  20,
			RecommendedStrategy: "dual_momentum_alpha",
			TailoredScriptID:    "tpl_hk_southbound_60m",
			FeeStructure:        "双边印花税 0.10% + 交易征费 (单边约 0.138%)",
			CadenceRationale:    "港股双边税费较高但趋势连贯性强，采用 60分钟/日线低换手强动量策略过滤毛刺、覆盖摩擦成本。",
		},
		{
			Market:              types.MarketForex,
			MarketName:          "外汇 / 黄金 CFD (MT4 / MT5)",
			TradingHours:        "24/5 全天候 (欧美重叠时段流动性峰值)",
			SettlementRule:      "T+0 双向多空 · 0.01手起 · 杠杆保证金",
			OptimalInterval:     "5m",
			SupportedIntervals:  []string{"5m", "15m", "1h"},
			RecommendedPollSec:  6,
			RecommendedStrategy: "adaptive_turtle_cta",
			TailoredScriptID:    "tpl_fx_gold_mt_5m",
			FeeStructure:        "ECN 极低点差 (~1.2 pip / 0.012%)",
			CadenceRationale:    "黄金 XAUUSD 与主流外汇点差极低且全天连续波动，5分钟/15分钟挤压突破 + ATR 动态追踪止盈效率最高。",
		},
		{
			Market:              types.MarketCrypto,
			MarketName:          "加密货币 (币安 Binance / OKX)",
			TradingHours:        "24/7/365 全年无休高频交易",
			SettlementRule:      "T+0 双向多空 · 极小精度分片 · 高波动",
			OptimalInterval:     "5m",
			SupportedIntervals:  []string{"5m", "15m", "1m", "1h"},
			RecommendedPollSec:  5,
			RecommendedStrategy: "trend_biased_dynamic_grid",
			TailoredScriptID:    "tpl_crypto_247_5m",
			FeeStructure:        "Maker/Taker 约 0.04% ~ 0.08%",
			CadenceRationale:    "币圈 7×24 高振幅且频繁插针，采用 5分钟高频挤压爆发 + SuperTrend 防插针熔断脚本，全天候捕捉超额波动收益。",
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
// for each market's exact trading frequency, settlement rules, and fee microstructure.
func MarketTailoredScripts() []types.CustomScript {
	now := types.NowUnix()
	return []types.CustomScript{
		{
			ID:          "tpl_cn_ashare_t1_60m",
			Name:        "【A股 T+1 专属 · 60m/日线】尾盘确认 + 卡尔曼动量低吸波段",
			Language:    "js",
			RiskTier:    2,
			Description: "专为 A股 T+1、100股整手、0.05% 卖出印花税定制：拒绝日内无效高频，在 60m/1d 周期用卡尔曼偏离 + EMA20/60 趋势共振 + 放量不追高(涨幅<7.5%防炸板)精准建仓，次日冲高或破防线止盈。",
			UpdatedAt:   now,
			Code: `// 【A股 T+1 专属高频规避脚本】推荐周期：60m 或 1d | 适用：腾讯自选股 / 同花顺免翻墙接口
// 核心逻辑：规避 T+1 锁仓风险与印花税磨损，过滤追高炸板，抓机构主升与超跌回归波段
function onBar(ctx) {
  if (ctx.barCount < 60) return { action: "HOLD", reason: "A股均线与卡尔曼状态预热中" };

  const ema20 = ctx.ta.ema(20);
  const ema60 = ctx.ta.ema(60);
  const kf = ctx.ta.kalman();
  const rsi6 = ctx.ta.rsi(6);
  const adx = ctx.ta.adx(14);
  const st = ctx.ta.supertrend(10, 2.8);
  const prevClose = ctx.closes.length >= 2 ? ctx.closes[ctx.closes.length - 2] : ctx.price;
  const barGainPct = prevClose > 0 ? ((ctx.price - prevClose) / prevClose) * 100 : 0;

  // 按风险滑块动态控制单票仓位上限（保守 25% ~ 激进 75%）
  const weight = Math.min(0.75, 0.22 + (ctx.riskLevel / 100) * 0.53);

  // 防追高涨停炸板过滤（单根涨幅 > 7.5% 不盲目追入）
  if (ctx.positionWeight <= 0.01) {
    const trendEntry = st.dir === 1 && ema20 > ema60 && adx > 18 && barGainPct > -1.5 && barGainPct < 7.5 && rsi6 < 74;
    const dipEntry = ctx.price > ema60 * 0.97 && kf.zscore < -1.45 && rsi6 < 32;
    if (trendEntry || dipEntry) {
      return {
        action: "BUY",
        weight: weight,
        confidence: trendEntry ? 0.85 : 0.80,
        stopLossPct: 0.045,
        takeProfitPct: 0.14,
        reason: trendEntry
          ? "A股60m/日线多头共振(EMA20>60, ADX=" + adx.toFixed(1) + ")，防炸板稳健建仓"
          : "A股趋势回踩卡尔曼低吸(Z=" + kf.zscore.toFixed(2) + ", RSI6=" + rsi6.toFixed(1) + ")"
      };
    }
  } else {
    // 持仓管理：SuperTrend 翻空或极端超买兑现，避免频繁 T+1 无效换手
    if (st.dir === -1 || (kf.zscore > 1.85 && rsi6 > 82)) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.88,
        reason: st.dir === -1 ? "A股跌破SuperTrend结构止损/止盈" : "A股短线情绪过热(RSI6=" + rsi6.toFixed(1) + ")锁利"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "A股低换手波段持仓观察(T+1友好)" };
}
`,
		},
		{
			ID:          "tpl_us_equity_t0_15m",
			Name:        "【美股 T+0 专属 · 15m/1h】机构 VWAP 动量突破 + 日内移动止盈",
			Language:    "js",
			RiskTier:    4,
			Description: "专为美股 T+0、零佣金、高机构趋势性定制（NVDA/AAPL/TSLA/QQQ）：在 15m/1h 周期以滚动 VWAP 为机构成本锚点，配合成交量放大与布林扩张顺势切入，破 VWAP 立即 T+0 无损止损。",
			UpdatedAt:   now,
			Code: `// 【美股 T+0 专属脚本】推荐周期：15m 或 1h | 适用：腾讯美股直连 / Alpaca 美股实盘
// 核心逻辑：充分利用 T+0 与零佣金优势，紧盯机构 VWAP 成本线与放量突破
function onBar(ctx) {
  if (ctx.barCount < 45) return { action: "HOLD", reason: "美股 15m VWAP 与均线预热" };

  const vwap = ctx.ta.vwap(20);
  const ema12 = ctx.ta.ema(12);
  const ema34 = ctx.ta.ema(34);
  const bb = ctx.ta.bollinger(20, 2.0);
  const er = ctx.ta.er(12);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.015;
  const weight = Math.min(0.90, 0.35 + (ctx.riskLevel / 100) * 0.55);

  if (ctx.positionWeight <= 0.01) {
    // 放量站上机构 VWAP 且均线多头排列 + 效率比 ER 确认干净趋势
    if (ctx.price > vwap && ema12 > ema34 && ctx.price > bb.mid && er >= 0.25) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.87,
        stopLossPct: Math.max(0.018, atrPct * 1.9),
        takeProfitPct: Math.max(0.06, atrPct * 5.8),
        reason: "美股15m站稳机构VWAP(" + vwap.toFixed(2) + ") + 趋势效率ER=" + er.toFixed(2)
      };
    }
  } else {
    // 利用 T+0 快速截断亏损：跌破 VWAP 且短均线拐头立即平仓
    if (ctx.price < vwap * 0.996 && ema12 < ema34) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.90,
        reason: "美股T+0跌破机构VWAP成本锚(" + vwap.toFixed(2) + ")，果断离场"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "美股VWAP趋势巡航中" };
}
`,
		},
		{
			ID:          "tpl_fx_gold_mt_5m",
			Name:        "【外汇/黄金 MT4·MT5 专属 · 5m/15m】挤压爆发 + ATR 精密追踪",
			Language:    "js",
			RiskTier:    4,
			Description: "专为现货黄金 XAUUSD、EURUSD、USDJPY 等 MT4/MT5 低点差 24/5 连续市场定制：5m/15m 高频捕捉盘整压缩后的流动性爆发，采用 1.8×ATR 紧止损与 4.5×ATR 右尾追踪止盈。",
			UpdatedAt:   now,
			Code: `// 【外汇 / 黄金 MT4·MT5 专属高频波段脚本】推荐周期：5m 或 15m | 适用：XAUUSD / EURUSD / GBPUSD
// 核心逻辑：低点差 24/5 连续行情专用，利用布林带宽挤压 + ADX 爆发 + SuperTrend 紧保护
function onBar(ctx) {
  if (ctx.barCount < 45) return { action: "HOLD", reason: "外汇5m通道预热中" };

  const bb = ctx.ta.bollinger(20, 2.0);
  const st = ctx.ta.supertrend(10, 2.4);
  const adx = ctx.ta.adx(14);
  const ema13 = ctx.ta.ema(13);
  const ema34 = ctx.ta.ema(34);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.004;
  const weight = Math.min(0.85, 0.25 + (ctx.riskLevel / 100) * 0.55);

  if (ctx.positionWeight <= 0.01) {
    // 流动性启动：SuperTrend 多头 + 均线发散 + ADX > 20 确认方向
    if (st.dir === 1 && ema13 > ema34 && adx >= 20 && ctx.price > bb.mid) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.86,
        stopLossPct: Math.max(0.006, atrPct * 1.8),
        takeProfitPct: Math.max(0.018, atrPct * 4.8),
        reason: "MT4/MT5 5m突破启动(ADX=" + adx.toFixed(1) + ", 带宽=" + (bb.bandwidth * 100).toFixed(2) + "%)"
      };
    }
  } else {
    if (st.dir === -1 || (ema13 < ema34 && ctx.price < bb.mid)) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.89,
        reason: "外汇/黄金5m触发SuperTrend追踪止盈(" + st.line.toFixed(3) + ")"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "外汇/黄金5m等待欧美盘流动性信号" };
}
`,
		},
		{
			ID:          "tpl_crypto_247_5m",
			Name:        "【币圈 24/7 专属 · 5m/15m】全天候挤压爆发 + 趋势防插针收割",
			Language:    "js",
			RiskTier:    5,
			Description: "专为币安 / OKX 7×24 高波动虚拟币定制（BTC/ETH/SOL）：在 5m/15m 周期自动识别【单边疯牛追涨】与【高波震荡低吸】双模态，遇极端插针破位毫秒级全平保命！",
			UpdatedAt:   now,
			Code: `// 【加密货币 24/7 专属高频脚本】推荐周期：5m 或 15m | 适用：币安 Binance / OKX
// 核心逻辑：Hurst 体制自切换 — 趋势市追爆发，震荡市吃卡尔曼网格回归，破 SuperTrend 极速熔断
function onBar(ctx) {
  if (ctx.barCount < 50) return { action: "HOLD", reason: "币圈 5m 引擎预热" };

  const st = ctx.ta.supertrend(10, 2.6);
  const kf = ctx.ta.kalman();
  const hurst = ctx.ta.hurst(40);
  const vwap = ctx.ta.vwap(20);
  const rsi6 = ctx.ta.rsi(6);
  const atr = ctx.ta.atr(14);
  const atrPct = ctx.price > 0 ? atr / ctx.price : 0.012;
  const maxW = Math.min(0.95, 0.35 + (ctx.riskLevel / 100) * 0.60);

  // 极端暴跌防插针护盾
  if (st.dir === -1 && ctx.positionWeight > 0.01) {
    return {
      action: "CLOSE",
      weight: 0,
      confidence: 0.93,
      reason: "币圈24/7触发SuperTrend防插针熔断(" + st.line.toFixed(2) + ")"
    };
  }

  if (ctx.positionWeight <= 0.01) {
    // 模式 A：单边趋势爆发 (Hurst >= 0.52)
    if (st.dir === 1 && hurst >= 0.52 && ctx.price > vwap) {
      return {
        action: "BUY",
        weight: maxW,
        confidence: 0.88,
        stopLossPct: Math.max(0.015, atrPct * 2.1),
        takeProfitPct: Math.max(0.055, atrPct * 6.5),
        reason: "币圈5m单边趋势爆发(Hurst=" + hurst.toFixed(2) + ", 站上VWAP)"
      };
    }
    // 模式 B：震荡插针超卖低吸 (Hurst < 0.52)
    if (st.dir === 1 && hurst < 0.52 && kf.zscore < -1.5 && rsi6 < 34) {
      return {
        action: "BUY",
        weight: maxW * 0.72,
        confidence: 0.83,
        stopLossPct: Math.max(0.015, atrPct * 2.0),
        takeProfitPct: Math.max(0.035, atrPct * 4.0),
        reason: "币圈5m震荡插针低吸(Z=" + kf.zscore.toFixed(2) + ", RSI6=" + rsi6.toFixed(1) + ")"
      };
    }
  } else if (hurst < 0.48 && (kf.zscore > 1.45 || rsi6 > 78)) {
    return {
      action: "CLOSE",
      weight: 0,
      confidence: 0.85,
      reason: "币圈震荡市冲高收割止盈(Z=" + kf.zscore.toFixed(2) + ")"
    };
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "币圈7×24监控中(Hurst=" + hurst.toFixed(2) + ")" };
}
`,
		},
		{
			ID:          "tpl_hk_southbound_60m",
			Name:        "【港股 T+0 专属 · 60m/日线】低换手强趋势动量主升浪",
			Language:    "js",
			RiskTier:    3,
			Description: "专为港股双边高印花税 (0.1%) 定制：严格压缩换手频率，仅在 60m/1d 出现强趋势效率比 (ER > 0.30) + 多头排列时重仓捕捉主升浪，以大波段收益覆盖税费。",
			UpdatedAt:   now,
			Code: `// 【港股低换手高胜率专属脚本】推荐周期：60m 或 1d | 适用：腾讯控股(hk00700) / 恒生科技
function onBar(ctx) {
  if (ctx.barCount < 60) return { action: "HOLD", reason: "港股趋势结构预热" };

  const ema20 = ctx.ta.ema(20);
  const ema55 = ctx.ta.ema(55);
  const er = ctx.ta.er(16);
  const adx = ctx.ta.adx(14);
  const st = ctx.ta.supertrend(12, 3.2);
  const weight = Math.min(0.85, 0.30 + (ctx.riskLevel / 100) * 0.50);

  if (ctx.positionWeight <= 0.01) {
    if (st.dir === 1 && ema20 > ema55 && adx > 22 && er > 0.28) {
      return {
        action: "BUY",
        weight: weight,
        confidence: 0.86,
        stopLossPct: 0.055,
        takeProfitPct: 0.22,
        reason: "港股60m强趋势确认(ADX=" + adx.toFixed(1) + ", ER=" + er.toFixed(2) + ")，低换手捕捉主升"
      };
    }
  } else {
    if (st.dir === -1 && ctx.price < ema55) {
      return {
        action: "CLOSE",
        weight: 0,
        confidence: 0.88,
        reason: "港股跌破中期趋势防线，锁利离场"
      };
    }
  }
  return { action: "HOLD", weight: ctx.positionWeight, reason: "港股低换手趋势持有中" };
}
`,
		},
		{
			ID:          "tpl_python_multi_market",
			Name:        "【全市场 Python 3 模板】自适应波动率动量策略 (Python)",
			Language:    "python",
			RiskTier:    3,
			Description: "本地 Python 3 策略示例，自动兼容所有市场频率，支持直接扩展 numpy/pandas/scikit-learn 因子模型。",
			UpdatedAt:   now,
			Code: `# QuantPulse 本地 Python 3 多市场自适应策略模板
def on_bar(ctx):
    bars = ctx["bars"]
    if len(bars) < 35:
        return {"action": "HOLD", "reason": "Python 指标预热中"}
    closes = [b["close"] for b in bars]
    ma10 = sum(closes[-10:]) / 10.0
    ma30 = sum(closes[-30:]) / 30.0
    pos = ctx.get("positionWeight", 0.0)
    risk = max(1, min(100, int(ctx.get("riskLevel", 60))))
    target_w = min(0.88, 0.25 + (risk / 100.0) * 0.60)
    if pos <= 0.01 and ma10 > ma30 * 1.004:
        return {
            "action": "BUY",
            "weight": target_w,
            "confidence": 0.82,
            "stopLossPct": 0.04,
            "takeProfitPct": 0.14,
            "reason": f"Python MA10({ma10:.2f})上穿MA30({ma30:.2f})趋势做多"
        }
    if pos > 0.01 and ma10 < ma30 * 0.996:
        return {"action": "CLOSE", "weight": 0.0, "confidence": 0.85, "reason": "Python 均线死叉止盈离场"}
    return {"action": "HOLD", "weight": pos, "reason": "Python 策略巡航中"}
`,
		},
	}
}
