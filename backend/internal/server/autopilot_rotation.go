package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"quantpulse/internal/autopilot"
	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/store"
	"quantpulse/internal/strategy"
	"quantpulse/internal/types"
)

// RotationSwapItem records one flat stagnant bot replaced by an active individual A-share opportunity.
type RotationSwapItem struct {
	OldBotID   string  `json:"oldBotId,omitempty"`
	OldSymbol  string  `json:"oldSymbol,omitempty"`
	OldName    string  `json:"oldName,omitempty"`
	OldWasETF  bool    `json:"oldWasEtf"`
	NewBotID   string  `json:"newBotId"`
	NewSymbol  string  `json:"newSymbol"`
	NewName    string  `json:"newName"`
	NewSector  string  `json:"newSector"`
	NewPrice   float64 `json:"newPrice"`
	NewLotCost float64 `json:"newLotCost"`
	NewSignal  string  `json:"newSignal"`
	NewReason  string  `json:"newReason"`
}

// OpportunityRotationResult summarizes one manual or automatic intraday A-share opportunity rotation pass.
type OpportunityRotationResult struct {
	BrokerID      string             `json:"brokerId"`
	Mode          string             `json:"mode"` // "manual" | "auto"
	ScannedCount  int                `json:"scannedCount"`
	RotatedCount  int                `json:"rotatedCount"`
	ProtectedHeld int                `json:"protectedHeld"`
	Swaps         []RotationSwapItem `json:"swaps"`
	Summary       string             `json:"summary"`
}

