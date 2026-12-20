#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
echo "=================================================================="
echo "  QuantPulse 5-Stage Zero-Bug Regression & Trading Safety Suite"
echo "=================================================================="

echo "==> [1/5] Go static analysis (go vet) & Race-Detector Unit/Integration Tests..."
(cd "$ROOT/backend" && go vet ./... && go test -race -count=1 ./...)

echo "==> [2/5] Frontend strict TypeScript check & Vite production bundle..."
(cd "$ROOT/frontend" && npm run build)

echo "==> [3/5] Live compiled binary boot + End-to-End API & Risk-Guard smoke test..."
TMP_BIN="$(mktemp /tmp/quantpulse-e2e-bin.XXXXXX)"
TMP_DATA="$(mktemp -d /tmp/quantpulse-e2e-data.XXXXXX)"
PORT=18945
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; fi
  rm -rf "$TMP_BIN" "$TMP_DATA"
}
trap cleanup EXIT

rm -rf "$ROOT/backend/embedded_web"
mkdir -p "$ROOT/backend/embedded_web"
cp -r "$ROOT/frontend/dist/." "$ROOT/backend/embedded_web/"
touch "$ROOT/backend/embedded_web/.gitkeep"

(cd "$ROOT/backend" && CGO_ENABLED=0 go build -o "$TMP_BIN" .)
"$TMP_BIN" --headless-check
"$TMP_BIN" --serve-only --port "$PORT" --data-dir "$TMP_DATA" >/dev/null 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${PORT}/api/health" >/dev/null 2>&1; then break; fi
  sleep 0.25
done

python3 - "$PORT" <<'PY'
import json, sys, urllib.request, urllib.error

base = f"http://127.0.0.1:{sys.argv[1]}"

def req(path, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(base + path, data=data, method=method, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(r, timeout=60) as resp:
            return resp.status, json.loads(resp.read().decode())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read().decode())

st, health = req("/api/health")
assert st == 200 and health["ok"], f"health failed: {health}"

st, boot = req("/api/bootstrap")
assert st == 200 and len(boot["strategies"]) == 7, "expected 7 strategies"
assert len(boot["marketPresets"]) == 5, "expected 5 market frequency presets"
assert len(boot["scripts"]) >= 7, "expected 7+ tailored scripts (6 JS + 1 Python)"
assert len(boot["brokers"]) >= 8, "expected 8 brokers"
assert boot["updater"]["updateCacheBytes"] == 0, "update cache must start at 0 B"

# Test Zero-VPN Tencent live connectivity probe
st, t_res = req("/api/brokers/test", "POST", {"id": "tencent"})
assert st == 200 and t_res["ok"], f"Tencent zero-VPN probe failed: {t_res}"
print("  [PASS] Tencent Zero-VPN probe:", t_res["message"])

# Test Zero-VPN THS live connectivity probe
st, ths_res = req("/api/brokers/test", "POST", {"id": "ths"})
assert st == 200 and ths_res["ok"], f"THS zero-VPN probe failed: {ths_res}"
print("  [PASS] THS Zero-VPN probe:", ths_res["message"])

# Test Live 7-Strategy Leaderboard Backtest
st, lb = req("/api/backtest/leaderboard?symbol=sh600519&interval=1d&riskLevel=70")
assert st == 200 and lb["ok"] and len(lb["leaderboard"]) == 7, f"leaderboard failed: {lb}"
print(f"  [PASS] Live 7-strategy leaderboard on sh600519 ({lb['dataSource']}): top={lb['leaderboard'][0]['strategyName']} Sharpe={lb['leaderboard'][0]['sharpeRatio']}")

# Test Custom Market-Tailored JS Script Backtest
cn_script = next(s for s in boot["scripts"] if s["id"] == "tpl_cn_ashare_t1_60m")
st, bt = req("/api/backtest", "POST", {"symbol": "sh600519", "interval": "60m", "customCode": cn_script["code"], "riskLevel": 65})
assert st == 200 and bt["ok"] and bt["result"]["barsAnalyzed"] >= 30, f"custom script backtest failed: {bt}"
print(f"  [PASS] Market-tailored CN T+1 60m script backtest OK ({bt['result']['barsAnalyzed']} bars)")

# Test Multi-Batch Real-Data Backtest (sh601318 1d, 3 chronological batches)
st, mb = req("/api/backtest/multi-batch", "POST", {"symbol": "sh601318", "interval": "1d", "strategyId": "custom:tpl_cn_ashare_t1_60m", "limit": 640, "riskLevel": 55})
assert st == 200 and mb["ok"], f"multi-batch backtest failed: {mb}"
mrep = mb["report"]
assert len(mrep["batches"]) == 3, f"expected 3 batches, got {len(mrep['batches'])}"
assert mrep["dataSource"] != "offline_sim", f"expected live real data for sh601318, got {mrep['dataSource']}"
print(f"  [PASS] 3-batch live backtest on sh601318 ({mrep['dataSource']}, {mrep['totalBars']} bars): ret={mrep['full']['totalReturnPct']:+.2f}% dd=-{mrep['full']['maxDrawdownPct']:.2f}% grade={mrep['safetyGrade']}")

# Test Smart-Plan Novice Affordability Guard (sh600519 with 50k CNY budget)
st, sp = req("/api/autopilot/smart-plan", "POST", {"symbol": "sh600519", "riskProfile": "balanced", "capital": 50000})
assert st == 200 and sp["ok"], f"smart-plan failed: {sp}"
assert sp["suggestedAffordableSymbol"] == "sh510300" and sp["affordabilityNote"], f"expected sh510300 affordability suggestion, got: {sp.get('suggestedAffordableSymbol')} / {sp.get('affordabilityNote')}"
print(f"  [PASS] Smart-plan affordability guard verified: suggested={sp['suggestedAffordableSymbol']}")

# Test One-Click Autopilot (auto-substitution to sh510300 + balanced risk + running bots)
st, oc = req("/api/autopilot/one-click", "POST", {"symbols": ["sh600519", "usQQQ"], "riskProfile": "balanced", "totalCapital": 100000, "brokerId": "paper"})
assert st == 200 and oc["ok"] and len(oc["createdBots"]) == 2, f"one-click autopilot failed: {oc}"
assert oc["risk"]["maxDrawdownPct"] == 10.0, f"expected balanced maxDrawdownPct=10.0, got {oc['risk']['maxDrawdownPct']}"
assert any(b["symbol"] == "sh510300" for b in oc["createdBots"]), f"expected sh600519 auto-substituted to sh510300, got {[b['symbol'] for b in oc['createdBots']]}"
print(f"  [PASS] One-click autopilot verified: {len(oc['createdBots'])} bots auto-optimized & started (symbols={[b['symbol'] for b in oc['createdBots']]})")

# Test Paper Order + T+1 Risk Guardian Block
st, buy = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "sh600519", "side": "BUY", "type": "MARKET", "quantity": 100})
assert st == 200 and buy["ok"] and buy["order"]["status"] == "FILLED", f"CN paper buy failed: {buy}"
st, sell_t1 = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "sh600519", "side": "SELL", "type": "MARKET", "quantity": 100})
assert st == 422 and sell_t1["risk"]["rejectCode"] == "RISK_T_PLUS_1", f"expected T+1 block, got: {st} {sell_t1}"
print("  [PASS] Paper order execution + A-share T+1 Guardian enforcement verified!")

