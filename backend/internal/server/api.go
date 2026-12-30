package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"net/url"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"quantpulse/internal/ai"
	"quantpulse/internal/algo"
	"quantpulse/internal/autopilot"
	"quantpulse/internal/broker"
	"quantpulse/internal/market"
	"quantpulse/internal/risk"
	"quantpulse/internal/store"
	"quantpulse/internal/strategy"
	"quantpulse/internal/syspriv"
	"quantpulse/internal/types"
	"quantpulse/internal/updater"
	"quantpulse/internal/vault"
)

type Server struct {
	Store    *store.Store
	Vault    *vault.Vault
	Router   *market.Router
	Guardian *risk.Guardian
	Brokers  *broker.Registry
	Brain    *ai.Brain
	Daemon   *autopilot.Daemon
	Algo     *algo.Engine
	Updater  *updater.Manager

	staticFS            fs.FS
	wsMu                sync.Mutex
	wsConns             map[*websocket.Conn]*sync.Mutex
	upgrader            websocket.Upgrader
	bridges             map[string]BridgeFile
	scanMu              sync.RWMutex
	scanCache           *broker.LocalEnvScanResult
	startupPrivPrompted bool
	liveSyncedMu        sync.Mutex
	liveSyncedOnce      map[string]bool
	reconnMu            sync.Mutex
	reconnecting        map[string]bool
	rotateMu            sync.Mutex
	lastAutoRotateAt    map[string]int64
	rotateStopCh        chan struct{}
	rotateStopOnce      sync.Once
	onExitApp           func()
	relaunchArgs        []string
}

// SetRelaunchArgs stores the startup CLI flags (--port/--serve-only/--data-dir) so UAC elevation preserves them.
func (s *Server) SetRelaunchArgs(args []string) {
	s.relaunchArgs = append([]string(nil), args...)
}

func (s *Server) markLiveSynced(brokerID string) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" {
		return
	}
	s.liveSyncedMu.Lock()
	s.liveSyncedOnce[bid] = true
	s.liveSyncedMu.Unlock()
}

func (s *Server) hasLiveSynced(brokerID string) bool {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	s.liveSyncedMu.Lock()
	ok := s.liveSyncedOnce[bid]
	s.liveSyncedMu.Unlock()
	return ok
}

func (s *Server) clearLiveSynced(brokerID string) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" {
		return
	}
	s.liveSyncedMu.Lock()
	delete(s.liveSyncedOnce, bid)
	s.liveSyncedMu.Unlock()
}

func (s *Server) hasRunningRealBrokerBots() bool {
	for _, b := range s.Daemon.ListBots() {
		bid := strings.ToLower(strings.TrimSpace(b.BrokerID))
		if bid != "" && bid != "paper" && b.Status == "running" {
			return true
		}
	}
	return false
}

func (s *Server) broadcastStartupPrivilegeOnce(target, reason, source string) {
	if syspriv.IsCurrentProcessAdmin() {
		return
	}
	s.scanMu.Lock()
	if s.startupPrivPrompted {
		s.scanMu.Unlock()
		return
	}
	s.startupPrivPrompted = true
	s.scanMu.Unlock()
	s.Broadcast("privilegeRequired", map[string]any{
		"needsElevation": true,
		"target":         target,
		"reason":         reason,
		"source":         source,
		"privilege":      syspriv.CurrentStatus(),
	})
}