// RotateActiveCNTargets scans the 57-symbol A-share individual-stock + ETF universe and replaces flat (0-position)
// stagnant A-share bots (such as sleeping broad ETFs with 0 buy signals) with high-scoring, affordable individual
// A-share stocks that have live BUY setups or strong uptrend momentum — while STRICTLY preserving every held position!
func (s *Server) RotateActiveCNTargets(
	ctx context.Context,
	brokerID, riskProfile string,
	manualTrigger bool,
) (OpportunityRotationResult, []types.BotInstance, error) {
	s.rotateMu.Lock()
	defer s.rotateMu.Unlock()

	mode := "auto"
	if manualTrigger {
		mode = "manual"
	}

	if s.Guardian.Config().KillSwitchActive {
		return OpportunityRotationResult{BrokerID: brokerID, Mode: mode}, s.Daemon.ListBots(),
			fmt.Errorf("当前处于「紧急全部停止」保护状态，未执行换股操作")
	}

	snap := s.Store.Snapshot()
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" {
		bid = strings.ToLower(strings.TrimSpace(snap.Preferences.DefaultBroker))
	}
	if bid == "" {
		bid = "paper"
	}
	prof := strings.ToLower(strings.TrimSpace(riskProfile))
	if prof == "" {
		prof = snap.Preferences.RiskProfile
		if prof == "" {
			prof = "balanced"
		}
	}
	_, profRiskLvl, deployPct, _, _ := autopilot.RiskProfileParams(prof)

	// Cooldown guard for background auto-rotation (at most once per 30 min per broker)
	nowSec := time.Now().UTC().Unix()
	if !manualTrigger {
		if lastTs := s.lastAutoRotateAt[bid]; lastTs > 0 && nowSec-lastTs < 1800 {
			return OpportunityRotationResult{
				BrokerID:     bid,
				Mode:         mode,
				ScannedCount: len(cnSmartUniverse),
				Summary:      "自动换股冷静期内，跳过本轮扫描",
			}, s.Daemon.ListBots(), nil
		}
	}

	// Read live account & positions silently (NEVER steal broker focus; NEVER guess empty positions on real broker failure!)
	var acct types.AccountSnapshot
	var positions []types.Position
	posVerified := false
	if ad, gerr := s.Brokers.Get(bid); gerr == nil {
		qctx, qcancel := context.WithTimeout(broker.WithSilentWin32Read(ctx), 4*time.Second)
		if a, aerr := ad.GetAccount(qctx); aerr == nil {
			acct = a
		} else if cached, ok := snap.LastDirectAccounts[bid]; ok {
			acct = cached
		}
		if pos, perr := ad.GetPositions(qctx); perr == nil {
			positions = pos
			posVerified = true
		} else if manualTrigger {
			if cachedPos, ok := snap.LastDirectPositions[bid]; ok {
				positions = cachedPos
				posVerified = true
			}
		}
		qcancel()
	}
	if bid != "paper" && !posVerified {
		if !manualTrigger {
			return OpportunityRotationResult{
				BrokerID:     bid,
				Mode:         mode,
				ScannedCount: len(cnSmartUniverse),
				Summary:      "实盘持仓暂未同步，自动换股安全跳过",
			}, s.Daemon.ListBots(), nil
		}
		return OpportunityRotationResult{BrokerID: bid, Mode: mode}, s.Daemon.ListBots(),
			fmt.Errorf("暂未读取到实盘账户持仓，为保护您已有持仓不被误换，请先确认券商客户端在线后重试")
	}

	equity := acct.Equity
	if equity <= 0 {
		equity = acct.Cash
	}
	if equity <= 0 && bid == "paper" {
		equity = 100000
	}
	if equity <= 0 {
		return OpportunityRotationResult{BrokerID: bid, Mode: mode}, s.Daemon.ListBots(),
			fmt.Errorf("暂未获取到账户可用资产，请先刷新账户余额后再扫描换股")
	}

	heldCanon := make(map[string]bool, len(positions))
	for _, p := range positions {
		if math.Abs(p.Quantity) > 1e-8 {
			heldCanon[market.CanonicalSymbol(p.Symbol, p.Market)] = true
		}
	}

	// Partition current bots on this broker into protected vs rotatable flat CN bots
	allBots := s.Daemon.ListBots()
	var rotatable []types.BotInstance
	keepCanon := make(map[string]bool)
	protectedHeld := 0
	runningCNCount := 0

	for _, b := range allBots {
		bBid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bBid == "" {
			bBid = "paper"
		}
		if bBid != bid {
			continue
		}
		ck := market.CanonicalSymbol(b.Symbol, b.Market)
		if heldCanon[ck] {
			keepCanon[ck] = true
			protectedHeld++
			continue
		}
		if b.Market != types.MarketCNStock || b.Status != "running" {
			keepCanon[ck] = true
			continue
		}
		runningCNCount++
		// Protect any bot that traded today or placed an order within 10 minutes
		if b.TodayOrdersPlaced > 0 || (b.LastOrderAt > 0 && nowSec-b.LastOrderAt < 600) {
			keepCanon[ck] = true
			continue
		}
		if !manualTrigger {
			// Background auto-rotation ONLY touches genuinely stagnant flat bots (0 BUY signals today + enough wait cycles)
			isETF := isCNETFSymbol(b.Symbol)
			minHolds := int64(25)
			if isETF {
				minHolds = 12
			}
			if b.TodayBuySignals > 0 || b.TodayHoldCycles < minHolds {
				keepCanon[ck] = true
				continue
			}
			rotatable = append(rotatable, b)
		} else {
			// Manual 1-click rotation: rotate any flat running CN bot not actively firing BUY
			if strings.EqualFold(b.LastSignal, "BUY") {
				keepCanon[ck] = true
				continue
			}
			rotatable = append(rotatable, b)
		}
	}

	// Sort rotatable bots: ETFs first, then fewest buy signals / most stagnant hold cycles
	sort.SliceStable(rotatable, func(i, j int) bool {
		iETF := isCNETFSymbol(rotatable[i].Symbol)
		jETF := isCNETFSymbol(rotatable[j].Symbol)
		if iETF != jETF {
			return iETF
		}
		if rotatable[i].TodayHoldCycles != rotatable[j].TodayHoldCycles {
			return rotatable[i].TodayHoldCycles > rotatable[j].TodayHoldCycles
		}
		return rotatable[i].CreatedAt < rotatable[j].CreatedAt
	})

	maxSwaps := len(rotatable)
	if !manualTrigger && maxSwaps > 2 {
		maxSwaps = 2
	}
	if manualTrigger && maxSwaps == 0 && runningCNCount == 0 && protectedHeld == 0 {
		// Allow manual 1-click scan to populate up to 3 active individual A-share stocks if broker has 0 CN bots!
		maxSwaps = 3
	}
	if maxSwaps == 0 {
		msg := "当前策略均处于持仓保护或活跃买点状态，无需换股"
		if protectedHeld > 0 {
			msg = fmt.Sprintf("当前 %d 只持仓股受保护中、暂无可替换的空仓观望槽位", protectedHeld)
		}
		return OpportunityRotationResult{
			BrokerID:      bid,
			Mode:          mode,
			ScannedCount:  len(cnSmartUniverse),
			RotatedCount:  0,
			ProtectedHeld: protectedHeld,
			Summary:       msg,
		}, allBots, nil
	}

	// Scan the full 57-symbol A-share individual-stock + ETF universe
	wantPool := maxSwaps + len(keepCanon) + len(heldCanon) + 4
	if wantPool < 6 {
		wantPool = 6
	}
	picks := SmartPickCNTargets(ctx, s.Router, equity, prof, positions, wantPool)

	// Filter picks to fresh, non-duplicate individual stocks first (strictly excluding held / kept symbols)
	var freshStocks []SmartPickCandidate
	var freshETFs []SmartPickCandidate
	for _, pk := range picks {
		ck := market.CanonicalSymbol(pk.Symbol, types.MarketCNStock)
		if pk.Held || heldCanon[ck] || keepCanon[ck] {
			continue
		}
		if pk.IsETF {
			freshETFs = append(freshETFs, pk)
		} else {
			freshStocks = append(freshStocks, pk)
		}
	}

	orderedFresh := append(freshStocks, freshETFs...)
	deployCap := math.Round(equity * deployPct)
	if deployCap <= 0 {
		deployCap = equity
	}
	perCap := math.Round(deployCap / math.Max(1, float64(maxSwaps+protectedHeld)))
	if perCap < 400 {
		perCap = deployCap
	}
	useAI := s.Brain != nil && s.Brain.Config().Enabled && s.Brain.Config().Mode != "off"
	preset := strategy.ProfileForMarket(types.MarketCNStock)

	swaps := make([]RotationSwapItem, 0, maxSwaps)
	usedNew := make(map[string]bool)

	if len(rotatable) > 0 {
		limit := maxSwaps
		if limit > len(rotatable) {
			limit = len(rotatable)
		}
		for i := 0; i < limit; i++ {
			oldBot := rotatable[i]
			oldCanon := market.CanonicalSymbol(oldBot.Symbol, types.MarketCNStock)
			oldIsETF := isCNETFSymbol(oldBot.Symbol)

			var chosen *SmartPickCandidate
			for j := range orderedFresh {
				cand := orderedFresh[j]
				cck := market.CanonicalSymbol(cand.Symbol, types.MarketCNStock)
				if usedNew[cck] || cck == oldCanon {
					continue
				}
				// Never downgrade an individual stock into a sluggish ETF during rotation!
				if !oldIsETF && cand.IsETF {
					continue
				}
				if !manualTrigger {
					// Auto mode requires clear live edge: active BUY signal OR replacing a sleeping ETF with a strong individual stock!
					isClearUpgrade := cand.SignalHint == "BUY" || (oldIsETF && !cand.IsETF && cand.Score >= 70.0)
					if !isClearUpgrade {
						continue
					}
				}
				cCopy := cand
				chosen = &cCopy
				usedNew[cck] = true
				break
			}
			if chosen == nil {
				continue
			}

			// Safely delete flat old bot and create flagship Symbol Apex Fusion bot on the active stock
			if derr := s.Daemon.DeleteBot(oldBot.ID); derr != nil {
				continue
			}
			initAlloc := oldBot.AllocatedCash
			if initAlloc < chosen.LotCost*1.02 {
				initAlloc = math.Ceil(chosen.LotCost * 1.05)
			}
			newBot, cerr := s.Daemon.CreateBot(autopilot.CreateBotRequest{
				Name:            fmt.Sprintf("%s · 全自动智驾托管", chosen.Name),
				BrokerID:        bid,
				Symbol:          chosen.Symbol,
				DisplayName:     chosen.Name,
				Interval:        preset.OptimalInterval,
				PollIntervalSec: preset.RecommendedPollSec,
				StrategyID:      "symbol_apex_fusion",
				RiskLevel:       profRiskLvl,
				AllocatedCash:   initAlloc,
				UseAI:           oldBot.UseAI || useAI,
				AutoStart:       true,
			})
			if cerr != nil {
				continue
			}
			swaps = append(swaps, RotationSwapItem{
				OldBotID:   oldBot.ID,
				OldSymbol:  oldBot.Symbol,
				OldName:    oldBot.DisplayName,
				OldWasETF:  oldIsETF,
				NewBotID:   newBot.ID,
				NewSymbol:  chosen.Symbol,
				NewName:    chosen.Name,
				NewSector:  chosen.Sector,
				NewPrice:   chosen.Price,
				NewLotCost: chosen.LotCost,
				NewSignal:  chosen.SignalHint,
				NewReason:  chosen.Reason,
			})
		}
	} else {
		// 0 existing CN bots on manual trigger -> directly seed up to maxSwaps active individual stocks
		for _, cand := range orderedFresh {
			if len(swaps) >= maxSwaps {
				break
			}
			cck := market.CanonicalSymbol(cand.Symbol, types.MarketCNStock)
			if usedNew[cck] {
				continue
			}
			usedNew[cck] = true
			newBot, cerr := s.Daemon.CreateBot(autopilot.CreateBotRequest{
				Name:            fmt.Sprintf("%s · 全自动智驾托管", cand.Name),
				BrokerID:        bid,
				Symbol:          cand.Symbol,
				DisplayName:     cand.Name,
				Interval:        preset.OptimalInterval,
				PollIntervalSec: preset.RecommendedPollSec,
				StrategyID:      "symbol_apex_fusion",
				RiskLevel:       profRiskLvl,
				AllocatedCash:   math.Max(perCap, math.Ceil(cand.LotCost*1.05)),
				UseAI:           useAI,
				AutoStart:       true,
			})
			if cerr == nil {
				swaps = append(swaps, RotationSwapItem{
					NewBotID:   newBot.ID,
					NewSymbol:  cand.Symbol,
					NewName:    cand.Name,
					NewSector:  cand.Sector,
					NewPrice:   cand.Price,
					NewLotCost: cand.LotCost,
					NewSignal:  cand.SignalHint,
					NewReason:  cand.Reason,
				})
			}
		}
	}

	if len(swaps) == 0 {
		msg := "已扫描全市场 57 只活跃 A 股个股与 ETF，当前暂无明显更优的替代买点，继续保持现有监控"
		return OpportunityRotationResult{
			BrokerID:      bid,
			Mode:          mode,
			ScannedCount:  len(cnSmartUniverse),
			RotatedCount:  0,
			ProtectedHeld: protectedHeld,
			Summary:       msg,
		}, s.Daemon.ListBots(), nil
	}

	s.lastAutoRotateAt[bid] = nowSec

	// Ensure every rotated-in stock is in the Watchlist so live quotes & news stream immediately
	var updatedWatchlist []store.WatchlistItem
	_ = s.Store.Update(func(st *store.PersistedState) {
		existing := make(map[string]bool, len(st.Watchlist))
		for _, w := range st.Watchlist {
			existing[market.CanonicalSymbol(w.Symbol, w.Market)] = true
		}
		for _, sw := range swaps {
			ck := market.CanonicalSymbol(sw.NewSymbol, types.MarketCNStock)
			if !existing[ck] {
				st.Watchlist = append(st.Watchlist, store.WatchlistItem{
					Symbol:      sw.NewSymbol,
					Name:        sw.NewName,
					Market:      types.MarketCNStock,
					Source:      "auto",
					DirectChina: true,
				})
				existing[ck] = true
			}
		}
		updatedWatchlist = append([]store.WatchlistItem(nil), st.Watchlist...)
	})

	// Immediately run optimal lot-aware water-filling budget allocation across all slots on this broker!
	_, updatedBots, _ := s.Daemon.OptimizeBrokerBudgets(ctx, bid, prof)
	if len(updatedBots) == 0 {
		updatedBots = s.Daemon.ListBots()
	}

	// Build crystal-clear plain-Chinese summary naming the new individual stocks & live BUY signals
	parts := make([]string, 0, len(swaps))
	buyHits := 0
	for _, sw := range swaps {
		tag := sw.NewSector
		if sw.NewSignal == "BUY" {
			tag = "🔥触发买点"
			buyHits++
		}
		parts = append(parts, fmt.Sprintf("%s(%s·1手约¥%.0f)", sw.NewName, tag, sw.NewLotCost))
	}
	prefix := "🔍 已扫描全市场 57 只活跃 A 股，将 %d 个空仓观望槽位换入高评分个股：%s"
	if !manualTrigger {
		prefix = "🤖 全市场机会雷达自动轮动：将 %d 个长时间无买点的空仓槽位换入活跃个股：%s"
	}
	summary := fmt.Sprintf(prefix, len(swaps), strings.Join(parts, "、"))
	if buyHits > 0 {
		summary += fmt.Sprintf("（其中 %d 只已触发实时买点，预算已按整手最优分配！）", buyHits)
	} else {
		summary += "（预算已按 100 股整手最优重算，盘中将持续自动盯盘建仓！）"
	}
	if protectedHeld > 0 {
		summary += fmt.Sprintf(" · %d 只实盘持仓未受任何影响", protectedHeld)
	}

	s.Store.AppendAudit("INFO", "BOT", summary, fmt.Sprintf("mode=%s broker=%s rotated=%d", mode, bid, len(swaps)))
	s.Broadcast("watchlist", updatedWatchlist)
	s.Broadcast("bots", updatedBots)

	return OpportunityRotationResult{
		BrokerID:      bid,
		Mode:          mode,
		ScannedCount:  len(cnSmartUniverse),
		RotatedCount:  len(swaps),
		ProtectedHeld: protectedHeld,
		Swaps:         swaps,
		Summary:       summary,
	}, updatedBots, nil
}

