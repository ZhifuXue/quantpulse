import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import type { AIConfig, AIProviderPreset, BridgeFile, BrokerProfile } from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  onBrokersChanged: (b: BrokerProfile[]) => void;
  onAIConfigChanged: (c: AIConfig) => void;
  onNotify: (msg: string) => void;
}

const BROKER_SETUP_GUIDES: Record<string, { badge: string; steps: string[]; cmd?: string }> = {
  paper: {
    badge: '新手第一步 · 免费练手',
    steps: [
      '什么账号钥匙都不用填！软件连的是真实实时行情，花的是虚拟钱，一分真钱都不会扣。',
      '自带 A股 T+1、手续费与滑点模拟，建议先跑几天确认满意，再切去接自己的真钱户。',
    ],
  },
  tencent: {
    badge: 'A股真钱 · 券商 miniQMT',
    steps: [
      '看行情与模拟盘免翻墙即开即用；若接 A股真钱：先联系券商免费开通「迅投 miniQMT」并在 Windows 勾选极简模式登录。',
      '下载下方桥接包解压 → 双击「一键启动实盘桥接-Windows.bat」选 1 → 按提示填入 userdata_mini 路径与资金账号（保持黑框别关）。',
      '下方填格：运行模式选「本地实盘桥接 (bridge)」，地址确认 http://127.0.0.1:18666，Token 填小助手口令（没设留空）→ 点「加密保存配置」→「立即测试连通」。',
      '测通后到左侧「一键智驾总览」底部把「执行通道」改成「腾讯自选股」即可用真钱全托管！',
    ],
    cmd: 'pip install xtquant && python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --qmt-path "C:\\国金证券QMT交易端\\userdata_mini" --account-id 你的资金账号 --token 你的口令',
  },
  ths: {
    badge: 'A股真钱 · 同花顺/QMT',
    steps: [
      '右键桌面同花顺图标 →「打开文件所在的位置」找到 xiadan.exe，先双击登录你的券商（交易期间切勿最小化窗口或锁屏！）。',
      '下载桥接包解压 → 双击「一键启动实盘桥接-Windows.bat」选 2（有 miniQMT 推荐选 1 更稳），保持黑框别关。',
      '下方填格：运行模式选「本地实盘桥接 (bridge)」，地址确认 http://127.0.0.1:18668，Token 填口令（没设留空）→「加密保存配置」→「立即测试连通」。',
      '测通后建议先去左侧「行情与实盘」买 100 股 ETF (sh510300) 试水，确认券商 App 成交后再开全托管！',
    ],
    cmd: 'pip install easytrader && python quantpulse_ths_qmt_bridge.py --mode ths --port 18668 --xiadan-path "C:\\同花顺软件\\同花顺\\xiadan.exe" --token 你的口令',
  },
  mt5: {
    badge: '黄金/外汇真钱 · 最简单推荐',
    steps: [
      '打开电脑 MT5 登录账户 → 顶部菜单「工具 → 选项 → EA交易」勾「允许算法交易」→ 点亮顶部绿色 ▶「算法交易 (Algo Trading)」。',
      '下载桥接包双击「一键启动实盘桥接-Windows.bat」选 3（保持黑框别关；注意核对 MT5 里品种是否带后缀如 XAUUSDm）。',
      '下方填格：模式选「bridge」，地址确认 http://127.0.0.1:18675，Token 填口令（没设留空）→「加密保存配置」→「立即测试连通」。',
      '测通后在左侧「一键智驾总览」底部把「执行通道」选为 MetaTrader 5 启动即可（魔术码 202615，绝不误平手动单）。',
    ],
    cmd: 'pip install MetaTrader5 && python quantpulse_mt5_bridge.py --port 18675 --token 你的口令',
  },
  mt4: {
    badge: '黄金/外汇真钱 · 零依赖小助手',
    steps: [
      '下载下方 QuantPulse_MT4_Bridge.mq4 → MT4 点「文件 → 打开数据文件夹 → MQL4/Experts」粘进去 → 按 F4 打开编辑器双击后按 F7 编译（0 error）。',
      '回 MT4 按 Ctrl+N 右键「EA交易 → 刷新」，拖到任意图表勾「允许实时自动交易」并点亮顶部「自动交易」，看到右上角微笑小脸 🙂。',
      'Windows 双击「一键启动实盘桥接-Windows.bat」选 4（Mac 双击「一键启动MT4连接助手-macOS.command」），保持窗口别关。',
      '下方模式选「bridge」，地址确认 http://127.0.0.1:18674 →「加密保存配置」→「立即测试连通」看到余额即通！',
    ],
    cmd: 'python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令',
  },
  binance: {
    badge: '炒币真钱 · 严禁勾「提币」',
    steps: [
      '登录币安正式站 → 头像 →「API 管理 → 创建 API」（若不让勾现货交易，先选「限制仅受信任 IP」粘入本机/梯子出口 IP 保存）。权限只勾「读取 + 现货交易」，严禁勾「提现」！',
      '切真钱必看：下方「运行模式」改为「实盘生产交易 (Live)」（接口地址会自动切到 https://api.binance.com），粘入正式站 API Key 与 Secret（测试网钥匙不通用！）。',
      '国内网络请在「可选代理地址」填梯子本地端口（如 Clash 填 http://127.0.0.1:7890，v2rayN 填 http://127.0.0.1:10809），绝不影响国内 A股直连。',
      '点「加密保存配置」→「立即测试连通」看到真实 USDT 余额后，回总览把「执行通道」改成币安即可！',
    ],
  },
  okx: {
    badge: '炒币真钱 · 严禁勾「提币」',
    steps: [
      '登录欧易正式站 → 头像 →「API → 申请 V5 API」（先用模拟盘练手请切右上角模拟交易建模拟 API）。权限只勾「读取 + 交易」，严禁勾「提币」！',
      '切真钱必看：下方「运行模式」选「实盘生产交易 (Live)」（练手选 testnet），依次粘入 API Key、API Secret 和你自设的 OKX Passphrase 三项。',
      '国内受限请在「可选代理地址」填梯子本地端口（如 http://127.0.0.1:7890），然后点「加密保存配置」→「立即测试连通」。',
      '看到真实余额后，先去「行情与实盘」试 10 USDT 小额单，再回总览把「执行通道」选成欧易 OKX 开启托管！',
    ],
  },
  alpaca: {
    badge: '美股 · Paper 模拟 / Live 真钱',
    steps: [
      '免费练手：alpaca.markets 邮箱注册即送 10 万美元 Paper Trading 模拟盘，右侧点 Generate New Key 复制 Key ID 和 Secret。',
      '切真钱美股：左侧点 Live Account 提交审核并入金，在 Live 页面重新生成一对 Live Keys（与 Paper 不通用！）。',
      '下方填格：模拟选「paper」（自动填 paper-api），真钱选「live」（自动切 api.alpaca.markets），粘贴 Key ID 到 API Key、Secret 到 API Secret（需代理填本地代理）。',
      '点「加密保存配置」→「立即测试连通」看到美元余额后，回总览「执行通道」选「美股 Alpaca」即可！',
    ],
  },
};

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  aiConfig,
  aiProviders,
  onBrokersChanged,
  onAIConfigChanged,
  onNotify,
}) => {
  const [editingBroker, setEditingBroker] = useState<string>('tencent');
  const [mode, setMode] = useState('paper');
  const [endpoint, setEndpoint] = useState('');
  const [proxyUrl, setProxyUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [apiSecret, setApiSecret] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [testingId, setTestingId] = useState('');
  const [bridges, setBridges] = useState<BridgeFile[]>([]);

  // AI Brain state
  const [aiForm, setAiForm] = useState<AIConfig>(aiConfig);
  const [aiKeyInput, setAiKeyInput] = useState('');
  const [aiTesting, setAiTesting] = useState(false);
  const [aiTestOut, setAiTestOut] = useState<string>('');

  useEffect(() => {
    setAiForm(aiConfig);
  }, [aiConfig]);

  useEffect(() => {
    api.getBridges().then((r) => setBridges(r.bridges || [])).catch(() => {});
  }, []);

  useEffect(() => {
    const b = brokers.find((x) => x.id === editingBroker);
    if (b) {
      setMode(b.mode || 'paper');
      setEndpoint(b.endpoint || '');
      setProxyUrl(b.proxyUrl || '');
      setApiKey('');
      setApiSecret('');
      setPassphrase('');
    }
  }, [editingBroker, brokers]);

  const handleTestBroker = async (id: string) => {
    setTestingId(id);
    try {
      const res = await api.testBroker(id);
      onBrokersChanged(brokers.map((b) => (b.id === id ? res.broker : b)));
      onNotify(res.ok ? res.message : `测速提示：${res.message}`);
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setTestingId('');
    }
  };

  const handleSaveBroker = async () => {
    try {
      const res = await api.configureBroker({
        id: editingBroker,
        enabled: true,
        mode,
        endpoint,
        proxyUrl,
        apiKey: apiKey || undefined,
        apiSecret: apiSecret || undefined,
        passphrase: passphrase || undefined,
      });
      onBrokersChanged(res.brokers);
      setApiKey('');
      setApiSecret('');
      setPassphrase('');
      onNotify(`接口 ${res.broker.name} 配置已加密保存至本地 AES-256-GCM 保险库`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleSaveAI = async () => {
    try {
      const res = await api.saveAIConfig({
        ...aiForm,
        enabled: aiForm.mode !== 'off',
        apiKey: aiKeyInput || undefined,
      });
      onAIConfigChanged(res.config);
      setAiKeyInput('');
      onNotify(`AI 交易大脑配置已保存 (${res.config.provider} / ${res.config.model} · 模式: ${res.config.mode})`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    setAiTestOut('');
    try {
      const res = await api.testAI('sh600519');
      setAiTestOut(JSON.stringify({ ok: res.ok, decision: res.decision, quantBaseline: res.quantSignal, error: res.error }, null, 2));
      onNotify(res.ok ? 'AI 量化决策链路测试成功' : `AI 已安全降级回退：${res.error || '当前处于关闭态'}`);
    } catch (e: unknown) {
      setAiTestOut(String(e));
    } finally {
      setAiTesting(false);
    }
  };

  const activeBrokerObj = brokers.find((b) => b.id === editingBroker);
  const activeGuide = BROKER_SETUP_GUIDES[editingBroker] || BROKER_SETUP_GUIDES.paper;
  const activePreset = aiProviders.find((p) => p.id === aiForm.provider);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Brokers Grid + Configuration */}
      <div style={{ display: 'grid', gridTemplateColumns: '1.35fr 1fr', gap: 14, alignItems: 'start' }}>
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>多市场实盘 / 仿真交易接口中心</h2>
              <div className="qp-card-sub">
                腾讯自选股 & 同花顺严格锁定「国内免翻墙直连通道」(Proxy: nil)；海外交易所可按需独立配置代理互不干扰
              </div>
            </div>
          </div>

          <div className="qp-grid-2">
            {brokers.map((b) => {
              const selected = editingBroker === b.id;
              return (
                <div
                  key={b.id}
                  onClick={() => setEditingBroker(b.id)}
                  style={{
                    border: `1px solid ${selected ? 'var(--accent)' : 'var(--border-hairline)'}`,
                    background: selected ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                    borderRadius: 11,
                    padding: '12px 14px',
                    cursor: 'pointer',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                    <span style={{ fontWeight: 650, fontSize: 13 }}>{b.name.split(' (')[0]}</span>
                    <div style={{ display: 'flex', gap: 4 }}>
                      {b.directChina && <span className="qp-tag green">免翻墙</span>}
                      <span className={`qp-tag ${b.connected ? 'blue' : ''}`}>
                        {b.connected ? `${b.latencyMs || 1}ms` : b.mode}
                      </span>
                    </div>
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>
                    {b.statusMessage}
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 4 }}>
                    <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {b.hasApiKey ? `Key: ${b.apiKeyMasked}` : `模式: ${b.mode}`}
                    </span>
                    <button
                      className="qp-btn qp-btn-sm"
                      disabled={testingId === b.id}
                      onClick={(e) => {
                        e.stopPropagation();
                        handleTestBroker(b.id);
                      }}
                    >
                      {testingId === b.id ? '测速中...' : '连通性测速'}
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        {/* Selected Broker Config & Official EA / Bridge Export */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="qp-card">
            <div className="qp-card-header">
              <div>
                <h3 className="qp-card-title">配置接口：{activeBrokerObj?.name}</h3>
                <div className="qp-card-sub">所有 API Key / Secret 均使用本地 AES-256-GCM 加密存储，绝不上传云端</div>
              </div>
              <a
                href="https://zhifuxue.github.io/quantpulse/#accounts"
                target="_blank"
                rel="noreferrer"
                className="qp-btn qp-btn-sm"
                style={{ textDecoration: 'none', whiteSpace: 'nowrap' }}
              >
                查看小白图文教程 ↗
              </a>
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div
                style={{
                  background: 'var(--bg-canvas)',
                  border: '1px solid var(--border-hairline)',
                  borderRadius: 9,
                  padding: '10px 12px',
                  fontSize: 12,
                  color: 'var(--text-secondary)',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 5 }}>
                  <strong style={{ color: 'var(--text-primary)' }}>小白接户步骤</strong>
                  <span className="qp-tag blue" style={{ fontSize: 10 }}>{activeGuide.badge}</span>
                </div>
                <ol style={{ margin: '0 0 0 16px', padding: 0, lineHeight: 1.55 }}>
                  {activeGuide.steps.map((st, idx) => (
                    <li key={idx}>{st}</li>
                  ))}
                </ol>
                {activeGuide.cmd && (
                  <details style={{ marginTop: 7 }}>
                    <summary style={{ cursor: 'pointer', fontSize: 11, color: 'var(--text-muted)' }}>
                      🔧 极客手动命令行（小白直接双击小助手即可，点此展开）
                    </summary>
                    <div style={{ marginTop: 6, display: 'flex', gap: 6, alignItems: 'center' }}>
                      <code
                        className="mono"
                        style={{
                          flex: 1,
                          fontSize: 10.5,
                          padding: '6px 8px',
                          borderRadius: 6,
                          background: 'var(--bg-subtle)',
                          overflowX: 'auto',
                          whiteSpace: 'nowrap',
                          color: 'var(--text-primary)',
                        }}
                      >
                        {activeGuide.cmd}
                      </code>
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm"
                        onClick={() => {
                          navigator.clipboard?.writeText(activeGuide.cmd || '').then(
                            () => onNotify('已复制桥接启动命令'),
                            () => onNotify('复制失败，请手动选中命令复制'),
                          );
                        }}
                      >
                        复制
                      </button>
                    </div>
                  </details>
                )}
              </div>

              <div>
                <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>运行模式</label>
                <select
                  className="qp-select"
                  value={mode}
                  onChange={(e) => {
                    const nextMode = e.target.value;
                    setMode(nextMode);
                    if (editingBroker === 'binance') {
                      setEndpoint(nextMode === 'live' ? 'https://api.binance.com' : 'https://testnet.binance.vision');
                    } else if (editingBroker === 'alpaca') {
                      setEndpoint(nextMode === 'live' ? 'https://api.alpaca.markets' : 'https://paper-api.alpaca.markets');
                    } else if (editingBroker === 'okx' && !endpoint) {
                      setEndpoint('https://www.okx.com');
                    } else if (nextMode === 'bridge' && !endpoint) {
                      const bridgeDefaults: Record<string, string> = {
                        tencent: 'http://127.0.0.1:18666',
                        ths: 'http://127.0.0.1:18668',
                        mt4: 'http://127.0.0.1:18674',
                        mt5: 'http://127.0.0.1:18675',
                      };
                      if (bridgeDefaults[editingBroker]) setEndpoint(bridgeDefaults[editingBroker]);
                    }
                  }}
                >
                  <option value="paper">托管仿真模拟盘 (Paper · 真实行情+零风险验证)</option>
                  <option value="bridge">本地实盘桥接 (MT4/MT5 EA · 同花顺 xiadan · miniQMT)</option>
                  <option value="testnet">交易所官方 Testnet / Demo 测试网</option>
                  <option value="live">实盘生产交易 (Live · 经过硬风控守护)</option>
                </select>
              </div>

              {editingBroker !== 'paper' && (
                <>
                  <div>
                    <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>接口地址 / 本地桥接 Endpoint</label>
                    <input className="qp-input mono" value={endpoint} onChange={(e) => setEndpoint(e.target.value)} placeholder="http://127.0.0.1:18675 或 https://api.binance.com" />
                  </div>

                  {!activeBrokerObj?.directChina && (
                    <div>
                      <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>可选代理地址 (仅海外接口生效，不影响腾讯/同花顺直连)</label>
                      <input className="qp-input mono" value={proxyUrl} onChange={(e) => setProxyUrl(e.target.value)} placeholder="http://127.0.0.1:7890 (留空则直连)" />
                    </div>
                  )}

                  <div>
                    <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                      API Key / 本地桥接 Token {activeBrokerObj?.hasApiKey ? `(已保存 ${activeBrokerObj.apiKeyMasked})` : ''}
                    </label>
                    <input className="qp-input mono" type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="留空保持不变，输入新密钥立即覆盖加密" />
                  </div>

                  {(editingBroker === 'binance' || editingBroker === 'okx' || editingBroker === 'alpaca') && (
                    <div>
                      <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                        API Secret {activeBrokerObj?.hasSecret ? '(已加密保存)' : ''}
                      </label>
                      <input className="qp-input mono" type="password" value={apiSecret} onChange={(e) => setApiSecret(e.target.value)} placeholder="输入 Secret Key" />
                    </div>
                  )}

                  {editingBroker === 'okx' && (
                    <div>
                      <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>OKX Passphrase</label>
                      <input className="qp-input mono" type="password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} placeholder="输入 OKX API 口令" />
                    </div>
                  )}
                </>
              )}

              <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
                <button className="qp-btn qp-btn-primary" style={{ flex: 1 }} onClick={handleSaveBroker}>
                  加密保存配置
                </button>
                <button className="qp-btn" onClick={() => handleTestBroker(editingBroker)}>
                  立即测试连通
                </button>
              </div>
            </div>
          </div>

          {/* Ready-to-Download Official EA & Domestic Broker Bridges */}
          <div className="qp-card">
            <div className="qp-card-header">
              <div>
                <h3 className="qp-card-title">官方实盘桥接插件 & EA 一键导出</h3>
                <div className="qp-card-sub">内置于客户端，离线可直接导出至 MT4 / MT5 / 同花顺 / miniQMT</div>
              </div>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {bridges.map((br) => (
                <div
                  key={br.id}
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 10,
                    padding: '9px 11px',
                    borderRadius: 8,
                    border: '1px solid var(--border-hairline)',
                    background: 'var(--bg-canvas)',
                  }}
                >
                  <div>
                    <div className="mono" style={{ fontWeight: 650, fontSize: 12.2 }}>{br.filename}</div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>{br.description}</div>
                  </div>
                  <a
                    className="qp-btn qp-btn-sm"
                    style={{ textDecoration: 'none' }}
                    href={`/api/bridges?id=${encodeURIComponent(br.id)}&download=1`}
                    download={br.filename}
                  >
                    下载
                  </a>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>

      {/* Universal Optional AI Decision Brain */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>通用 AI 交易决策大脑（完全可选 · 支持全球 12 大主流模型与本地 Ollama）</h2>
            <div className="qp-card-sub">
              可随时关闭运行纯数学量化，或开启「副驾风控共振 / AI 全权决策」；即使 AI 断网或超时也自动无缝降级，绝不中断交易，所有决策仍受本地硬风控约束
            </div>
          </div>
          <span className={`qp-tag ${aiForm.mode !== 'off' ? 'blue' : ''}`}>
            当前模式：{aiForm.mode === 'off' ? '已关闭 (纯量化)' : aiForm.mode === 'advisory' ? '辅助研判' : aiForm.mode === 'copilot' ? '副驾共振' : 'AI全托管'}
          </span>
        </div>

        <div className="qp-grid-3" style={{ marginBottom: 12 }}>
          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>AI 介入模式 (可选)</label>
            <select
              className="qp-select"
              value={aiForm.mode}
              onChange={(e) => setAiForm({ ...aiForm, mode: e.target.value as AIConfig['mode'], enabled: e.target.value !== 'off' })}
            >
              <option value="off">关闭 — 100% 纯数学量化策略独立运行</option>
              <option value="advisory">仅辅助建议 — 记录 AI 研判理由但不改单</option>
              <option value="copilot">副驾共振 (推荐) — AI 否决高危买点并微调仓位倍数</option>
              <option value="full_ai">AI 全权决策 — AI 直接输出买卖/止损/止盈 (硬风控兜底)</option>
            </select>
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>AI 服务商（前5个免翻墙直连）</label>
            <select
              className="qp-select"
              value={aiForm.provider}
              onChange={(e) => {
                const pr = aiProviders.find((p) => p.id === e.target.value);
                if (pr) {
                  setAiForm({
                    ...aiForm,
                    provider: pr.id,
                    model: pr.defaultModel,
                    baseUrl: pr.baseUrl,
                    directChina: pr.directChina,
                  });
                }
              }}
            >
              {aiProviders.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
            </select>
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>模型名称 (支持手动输入任意模型 ID)</label>
            <input
              className="qp-input mono"
              list="ai-model-suggestions"
              value={aiForm.model}
              onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
            />
            <datalist id="ai-model-suggestions">
              {(activePreset?.models || []).map((m) => <option key={m} value={m} />)}
            </datalist>
          </div>
        </div>

        <div className="qp-grid-3" style={{ marginBottom: 12 }}>
          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>API Base URL</label>
            <input className="qp-input mono" value={aiForm.baseUrl} onChange={(e) => setAiForm({ ...aiForm, baseUrl: e.target.value })} />
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
              AI API Key {aiConfig.hasApiKey ? `(已加密保存 ${aiConfig.apiKeyMasked})` : '(本地 Ollama 无需填写)'}
            </label>
            <input
              className="qp-input mono"
              type="password"
              value={aiKeyInput}
              onChange={(e) => setAiKeyInput(e.target.value)}
              placeholder="sk-...（仅加密存储于本机 ~/.quantpulse/vault.enc）"
            />
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
              最低执行置信度阈值 ({Math.round((aiForm.minConfidence || 0.65) * 100)}%)
            </label>
            <input
              className="qp-input num"
              type="number"
              min={0.3}
              max={0.95}
              step={0.05}
              value={aiForm.minConfidence}
              onChange={(e) => setAiForm({ ...aiForm, minConfidence: Number(e.target.value) })}
            />
          </div>
        </div>

        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
            {activePreset?.note || '兼容所有 OpenAI / Anthropic 标准接口'}
          </span>
          <div style={{ display: 'flex', gap: 8 }}>
            <button className="qp-btn" disabled={aiTesting} onClick={handleTestAI}>
              {aiTesting ? '调用推理中...' : '测试 AI 结构化决策'}
            </button>
            <button className="qp-btn qp-btn-primary" onClick={handleSaveAI}>保存 AI 大脑配置</button>
          </div>
        </div>

        {aiTestOut && (
          <pre
            className="mono"
            style={{
              marginTop: 12,
              padding: 12,
              borderRadius: 9,
              background: 'var(--bg-subtle)',
              fontSize: 11.5,
              overflowX: 'auto',
              maxHeight: 220,
            }}
          >
            {aiTestOut}
          </pre>
        )}
      </div>
    </div>
  );
};
