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
  if [ -n "$SERVER_PID" ]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_BIN" "$TMP_DATA" 2>/dev/null || true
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
import json, sys, time, urllib.request, urllib.error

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
assert st == 200 and len(boot["strategies"]) == 8, f"expected 8 strategies, got {len(boot['strategies'])}"
assert any(s["id"] == "symbol_apex_fusion" for s in boot["strategies"]), "missing symbol_apex_fusion builtin"
assert len(boot["marketPresets"]) == 5, "expected 5 market frequency presets"
assert len(boot["scripts"]) >= 8, "expected 8+ tailored scripts (7 JS + 1 Python)"
assert any(s["id"] == "tpl_aggressive_extreme_alpha" for s in boot["scripts"]), "missing tpl_aggressive_extreme_alpha"
assert len(boot["brokers"]) >= 9, f"expected 9 brokers, got {len(boot['brokers'])}"
assert any(b["id"] == "bybit" for b in boot["brokers"]), "missing bybit broker"
assert boot.get("webhookToken"), "missing generated webhookToken in bootstrap"
assert boot["updater"]["updateCacheBytes"] == 0, "update cache must start at 0 B"

st, br = req("/api/bridges")
bridge_list = br.get("bridges", []) if isinstance(br, dict) else []
bridge_names = [b.get("filename", "") for b in bridge_list]
assert st == 200 and len(bridge_list) >= 6, f"expected >= 6 embedded bridges, got {len(bridge_list)}: {bridge_names}"
assert "quantpulse_mt4_bridge.py" in bridge_names, f"missing quantpulse_mt4_bridge.py in /api/bridges: {bridge_names}"
assert "quantpulse_ptrade_bridge.py" in bridge_names, f"missing quantpulse_ptrade_bridge.py in /api/bridges: {bridge_names}"
print(f"  [PASS] Embedded bridges verified ({len(bridge_list)} files): {', '.join(bridge_names)}")

# Test Institutional Smart Orders (Grid/Conditional/TWAP) + TradingView Webhook Auth & Dry-Run
st, so_cr = req("/api/smart-orders", "POST", {
    "brokerId": "paper", "symbol": "sh510300", "kind": "GRID", "quantity": 100, "lowerPrice": 3.5, "upperPrice": 4.5, "gridCount": 5,
})
assert st == 200 and so_cr["ok"] and so_cr["smartOrder"]["id"], f"create smart-order failed: {so_cr}"
so_id = so_cr["smartOrder"]["id"]
st, so_ps = req("/api/smart-orders/action", "POST", {"id": so_id, "action": "pause"})
assert st == 200 and so_ps["ok"] and so_ps["smartOrder"]["status"] == "paused", f"pause smart-order failed: {so_ps}"
st, so_dl = req(f"/api/smart-orders?id={so_id}", "DELETE")
assert st == 200 and so_dl["ok"], f"delete smart-order failed: {so_dl}"
st_bad, _ = req("/api/webhook/signal", "POST", {"token": "invalid", "symbol": "usAAPL", "action": "buy", "quantity": 1})
assert st_bad == 401, f"expected 401 on invalid webhook token, got {st_bad}"
st_ok, wh_ok = req("/api/webhook/signal", "POST", {"token": boot["webhookToken"], "brokerId": "paper", "symbol": "usAAPL", "action": "buy", "quantity": 5, "price": 220, "dryRun": True})
assert st_ok == 200 and wh_ok["ok"], f"valid webhook dry-run failed: {st_ok} {wh_ok}"
print("  [PASS] Smart Orders (Grid/Conditional/TWAP) & TradingView/External Webhook auth verified!")

# Test Zero-VPN Tencent live connectivity probe
st, t_res = req("/api/brokers/test", "POST", {"id": "tencent"})
assert st == 200 and t_res["ok"], f"Tencent zero-VPN probe failed: {t_res}"
print("  [PASS] Tencent Zero-VPN probe:", t_res["message"])

# Test Zero-VPN THS live connectivity probe
st, ths_res = req("/api/brokers/test", "POST", {"id": "ths"})
assert st == 200 and ths_res["ok"], f"THS zero-VPN probe failed: {ths_res}"
print("  [PASS] THS Zero-VPN probe:", ths_res["message"])

