package broker

import "strings"

// CNBrokerPreset describes a mainstream Chinese A-share brokerage and its zero-friction connection hints.
type CNBrokerPreset struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	ShortName           string   `json:"shortName"`
	Aliases             []string `json:"aliases"`
	Featured            bool     `json:"featured"`
	QMTSupported        bool     `json:"qmtSupported"`
	PTradeSupported     bool     `json:"ptradeSupported"`
	OfficialDownloadURL string   `json:"officialDownloadUrl,omitempty"`
	THSNameHint         string   `json:"thsNameHint"`
	QMTKeywords         []string `json:"qmtKeywords"`
	TDXKeywords         []string `json:"tdxKeywords"`
	Note                string   `json:"note"`
}

// CNBrokerCatalog returns 24+ mainstream Mainland China A-share brokers (with 国投证券[原安信证券] featured first)
// plus a universal wildcard entry covering all 100+ domestic brokerages.
func CNBrokerCatalog() []CNBrokerPreset {
	return []CNBrokerPreset{
		{
			ID:                  "guotou",
			Name:                "国投证券（原安信证券）",
			ShortName:           "国投证券",
			Aliases:             []string{"国投交易", "国投", "安翼", "安翼金融终端", "安睿", "安睿版", "安信证券", "国投安信", "安信", "智远一户通", "SDIC", "Essence", "axzq", "gtzq"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.essence.com.cn/download?type=2",
			THSNameHint:         "同花顺委托列表中选【国投证券】（老版本中名为【安信证券】，同一资金账号直接通用）",
			QMTKeywords:         []string{"国投", "安信", "sdic", "essence"},
			TDXKeywords:         []string{"国投交易", "国投", "安翼", "安睿", "安信", "智远", "sdic", "essence", "axzq", "gtzq"},
			Note:                "支持国投交易（安翼独立交易端）、国投通达信（原安睿版）、国投官方 miniQMT、恒生 PTrade 实盘桥接、免费同花顺免 Python 原生直连及远程券商网关直连。",
		},
		{
			ID:                  "dongcai",
			Name:                "东方财富证券",
			ShortName:           "东方财富",
			Aliases:             []string{"东财", "东方财富", "em"},
			Featured:            true,
			QMTSupported:        false,
			PTradeSupported:     false,
			OfficialDownloadURL: "https://pc.eastmoney.com/",
			THSNameHint:         "支持东方财富 PC 客户端或免费同花顺电脑版原生直连",
			QMTKeywords:         []string{"东财", "东方财富"},
			TDXKeywords:         []string{"东财", "东方财富"},
			Note:                "支持东方财富官方电脑端直连及远程网关全自动交易。",
		},
		{
			ID:                  "huatai",
			Name:                "华泰证券（涨乐财富通）",
			ShortName:           "华泰证券",
			Aliases:             []string{"华泰", "涨乐", "涨乐财富通"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.htsc.com.cn/browser/download/index.jsp",
			THSNameHint:         "同花顺列表选【华泰证券】；已开通华泰 QMT/PTrade/Matic 可自动桥接直连",
			QMTKeywords:         []string{"华泰"},
			TDXKeywords:         []string{"华泰", "涨乐"},
			Note:                "原生支持华泰 miniQMT、恒生 PTrade、同花顺免 Python 原生直连及远程网关。",
		},
		{
			ID:                  "citic",
			Name:                "中信证券",
			ShortName:           "中信证券",
			Aliases:             []string{"中信", "信e投"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.cs.ecitic.com/newsite/cpfw/rjxz/",
			THSNameHint:         "同花顺列表选【中信证券】，或直接连接中信 QMT / PTrade",
			QMTKeywords:         []string{"中信"},
			TDXKeywords:         []string{"中信"},
			Note:                "支持中信 miniQMT、恒生 PTrade、同花顺免 Python 原生直连及远程网关。",
		},
		{
			ID:                  "gtja",
			Name:                "国泰君安（君弘）",
			ShortName:           "国泰君安",
			Aliases:             []string{"国君", "君弘", "国泰海通"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gtja.com/content/dam/gtja/download/index.html",
			THSNameHint:         "同花顺列表选【国泰君安】，支持 QMT / 恒生 PTrade 与同花顺免 Python 原生直连",
			QMTKeywords:         []string{"国泰", "君安"},
			TDXKeywords:         []string{"国泰", "君弘"},
			Note:                "支持国泰君安 QMT、恒生 PTrade、同花顺免 Python 原生直连及远程网关。",
		},
		{
			ID:                  "cms",
			Name:                "招商证券（智远一户通）",
			ShortName:           "招商证券",
			Aliases:             []string{"招商", "智远一户通", "智远"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.cmschina.com/softdownload",
			THSNameHint:         "同花顺列表选【招商证券】，或直接连接智远一户通 / 招商 QMT / PTrade",
			QMTKeywords:         []string{"招商"},
			TDXKeywords:         []string{"招商", "智远"},
			Note:                "支持招商 QMT、恒生 PTrade、同花顺、智远一户通原生直连。",
		},
		{
			ID:                  "gf",
			Name:                "广发证券（易淘金）",
			ShortName:           "广发证券",
			Aliases:             []string{"广发", "易淘金"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gf.com.cn/software/",
			THSNameHint:         "同花顺列表选【广发证券】，支持广发 QMT / PTrade 及同花顺原生直连",
			QMTKeywords:         []string{"广发"},
			TDXKeywords:         []string{"广发", "易淘金"},
			Note:                "支持广发 QMT、恒生 PTrade、同花顺免 Python 原生直连。",
		},
		{
			ID:                  "galaxy",
			Name:                "中国银河证券",
			ShortName:           "银河证券",
			Aliases:             []string{"银河", "双子星"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.chinastock.com.cn/newsite/cgs-services/software-download.html",
			THSNameHint:         "同花顺列表选【银河证券】，支持银河 QMT / 恒生 PTrade 后台直连",
			QMTKeywords:         []string{"银河"},
			TDXKeywords:         []string{"银河", "双子星"},
			Note:                "支持银河 miniQMT、恒生 PTrade、同花顺免 Python 原生直连。",
		},
		{
			ID:                  "haitong",
			Name:                "海通证券（e海通财）",
			ShortName:           "海通证券",
			Aliases:             []string{"海通", "e海通财"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.htsec.com/ChannelHome/2016102402/index.shtml",
			THSNameHint:         "同花顺列表选【海通证券】，支持海通 QMT / PTrade 与同花顺直连",
			QMTKeywords:         []string{"海通"},
			TDXKeywords:         []string{"海通"},
			Note:                "支持海通 miniQMT、恒生 PTrade、同花顺免 Python 原生直连。",
		},
		{
			ID:                  "pingan",
			Name:                "平安证券",
			ShortName:           "平安证券",
			Aliases:             []string{"平安"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://stock.pingan.com/new/download/index.shtml",
			THSNameHint:         "同花顺列表选【平安证券】，支持同花顺免 Python 原生直连",
			QMTKeywords:         []string{"平安"},
			TDXKeywords:         []string{"平安"},
			Note:                "支持平安同花顺、QMT / PTrade 原生直连。",
		},
		{
			ID:                  "guosen",
			Name:                "国信证券（金太阳）",
			ShortName:           "国信证券",
			Aliases:             []string{"国信", "金太阳"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.guosen.com.cn/gs/service/download.html",
			THSNameHint:         "同花顺列表选【国信证券】，支持国信 iQuant / QMT / PTrade",
			QMTKeywords:         []string{"国信"},
			TDXKeywords:         []string{"国信", "金太阳"},
			Note:                "支持国信 QMT、恒生 PTrade、同花顺免 Python 原生直连。",
		},
		{
			ID:                  "gjzq",
			Name:                "国金证券（佣金宝）",
			ShortName:           "国金证券",
			Aliases:             []string{"国金", "佣金宝"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gjzq.com.cn/main/download/index.shtml",
			THSNameHint:         "同花顺列表选【国金证券】，低门槛开通国金 miniQMT / 恒生 PTrade",
			QMTKeywords:         []string{"国金"},
			TDXKeywords:         []string{"国金", "佣金宝"},
			Note:                "低门槛支持国金 miniQMT、恒生 PTrade、同花顺免 Python 原生直连。",
		},
		{
			ID:           "csc",
			Name:         "中信建投（蜻蜓点金）",
			ShortName:    "中信建投",
			Aliases:      []string{"建投", "蜻蜓点金"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【中信建投】，支持 QMT 与免客户端同步",
			QMTKeywords:  []string{"建投", "中信建投"},
			TDXKeywords:  []string{"建投"},
			Note:         "支持中信建投 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "founder",
			Name:         "方正证券（小方）",
			ShortName:    "方正证券",
			Aliases:      []string{"方正", "小方"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【方正证券】，支持方正 QMT 与免客户端同步",
			QMTKeywords:  []string{"方正"},
			TDXKeywords:  []string{"方正"},
			Note:         "支持方正 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "cjsc",
			Name:         "长江证券（长江e号）",
			ShortName:    "长江证券",
			Aliases:      []string{"长江", "长江e号"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【长江证券】，支持 QMT 与同花顺直连",
			QMTKeywords:  []string{"长江"},
			TDXKeywords:  []string{"长江"},
			Note:         "支持长江 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "swhy",
			Name:         "申万宏源",
			ShortName:    "申万宏源",
			Aliases:      []string{"申万", "宏源", "赢家理财"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【申万宏源】，支持 QMT 与同花顺直连",
			QMTKeywords:  []string{"申万", "宏源"},
			TDXKeywords:  []string{"申万", "宏源"},
			Note:         "支持申万宏源 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "ebscn",
			Name:         "光大证券（金阳光）",
			ShortName:    "光大证券",
			Aliases:      []string{"光大", "金阳光"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【光大证券】，支持 QMT 与同花顺直连",
			QMTKeywords:  []string{"光大"},
			TDXKeywords:  []string{"光大", "金阳光"},
			Note:         "支持光大 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "xyzq",
			Name:         "兴业证券（优理宝）",
			ShortName:    "兴业证券",
			Aliases:      []string{"兴业", "优理宝"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【兴业证券】，支持兴业 QMT 与同花顺直连",
			QMTKeywords:  []string{"兴业"},
			TDXKeywords:  []string{"兴业", "优理宝"},
			Note:         "支持兴业 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "zts",
			Name:         "中泰证券（中泰齐富通）",
			ShortName:    "中泰证券",
			Aliases:      []string{"中泰", "齐富通"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【中泰证券】，支持中泰 XTP/QMT 与同花顺",
			QMTKeywords:  []string{"中泰"},
			TDXKeywords:  []string{"中泰", "齐富通"},
			Note:         "支持中泰 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "dwzq",
			Name:         "东吴证券（秀财）",
			ShortName:    "东吴证券",
			Aliases:      []string{"东吴", "秀财"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【东吴证券】，支持东吴 QMT 与同花顺直连",
			QMTKeywords:  []string{"东吴"},
			TDXKeywords:  []string{"东吴", "秀财"},
			Note:         "支持东吴 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "cicc",
			Name:         "中金财富",
			ShortName:    "中金财富",
			Aliases:      []string{"中金", "掌中投"},
			QMTSupported: true,
			THSNameHint:  "同花顺列表选【中金财富】，支持中金 QMT 与同花顺直连",
			QMTKeywords:  []string{"中金"},
			TDXKeywords:  []string{"中金"},
			Note:         "支持中金财富 QMT、同花顺与免客户端实盘同步。",
		},
		{
			ID:           "cinda",
			Name:         "信达证券 / 财通 / 财达等",
			ShortName:    "信达/财通",
			Aliases:      []string{"信达", "财通", "财达", "国元", "华西", "西南", "东北", "华安", "浙商"},
			QMTSupported: true,
			THSNameHint:  "同花顺客户端内登录对应券商，或直接 3 秒启用免客户端实盘同步",
			QMTKeywords:  []string{"信达", "财通", "浙商", "华西", "国元"},
			TDXKeywords:  []string{"信达", "财通", "浙商"},
			Note:         "通用覆盖全部地方与中小券商，支持同花顺通用桥接及免客户端 3 秒实盘同步。",
		},
		{
			ID:           "other_cn",
			Name:         "任意其它 A 股券商（全国 100+ 家 100% 通用）",
			ShortName:    "其它任意券商",
			Aliases:      []string{"其他", "其它", "自定义", "通用"},
			QMTSupported: true,
			THSNameHint:  "支持任意券商的同花顺/通达信客户端自动扫描，或直接 3 秒免客户端实盘持仓同步",
			QMTKeywords:  []string{"QMT"},
			TDXKeywords:  []string{"Tc", "Tdx"},
			Note:         "不限券商、不限电脑系统（Windows / Mac / 手机 App 均适用），3 秒即可接入。",
		},
	}
}

// ResolveCNBroker matches a broker ID, official name, or alias (e.g. "安信证券" -> "国投证券（原安信证券）").
func ResolveCNBroker(query string) CNBrokerPreset {
	q := strings.TrimSpace(query)
	cat := CNBrokerCatalog()
	if q == "" || strings.EqualFold(q, "auto") || q == "自动识别" {
		return cat[0]
	}
	lq := strings.ToLower(q)
	for _, b := range cat {
		if strings.ToLower(b.ID) == lq || strings.ToLower(b.Name) == lq || strings.ToLower(b.ShortName) == lq {
			return b
		}
		for _, al := range b.Aliases {
			if strings.ToLower(al) == lq || strings.Contains(lq, strings.ToLower(al)) || strings.Contains(strings.ToLower(al), lq) {
				return b
			}
		}
		if strings.Contains(strings.ToLower(b.Name), lq) {
			return b
		}
	}
	return CNBrokerPreset{
		ID:           "custom_cn",
		Name:         q,
		ShortName:    q,
		QMTSupported: true,
		THSNameHint:  "在同花顺或券商 PC 端登录【" + q + "】，或直接使用 3 秒免客户端实盘同步",
		QMTKeywords:  []string{q},
		TDXKeywords:  []string{q},
		Note:         "已为【" + q + "】启用全国通用接入方案：支持自动扫描 PC 端或免客户端 3 秒实盘同步。",
	}
}

// DetectCNBrokerFromHint matches any window title, executable path, or QMT directory against all major A-share brokers.
// Pass 1 checks primary broker ShortName/Name first so shared product aliases (e.g. 智远一户通) never shadow an explicit broker name.
func DetectCNBrokerFromHint(hints ...string) (CNBrokerPreset, bool) {
	combined := strings.ToLower(strings.TrimSpace(strings.Join(hints, " ")))
	if combined == "" {
		return CNBrokerPreset{}, false
	}
	cat := CNBrokerCatalog()
	// Pass 1: primary broker ShortName / Name
	for _, b := range cat {
		if b.ID == "other_cn" || b.ID == "cinda" {
			continue
		}
		for _, tok := range []string{b.ShortName, b.Name} {
			lt := strings.ToLower(strings.TrimSpace(tok))
			if len([]rune(lt)) >= 2 && strings.Contains(combined, lt) {
				return b, true
			}
		}
	}
	// Pass 2: aliases & QMT/TDX keywords
	for _, b := range cat {
		if b.ID == "other_cn" || b.ID == "cinda" {
			continue
		}
		candidates := make([]string, 0, len(b.Aliases)+len(b.QMTKeywords)+len(b.TDXKeywords))
		candidates = append(candidates, b.Aliases...)
		candidates = append(candidates, b.QMTKeywords...)
		candidates = append(candidates, b.TDXKeywords...)
		for _, tok := range candidates {
			lt := strings.ToLower(strings.TrimSpace(tok))
			if len([]rune(lt)) >= 2 && strings.Contains(combined, lt) {
				return b, true
			}
		}
	}
	return CNBrokerPreset{}, false
}
