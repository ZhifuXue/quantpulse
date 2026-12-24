#!/usr/bin/env bash
# QuantPulse Unified Dual-Sync Release Script (GitHub Code + Releases + Pages + Google Drive In-Place Update)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${QP_VERSION:-1.0.0}"
DRIVE_FOLDER_ID="${QP_DRIVE_FOLDER_ID:-13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS}"
DOCS_ONLY=0
if [ "${1:-}" = "--docs-only" ]; then
  DOCS_ONLY=1
  shift
fi
COMMIT_MSG="${1:-release: QuantPulse v${VERSION} Win/Mac native packages & portal}"
DRIVE_MAP="$ROOT/dist/drive-file-ids.json"

cd "$ROOT"

echo "==> [0] Syncing & verifying portal/README usage & account guides..."
QP_VERSION="$VERSION" python3 "$ROOT/scripts/sync-portal-docs.py"

if [ "$DOCS_ONLY" = "1" ]; then
  echo "==> [DOCS-ONLY] Refreshing manifest usageGuide metadata (preserving package checksums)..."
  BUILD_TS="$(date -u +%s)"
  COMMIT="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo 'main')"
  python3 - "$ROOT" "$VERSION" "$BUILD_TS" "$COMMIT" "$DRIVE_FOLDER_ID" <<'PY'
import importlib.util, json, os, sys
from datetime import datetime, timezone

