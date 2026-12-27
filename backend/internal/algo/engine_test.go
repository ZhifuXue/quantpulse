package algo

import (
	"context"
	"sync"
	"testing"
	"time"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func newTestEngine(t *testing.T) (*Engine, *broker.Registry, *float64, *time.Time, *sync.Mutex) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := vault.New(dir)
	router := market.NewRouter("")
	rc := types.DefaultRiskConfig()
	rc.EnforceCN_TPlus1 = false // allow same-day grid roundtrip in unit test
	rc.MaxSingleOrderPct = 90
	rc.MaxSymbolExposurePct = 95
	guard := risk.NewGuardian(rc)
	reg := broker.NewRegistry(st, v, router, guard)

	var mu sync.Mutex
	curPx := 100.0
	curTime := time.Date(2026, 12, 26, 6, 55, 0, 0, time.UTC) // 14:55 Asia/Shanghai

	eng := NewEngine(st, router, reg, nil)
	eng.SetPriceFetcher(func(_ context.Context, _ string) (float64, error) {
		mu.Lock()
		defer mu.Unlock()
		return curPx, nil
	})
	eng.SetNowFunc(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return curTime
	})
	return eng, reg, &curPx, &curTime, &mu
}

func TestSmartOrderEngineAllStrategiesUnderRace(t *testing.T) {
	eng, reg, curPx, curTime, mu := newTestEngine(t)
	ctx := context.Background()

	// 1. PRICE_ABOVE breakout buy
	so1, err := eng.Create(types.SmartOrder{
		BrokerID: "paper", Symbol: "usAAPL", Kind: types.SmartPriceAbove, Side: types.SideBuy, Quantity: 10, TriggerPrice: 105.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.EvaluateOnce(ctx) // price 100 < 105 -> should not trigger
	if eng.List()[0].TriggeredCount != 0 {
		t.Fatalf("PRICE_ABOVE fired prematurely")
	}
	mu.Lock()
	*curPx = 106.0
	mu.Unlock()
	eng.EvaluateOnce(ctx)
	var found types.SmartOrder
	for _, s := range eng.List() {
		if s.ID == so1.ID {
			found = s
		}
	}
	if found.Status != "completed" || found.TriggeredCount != 1 {
		t.Fatalf("expected PRICE_ABOVE completed after breakout, got %+v", found)
	}

	// 2. TRAILING_TP (peak 120 -> pullback 2.5% -> sells at 116)
	so2, err := eng.Create(types.SmartOrder{
		BrokerID: "paper", Symbol: "usAAPL", Kind: types.SmartTrailingTP, Side: types.SideSell, Quantity: 10, TrailPct: 2.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	*curPx = 120.0
	mu.Unlock()
	eng.EvaluateOnce(ctx) // tracks peak=120
	mu.Lock()
	*curPx = 116.0 // -3.33% from 120 -> triggers!
	mu.Unlock()
	eng.EvaluateOnce(ctx)
	for _, s := range eng.List() {
		if s.ID == so2.ID && (s.Status != "completed" || s.TriggeredCount != 1) {
			t.Fatalf("expected TRAILING_TP to fire on pullback, got %+v", s)
		}
	}

	// 3. GRID trading (range 90..110, 4 grids => step 5; anchor at 102 -> drop to 96 BUY -> rise to 107 SELL)
	mu.Lock()
	*curPx = 102.0
	mu.Unlock()
	soGrid, err := eng.Create(types.SmartOrder{
		BrokerID: "paper", Symbol: "BTCUSDT", Kind: types.SmartGrid, Quantity: 0.5, LowerPrice: 90, UpperPrice: 110, GridCount: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.EvaluateOnce(ctx) // anchors at level 2
	mu.Lock()
	*curPx = 96.0 // drops to level 1 -> BUY 0.5 BTC
	mu.Unlock()
	eng.EvaluateOnce(ctx)
	mu.Lock()
	*curPx = 107.0 // rises to level 3 -> SELL 0.5 BTC
	mu.Unlock()
	eng.EvaluateOnce(ctx)
	for _, s := range eng.List() {
		if s.ID == soGrid.ID && (s.Status != "active" || s.TriggeredCount != 2) {
			t.Fatalf("expected GRID active with 2 triggered roundtrips, got %+v", s)
		}
	}

	// 4. TWAP 3 slices every 10s
	soTwap, err := eng.Create(types.SmartOrder{
		BrokerID: "paper", Symbol: "ETHUSDT", Kind: types.SmartTWAP, Side: types.SideBuy, Quantity: 3.0, Slices: 3, IntervalSec: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	for slice := 0; slice < 3; slice++ {
		eng.EvaluateOnce(ctx)
		mu.Lock()
		*curTime = curTime.Add(11 * time.Second)
		mu.Unlock()
	}
	for _, s := range eng.List() {
		if s.ID == soTwap.ID && (s.Status != "completed" || s.ExecutedSlices != 3) {
			t.Fatalf("expected TWAP completed with 3 slices, got %+v", s)
		}
	}

	// 5. SCHEDULED order at 14:55 Asia/Shanghai
	mu.Lock()
	*curTime = time.Date(2026, 12, 26, 6, 55, 0, 0, time.UTC) // 14:55 UTC+8
	mu.Unlock()
	soSched, err := eng.Create(types.SmartOrder{
		BrokerID: "paper", Symbol: "sh510300", Kind: types.SmartScheduled, Side: types.SideBuy, Quantity: 100, ScheduleTime: "14:55",
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.EvaluateOnce(ctx)
	for _, s := range eng.List() {
		if s.ID == soSched.ID && (s.Status != "completed" || s.TriggeredCount != 1) {
			t.Fatalf("expected SCHEDULED 14:55 triggered, got %+v", s)
		}
	}
	pos := reg.Paper.GetPosition("sh510300")
	if pos == nil || pos.Quantity != 100 {
		t.Fatalf("expected sh510300 100 shares from scheduled order, got %+v", pos)
	}
}