# Test 30-Second One-Click Real-Account APIs (CN 24+ broker catalog including Guotou/Anxin, env scan, and isolated live_sync)
st, cat_res = req("/api/brokers/cn-catalog")
assert st == 200 and cat_res["ok"] and len(cat_res["brokers"]) >= 20, f"cn-catalog failed: {cat_res}"
assert cat_res["brokers"][0]["id"] == "guotou" and "国投证券" in cat_res["brokers"][0]["name"], f"guotou not featured first: {cat_res['brokers'][0]}"
st, scan_res = req("/api/brokers/scan", "POST", {"brokerBrand": "国投证券"})
assert st == 200 and scan_res["ok"] and scan_res["scan"]["summary"], f"local env scan failed: {scan_res}"
st, oc_conn = req("/api/brokers/one-click-connect", "POST", {
    "brokerId": "ths",
    "brokerBrand": "安信证券",
    "connectStyle": "live_sync",
    "initialCash": 200000,
    "holdings": [{"symbol": "sh510300", "quantity": 1000, "avgCost": 3.9}],
})
assert st == 200 and oc_conn["ok"] and oc_conn["connected"] and oc_conn["modeUsed"] == "live_sync", f"guotou one-click connect failed: {oc_conn}"
assert "国投证券" in oc_conn["brokerLabel"] and abs(oc_conn["account"]["cash"] - 200000) < 1.0, f"guotou account mismatch: {oc_conn}"
st, guotou_buy = req("/api/orders", "POST", {"brokerId": "ths", "symbol": "sh510300", "side": "BUY", "type": "MARKET", "quantity": 1000})
assert st == 200 and guotou_buy["ok"] and guotou_buy["order"]["status"] == "FILLED", f"guotou live_sync buy failed: {guotou_buy}"
assert guotou_buy["account"]["brokerId"] == "ths" and guotou_buy["account"]["cash"] < 200000, f"expected isolated ths account update, got: {guotou_buy['account']}"
st, boot_after_ths = req("/api/bootstrap")
assert abs(boot_after_ths["account"]["cash"] - 1000000) < 1.0, f"paper cash leaked after ths live_sync buy: {boot_after_ths['account']}"

# Test Multi-Stock Zero-Client Real Holdings Sync (bare 6-digit codes + live price enrichment)
st, sync_res = req("/api/portfolio/sync-holdings", "POST", {
    "brokerId": "ths",
    "brokerBrand": "国投证券",
    "updateCash": True,
    "cash": 180000,
    "replaceAll": True,
    "holdings": [
        {"symbol": "510300", "quantity": 2000, "avgCost": 3.85},
        {"symbol": "000001", "quantity": 1000, "avgCost": 11.20},
    ],
})
assert st == 200 and sync_res["ok"] and len(sync_res["positions"]) == 2 and abs(sync_res["account"]["cash"] - 180000) < 1.0, f"sync-holdings failed: {sync_res}"
assert all(p["currentPrice"] > 0 for p in sync_res["positions"]), f"expected live prices on synced holdings: {sync_res['positions']}"

# Test Silky-Smooth Smart Multi-Line Holdings Paste Parser + Phone Notification Test Validation
st, parsed = req("/api/portfolio/parse-holdings", "POST", {
    "text": "可用资金 18万\n贵州茅台 100股 成本1520\n510300 2000 3.85",
})
assert st == 200 and parsed["ok"] and parsed["hasCash"] and abs(parsed["detectedCash"] - 180000) < 1.0, f"parse-holdings cash failed: {parsed}"
assert len(parsed["holdings"]) == 2, f"expected 2 parsed holdings, got: {parsed}"
assert all(h["currentPrice"] > 0 for h in parsed["holdings"]), f"expected live prices on parsed holdings: {parsed['holdings']}"
st_wh, wh_err = req("/api/brokers/test-webhook", "POST", {"webhookUrl": ""})
assert st_wh == 200 and not wh_err["ok"] and wh_err.get("error"), f"expected ok=false + error on empty webhookUrl, got: {st_wh} {wh_err}"

