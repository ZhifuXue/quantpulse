package types

import "time"

// MarketClass identifies the asset class and trading rule regime.
type MarketClass string

const (
	MarketCNStock MarketClass = "CN_STOCK" // A-shares (T+1, 100-share lot, 0.05% sell stamp duty, ±10%/20% limit)
	MarketHKStock MarketClass = "HK_STOCK" // Hong Kong equities
	MarketUSStock MarketClass = "US_STOCK" // US equities (T+0, fractional/1-share)
	MarketForex   MarketClass = "FOREX"    // FX & Precious Metals (MT4/MT5, 24/5, lots)
	MarketCrypto  MarketClass = "CRYPTO"   // Crypto Spot & Perpetual Futures (Binance/OKX, 24/7)
)

// Side represents order or position direction.
type Side string

const (
	SideBuy  Side = "BUY"
	SideSell Side = "SELL"
)

// OrderType represents execution order style.
type OrderType string

const (
	OrderMarket OrderType = "MARKET"
	OrderLimit  OrderType = "LIMIT"
	OrderStop   OrderType = "STOP"
)

// OrderStatus represents order lifecycle state.
type OrderStatus string

const (
	OrderNew       OrderStatus = "NEW"
	OrderSubmitted OrderStatus = "SUBMITTED"
	OrderFilled    OrderStatus = "FILLED"
	OrderPartial   OrderStatus = "PARTIAL"
	OrderCanceled  OrderStatus = "CANCELED"
	OrderRejected  OrderStatus = "REJECTED"
)

