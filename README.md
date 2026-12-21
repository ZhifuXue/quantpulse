# QuantPulse 脉动量化

**会点鼠标就能用的本地量化交易终端（Windows & macOS）— A股 · 港股 · 美股 · 黄金外汇 · 加密货币全自动托管**

- **官网下载与小白图文主页**：https://zhifuxue.github.io/quantpulse/
- **小白 3 分钟上手教程**：https://zhifuxue.github.io/quantpulse/#quickstart
- **接自己真实账户保姆级图文步骤（含填空对照表）**：https://zhifuxue.github.io/quantpulse/#accounts
- **AI 大脑接入教程（可选，不开也能赚钱）**：https://zhifuxue.github.io/quantpulse/#ai-brain
- **小白高频问答 FAQ**：https://zhifuxue.github.io/quantpulse/#faq
- **GitHub 开源仓库 & Releases**：https://github.com/ZhifuXue/quantpulse
- **Google 云盘同步镜像**：https://drive.google.com/drive/folders/13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS

---

## 小白零门槛使用说明与真实账户接入指南

<!-- QP-README-STAMP-START -->
> **文档随发版自动同步**：`v1.0.0` · 支持 **8 大交易接口** · **5 套官方桥接** · **8 大原生策略 / 12 专核** · **12 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）
<!-- QP-README-STAMP-END -->

### 一、从下载到真钱全托管：全市场通用 4 步总流程

1. **先跑模拟盘不花钱（`paper`）**：下载安装后直接打开，默认已选好最省心的「新手极简智驾 + 进取最高收益」和免费模拟盘（真实行情、一分真钱不扣）；如果本金 ≤ 5 万买不起一手茅台，软件会自动替换成几百元一手的沪深 300 ETF (`sh510300`)。
2. **准备你的真钱凭据并在软件填格测通**：
   - 点软件右上角 **「接户与使用指南」** 一秒直达配置页 → 选中你的接口 → 按下方各市场表格填好 → 点 **「加密保存配置」** → 点 **「立即测试连通」** 看到绿色成功/真实余额。
3. **下 1 笔最小金额实盘试水单**：
   - 点左侧 **「行情与实盘」** → 右侧「执行接口」选你的真钱户 → 先点 **「风控预检」**（不花钱排雷），再买最小单位 1 笔（A 股 100 股 ETF / 炒币 10 USDT / 外汇 0.01 手 / 美股 1 股），去你的券商/交易所 App 确认看到成交单。
4. **设好红线 + 正式切真钱全托管**：
   - 先去左侧 **「安全护盾与更新」** 设好最大回撤与单日最大亏损红线 → 回左侧 **「一键智驾总览」**，把底部 **「执行通道」** 从 `高仿真模拟盘 (默认)` 改成你的真钱账户 → 点 **「一键寻优并启动全托管」**！随时可点右上角红色 **「紧急一键全停」** 1 秒冻结全部发单。

### 二、各市场真实账户怎么接（精到每一步与每一格怎么填）

#### 1. A 股真钱方式一：券商 miniQMT（`tencent` · 国内免翻墙 · 最稳后台静默下单）
- **申请权限**：直接发消息给你的券商客户经理（华泰/国金/国信/银河/东吴/海通/中金/招商等主流券商免费提供）：`您好，请帮我开通迅投 QMT 极简模式（miniQMT）个人量化交易权限，并发我客户端安装包。`
- **找路径**：登录 QMT 时勾选「独立交易 / 极简模式」→ 右键桌面 QMT 图标 →「打开文件所在的位置」→ 退回上一层进 `userdata_mini` 文件夹，复制顶部地址栏路径。
- **启动小助手**：解压 `QuantPulse-Bridges-MT4-MT5-THS-1.0.0.zip` → 双击 `一键启动实盘桥接-Windows.bat` → 选 `1` 粘贴路径与资金账号（端口默认 `18666`，保持黑框别关）。
- **软件填格**（点右上角「接户与使用指南」→ 腾讯自选股）：运行模式选 `本地实盘桥接 (bridge)` · 地址 `http://127.0.0.1:18666` · Token 填口令（没设留空）→「加密保存配置」→「立即测试连通」。

#### 2. A 股真钱方式二：同花顺独立下单 `xiadan.exe`（`ths` · 免翻墙 · 免申请权限）
- **找路径并登录**：右键桌面「同花顺」图标 →「打开文件所在的位置」找到 `xiadan.exe`（没有则打开同花顺点顶部「委托」自动安装）→ 按 `Shift + 右键` 复制文件地址 → 双击 `xiadan.exe` 登录券商（**交易时间千万不要最小化该窗口、电脑不要锁屏，先关掉广告弹窗！**）；也支持导入 `.blk / .ebk` 自选股。
- **启动小助手**：双击 `一键启动实盘桥接-Windows.bat` → 选 `2` 粘贴路径（端口 `18668`，保持黑框别关）。
- **软件填格**（同花顺）：运行模式选 `本地实盘桥接 (bridge)` · 地址 `http://127.0.0.1:18668` · Token 填口令（没设留空）→「加密保存配置」→「立即测试连通」。

