package indicators

import (
	"math"

	"quantpulse/internal/types"
)

func safeNum(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func Closes(bars []types.Bar) []float64 {
	out := make([]float64, len(bars))
	for i, b := range bars {
		out[i] = b.Close
	}
	return out
}

func SMA(vals []float64, period int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	if n == 0 || period <= 0 {
		return out
	}
	var sum float64
	for i := 0; i < n; i++ {
		sum += vals[i]
		if i >= period {
			sum -= vals[i-period]
		}
		denom := period
		if i+1 < period {
			denom = i + 1
		}
		out[i] = safeNum(sum / float64(denom))
	}
	return out
}

func EMA(vals []float64, period int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	if n == 0 || period <= 0 {
		return out
	}
	k := 2.0 / float64(period+1)
	out[0] = vals[0]
	for i := 1; i < n; i++ {
		out[i] = safeNum(vals[i]*k + out[i-1]*(1.0-k))
	}
	return out
}

// RSI computes Wilder's smoothed Relative Strength Index in [0, 100].
func RSI(vals []float64, period int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	if n == 0 {
		return out
	}
	if period <= 1 {
		period = 14
	}
	out[0] = 50
	var avgGain, avgLoss float64
	for i := 1; i < n; i++ {
		diff := vals[i] - vals[i-1]
		gain, loss := 0.0, 0.0
		if diff > 0 {
			gain = diff
		} else {
			loss = -diff
		}
		if i <= period {
			avgGain += gain / float64(period)
			avgLoss += loss / float64(period)
		} else {
			avgGain = (avgGain*float64(period-1) + gain) / float64(period)
			avgLoss = (avgLoss*float64(period-1) + loss) / float64(period)
		}
		if avgLoss == 0 {
			if avgGain == 0 {
				out[i] = 50
			} else {
				out[i] = 100
			}
		} else {
			rs := avgGain / avgLoss
			out[i] = safeNum(100.0 - 100.0/(1.0+rs))
		}
	}
	return out
}

// MACD returns (macdLine, signalLine, histogram).
func MACD(vals []float64, fast, slow, signal int) ([]float64, []float64, []float64) {
	n := len(vals)
	ef := EMA(vals, fast)
	es := EMA(vals, slow)
	macd := make([]float64, n)
	for i := 0; i < n; i++ {
		macd[i] = safeNum(ef[i] - es[i])
	}
	sig := EMA(macd, signal)
	hist := make([]float64, n)
	for i := 0; i < n; i++ {
		hist[i] = safeNum(macd[i] - sig[i])
	}
	return macd, sig, hist
}

// ATR computes Wilder's Average True Range.
func ATR(bars []types.Bar, period int) []float64 {
	n := len(bars)
	out := make([]float64, n)
	if n == 0 {
		return out
	}
	if period <= 0 {
		period = 14
	}
	tr := make([]float64, n)
	tr[0] = math.Max(bars[0].High-bars[0].Low, 1e-8)
	for i := 1; i < n; i++ {
		hl := bars[i].High - bars[i].Low
		hc := math.Abs(bars[i].High - bars[i-1].Close)
		lc := math.Abs(bars[i].Low - bars[i-1].Close)
		tr[i] = math.Max(hl, math.Max(hc, lc))
	}
	var sum float64
	for i := 0; i < n; i++ {
		if i < period {
			sum += tr[i]
			out[i] = safeNum(sum / float64(i+1))
		} else {
			out[i] = safeNum((out[i-1]*float64(period-1) + tr[i]) / float64(period))
		}
	}
	return out
}

// BollingerBands returns (upper, mid, lower, bandwidth).
func BollingerBands(vals []float64, period int, mult float64) ([]float64, []float64, []float64, []float64) {
	n := len(vals)
	mid := SMA(vals, period)
	upper := make([]float64, n)
	lower := make([]float64, n)
	bw := make([]float64, n)
	for i := 0; i < n; i++ {
		start := i - period + 1
		if start < 0 {
			start = 0
		}
		cnt := float64(i - start + 1)
		var vsum float64
		for j := start; j <= i; j++ {
			d := vals[j] - mid[i]
			vsum += d * d
		}
		sd := math.Sqrt(vsum / cnt)
		upper[i] = safeNum(mid[i] + mult*sd)
		lower[i] = safeNum(mid[i] - mult*sd)
		if mid[i] > 0 {
			bw[i] = safeNum((upper[i] - lower[i]) / mid[i])
		}
	}
	return upper, mid, lower, bw
}

// KeltnerChannels returns (upper, mid, lower).
func KeltnerChannels(bars []types.Bar, period int, atrMult float64) ([]float64, []float64, []float64) {
	closes := Closes(bars)
	mid := EMA(closes, period)
	atr := ATR(bars, period)
	n := len(bars)
	upper := make([]float64, n)
	lower := make([]float64, n)
	for i := 0; i < n; i++ {
		upper[i] = safeNum(mid[i] + atrMult*atr[i])
		lower[i] = safeNum(mid[i] - atrMult*atr[i])
	}
	return upper, mid, lower
}

// DonchianChannels returns previous-N-bar high and low (excluding current bar to prevent lookahead bias!).
func DonchianChannels(bars []types.Bar, period int) ([]float64, []float64) {
	n := len(bars)
	hi := make([]float64, n)
	lo := make([]float64, n)
	if n == 0 {
		return hi, lo
	}
	hi[0] = bars[0].High
	lo[0] = bars[0].Low
	for i := 1; i < n; i++ {
		start := i - period
		if start < 0 {
			start = 0
		}
		mx := bars[start].High
		mn := bars[start].Low
		for j := start + 1; j < i; j++ {
			if bars[j].High > mx {
				mx = bars[j].High
			}
			if bars[j].Low < mn {
				mn = bars[j].Low
			}
		}
		hi[i] = mx
		lo[i] = mn
	}
	return hi, lo
}

// ADX returns Wilder's ADX trend strength (0..100), +DI, -DI.
func ADX(bars []types.Bar, period int) ([]float64, []float64, []float64) {
	n := len(bars)
	adx := make([]float64, n)
	pdi := make([]float64, n)
	mdi := make([]float64, n)
	if n < 2 {
		return adx, pdi, mdi
	}
	if period <= 0 {
		period = 14
	}
	var trS, pdmS, mdmS float64
	dx := make([]float64, n)
	for i := 1; i < n; i++ {
		up := bars[i].High - bars[i-1].High
		dn := bars[i-1].Low - bars[i].Low
		pdm, mdm := 0.0, 0.0
		if up > dn && up > 0 {
			pdm = up
		}
		if dn > up && dn > 0 {
			mdm = dn
		}
		hl := bars[i].High - bars[i].Low
		hc := math.Abs(bars[i].High - bars[i-1].Close)
		lc := math.Abs(bars[i].Low - bars[i-1].Close)
		tr := math.Max(hl, math.Max(hc, lc))

		if i <= period {
			trS += tr
			pdmS += pdm
			mdmS += mdm
		} else {
			trS = trS - trS/float64(period) + tr
			pdmS = pdmS - pdmS/float64(period) + pdm
			mdmS = mdmS - mdmS/float64(period) + mdm
		}
		if trS > 0 {
			pdi[i] = safeNum(100.0 * pdmS / trS)
			mdi[i] = safeNum(100.0 * mdmS / trS)
		}
		denom := pdi[i] + mdi[i]
		if denom > 0 {
			dx[i] = safeNum(100.0 * math.Abs(pdi[i]-mdi[i]) / denom)
		}
		if i == period {
			adx[i] = dx[i]
		} else if i > period {
			adx[i] = safeNum((adx[i-1]*float64(period-1) + dx[i]) / float64(period))
		}
	}
	return adx, pdi, mdi
}

// SuperTrend returns (trendLine, direction: +1 bull, -1 bear).
func SuperTrend(bars []types.Bar, period int, mult float64) ([]float64, []int) {
	n := len(bars)
	line := make([]float64, n)
	dir := make([]int, n)
	if n == 0 {
		return line, dir
	}
	atr := ATR(bars, period)
	upper := make([]float64, n)
	lower := make([]float64, n)
	for i := 0; i < n; i++ {
		hl2 := (bars[i].High + bars[i].Low) * 0.5
		basicUpper := hl2 + mult*atr[i]
		basicLower := hl2 - mult*atr[i]
		if i == 0 {
			upper[i] = basicUpper
			lower[i] = basicLower
			dir[i] = 1
			line[i] = lower[i]
			continue
		}
		if basicUpper < upper[i-1] || bars[i-1].Close > upper[i-1] {
			upper[i] = basicUpper
		} else {
			upper[i] = upper[i-1]
		}
		if basicLower > lower[i-1] || bars[i-1].Close < lower[i-1] {
			lower[i] = basicLower
		} else {
			lower[i] = lower[i-1]
		}
		if dir[i-1] == 1 {
			if bars[i].Close < lower[i] {
				dir[i] = -1
				line[i] = upper[i]
			} else {
				dir[i] = 1
				line[i] = lower[i]
			}
		} else {
			if bars[i].Close > upper[i] {
				dir[i] = 1
				line[i] = lower[i]
			} else {
				dir[i] = -1
				line[i] = upper[i]
			}
		}
	}
	return line, dir
}

// RollingVWAP computes volume-weighted average price over a rolling window.
func RollingVWAP(bars []types.Bar, window int) []float64 {
	n := len(bars)
	out := make([]float64, n)
	if n == 0 || window <= 0 {
		return out
	}
	for i := 0; i < n; i++ {
		start := i - window + 1
		if start < 0 {
			start = 0
		}
		var pv, vv float64
		for j := start; j <= i; j++ {
			tp := (bars[j].High + bars[j].Low + bars[j].Close) / 3.0
			v := bars[j].Volume
			if v <= 0 {
				v = 1
			}
			pv += tp * v
			vv += v
		}
		if vv > 0 {
			out[i] = safeNum(pv / vv)
		} else {
			out[i] = bars[i].Close
		}
	}
	return out
}

// KalmanFilter computes an adaptive 1D Kalman price equilibrium and innovation Z-score.
func KalmanFilter(vals []float64, processNoise, measurementNoise float64) ([]float64, []float64) {
	n := len(vals)
	est := make([]float64, n)
	zscore := make([]float64, n)
	if n == 0 {
		return est, zscore
	}
	if processNoise <= 0 {
		processNoise = 0.008
	}
	if measurementNoise <= 0 {
		measurementNoise = 0.12
	}
	x := vals[0]
	p := 1.0
	innovVar := 1e-4
	for i := 0; i < n; i++ {
		// Predict
		p = p + processNoise
		// Innovation
		y := vals[i] - x
		s := p + measurementNoise
		k := p / s
		x = x + k*y
		p = (1.0 - k) * p
		est[i] = safeNum(x)

		// Adaptive innovation variance (EWMA) for dimensionless Z-score
		if i == 0 {
			innovVar = math.Max(vals[0]*0.01, 1e-4)
			innovVar *= innovVar
		} else {
			innovVar = 0.92*innovVar + 0.08*y*y
		}
		sd := math.Sqrt(math.Max(innovVar, 1e-10))
		zscore[i] = safeNum(y / sd)
	}
	return est, zscore
}

// HurstExponent estimates local Hurst exponent on the trailing window via variance-ratio / R/S proxy:
// H > 0.55 => persistent trend; H < 0.45 => mean-reverting oscillation; H ~ 0.50 => random walk.
func HurstExponent(vals []float64, window int) float64 {
	n := len(vals)
	if window < 20 {
		window = 40
	}
	if n < window {
		return 0.5
	}
	seg := vals[n-window:]
	rets := make([]float64, len(seg)-1)
	var mean float64
	for i := 1; i < len(seg); i++ {
		if seg[i-1] > 0 {
			rets[i-1] = math.Log(seg[i] / seg[i-1])
		}
		mean += rets[i-1]
	}
	m := float64(len(rets))
	mean /= m
	var cum, maxC, minC, varSum float64
	for _, r := range rets {
		d := r - mean
		cum += d
		if cum > maxC {
			maxC = cum
		}
		if cum < minC {
			minC = cum
		}
		varSum += d * d
	}
	sd := math.Sqrt(varSum / m)
	if sd < 1e-10 {
		return 0.5
	}
	rs := (maxC - minC) / sd
	if rs <= 0 {
		return 0.5
	}
	h := math.Log(rs) / math.Log(m)
	if h < 0.1 {
		return 0.1
	}
	if h > 0.9 {
		return 0.9
	}
	return safeNum(h)
}

// KaufmanER computes Kaufman Efficiency Ratio in [0, 1] (1 = pure clean trend, 0 = pure chop).
func KaufmanER(vals []float64, period int) float64 {
	n := len(vals)
	if n <= period || period <= 0 {
		return 0.5
	}
	change := math.Abs(vals[n-1] - vals[n-1-period])
	var vol float64
	for i := n - period; i < n; i++ {
		vol += math.Abs(vals[i] - vals[i-1])
	}
	if vol < 1e-10 {
		return 0
	}
	return safeNum(math.Min(1.0, change/vol))
}

// AnnualizedVol computes realized annualized log-return volatility over trailing window.
func AnnualizedVol(vals []float64, window int, periodsPerYear float64) float64 {
	n := len(vals)
	if n < 3 {
		return 0.20
	}
	if window <= 1 || window >= n {
		window = n - 1
	}
	if periodsPerYear <= 0 {
		periodsPerYear = 252
	}
	rets := make([]float64, 0, window)
	var sum float64
	for i := n - window; i < n; i++ {
		if vals[i-1] > 0 && vals[i] > 0 {
			r := math.Log(vals[i] / vals[i-1])
			rets = append(rets, r)
			sum += r
		}
	}
	if len(rets) < 2 {
		return 0.20
	}
	mean := sum / float64(len(rets))
	var sq float64
	for _, r := range rets {
		d := r - mean
		sq += d * d
	}
	sd := math.Sqrt(sq / float64(len(rets)-1))
	return safeNum(sd * math.Sqrt(periodsPerYear))
}

// ZScore computes trailing Z-score of the latest value.
func ZScore(vals []float64, period int) float64 {
	n := len(vals)
	if n < 2 || period <= 1 {
		return 0
	}
	start := n - period
	if start < 0 {
		start = 0
	}
	seg := vals[start:]
	var sum float64
	for _, v := range seg {
		sum += v
	}
	mean := sum / float64(len(seg))
	var sq float64
	for _, v := range seg {
		d := v - mean
		sq += d * d
	}
	sd := math.Sqrt(sq / float64(len(seg)))
	if sd < 1e-10 {
		return 0
	}
	return safeNum((vals[n-1] - mean) / sd)
}

// OrderFlowPressure estimates bar-level institutional buying/selling pressure in [-1, +1] scaled by relative volume.
func OrderFlowPressure(bars []types.Bar, volWindow int) float64 {
	n := len(bars)
	if n == 0 {
		return 0
	}
	b := bars[n-1]
	rng := b.High - b.Low
	if rng < 1e-10 {
		return 0
	}
	// Close location value in [-1, +1]
	clv := ((b.Close - b.Low) - (b.High - b.Close)) / rng
	start := n - volWindow
	if start < 0 {
		start = 0
	}
	var avgVol float64
	for i := start; i < n; i++ {
		avgVol += bars[i].Volume
	}
	avgVol /= float64(n - start)
	relVol := 1.0
	if avgVol > 0 {
		relVol = math.Min(3.0, b.Volume/avgVol)
	}
	return safeNum(clv * relVol)
}

// FractionalKelly computes capped fractional Kelly position fraction.
func FractionalKelly(winProb, rewardRiskRatio, fraction float64) float64 {
	if rewardRiskRatio <= 0 || winProb <= 0 || winProb >= 1 {
		return 0.25
	}
	q := 1.0 - winProb
	fullKelly := (winProb*rewardRiskRatio - q) / rewardRiskRatio
	if fullKelly <= 0 {
		return 0.05
	}
	sized := fullKelly * fraction
	if sized > 0.95 {
		return 0.95
	}
	if sized < 0.05 {
		return 0.05
	}
	return safeNum(sized)
}

// WMA computes the linearly weighted moving average with weights 1..period.
func WMA(vals []float64, period int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	if n == 0 || period <= 0 {
		return out
	}
	for i := 0; i < n; i++ {
		start := i - period + 1
		if start < 0 {
			start = 0
		}
		var weightedSum, weightTotal float64
		w := 1.0
		for j := start; j <= i; j++ {
			weightedSum += vals[j] * w
			weightTotal += w
			w += 1.0
		}
		if weightTotal > 0 {
			out[i] = safeNum(weightedSum / weightTotal)
		}
	}
	return out
}

// HMA computes the Zero-Lag Hull Moving Average.
func HMA(vals []float64, period int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	if n == 0 || period <= 0 {
		return out
	}
	halfP := period / 2
	if halfP < 1 {
		halfP = 1
	}
	sqrtP := int(math.Round(math.Sqrt(float64(period))))
	if sqrtP < 1 {
		sqrtP = 1
	}
	half := WMA(vals, halfP)
	full := WMA(vals, period)
	diff := make([]float64, n)
	for i := 0; i < n; i++ {
		diff[i] = 2.0*half[i] - full[i]
	}
	return WMA(diff, sqrtP)
}

// ShannonEntropy computes normalized 5-bin return Shannon entropy in [0, 1] over trailing window.
func ShannonEntropy(vals []float64, window int) float64 {
	if window < 8 {
		window = 24
	}
	n := len(vals)
	if n < 6 {
		return 0.5
	}
	start := n - window
	if start < 1 {
		start = 1
	}
	rets := make([]float64, 0, n-start)
	var sum float64
	for i := start; i < n; i++ {
		if vals[i-1] > 0 && vals[i] > 0 {
			r := math.Log(vals[i] / vals[i-1])
			rets = append(rets, r)
			sum += r
		}
	}
	m := len(rets)
	if m < 4 {
		return 0.5
	}
	mean := sum / float64(m)
	var sq float64
	for _, r := range rets {
		d := r - mean
		sq += d * d
	}
	sd := math.Sqrt(sq / float64(m))
	if sd < 1e-10 {
		return 0.2
	}
	var bins [5]int
	for _, r := range rets {
		z := (r - mean) / sd
		switch {
		case z < -1.0:
			bins[0]++
		case z < -0.35:
			bins[1]++
		case z <= 0.35:
			bins[2]++
		case z <= 1.0:
			bins[3]++
		default:
			bins[4]++
		}
	}
	var h float64
	invM := 1.0 / float64(m)
	for _, c := range bins {
		if c > 0 {
			p := float64(c) * invM
			h -= p * math.Log(p)
		}
	}
	norm := h / math.Log(5.0)
	if norm < 0 {
		norm = 0
	}
	if norm > 1 {
		norm = 1
	}
	return safeNum(norm)
}

// SevcikFractalDim estimates path fractal dimension in [1.0, 2.0] over trailing window.
// Values closer to 1.0 indicate laminar trending flow; closer to 2.0 indicate noisy chop.
func SevcikFractalDim(vals []float64, window int) float64 {
	if window < 8 {
		window = 30
	}
	n := len(vals)
	if n < 4 {
		return 1.5
	}
	start := n - window
	if start < 0 {
		start = 0
	}
	seg := vals[start:]
	m := len(seg)
	if m < 3 {
		return 1.5
	}
	vMin, vMax := seg[0], seg[0]
	for _, v := range seg[1:] {
		if v < vMin {
			vMin = v
		}
		if v > vMax {
			vMax = v
		}
	}
	vRange := math.Max(vMax-vMin, 1e-10)
	invM := 1.0 / float64(m-1)
	var L float64
	prevY := (seg[0] - vMin) / vRange
	for j := 1; j < m; j++ {
		curY := (seg[j] - vMin) / vRange
		dy := curY - prevY
		L += math.Sqrt(invM*invM + dy*dy)
		prevY = curY
	}
	if L < 1.0 {
		L = 1.0
	}
	d := 1.0 + math.Log(L)/math.Log(2.0*float64(m-1))
	if d < 1.0 {
		return 1.0
	}
	if d > 2.0 {
		return 2.0
	}
	return safeNum(d)
}

// StealthWhaleFlow computes volume-weighted Close-Location-Value accumulation/distribution index in [-1, +1].
func StealthWhaleFlow(bars []types.Bar, window int) float64 {
	n := len(bars)
	if n == 0 {
		return 0
	}
	if window <= 0 {
		window = 16
	}
	start := n - window
	if start < 0 {
		start = 0
	}
	var num, den float64
	for j := start; j < n; j++ {
		b := bars[j]
		rng := math.Max(b.High-b.Low, 1e-9)
		clv := ((b.Close - b.Low) - (b.High - b.Close)) / rng
		v := b.Volume
		if v <= 0 {
			v = 1.0
		}
		num += clv * v
		den += v
	}
	if den <= 0 {
		return 0
	}
	res := num / den
	if res < -1.0 {
		return -1.0
	}
	if res > 1.0 {
		return 1.0
	}
	return safeNum(res)
}

// SemivarianceSkew computes upside-to-downside root-semivariance convexity ratio clamped to [0.1, 5.0].
func SemivarianceSkew(vals []float64, window int) float64 {
	if window < 5 {
		window = 20
	}
	n := len(vals)
	if n < 3 {
		return 1.0
	}
	start := n - window
	if start < 1 {
		start = 1
	}
	var upSq, dnSq float64
	for i := start; i < n; i++ {
		if vals[i-1] > 0 && vals[i] > 0 {
			r := math.Log(vals[i] / vals[i-1])
			if r > 0 {
				upSq += r * r
			} else if r < 0 {
				dnSq += r * r
			}
		}
	}
	ratio := math.Sqrt((upSq + 1e-9) / (dnSq + 1e-9))
	if ratio < 0.1 {
		return 0.1
	}
	if ratio > 5.0 {
		return 5.0
	}
	return safeNum(ratio)
}

// DownsideVol computes annualized root-mean-square negative log-return semivolatility over the trailing window.
// Safely floored at 0.06 so sizing never explodes during calm regimes.
func DownsideVol(vals []float64, window int, periodsPerYear float64) float64 {
	n := len(vals)
	if n < 3 {
		return 0.18
	}
	if window <= 1 || window >= n {
		window = n - 1
	}
	if periodsPerYear <= 0 {
		periodsPerYear = 252
	}
	var sumSq float64
	cnt := 0
	for i := n - window; i < n; i++ {
		if vals[i-1] > 0 && vals[i] > 0 {
			r := math.Log(vals[i] / vals[i-1])
			cnt++
			if r < 0 {
				sumSq += r * r
			}
		}
	}
	if cnt < 2 {
		return 0.18
	}
	dVol := math.Sqrt(sumSq/float64(cnt)) * math.Sqrt(periodsPerYear)
	if dVol < 0.06 {
		return 0.06
	}
	return safeNum(dVol)
}

// UpsideVol computes annualized root-mean-square positive log-return semivolatility over the trailing window.
// Safely floored at 0.06.
func UpsideVol(vals []float64, window int, periodsPerYear float64) float64 {
	n := len(vals)
	if n < 3 {
		return 0.18
	}
	if window <= 1 || window >= n {
		window = n - 1
	}
	if periodsPerYear <= 0 {
		periodsPerYear = 252
	}
	var sumSq float64
	cnt := 0
	for i := n - window; i < n; i++ {
		if vals[i-1] > 0 && vals[i] > 0 {
			r := math.Log(vals[i] / vals[i-1])
			cnt++
			if r > 0 {
				sumSq += r * r
			}
		}
	}
	if cnt < 2 {
		return 0.18
	}
	uVol := math.Sqrt(sumSq/float64(cnt)) * math.Sqrt(periodsPerYear)
	if uVol < 0.06 {
		return 0.06
	}
	return safeNum(uVol)
}