// Bar is a single OHLCV candlestick bar.
type Bar struct {
	Timestamp int64   `json:"timestamp"` // Unix seconds UTC
	TimeStr   string  `json:"timeStr"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
	Turnover  float64 `json:"turnover,omitempty"`
}

// Level represents one orderbook price level.
type Level struct {
	Price  float64 `json:"price"`
	Volume float64 `json:"volume"`
}

// Quote represents a live real-time ticker snapshot with optional L5 order book.
type Quote struct {
	Symbol        string      `json:"symbol"`
	DisplayName   string      `json:"displayName"`
	Market        MarketClass `json:"market"`
	Source        string      `json:"source"` // tencent | ths | binance | okx | mt4 | mt5 | eastmoney
	DirectChina   bool        `json:"directChina"`
	Price         float64     `json:"price"`
	PrevClose     float64     `json:"prevClose"`
	Open          float64     `json:"open"`
	High          float64     `json:"high"`
	Low           float64     `json:"low"`
	Change        float64     `json:"change"`
	ChangePct     float64     `json:"changePct"`
	Volume        float64     `json:"volume"`
	Turnover      float64     `json:"turnover"`
	Bids          []Level     `json:"bids,omitempty"`
	Asks          []Level     `json:"asks,omitempty"`
	LatencyMs     int64       `json:"latencyMs"`
	UpdatedAt     int64       `json:"updatedAt"`
	Currency      string      `json:"currency"`
	Suspended     bool        `json:"suspended,omitempty"`
}

// SearchResult is returned by domestic/global symbol search.
type SearchResult struct {
	Symbol      string      `json:"symbol"`
	Name        string      `json:"name"`
	Market      MarketClass `json:"market"`
	Source      string      `json:"source"`
	DirectChina bool        `json:"directChina"`
}

// OrderRequest is submitted to the Risk Guardian and then routed to a Broker.
type OrderRequest struct {
	ClientOrderID string      `json:"clientOrderId"`
	BrokerID      string      `json:"brokerId"`
	Symbol        string      `json:"symbol"`
	Market        MarketClass `json:"market"`
	Side          Side        `json:"side"`
	Type          OrderType   `json:"type"`
	Quantity      float64     `json:"quantity"`
	Price         float64     `json:"price,omitempty"`      // Limit/reference price
	StopLoss      float64     `json:"stopLoss,omitempty"`   // Optional protective SL
	TakeProfit    float64     `json:"takeProfit,omitempty"` // Optional TP
	StrategyID    string      `json:"strategyId,omitempty"`
	BotID         string      `json:"botId,omitempty"`
	Reason        string      `json:"reason,omitempty"`
	AISummary     string      `json:"aiSummary,omitempty"`
	ReduceOnly    bool        `json:"reduceOnly,omitempty"`
	DryRun        bool        `json:"dryRun,omitempty"`
}

// Order records a submitted, filled, canceled, or rejected order.
type Order struct {
	ID            string      `json:"id"`
	ClientOrderID string      `json:"clientOrderId"`
	BrokerID      string      `json:"brokerId"`
	Symbol        string      `json:"symbol"`
	Market        MarketClass `json:"market"`
	Side          Side        `json:"side"`
	Type          OrderType   `json:"type"`
	Quantity      float64     `json:"quantity"`
	FilledQty     float64     `json:"filledQty"`
	Price         float64     `json:"price"`
	AvgFillPrice  float64     `json:"avgFillPrice"`
	Commission    float64     `json:"commission"`
	SlippageBps   float64     `json:"slippageBps"`
	StopLoss      float64     `json:"stopLoss,omitempty"`
	TakeProfit    float64     `json:"takeProfit,omitempty"`
	Status        OrderStatus `json:"status"`
	StrategyID    string      `json:"strategyId,omitempty"`
	BotID         string      `json:"botId,omitempty"`
	Reason        string      `json:"reason,omitempty"`
	AISummary     string      `json:"aiSummary,omitempty"`
	ErrorMessage  string      `json:"errorMessage,omitempty"`
	CreatedAt     int64       `json:"createdAt"`
	UpdatedAt     int64       `json:"updatedAt"`
}

// Position tracks live holdings per broker + symbol.
type Position struct {
	BrokerID      string      `json:"brokerId"`
	Symbol        string      `json:"symbol"`
	DisplayName   string      `json:"displayName,omitempty"`
	Market        MarketClass `json:"market"`
	Quantity      float64     `json:"quantity"`      // Positive=Long, Negative=Short (FX/Crypto Futures)
	AvailableQty  float64     `json:"availableQty"`  // For CN_STOCK T+1 sellable quantity
	AvgCost       float64     `json:"avgCost"`
	CurrentPrice  float64     `json:"currentPrice"`
	MarketValue   float64     `json:"marketValue"`
	UnrealizedPnL float64     `json:"unrealizedPnl"`
	UnrealizedPct float64     `json:"unrealizedPct"`
	RealizedPnL   float64     `json:"realizedPnl"`
	StopLoss      float64     `json:"stopLoss,omitempty"`
	TakeProfit    float64     `json:"takeProfit,omitempty"`
	StrategyID    string      `json:"strategyId,omitempty"`
	OpenedAt      int64       `json:"openedAt"`
	LastBuyDay    string      `json:"lastBuyDay,omitempty"` // YYYY-MM-DD in Asia/Shanghai for T+1
}

// AccountSnapshot captures broker cash, equity, margin, and PnL.
type AccountSnapshot struct {
	BrokerID      string  `json:"brokerId"`
	BrokerName    string  `json:"brokerName"`
	Mode          string  `json:"mode"` // paper | live | testnet | bridge
	Currency      string  `json:"currency"`
	InitialEquity float64 `json:"initialEquity"`
	Cash          float64 `json:"cash"`
	MarketValue   float64 `json:"marketValue"`
	Equity        float64 `json:"equity"`
	UnrealizedPnL float64 `json:"unrealizedPnl"`
	RealizedPnL   float64 `json:"realizedPnl"`
	TodayPnL      float64 `json:"todayPnl"`
	TodayPnLPct   float64 `json:"todayPnlPct"`
	PeakEquity    float64 `json:"peakEquity"`
	DrawdownPct   float64 `json:"drawdownPct"`
	BuyingPower   float64 `json:"buyingPower"`
	UpdatedAt     int64   `json:"updatedAt"`
}

// EquityPoint is one point on an equity/drawdown curve.
type EquityPoint struct {
	Timestamp   int64   `json:"timestamp"`
	TimeStr     string  `json:"timeStr"`
	Equity      float64 `json:"equity"`
	Benchmark   float64 `json:"benchmark,omitempty"`
	DrawdownPct float64 `json:"drawdownPct"`
}

// Signal is produced by built-in or user-script strategies.
type Signal struct {
	Action        string  `json:"action"` // BUY | SELL | HOLD | CLOSE
	TargetWeight  float64 `json:"targetWeight"` // 0.0 to 1.0 (or negative for short in FX/Crypto)
	Confidence    float64 `json:"confidence"`   // 0.0 to 1.0
	StopLossPct   float64 `json:"stopLossPct,omitempty"`
	TakeProfitPct float64 `json:"takeProfitPct,omitempty"`
	Regime        string  `json:"regime,omitempty"`
	Reason        string  `json:"reason"`
}

// BrokerProfile holds non-secret configuration for a broker connection.
type BrokerProfile struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Category      string            `json:"category"` // CN_DIRECT | GLOBAL_EQUITY | FOREX_CFD | CRYPTO | PAPER
	DirectChina   bool              `json:"directChina"`
	Enabled       bool              `json:"enabled"`
	Connected     bool              `json:"connected"`
	Mode          string            `json:"mode"` // paper | live | testnet | bridge
	Endpoint      string            `json:"endpoint,omitempty"`
	ProxyURL      string            `json:"proxyUrl,omitempty"` // Only used when DirectChina==false
	AccountID     string            `json:"accountId,omitempty"`
	HasAPIKey     bool              `json:"hasApiKey"`
	APIKeyMasked  string            `json:"apiKeyMasked,omitempty"`
	HasSecret     bool              `json:"hasSecret"`
	HasPassphrase bool              `json:"hasPassphrase"`
	LatencyMs     int64             `json:"latencyMs"`
	LastCheckAt   int64             `json:"lastCheckAt,omitempty"`
	StatusMessage string            `json:"statusMessage,omitempty"`
	Capabilities  []string          `json:"capabilities"`
	Meta          map[string]string `json:"meta,omitempty"`
}

// RiskConfig defines non-bypassable pre-trade risk limits.
type RiskConfig struct {
	KillSwitchActive    bool    `json:"killSwitchActive"`
	MaxSingleOrderPct   float64 `json:"maxSingleOrderPct"`   // Default 25% of equity
	MaxSymbolExposurePct float64 `json:"maxSymbolExposurePct"` // Default 35% of equity
	MaxDailyLossPct     float64 `json:"maxDailyLossPct"`     // Default 3.0% daily halt
	MaxDrawdownPct      float64 `json:"maxDrawdownPct"`      // Default 12.0% total kill-switch
	MaxPriceDeviationPct float64 `json:"maxPriceDeviationPct"` // Fat-finger guard, default 5%
	MaxOrdersPerMinute  int     `json:"maxOrdersPerMinute"`  // Storm limiter, default 20
	EnforceCN_TPlus1    bool    `json:"enforceCnTPlus1"`     // Default true for CN_STOCK
	AllowShortSelling   bool    `json:"allowShortSelling"`   // Only for FOREX/CRYPTO/US margin
	RequirePaperFirst   bool    `json:"requirePaperFirst"`   // Safety guard
}

// RiskCheckResult describes the outcome of pre-trade validation.
type RiskCheckResult struct {
	Allowed         bool    `json:"allowed"`
	NormalizedQty   float64 `json:"normalizedQty"`
	EstimatedCost   float64 `json:"estimatedCost"`
	RejectCode      string  `json:"rejectCode,omitempty"`
	RejectReason    string  `json:"rejectReason,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

// AIConfig configures the optional universal AI trading decision engine.
type AIConfig struct {
	Enabled         bool     `json:"enabled"`
	Mode            string   `json:"mode"` // off | advisory | copilot | full_ai
	Provider        string   `json:"provider"` // deepseek | qwen | glm | kimi | doubao | openai | anthropic | gemini | grok | openrouter | ollama | custom
	Model           string   `json:"model"`
	BaseURL         string   `json:"baseUrl"`
	DirectChina     bool     `json:"directChina"`
	HasAPIKey       bool     `json:"hasApiKey"`
	APIKeyMasked    string   `json:"apiKeyMasked,omitempty"`
	Temperature     float64  `json:"temperature"`
	TimeoutSeconds  int      `json:"timeoutSeconds"`
	MinConfidence   float64  `json:"minConfidence"` // Minimum AI confidence to override/approve (e.g. 0.65)
	ConsensusModels []string `json:"consensusModels,omitempty"`
	SystemPrompt    string   `json:"systemPrompt,omitempty"`
}

// AIDecision is the strictly parsed structured output from any LLM provider.
type AIDecision struct {
	Provider       string  `json:"provider"`
	Model          string  `json:"model"`
	Action         string  `json:"action"` // BUY | SELL | HOLD | CLOSE
	Confidence     float64 `json:"confidence"`
	SizeMultiplier float64 `json:"sizeMultiplier"` // 0.0 - 1.5
	StopLossPct    float64 `json:"stopLossPct"`
	TakeProfitPct  float64 `json:"takeProfitPct"`
	Reasoning      string  `json:"reasoning"`
	LatencyMs      int64   `json:"latencyMs"`
	FallbackUsed   bool    `json:"fallbackUsed"`
	Timestamp      int64   `json:"timestamp"`
}

// CustomScript holds a user-authored JS or Python strategy.
type CustomScript struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Language     string `json:"language"` // js | python
	Description  string `json:"description"`
	RiskTier     int    `json:"riskTier"` // 1..5
	Code         string `json:"code"`
	UpdatedAt    int64  `json:"updatedAt"`
	UserModified bool   `json:"userModified,omitempty"`
}

