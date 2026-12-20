package strategy

import (
	"fmt"
	"math"
	"strings"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

// SymbolArchetype groups trading instruments by empirical microstructure & fee DNA.
type SymbolArchetype string

const (
	ArchetypeCNBluechipT1   SymbolArchetype = "CN_BLUECHIP_T1"
	ArchetypeCNGrowthT1     SymbolArchetype = "CN_GROWTH_T1"
	ArchetypeUSHyperConvex  SymbolArchetype = "US_HYPER_CONVEX"
	ArchetypeUSCompounder   SymbolArchetype = "US_COMPOUNDER"
	ArchetypeHKSouthbound   SymbolArchetype = "HK_SOUTHBOUND"
	ArchetypeGoldMacroSweep SymbolArchetype = "GOLD_MACRO_SWEEP"
	ArchetypeFXCarryRange   SymbolArchetype = "FX_CARRY_RANGE"
	ArchetypeCryptoMajor247 SymbolArchetype = "CRYPTO_MAJOR_247"
	ArchetypeCryptoBeta247  SymbolArchetype = "CRYPTO_BETA_247"
)

// Fusion mode identifiers specializing which script gene family drives entry/exit cadence per symbol.
const (
	ModeConvexWhaleRatchet     = "CONVEX_WHALE_RATCHET"
	ModeSqueezePulsePredator   = "SQUEEZE_PULSE_PREDATOR"
	ModeWhaleEntropyCompounder = "WHALE_ENTROPY_COMPOUNDER"
	ModeStampShieldSpringWave  = "STAMP_SHIELD_SPRING_WAVE"
	ModeFXDualCarrySpring      = "FX_DUAL_CARRY_SPRING"
)

// SymbolFusionSpec stores the empirically calibrated multi-gene parameters for one trading symbol.
type SymbolFusionSpec struct {
	Symbol                  string            `json:"symbol"`
	DisplayName             string            `json:"displayName"`
	Market                  types.MarketClass `json:"market"`
	Archetype               SymbolArchetype   `json:"archetype"`
	ArchetypeLabel          string            `json:"archetypeLabel"`
	Mode                    string            `json:"mode"`
	StrategyID              string            `json:"strategyId"`
	StrategyName            string            `json:"strategyName"`
	RecommendedInterval     string            `json:"recommendedInterval"`
	FusedGenes              []string          `json:"fusedGenes"`
	FastHMA                 int               `json:"fastHma"`
	SlowHMA                 int               `json:"slowHma"`
	MidEMA                  int               `json:"midEma"`
	MacroEMA                int               `json:"macroEma"`
	ERMin                   float64           `json:"erMin"`
	EntropyCap              float64           `json:"entropyCap"`
	WhaleMin                float64           `json:"whaleMin"`
	SkewMin                 float64           `json:"skewMin"`
	SpringRSI3              float64           `json:"springRsi3"`
	MinStopFloor            float64           `json:"minStopFloor"`
	BaseATRStopMult         float64           `json:"baseAtrStopMult"`
	RatchetMidMult          float64           `json:"ratchetMidMult"`
	RatchetTightMult        float64           `json:"ratchetTightMult"`
	TargetDownVol           float64           `json:"targetDownVol"`
	EnableTrendReentry      bool              `json:"enableTrendReentry"`
	EnableRangeSweepBiDir   bool              `json:"enableRangeSweepBiDir"`
	AllowShortWaterfall     bool              `json:"allowShortWaterfall"`
	AllowCapitulationBounce bool              `json:"allowCapitulationBounce"`
}

func defaultUniversalFusionSpec() SymbolFusionSpec {
	return SymbolFusionSpec{
		Symbol:                  "UNIVERSAL",
		DisplayName:             "全市场通用自适应",
		Market:                  types.MarketCrypto,
		Archetype:               ArchetypeCryptoBeta247,
		ArchetypeLabel:          "全市场通用脉冲挤兑融合",
		Mode:                    ModeSqueezePulsePredator,
		StrategyID:              "symbol_apex_fusion",
		StrategyName:            "一品种一策 · 全脚本基因融合终极王牌",
		RecommendedInterval:     "1d",
		FusedGenes:              []string{"下行半波满血控仓", "Pocket-Pivot踏空抢跑", "三阶变色龙棘轮", "两阶段投降V反", "危机瀑布护盾/双向做空"},
		FastHMA:                 20,
		SlowHMA:                 46,
		MidEMA:                  50,
		MacroEMA:                110,
		ERMin:                   0.22,
		EntropyCap:              0.96,
		WhaleMin:                0.02,
		SkewMin:                 0.98,
		SpringRSI3:              18.0,
		MinStopFloor:            0.025,
		BaseATRStopMult:         3.8,
		RatchetMidMult:          2.30,
		RatchetTightMult:        1.25,
		TargetDownVol:           0.38,
		EnableTrendReentry:      true,
		EnableRangeSweepBiDir:   false,
		AllowShortWaterfall:     true,
		AllowCapitulationBounce: true,
	}
}

func canonicalFusionSymbol(sym string, mkt types.MarketClass) string {
	s := strings.TrimSpace(sym)
	if s == "" {
		return "sh600519"
	}
	low := strings.ToLower(s)
	up := strings.ToUpper(s)
	switch mkt {
	case types.MarketCNStock:
		if strings.HasPrefix(low, "sh") || strings.HasPrefix(low, "sz") || strings.HasPrefix(low, "bj") {
			return low
		}
		if strings.HasSuffix(up, ".SH") {
			return "sh" + strings.TrimSuffix(up, ".SH")
		}
		if strings.HasSuffix(up, ".SZ") {
			return "sz" + strings.TrimSuffix(up, ".SZ")
		}
		if strings.HasSuffix(up, ".BJ") {
			return "bj" + strings.TrimSuffix(up, ".BJ")
		}
		if strings.HasPrefix(s, "6") || strings.HasPrefix(s, "5") {
			return "sh" + s
		}
		return "sz" + s
	case types.MarketHKStock:
		if strings.HasPrefix(low, "hk") {
			return low
		}
		num := strings.TrimSuffix(up, ".HK")
		for len(num) < 5 {
			num = "0" + num
		}
		return "hk" + num
	case types.MarketUSStock:
		if strings.HasPrefix(low, "us") && len(s) > 2 {
			return "us" + strings.ToUpper(strings.TrimPrefix(s[2:], "."))
		}
		return "us" + up
	default:
		return strings.ReplaceAll(up, "/", "")
	}
}

func archetypeShortLabel(a SymbolArchetype) string {
	switch a {
	case ArchetypeCNBluechipT1:
		return "A股蓝筹凸性巨鲸棘轮"
	case ArchetypeCNGrowthT1:
		return "A股高弹性挤兑脉冲"
	case ArchetypeUSHyperConvex:
		return "美股高凸性挤兑领航"
	case ArchetypeUSCompounder:
		return "美股踏空挤兑脉冲"
	case ArchetypeHKSouthbound:
		return "港股抗印花税弹簧波段"
	case ArchetypeGoldMacroSweep:
		return "黄金巨鲸熵减复利"
	case ArchetypeFXCarryRange:
		return "外汇息差趋势+双模弹簧"
	case ArchetypeCryptoMajor247:
		return "加密龙头巨鲸熵减双吃"
	case ArchetypeCryptoBeta247:
		return "高波公链挤兑脉冲双吃"
	default:
		return "多基因自适应融合"
	}
}

func makeSpec(sym, name string, mkt types.MarketClass, arch SymbolArchetype, mode, iv string, genes []string, cfg SymbolFusionSpec) SymbolFusionSpec {
	cfg.Symbol = sym
	cfg.DisplayName = name
	cfg.Market = mkt
	cfg.Archetype = arch
	cfg.ArchetypeLabel = archetypeShortLabel(arch)
	cfg.Mode = mode
	cfg.StrategyID = "fusion:" + sym
	label := name
	if label == "" {
		label = sym
	}
	cfg.StrategyName = fmt.Sprintf("【%s 专属融合王牌】%s", label, cfg.ArchetypeLabel)
	cfg.RecommendedInterval = iv
	cfg.FusedGenes = genes
	return cfg
}

var flagshipFusionSpecs = buildFlagshipFusionSpecs()

func buildFlagshipFusionSpecs() map[string]SymbolFusionSpec {
	m := make(map[string]SymbolFusionSpec, 24)
	add := func(sp SymbolFusionSpec) {
		m[strings.ToLower(sp.Symbol)] = sp
	}

	convexGenes := []string{"免Theta凸性偏度突破", "巨鲸Pocket-Pivot点火", "RSI3弹簧晋升凸性波", "三阶抛物线棘轮", "高波绞肉护盾"}
	squeezeGenes := []string{"下行半波满血控仓", "Pocket-Pivot踏空抢跑", "三阶变色龙棘轮", "两阶段投降V反", "危机瀑布护盾/做空"}
	whaleGenes := []string{"巨鲸低熵潜伏", "年化波动率倒数控仓", "Pocket-Pivot凸性点火", "抛物线吹顶先撤", "低熵派发双向空头"}
	stampGenes := []string{"抗印花税风险预算", "严格上升牛熊护盾", "RSI3高胜率弹簧", "分形层流波段晋升", "深幅投降V反"}
	fxGenes := []string{"息差凸性双向趋势", "三阶ATR抛物线棘轮", "宏观顺势低回撤弹簧", "极值假破反扫损", "V反逼空保护"}

	// --- CONVEX_WHALE_RATCHET: A-Share Bluechips, Consumer/Battery Leaders & TSLA ---
	add(makeSpec("sh600519", "贵州茅台", types.MarketCNStock, ArchetypeCNBluechipT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 18.0,
		MinStopFloor: 0.022, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("sh601318", "中国平安", types.MarketCNStock, ArchetypeCNBluechipT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 17.5,
		MinStopFloor: 0.022, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("sz000001", "平安银行", types.MarketCNStock, ArchetypeCNBluechipT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 17.5,
		MinStopFloor: 0.022, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("sz000858", "五粮液", types.MarketCNStock, ArchetypeCNBluechipT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 17.5,
		MinStopFloor: 0.022, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("sz002594", "比亚迪", types.MarketCNStock, ArchetypeCNGrowthT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 48, MidEMA: 52, MacroEMA: 115,
		ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.025, SkewMin: 1.10, SpringRSI3: 17.0,
		MinStopFloor: 0.024, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.40, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("usTSLA", "特斯拉 TSLA", types.MarketUSStock, ArchetypeUSHyperConvex, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 48, MidEMA: 50, MacroEMA: 115,
		ERMin: 0.20, EntropyCap: 0.97, WhaleMin: 0.02, SkewMin: 1.10, SpringRSI3: 18.0,
		MinStopFloor: 0.024, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
		TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))

	// --- SQUEEZE_PULSE_PREDATOR: Growth, US Tech/ETF, Meituan, ETH & SOL ---
	add(makeSpec("sz300750", "宁德时代", types.MarketCNStock, ArchetypeCNGrowthT1, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.0,
		MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("sh510300", "沪深300ETF", types.MarketCNStock, ArchetypeCNGrowthT1, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.5,
		MinStopFloor: 0.022, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("usNVDA", "英伟达 NVDA", types.MarketUSStock, ArchetypeUSHyperConvex, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.975, WhaleMin: 0.015, SkewMin: 0.98, SpringRSI3: 19.0,
		MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("usAAPL", "苹果 AAPL", types.MarketUSStock, ArchetypeUSCompounder, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 19.0,
		MinStopFloor: 0.024, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("usMSFT", "微软 MSFT", types.MarketUSStock, ArchetypeUSCompounder, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 19.0,
		MinStopFloor: 0.024, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("usQQQ", "纳指100 ETF", types.MarketUSStock, ArchetypeUSCompounder, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.015, SkewMin: 0.98, SpringRSI3: 19.5,
		MinStopFloor: 0.022, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("hk03690", "美团", types.MarketHKStock, ArchetypeHKSouthbound, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.5,
		MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("ETHUSDT", "以太坊 ETH/USDT", types.MarketCrypto, ArchetypeCryptoBeta247, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
		MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))
	add(makeSpec("SOLUSDT", "Solana SOL/USDT", types.MarketCrypto, ArchetypeCryptoBeta247, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
		FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
		ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
		MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
		TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))

	// --- WHALE_ENTROPY_COMPOUNDER: BTC, BNB & Spot Gold ---
	add(makeSpec("BTCUSDT", "比特币 BTC/USDT", types.MarketCrypto, ArchetypeCryptoMajor247, ModeWhaleEntropyCompounder, "1d", whaleGenes, SymbolFusionSpec{
		FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
		ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.12, SpringRSI3: 18.0,
		MinStopFloor: 0.030, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
		TargetDownVol: 0.45, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))
	add(makeSpec("BNBUSDT", "币安币 BNB/USDT", types.MarketCrypto, ArchetypeCryptoMajor247, ModeWhaleEntropyCompounder, "1d", whaleGenes, SymbolFusionSpec{
		FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
		ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.12, SpringRSI3: 18.0,
		MinStopFloor: 0.030, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
		TargetDownVol: 0.45, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))
	add(makeSpec("XAUUSD", "现货黄金 XAU/USD", types.MarketForex, ArchetypeGoldMacroSweep, ModeWhaleEntropyCompounder, "1d", whaleGenes, SymbolFusionSpec{
		FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
		ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.12, SpringRSI3: 18.0,
		MinStopFloor: 0.015, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
		TargetDownVol: 0.30, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))

	// --- STAMP_SHIELD_SPRING_WAVE: HK Stamp-Duty Resilient (Tencent, Alibaba) ---
	add(makeSpec("hk00700", "腾讯控股", types.MarketHKStock, ArchetypeHKSouthbound, ModeStampShieldSpringWave, "1d", stampGenes, SymbolFusionSpec{
		FastHMA: 26, SlowHMA: 52, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.27, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 18.0,
		MinStopFloor: 0.036, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
		TargetDownVol: 0.36, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))
	add(makeSpec("hk09988", "阿里巴巴", types.MarketHKStock, ArchetypeHKSouthbound, ModeStampShieldSpringWave, "1d", stampGenes, SymbolFusionSpec{
		FastHMA: 26, SlowHMA: 54, MidEMA: 55, MacroEMA: 120,
		ERMin: 0.27, EntropyCap: 0.94, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 17.5,
		MinStopFloor: 0.036, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
		TargetDownVol: 0.34, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
	}))

	// --- FX_DUAL_CARRY_SPRING: Major FX Pairs ---
	add(makeSpec("EURUSD", "欧元/美元 EUR/USD", types.MarketForex, ArchetypeFXCarryRange, ModeFXDualCarrySpring, "1d", fxGenes, SymbolFusionSpec{
		FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
		ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
		MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
		TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))
	add(makeSpec("USDJPY", "美元/日元 USD/JPY", types.MarketForex, ArchetypeFXCarryRange, ModeFXDualCarrySpring, "1d", fxGenes, SymbolFusionSpec{
		FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
		ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
		MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
		TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))
	add(makeSpec("GBPUSD", "英镑/美元 GBP/USD", types.MarketForex, ArchetypeFXCarryRange, ModeFXDualCarrySpring, "1d", fxGenes, SymbolFusionSpec{
		FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
		ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
		MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
		TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
	}))

	return m
}

// ResolveSymbolFusionSpec returns the dedicated calibrated DNA spec for any flagship symbol,
// or causally synthesizes an archetype-calibrated spec for any unknown custom ticker.
func ResolveSymbolFusionSpec(symbol, displayName string, mkt types.MarketClass, bars []types.Bar) SymbolFusionSpec {
	canon := canonicalFusionSymbol(symbol, mkt)
	if sp, ok := flagshipFusionSpecs[strings.ToLower(canon)]; ok {
		if displayName != "" && displayName != symbol {
			sp.DisplayName = displayName
		}
		return sp
	}

	avgATR := 0.018
	skewVal := 1.00
	if len(bars) >= 30 {
		end := len(bars)
		if end > 120 {
			end = 120
		}
		sample := bars[:end]
		closes := indicators.Closes(sample)
		atr := indicators.ATR(sample, 14)
		sum := 0.0
		cnt := 0
		for i := 14; i < len(sample); i++ {
			if closes[i] > 0 {
				sum += atr[i] / closes[i]
				cnt++
			}
		}
		if cnt > 0 {
			avgATR = sum / float64(cnt)
		}
		skewVal = indicators.SemivarianceSkew(closes, 20)
	}

	convexGenes := []string{"免Theta凸性偏度突破", "巨鲸Pocket-Pivot点火", "RSI3弹簧晋升凸性波", "三阶抛物线棘轮", "高波绞肉护盾"}
	squeezeGenes := []string{"下行半波满血控仓", "Pocket-Pivot踏空抢跑", "三阶变色龙棘轮", "两阶段投降V反", "危机瀑布护盾/做空"}
	whaleGenes := []string{"巨鲸低熵潜伏", "年化波动率倒数控仓", "Pocket-Pivot凸性点火", "抛物线吹顶先撤", "低熵派发双向空头"}
	stampGenes := []string{"抗印花税风险预算", "严格上升牛熊护盾", "RSI3高胜率弹簧", "分形层流波段晋升", "深幅投降V反"}
	fxGenes := []string{"息差凸性双向趋势", "三阶ATR抛物线棘轮", "宏观顺势低回撤弹簧", "极值假破反扫损", "V反逼空保护"}

	switch mkt {
	case types.MarketCNStock:
		if avgATR >= 0.024 || skewVal > 1.10 {
			return makeSpec(canon, displayName, mkt, ArchetypeCNGrowthT1, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
				FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
				ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.0,
				MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
				TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
			})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeCNBluechipT1, ModeConvexWhaleRatchet, "1d", convexGenes, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 18.0,
			MinStopFloor: 0.022, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		})
	case types.MarketUSStock:
		if avgATR >= 0.026 {
			return makeSpec(canon, displayName, mkt, ArchetypeUSHyperConvex, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
				FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
				ERMin: 0.22, EntropyCap: 0.975, WhaleMin: 0.015, SkewMin: 0.98, SpringRSI3: 19.0,
				MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
				TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
			})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeUSCompounder, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 19.0,
			MinStopFloor: 0.024, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		})
	case types.MarketHKStock:
		return makeSpec(canon, displayName, mkt, ArchetypeHKSouthbound, ModeStampShieldSpringWave, "1d", stampGenes, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 52, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.27, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 18.0,
			MinStopFloor: 0.036, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.36, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		})
	case types.MarketForex:
		if strings.Contains(strings.ToUpper(canon), "XAU") || strings.Contains(strings.ToUpper(canon), "GOLD") || avgATR >= 0.0085 {
			return makeSpec(canon, displayName, mkt, ArchetypeGoldMacroSweep, ModeWhaleEntropyCompounder, "1d", whaleGenes, SymbolFusionSpec{
				FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
				ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.12, SpringRSI3: 18.0,
				MinStopFloor: 0.015, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
				TargetDownVol: 0.30, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
			})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeFXCarryRange, ModeFXDualCarrySpring, "1d", fxGenes, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
			ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
			MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
			TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		})
	default: // Crypto
		if avgATR >= 0.042 {
			return makeSpec(canon, displayName, types.MarketCrypto, ArchetypeCryptoBeta247, ModeSqueezePulsePredator, "1d", squeezeGenes, SymbolFusionSpec{
				FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
				ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
				MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
				TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
			})
		}
		return makeSpec(canon, displayName, types.MarketCrypto, ArchetypeCryptoMajor247, ModeWhaleEntropyCompounder, "1d", whaleGenes, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.12, SpringRSI3: 18.0,
			MinStopFloor: 0.030, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.45, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		})
	}
}

func rollingPeakTrough(bars []types.Bar, period int) (float64, float64) {
	n := len(bars)
	if n == 0 {
		return 0, 0
	}
	s := n - period
	if s < 0 {
		s = 0
	}
	pk, tr := bars[n-1].High, bars[n-1].Low
	for i := s; i < n; i++ {
		if bars[i].High > pk {
			pk = bars[i].High
		}
		if bars[i].Low < tr {
			tr = bars[i].Low
		}
	}
	return pk, tr
}

func hasPocketPivot(bars []types.Bar, lookback int) bool {
	n := len(bars)
	if n < 3 {
		return false
	}
	cur := bars[n-1]
	if cur.Close <= cur.Open || barCLV(cur) < 0.52 {
		return false
	}
	s := n - 1 - lookback
	if s < 0 {
		s = 0
	}
	maxDown := 0.0
	for i := s; i < n-1; i++ {
		if bars[i].Close < bars[i].Open && bars[i].Volume > maxDown {
			maxDown = bars[i].Volume
		}
	}
	return maxDown > 0 && cur.Volume > maxDown
}

// fastEXP3Conviction computes a strictly causal 40-bar online EXP3 conviction multiplier (0.94..1.08)
// comparing trend-follow, mean-reversion spring, and cash-shield arms.
func fastEXP3Conviction(closes, hmaF, emaM []float64, rsi3 []float64, allowShort bool) (float64, string) {
	n := len(closes)
	start := n - 40
	if start < 12 {
		start = 12
	}
	var lw [3]float64
	const eta = 9.0
	const decay = 0.96
	for i := start; i < n-1; i++ {
		p := closes[i]
		if p <= 0 {
			continue
		}
		ret := (closes[i+1] - p) / p
		s0 := 0.0
		if hmaF[i] > hmaF[i-1] && p > emaM[i] {
			s0 = 1
		} else if allowShort && hmaF[i] < hmaF[i-1] && p < emaM[i] {
			s0 = -1
		}
		s1 := 0.0
		if rsi3[i] < 22 && p >= emaM[i]*0.97 {
			s1 = 1
		}
		pnl0 := s0 * ret
		if pnl0 < 0 {
			pnl0 *= 1.35
		}
		pnl1 := s1 * ret
		if pnl1 < 0 {
			pnl1 *= 1.35
		}
		lw[0] = lw[0]*decay + eta*pnl0
		lw[1] = lw[1]*decay + eta*pnl1
		lw[2] = lw[2]*decay + eta*0.00002
	}
	maxW := lw[0]
	for k := 1; k < 3; k++ {
		if lw[k] > maxW {
			maxW = lw[k]
		}
	}
	e0 := math.Exp(math.Max(-8, lw[0]-maxW))
	e1 := math.Exp(math.Max(-8, lw[1]-maxW))
	e2 := math.Exp(math.Max(-8, lw[2]-maxW))
	sum := e0 + e1 + e2
	pTrend := e0 / sum
	pSpring := e1 / sum
	pCash := e2 / sum
	dom := "顺势主核"
	best := pTrend
	if pSpring > best {
		best = pSpring
		dom = "弹簧均值核"
	}
	if pCash > best {
		dom = "现金护盾核"
	}
	mult := 0.94 + (pTrend+pSpring)*0.14
	if mult > 1.08 {
		mult = 1.08
	}
	if mult < 0.94 {
		mult = 0.94
	}
	return mult, dom
}

// EvalSymbolApexFusion executes the strictly causal 5-mode multi-script fusion engine calibrated to spec.
func EvalSymbolApexFusion(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: fmt.Sprintf("%s 基因融合引擎预热中", spec.Symbol)}
	}
	mode := spec.Mode
	if mode == "" {
		mode = ModeSqueezePulsePredator
	}
	rScale := clampRisk(riskLevel)
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLV(cur)

	atr14 := indicators.ATR(bars, 14)
	atr4 := indicators.ATR(bars, 4)
	atr35 := indicators.ATR(bars, 35)
	atrFloor := price * 0.004
	if spec.Market == types.MarketForex {
		atrFloor = price * 0.0012
	}
	atrVal := math.Max(atr14[n-1], atrFloor)
	atrPct := atrVal / math.Max(price, 1e-8)
	volShock := atr4[n-1] / math.Max(atr35[n-1], 1e-8)

	downVol := indicators.DownsideVol(closes, 22, 252)
	upVol := indicators.UpsideVol(closes, 22, 252)
	er18 := indicators.KaufmanER(closes, 18)
	fDim28 := indicators.SevcikFractalDim(closes, 28)
	skew20 := indicators.SemivarianceSkew(closes, 20)
	whipsawChop := fDim28 > 1.66 && er18 < 0.16

	emaMid := indicators.EMA(closes, spec.MidEMA)
	emaMacro := indicators.EMA(closes, spec.MacroEMA)
	hmaFast := indicators.HMA(closes, spec.FastHMA)
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi4 := indicators.RSI(closes, 4)

	lagIdx := n - 8
	if lagIdx < 0 {
		lagIdx = 0
	}
	emaMidVal := emaMid[n-1]
	emaMacroVal := emaMacro[n-1]
	emaMacroPrev := emaMacro[lagIdx]

	parabolicBlowoff := (price-emaMidVal)/atrVal > 4.5 && cur.Close < cur.Open && clv < 0.32
	vSqueezeClimax := ((emaMidVal-price)/atrVal > 3.8 || rsi4[n-1] < 16) && cur.Close > prev.High && clv >= 0.64
	exp3Mult, exp3Dom := fastEXP3Conviction(closes, hmaFast, emaMid, rsi3, spec.AllowShortWaterfall)

	switch mode {
	case ModeConvexWhaleRatchet:
		return evalModeConvexWhaleRatchet(spec, bars, closes, rScale, curWeight, hmaFast, emaMidVal, emaMacroVal, emaMacroPrev, sma5[n-1], rsi3[n-1], atrVal, atrPct, downVol, volShock, er18, skew20, whipsawChop, parabolicBlowoff, vSqueezeClimax, exp3Mult, exp3Dom)
	case ModeWhaleEntropyCompounder:
		return evalModeWhaleEntropyCompounder(spec, bars, closes, rScale, curWeight, hmaFast, emaMidVal, emaMacroVal, emaMacroPrev, rsi4[n-1], atrVal, atrPct, downVol, upVol, skew20, whipsawChop, vSqueezeClimax, exp3Mult, exp3Dom)
	case ModeStampShieldSpringWave:
		return evalModeStampShieldSpringWave(spec, bars, closes, rScale, curWeight, hmaFast, emaMidVal, emaMacroVal, emaMacroPrev, sma5[n-1], rsi3[n-1], rsi4[n-1], atrVal, atrPct, er18, fDim28, parabolicBlowoff, exp3Mult, exp3Dom)
	case ModeFXDualCarrySpring:
		return evalModeFXDualCarrySpring(spec, bars, closes, rScale, curWeight, hmaFast, emaMidVal, emaMacroVal, emaMacroPrev, sma5[n-1], rsi3[n-1], rsi4[n-1], atrVal, atrPct, downVol, er18, fDim28, skew20, whipsawChop, vSqueezeClimax, exp3Mult, exp3Dom)
	default:
		return evalModeSqueezePulsePredator(spec, bars, closes, rScale, curWeight, hmaFast, emaMidVal, emaMacroVal, emaMacroPrev, sma5[n-1], rsi3[n-1], rsi4[n-1], atrVal, atrPct, downVol, upVol, volShock, er18, skew20, whipsawChop, parabolicBlowoff, vSqueezeClimax, exp3Mult, exp3Dom)
	}
}

// Mode 1: CONVEX_WHALE_RATCHET — fuses asymmetric_convexity_ratchet + whale_footprint_sniper + low-DD spring promotion.
func evalModeConvexWhaleRatchet(
	spec SymbolFusionSpec, bars []types.Bar, closes []float64, rScale, curWeight float64,
	hmaFast []float64, emaMidVal, emaMacroVal, emaMacroPrev, sma5, rsi3, atrVal, atrPct, downVol, volShock, er18, skew20 float64,
	whipsawChop, parabolicBlowoff, vSqueezeClimax bool, exp3Mult float64, exp3Dom string,
) types.Signal {
	n := len(bars)
	cur := bars[n-1]
	price := cur.Close
	hmaFastUp := hmaFast[n-1] > hmaFast[n-2]
	whale16 := indicators.StealthWhaleFlow(bars, 16)
	dHi12, dLo12 := indicators.DonchianChannels(bars, 12)
	pp := hasPocketPivot(bars, 9)

	baseW := 0.42 + rScale*0.52
	if spec.TargetDownVol > 0 && downVol > spec.TargetDownVol {
		baseW *= spec.TargetDownVol / downVol
	}
	if volShock > 2.15 {
		baseW *= math.Max(0.42, 2.15/volShock)
	}
	w := math.Max(0.22, math.Min(0.94, baseW*exp3Mult))

	peakHi, troughLo := rollingPeakTrough(bars, 24)
	runUpATR := (peakHi - troughLo) / atrVal
	ratchetMult := spec.BaseATRStopMult
	if parabolicBlowoff || volShock > 2.25 {
		ratchetMult = spec.RatchetTightMult
	} else if runUpATR > 5.0 {
		ratchetMult = 1.65
	} else if runUpATR > 2.8 {
		ratchetMult = spec.RatchetMidMult
	}
	longRatchet := peakHi - ratchetMult*atrVal
	shortMult := ratchetMult
	if vSqueezeClimax || (emaMidVal-price)/atrVal > 3.8 {
		shortMult = 1.35
	}
	shortRatchet := troughLo + shortMult*atrVal

	if curWeight > 0.01 {
		inConvexWave := hmaFast[n-1] >= emaMidVal*0.992 || skew20 >= 0.92
		if inConvexWave {
			if parabolicBlowoff || price < longRatchet || (skew20 < 0.76 && !hmaFastUp) {
				return types.Signal{
					Action:       "CLOSE",
					TargetWeight: 0,
					Confidence:   0.90,
					Regime:       "FUSION_CONVEX_RATCHET_LOCK",
					Reason:       fmt.Sprintf("%s 凸性三阶棘轮 %.2f×ATR 锁盈离场 (偏度=%.2f, 主导:%s)", spec.Symbol, ratchetMult, skew20, exp3Dom),
				}
			}
			return types.Signal{
				Action:       "HOLD",
				TargetWeight: curWeight,
				StopLossPct:  math.Max(spec.MinStopFloor, ratchetMult*atrPct),
				Confidence:   0.78,
				Regime:       "FUSION_CONVEX_RIDE",
				Reason:       fmt.Sprintf("%s 凸性右尾奔跑中 (偏度=%.2f, 棘轮=%.2f, 暗盘=%+.2f)", spec.Symbol, skew20, longRatchet, whale16),
			}
		}
		if price > sma5 || rsi3 > 70 || price < longRatchet {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.90,
				Regime:       "FUSION_SPRING_HARVEST",
				Reason:       fmt.Sprintf("%s 回踩弹簧均值落袋 (RSI3=%.1f)", spec.Symbol, rsi3),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(spec.MinStopFloor, ratchetMult*atrPct), Confidence: 0.72, Regime: "FUSION_SPRING_WAIT", Reason: fmt.Sprintf("%s 回踩弹簧待晋升观察", spec.Symbol)}
	}
	if curWeight < -0.01 {
		if vSqueezeClimax || price > shortRatchet || (skew20 > 1.25 && hmaFastUp) {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.89, Regime: "FUSION_CONVEX_SHORT_LOCK", Reason: fmt.Sprintf("%s 空头凸性棘轮/V反锁利", spec.Symbol)}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.02, shortMult*atrPct), Confidence: 0.72, Regime: "FUSION_CONVEX_SHORT", Reason: fmt.Sprintf("%s 空头凸性追踪中", spec.Symbol)}
	}

	if whipsawChop {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "FUSION_WHIPSAW_SHIELD", Reason: fmt.Sprintf("%s 高波绞肉护盾拦截开仓 (ER=%.2f)", spec.Symbol, er18)}
	}

	strictBull := price > emaMacroVal*0.985 && emaMidVal > emaMacroVal && emaMacroVal > emaMacroPrev*1.0004
	convexBreak := skew20 > spec.SkewMin && hmaFastUp && price > dHi12[n-1]
	whaleIgnite := pp && whale16 > spec.WhaleMin && skew20 > spec.SkewMin-0.05 && hmaFastUp && price > emaMidVal
	bullSpring := strictBull && rsi3 < spec.SpringRSI3

	if convexBreak || whaleIgnite || bullSpring {
		tag := "凸性偏度突破"
		conf := math.Min(0.95, 0.76+math.Min(0.18, (skew20-1.0)*0.22))
		useW := w
		if !convexBreak && whaleIgnite {
			tag = "巨鲸Pocket-Pivot点火"
			conf = 0.89
		} else if !convexBreak && !whaleIgnite {
			tag = "牛市RSI3回踩弹簧"
			conf = 0.90
			useW = math.Max(0.22, w*0.86)
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  useW,
			Confidence:    conf,
			StopLossPct:   math.Max(spec.MinStopFloor, atrPct*3.2),
			TakeProfitPct: 0,
			Regime:        "FUSION_CONVEX_WHALE_LONG",
			Reason:        fmt.Sprintf("%s %s (偏度=%.2f, 暗盘=%+.2f, dVol=%.2f, %s)", spec.Symbol, tag, skew20, whale16, downVol, exp3Dom),
		}
	}
	if spec.AllowShortWaterfall && skew20 < 0.80 && !hmaFastUp && price < dLo12[n-1] && !vSqueezeClimax {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.80, w*0.88),
			Confidence:   0.87,
			StopLossPct:  math.Max(0.026, atrPct*2.7),
			Regime:       "FUSION_CONVEX_SHORT_OPEN",
			Reason:       fmt.Sprintf("%s 下行偏度坍塌对称做空 (偏度=%.2f)", spec.Symbol, skew20),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "FUSION_CONVEX_SCAN", Reason: fmt.Sprintf("%s 凸性巨鲸扫描待机 (偏度=%.2f, 暗盘=%+.2f)", spec.Symbol, skew20, whale16)}
}

// Mode 2: SQUEEZE_PULSE_PREDATOR — fuses tpl_aggressive_extreme_alpha + crowding_squeeze_frontrunner + bullDip.
func evalModeSqueezePulsePredator(
	spec SymbolFusionSpec, bars []types.Bar, closes []float64, rScale, curWeight float64,
	hmaFast []float64, emaMidVal, emaMacroVal, emaMacroPrev, sma5, rsi3, rsi4, atrVal, atrPct, downVol, upVol, volShock, er18, skew20 float64,
	whipsawChop, parabolicBlowoff, vSqueezeClimax bool, exp3Mult float64, exp3Dom string,
) types.Signal {
	n := len(bars)
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLV(cur)
	hmaFastUp := hmaFast[n-1] > hmaFast[n-2]

	hma14 := indicators.HMA(closes, 14)
	ema34 := indicators.EMA(closes, 34)
	vwap20 := indicators.RollingVWAP(bars, 20)
	bbU, bbM, bbL, _ := indicators.BollingerBands(closes, 20, 2.0)
	kcU, _, kcL := indicators.KeltnerChannels(bars, 20, 1.5)
	ofi20 := indicators.OrderFlowPressure(bars, 20)
	z20 := indicators.ZScore(closes, 20)
	rsi14 := indicators.RSI(closes, 14)
	pp := hasPocketPivot(bars, 9)

	wasSqueezed := false
	for i := n - 6; i < n-1; i++ {
		if i >= 0 && bbU[i] < kcU[i] && bbL[i] > kcL[i] {
			wasSqueezed = true
			break
		}
	}
	squeezeFire := wasSqueezed && price > bbM[n-1] && ofi20 > 0.28 && hma14[n-1] > hma14[n-2]

	baseW := 0.48 + rScale*0.46
	if spec.TargetDownVol > 0 && downVol > spec.TargetDownVol {
		baseW *= spec.TargetDownVol / downVol
	}
	if volShock > 2.15 {
		baseW *= math.Max(0.45, 2.15/volShock)
	}
	weight := math.Max(0.24, math.Min(0.95, baseW*exp3Mult))

	macroBull := price > emaMacroVal*0.985 && emaMidVal >= emaMacroVal*0.992 && emaMacroVal >= emaMacroPrev*0.998
	crisisWaterfall := price < emaMacroVal*0.96 && emaMidVal < emaMacroVal*0.995 && emaMacroVal < emaMacroPrev && downVol > upVol*1.15
	capitulationRev := spec.AllowCapitulationBounce && (z20 < -2.1 || rsi4 < 16) && cur.Close > prev.High && cur.Close > cur.Open && clv >= 0.65

	peakHi, troughLo := rollingPeakTrough(bars, 22)
	runATR := (peakHi - troughLo) / atrVal

	if curWeight > 0.01 {
		mult := spec.BaseATRStopMult
		if runATR > 3.2 {
			mult = spec.RatchetMidMult
		}
		if parabolicBlowoff || volShock > 2.25 {
			mult = spec.RatchetTightMult
		}
		if parabolicBlowoff || price < peakHi-mult*atrVal || (crisisWaterfall && cur.Close < prev.Low) || ofi20 < -1.45 {
			if spec.AllowShortWaterfall && crisisWaterfall && !vSqueezeClimax {
				return types.Signal{
					Action:       "SHORT",
					TargetWeight: math.Min(0.80, weight*0.90),
					Confidence:   0.91,
					StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.5),
					Regime:       "FUSION_WATERFALL_FLIP",
					Reason:       fmt.Sprintf("%s 危机瀑布反手做空/护盾", spec.Symbol),
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.91,
				Regime:       "FUSION_CHAMELEON_EXIT",
				Reason:       fmt.Sprintf("%s 变色龙棘轮 %.2f×ATR 锁利离场 (主导:%s)", spec.Symbol, mult, exp3Dom),
			}
		}
		if hmaFast[n-1] < emaMidVal*0.985 && price > sma5 && rsi4 > 70 {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.89, Regime: "FUSION_V_HARVEST", Reason: fmt.Sprintf("%s V反衰竭反弹落袋", spec.Symbol)}
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  math.Max(0.022, mult*atrPct),
			Confidence:   0.78,
			Regime:       "FUSION_SQUEEZE_RIDE",
			Reason:       fmt.Sprintf("%s 挤兑脉冲主升变色龙追踪 (%.2f×ATR, %s)", spec.Symbol, mult, exp3Dom),
		}
	}

	if curWeight < -0.01 {
		sMult := 2.9
		if vSqueezeClimax || (emaMidVal-price)/atrVal > 3.6 || rsi4 < 15 {
			sMult = 1.35
		}
		if vSqueezeClimax || capitulationRev || price > troughLo+sMult*atrVal || (hmaFastUp && price > emaMidVal) {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.92,
				Regime:       "FUSION_VSQUEEZE_COVER",
				Reason:       fmt.Sprintf("%s V反逼空/空头棘轮锁利回补", spec.Symbol),
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.02, sMult*atrPct), Confidence: 0.75, Regime: "FUSION_SHORT_RIDE", Reason: fmt.Sprintf("%s 危机瀑布空头追踪 (%.2f×ATR)", spec.Symbol, sMult)}
	}

	if whipsawChop && !capitulationRev {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "FUSION_WHIPSAW_SHIELD", Reason: fmt.Sprintf("%s 高波绞肉护盾拦截开仓 (ER=%.2f)", spec.Symbol, er18)}
	}

	superTrend := macroBull && hmaFast[n-1] > emaMidVal && hmaFastUp && er18 >= spec.ERMin && skew20 >= spec.SkewMin
	crowdFrontrun := !crisisWaterfall && price > ema34[n-1] && hma14[n-1] > hma14[n-2] && price >= vwap20[n-1] && ((pp && ofi20 > 0.22 && er18 >= spec.ERMin) || squeezeFire) && rsi14[n-1] < 78
	bullDip := macroBull && ((rsi4 < 25 && cur.Close >= prev.Close) || rsi3 < spec.SpringRSI3)

	if superTrend || crowdFrontrun || bullDip || capitulationRev {
		useW := weight
		tag := "满血下行半波共振主升"
		if capitulationRev && !macroBull {
			useW = math.Max(0.28, weight*0.65)
			tag = "两阶段投降衰竭V反狙击"
		} else if !superTrend && crowdFrontrun {
			tag = "Pocket-Pivot踏空抢跑"
		} else if !superTrend && !crowdFrontrun {
			tag = "牛市强势微回踩低吸"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  useW,
			Confidence:    0.92,
			StopLossPct:   math.Max(spec.MinStopFloor, atrPct*3.2),
			TakeProfitPct: 0,
			Regime:        "FUSION_SQUEEZE_LONG",
			Reason:        fmt.Sprintf("%s %s (dVol=%.2f, OFI=%+.2f, %s)", spec.Symbol, tag, downVol, ofi20, exp3Dom),
		}
	}

	if spec.AllowShortWaterfall && !vSqueezeClimax && (crisisWaterfall || (price < emaMidVal && !hmaFastUp && er18 >= spec.ERMin+0.02 && downVol > upVol*1.10 && (ofi20 < -0.25 || price < vwap20[n-1]))) {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.80, weight*0.90),
			Confidence:   0.90,
			StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.5),
			Regime:       "FUSION_WATERFALL_SHORT",
			Reason:       fmt.Sprintf("%s 危机瀑布双向空头猎杀 (ER=%.2f, OFI=%+.2f)", spec.Symbol, er18, ofi20),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.60, Regime: "FUSION_SQUEEZE_SCAN", Reason: fmt.Sprintf("%s 挤兑脉冲扫描待机 (ER=%.2f, 主导:%s)", spec.Symbol, er18, exp3Dom)}
}

// Mode 3: WHALE_ENTROPY_COMPOUNDER — fuses whale_footprint_sniper + Pocket-Pivot convexity igniter + blow-off & waterfall shields.
func evalModeWhaleEntropyCompounder(
	spec SymbolFusionSpec, bars []types.Bar, closes []float64, rScale, curWeight float64,
	hmaFast []float64, emaMidVal, emaMacroVal, emaMacroPrev, rsi4, atrVal, atrPct, downVol, upVol, skew20 float64,
	whipsawChop, vSqueezeClimax bool, exp3Mult float64, exp3Dom string,
) types.Signal {
	n := len(bars)
	cur := bars[n-1]
	price := cur.Close
	clv := barCLV(cur)
	hmaSlow := indicators.HMA(closes, spec.SlowHMA)
	hmaFastUp := hmaFast[n-1] > hmaFast[n-2]
	entropy22 := indicators.ShannonEntropy(closes, 22)
	whale16 := indicators.StealthWhaleFlow(bars, 16)
	annVol := math.Max(indicators.AnnualizedVol(closes, 22, 252), 0.08)
	dHi12, _ := indicators.DonchianChannels(bars, 12)
	pp := hasPocketPivot(bars, 9)

	targetVol := 0.115 + rScale*0.165
	maxW := 0.44 + rScale*0.50
	w := math.Min(maxW, math.Max(0.20, (targetVol/annVol)*exp3Mult))

	blowoff := (price-emaMidVal)/atrVal > 4.8 && cur.Close < cur.Open && clv < 0.30
	crisisWaterfall := price < emaMacroVal*0.96 && emaMidVal < emaMacroVal*0.995 && emaMacroVal < emaMacroPrev && downVol > upVol*1.15
	distribution := whale16 < -0.14 || (price < emaMidVal && !hmaFastUp)

	if curWeight > 0.01 {
		if blowoff || distribution {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.90,
				Regime:       "FUSION_WHALE_EXIT",
				Reason:       fmt.Sprintf("%s 巨鲸派发/吹顶切回现金护盾 (暗盘=%+.2f, 熵=%.2f)", spec.Symbol, whale16, entropy22),
			}
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  math.Max(spec.MinStopFloor, atrPct*spec.BaseATRStopMult),
			Confidence:   0.74,
			Regime:       "FUSION_WHALE_RIDE",
			Reason:       fmt.Sprintf("%s 低熵巨鲸主升持有 (暗盘=%+.2f, 熵=%.2f, %s)", spec.Symbol, whale16, entropy22, exp3Dom),
		}
	}

	if curWeight < -0.01 {
		if vSqueezeClimax || whale16 > -0.02 || price > emaMidVal || hmaFastUp {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.89,
				Regime:       "FUSION_WHALE_SHORT_COVER",
				Reason:       fmt.Sprintf("%s 抛压衰竭/V反逼空平空回补 (暗盘=%+.2f, RSI4=%.1f)", spec.Symbol, whale16, rsi4),
			}
		}
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: curWeight,
			StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.6),
			Confidence:   0.74,
			Regime:       "FUSION_WHALE_SHORT_HOLD",
			Reason:       fmt.Sprintf("%s 低熵派发空头持有", spec.Symbol),
		}
	}

	macroBull := price > emaMacroVal*0.985 && emaMidVal >= emaMacroVal*0.99
	accum := entropy22 < spec.EntropyCap && whale16 > spec.WhaleMin && hmaFast[n-1] >= hmaSlow[n-1]*0.995 && price > emaMidVal*0.992 && hmaFastUp
	convexIgnite := !whipsawChop && macroBull && pp && whale16 > 0.05 && skew20 > spec.SkewMin && price > dHi12[n-1] && hmaFastUp && entropy22 < 0.955

	if convexIgnite || accum {
		useW := w
		tag := "巨鲸TWAP低熵潜伏"
		if convexIgnite {
			useW = math.Min(0.95, w*1.08)
			tag = "巨鲸Pocket-Pivot凸性点火"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  useW,
			Confidence:    math.Min(0.94, 0.78+math.Max(0, whale16)*0.45),
			StopLossPct:   math.Max(spec.MinStopFloor, atrPct*2.8),
			TakeProfitPct: 0,
			Regime:        "FUSION_WHALE_LONG",
			Reason:        fmt.Sprintf("%s %s (熵=%.2f, 暗盘=%+.2f, 偏度=%.2f, 仓位%.0f%%)", spec.Symbol, tag, entropy22, whale16, skew20, useW*100),
		}
	}

	if spec.AllowShortWaterfall && !vSqueezeClimax && ((entropy22 < 0.885 && whale16 < -0.155 && price < emaMidVal && !hmaFastUp) || (crisisWaterfall && whale16 < -0.12)) {
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: math.Min(0.68, w*0.84),
			Confidence:   0.85,
			StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.6),
			Regime:       "FUSION_WHALE_DIST_SHORT",
			Reason:       fmt.Sprintf("%s 巨鲸低熵派发/瀑布做空 (熵=%.2f, 暗盘=%+.2f)", spec.Symbol, entropy22, whale16),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "FUSION_WHALE_WAIT", Reason: fmt.Sprintf("%s 巨鲸现金护盾观望 (熵=%.2f, 暗盘=%+.2f)", spec.Symbol, entropy22, whale16)}
}

