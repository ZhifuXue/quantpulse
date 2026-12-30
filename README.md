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
> **文档随发版自动同步**：`v1.5.10` · 支持 **9 大交易接口** · **6 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 一、从下载到真钱全托管：全市场通用 4 步

1. **极简收纳界面 · 首页直看持仓/风险拨杆/开盘计划 + 顶栏一键切账户**：顶部常驻 **「切换账户」下拉入口**（支持在模拟盘与任意已登录实盘账户之间 0 延迟切换，且严格隔离实盘与模拟盘的策略/订单/资金曲线）；首页内置 **「稳健保本 / 均衡成长 / 进取猛攻」三档风险拨杆** 与 **「下次开盘自动交易计划」看板**（含实时开盘倒计时与 4 道防亏护盾：硬止损底线、浮盈自动上移保本锁、高开拒追 + 开盘 90 秒稳态护盾、当日止损冷静期）。
2. **1 键智能连全市场券商 + 缺管理员权限主动申请 + 休市静默不抢焦点**：点「连券商」→ 搜任意券商（全面支持 **国投交易/安翼/安睿、国泰海通富易/锐智/通财、中信至信/至胜、招商智远一户通、东财终端/独立交易端、华泰专业版、银河海王星/双子星、广发操盘手/易淘金、平安智投、国信金太阳、同花顺、miniQMT、恒生 PTrade** 等 22+ 主流及 100+ 地方券商），点一下立即识别接管；若检测到券商端以 Windows 管理员身份运行或热更新目录权限不足，主动弹出 UAC 授权框；**非交易时段自动静默休眠**，绝不反复巡检、绝不抢夺用户窗口焦点，开盘瞬间自动唤醒执行！
3. **A 股「最赚钱」王牌融合策略 + 57 股盈利预期智能选股 + 盘中自动换股 + 动态整手最优预算**：彻底告别「只盯着几只慢速 ETF 空仓观望」或「买进去却被来回震荡磨掉利润」——① **20 只真实 A 股 10 年实测全面夺冠（收益翻倍、换手减半）**：全面消除“买完次日被震荡核心卖飞”与熊市 T+1 接飞刀陷阱，引入**主升浪加速持有锁 + 熊市 100% 现金护盾 + 板块物理适配**，进取档 10 年平均收益翻倍至 **`+48.32%`**（稳压全部 7 大单策略最高 `+26.94%`），连均衡档（`+37.19%`、回撤 `-17.49%`）都全面领先全部进取单策略，交易频次锐减 `55%`；② **50 只活跃个股 + 7 只 ETF 全价格段覆盖（1 手低至 ¥308～¥3,500）+ 近半年策略真实盈利预期验票**：智能选股自动对候选股跑 160 日真实因果回测，优先把**实测赚钱、低回撤且正触发买点**的跨板块活跃个股排在最前（单轮 ETF 上限 1 只）；③ **盘中全市场机会雷达自动轮动 + 首页一键「🔍 换入活跃个股」+ 整手最优分配**：空仓久等自动轮动换入活跃赚钱个股（严格保护已持仓股票），配合 **「✨ 一键最优重算预算」** 与盘中借调闲置资金补足 100 股，让每一分钱都花在最赚钱的刀刃上！
4. **今日未下单透明诊断（没机会 vs 有故障一眼分清）+ 实盘资金零疏漏 + 无损热更新**：① **首页 5 项链路实时自检**：内置 `GET /api/diagnostics/trade-health` 与首页 **「🩺 一键链路自检（不发真单）」**，实时核验行情源、券商登录态、盘中巡检心跳、100 股整手资金门槛（可精准区分「均分偏紧一键重算即可解决」与「总资金不足」）与风控守卫，每只标的卡片直接用大白话展示观望/跳过/受阻原因并持久保留当日报错时间线（绝不被下一次观望抹掉）；② **重打开未获登录态诚实分级**：券商未登录或掉线锁屏时保留真实持仓并明确标示「🟡 上次离线快照 · 券商未登录在线」，持仓读取异常严格熔断拒单；③ **策略原地热更新 + 原子备份无损升级**：切换策略完整继承保本锁盈止损线，更新前 `fsync` 原子备份密钥与持仓，单实例无缝重启（窗口默认最大化，缓存恒定 `0 B`）。

