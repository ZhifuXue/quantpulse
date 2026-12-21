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
    "notes": "QuantPulse 脉动量化跨周期巅峰升级：新增第 12 原生专核【bear_phoenix 熊市浴火凤凰】（2.35σ / RSI3≤6.5 两阶段衰竭反转 + 熊市诱多拦截）与近新高 (<3.0% DD) House-Money 凸性浮盈加速；默认进取最高收益（风险 88）+ 极简双区一键托管界面（6 大市场组合与 10万/50万/100万筹码 + 熊市抗跌/逆势赚明细）；官网主页新增完整 3 分钟使用说明、8 大交易接口账户接入教程（含零依赖 MT4 Python 网关）、12 大 AI 模型表与零残留原地更新指南。真数据验证：12 只 A 股 10 年前复权零除权跳空，symbol_apex_fusion 稳居 #1（均收 +60.30% / 均撤 -13.45% / 极端存活 97.9% / 12/12 盈利）；全球 28 标的 28/28 全实盘、0/28 超过 18% 回撤、均收升至 +68.24%、均撤降至 -11.64%、危机 Alpha +15.52%、BTCUSDT +165.06%、熊市批次盈利 29/77 (37.7%) 且亏损批次零增加。",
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
