package market

import (
	"fmt"
	"time"

	"quantpulse/internal/types"
)

// MarketSessionInfo describes the real-time exchange trading session state and exact next open timestamp.
type MarketSessionInfo struct {
	Market           types.MarketClass `json:"market"`
	MarketLabel      string            `json:"marketLabel"`
	IsOpen           bool              `json:"isOpen"`
	Phase            string            `json:"phase"` // OPEN | PRE_MARKET | LUNCH_BREAK | CLOSED_AFTER_HOURS | CLOSED_WEEKEND
	StatusLabel      string            `json:"statusLabel"`
	NextOpenAt       int64             `json:"nextOpenAt,omitempty"`
	NextOpenLabel    string            `json:"nextOpenLabel,omitempty"`
	SecondsUntilOpen int64             `json:"secondsUntilOpen"`
	CheckedAt        int64             `json:"checkedAt"`
}

var (
	// Fixed UTC+8 location — NEVER fails on minimal Windows/Linux images without tzdata!
	cstZone = time.FixedZone("CST", 8*3600)
	estZone = time.FixedZone("EST", -5*3600)
	edtZone = time.FixedZone("EDT", -4*3600)
)

// usEasternTime converts any UTC timestamp into exact America/New_York time (with US DST rules, zero tzdata needed).
func usEasternTime(t time.Time) time.Time {
	u := t.UTC()
	year := u.Year()
	// US DST starts 2nd Sunday of March at 02:00 EST (07:00 UTC)
	mar1 := time.Date(year, time.March, 1, 7, 0, 0, 0, time.UTC)
	daysToFirstSunMar := (7 - int(mar1.Weekday())) % 7
	dstStart := mar1.AddDate(0, 0, daysToFirstSunMar+7)
	// US DST ends 1st Sunday of November at 02:00 EDT (06:00 UTC)
	nov1 := time.Date(year, time.November, 1, 6, 0, 0, 0, time.UTC)
	daysToFirstSunNov := (7 - int(nov1.Weekday())) % 7
	dstEnd := nov1.AddDate(0, 0, daysToFirstSunNov)

	if !u.Before(dstStart) && u.Before(dstEnd) {
		return u.In(edtZone)
	}
	return u.In(estZone)
}

// usEasternWallTime converts an Eastern wall-clock date/time into exact UTC using the DST zone active at that target date/time.
func usEasternWallTime(year int, month time.Month, day, hour, minute int) time.Time {
	// Probe target UTC assuming EST (-5h); if that instant falls inside US EDT, re-anchor with EDT (-4h).
	candEST := time.Date(year, month, day, hour, minute, 0, 0, estZone).UTC()
	if usEasternTime(candEST).Location() == edtZone {
		return time.Date(year, month, day, hour, minute, 0, 0, edtZone).UTC()
	}
	return candEST
}

func weekdayCN(w time.Weekday) string {
	switch w {
	case time.Monday:
		return "周一"
	case time.Tuesday:
		return "周二"
	case time.Wednesday:
		return "周三"
	case time.Thursday:
		return "周四"
	case time.Friday:
		return "周五"
	case time.Saturday:
		return "周六"
	default:
		return "周日"
	}
}

// formatNextOpenCN formats target time in Beijing Time with friendly relative day wording.
func formatNextOpenCN(nowUTC, nextOpenUTC time.Time) string {
	nowBJ := nowUTC.In(cstZone)
	tgtBJ := nextOpenUTC.In(cstZone)
	nowDay := time.Date(nowBJ.Year(), nowBJ.Month(), nowBJ.Day(), 0, 0, 0, 0, cstZone)
	tgtDay := time.Date(tgtBJ.Year(), tgtBJ.Month(), tgtBJ.Day(), 0, 0, 0, 0, cstZone)
	dayDiff := int(tgtDay.Sub(nowDay).Hours() / 24)

	hhmm := tgtBJ.Format("15:04")
	switch dayDiff {
	case 0:
		return fmt.Sprintf("今日 %s 开盘", hhmm)
	case 1:
		return fmt.Sprintf("明日（%s）%s 开盘", weekdayCN(tgtBJ.Weekday()), hhmm)
	default:
		return fmt.Sprintf("%s（%s）%s 开盘", tgtBJ.Format("01-02"), weekdayCN(tgtBJ.Weekday()), hhmm)
	}
}

func nextWeekdayDate(d time.Time) time.Time {
	cur := d
	for cur.Weekday() == time.Saturday || cur.Weekday() == time.Sunday {
		cur = cur.AddDate(0, 0, 1)
	}
	return cur
}

// MarketSessionNow returns the live exchange session status at time.Now().
func MarketSessionNow(mkt types.MarketClass) MarketSessionInfo {
	return MarketSessionAt(mkt, time.Now().UTC())
}

