package autopilot

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/types"
)

// BuildTradeHealthReport runs a zero-order, read-only 5-point diagnostic across quotes, broker login,
// running bots, 100-share affordability, and risk/error telemetry so any user can immediately tell
// whether 0 orders today means "healthy waiting for a setup" vs "blocked by funds/shield" vs "a real error".
func (d *Daemon) BuildTradeHealthReport(ctx context.Context, brokerID string, activeProbe bool) types.TradeHealthReport {
	nowUTC := time.Now().UTC()
	todayKey := market.CurrentTradingDayKey(nowUTC)
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = strings.ToLower(strings.TrimSpace(d.store.Snapshot().Preferences.DefaultBroker))
	}
	if bid == "" {
		bid = "paper"
	}

	snap := d.store.Snapshot()
	allBots := d.ListBots()
	var brokerBots []types.BotInstance
	runningBots := 0
	for _, b := range allBots {
		bBid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bBid == "" {
			bBid = "paper"
		}
		if bBid != bid {
			continue
		}
		brokerBots = append(brokerBots, b)
		if b.Status == "running" {
			runningBots++
		}
	}
	sort.Slice(brokerBots, func(i, j int) bool {
		if brokerBots[i].Status != brokerBots[j].Status {
			return brokerBots[i].Status == "running"
		}
		return brokerBots[i].Symbol < brokerBots[j].Symbol
	})

	primaryMkt := market.PrimaryMarketForBroker(bid)
	if len(brokerBots) > 0 {
		primaryMkt = brokerBots[0].Market
	}
	sess := market.MarketSessionAt(primaryMkt, nowUTC)

	var prof types.BrokerProfile
	var acct types.AccountSnapshot
	var positions []types.Position
	brokerLabel := "免费模拟盘"
	brokerOnline := bid == "paper"
	brokerErrMsg := ""
	needsElevation := false
	isDirectReal := false

	if ad, err := d.brokers.Get(bid); err == nil {
		prof = ad.Profile()
		if bid == "paper" {
			brokerLabel = "免费模拟盘"
		} else if prof.Meta != nil && strings.TrimSpace(prof.Meta["brokerLabel"]) != "" {
			brokerLabel = strings.TrimSpace(prof.Meta["brokerLabel"])
		} else if prof.Name != "" {
			brokerLabel = prof.Name
		}
		isDirectReal = broker.IsDirectExternalBroker(prof)
		if prof.Mode == "live_sync" || bid == "paper" {
			brokerOnline = true
		} else {
			brokerOnline = prof.Connected
		}

		cachedAcct, hasCached := snap.LastDirectAccounts[bid]
		shouldLiveQuery := activeProbe || bid == "paper" || prof.Mode == "live_sync" || sess.IsOpen || !hasCached
		if shouldLiveQuery {
			qctx, qcancel := context.WithTimeout(broker.WithSilentWin32Read(ctx), 5*time.Second)
			a, aerr := ad.GetAccount(qctx)
			if aerr == nil {
				acct = a
				brokerOnline = true
				if pos, perr := ad.GetPositions(qctx); perr == nil {
					positions = pos
				} else if hasCached {
					positions = append([]types.Position(nil), snap.LastDirectPositions[bid]...)
				}
			} else {
				if elevErr, ok := broker.AsElevationRequired(aerr); ok {
					needsElevation = true
					brokerErrMsg = elevErr.Reason
				} else {
					brokerErrMsg = aerr.Error()
				}
				if isDirectReal {
					brokerOnline = false
				}
				if hasCached {
					acct = cachedAcct
					positions = append([]types.Position(nil), snap.LastDirectPositions[bid]...)
				}
			}
			qcancel()
		} else {
			acct = cachedAcct
			positions = append([]types.Position(nil), snap.LastDirectPositions[bid]...)
		}
	} else {
		brokerErrMsg = err.Error()
	}

	posMap := make(map[string]types.Position, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			posMap[market.CanonicalSymbol(p.Symbol, p.Market)] = p
		}
	}

	// 1. Live Quote & K-line Connectivity Check
	probeSym := "sh510300"
	if len(brokerBots) > 0 {
		probeSym = brokerBots[0].Symbol
	} else if primaryMkt == types.MarketUSStock {
		probeSym = "usAAPL"
	} else if primaryMkt == types.MarketForex {
		probeSym = "XAUUSD"
	} else if primaryMkt == types.MarketCrypto {
		probeSym = "BTCUSDT"
	}
	preferredSrc := ""
	if bid == "tencent" || bid == "ths" || bid == "binance" || bid == "okx" {
		preferredSrc = bid
	}
	qctx, qcancel := context.WithTimeout(ctx, 5*time.Second)
	probeQ, _ := d.router.GetQuote(qctx, probeSym, preferredSrc)
	var barSrc string
	var barCount int
	if activeProbe {
		bars, bsrc, _ := d.router.GetKlines(qctx, probeSym, "1d", 120, preferredSrc)
		barSrc = bsrc
		barCount = len(bars)
	}
	qcancel()

	quoteCheck := types.TradeHealthCheck{
		Key:    "quotes",
		Label:  "实时行情通道",
		Status: "ok",
	}
	if probeQ.Price <= 0 || probeQ.Source == "offline_sim" || (activeProbe && (barSrc == "offline_sim" || barCount < 25)) {
		quoteCheck.Status = "error"
		quoteCheck.Summary = "行情通道暂不可用（已拒用离线价）"
		quoteCheck.Detail = fmt.Sprintf("标的 %s 当前无法拉取实时行情/K线；为保护资金安全，系统在行情恢复前不会向实盘下单。", probeSym)
	} else {
		latStr := ""
		if probeQ.LatencyMs > 0 {
			latStr = fmt.Sprintf(" · 延迟 %dms", probeQ.LatencyMs)
		}
		quoteCheck.Summary = fmt.Sprintf("实时畅通（%s 现价 %.3f%s）", probeSym, probeQ.Price, latStr)
		if activeProbe && barCount > 0 {
			quoteCheck.Detail = fmt.Sprintf("已完成实时行情与 %d 根历史 K 线联动探测（来源：%s），非离线模拟数据。", barCount, probeQ.Source)
		}
	}

	// 2. Broker Connection & Login Status Check
	brokerCheck := types.TradeHealthCheck{
		Key:    "broker",
		Label:  "券商实盘登录态",
		Status: "ok",
	}
	switch {
	case bid == "paper":
		brokerCheck.Summary = fmt.Sprintf("模拟盘就绪（可用资金 ¥%.0f）", acct.BuyingPower)
	case prof.Mode == "live_sync":
		brokerCheck.Summary = fmt.Sprintf("实盘同步账本已就绪（可用资金 ¥%.0f）", acct.BuyingPower)
		brokerCheck.Detail = "当前使用免客户端实盘同步模式，策略信号与持仓账本实时联动。"
	case needsElevation:
		brokerCheck.Status = "error"
		brokerCheck.Summary = "缺少 Windows 管理员权限（被系统安全隔离拦截）"
		brokerCheck.Detail = brokerErrMsg
	case !brokerOnline:
		if sess.IsOpen || activeProbe {
			brokerCheck.Status = "error"
			brokerCheck.Summary = "未检测到券商客户端登录在线"
		} else {
			brokerCheck.Status = "warn"
			brokerCheck.Summary = "休市离线快照（开盘前打开券商客户端即可自动重连）"
		}
		if brokerErrMsg != "" {
			brokerCheck.Detail = brokerErrMsg
		} else {
			brokerCheck.Detail = "请先打开并登录电脑上的券商交易软件，QuantPulse 会在后台自动接管恢复直连。"
		}
	default:
		bp := acct.BuyingPower
		if bp <= 0 {
			bp = acct.Cash
		}
		brokerCheck.Summary = fmt.Sprintf("实盘在线可下单（总资产 ¥%.0f · 可用 ¥%.0f）", acct.Equity, bp)
	}

	// 3. Aggregate Today's Bot Telemetry & Per-Bot Affordability
	var (
		totOpenCycles    int64
		totHoldCycles    int64
		totBuySignals    int64
		totSellSignals   int64
		totSkippedCycles int64
		totErrorCycles   int64
		totOrdersPlaced  int64
		unaffordableSyms []string
		suboptimalSlots  []string
		lastBotIssueAt   int64
		lastBotIssueMsg  string
	)

	// Also cross-check today's persisted orders on this broker (including orders placed before restart!)
	var todayBrokerOrders int64
	for _, o := range snap.Orders {
		oBid := strings.ToLower(strings.TrimSpace(o.BrokerID))
		if oBid == "" {
			oBid = "paper"
		}
		if oBid != bid {
			continue
		}
		if o.Status == types.OrderRejected || o.Status == types.OrderCanceled {
			continue
		}
		if o.CreatedAt > 0 && market.CurrentTradingDayKey(time.Unix(o.CreatedAt, 0).UTC()) == todayKey {
			todayBrokerOrders++
		}
	}

	bpAvail := acct.BuyingPower
	if bpAvail <= 0 {
		bpAvail = acct.Cash
	}
	equityAvail := acct.Equity
	if equityAvail <= 0 {
		equityAvail = bpAvail
	}
	rcfg := d.guardian.Config()

	digests := make([]types.BotHealthDigest, 0, len(brokerBots))
	for _, b := range brokerBots {
		canon := market.CanonicalSymbol(b.Symbol, b.Market)
		pos := posMap[canon]
		isSameDay := b.TelemetryDay == todayKey
		openCyc, holdCyc, buySig, sellSig, skipCyc, errCyc, ordCnt := int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)
		var issueAt int64
		var issueReason string
		if isSameDay {
			openCyc = b.TodayOpenCycles
			holdCyc = b.TodayHoldCycles
			buySig = b.TodayBuySignals
			sellSig = b.TodaySellSignals
			skipCyc = b.TodaySkippedCycles
			errCyc = b.TodayErrorCycles
			ordCnt = b.TodayOrdersPlaced
			issueAt = b.LastIssueAt
			issueReason = b.LastIssueReason
		}
		totOpenCycles += openCyc
		totHoldCycles += holdCyc
		totBuySignals += buySig
		totSellSignals += sellSig
		totSkippedCycles += skipCyc
		totErrorCycles += errCyc
		totOrdersPlaced += ordCnt
		if issueReason != "" && issueAt >= lastBotIssueAt {
			lastBotIssueAt = issueAt
			lastBotIssueMsg = fmt.Sprintf("[%s] %s", b.DisplayName, issueReason)
		}

		px := b.LastPrice
		if px <= 0 && pos.CurrentPrice > 0 {
			px = pos.CurrentPrice
		}
		if px <= 0 {
			if q, qerr := d.router.GetQuote(ctx, b.Symbol, preferredSrc); qerr == nil && q.Price > 0 {
				px = q.Price
			}
		}
		minLotCost := 0.0
		affordable := true
		if px > 0 && math.Abs(pos.Quantity) <= 1e-8 && b.Status == "running" {
			minLotCost, _ = MinLotCostForSymbol(b.Market, b.Symbol, bid, px)
			if minLotCost > 0 {
				maxAccountLotCap := math.MaxFloat64
				if bpAvail > 0 {
					safeBP := bpAvail * 0.985
					if b.Market == types.MarketCNStock && safeBP > 50 {
						safeBP -= 10.0
					}
					if safeBP < maxAccountLotCap {
						maxAccountLotCap = safeBP
					}
				}
				if equityAvail > 0 && rcfg.MaxSingleOrderPct > 0 {
					capSingle := equityAvail * (rcfg.MaxSingleOrderPct / 100.0) * 0.985
					if capSingle < maxAccountLotCap {
						maxAccountLotCap = capSingle
					}
				}
				if equityAvail > 0 && rcfg.MaxSymbolExposurePct > 0 {
					capSym := equityAvail * (rcfg.MaxSymbolExposurePct / 100.0) * 0.985
					if capSym < maxAccountLotCap {
						maxAccountLotCap = capSym
					}
				}
				lbl := b.DisplayName
				if lbl == "" {
					lbl = b.Symbol
				}
				if maxAccountLotCap != math.MaxFloat64 && maxAccountLotCap < minLotCost {
					affordable = false
					unaffordableSyms = append(unaffordableSyms, fmt.Sprintf("%s（1手约需 ¥%.0f，账户/风控可配 ¥%.0f）", lbl, minLotCost, math.Max(0, maxAccountLotCap)))
				} else if b.AllocatedCash > 0 && b.AllocatedCash < minLotCost {
					// Account CAN afford 1 lot via dynamic borrowing / rebalance, only the static equal split is too tight!
					suboptimalSlots = append(suboptimalSlots, fmt.Sprintf("%s（1手约需 ¥%.0f，当前分配 ¥%.0f）", lbl, minLotCost, b.AllocatedCash))
				}
			}
		}

		detail := b.LastNoTradeDetail
		if detail == "" {
			if b.LastError != "" {
				detail = b.LastError
			} else if b.LastReason != "" {
				detail = PlainSignalReason(b.LastReason)
			} else if b.Status != "running" {
				detail = "策略当前处于暂停状态，未参与自动下单"
			} else {
				detail = "策略运行正常，等待高胜率信号"
			}
		}
		cat := b.LastNoTradeCategory
		if cat == "" {
			switch {
			case b.LastError != "":
				cat = "ORDER_ERROR"
			case !sess.IsOpen:
				cat = "MARKET_CLOSED"
			case math.Abs(pos.Quantity) > 1e-8:
				cat = "HOLDING_PROTECT"
			default:
				cat = "WAITING_SIGNAL"
			}
		}

		digests = append(digests, types.BotHealthDigest{
			BotID:               b.ID,
			Symbol:              b.Symbol,
			DisplayName:         b.DisplayName,
			Market:              b.Market,
			Status:              b.Status,
			StrategyID:          b.StrategyID,
			LastPrice:           px,
			MinLotCost:          minLotCost,
			AllocatedCash:       b.AllocatedCash,
			Affordable:          affordable,
			HeldQty:             pos.Quantity,
			TodayOpenCycles:     openCyc,
			TodayHoldCycles:     holdCyc,
			TodayBuySignals:     buySig,
			TodaySellSignals:    sellSig,
			TodaySkippedCycles:  skipCyc,
			TodayErrorCycles:    errCyc,
			TodayOrdersPlaced:   ordCnt,
			LastSignal:          b.LastSignal,
			LastNoTradeCategory: cat,
			LastNoTradeDetail:   detail,
			LastIssueAt:         issueAt,
			LastIssueReason:     issueReason,
			LastRunAt:           b.LastRunAt,
		})
	}
	if todayBrokerOrders > totOrdersPlaced {
		totOrdersPlaced = todayBrokerOrders
	}

	// 4. Bots & Intraday Heartbeat Check
	botsCheck := types.TradeHealthCheck{
		Key:    "bots",
		Label:  "自动策略巡检心跳",
		Status: "ok",
	}
	isPostOpenWeekday := sess.Phase == "OPEN" || sess.Phase == "LUNCH_BREAK" || sess.Phase == "CLOSED_AFTER_HOURS"
	if runningBots == 0 {
		botsCheck.Status = "warn"
		if len(brokerBots) > 0 {
			botsCheck.Summary = fmt.Sprintf("当前 %d 个策略全部处于暂停状态", len(brokerBots))
			botsCheck.Detail = "暂停状态下不会自动买卖，点策略卡片上的「继续运行」即可恢复。"
		} else {
			botsCheck.Summary = "当前账户尚未启动任何自动炒股策略"
			botsCheck.Detail = "去左侧「自动炒股」一键选股启动后，盘中将自动盯盘买卖。"
		}
	} else if totOpenCycles == 0 && totOrdersPlaced == 0 && isPostOpenWeekday {
		botsCheck.Status = "warn"
		botsCheck.Summary = fmt.Sprintf("%d 个策略运行中，但今日盘中记录 0 次巡检", runningBots)
		botsCheck.Detail = "今日 9:30–15:00 盘中未记录到运行心跳（可能是盘中未打开软件、电脑休眠合盖，或刚更新/刚启动策略）。下次开盘保持软件打开即可自动执行。"
	} else if totOpenCycles > 0 {
		botsCheck.Summary = fmt.Sprintf("%d 个策略运行中 · 今日盘中已巡检 %d 次（观望 %d / 买点 %d / 异常 %d）",
			runningBots, totOpenCycles, totHoldCycles, totBuySignals, totErrorCycles)
	} else {
		botsCheck.Summary = fmt.Sprintf("%d 个策略已就绪，等待开盘自动唤醒", runningBots)
	}

	// 5. Affordability Check (100-share A-share/HK minimum lot + dynamic budget balance)
	affordCheck := types.TradeHealthCheck{
		Key:    "affordability",
		Label:  "资金与整手买入门槛",
		Status: "ok",
	}
	if len(unaffordableSyms) > 0 {
		affordCheck.Status = "warn"
		affordCheck.Summary = fmt.Sprintf("%d 只标的当前账户可用资金/风控上限不足买 1 手（100股）", len(unaffordableSyms))
		affordCheck.Detail = "触发买点也会被安全跳过以免废单：" + strings.Join(unaffordableSyms, "；") + "。建议换用低价 ETF（如沪深300ETF）或适当减少同时托管股票数量。"
	} else if len(suboptimalSlots) > 0 {
		affordCheck.Status = "warn"
		affordCheck.Summary = fmt.Sprintf("%d 只标的单票均分预算不足 1 手，但账户总资金足够（可一键最优重算）", len(suboptimalSlots))
		affordCheck.Detail = "盘中触发买点时系统会自动借调空仓标的闲置资金补足 100 股，也可点击「一键最优重算预算」立即按整手最优重排：" + strings.Join(suboptimalSlots, "；")
	} else if bpAvail <= 0 && len(positions) == 0 && runningBots > 0 && brokerOnline {
		affordCheck.Status = "warn"
		affordCheck.Summary = "可用资金为 ¥0，无法开新仓"
		affordCheck.Detail = "请确认券商账户中有可用资金或已正确同步余额。"
	} else {
		affordCheck.Summary = fmt.Sprintf("可用资金 ¥%.0f，全部监控标的满足最小建仓门槛（盘中支持动态借调闲置资金）", bpAvail)
	}

	// 6. Risk Guardian & Today's Preserved Issues Check
	riskCheck := types.TradeHealthCheck{
		Key:    "risk",
		Label:  "风控守卫与今日报错记录",
		Status: "ok",
	}
	riskBlocked := false
	switch {
	case rcfg.KillSwitchActive:
		riskBlocked = true
		riskCheck.Status = "error"
		riskCheck.Summary = "紧急全部停止已开启（拦截全部下单）"
		riskCheck.Detail = "您或系统此前开启了「紧急全部停止」，解除前所有自动与手动委托均会被拦截。"
	case rcfg.MaxDailyLossPct > 0 && acct.TodayPnLPct <= -rcfg.MaxDailyLossPct:
		riskBlocked = true
		riskCheck.Status = "error"
		riskCheck.Summary = fmt.Sprintf("触发当日亏损保护（今日 %.2f%% <= -%.1f%%）", acct.TodayPnLPct, rcfg.MaxDailyLossPct)
		riskCheck.Detail = "今日亏损触及风控红线，系统已自动暂停开新仓（仅允许平仓止损）。"
	case rcfg.MaxDrawdownPct > 0 && acct.DrawdownPct >= rcfg.MaxDrawdownPct:
		riskBlocked = true
		riskCheck.Status = "error"
		riskCheck.Summary = fmt.Sprintf("触发最大回撤保护（当前 %.2f%% >= %.1f%%）", acct.DrawdownPct, rcfg.MaxDrawdownPct)
		riskCheck.Detail = "账户累计回撤触及上限，系统已自动暂停开新仓保护本金。"
	case totErrorCycles > 0:
		riskCheck.Status = "error"
		riskCheck.Summary = fmt.Sprintf("今日盘中发生 %d 次报错/拒单", totErrorCycles)
		riskCheck.Detail = lastBotIssueMsg
	case totSkippedCycles > 0:
		riskCheck.Status = "warn"
		riskCheck.Summary = fmt.Sprintf("今日 %d 次信号被防追高/资金/冷静期护盾拦截", totSkippedCycles)
		riskCheck.Detail = lastBotIssueMsg
	default:
		riskCheck.Summary = "4 道防亏护盾正常待命 · 今日 0 次系统报错"
	}

	// Collect today's ERROR / WARN / RISK audit events (newest first, capped at 12)
	var recentIssues []types.TradeHealthIssue
	for i := len(snap.AuditEvents) - 1; i >= 0 && len(recentIssues) < 12; i-- {
		ev := snap.AuditEvents[i]
		if ev.Level != "ERROR" && ev.Level != "WARN" && ev.Level != "RISK" {
			continue
		}
		if ev.Timestamp > 0 && market.CurrentTradingDayKey(time.Unix(ev.Timestamp, 0).UTC()) != todayKey {
			continue
		}
		recentIssues = append(recentIssues, types.TradeHealthIssue{
			Timestamp: ev.Timestamp,
			TimeStr:   ev.TimeStr,
			Level:     ev.Level,
			Category:  ev.Category,
			Message:   ev.Message,
			Details:   ev.Details,
		})
	}

	checks := []types.TradeHealthCheck{quoteCheck, brokerCheck, botsCheck, affordCheck, riskCheck}

	// 7. Compute Single Unambiguous Top-Level Verdict!
	rep := types.TradeHealthReport{
		BrokerID:           bid,
		BrokerLabel:        brokerLabel,
		TradingDay:         todayKey,
		CheckedAt:          nowUTC.Unix(),
		ProbedLive:         activeProbe,
		MarketOpen:         sess.IsOpen,
		MarketStatusLabel:  sess.StatusLabel,
		TotalRunningBots:   runningBots,
		TodayOpenCycles:    totOpenCycles,
		TodayHoldCycles:    totHoldCycles,
		TodayBuySignals:    totBuySignals,
		TodaySellSignals:   totSellSignals,
		TodaySkippedCycles: totSkippedCycles,
		TodayErrorCycles:   totErrorCycles,
		TodayOrdersPlaced:  totOrdersPlaced,
		Checks:             checks,
		BotDigests:         digests,
		RecentIssues:       recentIssues,
	}

	switch {
	case needsElevation:
		rep.Verdict = "error_blocked"
		rep.VerdictBadge = "🔴 检测到权限受阻（并非没机会）"
		rep.Headline = "券商客户端以管理员身份运行，系统安全隔离拦截了自动下单"
		rep.Explanation = brokerErrMsg
		rep.ActionHint = "点击右侧「申请管理员权限」授权重启后即可恢复全自动下单"
		rep.ActionType = "elevate"
	case riskBlocked:
		rep.Verdict = "error_blocked"
		rep.VerdictBadge = "🔴 风控红线已拦截下单"
		rep.Headline = riskCheck.Summary
		rep.Explanation = riskCheck.Detail
		rep.ActionHint = "请确认风险状态或前往风控中心解除「紧急全部停止」"
		rep.ActionType = "unlock_risk"
	case quoteCheck.Status == "error":
		rep.Verdict = "error_blocked"
		rep.VerdictBadge = "🔴 行情通道异常（已安全停单）"
		rep.Headline = "实时行情拉取失败，系统为防误下单已主动暂停交易"
		rep.Explanation = quoteCheck.Detail
		rep.ActionHint = "请检查网络连接后重新点「立即自检」"
		rep.ActionType = "none"
	case brokerCheck.Status == "error":
		rep.Verdict = "error_blocked"
		rep.VerdictBadge = "🔴 券商未登录在线（并非没机会）"
		rep.Headline = fmt.Sprintf("未能连上【%s】实盘交易端，因此无法发出真实委托", brokerLabel)
		rep.Explanation = brokerCheck.Detail
		rep.ActionHint = "请打开并登录电脑上的券商交易软件，或点「一键唤醒/重连券商」"
		rep.ActionType = "wake_broker"
	case totErrorCycles > 0 && totOrdersPlaced == 0:
		rep.Verdict = "error_blocked"
		rep.VerdictBadge = fmt.Sprintf("🔴 今日发生 %d 次报错/拒单（导致未成交）", totErrorCycles)
		rep.Headline = fmt.Sprintf("今日盘中巡检 %d 次中出现 %d 次交易报错，阻碍了自动下单", totOpenCycles, totErrorCycles)
		rep.Explanation = fmt.Sprintf("最近一次异常：%s（下方可展开查看完整明细）。", lastBotIssueMsg)
		rep.ActionHint = "请根据下方异常提示修复券商连接、权限或资金后重新自检"
		rep.ActionType = "wake_broker"
	case runningBots == 0:
		rep.Verdict = "warning_idle"
		rep.VerdictBadge = "🟡 暂未开启自动炒股策略"
		rep.Headline = fmt.Sprintf("当前【%s】有 0 个运行中的自动策略，因此不会自动下单", brokerLabel)
		rep.Explanation = "交易通道本身没有报错；如希望软件自动盯盘买卖，请开启至少 1 个自动炒股策略。"
		rep.ActionHint = "点击「去自动炒股」一键选股并启动全自动托管"
		rep.ActionType = "start_autopilot"
	case totOrdersPlaced > 0:
		rep.Verdict = "healthy_traded"
		rep.VerdictBadge = fmt.Sprintf("🟢 系统正常 · 今日已自动下单 %d 笔", totOrdersPlaced)
		rep.Headline = fmt.Sprintf("今日交易链路 100%% 畅通，已完成 %d 笔自动委托（盘中巡检 %d 次）", totOrdersPlaced, totOpenCycles)
		rep.Explanation = "行情、券商连接与 4 道防亏护盾均正常工作。"
		rep.ActionType = "none"
	case totSkippedCycles > 0 || len(unaffordableSyms) > 0:
		rep.Verdict = "warning_skipped"
		rep.VerdictBadge = "🟡 曾出现买点/门槛受限（已被安全拦截）"
		if totSkippedCycles > 0 {
			rep.Headline = fmt.Sprintf("今日策略曾触发买点，但有 %d 次因资金不足 1 手或防追高/冷静期护盾未下单", totSkippedCycles)
			rep.Explanation = fmt.Sprintf("最近一次跳过原因：%s。这不是程序卡死，而是防亏与资金门槛保护生效。", lastBotIssueMsg)
		} else {
			rep.Headline = fmt.Sprintf("当前有 %d 只标的可用资金不足买入 100 股（1手）", len(unaffordableSyms))
			rep.Explanation = affordCheck.Detail
		}
		if len(suboptimalSlots) > 0 && len(unaffordableSyms) == 0 {
			rep.ActionHint = "点击右侧「一键最优重算预算」，自动把账户总预算按整手门槛动态调配到最优"
			rep.ActionType = "optimize_budget"
		} else {
			rep.ActionHint = "可切换更亲民的低价 ETF 或减少同时托管标的数以集中资金"
			rep.ActionType = "start_autopilot"
		}
	case len(suboptimalSlots) > 0:
		rep.Verdict = "warning_skipped"
		rep.VerdictBadge = "🟡 单票预算均分偏紧（一键重算即可最优分配）"
		rep.Headline = fmt.Sprintf("有 %d 只标的单票均分预算不足 1 手，但账户总资金足够整手建仓", len(suboptimalSlots))
		rep.Explanation = affordCheck.Detail
		rep.ActionHint = "点击右侧「一键最优重算预算」，立即按整手门槛将总预算调配到最优"
		rep.ActionType = "optimize_budget"
	case totOpenCycles == 0 && isPostOpenWeekday:
		rep.Verdict = "warning_idle"
		rep.VerdictBadge = "🟡 今日盘中未运行巡检（0 次心跳）"
		rep.Headline = "今日 9:30–15:00 盘中时段本软件记录到 0 次巡检，因此未下单"
		rep.Explanation = "交易通道本身无故障，最常见原因是盘中软件未打开、电脑休眠合盖，或刚在收盘后才启动策略。明日开盘前保持软件运行即可自动盯盘买卖。"
		rep.ActionType = "none"
	default:
		rep.Verdict = "healthy_waiting"
		rep.VerdictBadge = "🟢 系统 100% 正常 · 今日主动空仓等机会"
		allFlatCNETFs := runningBots > 0 && len(brokerBots) > 0
		hasFlatCN := false
		for _, dg := range digests {
			if dg.Status != "running" {
				continue
			}
			lowSym := strings.ToLower(strings.TrimSpace(dg.Symbol))
			isETF := strings.HasPrefix(lowSym, "sh51") || strings.HasPrefix(lowSym, "sh56") ||
				strings.HasPrefix(lowSym, "sh58") || strings.HasPrefix(lowSym, "sz15") || strings.HasPrefix(lowSym, "sz16")
			if dg.Market == types.MarketCNStock && math.Abs(dg.HeldQty) <= 1e-8 {
				hasFlatCN = true
			}
			if dg.Market != types.MarketCNStock || !isETF || math.Abs(dg.HeldQty) > 1e-8 {
				allFlatCNETFs = false
			}
		}
		if totOpenCycles > 0 {
			rep.Headline = fmt.Sprintf("今日盘中已稳定巡检 %d 次（0 次报错），因暂未出现高胜率买点而主动空仓保本", totOpenCycles)
		} else {
			rep.Headline = fmt.Sprintf("交易链路全部正常（%d 个策略已就绪），当前暂未出现高胜率买点", runningBots)
		}
		if allFlatCNETFs && totBuySignals == 0 && totOrdersPlaced == 0 {
			rep.Explanation = "行情源、券商连接、资金门槛与风控守卫全部通过校验；当前监控的均是波动较慢的大盘/行业 ETF，可点右侧「🔍 换入活跃个股」立即扫描全市场 50 只活跃 A 股个股（盘中长时间无买点也会自动轮动换股）。"
			rep.ActionHint = "点击右侧「🔍 换入活跃个股」，从全市场 57 只活跃 A 股个股/ETF 中一键切换买点标的"
			rep.ActionType = "rotate_stocks"
		} else if hasFlatCN && totOpenCycles >= 30 && totBuySignals == 0 && totOrdersPlaced == 0 {
			rep.Explanation = "行情源、券商连接、资金门槛与风控守卫全部通过校验；当前监控标的暂处于震荡观望期，您可点「🔍 换入活跃个股」一键扫描全市场正在触发买点的活跃 A 股个股。"
			rep.ActionHint = "点击右侧「🔍 换入活跃个股」切换全市场多因子高评分个股"
			rep.ActionType = "rotate_stocks"
		} else {
			rep.Explanation = "行情源、券商连接、资金门槛与风控守卫全部通过校验；A 股王牌策略在弱势或无方向震荡行情中会宁缺毋滥、严禁盲目乱买，下方可查看每只标的的具体等待理由。"
			rep.ActionType = "none"
		}
	}

	return rep
}
