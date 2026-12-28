#!/usr/bin/env python3
"""
QuantPulse Official A-Share Domestic Direct Broker Gateway
Supports 100% unattended real order routing directly to Mainland China broker counters:
  1. 券商官方量化接口 miniQMT (xtquant) — 国投证券(原安信)/华泰/中信/国泰君安/招商/银河/海通/国金/国信/广发/兴业等
  2. 同花顺独立下单端 (xiadan.exe) & 券商通达信/智远一户通 (Tc.exe/TdxW.exe) — 全国 100+ 券商通用

Production Unattended Capabilities:
  - Live Windows process discovery (finds running QMT/xiadan/Tc on ANY drive/path)
  - Auto-injects QMT's bundled `bin.x64/Lib/site-packages` (zero `pip install xtquant`)
  - Auto-reconnects QMT session if transiently disconnected during market hours
  - Supports 5-level marketable sweep on MARKET orders for guaranteed immediate fill
  - Full endpoints: GET /health, GET /account, GET /positions, GET /orders, POST /order, POST /cancel
  - Supports `--host 0.0.0.0 --token <secret>` so macOS QuantPulse can trade remotely via Windows/cloud QMT host
"""
import argparse
import glob
import json
import os
import re
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

BROKER_DIR_KEYWORDS = (
    "QMT", "qmt", "国投", "安信", "智远", "国金", "华泰", "银河", "国信",
    "中信", "招商", "海通", "东吴", "方正", "广发", "国泰", "平安", "兴业",
    "长江", "申万", "光大", "中泰", "中金", "东财", "东方财富", "迅投", "同花顺",
)


def discover_running_windows_exes() -> list[str]:
    """Query running Windows broker processes to locate exact exe paths regardless of install drive."""
    if os.name != "nt":
        return []
    try:
        cmd = [
            "powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command",
            "Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'XtMiniQmt|XtItClient|xiadan|Tc\\.exe|TdxW|hexin|mainfree' } | Select-Object -ExpandProperty ExecutablePath",
        ]
        out = subprocess.check_output(cmd, text=True, timeout=3, stderr=subprocess.DEVNULL)
        return [ln.strip() for ln in out.splitlines() if ln.strip() and os.path.isfile(ln.strip())]
    except Exception:
        return []


def inject_xtquant_from_qmt_path(qmt_path: str) -> str:
    """Resolve `userdata_mini` and inject bundled QMT `xtquant` site-packages into sys.path."""
    if not qmt_path:
        return ""
    norm = os.path.abspath(os.path.expanduser(qmt_path.strip().strip('"')))
    if os.path.isfile(norm):
        norm = os.path.dirname(norm)
    userdata = norm
    for cand in (
        os.path.join(norm, "userdata_mini"),
        os.path.join(os.path.dirname(norm), "userdata_mini"),
        os.path.join(os.path.dirname(os.path.dirname(norm)), "userdata_mini"),
    ):
        if os.path.isdir(cand):
            userdata = cand
            break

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
    """Scan running Windows QMT processes first, then common drive roots for userdata_mini directories."""
    found: list[str] = []
    if os.name != "nt":
        return found
    for exe in discover_running_windows_exes():
        low = os.path.basename(exe).lower()
        if "xtminiqmt" in low or "xtitclient" in low:
            d = os.path.dirname(exe)
            for cand in (
                os.path.join(d, "userdata_mini"),
                os.path.join(os.path.dirname(d), "userdata_mini"),
            ):
                if os.path.isdir(cand) and cand not in found:
                    found.append(cand)
    for drive in ("C:", "D:", "E:", "F:", "G:"):
        base = drive + "\\"
        if not os.path.isdir(base):
            continue
        for pat in (
            os.path.join(base, "*", "userdata_mini"),
            os.path.join(base, "*", "*", "userdata_mini"),
            os.path.join(base, "Program Files*", "*", "userdata_mini"),
            os.path.join(base, "Program Files*", "*", "*", "userdata_mini"),
        ):
            for hit in glob.glob(pat):
                if os.path.isdir(hit) and hit not in found:
                    found.append(hit)
    found.sort(key=lambda p: (0 if any(k in p for k in BROKER_DIR_KEYWORDS) else 1, len(p)))
    return found


