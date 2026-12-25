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
> **文档随发版自动同步**：`v1.2.0` · 支持 **8 大交易接口** · **5 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 一、从下载到真钱全托管：全市场通用 4 步

1. **极简收纳界面 · 首页直看持仓与盈亏**：只保留 **4 个主菜单（我的持仓 / 自动赚钱 / 看行情买卖 / 接实盘账户）**，首页全新高级持仓看板：顶部大字显示总资产、今日盈亏、累计盈亏与资产走势小图，下面逐只列出每只股票的成本价/最新价/今日涨跌/仓位占比/赚亏（可一键排序），右侧圆环图看钱都放在哪、几只赚几只亏，并支持「隐藏金额」一键遮挡；高阶参数、下载直链、AI 军师、资产曲线全部收纳在折叠抽屉内，**功能 0 删减、页面清爽 3 倍**。
2. **1 键智能连券商 + 掉线自愈全托管**：点「接实盘账户」→ 选券商后点**唯一主按钮「⚡ 一键智能连接」**，自动按「已在线网关 → 券商官方 miniQMT（实测 `query_account_infos` 自动识号）→ 标准同花顺独立端免 Python Win32（已修掉抢焦点、毁剪贴板与假连接 Bug）→ 弹出登录窗并 2 秒自动接管」接入；实盘托管运行中内置**断线自动重连看门狗**，无需人工干预！
3. **1 键开启全自动赚钱**：点「自动赚钱」→ 选组合直接点 **「🚀 启动实盘全自动托管」**（默认最高收益 + 硬止损保护 + 自动绑定已连实盘），预算/风格/单股/历史回测收纳在下方折叠抽屉随时微调。
4. **国内多路高速并发下载 + 正式版本号递增 + 实时进度条**：每次发版正式递增版本号（如 `v1.0.0 → v1.1.0`），启动 1.2 秒内并发探测多条国内免翻墙线路（每 30 分钟复检），发现新版**直接自动弹窗提醒**；点击 **「立即升级」** 后并发测速 jsDelivr / Fastly / 国内加速镜像 / 云盘自动选最快线路下载，进度条实时展示百分比、已下载大小与实时网速（MB/s）并支持取消，严格 `SHA-256` 校验后自动原地替换重启（缓存恒定 `0 B`，持仓与密钥 100% 保留）。

### 二、4 大市场 100% 全自动直连券商实盘接口攻略

#### 1. A 股全国 100+ 券商全自动直连（`ths` / `tencent` · 免翻墙 · 含国投证券[原安信] / 华泰 / 中信 / 招商 / 东财等）
- **1 键智能连接 + 登完 2 秒自动接管 + 掉线自动重连**：在「接实盘账户」选好券商（默认国投证券，下拉含 24+ 家并支持任意手输）点 **「⚡ 一键智能连接」**，自动探测已在线网关 / 官方 `miniQMT` / 标准同花顺下单端；未登录时自动拉起匹配的官方登录窗或给出正版直链并在后台 2 秒守望接管；**严格校验真实资金可读后才标记连通**（绝不假连），实盘运行期间遇到断线自动重连！
- **通道 ①（最稳推荐 · 毫秒级直连券商柜台）**：**券商官方量化接口 `miniQMT`**——折叠栏内一键复制话术找客户经理免费开通，登录后软件自动通过 `query_account_infos()` 识别资金账号并静默调用 QMT 内置环境（免装 Python），支持五档市价即时成交、撤单与锁屏 24 小时稳定全自动运行！
- **通道 ②（零门槛免 QMT · 全国 100+ 券商即插即用）**：**纯 Go 原生 Win32 直连标准同花顺独立下单端（0 Python / 0 pip）**——无需申请 QMT，安装免费 **同花顺电脑版**（`https://download.10jqka.com.cn/ths/windows/`）顶部点「委托」选「国投证券」（老版选「安信证券」）或任意券商登录即可全自动读写持仓与下单（25 秒缓存 + 剪贴板备份还原，绝不每 6 秒抢焦点，并实时捕获券商拒单弹窗原因）！
- **通道 ③（Win & Mac 通用 · 远程实盘网关直连）**：把内置网关跑在任意 Windows 电脑或云桌面上（`--host 0.0.0.0 --token 你的口令`），苹果 Mac 展开「高级：手动指定通道」填地址和口令即可 24 小时远程全自动交易 A 股！

#### 2. 黄金 / 外汇：MetaTrader 5 & MetaTrader 4（`mt5` / `mt4` · 纯 Go 原生免 Python 全自动直连！）
- 打开 QuantPulse 左侧 **「接实盘账户 → 🥇 黄金/外汇」** → 选 MT5（推荐）或 MT4 → 点 **「⚡ 一键安装插件并免 Python 直连」**，软件自动把 `QuantPulse_MT5_Bridge.mq5` / `QuantPulse_MT4_Bridge.mq4` 写入电脑插件目录并尝试静默编译，纯 Go 原生直连免装 Python、自动适配 `XAUUSDm / XAUUSD.pro / GOLD` 等后缀，24 小时全自动多空（魔术码 `202615` / `202612` 隔离手动单）。

#### 3. 比特币 / 加密货币：币安（`binance`）与 欧易（`okx`）（官方接口直连 + 自动找代理！）
- **安全铁律**：创建交易钥匙时**只勾选「读取 + 交易」，千万不要勾选「提币 / 划转」**。
- 打开软件 **「接实盘账户 → ₿ 炒币」**：粘贴两行密钥自动拆分，点 **「⚡ 一键直连」** 自动扫描本机代理端口并自动辨别真钱实盘（`live`）与测试盘（`testnet`）；官网直达、复制出口 IP 与手动代理收纳在下方折叠抽屉！

#### 4. 美股纯官方接口直连：Alpaca（`alpaca` · 零客户端 · Win & Mac 通用 · 零佣金 T+0）
- 展开抽屉点直达链接打开 `alpaca.markets` 邮箱注册即送 10 万美元免费模拟盘（真钱开 Live Account 后重新生成钥匙）→ 粘进软件 **「接实盘账户 → 🇺🇸 美股」** 点 **「⚡ 一键直连」**，无需任何桌面客户端，全自动无人值守交易美股！

<details>
<summary>🔧 极客 / 手动端口与命令行参数（普通用户直接使用软件内 1 键智能连接即可）</summary>

- **5 套内置桥接文件**：`QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`、`QuantPulse_MT5_Bridge.mq5`、`quantpulse_mt5_bridge.py`、`quantpulse_ths_qmt_bridge.py`
- **默认通道与本地端口**：内置零风险模拟盘 `paper`；实盘本地桥接端口 `18666` (`tencent` QMT)、`18668` (`ths` 全券商/同花顺)、`18674` (`mt4`)、`18675` (`mt5`)；`tencent` / `ths` 强制 `Proxy: nil` 国内免翻墙并叠加新浪 `qfq.js` 10 年精确前复权；`binance` 内建 `/api/v3/time` 自动校偏防 `-1021`；`okx` 测试网自动附加 `x-simulated-trading: 1`。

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
