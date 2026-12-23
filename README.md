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

1. **首页「我的持仓」一眼看钱与股票**：打开软件只保留 **4 个极简主菜单（我的持仓 / 自动赚钱 / 看行情买卖 / 接实盘账户）**，首页直接列出你的总资产、一共赚了多少钱、手里每只股票的买入成本、现在最新价与单股盈亏；**点击任意股票代码可一键复制 6 位代码**，3 秒切手机 App 下单。
2. **极度丝滑接实盘（打开即自动雷达扫描，没装国投电脑端也能整段粘贴 3 秒搞定）**：点左侧「接实盘账户」→ 启动即后台自动探测本机券商软件、MT4/MT5 与本地代理；A 股首推「不用装电脑软件 · 3 秒同步实仓」，支持 **📋 整段粘贴一键识别**（粘备忘录/微信文字自动认资金+中文股票名+股数+成本+实时股价）、中文联想自动带现价、热门股一键点加及 **🔔 手机提醒一键发测**！
3. **2 步开启自动赚钱**：点左侧「自动赚钱」→ 选股票组合或单只股票、选风格与预算 → 点「开始自动赚钱」，随时可在首页一键暂停或点击顶栏「紧急全部停止」。
4. **一键原地更新（有新版自动弹窗）**：软件每次打开自动检测新版本并弹窗提醒，顶栏与左下角也常驻 **「检查更新」** 按钮，点一下 **「立即一键更新并重启」** 自动下载（带实时进度条）、安全校验并原地覆盖重启（100% 保留持仓与设置，更新缓存恒定 `0 B`）。

### 二、4 大市场 30 秒丝滑接真钱攻略

#### 1. A 股全国 100+ 券商（`ths` / `tencent` · 免翻墙 · 含国投证券[原安信] / 东财 / 华泰 / 中信 / 招商等）
- **首推方式（不用在电脑上装国投证券/任何券商软件，手机 App / Mac / Windows 100% 通用）**：在左侧 **「接实盘账户 → 🇨🇳 A 股」** 选 **★ 国投证券(原安信)**（或任意券商），点 **「📋 整段粘贴一键识别」** 直接把资金与多只股票文字整段粘进去自动填表，或打中文名联想 / 点热门龙头标签（自动带最新参考价与预估总资产），填手机提醒可先点 **「🔔 发条测试到手机」** 验通 → 点 **「⚡ 3秒建好实仓账本」**！首页每 3 秒自动刷新真实股价与单股盈亏，点击代码一键复制去手机 App 跟单。
- **电脑进阶方式（Windows 全自动下单，找不到国投电脑端也能 1 分钟搞定）**：软件内提供免费 **同花顺电脑版** 一键直达链接（`https://download.10jqka.com.cn/`），登录时在券商列表选「国投证券」（老版本选「安信证券」）登录你同一个资金账号，然后回 QuantPulse 点「自动扫描并连接」静默接通（亦支持自动识别 QMT 内置 `xtquant`，零 `pip`、零黑框）。

#### 2. 黄金 / 外汇：MetaTrader 5 & MetaTrader 4（`mt5` / `mt4` · 纯 Go 原生免 Python 直连！）
- 打开 QuantPulse 左侧 **「接实盘账户 → 🥇 黄金/外汇」** → 选 MT5（推荐）或 MT4 → 点 **「⚡ 一键自动安装插件并连接」**，软件自动把 `QuantPulse_MT5_Bridge.mq5` / `QuantPulse_MT4_Bridge.mq4` 写入电脑插件目录并尝试编译，纯 Go 原生直连免装 Python、自动适配 `XAUUSDm / XAUUSD.pro / GOLD` 等后缀（魔术码 `202615` / `202612` 隔离手动单）；只用手机炒黄金亦可 3 秒建好手机跟单实仓。

#### 3. 比特币 / 加密货币：币安（`binance`）与 欧易（`okx`）（自动找本地代理 + 官网直达！）
- **安全铁律**：创建交易钥匙时**只勾选「读取 + 交易」，千万不要勾选「提币 / 划转」**。
- 打开软件 **「接实盘账户 → ₿ 炒币」**：软件内提供 **去币安/欧易创建钥匙一键直达**、**📋 一键复制我的上网 IP**（直接粘进币安白名单）、多行整段粘贴自动拆分 Key/Secret 并提示确认 → 点 **「⚡ 一键连接」**，软件自动识别已探测到的本机代理并自动辨别真钱实盘（`live`）与测试盘（`testnet`）！

#### 4. 美股免费模拟盘 & 真钱实盘：Alpaca（`alpaca` · 零佣金 T+0）
- 点软件内直达按钮打开 `alpaca.markets` 邮箱注册免费送 10 万美元模拟盘（真钱开 Live Account 后重新生成钥匙）→ 粘进软件 **「接实盘账户 → 🇺🇸 美股」** 点 **「⚡ 一键连接」**，自动找本地代理并识别模拟或真钱环境！

<details>
<summary>🔧 极客 / 手动端口与命令行参数（普通用户直接使用软件内 30 秒向导即可）</summary>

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
- **一键原地无感更新（`#ota-update`）**：启动自动检测并弹窗提醒，顶栏与左下角常驻 **「检查更新」** 按钮；自动识别 Windows 安装版与绿色版（`Portable`）及 macOS，安全校验（SHA-256）通过后原地覆盖重启并清零缓存（`updateCacheBytes = 0`），100% 保留 `~/.quantpulse` 里的加密钥匙（`vault.enc`）、实仓账本、策略与持仓。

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
