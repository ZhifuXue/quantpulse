package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSmartOrdersAndWebhookSignalAPI(t *testing.T) {
	srv, err := New(t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// 1. Fetch generated Webhook config
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/webhook/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/webhook/config HTTP %d: %s", w.Code, w.Body.String())
	}
	var cfg struct {
		OK           bool   `json:"ok"`
		WebhookToken string `json:"webhookToken"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &cfg)
	if !cfg.OK || cfg.WebhookToken == "" {
		t.Fatalf("expected non-empty webhook token, got %+v", cfg)
	}

	// 2. Reject unauthenticated /api/webhook/signal with 401
	w2 := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/webhook/signal", bytes.NewBufferString(`{"symbol":"BTCUSDT","action":"buy","quantity":0.1}`))
	reqBad.Header.Set("X-QP-Token", "wrong-token")
	h.ServeHTTP(w2, reqBad)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad webhook token, got %d", w2.Code)
	}

	// 3. Accept authenticated dry-run webhook signal with valid X-QP-Token
	w3 := httptest.NewRecorder()
	reqGood := httptest.NewRequest(http.MethodPost, "/api/webhook/signal", bytes.NewBufferString(`{"brokerId":"paper","symbol":"usAAPL","action":"buy","quantity":5,"price":220,"dryRun":true,"comment":"TV Breakout"}`))
	reqGood.Header.Set("X-QP-Token", cfg.WebhookToken)
	h.ServeHTTP(w3, reqGood)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid webhook signal, got %d: %s", w3.Code, w3.Body.String())
	}

	// 4. Create, pause, and delete a Smart Order via REST API
	w4 := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/smart-orders", bytes.NewBufferString(`{"brokerId":"paper","symbol":"sh600519","kind":"GRID","quantity":100,"lowerPrice":1400,"upperPrice":1650,"gridCount":5}`))
	h.ServeHTTP(w4, reqCreate)
	if w4.Code != http.StatusOK {
		t.Fatalf("POST /api/smart-orders HTTP %d: %s", w4.Code, w4.Body.String())
	}
	var created struct {
		OK         bool `json:"ok"`
		SmartOrder struct {
			ID string `json:"id"`
		} `json:"smartOrder"`
	}
	_ = json.Unmarshal(w4.Body.Bytes(), &created)
	if !created.OK || created.SmartOrder.ID == "" {
		t.Fatalf("unexpected create smart-order response: %s", w4.Body.String())
	}

	w5 := httptest.NewRecorder()
	reqPause := httptest.NewRequest(http.MethodPost, "/api/smart-orders/action", bytes.NewBufferString(`{"id":"`+created.SmartOrder.ID+`","action":"pause"}`))
	h.ServeHTTP(w5, reqPause)
	if w5.Code != http.StatusOK {
		t.Fatalf("POST /api/smart-orders/action HTTP %d: %s", w5.Code, w5.Body.String())
	}

	w6 := httptest.NewRecorder()
	h.ServeHTTP(w6, httptest.NewRequest(http.MethodDelete, "/api/smart-orders?id="+created.SmartOrder.ID, nil))
	if w6.Code != http.StatusOK {
		t.Fatalf("DELETE /api/smart-orders HTTP %d: %s", w6.Code, w6.Body.String())
	}
}
