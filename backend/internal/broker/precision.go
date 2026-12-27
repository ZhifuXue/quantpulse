package broker

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// quantizeStep snaps val to an exchange lot/tick step without floating-point drift or scientific notation.
// When roundNearest is false (quantities), it floors downward so orders never exceed available balance.
func quantizeStep(val, step float64, roundNearest bool) (float64, string) {
	if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
		return 0, "0"
	}
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return val, strconv.FormatFloat(val, 'f', -1, 64)
	}
	decimals := stepDecimals(step)
	var snapped float64
	if roundNearest {
		snapped = math.Round(val/step) * step
	} else {
		snapped = math.Floor(val/step+1e-9) * step
	}
	if snapped < 0 {
		snapped = 0
	}
	pow := math.Pow(10, float64(decimals))
	snapped = math.Round(snapped*pow) / pow
	formatted := strconv.FormatFloat(snapped, 'f', decimals, 64)
	if decimals > 0 {
		formatted = strings.TrimRight(strings.TrimRight(formatted, "0"), ".")
	}
	if formatted == "" || formatted == "-0" {
		formatted = "0"
	}
	return snapped, formatted
}

func stepDecimals(step float64) int {
	if step <= 0 {
		return 8
	}
	s := strconv.FormatFloat(step, 'f', -1, 64)
	if idx := strings.IndexByte(s, '.'); idx >= 0 {
		return len(strings.TrimRight(s[idx+1:], "0"))
	}
	return 0
}

// CanonicalFXSymbol normalizes broker-suffixed MT4/MT5 symbols (e.g. XAUUSDm, XAUUSD.pro, GOLD, EURUSDc, USTEC)
// back to QuantPulse canonical symbols so position lookups, risk checks, and autopilot bots never mismatch.
func CanonicalFXSymbol(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	// Strip common delimiter suffixes (.pro, .ecn, .raw, .std, .m, .c, _i, -std, #, +)
	for _, sep := range []string{".", "_", "-", "#", "+", " "} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = s[:idx]
		}
	}
	// Map commodity & index aliases
	switch {
	case strings.HasPrefix(s, "GOLD") || strings.HasPrefix(s, "XAUUSD"):
		return "XAUUSD"
	case strings.HasPrefix(s, "SILVER") || strings.HasPrefix(s, "XAGUSD"):
		return "XAGUSD"
	case strings.HasPrefix(s, "USOIL") || strings.HasPrefix(s, "XTIUSD") || strings.HasPrefix(s, "WTI"):
		return "USOIL"
	case strings.HasPrefix(s, "UKOIL") || strings.HasPrefix(s, "XBRUSD") || strings.HasPrefix(s, "BRENT"):
		return "UKOIL"
	case strings.HasPrefix(s, "NAS100") || strings.HasPrefix(s, "USTEC") || strings.HasPrefix(s, "US100") || strings.HasPrefix(s, "NDX"):
		return "NAS100"
	case strings.HasPrefix(s, "US30") || strings.HasPrefix(s, "DJ30") || strings.HasPrefix(s, "WS30"):
		return "US30"
	case strings.HasPrefix(s, "SPX500") || strings.HasPrefix(s, "US500"):
		return "US500"
	}
	// 6-letter FX pairs with single-char broker suffix (e.g. EURUSDm, GBPUSDc, USDJPYr, AUDUSDx)
	if len(s) == 7 {
		base6 := s[:6]
		last := s[6]
		if (last == 'M' || last == 'C' || last == 'R' || last == 'X' || last == 'I' || last == 'E' || last == 'P' || last == 'S') && isLikelyFXPair(base6) {
			return base6
		}
	}
	if len(s) == 8 && strings.HasSuffix(s, "EC") && isLikelyFXPair(s[:6]) {
		return s[:6]
	}
	return s
}

func isLikelyFXPair(s string) bool {
	if len(s) != 6 {
		return false
	}
	ccys := map[string]bool{
		"USD": true, "EUR": true, "GBP": true, "JPY": true, "AUD": true,
		"NZD": true, "CAD": true, "CHF": true, "CNH": true, "HKD": true,
		"SGD": true, "XAU": true, "XAG": true,
	}
	return ccys[s[:3]] && ccys[s[3:]]
}

// formatBrokerQty validates and formats quantity against exchange min/max/step rules.
func formatBrokerQty(sym string, qty, step, minQty, maxQty float64) (float64, string, error) {
	snapped, str := quantizeStep(qty, step, false)
	if snapped <= 0 {
		return 0, "", fmt.Errorf("%s 委托数量 %.6f 低于交易所最小精度步长 %.6f", sym, qty, step)
	}
	if minQty > 0 && snapped+1e-12 < minQty {
		return 0, "", fmt.Errorf("%s 委托数量 %s 低于交易所最小下单量 %s", sym, str, strconv.FormatFloat(minQty, 'f', -1, 64))
	}
	if maxQty > 0 && snapped-1e-12 > maxQty {
		return 0, "", fmt.Errorf("%s 委托数量 %s 超过交易所单笔最大下单量 %s", sym, str, strconv.FormatFloat(maxQty, 'f', -1, 64))
	}
	return snapped, str, nil
}