type BridgeFile struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	Platform    string `json:"platform"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

func isAllowedLocalOrigin(r *http.Request) bool {
	if r != nil && r.URL != nil && r.URL.Path == "/api/webhook/signal" {
		return true // authenticated via constant-time X-QP-Token secret
	}
	var origin, secSite, reqHost string
	if r != nil {
		origin = strings.TrimSpace(r.Header.Get("Origin"))
		secSite = strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
		reqHost = strings.TrimSpace(r.Host)
	}
	if secSite == "cross-site" {
		return false
	}
	if origin == "" {
		return true // native WebView / local CLI / same-origin GET
	}
	if strings.EqualFold(origin, "null") {
		// Native WKWebView / WebView2 file-backed frames send Origin: null with Sec-Fetch-Site != cross-site
		return secSite != "cross-site"
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if reqHost != "" && strings.EqualFold(u.Host, reqHost) {
			return true
		}
		host := strings.ToLower(u.Hostname())
		return host == "127.0.0.1" || host == "localhost" || host == "::1"
	case "app", "wails", "tauri", "file":
		return true
	default:
		return false
	}
}

func New(dataDir string, staticFS fs.FS, bridges map[string]BridgeFile, onExitApp func()) (*Server, error) {
	st, err := store.New(dataDir)
	if err != nil {
		return nil, err
	}
	v, err := vault.New(dataDir)
	if err != nil {
		return nil, err
	}
	snap := st.Snapshot()
	router := market.NewRouter("")
	guardian := risk.NewGuardian(snap.RiskConfig)
	brokers := broker.NewRegistry(st, v, router, guardian)
	if len(bridges) > 0 {
		emb := make(map[string]string, len(bridges))
		for _, bf := range bridges {
			if bf.Filename != "" && bf.Content != "" {
				emb[bf.Filename] = bf.Content
			}
		}
		brokers.SetEmbeddedBridges(emb)
	}
	brain := ai.NewBrain(snap.AIConfig, v)
	upd := updater.NewManager(dataDir, onExitApp)

	s := &Server{
		Store:          st,
		Vault:          v,
		Router:         router,
		Guardian:       guardian,
		Brokers:        brokers,
		Brain:          brain,
		Updater:        upd,
		staticFS:       staticFS,
		wsConns:        make(map[*websocket.Conn]*sync.Mutex),
		bridges:        bridges,
		liveSyncedOnce:   make(map[string]bool),
		reconnecting:     make(map[string]bool),
		lastAutoRotateAt: make(map[string]int64),
		rotateStopCh:     make(chan struct{}),
		onExitApp:        onExitApp,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return isAllowedLocalOrigin(r)
			},
		},
	}
	s.Daemon = autopilot.NewDaemon(st, router, brokers, guardian, brain, s.Broadcast)
	s.Algo = algo.NewEngine(st, router, brokers, s.Broadcast)
	// Ensure starter & upgraded built-in tpl_* script templates are always in sync while preserving user scripts
	defaults := strategy.DefaultScriptTemplates()
	_ = st.Update(func(ps *store.PersistedState) {
		if len(ps.CustomScripts) == 0 {
			ps.CustomScripts = defaults
			return
		}
		byID := make(map[string]types.CustomScript, len(defaults))
		for _, d := range defaults {
			byID[d.ID] = d
		}
		seen := make(map[string]bool)
		updated := make([]types.CustomScript, 0, len(ps.CustomScripts)+len(defaults))
		for _, sc := range ps.CustomScripts {
			if strings.HasPrefix(sc.ID, "tpl_") && !sc.UserModified {
				if d, ok := byID[sc.ID]; ok {
					updated = append(updated, d)
					seen[sc.ID] = true
					continue
				}
			}
			updated = append(updated, sc)
			seen[sc.ID] = true
		}
		for _, d := range defaults {
			if !seen[d.ID] {
				updated = append(updated, d)
			}
		}
		ps.CustomScripts = updated
	})
	return s, nil
}

func (s *Server) StartBackground() {
	s.Daemon.Start()
	s.Algo.Start()
	s.startOpportunityRotationLoop()
	s.Updater.SetStatusCallback(func(st updater.UpdateStatus) {
		s.Broadcast("updater", st)
	})
	s.Updater.StartHourlyAutoCheck(30 * time.Minute)
	// Fast non-blocking background environment radar + 100% silent startup reconnect of previously linked real brokers
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[bg] recovered panic in startup radar: %v\n%s", rec, string(debug.Stack()))
			}
		}()
		bootSnap := s.Store.Snapshot()
		prefBid := strings.ToLower(strings.TrimSpace(bootSnap.Preferences.DefaultBroker))
		hint := "国投证券"
		if bp, ok := bootSnap.BrokerProfiles[prefBid]; ok && bp.Meta != nil && bp.Meta["brokerLabel"] != "" {
			hint = bp.Meta["brokerLabel"]
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		scan := broker.ScanLocalTradingEnv(ctx, hint)
		cancel()
		s.scanMu.Lock()
		s.scanCache = &scan
		s.scanMu.Unlock()
		s.Broadcast("envScan", scan)
		if scan.NeedsElevation && prefBid != "" && prefBid != "paper" {
			s.broadcastStartupPrivilegeOnce(scan.ElevatedTarget, scan.ElevationReason, "startup_reconnect")
		}

		// Silently re-attach any previously configured real direct broker ONCE on app startup (even on weekends / after-hours)
		// using WithSilentWin32Read so desktop GUI clients never lose focus while miniQMT bridges & balances restore automatically.
		for _, prof := range s.Brokers.ListProfiles() {
			if !broker.IsDirectExternalBroker(prof) {
				continue
			}
			rctx, rcancel := context.WithTimeout(broker.WithSilentWin32Read(context.Background()), 6*time.Second)
			res, ok := s.Brokers.TryAutoReconnectDetailed(rctx, prof.ID, true)
			rcancel()
			if ok {
				s.markLiveSynced(prof.ID)
				s.Broadcast("brokers", s.Brokers.ListProfiles())
				curDef := strings.ToLower(strings.TrimSpace(s.Store.Snapshot().Preferences.DefaultBroker))
				if strings.EqualFold(prof.ID, curDef) && res.Account != nil {
					s.Broadcast("account", *res.Account)
					if res.Positions != nil {
						s.Broadcast("positions", res.Positions)
					} else {
						s.Broadcast("positions", []types.Position{})
					}
					go func(bid, rp string) {
						pctx, pcancel := context.WithTimeout(context.Background(), 8*time.Second)
						defer pcancel()
						s.Broadcast("tradingPlan", s.Daemon.BuildTradingPlan(pctx, bid, rp))
					}(prof.ID, s.Store.Snapshot().Preferences.RiskProfile)
				}
			} else {
				s.clearLiveSynced(prof.ID)
				s.Brokers.MarkDisconnected(prof.ID, res.Message)
				s.Broadcast("brokers", s.Brokers.ListProfiles())
				if res.NeedsElevation && strings.EqualFold(prof.ID, prefBid) {
					s.broadcastStartupPrivilegeOnce(res.ElevatedTarget, res.ElevationReason, "startup_reconnect")
				}
			}
		}
	}()
	// Periodic throttled live watchlist quote & real-broker portfolio push over WebSocket (every 3s while clients are connected)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[bg] recovered panic in quote loop: %v\n%s", rec, string(debug.Stack()))
			}
		}()
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		tickCount := 0
		// Symbols held in the last real direct broker push, so every holding on the
		// portfolio home page also gets live price, name and today's change.
		var lastRealSyms []string
		for range ticker.C {
			if s.wsClientCount() == 0 {
				continue
			}
			tickCount++
			snap := s.Store.Snapshot()
			seen := make(map[string]bool, len(snap.Watchlist))
			syms := make([]string, 0, len(snap.Watchlist)+4)
			addSym := func(sym string) {
				k := strings.ToLower(sym)
				if sym != "" && !seen[k] {
					seen[k] = true
					syms = append(syms, sym)
				}
			}
			for _, w := range snap.Watchlist {
				addSym(w.Symbol)
			}
			for _, pmap := range snap.LiveSyncPositions {
				for _, p := range pmap {
					addSym(p.Symbol)
				}
			}
			for _, plist := range snap.LastDirectPositions {
				for _, p := range plist {
					addSym(p.Symbol)
				}
			}
			if heldPaper, perr := s.Brokers.Paper.GetPositions(context.Background()); perr == nil {
				for _, p := range heldPaper {
					addSym(p.Symbol)
				}
			}
			for _, sym := range lastRealSyms {
				addSym(sym)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			quotes := s.Router.GetBatchQuotes(ctx, syms)
			cancel()
			priceMap := make(map[string]float64, len(quotes))
			for _, q := range quotes {
				if q.Price > 0 && q.Source != "offline_sim" {
					priceMap[q.Symbol] = q.Price
				}
			}
			paperAcct := s.Brokers.Paper.MarkToMarket(priceMap)
			paperPos, _ := s.Brokers.Paper.GetPositions(context.Background())

			activeBroker := snap.Preferences.DefaultBroker
			if activeBroker == "" {
				activeBroker = "paper"
			}
			activeAcct := paperAcct
			activePos := paperPos
			pushedRealDirect := false
			hasActivePos := activeBroker == "paper"

			// Smart exchange-hours sync for real brokers:
			//  - If the user opened QuantPulse BEFORE opening their stock client, passively detect (<1ms zero-IO check)
			//    when their client comes online, silently sync live balances ONCE (even during closed hours), then rest!
			//  - Once synced during closed hours: desktop GUI brokers do ZERO repetitive polling and ZERO focus changes.
			//  - During open market hours: poll GUI desktop brokers quietly at 30s cadence (100% silent background read)
			//    and direct HTTP/API brokers at 6s cadence!
			isDirectRealBroker := false
			if activeBroker != "paper" {
				if ad, aerr := s.Brokers.Get(activeBroker); aerr == nil {
					prof := ad.Profile()
					if broker.IsDirectExternalBroker(prof) {
						isDirectRealBroker = true
						isDesktopGUI := prof.Mode == "native_win32" || (prof.Mode == "bridge" && (activeBroker == "ths" || activeBroker == "tencent"))
						mktOpen := market.MarketSessionNow(market.PrimaryMarketForBroker(activeBroker)).IsOpen

						if !s.hasLiveSynced(activeBroker) && tickCount%2 == 0 {
							if s.Brokers.HasLiveLocalBrokerEndpointOrWindow(context.Background(), activeBroker) {
								rctx, rcancel := context.WithTimeout(broker.WithSilentWin32Read(context.Background()), 6*time.Second)
								res, ok := s.Brokers.TryAutoReconnectDetailed(rctx, activeBroker, false)
								rcancel()
								if ok {
									s.markLiveSynced(activeBroker)
									s.Broadcast("brokers", s.Brokers.ListProfiles())
									if res.Account != nil {
										activeAcct = *res.Account
										pushedRealDirect = true
										if res.Positions != nil {
											activePos = res.Positions
										} else {
											activePos = []types.Position{}
										}
										hasActivePos = true
										lastRealSyms = lastRealSyms[:0]
										for _, p := range activePos {
											lastRealSyms = append(lastRealSyms, p.Symbol)
										}
									}
								} else if res.NeedsElevation {
									s.broadcastStartupPrivilegeOnce(res.ElevatedTarget, res.ElevationReason, "startup_reconnect")
								}
							}
						} else if prof.Connected {
							shouldPollNow := false
							if isDesktopGUI {
								// Desktop GUI broker: ZERO repetitive polling once synced during closed hours; quiet 30s silent sync during open hours
								shouldPollNow = mktOpen && tickCount%10 == 0
							} else {
								// Pure network API broker (Binance/OKX/Bybit/Alpaca/MT5 file): 6s open, 60s closed
								shouldPollNow = (mktOpen && tickCount%2 == 0) || (!mktOpen && tickCount%20 == 0)
							}
							if shouldPollNow {
								bctx, bcancel := context.WithTimeout(broker.WithSilentWin32Read(context.Background()), 4*time.Second)
								if liveAcct, lerr := ad.GetAccount(bctx); lerr == nil {
									s.markLiveSynced(activeBroker)
									s.Brokers.MarkConnected(activeBroker, "")
									liveAcct = s.Brokers.EnrichLiveAccountMetrics(activeBroker, liveAcct)
									activeAcct = liveAcct
									pushedRealDirect = true
									var cachePos []types.Position
									if livePos, perr := ad.GetPositions(bctx); perr == nil {
										activePos = livePos
										cachePos = livePos
										hasActivePos = true
										lastRealSyms = lastRealSyms[:0]
										for _, p := range activePos {
											lastRealSyms = append(lastRealSyms, p.Symbol)
										}
									}
									s.Brokers.CacheLivePortfolio(activeBroker, &liveAcct, cachePos)
								} else {
									s.clearLiveSynced(activeBroker)
									s.Brokers.MarkDisconnected(activeBroker, lerr.Error())
									s.Broadcast("brokers", s.Brokers.ListProfiles())
									if mktOpen {
										s.triggerReconnectOnce(activeBroker)
									}
								}
								bcancel()
							}
						}
					}
				}
			}
			if !isDirectRealBroker {
				for bid := range snap.LiveSyncAccounts {
					if mtmAcct, mtmPos, ok := s.Brokers.MarkLiveSyncToMarket(bid, priceMap); ok {
						if bid == activeBroker {
							activeAcct = mtmAcct
							activePos = mtmPos
							hasActivePos = true
						}
					}
				}
			}
			s.Broadcast("quotes", quotes)
			if activeBroker == "paper" || pushedRealDirect || (!isDirectRealBroker && snap.LiveSyncAccounts[activeBroker].BrokerID != "") {
				s.Broadcast("account", activeAcct)
				if hasActivePos {
					s.Broadcast("positions", activePos)
				}
			}
		}
	}()
}

func (s *Server) triggerReconnectOnce(brokerID string) {
	s.reconnMu.Lock()
	if s.reconnecting[brokerID] {
		s.reconnMu.Unlock()
		return
	}
	s.reconnecting[brokerID] = true
	s.reconnMu.Unlock()
	go func(bid string) {
		defer func() {
			s.reconnMu.Lock()
			delete(s.reconnecting, bid)
			s.reconnMu.Unlock()
		}()
		rctx, rcancel := context.WithTimeout(context.Background(), 7*time.Second)
		defer rcancel()
		if s.Brokers.TryAutoReconnect(rctx, bid) {
			s.Broadcast("brokers", s.Brokers.ListProfiles())
		}
	}(brokerID)
}

func (s *Server) StopBackground() {
	s.rotateStopOnce.Do(func() {
		if s.rotateStopCh != nil {
			close(s.rotateStopCh)
		}
	})
	s.Daemon.Stop()
	s.Algo.Stop()
	s.Updater.Stop()
	s.Brokers.StopLoginWatch()
	s.Brokers.StopManagedBridges()
}

func (s *Server) wsClientCount() int {
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	return len(s.wsConns)
}

func (s *Server) Broadcast(topic string, payload any) {
	msg, err := json.Marshal(map[string]any{
		"topic": topic,
		"data":  payload,
		"ts":    time.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return
	}
	type wsEntry struct {
		conn *websocket.Conn
		mu   *sync.Mutex
	}
	s.wsMu.Lock()
	entries := make([]wsEntry, 0, len(s.wsConns))
	for c, m := range s.wsConns {
		entries = append(entries, wsEntry{conn: c, mu: m})
	}
	s.wsMu.Unlock()

	var failed []*websocket.Conn
	for _, e := range entries {
		e.mu.Lock()
		_ = e.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		werr := e.conn.WriteMessage(websocket.TextMessage, msg)
		e.mu.Unlock()
		if werr != nil {
			failed = append(failed, e.conn)
		}
	}
	if len(failed) > 0 {
		s.wsMu.Lock()
		for _, c := range failed {
			_ = c.Close()
			delete(s.wsConns, c)
		}
		s.wsMu.Unlock()
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health, Bootstrap & OS Privilege Elevation
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/bootstrap", s.handleBootstrap)
	mux.HandleFunc("/api/preferences", s.handlePreferences)
	mux.HandleFunc("/api/system/privilege", s.handleSystemPrivilege)
	mux.HandleFunc("/api/system/request-elevation", s.handleSystemRequestElevation)
	mux.HandleFunc("/api/ws", s.handleWS)

	// Market Data (Zero-VPN China Tencent/THS + Global Crypto/FX + Live Stock News)
	mux.HandleFunc("/api/market/quotes", s.handleBatchQuotes)
	mux.HandleFunc("/api/market/klines", s.handleKlines)
	mux.HandleFunc("/api/market/search", s.handleSearch)
	mux.HandleFunc("/api/market/news", s.handleMarketNews)
	mux.HandleFunc("/api/watchlist", s.handleWatchlist)
	mux.HandleFunc("/api/watchlist/import-ths", s.handleImportTHS)

	// Portfolio, Orders & Execution
	mux.HandleFunc("/api/portfolio", s.handlePortfolio)
	mux.HandleFunc("/api/portfolio/sync-holdings", s.handleSyncLiveHoldings)
	mux.HandleFunc("/api/portfolio/parse-holdings", s.handleParseHoldings)
	mux.HandleFunc("/api/orders", s.handleOrders)
	mux.HandleFunc("/api/orders/cancel", s.handleCancelOrder)
	mux.HandleFunc("/api/positions/close", s.handleClosePosition)
	mux.HandleFunc("/api/paper/reset", s.handlePaperReset)

	// Brokers & Bridges
	mux.HandleFunc("/api/brokers", s.handleBrokers)
	mux.HandleFunc("/api/brokers/configure", s.handleBrokerConfigure)
	mux.HandleFunc("/api/brokers/test", s.handleBrokerTest)
	mux.HandleFunc("/api/brokers/cn-catalog", s.handleBrokerCNCatalog)
	mux.HandleFunc("/api/brokers/scan", s.handleBrokerScan)
	mux.HandleFunc("/api/brokers/one-click-connect", s.handleBrokerOneClickConnect)
	mux.HandleFunc("/api/brokers/smart-connect", s.handleBrokerSmartConnect)
	mux.HandleFunc("/api/brokers/login-launch", s.handleBrokerLoginLaunch)
	mux.HandleFunc("/api/brokers/login-watch", s.handleBrokerLoginWatch)
	mux.HandleFunc("/api/brokers/login-watch/stop", s.handleBrokerLoginWatchStop)
	mux.HandleFunc("/api/brokers/public-ip", s.handleBrokerPublicIP)
	mux.HandleFunc("/api/brokers/test-webhook", s.handleTestWebhook)
	mux.HandleFunc("/api/bridges", s.handleBridges)

	// Strategies, Backtesting, Multi-Batch Optimizer, Leaderboard & Custom Scripts
	mux.HandleFunc("/api/strategies", s.handleStrategies)
	mux.HandleFunc("/api/backtest", s.handleBacktest)
	mux.HandleFunc("/api/backtest/multi-batch", s.handleMultiBatchBacktest)
	mux.HandleFunc("/api/backtest/matrix", s.handleMultiSymbolMatrix)
	mux.HandleFunc("/api/backtest/leaderboard", s.handleLeaderboard)
	mux.HandleFunc("/api/scripts", s.handleScripts)
	mux.HandleFunc("/api/scripts/validate", s.handleScriptValidate)
	mux.HandleFunc("/api/scripts/symbol-fusion", s.handleSymbolFusionScript)

	// Autonomous Hosted Bots, Beginner 1-Click Smart Autopilot, Smart Conditional/Grid/TWAP & External Signal Webhooks
	mux.HandleFunc("/api/bots", s.handleBots)
	mux.HandleFunc("/api/bots/action", s.handleBotAction)
	mux.HandleFunc("/api/bots/stop-all", s.handleBotsStopAll)
	mux.HandleFunc("/api/autopilot/smart-plan", s.handleSmartPlan)
	mux.HandleFunc("/api/autopilot/smart-pick", s.handleSmartPickCN)
	mux.HandleFunc("/api/autopilot/one-click", s.handleOneClickAutopilot)
	mux.HandleFunc("/api/autopilot/plan", s.handleAutopilotPlan)
	mux.HandleFunc("/api/autopilot/risk-profile", s.handleSetRiskProfile)
	mux.HandleFunc("/api/autopilot/rebalance-budgets", s.handleRebalanceBudgets)
	mux.HandleFunc("/api/autopilot/rotate-opportunities", s.handleRotateOpportunities)
	mux.HandleFunc("/api/diagnostics/trade-health", s.handleTradeHealth)
	mux.HandleFunc("/api/smart-orders", s.handleSmartOrders)
	mux.HandleFunc("/api/smart-orders/action", s.handleSmartOrderAction)
	mux.HandleFunc("/api/webhook/config", s.handleWebhookConfig)
	mux.HandleFunc("/api/webhook/signal", s.handleWebhookSignal)

	// Optional Universal AI Brain
	mux.HandleFunc("/api/ai/config", s.handleAIConfig)
	mux.HandleFunc("/api/ai/test", s.handleAITest)

	// Risk Guardian & Audit Trail
	mux.HandleFunc("/api/risk", s.handleRisk)
	mux.HandleFunc("/api/risk/kill-switch", s.handleKillSwitch)
	mux.HandleFunc("/api/audit", s.handleAudit)

	// Zero-Bloat In-Place Updater
	mux.HandleFunc("/api/updater/status", s.handleUpdaterStatus)
	mux.HandleFunc("/api/updater/check", s.handleUpdaterCheck)
	mux.HandleFunc("/api/updater/download", s.handleUpdaterDownload)
	mux.HandleFunc("/api/updater/cancel", s.handleUpdaterCancel)
	mux.HandleFunc("/api/updater/apply", s.handleUpdaterApply)
	mux.HandleFunc("/api/updater/cleanup", s.handleUpdaterCleanup)

	// Embedded SPA Static Frontend
	if s.staticFS != nil {
		fileServer := http.FileServer(http.FS(s.staticFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				http.NotFound(w, r)
				return
			}
			cleanPath := strings.TrimPrefix(r.URL.Path, "/")
			if cleanPath == "" {
				cleanPath = "index.html"
			}
			if _, err := fs.Stat(s.staticFS, cleanPath); err != nil {
				// SPA fallback to index.html
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				fileServer.ServeHTTP(w, r2)
				return
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	return withRecovery(withCORS(mux))
}

func withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[http] recovered panic on %s %s: %v\n%s", r.Method, r.URL.Path, rec, string(debug.Stack()))
				writeErr(w, http.StatusInternalServerError, fmt.Sprintf("服务处理请求时发生内部异常（已安全拦截，未退出程序）: %v", rec))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		w.Header().Add("Vary", "Origin")
		if !isAllowedLocalOrigin(r) {
			// Block cross-origin browser pages from reading or mutating local trading APIs (anti-CSRF)
			writeErr(w, http.StatusForbidden, "已拦截非本机来源的跨站请求")
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-QP-Token")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func decodeBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 4*1024*1024)).Decode(dst)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	priv := syspriv.CurrentStatus()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"app":       "QuantPulse",
		"version":   updater.Version,
		"commit":    updater.BuildCommit,
		"isAdmin":   priv.IsAdmin,
		"os":        priv.OS,
		"timestamp": time.Now().UTC().Unix(),
	})
}

func (s *Server) handleSystemPrivilege(w http.ResponseWriter, _ *http.Request) {
	priv := syspriv.CurrentStatus()
	s.scanMu.RLock()
	scan := s.scanCache
	s.scanMu.RUnlock()
	needsElev := false
	target := ""
	reason := ""
	if scan != nil && scan.NeedsElevation && !priv.IsAdmin {
		needsElev = true
		target = scan.ElevatedTarget
		reason = scan.ElevationReason
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"privilege":       priv,
		"needsElevation":  needsElev,
		"elevatedTarget":  target,
		"elevationReason": reason,
	})
}

func (s *Server) handleSystemRequestElevation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decodeBody(r, &req)
	res := syspriv.RequestElevation(req.Reason, s.relaunchArgs, s.onExitApp)
	if res.Elevating {
		s.Store.AppendAudit("INFO", "SYSTEM", "已获批 Windows 管理员权限，正在无缝重启切换至管理员模式", req.Reason)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBootstrap(w http.ResponseWriter, _ *http.Request) {
	snap := s.Store.Snapshot()
	positions, _ := s.Brokers.Paper.GetPositions(context.Background())
	bridgeList := make([]BridgeFile, 0, len(s.bridges))
	for _, bf := range s.bridges {
		bridgeList = append(bridgeList, bf)
	}
	sort.Slice(bridgeList, func(i, j int) bool { return bridgeList[i].ID < bridgeList[j].ID })
	s.scanMu.RLock()
	envScan := s.scanCache
	s.scanMu.RUnlock()
	livePortfolios := make(map[string]any, len(snap.LiveSyncAccounts)+len(snap.LastDirectAccounts))
	for bid, acct := range snap.LiveSyncAccounts {
		pmap := snap.LiveSyncPositions[bid]
		plist := make([]types.Position, 0, len(pmap))
		for _, p := range pmap {
			plist = append(plist, p)
		}
		sort.Slice(plist, func(i, j int) bool { return plist[i].Symbol < plist[j].Symbol })
		livePortfolios[bid] = map[string]any{
			"account":   acct,
			"positions": plist,
		}
	}
	for bid, acct := range snap.LastDirectAccounts {
		if bid == "" || bid == "paper" {
			continue
		}
		if _, exists := livePortfolios[bid]; exists {
			continue
		}
		isOnline := false
		offlineReason := ""
		if ad, aerr := s.Brokers.Get(bid); aerr == nil {
			p := ad.Profile()
			if p.Mode == "paper" && !strings.EqualFold(bid, "alpaca") {
				continue
			}
			isOnline = p.Connected
			if !isOnline {
				offlineReason = p.StatusMessage
			}
		}
		plist := append([]types.Position(nil), snap.LastDirectPositions[bid]...)
		if plist == nil {
			plist = []types.Position{}
		}
		sort.Slice(plist, func(i, j int) bool { return plist[i].Symbol < plist[j].Symbol })
		livePortfolios[bid] = map[string]any{
			"account":       acct,
			"positions":     plist,
			"cached":        !isOnline,
			"offlineReason": offlineReason,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences":        snap.Preferences,
		"watchlist":          snap.Watchlist,
		"account":            snap.PaperAccount,
		"positions":          positions,
		"liveSyncPortfolios": livePortfolios,
		"orders":             snap.Orders,
		"equityHistory":      snap.EquityHistory,
		"brokers":            s.Brokers.ListProfiles(),
		"cnBrokers":          broker.CNBrokerCatalog(),
		"bridges":            bridgeList,
		"envScan":            envScan,
		"loginWatch":         s.Brokers.LoginWatchState(),
		"privilege":          syspriv.CurrentStatus(),
		"strategies":         strategy.ListBuiltinMeta(),
		"marketPresets":      strategy.MarketFrequencyProfiles(),
		"scripts":            snap.CustomScripts,
		"bots":               s.Daemon.ListBots(),
		"smartOrders":        s.Algo.List(),
		"webhookToken":       snap.WebhookToken,
		"risk":               s.Guardian.Config(),
		"aiConfig":           s.Brain.Config(),
		"aiProviders":        ai.ProviderPresets(),
		"auditEvents":        snap.AuditEvents,
		"updater":            s.Updater.Status(),
		"marketSession":      market.MarketSessionNow(market.PrimaryMarketForBroker(snap.Preferences.DefaultBroker)),
	})
}

func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var pref store.UserPreferences
	if err := decodeBody(r, &pref); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.PersistedState) {
		if pref.Theme != "" {
			st.Preferences.Theme = pref.Theme
		}
		if pref.ColorScheme != "" {
			st.Preferences.ColorScheme = pref.ColorScheme
		}
		if pref.DefaultBroker != "" {
			st.Preferences.DefaultBroker = pref.DefaultBroker
			st.Preferences.ExplicitPaperSelected = strings.EqualFold(pref.DefaultBroker, "paper")
		}
		if pref.ActiveSymbol != "" {
			st.Preferences.ActiveSymbol = pref.ActiveSymbol
		}
		if pref.ActiveInterval != "" {
			st.Preferences.ActiveInterval = pref.ActiveInterval
		}
		if pref.UIMode != "" {
			st.Preferences.UIMode = pref.UIMode
		}
		if pref.RiskProfile != "" {
			st.Preferences.RiskProfile = pref.RiskProfile
		}
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preferences": s.Store.Snapshot().Preferences})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.wsMu.Lock()
	s.wsConns[conn] = &sync.Mutex{}
	s.wsMu.Unlock()

	defer func() {
		s.wsMu.Lock()
		delete(s.wsConns, conn)
		s.wsMu.Unlock()
		_ = conn.Close()
	}()
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (s *Server) handleBatchQuotes(w http.ResponseWriter, r *http.Request) {
	rawSyms := strings.TrimSpace(r.URL.Query().Get("symbols"))
	var syms []string
	if rawSyms != "" {
		for _, part := range strings.Split(rawSyms, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				syms = append(syms, p)
			}
		}
	} else {
		for _, item := range s.Store.Snapshot().Watchlist {
			syms = append(syms, item.Symbol)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	quotes := s.Router.GetBatchQuotes(ctx, syms)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "quotes": quotes})
}

func (s *Server) handleKlines(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	if sym == "" {
		sym = "sh600519"
	}
	interval := strings.TrimSpace(r.URL.Query().Get("interval"))
	if interval == "" {
		interval = "1d"
	}
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 220
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	bars, usedSrc, err := s.Router.GetKlines(ctx, sym, interval, limit, source)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	quote, _ := s.Router.GetQuote(ctx, sym, source)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"symbol":   sym,
		"interval": interval,
		"source":   usedSrc,
		"quote":    quote,
		"bars":     bars,
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	results := s.Router.Search(ctx, q)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}

func (s *Server) handleMarketNews(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	if sym == "" {
		sym = "sh600519"
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 40 {
		limit = 18
	}
	displayName := strings.TrimSpace(r.URL.Query().Get("name"))
	if displayName == "" {
		for _, item := range s.Store.Snapshot().Watchlist {
			if strings.EqualFold(item.Symbol, sym) {
				displayName = item.Name
				break
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	items, src, err := s.Router.GetNews(ctx, sym, displayName, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"symbol":      sym,
		"displayName": displayName,
		"source":      src,
		"items":       items,
	})
}

func (s *Server) handleWatchlist(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "watchlist": s.Store.Snapshot().Watchlist})
	case http.MethodPost:
		var item store.WatchlistItem
		if err := decodeBody(r, &item); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(item.Symbol) == "" {
			writeErr(w, http.StatusBadRequest, "symbol required")
			return
		}
		if item.Market == "" {
			item.Market = market.ClassifySymbol(item.Symbol)
		}
		if item.Name == "" {
			item.Name = item.Symbol
		}
		_ = s.Store.Update(func(st *store.PersistedState) {
			for _, wItem := range st.Watchlist {
				if strings.EqualFold(wItem.Symbol, item.Symbol) {
					return
				}
			}
			st.Watchlist = append([]store.WatchlistItem{item}, st.Watchlist...)
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "watchlist": s.Store.Snapshot().Watchlist})
	case http.MethodDelete:
		sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
		_ = s.Store.Update(func(st *store.PersistedState) {
			kept := make([]store.WatchlistItem, 0, len(st.Watchlist))
			for _, wItem := range st.Watchlist {
				if !strings.EqualFold(wItem.Symbol, sym) {
					kept = append(kept, wItem)
				}
			}
			st.Watchlist = kept
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "watchlist": s.Store.Snapshot().Watchlist})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "unsupported method")
	}
}

func (s *Server) handleImportTHS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var payload struct {
		Content string `json:"content"`
	}
	if err := decodeBody(r, &payload); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	codes := market.ParseTHSBlockFile(payload.Content)
	added := 0
	_ = s.Store.Update(func(st *store.PersistedState) {
		exists := make(map[string]bool)
		for _, wItem := range st.Watchlist {
			exists[strings.ToLower(wItem.Symbol)] = true
		}
		for _, c := range codes {
			if !exists[strings.ToLower(c)] {
				st.Watchlist = append(st.Watchlist, store.WatchlistItem{
					Symbol:      c,
					Name:        c,
					Market:      types.MarketCNStock,
					Source:      "ths",
					DirectChina: true,
				})
				exists[strings.ToLower(c)] = true
				added++
			}
		}
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": added, "codes": codes, "watchlist": s.Store.Snapshot().Watchlist})
}

func (s *Server) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	brokerID := strings.TrimSpace(r.URL.Query().Get("brokerId"))
	if brokerID == "" {
		brokerID = "paper"
	}
	ad, err := s.Brokers.Get(brokerID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	interactive := r.URL.Query().Get("interactive") == "1"
	baseCtx := r.Context()
	if interactive {
		broker.InvalidateNativeWin32Cache()
		if s.Daemon != nil {
			s.Daemon.ResetBrokerOrderBackoff(brokerID)
		}
	} else {
		baseCtx = broker.WithSilentWin32Read(baseCtx)
	}
	ctx, cancel := context.WithTimeout(baseCtx, 8*time.Second)
	defer cancel()

	// If this is a zero-client real-account sync ledger, refresh live market prices before returning!
	if ad.Profile().Mode == "live_sync" {
		if posList, perr := ad.GetPositions(ctx); perr == nil && len(posList) > 0 {
			syms := make([]string, 0, len(posList))
			for _, p := range posList {
				syms = append(syms, p.Symbol)
			}
			quotes := s.Router.GetBatchQuotes(ctx, syms)
			priceMap := make(map[string]float64, len(quotes))
			for _, q := range quotes {
				if q.Price > 0 {
					priceMap[q.Symbol] = q.Price
				}
			}
			_, _, _ = s.Brokers.MarkLiveSyncToMarket(brokerID, priceMap)
		}
	}

	snap := s.Store.Snapshot()
	filteredOrders := make([]types.Order, 0, len(snap.Orders))
	for _, o := range snap.Orders {
		oBid := strings.TrimSpace(o.BrokerID)
		if oBid == "" {
			oBid = "paper"
		}
		if strings.EqualFold(oBid, brokerID) {
			filteredOrders = append(filteredOrders, o)
		}
	}
	eqHist := []types.EquityPoint{}
	if strings.EqualFold(brokerID, "paper") {
		eqHist = snap.EquityHistory
	}

	var preFetchedPos []types.Position
	hasPreFetchedPos := false
	acct, err := ad.GetAccount(ctx)
	if err != nil && !strings.EqualFold(brokerID, "paper") && broker.IsDirectExternalBroker(ad.Profile()) {
		if _, isElev := broker.AsElevationRequired(err); !isElev {
			if interactive || s.Brokers.HasLiveLocalBrokerEndpointOrWindow(ctx, brokerID) {
				if res, ok := s.Brokers.TryAutoReconnectDetailed(ctx, brokerID, interactive); ok && res.Account != nil {
					acct = *res.Account
					preFetchedPos = res.Positions
					hasPreFetchedPos = true
					err = nil
					s.Broadcast("brokers", s.Brokers.ListProfiles())
				} else if res.NeedsElevation {
					err = &broker.ElevationRequiredError{Target: res.ElevatedTarget, Reason: res.ElevationReason}
				}
			}
		}
	}

	if err != nil {
		elevSrc := "portfolio_auto"
		if interactive {
			elevSrc = "portfolio_interactive"
		}
		elevErr, isElev := s.broadcastPrivilegeIfNeeded(err, elevSrc)

		// If a previously logged-in real direct broker is currently closed/offline (e.g., after closing & reopening QuantPulse),
		// serve the persisted real account & holdings (marked to latest quotes) or a real-broker waiting snapshot
		// instead of EVER dumping the user onto paper simulation (¥1,000,000)!
		bidKey := strings.ToLower(strings.TrimSpace(brokerID))
		if bidKey != "paper" {
			s.clearLiveSynced(bidKey)
			s.Brokers.MarkDisconnected(bidKey, err.Error())
			s.Broadcast("brokers", s.Brokers.ListProfiles())

			attachElev := func(m map[string]any) map[string]any {
				if isElev && elevErr != nil {
					m["needsElevation"] = true
					m["elevatedTarget"] = elevErr.Target
					m["elevationReason"] = elevErr.Reason
				}
				return m
			}
			if cachedAcct, ok := snap.LastDirectAccounts[bidKey]; ok && (cachedAcct.Equity > 0 || cachedAcct.Cash > 0) {
				cachedPos := append([]types.Position(nil), snap.LastDirectPositions[bidKey]...)
				if len(cachedPos) > 0 {
					syms := make([]string, 0, len(cachedPos))
					for _, p := range cachedPos {
						syms = append(syms, p.Symbol)
					}
					quotes := s.Router.GetBatchQuotes(ctx, syms)
					pxMap := make(map[string]float64, len(quotes))
					for _, q := range quotes {
						if q.Price > 0 && q.Source != "offline_sim" {
							pxMap[strings.ToLower(q.Symbol)] = q.Price
						}
					}
					if len(pxMap) > 0 {
						mv := 0.0
						unreal := 0.0
						for i := range cachedPos {
							if px, hasPx := pxMap[strings.ToLower(cachedPos[i].Symbol)]; hasPx {
								mult := types.FXContractSize(cachedPos[i].Market, cachedPos[i].Symbol, bidKey)
								cachedPos[i].CurrentPrice = px
								cachedPos[i].MarketValue = cachedPos[i].Quantity * mult * px
								if cachedPos[i].AvgCost > 0 {
									cachedPos[i].UnrealizedPnL = (px - cachedPos[i].AvgCost) * cachedPos[i].Quantity * mult
									cachedPos[i].UnrealizedPct = (px - cachedPos[i].AvgCost) / cachedPos[i].AvgCost * 100.0
								}
							}
							mv += cachedPos[i].MarketValue
							unreal += cachedPos[i].UnrealizedPnL
						}
						if cachedAcct.Cash > 0 && mv > 0 {
							cachedAcct.MarketValue = mv
							cachedAcct.UnrealizedPnL = unreal
							cachedAcct.Equity = cachedAcct.Cash + mv
						}
					}
				} else {
					cachedPos = []types.Position{}
				}
				writeJSON(w, http.StatusOK, attachElev(map[string]any{
					"ok":            true,
					"cached":        true,
					"offlineReason": err.Error(),
					"account":       cachedAcct,
					"positions":     cachedPos,
					"orders":        filteredOrders,
					"equityHistory": eqHist,
				}))
				return
			}

			prof := ad.Profile()
			if broker.IsConfiguredRealBroker(prof) {
				label := prof.Name
				if prof.Meta != nil && prof.Meta["brokerLabel"] != "" {
					label = prof.Meta["brokerLabel"]
				}
				currency := "CNY"
				if bidKey == "mt4" || bidKey == "mt5" || bidKey == "binance" || bidKey == "okx" || bidKey == "bybit" || bidKey == "alpaca" {
					currency = "USD"
				}
				waitingAcct := types.AccountSnapshot{
					BrokerID:   bidKey,
					BrokerName: label + " [等待券商客户端在线]",
					Mode:       prof.Mode,
					Currency:   currency,
					UpdatedAt:  time.Now().UTC().Unix(),
				}
				writeJSON(w, http.StatusOK, attachElev(map[string]any{
					"ok":            true,
					"cached":        true,
					"waitingClient": true,
					"offlineReason": err.Error(),
					"account":       waitingAcct,
					"positions":     []types.Position{},
					"orders":        filteredOrders,
					"equityHistory": eqHist,
				}))
				return
			}
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	var positions []types.Position
	if hasPreFetchedPos && preFetchedPos != nil {
		positions = preFetchedPos
	} else {
		positions, _ = ad.GetPositions(ctx)
	}
	if !strings.EqualFold(brokerID, "paper") {
		wasOffline := !ad.Profile().Connected
		s.markLiveSynced(brokerID)
		s.Brokers.MarkConnected(brokerID, "")
		acct = s.Brokers.EnrichLiveAccountMetrics(brokerID, acct)
		if ad.Profile().Mode != "live_sync" {
			s.Brokers.CacheLivePortfolio(brokerID, &acct, positions)
		}
		s.Brokers.PersistAdapterState(brokerID)
		if wasOffline {
			s.Broadcast("brokers", s.Brokers.ListProfiles())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"cached":        false,
		"account":       acct,
		"positions":     positions,
		"orders":        filteredOrders,
		"equityHistory": eqHist,
	})
}

func (s *Server) activateConnectedRealBroker(brokerID string, acct *types.AccountSnapshot, positions []types.Position) {
	bid := strings.ToLower(strings.TrimSpace(brokerID))
	if bid == "" || bid == "paper" {
		return
	}
	s.markLiveSynced(bid)
	s.Daemon.PausePaperBots()
	var updatedPrefs store.UserPreferences
	_ = s.Store.Update(func(st *store.PersistedState) {
		st.Preferences.DefaultBroker = bid
		st.Preferences.ExplicitPaperSelected = false
		updatedPrefs = st.Preferences
	})
	if ad, err := s.Brokers.Get(bid); err == nil && ad.Profile().Mode != "live_sync" {
		s.Brokers.CacheLivePortfolio(bid, acct, positions)
	}
	s.Brokers.PersistAdapterState(bid)
	s.Broadcast("preferences", updatedPrefs)
}

func (s *Server) handleSyncLiveHoldings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req broker.SyncLiveHoldingsRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	acct, positions, brokersList, err := s.Brokers.SyncLiveHoldings(ctx, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.activateConnectedRealBroker(acct.BrokerID, &acct, positions)
	s.Broadcast("account", acct)
	s.Broadcast("positions", positions)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"account":   acct,
		"positions": positions,
		"brokers":   brokersList,
		"watchlist": s.Store.Snapshot().Watchlist,
	})
}

func (s *Server) handleParseHoldings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	parsed := s.Brokers.ParseHoldingsText(ctx, req.Text)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"holdings":     parsed.Holdings,
		"detectedCash": parsed.DetectedCash,
		"hasCash":      parsed.HasCash,
		"skippedLines": parsed.SkippedLines,
		"message":      parsed.Message,
	})
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		WebhookURL  string `json:"webhookUrl"`
		BrokerLabel string `json:"brokerLabel"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := broker.SendTestWebhookAlert(r.Context(), req.WebhookURL, req.BrokerLabel); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "✅ 测试提醒已发到你的手机！请查看微信/钉钉/飞书是否收到。"})
}

