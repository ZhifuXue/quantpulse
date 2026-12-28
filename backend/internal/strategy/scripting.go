package strategy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"

	"quantpulse/internal/indicators"
	"quantpulse/internal/types"
)

type pooledJSVM struct {
	vm     *goja.Runtime
	fn     goja.Callable
	ctxObj *goja.Object
	window []types.Bar
	closes []float64
	last   types.Bar
}

func compileJSOnly(code string) (*goja.Program, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("策略脚本不能为空")
	}
	vm := goja.New()
	var timedOut atomic.Bool
	timer := time.AfterFunc(250*time.Millisecond, func() {
		timedOut.Store(true)
		vm.Interrupt("script compile timeout (>250ms)")
	})
	_, err := vm.RunString(code)
	timer.Stop()
	if err != nil {
		if timedOut.Load() {
			return nil, errors.New("JS 脚本顶层存在死循环或编译超时（>250ms），已自动拦截")
		}
		return nil, fmt.Errorf("JS 语法错误: %w", err)
	}
	fn, ok := goja.AssertFunction(vm.Get("onBar"))
	if !ok || fn == nil {
		return nil, errors.New("脚本必须导出 function onBar(ctx) { return { action, weight, reason }; }")
	}
	prog, err := goja.Compile("user_strategy.js", code, false)
	if err != nil {
		return nil, fmt.Errorf("JS 编译错误: %w", err)
	}
	return prog, nil
}

func smokeBarsForValidation() []types.Bar {
	bars := make([]types.Bar, 240)
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range bars {
		px := 100.0 + float64(i)*0.18 + math.Sin(float64(i)/5.0)*2.4
		openOff := -0.4
		if i%3 == 0 {
			openOff = 0.45
		}
		bars[i] = types.Bar{
			Timestamp: base.AddDate(0, 0, i).Unix(),
			TimeStr:   base.AddDate(0, 0, i).Format("2006-01-02"),
			Open:      px + openOff,
			High:      px + 1.3,
			Low:       px - 1.3,
			Close:     px,
			Volume:    100000 + float64(i%9)*18000,
		}
	}
	return bars
}

// ValidateAndCompileJS checks a user-written JavaScript strategy for syntax errors,
// verifies that an `onBar(ctx)` entrypoint function exists, and runs a multi-state 240-bar sandbox smoke check
// across flat (0), long (0.5), and short (-0.5) position weights so warmup & exit branches are verified before saving.
func ValidateAndCompileJS(code string) error {
	prog, err := compileJSOnly(code)
	if err != nil {
		return err
	}
	evalStrict := buildJSEvaluatorStrict(prog, code)
	bars := smokeBarsForValidation()
	for _, posW := range []float64{0.0, 0.5, -0.5} {
		if _, rerr := evalStrict(bars, 70, posW); rerr != nil {
			return rerr
		}
	}
	return nil
}

func safeLast(v []float64, fallback float64) float64 {
	if len(v) == 0 {
		return fallback
	}
	out := v[len(v)-1]
	if math.IsNaN(out) || math.IsInf(out, 0) {
		return fallback
	}
	return out
}

func clampPeriod(p int) int {
	if p < 1 {
		return 1
	}
	if p > 500 {
		return 500
	}
	return p
}

// BuildJSEvaluator compiles a user JS strategy into a safe, sandboxed Evaluator with hard per-bar timeout,
// consecutive-timeout circuit breaker, pooled VM reuse (race-free; interrupted/errored VMs are discarded),
// and native Go TA helpers (`ctx.ta.*`).
func BuildJSEvaluator(code string) (Evaluator, error) {
	prog, err := compileJSOnly(code)
	if err != nil {
		return nil, err
	}
	evalStrict := buildJSEvaluatorStrict(prog, code)
	return func(bars []types.Bar, riskLevel int, currentPosWeight float64) types.Signal {
		sig, rerr := evalStrict(bars, riskLevel, currentPosWeight)
		if rerr != nil {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: rerr.Error()}
		}
		return sig
	}, nil
}

