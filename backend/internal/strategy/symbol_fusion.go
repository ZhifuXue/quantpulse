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
	ArchetypeCNDividendT1   SymbolArchetype = "CN_DIVIDEND_T1"
	ArchetypeUSHyperConvex  SymbolArchetype = "US_HYPER_CONVEX"
	ArchetypeUSCompounder   SymbolArchetype = "US_COMPOUNDER"
	ArchetypeHKSouthbound   SymbolArchetype = "HK_SOUTHBOUND"
	ArchetypeGoldMacroSweep SymbolArchetype = "GOLD_MACRO_SWEEP"
	ArchetypeFXCarryRange   SymbolArchetype = "FX_CARRY_RANGE"
	ArchetypeCryptoMajor247 SymbolArchetype = "CRYPTO_MAJOR_247"
	ArchetypeCryptoBeta247  SymbolArchetype = "CRYPTO_BETA_247"
)

// SymbolFusionSpec stores the empirically calibrated multi-specialist gene stack for one trading symbol.
type SymbolFusionSpec struct {
	Symbol                  string            `json:"symbol"`
	DisplayName             string            `json:"displayName"`
	Market                  types.MarketClass `json:"market"`
	Archetype               SymbolArchetype   `json:"archetype"`
	ArchetypeLabel          string            `json:"archetypeLabel"`
	Mode                    string            `json:"mode"`
	GeneStack               []string          `json:"geneStack"`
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

var geneDisplayLabels = map[string]string{
	"whale":          "巨鲸低熵潜伏",
	"sweep":          "反扫损弹簧猎手",
	"phase":          "分形层流相变",
	"convex":         "免Theta凸性棘轮",
	"squeeze":        "踏空挤兑抢跑",
	"pulse":          "双模态脉冲收割",
	"exp3":           "EXP3自进化多臂",
	"aggr_alpha":     "极端抗压变色龙",
	"low_dd_spring":  "极低回撤RSI3弹簧",
	"cn_t1_shield":   "A股T+1涨停护盾",
	"us_fx_compound": "跨周期趋势复利",
	"bear_phoenix":   "熊市浴火凤凰",
}

func geneLabels(stack []string) []string {
	out := make([]string, 0, len(stack)+1)
	for _, g := range stack {
		if lbl, ok := geneDisplayLabels[g]; ok {
			out = append(out, lbl)
		} else {
			out = append(out, g)
		}
	}
	out = append(out, "因果EXP3权重仲裁")
	return out
}

func defaultUniversalFusionSpec() SymbolFusionSpec {
	stack := []string{"aggr_alpha", "whale", "convex"}
	return SymbolFusionSpec{
		Symbol:                  "UNIVERSAL",
		DisplayName:             "全市场通用自适应",
		Market:                  types.MarketCrypto,
		Archetype:               ArchetypeCryptoBeta247,
		ArchetypeLabel:          "全市场通用多专家融合",
		Mode:                    stack[0],
		GeneStack:               stack,
		StrategyID:              "symbol_apex_fusion",
		StrategyName:            "一品种一策 · 全脚本基因融合终极王牌",
		RecommendedInterval:     "1d",
		FusedGenes:              geneLabels(stack),
		FastHMA:                 20,
		SlowHMA:                 46,
		MidEMA:                  50,
		MacroEMA:                110,
		ERMin:                   0.22,
		EntropyCap:              0.96,
		WhaleMin:                0.02,
		SkewMin:                 0.98,
		SpringRSI3:              18.0,
		MinStopFloor:            0.028,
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

func cnLimitUpPct(symbol string) float64 {
	low := strings.ToLower(strings.TrimSpace(symbol))
	switch {
	case strings.HasPrefix(low, "sz300"), strings.HasPrefix(low, "sz301"),
		strings.HasPrefix(low, "sh688"), strings.HasPrefix(low, "sh689"),
		strings.HasPrefix(low, "sh588"), strings.HasPrefix(low, "sz159915"), strings.HasPrefix(low, "sz159949"):
		return 0.20
	case strings.HasPrefix(low, "bj"):
		return 0.30
	default:
		return 0.10
	}
}

func isCNBroadETF(symbol string) bool {
	low := strings.ToLower(strings.TrimSpace(symbol))
	return strings.HasPrefix(low, "sh51") || strings.HasPrefix(low, "sh56") ||
		strings.HasPrefix(low, "sh58") || strings.HasPrefix(low, "sz15")
}

func archetypeShortLabel(a SymbolArchetype) string {
	switch a {
	case ArchetypeCNBluechipT1:
		return "A股蓝筹T+1凸性融合"
	case ArchetypeCNGrowthT1:
		return "A股高弹性T+1挤兑融合"
	case ArchetypeCNDividendT1:
		return "A股红利防御扫损弹簧"
	case ArchetypeUSHyperConvex:
		return "美股高凸性长波领航"
	case ArchetypeUSCompounder:
		return "美股稳健复利挤兑"
	case ArchetypeHKSouthbound:
		return "港股抗印花税弹簧融合"
	case ArchetypeGoldMacroSweep:
		return "黄金巨鲸低熵凸性"
	case ArchetypeFXCarryRange:
		return "外汇息差弹簧双模"
	case ArchetypeCryptoMajor247:
		return "加密龙头巨鲸双吃"
	case ArchetypeCryptoBeta247:
		return "高波公链脉冲双吃"
	default:
		return "多专家基因融合"
	}
}

func makeSpec(sym, name string, mkt types.MarketClass, arch SymbolArchetype, iv string, stack []string, cfg SymbolFusionSpec) SymbolFusionSpec {
	cfg.Symbol = sym
	cfg.DisplayName = name
	cfg.Market = mkt
	cfg.Archetype = arch
	cfg.ArchetypeLabel = archetypeShortLabel(arch)
	cfg.GeneStack = stack
	if len(stack) > 0 {
		cfg.Mode = stack[0]
	}
	cfg.StrategyID = "fusion:" + sym
	label := name
	if label == "" {
		label = sym
	}
	cfg.StrategyName = fmt.Sprintf("【%s 专属融合王牌】%s", label, cfg.ArchetypeLabel)
	cfg.RecommendedInterval = iv
	cfg.FusedGenes = geneLabels(stack)
	return cfg
}

var flagshipFusionSpecs = buildFlagshipFusionSpecs()

func buildFlagshipFusionSpecs() map[string]SymbolFusionSpec {
	m := make(map[string]SymbolFusionSpec, 32)
	add := func(sp SymbolFusionSpec) {
		m[strings.ToLower(sp.Symbol)] = sp
	}

	// --- 12 A-Share Flagships (Zero-VPN exact qfq 10-year + T+1 + ±10%/20% limit-up microstructure) ---
	add(makeSpec("sh600519", "贵州茅台", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "aggr_alpha", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.03, SkewMin: 1.10, SpringRSI3: 18.0,
			MinStopFloor: 0.026, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz300750", "宁德时代", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"aggr_alpha", "whale", "squeeze"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.0,
			MinStopFloor: 0.030, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz002594", "比亚迪", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"whale", "convex", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 48, MidEMA: 52, MacroEMA: 115,
			ERMin: 0.21, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.08, SpringRSI3: 17.5,
			MinStopFloor: 0.030, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh601318", "中国平安", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "whale", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.08, SpringRSI3: 17.5,
			MinStopFloor: 0.028, BaseATRStopMult: 3.5, RatchetMidMult: 2.30, RatchetTightMult: 1.30,
			TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh510300", "沪深300ETF", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "whale", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.5,
			MinStopFloor: 0.024, BaseATRStopMult: 3.5, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.34, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz159915", "创业板ETF", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"convex", "whale", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 18.0,
			MinStopFloor: 0.028, BaseATRStopMult: 3.6, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh588000", "科创50ETF", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"aggr_alpha", "whale", "squeeze"}, SymbolFusionSpec{
			FastHMA: 18, SlowHMA: 44, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.5,
			MinStopFloor: 0.028, BaseATRStopMult: 3.6, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh510500", "中证500ETF", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "whale", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 18.5,
			MinStopFloor: 0.025, BaseATRStopMult: 3.5, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.35, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh518880", "黄金ETF", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"whale", "convex", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 22, SlowHMA: 52, MidEMA: 50, MacroEMA: 115,
			ERMin: 0.19, EntropyCap: 0.95, WhaleMin: 0.025, SkewMin: 1.04, SpringRSI3: 18.0,
			MinStopFloor: 0.018, BaseATRStopMult: 3.2, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.30, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz000858", "五粮液", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "aggr_alpha", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 48, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.21, EntropyCap: 0.955, WhaleMin: 0.025, SkewMin: 0.98, SpringRSI3: 18.0,
			MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz000001", "平安银行", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"aggr_alpha", "convex", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.955, WhaleMin: 0.03, SkewMin: 1.08, SpringRSI3: 17.5,
			MinStopFloor: 0.026, BaseATRStopMult: 3.6, RatchetMidMult: 2.30, RatchetTightMult: 1.30,
			TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh600036", "招商银行", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "whale", "exp3"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 48, MidEMA: 52, MacroEMA: 115,
			ERMin: 0.21, EntropyCap: 0.955, WhaleMin: 0.025, SkewMin: 1.04, SpringRSI3: 18.0,
			MinStopFloor: 0.026, BaseATRStopMult: 3.5, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh601899", "紫金矿业", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"phase", "convex", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 18, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.025, SkewMin: 1.06, SpringRSI3: 17.5,
			MinStopFloor: 0.030, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.40, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz000333", "美的集团", types.MarketCNStock, ArchetypeCNBluechipT1, "1d",
		[]string{"convex", "whale", "exp3"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.95, WhaleMin: 0.025, SkewMin: 1.04, SpringRSI3: 18.0,
			MinStopFloor: 0.026, BaseATRStopMult: 3.5, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sh600900", "长江电力", types.MarketCNStock, ArchetypeCNDividendT1, "1d",
		[]string{"sweep", "low_dd_spring", "cn_t1_shield"}, SymbolFusionSpec{
			FastHMA: 22, SlowHMA: 52, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.21, EntropyCap: 0.95, WhaleMin: 0.025, SkewMin: 1.00, SpringRSI3: 18.0,
			MinStopFloor: 0.024, BaseATRStopMult: 3.4, RatchetMidMult: 2.25, RatchetTightMult: 1.30,
			TargetDownVol: 0.30, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("sz300059", "东方财富", types.MarketCNStock, ArchetypeCNGrowthT1, "1d",
		[]string{"whale", "convex", "exp3"}, SymbolFusionSpec{
			FastHMA: 18, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.025, SkewMin: 1.06, SpringRSI3: 17.5,
			MinStopFloor: 0.032, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.40, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))

	// --- 5 US Flagships ---
	add(makeSpec("usNVDA", "英伟达 NVDA", types.MarketUSStock, ArchetypeUSHyperConvex, "1d",
		[]string{"aggr_alpha", "us_fx_compound", "squeeze"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 48, MidEMA: 60, MacroEMA: 120,
			ERMin: 0.22, EntropyCap: 0.975, WhaleMin: 0.015, SkewMin: 1.00, SpringRSI3: 19.0,
			MinStopFloor: 0.032, BaseATRStopMult: 3.8, RatchetMidMult: 2.40, RatchetTightMult: 1.30,
			TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("usAAPL", "苹果 AAPL", types.MarketUSStock, ArchetypeUSCompounder, "1d",
		[]string{"squeeze", "us_fx_compound", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 48, MidEMA: 60, MacroEMA: 120,
			ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 19.0,
			MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("usMSFT", "微软 MSFT", types.MarketUSStock, ArchetypeUSCompounder, "1d",
		[]string{"aggr_alpha", "us_fx_compound", "phase"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 48, MidEMA: 60, MacroEMA: 120,
			ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 19.0,
			MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("usTSLA", "特斯拉 TSLA", types.MarketUSStock, ArchetypeUSHyperConvex, "1d",
		[]string{"convex", "aggr_alpha", "squeeze"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 48, MidEMA: 50, MacroEMA: 115,
			ERMin: 0.20, EntropyCap: 0.97, WhaleMin: 0.02, SkewMin: 1.10, SpringRSI3: 18.0,
			MinStopFloor: 0.032, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("usQQQ", "纳指100 ETF", types.MarketUSStock, ArchetypeUSCompounder, "1d",
		[]string{"phase", "us_fx_compound", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 48, MidEMA: 55, MacroEMA: 115,
			ERMin: 0.21, EntropyCap: 0.965, WhaleMin: 0.015, SkewMin: 1.00, SpringRSI3: 19.5,
			MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))

	// --- 3 HK Flagships ---
	add(makeSpec("hk00700", "腾讯控股", types.MarketHKStock, ArchetypeHKSouthbound, "1d",
		[]string{"low_dd_spring", "sweep", "phase"}, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 52, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.24, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 18.0,
			MinStopFloor: 0.036, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.36, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("hk09988", "阿里巴巴", types.MarketHKStock, ArchetypeHKSouthbound, "1d",
		[]string{"low_dd_spring", "phase", "whale"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 54, MidEMA: 55, MacroEMA: 120,
			ERMin: 0.27, EntropyCap: 0.94, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 15.5,
			MinStopFloor: 0.036, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.36, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))
	add(makeSpec("hk03690", "美团", types.MarketHKStock, ArchetypeHKSouthbound, "1d",
		[]string{"aggr_alpha", "squeeze", "convex"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.5,
			MinStopFloor: 0.032, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
		}))

	// --- 4 FX & Gold Flagships ---
	add(makeSpec("XAUUSD", "现货黄金 XAU/USD", types.MarketForex, ArchetypeGoldMacroSweep, "1d",
		[]string{"whale", "convex", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.08, SpringRSI3: 18.0,
			MinStopFloor: 0.015, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.30, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("EURUSD", "欧元/美元 EUR/USD", types.MarketForex, ArchetypeFXCarryRange, "1d",
		[]string{"us_fx_compound", "low_dd_spring", "convex"}, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
			ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
			MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
			TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("USDJPY", "美元/日元 USD/JPY", types.MarketForex, ArchetypeFXCarryRange, "1d",
		[]string{"us_fx_compound", "convex", "low_dd_spring"}, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
			ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
			MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
			TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("GBPUSD", "英镑/美元 GBP/USD", types.MarketForex, ArchetypeFXCarryRange, "1d",
		[]string{"us_fx_compound", "low_dd_spring", "convex"}, SymbolFusionSpec{
			FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
			ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
			MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
			TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))

	// --- 4 Crypto Flagships ---
	add(makeSpec("BTCUSDT", "比特币 BTC/USDT", types.MarketCrypto, ArchetypeCryptoMajor247, "1d",
		[]string{"whale", "aggr_alpha", "convex"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.08, SpringRSI3: 18.0,
			MinStopFloor: 0.030, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.45, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("ETHUSDT", "以太坊 ETH/USDT", types.MarketCrypto, ArchetypeCryptoBeta247, "1d",
		[]string{"squeeze", "aggr_alpha", "whale"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
			MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("SOLUSDT", "Solana SOL/USDT", types.MarketCrypto, ArchetypeCryptoBeta247, "1d",
		[]string{"aggr_alpha", "pulse", "squeeze"}, SymbolFusionSpec{
			FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
			ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
			MinStopFloor: 0.030, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
			TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))
	add(makeSpec("BNBUSDT", "币安币 BNB/USDT", types.MarketCrypto, ArchetypeCryptoMajor247, "1d",
		[]string{"whale", "convex", "aggr_alpha"}, SymbolFusionSpec{
			FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
			ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.08, SpringRSI3: 18.0,
			MinStopFloor: 0.030, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
			TargetDownVol: 0.45, EnableTrendReentry: false, AllowShortWaterfall: true, AllowCapitulationBounce: true,
		}))

	return m
}

// ResolveSymbolFusionSpec returns the dedicated calibrated DNA spec for any of the 28 flagship symbols,
// or causally synthesizes an archetype-calibrated GeneStack spec for any unknown custom ticker.
func ResolveSymbolFusionSpec(symbol, displayName string, mkt types.MarketClass, bars []types.Bar) SymbolFusionSpec {
	canon := canonicalFusionSymbol(symbol, mkt)
	if sp, ok := flagshipFusionSpecs[strings.ToLower(canon)]; ok {
		if displayName != "" && displayName != symbol {
			sp.DisplayName = displayName
		}
		return sp
	}

	avgATR := 0.020
	skewVal := 1.00
	erVal := 0.23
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
		erVal = indicators.KaufmanER(closes, 18)
	}

	low := strings.ToLower(canon)
	switch mkt {
	case types.MarketCNStock:
		isCNETF := strings.HasPrefix(low, "sh51") || strings.HasPrefix(low, "sh56") || strings.HasPrefix(low, "sh58") || strings.HasPrefix(low, "sz15")
		if isCNETF {
			return makeSpec(canon, displayName, mkt, ArchetypeCNBluechipT1, "1d",
				[]string{"convex", "whale", "exp3"}, SymbolFusionSpec{
					FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
					ERMin: 0.20, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 18.0,
					MinStopFloor: 0.025, BaseATRStopMult: 3.5, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
					TargetDownVol: 0.36, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
				})
		}
		if strings.HasPrefix(low, "sz300") || strings.HasPrefix(low, "sz301") || strings.HasPrefix(low, "sh688") || strings.HasPrefix(low, "bj") {
			return makeSpec(canon, displayName, mkt, ArchetypeCNGrowthT1, "1d",
				[]string{"aggr_alpha", "convex", "whale"}, SymbolFusionSpec{
					FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
					ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 18.0,
					MinStopFloor: 0.030, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
					TargetDownVol: 0.40, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
				})
		}
		if skewVal >= 1.06 && erVal >= 0.22 {
			return makeSpec(canon, displayName, mkt, ArchetypeCNBluechipT1, "1d",
				[]string{"convex", "exp3", "whale"}, SymbolFusionSpec{
					FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
					ERMin: 0.21, EntropyCap: 0.96, WhaleMin: 0.025, SkewMin: 1.06, SpringRSI3: 18.0,
					MinStopFloor: 0.026, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
					TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
				})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeCNBluechipT1, "1d",
			[]string{"convex", "whale", "exp3"}, SymbolFusionSpec{
				FastHMA: 20, SlowHMA: 50, MidEMA: 55, MacroEMA: 120,
				ERMin: 0.21, EntropyCap: 0.955, WhaleMin: 0.025, SkewMin: 1.04, SpringRSI3: 18.0,
				MinStopFloor: 0.026, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
				TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
			})
	case types.MarketUSStock:
		if avgATR >= 0.026 {
			return makeSpec(canon, displayName, mkt, ArchetypeUSHyperConvex, "1d",
				[]string{"us_fx_compound", "aggr_alpha", "squeeze"}, SymbolFusionSpec{
					FastHMA: 24, SlowHMA: 48, MidEMA: 60, MacroEMA: 120,
					ERMin: 0.22, EntropyCap: 0.975, WhaleMin: 0.015, SkewMin: 1.00, SpringRSI3: 19.0,
					MinStopFloor: 0.030, BaseATRStopMult: 3.8, RatchetMidMult: 2.40, RatchetTightMult: 1.30,
					TargetDownVol: 0.42, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
				})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeUSCompounder, "1d",
			[]string{"squeeze", "us_fx_compound", "aggr_alpha"}, SymbolFusionSpec{
				FastHMA: 24, SlowHMA: 48, MidEMA: 60, MacroEMA: 120,
				ERMin: 0.22, EntropyCap: 0.965, WhaleMin: 0.02, SkewMin: 1.00, SpringRSI3: 19.0,
				MinStopFloor: 0.026, BaseATRStopMult: 3.8, RatchetMidMult: 2.35, RatchetTightMult: 1.30,
				TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: false, AllowCapitulationBounce: true,
			})
	case types.MarketHKStock:
		return makeSpec(canon, displayName, mkt, ArchetypeHKSouthbound, "1d",
			[]string{"low_dd_spring", "aggr_alpha", "sweep"}, SymbolFusionSpec{
				FastHMA: 24, SlowHMA: 52, MidEMA: 55, MacroEMA: 120,
				ERMin: 0.24, EntropyCap: 0.95, WhaleMin: 0.03, SkewMin: 1.00, SpringRSI3: 18.0,
				MinStopFloor: 0.036, BaseATRStopMult: 3.6, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
				TargetDownVol: 0.36, EnableTrendReentry: false, AllowShortWaterfall: false, AllowCapitulationBounce: true,
			})
	case types.MarketForex:
		if strings.Contains(strings.ToUpper(canon), "XAU") || strings.Contains(strings.ToUpper(canon), "GOLD") || avgATR >= 0.0085 {
			return makeSpec(canon, displayName, mkt, ArchetypeGoldMacroSweep, "1d",
				[]string{"whale", "convex", "us_fx_compound"}, SymbolFusionSpec{
					FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
					ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.08, SpringRSI3: 18.0,
					MinStopFloor: 0.015, BaseATRStopMult: 2.9, RatchetMidMult: 2.35, RatchetTightMult: 1.35,
					TargetDownVol: 0.30, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
				})
		}
		return makeSpec(canon, displayName, mkt, ArchetypeFXCarryRange, "1d",
			[]string{"us_fx_compound", "low_dd_spring", "convex"}, SymbolFusionSpec{
				FastHMA: 26, SlowHMA: 55, MidEMA: 70, MacroEMA: 135,
				ERMin: 0.24, EntropyCap: 0.97, WhaleMin: 0.01, SkewMin: 1.02, SpringRSI3: 17.5,
				MinStopFloor: 0.010, BaseATRStopMult: 3.5, RatchetMidMult: 2.6, RatchetTightMult: 1.85,
				TargetDownVol: 0.35, EnableTrendReentry: false, EnableRangeSweepBiDir: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
			})
	default: // Crypto
		if avgATR >= 0.042 {
			return makeSpec(canon, displayName, types.MarketCrypto, ArchetypeCryptoBeta247, "1d",
				[]string{"aggr_alpha", "pulse", "squeeze"}, SymbolFusionSpec{
					FastHMA: 20, SlowHMA: 46, MidEMA: 50, MacroEMA: 110,
					ERMin: 0.22, EntropyCap: 0.955, WhaleMin: 0.02, SkewMin: 0.98, SpringRSI3: 17.0,
					MinStopFloor: 0.028, BaseATRStopMult: 3.8, RatchetMidMult: 2.30, RatchetTightMult: 1.25,
					TargetDownVol: 0.38, EnableTrendReentry: true, AllowShortWaterfall: true, AllowCapitulationBounce: true,
				})
		}
		return makeSpec(canon, displayName, types.MarketCrypto, ArchetypeCryptoMajor247, "1d",
			[]string{"whale", "aggr_alpha", "convex"}, SymbolFusionSpec{
				FastHMA: 24, SlowHMA: 55, MidEMA: 45, MacroEMA: 110,
				ERMin: 0.20, EntropyCap: 0.94, WhaleMin: 0.038, SkewMin: 1.08, SpringRSI3: 18.0,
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

// --- Native Specialist Engines complementing the 7 built-in evaluators ---

func evalSpecialistAggrAlpha(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 75 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	rScale := math.Max(0.2, math.Min(1.0, float64(riskLevel)/100.0))
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLV(cur)

	ema50 := indicators.EMA(closes, 50)
	ema110 := indicators.EMA(closes, 110)
	lag := n - 8
	if lag < 0 {
		lag = 0
	}
	hma20 := indicators.HMA(closes, 20)
	sma5 := indicators.SMA(closes, 5)
	rsi4 := indicators.RSI(closes, 4)
	z20 := indicators.ZScore(closes, 20)
	er18 := indicators.KaufmanER(closes, 18)
	fDim := indicators.SevcikFractalDim(closes, 28)
	skew := indicators.SemivarianceSkew(closes, 20)
	dVol := indicators.DownsideVol(closes, 22, 252)
	uVol := indicators.UpsideVol(closes, 22, 252)
	atr4 := indicators.ATR(bars, 4)
	atr14 := indicators.ATR(bars, 14)
	atr35 := indicators.ATR(bars, 35)
	atrVal := math.Max(atr14[n-1], price*0.004)
	atrPct := atrVal / math.Max(price, 1e-8)
	volShock := atr4[n-1] / math.Max(atr35[n-1], 1e-8)

	weight := 0.50 + rScale*0.44
	if dVol > 0.38 {
		weight *= 0.38 / dVol
	}
	if volShock > 2.15 {
		weight *= math.Max(0.45, 2.15/volShock)
	}
	weight = math.Min(0.95, math.Max(0.24, weight))

	whipsawChop := fDim > 1.66 && er18 < 0.16
	macroBull := price > ema110[n-1]*0.985 && ema50[n-1] >= ema110[n-1]*0.992 && ema110[n-1] >= ema110[lag]*0.998
	crisisWaterfall := price < ema110[n-1]*0.96 && ema50[n-1] < ema110[n-1]*0.995 && ema110[n-1] < ema110[lag] && dVol > uVol*1.15
	capitulationRev := (z20 < -2.1 || rsi4[n-1] < 16) && cur.Close > prev.High && cur.Close > cur.Open && clv >= 0.65
	parabolicBlowoff := (price-ema50[n-1])/atrVal > 4.5 && cur.Close < cur.Open && clv < 0.32
	vSqueezeClimax := ((ema50[n-1]-price)/atrVal > 3.8 || rsi4[n-1] < 16) && cur.Close > prev.High && clv >= 0.64

	pk22, tr22 := rollingPeakTrough(bars, 22)
	runATR := (pk22 - tr22) / atrVal

	if curWeight > 0.01 {
		mult := 3.8
		if runATR > 3.2 {
			mult = 2.3
		}
		if parabolicBlowoff || volShock > 2.25 {
			mult = 1.25
		}
		// Dip-Safe Chandelier: if holding a pullback dip below SMA5 inside healthy macro bull, avoid T+1 shakeout
		dipRecoveryHold := !parabolicBlowoff && !crisisWaterfall && price < sma5[n-1] && (pk22-price) > 2.0*atrVal && price > ema110[n-1]*0.93
		if !dipRecoveryHold && (parabolicBlowoff || price < pk22-mult*atrVal || (crisisWaterfall && cur.Close < prev.Low)) {
			if spec.AllowShortWaterfall && crisisWaterfall && !vSqueezeClimax {
				return types.Signal{Action: "SHORT", TargetWeight: math.Min(0.80, weight*0.90), Confidence: 0.91, StopLossPct: math.Max(0.025, atrPct*2.5), Reason: "极端抗压变色龙瀑布反手"}
			}
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.91, Reason: "极端抗压变色龙棘轮锁利"}
		}
		if hma20[n-1] < ema50[n-1]*0.985 && price > sma5[n-1] && rsi4[n-1] > 70 {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.89, Reason: "V反衰竭落袋"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.022, mult*atrPct), Confidence: 0.78}
	}
	if curWeight < -0.01 {
		sMult := 2.9
		if vSqueezeClimax || (ema50[n-1]-price)/atrVal > 3.6 || rsi4[n-1] < 15 {
			sMult = 1.35
		}
		if vSqueezeClimax || price > tr22+sMult*atrVal || (hma20[n-1] > hma20[n-2] && price > ema50[n-1]) {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.92}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.02, sMult*atrPct), Confidence: 0.74}
	}
	if whipsawChop && !capitulationRev {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.60}
	}
	superTrend := macroBull && hma20[n-1] > ema50[n-1] && hma20[n-1] > hma20[n-2] && er18 >= 0.22 && skew >= 0.98
	bullDip := macroBull && rsi4[n-1] < 26 && cur.Close >= prev.Close
	if superTrend || bullDip || capitulationRev {
		wUse := weight
		if capitulationRev && !macroBull {
			wUse = math.Max(0.28, weight*0.65)
		}
		return types.Signal{Action: "BUY", TargetWeight: wUse, Confidence: 0.92, StopLossPct: math.Max(0.032, atrPct*3.2), Reason: "极端抗压变色龙主升/V反买点"}
	}
	if spec.AllowShortWaterfall && (crisisWaterfall || (price < ema50[n-1] && hma20[n-1] < hma20[n-2] && er18 >= 0.24 && dVol > uVol*1.1)) && !vSqueezeClimax {
		return types.Signal{Action: "SHORT", TargetWeight: math.Min(0.80, weight*0.90), Confidence: 0.90, StopLossPct: math.Max(0.025, atrPct*2.5), Reason: "极端抗压危机瀑布做空"}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58}
}

func evalSpecialistLowDDSpring(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 65 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	rScale := math.Max(0.1, math.Min(1.0, float64(riskLevel)/100.0))
	closes := indicators.Closes(bars)
	price := closes[n-1]
	ema55 := indicators.EMA(closes, 55)
	ema120 := indicators.EMA(closes, 120)
	lag := n - 9
	if lag < 0 {
		lag = 0
	}
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	atr14 := indicators.ATR(bars, 14)
	atrPct := atr14[n-1] / math.Max(price, 1e-8)

	stopDist := math.Max(0.036, atrPct*3.6)
	if spec.Market == types.MarketForex {
		stopDist = math.Max(0.012, atrPct*3.2)
	}
	weight := math.Min(0.45+rScale*0.35, math.Max(0.22, (0.014+rScale*0.018)/stopDist))

	if curWeight > 0.01 {
		stopFloorHit := price < ema120[n-1]*0.945
		if spec.Market == types.MarketForex {
			stopFloorHit = price < ema120[n-1]-2.6*atr14[n-1]
		}
		if price > sma5[n-1] || rsi3[n-1] > 70 || stopFloorHit {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.92, Reason: "极低回撤弹簧落袋"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.78}
	}
	risingBull := price > ema120[n-1]*0.98 && ema55[n-1] > ema120[n-1] && ema120[n-1] > ema120[lag]*1.0005
	if spec.Market == types.MarketForex {
		risingBull = price >= ema120[n-1]-1.2*atr14[n-1] && ema55[n-1] >= ema120[n-1]+0.55*atr14[n-1] && ema120[n-1] >= ema120[lag]+0.20*atr14[n-1]
	}
	if risingBull && rsi3[n-1] < spec.SpringRSI3 {
		return types.Signal{Action: "BUY", TargetWeight: weight, Confidence: 0.92, StopLossPct: stopDist, Reason: fmt.Sprintf("极低回撤RSI3弹簧(%.1f)", rsi3[n-1])}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58}
}

func evalSpecialistCNT1Shield(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	rScale := math.Max(0.1, math.Min(1.0, float64(riskLevel)/100.0))
	closes := indicators.Closes(bars)
	price := closes[n-1]
	prevClose := closes[n-2]
	ema55 := indicators.EMA(closes, 55)
	ema65 := indicators.EMA(closes, 65)
	ema120 := indicators.EMA(closes, 120)
	lag := n - 7
	if lag < 0 {
		lag = 0
	}
	hma26 := indicators.HMA(closes, 26)
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi14 := indicators.RSI(closes, 14)
	er18 := indicators.KaufmanER(closes, 18)
	whale16 := indicators.StealthWhaleFlow(bars, 16)
	atr14 := indicators.ATR(bars, 14)
	atrVal := math.Max(atr14[n-1], price*0.004)
	atrPct := atrVal / math.Max(price, 1e-8)

	stopDist := math.Max(0.036, atrPct*3.5)
	weight := math.Min(0.45+rScale*0.42, math.Max(0.22, (0.015+rScale*0.022)/stopDist))
	macroBull := price > ema120[n-1]*0.985 && ema55[n-1] >= ema120[n-1]*0.996 && ema120[n-1] >= ema120[lag]*0.999
	limitPct := cnLimitUpPct(spec.Symbol)
	gain := 0.0
	if prevClose > 0 {
		gain = (price - prevClose) / prevClose
	}

	if curWeight > 0.01 {
		pk22, _ := rollingPeakTrough(bars, 22)
		if hma26[n-1] >= ema65[n-1]*0.994 && price >= pk22-2.2*atrVal {
			if price < pk22-3.6*atrVal || (rsi14[n-1] > 82 && bars[n-1].Close < bars[n-1].Open) {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Reason: "A股T+1宽吊灯锁利"}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.78}
		}
		if price > sma5[n-1] || rsi3[n-1] > 72 || price < ema120[n-1]*0.95 {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Reason: "A股T+1弹簧落袋"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.74}
	}

	trendWave := macroBull && hma26[n-1] > ema65[n-1] && hma26[n-1] > hma26[n-2] && er18 >= 0.24 && whale16 > 0 && rsi14[n-1] < 72 && gain < limitPct*0.75
	dipSpring := macroBull && rsi3[n-1] < 14.0+rScale*5.0
	if trendWave || dipSpring {
		wUse := weight
		if dipSpring && !trendWave {
			wUse *= 0.85
		}
		return types.Signal{Action: "BUY", TargetWeight: wUse, Confidence: 0.90, StopLossPct: stopDist, Reason: "A股T+1护盾层流/弹簧买点"}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58}
}

func evalSpecialistUSFXCompound(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	if spec.Market == types.MarketForex {
		return evalFXDualCarrySpring(spec, bars, riskLevel, curWeight)
	}
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	rScale := math.Max(0.1, math.Min(1.0, float64(riskLevel)/100.0))
	closes := indicators.Closes(bars)
	price := closes[n-1]
	ema60 := indicators.EMA(closes, 60)
	ema120 := indicators.EMA(closes, 120)
	lag := n - 8
	if lag < 0 {
		lag = 0
	}
	hma24 := indicators.HMA(closes, 24)
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi14 := indicators.RSI(closes, 14)
	er18 := indicators.KaufmanER(closes, 18)
	skew := indicators.SemivarianceSkew(closes, 20)
	atr14 := indicators.ATR(bars, 14)
	atrVal := math.Max(atr14[n-1], price*0.004)
	atrPct := atrVal / math.Max(price, 1e-8)

	stopDist := math.Max(0.038, atrPct*3.8)
	weight := math.Min(0.48+rScale*0.42, math.Max(0.25, (0.018+rScale*0.024)/stopDist))
	macroBull := price > ema120[n-1]*0.98 && ema60[n-1] >= ema120[n-1]*0.992 && ema120[n-1] >= ema120[lag]*0.998

	if curWeight > 0.01 {
		pk22, _ := rollingPeakTrough(bars, 22)
		if hma24[n-1] >= ema60[n-1]*0.992 {
			if price < pk22-3.8*atrVal {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Reason: "美股长波3.8×ATR吊灯锁盈"}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.80}
		}
		if price > sma5[n-1] || rsi3[n-1] > 72 || price < ema120[n-1]*0.95 {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Reason: "美股回踩弹簧落袋"}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: stopDist, Confidence: 0.74}
	}
	waveEntry := macroBull && hma24[n-1] > ema60[n-1] && hma24[n-1] > hma24[n-2] && er18 >= 0.22 && skew >= 1.00 && rsi14[n-1] < 74
	dipEntry := macroBull && rsi3[n-1] < 16.0+rScale*6.0
	if waveEntry || dipEntry {
		wUse := weight
		if dipEntry && !waveEntry {
			wUse *= 0.85
		}
		return types.Signal{Action: "BUY", TargetWeight: wUse, Confidence: 0.90, StopLossPct: stopDist, Reason: "跨周期长波主升/回踩狙击"}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58}
}

func evalFXDualCarrySpring(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	rScale := math.Max(0.1, math.Min(1.0, float64(riskLevel)/100.0))
	closes := indicators.Closes(bars)
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLV(cur)

	hma26 := indicators.HMA(closes, 26)
	hma26Up := hma26[n-1] > hma26[n-2]
	ema55 := indicators.EMA(closes, 55)
	ema70 := indicators.EMA(closes, 70)
	ema120 := indicators.EMA(closes, 120)
	ema135 := indicators.EMA(closes, 135)
	lag120 := n - 9
	if lag120 < 0 {
		lag120 = 0
	}
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi4 := indicators.RSI(closes, 4)
	er18 := indicators.KaufmanER(closes, 18)
	fDim28 := indicators.SevcikFractalDim(closes, 28)
	skew20 := indicators.SemivarianceSkew(closes, 20)
	dVol := indicators.DownsideVol(closes, 22, 252)
	z20 := indicators.ZScore(closes, 20)
	atr14 := indicators.ATR(bars, 14)
	atrVal := math.Max(atr14[n-1], price*0.0012)
	atrPct := atrVal / math.Max(price, 1e-8)

	stopDist := math.Max(0.012, atrPct*3.4)
	pk18, tr18 := rollingPeakTrough(bars, 18)
	runATR := (pk18 - tr18) / atrVal
	ratchetMult := 3.5
	if runATR > 5.0 {
		ratchetMult = 1.85
	} else if runATR > 2.8 {
		ratchetMult = 2.6
	}
	vSqueeze := ((ema70[n-1]-price)/atrVal > 3.8 || rsi4[n-1] < 16) && cur.Close > prev.High && clv >= 0.62
	macroUp := ema70[n-1] >= ema135[n-1]+0.42*atrVal
	macroDown := ema70[n-1] <= ema135[n-1]-0.42*atrVal
	fxMacroTrend := macroUp || macroDown

	if curWeight > 0.01 {
		if macroUp {
			if price < pk18-ratchetMult*atrVal || (hma26[n-1] < ema70[n-1]*0.995 && !hma26Up) {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Reason: "外汇息差多头棘轮锁盈"}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, ratchetMult*atrPct), Confidence: 0.78}
		}
		if fxMacroTrend {
			if price > sma5[n-1] || rsi3[n-1] > 70 || price < ema120[n-1]*0.945 {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90}
			}
		} else {
			if price >= ema135[n-1] || rsi4[n-1] > 68 || price < ema135[n-1]-2.8*atrVal {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90}
			}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, ratchetMult*atrPct), Confidence: 0.72}
	}
	if curWeight < -0.01 {
		shortRatchet := ratchetMult
		if (ema70[n-1]-price)/atrVal > 3.8 || rsi4[n-1] < 16 {
			shortRatchet = 1.5
		}
		if macroDown {
			if vSqueeze || price > tr18+shortRatchet*atrVal || (hma26[n-1] > ema70[n-1]*1.005 && hma26Up) {
				return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90}
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, shortRatchet*atrPct), Confidence: 0.78}
		}
		if vSqueeze || price <= ema135[n-1] || rsi4[n-1] < 32 || price > ema135[n-1]+2.8*atrVal {
			return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90}
		}
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: math.Max(0.01, shortRatchet*atrPct), Confidence: 0.72}
	}

	sweepL := !fxMacroTrend && er18 < 0.30 && price <= ema135[n-1]-1.05*atrVal && z20 <= -1.38 && cur.Close > cur.Open && clv >= 0.56
	sweepS := !fxMacroTrend && er18 < 0.30 && price >= ema135[n-1]+1.05*atrVal && z20 >= 1.38 && cur.Close < cur.Open && clv <= 0.44
	if fDim28 > 1.66 && er18 < 0.16 && !sweepL && !sweepS {
		return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.60}
	}
	wCarry := math.Min(0.62+rScale*0.32, math.Max(0.28, (0.018+rScale*0.032)/stopDist))
	if dVol > 0.35 {
		wCarry = math.Max(0.24, wCarry*(0.35/dVol))
	}
	bullCarry := macroUp && price > ema135[n-1] && hma26[n-1] > ema70[n-1] && hma26Up && er18 >= 0.22 && fDim28 < 1.60 && skew20 >= 1.00
	bullSpring := macroUp && price > ema120[n-1]*0.985 && ema55[n-1] >= ema120[n-1]+0.40*atrVal && ema120[n-1] > ema120[lag120]*1.0003 && rsi3[n-1] < spec.SpringRSI3
	bearCarry := macroDown && price < ema135[n-1] && hma26[n-1] < ema70[n-1] && !hma26Up && er18 >= 0.22 && fDim28 < 1.58 && skew20 <= 0.96 && !vSqueeze

	if bullCarry || bullSpring || sweepL {
		useW := wCarry
		if !bullCarry {
			useW = math.Max(0.26, wCarry*0.86)
		}
		return types.Signal{Action: "BUY", TargetWeight: useW, Confidence: 0.91, StopLossPct: stopDist, Reason: "外汇息差趋势/反扫损做多"}
	}
	if bearCarry || (sweepS && !vSqueeze) {
		useW := wCarry * 0.94
		if !bearCarry {
			useW = math.Max(0.26, wCarry*0.78)
		}
		return types.Signal{Action: "SHORT", TargetWeight: useW, Confidence: 0.90, StopLossPct: stopDist, Reason: "外汇息差趋势/反扫损做空"}
	}
	return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.58}
}

// 12th Native Specialist: Bear-Slump Phoenix (panic washout reclaim + crisp SMA5/EMA13 harvest)
func evalSpecialistBearPhoenix(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5}
	}
	closes := indicators.Closes(bars)
	er := analyzeExtremeRegime(bars, closes)
	rScale := math.Max(0.1, math.Min(1.0, float64(riskLevel)/100.0))
	if spec.Market == types.MarketCNStock && curWeight <= 0.01 && bars[n-2].Close > 0 {
		limitPct := cnLimitUpPct(spec.Symbol)
		gain := (bars[n-1].Close - bars[n-2].Close) / bars[n-2].Close
		if gain >= limitPct*0.85 {
			return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.65}
		}
	}
	if phxSig, handled := evalBearSlumpPhoenix(bars, closes, er, rScale, curWeight); handled {
		return phxSig
	}
	return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.55}
}

func evalSpecialistGene(geneID string, spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	switch geneID {
	case "whale":
		return evalWhaleFootprintSniper(bars, riskLevel, curWeight)
	case "sweep":
		return evalLiquiditySweepHunter(bars, riskLevel, curWeight)
	case "phase":
		return evalPhaseTransitionResonator(bars, riskLevel, curWeight)
	case "convex":
		return evalAsymmetricConvexityRatchet(bars, riskLevel, curWeight)
	case "squeeze":
		return evalCrowdingSqueezeFrontrunner(bars, riskLevel, curWeight)
	case "pulse":
		return evalAdaptivePulseHarvester(bars, riskLevel, curWeight)
	case "exp3":
		return evalEvoBanditAlphaPredator(bars, riskLevel, curWeight)
	case "aggr_alpha":
		return evalSpecialistAggrAlpha(spec, bars, riskLevel, curWeight)
	case "low_dd_spring":
		return evalSpecialistLowDDSpring(spec, bars, riskLevel, curWeight)
	case "cn_t1_shield":
		return evalSpecialistCNT1Shield(spec, bars, riskLevel, curWeight)
	case "us_fx_compound":
		return evalSpecialistUSFXCompound(spec, bars, riskLevel, curWeight)
	case "bear_phoenix":
		return evalSpecialistBearPhoenix(spec, bars, riskLevel, curWeight)
	default:
		return evalSpecialistAggrAlpha(spec, bars, riskLevel, curWeight)
	}
}

// specialistWeights blends structural specialist prior [0.54, 0.22, 0.14, 0.10] (80%)
// with strictly causal trailing 45-bar online EXP3 proxy performance (20%).
func specialistWeights(stack []string, closes, hma20, ema50, rsi3 []float64, allowShort bool) ([]float64, float64) {
	k := len(stack)
	if k == 0 {
		return []float64{1.0}, 1.0
	}
	basePrior := []float64{0.54, 0.22, 0.14, 0.10}
	prior := make([]float64, k)
	pSum := 0.0
	for i := 0; i < k; i++ {
		if i < len(basePrior) {
			prior[i] = basePrior[i]
		} else {
			prior[i] = 0.08
		}
		pSum += prior[i]
	}
	for i := range prior {
		prior[i] /= pSum
	}

	n := len(closes)
	start := n - 45
	if start < 14 {
		start = 14
	}
	lw := make([]float64, k)
	const eta = 8.5
	const decay = 0.96
	for t := start; t < n-1; t++ {
		p := closes[t]
		if p <= 0 {
			continue
		}
		ret := (closes[t+1] - p) / p
		hUp := hma20[t] > hma20[t-1]
		for i, gid := range stack {
			s := 0.0
			switch gid {
			case "sweep", "low_dd_spring":
				if rsi3[t] < 22 && p >= ema50[t]*0.96 {
					s = 1
				}
			case "cn_t1_shield", "us_fx_compound":
				if (hUp && p > ema50[t]) || (rsi3[t] < 19 && p >= ema50[t]*0.97) {
					s = 1
				}
			default:
				if hUp && p > ema50[t] {
					s = 1
				} else if allowShort && !hUp && p < ema50[t] {
					s = -1
				}
			}
			pnl := s * ret
			if pnl < 0 {
				pnl *= 1.35
			}
			lw[i] = lw[i]*decay + eta*pnl
		}
	}
	mx := lw[0]
	for i := 1; i < k; i++ {
		if lw[i] > mx {
			mx = lw[i]
		}
	}
	expW := make([]float64, k)
	eSum := 0.0
	for i := 0; i < k; i++ {
		expW[i] = math.Exp(math.Max(-6, lw[i]-mx))
		eSum += expW[i]
	}
	out := make([]float64, k)
	for i := 0; i < k; i++ {
		out[i] = 0.80*prior[i] + 0.20*(expW[i]/math.Max(eSum, 1e-12))
	}
	// Modulate lead conviction tightly in 0.97..1.05 based on causal EXP3 edge
	leadProb := expW[0] / math.Max(eSum, 1e-12)
	convMult := 0.97 + math.Min(0.08, leadProb*0.16)
	return out, convMult
}

// EvalSymbolApexFusion executes the strictly causal Multi-Specialist Gene-Stack EXP3 Fusion Arbiter.
func EvalSymbolApexFusion(spec SymbolFusionSpec, bars []types.Bar, riskLevel int, curWeight float64) types.Signal {
	n := len(bars)
	if n < 70 {
		return types.Signal{Action: "HOLD", TargetWeight: curWeight, Confidence: 0.5, Reason: fmt.Sprintf("%s 多专家融合预热中", spec.Symbol)}
	}
	stack := spec.GeneStack
	if len(stack) == 0 {
		stack = defaultUniversalFusionSpec().GeneStack
	}
	cur := bars[n-1]
	prev := bars[n-2]
	price := cur.Close
	clv := barCLVWithPrev(cur, prev)

	closes := indicators.Closes(bars)
	ema20 := indicators.EMA(closes, 20)
	ema50 := indicators.EMA(closes, 50)
	ema60 := indicators.EMA(closes, 60)
	ema110 := indicators.EMA(closes, 110)
	lag := n - 8
	if lag < 0 {
		lag = 0
	}
	lag6 := n - 6
	if lag6 < 0 {
		lag6 = 0
	}
	hma20 := indicators.HMA(closes, 20)
	hma20Up := hma20[n-1] > hma20[n-2]
	sma5 := indicators.SMA(closes, 5)
	rsi3 := indicators.RSI(closes, 3)
	rsi4 := indicators.RSI(closes, 4)
	rsi14 := indicators.RSI(closes, 14)
	atr14 := indicators.ATR(bars, 14)
	atr35 := indicators.ATR(bars, 35)
	atrFloor := math.Min(atr35[n-1]*0.55, price*0.004)
	if spec.Market == types.MarketForex {
		atrFloor = math.Min(atr35[n-1]*0.55, price*0.0012)
	}
	if atrFloor <= 0 {
		atrFloor = price * 0.0005
	}
	atrVal := math.Max(atr14[n-1], atrFloor)
	atrPct := atrVal / math.Max(price, 1e-8)
	er18 := indicators.KaufmanER(closes, 18)
	fDim28 := indicators.SevcikFractalDim(closes, 28)
	whale16 := indicators.StealthWhaleFlow(bars, 16)
	skew20 := indicators.SemivarianceSkew(closes, 20)
	dVol := indicators.DownsideVol(closes, 22, 252)
	uVol := indicators.UpsideVol(closes, 22, 252)

	whipsawChop := fDim28 > 1.66 && er18 < 0.16
	parabolicBlowoff := (price-ema50[n-1])/atrVal > 4.7 && cur.Close < cur.Open && clv < 0.30
	isBearSlump := price < ema110[n-1]*0.985 && ema50[n-1] < ema110[n-1]*0.995 && ema110[n-1] < ema110[lag]*0.999
	crisisWaterfall := price < ema110[n-1]*0.96 && ema50[n-1] < ema110[n-1]*0.995 && ema110[n-1] < ema110[lag] && dVol > uVol*1.15
	vSqueezeClimax := ((ema50[n-1]-price)/atrVal > 3.8 || rsi4[n-1] < 16) && cur.Close > prev.High && clv >= 0.64

	// A-share structural regime classifiers (strictly causal, zero lookahead)
	lag15 := n - 15
	if lag15 < 0 {
		lag15 = 0
	}
	cnMacroRising := spec.Market == types.MarketCNStock && !isBearSlump && !crisisWaterfall && !parabolicBlowoff &&
		ema50[n-1] > ema110[n-1] && ema110[n-1] >= ema110[lag15]*0.998
	cnActiveBullMomentum := spec.Market == types.MarketCNStock && !parabolicBlowoff && !crisisWaterfall &&
		price > ema20[n-1] && ema20[n-1] > ema50[n-1] && ema50[n-1] >= ema110[n-1]*0.995 &&
		hma20Up && skew20 >= 0.96 && whale16 >= -0.12
	cnStructuralBear := spec.Market == types.MarketCNStock &&
		price < ema50[n-1]*0.985 && ema20[n-1] < ema50[n-1] && ema50[n-1] < ema110[n-1]

	// Causal trailing 80-bar net trend replay (self-selects Cash-Shield in choppy sideways markets)
	cnTrendEdgeOK := true
	if spec.Market == types.MarketCNStock && n >= 80 {
		tStart := n - 80
		if tStart < 20 {
			tStart = 20
		}
		edgeSum := 0.0
		prevIn := false
		for t := tStart; t < n-1; t++ {
			in := closes[t] > ema20[t] && ema20[t] > ema50[t]
			if in != prevIn {
				edgeSum -= 0.0012
			}
			if in && closes[t] > 0 {
				r := (closes[t+1] - closes[t]) / closes[t]
				if r < 0 {
					r *= 1.20
				}
				edgeSum += r
			}
			prevIn = in
		}
		cnTrendEdgeOK = edgeSum > -0.015
	}
	_ = ema60
	_ = lag6

	// A-share ±10%/±20%/±30% limit-up & overheated spike chase protection (prevents T+1 trap!)
	if spec.Market == types.MarketCNStock && prev.Close > 0 {
		limitPct := cnLimitUpPct(spec.Symbol)
		gain := (cur.Close - prev.Close) / prev.Close
		if curWeight > 0.01 && gain >= limitPct*0.92 && clv >= 0.92 {
			return types.Signal{
				Action:       "HOLD",
				TargetWeight: curWeight,
				StopLossPct:  math.Max(spec.MinStopFloor, atrPct*3.2),
				Confidence:   0.92,
				Regime:       "FUSION_CN_LIMITUP_HOLD",
				Reason:       fmt.Sprintf("%s 封板涨停惜售护盾 (涨幅%+.2f%%)", spec.Symbol, gain*100),
			}
		}
		if curWeight <= 0.01 && gain >= limitPct*0.96 {
			return types.Signal{
				Action:       "HOLD",
				TargetWeight: 0,
				Confidence:   0.85,
				Regime:       "FUSION_CN_NO_CHASE_LIMITUP",
				Reason:       fmt.Sprintf("%s 涨停封板拒追防炸板陷阱 (涨幅%+.2f%%)", spec.Symbol, gain*100),
			}
		}
		if curWeight <= 0.01 && gain >= limitPct*0.72 && rsi14[n-1] > 76 && (price-ema20[n-1])/atrVal > 2.6 {
			return types.Signal{
				Action:       "HOLD",
				TargetWeight: 0,
				Confidence:   0.84,
				Regime:       "FUSION_CN_NO_CHASE_OVERBOUGHT",
				Reason:       fmt.Sprintf("%s 短线过热防追高护盾（涨幅%+.2f%% 且 RSI=%.1f、偏离均线>2.6ATR），等待回踩再买防 T+1 被套", spec.Symbol, gain*100, rsi14[n-1]),
			}
		}
	}
	// Conservative Capital-Preservation Shield: stay 100% cash on flat entries during confirmed macro bear slumps (zero knife-catching!)
	if riskLevel <= 45 && math.Abs(curWeight) <= 0.01 && isBearSlump && !spec.AllowShortWaterfall {
		return types.Signal{
			Action:       "HOLD",
			TargetWeight: 0,
			Confidence:   0.86,
			Regime:       "FUSION_CONSERVATIVE_BEAR_SHIELD",
			Reason:       fmt.Sprintf("%s 稳健保本护盾：当前处于弱势空头趋势（低于长期均线），空仓避险绝不盲目抄底", spec.Symbol),
		}
	}

	// Evaluate all specialist genes in GeneStack
	sigs := make([]types.Signal, len(stack))
	for i, gid := range stack {
		sigs[i] = evalSpecialistGene(gid, spec, bars, riskLevel, curWeight)
	}
	weights, convMult := specialistWeights(stack, closes, hma20, ema50, rsi3, spec.AllowShortWaterfall)
	leadID := stack[0]
	leadSig := sigs[0]

	maxCap := 0.95
	if spec.Market == types.MarketCNStock || spec.Market == types.MarketHKStock {
		maxCap = 0.93
	}
	pk22, _ := rollingPeakTrough(bars, 22)
	pk28, _ := rollingPeakTrough(bars, 28)

	// --- Non-Conflicting Exit Arbitration: Active Long ---
	if curWeight > 0.01 {
		if parabolicBlowoff || (crisisWaterfall && cur.Close < prev.Low && leadID != "whale") {
			if spec.AllowShortWaterfall && crisisWaterfall && !vSqueezeClimax {
				return types.Signal{
					Action:       "SHORT",
					TargetWeight: math.Min(0.82, math.Abs(curWeight)*0.92),
					Confidence:   0.92,
					StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.5),
					Regime:       "FUSION_WATERFALL_FLIP",
					Reason:       fmt.Sprintf("%s 危机瀑布破位反手做空", spec.Symbol),
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.92,
				Regime:       "FUSION_CRISIS_EXIT",
				Reason:       fmt.Sprintf("%s 抛物线吹顶/危机瀑布即时锁利", spec.Symbol),
			}
		}

		// Bear-Slump Phoenix Active Long: harvest crisply into SMA5/EMA13 with 5-bar trough stop (long-only non-HK non-broad-ETF deep bear only)
		if isBearSlump && price < ema50[n-1]*0.96 && spec.Market != types.MarketForex && spec.Market != types.MarketHKStock && !isCNBroadETF(spec.Symbol) && !spec.AllowShortWaterfall {
			phx := evalSpecialistBearPhoenix(spec, bars, riskLevel, curWeight)
			if phx.Action == "CLOSE" {
				return types.Signal{
					Action:       "CLOSE",
					TargetWeight: 0,
					Confidence:   math.Max(0.91, phx.Confidence),
					Regime:       "FUSION_BEAR_PHOENIX_HARVEST",
					Reason:       fmt.Sprintf("%s 熊市浴火凤凰反弹落袋/风控止损", spec.Symbol),
				}
			}
			if phx.Action == "HOLD" && phx.Regime == "BEAR_PHOENIX_HOLD" {
				return phx
			}
		}

		// A-Share Asymmetric Momentum Trend-Ride Lock (Balanced & Aggressive):
		// Rides active, accelerating bull waves above EMA20 > EMA50 > EMA110 without getting shaken out by
		// twitchy micro-oscillators, then IMMEDIATELY hands back to specialist ratchets when momentum cracks!
		if cnActiveBullMomentum && riskLevel >= 50 {
			trailMult := 3.1
			if riskLevel >= 74 {
				trailMult = 3.5
			}
			if (price-ema50[n-1])/atrVal > 3.8 {
				trailMult = 2.4
			}
			if price >= pk28-trailMult*atrVal {
				rideSL := math.Max(spec.MinStopFloor, math.Min(0.092, trailMult*atrPct))
				targetW := 0.78
				if riskLevel >= 74 {
					targetW = maxCap
				}
				if curWeight >= 0.15 && curWeight < targetW-0.14 && price > prevHigh(bars, n-1, 15) &&
					er18 >= 0.24 && whale16 > 0.025 && rsi14[n-1] < 73 {
					return types.Signal{
						Action:       "BUY",
						TargetWeight: targetW,
						Confidence:   0.93,
						StopLossPct:  rideSL,
						Regime:       "FUSION_CN_BULL_PYRAMID",
						Reason:       fmt.Sprintf("%s 主升浪突破加速，浮盈加仓至 %.0f%%", spec.Symbol, targetW*100),
					}
				}
				return types.Signal{
					Action:       "HOLD",
					TargetWeight: curWeight,
					StopLossPct:  rideSL,
					Confidence:   0.86,
					Regime:       "FUSION_CN_BULL_WAVE_RIDE",
					Reason:       fmt.Sprintf("%s 多头主升浪加速持有中（站稳20日均线，移动止盈护盘）", spec.Symbol),
				}
			}
		}

		// Profit-Financed Bull Pyramiding on ultra-clean institutional laminar breakouts
		if !isBearSlump && spec.Market != types.MarketForex && spec.Archetype != ArchetypeCNDividendT1 &&
			curWeight >= 0.15 && curWeight < maxCap-0.14 &&
			price > ema110[n-1]*1.01 && ema50[n-1] > ema110[n-1] && hma20Up &&
			price > prevHigh(bars, n-1, 15) && er18 >= 0.29 && fDim28 < 1.50 &&
			whale16 > 0.035 && rsi14[n-1] < 74 && !parabolicBlowoff {
			return types.Signal{
				Action:       "BUY",
				TargetWeight: maxCap,
				Confidence:   0.93,
				StopLossPct:  math.Max(spec.MinStopFloor, atrPct*2.4),
				Regime:       "FUSION_BULL_PYRAMID",
				Reason:       fmt.Sprintf("%s 强层流主升浮盈金字塔加仓至 %.0f%% (ER=%.2f, 暗盘流=%.2f)", spec.Symbol, maxCap*100, er18, whale16),
			}
		}

		// Dip-Recovery Protection: avoid pre-dip chandelier T+1 shakeout only on bounded pullbacks inside healthy macro bull
		dipMaxATR := 3.3
		dipEmaFloor := 0.965
		if spec.Market == types.MarketCrypto {
			dipMaxATR = 4.6
			dipEmaFloor = 0.935
		}
		if spec.Market != types.MarketForex && spec.Archetype != ArchetypeCNDividendT1 && price < sma5[n-1] &&
			(pk22-price) >= 1.8*atrVal && (pk22-price) <= dipMaxATR*atrVal && price > ema110[n-1]*dipEmaFloor && !crisisWaterfall {
			for i, gid := range stack {
				if (gid == "sweep" || gid == "low_dd_spring" || gid == "cn_t1_shield" || gid == "aggr_alpha") &&
					(sigs[i].Action == "HOLD" || sigs[i].Action == "BUY") {
					sl := sigs[i].StopLossPct
					if sl <= 0 {
						sl = math.Max(spec.MinStopFloor, atrPct*3.5)
					}
					return types.Signal{
						Action:       "HOLD",
						TargetWeight: curWeight,
						StopLossPct:  sl,
						Confidence:   0.82,
						Regime:       "FUSION_DIP_RECOVERY_HOLD",
						Reason:       fmt.Sprintf("%s 回踩护盾持有(%s 防T+1误震仓)", spec.Symbol, geneDisplayLabels[gid]),
					}
				}
			}
		}

		// Respect FX carry/range crisp equilibrium harvest immediately
		if spec.Archetype == ArchetypeFXCarryRange && leadSig.Action == "CLOSE" {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   math.Max(0.90, leadSig.Confidence),
				Regime:       "FUSION_FX_RANGE_EXIT",
				Reason:       fmt.Sprintf("%s 外汇主核[%s]精准落袋/回补", spec.Symbol, geneDisplayLabels[leadID]),
			}
		}

		// Immediately honor crisp exits from whale or sweep lead specialists
		if (leadID == "whale" || leadID == "sweep") && leadSig.Action == "CLOSE" {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   math.Max(0.90, leadSig.Confidence),
				Regime:       "FUSION_LEAD_HARVEST",
				Reason:       fmt.Sprintf("%s 主核[%s]精准落袋/避险", spec.Symbol, geneDisplayLabels[leadID]),
			}
		}

		// Respect low_dd_spring crisp exit unless a non-dividend trend specialist confirms strong laminar trend
		if leadID == "low_dd_spring" && leadSig.Action == "CLOSE" {
			laminarOverride := spec.Archetype != ArchetypeCNDividendT1 && hma20[n-1] > ema50[n-1]*1.005 && hma20Up && er18 >= 0.26 && fDim28 < 1.54
			if laminarOverride {
				for i := 1; i < len(stack); i++ {
					g := stack[i]
					if (g == "convex" || g == "phase" || g == "aggr_alpha" || g == "squeeze" || g == "us_fx_compound") &&
						(sigs[i].Action == "HOLD" || sigs[i].Action == "BUY") {
						return types.Signal{
							Action:       "HOLD",
							TargetWeight: curWeight,
							StopLossPct:  math.Max(spec.MinStopFloor, atrPct*3.4),
							Confidence:   0.84,
							Regime:       "FUSION_LAMINAR_PROMOTION",
							Reason:       fmt.Sprintf("%s 强层流趋势晋升续持(%s接力)", spec.Symbol, geneDisplayLabels[g]),
						}
					}
				}
			}
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   math.Max(0.90, leadSig.Confidence),
				Regime:       "FUSION_LEAD_HARVEST",
				Reason:       fmt.Sprintf("%s 主核[%s]精准落袋/避险", spec.Symbol, geneDisplayLabels[leadID]),
			}
		}

		holdWeight := 0.0
		bestHolderSL := 0.0
		bestHolderW := -1.0
		for i, s := range sigs {
			if s.Action == "HOLD" || s.Action == "BUY" {
				holdWeight += weights[i]
				if weights[i] > bestHolderW {
					bestHolderW = weights[i]
					bestHolderSL = s.StopLossPct
				}
			}
		}
		if leadSig.Action == "HOLD" || leadSig.Action == "BUY" || holdWeight >= 0.48 {
			sl := leadSig.StopLossPct
			if sl <= 0 {
				sl = bestHolderSL
			}
			if sl <= 0 {
				sl = math.Max(spec.MinStopFloor, atrPct*3.2)
			}
			return types.Signal{
				Action:       "HOLD",
				TargetWeight: curWeight,
				StopLossPct:  sl,
				Confidence:   0.80,
				Regime:       "FUSION_SPECIALIST_HOLD",
				Reason:       fmt.Sprintf("%s 多专家共识持有 (主核:%s, 共识权重%.0f%%)", spec.Symbol, geneDisplayLabels[leadID], holdWeight*100),
			}
		}
		return types.Signal{
			Action:       "CLOSE",
			TargetWeight: 0,
			Confidence:   0.90,
			Regime:       "FUSION_CONSENSUS_EXIT",
			Reason:       fmt.Sprintf("%s 多专家共识止盈/离场 (主核:%s)", spec.Symbol, geneDisplayLabels[leadID]),
		}
	}

	// --- Non-Conflicting Exit Arbitration: Active Short ---
	if curWeight < -0.01 {
		if vSqueezeClimax {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   0.93,
				Regime:       "FUSION_VSQUEEZE_COVER",
				Reason:       fmt.Sprintf("%s V反逼空高潮即时平空锁利", spec.Symbol),
			}
		}
		if spec.Archetype == ArchetypeFXCarryRange && leadSig.Action == "CLOSE" {
			return types.Signal{
				Action:       "CLOSE",
				TargetWeight: 0,
				Confidence:   math.Max(0.90, leadSig.Confidence),
				Regime:       "FUSION_FX_RANGE_COVER",
				Reason:       fmt.Sprintf("%s 外汇主核[%s]精准空单回补", spec.Symbol, geneDisplayLabels[leadID]),
			}
		}
		shortHoldW := 0.0
		eligibleShortW := 0.0
		bestSL := 0.0
		leadCanShort := leadID != "low_dd_spring" && leadID != "cn_t1_shield" && leadID != "bear_phoenix"
		for i, s := range sigs {
			gid := stack[i]
			// Long-only specialists default to HOLD when short; exclude them from short-exit voting!
			if gid == "low_dd_spring" || gid == "cn_t1_shield" || gid == "bear_phoenix" {
				continue
			}
			eligibleShortW += weights[i]
			if s.Action == "HOLD" || s.Action == "SHORT" {
				shortHoldW += weights[i]
				if s.StopLossPct > 0 && (bestSL == 0 || s.StopLossPct < bestSL) {
					bestSL = s.StopLossPct
				}
			}
		}
		if eligibleShortW > 0 {
			shortHoldW = shortHoldW / eligibleShortW
		}
		if (leadCanShort && (leadSig.Action == "HOLD" || leadSig.Action == "SHORT")) || shortHoldW >= 0.48 {
			sl := leadSig.StopLossPct
			if !leadCanShort || sl <= 0 {
				sl = bestSL
			}
			if sl <= 0 {
				sl = math.Max(spec.MinStopFloor, atrPct*2.6)
			}
			return types.Signal{Action: "HOLD", TargetWeight: curWeight, StopLossPct: sl, Confidence: 0.78, Regime: "FUSION_SHORT_HOLD", Reason: fmt.Sprintf("%s 多专家空头共识持有", spec.Symbol)}
		}
		return types.Signal{Action: "CLOSE", TargetWeight: 0, Confidence: 0.90, Regime: "FUSION_SHORT_COVER", Reason: fmt.Sprintf("%s 多专家空头回补止盈", spec.Symbol)}
	}

	// --- High-SNR Entry Arbitration: Flat ---
	// 0. Bear-Slump Regime Router: ultra-selective two-bar capitulation rebounds + bull-trap long veto
	vetoBearBullTrapLong := false
	if isBearSlump && spec.Market != types.MarketForex {
		if !spec.AllowShortWaterfall {
			// Long-only A-shares (T+1 lock) & HK stocks: stay 100% Cash-Shielded during structural bear slumps (zero falling-knife T+1 traps!)
			if spec.Market == types.MarketCNStock {
				return types.Signal{
					Action:       "HOLD",
					TargetWeight: 0,
					Confidence:   0.78,
					Regime:       "FUSION_BEAR_TRAP_VETO",
					Reason:       fmt.Sprintf("%s 熊市空头避险护盾：价格低于长期均线且均线空头排列，保持空仓绝不盲目接飞刀", spec.Symbol),
				}
			}
			if spec.Market != types.MarketHKStock {
				phx := evalSpecialistBearPhoenix(spec, bars, riskLevel, 0)
				if phx.Action == "BUY" {
					return types.Signal{
						Action:       "BUY",
						TargetWeight: math.Min(0.54, math.Max(0.22, phx.TargetWeight)),
						Confidence:   math.Max(0.91, phx.Confidence),
						StopLossPct:  phx.StopLossPct,
						Regime:       "FUSION_BEAR_PHOENIX_LONG",
						Reason:       fmt.Sprintf("%s 熊市浴火凤凰两阶段衰竭反转买点", spec.Symbol),
					}
				}
			}
			if rsi14[n-1] > 56 || (price-ema20[n-1])/atrVal > 1.35 {
				return types.Signal{
					Action:       "HOLD",
					TargetWeight: 0,
					Confidence:   0.65,
					Regime:       "FUSION_BEAR_TRAP_VETO",
					Reason:       fmt.Sprintf("%s 熊市趋势避险拦截诱多反抽 (RSI14=%.1f)", spec.Symbol, rsi14[n-1]),
				}
			}
		} else {
			phx := evalSpecialistBearPhoenix(spec, bars, riskLevel, 0)
			if (ema50[n-1]-price)/atrVal > 3.9 && !crisisWaterfall && phx.Action == "BUY" {
				return types.Signal{
					Action:       "BUY",
					TargetWeight: math.Min(0.52, math.Max(0.22, phx.TargetWeight*0.92)),
					Confidence:   0.91,
					StopLossPct:  phx.StopLossPct,
					Regime:       "FUSION_BEAR_PHOENIX_LONG",
					Reason:       fmt.Sprintf("%s 极度超卖恐慌两阶段 V 反凤凰狙击", spec.Symbol),
				}
			}
			// Do not block Step 5 Short Arbitration; only veto chasing dead-cat longs in bear rallies
			vetoBearBullTrapLong = rsi14[n-1] > 56 && !vSqueezeClimax
		}
	}

	buyCount := 0
	buyWSum := 0.0
	buyTargetNum := 0.0
	tightSL := 0.0
	var buyTags []string
	for i, s := range sigs {
		if s.Action == "BUY" {
			buyCount++
			buyWSum += weights[i]
			w := math.Abs(s.TargetWeight)
			if w <= 0 {
				w = 0.45
			}
			buyTargetNum += weights[i] * w
			if s.StopLossPct > 0 && (tightSL == 0 || s.StopLossPct < tightSL) {
				tightSL = s.StopLossPct
			}
			buyTags = append(buyTags, geneDisplayLabels[stack[i]])
		}
	}

	if cnStructuralBear && !vSqueezeClimax {
		vetoBearBullTrapLong = true
	}

	// Zero-churn symmetry guard for A-shares: if not protected by Asymmetric Momentum Trend-Ride Lock,
	// ensure the lead specialist wouldn't immediately dump a hypothetical position on the very next bar!
	cnWouldImmediateClose := func() bool {
		if spec.Market != types.MarketCNStock {
			return false
		}
		if riskLevel >= 50 && cnActiveBullMomentum {
			trailMult := 3.1
			if riskLevel >= 74 {
				trailMult = 3.5
			}
			if (price-ema50[n-1])/atrVal > 3.8 {
				trailMult = 2.4
			}
			if price >= pk28-trailMult*atrVal {
				return false
			}
		}
		return evalSpecialistGene(leadID, spec, bars, riskLevel, 0.5).Action == "CLOSE"
	}

	if !vetoBearBullTrapLong {
		// 1. Multi-Specialist Resonance BUY (>= 2 experts agree; on A-shares require lead alignment or active bull momentum)
		cnResonanceAligned := spec.Market != types.MarketCNStock || leadSig.Action == "BUY" || cnActiveBullMomentum
		if buyCount >= 2 && spec.Archetype != ArchetypeFXCarryRange && cnResonanceAligned && !cnWouldImmediateClose() {
			avgW := buyTargetNum / math.Max(buyWSum, 1e-9)
			boost := 1.08
			if spec.Archetype == ArchetypeCNDividendT1 {
				boost = 1.02
			}
			w := math.Min(maxCap, math.Max(0.22, avgW*boost))
			if tightSL <= 0 {
				tightSL = math.Max(spec.MinStopFloor, atrPct*3.2)
			}
			return types.Signal{
				Action:        "BUY",
				TargetWeight:  w,
				Confidence:    0.94,
				StopLossPct:   tightSL,
				TakeProfitPct: 0,
				Regime:        "FUSION_MULTI_RESONANCE",
				Reason:        fmt.Sprintf("%s %d专家共振(%s) | 仓位%.0f%%", spec.Symbol, buyCount, strings.Join(buyTags, "+"), w*100),
			}
		}

		// 2. Lead Specialist Solo BUY (vetoed in extreme sawtooth chop or choppy CN downtrends)
		if leadSig.Action == "BUY" && !cnWouldImmediateClose() {
			if fDim28 > 1.68 && er18 < 0.13 && leadID != "sweep" {
				return types.Signal{Action: "HOLD", TargetWeight: 0, Confidence: 0.62, Regime: "FUSION_EXTREME_CHOP_VETO", Reason: fmt.Sprintf("%s 极度绞肉震荡拦截主核开仓", spec.Symbol)}
			}
			// On A-shares, if trailing 80-bar trend edge is negative and macro is NOT rising, require strong upside convexity (skew >= 1.12)
			cnChopGuardOK := spec.Market != types.MarketCNStock || cnMacroRising || cnTrendEdgeOK || skew20 >= 1.12
			if cnChopGuardOK {
				w := math.Min(maxCap, math.Max(0.22, math.Abs(leadSig.TargetWeight)*convMult))
				sl := leadSig.StopLossPct
				if sl <= 0 {
					sl = math.Max(spec.MinStopFloor, atrPct*3.2)
				}
				return types.Signal{
					Action:        "BUY",
					TargetWeight:  w,
					Confidence:    math.Max(0.88, leadSig.Confidence),
					StopLossPct:   sl,
					TakeProfitPct: leadSig.TakeProfitPct,
					Regime:        "FUSION_LEAD_LONG",
					Reason:        fmt.Sprintf("%s 主核[%s]启动 (EXP3=%.2f×, 仓位%.0f%%)", spec.Symbol, geneDisplayLabels[leadID], convMult, w*100),
				}
			}
		}

		// 3. Surgical Secondary Specialist BUY (only clean oversold bull pocket OR strong laminar breakout)
		oversoldPocket := spec.Archetype != ArchetypeFXCarryRange && !crisisWaterfall && price > ema110[n-1]*0.96 && ema50[n-1] >= ema110[n-1]*0.99 &&
			(rsi3[n-1] < 17.0 || (rsi4[n-1] < 17.5 && clv >= 0.60))
		laminarBreakout := spec.Archetype != ArchetypeFXCarryRange && spec.Archetype != ArchetypeCNDividendT1 && !whipsawChop && !crisisWaterfall && er18 >= 0.26 && fDim28 < 1.54 &&
			whale16 > 0.04 && skew20 >= 1.06 && price > ema50[n-1] && hma20Up

		if !cnWouldImmediateClose() {
			for i := 1; i < len(stack); i++ {
				if sigs[i].Action != "BUY" {
					continue
				}
				gid := stack[i]
				if (gid == "sweep" || gid == "low_dd_spring") && oversoldPocket {
					w := math.Min(maxCap, math.Max(0.20, math.Abs(sigs[i].TargetWeight)*0.80))
					sl := sigs[i].StopLossPct
					if sl <= 0 {
						sl = math.Max(spec.MinStopFloor, atrPct*3.4)
					}
					return types.Signal{
						Action:       "BUY",
						TargetWeight: w,
						Confidence:   0.90,
						StopLossPct:  sl,
						Regime:       "FUSION_SECONDARY_SPRING",
						Reason:       fmt.Sprintf("%s 副核[%s]牛市超卖黄金坑低吸", spec.Symbol, geneDisplayLabels[gid]),
					}
				}
				if gid != "sweep" && gid != "low_dd_spring" && laminarBreakout {
					w := math.Min(maxCap, math.Max(0.22, math.Abs(sigs[i].TargetWeight)*0.86))
					sl := sigs[i].StopLossPct
					if sl <= 0 {
						sl = math.Max(spec.MinStopFloor, atrPct*3.2)
					}
					return types.Signal{
						Action:       "BUY",
						TargetWeight: w,
						Confidence:   0.90,
						StopLossPct:  sl,
						Regime:       "FUSION_SECONDARY_LAMINAR",
						Reason:       fmt.Sprintf("%s 副核[%s]强层流共振突破 (ER=%.2f, 偏度=%.2f)", spec.Symbol, geneDisplayLabels[gid], er18, skew20),
					}
				}
			}
		}

		// 4. Event-Driven A-Share Institutional Breakout / EMA20 First-Touch Reclaim Cross:
		// Fires ONLY on true fresh cross events inside a confirmed rising macro bull with positive causal 80-bar edge
		// (impossible to spam after a stop-out, zero churn, high profit expectancy!).
		if spec.Market == types.MarketCNStock && riskLevel >= 60 && cnMacroRising && cnTrendEdgeOK && !whipsawChop && n >= 25 {
			limitPct := cnLimitUpPct(spec.Symbol)
			gain := 0.0
			if prev.Close > 0 {
				gain = (cur.Close - prev.Close) / prev.Close
			}
			notOverstretched := (price-ema50[n-1])/atrVal < 3.2
			safeGain := gain > -0.015 && gain < limitPct*0.62
			hi20Now := prevHigh(bars, n-1, 20)
			hi20Prev := prevHigh(bars, n-2, 20)
			freshBreakout20 := cur.Close > hi20Now && prev.Close <= hi20Prev && hma20Up &&
				skew20 >= 1.08 && whale16 > 0.02 && er18 >= 0.22 && rsi14[n-1] <= 73 && clv >= 0.56
			freshEMA20Reclaim := ema20[n-1] > ema50[n-1] && prev.Close <= ema20[n-2]*1.005 &&
				cur.Close > ema20[n-1] && cur.Close > cur.Open && clv >= 0.62 &&
				skew20 >= 1.06 && whale16 > 0.015 && rsi14[n-1] >= 42 && rsi14[n-1] <= 64
			if safeGain && notOverstretched && (freshBreakout20 || freshEMA20Reclaim) && !cnWouldImmediateClose() {
				w := 0.72
				sl := math.Max(spec.MinStopFloor, math.Min(0.082, atrPct*3.3))
				if riskLevel >= 74 {
					w = 0.86
					sl = math.Max(spec.MinStopFloor, math.Min(0.088, atrPct*3.5))
				}
				reason := fmt.Sprintf("%s 主升趋势突破20日新高顺势买点（量价共振不追高）", spec.Symbol)
				if freshEMA20Reclaim && !freshBreakout20 {
					reason = fmt.Sprintf("%s 主升趋势回踩20日线首次企稳反包买点", spec.Symbol)
				}
				return types.Signal{
					Action:        "BUY",
					TargetWeight:  w,
					Confidence:    0.92,
					StopLossPct:   sl,
					TakeProfitPct: 0,
					Regime:        "FUSION_CN_BREAKOUT_EVENT",
					Reason:        reason,
				}
			}
		}
	}

	// 5. Symmetric SHORT Arbitration (Forex & Crypto only)
	if spec.AllowShortWaterfall && !vSqueezeClimax {
		shortCount := 0
		shortWSum := 0.0
		shortTargetNum := 0.0
		shortSL := 0.0
		for i, s := range sigs {
			if s.Action == "SHORT" {
				shortCount++
				shortWSum += weights[i]
				w := math.Abs(s.TargetWeight)
				if w <= 0 {
					w = 0.45
				}
				shortTargetNum += weights[i] * w
				if s.StopLossPct > 0 && (shortSL == 0 || s.StopLossPct < shortSL) {
					shortSL = s.StopLossPct
				}
			}
		}
		if leadSig.Action == "SHORT" || (shortCount >= 2 && spec.Archetype != ArchetypeFXCarryRange) {
			w := math.Abs(leadSig.TargetWeight) * convMult
			if shortCount >= 2 {
				w = (shortTargetNum / math.Max(shortWSum, 1e-9)) * 1.04
			}
			w = math.Min(0.82, math.Max(0.20, w))
			sl := shortSL
			if sl <= 0 {
				sl = math.Max(spec.MinStopFloor, atrPct*2.6)
			}
			return types.Signal{
				Action:       "SHORT",
				TargetWeight: w,
				Confidence:   0.90,
				StopLossPct:  sl,
				Regime:       "FUSION_SHORT_APEX",
				Reason:       fmt.Sprintf("%s 多专家瀑布/派发做空 (%d核共振)", spec.Symbol, int(math.Max(1, float64(shortCount)))),
			}
		}
	}

	return types.Signal{
		Action:       "HOLD",
		TargetWeight: 0,
		Confidence:   0.60,
		Regime:       "FUSION_SCAN",
		Reason:       fmt.Sprintf("%s 多专家巡航待机 (主核:%s, ER=%.2f, 偏度=%.2f)", spec.Symbol, geneDisplayLabels[leadID], er18, skew20),
	}
}

// GenerateSymbolFusedJSScript outputs a standalone, zero-reflection Goja JS strategy file
// baking the symbol's calibrated lead gene, GeneStack DNA, A-share limit-up rules, Dip-Safe
// chandelier protection, and FX dual-mode logic directly into onBar(ctx).
func GenerateSymbolFusedJSScript(spec SymbolFusionSpec) types.CustomScript {
	leadGene := spec.Mode
	if leadGene == "" && len(spec.GeneStack) > 0 {
		leadGene = spec.GeneStack[0]
	}
	if leadGene == "" {
		leadGene = "aggr_alpha"
	}
	genesStr := strings.Join(spec.FusedGenes, " · ")
	allowShortFlag := "false"
	if spec.AllowShortWaterfall {
		allowShortFlag = "true"
	}
	isCN := "false"
	if spec.Market == types.MarketCNStock {
		isCN = "true"
	}
	isForex := "false"
	if spec.Market == types.MarketForex {
		isForex = "true"
	}
	limitPct := cnLimitUpPct(spec.Symbol)
	scriptID := "fusion_" + strings.ToLower(strings.ReplaceAll(spec.Symbol, "/", ""))
	code := fmt.Sprintf(`// 【%s (%s) 专属多专家基因融合王牌脚本】原型：%s | 主核：%s
// 推荐周期：%s | 融合基因：%s
// 说明：零依赖 ctx.bars/ctx.closes 切片反射，直接运行于池化 Goja 极速沙箱
function onBar(ctx) {
  if (ctx.barCount < 75) return { action: "HOLD", reason: "%s 多专家融合预热中" };

  const cfg = {
    leadGene: %q,
    fastHMA: %d, slowHMA: %d, midEMA: %d, macroEMA: %d,
    erMin: %.3f, entropyCap: %.3f, whaleMin: %.3f, skewMin: %.2f,
    springRSI3: %.1f, minStopFloor: %.4f,
    baseMult: %.2f, midMult: %.2f, tightMult: %.2f,
    targetDownVol: %.2f, allowShort: %s, isCN: %s, isForex: %s, limitPct: %.2f
  };

  const prevHigh = ctx.prevHigh || ctx.high;
  const prevLow = ctx.prevLow || ctx.low;
  const prevClose = ctx.prevClose || ctx.price;
  const clv = (ctx.price - ctx.low) / Math.max(ctx.high - ctx.low, 1e-9);
  const gain = prevClose > 0 ? (ctx.price - prevClose) / prevClose : 0;

  // A股 ±10%%/±20%% 涨停封板惜售 & 拒追防炸板陷阱
  if (cfg.isCN) {
    if (ctx.positionWeight > 0.01 && gain >= cfg.limitPct * 0.92 && clv >= 0.92) {
      return { action: "HOLD", weight: ctx.positionWeight, reason: "A股涨停封板惜售护盾" };
    }
    if (ctx.positionWeight <= 0.01 && gain >= cfg.limitPct * 0.96) {
      return { action: "HOLD", weight: 0, reason: "A股涨停封板拒追防炸板" };
    }
  }

  const hmaF = ctx.ta.hma(cfg.fastHMA), hmaFPrev = ctx.ta.hmaAt(cfg.fastHMA, 1);
  const hmaS = ctx.ta.hma(cfg.slowHMA);
  const emaMid = ctx.ta.ema(cfg.midEMA);
  const emaMac = ctx.ta.ema(cfg.macroEMA), emaMacPrev = ctx.ta.emaAt(cfg.macroEMA, 7);
  const ema13 = ctx.ta.ema(13), ema20 = ctx.ta.ema(20), ema50 = ctx.ta.ema(50);
  const ema110 = ctx.ta.ema(110), ema110Prev = ctx.ta.emaAt(110, 7);
  const sma5 = ctx.ta.sma(5);
  const rsi3 = ctx.ta.rsi(3), rsi4 = ctx.ta.rsi(4), rsi14 = ctx.ta.rsi(14);
  const atr4 = ctx.ta.atr(4), atr14 = ctx.ta.atr(14), atr35 = ctx.ta.atr(35);
  const er18 = ctx.ta.er(18), fDim = ctx.ta.fractalDim(28);
  const ent = ctx.ta.entropy(22), whale = ctx.ta.whaleFlow(16);
  const skew = ctx.ta.skew(20), z20 = ctx.ta.zscore(20);
  const dVol = ctx.ta.downsideVol(22), uVol = ctx.ta.upsideVol(22);
  const ofi = ctx.ta.ofi(20), pp = ctx.ta.pocketPivot(9);
  const pk22 = ctx.ta.peakHigh(22), tr22 = ctx.ta.troughLow(22), tr5 = ctx.ta.troughLow(5);
  const dHi12 = ctx.ta.highest(12), dLo12 = ctx.ta.lowest(12), dLo10 = ctx.ta.lowest(10);

  const atrFloor = Math.min(atr35 * 0.55, ctx.price * 0.004) || (ctx.price * 0.0005);
  const atrVal = Math.max(atr14, atrFloor);
  const atrPct = atrVal / Math.max(ctx.price, 1e-9);
  const volShock = atr4 / Math.max(atr35, 1e-9);
  const runATR = (pk22 - tr22) / atrVal;
  const hmaFUp = hmaF > hmaFPrev;
  const rScale = Math.max(0.15, Math.min(1.0, ctx.riskLevel / 100));
  const whipsaw = fDim > 1.66 && er18 < 0.16;
  const parabolicBlowoff = ((ctx.price - emaMid) / atrVal) > 4.7 && ctx.price < ctx.open && clv < 0.30;
  const isBearSlump = ctx.price < ema110 * 0.985 && ema50 < ema110 * 0.996 && ema110 <= ema110Prev * 1.0005;
  const crisisWf = ctx.price < emaMac * 0.96 && emaMid < emaMac * 0.995 && emaMac < emaMacPrev && dVol > uVol * 1.15;
  const vSqueeze = (((emaMid - ctx.price) / atrVal) > 3.8 || rsi4 < 16) && ctx.price > prevHigh && clv >= 0.64;

  // FX Dual Carry + Macro-Equilibrium Range Sweep
  if (cfg.isForex && cfg.leadGene !== "whale") {
    const ema70 = ctx.ta.ema(70), ema135 = ctx.ta.ema(135);
    const fxMacroTrend = Math.abs(ema70 - ema135) >= 0.42 * atrVal;
    const fxMacroUp = ema70 >= ema135 + 0.42 * atrVal;
    const fxMacroDown = ema70 <= ema135 - 0.42 * atrVal;
    const stopDist = Math.max(0.012, atrPct * 3.4);
    let w = Math.min(0.48 + rScale * 0.42, Math.max(0.24, (0.014 + rScale * 0.024) / stopDist));
    if (dVol > 0.35) w = Math.max(0.22, w * (0.35 / dVol));
    const mult = runATR > 5.0 ? 1.85 : (runATR > 2.8 ? 2.6 : 3.5);
    if (ctx.positionWeight > 0.01) {
      if (fxMacroUp && hmaF >= ema70 * 0.992 && er18 >= 0.20) {
        if (ctx.price < pk22 - mult * atrVal || (hmaF < ema70 * 0.992 && !hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇多头棘轮锁盈" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, mult * atrPct), reason: "外汇多头追踪" };
      }
      if (ctx.price >= ema135 || rsi4 > 66 || ctx.price > sma5 * 1.004) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇弹簧/均值落袋" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, mult * atrPct), reason: "外汇观察持有" };
    }
    if (ctx.positionWeight < -0.01) {
      const sMult = (((ema70 - ctx.price) / atrVal) > 3.8 || rsi4 < 16) ? 1.5 : mult;
      if (fxMacroDown && hmaF <= ema70 * 1.008 && er18 >= 0.20) {
        if (vSqueeze || ctx.price > tr22 + sMult * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇空头锁利" };
        return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, sMult * atrPct), reason: "外汇空头追踪" };
      }
      if (vSqueeze || ctx.price <= ema135 || rsi4 < 34) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "外汇反扫损回补" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(0.01, sMult * atrPct), reason: "外汇空单观察" };
    }
    const sweepL = !fxMacroTrend && er18 < 0.30 && ctx.price <= ema135 - 1.10 * atrVal && z20 <= -1.38 && ctx.price > ctx.open && clv >= 0.56;
    const sweepS = !fxMacroTrend && er18 < 0.30 && ctx.price >= ema135 + 1.10 * atrVal && z20 >= 1.38 && ctx.price < ctx.open && clv <= 0.44;
    const bullCarry = fxMacroUp && ctx.price > ema135 && hmaF > ema70 && hmaFUp && er18 >= 0.22 && fDim < 1.60 && skew >= 1.01;
    const bearCarry = fxMacroDown && ctx.price < ema135 && hmaF < ema70 && !hmaFUp && er18 >= 0.23 && fDim < 1.58 && skew <= 0.95 && !vSqueeze;
    const risingSpring = fxMacroUp && ctx.price > emaMac * 0.985 && ema70 >= emaMac + 0.42 * atrVal && emaMac > emaMacPrev * 1.0004 && rsi3 < cfg.springRSI3;
    if (bullCarry || risingSpring || sweepL) return { action: "BUY", weight: bullCarry ? w : Math.max(0.22, w * 0.8), confidence: 0.90, stopLossPct: stopDist, reason: "%s 外汇息差/弹簧做多" };
    if (bearCarry || (sweepS && !vSqueeze)) return { action: "SHORT", weight: bearCarry ? w * 0.9 : Math.max(0.22, w * 0.7), confidence: 0.89, stopLossPct: stopDist, reason: "%s 外汇息差/反扫损做空" };
    return { action: "HOLD", weight: 0, reason: "%s 外汇双模扫描待机" };
  }

  // Dip-Safe & Cross-Cycle Bear-Phoenix Adaptive Equity / Gold / Crypto Engine
  let w = 0.46 + rScale * 0.46;
  if (cfg.targetDownVol > 0 && dVol > cfg.targetDownVol) w *= cfg.targetDownVol / dVol;
  if (volShock > 2.15) w *= Math.max(0.45, 2.15 / volShock);
  w = Math.max(0.22, Math.min(cfg.isCN ? 0.93 : 0.95, w));

  if (ctx.positionWeight > 0.01) {
    if (parabolicBlowoff || (crisisWf && ctx.price < prevLow && cfg.leadGene !== "whale")) {
      if (cfg.allowShort && crisisWf && !vSqueeze) return { action: "SHORT", weight: Math.min(0.82, w * 0.90), confidence: 0.92, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.5), reason: "危机瀑布反手做空" };
      return { action: "CLOSE", weight: 0, confidence: 0.92, reason: "抛物线吹顶/危机瀑布即时锁利" };
    }
    if (isBearSlump && ctx.price < ema50 * 0.96 && !cfg.allowShort) {
      const strongCont = ctx.price > ctx.open && clv >= 0.80 && rsi3 < 78 && ctx.price < ema20;
      const harvestHit = ctx.price >= sma5 * 1.002 || ctx.price >= ema13 || rsi3 >= 68 || rsi4 >= 64;
      if ((harvestHit && !strongCont) || ctx.price < tr5 - 1.20 * atrVal) {
        return { action: "CLOSE", weight: 0, confidence: 0.91, reason: "熊市浴火凤凰反弹落袋/止损" };
      }
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.min(0.044, Math.max(0.022, atrPct * 2.1)), reason: "熊市凤凰反弹护盾持有" };
    }
    if (cfg.leadGene === "whale") {
      if (whale < -0.14 || (ctx.price < emaMid && !hmaFUp)) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "巨鲸派发切回现金护盾" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.9), reason: "巨鲸低熵主升持有" };
    }
    if (cfg.leadGene === "low_dd_spring") {
      const stopFloor = ctx.price < emaMac * 0.945;
      if (ctx.price > sma5 || rsi3 > 70 || stopFloor) return { action: "CLOSE", weight: 0, confidence: 0.92, reason: "极低回撤弹簧落袋" };
      return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 3.6), reason: "等待反弹回归SMA5" };
    }
    let mult = runATR > 3.2 ? cfg.midMult : cfg.baseMult;
    if (volShock > 2.25) mult = cfg.tightMult;
    const dipRecovery = !crisisWf && ctx.price < sma5 && (pk22 - ctx.price) >= 1.8 * atrVal && (pk22 - ctx.price) <= 3.3 * atrVal && ctx.price > ema110 * 0.965;
    if (!dipRecovery && ctx.price < pk22 - mult * atrVal) return { action: "CLOSE", weight: 0, confidence: 0.90, reason: "变色龙棘轮锁盈" };
    return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, mult * atrPct), reason: dipRecovery ? "回踩护盾防T+1震仓" : "多专家融合追踪持有" };
  }

  if (ctx.positionWeight < -0.01) {
    if (vSqueeze || whale > -0.02 || (hmaFUp && ctx.price > emaMid)) return { action: "CLOSE", weight: 0, confidence: 0.92, reason: "V反逼空/抛压衰竭平空" };
    return { action: "HOLD", weight: ctx.positionWeight, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.6), reason: "瀑布空头追踪" };
  }

  // Bear-Slump Phoenix Two-Bar Reclaim & Bull-Trap Long Veto
  let vetoBearLong = false;
  if (isBearSlump && ctx.price < ema50 * 0.96 && !whipsaw) {
    const panicExhaust = (z20 <= -2.35 || rsi3 <= 6.5) && (ema20 - ctx.low) >= 2.75 * atrVal && ctx.price > prevHigh && ctx.price > ctx.open && clv >= 0.72;
    const deepStopHunt = ctx.low < dLo10 - 0.35 * atrVal && ctx.price > dLo10 && ctx.price > prevHigh && ctx.price > ctx.open && clv >= 0.72 && rsi4 <= 15.5 && (ema20 - ctx.low) >= 2.50 * atrVal;
    const canPhoenixLong = !cfg.allowShort || ((ema50 - ctx.price) / atrVal > 3.9 && !crisisWf);
    if (canPhoenixLong && (panicExhaust || deepStopHunt) && (!cfg.isCN || gain < cfg.limitPct * 0.85)) {
      const pw = Math.min(0.52, Math.max(0.22, (0.28 + rScale * 0.24) * (dVol > 0.42 ? 0.42 / dVol : 1)));
      return { action: "BUY", weight: pw, confidence: 0.91, stopLossPct: Math.min(0.042, Math.max(0.022, atrPct * 2.1)), reason: "%s 熊市浴火凤凰两阶段衰竭反转买点" };
    }
    if (!cfg.allowShort && (rsi14 > 56 || (ctx.price - ema20) / atrVal > 1.35)) {
      return { action: "HOLD", weight: 0, confidence: 0.65, reason: "%s 熊市拦截诱多反抽追高" };
    }
    if (cfg.allowShort && rsi14 > 56 && !vSqueeze) vetoBearLong = true;
  }

  const macroBull = ctx.price > emaMac * 0.985 && emaMid >= emaMac * 0.992 && emaMac >= emaMacPrev * 0.998;
  const risingBull = ctx.price > emaMac * 0.98 && emaMid > emaMac && emaMac > emaMacPrev * 1.0005;
  const capRev = (z20 < -2.1 || rsi4 < 16) && ctx.price > prevHigh && ctx.price > ctx.open && clv >= 0.65;

  let buy = false;
  if (!vetoBearLong) {
    if (cfg.leadGene === "whale") buy = ent < cfg.entropyCap && whale > cfg.whaleMin && hmaF >= hmaS * 0.995 && ctx.price > emaMid * 0.992 && hmaFUp;
    else if (cfg.leadGene === "convex") buy = !whipsaw && skew > cfg.skewMin && hmaFUp && ctx.price > dHi12;
    else if (cfg.leadGene === "low_dd_spring") buy = risingBull && rsi3 < cfg.springRSI3;
    else if (cfg.leadGene === "sweep") buy = (ctx.low < dLo12 && ctx.price > dLo12 && clv >= 0.56) || (macroBull && rsi3 < 17.0) || capRev;
    else buy = !whipsaw && ((macroBull && hmaF > emaMid && hmaFUp && er18 >= cfg.erMin) || (pp && ofi > 0.22 && ctx.price > emaMid && hmaFUp && rsi14 < 78) || (macroBull && rsi3 < cfg.springRSI3) || capRev);
  }

  if (buy) return { action: "BUY", weight: w, confidence: 0.91, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 3.2), takeProfitPct: 0, reason: "%s 多专家融合买点(" + cfg.leadGene + ")" };
  if (cfg.allowShort && !vSqueeze && (crisisWf || (ent < 0.885 && whale < -0.155 && ctx.price < emaMid && !hmaFUp) || (skew < 0.80 && !hmaFUp && ctx.price < dLo12))) {
    return { action: "SHORT", weight: Math.min(0.80, w * 0.88), confidence: 0.90, stopLossPct: Math.max(cfg.minStopFloor, atrPct * 2.6), reason: "%s 危机瀑布/派发做空" };
  }
  return { action: "HOLD", weight: 0, reason: "%s 多专家巡航待机" };
}
`, spec.DisplayName, spec.Symbol, spec.ArchetypeLabel, leadGene, spec.RecommendedInterval, genesStr, spec.Symbol,
		leadGene,
		spec.FastHMA, spec.SlowHMA, spec.MidEMA, spec.MacroEMA,
		spec.ERMin, spec.EntropyCap, spec.WhaleMin, spec.SkewMin,
		spec.SpringRSI3, spec.MinStopFloor,
		spec.BaseATRStopMult, spec.RatchetMidMult, spec.RatchetTightMult,
		spec.TargetDownVol, allowShortFlag, isCN, isForex, limitPct,
		spec.Symbol, spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol,
		spec.Symbol, spec.Symbol, spec.Symbol)

	return types.CustomScript{
		ID:          scriptID,
		Name:        spec.StrategyName,
		Language:    "js",
		RiskTier:    5,
		Description: fmt.Sprintf("基于【%s · 主核:%s】多专家基因融合合成，基因栈：%s（推荐周期：%s）。", spec.ArchetypeLabel, leadGene, genesStr, spec.RecommendedInterval),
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

// ListFlagshipFusionSymbols returns all 28 pre-calibrated flagship symbols (12 A-shares + 16 global).
func ListFlagshipFusionSymbols() []SymbolFusionSpec {
	order := []string{
		"sh600519", "sz300750", "sz002594", "sh601318", "sh510300", "sz000858",
		"sz000001", "sh600036", "sh601899", "sz000333", "sh600900", "sz300059",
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
