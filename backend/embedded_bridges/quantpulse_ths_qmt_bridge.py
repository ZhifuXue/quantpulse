#!/usr/bin/env python3
"""
QuantPulse Official A-Share Domestic Live Bridge (全国 100+ 券商通用：miniQMT / 通用下单 / 同花顺 xiadan.exe / 通达信智远一户通)
Zero-VPN Mainland China Local Execution Gateway (127.0.0.1:18668 / 18666).

Key Beginner Improvements:
  - Auto-locates QMT's bundled `xtquant` inside `<QMT>/bin.x64/Lib/site-packages` (no fragile `pip install xtquant` required!)
  - Auto-scans C:\\..F:\\ for 国投证券(原安信证券)/智远一户通/华泰/国金/中信/银河/同花顺 etc. when paths are omitted
  - Supports `--mode auto|qmt|universal|ths|tdx` so 100+ domestic brokers (including 国投证券 / 安信证券) connect effortlessly
"""
import argparse
import glob
import json
import os
import re
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

BROKER_DIR_KEYWORDS = (
    "QMT", "qmt", "国投", "安信", "智远", "国金", "华泰", "银河", "国信",
    "中信", "招商", "海通", "东吴", "方正", "广发", "国泰", "平安", "兴业",
    "长江", "申万", "光大", "中泰", "中金", "东财", "东方财富", "迅投", "同花顺",
)


def inject_xtquant_from_qmt_path(qmt_path: str) -> str:
    """Resolve `userdata_mini` and inject bundled QMT `xtquant` site-packages into sys.path."""
    if not qmt_path:
        return ""
    norm = os.path.abspath(os.path.expanduser(qmt_path.strip().strip('"')))
    userdata = norm
    if os.path.isdir(os.path.join(norm, "userdata_mini")):
        userdata = os.path.join(norm, "userdata_mini")
    elif os.path.basename(norm).lower() != "userdata_mini" and os.path.isdir(os.path.join(os.path.dirname(norm), "userdata_mini")):
        userdata = os.path.join(os.path.dirname(norm), "userdata_mini")

    roots = [userdata, os.path.dirname(userdata), os.path.dirname(os.path.dirname(userdata)), norm]
    subpaths = (
        os.path.join("bin.x64", "Lib", "site-packages"),
        os.path.join("bin", "Lib", "site-packages"),
        os.path.join("python", "Lib", "site-packages"),
        os.path.join("Lib", "site-packages"),
        "bin.x64",
        "bin",
    )
    for root in roots:
        if not root or not os.path.isdir(root):
            continue
        for sub in subpaths:
            cand = os.path.join(root, sub)
            if os.path.isdir(os.path.join(cand, "xtquant")) and cand not in sys.path:
                sys.path.insert(0, cand)
    return userdata


def auto_discover_qmt_dirs() -> list[str]:
    """Scan common Windows drive roots for installed QMT userdata_mini directories."""
    found: list[str] = []
    if os.name != "nt":
        return found
    for drive in ("C:", "D:", "E:", "F:"):
        base = drive + "\\"
        if not os.path.isdir(base):
            continue
        for pat in (
            os.path.join(base, "*", "userdata_mini"),
            os.path.join(base, "*", "*", "userdata_mini"),
            os.path.join(base, "Program Files*", "*", "userdata_mini"),
        ):
            for hit in glob.glob(pat):
                if os.path.isdir(hit) and hit not in found:
                    found.append(hit)
    # Prioritize folders matching known Chinese broker / QMT names
    found.sort(key=lambda p: (0 if any(k in p for k in BROKER_DIR_KEYWORDS) else 1, len(p)))
    return found


def auto_discover_client_exes() -> tuple[str, str]:
    """Scan common Windows locations for xiadan.exe (THS/Universal) and TDX Tc.exe/TdxW.exe."""
    xiadan = ""
    tdx = ""
    if os.name != "nt":
        return xiadan, tdx
    xiadan_candidates = [
        r"C:\同花顺软件\同花顺\xiadan.exe",
        r"D:\同花顺软件\同花顺\xiadan.exe",
        r"C:\同花顺\xiadan.exe",
        r"D:\同花顺\xiadan.exe",
    ]
    for drive in ("C:", "D:", "E:", "F:"):
        base = drive + "\\"
        if not os.path.isdir(base):
            continue
        for pat in (
            os.path.join(base, "*", "xiadan.exe"),
            os.path.join(base, "*", "*", "xiadan.exe"),
            os.path.join(base, "Program Files*", "*", "xiadan.exe"),
        ):
            xiadan_candidates.extend(glob.glob(pat))
    for cand in xiadan_candidates:
        if os.path.isfile(cand):
            xiadan = cand
            break

    tdx_candidates = []
    for drive in ("C:", "D:", "E:", "F:"):
        base = drive + "\\"
        if not os.path.isdir(base):
            continue
        for exe_name in ("Tc.exe", "TdxW.exe", "xiadan.exe"):
            for pat in (
                os.path.join(base, "*国投*", exe_name),
                os.path.join(base, "*安信*", exe_name),
                os.path.join(base, "*智远*", exe_name),
                os.path.join(base, "*", "*国投*", exe_name),
                os.path.join(base, "*", "*安信*", exe_name),
                os.path.join(base, "*", "*智远*", exe_name),
                os.path.join(base, "*", "T0002", "..", exe_name),
            ):
                tdx_candidates.extend(glob.glob(pat))
    for cand in tdx_candidates:
        norm = os.path.abspath(cand)
        if os.path.isfile(norm):
            tdx = norm
            break
    return xiadan, tdx