func (s *Server) handleOrders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "orders": s.Store.Snapshot().Orders})
	case http.MethodPost:
		var req types.OrderRequest
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(broker.WithManualOrderRetry(r.Context()), 20*time.Second)
		defer cancel()
		ord, riskRes, err := s.Brokers.ExecuteGuardedOrder(ctx, req)
		if err != nil {
			payload := map[string]any{
				"ok":    false,
				"error": err.Error(),
				"order": ord,
				"risk":  riskRes,
			}
			if elevErr, isElev := s.broadcastPrivilegeIfNeeded(err, "order"); isElev {
				payload["needsElevation"] = true
				payload["elevatedTarget"] = elevErr.Target
				payload["elevationReason"] = elevErr.Reason
			}
			writeJSON(w, http.StatusUnprocessableEntity, payload)
			return
		}
		targetBid := strings.ToLower(strings.TrimSpace(req.BrokerID))
		if targetBid == "" {
			targetBid = "paper"
		}
		var acct types.AccountSnapshot
		var positions []types.Position
		hasAcct := false
		hasPos := false
		if targetAd, gerr := s.Brokers.Get(targetBid); gerr == nil {
			if ta, terr := targetAd.GetAccount(ctx); terr == nil {
				acct = ta
				hasAcct = true
			}
			if tp, perr := targetAd.GetPositions(ctx); perr == nil {
				positions = tp
				hasPos = true
			}
		}
		allOrders := s.Store.Snapshot().Orders
		if !req.DryRun {
			if targetBid != "paper" && hasAcct {
				if targetAd, gerr := s.Brokers.Get(targetBid); gerr == nil && targetAd.Profile().Mode != "live_sync" {
					s.Brokers.CacheLivePortfolio(targetBid, &acct, positions)
				}
			}
			if hasAcct {
				s.Broadcast("account", acct)
			}
			if hasPos {
				s.Broadcast("positions", positions)
			}
			s.Broadcast("orders", allOrders)
		}
		resp := map[string]any{
			"ok":     true,
			"order":  ord,
			"risk":   riskRes,
			"orders": allOrders,
		}
		if hasAcct {
			resp["account"] = acct
		}
		if hasPos {
			resp["positions"] = positions
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET/POST only")
	}
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		OrderID  string `json:"orderId"`
		BrokerID string `json:"brokerId"`
		Symbol   string `json:"symbol"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ord, err := s.Brokers.CancelOrder(ctx, req.BrokerID, req.Symbol, req.OrderID)
	if err != nil {
		payload := map[string]any{
			"ok":    false,
			"error": err.Error(),
		}
		if elevErr, isElev := s.broadcastPrivilegeIfNeeded(err, "cancel_order"); isElev {
			payload["needsElevation"] = true
			payload["elevatedTarget"] = elevErr.Target
			payload["elevationReason"] = elevErr.Reason
		}
		writeJSON(w, http.StatusUnprocessableEntity, payload)
		return
	}
	orders := s.Store.Snapshot().Orders
	s.Broadcast("orders", orders)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"order":  ord,
		"orders": orders,
	})
}

func (s *Server) handleClosePosition(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		BrokerID string  `json:"brokerId"`
		Symbol   string  `json:"symbol"`
		Ratio    float64 `json:"ratio"`    // 0 < ratio <= 1 (e.g. 0.5 = 卖一半, 1.0 = 全部平仓)
		Quantity float64 `json:"quantity"` // optional exact quantity (e.g. 平掉某一笔订单对应数量)
		PauseBot *bool   `json:"pauseBot"` // default true so bot doesn't immediately buy back after user manually closes
		Reason   string  `json:"reason"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if math.IsNaN(req.Ratio) || math.IsInf(req.Ratio, 0) || req.Ratio < 0 ||
		math.IsNaN(req.Quantity) || math.IsInf(req.Quantity, 0) || req.Quantity < 0 {
		writeErr(w, http.StatusBadRequest, "平仓比例或数量包含非法数值")
		return
	}
	sym := strings.TrimSpace(req.Symbol)
	if sym == "" {
		writeErr(w, http.StatusBadRequest, "请选择要平仓的股票代码")
		return
	}
	bid := strings.ToLower(strings.TrimSpace(req.BrokerID))
	if bid == "" {
		bid = "paper"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	ad, err := s.Brokers.Get(bid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	positions, err := ad.GetPositions(ctx)
	if err != nil {
		payload := map[string]any{
			"ok":    false,
			"error": fmt.Sprintf("读取当前持仓失败：%v", err),
		}
		if elevErr, isElev := s.broadcastPrivilegeIfNeeded(err, "close_position"); isElev {
			payload["needsElevation"] = true
			payload["elevatedTarget"] = elevErr.Target
			payload["elevationReason"] = elevErr.Reason
		}
		writeJSON(w, http.StatusBadRequest, payload)
		return
	}
	targetCanon := market.CanonicalSymbol(sym, market.ClassifySymbol(sym))
	var target *types.Position
	for i := range positions {
		if market.CanonicalSymbol(positions[i].Symbol, positions[i].Market) == targetCanon {
			p := positions[i]
			target = &p
			break
		}
	}
	if target == nil || math.Abs(target.Quantity) < 1e-8 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ok":    false,
			"error": "当前账户已无该股票持仓，无需平仓",
		})
		return
	}

	side := types.SideSell
	avail := target.Quantity
	if target.Quantity < 0 {
		side = types.SideBuy
		avail = -target.Quantity
	} else if target.Market == types.MarketCNStock && s.Guardian.Config().EnforceCN_TPlus1 {
		avail = target.AvailableQty
		if avail <= 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"ok":    false,
				"error": "A 股 T+1 规则：该股今日新买入（当前可卖 0 股），明日开盘即可卖出",
			})
			return
		}
	}

	fullCloseRequested := (req.Quantity <= 0 && (req.Ratio <= 0 || req.Ratio >= 0.999)) || (req.Quantity >= avail-1e-8)
	closeQty := avail
	if req.Quantity > 0 {
		closeQty = math.Min(req.Quantity, avail)
	} else if req.Ratio > 0 && req.Ratio < 0.999 {
		closeQty = avail * req.Ratio
	}
	switch target.Market {
	case types.MarketCNStock:
		if fullCloseRequested {
			// A-share rules permit selling odd lots (<100 shares or dividend remainder) in full in a single order
			closeQty = math.Floor(avail)
		} else if avail < 100 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("A 股零股规则：当前仅余 %.0f 股不足 100 股，需一次性全部卖出，不支持拆分部分卖出", avail),
			})
			return
		} else {
			closeQty = math.Floor(closeQty/100.0) * 100.0
			if closeQty < 100 {
				closeQty = 100
			}
		}
	case types.MarketHKStock:
		if closeQty >= 1 {
			closeQty = math.Floor(closeQty)
		}
		if closeQty < 1 && avail >= 1 {
			closeQty = 1
		}
	case types.MarketUSStock:
		if closeQty >= 1 {
			closeQty = math.Floor(closeQty)
		}
	case types.MarketForex:
		if fullCloseRequested {
			closeQty = math.Round(avail*10000) / 10000
		} else if strings.EqualFold(bid, "mt4") || strings.EqualFold(bid, "mt5") {
			closeQty = math.Floor(closeQty*100.0) / 100.0
			if closeQty < 0.01 && avail >= 0.01 {
				closeQty = 0.01
			}
		} else {
			closeQty = math.Round(closeQty*10000) / 10000
		}
	default:
		closeQty = math.Round(closeQty*10000) / 10000
	}
	if closeQty <= 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ok":    false,
			"error": "可平仓数量不足最小卖出单位，无法卖出",
		})
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		if req.Quantity > 0 {
			reason = "用户手动平掉该笔委托对应仓位"
		} else if req.Ratio > 0 && req.Ratio < 0.999 {
			reason = fmt.Sprintf("用户手动减仓 %.0f%%", req.Ratio*100)
		} else {
			reason = "用户手动一键卖出平仓"
		}
	}

	// Fetch fresh live quote so manual closes on real brokers never rely on stale cached CurrentPrice
	refPrice := target.CurrentPrice
	ordType := types.OrderMarket
	q, _ := s.Router.GetQuote(ctx, target.Symbol, "")
	if q.Price > 0 && q.Source != "offline_sim" {
		refPrice = q.Price
	}
	if target.Market == types.MarketCNStock && !strings.EqualFold(bid, "paper") && refPrice > 0 {
		low := strings.ToLower(market.CanonicalSymbol(target.Symbol, types.MarketCNStock))
		isETF := strings.HasPrefix(low, "sh51") || strings.HasPrefix(low, "sh56") || strings.HasPrefix(low, "sh58") ||
			strings.HasPrefix(low, "sh50") || strings.HasPrefix(low, "sz15") || strings.HasPrefix(low, "sz16") || strings.HasPrefix(low, "sz18")
		tickMult := 100.0
		if isETF {
			tickMult = 1000.0
		}
		limPx := refPrice * 0.996
		if side == types.SideBuy {
			limPx = refPrice * 1.004
		}
		if q.PrevClose > 0 && q.Source != "offline_sim" {
			limPct := risk.CNBoardLimitPct(low)
			limitUp := math.Floor(q.PrevClose*(1.0+limPct)*tickMult+1e-6) / tickMult
			limitDown := math.Ceil(q.PrevClose*(1.0-limPct)*tickMult-1e-6) / tickMult
			if limPx > limitUp {
				limPx = limitUp
			}
			if limPx < limitDown {
				limPx = limitDown
			}
		}
		limPx = math.Round(limPx*tickMult) / tickMult
		if limPx > 0 {
			ordType = types.OrderLimit
			refPrice = limPx
		}
	}

	ord, riskRes, oerr := s.Brokers.ExecuteGuardedOrder(broker.WithManualOrderRetry(ctx), types.OrderRequest{
		ClientOrderID: fmt.Sprintf("qp_close_%d", time.Now().UnixNano()),
		BrokerID:      bid,
		Symbol:        target.Symbol,
		Market:        target.Market,
		Side:          side,
		Type:          ordType,
		Quantity:      closeQty,
		Price:         refPrice,
		Reason:        reason,
		ReduceOnly:    true,
	})
	if oerr != nil {
		payload := map[string]any{
			"ok":    false,
			"error": oerr.Error(),
			"risk":  riskRes,
		}
		if elevErr, isElev := s.broadcastPrivilegeIfNeeded(oerr, "close_position"); isElev {
			payload["needsElevation"] = true
			payload["elevatedTarget"] = elevErr.Target
			payload["elevationReason"] = elevErr.Reason
		}
		writeJSON(w, http.StatusUnprocessableEntity, payload)
		return
	}

	// Default: pause any running quant bot on this symbol so it won't immediately buy back what the user just manually closed!
	pausedBots := 0
	if req.PauseBot == nil || *req.PauseBot {
		pausedBots = s.Daemon.PauseBotsForSymbol(bid, target.Symbol)
	}

	freshAcct, aerr := ad.GetAccount(ctx)
	freshPos, perr := ad.GetPositions(ctx)
	freshOrders := s.Store.Snapshot().Orders
	freshBots := s.Daemon.ListBots()
	if bid != "paper" && aerr == nil && ad.Profile().Mode != "live_sync" {
		s.Brokers.CacheLivePortfolio(bid, &freshAcct, freshPos)
	}
	if aerr == nil {
		s.Broadcast("account", freshAcct)
	}
	if perr == nil {
		s.Broadcast("positions", freshPos)
	}
	s.Broadcast("orders", freshOrders)
	s.Broadcast("bots", freshBots)

	resp := map[string]any{
		"ok":         true,
		"order":      ord,
		"risk":       riskRes,
		"orders":     freshOrders,
		"bots":       freshBots,
		"pausedBots": pausedBots,
	}
	if aerr == nil {
		resp["account"] = freshAcct
	}
	if perr == nil {
		resp["positions"] = freshPos
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePaperReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var payload struct {
		InitialEquity float64 `json:"initialEquity"`
	}
	_ = decodeBody(r, &payload)
	acct := s.Brokers.Paper.Reset(payload.InitialEquity)
	emptyPos := []types.Position{}
	s.Broadcast("account", acct)
	s.Broadcast("positions", emptyPos)
	s.Store.AppendAudit("INFO", "SYSTEM", fmt.Sprintf("重置高仿真模拟盘初始资金为 %.2f", acct.InitialEquity), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account": acct, "positions": emptyPos})
}

func (s *Server) handleBrokers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "brokers": s.Brokers.ListProfiles()})
}

