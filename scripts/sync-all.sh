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

echo "==> [5/5] Publishing GitHub Release v${VERSION} with all verified Win/Mac assets..."
REL_TAG="v${VERSION}"
if gh release view "$REL_TAG" -R ZhifuXue/quantpulse >/dev/null 2>&1; then
  gh release upload "$REL_TAG" "$ROOT/dist/release/"* --clobber -R ZhifuXue/quantpulse
else
  gh release create "$REL_TAG" "$ROOT/dist/release/"* \
    -R ZhifuXue/quantpulse \
    --title "QuantPulse 脉动量化 v${VERSION} (Win & macOS 原生全市场量化终端)" \
    --notes "QuantPulse v${VERSION} 正式发布：支持免翻墙腾讯自选股/同花顺 A股、美股、MT4/MT5 外汇黄金、币安/OKX 加密货币全托管交易；内置 7 大机构 Alpha 策略（保守到激进）、5 大市场最优频率定制脚本、可选 12 大主流 AI 决策大脑，以及零残留原地无感热更新。"
fi

echo "==> DUAL-SYNC COMPLETE! Portal: https://zhifuxue.github.io/quantpulse/ | Drive: https://drive.google.com/drive/folders/${DRIVE_FOLDER_ID}"
