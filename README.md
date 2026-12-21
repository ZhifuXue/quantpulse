# QuantPulse 脉动量化

**会点鼠标就能用的本地量化交易终端（Windows & macOS）— A股 · 港股 · 美股 · 黄金外汇 · 加密货币全自动托管**

- **官网下载与小白图文主页**：https://zhifuxue.github.io/quantpulse/
- **小白 3 分钟上手教程**：https://zhifuxue.github.io/quantpulse/#quickstart
- **按市场保姆级接户教程（A股/美股/黄金外汇/炒币）**：https://zhifuxue.github.io/quantpulse/#accounts
- **AI 大脑接入教程（可选，不开也能赚钱）**：https://zhifuxue.github.io/quantpulse/#ai-brain
- **小白高频问答 FAQ**：https://zhifuxue.github.io/quantpulse/#faq
- **GitHub 开源仓库 & Releases**：https://github.com/ZhifuXue/quantpulse
- **Google 云盘同步镜像**：https://drive.google.com/drive/folders/13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS

---

## 小白零门槛使用说明与各市场接户教程

<!-- QP-README-STAMP-START -->
> **文档随发版自动同步**：`v1.0.0` · 支持 **8 大交易接口** · **5 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 先看懂这 3 句话，彻底不迷糊

1. **完全不会写代码？先用自带免费模拟盘！** 打开软件默认已经帮你选好最简单、收益最高的模式，连的是**真实实时行情**，花的是虚拟钱，**一分真钱都不会扣**。
2. **接真钱账户其实只有两种方式**：
   - **炒币（币安 / 欧易）和美股（Alpaca）**：去官网复制两串「API 钥匙」粘进软件就行（**千万不要勾选“提币”**，钱绝对转不走）。
   - **A 股（同花顺 / 券商 QMT）和黄金外汇（MT5 / MT4）**：在电脑上开着你的炒股或 MT 软件，再双击我们送的 **`一键启动实盘桥接-Windows.bat`**（Mac MT4 双击 **`一键启动MT4连接助手-macOS.command`**），跟着中文提示按 1/2/3/4 即可连上，**小白完全不用敲命令行**。
3. **钥匙只存你电脑，随时大红按钮急停**：所有账号钥匙使用 AES-256-GCM 加密存在你本机（`~/.quantpulse/vault.enc`），绝不上传云端；软件顶部随时可点红色**「紧急一键全停」**1 秒停掉全部买卖。

### 一、3 分钟上手流程

1. **下载安装**：
   - **Windows**：推荐下载 `QuantPulse-Setup-*.exe` 一路点下一步（若弹出「Windows 已保护你的电脑」，点「更多信息 → 仍要运行」即可，因开源软件未买商业证书）；也可选绿色免安装 `Portable.exe`。
   - **苹果 Mac (M1–M4 / Intel)**：下载 `Universal.dmg` 拖进「应用程序」；若提示「无法验证开发者」，双击里面的 `Install-macOS.command` 按回车自动放行。
   - **Linux**：解压 `.tar.gz` 运行 `./quantpulse`。
2. **直接点启动跑模拟盘**：开箱默认「新手极简智驾」+ 收益最高的「进取模式（风险 88）」+ A 股龙头组合（茅台、宁德、比亚迪），选本金点「一键寻优并启动全托管」。如果只有 1 万～5 万买不起一手茅台，软件会自动帮你换成几百元一手的**沪深300 ETF (`sh510300`)**。
3. **交易时段电脑别休眠**：软件 100% 装在你自己电脑里运行，A 股只在工作日 9:30–15:00 需要开着电脑；软件内自动执行 A 股 `T+1`、100 股整手、±5% 防乌龙指与最大亏损硬熔断。

### 二、按你想玩的市场，对号入座接账户

| 你玩哪个市场 | 对应接口（代号） | 要不要翻墙 | 小白最省心做法 |
| :--- | :--- | :--- | :--- |
| **所有小白第一步** | 免费模拟盘 (`paper`) | 不用 | 什么都不配，打开就能直接用真实行情练手 |
| **A 股 / 港美股看盘 + 券商 QMT** | 腾讯自选股 (`tencent`) | ✅ 国内免翻墙 | 模拟盘即开即用；真钱下单下载桥接包双击 `一键启动实盘桥接-Windows.bat` 选 `1`（端口 `18666`） |
| **A 股 · 同花顺老用户** | 同花顺 / QMT (`ths`) | ✅ 国内免翻墙 | 支持导入 `.blk / .ebk` 自选股；打开同花顺 `xiadan.exe` 后双击小助手选 `2`（端口 `18668`，交易时勿最小化窗口） |
| **黄金 / 外汇（优先推荐）** | MetaTrader 5 (`mt5`) | MT5 能登就行 | 点亮 MT5 顶部绿色**「算法交易」**开关 → 双击小助手选 `3`（端口 `18675`，魔术码 `202615` 绝不误平手动单） |
| **黄金 / 外汇（老牌平台）** | MetaTrader 4 (`mt4`) | MT4 能登就行 | 把 `QuantPulse_MT4_Bridge.mq4` 放进 MT4 `MQL4/Experts` 拖上图表点亮笑脸 🙂 → 双击 Win 选 `4` 或 Mac `一键启动MT4连接助手-macOS.command`（端口 `18674`，魔术码 `202612`） |
| **比特币 / 加密货币** | 币安 (`binance`) / 欧易 (`okx`) | 需填本地代理 | 先用测试网 `testnet` 练手！建 API Key **只勾「读取+交易」，严禁勾「提币」**；国内在软件「可选代理地址」填如 `http://127.0.0.1:7890`（绝不影响国内 A 股免翻墙） |
| **美股（零佣金 T+0）** | Alpaca (`alpaca`) | 需填本地代理 | 去 `alpaca.markets` 免费注册即送 10 万美元模拟盘；复制 `APCA-API-KEY-ID` 和 Secret 粘进软件选 `paper` 即可 |