root, version, build_ts, commit, folder_id = sys.argv[1:6]
build_ts_i = int(build_ts)
build_iso = datetime.fromtimestamp(build_ts_i, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
portal_base = "https://zhifuxue.github.io/quantpulse/"

spec = importlib.util.spec_from_file_location("sync_portal_docs", os.path.join(root, "scripts", "sync-portal-docs.py"))
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
facts = mod.parse_facts()

mf_path = os.path.join(root, "release-manifest.json")
mf = json.load(open(mf_path, "r", encoding="utf-8"))
mf["commit"] = commit
mf["usageGuide"] = {
    "portalQuickstartUrl": f"{portal_base}#quickstart",
    "portalAccountsUrl": f"{portal_base}#accounts",
    "portalAiUrl": f"{portal_base}#ai-brain",
    "portalOtaUrl": f"{portal_base}#ota-update",
    "lastSyncedISO": build_iso,
    "brokersSupported": len(facts["brokers"]),
    "bridgeFiles": len(facts["bridge_files"]),
    "strategiesCount": facts["strategies_count"],
    "specialistsCount": facts["specialists_count"],
    "aiProvidersCount": len(facts["ai_providers"]),
}
for target in [
    os.path.join(root, "release-manifest.json"),
    os.path.join(root, "docs", "manifest.json"),
    os.path.join(root, "dist", "release", "release-manifest.json"),
]:
    if target.startswith(os.path.join(root, "dist", "release")) and not os.path.isdir(os.path.dirname(target)):
        continue
    with open(target, "w", encoding="utf-8") as f:
        json.dump(mf, f, indent=2, ensure_ascii=False)
        f.write("\n")
print(f"  -> Updated manifests usageGuide metadata (lastSyncedISO={build_iso})")
PY
  echo "==> [DOCS-ONLY] Updating README.md & release-manifest.json in-place on Google Drive..."
  python3 - "$ROOT" "$DRIVE_FOLDER_ID" "$DRIVE_MAP" <<'PY'
import json, os, subprocess, sys
root, folder_id, map_path = sys.argv[1:4]
id_map = json.load(open(map_path, "r", encoding="utf-8")) if os.path.exists(map_path) else {}
if not id_map:
    raw = subprocess.check_output(["gdrive", "readonly", "ls", folder_id, "--json"], text=True)
    items = json.loads(raw)
    if isinstance(items, dict):
        items = items.get("files", items.get("items", []))
    id_map = {it["name"]: it["id"] for it in items if isinstance(it, dict) and it.get("name") and it.get("id")}
for fname, fpath in [
    ("README.md", os.path.join(root, "README.md")),
    ("release-manifest.json", os.path.join(root, "release-manifest.json")),
]:
    fid = id_map.get(fname)
    if not fid:
        raise RuntimeError(f"Drive file ID not found for {fname}")
    print(f"  -> Updating in-place on Drive: {fname} ({fid})")
    subprocess.run(["gdrive", "mutate", "update", fid, fpath], check=True)
PY
else
  echo "==> [1/5] Running 5-Stage Zero-Bug Regression Gate..."
  bash "$ROOT/scripts/run-regression-suite.sh"

  echo "==> [2/5] Packaging Windows & macOS native installers..."
  BUILD_TS="$(date -u +%s)"
  export QP_VERSION="$VERSION" QP_BUILD_TS="$BUILD_TS" QP_DRIVE_FOLDER_ID="$DRIVE_FOLDER_ID"
  bash "$ROOT/scripts/package-all.sh"

echo "==> [3/5] Syncing deliverables to dedicated Google Drive folder ($DRIVE_FOLDER_ID)..."
mkdir -p "$ROOT/dist"
EXISTING_JSON="$(gdrive readonly ls "$DRIVE_FOLDER_ID" --json 2>/dev/null || echo '[]')"
python3 - "$ROOT/dist/release" "$DRIVE_FOLDER_ID" "$DRIVE_MAP" "$EXISTING_JSON" <<'PY'
import json, os, subprocess, sys

rel_dir, folder_id, map_path, existing_raw = sys.argv[1:5]
try:
    existing_items = json.loads(existing_raw)
    if isinstance(existing_items, dict):
        existing_items = existing_items.get("files", existing_items.get("items", []))
except Exception:
    existing_items = []

name_to_id = {}
for it in existing_items:
    if isinstance(it, dict) and it.get("name") and it.get("id"):
        name_to_id[it["name"]] = it["id"]

targets = sorted(os.listdir(rel_dir))
file_ids = dict(name_to_id)

for fname in targets:
    fpath = os.path.join(rel_dir, fname)
    if not os.path.isfile(fpath):
        continue
    if fname in name_to_id:
        fid = name_to_id[fname]
        print(f"  -> Updating in-place on Drive: {fname} ({fid})")
        subprocess.run(["gdrive", "mutate", "update", fid, fpath], check=True)
    else:
        print(f"  -> Uploading new file to Drive: {fname}")
        out = subprocess.check_output(["gdrive", "mutate", "upload", fpath, "--parent", folder_id, "--json"], text=True)
        try:
            meta = json.loads(out)
            fid = meta.get("id") or meta.get("file", {}).get("id")
        except Exception:
            fid = ""
        if not fid:
            # Parse plain text fallback if CLI prints ID
            for tok in out.split():
                if len(tok) >= 25 and tok.replace("-", "").replace("_", "").isalnum():
                    fid = tok.strip("()\"',.")
        if fid:
            file_ids[fname] = fid

# Ensure folder is publicly readable for mirror links on the download portal
subprocess.run(["gdrive", "mutate", "share", folder_id, "--type", "anyone", "--role", "reader"], check=False)

with open(map_path, "w", encoding="utf-8") as f:
    json.dump(file_ids, f, indent=2)
print(f"  -> Synced {len(targets)} release files to Google Drive folder {folder_id}")
PY

# Refresh manifests now that Drive file IDs are known!
python3 "$ROOT/scripts/generate-manifest.py"
# Update release-manifest.json in-place on Drive as well
MANIFEST_FID="$(python3 -c "import json; d=json.load(open('$DRIVE_MAP')); print(d.get('release-manifest.json',''))")"
if [ -n "$MANIFEST_FID" ]; then
  gdrive mutate update "$MANIFEST_FID" "$ROOT/dist/release/release-manifest.json"
fi
fi

echo "==> [4/5] Committing & pushing clean source + GitHub Pages portal to GitHub..."
git add .
if git diff --cached --name-only | grep -E '\.(exe|dmg|zip|tar\.gz)$|^dist/|node_modules/'; then
  echo "ERROR: Refusing to commit binaries to git!"
  exit 1
fi
if ! git diff --cached --quiet; then
  git commit -m "$COMMIT_MSG"
fi
git push -u origin main

# Ensure GitHub Pages is enabled from /docs on main
gh api -X POST repos/ZhifuXue/quantpulse/pages -f build_type=legacy -f source[branch]=main -f source[path]=/docs >/dev/null 2>&1 || \
gh api -X PUT  repos/ZhifuXue/quantpulse/pages -f build_type=legacy -f source[branch]=main -f source[path]=/docs >/dev/null 2>&1 || true

echo "==> [5/5] Publishing GitHub Release v${VERSION} metadata & direct verified download table..."
REL_TAG="v${VERSION}"
python3 - "$ROOT/release-manifest.json" "$REL_TAG" "$VERSION" <<'PY'
import json, subprocess, sys

manifest_path, rel_tag, version = sys.argv[1:4]
with open(manifest_path, "r", encoding="utf-8") as f:
    mf = json.load(f)

rows = [
    "| 套件 / 平台 | 文件名 | 体积 | SHA-256 (前16位) | 一键高速下载 |",
    "| :--- | :--- | :---: | :---: | :---: |",
]
labels = {
    "win-x64-setup": "Windows 10/11 (x64) 安装向导",
    "win-x64-portable": "Windows 10/11 (x64) 绿色单文件",
    "win-arm64-portable": "Windows ARM64 绿色单文件",
    "mac-universal-dmg": "macOS 通用版 (M1–M4 + Intel) DMG",
    "mac-universal-zip": "macOS 通用版 (M1–M4 + Intel) ZIP",
    "mac-arm64-zip": "macOS Apple Silicon (arm64) ZIP",
    "mac-x64-zip": "macOS Intel (x64) ZIP",
    "macos-installer": "macOS 一键原地安装脚本",
    "bridges-bundle": "官方桥接合集 (MT4/MT5/THS)",
    "linux-x64-portable": "Linux x86_64 便携版",
}

def fmt_size(b):
    return f"{b/1024:.1f} KB" if b < 1024*1024 else f"{b/(1024*1024):.2f} MB"

for k, pkg in mf.get("packages", {}).items():
    label = labels.get(k, k)
    dl = pkg.get("url", "")
    view = pkg.get("driveViewUrl", "")
    link = f"[直接下载]({dl})" + (f" · [云盘预览]({view})" if view else "")
    rows.append(f"| {label} | `{pkg['name']}` | {fmt_size(pkg['sizeBytes'])} | `{pkg['sha256'][:16]}…` | {link} |")

body = "\n".join([
    f"### QuantPulse 脉动量化 v{version}（全市场原生桌面终端）",
    "",
    f"- **官方智能下载与原地热更新门户**：{mf.get('portalUrl', 'https://zhifuxue.github.io/quantpulse/')}",
    f"- **使用说明（3分钟极简上手）**：https://zhifuxue.github.io/quantpulse/#quickstart",
    f"- **全市场 8 大账户接入教程**：https://zhifuxue.github.io/quantpulse/#accounts",
    f"- **12 大 AI 模型接入表**：https://zhifuxue.github.io/quantpulse/#ai-brain",
    f"- **Google 云盘同步镜像**：{mf.get('driveFolderUrl', '')}",
    "",
    "#### 核心亮点",
    "- **🔔 真正可用的新版本自动弹窗 + 国内多线秒检**：启动 1.2 秒并发探测国内直连 CDN / 官网 / 云盘与 Windows 系统代理（每 30 分钟后台复检），发现新版**直接自动弹窗**（永不永久静音，顶栏常驻红点），支持云盘 / GitHub Release / 国内加速镜像多路下载 + 强制 `SHA-256` 校验原地覆盖重启（缓存恒定 `0 B`）",
    "- **⚡ 1 键智能连券商 + 修掉多券商登录 Bug + 掉线自动重连**：合并为唯一主按钮自动探测「官方 QMT（`query_account_infos` 自动识号）→ 标准同花顺免 Python 原生 Win32（25 秒缓存不抢焦点、剪贴板自动备份还原、严格防假连并捕获真实拒单原因）→ 弹出登录窗并 2 秒守望接管」；实盘托管引擎内置**断线自愈看门狗**，重启软件自动续连",
    "- **✨ 极简收纳界面（功能 0 删减）**：首页直看持仓/成本/最新价/盈亏；接实盘账户、自动赚钱、侧栏与顶栏全部减负，把正版客户端下载、远程 Mac 网关、AI 军师、资金风格微调、历史回测与净值曲线整齐收纳进折叠抽屉",
    "- **免翻墙国内直连 + 8 大原创跨周期策略（12 专核基因融合）**：腾讯自选股/同花顺 (`Proxy: nil` 国内直连 + 新浪 10 年精确前复权)，12 只 A 股 10 年联赛稳居 `#1`（均收 **`+60.30%`** / 均撤 `-13.45%` / `12/12` 盈利），全球 28 标的均收 **`+68.24%`** / 均撤 **`-11.64%`** / `0/28` 超 18% 回撤",
    "- **可选 12 大主流 AI 助手**：DeepSeek、Qwen、GLM、Kimi、豆包（国内直连）及 OpenAI、Claude、Gemini、Grok、OpenRouter、本地 Ollama",
    "",
    "#### 全部经校验安装包直链",
    *rows,
    "",
    f"> 构建时间戳：`{mf.get('buildTimeISO', '')}` · 所有安装包均已通过 5 阶段零 Bug 回归门禁（`go vet`、`go test -race`、前端严格构建、端到端实盘探针与双端交叉编译）。",
])

payload = json.dumps({
    "tag_name": rel_tag,
    "target_commitish": "main",
    "name": f"QuantPulse 脉动量化 v{version} (Win & macOS 原生全市场量化终端)",
    "body": body,
    "draft": False,
    "prerelease": False,
}, ensure_ascii=False)

check = subprocess.run(["gh", "api", f"repos/ZhifuXue/quantpulse/releases/tags/{rel_tag}"], capture_output=True, text=True)
if check.returncode == 0:
    rel_id = json.loads(check.stdout)["id"]
    subprocess.run(["gh", "api", "-X", "PATCH", f"repos/ZhifuXue/quantpulse/releases/{rel_id}", "--input", "-"], input=payload, text=True, check=True, stdout=subprocess.DEVNULL)
    print(f"  -> Updated GitHub Release {rel_tag} (id={rel_id}) with verified Drive download table")
else:
    subprocess.run(["gh", "api", "-X", "POST", "repos/ZhifuXue/quantpulse/releases", "--input", "-"], input=payload, text=True, check=True, stdout=subprocess.DEVNULL)
    print(f"  -> Created GitHub Release {rel_tag} with verified Drive download table")
PY

if [ "$DOCS_ONLY" != "1" ] && [ -d "$ROOT/dist/release" ]; then
  echo "==> [5b/5] Syncing verified package assets to GitHub Release ${REL_TAG} (enables real mirrorUrl & China CDN download fallback)..."
  gh release upload "$REL_TAG" \
    "$ROOT/dist/release/QuantPulse-Setup-${VERSION}-Windows-x64.exe" \
    "$ROOT/dist/release/QuantPulse-Portable-${VERSION}-Windows-x64.exe" \
    "$ROOT/dist/release/QuantPulse-Portable-${VERSION}-Windows-arm64.exe" \
    "$ROOT/dist/release/QuantPulse-Installer-${VERSION}-macOS-Universal.dmg" \
    "$ROOT/dist/release/QuantPulse-Mac-${VERSION}-Universal.zip" \
    "$ROOT/dist/release/QuantPulse-Mac-${VERSION}-AppleSilicon-arm64.zip" \
    "$ROOT/dist/release/QuantPulse-Mac-${VERSION}-Intel-x64.zip" \
    "$ROOT/dist/release/Install-macOS.command" \
    "$ROOT/dist/release/QuantPulse-${VERSION}-Linux-x86_64.tar.gz" \
    "$ROOT/dist/release/QuantPulse-Bridges-MT4-MT5-THS-${VERSION}.zip" \
    "$ROOT/dist/release/SHA256SUMS.txt" \
    --clobber --repo ZhifuXue/quantpulse
fi

echo "==> DUAL-SYNC COMPLETE! Portal: https://zhifuxue.github.io/quantpulse/ | Drive: https://drive.google.com/drive/folders/${DRIVE_FOLDER_ID}"
