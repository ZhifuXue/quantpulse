package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

// NewsItem represents a real-time per-symbol financial news article, exchange announcement, research report, or 7x24 wire flash.
type NewsItem struct {
	ID          string `json:"id"`
	Symbol      string `json:"symbol"`
	Title       string `json:"title"`
	Summary     string `json:"summary,omitempty"`
	Source      string `json:"source"`
	Category    string `json:"category"` // 资讯 | 公告 | 研报 | 快讯
	URL         string `json:"url"`
	PublishedAt int64  `json:"publishedAt"`
	TimeStr     string `json:"timeStr"`
	Sentiment   string `json:"sentiment"` // positive | negative | neutral
}

type cachedNews struct {
	items     []NewsItem
	source    string
	expiresAt time.Time
}

var (
	newsCSTZone     = time.FixedZone("CST", 8*3600)
	newsHTMLTagRe   = regexp.MustCompile(`<[^>]+>`)
	newsDirectHTTP  = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{Proxy: nil}}
	newsPositiveKWs = []string{
		"增持", "回购", "预增", "扭亏", "高增", "净利增长", "大涨", "新高", "突破", "中标",
		"获批", "签约", "上调", "买入评级", "强烈推荐", "分红", "派息", "利好", "超预期", "领涨",
		"surge", "rally", "beats", "upgrade", "record high", "bullish", "growth", "profit jump",
	}
	newsNegativeKWs = []string{
		"减持", "预亏", "亏损", "下滑", "暴跌", "大跌", "处罚", "立案", "警示", "问询函",
		"诉讼", "违约", "退市", "下调", "卖出评级", "风险提示", "解禁", "利空", "不及预期", "跳水",
		"plunge", "drop", "slump", "downgrade", "lawsuit", "warning", "bearish", "miss", "probe",
	}
)

func classifyNewsSentiment(title, summary string) string {
	txt := strings.ToLower(title + " " + summary)
	pos, neg := 0, 0
	for _, kw := range newsPositiveKWs {
		if strings.Contains(txt, kw) {
			pos++
		}
	}
	for _, kw := range newsNegativeKWs {
		if strings.Contains(txt, kw) {
			neg++
		}
	}
	if pos > neg {
		return "positive"
	}
	if neg > pos {
		return "negative"
	}
	return "neutral"
}

func cleanNewsText(s string) string {
	s = newsHTMLTagRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func parseCNDateTime(raw string) (int64, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, ""
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02 15:04:05:000",
		"2006-01-02",
	}
	trimmed := raw
	if len(trimmed) > 19 && strings.Count(trimmed, ":") >= 3 {
		trimmed = trimmed[:19]
	}
	for _, lay := range layouts {
		if t, err := time.ParseInLocation(lay, trimmed, newsCSTZone); err == nil {
			return t.Unix(), t.Format("01-02 15:04")
		}
	}
	return 0, raw
}