### 二、4 大市场 100% 全自动直连券商实盘接口攻略

#### 1. A 股全国 100+ 券商全自动直连（`ths` / `tencent` · 免翻墙 · 全面覆盖 22+ 主流与 27+ 地方券商 PC 客户端）
- **1 键智能连接 + 登完 2 秒自动接管 + 后台静默零抢焦点**：在「连券商」搜任意券商（如国投、富易、至信、智远、东财、华泰、海王星、操盘手、金太阳、知己理财等）点 **「⚡ 立即登录」**，自动按「已在线网关 → 券商官方 `miniQMT` → **恒生 PTrade** → 原生 Win32 + 通用 Windows UI Automation（Per-Monitor V2 DPI 感知 + PID 隔离确认，免 Python 兼容现代独立交易端与综合行情端）→ 精准唤起登录窗并后台 2 秒自动接管」全自动完成；连上瞬间自动接管持仓、暂停旧模拟盘并开启全权托管！
- **通道 ①（最稳机构级 · 毫秒直连券商柜台）**：支持 **迅投 miniQMT (`xtquant`)** 与 **恒生 PTrade (`quantpulse_ptrade_bridge.py`)** 双官方量化接口——联系客户经理免费开通后，支持锁屏 24 小时全自动稳态运行！
- **通道 ②（零门槛免 QMT · 全国 100+ 券商即插即用）**：**纯 Go 原生 Win32 + 通用 UI Automation 直连 22+ 主流券商 PC 客户端与免费同花顺电脑版（0 Python / 0 pip）**——支持直接接管国投交易、国泰海通富易、东方财富独立交易端、华泰/中信/招商/银河/广发等券商自有 PC 客户端及通用同花顺下单端！
- **通道 ③（Win & Mac 通用 · 远程实盘网关 + 3 秒免客户端实盘账本）**：在 Windows 电脑或云桌面运行桥接网关（`--host 0.0.0.0 --token 口令`），苹果 Mac 也能远程自动交易；或直接 3 秒开启免客户端实盘同步。

#### 2. 黄金 / 外汇：MetaTrader 5 & MetaTrader 4（`mt5` / `mt4` · 原生免 Python 全自动直连！）
- 打开 QuantPulse **「连券商 → MT5 / MT4」** 点 **「⚡ 立即登录实盘」**，自动部署 `QuantPulse_MT5_Bridge.mq5` / `QuantPulse_MT4_Bridge.mq4` 并原生直连（无需 Python）：已全面升级**自动识别券商填充策略 (`FOK/IOC/RETURN`，彻底根治 `retcode=10030`)**、**对冲账户按单号真正平仓 (`CLOSE` / `reduceOnly`)**、**撤单 (`CANCEL`) 与改止盈止损 (`MODIFY`)**、**合约手数步长对齐**与 `XAUUSDm / XAUUSD.pro / GOLD / USTEC` 自动归一匹配！

#### 3. 加密货币：币安（`binance`）、欧易（`okx`）与 Bybit V5（`bybit`）（现货 + USDT 永续合约 + 自动找代理！）
- **安全铁律**：创建交易钥匙时**只勾选「读取 + 交易」，千万不要勾选「提币 / 划转」**。
- 支持 **现货实盘 / USDT 永续实盘 / 现货测试盘 / 永续测试盘** 四档自由切换：全面内建**交易所精度自动对齐 (`LOT_SIZE / tickSize / MIN_NOTIONAL`)**、**`-1021` 时间漂移自动校偏重试**、**多节点容灾**、**币安现货全币种实时折算总资产**、**OKX V5 现货市价买 `tgtCcy=base_ccy` 修复 + 现货/永续合并持仓 + 原生 `attachAlgoOrds` 止盈止损**，以及 **Bybit V5 统一交易账户 (UTA)** 原生直连！

