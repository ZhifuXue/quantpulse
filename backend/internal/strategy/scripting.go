package strategy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/dop251/goja"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

// ValidateAndCompileJS checks a user-written JavaScript strategy for syntax errors and verifies
// that an `onBar(ctx)` entrypoint function exists and runs safely within timeout.
func ValidateAndCompileJS(code string) error {
	if strings.TrimSpace(code) == "" {
		return errors.New("策略脚本不能为空")
	}
	vm := goja.New()
	timer := time.AfterFunc(250*time.Millisecond, func() {
		vm.Interrupt("script compile timeout (>250ms)")
	})
	defer timer.Stop()

	if _, err := vm.RunString(code); err != nil {
		return fmt.Errorf("JS 语法错误: %w", err)
	}
	fn, ok := goja.AssertFunction(vm.Get("onBar"))
	if !ok || fn == nil {
		return errors.New("脚本必须导出 function onBar(ctx) { return { action, weight, reason }; }")
	}
	return nil
}

// BuildJSEvaluator compiles a user JS strategy into a safe, sandboxed Evaluator with hard per-bar timeout
// and full access to native Go quantitative indicators (`ctx.ta.*`).
func BuildJSEvaluator(code string) (Evaluator, error) {
	if err := ValidateAndCompileJS(code); err != nil {
		return nil, err
	}
	prog, err := goja.Compile("user_strategy.js", code, false)
	if err != nil {
		return nil, err
	}

	return func(bars []types.Bar, riskLevel int, currentPosWeight float64) types.Signal {
		vm := goja.New()
		timer := time.AfterFunc(120*time.Millisecond, func() {
			vm.Interrupt("onBar execution exceeded 120ms safety budget")
		})
		defer timer.Stop()

		if _, err := vm.RunProgram(prog); err != nil {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "脚本运行错误: " + err.Error()}
		}
		fn, ok := goja.AssertFunction(vm.Get("onBar"))
		if !ok {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "缺少 onBar 函数"}
		}

		// Limit exposed bar slice to last 260 bars so macro EMA120/140 filters warm up completely
		window := bars
		if len(window) > 260 {
			window = bars[len(bars)-260:]
		}
		closes := indicators.Closes(window)
		last := window[len(window)-1]

		ctxObj := vm.NewObject()
		_ = ctxObj.Set("price", last.Close)
		_ = ctxObj.Set("open", last.Open)
		_ = ctxObj.Set("high", last.High)
		_ = ctxObj.Set("low", last.Low)
		_ = ctxObj.Set("volume", last.Volume)
		_ = ctxObj.Set("barCount", len(bars))
		_ = ctxObj.Set("closes", closes)
		_ = ctxObj.Set("bars", window)
		_ = ctxObj.Set("riskLevel", riskLevel)
		_ = ctxObj.Set("positionWeight", currentPosWeight)

		// Bind ultra-fast native Go TA functions directly into ctx.ta
		taObj := vm.NewObject()
		_ = taObj.Set("sma", func(p int) float64 {
			v := indicators.SMA(closes, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("ema", func(p int) float64 {
			v := indicators.EMA(closes, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("emaAt", func(p, lag int) float64 {
			v := indicators.EMA(closes, p)
			if lag < 0 {
				lag = 0
			}
			idx := len(v) - 1 - lag
			if idx < 0 {
				idx = 0
			}
			return v[idx]
		})
		_ = taObj.Set("rsi", func(p int) float64 {
			v := indicators.RSI(closes, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("atr", func(p int) float64 {
			v := indicators.ATR(window, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("vwap", func(p int) float64 {
			v := indicators.RollingVWAP(window, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("zscore", func(p int) float64 {
			return indicators.ZScore(closes, p)
		})
		_ = taObj.Set("hurst", func(p int) float64 {
			return indicators.HurstExponent(closes, p)
		})
		_ = taObj.Set("er", func(p int) float64 {
			return indicators.KaufmanER(closes, p)
		})
		_ = taObj.Set("adx", func(p int) float64 {
			v, _, _ := indicators.ADX(window, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("supertrend", func(p int, mult float64) map[string]any {
			line, dir := indicators.SuperTrend(window, p, mult)
			return map[string]any{"line": line[len(line)-1], "dir": dir[len(dir)-1]}
		})
		_ = taObj.Set("bollinger", func(p int, mult float64) map[string]any {
			u, m, l, bw := indicators.BollingerBands(closes, p, mult)
			idx := len(u) - 1
			return map[string]any{"upper": u[idx], "mid": m[idx], "lower": l[idx], "bandwidth": bw[idx]}
		})
		_ = taObj.Set("kalman", func() map[string]any {
			est, z := indicators.KalmanFilter(closes, 0.012, 0.16)
			idx := len(est) - 1
			return map[string]any{"estimate": est[idx], "zscore": z[idx]}
		})
		_ = taObj.Set("hma", func(p int) float64 {
			v := indicators.HMA(closes, p)
			return v[len(v)-1]
		})
		_ = taObj.Set("hmaAt", func(p, lag int) float64 {
			v := indicators.HMA(closes, p)
			if lag < 0 {
				lag = 0
			}
			idx := len(v) - 1 - lag
			if idx < 0 {
				idx = 0
			}
			return v[idx]
		})
		_ = taObj.Set("highest", func(p int) float64 {
			if len(window) < 2 {
				return last.High
			}
			end := len(window) - 1
			start := end - p
			if start < 0 {
				start = 0
			}
			mx := window[start].High
			for j := start + 1; j < end; j++ {
				if window[j].High > mx {
					mx = window[j].High
				}
			}
			return mx
		})
		_ = taObj.Set("lowest", func(p int) float64 {
			if len(window) < 2 {
				return last.Low
			}
			end := len(window) - 1
			start := end - p
			if start < 0 {
				start = 0
			}
			mn := window[start].Low
			for j := start + 1; j < end; j++ {
				if window[j].Low < mn {
					mn = window[j].Low
				}
			}
			return mn
		})
		_ = taObj.Set("peakHigh", func(p int) float64 {
			start := len(window) - p
			if start < 0 {
				start = 0
			}
			mx := window[start].High
			for j := start + 1; j < len(window); j++ {
				if window[j].High > mx {
					mx = window[j].High
				}
			}
			return mx
		})
		_ = taObj.Set("troughLow", func(p int) float64 {
			start := len(window) - p
			if start < 0 {
				start = 0
			}
			mn := window[start].Low
			for j := start + 1; j < len(window); j++ {
				if window[j].Low < mn {
					mn = window[j].Low
				}
			}
			return mn
		})
		_ = taObj.Set("entropy", func(p int) float64 {
			return indicators.ShannonEntropy(closes, p)
		})
		_ = taObj.Set("fractalDim", func(p int) float64 {
			return indicators.SevcikFractalDim(closes, p)
		})
		_ = taObj.Set("whaleFlow", func(p int) float64 {
			return indicators.StealthWhaleFlow(window, p)
		})
		_ = taObj.Set("skew", func(p int) float64 {
			return indicators.SemivarianceSkew(closes, p)
		})
		_ = ctxObj.Set("ta", taObj)

		resVal, err := fn(goja.Undefined(), ctxObj)
		if err != nil || resVal == nil || goja.IsUndefined(resVal) || goja.IsNull(resVal) {
			reason := "HOLD"
			if err != nil {
				reason = "脚本异常: " + err.Error()
			}
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: reason}
		}

		obj := resVal.ToObject(vm)
		action := strings.ToUpper(strings.TrimSpace(getStr(obj, "action", "HOLD")))
		if action != "BUY" && action != "SELL" && action != "CLOSE" && action != "SHORT" {
			action = "HOLD"
		}
		weight := getFloat(obj, "weight", 0.5)
		if weight < 0 {
			weight = 0
		}
		if weight > 0.95 {
			weight = 0.95
		}
		return types.Signal{
			Action:        action,
			TargetWeight:  weight,
			Confidence:    getFloat(obj, "confidence", 0.75),
			StopLossPct:   getFloat(obj, "stopLossPct", 0.04),
			TakeProfitPct: getFloat(obj, "takeProfitPct", 0.12),
			Reason:        getStr(obj, "reason", "自定义脚本信号"),
		}
	}, nil
}

func getStr(o *goja.Object, key, def string) string {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return def
	}
	return v.String()
}

func getFloat(o *goja.Object, key string, def float64) float64 {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return def
	}
	return v.ToFloat()
}

// RunPythonStrategySingle invokes an optional local Python 3 strategy via isolated stdin/stdout JSON.
func RunPythonStrategySingle(ctx context.Context, code string, bars []types.Bar, riskLevel int, posWeight float64) (types.Signal, error) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		pyBin, err = exec.LookPath("python")
		if err != nil {
			return types.Signal{}, errors.New("未检测到本地 Python 3 解释器（推荐使用内置零依赖 JS 脚本引擎，无需安装任何运行环境）")
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	wrapper := code + "\n" + `
import json, sys
payload = json.loads(sys.stdin.read())
res = on_bar(payload)
print(json.dumps(res if isinstance(res, dict) else {"action":"HOLD"}))
`
	window := bars
	if len(window) > 200 {
		window = bars[len(bars)-200:]
	}
	inPayload, _ := json.Marshal(map[string]any{
		"bars":           window,
		"price":          window[len(window)-1].Close,
		"riskLevel":      riskLevel,
		"positionWeight": posWeight,
	})
	cmd := exec.CommandContext(runCtx, pyBin, "-c", wrapper)
	cmd.Stdin = bytes.NewReader(inPayload)
	out, err := cmd.Output()
	if err != nil {
		return types.Signal{}, fmt.Errorf("Python 策略执行失败: %w", err)
	}
	var parsed struct {
		Action        string  `json:"action"`
		Weight        float64 `json:"weight"`
		Confidence    float64 `json:"confidence"`
		StopLossPct   float64 `json:"stopLossPct"`
		TakeProfitPct float64 `json:"takeProfitPct"`
		Reason        string  `json:"reason"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &parsed); err != nil {
		return types.Signal{}, err
	}
	return types.Signal{
		Action:        strings.ToUpper(parsed.Action),
		TargetWeight:  parsed.Weight,
		Confidence:    parsed.Confidence,
		StopLossPct:   parsed.StopLossPct,
		TakeProfitPct: parsed.TakeProfitPct,
		Reason:        parsed.Reason,
	}, nil
}

// DefaultScriptTemplates returns all market-tailored optimal-frequency JS & Python strategies.
func DefaultScriptTemplates() []types.CustomScript {
	return MarketTailoredScripts()
}

