package server

import (
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"strings"

	"quantpulse/internal/market"
	"quantpulse/internal/types"
)

// handleSmartOrders handles GET (list), POST (create), DELETE (?id=...) for Smart Conditional / Grid / TWAP orders.
func (s *Server) handleSmartOrders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"smartOrders": s.Algo.List(),
		})
	case http.MethodPost:
		var req types.SmartOrder
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		created, err := s.Algo.Create(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"smartOrder":  created,
			"smartOrders": s.Algo.List(),
		})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeErr(w, http.StatusBadRequest, "缺少条件单 ID")
			return
		}
		_ = s.Algo.Delete(id)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"smartOrders": s.Algo.List(),
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET, POST or DELETE required")
	}
}

func (s *Server) handleSmartOrderAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var body struct {
		ID     string `json:"id"`
		Action string `json:"action"` // pause | resume
	}
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.Algo.SetStatus(body.ID, body.Action)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"smartOrder":  updated,
		"smartOrders": s.Algo.List(),
	})
}

// handleWebhookConfig returns or rotates the per-install TradingView / TDX external signal Webhook secret token.
func (s *Server) handleWebhookConfig(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1:18890"
	}
	endpoint := "http://" + host + "/api/webhook/signal"
	switch r.Method {
	case http.MethodGet:
		snap := s.Store.Snapshot()
		tok := snap.WebhookToken
		if tok == "" {
			tok = s.Store.RotateWebhookToken()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"webhookToken": tok,
			"endpoint":     endpoint,
		})
	case http.MethodPost:
		tok := s.Store.RotateWebhookToken()
		s.Store.AppendAudit("INFO", "SYSTEM", "已重置外部信号 Webhook 安全密钥", "")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"webhookToken": tok,
			"endpoint":     endpoint,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
	}
}

func isBadWebhookNum(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || v < 0
}