#### 4. 美股直连 Alpaca（`alpaca`）与顶级量化工具箱（条件单 · 自动网格 · TWAP · TradingView Webhook）
- **美股 Alpaca (`alpaca`)**：邮箱注册即送 10 万美元免费 Paper 模拟盘，支持 Dry-Run 预检与原生 Bracket / OTO 止盈止损单。
- **全市场智能条件单 · 自动网格 · 机构拆单 TWAP · TradingView / 通达信外部信号 Webhook**：在「自动炒股」顶部即可切换开启价格突破/跌破条件单、创高回落止盈、创低反弹抄底、震荡自动网格高抛低吸、机构大单 TWAP 拆批、14:55 定时尾盘委托，以及带本机专属安全令牌校验的 `POST /api/webhook/signal`（全程必经风控守卫）。

<details>
<summary>🔧 极客 / 手动端口与命令行参数（普通用户直接使用软件内 1 键智能连接即可）</summary>

- **6 套内置桥接文件**：`QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`、`QuantPulse_MT5_Bridge.mq5`、`quantpulse_mt5_bridge.py`、`quantpulse_ths_qmt_bridge.py`、`quantpulse_ptrade_bridge.py`
- **默认通道与本地端口**：内置零风险模拟盘 `paper`；实盘本地桥接端口 `18666` (`tencent` QMT)、`18668` (`ths` 全券商/同花顺/恒生 PTrade)、`18674` (`mt4`)、`18675` (`mt5`)；`tencent` / `ths` 强制 `Proxy: nil` 国内免翻墙；`binance` / `okx` / `bybit` / `alpaca` 独立代理隔离绝不影响国内 A 股。

```bash
# A股全自动桥接（支持国投证券/安信/miniQMT/同花顺/通达信）
python quantpulse_ths_qmt_bridge.py --mode auto --port 18668 --broker-name "国投证券"

# A股恒生 PTrade 官方桥接（打印 PTrade 端策略代码加 --print-strategy）
python quantpulse_ptrade_bridge.py --signal-dir C:\QuantPulse_PTrade --port 18668

# 腾讯/QMT 独立端口 18666
python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --broker-name "国投证券" --account-id 你的资金账号

# MT5 / MT4 可选 HTTP 网关（原生 Go 免 Python 通道已默认生效）
python quantpulse_mt5_bridge.py --port 18675 --token 你的口令
python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令
```
</details>

### 三、AI 助手（完全可选）与一键原地无感更新

- **不开 AI 也能直接赚钱**：默认关闭（`off`，纯量化最快最省心）；支持在「接实盘账户」底部的折叠栏开启 12 家模型：国内免翻墙 `deepseek`、`qwen`、`glm`、`kimi`、`doubao`；免费离线 `ollama`（`http://127.0.0.1:11434/v1`）；海外 `openai`、`anthropic`（`/v1/messages`）、`gemini`、`grok`、`openrouter`、`custom`。
- **一键原地无感更新（`#ota-update`）**：每次发版正式递增语义化版本号（`VERSION`）；启动 1.2 秒多线并发检测且每 30 分钟复检，有新版**直接自动弹窗**；点击升级并发测速多路国内免翻墙 CDN / 国内加速镜像 / 云盘，实时显示进度百分比与 MB/s 网速并可随时取消，严格通过 `SHA-256` 校验后自动识别 Windows 安装版/绿色版（`Portable`）与 macOS 原地覆盖重启并清零缓存（`updateCacheBytes = 0`），100% 保留 `~/.quantpulse` 里的加密钥匙（`vault.enc`）、实仓账本、策略与持仓。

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
