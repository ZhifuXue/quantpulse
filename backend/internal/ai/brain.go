package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
	"quantpulse/internal/vault"
)

// ProviderPreset defines connection defaults for all mainstream China-direct & Global AI models.
type ProviderPreset struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	DirectChina bool     `json:"directChina"`
	Protocol    string   `json:"protocol"` // openai_compat | anthropic
	BaseURL     string   `json:"baseUrl"`
	Models      []string `json:"models"`
	Default     string   `json:"defaultModel"`
	Note        string   `json:"note"`
}

func ProviderPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID: "deepseek", Name: "DeepSeek 深度求索 (免翻墙直连)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://api.deepseek.com/v1", Default: "deepseek-chat",
			Models: []string{"deepseek-chat", "deepseek-reasoner"},
			Note:   "性价比极高的量化推理模型，国内直连低延迟",
		},
		{
			ID: "qwen", Name: "通义千问 Qwen / 阿里云百炼 (免翻墙直连)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Default: "qwen-max",
			Models: []string{"qwen-max", "qwen-plus", "qwq-plus"},
			Note:   "阿里云国内直连，擅长中文财报与A股事件研判",
		},
		{
			ID: "glm", Name: "智谱清言 GLM (免翻墙直连)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://open.bigmodel.cn/api/paas/v4", Default: "glm-4-plus",
			Models: []string{"glm-4-plus", "glm-4-air", "glm-z1-air"},
			Note:   "智谱国内直连，高并发稳定",
		},
		{
			ID: "kimi", Name: "月之暗面 Kimi / Moonshot (免翻墙直连)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://api.moonshot.cn/v1", Default: "moonshot-v1-128k",
			Models: []string{"moonshot-v1-128k", "moonshot-v1-32k", "kimi-k2-0711-preview"},
			Note:   "长上下文金融分析利器，国内直连",
		},
		{
			ID: "doubao", Name: "火山引擎豆包 Doubao (免翻墙直连)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Default: "doubao-1-5-pro-32k-250115",
			Models: []string{"doubao-1-5-pro-32k-250115", "doubao-1-5-thinking-pro"},
			Note:   "字节火山引擎国内高速节点",
		},
		{
			ID: "openai", Name: "OpenAI (GPT-4.1 / o3-mini / GPT-4o)", DirectChina: false, Protocol: "openai_compat",
			BaseURL: "https://api.openai.com/v1", Default: "gpt-4.1",
			Models: []string{"gpt-4.1", "gpt-4o", "o3-mini", "gpt-4.1-mini"},
			Note:   "结构化 JSON 决策指令遵循极强",
		},
		{
			ID: "anthropic", Name: "Anthropic Claude (Sonnet / Opus)", DirectChina: false, Protocol: "anthropic",
			BaseURL: "https://api.anthropic.com", Default: "claude-sonnet-4-5",
			Models: []string{"claude-sonnet-4-5", "claude-opus-4-1", "claude-3-7-sonnet-latest"},
			Note:   "原生 /v1/messages 协议，风控推理严谨稳健",
		},
		{
			ID: "gemini", Name: "Google Gemini (2.5 Pro / Flash)", DirectChina: false, Protocol: "openai_compat",
			BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Default: "gemini-2.5-flash",
			Models: []string{"gemini-2.5-pro", "gemini-2.5-flash"},
			Note:   "超低延迟极速推理，原生兼容 OpenAI 接口",
		},
		{
			ID: "grok", Name: "xAI Grok (Grok-3)", DirectChina: false, Protocol: "openai_compat",
			BaseURL: "https://api.x.ai/v1", Default: "grok-3",
			Models: []string{"grok-3", "grok-3-mini"},
			Note:   "对美股与加密市场情绪捕捉敏锐",
		},
		{
			ID: "openrouter", Name: "OpenRouter 聚合路由 (300+ 模型)", DirectChina: false, Protocol: "openai_compat",
			BaseURL: "https://openrouter.ai/api/v1", Default: "deepseek/deepseek-r1",
			Models: []string{"deepseek/deepseek-r1", "anthropic/claude-sonnet-4", "openai/gpt-4.1", "google/gemini-2.5-pro"},
			Note:   "一个 Key 接入全球全部顶级大模型",
		},
		{
			ID: "ollama", Name: "本地 Ollama / vLLM / LM Studio (100% 免费离线隐私)", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "http://127.0.0.1:11434/v1", Default: "qwen2.5:14b",
			Models: []string{"qwen2.5:14b", "deepseek-r1:14b", "llama3.3:70b"},
			Note:   "完全在本地 GPU/Mac Apple Silicon 运行，零 API 费用零数据外泄",
		},
		{
			ID: "custom", Name: "自定义 OpenAI 兼容网关 / 企业中转站", DirectChina: true, Protocol: "openai_compat",
			BaseURL: "https://api.openai.com/v1", Default: "gpt-4o",
			Models: []string{"gpt-4o"},
			Note:   "支持任意 OneAPI / NewAPI / 自建推理服务 Base URL",
		},
	}
}