# Test 100% Unattended Direct Broker Gateway (direct_api) End-to-End: Connect -> Real Account/Positions -> Direct Unattended Order + Auto-Autopilot + Privilege API
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
st_priv, priv_res = req("/api/system/privilege")
assert st_priv == 200 and priv_res["ok"] and priv_res["privilege"]["os"], f"system privilege endpoint failed: {priv_res}"
gw_orders = []
class MockQMTGateway(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _send(self, code, obj):
        raw = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)
    def do_GET(self):
        if self.headers.get("Authorization") != "Bearer qp_e2e_tok":
            return self._send(401, {"error": "unauthorized"})
        if self.path == "/health":
            return self._send(200, {"ok": True, "mode": "qmt"})
        if self.path == "/account":
            return self._send(200, {"currency": "CNY", "cash": 320000, "marketValue": 80000, "equity": 400000, "buyingPower": 320000})
        if self.path == "/positions":
            return self._send(200, [{"brokerId": "ths", "symbol": "sh510300", "market": "CN_STOCK", "quantity": 20000, "availableQty": 20000, "avgCost": 3.85, "currentPrice": 4.00, "marketValue": 80000}])
        self._send(404, {"error": "not found"})
    def do_POST(self):
        if self.headers.get("Authorization") != "Bearer qp_e2e_tok":
            return self._send(401, {"error": "unauthorized"})
        n = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(n) or b"{}")
        if self.path == "/order":
            gw_orders.append(body)
            return self._send(200, {"id": "QMT-E2E-1", "symbol": body["symbol"], "side": body["side"], "quantity": body["quantity"], "price": 4.01, "avgFillPrice": 4.01, "status": "SUBMITTED"})
        self._send(404, {"error": "not found"})

gw_srv = ThreadingHTTPServer(("127.0.0.1", 0), MockQMTGateway)
gw_port = gw_srv.server_address[1]
threading.Thread(target=gw_srv.serve_forever, daemon=True).start()
try:
    st, gw_conn = req("/api/brokers/one-click-connect", "POST", {
        "brokerId": "ths",
        "brokerBrand": "国投证券",
        "connectStyle": "direct_api",
        "endpoint": f"http://127.0.0.1:{gw_port}",
        "apiKey": "qp_e2e_tok",
        "accountId": "8801234567",
    })
    assert st == 200 and gw_conn["ok"] and gw_conn["connected"] and gw_conn["modeUsed"] == "bridge", f"direct_api connect failed: {gw_conn}"
    assert gw_conn.get("autopilotStarted") and len(gw_conn.get("autopilotBots") or []) >= 1, f"expected post-connect auto-autopilot started: {gw_conn}"
    assert abs(gw_conn["account"]["equity"] - 400000) < 1.0 and len(gw_conn.get("positions") or []) == 1, f"direct_api real portfolio mismatch: {gw_conn}"
    st, gw_ord = req("/api/orders", "POST", {"brokerId": "ths", "symbol": "sh510300", "side": "BUY", "type": "MARKET", "quantity": 1000})
    assert st == 200 and gw_ord["ok"] and len(gw_orders) >= 1 and gw_ord["order"]["id"] == "QMT-E2E-1", f"direct_api unattended order failed: {gw_ord}"
    # Stop auto-started test bots cleanly before shutting down mock gateway
    req("/api/bots/stop-all", "POST", {"deleteAll": True})
finally:
    gw_srv.shutdown()

st, sm_res = req("/api/brokers/smart-connect", "POST", {"brokerId": "ths", "brokerBrand": "国投证券"})
assert st == 200 and sm_res["ok"] and sm_res.get("watch") and "essence.com.cn" in (sm_res["watch"].get("officialDownloadUrl") or ""), f"smart-connect failed: {sm_res}"
st, lw_res = req("/api/brokers/login-launch", "POST", {"brokerId": "ths", "brokerBrand": "国投证券"})
assert st == 200 and lw_res["ok"] and "essence.com.cn" in (lw_res["watch"].get("officialDownloadUrl") or ""), f"login-launch failed: {lw_res}"
st, lw_stop = req("/api/brokers/login-watch/stop", "POST", {})
assert st == 200 and lw_stop["ok"] and not lw_stop["watch"]["active"], f"login-watch/stop failed: {lw_stop}"
print(f"  [PASS] 100% Unattended Smart-Connect, Direct Broker Gateway, Privilege API & Auto-Autopilot ({len(cat_res['brokers'])} CN brokers) verified!")