// BotInstance represents an active or paused autonomous hosted trading bot.
type BotInstance struct {
	ID                   string      `json:"id"`
	Name                 string      `json:"name"`
	BrokerID             string      `json:"brokerId"`
	Symbol               string      `json:"symbol"`
	DisplayName          string      `json:"displayName,omitempty"`
	Market               MarketClass `json:"market"`
	Interval             string      `json:"interval"`        // 1m | 5m | 15m | 60m | 1d
	PollIntervalSec      int         `json:"pollIntervalSec"` // Market-calibrated execution cadence (5s Crypto / 6s FX / 10s US / 20s CN)
	StrategyID           string      `json:"strategyId"`      // Built-in ID or "custom:<scriptId>"
	RiskLevel            int         `json:"riskLevel"`       // 1..100 continuous spectrum
	AllocatedCash        float64     `json:"allocatedCash"`
	UseAI                bool        `json:"useAi"`
	Status               string      `json:"status"` // running | paused | halted | error
	LastSignal           string      `json:"lastSignal"`
	LastReason           string      `json:"lastReason"`
	LastAIDecision       *AIDecision `json:"lastAiDecision,omitempty"`
	LastPrice            float64     `json:"lastPrice"`
	TrailingStopPrice    float64     `json:"trailingStopPrice,omitempty"`
	StoppedDay           string      `json:"stoppedDay,omitempty"`
	LastOrderAt          int64       `json:"lastOrderAt,omitempty"`
	LastOrderSide        Side        `json:"lastOrderSide,omitempty"`
	LastExitBarTimestamp int64       `json:"lastExitBarTimestamp,omitempty"`
	CyclesRun            int64       `json:"cyclesRun"`
	TradesExecuted       int64       `json:"tradesExecuted"`
	RealizedPnL          float64     `json:"realizedPnl"`
	LastRunAt            int64       `json:"lastRunAt"`
	CreatedAt            int64       `json:"createdAt"`
	LastError            string      `json:"lastError,omitempty"`

	// Daily live-execution telemetry (Beijing trading day YYYY-MM-DD) so users can ALWAYS distinguish
	// "healthy waiting for a high-probability setup" vs "blocked by funds/shield" vs "broker/system error"!
	TelemetryDay        string `json:"telemetryDay,omitempty"`
	TodayOpenCycles     int64  `json:"todayOpenCycles,omitempty"`
	TodayHoldCycles     int64  `json:"todayHoldCycles,omitempty"`
	TodayBuySignals     int64  `json:"todayBuySignals,omitempty"`
	TodaySellSignals    int64  `json:"todaySellSignals,omitempty"`
	TodaySkippedCycles  int64  `json:"todaySkippedCycles,omitempty"`
	TodayErrorCycles    int64  `json:"todayErrorCycles,omitempty"`
	TodayOrdersPlaced   int64  `json:"todayOrdersPlaced,omitempty"`
	LastNoTradeCategory string `json:"lastNoTradeCategory,omitempty"` // WAITING_SIGNAL | HOLDING_PROTECT | MARKET_CLOSED | INSUFFICIENT_LOT | RISK_OR_SHIELD | BROKER_OFFLINE | DATA_ERROR | ORDER_ERROR | TRADED
	LastNoTradeDetail   string `json:"lastNoTradeDetail,omitempty"`
	LastIssueAt         int64  `json:"lastIssueAt,omitempty"`
	LastIssueReason     string `json:"lastIssueReason,omitempty"`
}