// GetNews aggregates real-time live news, official exchange announcements, and research reports
// across A-shares, HK stocks, US stocks, Forex/Gold, and Crypto with zero VPN required for CN/HK/US/FX.
func (r *Router) GetNews(ctx context.Context, symbol, displayName string, limit int) ([]NewsItem, string, error) {
	sym := strings.TrimSpace(symbol)
	if sym == "" {
		sym = "sh600519"
	}
	if limit <= 0 || limit > 40 {
		limit = 18
	}
	cacheKey := fmt.Sprintf("%s|%d", strings.ToLower(sym), limit)
	r.mu.RLock()
	if c, ok := r.newsCache[cacheKey]; ok && time.Now().Before(c.expiresAt) {
		r.mu.RUnlock()
		return append([]NewsItem(nil), c.items...), c.source, nil
	}
	r.mu.RUnlock()

	mkt := ClassifySymbol(sym)
	var mu sync.Mutex
	var collected []NewsItem
	var sources []string
	addBatch := func(src string, items []NewsItem) {
		if len(items) == 0 {
			return
		}
		mu.Lock()
		collected = append(collected, items...)
		sources = append(sources, src)
		mu.Unlock()
	}

	var wg sync.WaitGroup
	switch mkt {
	case types.MarketCNStock:
		qqSym, code6 := normalizeCNSymbolForNews(sym)
		wg.Add(3)
		go func() {
			defer wg.Done()
			if items, err := fetchTencentStockNews(ctx, qqSym, sym, "2", "资讯", 10); err == nil && len(items) > 0 {
				addBatch("腾讯财经", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := fetchEastMoneyAnnouncements(ctx, code6, sym, 6); err == nil && len(items) > 0 {
				addBatch("交易所公告", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := fetchTencentStockNews(ctx, qqSym, sym, "1", "研报", 6); err == nil && len(items) > 0 {
				addBatch("机构研报", items)
			}
		}()
		wg.Wait()
		if len(collected) == 0 {
			kw := strings.TrimSpace(code6 + " " + displayName)
			if items, err := fetchEastMoneySearchNews(ctx, kw, sym, 10); err == nil && len(items) > 0 {
				addBatch("东方财富资讯", items)
			}
		}

	case types.MarketHKStock:
		qqSym := normalizeHKSymbolForNews(sym)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if items, err := fetchTencentStockNews(ctx, qqSym, sym, "2", "资讯", 12); err == nil && len(items) > 0 {
				addBatch("腾讯港股资讯", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := fetchTencentStockNews(ctx, qqSym, sym, "1", "研报", 6); err == nil && len(items) > 0 {
				addBatch("机构研报", items)
			}
		}()
		wg.Wait()
		if len(collected) == 0 && strings.TrimSpace(displayName) != "" {
			if items, err := fetchEastMoneySearchNews(ctx, displayName, sym, 10); err == nil && len(items) > 0 {
				addBatch("东方财富资讯", items)
			}
		}

	case types.MarketUSStock:
		ticker := normalizeUSTickerForNews(sym)
		wg.Add(2)
		go func() {
			defer wg.Done()
			items, err := fetchTencentStockNews(ctx, "us"+ticker+".OQ", sym, "2", "资讯", 10)
			if err != nil || len(items) == 0 {
				items, err = fetchTencentStockNews(ctx, "us"+ticker+".N", sym, "2", "资讯", 10)
			}
			if err == nil && len(items) > 0 {
				addBatch("腾讯美股资讯", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := r.fetchYahooSearchNews(ctx, ticker, sym, 8); err == nil && len(items) > 0 {
				addBatch("Yahoo Finance", items)
			}
		}()
		wg.Wait()

	case types.MarketForex:
		kw := forexNewsKeyword(sym)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if items, err := fetchEastMoneySearchNews(ctx, kw, sym, 10); err == nil && len(items) > 0 {
				addBatch("东方财富黄金外汇", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := fetchEastMoney724Wire(ctx, sym, 8); err == nil && len(items) > 0 {
				addBatch("7×24 全球快讯", items)
			}
		}()
		wg.Wait()

	case types.MarketCrypto:
		yq := cryptoNewsQuery(sym)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if items, err := r.fetchYahooSearchNews(ctx, yq, sym, 10); err == nil && len(items) > 0 {
				addBatch("Yahoo Crypto", items)
			}
		}()
		go func() {
			defer wg.Done()
			if items, err := fetchEastMoney724Wire(ctx, sym, 8); err == nil && len(items) > 0 {
				addBatch("7×24 全球快讯", items)
			}
		}()
		wg.Wait()
	}

	// Final fallback: 7x24 global financial wire so the panel is NEVER empty on valid symbols with quiet days
	if len(collected) == 0 {
		if items, err := fetchEastMoney724Wire(ctx, sym, 10); err == nil && len(items) > 0 {
			addBatch("7×24 全球快讯", items)
		}
	}

	// Deduplicate by normalized title and sort newest-first
	seen := make(map[string]bool, len(collected))
	dedup := make([]NewsItem, 0, len(collected))
	for _, it := range collected {
		key := strings.ToLower(strings.TrimSpace(it.Title))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		it.URL = sanitizeNewsURL(it.URL)
		dedup = append(dedup, it)
	}
	sort.SliceStable(dedup, func(i, j int) bool {
		pi := 0
		if dedup[i].Category == "快讯" {
			pi = 1
		}
		pj := 0
		if dedup[j].Category == "快讯" {
			pj = 1
		}
		if pi != pj {
			return pi < pj
		}
		return dedup[i].PublishedAt > dedup[j].PublishedAt
	})
	if len(dedup) > limit {
		dedup = dedup[:limit]
	}

	srcSummary := strings.Join(uniqueStrings(sources), " + ")
	if srcSummary == "" {
		srcSummary = "实时财经资讯"
	}
	if len(dedup) > 0 {
		now := time.Now()
		r.mu.Lock()
		if r.newsCache == nil {
			r.newsCache = make(map[string]cachedNews)
		}
		if len(r.newsCache) >= 128 {
			for k, v := range r.newsCache {
				if now.After(v.expiresAt) {
					delete(r.newsCache, k)
				}
			}
			if len(r.newsCache) >= 128 {
				r.newsCache = make(map[string]cachedNews, 32)
			}
		}
		r.newsCache[cacheKey] = cachedNews{
			items:     dedup,
			source:    srcSummary,
			expiresAt: now.Add(90 * time.Second),
		}
		r.mu.Unlock()
	}
	return dedup, srcSummary, nil
}

// sanitizeNewsURL enforces http:// or https:// links only so upstream feeds can never inject javascript: URLs.
func sanitizeNewsURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return u
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func normalizeCNSymbolForNews(sym string) (qqSym, code6 string) {
	s := strings.ToLower(strings.TrimSpace(sym))
	s = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, ".sh"), ".sz"), ".bj")
	if strings.HasPrefix(s, "sh") || strings.HasPrefix(s, "sz") || strings.HasPrefix(s, "bj") {
		if len(s) >= 8 {
			return s[:8], s[2:8]
		}
	}
	if len(s) == 6 && isAllDigits(s) {
		if strings.HasPrefix(s, "6") || strings.HasPrefix(s, "5") {
			return "sh" + s, s
		}
		if strings.HasPrefix(s, "8") || strings.HasPrefix(s, "4") || strings.HasPrefix(s, "9") {
			return "bj" + s, s
		}
		return "sz" + s, s
	}
	return s, s
}

func normalizeHKSymbolForNews(sym string) string {
	s := strings.ToLower(strings.TrimSpace(sym))
	s = strings.TrimSuffix(s, ".hk")
	s = strings.TrimPrefix(s, "hk")
	for len(s) < 5 {
		s = "0" + s
	}
	return "hk" + s
}

func normalizeUSTickerForNews(sym string) string {
	s := strings.TrimSpace(sym)
	up := strings.ToUpper(s)
	if strings.HasPrefix(up, "US.") {
		up = up[3:]
	} else if strings.HasPrefix(s, "us") && len(s) > 2 && s[2] >= 'A' && s[2] <= 'Z' {
		up = strings.ToUpper(s[2:])
	}
	for _, suf := range []string{".OQ", ".N", ".US", ".P", ".AM", ".K"} {
		if strings.HasSuffix(up, suf) {
			up = strings.TrimSuffix(up, suf)
			break
		}
	}
	return up
}

func forexNewsKeyword(sym string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(sym), "/", ""), "-", ""))
	switch {
	case strings.HasPrefix(clean, "XAU"):
		return "现货黄金 金价"
	case strings.HasPrefix(clean, "XAG"):
		return "现货白银 银价"
	case strings.HasPrefix(clean, "EUR"):
		return "欧元 美元 外汇"
	case strings.HasPrefix(clean, "GBP"):
		return "英镑 美元 外汇"
	case strings.Contains(clean, "JPY"):
		return "日元 美元 外汇"
	default:
		return clean + " 外汇 美元"
	}
}

func cryptoNewsQuery(sym string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(sym), "/", ""), "-", ""))
	for _, suf := range []string{"USDT", "USDC", "BUSD", "USD"} {
		clean = strings.TrimSuffix(clean, suf)
	}
	switch clean {
	case "BTC":
		return "Bitcoin"
	case "ETH":
		return "Ethereum"
	case "SOL":
		return "Solana"
	case "BNB":
		return "Binance Coin"
	case "XRP":
		return "Ripple XRP"
	case "DOGE":
		return "Dogecoin"
	default:
		if clean == "" {
			return "Bitcoin"
		}
		return clean + " crypto"
	}
}