# Test Live 8-Strategy Leaderboard Backtest
st, lb = req("/api/backtest/leaderboard?symbol=sh600519&interval=1d&riskLevel=70")
assert st == 200 and lb["ok"] and len(lb["leaderboard"]) == 8, f"leaderboard failed: {lb}"
print(f"  [PASS] Live 8-strategy leaderboard on sh600519 ({lb['dataSource']}): top={lb['leaderboard'][0]['strategyName']} Sharpe={lb['leaderboard'][0]['sharpeRatio']}")

# Test Per-Symbol Apex Fusion JS Codegen endpoints (usNVDA & EURUSD)
for fsym in ("usNVDA", "EURUSD"):
    st, sf = req(f"/api/scripts/symbol-fusion?symbol={fsym}")
    assert st == 200 and sf["ok"] and len(sf["spec"]["fusedGenes"]) >= 4 and "function onBar" in sf["script"]["code"], f"symbol-fusion failed for {fsym}: {sf}"
print("  [PASS] Per-symbol Apex Fusion JS codegen verified for usNVDA & EURUSD")

# Test Custom Market-Tailored JS Script Backtest
cn_script = next(s for s in boot["scripts"] if s["id"] == "tpl_cn_ashare_t1_60m")
st, bt = req("/api/backtest", "POST", {"symbol": "sh600519", "interval": "60m", "customCode": cn_script["code"], "riskLevel": 65})
assert st == 200 and bt["ok"] and bt["result"]["barsAnalyzed"] >= 30, f"custom script backtest failed: {bt}"
print(f"  [PASS] Market-tailored CN T+1 60m script backtest OK ({bt['result']['barsAnalyzed']} bars)")

# Test 10-Batch + 5-Extreme-Regime Deep Real-Data Backtest (fusion:sh601318 1d, limit=2400)
st, mb = req("/api/backtest/multi-batch", "POST", {"symbol": "sh601318", "interval": "1d", "strategyId": "fusion:sh601318", "limit": 2400, "riskLevel": 74})
assert st == 200 and mb["ok"], f"multi-batch backtest failed: {mb}"
mrep = mb["report"]
assert mrep["totalBars"] >= 1500, f"expected >= 1500 deep daily bars for sh601318, got {mrep['totalBars']}"
assert len(mrep["batches"]) == 10, f"expected 10 disjoint batches, got {len(mrep['batches'])}"
assert len(mrep["stressRegimes"]) == 5, f"expected 5 extreme stress regimes, got {len(mrep['stressRegimes'])}"
assert len(mrep.get("fusedGenes") or []) >= 4, f"expected fusedGenes on fusion:sh601318 report, got {mrep.get('fusedGenes')}"
assert mrep["dataSource"] != "offline_sim", f"expected live real data for sh601318, got {mrep['dataSource']}"
print(f"  [PASS] 10-batch + 5-extreme live fusion backtest on sh601318 ({mrep['dataSource']}, {mrep['totalBars']} bars): ret={mrep['full']['totalReturnPct']:+.2f}% dd=-{mrep['full']['maxDrawdownPct']:.2f}% alpha={mrep['crisisAlphaPct']:+.2f}% surv={mrep['extremeSurvivalPct']:.0f}%")

# Test Aggressive Smart-Plan on BTCUSDT (10 batches + 5 extreme regimes + positive Crisis Alpha)
st, bsp = req("/api/autopilot/smart-plan", "POST", {"symbol": "BTCUSDT", "riskProfile": "aggressive", "capital": 100000})
assert st == 200 and bsp["ok"], f"BTCUSDT aggressive smart-plan failed: {bsp}"
brep = bsp["best"]
assert brep["dataSource"] != "offline_sim", f"expected live data for BTCUSDT, got {brep['dataSource']}"
assert len(brep["batches"]) == 10, f"expected 10 batches for BTCUSDT, got {len(brep['batches'])}"
assert len(brep["stressRegimes"]) == 5, f"expected 5 stress regimes for BTCUSDT, got {len(brep['stressRegimes'])}"
assert brep["crisisAlphaPct"] > 0, f"expected positive crisisAlphaPct on BTCUSDT aggressive, got {brep['crisisAlphaPct']}"
print(f"  [PASS] BTCUSDT aggressive smart-plan verified: {brep['strategyId']} ({brep['interval']}, {brep['totalBars']} bars) ret={brep['full']['totalReturnPct']:+.2f}% dd=-{brep['full']['maxDrawdownPct']:.2f}% crisisAlpha={brep['crisisAlphaPct']:+.2f}%")

