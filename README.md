# QuantPulse 脉动量化

**Windows & macOS 原生高性能全市场本地量化与全托管交易终端**

- **官方下载网页（自动识别 Win / Mac）**：https://zhifuxue.github.io/quantpulse/
- **3 分钟快速上手说明**：https://zhifuxue.github.io/quantpulse/#quickstart
- **全市场账户接入教程**：https://zhifuxue.github.io/quantpulse/#accounts
- **AI 大脑接入表**：https://zhifuxue.github.io/quantpulse/#ai-brain
- **GitHub 开源仓库 & Releases**：https://github.com/ZhifuXue/quantpulse
- **Google 云盘同步镜像**：https://drive.google.com/drive/folders/13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS

---

## 快速上手与全市场账户接入指南

<!-- QP-README-STAMP-START -->
> **文档随发版自动同步**：`v1.0.0` · 支持 **8 大交易接口** · **5 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 一、3 分钟极简使用说明

1. **下载与零依赖启动**：
   - **Windows**：推荐下载 `QuantPulse-Setup-*.exe` 安装向导（支持 `/S` 静默原地升级），或免安装 `QuantPulse-Portable-*.exe` 单文件即开即用。
   - **macOS (M1–M4 + Intel)**：下载 `Universal.dmg` / `.zip`，双击内置 `Install-macOS.command` 即可自动解除 Gatekeeper 隔离、完成 ad-hoc 签名并原子替换至 `/Applications/QuantPulse.app`。
   - **Linux**：解压 `.tar.gz` 运行 `./quantpulse`。所有用户数据与密钥统一隔离存放在 `~/.quantpulse`（Windows 为 `%USERPROFILE%\.quantpulse`）。
2. **新手极简智驾（默认进取最高收益）**：启动即默认 **`新手极简智驾` + `进取最高收益`（风险 `88`）+ `A股最强蓝筹旗舰`（`sh600519 · sz300750 · sz002594`）**，提供 `10万 / 50万 / 100万` 快捷筹码；若小资金买不起一手茅台自动建议/替换为 `sh510300`。点击「一键寻优并启动全托管」自动跑完 10 批次零重叠盲测与 5 大极端窗口压测，直出熊市抗跌与逆势盈利明细。
3. **专业极客终端与脚本工坊**：顶部一键切换 `专业极客终端`；脚本工坊支持 **一品种一策 JS 专属生成器** 与 Python 模板（纯 Go 沙箱 `120ms` 防死循环熔断、`220` 根因果窗口）。
4. **硬风控护盾与红色「紧急一键全停」**：所有委托均强制经过 A 股 `T+1` 锁仓、100 股整手、`±5%` 乌龙指偏离拦截、最大回撤与单日亏损硬熔断；点击顶部红色「紧急一键全停」立即冻结全部机器人并拦截所有后续委托。

### 二、8 大交易接口接入速查表（官网图文交互版见 `#accounts`）

| 交易接口 | 标识 | 默认模式 / 端口 | 桥接文件 / API 端点 | 关键要点 |
| :--- | :--- | :--- | :--- | :--- |
| **高仿真模拟盘** | `paper` | 本地复式记账 | 无需密钥 | 零门槛首选，含真实行情、T+1、印花税与滑点仿真 |
| **腾讯自选股 / 腾讯财经** | `tencent` | `paper` / `bridge` · `18666` | `quantpulse_ths_qmt_bridge.py` (`--mode qmt`) | **强制 `Proxy: nil` 国内免翻墙直连** + 新浪 `qfq.js` 10 年前复权 |
| **同花顺 / 券商独立下单** | `ths` | `paper` / `bridge` · `18668` | `quantpulse_ths_qmt_bridge.py` (`--mode ths` / `qmt`) | **强制 `Proxy: nil` 免翻墙直连** + `.blk/.ebk` 导入 + `xiadan.exe` / miniQMT |
| **MetaTrader 5** | `mt5` | `bridge` · `18675` | `QuantPulse_MT5_Bridge.mq5` / `quantpulse_mt5_bridge.py` | 推荐外汇/黄金接口；点亮「算法交易」开关，魔术码 `202615` |
| **MetaTrader 4** | `mt4` | `bridge` · `18674` | `QuantPulse_MT4_Bridge.mq4` / `quantpulse_mt4_bridge.py` | EA 放 `MQL4/Experts` 魔术码 `202612`，零依赖 Python 网关读写 `Common/Files` |
| **币安 Binance** | `binance` | `testnet` / `live` | `https://testnet.binance.vision` / `https://api.binance.com` | 仅开「读取+交易」，严禁开提币；`/api/v3/time` 自动校时防 `-1021` |
| **欧易 OKX** | `okx` | `testnet` / `live` | `https://www.okx.com` | V5 三要素（Key+Secret+Passphrase）；`testnet` 自动带 `x-simulated-trading: 1` |
| **Alpaca 美股** | `alpaca` | `paper` / `live` | `https://paper-api.alpaca.markets` / `https://api.alpaca.markets` | T+0 免佣；填 `APCA-API-KEY-ID` + `Secret Key`，独立 `proxyUrl` |