func fetchTencentStockNews(ctx context.Context, qqSym, origSym, newsType, category string, limit int) ([]NewsItem, error) {
	u := fmt.Sprintf("https://proxy.finance.qq.com/ifzqgtimg/appstock/news/info/search?symbol=%s&type=%s&page=1&n=%d",
		url.QueryEscape(qqSym), url.QueryEscape(newsType), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := newsDirectHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tencent news status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Code int `json:"code"`
		Data struct {
			Data []struct {
				ID      string `json:"id"`
				Time    string `json:"time"`
				Title   string `json:"title"`
				URL     string `json:"url"`
				Src     string `json:"src"`
				Summary string `json:"summary"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(parsed.Data.Data))
	for _, row := range parsed.Data.Data {
		title := cleanNewsText(row.Title)
		if title == "" {
			continue
		}
		summary := cleanNewsText(row.Summary)
		if len([]rune(summary)) > 110 {
			summary = string([]rune(summary)[:110]) + "…"
		}
		ts, tsStr := parseCNDateTime(row.Time)
		src := strings.TrimSpace(row.Src)
		if src == "" {
			src = "腾讯财经"
		}
		out = append(out, NewsItem{
			ID:          "qq-" + row.ID,
			Symbol:      origSym,
			Title:       title,
			Summary:     summary,
			Source:      src,
			Category:    category,
			URL:         strings.TrimSpace(row.URL),
			PublishedAt: ts,
			TimeStr:     tsStr,
			Sentiment:   classifyNewsSentiment(title, summary),
		})
	}
	return out, nil
}

func fetchEastMoneyAnnouncements(ctx context.Context, code6, origSym string, limit int) ([]NewsItem, error) {
	if len(code6) != 6 || !isAllDigits(code6) {
		return nil, nil
	}
	u := fmt.Sprintf("https://np-anotice-stock.eastmoney.com/api/security/ann?sr=-1&page_size=%d&page_index=1&ann_type=A&stock_list=%s", limit, code6)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://data.eastmoney.com/")
	resp, err := newsDirectHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("eastmoney ann status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data struct {
			List []struct {
				ArtCode     string `json:"art_code"`
				Title       string `json:"title"`
				TitleCh     string `json:"title_ch"`
				DisplayTime string `json:"display_time"`
				NoticeDate  string `json:"notice_date"`
				Columns     []struct {
					ColumnName string `json:"column_name"`
				} `json:"columns"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(parsed.Data.List))
	for _, row := range parsed.Data.List {
		title := cleanNewsText(row.TitleCh)
		if title == "" {
			title = cleanNewsText(row.Title)
		}
		if title == "" {
			continue
		}
		rawTime := row.DisplayTime
		if rawTime == "" {
			rawTime = row.NoticeDate
		}
		ts, tsStr := parseCNDateTime(rawTime)
		colName := "交易所公告"
		if len(row.Columns) > 0 && strings.TrimSpace(row.Columns[0].ColumnName) != "" {
			colName = strings.TrimSpace(row.Columns[0].ColumnName)
		}
		link := ""
		if row.ArtCode != "" {
			link = fmt.Sprintf("https://data.eastmoney.com/notices/detail/%s/%s.html", code6, row.ArtCode)
		}
		out = append(out, NewsItem{
			ID:          "em-ann-" + row.ArtCode,
			Symbol:      origSym,
			Title:       title,
			Source:      colName,
			Category:    "公告",
			URL:         link,
			PublishedAt: ts,
			TimeStr:     tsStr,
			Sentiment:   classifyNewsSentiment(title, ""),
		})
	}
	return out, nil
}

func fetchEastMoneySearchNews(ctx context.Context, keyword, origSym string, limit int) ([]NewsItem, error) {
	if strings.TrimSpace(keyword) == "" {
		return nil, nil
	}
	paramObj := map[string]any{
		"uid":           "",
		"keyword":       keyword,
		"type":          []string{"cmsArticleWebOld"},
		"client":        "web",
		"clientType":    "web",
		"clientVersion": "curr",
		"param": map[string]any{
			"cmsArticleWebOld": map[string]any{
				"searchScope": "default",
				"sort":        "default",
				"pageIndex":   1,
				"pageSize":    limit,
				"preTag":      "",
				"postTag":     "",
			},
		},
	}
	paramBytes, _ := json.Marshal(paramObj)
	u := "https://search-api-web.eastmoney.com/search/jsonp?cb=&param=" + url.QueryEscape(string(paramBytes))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://so.eastmoney.com/")
	resp, err := newsDirectHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("eastmoney search status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(string(body))
	raw = strings.TrimPrefix(raw, "(")
	raw = strings.TrimSuffix(raw, ")")
	var parsed struct {
		Result struct {
			CmsArticleWebOld []struct {
				Code      string `json:"code"`
				Date      string `json:"date"`
				Title     string `json:"title"`
				Content   string `json:"content"`
				MediaName string `json:"mediaName"`
				URL       string `json:"url"`
			} `json:"cmsArticleWebOld"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(parsed.Result.CmsArticleWebOld))
	for _, row := range parsed.Result.CmsArticleWebOld {
		title := cleanNewsText(row.Title)
		if title == "" {
			continue
		}
		summary := cleanNewsText(row.Content)
		if len([]rune(summary)) > 110 {
			summary = string([]rune(summary)[:110]) + "…"
		}
		ts, tsStr := parseCNDateTime(row.Date)
		src := strings.TrimSpace(row.MediaName)
		if src == "" {
			src = "东方财富网"
		}
		out = append(out, NewsItem{
			ID:          "em-s-" + row.Code,
			Symbol:      origSym,
			Title:       title,
			Summary:     summary,
			Source:      src,
			Category:    "资讯",
			URL:         strings.TrimSpace(row.URL),
			PublishedAt: ts,
			TimeStr:     tsStr,
			Sentiment:   classifyNewsSentiment(title, summary),
		})
	}
	return out, nil
}

func fetchEastMoney724Wire(ctx context.Context, origSym string, limit int) ([]NewsItem, error) {
	u := fmt.Sprintf("https://np-listapi.eastmoney.com/comm/web/getFastNewsList?client=web&biz=web_724&fastColumn=102&sortEnd=&pageSize=%d&req_trace=%d",
		limit, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://kuaixun.eastmoney.com/")
	resp, err := newsDirectHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("eastmoney 724 status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data struct {
			FastNewsList []struct {
				Code     string `json:"code"`
				Title    string `json:"title"`
				Summary  string `json:"summary"`
				ShowTime string `json:"showTime"`
				URL      string `json:"url"`
			} `json:"fastNewsList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(parsed.Data.FastNewsList))
	for _, row := range parsed.Data.FastNewsList {
		title := cleanNewsText(row.Title)
		summary := cleanNewsText(row.Summary)
		if title == "" {
			title = summary
			summary = ""
		}
		if title == "" {
			continue
		}
		if len([]rune(summary)) > 110 {
			summary = string([]rune(summary)[:110]) + "…"
		}
		ts, tsStr := parseCNDateTime(row.ShowTime)
		link := strings.TrimSpace(row.URL)
		if link == "" && row.Code != "" {
			link = "https://finance.eastmoney.com/a/" + row.Code + ".html"
		}
		out = append(out, NewsItem{
			ID:          "em-724-" + row.Code,
			Symbol:      origSym,
			Title:       title,
			Summary:     summary,
			Source:      "东方财富 7×24",
			Category:    "快讯",
			URL:         link,
			PublishedAt: ts,
			TimeStr:     tsStr,
			Sentiment:   classifyNewsSentiment(title, summary),
		})
	}
	return out, nil
}

func (r *Router) fetchYahooSearchNews(ctx context.Context, query, origSym string, limit int) ([]NewsItem, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	u := fmt.Sprintf("https://query1.finance.yahoo.com/v1/finance/search?q=%s&quotesCount=0&newsCount=%d",
		url.QueryEscape(query), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	client := newsDirectHTTP
	if r.CryptoFX != nil {
		if cl := r.CryptoFX.Client(); cl != nil {
			client = cl
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("yahoo news status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		News []struct {
			UUID                string `json:"uuid"`
			Title               string `json:"title"`
			Publisher           string `json:"publisher"`
			Link                string `json:"link"`
			ProviderPublishTime int64  `json:"providerPublishTime"`
		} `json:"news"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(parsed.News))
	for _, row := range parsed.News {
		title := cleanNewsText(row.Title)
		if title == "" {
			continue
		}
		tsStr := ""
		if row.ProviderPublishTime > 0 {
			tsStr = time.Unix(row.ProviderPublishTime, 0).In(newsCSTZone).Format("01-02 15:04")
		}
		pub := strings.TrimSpace(row.Publisher)
		if pub == "" {
			pub = "Yahoo Finance"
		}
		out = append(out, NewsItem{
			ID:          "yf-" + row.UUID,
			Symbol:      origSym,
			Title:       title,
			Source:      pub,
			Category:    "资讯",
			URL:         strings.TrimSpace(row.Link),
			PublishedAt: row.ProviderPublishTime,
			TimeStr:     tsStr,
			Sentiment:   classifyNewsSentiment(title, ""),
		})
	}
	return out, nil
}