// TradeHealthCheck represents one step in the 5-point live trading pipeline self-test.
type TradeHealthCheck struct {
	Key     string `json:"key"`    // quotes | broker | bots | affordability | risk
	Label   string `json:"label"`  // Plain-Chinese title
	Status  string `json:"status"` // ok | warn | error
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
}

// BotHealthDigest summarizes today's execution telemetry and plain-Chinese no-order reason for one bot.
type BotHealthDigest struct {
	BotID               string      `json:"botId"`
	Symbol              string      `json:"symbol"`
	DisplayName         string      `json:"displayName"`
	Market              MarketClass `json:"market"`
	Status              string      `json:"status"`
	StrategyID          string      `json:"strategyId"`
	LastPrice           float64     `json:"lastPrice"`
	MinLotCost          float64     `json:"minLotCost,omitempty"`
	AllocatedCash       float64     `json:"allocatedCash"`
	Affordable          bool        `json:"affordable"`
	HeldQty             float64     `json:"heldQty"`
	TodayOpenCycles     int64       `json:"todayOpenCycles"`
	TodayHoldCycles     int64       `json:"todayHoldCycles"`
	TodayBuySignals     int64       `json:"todayBuySignals"`
	TodaySellSignals    int64       `json:"todaySellSignals"`
	TodaySkippedCycles  int64       `json:"todaySkippedCycles"`
	TodayErrorCycles    int64       `json:"todayErrorCycles"`
	TodayOrdersPlaced   int64       `json:"todayOrdersPlaced"`
	LastSignal          string      `json:"lastSignal"`
	LastNoTradeCategory string      `json:"lastNoTradeCategory"`
	LastNoTradeDetail   string      `json:"lastNoTradeDetail"`
	LastIssueAt         int64       `json:"lastIssueAt,omitempty"`
	LastIssueReason     string      `json:"lastIssueReason,omitempty"`
	LastRunAt           int64       `json:"lastRunAt"`
}