#### 本地实盘桥接一键启动命令

```bash
# 腾讯 / A 股 miniQMT 实盘桥接（推荐，端口 18666）
pip install xtquant && python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --qmt-path "C:\国金证券QMT交易端\userdata_mini" --account-id 你的资金账号 --token 你的口令

# 同花顺独立下单 xiadan.exe 实盘桥接（端口 18668，Windows）
pip install easytrader && python quantpulse_ths_qmt_bridge.py --mode ths --port 18668 --xiadan-path "C:\同花顺软件\同花顺\xiadan.exe" --token 你的口令

# MT5 Python 高速桥接（推荐外汇/黄金，端口 18675）
pip install MetaTrader5 && python quantpulse_mt5_bridge.py --port 18675 --token 你的口令

# MT4 零依赖纯标准库本地 HTTP 网关（配合 QuantPulse_MT4_Bridge.mq4，端口 18674）
python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令
```

> **安全红线**：`binance` / `okx` 创建 API Key 时严禁开启「提币 / 划转」权限；海外接口的 `proxyUrl` **完全隔离**，绝不影响国内 `tencent` / `ths` 免翻墙直连。所有密钥使用 AES-256-GCM 加密保存在本机 `vault.enc`。

### 三、可选 AI 大脑与原地无感更新

- **12 大 AI 模型**：默认 `off`（纯量化零延迟），支持 `advisory` / `copilot` / `full_ai`（18s 超时断网自动回退纯量化）。国内免翻墙直连：`deepseek`、`qwen`、`glm`、`kimi`、`doubao`；全球及本地：`openai`、`anthropic`（原生 `/v1/messages`）、`gemini`、`grok`、`openrouter`、`ollama`（`http://127.0.0.1:11434/v1` 100% 免费离线）、`custom`。
- **原地无感热更新（`#ota-update`）**：客户端自动校验 `release-manifest.json` 的 SHA-256 后原子覆盖原程序并清理全部 `.old/.new` 与临时下载包，残留缓存恒定 `0 B`，100% 保留 `~/.quantpulse` 中的 `vault.enc`、策略与持仓状态。

---

## 核心特性

1. **免翻墙国内直连 + 全球多市场交易接口**
   - **腾讯自选股 / 腾讯财经 (`tencent`)** — 强制 `Proxy: nil` 国内直连，毫秒级 A股/港股/美股实时行情、L5 五档盘口、搜索联想与深历史 K 线；A 股日线 `>640` 根优先走新浪免翻墙精确 `qfq.js` 10 年前复权（`2,400` 根零断层、零除权跳空）并配腾讯 2 年分块双路冗余，港股长日线配 Yahoo `1d` 兜底，支持高仿真托管模拟及本地 QMT/miniQMT 实盘桥接。
   - **同花顺 (`ths`)** — 国内东财/新浪/同花顺双路冗余免翻墙直连（同样叠加新浪精确 `qfq.js` 前复权），内置 `.blk / .ebk` 自选股一键导入，附官方 `quantpulse_ths_qmt_bridge.py` 支持同花顺独立下单 (`xiadan.exe`) 与迅投 miniQMT 实盘托管。
   - **MetaTrader 4 & 5 (`mt4` / `mt5`)** — 外汇/黄金 (`XAUUSD` / `EURUSD` / `USDJPY` / `GBPUSD`) 双向实盘支持，东财 + 新浪免翻墙直连优先，Yahoo `GC=F / JPY=X / *=X` 全周期 (`1d / 1w / 1h / 4h`) 无缝容灾杜绝模拟回退；客户端内置一键导出 `QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`、`QuantPulse_MT5_Bridge.mq5` 与 `quantpulse_mt5_bridge.py`。
   - **币安 (`binance`) / 欧易 (`okx`) / 美股 (`alpaca`)** — 完整官方 HMAC-SHA256 签名、自动时间校偏（杜绝 `-1021` 报错）、Testnet 模拟实盘与独立海外代理配置（绝不干扰国内腾讯/同花顺直连）。

