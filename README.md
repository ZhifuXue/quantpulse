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

3. **5 大市场最优频率专属定制脚本（含通用极低回撤弹簧） + 沙箱开发工坊**
   - **A股 (`CN_STOCK`)**：`1d / 60m` 严格牛熊护盾 + 极低回撤回踩弹簧与主升复利（每 20s 巡检），专为 T+1 锁仓与 0.05% 卖出印花税优化。
   - **美股 (`US_STOCK`)**：`1d / 60m` 抢跑机构踏空 + 宽吊灯顺势主升（每 10s 巡检），发挥 T+0 零佣优势。
   - **港股 (`HK_STOCK`)**：`1d / 60m` 高胜率弹簧低吸 + 分形层流低换手主升（每 20s 巡检），覆盖双边高印花税。
   - **外汇 / 黄金 (`FOREX`)**：`1h / 1d` 凸性偏度双向多空 (`SHORT`) + 三阶棘轮锁盈（每 6s 巡检），剔除 5m 点差磨损。
   - **加密货币 (`CRYPTO`)**：`4h / 1h` 零冲击双模态脉冲 + 瀑布双向做空 (`SHORT`)（每 5s 巡检），剔除 5m 高手续费插针磨损。
   - **通用极低回撤模板 (`tpl_universal_low_dd_spring`)**：严格上升宏观护盾 + RSI(3) 回踩弹簧短平快止盈 + 7 模板全内置（6 JS + 1 Python 3）。
   - 内置纯 Go 高速 JS 策略沙箱（`120ms` 防死循环熔断保护、`260` 根滑动窗口，暴露 `emaAt/hmaAt/highest/lowest/peakHigh/troughLow/entropy/fractalDim/whaleFlow/skew`）。

4. **逐品种 3 批次真数据自寻优引擎 + 新手三步极简一键智驾**
   - **双界面无缝切换**：默认 `新手极简智驾`（选市场 → 选稳健/均衡/进取 → 点一键寻优启动），随时一键切至 `专业极客终端` 查看全量风控、L5 盘口与脚本工坊。
   - **逐品种独立 3 批次盲测**：每个交易品种独立拉取最深 900–1023 根真实 K 线（国内强制 `Proxy: nil` 免翻墙），并发比对 7 大内置掠食策略 + 定制 JS 脚本跨多周期（第 1 批早期历史 / 第 2 批中期演变 / 第 3 批近期样本外），输出收益-回撤综合评分与 `S/A/A-/B` 安全等级。
   - **新手全自动防踩坑**：自动配置硬风控熔断上限、模拟盘资金自动补足、A 股 100 股整手买不起（如小资金选茅台）自动建议/替换低门槛蓝筹 `sh510300`。

5. **可选通用 AI 交易决策大脑（12 大主流模型）**
   - 免翻墙直连：DeepSeek、通义千问 Qwen、智谱 GLM、Kimi、火山豆包。
   - 全球与本地：OpenAI、Anthropic Claude（原生 `/v1/messages`）、Google Gemini、xAI Grok、OpenRouter、本地 Ollama/vLLM 及任意 OpenAI 兼容网关。
   - 支持 **关闭（纯量化） / 仅建议 / 副驾共振 / AI 全权决策** 四种模式；超时或断网自动无缝降级回纯量化，绝不中断交易，且 100% 受硬风控防火墙约束。

6. **原地无感热更新 · 零磁盘膨胀**
   - 通过 SHA-256 严格校验后原子替换当前程序，并**在更新完毕与每次启动时自动彻底删除旧包、`.old/.new` 残留与临时下载文件**，升级 100 次硬盘空间占用依然恒定，100% 保留 `~/.quantpulse` 加密密钥保险库 (`vault.enc`)、策略与持仓状态。

## 本地开发与全量自测

```bash
# 运行 5 阶段零 Bug 回归测试（含 Go -race 并发竞态检测、真实免翻墙行情探针、T+1/熔断端到端校验与双端交叉编译）
bash scripts/run-regression-suite.sh

# 打包 Windows (.exe Setup/Portable) + macOS (Universal/arm64/x64 .dmg/.zip) + Linux
bash scripts/package-all.sh
```

> **风险提示**：历史回测与仿真模拟不构成未来收益保证；开启实盘全托管前，请务必在内置高仿真模拟盘验证策略表现并合理配置最大回撤与单日亏损硬熔断。
