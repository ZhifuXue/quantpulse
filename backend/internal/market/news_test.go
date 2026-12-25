package market

import (
	"context"
	"testing"
	"time"
)

func TestGetNewsMultiMarketLiveAndNormalization(t *testing.T) {
	qq, code6 := normalizeCNSymbolForNews("sh600519")
	if qq != "sh600519" || code6 != "600519" {
		t.Fatalf("unexpected CN normalize: %q %q", qq, code6)
	}
	if hk := normalizeHKSymbolForNews("00700"); hk != "hk00700" {
		t.Fatalf("unexpected HK normalize: %q", hk)
	}
	if us := normalizeUSTickerForNews("usNVDA"); us != "NVDA" {
		t.Fatalf("unexpected US normalize: %q", us)
	}
	if s := classifyNewsSentiment("公司公告大额回购增持，业绩预增超预期", ""); s != "positive" {
		t.Fatalf("expected positive sentiment, got %q", s)
	}
	if s := classifyNewsSentiment("股东大幅减持并收到监管立案警示函", ""); s != "negative" {
		t.Fatalf("expected negative sentiment, got %q", s)
	}

	router := NewRouter("")
	cases := []struct {
		symbol string
		name   string
	}{
		{"sh600519", "贵州茅台"},
		{"hk00700", "腾讯控股"},
		{"usAAPL", "苹果 AAPL"},
		{"XAUUSD", "现货黄金"},
		{"BTCUSDT", "比特币"},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		items, src, err := router.GetNews(ctx, tc.symbol, tc.name, 12)
		cancel()
		if err != nil {
			t.Fatalf("GetNews(%s) error: %v", tc.symbol, err)
		}
		if len(items) == 0 {
			t.Fatalf("GetNews(%s) returned 0 live items (src=%s)", tc.symbol, src)
		}
		if items[0].Title == "" || items[0].URL == "" {
			t.Fatalf("GetNews(%s) returned incomplete item: %+v", tc.symbol, items[0])
		}
		t.Logf("[LIVE NEWS %s] src=%s count=%d top=%q (%s)", tc.symbol, src, len(items), items[0].Title, items[0].TimeStr)
	}
}