def auto_discover_client_exes() -> tuple[str, str]:
    """Scan running Windows processes and common locations for xiadan.exe and TDX Tc.exe/TdxW.exe."""
    xiadan = ""
    tdx = ""
    if os.name != "nt":
        return xiadan, tdx
    for exe in discover_running_windows_exes():
        low = os.path.basename(exe).lower()
        if low == "xiadan.exe" and not xiadan:
            xiadan = exe
        elif low in ("tc.exe", "tdxw.exe") and not tdx:
            tdx = exe
    if xiadan and tdx:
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
        if not xiadan and os.path.isfile(cand):
            xiadan = cand
            break

    tdx_candidates = []
    for drive in ("C:", "D:", "E:", "F:"):
        base = drive + "\\"
        if not os.path.isdir(base):
            continue
        for exe_name in ("Tc.exe", "TdxW.exe"):
            for pat in (
                os.path.join(base, "*国投*", exe_name),
                os.path.join(base, "*安信*", exe_name),
                os.path.join(base, "*智远*", exe_name),
                os.path.join(base, "*", "*国投*", exe_name),
                os.path.join(base, "*", "*安信*", exe_name),
                os.path.join(base, "*", "*智远*", exe_name),
            ):
                tdx_candidates.extend(glob.glob(pat))
    for cand in tdx_candidates:
        norm = os.path.abspath(cand)
        if not tdx and os.path.isfile(norm):
            tdx = norm
            break
    return xiadan, tdx


def auto_detect_qmt_account(userdata_mini: str, trader=None) -> str:
    """Infer logged-in QMT stock account ID directly from live xtquant session first, then userdata_mini files."""
    if trader is not None:
        try:
            infos = trader.query_account_infos()
            if infos:
                for info in infos:
                    aid = str(getattr(info, "account_id", "") or "").strip()
                    if aid:
                        return aid
        except Exception:
            pass
    if not userdata_mini:
        return ""
    for sub in ("datadir", "config", ""):
        scan_dir = os.path.join(userdata_mini, sub) if sub else userdata_mini
        if not os.path.isdir(scan_dir):
            continue
        try:
            for entry in os.listdir(scan_dir):
                m = re.search(r"(\d{7,14})", entry)
                if m:
                    return m.group(1)
        except Exception:
            continue
    return ""


def _win_get_foreground():
    if os.name != "nt":
        return 0
    try:
        import ctypes
        return int(ctypes.windll.user32.GetForegroundWindow() or 0)
    except Exception:
        return 0


def _win_restore_foreground(hwnd: int):
    if os.name != "nt" or not hwnd:
        return
    try:
        import ctypes
        cur = int(ctypes.windll.user32.GetForegroundWindow() or 0)
        if cur != hwnd:
            ctypes.windll.user32.SetForegroundWindow(hwnd)
    except Exception:
        pass


