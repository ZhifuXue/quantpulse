#!/usr/bin/env python3
"""
QuantPulse Official MetaTrader 5 Local HTTP/JSON Bridge v1.50 (Windows / Wine-macOS)
Features:
  - Auto-detects broker filling mode (FOK / IOC / RETURN) -> eliminates retcode=10030!
  - Broker-compliant volume normalization (volume_min / volume_max / volume_step)
  - True Hedging & Netting ticket-level close when reduceOnly=True
  - Full endpoints: GET /health, /account, /positions | POST /order, /cancel, /modify
Install: pip install MetaTrader5
Run:     python quantpulse_mt5_bridge.py --port 18675 --token YOUR_OPTIONAL_TOKEN
"""
import argparse
import json
import math
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

try:
    import MetaTrader5 as mt5
except ImportError:
    mt5 = None


def resolve_mt5_symbol(sym: str) -> str:
    """Resolve broker-specific suffixes like XAUUSD -> XAUUSDm / XAUUSD.pro / GOLD, NAS100 -> USTEC."""
    if mt5 is None:
        return sym
    if mt5.symbol_select(sym, True) and mt5.symbol_info_tick(sym) is not None:
        return sym
    upper = sym.upper()
    aliases = {
        "XAUUSD": ("GOLD", "XAUUSD"),
        "XAGUSD": ("SILVER", "XAGUSD"),
        "USOIL": ("WTI", "XTIUSD", "USOIL"),
        "NAS100": ("USTEC", "US100", "NDX", "NAS100"),
        "US30": ("DJ30", "WS30", "US30"),
    }
    prefixes = aliases.get(upper, (upper,))
    all_syms = mt5.symbols_get() or []
    for info in all_syms:
        name = getattr(info, "name", "")
        u = name.upper()
        if u == upper or any(u.startswith(p) for p in prefixes):
            if mt5.symbol_select(name, True) and mt5.symbol_info_tick(name) is not None:
                return name
    return sym


def resolve_filling_mode(info) -> int:
    """Inspect symbol_info.filling_mode bitmask (1=FOK, 2=IOC) to avoid MT5 retcode=10030."""
    mode_bits = int(getattr(info, "filling_mode", 0) or 0)
    if mode_bits & 2:
        return mt5.ORDER_FILLING_IOC
    if mode_bits & 1:
        return mt5.ORDER_FILLING_FOK
    return mt5.ORDER_FILLING_RETURN


def normalize_volume(info, vol: float) -> float:
    step = float(getattr(info, "volume_step", 0.01) or 0.01)
    vmin = float(getattr(info, "volume_min", step) or step)
    vmax = float(getattr(info, "volume_max", 100.0) or 100.0)
    snapped = math.floor((vol / step) + 1e-8) * step
    snapped = max(vmin, min(vmax, snapped))
    digits = 0 if step >= 1.0 else (1 if step >= 0.1 else 2)
    return round(snapped, digits)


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
                    "stopLoss": getattr(p, "sl", 0.0),
                    "takeProfit": getattr(p, "tp", 0.0),
                })
            return self._json(200, out)
        self._json(404, {"error": "not found"})

    def do_POST(self):
        if not self._authorized():
            return self._json(401, {"error": "unauthorized"})
        length = int(self.headers.get("Content-Length", "0"))
        payload = json.loads(self.rfile.read(length) or b"{}")

        if self.path == "/cancel":
            oid = int(payload.get("orderId") or 0)
            if oid <= 0:
                return self._json(400, {"error": "invalid orderId"})
            res = mt5.order_send({"action": mt5.TRADE_ACTION_REMOVE, "order": oid})
            if res is None or res.retcode != mt5.TRADE_RETCODE_DONE:
                return self._json(400, {"error": f"MT5 cancel failed: {res}"})
            return self._json(200, {"ok": True, "orderId": str(oid)})

        if self.path == "/modify":
            sym = resolve_mt5_symbol(str(payload.get("symbol", "")))
            sl = float(payload.get("stopLoss") or 0.0)
            tp = float(payload.get("takeProfit") or 0.0)
            positions = mt5.positions_get(symbol=sym) or []
            updated = 0
            for p in positions:
                req = {
                    "action": mt5.TRADE_ACTION_SLTP,
                    "symbol": sym,
                    "position": p.ticket,
                    "sl": sl if sl > 0 else p.sl,
                    "tp": tp if tp > 0 else p.tp,
                }
                res = mt5.order_send(req)
                if res is not None and res.retcode == mt5.TRADE_RETCODE_DONE:
                    updated += 1
            return self._json(200, {"ok": updated > 0, "updated": updated, "symbol": sym})

        if self.path == "/order":
            sym = resolve_mt5_symbol(payload["symbol"])
            side = payload["side"].upper()
            reduce_only = bool(payload.get("reduceOnly"))
            info = mt5.symbol_info(sym)
            if info is None:
                mt5.symbol_select(sym, True)
                info = mt5.symbol_info(sym)
            tick = mt5.symbol_info_tick(sym)
            if info is None or tick is None:
                return self._json(400, {"error": f"symbol not found in MT5: {sym}"})
            filling = resolve_filling_mode(info)
            vol = normalize_volume(info, float(payload["quantity"]))

            # Hedging-safe position close when reduceOnly=True
            if reduce_only:
                positions = mt5.positions_get(symbol=sym) or []
                remaining = float(payload["quantity"])
                closed_vol = 0.0
                last_res = None
                for p in positions:
                    close_type = mt5.ORDER_TYPE_SELL if p.type == mt5.POSITION_TYPE_BUY else mt5.ORDER_TYPE_BUY
                    close_px = tick.bid if p.type == mt5.POSITION_TYPE_BUY else tick.ask
                    part = min(p.volume, remaining) if remaining > 0 else p.volume
                    part = normalize_volume(info, part)
                    req = {
                        "action": mt5.TRADE_ACTION_DEAL,
                        "symbol": sym,
                        "volume": part,
                        "type": close_type,
                        "position": p.ticket,
                        "price": close_px,
                        "deviation": 25,
                        "magic": 202615,
                        "comment": "QuantPulse Close",
                        "type_time": mt5.ORDER_TIME_GTC,
                        "type_filling": filling,
                    }
                    res = mt5.order_send(req)
                    if res is not None and res.retcode == mt5.TRADE_RETCODE_DONE:
                        closed_vol += res.volume
                        remaining -= res.volume
                        last_res = res
                    if remaining <= 1e-6:
                        break
                if last_res is None:
                    return self._json(400, {"error": f"MT5 close position failed for {sym} (no open matching ticket)"})
                return self._json(200, {
                    "id": str(last_res.order),
                    "symbol": sym,
                    "side": side,
                    "quantity": closed_vol,
                    "filledQty": closed_vol,
                    "avgFillPrice": last_res.price,
                    "status": "FILLED",
                    "createdAt": int(time.time()),
                })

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
                "type_filling": filling,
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
    print(f"[QuantPulse MT5 Python Bridge v1.50] Listening on http://{args.host}:{args.port}")
    ThreadingHTTPServer((args.host, args.port), MT5BridgeHandler).serve_forever()


if __name__ == "__main__":
    main()
