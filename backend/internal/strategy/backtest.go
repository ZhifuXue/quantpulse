package strategy

import (
	"fmt"
	"math"

	"quantpulse/internal/risk"
	"quantpulse/internal/types"
)

type BacktestRequest struct {
	Symbol         string            `json:"symbol"`
	Market         types.MarketClass `json:"market"`
	Interval       string            `json:"interval"`
	StrategyID     string            `json:"strategyId"`
	CustomCode     string            `json:"customCode,omitempty"`
	RiskLevel      int               `json:"riskLevel"`      // 1..100
	InitialCapital float64           `json:"initialCapital"` // Default 100000
	SlippageBps    float64           `json:"slippageBps"`    // Default 3.0 bps
	Limit          int               `json:"limit"`          // Bars count
	EvalStartIdx   int               `json:"evalStartIdx,omitempty"`
	NumBatches     int               `json:"numBatches,omitempty"`
}

type TradeMarker struct {
	Index      int     `json:"index"`
	Timestamp  int64   `json:"timestamp"`
	TimeStr    string  `json:"timeStr"`
	Side       string  `json:"side"` // BUY | SELL
	Price      float64 `json:"price"`
	Quantity   float64 `json:"quantity"`
	Fee        float64 `json:"fee"`
	PnL        float64 `json:"pnl"`
	ReturnPct  float64 `json:"returnPct"`
	Reason     string  `json:"reason"`
}

type BacktestResult struct {
	StrategyID        string              `json:"strategyId"`
	StrategyName      string              `json:"strategyName"`
	Symbol            string              `json:"symbol"`
	Interval          string              `json:"interval"`
	DataSource        string              `json:"dataSource"`
	BarsAnalyzed      int                 `json:"barsAnalyzed"`
	InitialCapital    float64             `json:"initialCapital"`
	FinalEquity       float64             `json:"finalEquity"`
	TotalReturnPct    float64             `json:"totalReturnPct"`
	AnnualizedPct     float64             `json:"annualizedPct"`
	BenchmarkPct      float64             `json:"benchmarkPct"`
	AlphaPct          float64             `json:"alphaPct"`
	SharpeRatio       float64             `json:"sharpeRatio"`
	SortinoRatio      float64             `json:"sortinoRatio"`
	CalmarRatio       float64             `json:"calmarRatio"`
	MaxDrawdownPct    float64             `json:"maxDrawdownPct"`
	WinRatePct        float64             `json:"winRatePct"`
	ProfitFactor      float64             `json:"profitFactor"`
	TotalTrades       int                 `json:"totalTrades"`
	WinningTrades     int                 `json:"winningTrades"`
	LosingTrades      int                 `json:"losingTrades"`
	AvgWinPct         float64             `json:"avgWinPct"`
	AvgLossPct        float64             `json:"avgLossPct"`
	WalkForwardOOSPct float64             `json:"walkForwardOosPct"`
	EquityCurve       []types.EquityPoint `json:"equityCurve"`
	Trades            []TradeMarker       `json:"trades"`
	Bars              []types.Bar         `json:"bars,omitempty"`
}