// handleWebhookSignal accepts authenticated TradingView Pine Script / 同花顺 / 通达信 / Python webhook JSON alerts
// and executes them through QuantPulse's non-bypassable Risk Guardian and multi-market broker router.
func (s *Server) handleWebhookSignal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var payload struct {
		Token      string  `json:"token"`
		BrokerID   string  `json:"brokerId"`
		Symbol     string  `json:"symbol"`
		Ticker     string  `json:"ticker"` // TradingView {{ticker}} alias
		Action     string  `json:"action"` // buy | sell | close | flat
		Side       string  `json:"side"`   // optional alias for action
		Type       string  `json:"type"`   // MARKET | LIMIT
		Quantity   float64 `json:"quantity"`
		Amount     float64 `json:"amount"` // optional cash notional if quantity==0
		Price      float64 `json:"price"`
		StopLoss   float64 `json:"stopLoss"`
		TakeProfit float64 `json:"takeProfit"`
		Comment    string  `json:"comment"`
		DryRun     bool    `json:"dryRun"`
	}
	if err := decodeBody(r, &payload); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 格式解析失败: "+err.Error())
		return
	}
	if isBadWebhookNum(payload.Quantity) || isBadWebhookNum(payload.Amount) || isBadWebhookNum(payload.Price) ||
		isBadWebhookNum(payload.StopLoss) || isBadWebhookNum(payload.TakeProfit) {
		writeErr(w, http.StatusBadRequest, "委托数量、金额或价格包含非法数值（不能为负数或 NaN/Inf）")
		return
	}

	snap := s.Store.Snapshot()
	expected := snap.WebhookToken
	provided := strings.TrimSpace(r.Header.Get("X-QP-Token"))
	if provided == "" {
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			provided = strings.TrimSpace(auth[7:])
		}
	}
	if provided == "" {
		provided = strings.TrimSpace(payload.Token)
	}
	if expected == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		s.Store.AppendAudit("WARN", "RISK", "拦截未授权的外部 Webhook 信号请求", r.RemoteAddr)
		writeErr(w, http.StatusUnauthorized, "Webhook 安全令牌校验失败（请在请求头 X-QP-Token 或 JSON 的 token 字段填入正确密钥）")
		return
	}

	sym := strings.TrimSpace(payload.Symbol)
	if sym == "" {
		sym = strings.TrimSpace(payload.Ticker)
	}
	if sym == "" {
		writeErr(w, http.StatusBadRequest, "缺少标的代码 symbol / ticker")
		return
	}
	// Safety: require explicit brokerId for real-broker execution; omitted brokerId safely defaults to paper
	brokerID := strings.ToLower(strings.TrimSpace(payload.BrokerID))
	if brokerID == "" {
		brokerID = "paper"
	}

	act := strings.ToLower(strings.TrimSpace(payload.Action))
	if act == "" {
		act = strings.ToLower(strings.TrimSpace(payload.Side))
	}
	mkt := market.ClassifySymbol(sym)

	var side types.Side
	reduceOnly := false
	qty := payload.Quantity

	switch act {
	case "buy", "long":
		side = types.SideBuy
	case "sell", "short":
		side = types.SideSell
	case "close", "flat", "exit":
		reduceOnly = true
		ad, err := s.Brokers.Get(brokerID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		positions, err := ad.GetPositions(r.Context())
		if err != nil {
			writeErr(w, http.StatusBadGateway, "查询持仓失败: "+err.Error())
			return
		}
		targetCanon := market.CanonicalSymbol(sym, mkt)
		var found *types.Position
		for i := range positions {
			if market.CanonicalSymbol(positions[i].Symbol, positions[i].Market) == targetCanon {
				cp := positions[i]
				found = &cp
				break
			}
		}
		if found == nil || math.Abs(found.Quantity) < 1e-8 {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "当前无该标的持仓，已忽略平仓信号"})
			return
		}
		sym = found.Symbol
		mkt = found.Market
		avail := math.Abs(found.Quantity)
		if found.Quantity > 0 {
			side = types.SideSell
			if mkt == types.MarketCNStock && s.Guardian.Config().EnforceCN_TPlus1 {
				avail = found.AvailableQty
				if avail <= 0 {
					writeErr(w, http.StatusUnprocessableEntity, "A 股 T+1 规则：该股今日新买入（可卖 0 股），明日开盘即可卖出")
					return
				}
			}
		} else {
			side = types.SideBuy
		}
		if qty <= 0 || qty > avail {
			qty = avail
		}
	default:
		writeErr(w, http.StatusBadRequest, "无效的信号指令 action（支持 buy / sell / close）")
		return
	}

	if qty <= 0 && payload.Amount > 0 {
		px := payload.Price
		if px <= 0 {
			if q, err := s.Router.GetQuote(r.Context(), sym, ""); err == nil && q.Price > 0 && (brokerID == "paper" || q.Source != "offline_sim") {
				px = q.Price
			}
		}
		if px > 0 {
			qty = payload.Amount / px
			if mkt == types.MarketCNStock {
				qty = math.Floor(qty/100.0) * 100.0
			}
		}
	}
	if qty <= 0 {
		writeErr(w, http.StatusBadRequest, "缺少有效的委托数量 quantity 或金额 amount")
		return
	}

	ordType := types.OrderMarket
	if strings.EqualFold(payload.Type, "LIMIT") && payload.Price > 0 {
		ordType = types.OrderLimit
	}
	reason := "外部信号 Webhook 自动执行"
	if strings.TrimSpace(payload.Comment) != "" {
		reason += "：" + strings.TrimSpace(payload.Comment)
	}

	ord, riskRes, err := s.Brokers.ExecuteGuardedOrder(r.Context(), types.OrderRequest{
		BrokerID:   brokerID,
		Symbol:     sym,
		Market:     mkt,
		Side:       side,
		Type:       ordType,
		Quantity:   qty,
		Price:      payload.Price,
		StopLoss:   payload.StopLoss,
		TakeProfit: payload.TakeProfit,
		ReduceOnly: reduceOnly,
		DryRun:     payload.DryRun,
		Reason:     reason,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":    false,
			"error": err.Error(),
			"risk":  riskRes,
			"order": ord,
		})
		return
	}

	var acct types.AccountSnapshot
	var positions []types.Position
	hasAcct := false
	hasPos := false
	if ad, aerr := s.Brokers.Get(brokerID); aerr == nil {
		if a, err := ad.GetAccount(r.Context()); err == nil {
			acct = a
			hasAcct = true
		}
		if ps, err := ad.GetPositions(r.Context()); err == nil {
			positions = ps
			hasPos = true
		}
	}
	s.Broadcast("orders", s.Store.Snapshot().Orders)
	if hasAcct && acct.BrokerID != "" {
		s.Broadcast("account", acct)
	}
	if hasPos {
		s.Broadcast("positions", positions)
	}
	s.Store.AppendAudit("TRADE", "ORDER", fmt.Sprintf("外部 Webhook 自动下单成功：%s %s %.4f", side, sym, ord.Quantity), reason)
	resp := map[string]any{
		"ok":    true,
		"order": ord,
		"risk":  riskRes,
	}
	if hasAcct {
		resp["account"] = acct
	}
	if hasPos {
		resp["positions"] = positions
	}
	writeJSON(w, http.StatusOK, resp)
}