func (s *Server) handleBrokerConfigure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		ID string `json:"id"`
		broker.BrokerUpdatePayload
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	prof, err := s.Brokers.Configure(req.ID, req.BrokerUpdatePayload)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "broker": prof, "brokers": s.Brokers.ListProfiles()})
}

func (s *Server) handleBrokerTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ad, err := s.Brokers.Get(req.ID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	lat, msg, err := ad.TestConnectivity(ctx)
	if err != nil {
		payload := map[string]any{
			"ok":        false,
			"latencyMs": lat,
			"message":   err.Error(),
			"broker":    ad.Profile(),
		}
		if elevErr, isElev := s.broadcastPrivilegeIfNeeded(err, "broker_test"); isElev {
			payload["needsElevation"] = true
			payload["elevatedTarget"] = elevErr.Target
			payload["elevationReason"] = elevErr.Reason
		}
		writeJSON(w, http.StatusOK, payload)
		return
	}
	if !strings.EqualFold(req.ID, "paper") {
		s.Brokers.PersistAdapterState(req.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"latencyMs": lat,
		"message":   msg,
		"broker":    ad.Profile(),
	})
}

func (s *Server) handleBrokerCNCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"brokers": broker.CNBrokerCatalog(),
	})
}

func (s *Server) handleBrokerScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BrokerHint string `json:"brokerHint"`
	}
	if r.Method == http.MethodPost {
		_ = decodeBody(r, &req)
	} else {
		req.BrokerHint = r.URL.Query().Get("brokerHint")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	scan := broker.ScanLocalTradingEnv(ctx, req.BrokerHint)
	s.scanMu.Lock()
	s.scanCache = &scan
	s.scanMu.Unlock()
	s.Broadcast("envScan", scan)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scan": scan})
}

