# QuantPulse 脉动量化

**会点鼠标就能用的本地量化交易终端（Windows & macOS）— A股（含国投证券等全国100+券商）· 港股 · 美股 · 黄金外汇 · 加密货币全自动托管**

- **官网下载与小白图文主页**：https://zhifuxue.github.io/quantpulse/
- **小白 3 分钟上手教程**：https://zhifuxue.github.io/quantpulse/#quickstart
- **30 秒一键接入真实账户教程（含国投证券等全市场）**：https://zhifuxue.github.io/quantpulse/#accounts
- **AI 大脑接入教程（可选，不开也能赚钱）**：https://zhifuxue.github.io/quantpulse/#ai-brain
- **小白高频问答 FAQ**：https://zhifuxue.github.io/quantpulse/#faq
- **GitHub 开源仓库 & Releases**：https://github.com/ZhifuXue/quantpulse
- **Google 云盘同步镜像**：https://drive.google.com/drive/folders/13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS

---

## 小白零门槛使用说明与 30 秒一键接户指南

<!-- QP-README-STAMP-START -->
> **文档随发版自动同步**：`v1.0.0` · 支持 **8 大交易接口** · **5 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 一、从下载到真钱全托管：全市场通用 4 步

1. **先跑免费模拟盘（`paper`）**：下载安装后直接打开，默认已选好「新手极简智驾 + 进取最高收益」与真实行情免费模拟盘（本金 ≤ 5 万买不起茅台时自动替换为沪深 300 ETF `sh510300`）。
2. **点左侧「接入真实账户」一键直连（告别黑框命令行！）**：软件在新手模式下已直接开放「⚡ 30 秒极简接入真实账户向导」，无需下载外部 zip、无需装 Python、无需手填端口或代理！
3. **小额试水 1 单**：点左侧「实时行情看盘」→ 右侧选你的真实接口先点「风控预检」，再试 1 笔最小单位确认无误。
4. **设好红线切真钱全托管**：去「安全护盾与更新」设好最大亏损熔断线 → 回「一键智驾总览」把底部「执行通道」选成你的真实账户（如 **国投证券（原安信证券）**）即可！右上角大红色「紧急一键全停」随时 1 秒急停。

### 二、4 大市场 30 秒一键接真钱攻略

#### 1. A 股全国 100+ 券商（`ths` / `tencent` · 免翻墙 · 含国投证券[原安信] / 东财 / 华泰 / 中信 / 招商等）
- **方式 A（Windows 电脑自动下单，免装 Python / 免弹黑框）**：登录你的国投/安信 QMT、智远一户通或同花顺客户端（老版同花顺里选「安信证券」同一账号直接通用）→ 打开 QuantPulse 左侧 **「接入真实账户 → 🇨🇳 A 股全券商」** 选 **国投证券(原安信)**（或输入任意券商名）→ 点 **「⚡ 一键自动扫描并连接」**，软件自动调用 QMT 内置 `xtquant` 或通用下单端在后台静默接通！
- **方式 B（手机 App / 苹果 Mac / 任意中小券商 3 秒必通）**：点右侧 **「⚡ 3秒启用免客户端实盘同步」**，填入真实可用资金与已有持仓，3 秒建立独立 T+1 实盘同步账本（与模拟盘彻底隔离，可选绑定企业微信/钉钉/飞书/Bark 推送买卖信号）。

#### 2. 黄金 / 外汇：MetaTrader 5 & MetaTrader 4（`mt5` / `mt4` · 纯 Go 原生免 Python 直连！）
- 打开 QuantPulse 左侧 **「接入真实账户 → 🥇 黄金/外汇」** → 选 MT5（推荐）或 MT4 → 点 **「⚡ 一键自动安装插件并免 Python 直连」**，软件自动把 `QuantPulse_MT5_Bridge.mq5` / `QuantPulse_MT4_Bridge.mq4` 写入电脑插件目录并尝试编译，纯 Go 原生直连免装 Python、自动适配 `XAUUSDm / XAUUSD.pro / GOLD` 等后缀（魔术码 `202615` / `202612` 隔离手动单）；手机 MT 用户亦可 3 秒启用免插件实盘同步。

#### 3. 比特币 / 加密货币：币安（`binance`）与 欧易（`okx`）（自动找本地代理！）
- **安全铁律**：创建 API Key 时**只勾选「读取 + 交易」，严禁勾选「提币 / 划转」**。
- 打开软件 **「接入真实账户 → ₿ 炒币」**：支持 **📋 一键复制本机出口 IP**（直接粘进币安 IP 白名单）、支持多行整段粘贴自动拆分 Key/Secret → 点 **「⚡ 一键自动找代理 + 自动识别环境并连接」**，软件自动扫描本机 Clash / v2rayN / Surge 端口并自动辨别实盘（`live`）与测试网（`testnet`）！