func (s *Server) handleRotateOpportunities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		BrokerID    string `json:"brokerId"`
		RiskProfile string `json:"riskProfile"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	snap := s.Store.Snapshot()
	bid := strings.ToLower(strings.TrimSpace(req.BrokerID))
	if bid == "" {
		bid = strings.ToLower(strings.TrimSpace(snap.Preferences.DefaultBroker))
	}
	if bid == "" {
		bid = "paper"
	}
	prof := strings.ToLower(strings.TrimSpace(req.RiskProfile))
	if prof == "" {
		prof = snap.Preferences.RiskProfile
		if prof == "" {
			prof = "balanced"
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, allBots, err := s.RotateActiveCNTargets(ctx, bid, prof, true)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	plan := s.Daemon.BuildTradingPlan(ctx, bid, prof)
	s.Broadcast("tradingPlan", plan)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": res.Summary,
		"result":  res,
		"bots":    allBots,
		"plan":    plan,
	})
}

// startOpportunityRotationLoop runs silently in the background ONLY during open A-share market hours
// (after 09:38 Beijing Time), automatically rotating stagnant 0-position ETFs/stocks into live A-share opportunities
// at most once per 30 minutes per broker — zero closed-market polling, zero focus stealing!
func (s *Server) startOpportunityRotationLoop() {
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[rotation] recovered panic: %v\n%s", rec, string(debug.Stack()))
			}
		}()
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		cst := time.FixedZone("CST", 8*3600)
		for {
			select {
			case <-s.rotateStopCh:
				return
			case <-ticker.C:
				nowUTC := time.Now().UTC()
				if !market.MarketSessionAt(types.MarketCNStock, nowUTC).IsOpen {
					continue
				}
				bj := nowUTC.In(cst)
				if bj.Hour() == 9 && bj.Minute() < 38 {
					continue // Wait for opening call-auction noise to settle
				}
				if s.Guardian.Config().KillSwitchActive {
					continue
				}
				// Find distinct brokers with running CN bots
				seenBrokers := make(map[string]bool)
				for _, b := range s.Daemon.ListBots() {
					if b.Market == types.MarketCNStock && b.Status == "running" {
						bBid := strings.ToLower(strings.TrimSpace(b.BrokerID))
						if bBid == "" {
							bBid = "paper"
						}
						seenBrokers[bBid] = true
					}
				}
				prof := s.Store.Snapshot().Preferences.RiskProfile
				if prof == "" {
					prof = "balanced"
				}
				for bid := range seenBrokers {
					rctx, rcancel := context.WithTimeout(context.Background(), 15*time.Second)
					res, allBots, err := s.RotateActiveCNTargets(rctx, bid, prof, false)
					if err == nil && res.RotatedCount > 0 {
						plan := s.Daemon.BuildTradingPlan(rctx, bid, prof)
						s.Broadcast("tradingPlan", plan)
						s.Broadcast("autopilotActivated", map[string]any{
							"brokerId": bid,
							"allBots":  allBots,
							"message":  res.Summary,
						})
					}
					rcancel()
				}
			}
		}
	}()
}