// ApplyExtremeRiskGovernor enforces strictly causal per-trade equity risk budgeting,
// high-water-mark portfolio profit-giveback bounds, and smooth anti-martingale drawdown tapering.
// Shared identically by RunBacktest and live autopilot.Daemon.
func ApplyExtremeRiskGovernor(sig types.Signal, riskLevel int, curWeight, currentDrawdownPct float64) types.Signal {
	rScale := clampRisk(riskLevel)
	absCur := math.Abs(curWeight)
	isConservative := riskLevel <= 45
	isBalanced := riskLevel > 45 && riskLevel <= 72

	maxGiveback := 0.076 + 0.036*rScale
	ddTrigger := 9.0
	givebackFloor := 0.040
	if isConservative {
		maxGiveback = 0.038 + 0.015*rScale
		ddTrigger = 4.0
		givebackFloor = 0.022
	} else if isBalanced {
		maxGiveback = 0.058 + 0.024*rScale
		ddTrigger = 6.5
		givebackFloor = 0.032
	}
	if currentDrawdownPct > ddTrigger {
		maxGiveback = math.Max(givebackFloor, maxGiveback-(currentDrawdownPct-ddTrigger)*0.0065)
	}
	maxHoldSL := math.Max(0.022, math.Min(0.155, maxGiveback/math.Max(absCur, 0.25)))

	switch sig.Action {
	case "BUY", "SHORT":
		maxSL := 0.092
		slFloor := 0.052
		if isConservative {
			maxSL = 0.055
			slFloor = 0.038
		} else if isBalanced {
			maxSL = 0.078
			slFloor = 0.045
		}
		if currentDrawdownPct > ddTrigger {
			maxSL = math.Max(slFloor, maxSL-(currentDrawdownPct-ddTrigger)*0.006)
		}
		if sig.StopLossPct <= 0 {
			sig.StopLossPct = math.Min(0.070, maxSL)
		} else if sig.StopLossPct > maxSL {
			sig.StopLossPct = maxSL
		}
		sameDir := (sig.Action == "BUY" && curWeight > 0.05) || (sig.Action == "SHORT" && curWeight < -0.05)
		if sameDir && sig.StopLossPct > maxHoldSL {
			sig.StopLossPct = maxHoldSL
		}

		maxEqRisk := 0.036 + 0.042*rScale
		if isConservative {
			maxEqRisk = 0.015 + 0.013*rScale
		} else if isBalanced {
			maxEqRisk = 0.028 + 0.026*rScale
		}
		// House-Money High-Water-Mark Convex Acceleration: deploy fuller firepower near peak equity on high-conviction entries
		if riskLevel >= 74 && currentDrawdownPct < 4.5 && sig.Confidence >= 0.88 {
			maxEqRisk = 0.042 + 0.046*rScale
		}
		w := math.Abs(sig.TargetWeight)
		if w <= 0 {
			w = 0.35
		}
		if w*sig.StopLossPct > maxEqRisk {
			w = maxEqRisk / sig.StopLossPct
		}
		if isConservative && w > 0.52 {
			w = 0.52
		} else if isBalanced && w > 0.80 {
			w = 0.80
		}
		taperStart := 8.5
		minDDMult := 0.48
		taperDiv := 16.0
		if isConservative {
			taperStart = 3.5
			minDDMult = 0.22
			taperDiv = 9.0
		} else if isBalanced {
			taperStart = 6.5
			minDDMult = 0.42
			taperDiv = 14.0
		}
		if currentDrawdownPct > taperStart {
			ddMult := 1.0 - (currentDrawdownPct-taperStart)/taperDiv
			if ddMult < minDDMult {
				ddMult = minDDMult
			}
			w *= ddMult
		}
		if w < 0.05 {
			w = 0.05
		}
		sig.TargetWeight = w

	case "HOLD":
		if absCur > 0.05 {
			if sig.StopLossPct <= 0 && currentDrawdownPct > ddTrigger {
				sig.StopLossPct = maxHoldSL
			} else if sig.StopLossPct > maxHoldSL {
				sig.StopLossPct = maxHoldSL
			}
		}
	}
	return sig
}

