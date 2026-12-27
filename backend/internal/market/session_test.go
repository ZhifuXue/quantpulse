package market

import (
	"strings"
	"testing"
	"time"

	"quantpulse/internal/types"
)

func TestMarketSessionCNAndGlobal(t *testing.T) {
	// Sunday Dec 27, 2026 22:00 Beijing Time -> CN_STOCK must be CLOSED_WEEKEND, next open Monday 09:30 Beijing Time!
	sunBJ := time.Date(2026, 12, 27, 22, 0, 0, 0, cstZone)
	cnSun := MarketSessionAt(types.MarketCNStock, sunBJ.UTC())
	if cnSun.IsOpen || cnSun.Phase != "CLOSED_WEEKEND" {
		t.Fatalf("expected Sunday CN_STOCK CLOSED_WEEKEND, got %+v", cnSun)
	}
	if !strings.Contains(cnSun.NextOpenLabel, "明日（周一）09:30") {
		t.Fatalf("expected NextOpenLabel to say 明日（周一）09:30, got %q", cnSun.NextOpenLabel)
	}
	if cnSun.SecondsUntilOpen != 11*3600+30*60 {
		t.Fatalf("expected 11h30m until open, got %ds", cnSun.SecondsUntilOpen)
	}

	// Monday Dec 28, 2026 09:31 Beijing Time -> CN_STOCK OPEN
	monOpen := time.Date(2026, 12, 28, 9, 31, 0, 0, cstZone)
	cnOpen := MarketSessionAt(types.MarketCNStock, monOpen.UTC())
	if !cnOpen.IsOpen || cnOpen.Phase != "OPEN" {
		t.Fatalf("expected Monday 09:31 CN_STOCK OPEN, got %+v", cnOpen)
	}

	// Monday Dec 28, 2026 12:00 Beijing Time -> CN_STOCK LUNCH_BREAK, next open 今日 13:00
	monLunch := time.Date(2026, 12, 28, 12, 0, 0, 0, cstZone)
	cnLunch := MarketSessionAt(types.MarketCNStock, monLunch.UTC())
	if cnLunch.IsOpen || cnLunch.Phase != "LUNCH_BREAK" || !strings.Contains(cnLunch.NextOpenLabel, "今日 13:00") {
		t.Fatalf("expected LUNCH_BREAK next 13:00, got %+v", cnLunch)
	}

	// Friday Dec 25, 2026 16:00 Beijing Time -> CN_STOCK CLOSED_AFTER_HOURS, next open Monday Dec 28 09:30
	friAfter := time.Date(2026, 12, 25, 16, 0, 0, 0, cstZone)
	cnFri := MarketSessionAt(types.MarketCNStock, friAfter.UTC())
	if cnFri.IsOpen || cnFri.Phase != "CLOSED_AFTER_HOURS" || !strings.Contains(cnFri.NextOpenLabel, "12-28（周一）09:30") {
		t.Fatalf("expected Friday after-hours -> Monday 12-28 09:30, got %+v", cnFri)
	}

	// Crypto is ALWAYS open 24/7
	if cr := MarketSessionAt(types.MarketCrypto, sunBJ.UTC()); !cr.IsOpen {
		t.Fatalf("expected CRYPTO open 24/7, got %+v", cr)
	}
}
