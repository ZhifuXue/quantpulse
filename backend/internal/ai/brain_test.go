package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

func TestUniversalAIBrainAndEncryptedVaultSecrecy(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.New(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Mock OpenAI-compatible AI provider returning reasoning <think> tags + markdown JSON
	mockOpenAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-ultra-secret-test-998877" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]string{
						"content": "<think>Analyzing trend...</think>\n```json\n{\"action\":\"BUY\",\"confidence\":0.88,\"sizeMultiplier\":1.15,\"stopLossPct\":0.035,\"takeProfitPct\":0.12,\"reasoning\":\"多周期共振突破确认\"}\n```",
					},
				},
			},
		})
	}))
	defer mockOpenAI.Close()

	brain := NewBrain(types.AIConfig{Enabled: false, Mode: "off"}, v)
	cfg, err := brain.UpdateConfig(types.AIConfig{
		Enabled:        true,
		Mode:           "copilot",
		Provider:       "deepseek",
		Model:          "deepseek-reasoner",
		BaseURL:        mockOpenAI.URL,
		DirectChina:    true,
		TimeoutSeconds: 5,
		MinConfidence:  0.65,
	}, "sk-ultra-secret-test-998877")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HasAPIKey || cfg.APIKeyMasked == "sk-ultra-secret-test-998877" {
		t.Fatalf("API key must be masked in config, got %+v", cfg)
	}

	// Verify plaintext key NEVER appears on disk inside vault.enc!
	rawVault, err := os.ReadFile(filepath.Join(dir, "vault.enc"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawVault, []byte("sk-ultra-secret-test-998877")) {
		t.Fatal("SECURITY FAILURE: plaintext API key leaked into vault.enc!")
	}

	quantSig := types.Signal{Action: "BUY", TargetWeight: 0.6, Confidence: 0.8, Reason: "Quant CTA"}
	dec, err := brain.Evaluate(context.Background(), DecisionInput{
		Symbol: "sh600519", Market: types.MarketCNStock, Price: 1520, QuantSignal: quantSig, Equity: 1000000, RiskLevel: 70,
	})
	if err != nil || dec.FallbackUsed || dec.Action != "BUY" || dec.Confidence < 0.85 {
		t.Fatalf("AI evaluation failed: err=%v dec=%+v", err, dec)
	}

	fused := brain.FuseSignal(quantSig, dec)
	if fused.Action != "BUY" || fused.TargetWeight <= 0.6 {
		t.Fatalf("expected AI copilot sizing boost, got %+v", fused)
	}

	// Verify graceful zero-failure fallback when AI endpoint fails (500)
	mockErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream overloaded", http.StatusServiceUnavailable)
	}))
	defer mockErr.Close()
	_, _ = brain.UpdateConfig(types.AIConfig{
		Enabled: true, Mode: "copilot", Provider: "deepseek", Model: "deepseek-chat", BaseURL: mockErr.URL, TimeoutSeconds: 3, MinConfidence: 0.65,
	}, "")
	decFB, _ := brain.Evaluate(context.Background(), DecisionInput{Symbol: "sh600519", QuantSignal: quantSig})
	if !decFB.FallbackUsed || decFB.Action != quantSig.Action {
		t.Fatalf("expected graceful fallback to quant signal, got %+v", decFB)
	}
}