func (s *Server) handleBrokerOneClickConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req broker.OneClickConnectRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	resp, err := s.Brokers.OneClickConnect(ctx, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if resp.NeedsElevation {
		s.Broadcast("privilegeRequired", map[string]any{
			"needsElevation": true,
			"target":         resp.ElevatedTarget,
			"reason":         resp.ElevationReason,
			"source":         "one_click_connect",
			"privilege":      syspriv.CurrentStatus(),
		})
	}
	if resp.Connected {
		if s.Daemon != nil {
			s.Daemon.ResetBrokerOrderBackoff(resp.Broker.ID)
		}
		if ad, aerr := s.Brokers.Get(resp.Broker.ID); aerr == nil && resp.Positions == nil {
			if pos, perr := ad.GetPositions(ctx); perr == nil {
				resp.Positions = pos
			}
		}
		s.activateConnectedRealBroker(resp.Broker.ID, resp.Account, resp.Positions)
		resp.Brokers = s.Brokers.ListProfiles()
		s.Broadcast("brokers", resp.Brokers)
		if resp.Positions != nil {
			s.Broadcast("positions", resp.Positions)
		}
		if resp.Account != nil {
			s.Broadcast("account", *resp.Account)
		}
		wantAuto := req.AutoStartAutopilot == nil || *req.AutoStartAutopilot
		if wantAuto && resp.Broker.ID != "" && resp.Broker.ID != "paper" {
			bots, autoMsg := s.AutoStartFullAutopilotForBroker(resp.Broker.ID, resp.BrokerLabel, resp.Account, resp.Positions)
			if len(bots) > 0 {
				resp.AutopilotStarted = true
				resp.AutopilotBots = bots
				resp.AutopilotMessage = autoMsg
				resp.Message = resp.Message + " " + autoMsg
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleBrokerSmartConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req broker.OneClickConnectRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wantAuto := req.AutoStartAutopilot == nil || *req.AutoStartAutopilot
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	resp, err := s.Brokers.SmartConnect(ctx, req, func(ws broker.LoginWatchStatus, brokers []types.BrokerProfile) {
		if ws.NeedsElevation {
			s.Broadcast("privilegeRequired", map[string]any{
				"needsElevation": true,
				"target":         ws.ElevatedTarget,
				"reason":         ws.ElevationReason,
				"source":         "login_watch",
				"privilege":      syspriv.CurrentStatus(),
			})
		}
		if ws.Phase == "connected" && ws.BrokerID != "" && ws.BrokerID != "paper" {
			s.activateConnectedRealBroker(ws.BrokerID, ws.Account, ws.Positions)
			brokers = s.Brokers.ListProfiles()
			if wantAuto {
				bots, autoMsg := s.AutoStartFullAutopilotForBroker(ws.BrokerID, ws.BrokerLabel, ws.Account, ws.Positions)
				if len(bots) > 0 {
					ws.AutopilotStarted = true
					ws.AutopilotBots = bots
					ws.AutopilotMessage = autoMsg
				}
			}
		}
		s.Broadcast("loginWatch", ws)
		s.Broadcast("brokers", brokers)
		if ws.Phase == "connected" {
			if ws.Account != nil {
				s.Broadcast("account", *ws.Account)
			}
			if ws.Positions != nil {
				s.Broadcast("positions", ws.Positions)
			}
		}
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if resp.NeedsElevation {
		s.Broadcast("privilegeRequired", map[string]any{
			"needsElevation": true,
			"target":         resp.ElevatedTarget,
			"reason":         resp.ElevationReason,
			"source":         "smart_connect",
			"privilege":      syspriv.CurrentStatus(),
		})
	}
	if resp.Connected {
		s.activateConnectedRealBroker(resp.Broker.ID, resp.Account, resp.Positions)
		resp.Brokers = s.Brokers.ListProfiles()
		s.Broadcast("brokers", resp.Brokers)
		if resp.Account != nil {
			s.Broadcast("account", *resp.Account)
		}
		if resp.Positions != nil {
			s.Broadcast("positions", resp.Positions)
		}
		if wantAuto && resp.Broker.ID != "" && resp.Broker.ID != "paper" {
			bots, autoMsg := s.AutoStartFullAutopilotForBroker(resp.Broker.ID, resp.BrokerLabel, resp.Account, resp.Positions)
			if len(bots) > 0 {
				resp.AutopilotStarted = true
				resp.AutopilotBots = bots
				resp.AutopilotMessage = autoMsg
				resp.Message = resp.Message + " " + autoMsg
				if resp.Watch != nil {
					resp.Watch.AutopilotStarted = true
					resp.Watch.AutopilotBots = bots
					resp.Watch.AutopilotMessage = autoMsg
				}
			}
		}
	}
	if resp.Watch != nil {
		s.Broadcast("loginWatch", *resp.Watch)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleBrokerLoginLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		BrokerID           string `json:"brokerId"`
		BrokerBrand        string `json:"brokerBrand"`
		AccountID          string `json:"accountId"`
		Endpoint           string `json:"endpoint"`
		AutoStartAutopilot *bool  `json:"autoStartAutopilot,omitempty"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wantAuto := req.AutoStartAutopilot == nil || *req.AutoStartAutopilot
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st := s.Brokers.LaunchBrokerLogin(ctx, req.BrokerID, req.BrokerBrand, req.AccountID, req.Endpoint, func(ws broker.LoginWatchStatus, brokers []types.BrokerProfile) {
		if ws.NeedsElevation {
			s.Broadcast("privilegeRequired", map[string]any{
				"needsElevation": true,
				"target":         ws.ElevatedTarget,
				"reason":         ws.ElevationReason,
				"source":         "login_launch",
				"privilege":      syspriv.CurrentStatus(),
			})
		}
		if ws.Phase == "connected" && ws.BrokerID != "" && ws.BrokerID != "paper" {
			s.activateConnectedRealBroker(ws.BrokerID, ws.Account, ws.Positions)
			brokers = s.Brokers.ListProfiles()
			if wantAuto {
				bots, autoMsg := s.AutoStartFullAutopilotForBroker(ws.BrokerID, ws.BrokerLabel, ws.Account, ws.Positions)
				if len(bots) > 0 {
					ws.AutopilotStarted = true
					ws.AutopilotBots = bots
					ws.AutopilotMessage = autoMsg
				}
			}
		}
		s.Broadcast("loginWatch", ws)
		s.Broadcast("brokers", brokers)
		if ws.Phase == "connected" {
			if ws.Account != nil {
				s.Broadcast("account", *ws.Account)
			}
			if ws.Positions != nil {
				s.Broadcast("positions", ws.Positions)
			}
		}
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"watch":   st,
		"brokers": s.Brokers.ListProfiles(),
	})
}

func (s *Server) handleBrokerLoginWatch(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"watch": s.Brokers.LoginWatchState(),
	})
}

func (s *Server) handleBrokerLoginWatchStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	st := s.Brokers.StopLoginWatch()
	s.Broadcast("loginWatch", st)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "watch": st})
}

func (s *Server) handleBrokerPublicIP(w http.ResponseWriter, r *http.Request) {
	proxyURL := strings.TrimSpace(r.URL.Query().Get("proxyUrl"))
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	ip, usedProxy, err := broker.DetectPublicExitIP(ctx, proxyURL)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        false,
			"ip":        "",
			"proxyUsed": usedProxy,
			"error":     err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"ip":        ip,
		"proxyUsed": usedProxy,
	})
}

func (s *Server) handleBridges(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id != "" {
		if b, ok := s.bridges[id]; ok {
			if r.URL.Query().Get("download") == "1" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", b.Filename))
				_, _ = w.Write([]byte(b.Content))
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bridge": b})
			return
		}
		writeErr(w, http.StatusNotFound, "bridge not found")
		return
	}
	out := make([]BridgeFile, 0, len(s.bridges))
	for _, b := range s.bridges {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bridges": out})
}

func (s *Server) handleStrategies(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"strategies": strategy.ListBuiltinMeta(),
		"scripts":    s.Store.Snapshot().CustomScripts,
	})
}

func (s *Server) handleBacktest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req strategy.BacktestRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Symbol == "" {
		req.Symbol = "sh600519"
	}
	if req.Market == "" {
		req.Market = market.ClassifySymbol(req.Symbol)
	}
	if req.Interval == "" {
		req.Interval = "1d"
	}
	if req.Limit <= 0 {
		req.Limit = 260
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	bars, src, err := s.Router.GetKlines(ctx, req.Symbol, req.Interval, req.Limit, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var eval strategy.Evaluator
	stratName := req.StrategyID
	if strings.TrimSpace(req.CustomCode) != "" {
		ev, err := strategy.BuildJSEvaluator(req.CustomCode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		eval = ev
		stratName = "自定义 JS 脚本策略"
	} else {
		ev, resolvedName, _, _, rerr := strategy.ResolveStrategyEvaluator(req.StrategyID, req.Symbol, s.lookupDisplayName(req.Symbol), req.Market, bars, s.Store.Snapshot().CustomScripts)
		if rerr != nil {
			writeErr(w, http.StatusBadRequest, rerr.Error())
			return
		}
		eval = ev
		stratName = resolvedName
	}

	res, err := strategy.RunBacktest(bars, req, eval, stratName, src)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res.Bars = bars
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	if sym == "" {
		sym = "sh600519"
	}
	interval := strings.TrimSpace(r.URL.Query().Get("interval"))
	if interval == "" {
		interval = "1d"
	}
	riskLvl, _ := strconv.Atoi(r.URL.Query().Get("riskLevel"))

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	bars, src, err := s.Router.GetKlines(ctx, sym, interval, 260, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	mkt := market.ClassifySymbol(sym)
	disp := s.lookupDisplayName(sym)
	fusionSpec := strategy.ResolveSymbolFusionSpec(sym, disp, mkt, bars)
	metas := strategy.ListBuiltinMeta()
	results := make([]strategy.BacktestResult, 0, len(metas))
	for _, m := range metas {
		evalFn := strategy.Evaluator(nil)
		sid := m.ID
		sName := m.Name
		if m.ID == "symbol_apex_fusion" {
			sid = fusionSpec.StrategyID
			sName = fusionSpec.StrategyName
			evalFn = func(b []types.Bar, rl int, cw float64) types.Signal {
				return strategy.EvalSymbolApexFusion(fusionSpec, b, rl, cw)
			}
		} else {
			b, ok := strategy.FindBuiltin(m.ID)
			if !ok {
				continue
			}
			evalFn = b.Eval
		}
		rl := 88
		if riskLvl > 0 {
			rl = riskLvl
		} else if m.DefaultRisk > 0 {
			rl = m.DefaultRisk
		}
		bt, berr := strategy.RunBacktest(bars, strategy.BacktestRequest{
			Symbol:         sym,
			Market:         mkt,
			Interval:       interval,
			StrategyID:     sid,
			RiskLevel:      rl,
			InitialCapital: 1000000,
			SlippageBps:    3.0,
		}, evalFn, sName, src)
		if berr == nil {
			// Omit full bar array on leaderboard payload to keep JSON lightweight & fast
			bt.Bars = nil
			results = append(results, bt)
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].SharpeRatio > results[j].SharpeRatio
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"symbol":      sym,
		"interval":    interval,
		"dataSource":  src,
		"leaderboard": results,
	})
}

func (s *Server) handleScripts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scripts": s.Store.Snapshot().CustomScripts})
	case http.MethodPost:
		var sc types.CustomScript
		if err := decodeBody(r, &sc); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(sc.Name) == "" {
			writeErr(w, http.StatusBadRequest, "策略名称不能为空")
			return
		}
		if sc.Language == "" {
			sc.Language = "js"
		}
		if sc.Language == "js" {
			if err := strategy.ValidateAndCompileJS(sc.Code); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		} else if sc.Language == "python" {
			if !strings.Contains(sc.Code, "def on_bar") {
				writeErr(w, http.StatusBadRequest, "Python 策略脚本必须定义 def on_bar(ctx): 入口函数")
				return
			}
		}
		if sc.ID == "" {
			sc.ID = fmt.Sprintf("scr_%d", time.Now().UnixNano())
		}
		sc.UserModified = true
		sc.UpdatedAt = types.NowUnix()
		_ = s.Store.Update(func(st *store.PersistedState) {
			replaced := false
			for i := range st.CustomScripts {
				if st.CustomScripts[i].ID == sc.ID {
					st.CustomScripts[i] = sc
					replaced = true
					break
				}
			}
			if !replaced {
				st.CustomScripts = append([]types.CustomScript{sc}, st.CustomScripts...)
			}
		})
		s.Daemon.InvalidateScriptCache(sc.ID)
		s.Store.AppendAudit("INFO", "BOT", fmt.Sprintf("已保存并热重载自定义策略脚本：%s (%s)", sc.Name, sc.ID), "")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "script": sc, "scripts": s.Store.Snapshot().CustomScripts})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id != "" {
			boundTarget := "custom:" + id
			for _, b := range s.Daemon.ListBots() {
				if b.StrategyID == boundTarget {
					writeErr(w, http.StatusConflict, fmt.Sprintf("该脚本当前正绑定于托管策略【%s】（%s），为保护实盘运行安全，请先切换或移除该托管策略后再删除脚本", b.Name, b.Symbol))
					return
				}
			}
		}
		_ = s.Store.Update(func(st *store.PersistedState) {
			kept := make([]types.CustomScript, 0, len(st.CustomScripts))
			for _, sc := range st.CustomScripts {
				if sc.ID != id {
					kept = append(kept, sc)
				}
			}
			st.CustomScripts = kept
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scripts": s.Store.Snapshot().CustomScripts})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "unsupported method")
	}
}

func (s *Server) handleScriptValidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var payload struct {
		Language string `json:"language"`
		Code     string `json:"code"`
	}
	if err := decodeBody(r, &payload); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if payload.Language == "python" {
		if !strings.Contains(payload.Code, "def on_bar") {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Python 策略必须定义 def on_bar(ctx):"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Python 策略入口校验通过"})
		return
	}
	if err := strategy.ValidateAndCompileJS(payload.Code); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "JS 策略沙箱编译校验通过（含 120ms 防死循环超时保护）"})
}

func (s *Server) handleSymbolFusionScript(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	save := false
	if r.Method == http.MethodPost {
		var req struct {
			Symbol string `json:"symbol"`
			Save   bool   `json:"save"`
		}
		_ = decodeBody(r, &req)
		if strings.TrimSpace(req.Symbol) != "" {
			sym = strings.TrimSpace(req.Symbol)
		}
		save = req.Save
	} else if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET/POST only")
		return
	}
	if sym == "" {
		sym = "sh600519"
	}
	mkt := market.ClassifySymbol(sym)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	bars, src, _ := s.Router.GetKlines(ctx, sym, "1d", 240, "")
	spec := strategy.ResolveSymbolFusionSpec(sym, s.lookupDisplayName(sym), mkt, bars)
	script := strategy.GenerateSymbolFusedJSScript(spec)
	if err := strategy.ValidateAndCompileJS(script.Code); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("专属融合脚本编译校验失败: %v", err))
		return
	}
	var allScripts []types.CustomScript
	if save {
		_ = s.Store.Update(func(st *store.PersistedState) {
			replaced := false
			for i := range st.CustomScripts {
				if st.CustomScripts[i].ID == script.ID {
					st.CustomScripts[i] = script
					replaced = true
					break
				}
			}
			if !replaced {
				st.CustomScripts = append([]types.CustomScript{script}, st.CustomScripts...)
			}
		})
		allScripts = s.Store.Snapshot().CustomScripts
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"dataSource": src,
		"spec":       spec,
		"script":     script,
		"scripts":    allScripts,
		"flagships":  strategy.ListFlagshipFusionSymbols(),
	})
}

func (s *Server) handleBots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bots": s.Daemon.ListBots()})
	case http.MethodPost:
		var req autopilot.CreateBotRequest
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		bot, err := s.Daemon.CreateBot(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot": bot, "bots": s.Daemon.ListBots()})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if err := s.Daemon.DeleteBot(id); err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bots": s.Daemon.ListBots()})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "unsupported method")
	}
}

func (s *Server) handleBotAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"` // start | pause | run_once
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	switch req.Action {
	case "start":
		bot, err := s.Daemon.SetBotStatus(req.ID, "running")
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot": bot, "bots": s.Daemon.ListBots()})
	case "pause":
		bot, err := s.Daemon.SetBotStatus(req.ID, "paused")
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot": bot, "bots": s.Daemon.ListBots()})
	case "run_once":
		ctx, cancel := context.WithTimeout(broker.WithManualOrderRetry(r.Context()), 20*time.Second)
		defer cancel()
		bot, err := s.Daemon.RunBotOnce(ctx, req.ID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot": bot, "bots": s.Daemon.ListBots()})
	default:
		writeErr(w, http.StatusBadRequest, "invalid action")
	}
}

func (s *Server) handleBotsStopAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		DeleteAll bool   `json:"deleteAll"`
		BrokerID  string `json:"brokerId"`
	}
	_ = decodeBody(r, &req)
	var bots []types.BotInstance
	if strings.TrimSpace(req.BrokerID) != "" {
		bots = s.Daemon.StopBotsForBroker(req.BrokerID, req.DeleteAll)
	} else {
		bots = s.Daemon.StopAllBots(req.DeleteAll)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"bots": bots,
	})
}

func (s *Server) handleAIConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"config":    s.Brain.Config(),
			"providers": ai.ProviderPresets(),
		})
	case http.MethodPost:
		var req struct {
			types.AIConfig
			APIKey string `json:"apiKey,omitempty"`
		}
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, err := s.Brain.UpdateConfig(req.AIConfig, req.APIKey)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.Store.Update(func(st *store.PersistedState) {
			st.AIConfig = updated
		})
		s.Store.AppendAudit("AI", "AI", fmt.Sprintf("更新 AI 交易大脑配置：%s / %s (模式:%s)", updated.Provider, updated.Model, updated.Mode), "")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": updated})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET/POST only")
	}
}

