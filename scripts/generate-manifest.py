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

manifest = {
    "app": "QuantPulse",
    "version": VERSION,
    "buildTimestamp": BUILD_TS,
    "buildTimeISO": datetime.fromtimestamp(BUILD_TS, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "commit": COMMIT,
    "portalUrl": "https://zhifuxue.github.io/quantpulse/",
    "githubUrl": "https://github.com/ZhifuXue/quantpulse",
    "driveFolderUrl": f"https://drive.google.com/drive/folders/{DRIVE_FOLDER_ID}",
    "preserveUserData": True,
    "notes": "QuantPulse 脉动量化更新：升级至逐品种 10 批次零重叠长周期真数据验证（最高 2,400–3,000 根多年 K 线，腾讯 2 年分块前复权/币安翻页/Yahoo 10-15 年）+ 5 大真实历史极端行情窗口自动压测（崩盘/闪崩/绞肉/V反/主升）；全面强化进取型极端抗压架构（下行半波动率满血控仓、3.8→2.3→1.25×ATR 三阶变色龙移动棘轮、两阶段投降衰竭 V 反狙击、EXP3 黑天鹅反射、实盘 TrailingStopPrice 保护及第 8 套脚本 tpl_aggressive_extreme_alpha），同步池化 JS 沙箱提速。",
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