type DecisionInput struct {
	Symbol         string
	Market         types.MarketClass
	Price          float64
	ChangePct      float64
	QuantSignal    types.Signal
	PositionWeight float64
	Equity         float64
	DrawdownPct    float64
	RiskLevel      int
	RecentBars     []types.Bar
}

// Brain is the optional universal AI trading decision engine.
// When disabled (default) or on timeout/network failure, it NEVER blocks or breaks deterministic quant execution.
type Brain struct {
	mu         sync.RWMutex
	cfg        types.AIConfig
	vault      *vault.Vault
	httpClient *http.Client
}

func NewBrain(cfg types.AIConfig, v *vault.Vault) *Brain {
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 18
	}
	if cfg.MinConfidence <= 0 {
		cfg.MinConfidence = 0.65
	}
	return &Brain{
		cfg:        cfg,
		vault:      v,
		httpClient: &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second},
	}
}

func (b *Brain) Config() types.AIConfig {
	b.mu.RLock()
	defer b.mu.RUnlock()
	c := b.cfg
	c.HasAPIKey = b.vault.Has("ai." + c.Provider + ".apiKey")
	c.APIKeyMasked = b.vault.Masked("ai." + c.Provider + ".apiKey")
	return c
}

func (b *Brain) UpdateConfig(cfg types.AIConfig, newAPIKey string) (types.AIConfig, error) {
	if strings.TrimSpace(newAPIKey) != "" {
		if err := b.vault.Set("ai."+cfg.Provider+".apiKey", strings.TrimSpace(newAPIKey)); err != nil {
			return types.AIConfig{}, err
		}
	}
	if cfg.TimeoutSeconds <= 0 || cfg.TimeoutSeconds > 60 {
		cfg.TimeoutSeconds = 18
	}
	if cfg.MinConfidence <= 0 || cfg.MinConfidence > 1 {
		cfg.MinConfidence = 0.65
	}
	b.mu.Lock()
	b.cfg = cfg
	b.httpClient = &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	b.mu.Unlock()
	return b.Config(), nil
}