class CNBridgeBackend:
    def __init__(self, mode: str, qmt_path: str, account_id: str, xiadan_path: str, broker_name: str = ""):
        self.lock = threading.Lock()
        self.requested_mode = mode
        self.mode = mode
        self.broker_name = broker_name.strip() or "A股券商官方直连"
        self.account_id = account_id.strip()
        self.userdata_mini = ""
        self.trader = None
        self.acc = None
        self._last_reconnect_at = 0.0
        self._gui_acct_cache = None
        self._gui_acct_at = 0.0
        self._gui_pos_cache = None
        self._gui_pos_at = 0.0
        self._gui_cache_ttl = 180.0

        resolved_qmt = inject_xtquant_from_qmt_path(qmt_path) if qmt_path else ""
        if not resolved_qmt and mode in ("auto", "qmt"):
            discovered = auto_discover_qmt_dirs()
            if discovered:
                # Prioritize the user's selected broker brand when multiple QMT installs exist
                hint = self.broker_name.replace("（原安信证券）", "").replace("证券", "").strip()
                if hint:
                    discovered.sort(key=lambda p: (0 if (hint in p or ("国投" in hint and "安信" in p)) else 1, len(p)))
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
                "未自动检测到正在运行的券商 miniQMT 或同花顺/通达信下单客户端；请先打开并登录您的券商客户端（如国投证券 QMT 或免费同花顺电脑版）"
            )

        if mode == "qmt":
            if not resolved_qmt:
                raise RuntimeError("未找到 QMT 的 userdata_mini 目录，请先打开并登录券商 miniQMT（勾选极简模式）")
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
            session_id = int(time.time() * 10) % 900000 + 100000
            trader = XtQuantTrader(userdata_mini, session_id)
            trader.start()
            if trader.connect() != 0:
                if raise_err:
                    raise RuntimeError("miniQMT connect() 失败 — 请确认券商 QMT 已勾选「极简模式/独立交易」并完成登录")
                return False
            acc_id = self.account_id or auto_detect_qmt_account(userdata_mini, trader=trader)
            if not acc_id:
                if raise_err:
                    raise RuntimeError("未能自动识别 QMT 资金账号，请在高级选项填写您的券商资金账号")
                return False
            acc = StockAccount(acc_id)
            trader.subscribe(acc)
            # Verify live asset object is readable so we NEVER report a fake connection while still on login dialog
            asset = trader.query_stock_asset(acc)
            if asset is None:
                if raise_err:
                    raise RuntimeError("miniQMT 尚未完成资金账号登录（暂未读到真实资产），请确认 QMT 已登录完成")
                return False
            self.account_id = acc_id
            self.userdata_mini = userdata_mini
            self.trader = trader
            self.acc = acc
            return True
        except Exception:
            if raise_err:
                raise
            return False

    def _ensure_qmt_alive(self):
        if self.mode != "qmt" or not self.userdata_mini:
            return
        try:
            asset = self.trader.query_stock_asset(self.acc)
            if asset is not None:
                return
        except Exception:
            pass
        now = time.time()
        if now - self._last_reconnect_at < 5.0:
            return
        self._last_reconnect_at = now
        # Attempt transparent unattended auto-reconnect
        self._try_connect_qmt(self.userdata_mini, raise_err=False)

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
        with self.lock:
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                asset = self.trader.query_stock_asset(self.acc)
                if asset is None:
                    raise RuntimeError("miniQMT 返回空资金对象，请检查 QMT 登录状态")
                return {
                    "currency": "CNY",
                    "brokerLabel": self.broker_name,
                    "accountId": self.account_id,
                    "cash": float(asset.cash),
                    "equity": float(asset.total_asset),
                    "marketValue": float(asset.market_value),
                    "buyingPower": float(asset.cash),
                    "initialEquity": float(asset.total_asset),
                    "peakEquity": float(asset.total_asset),
                }
            now_ts = time.time()
            if self._gui_acct_cache is not None and (now_ts - self._gui_acct_at) < 30.0:
                return dict(self._gui_acct_cache)
            prev_fg = _win_get_foreground()
            try:
                bal = self.trader.balance
            finally:
                _win_restore_foreground(prev_fg)
            if not isinstance(bal, dict) or ("可用金额" not in bal and "总资产" not in bal):
                self._gui_acct_cache = None
                raise RuntimeError("未能从桌面券商客户端读取到登录资金（客户端可能已退出登录或锁定）")
            snap = {
                "currency": "CNY",
                "brokerLabel": self.broker_name,
                "cash": float(bal.get("可用金额", 0)),
                "equity": float(bal.get("总资产", 0)),
                "marketValue": float(bal.get("股票市值", 0)),
                "buyingPower": float(bal.get("可用金额", 0)),
            }
            self._gui_acct_cache = snap
            self._gui_acct_at = now_ts
            return dict(snap)

    def health_check(self):
        with self.lock:
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                asset = self.trader.query_stock_asset(self.acc)
                if asset is None:
                    raise RuntimeError("miniQMT 客户端未在线或尚未登录资金账户")
                return True
            if self.trader is None:
                raise RuntimeError("桌面交易端未连接")
            return True

    def positions(self):
        with self.lock:
            out = []
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                for p in (self.trader.query_stock_positions(self.acc) or []):
                    vol = float(getattr(p, "volume", 0) or 0)
                    if vol <= 0:
                        continue
                    code = p.stock_code.split(".")[0]
                    prefix = "bj" if p.stock_code.endswith(".BJ") else ("sh" if p.stock_code.endswith(".SH") else "sz")
                    mv = float(getattr(p, "market_value", 0) or 0)
                    cost = float(getattr(p, "open_price", 0) or 0)
                    cur_px = mv / vol if vol > 0 else cost
                    out.append({
                        "brokerId": "ths",
                        "symbol": prefix + code,
                        "market": "CN_STOCK",
                        "quantity": vol,
                        "availableQty": float(getattr(p, "can_use_volume", 0) or 0),
                        "avgCost": cost,
                        "currentPrice": cur_px,
                        "marketValue": mv,
                        "unrealizedPnl": (cur_px - cost) * vol,
                    })
            else:
                now_ts = time.time()
                if self._gui_pos_cache is not None and (now_ts - self._gui_pos_at) < self._gui_cache_ttl:
                    return list(self._gui_pos_cache)
                prev_fg = _win_get_foreground()
                try:
                    raw_pos = self.trader.position or []
                finally:
                    _win_restore_foreground(prev_fg)
                for p in raw_pos:
                    code = str(p.get("证券代码", ""))
                    vol = float(p.get("股票余额", 0) or 0)
                    if not code or vol <= 0:
                        continue
                    prefix = "bj" if code.startswith(("43", "83", "87", "88", "92")) else ("sh" if code.startswith(("6", "5")) else "sz")
                    cost = float(p.get("成本价", 0) or 0)
                    cur_px = float(p.get("市价", 0) or 0)
                    mv = float(p.get("市值", 0) or (vol * cur_px))
                    out.append({
                        "brokerId": "ths",
                        "symbol": prefix + code,
                        "market": "CN_STOCK",
                        "quantity": vol,
                        "availableQty": float(p.get("可用余额", 0) or 0),
                        "avgCost": cost,
                        "currentPrice": cur_px,
                        "marketValue": mv,
                        "unrealizedPnl": (cur_px - cost) * vol,
                    })
                self._gui_pos_cache = list(out)
                self._gui_pos_at = now_ts
            return out

    def orders(self):
        with self.lock:
            out = []
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                for o in (self.trader.query_stock_orders(self.acc) or []):
                    code = o.stock_code.split(".")[0]
                    prefix = "bj" if o.stock_code.endswith(".BJ") else ("sh" if o.stock_code.endswith(".SH") else "sz")
                    out.append({
                        "id": str(getattr(o, "order_id", "")),
                        "symbol": prefix + code,
                        "quantity": float(getattr(o, "order_volume", 0) or 0),
                        "filledQty": float(getattr(o, "traded_volume", 0) or 0),
                        "price": float(getattr(o, "price", 0) or 0),
                        "avgFillPrice": float(getattr(o, "traded_price", 0) or 0),
                        "statusCode": int(getattr(o, "order_status", 0) or 0),
                        "statusMsg": str(getattr(o, "status_msg", "")),
                    })
            return out

    def trades(self):
        with self.lock:
            out = []
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                for t in (self.trader.query_stock_trades(self.acc) or []):
                    code = t.stock_code.split(".")[0]
                    prefix = "bj" if t.stock_code.endswith(".BJ") else ("sh" if t.stock_code.endswith(".SH") else "sz")
                    out.append({
                        "tradeId": str(getattr(t, "traded_id", "")),
                        "orderId": str(getattr(t, "order_id", "")),
                        "symbol": prefix + code,
                        "quantity": float(getattr(t, "traded_volume", 0) or 0),
                        "price": float(getattr(t, "traded_price", 0) or 0),
                        "amount": float(getattr(t, "traded_amount", 0) or 0),
                        "tradedTime": int(getattr(t, "traded_time", 0) or 0),
                    })
            elif hasattr(self.trader, "today_trades"):
                for t in (self.trader.today_trades or []):
                    code = str(t.get("证券代码", ""))
                    if not code:
                        continue
                    prefix = "bj" if code.startswith(("43", "83", "87", "88", "92")) else ("sh" if code.startswith(("6", "5")) else "sz")
                    out.append({
                        "tradeId": str(t.get("成交编号", "")),
                        "orderId": str(t.get("合同编号", "")),
                        "symbol": prefix + code,
                        "quantity": float(t.get("成交数量", 0) or 0),
                        "price": float(t.get("成交均价", 0) or 0),
                        "amount": float(t.get("成交金额", 0) or 0),
                    })
            return out

    def place_order(self, payload):
        with self.lock:
            sym = payload["symbol"].lower()
            code6 = sym[-6:]
            side = payload["side"].upper()
            order_type = str(payload.get("type") or "MARKET").upper()
            raw_qty = int(float(payload["quantity"]))
            if side == "BUY":
                qty = (raw_qty // 100) * 100
                if qty < 100:
                    raise RuntimeError("A股买入委托数量必须至少为 100 股（1 手）")
            else:
                # A-share odd-lot sell rule: floor fractional shares (never round UP!)
                qty = raw_qty
                if qty <= 0:
                    raise RuntimeError("A股卖出数量必须大于 0")
            price = float(payload.get("price") or 0.0)
            px_digits = 3 if code6.startswith(("15", "16", "18", "50", "51", "52", "56", "58")) else 2
            if price > 0:
                price = round(price, px_digits)
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                from xtquant import xtconstant
                is_sh = sym.startswith("sh") or code6.startswith(("6", "5"))
                is_bj = sym.startswith("bj") or code6.startswith(("43", "83", "87", "88", "92"))
                xt_code = f"{code6}.BJ" if is_bj else (f"{code6}.SH" if is_sh else f"{code6}.SZ")
                direction = xtconstant.STOCK_BUY if side == "BUY" else xtconstant.STOCK_SELL
                if order_type == "LIMIT" and price > 0:
                    px_type = xtconstant.FIX_PRICE
                else:
                    # Unattended immediate-fill sweep: 5-level convert-to-cancel market order (falls back to LATEST_PRICE)
                    px_type = getattr(
                        xtconstant,
                        "MARKET_SH_CONVERT_5_CANCEL" if is_sh else "MARKET_SZ_CONVERT_5_CANCEL",
                        xtconstant.LATEST_PRICE,
                    )
                oid = self.trader.order_stock(self.acc, xt_code, direction, qty, px_type, price, "QuantPulse", "")
                if int(oid) <= 0:
                    raise RuntimeError(f"miniQMT 实盘拒单 (code={oid})，请检查可用资金、T+1 持仓与交易时段")
                return {
                    "id": str(oid),
                    "symbol": sym,
                    "side": side,
                    "quantity": qty,
                    "price": price,
                    "avgFillPrice": 0,
                    "status": "SUBMITTED",
                }
            # Desktop universal/ths unattended order with aggressive 0.5% marketable limit on MARKET orders
            exec_px = price
            if order_type == "MARKET" and exec_px > 0:
                exec_px = round(exec_px * (1.005 if side == "BUY" else 0.995), px_digits)
            if exec_px <= 0:
                raise RuntimeError("桌面客户端下单缺少有效委托价格，已拒绝发单")
            prev_fg = _win_get_foreground()
            try:
                if side == "BUY":
                    res = self.trader.buy(code6, price=exec_px, amount=qty)
                else:
                    res = self.trader.sell(code6, price=exec_px, amount=qty)
            finally:
                self._gui_acct_at = 0.0
                self._gui_pos_at = 0.0
                _win_restore_foreground(prev_fg)
            if not isinstance(res, dict) or not str(res.get("entrust_no", "")).strip():
                err_txt = str((res or {}).get("message") or (res or {}).get("error") or res or "券商客户端未返回有效委托编号")
                raise RuntimeError(f"桌面客户端委托未确认：{err_txt}")
            return {
                "id": str(res["entrust_no"]),
                "symbol": sym,
                "side": side,
                "quantity": qty,
                "price": exec_px,
                "avgFillPrice": 0,
                "status": "SUBMITTED",
            }

    def cancel_order(self, order_id: str):
        with self.lock:
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                rc = self.trader.cancel_order_stock(self.acc, int(order_id))
                return {"ok": rc == 0, "orderId": order_id, "code": rc}
            if hasattr(self.trader, "cancel_entrust"):
                prev_fg = _win_get_foreground()
                try:
                    self.trader.cancel_entrust(order_id)
                finally:
                    self._gui_acct_at = 0.0
                    self._gui_pos_at = 0.0
                    _win_restore_foreground(prev_fg)
                return {"ok": True, "orderId": order_id}
            return {"ok": False, "error": "当前客户端不支持撤单接口"}

    def cancel_all(self):
        with self.lock:
            canceled = 0
            if self.mode == "qmt":
                self._ensure_qmt_alive()
                for o in (self.trader.query_stock_orders(self.acc) or []):
                    st = int(getattr(o, "order_status", 0) or 0)
                    # QMT cancelable statuses: 49(未报), 50(已报), 51(已报待撤), 55(部成)
                    if st in (49, 50, 51, 55):
                        rc = self.trader.cancel_order_stock(self.acc, int(o.order_id))
                        if rc == 0:
                            canceled += 1
                return {"ok": True, "canceled": canceled}
            if hasattr(self.trader, "cancel_all_entrusts"):
                prev_fg = _win_get_foreground()
                try:
                    self.trader.cancel_all_entrusts()
                finally:
                    self._gui_acct_at = 0.0
                    self._gui_pos_at = 0.0
                    _win_restore_foreground(prev_fg)
                return {"ok": True, "canceled": -1}
            return {"ok": False, "error": "当前客户端不支持一键全撤"}


def main():
    parser = argparse.ArgumentParser(description="QuantPulse Direct A-Share Broker Gateway (miniQMT / 同花顺 / 通达信全自动直连)")
    parser.add_argument("--mode", choices=["auto", "qmt", "universal", "ths", "tdx"], default="auto")
    parser.add_argument("--host", default="127.0.0.1", help="Bind address (use 0.0.0.0 with --token for Mac remote direct trading)")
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
            try:
                if self.path == "/health":
                    backend.health_check()
                    return self._json(200, {
                        "ok": True,
                        "mode": backend.mode,
                        "brokerLabel": backend.broker_name,
                        "accountId": backend.account_id,
                    })
                if self.path == "/account":
                    return self._json(200, backend.account())
                if self.path == "/positions":
                    return self._json(200, backend.positions())
                if self.path == "/orders":
                    return self._json(200, backend.orders())
                if self.path == "/trades":
                    return self._json(200, backend.trades())
                self._json(404, {"error": "not found"})
            except Exception as exc:
                self._json(500, {"ok": False, "error": str(exc)})

        def do_POST(self):
            if not self._auth():
                return self._json(401, {"error": "unauthorized"})
            try:
                n = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(n) or b"{}")
                if self.path == "/order":
                    return self._json(200, backend.place_order(body))
                if self.path == "/cancel":
                    return self._json(200, backend.cancel_order(str(body.get("orderId", ""))))
                if self.path == "/cancel-all":
                    return self._json(200, backend.cancel_all())
                self._json(404, {"error": "not found"})
            except Exception as exc:
                self._json(500, {"ok": False, "error": str(exc)})

    print(f"[QuantPulse CN Direct Broker Gateway ({backend.mode} · {backend.broker_name})] Listening on http://{args.host}:{args.port}")
    ThreadingHTTPServer((args.host, args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