// TradeHealthIssue captures a preserved intraday warning/error/block event from today's session.
type TradeHealthIssue struct {
	Timestamp int64  `json:"timestamp"`
	TimeStr   string `json:"timeStr"`
	Level     string `json:"level"`
	Category  string `json:"category"`
	Message   string `json:"message"`
	Details   string `json:"details,omitempty"`
}

// TradeHealthReport answers the user's #1 live-trading question in 1 second:
// "Did QuantPulse place 0 orders today because there was no good setup, or because of a bug/disconnect/fund limit?"
type TradeHealthReport struct {
	BrokerID           string             `json:"brokerId"`
	BrokerLabel        string             `json:"brokerLabel"`
	TradingDay         string             `json:"tradingDay"`
	CheckedAt          int64              `json:"checkedAt"`
	ProbedLive         bool               `json:"probedLive"`
	Verdict            string             `json:"verdict"` // healthy_waiting | healthy_traded | warning_skipped | warning_idle | error_blocked
	VerdictBadge       string             `json:"verdictBadge"`
	Headline           string             `json:"headline"`
	Explanation        string             `json:"explanation"`
	ActionHint         string             `json:"actionHint,omitempty"`
	ActionType         string             `json:"actionType,omitempty"` // wake_broker | elevate | unlock_risk | start_autopilot | none
	MarketOpen         bool               `json:"marketOpen"`
	MarketStatusLabel  string             `json:"marketStatusLabel"`
	TotalRunningBots   int                `json:"totalRunningBots"`
	TodayOpenCycles    int64              `json:"todayOpenCycles"`
	TodayHoldCycles    int64              `json:"todayHoldCycles"`
	TodayBuySignals    int64              `json:"todayBuySignals"`
	TodaySellSignals   int64              `json:"todaySellSignals"`
	TodaySkippedCycles int64              `json:"todaySkippedCycles"`
	TodayErrorCycles   int64              `json:"todayErrorCycles"`
	TodayOrdersPlaced  int64              `json:"todayOrdersPlaced"`
	Checks             []TradeHealthCheck `json:"checks"`
	BotDigests         []BotHealthDigest  `json:"botDigests"`
	RecentIssues       []TradeHealthIssue `json:"recentIssues,omitempty"`
}