// Evaluate queries the configured AI provider and strictly parses a structured JSON trading decision.
// Always guarantees safe fallback to the deterministic quant signal on error.
func (b *Brain) Evaluate(ctx context.Context, in DecisionInput) (types.AIDecision, error) {
	cfg := b.Config()
	if !cfg.Enabled || cfg.Mode == "off" {
		return fallbackDecision(cfg, in.QuantSignal, "AI 决策引擎当前为关闭状态，直接采用量化策略信号"), nil
	}
	apiKey := b.vault.Get("ai." + cfg.Provider + ".apiKey")
	if apiKey == "" && cfg.Provider != "ollama" {
		return fallbackDecision(cfg, in.QuantSignal, "未配置 AI API Key，自动回退至量化核心策略"), errors.New("missing AI API key")
	}

	prompt := buildQuantPrompt(in)
	sysPrompt := cfg.SystemPrompt
	if strings.TrimSpace(sysPrompt) == "" {
		sysPrompt = `You are an institutional quantitative portfolio risk manager. Analyze the live market snapshot, technical regime, and baseline quant signal.
Respond ONLY with a valid strict JSON object (no extra commentary) matching:
{"action":"BUY"|"SELL"|"HOLD"|"CLOSE","confidence":0.0-1.0,"sizeMultiplier":0.0-1.5,"stopLossPct":0.01-0.15,"takeProfitPct":0.02-0.40,"reasoning":"concise Chinese explanation under 90 chars"}`
	}

	start := time.Now()
	var rawText string
	var err error
	if cfg.Provider == "anthropic" {
		rawText, err = b.callAnthropic(ctx, cfg, apiKey, sysPrompt, prompt)
	} else {
		rawText, err = b.callOpenAICompat(ctx, cfg, apiKey, sysPrompt, prompt)
	}
	lat := time.Since(start).Milliseconds()
	if err != nil {
		return fallbackDecision(cfg, in.QuantSignal, fmt.Sprintf("AI 请求降级回退 (%v)", err)), err
	}

	dec, perr := ParseStructuredDecision(rawText)
	if perr != nil {
		return fallbackDecision(cfg, in.QuantSignal, "AI 响应解析降级回退: "+perr.Error()), perr
	}
	dec.Provider = cfg.Provider
	dec.Model = cfg.Model
	dec.LatencyMs = lat
	dec.FallbackUsed = false
	dec.Timestamp = types.NowUnix()
	return dec, nil
}

// FuseSignal combines the deterministic quant signal with the optional AI decision according to AI Mode:
// - off: pure quant
// - advisory: pure quant execution, AI reasoning attached for transparency
// - copilot: AI can veto/confirm or adjust sizing multiplier [0.5..1.25] if confidence >= MinConfidence
// - full_ai: AI directly determines action & sizing (still subject to hard Go Risk Guardian!)
func (b *Brain) FuseSignal(quant types.Signal, dec types.AIDecision) types.Signal {
	cfg := b.Config()
	if !cfg.Enabled || cfg.Mode == "off" || cfg.Mode == "advisory" || dec.FallbackUsed {
		return quant
	}
	out := quant
	switch cfg.Mode {
	case "copilot":
		if dec.Confidence < cfg.MinConfidence {
			return quant
		}
		if quant.Action == "BUY" && (dec.Action == "HOLD" || dec.Action == "CLOSE" || dec.Action == "SELL") {
			out.Action = "HOLD"
			out.Reason = fmt.Sprintf("[AI 副驾否决买入] %s (置信度 %.0f%%)", dec.Reasoning, dec.Confidence*100)
			return out
		}
		mult := dec.SizeMultiplier
		if mult <= 0 {
			mult = 1.0
		}
		if mult > 1.25 {
			mult = 1.25
		}
		if mult < 0.4 {
			mult = 0.4
		}
		out.TargetWeight = minFloat(0.95, quant.TargetWeight*mult)
		out.Reason = fmt.Sprintf("%s | [AI共振 ×%.2f] %s", quant.Reason, mult, dec.Reasoning)
	case "full_ai":
		if dec.Confidence < cfg.MinConfidence {
			out.Action = "HOLD"
			out.Reason = fmt.Sprintf("[AI 置信度 %.0f%% < 阈值 %.0f%%] 观望", dec.Confidence*100, cfg.MinConfidence*100)
			return out
		}
		out.Action = dec.Action
		out.Confidence = dec.Confidence
		if dec.SizeMultiplier > 0 {
			out.TargetWeight = minFloat(0.92, maxFloat(0.15, 0.5*dec.SizeMultiplier))
		}
		if dec.StopLossPct > 0 {
			out.StopLossPct = dec.StopLossPct
		}
		if dec.TakeProfitPct > 0 {
			out.TakeProfitPct = dec.TakeProfitPct
		}
		out.Reason = fmt.Sprintf("[AI全托管:%s] %s", dec.Model, dec.Reasoning)
	}
	return out
}

