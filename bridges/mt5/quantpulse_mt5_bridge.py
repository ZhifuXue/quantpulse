#!/usr/bin/env python3
"""
QuantPulse Official MetaTrader 5 Local HTTP/JSON Bridge (Windows / Wine-macOS)
Install: pip install MetaTrader5
Run:     python quantpulse_mt5_bridge.py --port 18675 --token YOUR_OPTIONAL_TOKEN
"""
import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

try:
    import MetaTrader5 as mt5
except ImportError:
    mt5 = None


def resolve_mt5_symbol(sym: str) -> str:
    """Resolve broker-specific suffixes like XAUUSD -> XAUUSDm / XAUUSD.pro / GOLD."""
    if mt5 is None:
        return sym
    if mt5.symbol_select(sym, True) and mt5.symbol_info_tick(sym) is not None:
        return sym
    upper = sym.upper()
    all_syms = mt5.symbols_get() or []
    for info in all_syms:
        name = getattr(info, "name", "")
        u = name.upper()
        if u == upper or u.startswith(upper) or (upper == "XAUUSD" and (u.startswith("GOLD") or u.startswith("XAUUSD"))):
            if mt5.symbol_select(name, True) and mt5.symbol_info_tick(name) is not None:
                return name
    return sym


class MT5BridgeHandler(BaseHTTPRequestHandler):
    auth_token = ""

    def _authorized(self):
        if not self.auth_token:
            return True
        return self.headers.get("Authorization") == f"Bearer {self.auth_token}"

    def _json(self, code, obj):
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
            info = mt5.terminal_info() if mt5 else None
            return self._json(200, {"ok": info is not None, "terminal": str(info.name if info else "not_initialized")})
        if self.path == "/account":
            ai = mt5.account_info()
            if ai is None:
                return self._json(503, {"error": "MT5 terminal not connected"})
            return self._json(200, {
                "currency": ai.currency,
                "cash": ai.balance,
                "equity": ai.equity,
                "buyingPower": ai.margin_free,
                "unrealizedPnl": ai.profit,
                "initialEquity": ai.balance,
                "peakEquity": max(ai.balance, ai.equity),
            })
        if self.path == "/positions":
            pos = mt5.positions_get() or []
            out = []
            for p in pos:
                qty = p.volume if p.type == mt5.POSITION_TYPE_BUY else -p.volume
                out.append({
                    "brokerId": "mt5",
                    "symbol": p.symbol,
                    "market": "FOREX",
                    "quantity": qty,
                    "availableQty": abs(qty),
                    "avgCost": p.price_open,
                    "currentPrice": p.price_current,
                    "unrealizedPnl": p.profit,
                })
            return self._json(200, out)
        self._json(404, {"error": "not found"})

    def do_POST(self):
        if not self._authorized():
            return self._json(401, {"error": "unauthorized"})
        length = int(self.headers.get("Content-Length", "0"))
        payload = json.loads(self.rfile.read(length) or b"{}")
        if self.path == "/order":
            sym = resolve_mt5_symbol(payload["symbol"])
            side = payload["side"].upper()
            vol = round(float(payload["quantity"]), 2)
            tick = mt5.symbol_info_tick(sym)
            if tick is None:
                mt5.symbol_select(sym, True)
                tick = mt5.symbol_info_tick(sym)
            if tick is None:
                return self._json(400, {"error": f"symbol not found in MT5: {sym}"})
            order_type = mt5.ORDER_TYPE_BUY if side == "BUY" else mt5.ORDER_TYPE_SELL
            price = tick.ask if side == "BUY" else tick.bid
            req = {
                "action": mt5.TRADE_ACTION_DEAL,
                "symbol": sym,
                "volume": vol,
                "type": order_type,
                "price": price,
                "sl": float(payload.get("stopLoss") or 0.0),
                "tp": float(payload.get("takeProfit") or 0.0),
                "deviation": 25,
                "magic": 202615,
                "comment": "QuantPulse Autopilot",
                "type_time": mt5.ORDER_TIME_GTC,
                "type_filling": mt5.ORDER_FILLING_IOC,
            }
            res = mt5.order_send(req)
            if res is None or res.retcode != mt5.TRADE_RETCODE_DONE:
                return self._json(400, {"error": f"MT5 order_send failed: {res}"})
            return self._json(200, {
                "id": str(res.order),
                "symbol": sym,
                "side": side,
                "quantity": vol,
                "filledQty": res.volume,
                "avgFillPrice": res.price,
                "status": "FILLED",
                "createdAt": int(time.time()),
            })
        self._json(404, {"error": "not found"})


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=18675)
    parser.add_argument("--token", default="")
    args = parser.parse_args()
    if mt5 is None or not mt5.initialize():
        raise SystemExit("ERROR: Please install MetaTrader5 (`pip install MetaTrader5`) and keep MT5 desktop running.")
    MT5BridgeHandler.auth_token = args.token
    print(f"[QuantPulse MT5 Python Bridge] Listening on http://{args.host}:{args.port}")
    ThreadingHTTPServer((args.host, args.port), MT5BridgeHandler).serve_forever()


if __name__ == "__main__":
    main()
