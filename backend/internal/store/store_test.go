package store

import (
	"os"
	"path/filepath"
	"testing"

	"quantpulse/internal/types"
)

func TestZeroLossBackupAndCorruptionRecovery(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("store.New failed: %v", err)
	}

	// 1. Save realistic user data: real broker config, preferences, liveSync positions, running bots
	err = st.Update(func(ps *PersistedState) {
		ps.Preferences.DefaultBroker = "ths"
		ps.Preferences.RiskProfile = "conservative"
		ps.Bots = []types.BotInstance{
			{
				ID:            "bot-live-1",
				Name:          "沪深300ETF · 全自动智驾托管",
				BrokerID:      "ths",
				Symbol:        "sh510300",
				Status:        "running",
				StrategyID:    "symbol_apex_fusion",
				RiskLevel:     35,
				AllocatedCash: 50000,
			},
		}
		ps.LiveSyncAccounts["ths"] = types.AccountSnapshot{
			BrokerID:   "ths",
			BrokerName: "国投证券实盘",
			Equity:     128500,
			Cash:       42000,
		}
		ps.LiveSyncPositions["ths"] = map[string]types.Position{
			"sh510300": {
				BrokerID: "ths",
				Symbol:   "sh510300",
				Quantity: 20000,
				AvgCost:  4.12,
			},
		}
	})
	if err != nil {
		t.Fatalf("first update failed: %v", err)
	}

	// Trigger a second update so rolling state.json.bak gets populated with the verified previous state,
	// then take a pre-update checkpoint!
	err = st.Update(func(ps *PersistedState) {
		ps.Preferences.Theme = "dark"
	})
	if err != nil {
		t.Fatalf("second update failed: %v", err)
	}
	if err := st.CreatePreUpdateBackup(); err != nil {
		t.Fatalf("CreatePreUpdateBackup failed: %v", err)
	}

	// Verify both .bak and .pre-update exist
	for _, fname := range []string{"state.json", "state.json.bak", "state.json.pre-update"} {
		if _, err := os.Stat(filepath.Join(dir, fname)); err != nil {
			t.Fatalf("expected %s to exist: %v", fname, err)
		}
	}

	// 2. Simulate abrupt power-off / partial write corrupting state.json AND state.json.bak
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{corrupted-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json.bak"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Re-open store: MUST recover 100% of user data + running trading tasks from state.json.pre-update!
	recovered, err := New(dir)
	if err != nil {
		t.Fatalf("recovery store.New failed: %v", err)
	}
	snap := recovered.Snapshot()
	if snap.Preferences.DefaultBroker != "ths" || snap.Preferences.RiskProfile != "conservative" || snap.Preferences.Theme != "dark" {
		t.Fatalf("preferences lost during recovery: %+v", snap.Preferences)
	}
	if len(snap.Bots) != 1 || snap.Bots[0].ID != "bot-live-1" || snap.Bots[0].Status != "running" {
		t.Fatalf("running bots lost during recovery: %+v", snap.Bots)
	}
	if snap.LiveSyncAccounts["ths"].Equity != 128500 {
		t.Fatalf("live account lost during recovery: %+v", snap.LiveSyncAccounts["ths"])
	}
	if snap.LiveSyncPositions["ths"]["sh510300"].Quantity != 20000 {
		t.Fatalf("live holdings lost during recovery: %+v", snap.LiveSyncPositions["ths"])
	}
}
