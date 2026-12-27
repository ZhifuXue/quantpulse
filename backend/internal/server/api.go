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

	staticFS  fs.FS
	wsMu      sync.Mutex
	wsConns   map[*websocket.Conn]struct{}
	upgrader  websocket.Upgrader
	bridges   map[string]BridgeFile
	scanMu    sync.RWMutex
	scanCache *broker.LocalEnvScanResult
}

type BridgeFile struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	Platform    string `json:"platform"`
	Description string `json:"description"`
	Content     string `json:"content"`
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
		Store:    st,
		Vault:    v,
		Router:   router,
		Guardian: guardian,
		Brokers:  brokers,
		Brain:    brain,
		Updater:  upd,
		staticFS: staticFS,
		wsConns:  make(map[*websocket.Conn]struct{}),
		bridges:  bridges,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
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
			if strings.HasPrefix(sc.ID, "tpl_") {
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
	s.Updater.SetStatusCallback(func(st updater.UpdateStatus) {
		s.Broadcast("updater", st)
	})
	s.Updater.StartHourlyAutoCheck(30 * time.Minute)
	// Fast non-blocking background environment radar + automatic reconnect of previously linked real brokers on startup
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[bg] recovered panic in startup radar: %v\n%s", rec, string(debug.Stack()))
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		scan := broker.ScanLocalTradingEnv(ctx, "国投证券")
		cancel()
		s.scanMu.Lock()
		s.scanCache = &scan
		s.scanMu.Unlock()
		s.Broadcast("envScan", scan)

		// Silently re-attach any previously configured real direct broker after app restart
		for _, prof := range s.Brokers.ListProfiles() {
			if prof.ID == "paper" || prof.Mode == "paper" || prof.Mode == "live_sync" || prof.Mode == "" {
				continue
			}
			rctx, rcancel := context.WithTimeout(context.Background(), 6*time.Second)
			if s.Brokers.TryAutoReconnect(rctx, prof.ID) {
				s.Broadcast("brokers", s.Brokers.ListProfiles())
			}
			rcancel()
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
				if q.Price > 0 {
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

			// Sync live direct broker interfaces (miniQMT / Native Win32 / Alpaca / MT5 / Binance / OKX) every 6s
			isDirectRealBroker := false
			if activeBroker != "paper" {
				if ad, aerr := s.Brokers.Get(activeBroker); aerr == nil {
					prof := ad.Profile()
					if prof.Connected && (prof.Mode == "bridge" || prof.Mode == "native_win32" || prof.Mode == "live" || prof.Mode == "testnet" || prof.Mode == "futures" || prof.Mode == "futures_testnet") {
						isDirectRealBroker = true
						if tickCount%2 == 0 {
							bctx, bcancel := context.WithTimeout(context.Background(), 4*time.Second)
							if liveAcct, lerr := ad.GetAccount(bctx); lerr == nil {
								activeAcct = liveAcct
								if livePos, perr := ad.GetPositions(bctx); perr == nil {
									activePos = livePos
								} else {
									activePos = []types.Position{}
								}
								pushedRealDirect = true
								lastRealSyms = lastRealSyms[:0]
								for _, p := range activePos {
									lastRealSyms = append(lastRealSyms, p.Symbol)
								}
							} else {
								go func(bid string) {
									rctx, rcancel := context.WithTimeout(context.Background(), 7*time.Second)
									defer rcancel()
									if s.Brokers.TryAutoReconnect(rctx, bid) {
										s.Broadcast("brokers", s.Brokers.ListProfiles())
									}
								}(activeBroker)
							}
							bcancel()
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
						}
					}
				}
			}
			s.Broadcast("quotes", quotes)
			if activeBroker == "paper" || pushedRealDirect || (!isDirectRealBroker && snap.LiveSyncAccounts[activeBroker].BrokerID != "") {
				s.Broadcast("account", activeAcct)
				s.Broadcast("positions", activePos)
			}
		}
	}()
}

