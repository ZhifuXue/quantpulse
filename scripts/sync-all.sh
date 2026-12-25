#!/usr/bin/env bash
# QuantPulse Unified Dual-Sync Release Script (GitHub Code + Releases + Pages + Orphan CDN Tag + Google Drive In-Place Update)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION_FILE="$ROOT/VERSION"
DEFAULT_VERSION="$(tr -d '[:space:]' < "$VERSION_FILE" 2>/dev/null || echo '1.1.0')"
VERSION="${QP_VERSION:-$DEFAULT_VERSION}"
DRIVE_FOLDER_ID="${QP_DRIVE_FOLDER_ID:-13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS}"
DOCS_ONLY=0

while [ $# -gt 0 ]; do
  case "${1:-}" in
    --docs-only)
      DOCS_ONLY=1
      shift
      ;;
    --version)
      VERSION="$2"
      printf '%s\n' "$VERSION" > "$VERSION_FILE"
      shift 2
      ;;
    --bump)
      BUMP_KIND="${2:-patch}"
      VERSION="$(python3 - "$VERSION" "$BUMP_KIND" <<'PY'
import sys
v, kind = sys.argv[1], sys.argv[2]
maj, min_, pat = [int(x) for x in (v.split(".") + ["0", "0"])[:3]]
if kind == "major":
    maj, min_, pat = maj + 1, 0, 0
elif kind == "minor":
    min_, pat = min_ + 1, 0
else:
    pat += 1
print(f"{maj}.{min_}.{pat}")
PY
)"
      printf '%s\n' "$VERSION" > "$VERSION_FILE"
      shift 2
      ;;
    *)
      break
      ;;
  esac
done

COMMIT_MSG="${1:-release: QuantPulse v${VERSION} Win/Mac native packages & portal}"
DRIVE_MAP="$ROOT/dist/drive-file-ids.json"
OTA_TAG="ota-v${VERSION}"

cd "$ROOT"

echo "==> [0] Syncing & verifying portal/README usage & account guides (v${VERSION})..."
QP_VERSION="$VERSION" python3 "$ROOT/scripts/sync-portal-docs.py"

if [ "$DOCS_ONLY" = "1" ]; then
  echo "==> [DOCS-ONLY] Refreshing manifest usageGuide metadata (preserving package checksums)..."
  BUILD_TS="$(date -u +%s)"
  COMMIT="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo 'release')"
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

  echo "==> [2/5] Packaging Windows & macOS native installers (v${VERSION})..."
  BUILD_TS="$(date -u +%s)"
  COMMIT="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo 'release')"
  export QP_VERSION="$VERSION" QP_BUILD_TS="$BUILD_TS" QP_COMMIT="$COMMIT" QP_OTA_TAG="$OTA_TAG" QP_DRIVE_FOLDER_ID="$DRIVE_FOLDER_ID"
  bash "$ROOT/scripts/package-all.sh"

  echo "==> [3a/5] Syncing deliverables in-place (with version rename, zero duplicates) to Drive folder ($DRIVE_FOLDER_ID)..."
  mkdir -p "$ROOT/dist"
  EXISTING_JSON="$(gdrive readonly ls "$DRIVE_FOLDER_ID" --json 2>/dev/null || echo '[]')"
  python3 - "$ROOT/dist/release" "$DRIVE_FOLDER_ID" "$DRIVE_MAP" "$EXISTING_JSON" <<'PY'
import json, os, re, subprocess, sys, time

rel_dir, folder_id, map_path, existing_raw = sys.argv[1:5]

def canonical_slot(name: str) -> str:
    return re.sub(r"-\d+\.\d+\.\d+(?=-|\.)", "-VERSION", name)

def run_gdrive_retry(cmd, capture=False):
    waits = [6, 15, 30, 45, 65]
    for attempt in range(len(waits) + 1):
        res = subprocess.run(cmd, text=True, capture_output=True)
        if res.returncode == 0:
            if not capture and res.stdout.strip():
                print(res.stdout.strip(), flush=True)
            time.sleep(1.0)
            return res.stdout
        err_text = (res.stderr or "") + (res.stdout or "")
        transient = any(k in err_text for k in ("RATE_LIMIT_EXCEEDED", "rateLimitExceeded", "Quota exceeded", "429", "503", "500"))
        if transient and attempt < len(waits):
            w = waits[attempt]
            print(f"    [retry {attempt+1}/{len(waits)}] Drive transient limit, waiting {w}s...", flush=True)
            time.sleep(w)
            continue
        sys.stderr.write(err_text)
        raise subprocess.CalledProcessError(res.returncode, cmd, res.stdout, res.stderr)

try:
    existing_items = json.loads(existing_raw)
    if isinstance(existing_items, dict):
        existing_items = existing_items.get("files", existing_items.get("items", []))
except Exception:
    existing_items = []

name_to_id = {}
slot_to_item = {}
for it in existing_items:
    if isinstance(it, dict) and it.get("name") and it.get("id"):
        name_to_id[it["name"]] = it["id"]
        slot_to_item[canonical_slot(it["name"])] = (it["name"], it["id"])