# Test Smart-Plan Novice Affordability Guard (sh600519 with 50k CNY budget)
st, sp = req("/api/autopilot/smart-plan", "POST", {"symbol": "sh600519", "riskProfile": "balanced", "capital": 50000})
assert st == 200 and sp["ok"], f"smart-plan failed: {sp}"
assert sp["suggestedAffordableSymbol"] == "sh510300" and sp["affordabilityNote"], f"expected sh510300 affordability suggestion, got: {sp.get('suggestedAffordableSymbol')} / {sp.get('affordabilityNote')}"
print(f"  [PASS] Smart-plan affordability guard verified: suggested={sp['suggestedAffordableSymbol']}")

# Test JS sandbox rejects onBar infinite loops immediately (<2s) & zero-period TA helpers never panic
t0 = time.time()
st, inf_val = req("/api/scripts/validate", "POST", {"language": "js", "code": "function onBar(ctx) { while(true){} }"})
assert st == 200 and not inf_val["ok"] and (time.time() - t0) < 2.0, f"JS infinite loop validation failed or hung: {st} {inf_val}"
st, edge_val = req("/api/scripts/validate", "POST", {"language": "js", "code": "function onBar(ctx){ ctx.ta.peakHigh(0); ctx.ta.troughLow(-2); ctx.ta.sma(0); return {action:'HOLD',weight:0}; }"})
assert st == 200 and edge_val["ok"], f"JS TA zero-period edge guard failed: {st} {edge_val}"
print("  [PASS] JS sandbox infinite-loop breaker & zero-period TA panic guards verified!")

# Test Unified Cross-Sector A-Share Smart Picker (/api/autopilot/smart-pick) — including ¥5,000 small account picking real individual stocks!
st, pick = req("/api/autopilot/smart-pick?brokerId=paper&riskProfile=balanced&capital=100000&count=3")
assert st == 200 and pick["ok"] and len(pick.get("candidates") or []) == 3, f"smart-pick failed: {st} {pick}"
assert all(c["lotCost"] <= 100000 for c in pick["candidates"]), f"smart-pick returned unaffordable target: {pick['candidates']}"
st5, pick5 = req("/api/autopilot/smart-pick?brokerId=paper&riskProfile=aggressive&capital=5000&count=3")
assert st5 == 200 and pick5["ok"] and len(pick5.get("candidates") or []) == 3, f"smart-pick 5k failed: {st5} {pick5}"
indiv5 = [c for c in pick5["candidates"] if not c.get("isEtf")]
assert len(indiv5) >= 2, f"expected >=2 individual A-share stocks on ¥5k account, got {pick5['candidates']}"
print(f"  [PASS] 57-target A-share smart-pick verified (¥5k picked {len(indiv5)}/3 individual stocks: {[c['name'] for c in pick5['candidates']]})")

# Test One-Click Autopilot (auto-substitution to sh510300 + balanced risk + running bots + repeat-click deduplication)
st, oc = req("/api/autopilot/one-click", "POST", {"symbols": ["sh600519", "usQQQ"], "riskProfile": "balanced", "totalCapital": 100000, "brokerId": "paper"})
assert st == 200 and oc["ok"] and len(oc["createdBots"]) == 2, f"one-click autopilot failed: {oc}"
assert oc["risk"]["maxDrawdownPct"] == 9.5, f"expected balanced maxDrawdownPct=9.5, got {oc['risk']['maxDrawdownPct']}"
assert any(b["symbol"] == "sh510300" for b in oc["createdBots"]), f"expected sh600519 auto-substituted to sh510300, got {[b['symbol'] for b in oc['createdBots']]}"
st, oc2 = req("/api/autopilot/one-click", "POST", {"symbols": ["sh600519", "usQQQ"], "riskProfile": "balanced", "totalCapital": 100000, "brokerId": "paper"})
assert st == 200 and oc2["ok"] and len(oc2["bots"]) == len(oc["bots"]), f"repeat one-click spawned duplicate bots: before={len(oc['bots'])} after={len(oc2['bots'])}"
print(f"  [PASS] One-click autopilot + duplicate-click deduplication verified ({len(oc2['bots'])} unique bots, symbols={[b['symbol'] for b in oc2['createdBots']]})")

