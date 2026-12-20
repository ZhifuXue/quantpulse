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
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div>
                <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>运行模式</label>
                <select className="qp-select" value={mode} onChange={(e) => setMode(e.target.value)}>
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