func buildJSEvaluatorStrict(prog *goja.Program, code string) func([]types.Bar, int, float64) (types.Signal, error) {
	needsBars := strings.Contains(code, ".bars") || strings.Contains(code, `["bars"]`) || strings.Contains(code, `['bars']`)
	needsCloses := strings.Contains(code, ".closes") || strings.Contains(code, `["closes"]`) || strings.Contains(code, `['closes']`)
	var timeoutStreak atomic.Int32

	pool := &sync.Pool{
		New: func() any {
			vm := goja.New()
			if _, err := vm.RunProgram(prog); err != nil {
				return nil
			}
			fn, ok := goja.AssertFunction(vm.Get("onBar"))
			if !ok || fn == nil {
				return nil
			}
			p := &pooledJSVM{
				vm:     vm,
				fn:     fn,
				ctxObj: vm.NewObject(),
			}
			taObj := vm.NewObject()
			_ = taObj.Set("sma", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return safeLast(indicators.SMA(p.closes, clampPeriod(period)), p.last.Close)
			})
			_ = taObj.Set("ema", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return safeLast(indicators.EMA(p.closes, clampPeriod(period)), p.last.Close)
			})
			_ = taObj.Set("emaAt", func(period, lag int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				v := indicators.EMA(p.closes, clampPeriod(period))
				if len(v) == 0 {
					return p.last.Close
				}
				if lag < 0 {
					lag = 0
				}
				idx := len(v) - 1 - lag
				if idx < 0 {
					idx = 0
				}
				return v[idx]
			})
			_ = taObj.Set("rsi", func(period int) float64 {
				if len(p.closes) == 0 {
					return 50
				}
				return safeLast(indicators.RSI(p.closes, clampPeriod(period)), 50)
			})
			_ = taObj.Set("atr", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				return safeLast(indicators.ATR(p.window, clampPeriod(period)), 0)
			})
			_ = taObj.Set("vwap", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				return safeLast(indicators.RollingVWAP(p.window, clampPeriod(period)), p.last.Close)
			})
			_ = taObj.Set("zscore", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.ZScore(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("hurst", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0.5
				}
				return indicators.HurstExponent(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("er", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.KaufmanER(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("adx", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				v, _, _ := indicators.ADX(p.window, clampPeriod(period))
				return safeLast(v, 0)
			})
			_ = taObj.Set("supertrend", func(period int, mult float64) map[string]any {
				if len(p.window) == 0 {
					return map[string]any{"line": 0.0, "dir": 1}
				}
				if mult <= 0 {
					mult = 2.0
				}
				line, dir := indicators.SuperTrend(p.window, clampPeriod(period), mult)
				dirVal := 1
				if len(dir) > 0 {
					dirVal = dir[len(dir)-1]
				}
				return map[string]any{"line": safeLast(line, p.last.Close), "dir": dirVal}
			})
			_ = taObj.Set("bollinger", func(period int, mult float64) map[string]any {
				if len(p.closes) == 0 {
					return map[string]any{"upper": 0.0, "mid": 0.0, "lower": 0.0, "bandwidth": 0.0}
				}
				if mult <= 0 {
					mult = 2.0
				}
				u, m, l, bw := indicators.BollingerBands(p.closes, clampPeriod(period), mult)
				return map[string]any{
					"upper":     safeLast(u, p.last.Close),
					"mid":       safeLast(m, p.last.Close),
					"lower":     safeLast(l, p.last.Close),
					"bandwidth": safeLast(bw, 0),
				}
			})
			_ = taObj.Set("kalman", func() map[string]any {
				if len(p.closes) == 0 {
					return map[string]any{"estimate": 0.0, "zscore": 0.0}
				}
				est, z := indicators.KalmanFilter(p.closes, 0.012, 0.16)
				return map[string]any{"estimate": safeLast(est, p.last.Close), "zscore": safeLast(z, 0)}
			})
			_ = taObj.Set("hma", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return safeLast(indicators.HMA(p.closes, clampPeriod(period)), p.last.Close)
			})
			_ = taObj.Set("hmaAt", func(period, lag int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				v := indicators.HMA(p.closes, clampPeriod(period))
				if len(v) == 0 {
					return p.last.Close
				}
				if lag < 0 {
					lag = 0
				}
				idx := len(v) - 1 - lag
				if idx < 0 {
					idx = 0
				}
				return v[idx]
			})
			_ = taObj.Set("highest", func(period int) float64 {
				if len(p.window) < 2 {
					return p.last.High
				}
				period = clampPeriod(period)
				end := len(p.window) - 1
				start := end - period
				if start < 0 {
					start = 0
				}
				mx := p.window[start].High
				for j := start + 1; j < end; j++ {
					if p.window[j].High > mx {
						mx = p.window[j].High
					}
				}
				return mx
			})
			_ = taObj.Set("lowest", func(period int) float64 {
				if len(p.window) < 2 {
					return p.last.Low
				}
				period = clampPeriod(period)
				end := len(p.window) - 1
				start := end - period
				if start < 0 {
					start = 0
				}
				mn := p.window[start].Low
				for j := start + 1; j < end; j++ {
					if p.window[j].Low < mn {
						mn = p.window[j].Low
					}
				}
				return mn
			})
			_ = taObj.Set("peakHigh", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				period = clampPeriod(period)
				start := len(p.window) - period
				if start < 0 {
					start = 0
				}
				mx := p.window[start].High
				for j := start + 1; j < len(p.window); j++ {
					if p.window[j].High > mx {
						mx = p.window[j].High
					}
				}
				return mx
			})
			_ = taObj.Set("troughLow", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				period = clampPeriod(period)
				start := len(p.window) - period
				if start < 0 {
					start = 0
				}
				mn := p.window[start].Low
				for j := start + 1; j < len(p.window); j++ {
					if p.window[j].Low < mn {
						mn = p.window[j].Low
					}
				}
				return mn
			})
			_ = taObj.Set("entropy", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.ShannonEntropy(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("fractalDim", func(period int) float64 {
				if len(p.closes) == 0 {
					return 1.5
				}
				return indicators.SevcikFractalDim(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("whaleFlow", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				return indicators.StealthWhaleFlow(p.window, clampPeriod(period))
			})
			_ = taObj.Set("skew", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.SemivarianceSkew(p.closes, clampPeriod(period))
			})
			_ = taObj.Set("downsideVol", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.DownsideVol(p.closes, clampPeriod(period), 252)
			})
			_ = taObj.Set("upsideVol", func(period int) float64 {
				if len(p.closes) == 0 {
					return 0
				}
				return indicators.UpsideVol(p.closes, clampPeriod(period), 252)
			})
			_ = taObj.Set("ofi", func(period int) float64 {
				if len(p.window) == 0 {
					return 0
				}
				return indicators.OrderFlowPressure(p.window, clampPeriod(period))
			})
			_ = taObj.Set("pocketPivot", func(period int) bool {
				n := len(p.window)
				if n < 3 {
					return false
				}
				period = clampPeriod(period)
				cur := p.last
				rng := math.Max(cur.High-cur.Low, 1e-9)
				clv := (cur.Close - cur.Low) / rng
				start := n - 1 - period
				if start < 0 {
					start = 0
				}
				maxDownVol := 0.0
				for j := start; j < n-1; j++ {
					if p.window[j].Close < p.window[j].Open && p.window[j].Volume > maxDownVol {
						maxDownVol = p.window[j].Volume
					}
				}
				return cur.Close > cur.Open && clv >= 0.52 && maxDownVol > 0 && cur.Volume > maxDownVol
			})
			_ = p.ctxObj.Set("ta", taObj)
			return p
		},
	}

	return func(bars []types.Bar, riskLevel int, currentPosWeight float64) (sig types.Signal, retErr error) {
		if len(bars) == 0 {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "无可用K线"}, nil
		}
		if timeoutStreak.Load() >= 2 {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "脚本连续超时已自动熔断（请检查是否存在死循环）"}, errors.New("脚本连续超时已自动熔断（请检查是否存在死循环）")
		}
		defer func() {
			if r := recover(); r != nil {
				retErr = fmt.Errorf("脚本执行触发安全拦截: %v", r)
				sig = types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: retErr.Error()}
			}
		}()

		raw := pool.Get()
		p, ok := raw.(*pooledJSVM)
		if !ok || p == nil {
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "JS 沙箱初始化失败"}, errors.New("JS 沙箱初始化失败")
		}

		// Limit exposed bar slice to last 220 bars so macro EMA120/140 filters warm up completely
		window := bars
		if len(window) > 220 {
			window = bars[len(bars)-220:]
		}
		p.window = window
		p.closes = indicators.Closes(window)
		p.last = window[len(window)-1]
		prev := p.last
		if len(window) >= 2 {
			prev = window[len(window)-2]
		}

		_ = p.ctxObj.Set("price", p.last.Close)
		_ = p.ctxObj.Set("open", p.last.Open)
		_ = p.ctxObj.Set("high", p.last.High)
		_ = p.ctxObj.Set("low", p.last.Low)
		_ = p.ctxObj.Set("volume", p.last.Volume)
		_ = p.ctxObj.Set("prevOpen", prev.Open)
		_ = p.ctxObj.Set("prevHigh", prev.High)
		_ = p.ctxObj.Set("prevLow", prev.Low)
		_ = p.ctxObj.Set("prevClose", prev.Close)
		_ = p.ctxObj.Set("barCount", len(bars))
		if needsCloses {
			_ = p.ctxObj.Set("closes", p.closes)
		}
		if needsBars {
			_ = p.ctxObj.Set("bars", p.window)
		}
		_ = p.ctxObj.Set("riskLevel", riskLevel)
		_ = p.ctxObj.Set("positionWeight", currentPosWeight)

		var timedOut atomic.Bool
		timer := time.AfterFunc(120*time.Millisecond, func() {
			timedOut.Store(true)
			p.vm.Interrupt("onBar execution exceeded 120ms safety budget")
		})
		resVal, err := p.fn(goja.Undefined(), p.ctxObj)
		stopped := timer.Stop()

		// Return VM to pool ONLY when execution succeeded cleanly and timer stopped before firing.
		if err != nil || !stopped {
			if timedOut.Load() || !stopped {
				timeoutStreak.Add(1)
				return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "脚本运行超时（>120ms）已被安全熔断"}, errors.New("JS 脚本运行超时（>120ms，可能存在死循环），已被安全熔断")
			}
			return types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "脚本异常: " + err.Error()}, fmt.Errorf("JS 脚本运行异常: %w", err)
		}
		timeoutStreak.Store(0)

		if resVal == nil || goja.IsUndefined(resVal) || goja.IsNull(resVal) {
			sig = types.Signal{Action: "HOLD", TargetWeight: currentPosWeight, Reason: "HOLD"}
		} else {
			obj := resVal.ToObject(p.vm)
			action := strings.ToUpper(strings.TrimSpace(getStr(obj, "action", "HOLD")))
			if action != "BUY" && action != "SELL" && action != "CLOSE" && action != "SHORT" {
				action = "HOLD"
			}
			weight := getFloat(obj, "weight", 0.5)
			if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < 0 {
				weight = 0
			}
			if weight > 0.95 {
				weight = 0.95
			}
			sig = types.Signal{
				Action:        action,
				TargetWeight:  weight,
				Confidence:    sanitizeScriptFloat(getFloat(obj, "confidence", 0.75), 0.75, 0.0, 1.0),
				StopLossPct:   sanitizeScriptFloat(getFloat(obj, "stopLossPct", 0.0), 0.0, 0.0, 0.35),
				TakeProfitPct: sanitizeScriptFloat(getFloat(obj, "takeProfitPct", 0.0), 0.0, 0.0, 2.0),
				Reason:        getStr(obj, "reason", "自定义脚本信号"),
			}
		}
		// Release slice refs before returning VM to pool to avoid pinning large backtest arrays
		p.window = nil
		p.closes = nil
		pool.Put(p)
		return sig, nil
	}
}

func sanitizeScriptFloat(v, def, minV, maxV float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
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
	if len(bars) == 0 {
		return types.Signal{Action: "HOLD", TargetWeight: posWeight, Reason: "K线数据为空，跳过本次Python脚本执行"}, nil
	}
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
	act := strings.ToUpper(strings.TrimSpace(parsed.Action))
	if act != "BUY" && act != "SELL" && act != "CLOSE" && act != "SHORT" {
		act = "HOLD"
	}
	return types.Signal{
		Action:        act,
		TargetWeight:  sanitizeScriptFloat(parsed.Weight, 0.0, 0.0, 0.95),
		Confidence:    sanitizeScriptFloat(parsed.Confidence, 0.75, 0.0, 1.0),
		StopLossPct:   sanitizeScriptFloat(parsed.StopLossPct, 0.0, 0.0, 0.35),
		TakeProfitPct: sanitizeScriptFloat(parsed.TakeProfitPct, 0.0, 0.0, 2.0),
		Reason:        parsed.Reason,
	}, nil
}

// DefaultScriptTemplates returns all market-tailored optimal-frequency JS & Python strategies.
func DefaultScriptTemplates() []types.CustomScript {
	return MarketTailoredScripts()
}