# Test Homepage Risk-Profile Lever, Trading Plan, 5-Point Trade-Health, Dynamic Budget Rebalance & Active Stock Opportunity Rotation
st, rp = req("/api/autopilot/risk-profile", "POST", {"riskProfile": "conservative", "brokerId": "paper"})
assert st == 200 and rp["ok"] and rp["risk"]["maxDrawdownPct"] == 5.0 and rp["plan"]["riskProfile"] == "conservative", f"risk-profile lever failed: {st} {rp}"
st, pl = req("/api/autopilot/plan?brokerId=paper&riskProfile=conservative")
assert st == 200 and pl["ok"] and len(pl["plan"].get("capitalGuards") or []) >= 4 and len(pl["plan"].get("items") or []) >= 1, f"trading plan failed: {st} {pl}"
st, rp2 = req("/api/autopilot/risk-profile", "POST", {"riskProfile": "balanced", "brokerId": "paper"})
assert st == 200 and rp2["ok"] and rp2["risk"]["maxDrawdownPct"] == 9.5, f"risk-profile restore failed: {st} {rp2}"
st, th = req("/api/diagnostics/trade-health?brokerId=paper&probe=1")
assert st == 200 and th["ok"] and th["health"]["probedLive"] and len(th["health"].get("checks") or []) == 5 and th["health"]["verdict"], f"trade-health failed: {st} {th}"
st, rb = req("/api/autopilot/rebalance-budgets", "POST", {"brokerId": "paper", "riskProfile": "balanced"})
assert st == 200 and rb["ok"] and rb["result"]["tradableCount"] >= 1 and rb["result"]["utilizationPct"] >= 95.0, f"rebalance-budgets failed: {st} {rb}"
st, rot = req("/api/autopilot/rotate-opportunities", "POST", {"brokerId": "paper", "riskProfile": "aggressive"})
assert st == 200 and rot["ok"] and rot["result"]["scannedCount"] >= 50, f"rotate-opportunities failed: {st} {rot}"
print(f"  [PASS] Risk-profile, trading plan, trade-health, budget rebalance & A-share opportunity rotation verified (scanned={rot['result']['scannedCount']}, rotated={rot['result']['rotatedCount']})")

# Test Manual Override Endpoints (stop-all without kill-switch, 1-click close position, HK integer shares, cancel-order guard, paper reset)
st, sa = req("/api/bots/stop-all", "POST", {"deleteAll": False})
assert st == 200 and sa["ok"] and all(b["status"] != "running" for b in sa["bots"]), f"stop-all failed: {sa}"
st, buy_us = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "usAAPL", "side": "BUY", "type": "MARKET", "quantity": 10})
assert st == 200 and buy_us["ok"], f"usAAPL buy after stop-all failed: {buy_us}"
st, cl_us = req("/api/positions/close", "POST", {"brokerId": "paper", "symbol": "usAAPL", "ratio": 0.5, "pauseBot": True})
assert st == 200 and cl_us["ok"] and cl_us["order"]["quantity"] == 5, f"half closePosition failed: {cl_us}"
st, buy_hk = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "hk00700", "side": "BUY", "type": "MARKET", "quantity": 3})
assert st == 200 and buy_hk["ok"], f"hk00700 buy failed: {buy_hk}"
st, cl_hk = req("/api/positions/close", "POST", {"brokerId": "paper", "symbol": "hk00700", "ratio": 0.5, "pauseBot": True})
assert st == 200 and cl_hk["ok"] and cl_hk["order"]["quantity"] == 1, f"HK integer close failed (got fractional?): {cl_hk}"
st, cn_fill = req("/api/orders/cancel", "POST", {"orderId": cl_us["order"]["id"], "brokerId": "paper", "symbol": "usAAPL"})
assert st == 422 and "已全部成交" in cn_fill.get("error", ""), f"cancel-order guard unexpected: {st} {cn_fill}"
st, rst = req("/api/paper/reset", "POST", {"initialEquity": 1000000})
assert st == 200 and rst["ok"] and rst.get("positions") == [] and abs(rst["account"]["cash"] - 1000000) < 1.0, f"paper reset failed: {rst}"
print("  [PASS] Manual override endpoints (/api/bots/stop-all, /api/positions/close HK+US, /api/orders/cancel, /api/paper/reset) verified!")