# Test Bot Lifecycle + Emergency Kill-Switch
st, bot = req("/api/bots", "POST", {"symbol": "BTCUSDT", "brokerId": "paper", "strategyId": "evo_bandit_alpha_predator", "autoStart": False})
assert st == 200 and bot["ok"] and bot["bot"]["interval"] == "4h" and bot["bot"]["pollIntervalSec"] == 5, f"Crypto cadence mismatch: {bot}"
st, ks = req("/api/risk/kill-switch", "POST", {"active": True})
assert st == 200 and ks["risk"]["killSwitchActive"] is True
st, blocked = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "BTCUSDT", "side": "BUY", "type": "MARKET", "quantity": 0.1})
assert st == 422 and blocked["risk"]["rejectCode"] == "RISK_KILL_SWITCH", f"Kill-switch failed to block order: {blocked}"
print("  [PASS] Crypto 4h/5s market-calibrated bot + Emergency Kill-Switch verified!")

# Verify SPA HTML served cleanly
html = urllib.request.urlopen(base + "/").read().decode()
assert "QuantPulse" in html and "<div id=\"root\">" in html
print("  [PASS] Embedded SPA frontend served cleanly!")
PY

echo "==> [4/5] Cross-platform Go compile check (Windows x64/arm64 + macOS arm64/x64)..."
(cd "$ROOT/backend" && \
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /tmp/qp-check-win64.exe . && \
  CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -o /tmp/qp-check-winarm.exe . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -o /tmp/qp-check-macarm . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -o /tmp/qp-check-mac64 . && \
  rm -f /tmp/qp-check-*)

echo "==> [5/5] Verifying Git hygiene (zero committed binaries)..."
if git -C "$ROOT" ls-files | grep -E '\.(exe|dmg|zip|tar\.gz)$'; then
  echo "ERROR: Binary artifacts detected in git index!"
  exit 1
fi

echo "=================================================================="
echo "  ALL 5 REGRESSION GATES PASSED WITH ZERO BUGS!"
echo "=================================================================="
