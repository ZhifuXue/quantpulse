package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

func generateWebhookToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err == nil {
		return "qp_" + hex.EncodeToString(b)
	}
	return fmt.Sprintf("qp_%d", time.Now().UnixNano())
}

// PersistedState holds all durable local state atomically saved in ~/.quantpulse/state.json.
type PersistedState struct {
	Version           int                                    `json:"version"`
	Watchlist         []WatchlistItem                        `json:"watchlist"`
	RiskConfig        types.RiskConfig                       `json:"riskConfig"`
	AIConfig          types.AIConfig                         `json:"aiConfig"`
	BrokerProfiles    map[string]types.BrokerProfile         `json:"brokerProfiles"`
	BrokerPeakEquity  map[string]float64                     `json:"brokerPeakEquity,omitempty"`
	BrokerDayStart    map[string]float64                     `json:"brokerDayStart,omitempty"`
	BrokerDayKey      string                                 `json:"brokerDayKey,omitempty"`
	LiveSyncAccounts    map[string]types.AccountSnapshot       `json:"liveSyncAccounts,omitempty"`
	LiveSyncPositions   map[string]map[string]types.Position   `json:"liveSyncPositions,omitempty"`
	LastDirectAccounts  map[string]types.AccountSnapshot       `json:"lastDirectAccounts,omitempty"`
	LastDirectPositions map[string][]types.Position            `json:"lastDirectPositions,omitempty"`
	PaperAccount        types.AccountSnapshot                  `json:"paperAccount"`
	PaperPositions      map[string]types.Position              `json:"paperPositions"`
	Orders              []types.Order                          `json:"orders"`
	EquityHistory       []types.EquityPoint                    `json:"equityHistory"`
	CustomScripts       []types.CustomScript                   `json:"customScripts"`
	Bots                []types.BotInstance                    `json:"bots"`
	SmartOrders         []types.SmartOrder                     `json:"smartOrders,omitempty"`
	WebhookToken        string                                 `json:"webhookToken,omitempty"`
	AuditEvents         []types.AuditEvent                     `json:"auditEvents"`
	Preferences         UserPreferences                        `json:"preferences"`
}

type WatchlistItem struct {
	Symbol      string            `json:"symbol"`
	Name        string            `json:"name"`
	Market      types.MarketClass `json:"market"`
	Source      string            `json:"source"`
	DirectChina bool              `json:"directChina"`
}

type UserPreferences struct {
	Theme                 string `json:"theme"`                           // light | dark
	ColorScheme           string `json:"colorScheme"`                     // cn_red_up | intl_green_up
	DefaultBroker         string `json:"defaultBroker"`                   // paper | ths | mt5 | binance | ...
	ExplicitPaperSelected bool   `json:"explicitPaperSelected,omitempty"` // true only when user explicitly switched back to paper
	ActiveSymbol          string `json:"activeSymbol"`                    // sh600519
	ActiveInterval        string `json:"activeInterval"`                  // 1d
	UIMode                string `json:"uiMode"`                          // beginner | pro
	RiskProfile           string `json:"riskProfile"`                     // aggressive | balanced | conservative
}

type Store struct {
	mu        sync.RWMutex
	dataDir   string
	statePath string
	auditPath string
	state     PersistedState
}

func DefaultDataDir() string {
	if env := os.Getenv("QUANTPULSE_DATA_DIR"); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "quantpulse-data")
	}
	return filepath.Join(home, ".quantpulse")
}

func New(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dataDir:   dataDir,
		statePath: filepath.Join(dataDir, "state.json"),
		auditPath: filepath.Join(dataDir, "audit.jsonl"),
		state:     defaultState(),
	}
	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		bak := fmt.Sprintf("%s.corrupt.%d", s.statePath, time.Now().Unix())
		_ = os.Rename(s.statePath, bak)
		restored := false
		for _, cand := range []string{s.statePath + ".bak", s.statePath + ".pre-update"} {
			if rerr := s.loadFromPath(cand); rerr == nil {
				restored = true
				_ = s.saveLocked()
				break
			}
		}
		if !restored {
			s.state = defaultState()
			_ = s.saveLocked()
		}
	}
	return s, nil
}