// AuditEvent records every security, risk, order, AI, and system event.
type AuditEvent struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	TimeStr   string `json:"timeStr"`
	Level     string `json:"level"`    // INFO | WARN | ERROR | TRADE | RISK | AI
	Category  string `json:"category"` // ORDER | RISK | BOT | BROKER | AI | UPDATER | SYSTEM
	Message   string `json:"message"`
	Details   string `json:"details,omitempty"`
}

// SmartOrderKind identifies an institutional algorithmic or conditional order rule.
type SmartOrderKind string

const (
	SmartPriceAbove      SmartOrderKind = "PRICE_ABOVE"      // 价格涨破触发
	SmartPriceBelow      SmartOrderKind = "PRICE_BELOW"      // 价格跌破触发
	SmartTrailingTP      SmartOrderKind = "TRAILING_TP"      // 创高回落止盈
	SmartTrailingRebound SmartOrderKind = "TRAILING_REBOUND" // 创低反弹抄底
	SmartGrid            SmartOrderKind = "GRID"             // 自动网格交易
	SmartTWAP            SmartOrderKind = "TWAP"             // 机构 TWAP 拆单
	SmartScheduled       SmartOrderKind = "SCHEDULED"        // 定时条件委托
)

// SmartOrder represents a persisted conditional, trailing, grid, TWAP, or scheduled algorithmic order.
type SmartOrder struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	BrokerID       string         `json:"brokerId"`
	Symbol         string         `json:"symbol"`
	DisplayName    string         `json:"displayName,omitempty"`
	Market         MarketClass    `json:"market"`
	Kind           SmartOrderKind `json:"kind"`
	Side           Side           `json:"side"`
	ReduceOnly     *bool          `json:"reduceOnly,omitempty"`
	Status         string         `json:"status"` // active | paused | completed | error
	Quantity       float64        `json:"quantity"`
	OrderAmount    float64        `json:"orderAmount,omitempty"`
	TriggerPrice   float64        `json:"triggerPrice,omitempty"`
	TrailPct       float64        `json:"trailPct,omitempty"`
	PeakPrice      float64        `json:"peakPrice,omitempty"`
	LowerPrice     float64        `json:"lowerPrice,omitempty"`
	UpperPrice     float64        `json:"upperPrice,omitempty"`
	GridCount      int            `json:"gridCount,omitempty"`
	LastGridLevel  int            `json:"lastGridLevel"`
	Slices         int            `json:"slices,omitempty"`
	ExecutedSlices int            `json:"executedSlices,omitempty"`
	IntervalSec    int            `json:"intervalSec,omitempty"`
	NextRunAt      int64          `json:"nextRunAt,omitempty"`
	ScheduleTime   string         `json:"scheduleTime,omitempty"`
	LastFiredDay   string         `json:"lastFiredDay,omitempty"`
	LastPrice      float64        `json:"lastPrice,omitempty"`
	TriggeredCount int            `json:"triggeredCount"`
	LastNote       string         `json:"lastNote,omitempty"`
	CreatedAt      int64          `json:"createdAt"`
	UpdatedAt      int64          `json:"updatedAt"`
}

