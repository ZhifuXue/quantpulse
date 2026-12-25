#!/usr/bin/env python3
"""Generates release-manifest.json and docs/manifest.json with exact SHA-256 hashes, byte sizes,
and multi-CDN China-accessible (zero-VPN) + Google Drive download URLs."""
import hashlib
import json
import os
import re
import sys
from datetime import datetime, timezone

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST = os.path.join(ROOT, "dist", "release")


def read_default_version() -> str:
    vf = os.path.join(ROOT, "VERSION")
    if os.path.exists(vf):
        v = open(vf, "r", encoding="utf-8").read().strip()
        if v:
            return v
    return "1.1.0"


def canonical_slot(fname: str) -> str:
    """Normalize versioned filenames so e.g. QuantPulse-Setup-1.0.0-Windows-x64.exe and 1.1.0 share one Drive slot."""
    return re.sub(r"-\d+\.\d+\.\d+(?=-|\.)", "-VERSION", fname)


VERSION = os.environ.get("QP_VERSION", "").strip() or read_default_version()
BUILD_TS = int(os.environ.get("QP_BUILD_TS", str(int(datetime.now(timezone.utc).timestamp()))))
COMMIT = os.environ.get("QP_COMMIT", "").strip() or "release"
OTA_TAG = os.environ.get("QP_OTA_TAG", "").strip() or f"ota-v{VERSION}"
DRIVE_FOLDER_ID = os.environ.get("QP_DRIVE_FOLDER_ID", "13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS")
DRIVE_MAP_PATH = os.path.join(ROOT, "dist", "drive-file-ids.json")
# jsDelivr /gh/ serves individual files up to 20 MB (20,971,520 B); stay safely below 19.5 MB for primary jsDelivr links.
JSDELIVR_MAX_BYTES = 19_500_000

drive_ids = {}
drive_ids_by_slot = {}
if os.path.exists(DRIVE_MAP_PATH):
    with open(DRIVE_MAP_PATH, "r", encoding="utf-8") as f:
        drive_ids = json.load(f)
    for k, v in drive_ids.items():
        drive_ids_by_slot[canonical_slot(k)] = v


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
    size_bytes = os.path.getsize(fpath)
    digest = sha256_file(fpath)
    fid = drive_ids.get(fname) or drive_ids_by_slot.get(canonical_slot(fname), "")

    # Immutable version-tagged CDN & China mirror URLs (zero VPN required, zero stale branch cache!)
    raw_url = f"https://raw.githubusercontent.com/ZhifuXue/quantpulse/{OTA_TAG}/{fname}"
    jsdelivr_url = f"https://cdn.jsdelivr.net/gh/ZhifuXue/quantpulse@{OTA_TAG}/{fname}"
    fastly_url = f"https://fastly.jsdelivr.net/gh/ZhifuXue/quantpulse@{OTA_TAG}/{fname}"
    gcore_url = f"https://gcore.jsdelivr.net/gh/ZhifuXue/quantpulse@{OTA_TAG}/{fname}"
    ghproxy1_url = f"https://gh-proxy.org/{raw_url}"
    ghproxy2_url = f"https://gh-proxy.com/{raw_url}"
    drive_dl = f"https://drive.usercontent.google.com/download?id={fid}&export=download&confirm=t" if fid else ""

    # jsDelivr blocks .exe files with HTTP 403; gh-proxy.org & gh-proxy.com return HTTP 200 in ~0.08s
    # with exact Content-Length for ALL formats (.exe, .zip, .dmg, .tar.gz) in Mainland China without VPN!
    is_exe = fname.lower().endswith(".exe")
    primary_url = ghproxy1_url
    mirror_url = ghproxy2_url
    fallbacks = [ghproxy1_url, ghproxy2_url]
    if not is_exe and size_bytes <= JSDELIVR_MAX_BYTES:
        fallbacks.extend([jsdelivr_url, fastly_url, gcore_url])
    fallbacks.append(raw_url)

    if drive_dl:
        fallbacks.append(drive_dl)

    entry = {
        "name": fname,
        "url": primary_url,
        "mirrorUrl": mirror_url,
        "fallbackUrls": fallbacks,
        "sizeBytes": size_bytes,
        "sha256": digest,
    }
    if fid:
        entry["fileId"] = fid
        entry["driveUrl"] = drive_dl
        entry["driveViewUrl"] = f"https://drive.google.com/file/d/{fid}/view"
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
    "otaTag": OTA_TAG,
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
    "notes": (
        f"v{VERSION} 全功能深度压测与 20 项实战 Bug 一次性清零版："
        "① 多账户与实时推送彻底隔离：修复切换实盘/模拟盘导致 WebSocket 断线重连、空持仓广播误清另一账户持仓、直连实盘奇数轮询被旧实盘账本覆盖、杠杆外汇/空持仓总资产显示偏差；"
        "② 全自动量化与粘贴导入更稳健：修复 3 秒实盘账本在「自动炒股」页被忽略回退模拟盘、重复点击启动生成重复策略互相打架、移动止损自动平仓漏推实时资产、港股平仓/下单小数股、智能粘贴持仓漏识 5 位无前缀港股代码（如 00700/09988）、A 股 T+1 阻塞卖出缺少中文说明；"
        "③ 策略脚本沙箱防卡死加固：自定义 JS 策略新增 onBar 死循环即时拦截与 260 根回测连续超时 0.3 秒自动熔断（原最多卡死 31 秒），全部 27 个内置技术指标函数增加零/负周期越界防崩溃保护；"
        "④ 界面与交互全面兜底：修复快速切股时个股新闻旧请求覆盖新股资讯的竞态、为全部异步按钮补齐异常提示、修复写策略错误标色与「⚙ 更多」下拉框裁剪、专业版新增自定义脚本删除按钮与美股 Alpaca 部署选项、1024px 窄屏全 7 页零溢出自适应。"
    ),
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

print(f"Generated release manifests with {len(packages)} verified packages (v{VERSION}, tag={OTA_TAG}, ts={BUILD_TS}, commit={COMMIT})")
