#!/usr/bin/env python3
"""
QuantPulse Official MetaTrader 4 Zero-Dependency Local HTTP/JSON Bridge (Windows / Wine-macOS)
Bridges QuantPulse desktop app (http://127.0.0.1:18674) <-> QuantPulse_MT4_Bridge.mq4 via Common/Files.

No pip packages required — pure Python 3 stdlib!
Run: python3 quantpulse_mt4_bridge.py --port 18674 --token YOUR_OPTIONAL_TOKEN
"""
import argparse
import glob
import json
import os
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

STATE_FILE = "quantpulse_mt4_state.json"
CMD_FILE = "quantpulse_mt4_cmd.json"
REPLY_FILE = "quantpulse_mt4_reply.json"
CMD_LOCK = threading.Lock()


def detect_common_dir(override: str) -> str:
    if override:
        return os.path.abspath(os.path.expanduser(override))

    candidates = []
    appdata = os.environ.get("APPDATA", "")
    if appdata:
        candidates.append(os.path.join(appdata, "MetaQuotes", "Terminal", "Common", "Files"))

    home = os.path.expanduser("~")
    candidates.extend([
        os.path.join(home, "Library", "Application Support", "net.metaquotes.wine.metatrader4",
                     "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
        os.path.join(home, "Library", "Application Support", "MetaTrader 4",
                     "Bottles", "metatrader4", "drive_c", "users", "crossover", "AppData", "Roaming",
                     "MetaQuotes", "Terminal", "Common", "Files"),
        os.path.join(home, ".wine", "drive_c", "users", os.environ.get("USER", "user"),
                     "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
    ])
    # Also scan any CrossOver/Wine bottles under macOS Application Support
    for pat in (
        os.path.join(home, "Library", "Application Support", "*MetaTrader*", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
        os.path.join(home, "Library", "Application Support", "CrossOver", "Bottles", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
    ):
        candidates.extend(glob.glob(pat))

    for path in candidates:
        if os.path.isdir(path):
            return path
    return candidates[0] if candidates else os.getcwd()


def read_mt4_state(common_dir: str):
    fpath = os.path.join(common_dir, STATE_FILE)
    if not os.path.isfile(fpath):
        return None
    with open(fpath, "r", encoding="utf-8", errors="ignore") as f:
        return json.load(f)


class MT4BridgeHandler(BaseHTTPRequestHandler):
    auth_token = ""
    common_dir = ""

    def log_message(self, fmt, *args):
        sys.stderr.write("[MT4 Bridge] " + (fmt % args) + "\n")

    def _authorized(self) -> bool:
        if not self.auth_token:
            return True
        return self.headers.get("Authorization") == f"Bearer {self.auth_token}"

    def _json(self, code: int, obj):
        body = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if not self._authorized():
            return self._json(401, {"error": "unauthorized"})

        if self.path == "/health":
            state_path = os.path.join(self.common_dir, STATE_FILE)
            return self._json(200, {
                "ok": True,
                "mode": "mt4_ea_file_bridge",
                "commonDir": self.common_dir,
                "stateReady": os.path.isfile(state_path),
            })

        if self.path == "/account":
            try:
                st = read_mt4_state(self.common_dir)
            except Exception as exc:
                return self._json(503, {"error": f"failed to parse {STATE_FILE}: {exc}"})
            if not st:
                return self._json(503, {
                    "error": f"未检测到 {STATE_FILE}，请先将 QuantPulse_MT4_Bridge.mq4 放入 MT4 MQL4/Experts 并挂载图表开启自动交易",
                    "commonDir": self.common_dir,
                })
            cash = float(st.get("cash", 0.0))
            equity = float(st.get("equity", cash))
            return self._json(200, {
                "currency": st.get("currency", "USD"),
                "cash": cash,
                "equity": equity,
                "buyingPower": float(st.get("buyingPower", cash)),
                "unrealizedPnl": float(st.get("unrealizedPnl", 0.0)),
                "initialEquity": cash,
                "peakEquity": max(cash, equity),
            })

        if self.path == "/positions":
            try:
                st = read_mt4_state(self.common_dir)
            except Exception as exc:
                return self._json(503, {"error": f"failed to parse {STATE_FILE}: {exc}"})
            if not st:
                return self._json(200, [])
            out = []
            for p in st.get("positions", []):
                qty = float(p.get("quantity", 0.0))
                out.append({
                    "brokerId": "mt4",
                    "symbol": str(p.get("symbol", "")),
                    "market": "FOREX",
                    "quantity": qty,
                    "availableQty": abs(qty),
                    "avgCost": float(p.get("avgCost", 0.0)),
                    "currentPrice": float(p.get("currentPrice", 0.0)),
                    "unrealizedPnl": float(p.get("unrealizedPnl", 0.0)),
                })
            return self._json(200, out)

        return self._json(404, {"error": "not found"})

    def do_POST(self):
        if not self._authorized():
            return self._json(401, {"error": "unauthorized"})

        length = int(self.headers.get("Content-Length", "0"))
        payload = json.loads(self.rfile.read(length) or b"{}")

        def _send_ea_cmd(cmd_line: str):
            os.makedirs(self.common_dir, exist_ok=True)
            cmd_path = os.path.join(self.common_dir, CMD_FILE)
            reply_path = os.path.join(self.common_dir, REPLY_FILE)
            with CMD_LOCK:
                if os.path.exists(reply_path):
                    try:
                        os.remove(reply_path)
                    except OSError:
                        pass
                tmp_path = cmd_path + ".tmp"
                with open(tmp_path, "w", encoding="ascii", errors="ignore") as f:
                    f.write(cmd_line)
                os.replace(tmp_path, cmd_path)

                deadline = time.time() + 5.0
                while time.time() < deadline:
                    if os.path.isfile(reply_path):
                        try:
                            with open(reply_path, "r", encoding="utf-8", errors="ignore") as rf:
                                raw = rf.read().strip()
                            if raw:
                                rep = json.loads(raw)
                                os.remove(reply_path)
                                return rep
                        except (OSError, json.JSONDecodeError):
                            pass
                    time.sleep(0.04)
            return None

        if self.path == "/cancel":
            oid = str(payload.get("orderId", "")).strip()
            if not oid:
                return self._json(400, {"error": "orderId required"})
            reply = _send_ea_cmd(f"CANCEL|{oid}|0|0|0")
            if reply is None:
                return self._json(504, {"error": "MT4 EA 撤单响应超时 (5s)"})
            if not reply.get("ok"):
                return self._json(400, {"error": reply.get("error", "MT4 cancel failed")})
            return self._json(200, {"ok": True, "orderId": oid})

        if self.path == "/modify":
            sym = str(payload.get("symbol", "")).strip()
            sl = float(payload.get("stopLoss") or 0.0)
            tp = float(payload.get("takeProfit") or 0.0)
            reply = _send_ea_cmd(f"MODIFY|{sym}|0|{sl:.5f}|{tp:.5f}")
            if reply is None:
                return self._json(504, {"error": "MT4 EA 改单响应超时 (5s)"})
            if not reply.get("ok"):
                return self._json(400, {"error": reply.get("error", "MT4 modify failed")})
            return self._json(200, {"ok": True, "symbol": sym})

        if self.path == "/order":
            sym = str(payload.get("symbol", "")).strip()
            side = str(payload.get("side", "BUY")).upper()
            if side not in ("BUY", "SELL"):
                return self._json(400, {"error": f"invalid side: {side}"})
            lots = round(float(payload.get("quantity", 0.0)), 2)
            sl = float(payload.get("stopLoss") or 0.0)
            tp = float(payload.get("takeProfit") or 0.0)
            reduce_only = bool(payload.get("reduceOnly"))
            if not sym or lots <= 0:
                return self._json(400, {"error": "symbol and positive quantity (lots) required"})

            action = "CLOSE" if reduce_only else side
            cmd_line = f"{action}|{sym}|{lots:.2f}|{sl:.5f}|{tp:.5f}"
            reply = _send_ea_cmd(cmd_line)

            if reply is None:
                return self._json(504, {
                    "error": "MT4 EA 响应超时 (5s)，请确认 QuantPulse_MT4_Bridge.mq4 已挂载且开启自动交易",
                    "commonDir": self.common_dir,
                })
            if not reply.get("ok"):
                return self._json(400, {"error": reply.get("error", "MT4 order rejected")})

            fill_px = float(reply.get("avgFillPrice", 0.0))
            return self._json(200, {
                "id": str(reply.get("id", f"MT4-{int(time.time())}")),
                "symbol": str(reply.get("symbol") or sym),
                "side": side,
                "quantity": lots,
                "filledQty": lots,
                "avgFillPrice": fill_px,
                "status": "FILLED",
                "createdAt": int(time.time()),
            })

        return self._json(404, {"error": "not found"})


def main():
    parser = argparse.ArgumentParser(
        description="QuantPulse MT4 zero-dependency local HTTP bridge (connects QuantPulse <-> QuantPulse_MT4_Bridge.mq4)"
    )
    parser.add_argument("--host", default="127.0.0.1", help="Bind loopback host (default: 127.0.0.1)")
    parser.add_argument("--port", type=int, default=18674, help="HTTP listen port (default: 18674)")
    parser.add_argument("--token", default="", help="Optional Bearer token matching QuantPulse API Key field")
    parser.add_argument("--common-dir", default="", help="Override MetaQuotes/Terminal/Common/Files directory")
    args = parser.parse_args()

    common_dir = detect_common_dir(args.common_dir)
    os.makedirs(common_dir, exist_ok=True)
    MT4BridgeHandler.auth_token = args.token
    MT4BridgeHandler.common_dir = common_dir

    print(f"[QuantPulse MT4 HTTP Bridge] Listening on http://{args.host}:{args.port}")
    print(f"[QuantPulse MT4 HTTP Bridge] Watching Common/Files: {common_dir}")
    ThreadingHTTPServer((args.host, args.port), MT4BridgeHandler).serve_forever()


if __name__ == "__main__":
    main()