func NowUnix() int64 {
	return time.Now().UTC().Unix()
}

// FXContractSize returns the standard MT4/MT5 lot contract size (units per 1.00 lot) when trading via mt4/mt5.
// Paper and live_sync ledgers store direct unit quantities (1.0).
func FXContractSize(mkt MarketClass, symbol, brokerID string) float64 {
	if mkt != MarketForex {
		return 1.0
	}
	if brokerID != "mt4" && brokerID != "mt5" && brokerID != "MT4" && brokerID != "MT5" {
		return 1.0
	}
	s := symbol
	if len(s) > 6 {
		s = s[:6]
	}
	// Uppercase ASCII check without importing strings in types.go if not already imported
	buf := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		buf[i] = c
	}
	up := string(buf)
	if len(up) >= 3 && up[:3] == "XAU" {
		return 100.0 // 1 standard lot Gold = 100 troy oz
	}
	if len(up) >= 4 && up[:4] == "GOLD" {
		return 100.0
	}
	if len(up) >= 3 && up[:3] == "XAG" {
		return 5000.0 // 1 standard lot Silver = 5,000 troy oz
	}
	if len(up) >= 3 && (up[:3] == "XTI" || up[:3] == "XBR" || up[:3] == "WTI") {
		return 1000.0
	}
	return 100000.0 // 1 standard FX currency lot = 100,000 base units
}

// BotUnitNotional returns the conservative equity-allocation cost per 1.0 unit/lot for automated bot sizing
// (capping MT4/MT5 CFD effective leverage to 3x so bots trade safe micro/mini lots instead of blowing up accounts).
func BotUnitNotional(mkt MarketClass, symbol, brokerID string, price float64) float64 {
	if price <= 0 {
		return 0
	}
	mult := FXContractSize(mkt, symbol, brokerID)
	if mult > 1.0 {
		return (mult / 3.0) * price
	}
	return price
}

// GuardianUnitNotional returns the risk-guarded capital equivalent per 1.0 unit/lot (enforcing a hard 25x CFD
// leverage ceiling on MT4/MT5 so oversized lot counts are always blocked before reaching the broker).
func GuardianUnitNotional(mkt MarketClass, symbol, brokerID string, price float64) float64 {
	if price <= 0 {
		return 0
	}
	mult := FXContractSize(mkt, symbol, brokerID)
	if mult > 1.0 {
		return (mult / 25.0) * price
	}
	return price
}

func DefaultRiskConfig() RiskConfig {
	return RiskConfig{
		KillSwitchActive:     false,
		MaxSingleOrderPct:    25.0,
		MaxSymbolExposurePct: 35.0,
		MaxDailyLossPct:      3.5,
		MaxDrawdownPct:       12.0,
		MaxPriceDeviationPct: 5.0,
		MaxOrdersPerMinute:   20,
		EnforceCN_TPlus1:     true,
		AllowShortSelling:    true,
		RequirePaperFirst:    false,
	}
}