func (s *Server) handleAITest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Symbol string `json:"symbol"`
	}
	_ = decodeBody(r, &req)
	if req.Symbol == "" {
		req.Symbol = "sh600519"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	bars, _, _ := s.Router.GetKlines(ctx, req.Symbol, "1d", 80, "")
	q, _ := s.Router.GetQuote(ctx, req.Symbol, "")
	mkt := market.ClassifySymbol(req.Symbol)
	var qSig types.Signal
	if ev, _, _, _, rerr := strategy.ResolveStrategyEvaluator("symbol_apex_fusion", req.Symbol, s.lookupDisplayName(req.Symbol), mkt, bars, s.Store.Snapshot().CustomScripts); rerr == nil && ev != nil {
		qSig = ev(bars, 70, 0)
	}
	acct, _ := s.Brokers.Paper.GetAccount(ctx)

	dec, err := s.Brain.Evaluate(ctx, ai.DecisionInput{
		Symbol:      req.Symbol,
		Market:      mkt,
		Price:       q.Price,
		ChangePct:   q.ChangePct,
		QuantSignal: qSig,
		Equity:      acct.Equity,
		DrawdownPct: acct.DrawdownPct,
		RiskLevel:   70,
		RecentBars:  bars,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          err == nil,
		"decision":    dec,
		"quantSignal": qSig,
		"error":       errString(err),
	})
}

func clampFloat(v, minV, maxV float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func (s *Server) handleRisk(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "risk": s.Guardian.Config()})
	case http.MethodPost:
		var patch struct {
			MaxSingleOrderPct    *float64 `json:"maxSingleOrderPct"`
			MaxSymbolExposurePct *float64 `json:"maxSymbolExposurePct"`
			MaxDailyLossPct      *float64 `json:"maxDailyLossPct"`
			MaxDrawdownPct       *float64 `json:"maxDrawdownPct"`
			MaxOrdersPerMinute   *int     `json:"maxOrdersPerMinute"`
			MaxPriceDeviationPct *float64 `json:"maxPriceDeviationPct"`
			AllowShortSelling    *bool    `json:"allowShortSelling"`
			EnforceCN_TPlus1     *bool    `json:"enforceCnTPlus1"`
			RequirePaperFirst    *bool    `json:"requirePaperFirst"`
		}
		if err := decodeBody(r, &patch); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg := s.Guardian.Config()
		// Never allow POST /api/risk to clear or toggle KillSwitchActive (use /api/risk/kill-switch exclusively)
		if patch.MaxSingleOrderPct != nil {
			cfg.MaxSingleOrderPct = clampFloat(*patch.MaxSingleOrderPct, 1.0, 100.0)
		}
		if patch.MaxSymbolExposurePct != nil {
			cfg.MaxSymbolExposurePct = clampFloat(*patch.MaxSymbolExposurePct, 1.0, 100.0)
		}
		if patch.MaxDailyLossPct != nil {
			cfg.MaxDailyLossPct = clampFloat(*patch.MaxDailyLossPct, 0.2, 50.0)
		}
		if patch.MaxDrawdownPct != nil {
			cfg.MaxDrawdownPct = clampFloat(*patch.MaxDrawdownPct, 0.5, 60.0)
		}
		if patch.MaxOrdersPerMinute != nil {
			v := *patch.MaxOrdersPerMinute
			if v < 1 {
				v = 1
			} else if v > 300 {
				v = 300
			}
			cfg.MaxOrdersPerMinute = v
		}
		if patch.MaxPriceDeviationPct != nil {
			cfg.MaxPriceDeviationPct = clampFloat(*patch.MaxPriceDeviationPct, 0.2, 20.0)
		}
		if patch.AllowShortSelling != nil {
			cfg.AllowShortSelling = *patch.AllowShortSelling
		}
		if patch.EnforceCN_TPlus1 != nil {
			cfg.EnforceCN_TPlus1 = *patch.EnforceCN_TPlus1
		}
		if patch.RequirePaperFirst != nil {
			cfg.RequirePaperFirst = *patch.RequirePaperFirst
		}
		s.Guardian.UpdateConfig(cfg)
		_ = s.Store.Update(func(st *store.PersistedState) {
			st.RiskConfig = cfg
		})
		s.Store.AppendAudit("RISK", "RISK", "已更新硬风控守护参数", "")
		s.Broadcast("risk", s.Guardian.Config())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "risk": s.Guardian.Config()})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET/POST only")
	}
}

