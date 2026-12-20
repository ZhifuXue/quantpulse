package market

import (
	"context"
	"testing"
	"time"

	"quantpulse/internal/types"
)

func TestSymbolClassificationAndTHSParser(t *testing.T) {
	cases := map[string]types.MarketClass{
		"600519":    types.MarketCNStock,
		"sh600519":  types.MarketCNStock,
		"000001.SZ": types.MarketCNStock,
		"hk00700":   types.MarketHKStock,
		"usNVDA":    types.MarketUSStock,
		"AAPL":      types.MarketUSStock,
		"XAUUSD":    types.MarketForex,
		"EURUSD":    types.MarketForex,
		"BTCUSDT":   types.MarketCrypto,
		"ETH/USDT":  types.MarketCrypto,
	}
	for sym, want := range cases {
		if got := ClassifySymbol(sym); got != want {
			t.Fatalf("ClassifySymbol(%q) = %s, want %s", sym, got, want)
		}
	}

	codes := ParseTHSBlockFile("17 600519\n33 000001\n33 300750\n17 600519\n")
	if len(codes) != 3 || codes[0] != "sh600519" || codes[1] != "sz000001" || codes[2] != "sz300750" {
		t.Fatalf("unexpected THS parsed codes: %v", codes)
	}
}

func TestLiveRouterQuotesAndKlines(t *testing.T) {
	r := NewRouter("")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	quotes := r.GetBatchQuotes(ctx, []string{"sh600519", "usAAPL", "XAUUSD", "BTCUSDT"})
	if len(quotes) != 4 {
		t.Fatalf("expected 4 quotes, got %d", len(quotes))
	}
	for _, q := range quotes {
		if q.Price <= 0 {
			t.Fatalf("invalid quote price for %s: %+v", q.Symbol, q)
		}
		t.Logf("Quote %s (%s): price=%.4f source=%s directChina=%v latency=%dms",
			q.Symbol, q.DisplayName, q.Price, q.Source, q.DirectChina, q.LatencyMs)
	}

	bars, src, err := r.GetKlines(ctx, "sh600519", "1d", 60, "tencent")
	if err != nil || len(bars) < 30 {
		t.Fatalf("kline fetch failed: err=%v len=%d", err, len(bars))
	}
	t.Logf("Fetched %d bars for sh600519 via %s (last close=%.2f)", len(bars), src, bars[len(bars)-1].Close)
}