<details>
<summary>🔧 极客 / 手动命令行参数（小白直接双击小助手即可，无需看这里）</summary>

- **桥接文件清单**：`QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`（纯 Python 3 零依赖）、`QuantPulse_MT5_Bridge.mq5`、`quantpulse_mt5_bridge.py`、`quantpulse_ths_qmt_bridge.py`
- **国内免翻墙技术保证**：`tencent` 与 `ths` 强制 `Proxy: nil` 并叠加新浪精确 `qfq.js` 10 年前复权；`binance` 内建 `/api/v3/time` 自动校偏防 `-1021`；`okx` 测试网自动附加 `x-simulated-trading: 1`。

```bash
# A股 miniQMT 实盘桥接（端口 18666）
pip install xtquant && python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --qmt-path "C:\国金证券QMT交易端\userdata_mini" --account-id 你的资金账号 --token 你的口令

# 同花顺独立下单 xiadan.exe 实盘桥接（端口 18668）
pip install easytrader && python quantpulse_ths_qmt_bridge.py --mode ths --port 18668 --xiadan-path "C:\同花顺软件\同花顺\xiadan.exe" --token 你的口令

# MT5 Python 高速桥接（端口 18675）
pip install MetaTrader5 && python quantpulse_mt5_bridge.py --port 18675 --token 你的口令

# MT4 零依赖本地 HTTP 网关（端口 18674）
python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令
```
</details>

### 三、AI 大脑（完全可选）与原地无感更新

- **不开 AI 也能直接赚钱**：默认 `off`（纯量化最快最省心）；想请 AI 当看盘军师可切换 `advisory`（仅建议）/ `copilot`（副驾共振）/ `full_ai`（AI 全权，18s 超时自动回退纯策略）。
  - 国内小白首选免翻墙 **DeepSeek (`deepseek`)**（`platform.deepseek.com` 充 10 元能用很久），同时支持 `qwen`、`glm`、`kimi`、`doubao`（均免翻墙）、本地免费离线 `ollama`（`http://127.0.0.1:11434/v1`），以及海外 `openai`、`anthropic`（`/v1/messages`）、`gemini`、`grok`、`openrouter`、`custom`。
- **原地无感更新（`#ota-update`）**：软件自动校验 SHA-256 后原地覆盖升级并立刻清理旧包（`updateCacheBytes = 0`），升级 100 次硬盘空间不膨胀，100% 保留 `~/.quantpulse` 里的钥匙、策略与持仓。

---

## 核心策略与 10 年真实数据验证

- **8 大原创策略 + 12 专核跨周期基因融合王牌 (`symbol_apex_fusion`)**：融合第 12 原生专核 `bear_phoenix`（熊市浴火凤凰两阶段衰竭反转）与近新高 `<3.0%` 回撤浮盈加速；100% 严格零未来函数、次根开盘成交、按真实手续费与印花税扣费。
- **12 只核心 A 股 10 年联赛 (`1d`, 10 批次 + 5 大极端压测)**：`symbol_apex_fusion` 稳居 `#1`（综合分 `145.89` vs `#2 84.60`，平均收益 **`+60.30%`**、平均回撤 `-13.45%`、极端存活 `97.9%`、`12/12` 全盈利；宁德时代 `+139.32%`、贵州茅台 `+125.46%`、比亚迪 `+107.17%`、长江电力 `+86.34% / DD -7.04%`）。
- **全球 28 标的跨周期总表（进取默认档）**：`28/28` 全实盘数据、`0/28` 超过 `18%` 回撤、均收 **`+68.24%`**、均撤 **`-11.64%`**、危机 Alpha **`+15.52%`**（`BTCUSDT +165.06%`、`usNVDA +117.82%`、`usAAPL +96.35%`、`XAUUSD +64.19%`），大跌熊市批次（`<-5%` 共 77 批）逆势盈利 **`29` 批 (`37.7%`)**。

## 开发者自测与双端发布命令

```bash
# 同步并校验官网主页 docs/index.html 与 README.md 使用/接入文档完整性
python3 scripts/sync-portal-docs.py
python3 scripts/sync-portal-docs.py --verify

# 运行 5 阶段零 Bug 回归测试（含 Go -race、免翻墙实时探针、桥接与文档校验、双端交叉编译）
bash scripts/run-regression-suite.sh

# 打包 Windows + macOS + Linux 并执行 GitHub + Google Drive 原地双同步
bash scripts/sync-all.sh "feat: your release note"

# 仅更新使用说明/文档时可使用极速同步通道
bash scripts/sync-all.sh --docs-only "docs: update beginner portal guide"
```

> **风险提示**：历史回测与仿真模拟不构成未来收益保证；开启实盘全托管前，请务必先在内置免费模拟盘验证策略表现并开启硬风控保护。
