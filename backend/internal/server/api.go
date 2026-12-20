package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"quantpulse/internal/ai"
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
	Updater  *updater.Manager

	staticFS fs.FS
	wsMu     sync.Mutex
	wsConns  map[*websocket.Conn]struct{}
	upgrader websocket.Upgrader
	bridges  map[string]BridgeFile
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
	// Ensure starter script templates exist on first launch
	if len(snap.CustomScripts) == 0 {
		_ = st.Update(func(ps *store.PersistedState) {
			ps.CustomScripts = strategy.DefaultScriptTemplates()
		})
	}
	return s, nil
}

func (s *Server) StartBackground() {
	s.Daemon.Start()
	s.Updater.StartHourlyAutoCheck(time.Hour)
	// Periodic throttled live watchlist quote push over WebSocket (every 3s while clients are connected)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if s.wsClientCount() == 0 {
				continue
			}
			snap := s.Store.Snapshot()
			syms := make([]string, 0, len(snap.Watchlist))
			for _, w := range snap.Watchlist {
				syms = append(syms, w.Symbol)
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
			acct := s.Brokers.Paper.MarkToMarket(priceMap)
			s.Broadcast("quotes", quotes)
			s.Broadcast("account", acct)
		}
	}()
}

func (s *Server) StopBackground() {
	s.Daemon.Stop()
	s.Updater.Stop()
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

	// Market Data (Zero-VPN China Tencent/THS + Global Crypto/FX)
	mux.HandleFunc("/api/market/quotes", s.handleBatchQuotes)
	mux.HandleFunc("/api/market/klines", s.handleKlines)
	mux.HandleFunc("/api/market/search", s.handleSearch)
	mux.HandleFunc("/api/watchlist", s.handleWatchlist)
	mux.HandleFunc("/api/watchlist/import-ths", s.handleImportTHS)

	// Portfolio, Orders & Execution
	mux.HandleFunc("/api/portfolio", s.handlePortfolio)
	mux.HandleFunc("/api/orders", s.handleOrders)
	mux.HandleFunc("/api/paper/reset", s.handlePaperReset)

	// Brokers & Bridges
	mux.HandleFunc("/api/brokers", s.handleBrokers)
	mux.HandleFunc("/api/brokers/configure", s.handleBrokerConfigure)
	mux.HandleFunc("/api/brokers/test", s.handleBrokerTest)
	mux.HandleFunc("/api/bridges", s.handleBridges)

	// Strategies, Backtesting, Leaderboard & Custom Scripts
	mux.HandleFunc("/api/strategies", s.handleStrategies)
	mux.HandleFunc("/api/backtest", s.handleBacktest)
	mux.HandleFunc("/api/backtest/leaderboard", s.handleLeaderboard)
	mux.HandleFunc("/api/scripts", s.handleScripts)
	mux.HandleFunc("/api/scripts/validate", s.handleScriptValidate)

	// Autonomous Hosted Bots
	mux.HandleFunc("/api/bots", s.handleBots)
	mux.HandleFunc("/api/bots/action", s.handleBotAction)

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

	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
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
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences":   snap.Preferences,
		"watchlist":     snap.Watchlist,
		"account":       snap.PaperAccount,
		"positions":     positions,
		"orders":        snap.Orders,
		"equityHistory": snap.EquityHistory,
		"brokers":       s.Brokers.ListProfiles(),
		"strategies":    strategy.ListBuiltinMeta(),
		"marketPresets": strategy.MarketFrequencyProfiles(),
		"scripts":       snap.CustomScripts,
		"bots":          s.Daemon.ListBots(),
		"risk":          s.Guardian.Config(),
		"aiConfig":      s.Brain.Config(),
		"aiProviders":   ai.ProviderPresets(),
		"auditEvents":   snap.AuditEvents,
		"updater":       s.Updater.Status(),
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
		acct, _ := s.Brokers.Paper.GetAccount(ctx)
		positions, _ := s.Brokers.Paper.GetPositions(ctx)
		s.Broadcast("account", acct)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"order":     ord,
			"risk":      riskRes,
			"account":   acct,
			"positions": positions,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET/POST only")
	}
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
	s.Store.AppendAudit("INFO", "SYSTEM", fmt.Sprintf("重置高仿真模拟盘初始资金为 %.2f", acct.InitialEquity), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account": acct})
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
	} else if strings.HasPrefix(req.StrategyID, "custom:") {
		sid := strings.TrimPrefix(req.StrategyID, "custom:")
		found := false
		for _, sc := range s.Store.Snapshot().CustomScripts {
			if sc.ID == sid {
				ev, err := strategy.BuildJSEvaluator(sc.Code)
				if err != nil {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				eval = ev
				stratName = sc.Name
				found = true
				break
			}
		}
		if !found {
			writeErr(w, http.StatusNotFound, "自定义脚本不存在")
			return
		}
	} else {
		builtin, ok := strategy.FindBuiltin(req.StrategyID)
		if !ok {
			writeErr(w, http.StatusBadRequest, "未知策略: "+req.StrategyID)
			return
		}
		eval = builtin.Eval
		stratName = builtin.Meta.Name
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
	metas := strategy.ListBuiltinMeta()
	results := make([]strategy.BacktestResult, 0, len(metas))
	for _, m := range metas {
		b, ok := strategy.FindBuiltin(m.ID)
		if !ok {
			continue
		}
		rl := m.DefaultRisk
		if riskLvl > 0 {
			rl = riskLvl
		}
		bt, berr := strategy.RunBacktest(bars, strategy.BacktestRequest{
			Symbol:         sym,
			Market:         mkt,
			Interval:       interval,
			StrategyID:     m.ID,
			RiskLevel:      rl,
			InitialCapital: 1000000,
			SlippageBps:    3.0,
		}, b.Eval, m.Name, src)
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
	builtin, ok := strategy.FindBuiltin("evo_bandit_alpha_predator")
	if !ok {
		metas := strategy.ListBuiltinMeta()
		if len(metas) > 0 {
			builtin, _ = strategy.FindBuiltin(metas[0].ID)
		}
	}
	var qSig types.Signal
	if builtin != nil {
		qSig = builtin.Eval(bars, 70, 0)
	}
	acct, _ := s.Brokers.Paper.GetAccount(ctx)

	dec, err := s.Brain.Evaluate(ctx, ai.DecisionInput{
		Symbol:      req.Symbol,
		Market:      market.ClassifySymbol(req.Symbol),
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
		Key string `json:"key"`
	}
	_ = decodeBody(r, &req)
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