func (s *Server) handleKillSwitch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Active bool `json:"active"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Active {
		s.Daemon.EmergencyStopAll()
	} else {
		s.Guardian.SetKillSwitch(false)
		_ = s.Store.Update(func(st *store.PersistedState) {
			st.RiskConfig.KillSwitchActive = false
		})
		s.Store.AppendAudit("INFO", "RISK", "已解除紧急风控熔断 (Kill-Switch)", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"risk": s.Guardian.Config(),
		"bots": s.Daemon.ListBots(),
	})
}

func (s *Server) handleAudit(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": s.Store.Snapshot().AuditEvents})
}

func (s *Server) handleUpdaterStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.Updater.Status()})
}

func (s *Server) handleUpdaterCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ManifestURL string `json:"manifestUrl"`
	}
	_ = decodeBody(r, &req)
	st, err := s.Updater.CheckNow(req.ManifestURL)
	writeJSON(w, http.StatusOK, map[string]any{"ok": err == nil, "status": st, "error": errString(err)})
}

func (s *Server) handleUpdaterDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Key   string `json:"key"`
		Async bool   `json:"async"`
	}
	_ = decodeBody(r, &req)
	if req.Async {
		st := s.Updater.DownloadPackageAsync(req.Key)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
		return
	}
	st, err := s.Updater.DownloadPackage(req.Key)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *Server) handleUpdaterApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		DryRun bool `json:"dryRun"`
	}
	_ = decodeBody(r, &req)
	if !req.DryRun {
		_ = s.Store.CreatePreUpdateBackup()
		s.Store.AppendAudit("INFO", "UPDATER", "已自动完成更新前全量无损备份（账户、券商配置、运行中策略任务 100% 保留），即将平滑升级重启", "")
	}
	res, err := s.Updater.ApplyInPlace(req.DryRun)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.NeedsElevation {
		s.Broadcast("privilegeRequired", map[string]any{
			"needsElevation": true,
			"target":         "系统程序目录更新",
			"reason":         res.ElevationReason,
			"source":         "updater_apply",
			"privilege":      syspriv.CurrentStatus(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              res.OK,
		"result":          res,
		"needsElevation":  res.NeedsElevation,
		"elevationReason": res.ElevationReason,
		"error":           func() string { if !res.OK { return res.Message }; return "" }(),
	})
}

func (s *Server) handleUpdaterCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	st := s.Updater.CancelDownload()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *Server) handleUpdaterCleanup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	removed, freed := s.Updater.CleanupStaleArtifacts()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"removed":    removed,
		"freedBytes": freed,
		"status":     s.Updater.Status(),
	})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Server) lookupDisplayName(sym string) string {
	canon := market.CanonicalSymbol(sym, market.ClassifySymbol(sym))
	snap := s.Store.Snapshot()
	for _, w := range snap.Watchlist {
		if strings.EqualFold(w.Symbol, sym) || market.CanonicalSymbol(w.Symbol, w.Market) == canon {
			if strings.TrimSpace(w.Name) != "" {
				return w.Name
			}
		}
	}
	for _, entry := range cnSmartUniverse {
		if strings.EqualFold(entry.Symbol, sym) || market.CanonicalSymbol(entry.Symbol, types.MarketCNStock) == canon {
			return entry.Name
		}
	}
	for _, fs := range strategy.ListFlagshipFusionSymbols() {
		if strings.EqualFold(fs.Symbol, sym) || market.CanonicalSymbol(fs.Symbol, fs.Market) == canon {
			if strings.TrimSpace(fs.DisplayName) != "" {
				return fs.DisplayName
			}
		}
	}
	return sym
}

func (s *Server) fetchSymbolTimeframes(ctx context.Context, sym string, mkt types.MarketClass, limit int) (map[string][]types.Bar, map[string]string) {
	ivs := strategy.CandidateIntervalsForMarket(mkt)
	barsMap := make(map[string][]types.Bar, len(ivs))
	srcMap := make(map[string]string, len(ivs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, iv := range ivs {
		wg.Add(1)
		go func(interval string) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			bars, src, err := s.Router.GetKlines(cctx, sym, interval, limit, "")
			if err == nil && len(bars) >= 40 {
				mu.Lock()
				barsMap[interval] = bars
				srcMap[interval] = src
				mu.Unlock()
			}
		}(iv)
	}
	wg.Wait()
	return barsMap, srcMap
}

func (s *Server) handleMultiBatchBacktest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req strategy.BacktestRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Symbol) == "" {
		req.Symbol = "sh600519"
	}
	if req.Market == "" {
		req.Market = market.ClassifySymbol(req.Symbol)
	}
	if req.Interval == "" {
		req.Interval = strategy.ProfileForMarket(req.Market).OptimalInterval
	}
	if req.Limit <= 0 {
		req.Limit = 2400
	}
	if req.RiskLevel <= 0 {
		req.RiskLevel = 88
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	bars, src, err := s.Router.GetKlines(ctx, req.Symbol, req.Interval, req.Limit, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var eval strategy.Evaluator
	stratName := req.StrategyID
	var fusedGenes []string
	var symArchetype string
	if strings.TrimSpace(req.CustomCode) != "" {
		ev, err := strategy.BuildJSEvaluator(req.CustomCode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		eval = ev
		stratName = "自定义 JS 脚本策略"
		if req.StrategyID == "" {
			req.StrategyID = "custom:inline"
		}
	} else {
		ev, rName, genes, arch, rerr := strategy.ResolveStrategyEvaluator(req.StrategyID, req.Symbol, s.lookupDisplayName(req.Symbol), req.Market, bars, s.Store.Snapshot().CustomScripts)
		if rerr != nil {
			writeErr(w, http.StatusBadRequest, rerr.Error())
			return
		}
		eval = ev
		stratName = rName
		fusedGenes = genes
		symArchetype = arch
	}

	rep, err := strategy.RunMultiBatchBacktest(bars, req, eval, stratName, src)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rep.DisplayName = s.lookupDisplayName(req.Symbol)
	rep.FusedGenes = fusedGenes
	rep.SymbolArchetype = symArchetype
	scoreProfile := "aggressive"
	if req.RiskLevel <= 42 {
		scoreProfile = "conservative"
	} else if req.RiskLevel <= 70 {
		scoreProfile = "balanced"
	}
	rep.Score = strategy.ComputeReportScore(rep, scoreProfile)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}

func (s *Server) handleMultiSymbolMatrix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Symbols     []string `json:"symbols"`
		RiskProfile string   `json:"riskProfile"` // conservative | balanced | aggressive
		Limit       int      `json:"limit"`
	}
	_ = decodeBody(r, &req)
	if req.RiskProfile == "" {
		req.RiskProfile = "aggressive"
	}
	if req.Limit <= 0 {
		req.Limit = 2400
	}
	syms := req.Symbols
	if len(syms) == 0 {
		for _, wl := range s.Store.Snapshot().Watchlist {
			syms = append(syms, wl.Symbol)
		}
	}
	if len(syms) > 24 {
		syms = syms[:24]
	}

	scripts := s.Store.Snapshot().CustomScripts
	reports := make([]strategy.MultiBatchReport, len(syms))
	valid := make([]bool, len(syms))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for i, sym := range syms {
		wg.Add(1)
		go func(idx int, sCode string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mkt := market.ClassifySymbol(sCode)
			cctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
			defer cancel()
			barsMap, srcMap := s.fetchSymbolTimeframes(cctx, sCode, mkt, req.Limit)
			best, _, err := strategy.OptimizeForSymbol(barsMap, srcMap, sCode, s.lookupDisplayName(sCode), mkt, req.RiskProfile, scripts)
			if err == nil {
				reports[idx] = best
				valid[idx] = true
			}
		}(i, sym)
	}
	wg.Wait()

	out := make([]strategy.MultiBatchReport, 0, len(syms))
	for i, ok := range valid {
		if ok {
			out = append(out, reports[i])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"riskProfile": req.RiskProfile,
		"count":       len(out),
		"reports":     out,
	})
}

func recommendedRiskForProfile(profile string, cur types.RiskConfig) types.RiskConfig {
	cfg := cur
	cfg.EnforceCN_TPlus1 = true
	cfg.MaxPriceDeviationPct = 4.5
	cfg.MaxOrdersPerMinute = 30
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "conservative":
		cfg.MaxSingleOrderPct = 25.0
		cfg.MaxSymbolExposurePct = 45.0
		cfg.MaxDailyLossPct = 1.8
		cfg.MaxDrawdownPct = 5.0
	case "aggressive":
		cfg.MaxSingleOrderPct = 75.0
		cfg.MaxSymbolExposurePct = 88.0
		cfg.MaxDailyLossPct = 5.0
		cfg.MaxDrawdownPct = 14.0
	default:
		cfg.MaxSingleOrderPct = 45.0
		cfg.MaxSymbolExposurePct = 68.0
		cfg.MaxDailyLossPct = 3.2
		cfg.MaxDrawdownPct = 9.5
	}
	return cfg
}

func (s *Server) handleSmartPickCN(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	snap := s.Store.Snapshot()
	brokerID := strings.TrimSpace(r.URL.Query().Get("brokerId"))
	if brokerID == "" {
		brokerID = snap.Preferences.DefaultBroker
	}
	if brokerID == "" {
		brokerID = "paper"
	}
	riskProfile := strings.TrimSpace(r.URL.Query().Get("riskProfile"))
	if riskProfile == "" {
		riskProfile = snap.Preferences.RiskProfile
	}
	if riskProfile == "" {
		riskProfile = "balanced"
	}
	wantCount := 3
	if cStr := strings.TrimSpace(r.URL.Query().Get("count")); cStr != "" {
		if c, err := strconv.Atoi(cStr); err == nil && c >= 1 && c <= 6 {
			wantCount = c
		}
	}
	equity := 0.0
	if capStr := strings.TrimSpace(r.URL.Query().Get("capital")); capStr != "" {
		if v, err := strconv.ParseFloat(capStr, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 {
			equity = v
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var positions []types.Position
	if ad, gerr := s.Brokers.Get(brokerID); gerr == nil {
		if equity <= 0 {
			if a, aerr := ad.GetAccount(ctx); aerr == nil {
				if a.Equity > 0 {
					equity = a.Equity
				} else if a.Cash > 0 {
					equity = a.Cash
				}
			}
		}
		if ps, perr := ad.GetPositions(ctx); perr == nil {
			positions = ps
		}
	}
	if equity <= 0 {
		equity = 100000
	}

	picks := SmartPickCNTargets(ctx, s.Router, equity, riskProfile, positions, wantCount)
	profLabel, _, _, _, _ := autopilot.RiskProfileParams(riskProfile)
	stockCnt := 0
	for _, pk := range picks {
		if !pk.IsETF {
			stockCnt++
		}
	}
	summary := fmt.Sprintf("按【%s】风格与可用资金 ¥%.0f，从 57 只跨板块高流动性 A 股个股与 ETF 中实时精选 %d 只（含 %d 只活跃个股，优先实时买点、自动避开追高）",
		profLabel, equity, len(picks), stockCnt)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"brokerId":    brokerID,
		"riskProfile": riskProfile,
		"equity":      equity,
		"candidates":  picks,
		"summary":     summary,
	})
}

func (s *Server) handleSmartPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Symbol      string  `json:"symbol"`
		RiskProfile string  `json:"riskProfile"`
		Capital     float64 `json:"capital"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Symbol) == "" {
		req.Symbol = "sh510300"
	}
	if req.RiskProfile == "" {
		req.RiskProfile = "balanced"
	}
	if math.IsNaN(req.Capital) || math.IsInf(req.Capital, 0) || req.Capital <= 0 {
		req.Capital = 100000
	}

	mkt := market.ClassifySymbol(req.Symbol)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	barsMap, srcMap := s.fetchSymbolTimeframes(ctx, req.Symbol, mkt, 2400)
	best, alts, err := strategy.OptimizeForSymbol(barsMap, srcMap, req.Symbol, s.lookupDisplayName(req.Symbol), mkt, req.RiskProfile, s.Store.Snapshot().CustomScripts)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	affordNote := ""
	suggestedAlt := ""
	if mkt == types.MarketCNStock {
		if q, qerr := s.Router.GetQuote(ctx, req.Symbol, ""); qerr == nil && q.Price > 0 {
			minLot := q.Price * 105.0
			if req.Capital < minLot {
				suggestedAlt = "sh510300"
				affordNote = fmt.Sprintf("检测到 %s 当前 1 手（100股）约需 ¥%.0f，高于您的单票预算 ¥%.0f；一键自动炒股会自动替换为跨板块高流动性优选标的 沪深300ETF (sh510300) 或自动补充模拟资金。", req.Symbol, minLot, req.Capital)
			}
		}
	}

	recRisk := recommendedRiskForProfile(req.RiskProfile, s.Guardian.Config())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                        true,
		"best":                      best,
		"alternatives":              alts,
		"recommendedRisk":           recRisk,
		"affordabilityNote":         affordNote,
		"suggestedAffordableSymbol": suggestedAlt,
	})
}

