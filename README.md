# QuantPulse 脉动量化

**Windows & macOS 原生高性能全市场本地量化与全托管交易终端**

- **官方下载网页（自动识别 Win / Mac）**：https://zhifuxue.github.io/quantpulse/
- **GitHub 开源仓库 & Releases**：https://github.com/ZhifuXue/quantpulse
- **Google 云盘同步镜像**：https://drive.google.com/drive/folders/13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS

---

## 核心特性

1. **免翻墙国内直连 + 全球多市场交易接口**
   - **腾讯自选股 / 腾讯财经 (`tencent`)** — 强制 `Proxy: nil` 国内直连，毫秒级 A股/港股/美股实时行情、L5 五档盘口、前复权 K 线与搜索联想，支持高仿真托管模拟及本地 QMT/miniQMT 实盘桥接。
   - **同花顺 (`ths`)** — 国内东财/新浪/同花顺双路冗余免翻墙直连，内置 `.blk / .ebk` 自选股一键导入，附官方 `quantpulse_ths_qmt_bridge.py` 支持同花顺独立下单 (`xiadan.exe`) 与迅投 miniQMT 实盘托管。
   - **MetaTrader 4 & 5 (`mt4` / `mt5`)** — 外汇/黄金 (`XAUUSD` / `EURUSD` / `USDJPY`) 双向实盘支持，客户端内置一键导出 `QuantPulse_MT4_Bridge.mq4`、`QuantPulse_MT5_Bridge.mq5` 与 `quantpulse_mt5_bridge.py`。
   - **币安 (`binance`) / 欧易 (`okx`) / 美股 (`alpaca`)** — 完整官方 HMAC-SHA256 签名、自动时间校偏（杜绝 `-1021` 报错）、Testnet 模拟实盘与独立海外代理配置（绝不干扰国内腾讯/同花顺直连）。

2. **7 大原创反机构超额掠食与在线自进化策略（保守 → 旗舰自进化自由调节）**
   - **Tier 1 · 巨鲸暗盘吸筹熵减狙击**（Shannon 熵 + 暗盘 CLV 买压潜伏 + 零约束现金护盾）
   - **Tier 2 · 反机构假跌破扫损猎手**（扫损弹簧收回 + 强平衰竭黄金坑 + 外汇/加密诱多反空）
   - **Tier 3 · 分形相变与零滞后加速度共振**（HMA 一/二阶加速度 + Sevcik 分形层流过滤 + 抛物线先撤）
   - **Tier 4 · 非对称期权凸性棘轮复利**（免 Theta 半方差偏度右偏突破 + 三阶抛物线 ATR 棘轮锁盈）
   - **Tier 4 · 机构踏空挤兑与空头踩踏前置**（Pocket-Pivot 量能统治 + BB-in-KC 压缩爆发抢跑）
   - **Tier 5 · 零冲击双模态脉冲波段收割机**（赫尔主升复利 + 微回踩低吸 + 恐慌 V 反 + 瀑布双向做空）
   - **旗舰 · 在线贝叶斯 EXP3 自进化多臂掠食引擎**（7 臂因果在线对数财富博弈 + 1.65× 下行惩罚 + 现金护盾臂 + 半凯利复利）

3. **5 大市场最优频率专属定制脚本 + 沙箱开发工坊**
   - **A股 (`CN_STOCK`)**：`60m / 1d` 巨鲸暗盘熵减吸筹 + 反扫损波段脚本（每 20s 巡检），专为 T+1 锁仓与 0.05% 卖出印花税优化。
   - **美股 (`US_STOCK`)**：`15m / 1h` 抢跑机构踏空 + 半方差凸性突破脚本（每 10s 巡检），发挥 T+0 零佣优势。
   - **港股 (`HK_STOCK`)**：`60m / 1d` Sevcik 分形层流低换手主升脚本（每 20s 巡检），覆盖双边税费。
   - **外汇 / 黄金 (`FOREX`)**：`5m / 15m` 分形层流相变双向多空 (`SHORT`) 脚本（每 6s 巡检），适配 24/5 低点差连续市场。
   - **加密货币 (`CRYPTO`)**：`5m / 15m` 零冲击双模态脉冲 + 瀑布双向收割 (`SHORT`) 脚本（每 5s 巡检），全年 7×24 多空双吃。
   - 内置纯 Go 高速 JS 策略沙箱（`120ms` 防死循环熔断保护，暴露 `hma/entropy/fractalDim/whaleFlow/skew` 等反机构指标）及本地 Python 3 扩展支持。

4. **可选通用 AI 交易决策大脑（12 大主流模型）**
   - 免翻墙直连：DeepSeek、通义千问 Qwen、智谱 GLM、Kimi、火山豆包。
   - 全球与本地：OpenAI、Anthropic Claude（原生 `/v1/messages`）、Google Gemini、xAI Grok、OpenRouter、本地 Ollama/vLLM 及任意 OpenAI 兼容网关。
   - 支持 **关闭（纯量化） / 仅建议 / 副驾共振 / AI 全权决策** 四种模式；超时或断网自动无缝降级回纯量化，绝不中断交易，且 100% 受硬风控防火墙约束。

5. **原地无感热更新 · 零磁盘膨胀**
   - 通过 SHA-256 严格校验后原子替换当前程序，并**在更新完毕与每次启动时自动彻底删除旧包、`.old/.new` 残留与临时下载文件**，升级 100 次硬盘空间占用依然恒定，100% 保留 `~/.quantpulse` 加密密钥保险库 (`vault.enc`)、策略与持仓状态。

## 本地开发与全量自测

```bash
# 运行 5 阶段零 Bug 回归测试（含 Go -race 并发竞态检测、真实免翻墙行情探针、T+1/熔断端到端校验与双端交叉编译）
bash scripts/run-regression-suite.sh

# 打包 Windows (.exe Setup/Portable) + macOS (Universal/arm64/x64 .dmg/.zip) + Linux
bash scripts/package-all.sh
```

> **风险提示**：历史回测与仿真模拟不构成未来收益保证；开启实盘全托管前，请务必在内置高仿真模拟盘验证策略表现并合理配置最大回撤与单日亏损硬熔断。