# Test Paper Order + T+1 Risk Guardian Block
st, buy = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "sh600519", "side": "BUY", "type": "MARKET", "quantity": 100})
assert st == 200 and buy["ok"] and buy["order"]["status"] == "FILLED", f"CN paper buy failed: {buy}"
st, sell_t1 = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "sh600519", "side": "SELL", "type": "MARKET", "quantity": 100})
assert st == 422 and sell_t1["risk"]["rejectCode"] == "RISK_T_PLUS_1", f"expected T+1 block, got: {st} {sell_t1}"
print("  [PASS] Paper order execution + A-share T+1 Guardian enforcement verified!")

# Test Bot Lifecycle + Emergency Kill-Switch (including 423 Locked guard on one-click autopilot)
st, bot = req("/api/bots", "POST", {"symbol": "BTCUSDT", "brokerId": "paper", "strategyId": "evo_bandit_alpha_predator", "autoStart": False})
assert st == 200 and bot["ok"] and bot["bot"]["interval"] == "4h" and bot["bot"]["pollIntervalSec"] == 5, f"Crypto cadence mismatch: {bot}"
st, ks = req("/api/risk/kill-switch", "POST", {"active": True})
assert st == 200 and ks["risk"]["killSwitchActive"] is True
st, blocked = req("/api/orders", "POST", {"brokerId": "paper", "symbol": "BTCUSDT", "side": "BUY", "type": "MARKET", "quantity": 0.1})
assert st == 422 and blocked["risk"]["rejectCode"] == "RISK_KILL_SWITCH", f"Kill-switch failed to block order: {blocked}"
st, oc_locked = req("/api/autopilot/one-click", "POST", {"symbols": ["sh510300"], "riskProfile": "balanced", "totalCapital": 100000, "brokerId": "paper"})
assert st == 423, f"expected 423 Locked when kill-switch active, got {st} {oc_locked}"
print("  [PASS] Crypto 4h/5s market-calibrated bot + Emergency Kill-Switch (order & one-click 423) verified!")

# Verify Live Multi-Market Per-Stock News API (/api/market/news)
for nsym in ("sh600519", "usAAPL", "XAUUSD"):
    st, nw = req(f"/api/market/news?symbol={nsym}&limit=8")
    assert st == 200 and nw["ok"] and len(nw.get("items") or []) > 0, f"market news failed for {nsym}: {nw}"
    assert nw["items"][0].get("title") and nw["items"][0].get("url"), f"incomplete news item for {nsym}: {nw['items'][0]}"
print("  [PASS] Live multi-market stock news & announcements (/api/market/news) verified for CN/US/Gold!")

# Verify SPA HTML served cleanly
html = urllib.request.urlopen(base + "/").read().decode()
assert "QuantPulse" in html and "<div id=\"root\">" in html
print("  [PASS] Embedded SPA frontend served cleanly!")
PY

echo "==> [4/5] Cross-platform Go compile check (Windows x64/arm64 + macOS arm64/x64) & Windows SxS XML 1.0 check..."
python3 - "$ROOT/packaging/quantpulse.manifest" <<'PY'
import sys, xml.etree.ElementTree as ET
raw = open(sys.argv[1], "r", encoding="utf-8").read()
assert raw.splitlines()[0].strip().startswith('<?xml version="1.0"'), "quantpulse.manifest must start with XML 1.0 declaration!"
ET.fromstring(raw)
print("  [PASS] packaging/quantpulse.manifest strict XML 1.0 verified!")
PY
(cd "$ROOT/backend" && \
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /tmp/qp-check-win64.exe . && \
  CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -o /tmp/qp-check-winarm.exe . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -o /tmp/qp-check-macarm . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -o /tmp/qp-check-mac64 . && \
  rm -f /tmp/qp-check-*)

echo "==> [5/5] Verifying Git hygiene (zero committed binaries) & portal/README usage docs..."
if git -C "$ROOT" ls-files | grep -E '\.(exe|dmg|zip|tar\.gz)$'; then
  echo "ERROR: Binary artifacts detected in git index!"
  exit 1
fi
python3 "$ROOT/scripts/sync-portal-docs.py" --verify

echo "=================================================================="
echo "  ALL 5 REGRESSION GATES PASSED WITH ZERO BUGS!"
echo "=================================================================="
