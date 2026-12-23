#!/usr/bin/env python3
"""Generates release-manifest.json and docs/manifest.json with exact SHA-256 hashes & byte sizes."""
import hashlib
import json
import os
import sys
from datetime import datetime, timezone

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST = os.path.join(ROOT, "dist", "release")
VERSION = os.environ.get("QP_VERSION", "1.0.0")
BUILD_TS = int(os.environ.get("QP_BUILD_TS", str(int(datetime.now(timezone.utc).timestamp()))))
COMMIT = os.environ.get("QP_COMMIT", "main")
DRIVE_FOLDER_ID = os.environ.get("QP_DRIVE_FOLDER_ID", "13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS")
DRIVE_MAP_PATH = os.path.join(ROOT, "dist", "drive-file-ids.json")

drive_ids = {}
if os.path.exists(DRIVE_MAP_PATH):
    with open(DRIVE_MAP_PATH, "r", encoding="utf-8") as f:
        drive_ids = json.load(f)


def sha256_file(path: str) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


pkg_specs = {
    "win-x64-setup": f"QuantPulse-Setup-{VERSION}-Windows-x64.exe",
    "win-x64-portable": f"QuantPulse-Portable-{VERSION}-Windows-x64.exe",
    "win-arm64-portable": f"QuantPulse-Portable-{VERSION}-Windows-arm64.exe",
    "mac-universal-dmg": f"QuantPulse-Installer-{VERSION}-macOS-Universal.dmg",
    "mac-universal-zip": f"QuantPulse-Mac-{VERSION}-Universal.zip",
    "mac-arm64-zip": f"QuantPulse-Mac-{VERSION}-AppleSilicon-arm64.zip",
    "mac-x64-zip": f"QuantPulse-Mac-{VERSION}-Intel-x64.zip",
    "macos-installer": "Install-macOS.command",
    "linux-x64-portable": f"QuantPulse-{VERSION}-Linux-x86_64.tar.gz",
    "bridges-bundle": f"QuantPulse-Bridges-MT4-MT5-THS-{VERSION}.zip",
}

packages = {}
for key, fname in pkg_specs.items():
    fpath = os.path.join(DIST, fname)
    if not os.path.exists(fpath):
        continue
    gh_url = f"https://github.com/ZhifuXue/quantpulse/releases/download/v{VERSION}/{fname}"
    fid = drive_ids.get(fname)
    if fid:
        drive_dl = f"https://drive.usercontent.google.com/download?id={fid}&export=download&confirm=t"
        entry = {
            "name": fname,
            "fileId": fid,
            "url": drive_dl,
            "driveViewUrl": f"https://drive.google.com/file/d/{fid}/view",
            "mirrorUrl": gh_url,
            "sizeBytes": os.path.getsize(fpath),
            "sha256": sha256_file(fpath),
        }
    else:
        entry = {
            "name": fname,
            "url": gh_url,
            "sizeBytes": os.path.getsize(fpath),
            "sha256": sha256_file(fpath),
        }
    packages[key] = entry

build_iso = datetime.fromtimestamp(BUILD_TS, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
portal_base = "https://zhifuxue.github.io/quantpulse/"

# Pull authoritative counts directly from Go backend via sync-portal-docs.py
usage_counts = {"brokersSupported": 8, "bridgeFiles": 5, "strategiesCount": 8, "specialistsCount": 12, "aiProvidersCount": 12}
try:
    sys.path.insert(0, os.path.join(ROOT, "scripts"))
    import importlib.util
    spec = importlib.util.spec_from_file_location("sync_portal_docs", os.path.join(ROOT, "scripts", "sync-portal-docs.py"))
    if spec and spec.loader:
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        facts = mod.parse_facts()
        usage_counts = {
            "brokersSupported": len(facts["brokers"]),
            "bridgeFiles": len(facts["bridge_files"]),
            "strategiesCount": facts["strategies_count"],
            "specialistsCount": facts["specialists_count"],
            "aiProvidersCount": len(facts["ai_providers"]),
        }
except Exception:
    pass

manifest = {
    "app": "QuantPulse",
    "version": VERSION,
    "buildTimestamp": BUILD_TS,
    "buildTimeISO": build_iso,
    "commit": COMMIT,
    "portalUrl": portal_base,
    "githubUrl": "https://github.com/ZhifuXue/quantpulse",
    "driveFolderUrl": f"https://drive.google.com/drive/folders/{DRIVE_FOLDER_ID}",
    "preserveUserData": True,
    "usageGuide": {
        "portalQuickstartUrl": f"{portal_base}#quickstart",
        "portalAccountsUrl": f"{portal_base}#accounts",
        "portalAiUrl": f"{portal_base}#ai-brain",
        "portalOtaUrl": f"{portal_base}#ota-update",
        "lastSyncedISO": build_iso,
        **usage_counts,
    },
    "notes": "本次全自动直连券商实盘重磅升级：① 彻底去除人工手动跟单，100% 聚焦软件直连券商实盘接口无人值守自动交易：A 股提供「券商官方 miniQMT 毫秒直连（支持五档市价成交/撤单/断线重连/Windows 进程自动探测）」「纯 Go 免 Python 原生 Win32 同花顺/全券商下单端直连（免开 QMT、支持国投等 100+ 券商）」及「Win/Mac 通用远程券商网关直连」3 条全自动通道；② 「自动赚钱」自动选中已直连的实盘券商接口，策略成交后立刻自动回写并同步券商真实余额与持仓到首页；③ 同步升级黄金外汇 MT5/MT4 原生免 Python 直连、币安/欧易/美股 Alpaca 官方接口直连与顶栏/左下角一键原地更新。",
    "packages": packages,
}

for target in [
    os.path.join(ROOT, "release-manifest.json"),
    os.path.join(ROOT, "docs", "manifest.json"),
    os.path.join(DIST, "release-manifest.json"),
]:
    os.makedirs(os.path.dirname(target), exist_ok=True)
    with open(target, "w", encoding="utf-8") as f:
        json.dump(manifest, f, indent=2, ensure_ascii=False)
        f.write("\n")

print(f"Generated release manifests with {len(packages)} verified packages (v{VERSION}, ts={BUILD_TS})")
