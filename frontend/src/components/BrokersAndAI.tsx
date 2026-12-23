import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode } from '../lib/plainText';
import type {
  AIConfig,
  AIProviderPreset,
  AccountSnapshot,
  BridgeFile,
  BrokerProfile,
  CNBrokerPreset,
  OneClickConnectResponse,
  Position,
  WatchlistItem,
} from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  initialBridges?: BridgeFile[];
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  uiMode?: 'beginner' | 'pro';
  onBrokersChanged: (b: BrokerProfile[]) => void;
  onAccountConnected?: (acct: AccountSnapshot, positions?: Position[], watchlist?: WatchlistItem[]) => void;
  onGoHome?: () => void;
  onAIConfigChanged: (c: AIConfig) => void;
  onNotify: (msg: string) => void;
}

type WizardMarket = 'cn' | 'mt' | 'crypto' | 'us';

interface HoldingDraftRow {
  symbol: string;
  quantity: string;
  avgCost: string;
}

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['安信证券', '国投安信'],
    featured: true,
    qmtSupported: true,
    thsNameHint: '同花顺列表选【国投证券】（老版本叫【安信证券】，同一个账号直接登）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信'],
    note: '无需下载任何电脑端，填一下资金和持仓 3 秒建好实仓；想电脑自动下单也可直接用免费同花顺电脑版登录国投证券。',
  },
];

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  cnBrokers,
  initialBridges,
  aiConfig,
  aiProviders,
  uiMode = 'beginner',
  onBrokersChanged,
  onAccountConnected,
  onGoHome,
  onAIConfigChanged,
  onNotify,
}) => {
  const [wizMarket, setWizMarket] = useState<WizardMarket>('cn');
  const [cnCatalog, setCnCatalog] = useState<CNBrokerPreset[]>(
    cnBrokers && cnBrokers.length > 0 ? cnBrokers : FALLBACK_CN_BROKERS
  );
  const [selectedCNBrand, setSelectedCNBrand] = useState<string>('guotou');
  const [customCNBroker, setCustomCNBroker] = useState<string>('');
  const [cnCash, setCnCash] = useState<number>(100000);
  const [cnRows, setCnRows] = useState<HoldingDraftRow[]>([
    { symbol: '', quantity: '', avgCost: '' },
  ]);
  const [cnWebhook, setCnWebhook] = useState<string>('');
  const [cnAccountId, setCnAccountId] = useState<string>('');

  const [mtPlatform, setMtPlatform] = useState<'mt5' | 'mt4'>('mt5');
  const [mtCash, setMtCash] = useState<number>(10000);

  const [cryptoExchange, setCryptoExchange] = useState<'binance' | 'okx'>('binance');
  const [restMode, setRestMode] = useState<'live' | 'testnet' | 'paper'>('live');
  const [restKey, setRestKey] = useState<string>('');
  const [restSecret, setRestSecret] = useState<string>('');
  const [restPassphrase, setRestPassphrase] = useState<string>('');
  const [restProxy, setRestProxy] = useState<string>('');
  const [publicIpInfo, setPublicIpInfo] = useState<string>('');
  const [fetchingIp, setFetchingIp] = useState<boolean>(false);

  const [wizBusy, setWizBusy] = useState<string>('');
  const [wizResult, setWizResult] = useState<OneClickConnectResponse | null>(null);
  const [bridges, setBridges] = useState<BridgeFile[]>(initialBridges || []);

  // Optional AI Brain state
  const [aiForm, setAiForm] = useState<AIConfig>(aiConfig);
  const [aiKeyInput, setAiKeyInput] = useState('');
  const [aiTesting, setAiTesting] = useState(false);

  useEffect(() => {
    setAiForm(aiConfig);
  }, [aiConfig]);

  useEffect(() => {
    if (cnBrokers && cnBrokers.length > 0) {
      setCnCatalog(cnBrokers);
    } else {
      api.getCNBrokerCatalog().then((r) => {
        if (r.brokers && r.brokers.length > 0) setCnCatalog(r.brokers);
      }).catch(() => {});
    }
  }, [cnBrokers]);

  useEffect(() => {
    if (initialBridges && initialBridges.length > 0) {
      setBridges(initialBridges);
    } else {
      api.getBridges().then((r) => setBridges(r.bridges || [])).catch(() => {});
    }
  }, [initialBridges]);

  const activeCNPreset = useMemo(() => {
    const q = customCNBroker.trim();
    if (q) {
      const hit = cnCatalog.find(
        (b) =>
          b.name.includes(q) ||
          b.shortName.includes(q) ||
          b.aliases.some((a) => a.toLowerCase().includes(q.toLowerCase()) || q.toLowerCase().includes(a.toLowerCase()))
      );
      if (hit) return hit;
      return {
        id: 'custom_cn',
        name: q,
        shortName: q,
        aliases: [],
        qmtSupported: true,
        thsNameHint: `如果电脑上没装【${q}】客户端，直接用上面的「免装软件 3 秒建实仓」，或装免费同花顺电脑版登录即可`,
        qmtKeywords: [q],
        tdxKeywords: [q],
        note: `已选中【${q}】：不用下载任何电脑客户端，3 秒就能建好你的真实持仓账本。`,
      };
    }
    return cnCatalog.find((b) => b.id === selectedCNBrand) || cnCatalog[0];
  }, [cnCatalog, selectedCNBrand, customCNBroker]);

  const featuredCNBrokers = useMemo(() => cnCatalog.filter((b) => b.featured).slice(0, 12), [cnCatalog]);

  const handleSmartKeyChange = (val: string) => {
    const lines = val
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (lines.length >= 2 && !restSecret) {
      setRestKey(lines[0]);
      setRestSecret(lines[1]);
      if (lines.length >= 3 && cryptoExchange === 'okx' && !restPassphrase) {
        setRestPassphrase(lines[2]);
      }
      onNotify('已自动帮你拆分交易钥匙和密码！');
      return;
    }
    setRestKey(val);
  };

  // Zero-client multi-stock real account sync (solves Guotou / small brokers / Mac / Phone App with ZERO installs!)
  const handleSyncCNPhoneAccount = async () => {
    setWizBusy('cn_sync');
    setWizResult(null);
    try {
      const holdings = cnRows
        .map((r) => ({
          symbol: r.symbol.trim(),
          quantity: Number(r.quantity),
          avgCost: Number(r.avgCost) || 0,
        }))
        .filter((h) => h.symbol !== '' && Number.isFinite(h.quantity) && h.quantity > 0);

      const res = await api.syncLiveHoldings({
        brokerId: 'ths',
        brokerBrand: activeCNPreset.name,
        updateCash: true,
        cash: cnCash,
        replaceAll: true,
        webhookUrl: cnWebhook.trim() || undefined,
        holdings,
      });

      onBrokersChanged(res.brokers);
      if (onAccountConnected) {
        onAccountConnected(res.account, res.positions, res.watchlist);
      }
      setWizResult({
        ok: true,
        connected: true,
        modeUsed: 'live_sync',
        brokerLabel: activeCNPreset.name,
        message: `✅ 已建好【${activeCNPreset.name}】实仓账本！已同步 ${res.positions.length} 只持仓，可用资金 ¥${res.account.cash.toLocaleString()}。现在回「我的持仓」就能实时看到每只股票的最新价和赚了多少钱！`,
        nextSteps: [
          '去首页「我的持仓」，一眼查看每只股票的最新价格、买入成本和实时盈亏',
          '随时可以点击「+ 录入/改我的真实持仓」增删股票，完全不需要在电脑上装券商软件',
        ],
        broker: res.brokers.find((b) => b.id === 'ths') || brokers[0],
        brokers: res.brokers,
        account: res.account,
      });
      onNotify(`✅ 【${activeCNPreset.shortName}】手机跟单实仓已建好，可去首页看实时盈亏！`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const runOneClick = async (
    busyTag: string,
    payload: Parameters<typeof api.oneClickConnectBroker>[0]
  ) => {
    setWizBusy(busyTag);
    setWizResult(null);
    try {
      const res = await api.oneClickConnectBroker(payload);
      setWizResult(res);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.account && onAccountConnected) onAccountConnected(res.account);
      onNotify(res.message);
      if (res.connected && (payload.brokerId === 'binance' || payload.brokerId === 'okx' || payload.brokerId === 'alpaca')) {
        setRestKey('');
        setRestSecret('');
        setRestPassphrase('');
      }
    } catch (e: unknown) {
      onNotify(`连接失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const handleFetchPublicIP = async () => {
    setFetchingIp(true);
    try {
      const res = await api.getPublicExitIP(restProxy);
      if (res.ok && res.ip) {
        setPublicIpInfo(res.ip + (res.proxyUsed ? `（已自动识别本机代理）` : ''));
        if (res.proxyUsed && !restProxy) setRestProxy(res.proxyUsed);
        navigator.clipboard?.writeText(res.ip).catch(() => {});
        onNotify(`已复制你的上网 IP：${res.ip}，直接粘贴进交易所白名单即可！`);
      } else {
        setPublicIpInfo(res.error || '暂时查不到公网 IP，请先打开上网代理后再试');
      }
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setFetchingIp(false);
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
      onNotify('AI 助手配置已安全保存');
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    try {
      const res = await api.testAI('sh600519');
      onNotify(res.ok ? '✅ AI 助手连接正常！' : `AI 提示：${res.error || '当前未开启 AI'}`);
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setAiTesting(false);
    }
  };

  const activePreset = aiProviders.find((p) => p.id === aiForm.provider);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Main Simplified 4-Market Real Account Onboarding */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '20px 22px' }}>
        <div className="qp-card-header" style={{ marginBottom: 14 }}>
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 18 }}>30 秒接入你的真实账户</h2>
            <div className="qp-card-sub" style={{ marginTop: 3 }}>
              不用敲命令行，不用填端口！先选你炒什么市场，按页面提示点一下就能用。
            </div>
          </div>
          <a
            href="https://zhifuxue.github.io/quantpulse/#accounts"
            target="_blank"
            rel="noreferrer"
            className="qp-btn qp-btn-sm"
            style={{ textDecoration: 'none', whiteSpace: 'nowrap' }}
          >
            看图文教程 ↗
          </a>
        </div>

        {/* 4 Simple Market Tabs */}
        <div className="qp-grid-4" style={{ marginBottom: 16 }}>
          {[
            { id: 'cn' as const, title: '🇨🇳 A 股（全国券商）', sub: '国投证券等100+家 · 不用装电脑端也能用' },
            { id: 'mt' as const, title: '🥇 黄金 / 外汇', sub: 'MT5 / MT4 一键装插件直连' },
            { id: 'crypto' as const, title: '₿ 炒币', sub: '币安 / 欧易 · 自动找代理' },
            { id: 'us' as const, title: '🇺🇸 美股', sub: 'Alpaca · 粘贴钥匙即通' },
          ].map((item) => {
            const active = wizMarket === item.id;
            return (
              <button
                key={item.id}
                type="button"
                id={`wiz-market-${item.id}`}
                onClick={() => {
                  setWizMarket(item.id);
                  setWizResult(null);
                  if (item.id === 'us') setRestMode('paper');
                  if (item.id === 'crypto') setRestMode('live');
                }}
                style={{
                  textAlign: 'left',
                  padding: '12px 14px',
                  borderRadius: 11,
                  border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                  background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                  cursor: 'pointer',
                  color: 'var(--text-primary)',
                }}
              >
                <div style={{ fontWeight: 700, fontSize: 14, marginBottom: 3 }}>{item.title}</div>
                <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>{item.sub}</div>
              </button>
            );
          })}
        </div>

        {/* --- MARKET 1: CHINA A-SHARES (ZERO-CLIENT PHONE SYNC FIRST!) --- */}
        {wizMarket === 'cn' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            {/* Step 1: Pick Broker */}
            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '12px 14px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                <strong style={{ fontSize: 13.5 }}>第 1 步：选一下你用的券商（全国 100+ 家全部支持）</strong>
                <input
                  className="qp-input"
                  style={{ width: 230, height: 32, fontSize: 12 }}
                  value={customCNBroker}
                  onChange={(e) => setCustomCNBroker(e.target.value)}
                  placeholder="搜不到？直接输入券商名（如 安信）"
                />
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {featuredCNBrokers.map((b) => {
                  const selected = !customCNBroker.trim() && selectedCNBrand === b.id;
                  return (
                    <button
                      key={b.id}
                      type="button"
                      className={`qp-btn qp-btn-sm ${selected ? 'qp-btn-primary' : ''}`}
                      onClick={() => {
                        setCustomCNBroker('');
                        setSelectedCNBrand(b.id);
                      }}
                    >
                      {b.id === 'guotou' ? '★ 国投证券(原安信)' : b.shortName}
                    </button>
                  );
                })}
              </div>
            </div>

            {/* PRIMARY RECOMMENDED PATH: Zero PC Client Needed (Solves "电脑上本来就不好下国投客户端") */}
            <div
              style={{
                background: 'var(--bg-canvas)',
                border: '1.5px solid var(--accent)',
                borderRadius: 12,
                padding: '16px 18px',
                display: 'flex',
                flexDirection: 'column',
                gap: 12,
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <strong style={{ fontSize: 15 }}>
                      🌟 推荐方式：不用下载任何券商电脑软件 · 3 秒同步【{activeCNPreset.shortName}】实仓
                    </strong>
                    <span className="qp-tag green">手机炒股 / 苹果Mac / Windows 通用</span>
                  </div>
                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 4, lineHeight: 1.55 }}>
                    电脑上不好找、不好装【{activeCNPreset.shortName}】客户端？<strong>完全不用装！</strong>
                    把你手机 App 里现在的可用资金和持有的股票填进来，首页立刻实时算每只股票赚了多少钱；策略到买卖点自动弹窗 + 手机微信/钉钉提醒，你在手机 App 点一下下单就行。
                  </div>
                </div>
              </div>

              <div style={{ display: 'grid', gridTemplateColumns: '0.9fr 1.1fr', gap: 10 }}>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                    手机 App 里的可用资金（元）
                  </label>
                  <input
                    className="qp-input num"
                    type="number"
                    style={{ height: 36 }}
                    value={cnCash}
                    onChange={(e) => setCnCash(Number(e.target.value))}
                    placeholder="例如 100000"
                  />
                </div>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                    手机买卖提醒地址（选填 · 支持企业微信/钉钉/飞书机器人）
                  </label>
                  <input
                    className="qp-input"
                    style={{ height: 36 }}
                    value={cnWebhook}
                    onChange={(e) => setCnWebhook(e.target.value)}
                    placeholder="没有就留空，软件内也会直接弹窗提醒"
                  />
                </div>
              </div>

              {/* Multi-stock real holding rows */}
              <div>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                  <span style={{ fontSize: 12.5, fontWeight: 650 }}>
                    我现在手里已经买好的股票（可填多只，目前空仓可留空）
                  </span>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    onClick={() => setCnRows((prev) => [...prev, { symbol: '', quantity: '', avgCost: '' }])}
                  >
                    + 再加一只股票
                  </button>
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                  {cnRows.map((row, idx) => (
                    <div
                      key={idx}
                      style={{ display: 'grid', gridTemplateColumns: '1.35fr 0.85fr 0.85fr auto', gap: 8, alignItems: 'center' }}
                    >
                      <input
                        className="qp-input mono"
                        style={{ height: 34, fontSize: 12.5 }}
                        value={row.symbol}
                        onChange={(e) =>
                          setCnRows((prev) => prev.map((r, i) => (i === idx ? { ...r, symbol: e.target.value } : r)))
                        }
                        placeholder="股票代码（如 600519 或 510300）"
                      />
                      <input
                        className="qp-input num"
                        type="number"
                        style={{ height: 34, fontSize: 12.5 }}
                        value={row.quantity}
                        onChange={(e) =>
                          setCnRows((prev) => prev.map((r, i) => (i === idx ? { ...r, quantity: e.target.value } : r)))
                        }
                        placeholder="持有股数（如 1000）"
                      />
                      <input
                        className="qp-input num"
                        type="number"
                        step="0.001"
                        style={{ height: 34, fontSize: 12.5 }}
                        value={row.avgCost}
                        onChange={(e) =>
                          setCnRows((prev) => prev.map((r, i) => (i === idx ? { ...r, avgCost: e.target.value } : r)))
                        }
                        placeholder="买入成本价（元）"
                      />
                      {cnRows.length > 1 ? (
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          onClick={() => setCnRows((prev) => prev.filter((_, i) => i !== idx))}
                        >
                          删
                        </button>
                      ) : (
                        <span style={{ width: 32 }} />
                      )}
                    </div>
                  ))}
                </div>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <button
                  type="button"
                  id="btn-cn-live-sync"
                  className="qp-btn qp-btn-primary"
                  style={{ height: 40, padding: '0 22px', fontWeight: 700 }}
                  disabled={wizBusy !== ''}
                  onClick={handleSyncCNPhoneAccount}
                >
                  {wizBusy === 'cn_sync'
                    ? '正在拉取实时股价并建立实仓...'
                    : `⚡ 3秒建好【${activeCNPreset.shortName}】实仓账本（免装电脑端）`}
                </button>
                <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                  彻底独立于免费模拟盘，严格按 A 股 T+1 和真实税费计算
                </span>
              </div>
            </div>

            {/* OPTIONAL PATH 2: Windows PC Auto-Trading (with direct 同花顺 download link so user doesn't have to hunt for Guotou PC app!) */}
            <details
              style={{
                background: 'var(--bg-canvas)',
                border: '1px solid var(--border-hairline)',
                borderRadius: 11,
                padding: '12px 16px',
              }}
            >
              <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 13.5, color: 'var(--text-primary)' }}>
                电脑进阶方式：我想让 Windows 电脑全自动下单（找不到国投电脑端？点这里看最简单办法）
              </summary>
              <div style={{ marginTop: 12, display: 'flex', flexDirection: 'column', gap: 10, fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                <div>
                  <strong>为什么找不到国投证券电脑端？</strong> 国内券商电脑软件藏得都很深。其实你根本不用去国投官网翻安装包——直接装一个免费的<strong>「同花顺电脑版」</strong>最省事：打开同花顺 → 点顶部「委托」→ 券商列表选<strong>【国投证券】</strong>（老版本叫<strong>【安信证券】</strong>），用你手机上的资金账号和密码就能直接登进去！
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                  <a
                    href="https://download.10jqka.com.cn/"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    去官网下载免费「同花顺电脑版」↗
                  </a>
                  <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                    （支持国投证券、华泰、中信、招商等全国 90%+ 券商）
                  </span>
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                  <input
                    className="qp-input mono"
                    style={{ width: 260, height: 34, fontSize: 12 }}
                    value={cnAccountId}
                    onChange={(e) => setCnAccountId(e.target.value)}
                    placeholder="选填：如已开通 QMT 可填资金账号"
                  />
                  <button
                    type="button"
                    id="btn-cn-auto-connect"
                    className="qp-btn qp-btn-primary"
                    style={{ height: 34 }}
                    disabled={wizBusy !== ''}
                    onClick={() =>
                      runOneClick('cn_pc', {
                        brokerId: 'ths',
                        brokerBrand: activeCNPreset.name,
                        connectStyle: 'auto_pc',
                        accountId: cnAccountId,
                      })
                    }
                  >
                    {wizBusy === 'cn_pc' ? '正在扫描电脑端...' : `自动扫描并连接本机【${activeCNPreset.shortName}】客户端`}
                  </button>
                </div>
              </div>
            </details>
          </div>
        )}

        {/* --- MARKET 2: MT5 / MT4 --- */}
        {wizMarket === 'mt' && (
          <div className="qp-grid-2">
            <div style={{ background: 'var(--bg-canvas)', border: '1.5px solid var(--accent)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong style={{ fontSize: 14 }}>电脑版 MT5 / MT4 一键直连</strong>
                <div className="qp-seg">
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt5' ? 'active' : ''}`} onClick={() => setMtPlatform('mt5')}>MT5 (推荐)</button>
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt4' ? 'active' : ''}`} onClick={() => setMtPlatform('mt4')}>MT4</button>
                </div>
              </div>
              <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                点一下下方按钮，软件会自动把连接插件装进你电脑里的 {mtPlatform.toUpperCase()} 目录（完全不用装 Python），并自动适配不同平台的黄金代码后缀。
              </div>
              <button
                type="button"
                id="btn-mt-oneclick"
                className="qp-btn qp-btn-primary"
                disabled={wizBusy !== ''}
                onClick={() => runOneClick('mt_native', { brokerId: mtPlatform, connectStyle: 'native_mt' })}
              >
                {wizBusy === 'mt_native' ? '正在安装插件并连接...' : `⚡ 一键自动安装 ${mtPlatform.toUpperCase()} 插件并连接`}
              </button>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <strong style={{ fontSize: 14 }}>只用手机炒黄金？3 秒免插件同步</strong>
              <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                电脑上没装 MT4/MT5 也没关系：填一下你的美元余额，3 秒建好独立实仓账本，策略到点推送买卖提示。
              </div>
              <input
                className="qp-input num"
                type="number"
                style={{ height: 34 }}
                value={mtCash}
                onChange={(e) => setMtCash(Number(e.target.value))}
                placeholder="真实账户余额（美元）"
              />
              <button
                type="button"
                className="qp-btn"
                disabled={wizBusy !== ''}
                onClick={() => runOneClick('mt_sync', { brokerId: mtPlatform, connectStyle: 'live_sync', initialCash: mtCash })}
              >
                {wizBusy === 'mt_sync' ? '正在建立...' : `3秒建好 ${mtPlatform.toUpperCase()} 手机跟单实仓`}
              </button>
            </div>
          </div>
        )}

        {/* --- MARKET 3 & 4: CRYPTO & US STOCKS --- */}
        {(wizMarket === 'crypto' || wizMarket === 'us') && (
          <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <strong style={{ fontSize: 14 }}>
                  {wizMarket === 'crypto' ? '粘贴交易所交易钥匙，软件自动找代理并连接' : '粘贴美股交易钥匙，自动识别模拟或真钱'}
                </strong>
                {wizMarket === 'crypto' && (
                  <div className="qp-seg">
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'binance' ? 'active' : ''}`} onClick={() => setCryptoExchange('binance')}>币安</button>
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'okx' ? 'active' : ''}`} onClick={() => setCryptoExchange('okx')}>欧易</button>
                  </div>
                )}
              </div>
              {wizMarket === 'crypto' && (
                <button type="button" className="qp-btn qp-btn-sm" disabled={fetchingIp} onClick={handleFetchPublicIP}>
                  {fetchingIp ? '查询中...' : '📋 一键复制我的上网 IP（绑白名单用）'}
                </button>
              )}
            </div>

            {publicIpInfo && wizMarket === 'crypto' && (
              <div style={{ fontSize: 12.5, color: 'var(--emerald)', fontWeight: 600 }}>
                已复制你的上网 IP：{publicIpInfo}
              </div>
            )}

            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
              {wizMarket === 'crypto'
                ? '🛡️ 安全提醒：在交易所创建钥匙时，只勾选「读取」和「交易」，千万不要勾选「提币」！所有钥匙只加密存在你自己的电脑里。'
                : '💡 注册 alpaca.markets 免费送 10 万美元美股模拟账户，把生成的两行钥匙粘进来就能连。'}
            </div>

            <div className="qp-grid-3">
              <input
                className="qp-input mono"
                style={{ height: 36, fontSize: 12.5 }}
                value={restKey}
                onChange={(e) => handleSmartKeyChange(e.target.value)}
                placeholder="粘贴第一把钥匙 (Key)"
              />
              <input
                className="qp-input mono"
                type="password"
                style={{ height: 36, fontSize: 12.5 }}
                value={restSecret}
                onChange={(e) => setRestSecret(e.target.value)}
                placeholder="粘贴第二把密钥 (Secret)"
              />
              {wizMarket === 'crypto' && cryptoExchange === 'okx' ? (
                <input
                  className="qp-input mono"
                  type="password"
                  style={{ height: 36, fontSize: 12.5 }}
                  value={restPassphrase}
                  onChange={(e) => setRestPassphrase(e.target.value)}
                  placeholder="填写你在欧易自设的口令"
                />
              ) : (
                <input
                  className="qp-input mono"
                  style={{ height: 36, fontSize: 12.5 }}
                  value={restProxy}
                  onChange={(e) => setRestProxy(e.target.value)}
                  placeholder="上网代理（留空即可，软件自动找）"
                />
              )}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <span style={{ fontSize: 12.5, color: 'var(--text-muted)' }}>账户类型：</span>
                <select
                  className="qp-select"
                  style={{ width: 205, height: 34, fontSize: 12.5 }}
                  value={restMode}
                  onChange={(e) => setRestMode(e.target.value as 'live' | 'testnet' | 'paper')}
                >
                  <option value="live">真钱实盘（自动核验）</option>
                  {wizMarket === 'crypto' ? (
                    <option value="testnet">免费测试盘</option>
                  ) : (
                    <option value="paper">免费 10 万美元模拟盘</option>
                  )}
                </select>
              </div>

              <button
                type="button"
                id="btn-rest-oneclick"
                className="qp-btn qp-btn-primary"
                disabled={wizBusy !== '' || !restKey.trim()}
                onClick={() =>
                  runOneClick('rest_api', {
                    brokerId: wizMarket === 'us' ? 'alpaca' : cryptoExchange,
                    connectStyle: 'api_auto',
                    mode: restMode,
                    apiKey: restKey,
                    apiSecret: restSecret,
                    passphrase: restPassphrase || undefined,
                    proxyUrl: restProxy || undefined,
                  })
                }
              >
                {wizBusy === 'rest_api' ? '正在自动找代理并连接...' : '⚡ 一键连接'}
              </button>
            </div>
          </div>
        )}

        {/* Clear Result Banner */}
        {wizResult && (
          <div
            style={{
              marginTop: 14,
              padding: '14px 16px',
              borderRadius: 10,
              border: `1px solid ${wizResult.connected ? 'var(--emerald)' : 'var(--border-hairline)'}`,
              background: wizResult.connected ? 'rgba(5,150,105,0.08)' : 'var(--bg-canvas)',
              fontSize: 13,
              lineHeight: 1.6,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ fontWeight: 700, color: wizResult.connected ? 'var(--emerald)' : 'var(--text-primary)' }}>
                {wizResult.message}
              </div>
              {wizResult.connected && onGoHome && (
                <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                  去「我的持仓」查看盈亏 →
                </button>
              )}
            </div>
            {wizResult.nextSteps && wizResult.nextSteps.length > 0 && (
              <ul style={{ margin: '8px 0 0 18px', padding: 0, fontSize: 12, color: 'var(--text-secondary)' }}>
                {wizResult.nextSteps.map((st, idx) => (
                  <li key={idx}>{st}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* Collapsible Optional AI Decision Assistant (Tucked away cleanly for simplicity) */}
      <details className="qp-card" style={{ padding: '14px 18px' }} open={uiMode === 'pro'}>
        <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 14, color: 'var(--text-primary)' }}>
          🤖 可选功能：接入 AI 大模型辅助判断（默认关闭，不填也能完整自动赚钱）
        </summary>
        <div style={{ marginTop: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div className="qp-grid-3">
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>AI 参与方式</label>
              <select
                className="qp-select"
                value={aiForm.mode}
                onChange={(e) => setAiForm({ ...aiForm, mode: e.target.value as AIConfig['mode'] })}
              >
                <option value="off">关闭（纯量化策略，默认推荐）</option>
                <option value="confirm">让 AI 二次把关（可拦下风险单）</option>
                <option value="advisory">只看 AI 建议，不影响自动下单</option>
              </select>
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>选择 AI 平台</label>
              <select
                className="qp-select"
                value={aiForm.provider}
                onChange={(e) => {
                  const p = aiProviders.find((x) => x.id === e.target.value);
                  setAiForm({
                    ...aiForm,
                    provider: e.target.value,
                    baseUrl: p?.baseUrl || aiForm.baseUrl,
                    model: p?.defaultModel || aiForm.model,
                  });
                }}
              >
                {aiProviders.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} {p.directChina ? '（国内直连）' : ''}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                AI 钥匙 {aiForm.hasApiKey ? `（已保存 ${aiForm.apiKeyMasked}）` : ''}
              </label>
              <input
                className="qp-input mono"
                type="password"
                value={aiKeyInput}
                onChange={(e) => setAiKeyInput(e.target.value)}
                placeholder={activePreset?.id === 'ollama' ? '本地 Ollama 无需填写' : '粘贴对应平台的钥匙'}
              />
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" className="qp-btn qp-btn-primary qp-btn-sm" onClick={handleSaveAI}>
              保存 AI 设置
            </button>
            <button type="button" className="qp-btn qp-btn-sm" disabled={aiTesting} onClick={handleTestAI}>
              {aiTesting ? '测试中...' : '测试 AI 是否连通'}
            </button>
          </div>
        </div>
      </details>

      {/* Pro Mode Only: Connected Status & Offline Bridge Downloads */}
      {uiMode === 'pro' && (
        <details className="qp-card" style={{ padding: '14px 18px' }}>
          <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 13.5, color: 'var(--text-secondary)' }}>
            🔧 专业工具：查看全部通道状态与导出离线桥接文件 ({bridges.length})
          </summary>
          <div style={{ marginTop: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="qp-grid-4">
              {brokers.map((b) => (
                <div key={b.id} style={{ padding: 10, borderRadius: 9, border: '1px solid var(--border-hairline)', background: 'var(--bg-canvas)', fontSize: 12 }}>
                  <div style={{ fontWeight: 650, marginBottom: 4 }}>{b.meta?.brokerLabel || b.name}</div>
                  <div style={{ color: 'var(--text-muted)' }}>
                    模式：{formatBrokerMode(b.mode)} · {b.connected ? '已接通' : '未连接'}
                  </div>
                </div>
              ))}
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {bridges.map((br) => (
                <a
                  key={br.id}
                  href={`/api/bridges?id=${encodeURIComponent(br.id)}&download=1`}
                  download={br.filename}
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  下载 {br.filename}
                </a>
              ))}
            </div>
          </div>
        </details>
      )}
    </div>
  );
};