#### 3. 黄金 / 外汇真钱：MetaTrader 5（`mt5` · 优先推荐，比 MT4 简单一半）
- **开两处开关**：登录 MT5（先核对左上角标题是 `MetaTrader 5` 以及市场报价里品种有无后缀如 `XAUUSDm`）→ 顶部「工具 → 选项 → EA交易」勾「允许算法交易」→ 点亮顶部绿色 ▶ **「算法交易 (Algo Trading)」**。
- **启动小助手**：双击 `一键启动实盘桥接-Windows.bat` → 选 `3` 自动装好连接组件（端口 `18675`，保持黑框别关）。
- **软件填格**（MetaTrader 5）：模式 `bridge` · 地址 `http://127.0.0.1:18675` · Token 填口令 →「加密保存配置」→「立即测试连通」（专属魔术码 `202615` 绝不误平手动单）。

#### 4. 黄金 / 外汇真钱：MetaTrader 4（`mt4` · Win & Mac 零依赖）
- **放入并编译 EA**：复制 `mt4/QuantPulse_MT4_Bridge.mq4` → MT4 点「文件 → 打开数据文件夹 → `MQL4/Experts`」粘贴 → 按 `F4` 打开 MetaEditor 双击该文件按 `F7` 编译看到 `0 error(s)` 后关闭编辑器。
- **拖图表点亮笑脸 🙂**：回 MT4 按 `Ctrl+N` 右键「EA交易 → 刷新」→ 把 `QuantPulse_MT4_Bridge` 拖到任意图表 → 弹窗「常用」页勾「允许实时自动交易」→ 点亮顶部「自动交易」绿灯 → 确认右上角出现**微笑小脸 🙂**（若是哭脸检查这两处）。
- **启动小助手**：Windows 双击 `一键启动实盘桥接-Windows.bat` 选 `4`；Mac 双击 `一键启动MT4连接助手-macOS.command`（零依赖，端口 `18674`，魔术码 `202612`）。
- **软件填格**（MetaTrader 4）：模式 `bridge` · 地址 `http://127.0.0.1:18674` · Token 填口令 →「加密保存配置」→「立即测试连通」。

#### 5. 比特币 / 加密货币真钱：币安（`binance`）与 欧易（`okx`）
- **两大安全铁律**：① 创建 API 钥匙时**只勾「读取 + 交易」，严禁勾选「提币 / 划转」**；② **测试网钥匙和正式站钥匙不通用**，切真钱必须去正式官网重建钥匙并把模式切为 `实盘生产交易 (Live)`！
- **币安 IP 白名单卡点解法**：币安要求绑定 IP 才能勾现货交易——打开 `https://api.ipify.org` 复制你当前出口 IP（开着梯子查固定节点 IP），在币安 API 页选「限制仅受信任的 IP 访问」粘进去保存，即可顺利勾选「允许现货及杠杆交易」。
- **软件填格**：
  - **币安**：模式选 `Live`（软件自动切地址为 `https://api.binance.com`；练手选 `testnet`）→ 粘入正式站 `API Key` + `API Secret`。
  - **欧易 OKX**：退回正式实盘模式申请 V5 API（自设 `Passphrase` 口令）→ 软件模式选 `Live`（地址 `https://www.okx.com`）→ 填满 **`API Key` + `API Secret` + `OKX Passphrase`** 三项。
  - **国内可选代理地址**（仅影响海外接口，绝不影响国内 A 股免翻墙）：Clash 填 `http://127.0.0.1:7890`（或 `7897`）、v2rayN 填 `http://127.0.0.1:10809`、Surge 填 `http://127.0.0.1:6152`。

#### 6. 美股免费模拟盘 & 真钱实盘：Alpaca（`alpaca` · 零佣金 T+0）
- **先练免费 10 万美元模拟盘**：`alpaca.markets` 邮箱注册 → 左侧选 **Paper Trading** → 右侧 **Generate New Key** 复制 `APCA-API-KEY-ID` 与 Secret → 软件选 `paper`（自动填 `https://paper-api.alpaca.markets`）粘入测通。
- **切真钱美股**：左侧点 **Live Account → Open Live Account** 提交护照/地址证明审核并入金 → 在 **Live Account** 页重新生成一对 Live Keys（与 Paper 不通用！）→ 软件选 `Live`（自动切 `https://api.alpaca.markets`）粘入 Live 钥匙测通即可！

<details>
<summary>🔧 极客 / 手动命令行参数（小白直接双击小助手即可，无需看这里）</summary>

- **5 套内置桥接文件**：`QuantPulse_MT4_Bridge.mq4`、`quantpulse_mt4_bridge.py`（纯 Python 3 零依赖）、`QuantPulse_MT5_Bridge.mq5`、`quantpulse_mt5_bridge.py`、`quantpulse_ths_qmt_bridge.py`
- **国内免翻墙与风控技术保证**：`tencent` 与 `ths` 强制 `Proxy: nil` 并叠加新浪精确 `qfq.js` 10 年前复权；`binance` 内建 `/api/v3/time` 自动校偏防 `-1021`；`okx` 测试网自动附加 `x-simulated-trading: 1`。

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
- **原地无感更新（`#ota-update`）**：软件自动校验 SHA-256 后原地覆盖升级并立刻清理旧包（`updateCacheBytes = 0`），升级 100 次硬盘空间不膨胀，100% 保留 `~/.quantpulse` 里的钥匙（`vault.enc`）、策略与持仓。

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
