#!/usr/bin/env python3
"""
QuantPulse Official A-Share Domestic Live Bridge (同花顺独立下单 xiadan.exe / 券商 miniQMT xtquant)
Zero-VPN Mainland China Local Execution Gateway (127.0.0.1:18668 / 18666).

Supported backends:
  1. --mode qmt : Connects directly to 迅投 miniQMT (xtquant) provided by 华泰/国金/国信/银河/东吴等主流券商 (Recommended)
  2. --mode ths : Connects directly to 同花顺独立下单客户端 (xiadan.exe) via easytrader
"""
import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class CNBridgeBackend:
    def __init__(self, mode: str, qmt_path: str, account_id: str, xiadan_path: str):
        self.mode = mode
        self.account_id = account_id
        self.trader = None
        self.acc = None
        if mode == "qmt":
            from xtquant.xttrader import XtQuantTrader
            from xtquant.xttype import StockAccount
            self.trader = XtQuantTrader(qmt_path, int(time.time()) % 100000)
            self.trader.start()
            if self.trader.connect() != 0:
                raise RuntimeError("miniQMT connect() failed — please verify miniQMT is logged in")
            self.acc = StockAccount(account_id)
            self.trader.subscribe(self.acc)
        elif mode == "ths":
            import easytrader
            self.trader = easytrader.use("ths")
            self.trader.connect(xiadan_path)

    def account(self):
        if self.mode == "qmt":
            asset = self.trader.query_stock_asset(self.acc)
            return {
                "currency": "CNY",
                "cash": float(asset.cash),
                "equity": float(asset.total_asset),
                "marketValue": float(asset.market_value),
                "buyingPower": float(asset.cash),
                "initialEquity": float(asset.total_asset),
                "peakEquity": float(asset.total_asset),
            }
        bal = self.trader.balance
        return {
            "currency": "CNY",
            "cash": float(bal.get("可用金额", 0)),
            "equity": float(bal.get("总资产", 0)),
            "marketValue": float(bal.get("股票市值", 0)),
            "buyingPower": float(bal.get("可用金额", 0)),
        }

    def positions(self):
        out = []
        if self.mode == "qmt":
            for p in self.trader.query_stock_positions(self.acc):
                code = p.stock_code.split(".")[0]
                prefix = "sh" if p.stock_code.endswith(".SH") else "sz"
                out.append({
                    "brokerId": "ths",
                    "symbol": prefix + code,
                    "market": "CN_STOCK",
                    "quantity": float(p.volume),
                    "availableQty": float(p.can_use_volume),
                    "avgCost": float(p.open_price),
                    "currentPrice": float(p.market_value / p.volume) if p.volume else 0.0,
                    "marketValue": float(p.market_value),
                })
        else:
            for p in self.trader.position:
                code = str(p.get("证券代码", ""))
                prefix = "sh" if code.startswith(("6", "5")) else "sz"
                out.append({
                    "brokerId": "ths",
                    "symbol": prefix + code,
                    "market": "CN_STOCK",
                    "quantity": float(p.get("股票余额", 0)),
                    "availableQty": float(p.get("可用余额", 0)),
                    "avgCost": float(p.get("成本价", 0)),
                    "currentPrice": float(p.get("市价", 0)),
                    "marketValue": float(p.get("市值", 0)),
                })
        return out

    def place_order(self, payload):
        sym = payload["symbol"].lower()
        code6 = sym[-6:]
        side = payload["side"].upper()
        qty = int(float(payload["quantity"]) // 100 * 100)
        price = float(payload.get("price") or 0.0)
        if self.mode == "qmt":
            from xtquant import xtconstant
            xt_code = f"{code6}.SH" if sym.startswith("sh") else f"{code6}.SZ"
            direction = xtconstant.STOCK_BUY if side == "BUY" else xtconstant.STOCK_SELL
            px_type = xtconstant.FIX_PRICE if price > 0 else xtconstant.LATEST_PRICE
            oid = self.trader.order_stock(self.acc, xt_code, direction, qty, px_type, price, "QuantPulse", "")
            return {"id": str(oid), "symbol": sym, "side": side, "quantity": qty, "price": price, "status": "SUBMITTED"}
        if side == "BUY":
            res = self.trader.buy(code6, price=price, amount=qty)
        else:
            res = self.trader.sell(code6, price=price, amount=qty)
        return {"id": str(res.get("entrust_no", int(time.time()))), "symbol": sym, "side": side, "quantity": qty, "price": price, "status": "SUBMITTED"}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["qmt", "ths"], default="ths")
    parser.add_argument("--port", type=int, default=18668)
    parser.add_argument("--token", default="")
    parser.add_argument("--qmt-path", default=r"C:\国金证券QMT交易端\userdata_mini")
    parser.add_argument("--account-id", default="")
    parser.add_argument("--xiadan-path", default=r"C:\同花顺软件\同花顺\xiadan.exe")
    args = parser.parse_args()

    backend = CNBridgeBackend(args.mode, args.qmt_path, args.account_id, args.xiadan_path)

    class Handler(BaseHTTPRequestHandler):
        def _auth(self):
            return not args.token or self.headers.get("Authorization") == f"Bearer {args.token}"

        def _json(self, code, data):
            raw = json.dumps(data, ensure_ascii=False).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def do_GET(self):
            if not self._auth():
                return self._json(401, {"error": "unauthorized"})
            if self.path == "/health":
                return self._json(200, {"ok": True, "mode": args.mode})
            if self.path == "/account":
                return self._json(200, backend.account())
            if self.path == "/positions":
                return self._json(200, backend.positions())
            self._json(404, {"error": "not found"})

        def do_POST(self):
            if not self._auth():
                return self._json(401, {"error": "unauthorized"})
            n = int(self.headers.get("Content-Length", "0"))
            body = json.loads(self.rfile.read(n) or b"{}")
            if self.path == "/order":
                return self._json(200, backend.place_order(body))
            self._json(404, {"error": "not found"})

    print(f"[QuantPulse CN Live Bridge ({args.mode})] Listening on http://127.0.0.1:{args.port}")
    ThreadingHTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
