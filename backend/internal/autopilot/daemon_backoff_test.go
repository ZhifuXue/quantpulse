package autopilot

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestDaemonOrderErrorBackoff_DesktopBrokerSharedAndManualBypass(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	v, err := vault.New(filepath.Join(dir, "vault.bin"))
	if err != nil {
		t.Fatalf("vault.New: %v", err)
	}
	router := market.NewRouter("")
	guard := risk.NewGuardian(st.Snapshot().RiskConfig)
	reg := broker.NewRegistry(st, v, router, guard)
	d := NewDaemon(st, router, reg, guard, nil, nil)

	// Register two bots sharing desktop broker "ths" (mirrors user's 兴业银行 + 中远海控 on 国投交易!)
	d.mu.Lock()
	d.bots["bot-xy"] = &types.BotInstance{ID: "bot-xy", BrokerID: "ths", Symbol: "sh601166", Status: "running"}
	d.bots["bot-zy"] = &types.BotInstance{ID: "bot-zy", BrokerID: "ths", Symbol: "sh601919", Status: "running"}
	d.bots["bot-paper"] = &types.BotInstance{ID: "bot-paper", BrokerID: "paper", Symbol: "sh601166", Status: "running"}
	d.mu.Unlock()

	// 1. Bot A hits a desktop Win32/UIA control discovery failure -> MUST set broker-wide 180s backoff!
	ctrlErr := fmt.Errorf("未从【国投交易】读取到可交互的现代界面控件（UIA节点=0）")
	d.recordOrderErrorBackoff("bot-xy", "ths", ctrlErr)

	// Both Bot A and Bot B on "ths" must immediately cool down (preventing focus-stealing loops across multiple bots!)
	wA, rA := d.checkOrderErrorBackoff(context.Background(), "bot-xy", "ths")
	if wA < 150 || rA == "" {
		t.Fatalf("expected bot-xy backoff >= 150s with reason, got wait=%d reason=%q", wA, rA)
	}
	wB, rB := d.checkOrderErrorBackoff(context.Background(), "bot-zy", "ths")
	if wB < 150 || rB != ctrlErr.Error() {
		t.Fatalf("expected sibling bot-zy on same desktop broker ths to share 180s backoff, got wait=%d reason=%q", wB, rB)
	}

	// Unrelated broker ("paper") must NOT be affected by "ths" desktop UI backoff!
	if wP, _ := d.checkOrderErrorBackoff(context.Background(), "bot-paper", "paper"); wP != 0 {
		t.Fatalf("expected unrelated broker paper wait=0, got %d", wP)
	}

	// 2. Manual user retry via WithManualOrderRetry MUST bypass and clear backoff immediately!
	wManual, _ := d.checkOrderErrorBackoff(broker.WithManualOrderRetry(context.Background()), "bot-xy", "ths")
	if wManual != 0 {
		t.Fatalf("expected WithManualOrderRetry to bypass backoff (wait=0), got %d", wManual)
	}
	if wAfter, _ := d.checkOrderErrorBackoff(context.Background(), "bot-zy", "ths"); wAfter != 0 {
		t.Fatalf("expected manual retry to clear shared broker backoff, got %d", wAfter)
	}

	// 3. Non-UI broker error (e.g. balance rejection) applies per-bot progressive backoff (45s -> 120s -> 300s)
	// WITHOUT blocking sibling bots on the same broker!
	balErr := fmt.Errorf("券商拒绝本次委托：可用资金不足")
	d.recordOrderErrorBackoff("bot-xy", "ths", balErr)
	w1, _ := d.checkOrderErrorBackoff(context.Background(), "bot-xy", "ths")
	if w1 < 35 || w1 > 50 {
		t.Fatalf("expected 1st non-UI error backoff ~45s, got %d", w1)
	}
	if wSib, _ := d.checkOrderErrorBackoff(context.Background(), "bot-zy", "ths"); wSib != 0 {
		t.Fatalf("expected non-UI rejection on bot-xy NOT to block sibling bot-zy, got %d", wSib)
	}
	d.recordOrderErrorBackoff("bot-xy", "ths", balErr)
	w2, _ := d.checkOrderErrorBackoff(context.Background(), "bot-xy", "ths")
	if w2 < 105 || w2 > 125 {
		t.Fatalf("expected 2nd non-UI error backoff ~120s, got %d", w2)
	}

	// 4. ResetBrokerOrderBackoff("ths") clears both per-bot & broker-wide backoff cleanly
	d.ResetBrokerOrderBackoff("ths")
	if wReset, _ := d.checkOrderErrorBackoff(context.Background(), "bot-xy", "ths"); wReset != 0 {
		t.Fatalf("expected ResetBrokerOrderBackoff to clear backoff, got %d", wReset)
	}
}