func defaultState() PersistedState {
	now := time.Now().UTC()
	rc := types.DefaultRiskConfig()
	rc.MaxSingleOrderPct = 85.0
	rc.MaxSymbolExposurePct = 95.0
	rc.MaxDailyLossPct = 8.0
	rc.MaxDrawdownPct = 22.0
	return PersistedState{
		Version: 1,
		Watchlist: []WatchlistItem{
			{Symbol: "sh600519", Name: "贵州茅台", Market: types.MarketCNStock, Source: "tencent", DirectChina: true},
			{Symbol: "sz300750", Name: "宁德时代", Market: types.MarketCNStock, Source: "tencent", DirectChina: true},
			{Symbol: "sh510300", Name: "沪深300ETF", Market: types.MarketCNStock, Source: "ths", DirectChina: true},
			{Symbol: "sz000001", Name: "平安银行", Market: types.MarketCNStock, Source: "ths", DirectChina: true},
			{Symbol: "usNVDA", Name: "英伟达 NVDA", Market: types.MarketUSStock, Source: "tencent", DirectChina: true},
			{Symbol: "usAAPL", Name: "苹果 AAPL", Market: types.MarketUSStock, Source: "tencent", DirectChina: true},
			{Symbol: "hk00700", Name: "腾讯控股", Market: types.MarketHKStock, Source: "tencent", DirectChina: true},
			{Symbol: "XAUUSD", Name: "现货黄金 XAU/USD", Market: types.MarketForex, Source: "mt5", DirectChina: true},
			{Symbol: "EURUSD", Name: "欧元/美元 EUR/USD", Market: types.MarketForex, Source: "mt4", DirectChina: true},
			{Symbol: "BTCUSDT", Name: "比特币 BTC/USDT", Market: types.MarketCrypto, Source: "binance", DirectChina: false},
			{Symbol: "ETHUSDT", Name: "以太坊 ETH/USDT", Market: types.MarketCrypto, Source: "binance", DirectChina: false},
			{Symbol: "SOLUSDT", Name: "Solana SOL/USDT", Market: types.MarketCrypto, Source: "okx", DirectChina: false},
		},
		RiskConfig: rc,
		AIConfig: types.AIConfig{
			Enabled:        false,
			Mode:           "off",
			Provider:       "deepseek",
			Model:          "deepseek-chat",
			BaseURL:        "https://api.deepseek.com/v1",
			DirectChina:    true,
			Temperature:    0.15,
			TimeoutSeconds: 18,
			MinConfidence:  0.65,
		},
		BrokerProfiles:      make(map[string]types.BrokerProfile),
		LiveSyncAccounts:    make(map[string]types.AccountSnapshot),
		LiveSyncPositions:   make(map[string]map[string]types.Position),
		LastDirectAccounts:  make(map[string]types.AccountSnapshot),
		LastDirectPositions: make(map[string][]types.Position),
		PaperAccount: types.AccountSnapshot{
			BrokerID:      "paper",
			BrokerName:    "全市场高仿真托管模拟盘 (A股T+1 / 美股 / 外汇 / 币圈)",
			Mode:          "paper",
			Currency:      "CNY",
			InitialEquity: 1000000.0,
			Cash:          1000000.0,
			Equity:        1000000.0,
			PeakEquity:    1000000.0,
			BuyingPower:   1000000.0,
			UpdatedAt:     now.Unix(),
		},
		PaperPositions: make(map[string]types.Position),
		Orders:         []types.Order{},
		EquityHistory: []types.EquityPoint{
			{
				Timestamp:   now.Unix(),
				TimeStr:     now.Format("2006-01-02 15:04"),
				Equity:      1000000.0,
				Benchmark:   1000000.0,
				DrawdownPct: 0,
			},
		},
		CustomScripts: []types.CustomScript{},
		Bots:          []types.BotInstance{},
		SmartOrders:   []types.SmartOrder{},
		WebhookToken:  generateWebhookToken(),
		AuditEvents:   []types.AuditEvent{},
		Preferences: UserPreferences{
			Theme:          "light",
			ColorScheme:    "cn_red_up",
			DefaultBroker:  "paper",
			ActiveSymbol:   "sh600519",
			ActiveInterval: "1d",
			UIMode:         "beginner",
			RiskProfile:    "balanced",
		},
	}
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) RotateWebhookToken() string {
	tok := generateWebhookToken()
	_ = s.Update(func(st *PersistedState) {
		st.WebhookToken = tok
	})
	return tok
}