// Mode 4: STAMP_SHIELD_SPRING_WAVE — fuses low-DD spring + HK stamp-duty resilient laminar wave + deep 2-stage V-bottom.
func evalModeStampShieldSpringWave(
	spec SymbolFusionSpec, bars []types.Bar, closes []float64, rScale, curWeight float64,
	hmaFast []float64, emaMidVal, emaMacroVal, emaMacroPrev, sma5, rsi3, rsi4, atrVal, atrPct, er18, fDim28 float64,
	parabolicBlowoff bool, exp3Mult float64, exp3Dom string,
) types.Signal {
	n := len(bars)
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLV(cur)
	hmaFastUp := hmaFast[n-1] > hmaFast[n-2]
	whale16 := indicators.StealthWhaleFlow(bars, 16)
	z20 := indicators.ZScore(closes, 20)

	stopDist := math.Max(spec.MinStopFloor, atrPct*spec.BaseATRStopMult)
	w := math.Min(0.46+rScale*0.36, math.Max(0.22, ((0.015+rScale*0.019)/stopDist)*exp3Mult))
	risingBull := price > emaMacroVal*0.982 && emaMidVal > emaMacroVal && emaMacroVal > emaMacroPrev*1.0004
	peakHi, _ := rollingPeakTrough(bars, 22)

	if curWeight > 0.01 {
		if risingBull && hmaFast[n-1] > emaMidVal*1.004 && fDim28 < 1.52 && er18 >= 0.25 {
			if parabolicBlowoff || price < peakHi-spec.BaseATRStopMult*atrVal {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_STAMP_CHANDELIER", Reason: fmt.Sprintf("%s 港股层流主升吊灯锁利", spec.Symbol)}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.76, Regime: "FUSION_STAMP_WAVE_RIDE", Reason: fmt.Sprintf("%s 港股抗印花税层流持有 (FDim=%.2f)", spec.Symbol, fDim28)}
		}
		if price > sma5 || rsi3 > 70 || price < emaMacroVal*0.945 {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.92, Regime: "FUSION_STAMP_SPRING_EXIT", Reason: fmt.Sprintf("%s 港股弹簧反弹高胜率落袋 (RSI3=%.1f)", spec.Symbol, rsi3)}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.72, Regime: "FUSION_STAMP_SPRING_HOLD", Reason: fmt.Sprintf("%s 等待反弹回归 SMA5", spec.Symbol)}
	}

	spring := risingBull && rsi3 < spec.SpringRSI3
	laminar := risingBull && hmaFast[n-1] > emaMidVal && hmaFastUp && fDim28 < 1.50 && er18 >= spec.ERMin && whale16 > spec.WhaleMin
	deepV := spec.AllowCapitulationBounce && z20 < -2.45 && rsi4 < 13.5 && cur.Close > prev.High && cur.Close > cur.Open && clv >= 0.70

	if spring || laminar || deepV {
		useW := w
		tag := "牛市高胜率RSI3弹簧"
		if deepV && !spring && !laminar {
			useW = math.Max(0.20, w*0.55)
			tag = "深幅两阶段投降V反"
		} else if laminar && !spring {
			tag = "抗印花税低换手层流启动"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  useW,
			Confidence:    0.92,
			StopLossPct:   stopDist,
			TakeProfitPct: 0,
			Regime:        "FUSION_STAMP_LONG",
			Reason:        fmt.Sprintf("%s %s (RSI3=%.1f, FDim=%.2f, %s)", spec.Symbol, tag, rsi3, fDim28, exp3Dom),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "FUSION_STAMP_SHIELD", Reason: fmt.Sprintf("%s 港股抗高印花税现金护盾待机", spec.Symbol)}
}

// Mode 5: FX_DUAL_CARRY_SPRING — fuses FX convexity carry trend + low-DD rising spring + macro-extreme stop-hunt sweep.
func evalModeFXDualCarrySpring(
	spec SymbolFusionSpec, bars []types.Bar, closes []float64, rScale, curWeight float64,
	hmaFast []float64, emaMidVal, emaMacroVal, emaMacroPrev, sma5, rsi3, rsi4, atrVal, atrPct, downVol, er18, fDim28, skew20 float64,
	whipsawChop, vSqueezeClimax bool, exp3Mult float64, exp3Dom string,
) types.Signal {
	n := len(bars)
	cur := bars[n-1]
	price := cur.Close
	clv := barCLV(cur)
	hmaFastUp := hmaFast[n-1] > hmaFast[n-2]
	ema55 := indicators.EMA(closes, 55)
	ema120 := indicators.EMA(closes, 120)
	lag120 := n - 9
	if lag120 < 0 {
		lag120 = 0
	}
	ema120Val := ema120[n-1]
	ema120Prev := ema120[lag120]
	z20 := indicators.ZScore(closes, 20)

	stopDist := math.Max(0.012, atrPct*3.4)
	w := math.Min(0.48+rScale*0.42, math.Max(0.24, ((0.014+rScale*0.024)/stopDist)*exp3Mult))
	if spec.TargetDownVol > 0 && downVol > spec.TargetDownVol {
		w = math.Max(0.22, w*(spec.TargetDownVol/downVol))
	}
	pk18, tr18 := rollingPeakTrough(bars, 18)
	runATR := (pk18 - tr18) / atrVal
	ratchetMult := spec.BaseATRStopMult
	if runATR > 5.0 {
		ratchetMult = spec.RatchetTightMult
	} else if runATR > 2.8 {
		ratchetMult = spec.RatchetMidMult
	}
	fxMacroTrend := math.Abs(emaMidVal-emaMacroVal) >= 0.55*atrVal

	if curWeight > 0.01 {
		inTrend := fxMacroTrend && hmaFast[n-1] >= emaMidVal*0.992 && er18 >= 0.22
		if inTrend {
			if price < pk18-ratchetMult*atrVal || (hmaFast[n-1] < emaMidVal*0.992 && !hmaFastUp) {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_FX_RATCHET_LOCK", Reason: fmt.Sprintf("%s 外汇息差多头 %.2f×ATR 棘轮锁盈", spec.Symbol, ratchetMult)}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, ratchetMult*atrPct), Confidence: 0.76, Regime: "FUSION_FX_LONG_RIDE", Reason: fmt.Sprintf("%s 外汇多头棘轮追踪 (%.2f×ATR)", spec.Symbol, ratchetMult)}
		}
		if fxMacroTrend {
			if price > sma5 || rsi3 > 70 || price < ema120Val*0.945 {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_FX_SPRING_EXIT", Reason: fmt.Sprintf("%s 外汇顺势弹簧反弹落袋", spec.Symbol)}
			}
		} else {
			if price >= emaMacroVal || rsi4 > 68 || price < emaMacroVal-2.8*atrVal {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_FX_RANGE_EXIT", Reason: fmt.Sprintf("%s 外汇震荡反扫损均值回归落袋", spec.Symbol)}
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, ratchetMult*atrPct), Confidence: 0.72, Regime: "FUSION_FX_SPRING_HOLD", Reason: fmt.Sprintf("%s 外汇弹簧/震荡观察中", spec.Symbol)}
	}
	if curWeight < -0.01 {
		shortRatchet := ratchetMult
		if (emaMidVal-price)/atrVal > 3.8 || rsi4 < 16 {
			shortRatchet = 1.5
		}
		inBear := fxMacroTrend && hmaFast[n-1] <= emaMidVal*1.008 && er18 >= 0.22
		if inBear {
			if vSqueezeClimax || price > tr18+shortRatchet*atrVal || (hmaFast[n-1] > emaMidVal*1.008 && hmaFastUp) {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_FX_SHORT_LOCK", Reason: fmt.Sprintf("%s 外汇空头棘轮/V反回补", spec.Symbol)}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, shortRatchet*atrPct), Confidence: 0.76, Regime: "FUSION_FX_SHORT_RIDE", Reason: fmt.Sprintf("%s 外汇空头棘轮追踪", spec.Symbol)}
		}
		if vSqueezeClimax || price <= emaMacroVal || rsi4 < 32 || price > emaMacroVal+2.8*atrVal {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_FX_RANGE_COVER", Reason: fmt.Sprintf("%s 外汇极值反扫损空单回补", spec.Symbol)}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, shortRatchet*atrPct), Confidence: 0.72, Regime: "FUSION_FX_SHORT_HOLD", Reason: fmt.Sprintf("%s 外汇空单观察中", spec.Symbol)}
	}

	sweepLong := !fxMacroTrend && er18 < 0.28 && price <= emaMacroVal-1.20*atrVal && z20 < -1.50 && cur.Close > cur.Open && clv >= 0.58
	sweepShort := !fxMacroTrend && er18 < 0.28 && price >= emaMacroVal+1.20*atrVal && z20 > 1.50 && cur.Close < cur.Open && clv <= 0.42

	if whipsawChop && !sweepLong && !sweepShort {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.60, Regime: "FUSION_FX_CHOP_SHIELD", Reason: fmt.Sprintf("%s 外汇高波绞肉过滤待机", spec.Symbol)}
	}

	bullCarry := fxMacroTrend && price > emaMacroVal && emaMidVal >= emaMacroVal+0.55*atrVal && hmaFast[n-1] > emaMidVal && hmaFastUp && er18 >= spec.ERMin && fDim28 < 1.60 && skew20 >= spec.SkewMin
	bullSpring := fxMacroTrend && price > ema120Val*0.985 && ema55[n-1] >= ema120Val+0.45*atrVal && ema120Val > ema120Prev*1.0004 && rsi3 < spec.SpringRSI3
	bearCarry := fxMacroTrend && price < emaMacroVal && emaMidVal <= emaMacroVal-0.55*atrVal && hmaFast[n-1] < emaMidVal && !hmaFastUp && er18 >= spec.ERMin+0.01 && fDim28 < 1.58 && skew20 <= 0.94 && !vSqueezeClimax

	if bullCarry || bullSpring || sweepLong {
		useW := w
		tag := "息差凸性多头趋势"
		if sweepLong && !bullCarry && !bullSpring {
			useW = math.Max(0.22, w*0.70)
			tag = "极值假破反扫损做多"
		} else if !bullCarry {
			useW = math.Max(0.22, w*0.86)
			tag = "顺势极低回撤弹簧"
		}
		return types.Signal{
			Action:        "BUY",
			TargetWeight:  useW,
			Confidence:    0.90,
			StopLossPct:   stopDist,
			TakeProfitPct: 0,
			Regime:        "FUSION_FX_LONG",
			Reason:        fmt.Sprintf("%s %s (偏度=%.2f, ER=%.2f, Z=%.2f, %s)", spec.Symbol, tag, skew20, er18, z20, exp3Dom),
		}
	}
	if bearCarry || (sweepShort && !vSqueezeClimax) {
		useW := w * 0.90
		tag := "息差凸性空头趋势"
		if !bearCarry {
			useW = math.Max(0.22, w*0.70)
			tag = "极值假突破反扫损做空"
		}
		return types.Signal{
			Action:       "SHORT",
			TargetWeight: useW,
			Confidence:   0.89,
			StopLossPct:  stopDist,
			Regime:       "FUSION_FX_SHORT",
			Reason:       fmt.Sprintf("%s %s (偏度=%.2f, ER=%.2f, Z=%.2f)", spec.Symbol, tag, skew20, er18, z20),
		}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58, Regime: "FUSION_FX_SCAN", Reason: fmt.Sprintf("%s 外汇双模息差扫描待机", spec.Symbol)}
}

// GenerateSymbolFusedJSScript outputs a standalone, zero-reflection JS strategy file
// mirroring the exact 5-mode fusion logic calibrated to spec.
func GenerateSymbolFusedJSScript(spec SymbolFusionSpec) types.CustomScript {
	mode := spec.Mode
	if mode == "" {
		mode = ModeSqueezePulsePredator
	}
	genesStr := strings.Join(spec.FusedGenes, " · ")
	allowShortFlag := "false"
	if spec.AllowShortWaterfall {
		allowShortFlag = "true"
	}
	capBounceFlag := "false"
	if spec.AllowCapitulationBounce {
		capBounceFlag = "true"
	}
	isForex := "false"
	if spec.Market == types.MarketForex {
		isForex = "true"
	}
	scriptID := "fusion_" + strings.ToLower(strings.ReplaceAll(spec.Symbol, "/", ""))
	code := fmt.Sprintf(`// 【%s (%s) 专属 5 模基因融合王牌脚本】原型：%s | 模式：%s
// 推荐周期：%s | 融合基因：%s
// 说明：零依赖 ctx.bars/ctx.closes 切片反射，直接运行于池化 Goja 极速沙箱
function onBar(ctx) {
  if (ctx.barCount < 70) return { action: "HOLD", reason: "%s 基因融合预热中" };

  const cfg = {
    mode: %q,
    fastHMA: %d, slowHMA: %d, midEMA: %d, macroEMA: %d,
    erMin: %.3f, entropyCap: %.3f, whaleMin: %.3f, skewMin: %.2f,
    springRSI3: %.1f, minStopFloor: %.4f,
    baseMult: %.2f, midMult: %.2f, tightMult: %.2f,
    targetDownVol: %.2f, allowShort: %s, allowCapBounce: %s, isForex: %s
  };

  const hmaF = ctx.ta.hma(cfg.fastHMA);
  const hmaFPrev = ctx.ta.hmaAt(cfg.fastHMA, 1);
  const hmaS = ctx.ta.hma(cfg.slowHMA);
  const emaMid = ctx.ta.ema(cfg.midEMA);
  const emaMac = ctx.ta.ema(cfg.macroEMA);
  const emaMacPrev = ctx.ta.emaAt(cfg.macroEMA, 7);
  const sma5 = ctx.ta.sma(5);
  const rsi3 = ctx.ta.rsi(3);
  const rsi4 = ctx.ta.rsi(4);
  const atr14 = ctx.ta.atr(14);
  const atr4 = ctx.ta.atr(4);
  const atr35 = ctx.ta.atr(35);
  const er18 = ctx.ta.er(18);
  const fDim = ctx.ta.fractalDim(28);
  const skew = ctx.ta.skew(20);
  const dVol = ctx.ta.downsideVol(22);
  const uVol = ctx.ta.upsideVol(22);
  const z20 = ctx.ta.zscore(20);
  const whale = ctx.ta.whaleFlow(16);
  const pp = ctx.ta.pocketPivot(9);

  const atrFloor = cfg.isForex ? ctx.price * 0.0012 : ctx.price * 0.004;
  const atrVal = Math.max(atr14, atrFloor);
  const atrPct = atrVal / Math.max(ctx.price, 1e-9);
  const volShock = atr4 / Math.max(atr35, 1e-9);
  const prevHigh = ctx.prevHigh || ctx.high;
  const prevLow = ctx.prevLow || ctx.low;
  const prevClose = ctx.prevClose || ctx.price;
  const clv = (ctx.price - ctx.low) / Math.max(ctx.high - ctx.low, 1e-9);
  const hmaFUp = hmaF > hmaFPrev;
  const rScale = Math.max(0.15, Math.min(1.0, ctx.riskLevel / 100));
  const whipsaw = fDim > 1.66 && er18 < 0.16;
  const parabolicBlowoff = ((ctx.price - emaMid) / atrVal) > 4.5 && ctx.price < ctx.open && clv < 0.32;
  const vSqueeze = (((emaMid - ctx.price) / atrVal) > 3.8 || rsi4 < 16) && ctx.price > prevHigh && clv >= 0.64;

  // --- Mode 1: CONVEX_WHALE_RATCHET ---
  if (cfg.mode === "CONVEX_WHALE_RATCHET") {
    let w = 0.42 + rScale * 0.52;
    if (cfg.targetDownVol > 0 && dVol > cfg.targetDownVol) w *= cfg.targetDownVol / dVol;
    if (volShock > 2.15) w *= Math.max(0.42, 2.15 / volShock);
    w = Math.max(0.22, Math.min(0.94, w));
    const pk24 = ctx.ta.peakHigh(24), tr24 = ctx.ta.troughLow(24);
    const runATR = (pk24 - tr24) / atrVal;
    let mult = runATR > 5.0 ? 1.65 : (runATR > 2.8 ? cfg.midMult : cfg.baseMult);
    if (parabolicBlowoff || volShock > 2.25) mult = cfg.tightMult;
    const dHi12 = ctx.ta.highest(12), dLo12 = ctx.ta.lowest(12);
    if (ctx.positionWeight > 0.01) {
      if (hmaF >= emaMid * 0.992 || skew >= 0.92) {
        if (parabolicBlowoff || ctx.price < pk24 - mult * atrVal || (skew < 0.76 && !hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "凸性三阶棘轮锁盈" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, mult * atrPct), reason: "凸性右尾奔跑中" };
      }
      if (ctx.price > sma5 || rsi3 > 70 || ctx.price < pk24 - mult * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "弹簧均值落袋" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, mult * atrPct), reason: "弹簧待晋升观察" };
    }
    if (ctx.positionWeight < -0.01) {
      const sMult = (vSqueeze || ((emaMid - ctx.price) / atrVal) > 3.8) ? 1.35 : mult;
      if (vSqueeze || ctx.price > tr24 + sMult * atrVal || (skew > 1.25 && hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.89, reason: "空头凸性棘轮/V反锁利" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.02, sMult * atrPct), reason: "空头凸性追踪中" };
    }
    if (whipsaw) return { action: "HOLD", weight: 0, reason: "高波绞肉护盾待机" };
    const strictBull = ctx.price > emaMac * 0.985 && emaMid > emaMac && emaMac > emaMacPrev * 1.0004;
    if ((skew > cfg.skewMin && hmaFUp && ctx.price > dHi12) || (pp && whale > cfg.whaleMin && skew > cfg.skewMin - 0.05 && hmaFUp && ctx.price > emaMid) || (strictBull && rsi3 < cfg.springRSI3)) {
      return { action: "BUY", weight: w, confidence: 0.90, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 3.2), takeProfitPct: 0, reason: "%s 凸性巨鲸突破/弹簧买点" };
    }
    if (cfg.allowShort && skew < 0.80 && !hmaFUp && ctx.price < dLo12 && !vSqueeze) {
      return { action: "SHORT", weight: Math.min(0.80, w * 0.88), confidence: 0.87, stopLossPct: Math.max(0.026, atrPct * 2.7), reason: "%s 下行偏度坍塌做空" };
    }
    return { action: "HOLD", weight: 0, reason: "%s 凸性巨鲸扫描待机" };
  }

  // --- Mode 3: WHALE_ENTROPY_COMPOUNDER ---
  if (cfg.mode === "WHALE_ENTROPY_COMPOUNDER") {
    const ent = ctx.ta.entropy(22);
    const annVol = Math.max(0.08, Math.sqrt((dVol * dVol + uVol * uVol) * 0.5));
    const w = Math.min(0.44 + rScale * 0.50, Math.max(0.20, (0.115 + rScale * 0.165) / annVol));
    const blowoff = ((ctx.price - emaMid) / atrVal) > 4.8 && ctx.price < ctx.open && clv < 0.30;
    const crisisWf = ctx.price < emaMac * 0.96 && emaMid < emaMac * 0.995 && emaMac < emaMacPrev && dVol > uVol * 1.15;
    if (ctx.positionWeight > 0.01) {
      if (blowoff || whale < -0.14 || (ctx.price < emaMid && !hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "巨鲸派发/吹顶切回现金护盾" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, atrPct * cfg.baseMult), reason: "低熵巨鲸主升持有" };
    }
    if (ctx.positionWeight < -0.01) {
      if (vSqueeze || whale > -0.02 || ctx.price > emaMid || hmaFUp) return { action: "CLOSE", weight: 0, confidence: 0.89, reason: "抛压衰竭/V反逼空平空" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.6), reason: "低熵派发空头持有" };
    }
    const macroBull = ctx.price > emaMac * 0.985 && emaMid >= emaMac * 0.99;
    const dHi12 = ctx.ta.highest(12);
    const accum = ent < cfg.entropyCap && whale > cfg.whaleMin && hmaF >= hmaS * 0.995 && ctx.price > emaMid * 0.992 && hmaFUp;
    const ign = !whipsaw && macroBull && pp && whale > 0.05 && skew > cfg.skewMin && ctx.price > dHi12 && hmaFUp && ent < 0.955;
    if (ign || accum) return { action: "BUY", weight: ign ? Math.min(0.95, w * 1.08) : w, confidence: 0.90, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.8), takeProfitPct: 0, reason: ign ? "%s 巨鲸Pocket-Pivot凸性点火" : "%s 巨鲸低熵潜伏" };
    if (cfg.allowShort && !vSqueeze && ((ent < 0.885 && whale < -0.155 && ctx.price < emaMid && !hmaFUp) || (crisisWf && whale < -0.12))) {
      return { action: "SHORT", weight: Math.min(0.68, w * 0.84), confidence: 0.85, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.6), reason: "%s 巨鲸低熵派发做空" };
    }
    return { action: "HOLD", weight: 0, reason: "%s 巨鲸护盾观望" };
  }

  // --- Mode 4: STAMP_SHIELD_SPRING_WAVE ---
  if (cfg.mode === "STAMP_SHIELD_SPRING_WAVE") {
    const stopDist = Math.max(cfg.minStopFloor, atrPct * cfg.baseMult);
    const w = Math.min(0.46 + rScale * 0.36, Math.max(0.22, (0.015 + rScale * 0.019) / stopDist));
    const risingBull = ctx.price > emaMac * 0.982 && emaMid > emaMac && emaMac > emaMacPrev * 1.0004;
    const pk22 = ctx.ta.peakHigh(22);
    if (ctx.positionWeight > 0.01) {
      if (risingBull && hmaF > emaMid * 1.004 && fDim < 1.52 && er18 >= 0.25) {
        if (parabolicBlowoff || ctx.price < pk22 - cfg.baseMult * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "港股层流主升吊灯锁利" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: stopDist, reason: "港股层流持有" };
      }
      if (ctx.price > sma5 || rsi3 > 70 || ctx.price < emaMac * 0.945) return { action: "CLOSE", weight: 0, confidence: 0.92, reason: "港股弹簧反弹高胜率落袋" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: stopDist, reason: "港股弹簧等待回归SMA5" };
    }
    const spring = risingBull && rsi3 < cfg.springRSI3;
    const laminar = risingBull && hmaF > emaMid && hmaFUp && fDim < 1.50 && er18 >= cfg.erMin && whale > cfg.whaleMin;
    const deepV = cfg.allowCapBounce && z20 < -2.45 && rsi4 < 13.5 && ctx.price > prevHigh && ctx.price > ctx.open && clv >= 0.70;
    if (spring || laminar || deepV) return { action: "BUY", weight: deepV && !spring && !laminar ? Math.max(0.20, w * 0.55) : w, confidence: 0.92, stopLossPct: stopDist, takeProfitPct: 0, reason: "%s 港股抗印花税弹簧/层流" };
    return { action: "HOLD", weight: 0, reason: "%s 港股现金护盾待机" };
  }

  // --- Mode 5: FX_DUAL_CARRY_SPRING ---
  if (cfg.mode === "FX_DUAL_CARRY_SPRING") {
    const ema55 = ctx.ta.ema(55), ema120 = ctx.ta.ema(120), ema120Prev = ctx.ta.emaAt(120, 8);
    const stopDist = Math.max(0.012, atrPct * 3.4);
    let w = Math.min(0.48 + rScale * 0.42, Math.max(0.24, (0.014 + rScale * 0.024) / stopDist));
    if (cfg.targetDownVol > 0 && dVol > cfg.targetDownVol) w = Math.max(0.22, w * (cfg.targetDownVol / dVol));
    const pk18 = ctx.ta.peakHigh(18), tr18 = ctx.ta.troughLow(18);
    const runATR = (pk18 - tr18) / atrVal;
    const mult = runATR > 5.0 ? cfg.tightMult : (runATR > 2.8 ? cfg.midMult : cfg.baseMult);
    const fxMacroTrend = Math.abs(emaMid - emaMac) >= 0.55 * atrVal;
    if (ctx.positionWeight > 0.01) {
      if (fxMacroTrend && hmaF >= emaMid * 0.992 && er18 >= 0.22) {
        if (ctx.price < pk18 - mult * atrVal || (hmaF < emaMid * 0.992 && !hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇多头棘轮锁盈" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, mult * atrPct), reason: "外汇多头棘轮追踪" };
      }
      if (fxMacroTrend) {
        if (ctx.price > sma5 || rsi3 > 70 || ctx.price < ema120 * 0.945) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇顺势弹簧落袋" };
      } else {
        if (ctx.price >= emaMac || rsi4 > 68 || ctx.price < emaMac - 2.8 * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇震荡反扫损均值回归落袋" };
      }
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, mult * atrPct), reason: "外汇弹簧/震荡观察中" };
    }
    if (ctx.positionWeight < -0.01) {
      const sMult = (((emaMid - ctx.price) / atrVal) > 3.8 || rsi4 < 16) ? 1.5 : mult;
      if (fxMacroTrend && hmaF <= emaMid * 1.008 && er18 >= 0.22) {
        if (vSqueeze || ctx.price > tr18 + sMult * atrVal || (hmaF > emaMid * 1.008 && hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇空头棘轮/V反回补" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, sMult * atrPct), reason: "外汇空头棘轮追踪" };
      }
      if (vSqueeze || ctx.price <= emaMac || rsi4 < 32 || ctx.price > emaMac + 2.8 * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇极值反扫损空单回补" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, sMult * atrPct), reason: "外汇空单观察中" };
    }
    const sweepL = !fxMacroTrend && er18 < 0.28 && ctx.price <= emaMac - 1.20 * atrVal && z20 < -1.50 && ctx.price > ctx.open && clv >= 0.58;
    const sweepS = !fxMacroTrend && er18 < 0.28 && ctx.price >= emaMac + 1.20 * atrVal && z20 > 1.50 && ctx.price < ctx.open && clv <= 0.42;
    if (whipsaw && !sweepL && !sweepS) return { action: "HOLD", weight: 0, reason: "外汇绞肉过滤待机" };
    const bullCarry = fxMacroTrend && ctx.price > emaMac && emaMid >= emaMac + 0.55 * atrVal && hmaF > emaMid && hmaFUp && er18 >= cfg.erMin && fDim < 1.60 && skew >= cfg.skewMin;
    const bullSpring = fxMacroTrend && ctx.price > ema120 * 0.985 && ema55 >= ema120 + 0.45 * atrVal && ema120 > ema120Prev * 1.0004 && rsi3 < cfg.springRSI3;
    const bearCarry = fxMacroTrend && ctx.price < emaMac && emaMid <= emaMac - 0.55 * atrVal && hmaF < emaMid && !hmaFUp && er18 >= cfg.erMin + 0.01 && fDim < 1.58 && skew <= 0.94 && !vSqueeze;
    if (bullCarry || bullSpring || sweepL) return { action: "BUY", weight: bullCarry ? w : Math.max(0.22, w * 0.8), confidence: 0.90, stopLossPct: stopDist, takeProfitPct: 0, reason: "%s 外汇双模多头/弹簧" };
    if (bearCarry || (sweepS && !vSqueeze)) return { action: "SHORT", weight: bearCarry ? w * 0.9 : Math.max(0.22, w * 0.7), confidence: 0.89, stopLossPct: stopDist, reason: "%s 外汇双模空头/反扫损" };
    return { action: "HOLD", weight: 0, reason: "%s 外汇息差扫描待机" };
  }

  // --- Mode 2 (Default): SQUEEZE_PULSE_PREDATOR ---
  const hma14 = ctx.ta.hma(14), hma14Prev = ctx.ta.hmaAt(14, 1);
  const ema34 = ctx.ta.ema(34), vwap20 = ctx.ta.vwap(20);
  const ofi = ctx.ta.ofi(20), rsi14 = ctx.ta.rsi(14);
  let weight = 0.48 + rScale * 0.46;
  if (cfg.targetDownVol > 0 && dVol > cfg.targetDownVol) weight *= cfg.targetDownVol / dVol;
  if (volShock > 2.15) weight *= Math.max(0.45, 2.15 / volShock);
  weight = Math.max(0.24, Math.min(0.95, weight));
  const macroBull = ctx.price > emaMac * 0.985 && emaMid >= emaMac * 0.992 && emaMac >= emaMacPrev * 0.998;
  const crisisWf = ctx.price < emaMac * 0.96 && emaMid < emaMac * 0.995 && emaMac < emaMacPrev && dVol > uVol * 1.15;
  const capRev = cfg.allowCapBounce && (z20 < -2.1 || rsi4 < 16) && ctx.price > prevHigh && ctx.price > ctx.open && clv >= 0.65;
  const pk22 = ctx.ta.peakHigh(22), tr22 = ctx.ta.troughLow(22);
  const runATR = (pk22 - tr22) / atrVal;
  if (ctx.positionWeight > 0.01) {
    let mult = runATR > 3.2 ? cfg.midMult : cfg.baseMult;
    if (parabolicBlowoff || volShock > 2.25) mult = cfg.tightMult;
    if (parabolicBlowoff || ctx.price < pk22 - mult * atrVal || (crisisWf && ctx.price < prevLow) || ofi < -1.45) {
      if (cfg.allowShort && crisisWf && !vSqueeze) return { action: "SHORT", weight: Math.min(0.80, weight * 0.90), confidence: 0.91, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.5), reason: "危机瀑布反手做空" };
      return { action: "CLOSE", weight: 0, confidence: 0.91, reason: "变色龙棘轮锁利离场" };
    }
    if (hmaF < emaMid * 0.985 && ctx.price > sma5 && rsi4 > 70) return { action: "CLOSE", weight: 0, confidence: 0.89, reason: "V反衰竭反弹落袋" };
    return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.022, mult * atrPct), reason: "挤兑脉冲变色龙追踪" };
  }
  if (ctx.positionWeight < -0.01) {
    const sMult = (vSqueeze || ((emaMid - ctx.price) / atrVal) > 3.6 || rsi4 < 15) ? 1.35 : 2.9;
    if (vSqueeze || capRev || ctx.price > tr22 + sMult * atrVal || (hmaFUp && ctx.price > emaMid)) return { action: "CLOSE", weight: 0, confidence: 0.92, reason: "V反逼空/空头棘轮锁利" };
    return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.02, sMult * atrPct), reason: "危机瀑布空头追踪" };
  }
  if (whipsaw && !capRev) return { action: "HOLD", weight: 0, reason: "高波绞肉护盾拦截开仓" };
  const superT = macroBull && hmaF > emaMid && hmaFUp && er18 >= cfg.erMin && skew >= cfg.skewMin;
  const frontrun = !crisisWf && ctx.price > ema34 && hma14 > hma14Prev && ctx.price >= vwap20 && pp && ofi > 0.22 && er18 >= cfg.erMin && rsi14 < 78;
  const bullDip = macroBull && ((rsi4 < 25 && ctx.price >= prevClose) || rsi3 < cfg.springRSI3);
  if (superT || frontrun || bullDip || capRev) return { action: "BUY", weight: capRev && !macroBull ? Math.max(0.28, weight * 0.65) : weight, confidence: 0.92, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 3.2), takeProfitPct: 0, reason: "%s 挤兑脉冲多头买点" };
  if (cfg.allowShort && !vSqueeze && (crisisWf || (ctx.price < emaMid && !hmaFUp && er18 >= cfg.erMin + 0.02 && dVol > uVol * 1.10 && (ofi < -0.25 || ctx.price < vwap20)))) {
    return { action: "SHORT", weight: Math.min(0.80, weight * 0.90), confidence: 0.90, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.5), reason: "%s 危机瀑布双向空头" };
  }
  return { action: "HOLD", weight: 0, reason: "%s 挤兑脉冲扫描待机" };
}
`, spec.DisplayName, spec.Symbol, spec.ArchetypeLabel, mode, spec.RecommendedInterval, genesStr, spec.Symbol,
		mode,
		spec.FastHMA, spec.SlowHMA, spec.MidEMA, spec.MacroEMA,
		spec.ERMin, spec.EntropyCap, spec.WhaleMin, spec.SkewMin,
		spec.SpringRSI3, spec.MinStopFloor,
		spec.BaseATRStopMult, spec.RatchetMidMult, spec.RatchetTightMult,
		spec.TargetDownVol, allowShortFlag, capBounceFlag, isForex,
		spec.Symbol, spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol, spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol, spec.Symbol)

	return types.CustomScript{
		ID:          scriptID,
		Name:        spec.StrategyName,
		Language:    "js",
		RiskTier:    5,
		Description: fmt.Sprintf("基于【%s · %s】微结构 DNA 自动合成，融合基因：%s（推荐周期：%s）。", spec.ArchetypeLabel, mode, genesStr, spec.RecommendedInterval),
		Code:        code,
		UpdatedAt:   types.NowUnix(),
	}
}

// ResolveStrategyEvaluator unifies built-ins, custom JS scripts, and per-symbol fusion engines ("fusion:<sym>" or "symbol_apex_fusion").
func ResolveStrategyEvaluator(
	strategyID, symbol, displayName string,
	mkt types.MarketClass,
	bars []types.Bar,
	customScripts []types.CustomScript,
) (Evaluator, string, []string, string, error) {
	if strings.HasPrefix(strategyID, "fusion:") || strategyID == "symbol_apex_fusion" {
		targetSym := symbol
		if strings.HasPrefix(strategyID, "fusion:") {
			raw := strings.TrimPrefix(strategyID, "fusion:")
			if raw != "" {
				targetSym = raw
			}
		}
		spec := ResolveSymbolFusionSpec(targetSym, displayName, mkt, bars)
		ev := func(b []types.Bar, rl int, cw float64) types.Signal {
			return EvalSymbolApexFusion(spec, b, rl, cw)
		}
		return ev, spec.StrategyName, spec.FusedGenes, spec.ArchetypeLabel, nil
	}
	if strings.HasPrefix(strategyID, "custom:") {
		sid := strings.TrimPrefix(strategyID, "custom:")
		for _, sc := range customScripts {
			if sc.ID == sid {
				ev, err := BuildJSEvaluator(sc.Code)
				if err != nil {
					return nil, "", nil, "", err
				}
				return ev, sc.Name, nil, "", nil
			}
		}
		return nil, "", nil, "", fmt.Errorf("自定义脚本不存在: %s", sid)
	}
	builtin, ok := FindBuiltin(strategyID)
	if !ok {
		return nil, "", nil, "", fmt.Errorf("未知策略: %s", strategyID)
	}
	return builtin.Eval, builtin.Meta.Name, nil, "", nil
}

// ListFlagshipFusionSymbols returns all 23 pre-calibrated flagship symbols.
func ListFlagshipFusionSymbols() []SymbolFusionSpec {
	order := []string{
		"sh600519", "sz300750", "sz002594", "sh601318", "sh510300", "sz000858", "sz000001",
		"usNVDA", "usAAPL", "usMSFT", "usTSLA", "usQQQ",
		"hk00700", "hk09988", "hk03690",
		"XAUUSD", "EURUSD", "USDJPY", "GBPUSD",
		"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT",
	}
	out := make([]SymbolFusionSpec, 0, len(order))
	for _, s := range order {
		if sp, ok := flagshipFusionSpecs[strings.ToLower(s)]; ok {
			out = append(out, sp)
		}
	}
	return out
}