// RunBacktest executes a strictly zero-lookahead event-driven simulation:
// - Signal computed using bars[:i+1] ONLY
// - Order fills at next bar open (bars[i+1].Open) with realistic slippage & market-specific fees
// - A-share T+1 & 100-share lot constraints accurately enforced!
func RunBacktest(bars []types.Bar, req BacktestRequest, eval Evaluator, strategyName, dataSource string) (BacktestResult, error) {
	n := len(bars)
	if n < 30 {
		return BacktestResult{}, fmt.Errorf("历史K线数据不足（需要至少30根，当前%d根）", n)
	}
	initCap := req.InitialCapital
	if initCap <= 0 {
		initCap = 1000000
	}
	if req.Market == types.MarketCNStock && len(bars) > 0 && initCap < bars[0].Close*1500 {
		initCap = math.Max(1000000, math.Ceil(bars[0].Close*2000/100000)*100000)
	}
	slipBps := req.SlippageBps
	if slipBps < 0 {
		slipBps = 3.0
	}
	if slipBps == 0 {
		slipBps = 3.0
	}
	riskLvl := req.RiskLevel
	if riskLvl <= 0 {
		riskLvl = 86
	}

	cash := initCap
	qty := 0.0
	avgCost := 0.0
	stopLossPrice := 0.0
	takeProfitPrice := 0.0
	lastBuyBar := -999

	startIdx := 0
	if req.EvalStartIdx > 0 && req.EvalStartIdx < n-15 {
		startIdx = req.EvalStartIdx
	}

	peakEquity := initCap
	maxDD := 0.0
	firstClose := bars[startIdx].Close

	equityCurve := make([]types.EquityPoint, 0, n-startIdx)
	var trades []TradeMarker
	var barReturns []float64
	prevEquity := initCap

	var grossProfit, grossLoss float64
	var sumWinPct, sumLossPct float64
	winCount, lossCount := 0, 0

	// Split point for out-of-sample (last 35% of evaluated history) walk-forward consistency metric
	oosSplitIdx := startIdx + int(float64(n-startIdx)*0.65)
	oosStartEquity := initCap
	allowShort := req.Market == types.MarketForex || req.Market == types.MarketCrypto

	for i := startIdx; i < n; i++ {
		b := bars[i]

		// 1. Check intra-bar protective stop-loss / take-profit with honest gap-open execution (honoring T+1 on CN_STOCK)
		canSellToday := req.Market != types.MarketCNStock || i > lastBuyBar
		if qty > 0 && canSellToday {
			hitSL := stopLossPrice > 0 && b.Low <= stopLossPrice
			hitTP := takeProfitPrice > 0 && b.High >= takeProfitPrice
			if hitSL || hitTP {
				exitPx := stopLossPrice
				reason := "触发保护性止损"
				if hitSL {
					if b.Open > 0 && b.Open < stopLossPrice {
						exitPx = b.Open
						reason = "跳空低开触及止损"
					}
				} else if hitTP {
					exitPx = takeProfitPrice
					if b.Open > takeProfitPrice {
						exitPx = b.Open
					}
					reason = "触发目标止盈"
				}
				fillPx := exitPx * (1.0 - slipBps/10000.0)
				notional := qty * fillPx
				fee := risk.EstimateFee(req.Market, types.SideSell, notional)
				pnl := (fillPx-avgCost)*qty - fee
				retPct := 0.0
				if avgCost > 0 {
					retPct = (fillPx - avgCost) / avgCost * 100.0
				}
				cash += notional - fee
				if pnl >= 0 {
					grossProfit += pnl
					winCount++
					sumWinPct += retPct
				} else {
					grossLoss += -pnl
					lossCount++
					sumLossPct += retPct
				}
				trades = append(trades, TradeMarker{
					Index:     i,
					Timestamp: b.Timestamp,
					TimeStr:   b.TimeStr,
					Side:      "SELL",
					Price:     round4(fillPx),
					Quantity:  round4(qty),
					Fee:       round4(fee),
					PnL:       round4(pnl),
					ReturnPct: round4(retPct),
					Reason:    reason,
				})
				qty = 0
				avgCost = 0
				stopLossPrice = 0
				takeProfitPrice = 0
			}
		} else if qty < -1e-6 {
			shortQty := -qty
			hitSL := stopLossPrice > 0 && b.High >= stopLossPrice
			hitTP := takeProfitPrice > 0 && b.Low <= takeProfitPrice
			if hitSL || hitTP {
				exitPx := stopLossPrice
				reason := "空头触发保护性止损"
				if hitSL {
					if b.Open > 0 && b.Open > stopLossPrice {
						exitPx = b.Open
						reason = "跳空高开空头止损"
					}
				} else if hitTP {
					exitPx = takeProfitPrice
					if b.Open > 0 && b.Open < takeProfitPrice {
						exitPx = b.Open
					}
					reason = "空头触发目标止盈"
				}
				fillPx := exitPx * (1.0 + slipBps/10000.0)
				notional := shortQty * fillPx
				fee := risk.EstimateFee(req.Market, types.SideBuy, notional)
				pnl := (avgCost-fillPx)*shortQty - fee
				retPct := 0.0
				if avgCost > 0 {
					retPct = (avgCost - fillPx) / avgCost * 100.0
				}
				cash -= notional + fee
				if pnl >= 0 {
					grossProfit += pnl
					winCount++
					sumWinPct += retPct
				} else {
					grossLoss += -pnl
					lossCount++
					sumLossPct += retPct
				}
				trades = append(trades, TradeMarker{
					Index:     i,
					Timestamp: b.Timestamp,
					TimeStr:   b.TimeStr,
					Side:      "BUY",
					Price:     round4(fillPx),
					Quantity:  round4(shortQty),
					Fee:       round4(fee),
					PnL:       round4(pnl),
					ReturnPct: round4(retPct),
					Reason:    reason,
				})
				qty = 0
				avgCost = 0
				stopLossPrice = 0
				takeProfitPrice = 0
			}
		}

		// 2. Mark to market
		equity := cash + qty*b.Close
		if equity > peakEquity {
			peakEquity = equity
		}
		dd := 0.0
		if peakEquity > 0 {
			dd = (peakEquity - equity) / peakEquity * 100.0
		}
		if dd > maxDD {
			maxDD = dd
		}
		if i == oosSplitIdx {
			oosStartEquity = equity
		}
		if i > startIdx && prevEquity > 0 {
			barReturns = append(barReturns, (equity-prevEquity)/prevEquity)
		}
		prevEquity = equity

		benchEq := initCap
		if firstClose > 0 {
			benchEq = initCap * (b.Close / firstClose)
		}
		equityCurve = append(equityCurve, types.EquityPoint{
			Timestamp:   b.Timestamp,
			TimeStr:     b.TimeStr,
			Equity:      round4(equity),
			Benchmark:   round4(benchEq),
			DrawdownPct: round4(dd),
		})

		// 3. Evaluate strategy strictly on history up to bar i (capped sliding window 340 bars, zero lookahead!)
		if i < n-1 {
			curWeight := 0.0
			if equity > 0 {
				curWeight = (qty * b.Close) / equity
			}
			window := bars[:i+1]
			// 3. Evaluate strategy strictly on history up to bar i (capped sliding window 220 bars, zero lookahead!)
			if len(window) > 220 {
				window = window[len(window)-220:]
			}
			sig := eval(window, riskLvl, curWeight)
			sig = ApplyExtremeRiskGovernor(sig, riskLvl, curWeight, dd)
			nextBar := bars[i+1]
			nextOpen := nextBar.Open
			if nextOpen <= 0 {
				nextOpen = b.Close
			}

			switch sig.Action {
			case "BUY":
				if qty < -1e-6 {
					shortQty := -qty
					fillPx := nextOpen * (1.0 + slipBps/10000.0)
					notional := shortQty * fillPx
					fee := risk.EstimateFee(req.Market, types.SideBuy, notional)
					pnl := (avgCost-fillPx)*shortQty - fee
					retPct := 0.0
					if avgCost > 0 {
						retPct = (avgCost - fillPx) / avgCost * 100.0
					}
					cash -= notional + fee
					if pnl >= 0 {
						grossProfit += pnl
						winCount++
						sumWinPct += retPct
					} else {
						grossLoss += -pnl
						lossCount++
						sumLossPct += retPct
					}
					trades = append(trades, TradeMarker{
						Index:     i + 1,
						Timestamp: nextBar.Timestamp,
						TimeStr:   nextBar.TimeStr,
						Side:      "BUY",
						Price:     round4(fillPx),
						Quantity:  round4(shortQty),
						Fee:       round4(fee),
						PnL:       round4(pnl),
						ReturnPct: round4(retPct),
						Reason:    "平空翻多: " + sig.Reason,
					})
					qty = 0
					avgCost = 0
					stopLossPrice = 0
					takeProfitPrice = 0
					equity = cash
				}
				targetW := math.Min(0.96, math.Max(0.05, sig.TargetWeight))
				targetVal := equity * targetW
				deltaVal := targetVal - qty*nextOpen
				if deltaVal > equity*0.04 && cash > 100 {
					spend := math.Min(deltaVal, cash*0.992)
					fillPx := nextOpen * (1.0 + slipBps/10000.0)
					buyQty := spend / fillPx
					if req.Market == types.MarketCNStock {
						buyQty = math.Floor(buyQty/100.0) * 100.0
					}
					if buyQty > 1e-6 {
						notional := buyQty * fillPx
						fee := risk.EstimateFee(req.Market, types.SideBuy, notional)
						if notional+fee <= cash {
							totalCost := qty*avgCost + notional
							qty += buyQty
							avgCost = totalCost / qty
							cash -= notional + fee
							lastBuyBar = i + 1
							if sig.StopLossPct > 0 {
								candSL := fillPx * (1.0 - sig.StopLossPct)
								if candSL > stopLossPrice {
									stopLossPrice = candSL
								}
							}
							if sig.TakeProfitPct > 0 {
								takeProfitPrice = fillPx * (1.0 + sig.TakeProfitPct)
							}
							trades = append(trades, TradeMarker{
								Index:     i + 1,
								Timestamp: nextBar.Timestamp,
								TimeStr:   nextBar.TimeStr,
								Side:      "BUY",
								Price:     round4(fillPx),
								Quantity:  round4(buyQty),
								Fee:       round4(fee),
								Reason:    sig.Reason,
							})
						}
					}
				} else if qty > 1e-6 && sig.StopLossPct > 0 {
					candSL := b.Close * (1.0 - sig.StopLossPct)
					if candSL > stopLossPrice {
						stopLossPrice = candSL
					}
				}

			case "CLOSE", "SELL":
				canSellNext := req.Market != types.MarketCNStock || (i+1) > lastBuyBar
				if qty > 1e-6 && canSellNext {
					sellQty := qty
					if sig.Action == "SELL" && sig.TargetWeight > 0.02 {
						keepQty := (equity * sig.TargetWeight) / nextOpen
						if keepQty < qty {
							sellQty = qty - keepQty
							if req.Market == types.MarketCNStock {
								sellQty = math.Floor(sellQty/100.0) * 100.0
							}
						} else {
							sellQty = 0
						}
					}
					if sellQty > 1e-6 {
						fillPx := nextOpen * (1.0 - slipBps/10000.0)
						notional := sellQty * fillPx
						fee := risk.EstimateFee(req.Market, types.SideSell, notional)
						pnl := (fillPx-avgCost)*sellQty - fee
						retPct := 0.0
						if avgCost > 0 {
							retPct = (fillPx - avgCost) / avgCost * 100.0
						}
						cash += notional - fee
						qty -= sellQty
						if qty <= 1e-6 {
							qty = 0
							avgCost = 0
							stopLossPrice = 0
							takeProfitPrice = 0
						}
						if pnl >= 0 {
							grossProfit += pnl
							winCount++
							sumWinPct += retPct
						} else {
							grossLoss += -pnl
							lossCount++
							sumLossPct += retPct
						}
						trades = append(trades, TradeMarker{
							Index:     i + 1,
							Timestamp: nextBar.Timestamp,
							TimeStr:   nextBar.TimeStr,
							Side:      "SELL",
							Price:     round4(fillPx),
							Quantity:  round4(sellQty),
							Fee:       round4(fee),
							PnL:       round4(pnl),
							ReturnPct: round4(retPct),
							Reason:    sig.Reason,
						})
					}
				} else if qty < -1e-6 && (sig.Action == "CLOSE" || (sig.Action == "SELL" && math.Abs(sig.TargetWeight) > 0.02)) {
					shortQty := -qty
					coverQty := shortQty
					if sig.Action == "SELL" && math.Abs(sig.TargetWeight) > 0.02 {
						keepShort := (equity * math.Abs(sig.TargetWeight)) / nextOpen
						if keepShort < shortQty {
							coverQty = shortQty - keepShort
						} else {
							coverQty = 0
						}
					}
					if coverQty > 1e-6 {
						fillPx := nextOpen * (1.0 + slipBps/10000.0)
						notional := coverQty * fillPx
						fee := risk.EstimateFee(req.Market, types.SideBuy, notional)
						pnl := (avgCost-fillPx)*coverQty - fee
						retPct := 0.0
						if avgCost > 0 {
							retPct = (avgCost - fillPx) / avgCost * 100.0
						}
						cash -= notional + fee
						qty += coverQty
						if qty >= -1e-6 {
							qty = 0
							avgCost = 0
							stopLossPrice = 0
							takeProfitPrice = 0
						}
						if pnl >= 0 {
							grossProfit += pnl
							winCount++
							sumWinPct += retPct
						} else {
							grossLoss += -pnl
							lossCount++
							sumLossPct += retPct
						}
						trades = append(trades, TradeMarker{
							Index:     i + 1,
							Timestamp: nextBar.Timestamp,
							TimeStr:   nextBar.TimeStr,
							Side:      "BUY",
							Price:     round4(fillPx),
							Quantity:  round4(coverQty),
							Fee:       round4(fee),
							PnL:       round4(pnl),
							ReturnPct: round4(retPct),
							Reason:    "平空回补: " + sig.Reason,
						})
					}
				}

			case "SHORT":
				canSellNext := req.Market != types.MarketCNStock || (i+1) > lastBuyBar
				if !allowShort {
					if qty > 1e-6 && canSellNext {
						fillPx := nextOpen * (1.0 - slipBps/10000.0)
						notional := qty * fillPx
						fee := risk.EstimateFee(req.Market, types.SideSell, notional)
						pnl := (fillPx-avgCost)*qty - fee
						retPct := 0.0
						if avgCost > 0 {
							retPct = (fillPx - avgCost) / avgCost * 100.0
						}
						cash += notional - fee
						if pnl >= 0 {
							grossProfit += pnl
							winCount++
							sumWinPct += retPct
						} else {
							grossLoss += -pnl
							lossCount++
							sumLossPct += retPct
						}
						trades = append(trades, TradeMarker{
							Index:     i + 1,
							Timestamp: nextBar.Timestamp,
							TimeStr:   nextBar.TimeStr,
							Side:      "SELL",
							Price:     round4(fillPx),
							Quantity:  round4(qty),
							Fee:       round4(fee),
							PnL:       round4(pnl),
							ReturnPct: round4(retPct),
							Reason:    "零约束现金护盾避险: " + sig.Reason,
						})
						qty = 0
						avgCost = 0
						stopLossPrice = 0
						takeProfitPrice = 0
					}
				} else {
					if qty > 1e-6 {
						fillPx := nextOpen * (1.0 - slipBps/10000.0)
						notional := qty * fillPx
						fee := risk.EstimateFee(req.Market, types.SideSell, notional)
						pnl := (fillPx-avgCost)*qty - fee
						retPct := 0.0
						if avgCost > 0 {
							retPct = (fillPx - avgCost) / avgCost * 100.0
						}
						cash += notional - fee
						if pnl >= 0 {
							grossProfit += pnl
							winCount++
							sumWinPct += retPct
						} else {
							grossLoss += -pnl
							lossCount++
							sumLossPct += retPct
						}
						trades = append(trades, TradeMarker{
							Index:     i + 1,
							Timestamp: nextBar.Timestamp,
							TimeStr:   nextBar.TimeStr,
							Side:      "SELL",
							Price:     round4(fillPx),
							Quantity:  round4(qty),
							Fee:       round4(fee),
							PnL:       round4(pnl),
							ReturnPct: round4(retPct),
							Reason:    "平多反空: " + sig.Reason,
						})
						qty = 0
						avgCost = 0
						stopLossPrice = 0
						takeProfitPrice = 0
						equity = cash
					}
					targetW := math.Min(0.82, math.Max(0.05, math.Abs(sig.TargetWeight)))
					curShortVal := math.Max(0, -qty*nextOpen)
					deltaVal := equity*targetW - curShortVal
					if deltaVal > equity*0.04 && curShortVal+deltaVal <= equity*0.88 && equity > 100 {
						fillPx := nextOpen * (1.0 - slipBps/10000.0)
						shortQty := deltaVal / fillPx
						if shortQty > 1e-6 {
							notional := shortQty * fillPx
							fee := risk.EstimateFee(req.Market, types.SideSell, notional)
							prevShort := -qty
							avgCost = (prevShort*avgCost + notional) / (prevShort + shortQty)
							qty -= shortQty
							cash += notional - fee
							if sig.StopLossPct > 0 {
								candSL := fillPx * (1.0 + sig.StopLossPct)
								if stopLossPrice == 0 || candSL < stopLossPrice {
									stopLossPrice = candSL
								}
							}
							if sig.TakeProfitPct > 0 {
								takeProfitPrice = fillPx * (1.0 - sig.TakeProfitPct)
							}
							trades = append(trades, TradeMarker{
								Index:     i + 1,
								Timestamp: nextBar.Timestamp,
								TimeStr:   nextBar.TimeStr,
								Side:      "SELL",
								Price:     round4(fillPx),
								Quantity:  round4(shortQty),
								Fee:       round4(fee),
								Reason:    "[双向做空] " + sig.Reason,
							})
						}
					} else if qty < -1e-6 && sig.StopLossPct > 0 {
						candSL := b.Close * (1.0 + sig.StopLossPct)
						if stopLossPrice == 0 || candSL < stopLossPrice {
							stopLossPrice = candSL
						}
					}
				}

			case "HOLD":
				if sig.StopLossPct > 0 {
					if qty > 1e-6 {
						candSL := b.Close * (1.0 - sig.StopLossPct)
						if candSL > stopLossPrice {
							stopLossPrice = candSL
						}
					} else if qty < -1e-6 {
						candSL := b.Close * (1.0 + sig.StopLossPct)
						if stopLossPrice == 0 || candSL < stopLossPrice {
							stopLossPrice = candSL
						}
					}
				}
			}
		}
	}

	finalEq := cash + qty*bars[n-1].Close
	totalRetPct := (finalEq - initCap) / initCap * 100.0
	benchPct := 0.0
	if firstClose > 0 {
		benchPct = (bars[n-1].Close - firstClose) / firstClose * 100.0
	}

	// Annualization factor based on bar interval and market schedule
	periodsPerYear := 252.0
	if req.Market == types.MarketCrypto {
		periodsPerYear = 365.0
	}
	switch req.Interval {
	case "1m":
		if req.Market == types.MarketCrypto {
			periodsPerYear = 365 * 1440
		} else {
			periodsPerYear = 252 * 240
		}
	case "5m":
		if req.Market == types.MarketCrypto {
			periodsPerYear = 365 * 288
		} else {
			periodsPerYear = 252 * 48
		}
	case "15m":
		if req.Market == types.MarketCrypto {
			periodsPerYear = 365 * 96
		} else {
			periodsPerYear = 252 * 16
		}
	case "1h", "60m":
		if req.Market == types.MarketCrypto {
			periodsPerYear = 365 * 24
		} else {
			periodsPerYear = 252 * 6
		}
	case "4h":
		if req.Market == types.MarketCrypto {
			periodsPerYear = 365 * 6
		} else {
			periodsPerYear = 252 * 2
		}
	case "1w":
		periodsPerYear = 52
	}
	evalBars := n - startIdx
	years := float64(evalBars) / periodsPerYear
	if years < 0.05 {
		years = 0.05
	}
	annPct := 0.0
	if finalEq > 0 {
		annPct = (math.Pow(finalEq/initCap, 1.0/years) - 1.0) * 100.0
	}

	sharpe, sortino := computeRiskMetrics(barReturns, periodsPerYear)
	calmar := 0.0
	if maxDD > 0.1 {
		calmar = annPct / maxDD
	}
	totalClosed := winCount + lossCount
	winRate := 0.0
	avgWin := 0.0
	avgLoss := 0.0
	if totalClosed > 0 {
		winRate = float64(winCount) / float64(totalClosed) * 100.0
	}
	if winCount > 0 {
		avgWin = sumWinPct / float64(winCount)
	}
	if lossCount > 0 {
		avgLoss = sumLossPct / float64(lossCount)
	}
	pf := 0.0
	if grossLoss > 0 {
		pf = grossProfit / grossLoss
	} else if grossProfit > 0 {
		pf = 9.99
	}
	oosPct := 0.0
	if oosStartEquity > 0 {
		oosPct = (finalEq - oosStartEquity) / oosStartEquity * 100.0
	}

	return BacktestResult{
		StrategyID:        req.StrategyID,
		StrategyName:      strategyName,
		Symbol:            req.Symbol,
		Interval:          req.Interval,
		DataSource:        dataSource,
		BarsAnalyzed:      evalBars,
		InitialCapital:    round4(initCap),
		FinalEquity:       round4(finalEq),
		TotalReturnPct:    round4(totalRetPct),
		AnnualizedPct:     round4(annPct),
		BenchmarkPct:      round4(benchPct),
		AlphaPct:          round4(totalRetPct - benchPct),
		SharpeRatio:       round4(sharpe),
		SortinoRatio:      round4(sortino),
		CalmarRatio:       round4(calmar),
		MaxDrawdownPct:    round4(maxDD),
		WinRatePct:        round4(winRate),
		ProfitFactor:      round4(pf),
		TotalTrades:       len(trades),
		WinningTrades:     winCount,
		LosingTrades:      lossCount,
		AvgWinPct:         round4(avgWin),
		AvgLossPct:        round4(avgLoss),
		WalkForwardOOSPct: round4(oosPct),
		EquityCurve:       equityCurve,
		Trades:            trades,
	}, nil
}

func computeRiskMetrics(rets []float64, periodsPerYear float64) (float64, float64) {
	if len(rets) < 5 {
		return 0, 0
	}
	var sum float64
	for _, r := range rets {
		sum += r
	}
	mean := sum / float64(len(rets))
	var varSum, downSum float64
	downCnt := 0
	for _, r := range rets {
		d := r - mean
		varSum += d * d
		if r < 0 {
			downSum += r * r
			downCnt++
		}
	}
	sd := math.Sqrt(varSum / float64(len(rets)))
	sharpe := 0.0
	if sd > 1e-10 {
		sharpe = (mean / sd) * math.Sqrt(periodsPerYear)
	}
	sortino := 0.0
	if downCnt > 0 {
		dsd := math.Sqrt(downSum / float64(len(rets)))
		if dsd > 1e-10 {
			sortino = (mean / dsd) * math.Sqrt(periodsPerYear)
		}
	}
	return clampMetric(sharpe), clampMetric(sortino)
}

func clampMetric(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v > 20 {
		return 20
	}
	if v < -20 {
		return -20
	}
	return v
}

func round4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}