def auto_detect_qmt_account(userdata_mini: str) -> str:
    """Infer logged-in QMT stock account ID from userdata_mini/datadir if omitted."""
    if not userdata_mini:
        return ""
    datadir = os.path.join(userdata_mini, "datadir")
    if not os.path.isdir(datadir):
        return ""
    for entry in os.listdir(datadir):
        m = re.search(r"(\d{7,14})", entry)
        if m:
            return m.group(1)
    return ""


class CNBridgeBackend:
    def __init__(self, mode: str, qmt_path: str, account_id: str, xiadan_path: str, broker_name: str = ""):
        self.requested_mode = mode
        self.mode = mode
        self.broker_name = broker_name.strip() or "A股实盘通道"
        self.account_id = account_id.strip()
        self.trader = None
        self.acc = None

        resolved_qmt = inject_xtquant_from_qmt_path(qmt_path) if qmt_path else ""
        if not resolved_qmt and mode in ("auto", "qmt"):
            discovered = auto_discover_qmt_dirs()
            if discovered:
                resolved_qmt = inject_xtquant_from_qmt_path(discovered[0])

        resolved_xiadan = xiadan_path.strip().strip('"') if xiadan_path else ""
        auto_xd, auto_tdx = ("", "")
        if not resolved_xiadan or not os.path.isfile(resolved_xiadan):
            auto_xd, auto_tdx = auto_discover_client_exes()
            if not resolved_xiadan:
                resolved_xiadan = auto_tdx if mode == "tdx" and auto_tdx else (auto_xd or auto_tdx)

        if mode == "auto":
            if resolved_qmt and self._try_connect_qmt(resolved_qmt):
                self.mode = "qmt"
                return
            if resolved_xiadan and os.path.isfile(resolved_xiadan):
                if self._try_connect_easytrader("universal", resolved_xiadan):
                    self.mode = "universal"
                    return
            raise RuntimeError(
                "未自动检测到正在运行的券商 miniQMT 或同花顺/通达信下单客户端；请先登录客户端，或在 QuantPulse 内一键启用「免客户端实盘持仓同步」"
            )

        if mode == "qmt":
            if not resolved_qmt:
                raise RuntimeError("未找到 QMT 的 userdata_mini 目录，请传入 --qmt-path 或先安装登录券商 miniQMT")
            if not self._try_connect_qmt(resolved_qmt, raise_err=True):
                raise RuntimeError("miniQMT 连接失败")
        elif mode in ("universal", "ths", "tdx"):
            target = resolved_xiadan or auto_tdx or auto_xd
            if not target:
                raise RuntimeError("未找到同花顺 xiadan.exe 或券商独立下单程序（如国投智远一户通 Tc.exe）")
            if not self._try_connect_easytrader(mode, target, raise_err=True):
                raise RuntimeError(f"{mode} 客户端连接失败")

    def _try_connect_qmt(self, userdata_mini: str, raise_err: bool = False) -> bool:
        try:
            from xtquant.xttrader import XtQuantTrader
            from xtquant.xttype import StockAccount
            trader = XtQuantTrader(userdata_mini, int(time.time()) % 100000)
            trader.start()
            if trader.connect() != 0:
                if raise_err:
                    raise RuntimeError("miniQMT connect() 失败 — 请确认券商 QMT 已勾选「极简模式/独立交易」并登录")
                return False
            acc_id = self.account_id or auto_detect_qmt_account(userdata_mini)
            if not acc_id:
                if raise_err:
                    raise RuntimeError("请填写您的券商资金账号 (--account-id)")
                return False
            self.account_id = acc_id
            acc = StockAccount(acc_id)
            trader.subscribe(acc)
            self.trader = trader
            self.acc = acc
            return True
        except Exception:
            if raise_err:
                raise
            return False

    def _try_connect_easytrader(self, mode: str, client_path: str, raise_err: bool = False) -> bool:
        try:
            import easytrader
            attempts = ["universal_client", "ths"] if mode in ("universal", "tdx") else ["ths", "universal_client"]
            last_err = None
            for backend_name in attempts:
                try:
                    t = easytrader.use(backend_name)
                    t.connect(client_path)
                    self.trader = t
                    return True
                except Exception as exc:
                    last_err = exc
            if raise_err and last_err is not None:
                raise last_err
            return False
        except Exception:
            if raise_err:
                raise
            return False

    def account(self):
        if self.mode == "qmt":
            asset = self.trader.query_stock_asset(self.acc)
            return {
                "currency": "CNY",
                "brokerLabel": self.broker_name,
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
            "brokerLabel": self.broker_name,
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
    parser = argparse.ArgumentParser(description="QuantPulse Universal A-Share Live Bridge (QMT / 同花顺 / 通达信通用)")
    parser.add_argument("--mode", choices=["auto", "qmt", "universal", "ths", "tdx"], default="auto")
    parser.add_argument("--port", type=int, default=18668)
    parser.add_argument("--token", default="")
    parser.add_argument("--qmt-path", default="")
    parser.add_argument("--account-id", default="")
    parser.add_argument("--xiadan-path", default="")
    parser.add_argument("--broker-name", default="")
    args = parser.parse_args()

    backend = CNBridgeBackend(args.mode, args.qmt_path, args.account_id, args.xiadan_path, args.broker_name)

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
                return self._json(200, {"ok": True, "mode": backend.mode, "brokerLabel": backend.broker_name})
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

    print(f"[QuantPulse CN Live Bridge ({backend.mode} · {backend.broker_name})] Listening on http://127.0.0.1:{args.port}")
    ThreadingHTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