// PrimaryMarketForBroker maps a broker ID to its primary exchange market class for session & trading-plan reporting.
func PrimaryMarketForBroker(brokerID string) types.MarketClass {
	switch brokerID {
	case "ths", "tencent":
		return types.MarketCNStock
	case "mt4", "mt5":
		return types.MarketForex
	case "alpaca":
		return types.MarketUSStock
	case "binance", "okx", "bybit":
		return types.MarketCrypto
	default:
		return types.MarketCNStock
	}
}

// MarketSessionAt computes the exact exchange open/closed status and next opening bell for any market at nowUTC.
func MarketSessionAt(mkt types.MarketClass, nowUTC time.Time) MarketSessionInfo {
	nowUTC = nowUTC.UTC()
	info := MarketSessionInfo{
		Market:    mkt,
		CheckedAt: nowUTC.Unix(),
	}

	switch mkt {
	case types.MarketCrypto:
		info.MarketLabel = "加密货币"
		info.IsOpen = true
		info.Phase = "OPEN"
		info.StatusLabel = "24/7 全天候交易中"
		return info

	case types.MarketCNStock:
		info.MarketLabel = "A股"
		bj := nowUTC.In(cstZone)
		wd := bj.Weekday()
		mins := bj.Hour()*60 + bj.Minute()
		if wd == time.Saturday || wd == time.Sunday {
			nextDay := nextWeekdayDate(time.Date(bj.Year(), bj.Month(), bj.Day()+1, 9, 30, 0, 0, cstZone))
			nextOpen := time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30, 0, 0, cstZone).UTC()
			info.Phase = "CLOSED_WEEKEND"
			info.StatusLabel = fmt.Sprintf("A股休市中（%s）", weekdayCN(wd))
			info.NextOpenAt = nextOpen.Unix()
			info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpen)
			info.SecondsUntilOpen = int64(nextOpen.Sub(nowUTC).Seconds())
			return info
		}
		// Continuous auction: 09:30–11:30 & 13:00–15:00 Beijing Time
		if (mins >= 9*60+30 && mins < 11*60+30) || (mins >= 13*60 && mins < 15*60) {
			info.IsOpen = true
			info.Phase = "OPEN"
			info.StatusLabel = "A股盘中交易中"
			return info
		}
		var nextOpen time.Time
		if mins < 9*60+30 {
			nextOpen = time.Date(bj.Year(), bj.Month(), bj.Day(), 9, 30, 0, 0, cstZone).UTC()
			if mins >= 9*60+15 {
				info.Phase = "PRE_MARKET"
				info.StatusLabel = "A股集合竞价中（09:30 正式开盘）"
			} else {
				info.Phase = "PRE_MARKET"
				info.StatusLabel = "A股盘前休市中"
			}
		} else if mins >= 11*60+30 && mins < 13*60 {
			nextOpen = time.Date(bj.Year(), bj.Month(), bj.Day(), 13, 0, 0, 0, cstZone).UTC()
			info.Phase = "LUNCH_BREAK"
			info.StatusLabel = "A股午间休市中（13:00 恢复交易）"
		} else {
			nextDay := nextWeekdayDate(time.Date(bj.Year(), bj.Month(), bj.Day()+1, 9, 30, 0, 0, cstZone))
			nextOpen = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30, 0, 0, cstZone).UTC()
			info.Phase = "CLOSED_AFTER_HOURS"
			info.StatusLabel = "A股已收盘"
		}
		info.NextOpenAt = nextOpen.Unix()
		info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpen)
		info.SecondsUntilOpen = int64(nextOpen.Sub(nowUTC).Seconds())
		return info

	case types.MarketHKStock:
		info.MarketLabel = "港股"
		bj := nowUTC.In(cstZone)
		wd := bj.Weekday()
		mins := bj.Hour()*60 + bj.Minute()
		if wd == time.Saturday || wd == time.Sunday {
			nextDay := nextWeekdayDate(time.Date(bj.Year(), bj.Month(), bj.Day()+1, 9, 30, 0, 0, cstZone))
			nextOpen := time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30, 0, 0, cstZone).UTC()
			info.Phase = "CLOSED_WEEKEND"
			info.StatusLabel = fmt.Sprintf("港股休市中（%s）", weekdayCN(wd))
			info.NextOpenAt = nextOpen.Unix()
			info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpen)
			info.SecondsUntilOpen = int64(nextOpen.Sub(nowUTC).Seconds())
			return info
		}
		if (mins >= 9*60+30 && mins < 12*60) || (mins >= 13*60 && mins < 16*60) {
			info.IsOpen = true
			info.Phase = "OPEN"
			info.StatusLabel = "港股盘中交易中"
			return info
		}
		var nextOpen time.Time
		if mins < 9*60+30 {
			nextOpen = time.Date(bj.Year(), bj.Month(), bj.Day(), 9, 30, 0, 0, cstZone).UTC()
			info.Phase = "PRE_MARKET"
			info.StatusLabel = "港股盘前休市中"
		} else if mins >= 12*60 && mins < 13*60 {
			nextOpen = time.Date(bj.Year(), bj.Month(), bj.Day(), 13, 0, 0, 0, cstZone).UTC()
			info.Phase = "LUNCH_BREAK"
			info.StatusLabel = "港股午间休市中"
		} else {
			nextDay := nextWeekdayDate(time.Date(bj.Year(), bj.Month(), bj.Day()+1, 9, 30, 0, 0, cstZone))
			nextOpen = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30, 0, 0, cstZone).UTC()
			info.Phase = "CLOSED_AFTER_HOURS"
			info.StatusLabel = "港股已收盘"
		}
		info.NextOpenAt = nextOpen.Unix()
		info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpen)
		info.SecondsUntilOpen = int64(nextOpen.Sub(nowUTC).Seconds())
		return info

	case types.MarketUSStock:
		info.MarketLabel = "美股"
		et := usEasternTime(nowUTC)
		wd := et.Weekday()
		mins := et.Hour()*60 + et.Minute()
		if wd != time.Saturday && wd != time.Sunday && mins >= 9*60+30 && mins < 16*60 {
			info.IsOpen = true
			info.Phase = "OPEN"
			info.StatusLabel = "美股盘中交易中"
			return info
		}
		var nextOpenUTC time.Time
		if wd == time.Saturday || wd == time.Sunday {
			nextDay := nextWeekdayDate(time.Date(et.Year(), et.Month(), et.Day()+1, 12, 0, 0, 0, time.UTC))
			nextOpenUTC = usEasternWallTime(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30)
			info.Phase = "CLOSED_WEEKEND"
			info.StatusLabel = "美股周末休市中"
		} else if mins < 9*60+30 {
			nextOpenUTC = usEasternWallTime(et.Year(), et.Month(), et.Day(), 9, 30)
			info.Phase = "PRE_MARKET"
			info.StatusLabel = "美股盘前休市中"
		} else {
			nextDay := nextWeekdayDate(time.Date(et.Year(), et.Month(), et.Day()+1, 12, 0, 0, 0, time.UTC))
			nextOpenUTC = usEasternWallTime(nextDay.Year(), nextDay.Month(), nextDay.Day(), 9, 30)
			info.Phase = "CLOSED_AFTER_HOURS"
			info.StatusLabel = "美股盘后休市中"
		}
		info.NextOpenAt = nextOpenUTC.Unix()
		info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpenUTC) + "（北京时间）"
		info.SecondsUntilOpen = int64(nextOpenUTC.Sub(nowUTC).Seconds())
		return info

	case types.MarketForex:
		info.MarketLabel = "外汇/黄金"
		et := usEasternTime(nowUTC)
		wd := et.Weekday()
		mins := et.Hour()*60 + et.Minute()
		// Global FX/Gold is 24/5: closed Friday 17:00 ET through Sunday 17:00 ET
		closed := (wd == time.Friday && mins >= 17*60) || wd == time.Saturday || (wd == time.Sunday && mins < 17*60)
		if !closed {
			info.IsOpen = true
			info.Phase = "OPEN"
			info.StatusLabel = "外汇/黄金 24小时交易中"
			return info
		}
		daysToSun := (7 - int(wd)) % 7
		sunDate := time.Date(et.Year(), et.Month(), et.Day()+daysToSun, 12, 0, 0, 0, time.UTC)
		nextOpenUTC := usEasternWallTime(sunDate.Year(), sunDate.Month(), sunDate.Day(), 17, 0)
		info.Phase = "CLOSED_WEEKEND"
		info.StatusLabel = "外汇/黄金周末休市中"
		info.NextOpenAt = nextOpenUTC.Unix()
		info.NextOpenLabel = formatNextOpenCN(nowUTC, nextOpenUTC) + "（北京时间）"
		info.SecondsUntilOpen = int64(nextOpenUTC.Sub(nowUTC).Seconds())
		return info

	default:
		info.MarketLabel = "A股"
		return MarketSessionAt(types.MarketCNStock, nowUTC)
	}
}

// CurrentTradingDayKey returns YYYY-MM-DD in Beijing Time (used for same-day stop-loss cooldown tracking).
func CurrentTradingDayKey(nowUTC time.Time) string {
	return nowUTC.In(cstZone).Format("2006-01-02")
}

// IsInOpeningNoiseWindow returns true during the first 90 seconds after CN/HK morning open (09:30:00–09:31:30 CST)
// so fresh BUY entries avoid wild call-auction spikes while protective stop-loss SELLs still execute at 09:30:00!
func IsInOpeningNoiseWindow(mkt types.MarketClass, nowUTC time.Time) bool {
	if mkt != types.MarketCNStock && mkt != types.MarketHKStock {
		return false
	}
	cst := nowUTC.In(cstZone)
	wd := cst.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	secs := cst.Hour()*3600 + cst.Minute()*60 + cst.Second()
	return secs >= 9*3600+30*60 && secs < 9*3600+31*60+30
}