#### 4. 美股免费模拟盘 & 真钱实盘：Alpaca（`alpaca` · 零佣金 T+0）
- 去 `alpaca.markets` 邮箱注册免费送 10 万美元模拟盘（真钱开 Live Account 后重新生成 Live Keys）→ 粘进软件 **「接入真实账户 → 🇺🇸 美股直连」** 点 **「⚡ 一键自动找代理 + 自动识别环境并连接」**，自动识别 Paper / Live 端点！

<details>
<summary>🔧 极客 / 手动端口与命令行参数（普通用户直接使用软件内 30 秒向导即可）</summary>

- **5 套内置桥接文件**：`QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`、`QuantPulse_MT5_Bridge.mq5`、`quantpulse_mt5_bridge.py`、`quantpulse_ths_qmt_bridge.py`
- **默认本地端口**：`18666` (`tencent` QMT)、`18668` (`ths` 全券商/同花顺)、`18674` (`mt4`)、`18675` (`mt5`)；`tencent` / `ths` 强制 `Proxy: nil` 国内免翻墙并叠加新浪 `qfq.js` 10 年精确前复权；`binance` 内建 `/api/v3/time` 自动校偏防 `-1021`；`okx` 测试网自动附加 `x-simulated-trading: 1`。

```bash
# A股全自动桥接（支持国投证券/安信/QMT/同花顺/通达信，自动注入 QMT 内置 xtquant）
python quantpulse_ths_qmt_bridge.py --mode auto --port 18668 --broker-name "国投证券"

# 腾讯/QMT 独立端口 18666
python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --broker-name "国投证券" --account-id 你的资金账号

# MT5 / MT4 可选 HTTP 网关（原生 Go 免 Python 通道已默认生效）
python quantpulse_mt5_bridge.py --port 18675 --token 你的口令
python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令
```
</details>

### 三、AI 大脑（完全可选）与原地无感更新

- **不开 AI 也能直接赚钱**：默认 `off`（纯量化最快最省心）；支持 `advisory` / `copilot` / `full_ai`（18s 超时自动回退纯策略）。支持 12 家模型：国内免翻墙 `deepseek`、`qwen`、`glm`、`kimi`、`doubao`；免费离线 `ollama`（`http://127.0.0.1:11434/v1`）；海外 `openai`、`anthropic`（`/v1/messages`）、`gemini`、`grok`、`openrouter`、`custom`。
- **原地无感更新（`#ota-update`）**：SHA-256 严格校验后原地覆盖替换并立即清理旧包（`updateCacheBytes = 0`），100% 保留 `~/.quantpulse` 里的钥匙（`vault.enc`）、实盘账本、策略与持仓。

---

## 核心策略与 10 年真实数据验证

- **8 大原创策略 + 12 专核跨周期基因融合王牌 (`symbol_apex_fusion`)**：100% 严格零未来函数、次根开盘成交、按真实手续费与印花税扣费。
- **12 只核心 A 股 10 年联赛 (`1d`, 10 批次 + 5 大极端压测)**：`symbol_apex_fusion` 稳居 `#1`（综合分 `145.89` vs `#2 84.60`，平均收益 **`+60.30%`**、平均回撤 `-13.45%`、极端存活 `97.9%`、`12/12` 全盈利；宁德时代 `+139.32%`、贵州茅台 `+125.46%`、比亚迪 `+107.17%`、长江电力 `+86.34% / DD -7.04%`）。
- **全球 28 标的跨周期总表（进取默认档）**：`28/28` 全实盘数据、`0/28` 超过 `18%` 回撤、均收 **`+68.24%`**、均撤 **`-11.64%`**、危机 Alpha **`+15.52%`**（`BTCUSDT +165.06%`、`usNVDA +117.82%`、`usAAPL +96.35%`、`XAUUSD +64.19%`），大跌熊市批次（`<-5%` 共 77 批）逆势盈利 **`29` 批 (`37.7%`)**。

## 开发者自测与双端发布命令

```bash
python3 scripts/sync-portal-docs.py --verify
bash scripts/run-regression-suite.sh
bash scripts/sync-all.sh "feat: your release note"
```

> **风险提示**：历史回测与仿真模拟不构成未来收益保证；开启实盘全托管前，请务必先在内置免费模拟盘验证策略表现并开启硬风控保护。
