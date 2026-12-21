#!/usr/bin/env bash
set -euo pipefail
BASE_DIR="$(cd "$(dirname "$0")" && pwd)"

echo "================================================================"
echo "    QuantPulse 脉动量化 — MT4 一键连接小助手 (macOS)"
echo "================================================================"
echo ""
echo "  使用前请确认两件事："
echo "  1. 已把 mt4/QuantPulse_MT4_Bridge.mq4 放入 MT4 的 MQL4/Experts 目录"
echo "  2. 已将它拖到 MT4 图表上、勾选「允许实时自动交易」并点亮顶部「自动交易」"
echo ""
read -r -p "请设置连接口令（也可直接按回车留空）: " TOKEN_IN || true
echo ""
echo "[启动中] 正在监听 http://127.0.0.1:18674（零依赖，仅本机可访问）..."
echo "请保持本窗口不要关闭，回到 QuantPulse → 交易接口与AI → MetaTrader 4 点「测试连通」即可！"
echo ""

if [ -n "${TOKEN_IN:-}" ]; then
  python3 "$BASE_DIR/mt4/quantpulse_mt4_bridge.py" --port 18674 --token "$TOKEN_IN"
else
  python3 "$BASE_DIR/mt4/quantpulse_mt4_bridge.py" --port 18674
fi