func (b *Brain) callOpenAICompat(ctx context.Context, cfg types.AIConfig, apiKey, sysPrompt, userPrompt string) (string, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://api.deepseek.com/v1"
	}
	endpoint := base + "/chat/completions"
	reqBody := map[string]any{
		"model":       cfg.Model,
		"temperature": cfg.Temperature,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("AI HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("empty AI choices")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (b *Brain) callAnthropic(ctx context.Context, cfg types.AIConfig, apiKey, sysPrompt, userPrompt string) (string, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	reqBody := map[string]any{
		"model":       cfg.Model,
		"max_tokens":  512,
		"temperature": cfg.Temperature,
		"system":      sysPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userPrompt},
		},
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("Anthropic HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	for _, c := range parsed.Content {
		if c.Text != "" {
			return c.Text, nil
		}
	}
	return "", errors.New("empty Anthropic content")
}

var reThinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

// ParseStructuredDecision safely extracts JSON from raw LLM outputs (including reasoning tags or markdown fences).
func ParseStructuredDecision(raw string) (types.AIDecision, error) {
	cleaned := reThinkBlock.ReplaceAllString(raw, "")
	cleaned = strings.TrimSpace(cleaned)
	start := strings.IndexByte(cleaned, '{')
	end := strings.LastIndexByte(cleaned, '}')
	if start < 0 || end <= start {
		return types.AIDecision{}, errors.New("no JSON object found in AI output")
	}
	jsonPart := cleaned[start : end+1]
	var out types.AIDecision
	if err := json.Unmarshal([]byte(jsonPart), &out); err != nil {
		return types.AIDecision{}, err
	}
	out.Action = strings.ToUpper(strings.TrimSpace(out.Action))
	switch out.Action {
	case "BUY", "SELL", "HOLD", "CLOSE":
	default:
		out.Action = "HOLD"
	}
	if out.Confidence < 0 {
		out.Confidence = 0
	}
	if out.Confidence > 1 {
		out.Confidence = 1
	}
	if out.SizeMultiplier <= 0 {
		out.SizeMultiplier = 1.0
	}
	if out.SizeMultiplier > 1.5 {
		out.SizeMultiplier = 1.5
	}
	return out, nil
}

func buildQuantPrompt(in DecisionInput) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Symbol: %s (%s) | LivePrice: %.4f (%.2f%%)\n", in.Symbol, in.Market, in.Price, in.ChangePct)
	fmt.Fprintf(&sb, "Current Position Weight: %.1f%% | Account Equity: %.2f | Drawdown: %.2f%% | User Risk Slider: %d/100\n",
		in.PositionWeight*100, in.Equity, in.DrawdownPct, in.RiskLevel)
	fmt.Fprintf(&sb, "Quant Baseline Signal: action=%s targetWeight=%.2f confidence=%.2f regime=%s reason=%s\n",
		in.QuantSignal.Action, in.QuantSignal.TargetWeight, in.QuantSignal.Confidence, in.QuantSignal.Regime, in.QuantSignal.Reason)
	if len(in.RecentBars) > 0 {
		start := len(in.RecentBars) - 10
		if start < 0 {
			start = 0
		}
		sb.WriteString("Last 10 OHLCV Bars (time,O,H,L,C,V):\n")
		for _, bar := range in.RecentBars[start:] {
			fmt.Fprintf(&sb, "%s,%.4f,%.4f,%.4f,%.4f,%.0f\n", bar.TimeStr, bar.Open, bar.High, bar.Low, bar.Close, bar.Volume)
		}
	}
	return sb.String()
}

func fallbackDecision(cfg types.AIConfig, q types.Signal, reason string) types.AIDecision {
	return types.AIDecision{
		Provider:       cfg.Provider,
		Model:          cfg.Model,
		Action:         q.Action,
		Confidence:     q.Confidence,
		SizeMultiplier: 1.0,
		StopLossPct:    q.StopLossPct,
		TakeProfitPct:  q.TakeProfitPct,
		Reasoning:      reason,
		FallbackUsed:   true,
		Timestamp:      types.NowUnix(),
	}
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
