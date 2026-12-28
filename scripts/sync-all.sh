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
  python3 - "$ROOT/dist/release" "$DRIVE_FOLDER_ID" "$DRIVE_MAP" <<'PY'
import json, os, re, subprocess, sys, time

rel_dir, folder_id, map_path = sys.argv[1:4]

def canonical_slot(name: str) -> str:
    return re.sub(r"-\d+\.\d+\.\d+(?=-|\.)", "-VERSION", name)

def run_gdrive_retry(cmd, capture=False):
    waits = [6, 15, 30, 45, 65]
    for attempt in range(len(waits) + 1):
        res = subprocess.run(cmd, text=True, capture_output=True)
        if res.returncode == 0:
            if not capture and res.stdout.strip():
                print(res.stdout.strip(), flush=True)
            time.sleep(1.2)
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

# Always load persisted canonical Drive IDs first so transient ls errors NEVER create duplicate uploads!
name_to_id = {}
slot_to_item = {}
if os.path.exists(map_path):
    try:
        saved_map = json.load(open(map_path, "r", encoding="utf-8"))
        for fname, fid in saved_map.items():
            if isinstance(fname, str) and isinstance(fid, str) and fid:
                name_to_id[fname] = fid
                slot_to_item[canonical_slot(fname)] = (fname, fid)
    except Exception:
        pass

existing_raw = run_gdrive_retry(["gdrive", "readonly", "ls", folder_id, "--json"], capture=True)
existing_items = json.loads(existing_raw)
if isinstance(existing_items, dict):
    existing_items = existing_items.get("files", existing_items.get("items", []))

for it in existing_items:
    if isinstance(it, dict) and it.get("name") and it.get("id"):
        # Live Drive listing refreshes exact current filename for each canonical slot
        slot = canonical_slot(it["name"])
        if slot not in slot_to_item or slot_to_item[slot][1] == it["id"]:
            name_to_id[it["name"]] = it["id"]
            slot_to_item[slot] = (it["name"], it["id"])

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
    "- **🤖 A 股全市场跨板块智能选股 (`SmartPickCNTargets`)**：彻底取消固定的「龙头股 / 蓝筹股」分类，实时扫描 18 只跨板块高流动性 A 股与宽基/行业 ETF，严格按真实账户资金承受力（100 股整手买得起）、防追高惩罚、趋势/效率比/波动率与王牌策略买点共振动态优选并跨行业分散配置",
    "- **🎛️ 首页三档风险拨杆 + 下次开盘自动交易计划 + 顶栏常驻切账户**：顶栏新增全局账户切换入口（模拟盘与多券商实盘 0 延迟切换且策略/订单/资金曲线严格隔离）；首页内置「稳健保本 / 均衡成长 / 进取猛攻」三档拨杆与下次开盘交易计划看板（含开盘倒计时与 4 道防亏护盾，开市瞬间自动执行）",
    "- **🌙 休市自动静默休眠 + 后台零抢焦点巡检**：非交易时段自动进入低耗静默待机，不反复轮询桌面券商窗口；原生 Win32 + Per-Monitor V2 DPI UI Automation 全程后台静默读取、按券商进程 PID 严格隔离确认弹窗（绝不误点拒单弹窗、绝不抢夺用户窗口焦点）",
    "- **🛡️ 实盘级量化策略与风控全面审计加固**：10 大跨市场标的 × 三档风险 10 年实盘回测 **30/30 全组合正收益、30/30 最大回撤 < 18%**；补齐一字涨停板 CLV、科创/创业 ETF 20% 涨跌停与 ETF 免印花税、A 股零股一次性全平、实盘日亏/回撤持久化熔断、离线假价拦截与本机回环反跨站 CSRF 防护",
    "- **🔄 零丢失无损原地热更新 + 单实例防双开守护**：更新前自动对 `state.json`、`vault.enc` 与 `.vault.salt` 做 `fsync` 原子备份，100% 保留账号密钥、持仓与运行中交易任务；新增 `.quantpulse.lock` 单实例锁、强制 `SHA-256` 校验与重启健康探针，彻底根治更新后打不开或双开冲突",
    "- **🔐 全市场 9 大接口与 22+ 主流 A 股券商直连 + 缺管理员权限主动申请**：支持国投交易/安翼/安睿、国泰海通富易、中信至信、招商智远、东财、华泰、银河、同花顺、miniQMT、恒生 PTrade、MT5/MT4、美股 Alpaca、币安/欧易/Bybit；检测到管理员权限运行的券商端时主动弹出 UAC 授权框，绝不静默失败",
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