// CacheDirectPortfolio updates the last verified real-broker account & positions snapshot in memory immediately
// and flushes to disk whenever holdings/equity change or at least 20s elapsed, so OTA restarts during closed
// market hours ALWAYS restore the user's real logged-in portfolio instead of falling back to paper simulation.
func (s *Store) CacheDirectPortfolio(brokerID string, acct *types.AccountSnapshot, positions []types.Position) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.LastDirectAccounts == nil {
		s.state.LastDirectAccounts = make(map[string]types.AccountSnapshot)
	}
	if s.state.LastDirectPositions == nil {
		s.state.LastDirectPositions = make(map[string][]types.Position)
	}
	shouldFlush := false
	now := time.Now().UTC().Unix()
	if acct != nil && (acct.Equity > 0 || acct.Cash > 0) {
		cp := *acct
		cp.BrokerID = bid
		if cp.UpdatedAt <= 0 {
			cp.UpdatedAt = now
		}
		prev, existed := s.state.LastDirectAccounts[bid]
		if !existed || math.Abs(prev.Equity-cp.Equity) > 0.01 || math.Abs(prev.Cash-cp.Cash) > 0.01 || now-prev.UpdatedAt >= 20 {
			shouldFlush = true
		}
		s.state.LastDirectAccounts[bid] = cp
	}
	if positions != nil {
		cpPos := make([]types.Position, len(positions))
		for i := range positions {
			cpPos[i] = positions[i]
			if cpPos[i].BrokerID == "" {
				cpPos[i].BrokerID = bid
			}
		}
		prevPos, existed := s.state.LastDirectPositions[bid]
		if !existed || len(prevPos) != len(cpPos) {
			shouldFlush = true
		} else {
			for i := range cpPos {
				if prevPos[i].Symbol != cpPos[i].Symbol || math.Abs(prevPos[i].Quantity-cpPos[i].Quantity) > 1e-8 {
					shouldFlush = true
					break
				}
			}
		}
		s.state.LastDirectPositions[bid] = cpPos
	}
	if shouldFlush {
		_ = s.saveLocked()
	}
}

func (s *Store) Snapshot() PersistedState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, _ := json.Marshal(s.state)
	var cp PersistedState
	_ = json.Unmarshal(b, &cp)
	return cp
}

func (s *Store) Update(fn func(st *PersistedState)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.state)
	return s.saveLocked()
}

func (s *Store) AppendAudit(level, category, msg, details string) types.AuditEvent {
	now := time.Now().UTC()
	ev := types.AuditEvent{
		ID:        fmt.Sprintf("ev_%d", now.UnixNano()),
		Timestamp: now.Unix(),
		TimeStr:   now.Format("2006-01-02 15:04:05"),
		Level:     level,
		Category:  category,
		Message:   msg,
		Details:   details,
	}
	s.mu.Lock()
	s.state.AuditEvents = append([]types.AuditEvent{ev}, s.state.AuditEvents...)
	if len(s.state.AuditEvents) > 500 {
		s.state.AuditEvents = s.state.AuditEvents[:500]
	}
	_ = s.saveLocked()
	// Append to audit.jsonl (bounded rotation at 5MB to prevent disk bloat)
	if st, err := os.Stat(s.auditPath); err == nil && st.Size() > 5*1024*1024 {
		_ = os.Remove(s.auditPath)
	}
	if f, err := os.OpenFile(s.auditPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if line, err := json.Marshal(ev); err == nil {
			_, _ = f.Write(append(line, '\n'))
		}
		_ = f.Close()
	}
	s.mu.Unlock()
	return ev
}

// CreatePreUpdateBackup writes verified snapshots of state.json, vault.enc, and .vault.salt to *.pre-update
// right before an in-place update so accounts, encrypted API keys, holdings, and running trading tasks can NEVER be lost.
func (s *Store) CreatePreUpdateBackup() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.saveLocked(); err != nil {
		return err
	}
	copyBackup := func(src, dst string, perm os.FileMode) error {
		raw, err := os.ReadFile(src)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		return writeFileAtomicSyncStore(dst, raw, perm)
	}
	if err := copyBackup(s.statePath, s.statePath+".pre-update", 0o644); err != nil {
		return err
	}
	_ = copyBackup(filepath.Join(s.dataDir, "vault.enc"), filepath.Join(s.dataDir, "vault.enc.pre-update"), 0o600)
	_ = copyBackup(filepath.Join(s.dataDir, ".vault.salt"), filepath.Join(s.dataDir, ".vault.salt.pre-update"), 0o600)
	return nil
}

func (s *Store) load() error {
	return s.loadFromPath(s.statePath)
}

