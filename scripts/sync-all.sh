#!/usr/bin/env bash
# QuantPulse Unified Dual-Sync Release Script (GitHub Code + Releases + Pages + Google Drive In-Place Update)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${QP_VERSION:-1.0.0}"
DRIVE_FOLDER_ID="${QP_DRIVE_FOLDER_ID:-13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS}"
COMMIT_MSG="${1:-release: QuantPulse v${VERSION} Win/Mac native packages & portal}"
DRIVE_MAP="$ROOT/dist/drive-file-ids.json"

cd "$ROOT"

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
    f"- **Google 云盘同步镜像**：{mf.get('driveFolderUrl', '')}",
    "",
    "#### 核心亮点",
    "- **免翻墙国内直连 + 全球双向接口**：腾讯自选股 / 同花顺 (`Proxy: nil` 国内直连 + 新浪精确 `qfq.js` 10 年前复权，2,400 根 A 股日线零跳空断层)、港股/外汇黄金 Yahoo 全周期容灾杜绝模拟回退、MT4 / MT5、币安 Binance、欧易 OKX、Alpaca 美股",
    "- **8 大原创反机构超额掠食与 11 专核多专家基因融合王牌**：升级第 8 套王牌 **一品种一策 · 多专家基因融合终极王牌 (`symbol_apex_fusion`)** 至 **10 大资产微观结构原型、28 旗舰精调 DNA**（12 只 A 股龙头 + 16 全球标的）+ **11 大原生专核最优 3 专核 `GeneStack`** 与 **45 根 K 线因果 EXP3 仲裁**，深度植入 **A 股 `±10%/±20%/±30%` 涨停封板惜售/拒追与 Dip-Safe `T+1` 护盾**",
    "- **全脚本优点融合专属生成器 + 10 批次极端行情压测**：支持一键为任意标的生成独立专属 JS 策略脚本（`/api/scripts/symbol-fusion`，含 12 只 A 股龙头快捷按钮），内置非正收益硬惩罚评分与 `120ms` 防卡死池化 Goja JS 沙箱，通过逐品种 10 批次零重叠盲测 + 5 大极端行情压测",
    "- **可选 12 大主流 AI 决策大脑**：DeepSeek、Qwen、GLM、Kimi、豆包（免翻墙）及 OpenAI、Claude、Gemini、Grok、OpenRouter、本地 Ollama",
    "- **零残留原地无感热更新**：SHA-256 校验后原子覆盖旧版并清除全部旧包/缓存，磁盘占用恒定零膨胀",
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

echo "==> DUAL-SYNC COMPLETE! Portal: https://zhifuxue.github.io/quantpulse/ | Drive: https://drive.google.com/drive/folders/${DRIVE_FOLDER_ID}"