targets = sorted(os.listdir(rel_dir))
file_ids = {}

for fname in targets:
    fpath = os.path.join(rel_dir, fname)
    if not os.path.isfile(fpath):
        continue
    slot = canonical_slot(fname)
    if fname in name_to_id:
        fid = name_to_id[fname]
        print(f"  -> Updating in-place on Drive: {fname} ({fid})", flush=True)
        run_gdrive_retry(["gdrive", "mutate", "update", fid, fpath])
        file_ids[fname] = fid
    elif slot in slot_to_item:
        old_name, fid = slot_to_item[slot]
        print(f"  -> Updating & renaming in-place on Drive: {old_name} -> {fname} ({fid})", flush=True)
        run_gdrive_retry(["gdrive", "mutate", "update", fid, fpath])
        run_gdrive_retry(["gdrive", "mutate", "rename", fid, fname])
        file_ids[fname] = fid
    else:
        print(f"  -> Uploading new file to Drive: {fname}", flush=True)
        out = run_gdrive_retry(["gdrive", "mutate", "upload", fpath, "--parent", folder_id, "--json"], capture=True)
        try:
            meta = json.loads(out)
            fid = meta.get("id") or meta.get("file", {}).get("id")
        except Exception:
            fid = ""
        if not fid:
            for tok in out.split():
                if len(tok) >= 25 and tok.replace("-", "").replace("_", "").isalnum():
                    fid = tok.strip("()\"',.")
        if fid:
            file_ids[fname] = fid

# Ensure folder is publicly readable for mirror links on the download portal
subprocess.run(["gdrive", "mutate", "share", folder_id, "--type", "anyone", "--role", "reader"], check=False)

with open(map_path, "w", encoding="utf-8") as f:
    json.dump(file_ids, f, indent=2, sort_keys=True)
    f.write("\n")
print(f"  -> Synced {len(file_ids)} release files in-place to Google Drive folder {folder_id}")
PY

  # Refresh manifests with exact Drive file IDs + versioned China CDN tag URLs
  python3 "$ROOT/scripts/generate-manifest.py"

  echo "==> [3b/5] Publishing binary packages to clean orphan CDN branch (ota-dist) & immutable tag (${OTA_TAG})..."
  TMP_OTA="$(mktemp -d)"
  trap 'rm -rf "$TMP_OTA"' EXIT
  cp "$ROOT/dist/release/"* "$TMP_OTA/"
  (
    cd "$TMP_OTA"
    git init -q -b ota-dist
    git remote add origin "https://github.com/ZhifuXue/quantpulse.git"
    git add -A
    git commit -q -m "ota: QuantPulse v${VERSION} release packages (${BUILD_TS})"
    git tag -f "$OTA_TAG"
    git push -f origin ota-dist
    git push -f origin "refs/tags/${OTA_TAG}"
  )
  rm -rf "$TMP_OTA"
  trap - EXIT

  # Update release-manifest.json in-place on Drive with final CDN + Drive URLs (with transient rate-limit retry)
  MANIFEST_FID="$(python3 -c "import json; d=json.load(open('$DRIVE_MAP')); print(d.get('release-manifest.json',''))")"
  if [ -n "$MANIFEST_FID" ]; then
    for w in 0 6 15 30 45; do
      [ "$w" -gt 0 ] && echo "    [retry] Drive manifest update waiting ${w}s..." && sleep "$w"
      if gdrive mutate update "$MANIFEST_FID" "$ROOT/dist/release/release-manifest.json"; then
        break
      fi
    done
  fi
fi

echo "==> [4/5] Committing & pushing clean source + GitHub Pages portal to GitHub (main)..."
git add .
if git diff --cached --name-only | grep -E '\.(exe|dmg|zip|tar\.gz)$|^dist/|node_modules/'; then
  echo "ERROR: Refusing to commit binaries to git main!"
  exit 1
fi
if ! git diff --cached --quiet; then
  git commit -m "$COMMIT_MSG"
fi
git push -u origin main

# Ensure GitHub Pages is enabled from /docs on main
gh api -X POST repos/ZhifuXue/quantpulse/pages -f build_type=legacy -f source[branch]=main -f source[path]=/docs >/dev/null 2>&1 || \
gh api -X PUT  repos/ZhifuXue/quantpulse/pages -f build_type=legacy -f source[branch]=main -f source[path]=/docs >/dev/null 2>&1 || true

echo "==> [5/5] Publishing GitHub Release v${VERSION} metadata & multi-CDN direct download table..."
REL_TAG="v${VERSION}"
python3 - "$ROOT/release-manifest.json" "$REL_TAG" "$VERSION" <<'PY'
import json, subprocess, sys

manifest_path, rel_tag, version = sys.argv[1:4]
with open(manifest_path, "r", encoding="utf-8") as f:
    mf = json.load(f)