func (s *Store) loadFromPath(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var st PersistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return err
	}
	if st.PaperPositions == nil {
		st.PaperPositions = make(map[string]types.Position)
	}
	if st.BrokerProfiles == nil {
		st.BrokerProfiles = make(map[string]types.BrokerProfile)
	}
	if st.BrokerPeakEquity == nil {
		st.BrokerPeakEquity = make(map[string]float64)
	}
	if st.BrokerDayStart == nil {
		st.BrokerDayStart = make(map[string]float64)
	}
	if st.LiveSyncAccounts == nil {
		st.LiveSyncAccounts = make(map[string]types.AccountSnapshot)
	}
	if st.LiveSyncPositions == nil {
		st.LiveSyncPositions = make(map[string]map[string]types.Position)
	}
	if st.LastDirectAccounts == nil {
		st.LastDirectAccounts = make(map[string]types.AccountSnapshot)
	}
	if st.LastDirectPositions == nil {
		st.LastDirectPositions = make(map[string][]types.Position)
	}
	if st.SmartOrders == nil {
		st.SmartOrders = []types.SmartOrder{}
	}
	if st.WebhookToken == "" {
		st.WebhookToken = generateWebhookToken()
	}
	if len(st.Watchlist) == 0 {
		st.Watchlist = defaultState().Watchlist
	}
	if st.Preferences.Theme == "" {
		st.Preferences = defaultState().Preferences
	}
	if st.Preferences.RiskProfile == "" {
		st.Preferences.RiskProfile = "balanced"
	}
	if (st.Preferences.DefaultBroker == "" || strings.EqualFold(st.Preferences.DefaultBroker, "paper")) && !st.Preferences.ExplicitPaperSelected {
		if realBid := inferConfiguredRealBroker(&st); realBid != "" {
			st.Preferences.DefaultBroker = realBid
		}
	}
	// Heal any missing/zero RiskConfig fields when migrating from early versions
	defRisk := defaultState().RiskConfig
	if st.RiskConfig.MaxSingleOrderPct <= 0 {
		st.RiskConfig.MaxSingleOrderPct = defRisk.MaxSingleOrderPct
	}
	if st.RiskConfig.MaxSymbolExposurePct <= 0 {
		st.RiskConfig.MaxSymbolExposurePct = defRisk.MaxSymbolExposurePct
	}
	if st.RiskConfig.MaxDailyLossPct <= 0 {
		st.RiskConfig.MaxDailyLossPct = defRisk.MaxDailyLossPct
	}
	if st.RiskConfig.MaxDrawdownPct <= 0 {
		st.RiskConfig.MaxDrawdownPct = defRisk.MaxDrawdownPct
	}
	if st.RiskConfig.MaxPriceDeviationPct <= 0 {
		st.RiskConfig.MaxPriceDeviationPct = defRisk.MaxPriceDeviationPct
	}
	if st.RiskConfig.MaxOrdersPerMinute <= 0 {
		st.RiskConfig.MaxOrdersPerMinute = defRisk.MaxOrdersPerMinute
	}
	s.state = st
	return nil
}

// inferConfiguredRealBroker detects a previously logged-in real brokerage account when upgrading from
// versions where DefaultBroker remained "paper" so users never have to re-login after closing/reopening.
func inferConfiguredRealBroker(st *PersistedState) string {
	priority := []string{"ths", "tencent", "mt5", "mt4", "binance", "okx", "bybit", "alpaca"}
	for _, bid := range priority {
		if acct, ok := st.LastDirectAccounts[bid]; ok && (acct.Equity > 0 || acct.Cash > 0) {
			return bid
		}
		if acct, ok := st.LiveSyncAccounts[bid]; ok && (acct.Equity > 0 || acct.Cash > 0) {
			return bid
		}
	}
	for _, b := range st.Bots {
		bid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bid != "" && bid != "paper" {
			return bid
		}
	}
	for _, bid := range priority {
		bp, ok := st.BrokerProfiles[bid]
		if !ok {
			continue
		}
		switch bid {
		case "ths", "tencent":
			if bp.Mode == "native_win32" || bp.Mode == "bridge" || bp.Mode == "live_sync" {
				return bid
			}
		case "mt4", "mt5":
			if bp.Mode != "" && bp.Mode != "paper" && (bp.Connected || bp.Mode == "live_sync" || len(bp.Meta) > 0 || bp.AccountID != "") {
				return bid
			}
		case "binance", "okx", "bybit":
			if bp.Enabled && (bp.Connected || bp.HasAPIKey || bp.APIKeyMasked != "" || bp.Mode == "live_sync") {
				return bid
			}
		case "alpaca":
			if bp.Enabled && (bp.Connected || bp.HasAPIKey || bp.APIKeyMasked != "" || bp.Mode == "live" || bp.Mode == "live_sync") {
				return bid
			}
		}
	}
	return ""
}

func writeFileAtomicSyncStore(dst string, data []byte, perm os.FileMode) error {
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for i := 0; i < 5; i++ {
		if err := os.Rename(tmp, dst); err == nil {
			return nil
		}
		time.Sleep(time.Duration(25*(i+1)) * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return os.WriteFile(dst, data, perm)
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	// Preserve previous valid state.json as rolling backup before overwriting
	if prev, perr := os.ReadFile(s.statePath); perr == nil && len(prev) > 20 && json.Valid(prev) {
		_ = writeFileAtomicSyncStore(s.statePath+".bak", prev, 0o644)
	}
	return writeFileAtomicSyncStore(s.statePath, raw, 0o644)
}
