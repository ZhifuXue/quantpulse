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
// with verified live official PC download URLs and real desktop client brand/exe/folder keywords,
// plus universal coverage for all 100+ domestic brokerages.
func CNBrokerCatalog() []CNBrokerPreset {
	return []CNBrokerPreset{
		{
			ID:                  "guotou",
			Name:                "国投证券（原安信证券）",
			ShortName:           "国投证券",
			Aliases:             []string{"国投交易", "国投", "安翼", "安翼金融终端", "安睿", "安睿版", "安信证券", "国投安信", "安信", "SDIC", "Essence", "axzq", "gtzq", "gtjy", "anyi", "anrui", "onequant"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.essence.com.cn/download?type=2",
			THSNameHint:         "同花顺委托列表中选【国投证券】（老版本名为【安信证券】，同一资金账号直接通用）",
			QMTKeywords:         []string{"国投", "安信", "sdic", "essence", "axzq", "gtzq"},
			TDXKeywords:         []string{"国投交易", "国投", "安翼", "安睿", "安信", "sdic", "essence", "axzq", "gtzq", "gtjy", "anyi", "anrui"},
			Note:                "支持国投交易（安翼独立交易端）、国投通达信（安睿版）、国投官方 miniQMT、恒生 PTrade 实盘桥接、同花顺原生直连及远程券商网关直连。",
		},
		{
			ID:                  "dongcai",
			Name:                "东方财富证券",
			ShortName:           "东方财富",
			Aliases:             []string{"东财", "东方财富", "东方财富终端", "东方财富独立交易端", "东方财富专业版", "Choice金融终端", "Choice", "eastmoney", "emtrade", "mainfree", "dfcf", "emdesk"},
			Featured:            true,
			QMTSupported:        false,
			PTradeSupported:     false,
			OfficialDownloadURL: "https://emdesk.eastmoney.com/pc_activity/Pages/VIPTrade/pages/index.html",
			THSNameHint:         "直接打开东方财富 PC 终端/独立交易端，或免费同花顺电脑版原生直连",
			QMTKeywords:         []string{"东财", "东方财富", "eastmoney", "dfcf"},
			TDXKeywords:         []string{"东财", "东方财富", "eastmoney", "emtrade", "mainfree", "dfcf", "emdesk", "choice"},
			Note:                "支持东方财富终端、东方财富独立交易端（emtrade/mainfree）原生直连及远程网关全自动交易。",
		},
		{
			ID:                  "huatai",
			Name:                "华泰证券（涨乐财富通）",
			ShortName:           "华泰证券",
			Aliases:             []string{"华泰", "涨乐", "涨乐财富通", "华泰专业版", "专业版Ⅲ", "专业版II", "华泰Matic", "MQuant", "htsc", "htzq", "zlcft", "zd_htzq", "tdxw_gjb"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.htsc.com.cn/browser/download.html",
			THSNameHint:         "支持华泰网上交易专业版Ⅲ / 涨乐财富通 / 同花顺【华泰证券】或华泰 QMT / PTrade / Matic 直连",
			QMTKeywords:         []string{"华泰", "htsc", "htzq", "matic", "mquant"},
			TDXKeywords:         []string{"华泰", "涨乐", "htsc", "htzq", "zlcft", "zd_htzq", "专业版"},
			Note:                "原生支持华泰专业版Ⅲ、华泰 miniQMT / PTrade / Matic、同花顺免 Python 原生直连及远程网关。",
		},
		{
			ID:                  "citic",
			Name:                "中信证券（至信 / 至胜）",
			ShortName:           "中信证券",
			Aliases:             []string{"中信", "信e投", "至信", "至信新版", "至胜", "至胜金融终端", "中信财富管理终端", "citics", "ecitic", "zxzq", "zd_zxzq", "zxzqzs"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.cs.ecitic.com/newsite/rjxz/dnkhd/",
			THSNameHint:         "支持中信证券至信新版 / 至胜金融终端 / 同花顺【中信证券】或中信 QMT / PTrade 直连",
			QMTKeywords:         []string{"中信", "citics", "ecitic", "zxzq"},
			TDXKeywords:         []string{"中信", "至信", "至胜", "citics", "ecitic", "zxzq", "zd_zxzq", "zxzqzs"},
			Note:                "支持中信至信新版、至胜金融终端、中信 miniQMT、恒生 PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "gtja",
			Name:                "国泰海通（原国泰君安 / 富易）",
			ShortName:           "国泰海通",
			Aliases:             []string{"国泰君安", "国君", "君弘", "国泰海通", "富易", "国泰海通富易", "锐智", "锐智版", "通财", "通财PC", "通财PC独立交易", "君弘君融", "gtht", "gtja", "fuyi", "ruizhi", "tongcai"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gtht.com/download",
			THSNameHint:         "支持国泰海通富易 / 锐智版 / 通财PC独立交易 / 同花顺【国泰君安/国泰海通】及 QMT / PTrade",
			QMTKeywords:         []string{"国泰", "君安", "国泰海通", "gtht", "gtja"},
			TDXKeywords:         []string{"国泰", "君弘", "富易", "锐智", "通财", "gtht", "gtja", "fuyi", "ruizhi", "tongcai"},
			Note:                "支持国泰海通富易、锐智版、通财PC独立交易、官方 QMT / 恒生 PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "cms",
			Name:                "招商证券（智远一户通）",
			ShortName:           "招商证券",
			Aliases:             []string{"招商", "智远一户通", "智远", "招商证券全能版", "招商证券独立交易", "cmschina", "zszq", "zyyht"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://yht.cmschina.com/download.html",
			THSNameHint:         "支持智远一户通 PC / 招商独立交易 / 同花顺【招商证券】或招商 QMT / PTrade 直连",
			QMTKeywords:         []string{"招商", "cmschina", "zszq"},
			TDXKeywords:         []string{"招商", "智远", "cmschina", "zszq", "zyyht"},
			Note:                "支持智远一户通、招商全能版、招商 QMT / 恒生 PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "gf",
			Name:                "广发证券（易淘金 / 操盘手）",
			ShortName:           "广发证券",
			Aliases:             []string{"广发", "易淘金", "广发易淘金", "广发操盘手", "操盘手", "至诚版", "至强版", "淘金终端", "gfzq", "ytj", "cps"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gf.com.cn/web/software/",
			THSNameHint:         "支持广发易淘金 PC / 广发操盘手 / 至诚版 / 至强版 / 同花顺【广发证券】及 QMT / PTrade",
			QMTKeywords:         []string{"广发", "gfzq"},
			TDXKeywords:         []string{"广发", "易淘金", "操盘手", "至诚", "至强", "gfzq", "ytj"},
			Note:                "支持广发易淘金、广发操盘手、至诚版/至强版、广发 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "galaxy",
			Name:                "中国银河证券（海王星 / 双子星）",
			ShortName:           "银河证券",
			Aliases:             []string{"银河", "海王星", "银河海王星", "海王星金融终端", "海王星单独委托", "双子星", "银河水星", "银河TDC", "yhzq", "chinastock", "hwx", "szx"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.chinastock.com.cn/newsite/online/downloadCenter.html",
			THSNameHint:         "支持银河海王星 / 双子星 / 同花顺【银河证券】及银河 miniQMT / 恒生 PTrade 直连",
			QMTKeywords:         []string{"银河", "yhzq", "chinastock"},
			TDXKeywords:         []string{"银河", "海王星", "双子星", "yhzq", "chinastock", "hwx", "szx"},
			Note:                "支持银河海王星、双子星独立交易、银河 miniQMT / 恒生 PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "haitong",
			Name:                "海通证券（e海通财 · 已并入国泰海通）",
			ShortName:           "海通证券",
			Aliases:             []string{"海通", "e海通财", "海通彩虹", "通财", "htsec", "gtht"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gtht.com/download",
			THSNameHint:         "支持 e海通财 / 国泰海通通财PC / 富易 / 同花顺【海通证券】及 QMT / PTrade 直连",
			QMTKeywords:         []string{"海通", "htsec", "gtht"},
			TDXKeywords:         []string{"海通", "e海通财", "通财", "htsec", "gtht"},
			Note:                "支持 e海通财、通财PC独立交易、国泰海通富易、官方 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "pingan",
			Name:                "平安证券（智投版 / 慧赢）",
			ShortName:           "平安证券",
			Aliases:             []string{"平安", "平安证券", "智投版", "平安智投版", "慧赢", "平安慧赢", "平安金融终端", "pazq", "pingan"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://pacdn-download.stock.pingan.com/static/info/download/index.html",
			THSNameHint:         "支持平安证券智投版 / 慧赢 / 同花顺【平安证券】及平安 QMT / PTrade 直连",
			QMTKeywords:         []string{"平安", "pazq", "pingan"},
			TDXKeywords:         []string{"平安", "智投", "慧赢", "pazq", "pingan"},
			Note:                "支持平安智投版、平安慧赢、平安同花顺与官方 QMT / PTrade 原生直连。",
		},
		{
			ID:                  "guosen",
			Name:                "国信证券（金太阳 / 弈胜）",
			ShortName:           "国信证券",
			Aliases:             []string{"国信", "金太阳", "金太阳专业版", "金太阳智能版", "国信弈胜", "弈胜", "TradeStation", "iQuant", "guosen", "gxzq", "jty"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.guosen.com.cn/gs/software/index.html",
			THSNameHint:         "支持国信金太阳专业版 / 智能版 / 同花顺【国信证券】及国信 iQuant / QMT / PTrade",
			QMTKeywords:         []string{"国信", "guosen", "gxzq", "iquant"},
			TDXKeywords:         []string{"国信", "金太阳", "弈胜", "guosen", "gxzq", "jty"},
			Note:                "支持国信金太阳、弈胜、iQuant / QMT / PTrade 与同花顺免 Python 原生直连。",
		},
		{
			ID:                  "gjzq",
			Name:                "国金证券（佣金宝 / 全能行）",
			ShortName:           "国金证券",
			Aliases:             []string{"国金", "佣金宝", "全能行", "国金核新", "gjzq", "yjb", "yongjinbao"},
			Featured:            true,
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.gjzq.com.cn/main/rjxz/index.html",
			THSNameHint:         "支持国金独立下单（核新PC）/ 佣金宝 / 全能行 / 同花顺【国金证券】及低门槛 miniQMT / PTrade",
			QMTKeywords:         []string{"国金", "gjzq", "yjb"},
			TDXKeywords:         []string{"国金", "佣金宝", "全能行", "gjzq", "yjb", "yongjinbao"},
			Note:                "低门槛支持国金 miniQMT、恒生 PTrade、国金独立下单（核新PC）与同花顺原生直连。",
		},
		{
			ID:                  "csc",
			Name:                "中信建投（蜻蜓点金）",
			ShortName:           "中信建投",
			Aliases:             []string{"建投", "蜻蜓点金", "蜻蜓点金PC", "中信建投卓越版", "中信建投极速版", "csc108", "zxjt", "qtdj"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.csc108.com/enterprise/software",
			THSNameHint:         "支持中信建投网上交易 / 蜻蜓点金 PC / 同花顺【中信建投】及 QMT / PTrade",
			QMTKeywords:         []string{"建投", "中信建投", "csc108", "zxjt"},
			TDXKeywords:         []string{"建投", "蜻蜓点金", "csc108", "zxjt", "qtdj"},
			Note:                "支持中信建投桌面交易端、蜻蜓点金、QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "founder",
			Name:                "方正证券（小方 / 泉友）",
			ShortName:           "方正证券",
			Aliases:             []string{"方正", "小方", "方正小方", "小方电脑独立委托", "泉友", "foundersc", "fzzq", "xiaofang"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.foundersc.com/serviceDownloadPC/index.jhtml",
			THSNameHint:         "支持方正小方电脑版 / 独立委托版 / 同花顺【方正证券】及方正 QMT / PTrade",
			QMTKeywords:         []string{"方正", "foundersc", "fzzq"},
			TDXKeywords:         []string{"方正", "小方", "泉友", "foundersc", "fzzq", "xiaofang"},
			Note:                "支持方正小方电脑端、独立委托端、方正 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "cjsc",
			Name:                "长江证券（金长江 / 长江e号）",
			ShortName:           "长江证券",
			Aliases:             []string{"长江", "长江e号", "金长江", "财智版", "汇智版", "长牛", "cjsc", "cjzq", "95579", "jcj"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.95579.com/main/software/index.shtml",
			THSNameHint:         "支持金长江财智版 / 汇智版 / 长牛终端 / 同花顺【长江证券】及 QMT / PTrade",
			QMTKeywords:         []string{"长江", "cjsc", "cjzq", "95579"},
			TDXKeywords:         []string{"长江", "金长江", "长牛", "财智版", "汇智版", "cjsc", "cjzq", "95579", "jcj"},
			Note:                "支持金长江财智版/汇智版、长江 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "swhy",
			Name:                "申万宏源（大赢家 / 申财有道）",
			ShortName:           "申万宏源",
			Aliases:             []string{"申万", "宏源", "大赢家", "申万宏源大赢家", "申财有道", "赢家理财", "申万旗舰版", "swhy", "swhysc", "swzq"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.swhysc.com/",
			THSNameHint:         "支持申万宏源大赢家 / 申财有道 / 旗舰版 / 同花顺【申万宏源】及 QMT / PTrade",
			QMTKeywords:         []string{"申万", "宏源", "swhy", "swhysc", "swzq"},
			TDXKeywords:         []string{"申万", "宏源", "大赢家", "申财有道", "赢家理财", "swhy", "swhysc", "swzq"},
			Note:                "支持申万宏源大赢家/旗舰版、QMT / 恒生 PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "ebscn",
			Name:                "光大证券（金阳光）",
			ShortName:           "光大证券",
			Aliases:             []string{"光大", "金阳光", "金阳光卓越版", "金阳光远航版", "金阳光QMT", "阳光极速", "ebscn", "gdzq", "jyg"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "http://www.ebscn.com/software/",
			THSNameHint:         "支持金阳光卓越版 / 远航版 / 阳光极速独立委托 / 同花顺【光大证券】及金阳光 QMT / PTrade",
			QMTKeywords:         []string{"光大", "金阳光", "ebscn", "gdzq"},
			TDXKeywords:         []string{"光大", "金阳光", "阳光极速", "ebscn", "gdzq", "jyg"},
			Note:                "支持光大金阳光卓越版/远航版、金阳光 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "xyzq",
			Name:                "兴业证券（知己理财 / 优理宝）",
			ShortName:           "兴业证券",
			Aliases:             []string{"兴业", "知己理财", "知己理财智慧版", "知己理财财富版", "优理宝", "xyzq", "ylb", "zhiji"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.xyzq.com.cn/",
			THSNameHint:         "支持兴业知己理财智慧版 / 财富版 / 优理宝 / 同花顺【兴业证券】及兴业 QMT / PTrade",
			QMTKeywords:         []string{"兴业", "xyzq"},
			TDXKeywords:         []string{"兴业", "知己理财", "优理宝", "xyzq", "ylb", "zhiji"},
			Note:                "支持兴业知己理财（原优理宝）电脑端、兴业 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "zts",
			Name:                "中泰证券（齐富通 / 融易汇 / XTP）",
			ShortName:           "中泰证券",
			Aliases:             []string{"中泰", "齐富通", "中泰齐富通", "融易汇", "SmartX", "中泰XTP", "zts", "ztzq", "qft", "ryh"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.zts.com.cn/",
			THSNameHint:         "支持中泰齐富通 / 融易汇 / SmartX / 同花顺【中泰证券】及中泰 XTP / QMT / PTrade",
			QMTKeywords:         []string{"中泰", "zts", "ztzq", "xtp"},
			TDXKeywords:         []string{"中泰", "齐富通", "融易汇", "smartx", "zts", "ztzq", "qft", "ryh"},
			Note:                "支持中泰齐富通/融易汇、中泰 XTP / QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "dwzq",
			Name:                "东吴证券（秀财）",
			ShortName:           "东吴证券",
			Aliases:             []string{"东吴", "秀财", "东吴秀财", "秀财金融终端", "dwzq", "dwstock"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.dwzq.com.cn/",
			THSNameHint:         "支持东吴秀财金融终端 / 同花顺【东吴证券】及东吴 QMT / PTrade",
			QMTKeywords:         []string{"东吴", "dwzq", "dwstock"},
			TDXKeywords:         []string{"东吴", "秀财", "dwzq", "dwstock"},
			Note:                "支持东吴秀财电脑端、东吴 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "cicc",
			Name:                "中金财富（E财富 / 掌中投）",
			ShortName:           "中金财富",
			Aliases:             []string{"中金", "中金财富", "E财富", "掌中投", "中金财富管理终端", "中金财富专业版", "cicc", "ciccwm", "zjcf", "ecaifu"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://www.ciccwm.com/ciccwmweb/download.html",
			THSNameHint:         "支持中金财富管理终端 / E财富交易终端 / 同花顺【中金财富】及中金 QMT / PTrade",
			QMTKeywords:         []string{"中金", "cicc", "ciccwm", "zjcf"},
			TDXKeywords:         []string{"中金", "e财富", "掌中投", "cicc", "ciccwm", "zjcf", "ecaifu"},
			Note:                "支持中金财富管理终端、E财富、中金 QMT / PTrade 与同花顺原生直连。",
		},
		{
			ID:                  "cinda",
			Name:                "信达 / 东方 / 财通 / 浙商 / 华西等地方券商",
			ShortName:           "信达/财通等",
			Aliases:             []string{"信达", "东方证券", "东方赢家", "财通", "财达", "国元", "华西", "西南", "东北", "华安", "浙商", "国联", "华福", "山西", "财信", "西部", "华鑫", "国海", "南京", "第一创业", "华林", "国盛", "东兴", "长城", "东莞", "天风", "中银", "德邦"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://download.10jqka.com.cn/ths/windows/",
			THSNameHint:         "直接打开您券商的 PC 客户端或免费同花顺客户端登录，2 秒自动接管并全自动托管",
			QMTKeywords:         []string{"信达", "财通", "浙商", "华西", "国元", "东方", "国联", "华鑫", "华安", "西南", "东北"},
			TDXKeywords:         []string{"信达", "东方赢家", "财通", "财达", "国元", "华西", "西南", "东北", "华安", "浙商", "国联", "华福", "华鑫", "国海", "南京", "第一创业", "华林", "国盛", "东兴", "长城", "东莞", "天风", "中银", "德邦"},
			Note:                "通用覆盖全部地方与中小券商，支持券商桌面端直连、同花顺通用桥接、miniQMT/PTrade 及 3 秒免客户端同步。",
		},
		{
			ID:                  "other_cn",
			Name:                "任意其它 A 股券商（全国 100+ 家 100% 通用）",
			ShortName:           "其它任意券商",
			Aliases:             []string{"其他", "其它", "自定义", "通用"},
			QMTSupported:        true,
			PTradeSupported:     true,
			OfficialDownloadURL: "https://download.10jqka.com.cn/ths/windows/",
			THSNameHint:         "支持任意券商桌面客户端/同花顺/通达信/QMT/PTrade 自动扫描接管，或 3 秒免客户端实盘同步",
			QMTKeywords:         []string{"QMT"},
			TDXKeywords:         []string{"Tc", "Tdx"},
			Note:                "不限券商、不限电脑系统（Windows / Mac / 手机 App 均适用），3 秒即可接入并开启全自动托管。",
		},
	}
}

// regionalCNBrokers lets DetectCNBrokerFromHint identify 25+ regional & mid-size Chinese brokers
// by their exact official name rather than dropping them as unknown.
var regionalCNBrokers = []struct {
	name     string
	keywords []string
}{
	{"东方证券（东方赢家）", []string{"东方证券", "东方赢家", "dfzq"}},
	{"信达证券", []string{"信达证券", "信达", "cindasc"}},
	{"财通证券", []string{"财通证券", "财通", "ctsec"}},
	{"财达证券", []string{"财达证券", "财达"}},
	{"国元证券", []string{"国元证券", "国元", "gyzq"}},
	{"华西证券", []string{"华西证券", "华西", "hx168"}},
	{"西南证券", []string{"西南证券", "西南", "swsc"}},
	{"东北证券", []string{"东北证券", "东北", "nesc"}},
	{"华安证券", []string{"华安证券", "华安", "hazq"}},
	{"浙商证券", []string{"浙商证券", "浙商", "stocke"}},
	{"国联证券", []string{"国联证券", "国联", "glsc"}},
	{"华福证券", []string{"华福证券", "华福", "hfzq"}},
	{"山西证券", []string{"山西证券", "山西", "sxzq"}},
	{"财信证券", []string{"财信证券", "财信", "cfzq"}},
	{"西部证券", []string{"西部证券", "西部", "west95582"}},
	{"华鑫证券", []string{"华鑫证券", "华鑫", "cfsc"}},
	{"国海证券", []string{"国海证券", "国海", "ghzq"}},
	{"南京证券", []string{"南京证券", "南京", "njzq"}},
	{"第一创业证券", []string{"第一创业", "fcsc"}},
	{"华林证券", []string{"华林证券", "华林", "chinalin"}},
	{"国盛证券", []string{"国盛证券", "国盛", "gszq"}},
	{"东兴证券", []string{"东兴证券", "东兴", "dxzq"}},
	{"长城证券", []string{"长城证券", "长城", "cgws"}},
	{"东莞证券", []string{"东莞证券", "东莞", "dgzq"}},
	{"天风证券", []string{"天风证券", "天风", "tfzq"}},
	{"中银证券", []string{"中银证券", "中银", "bocichina"}},
	{"德邦证券", []string{"德邦证券", "德邦", "tebon"}},
}

// ResolveCNBroker matches a broker ID, official name, or alias (e.g. "安信证券" -> "国投证券（原安信证券）", "富易" -> "国泰海通").
func ResolveCNBroker(query string) CNBrokerPreset {
	q := strings.TrimSpace(query)
	cat := CNBrokerCatalog()
	if q == "" || strings.EqualFold(q, "auto") || q == "自动识别" {
		return cat[0]
	}
	lq := strings.ToLower(q)
	// Pass 1: exact ID / Name / ShortName match
	for _, b := range cat {
		if strings.ToLower(b.ID) == lq || strings.ToLower(b.Name) == lq || strings.ToLower(b.ShortName) == lq {
			return b
		}
	}
	// Pass 2: alias or substring match on primary brokers (skip wildcard cinda/other_cn until pass 3)
	for _, b := range cat {
		if b.ID == "other_cn" || b.ID == "cinda" {
			continue
		}
		for _, al := range b.Aliases {
			lal := strings.ToLower(al)
			if lal == lq || (len([]rune(lal)) >= 2 && strings.Contains(lq, lal)) || (len([]rune(lq)) >= 2 && strings.Contains(lal, lq)) {
				return b
			}
		}
		if strings.Contains(strings.ToLower(b.Name), lq) {
			return b
		}
	}
	// Pass 3: named regional broker match (returns exact name!)
	for _, rb := range regionalCNBrokers {
		if strings.Contains(lq, strings.ToLower(rb.name)) {
			return customCNPreset(rb.name, rb.keywords)
		}
		for _, kw := range rb.keywords {
			lkw := strings.ToLower(kw)
			if len([]rune(lkw)) >= 2 && strings.Contains(lq, lkw) {
				return customCNPreset(rb.name, rb.keywords)
			}
		}
	}
	return customCNPreset(q, []string{q})
}

func customCNPreset(name string, kws []string) CNBrokerPreset {
	return CNBrokerPreset{
		ID:                  "custom_cn",
		Name:                name,
		ShortName:           name,
		QMTSupported:        true,
		PTradeSupported:     true,
		OfficialDownloadURL: "https://download.10jqka.com.cn/ths/windows/",
		THSNameHint:         "在同花顺或券商 PC 端登录【" + name + "】，或直接使用 3 秒免客户端实盘同步",
		QMTKeywords:         kws,
		TDXKeywords:         kws,
		Note:                "已为【" + name + "】启用全国通用接入方案：支持自动扫描 PC 端、miniQMT/PTrade 或免客户端 3 秒实盘同步。",
	}
}

// DetectCNBrokerFromHint matches any window title, executable path, or QMT directory against all major
// AND regional A-share brokers.
// Pass 1 checks primary broker ShortName/Name first so shared product aliases never shadow an explicit broker name.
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
	// Pass 2: aliases & QMT/TDX keywords across all major brokers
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
	// Pass 3: named regional & mid-size Chinese brokers (信达/东方/财通/浙商/国元/华西/西南/东北/华安/国联/华鑫...)
	for _, rb := range regionalCNBrokers {
		for _, kw := range rb.keywords {
			lkw := strings.ToLower(strings.TrimSpace(kw))
			if len([]rune(lkw)) >= 2 && strings.Contains(combined, lkw) {
				return customCNPreset(rb.name, rb.keywords), true
			}
		}
	}
	return CNBrokerPreset{}, false
}