2. **8 大原创反机构超额掠食与 12 专核跨周期基因融合王牌（默认进取最高收益 · 自由调节）**
   - **Tier 1 · 巨鲸暗盘吸筹熵减狙击**（Shannon 熵 + 暗盘 CLV 买压潜伏 + 零约束现金护盾 + 分市场自适应止损底线）
   - **Tier 2 · 反机构假跌破扫损猎手**（扫损弹簧收回 + 强平衰竭黄金坑 + 外汇/加密诱多反空）
   - **Tier 3 · 分形相变与零滞后加速度共振**（HMA 一/二阶加速度 + Sevcik 分形层流过滤 + 抛物线先撤）
   - **Tier 4 · 非对称期权凸性棘轮复利**（免 Theta 半方差偏度右偏突破 + 三阶抛物线 ATR 棘轮锁盈）
   - **Tier 4 · 机构踏空挤兑与空头踩踏前置**（Pocket-Pivot 量能统治 + BB-in-KC 压缩爆发抢跑）
   - **Tier 5 · 零冲击双模态脉冲波段收割机**（赫尔主升复利 + 微回踩低吸 + 恐慌 V 反 + 瀑布双向做空）
   - **旗舰 · 在线贝叶斯 EXP3 自进化多臂掠食引擎**（7 臂因果在线对数财富博弈 + 1.65× 下行惩罚 + 现金护盾臂 + 半凯利复利）
   - **王牌 · 一品种一策 · 12 专核跨周期牛熊双吃融合王牌 (`symbol_apex_fusion` / `fusion:<symbol>`)**（**10 大资产微观结构原型 · 28 个核心旗舰品种精调 DNA** + 任意自定义标的因果画像合成；内置 **12 大原生专核引擎**［新增第 12 专核 **`bear_phoenix` 熊市浴火凤凰**：`2.35σ / RSI3≤6.5` 两阶段极值衰竭反转 + 熊市诱多追高拦截，港股自动规避 `0.276%` 双边印花税磨损］+ **浮盈金字塔加仓** + **近新高 `<3.0%` 回撤 House-Money 凸性加速** + **45 根 K 线因果 EXP3 权重仲裁**）
   - **最新真数据实证（严格零前视 / 次根开盘成交 / A 股新浪 `qfq.js` 精确前复权）**：
     - **12 只 A 股 10 年联赛 (`1d`, 10 批次 + 5 极端)**：`symbol_apex_fusion` 稳居 `#1`（综合分 `145.89` vs `#2 84.60`，平均收益 **`+60.30%`** vs `#2 +22.91%`，平均回撤 `-13.45%`，极端存活 `97.9%`，`12/12` 盈利，`0` 除权跳空；宁德时代 `+139.32%`、贵州茅台 `+125.46%`、比亚迪 `+107.17%`、长江电力 `+86.34% / DD -7.04%`）。
     - **全球 28 标的跨周期总表（进取默认档）**：`28/28` 全实盘数据、`0/28` 超过 `18%` 回撤、平均收益 **`+68.24%`**（较上版 `+64.26%` 再升 `+3.98%`）、平均回撤降至 **`-11.64%`**（较上版 `-11.73%` 更低）、极端存活 `97.3%`、危机 Alpha **`+15.52%`**、`9/28` 夺冠（`BTCUSDT +165.06%`、`usNVDA +117.82%`、`usAAPL +96.35%`）、熊市批次（基准 `<-5%` 共 77 批）逆势盈利 **`29` 批 (`37.7%`)** 且亏损批次零增加（`36` 批）。

3. **5 大市场最优频率专属定制脚本 + 沙箱开发工坊**
   - **A股 (`CN_STOCK`)**：`1d / 60m`（每 20s 巡检），专为 T+1 锁仓、涨跌停与 0.05% 卖出印花税优化。
   - **美股 (`US_STOCK`)**：`1d / 60m`（每 10s 巡检），发挥 T+0 零佣优势。
   - **港股 (`HK_STOCK`)**：`1d / 60m`（每 20s 巡检），覆盖双边高印花税。
   - **外汇 / 黄金 (`FOREX`)**：`1h / 1d`（每 6s 巡检），凸性偏度双向多空 (`SHORT`)。
   - **加密货币 (`CRYPTO`)**：`4h / 1h`（每 5s 巡检），零冲击双模态脉冲 + 瀑布双向做空。
   - 内置 **8 套模板（7 JS + 1 Python 3）** 与 **一品种一策专属生成器 (`/api/scripts/symbol-fusion`)**；纯 Go 池化高速 JS 沙箱（`120ms` 熔断、`220` 根因果窗口）。

## 本地开发、文档校验与双端同步

```bash
# 同步并校验官网主页 docs/index.html 与 README.md 使用/接入文档完整性
python3 scripts/sync-portal-docs.py
python3 scripts/sync-portal-docs.py --verify

# 运行 5 阶段零 Bug 回归测试（含 Go -race、真实免翻墙探针、桥接与文档校验、双端交叉编译）
bash scripts/run-regression-suite.sh

# 打包 Windows + macOS + Linux 并执行 GitHub + Google Drive 原地双同步
bash scripts/sync-all.sh "feat: your release note"

# 仅更新使用说明/文档时可使用极速同步通道
bash scripts/sync-all.sh --docs-only "docs: update portal usage guide"
```

> **风险提示**：历史回测与仿真模拟不构成未来收益保证；开启实盘全托管前，请务必在内置高仿真模拟盘验证策略表现并合理配置最大回撤与单日亏损硬熔断。