func (s *Server) StopBackground() {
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
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	for conn := range s.wsConns {
		_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			_ = conn.Close()
			delete(s.wsConns, conn)
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health & Bootstrap
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/bootstrap", s.handleBootstrap)
	mux.HandleFunc("/api/preferences", s.handlePreferences)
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
	mux.HandleFunc("/api/autopilot/one-click", s.handleOneClickAutopilot)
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
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-QP-Token")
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
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"app":       "QuantPulse",
		"version":   updater.Version,
		"commit":    updater.BuildCommit,
		"timestamp": time.Now().UTC().Unix(),
	})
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
	livePortfolios := make(map[string]any, len(snap.LiveSyncAccounts))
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
	s.wsConns[conn] = struct{}{}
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
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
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

	acct, err := ad.GetAccount(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	positions, _ := ad.GetPositions(ctx)
	snap := s.Store.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"account":       acct,
		"positions":     positions,
		"orders":        snap.Orders,
		"equityHistory": snap.EquityHistory,
	})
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
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		ord, riskRes, err := s.Brokers.ExecuteGuardedOrder(ctx, req)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"ok":    false,
				"error": err.Error(),
				"order": ord,
				"risk":  riskRes,
			})
			return
		}
		acct, aerr := s.Brokers.Paper.GetAccount(ctx)
		positions, _ := s.Brokers.Paper.GetPositions(ctx)
		if req.BrokerID != "" && req.BrokerID != "paper" {
			if targetAd, gerr := s.Brokers.Get(req.BrokerID); gerr == nil {
				if ta, terr := targetAd.GetAccount(ctx); terr == nil {
					acct = ta
					aerr = nil
				}
				if tp, perr := targetAd.GetPositions(ctx); perr == nil {
					positions = tp
				}
			}
		}
		if !req.DryRun {
			if aerr == nil {
				s.Broadcast("account", acct)
			}
			s.Broadcast("positions", positions)
			s.Broadcast("orders", s.Store.Snapshot().Orders)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"order":     ord,
			"risk":      riskRes,
			"account":   acct,
			"positions": positions,
			"orders":    s.Store.Snapshot().Orders,
		})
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
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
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
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("读取当前持仓失败：%v", err))
		return
	}
	var target *types.Position
	for i := range positions {
		if strings.EqualFold(positions[i].Symbol, sym) {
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
		if avail < 100 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("A 股 T+1 规则：该股今日新买入（当前可卖 %.0f 股），明日开盘即可卖出", avail),
			})
			return
		}
	}

	closeQty := avail
	if req.Quantity > 0 {
		closeQty = math.Min(req.Quantity, avail)
	} else if req.Ratio > 0 && req.Ratio < 0.999 {
		closeQty = avail * req.Ratio
	}
	switch target.Market {
	case types.MarketCNStock:
		closeQty = math.Floor(closeQty/100.0) * 100.0
		if closeQty < 100 && avail >= 100 {
			closeQty = 100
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
	default:
		closeQty = math.Round(closeQty*10000) / 10000
	}
	if closeQty <= 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ok":    false,
			"error": "可平仓数量不足 1 手，无法卖出",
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

	ord, riskRes, oerr := s.Brokers.ExecuteGuardedOrder(ctx, types.OrderRequest{
		ClientOrderID: fmt.Sprintf("qp_close_%d", time.Now().UnixNano()),
		BrokerID:      bid,
		Symbol:        target.Symbol,
		Market:        target.Market,
		Side:          side,
		Type:          types.OrderMarket,
		Quantity:      closeQty,
		Price:         target.CurrentPrice,
		Reason:        reason,
		ReduceOnly:    true,
	})
	if oerr != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ok":    false,
			"error": oerr.Error(),
			"risk":  riskRes,
		})
		return
	}

	// Default: pause any running quant bot on this symbol so it won't immediately buy back what the user just manually closed!
	pausedBots := 0
	if req.PauseBot == nil || *req.PauseBot {
		pausedBots = s.Daemon.PauseBotsForSymbol(bid, target.Symbol)
	}

	freshAcct, aerr := ad.GetAccount(ctx)
	freshPos, _ := ad.GetPositions(ctx)
	freshOrders := s.Store.Snapshot().Orders
	freshBots := s.Daemon.ListBots()
	if aerr == nil {
		s.Broadcast("account", freshAcct)
	}
	s.Broadcast("positions", freshPos)
	s.Broadcast("orders", freshOrders)
	s.Broadcast("bots", freshBots)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"order":      ord,
		"risk":       riskRes,
		"account":    freshAcct,
		"positions":  freshPos,
		"orders":     freshOrders,
		"bots":       freshBots,
		"pausedBots": pausedBots,
	})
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
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        false,
			"latencyMs": lat,
			"message":   err.Error(),
			"broker":    ad.Profile(),
		})
		return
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
	if resp.Connected {
		s.Broadcast("brokers", resp.Brokers)
		if ad, aerr := s.Brokers.Get(resp.Broker.ID); aerr == nil {
			if pos, perr := ad.GetPositions(ctx); perr == nil {
				resp.Positions = pos
				s.Broadcast("positions", pos)
			}
		}
		if resp.Account != nil {
			s.Broadcast("account", *resp.Account)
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
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	resp, err := s.Brokers.SmartConnect(ctx, req, func(ws broker.LoginWatchStatus, brokers []types.BrokerProfile) {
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
	if resp.Connected {
		s.Broadcast("brokers", resp.Brokers)
		if resp.Account != nil {
			s.Broadcast("account", *resp.Account)
		}
		if resp.Positions != nil {
			s.Broadcast("positions", resp.Positions)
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
		BrokerID    string `json:"brokerId"`
		BrokerBrand string `json:"brokerBrand"`
		AccountID   string `json:"accountId"`
		Endpoint    string `json:"endpoint"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st := s.Brokers.LaunchBrokerLogin(ctx, req.BrokerID, req.BrokerBrand, req.AccountID, req.Endpoint, func(ws broker.LoginWatchStatus, brokers []types.BrokerProfile) {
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
		}
		if sc.ID == "" {
			sc.ID = fmt.Sprintf("scr_%d", time.Now().UnixNano())
		}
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
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "script": sc, "scripts": s.Store.Snapshot().CustomScripts})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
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
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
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
		DeleteAll bool `json:"deleteAll"`
	}
	_ = decodeBody(r, &req)
	bots := s.Daemon.StopAllBots(req.DeleteAll)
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

func (s *Server) handleRisk(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "risk": s.Guardian.Config()})
	case http.MethodPost:
		var cfg types.RiskConfig
		if err := decodeBody(r, &cfg); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.Guardian.UpdateConfig(cfg)
		_ = s.Store.Update(func(st *store.PersistedState) {
			st.RiskConfig = cfg
		})
		s.Store.AppendAudit("RISK", "RISK", "已更新硬风控守护参数", "")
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
	res, err := s.Updater.ApplyInPlace(req.DryRun)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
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
	snap := s.Store.Snapshot()
	for _, w := range snap.Watchlist {
		if strings.EqualFold(w.Symbol, sym) {
			return w.Name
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
	cfg.KillSwitchActive = false
	cfg.EnforceCN_TPlus1 = true
	cfg.AllowShortSelling = true
	cfg.MaxPriceDeviationPct = 5.0
	cfg.MaxOrdersPerMinute = 30
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "conservative":
		cfg.MaxSingleOrderPct = 35.0
		cfg.MaxSymbolExposurePct = 50.0
		cfg.MaxDailyLossPct = 2.5
		cfg.MaxDrawdownPct = 7.0
	case "aggressive":
		cfg.MaxSingleOrderPct = 85.0
		cfg.MaxSymbolExposurePct = 95.0
		cfg.MaxDailyLossPct = 8.0
		cfg.MaxDrawdownPct = 22.0
	default:
		cfg.MaxSingleOrderPct = 55.0
		cfg.MaxSymbolExposurePct = 75.0
		cfg.MaxDailyLossPct = 4.5
		cfg.MaxDrawdownPct = 12.0
	}
	return cfg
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
		req.Symbol = "sh600519"
	}
	if req.RiskProfile == "" {
		req.RiskProfile = "aggressive"
	}
	if req.Capital <= 0 {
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
				affordNote = fmt.Sprintf("检测到 %s 当前 1 手（100股）约需 ¥%.0f，高于您的单票预算 ¥%.0f；一键自动炒股会自动切换为低门槛蓝筹标的 沪深300ETF (sh510300) 或自动补充模拟资金。", req.Symbol, minLot, req.Capital)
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
	if len(req.Symbols) == 0 {
		req.Symbols = []string{"sh600519", "sz300750", "sz002594"}
	}
	if req.RiskProfile == "" {
		req.RiskProfile = "aggressive"
	}
	if req.BrokerID == "" {
		req.BrokerID = "paper"
	}

	// 1. Auto-configure Guardian risk limits matched to user's chosen firepower profile
	recRisk := recommendedRiskForProfile(req.RiskProfile, s.Guardian.Config())
	s.Guardian.UpdateConfig(recRisk)
	_ = s.Store.Update(func(st *store.PersistedState) {
		st.RiskConfig = recRisk
	})

	// 2. Determine dynamic budget from actual account equity when capitalPct is provided or totalCapital is omitted
	liveEquity := 0.0
	if ad, gerr := s.Brokers.Get(req.BrokerID); gerr == nil {
		if a, aerr := ad.GetAccount(r.Context()); aerr == nil && a.Equity > 0 {
			liveEquity = a.Equity
		}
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
		} else {
			req.TotalCapital = 850000
		}
	}

	// If running on paper broker and requested capital exceeds current cash, auto-provision paper balance
	if req.BrokerID == "paper" {
		if acct, err := s.Brokers.Paper.GetAccount(r.Context()); err == nil && acct.Cash < req.TotalCapital && len(s.Store.Snapshot().PaperPositions) == 0 {
			s.Brokers.Paper.Reset(req.TotalCapital * 1.05)
		}
	}

	perCap := req.TotalCapital / float64(len(req.Symbols))
	scripts := s.Store.Snapshot().CustomScripts
	reports := make([]strategy.MultiBatchReport, 0, len(req.Symbols))
	createdBots := make([]types.BotInstance, 0, len(req.Symbols))
	notes := make([]string, 0)

	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()

	seenSyms := make(map[string]bool, len(req.Symbols))
	for _, rawSym := range req.Symbols {
		sym := strings.TrimSpace(rawSym)
		if sym == "" {
			continue
		}
		mkt := market.ClassifySymbol(sym)
		// Auto-guard A-share 100-lot affordability
		if mkt == types.MarketCNStock {
			if q, qerr := s.Router.GetQuote(ctx, sym, ""); qerr == nil && q.Price > 0 && perCap < q.Price*105.0 {
				fallback := "sh510300"
				if sym == "sh510300" {
					fallback = "sz000001"
				}
				notes = append(notes, fmt.Sprintf("单票资金 ¥%.0f 不足买入 %s 1手(约¥%.0f)，已自动替换为低门槛蓝筹标的 %s", perCap, sym, q.Price*105.0, fallback))
				sym = fallback
			}
		}
		symKey := strings.ToLower(sym)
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

		// Replace any existing bot on the same (brokerId, symbol) so repeated launches never spawn competing duplicates
		for _, existing := range s.Daemon.ListBots() {
			if strings.EqualFold(existing.BrokerID, req.BrokerID) && strings.EqualFold(existing.Symbol, sym) {
				_ = s.Daemon.DeleteBot(existing.ID)
			}
		}

		bot, berr := s.Daemon.CreateBot(autopilot.CreateBotRequest{
			Name:            fmt.Sprintf("%s · %s", best.DisplayName, best.StrategyName),
			BrokerID:        req.BrokerID,
			Symbol:          sym,
			DisplayName:     best.DisplayName,
			Interval:        best.Interval,
			PollIntervalSec: preset.RecommendedPollSec,
			StrategyID:      best.StrategyID,
			RiskLevel:       botRiskLevel,
			AllocatedCash:   perCap,
			UseAI:           req.UseAI,
			AutoStart:       true,
		})
		if berr == nil {
			createdBots = append(createdBots, bot)
		}
	}

	acct, _ := s.Brokers.Paper.GetAccount(r.Context())
	positions, _ := s.Brokers.Paper.GetPositions(r.Context())
	if req.BrokerID != "" && req.BrokerID != "paper" {
		if targetAd, gerr := s.Brokers.Get(req.BrokerID); gerr == nil {
			if ta, terr := targetAd.GetAccount(r.Context()); terr == nil {
				acct = ta
			}
			if tp, perr := targetAd.GetPositions(r.Context()); perr == nil {
				positions = tp
			}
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

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"summaryMessage": summary,
		"notes":          notes,
		"reports":        reports,
		"createdBots":    createdBots,
		"bots":           allBots,
		"risk":           recRisk,
		"account":        acct,
		"positions":      positions,
		"orders":         s.Store.Snapshot().Orders,
	})
}