func (s *Server) handleOneClickAutopilot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	// Safety: NEVER silently clear Kill-Switch or start bots while Emergency Stop is active!
	if s.Guardian.Config().KillSwitchActive {
		writeErr(w, http.StatusLocked, "当前处于「紧急全部停止」保护状态，请先点击右上角「恢复自动交易」解除熔断后再启动全自动炒股")
		return
	}
	var req struct {
		Symbols      []string `json:"symbols"`
		RiskProfile  string   `json:"riskProfile"`
		TotalCapital float64  `json:"totalCapital"`
		CapitalPct   float64  `json:"capitalPct"` // Optional % of live account equity (e.g. 85 / 65 / 45)
		BrokerID     string   `json:"brokerId"`
		UseAI        bool     `json:"useAi"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if math.IsNaN(req.TotalCapital) || math.IsInf(req.TotalCapital, 0) || req.TotalCapital < 0 ||
		math.IsNaN(req.CapitalPct) || math.IsInf(req.CapitalPct, 0) || req.CapitalPct < 0 {
		writeErr(w, http.StatusBadRequest, "投入资金或仓位比例包含非法数值")
		return
	}
	if strings.TrimSpace(req.RiskProfile) == "" {
		req.RiskProfile = s.Store.Snapshot().Preferences.RiskProfile
		if req.RiskProfile == "" {
			req.RiskProfile = "balanced"
		}
	}
	req.BrokerID = strings.ToLower(strings.TrimSpace(req.BrokerID))
	if req.BrokerID == "" {
		req.BrokerID = "paper"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()

	// 1. Determine dynamic budget from actual account equity BEFORE modifying any risk config or creating bots
	liveEquity := 0.0
	var livePositions []types.Position
	if ad, gerr := s.Brokers.Get(req.BrokerID); gerr == nil {
		if a, aerr := ad.GetAccount(ctx); aerr == nil {
			if a.Equity > 0 {
				liveEquity = a.Equity
			} else if a.Cash > 0 {
				liveEquity = a.Cash
			}
		}
		if ps, perr := ad.GetPositions(ctx); perr == nil {
			livePositions = ps
		}
	} else {
		writeErr(w, http.StatusBadRequest, gerr.Error())
		return
	}
	if req.TotalCapital <= 0 {
		pct := req.CapitalPct
		if pct <= 0 || pct > 98 {
			switch strings.ToLower(strings.TrimSpace(req.RiskProfile)) {
			case "conservative":
				pct = 45
			case "balanced":
				pct = 65
			default:
				pct = 85
			}
		}
		if liveEquity > 0 {
			req.TotalCapital = math.Round(liveEquity * (pct / 100.0))
		} else if req.BrokerID == "paper" {
			req.TotalCapital = 850000
		} else {
			writeErr(w, http.StatusUnprocessableEntity, "未能读取到实盘账户可用净值，为保护实盘资金已拒绝按默认金额下单；请先刷新实盘资金或手动输入拟投入预算后再试")
			return
		}
	}

	// 2. Auto-configure Guardian risk limits matched to user's chosen firepower profile
	// (never let a paper test overwrite global Guardian limits while real-broker bots are actively running!)
	updateGlobalRisk := !strings.EqualFold(req.BrokerID, "paper") || !s.hasRunningRealBrokerBots()
	recRisk := s.Guardian.Config()
	if updateGlobalRisk {
		recRisk = recommendedRiskForProfile(req.RiskProfile, recRisk)
		s.Guardian.UpdateConfig(recRisk)
	}
	if !strings.EqualFold(req.BrokerID, "paper") {
		s.Daemon.PausePaperBots()
	}
	_ = s.Store.Update(func(st *store.PersistedState) {
		if updateGlobalRisk {
			st.RiskConfig = recRisk
		}
		if updateGlobalRisk {
			st.Preferences.RiskProfile = strings.ToLower(strings.TrimSpace(req.RiskProfile))
		}
	})

	heldCanon := make(map[string]types.Position, len(livePositions))
	for _, p := range livePositions {
		if math.Abs(p.Quantity) > 1e-8 {
			pmkt := p.Market
			if pmkt == "" {
				pmkt = market.ClassifySymbol(p.Symbol)
			}
			heldCanon[market.CanonicalSymbol(p.Symbol, pmkt)] = p
		}
	}

	// 3. When symbols are omitted, dynamically smart-pick cross-sector A-share targets matched to full account equity!
	if len(req.Symbols) == 0 {
		pickEquity := liveEquity
		if pickEquity <= 0 {
			pickEquity = req.TotalCapital
		}
		picks := SmartPickCNTargets(ctx, s.Router, pickEquity, req.RiskProfile, livePositions, 3)
		for _, pk := range picks {
			req.Symbols = append(req.Symbols, pk.Symbol)
		}
		if len(req.Symbols) == 0 {
			req.Symbols = []string{"sh510300", "sz159915", "sh518880"}
		}
	}

	// If running on paper broker and requested capital exceeds current cash, auto-provision paper balance
	if req.BrokerID == "paper" {
		if acct, err := s.Brokers.Paper.GetAccount(ctx); err == nil && acct.Cash < req.TotalCapital && len(s.Store.Snapshot().PaperPositions) == 0 {
			s.Brokers.Paper.Reset(req.TotalCapital * 1.05)
		}
	}

	// Deduplicate requested symbols BEFORE dividing budget so capital allocation is exact
	uniqueSyms := make([]string, 0, len(req.Symbols))
	preSeen := make(map[string]bool, len(req.Symbols))
	for _, rawSym := range req.Symbols {
		sTrim := strings.TrimSpace(rawSym)
		if sTrim == "" {
			continue
		}
		ck := market.CanonicalSymbol(sTrim, market.ClassifySymbol(sTrim))
		if preSeen[ck] {
			continue
		}
		preSeen[ck] = true
		uniqueSyms = append(uniqueSyms, sTrim)
	}
	if len(uniqueSyms) == 0 {
		writeErr(w, http.StatusBadRequest, "请至少选择 1 只有效交易标的")
		return
	}

	perCap := req.TotalCapital / float64(len(uniqueSyms))
	scripts := s.Store.Snapshot().CustomScripts
	reports := make([]strategy.MultiBatchReport, 0, len(uniqueSyms))
	createdBots := make([]types.BotInstance, 0, len(uniqueSyms))
	notes := make([]string, 0)

	// Step A: Pre-evaluate live prices & optimal lot-aware budgets BEFORE substituting any symbol!
	// If equal split fell below 100 shares for a stock, dynamic water-filling often makes it 100% tradable
	// without throwing away the user's chosen stock!
	recRiskForAlloc := recommendedRiskForProfile(req.RiskProfile, s.Guardian.Config())
	type candEntry struct {
		sym        string
		mkt        types.MarketClass
		canon      string
		minLot     float64
		heldVal    float64
		isHeld     bool
	}
	cands := make([]candEntry, 0, len(uniqueSyms))
	preSlots := make([]autopilot.BudgetSlot, 0, len(uniqueSyms))
	for i, rawSym := range uniqueSyms {
		mkt := market.ClassifySymbol(rawSym)
		ck := market.CanonicalSymbol(rawSym, mkt)
		hp, isHeld := heldCanon[ck]
		hv := 0.0
		if isHeld {
			hv = hp.MarketValue
			if hv <= 0 && hp.AvgCost > 0 {
				hv = math.Abs(hp.Quantity) * hp.AvgCost
			}
		}
		px := 0.0
		if q, qerr := s.Router.GetQuote(ctx, rawSym, ""); qerr == nil && q.Price > 0 {
			px = q.Price
		}
		minLot, _ := autopilot.MinLotCostForSymbol(mkt, rawSym, req.BrokerID, px)
		cands = append(cands, candEntry{
			sym:     rawSym,
			mkt:     mkt,
			canon:   ck,
			minLot:  minLot,
			heldVal: hv,
			isHeld:  isHeld,
		})
		preSlots = append(preSlots, autopilot.BudgetSlot{
			Key:        ck,
			Symbol:     rawSym,
			Name:       s.lookupDisplayName(rawSym),
			Market:     mkt,
			MinLotCost: minLot,
			HeldValue:  hv,
			Priority:   i,
		})
	}
	preAlloc := autopilot.ComputeOptimalLotBudgets(req.TotalCapital, req.TotalCapital, recRiskForAlloc.MaxSymbolExposurePct, preSlots)

	// Step B: Only swap a flat CN stock to an ETF if EVEN optimal water-filling cannot fund 100 shares
	fallbackPool := []string{"sh510300", "sz159915", "sh512880", "sh518880"}
	resolvedSyms := make([]string, 0, len(cands))
	resolvedSeen := make(map[string]bool, len(cands))
	finalSlots := make([]autopilot.BudgetSlot, 0, len(cands))
	for i, c := range cands {
		sym := c.sym
		mkt := c.mkt
		minLot := c.minLot
		if mkt == types.MarketCNStock && !c.isHeld && minLot > 0 && preAlloc[c.canon] < minLot {
			fallback := ""
			for _, fb := range fallbackPool {
				fbKey := market.CanonicalSymbol(fb, types.MarketCNStock)
				if !resolvedSeen[fbKey] && !strings.EqualFold(c.canon, fbKey) {
					fallback = fb
					break
				}
			}
			if fallback == "" {
				fallback = "sh510300"
			}
			notes = append(notes, fmt.Sprintf("即使动态统筹总预算 ¥%.0f，%s 1手(约¥%.0f)仍超出单票可配额，已自动替换为高流动性优选 ETF %s", req.TotalCapital, sym, minLot, fallback))
			sym = fallback
			if q, qerr := s.Router.GetQuote(ctx, sym, ""); qerr == nil && q.Price > 0 {
				minLot, _ = autopilot.MinLotCostForSymbol(mkt, sym, req.BrokerID, q.Price)
			}
		}
		ck := market.CanonicalSymbol(sym, mkt)
		if resolvedSeen[ck] {
			continue
		}
		resolvedSeen[ck] = true
		resolvedSyms = append(resolvedSyms, sym)
		finalSlots = append(finalSlots, autopilot.BudgetSlot{
			Key:        ck,
			Symbol:     sym,
			Name:       s.lookupDisplayName(sym),
			Market:     mkt,
			MinLotCost: minLot,
			HeldValue:  c.heldVal,
			Priority:   i,
		})
	}
	finalAlloc := autopilot.ComputeOptimalLotBudgets(req.TotalCapital, req.TotalCapital, recRiskForAlloc.MaxSymbolExposurePct, finalSlots)

	seenSyms := make(map[string]bool, len(resolvedSyms))
	for _, sym := range resolvedSyms {
		mkt := market.ClassifySymbol(sym)
		symKey := market.CanonicalSymbol(sym, mkt)
		if seenSyms[symKey] {
			continue
		}
		seenSyms[symKey] = true

		barsMap, srcMap := s.fetchSymbolTimeframes(ctx, sym, mkt, 2400)
		best, _, err := strategy.OptimizeForSymbol(barsMap, srcMap, sym, s.lookupDisplayName(sym), mkt, req.RiskProfile, scripts)
		if err != nil {
			continue
		}
		preset := strategy.ProfileForMarket(mkt)
		reports = append(reports, best)

		// Honor aggressive firepower choice cleanly
		botRiskLevel := best.RiskLevel
		if strings.EqualFold(req.RiskProfile, "aggressive") && botRiskLevel < 92 {
			botRiskLevel = 92
		}

		allocCash := finalAlloc[symKey]
		if allocCash <= 0 {
			allocCash = perCap
		}

		// In-place CreateBot upsert updates strategy/interval/risk/allocation WITHOUT deleting TrailingStopPrice, StoppedDay, or LastOrderAt!
		bot, berr := s.Daemon.CreateBot(autopilot.CreateBotRequest{
			Name:            fmt.Sprintf("%s · %s", best.DisplayName, best.StrategyName),
			BrokerID:        req.BrokerID,
			Symbol:          sym,
			DisplayName:     best.DisplayName,
			Interval:        best.Interval,
			PollIntervalSec: preset.RecommendedPollSec,
			StrategyID:      best.StrategyID,
			RiskLevel:       botRiskLevel,
			AllocatedCash:   allocCash,
			UseAI:           req.UseAI,
			AutoStart:       true,
		})
		if berr == nil {
			createdBots = append(createdBots, bot)
		}
	}

	// Ensure every real held position on this broker remains protected by a live stop-loss guardianship bot,
	// while pausing rotated-out 0-position bots on this broker so total deployed capital never exceeds 100%!
	_, profRiskLvl, _, _, _ := autopilot.RiskProfileParams(req.RiskProfile)
	for heldKey, hp := range heldCanon {
		if seenSyms[heldKey] {
			continue
		}
		pmkt := hp.Market
		if pmkt == "" {
			pmkt = market.ClassifySymbol(hp.Symbol)
		}
		preset := strategy.ProfileForMarket(pmkt)
		disp := hp.DisplayName
		if disp == "" || disp == hp.Symbol {
			disp = s.lookupDisplayName(hp.Symbol)
		}
		holdAlloc := math.Max(100, hp.MarketValue)
		if holdAlloc <= 100 && hp.AvgCost > 0 {
			holdAlloc = math.Abs(hp.Quantity) * hp.AvgCost
		}
		gBot, gerr := s.Daemon.CreateBot(autopilot.CreateBotRequest{
			Name:            fmt.Sprintf("%s · 持仓风控护航", disp),
			BrokerID:        req.BrokerID,
			Symbol:          hp.Symbol,
			DisplayName:     disp,
			Interval:        preset.OptimalInterval,
			PollIntervalSec: preset.RecommendedPollSec,
			StrategyID:      "symbol_apex_fusion",
			RiskLevel:       profRiskLvl,
			AllocatedCash:   holdAlloc,
			UseAI:           req.UseAI,
			AutoStart:       true,
		})
		if gerr == nil {
			seenSyms[heldKey] = true
			createdBots = append(createdBots, gBot)
		}
	}
	for _, old := range s.Daemon.ListBots() {
		if !strings.EqualFold(old.BrokerID, req.BrokerID) || old.Status != "running" {
			continue
		}
		oldKey := market.CanonicalSymbol(old.Symbol, old.Market)
		if !seenSyms[oldKey] {
			_, _ = s.Daemon.SetBotStatus(old.ID, "paused")
		}
	}

	var acct types.AccountSnapshot
	var positions []types.Position
	hasAcct := false
	hasPos := false
	if targetAd, gerr := s.Brokers.Get(req.BrokerID); gerr == nil {
		if ta, terr := targetAd.GetAccount(ctx); terr == nil {
			acct = ta
			hasAcct = true
		}
		if tp, perr := targetAd.GetPositions(ctx); perr == nil {
			positions = tp
			hasPos = true
		}
	}
	summary := fmt.Sprintf("已启动 %d 个全自动量化策略（投入资金 ¥%.0f，日亏保护 -%.1f%% / 最大回撤保护 -%.1f%%），可在首页实时看运行和随时手动结束",
		len(createdBots), req.TotalCapital, recRisk.MaxDailyLossPct, recRisk.MaxDrawdownPct)
	if len(notes) > 0 {
		summary += "；" + strings.Join(notes, "；")
	}
	s.Store.AppendAudit("INFO", "BOT", summary, "")
	allBots := s.Daemon.ListBots()
	s.Broadcast("bots", allBots)

	resp := map[string]any{
		"ok":             true,
		"summaryMessage": summary,
		"notes":          notes,
		"reports":        reports,
		"createdBots":    createdBots,
		"bots":           allBots,
		"risk":           recRisk,
		"orders":         s.Store.Snapshot().Orders,
	}
	if hasAcct {
		resp["account"] = acct
	}
	if hasPos {
		resp["positions"] = positions
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAutopilotPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	snap := s.Store.Snapshot()
	brokerID := strings.TrimSpace(r.URL.Query().Get("brokerId"))
	if brokerID == "" {
		brokerID = snap.Preferences.DefaultBroker
	}
	if brokerID == "" {
		brokerID = "paper"
	}
	riskProfile := strings.TrimSpace(r.URL.Query().Get("riskProfile"))
	if riskProfile == "" {
		riskProfile = snap.Preferences.RiskProfile
	}
	if riskProfile == "" {
		riskProfile = "balanced"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	plan := s.Daemon.BuildTradingPlan(ctx, brokerID, riskProfile)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"plan": plan,
	})
}

func (s *Server) handleTradeHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		return
	}
	snap := s.Store.Snapshot()
	brokerID := strings.TrimSpace(r.URL.Query().Get("brokerId"))
	probeStr := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("probe")))
	activeProbe := probeStr == "1" || probeStr == "true" || r.Method == http.MethodPost
	if r.Method == http.MethodPost {
		var body struct {
			BrokerID string `json:"brokerId"`
			Probe    *bool  `json:"probe"`
		}
		_ = decodeBody(r, &body)
		if strings.TrimSpace(body.BrokerID) != "" {
			brokerID = strings.TrimSpace(body.BrokerID)
		}
		if body.Probe != nil {
			activeProbe = *body.Probe
		}
	}
	if brokerID == "" {
		brokerID = snap.Preferences.DefaultBroker
	}
	if brokerID == "" {
		brokerID = "paper"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	report := s.Daemon.BuildTradeHealthReport(ctx, brokerID, activeProbe)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"health": report,
	})
}

func (s *Server) handleSetRiskProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		RiskProfile string `json:"riskProfile"`
		BrokerID    string `json:"brokerId"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	prof := strings.ToLower(strings.TrimSpace(req.RiskProfile))
	switch prof {
	case "conservative", "balanced", "aggressive":
	default:
		writeErr(w, http.StatusBadRequest, "riskProfile 仅支持 conservative / balanced / aggressive")
		return
	}

	snap := s.Store.Snapshot()
	bid := strings.TrimSpace(req.BrokerID)
	if bid == "" {
		bid = snap.Preferences.DefaultBroker
	}
	if bid == "" {
		bid = "paper"
	}

	updateGlobalRisk := !strings.EqualFold(bid, "paper") || !s.hasRunningRealBrokerBots()
	recRisk := s.Guardian.Config()
	if updateGlobalRisk {
		recRisk = recommendedRiskForProfile(prof, recRisk)
		// Preserve existing kill-switch state if user manually paused all trading!
		recRisk.KillSwitchActive = s.Guardian.Config().KillSwitchActive
		s.Guardian.UpdateConfig(recRisk)
	}

	var updatedPrefs store.UserPreferences
	_ = s.Store.Update(func(st *store.PersistedState) {
		if updateGlobalRisk {
			st.Preferences.RiskProfile = prof
			st.RiskConfig = recRisk
		}
		updatedPrefs = st.Preferences
	})

	liveEquity := 0.0
	if ad, gerr := s.Brokers.Get(bid); gerr == nil {
		ectx, ecancel := context.WithTimeout(broker.WithSilentWin32Read(r.Context()), 3*time.Second)
		if a, aerr := ad.GetAccount(ectx); aerr == nil {
			if a.Equity > 0 {
				liveEquity = a.Equity
			} else if a.Cash > 0 {
				liveEquity = a.Cash
			}
		}
		ecancel()
	}
	if liveEquity <= 0 && !strings.EqualFold(bid, "paper") {
		lowBid := strings.ToLower(bid)
		if cached, ok := snap.LastDirectAccounts[lowBid]; ok {
			if cached.Equity > 0 {
				liveEquity = cached.Equity
			} else if cached.Cash > 0 {
				liveEquity = cached.Cash
			}
		} else if synced, ok := snap.LiveSyncAccounts[lowBid]; ok {
			if synced.Equity > 0 {
				liveEquity = synced.Equity
			} else if synced.Cash > 0 {
				liveEquity = synced.Cash
			}
		}
	}

	allBots := s.Daemon.ApplyRiskProfile(bid, prof, liveEquity)
	pctx, pcancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer pcancel()
	plan := s.Daemon.BuildTradingPlan(pctx, bid, prof)

	profLabel, _, deployPct, hardStopPct, beTrigger := autopilot.RiskProfileParams(prof)
	msg := fmt.Sprintf("已切换至【%s】：目标仓位 %.0f%%、单票硬止损 -%.1f%%、浮盈 +%.1f%% 自动上移保本锁，风控与托管策略已实时生效！",
		profLabel, deployPct*100, hardStopPct*100, beTrigger*100)
	s.Store.AppendAudit("INFO", "RISK", msg, fmt.Sprintf("broker=%s profile=%s", bid, prof))
	s.Broadcast("preferences", updatedPrefs)
	if updateGlobalRisk {
		s.Broadcast("risk", recRisk)
	}
	s.Broadcast("bots", allBots)
	s.Broadcast("tradingPlan", plan)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"message":     msg,
		"preferences": updatedPrefs,
		"risk":        recRisk,
		"bots":        allBots,
		"plan":        plan,
	})
}

func (s *Server) handleRebalanceBudgets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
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

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	res, allBots, err := s.Daemon.OptimizeBrokerBudgets(ctx, bid, prof)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	plan := s.Daemon.BuildTradingPlan(ctx, bid, prof)
	s.Broadcast("bots", allBots)
	s.Broadcast("tradingPlan", plan)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": res.Summary,
		"result":  res,
		"bots":    allBots,
		"plan":    plan,
	})
}