rows = [
    "| 套件 / 平台 | 文件名 | 体积 | SHA-256 (前16位) | 一键高速下载（国内免翻墙） |",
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
    mirror = pkg.get("mirrorUrl", "")
    view = pkg.get("driveViewUrl", "")
    parts = []
    if dl:
        parts.append(f"[国内高速下载]({dl})")
    if mirror and mirror != dl:
        parts.append(f"[备用加速]({mirror})")
    if view:
        parts.append(f"[云盘预览]({view})")
    rows.append(f"| {label} | `{pkg['name']}` | {fmt_size(pkg['sizeBytes'])} | `{pkg['sha256'][:16]}…` | {' · '.join(parts)} |")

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
    "- **🧪 全功能深度压测 20 项实战 Bug 清零 (`v1.4.1`)**：修复多账户切换 WebSocket 断线重连与空持仓跨账户串写、直连实盘奇数轮询被旧账本覆盖、3 秒实盘账本在自动炒股页回退模拟盘、重复一键启动产生重复策略、移动止损平仓漏推资产、港股小数股、智能粘贴持仓识别无前缀 5 位港股代码（`00700`/`09988`）、A 股 T+1 阻塞卖出缺说明、快速切股新闻竞态、自定义 JS 策略死循环 31 秒卡死与零周期指标越界 Panic、以及 1024px 窄屏宽表/工具栏/设置弹窗裁剪，全部已通过 75 项 `-race` 并发压测与 5 阶段永久回归门禁",
    "- **🛡️ 彻底根治 Windows 启动无法打开 + 全平台兼容性加固**：修复打包脚本误改 `<?xml version=\"1.0\"` 导致 Windows 并行配置拒启的致命 Bug 并增加 PE 内嵌清单自动校验；修复 1366×768/150% DPI 笔记本窗口坐标无符号溢出；改为 `WebView2Loader.dll` 落盘安全加载（零内存反射加载防 360/火绒/Defender 误杀）；Win/Mac/Linux 浏览器回退均启用独立 `--user-data-dir` 杜绝秒退；macOS 外链走 `WKNavigationDelegate` 系统浏览器安全打开",
    "- **⚡ Windows 桌面 A 股券商通用直连（国投安睿版 / 通达信 / 东财 / 华泰 / 中信 / 同花顺 / miniQMT）**：新增通用 `tdx_win32` 标签配对读写与下单引擎、桌面/开始菜单 `.lnk` 快捷方式自动解析、行情窗口自动发送 `F12` 唤起交易面板并后台守望 2 秒接管",
    "- **🔐 MT4 / MT5 风格统一实盘登录中心**：告别繁琐标签页！一框搜索或点选全国 23+ A 股券商、MT5/MT4、美股 Alpaca、币安、欧易，提供「直连本机客户端」与「3 秒免客户端实盘登录」无缝切换，下方新增「我的已登录账户」一键切换卡片",
    "- **📰 全市场个股实时新闻、交易所官方公告与机构研报**：覆盖 A 股、港股、美股、黄金外汇、数字货币，免翻墙直连腾讯财经、东方财富公告与 7×24 快讯，「手动买卖」K 线下方默认展示、「首页」每只持仓一键 `📰 资讯` 展开查看",
    "- **🖥️ 清爽首页可视化量化看板 + 100% 手动控制权**：实时查看每条策略现价、仓位进度条、止损线与实时委托，随时可单独结束任意策略、撤单或一键卖一半/全卖平仓",
    "",
    "#### 全部经校验安装包直链",
    *rows,
    "",
    f"> 版本号：`v{version}` · 构建时间戳：`{mf.get('buildTimeISO', '')}` · 所有安装包均已通过 5 阶段零 Bug 回归门禁（`go vet`、`go test -race`、前端严格构建、端到端实盘探针与双端交叉编译）。",
])

payload = json.dumps({
    "tag_name": rel_tag,
    "target_commitish": "main",
    "name": f"QuantPulse 脉动量化 v{version} (Win & macOS 原生全市场量化终端)",
    "body": body,
    "draft": False,
    "prerelease": False,
    "make_latest": "true",
}, ensure_ascii=False)

check = subprocess.run(["gh", "api", f"repos/ZhifuXue/quantpulse/releases/tags/{rel_tag}"], capture_output=True, text=True)
if check.returncode == 0:
    rel_id = json.loads(check.stdout)["id"]
    subprocess.run(["gh", "api", "-X", "PATCH", f"repos/ZhifuXue/quantpulse/releases/{rel_id}", "--input", "-"], input=payload, text=True, check=True, stdout=subprocess.DEVNULL)
    print(f"  -> Updated GitHub Release {rel_tag} (id={rel_id}) with multi-CDN & Drive download table")
else:
    subprocess.run(["gh", "api", "-X", "POST", "repos/ZhifuXue/quantpulse/releases", "--input", "-"], input=payload, text=True, check=True, stdout=subprocess.DEVNULL)
    print(f"  -> Created GitHub Release {rel_tag} with multi-CDN & Drive download table")
PY

echo "==> DUAL-SYNC COMPLETE! v${VERSION} | Portal: https://zhifuxue.github.io/quantpulse/ | Drive: https://drive.google.com/drive/folders/${DRIVE_FOLDER_ID}"
