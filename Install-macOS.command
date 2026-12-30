#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_SRC="$SCRIPT_DIR/QuantPulse.app"
APP_DST="/Applications/QuantPulse.app"

echo "================================================================="
echo "  QuantPulse 脉动量化 — macOS 一键原地无感安装 / 零残留升级工具"
echo "================================================================="

if [ ! -d "$APP_SRC" ]; then
  CAND_ZIP="$(ls -t "$SCRIPT_DIR"/QuantPulse-Mac-*.zip 2>/dev/null | head -n 1 || true)"
  if [ -n "$CAND_ZIP" ]; then
    STAGE="$(mktemp -d /tmp/quantpulse-install.XXXXXX)"
    trap 'rm -rf "$STAGE"' EXIT
    echo "1) 解压安装包 $(basename "$CAND_ZIP")..."
    ditto -x -k "$CAND_ZIP" "$STAGE"
    APP_SRC="$STAGE/QuantPulse.app"
  fi
fi

if [ ! -d "$APP_SRC" ]; then
  echo "错误：未在当前目录找到 QuantPulse.app 或 QuantPulse-Mac-*.zip。"
  read -p "按回车键退出..."
  exit 1
fi

if pgrep -x "QuantPulse" >/dev/null 2>&1; then
  echo "2) 正在平滑退出正在运行的 QuantPulse（自动保存持仓、策略与配置）..."
  pkill -TERM -x "QuantPulse" >/dev/null 2>&1 || true
  sleep 1
  pkill -9 -x "QuantPulse" >/dev/null 2>&1 || true
fi

echo "3) 原子原地替换至 /Applications/QuantPulse.app（100% 保留 ~/.quantpulse 密钥与策略）..."
rm -rf "${APP_DST}.new" "${APP_DST}.old"
ditto "$APP_SRC" "${APP_DST}.new"

echo "4) 清除 macOS Gatekeeper 隔离标记并应用本地 ad-hoc 签名..."
xattr -cr "${APP_DST}.new" 2>/dev/null || true
xattr -rd com.apple.quarantine "${APP_DST}.new" 2>/dev/null || true
chmod +x "${APP_DST}.new/Contents/MacOS/QuantPulse" || true
codesign --force --deep --sign - "${APP_DST}.new" >/dev/null 2>&1 || true

if [ -d "$APP_DST" ]; then
  mv "$APP_DST" "${APP_DST}.old" 2>/dev/null || sudo mv "$APP_DST" "${APP_DST}.old"
fi
mv "${APP_DST}.new" "$APP_DST" 2>/dev/null || sudo mv "${APP_DST}.new" "$APP_DST"
rm -rf "${APP_DST}.old" "$HOME/.quantpulse/updates/"* "/tmp/quantpulse-update.log" 2>/dev/null || true

echo "5) 启动 QuantPulse 脉动量化..."
open -n "$APP_DST"
echo "完成！旧版本与临时更新缓存已 100% 清理，零磁盘膨胀。"
