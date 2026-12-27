import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode, formatBrokerShortName, formatDataSource, formatInterval, formatMoney } from '../lib/plainText';
import type {
  AccountSnapshot,
  BotInstance,
  BrokerProfile,
  MultiBatchReport,
  Order,
  Position,
  Quote,
  RiskConfig,
  SmartOrder,
  WatchlistItem,
} from '../types/quant';
import { SmartOrdersStudio } from './SmartOrdersStudio';

interface Props {
  watchlist: WatchlistItem[];
  quotes?: Quote[];
  brokers?: BrokerProfile[];
  account?: AccountSnapshot;
  activeBrokerId?: string;
  smartOrders?: SmartOrder[];
  webhookToken?: string;
  killSwitchActive: boolean;
  onLaunched: (
    bots: BotInstance[],
    risk: RiskConfig,
    account: AccountSnapshot,
    message: string,
    positions?: Position[],
    orders?: Order[]
  ) => void;
  onSmartOrdersChanged?: (list: SmartOrder[]) => void;
  onWebhookTokenChanged?: (tok: string) => void;
  onNotify: (msg: string) => void;
  onOpenSymbol: (sym: string) => void;
  onOpenConnectWizard?: () => void;
}

interface MarketBundle {
  id: string;
  label: string;
  sub: string;
  symbols: string[];
  tag: string;
  preferredBrokers: string[];
}

const MARKET_BUNDLES: MarketBundle[] = [
  {
    id: 'cn_flagship',
    label: 'A股核心龙头',
    sub: '贵州茅台 · 宁德时代 · 比亚迪',
    symbols: ['sh600519', 'sz300750', 'sz002594'],
    tag: '推荐',
    preferredBrokers: ['ths', 'tencent'],
  },
  {
    id: 'cn_low_cost',
    label: 'A股低门槛蓝筹',
    sub: '沪深300ETF · 中国平安 · 招商银行',
    symbols: ['sh510300', 'sh601318', 'sh600036'],
    tag: '几百元可买',
    preferredBrokers: ['ths', 'tencent'],
  },
  {
    id: 'us_tech',
    label: '美股科技巨头',
    sub: '英伟达 · 苹果 · 特斯拉',
    symbols: ['usNVDA', 'usAAPL', 'usTSLA'],
    tag: '美股热门',
    preferredBrokers: ['alpaca'],
  },
  {
    id: 'hk_core',
    label: '港股互联网龙头',
    sub: '腾讯控股 · 美团 · 阿里巴巴',
    symbols: ['hk00700', 'hk03690', 'hk09988'],
    tag: '港股核心',
    preferredBrokers: ['tencent', 'ths'],
  },
  {
    id: 'fx_gold',
    label: '黄金与外汇',
    sub: '现货黄金 · 欧元/美元',
    symbols: ['XAUUSD', 'EURUSD'],
    tag: '双向可做',
    preferredBrokers: ['mt5', 'mt4'],
  },
  {
    id: 'crypto_bi',
    label: '数字货币',
    sub: '比特币 · 以太坊 · SOL',
    symbols: ['BTCUSDT', 'ETHUSDT', 'SOLUSDT'],
    tag: '24小时运行',
    preferredBrokers: ['binance', 'okx', 'bybit'],
  },
];

const FIREPOWER_TIERS: {
  id: 'aggressive' | 'balanced' | 'conservative';
  title: string;
  pct: number;
  tag: string;
  desc: string;
}[] = [
  {
    id: 'aggressive',
    title: '积极猛攻（重仓）',
    pct: 85,
    tag: '推荐 · 高仓位',
    desc: '动用 85% 资金敢下重手吃波段，配移动止损保护',
  },
  {
    id: 'balanced',
    title: '均衡增长',
    pct: 65,
    tag: '攻守兼备',
    desc: '动用 65% 资金稳步做波段，波动更温和',
  },
  {
    id: 'conservative',
    title: '稳健防守',
    pct: 45,
    tag: '严控回撤',
    desc: '动用 45% 资金轻仓慢跑，回撤保护更严格',
  },
];

const isRealDirectBroker = (b: BrokerProfile) =>
  b.id !== 'paper' &&
  b.connected &&
  (b.mode === 'bridge' ||
    b.mode === 'native_win32' ||
    b.mode === 'live' ||
    b.mode === 'testnet' ||
    b.mode === 'futures' ||
    b.mode === 'futures_testnet');

const isConnectedRealBroker = (b: BrokerProfile) =>
  b.id !== 'paper' && b.connected && (isRealDirectBroker(b) || b.mode === 'live_sync');

export const SmartAutopilotWizard: React.FC<Props> = ({
  watchlist,
  quotes = [],
  brokers = [],
  account,
  activeBrokerId,
  smartOrders = [],
  webhookToken = '',
  killSwitchActive,
  onLaunched,
  onSmartOrdersChanged,
  onWebhookTokenChanged,
  onNotify,
  onOpenSymbol,
  onOpenConnectWizard,
}) => {
  const [subTab, setSubTab] = useState<'autopilot' | 'smart_orders' | 'webhook'>('autopilot');
  const [bundleId, setBundleId] = useState<string>('cn_flagship');
  const [singleMode, setSingleMode] = useState(false);
  const [singleSym, setSingleSym] = useState<string>('sh600519');
  const [riskProfile, setRiskProfile] = useState<'conservative' | 'balanced' | 'aggressive'>('aggressive');
  const [customCapital, setCustomCapital] = useState<number>(0);
  const [brokerId, setBrokerId] = useState<string>(() => {
    if (activeBrokerId && activeBrokerId !== 'paper') {
      const cur = brokers.find((b) => b.id === activeBrokerId && isConnectedRealBroker(b));
      if (cur) return cur.id;
    }
    const connectedReal =
      brokers.find((b) => (b.id === 'ths' || b.id === 'tencent') && isRealDirectBroker(b)) ||
      brokers.find(isRealDirectBroker) ||
      brokers.find(isConnectedRealBroker);
    return connectedReal ? connectedReal.id : 'paper';
  });
  const [manualBrokerChosen, setManualBrokerChosen] = useState(false);
  const [busyMode, setBusyMode] = useState<'' | 'preview' | 'launch'>('');
  const [reports, setReports] = useState<MultiBatchReport[]>([]);
  const [launchNotes, setLaunchNotes] = useState<string[]>([]);
  const [statusText, setStatusText] = useState<string>('');

  useEffect(() => {
    if (manualBrokerChosen) return;
    if (activeBrokerId && activeBrokerId !== 'paper') {
      const cur = brokers.find((b) => b.id === activeBrokerId && isConnectedRealBroker(b));
      if (cur) {
        setBrokerId(cur.id);
        return;
      }
    }
    const bundle = MARKET_BUNDLES.find((b) => b.id === bundleId);
    const prefs = bundle?.preferredBrokers || ['ths', 'tencent'];
    const match =
      prefs.map((pid) => brokers.find((b) => b.id === pid && isRealDirectBroker(b))).find(Boolean) ||
      prefs.map((pid) => brokers.find((b) => b.id === pid && isConnectedRealBroker(b))).find(Boolean);
    if (match) {
      setBrokerId(match.id);
    } else {
      const anyReal = brokers.find(isRealDirectBroker) || brokers.find(isConnectedRealBroker);
      if (anyReal && brokerId === 'paper') {
        setBrokerId(anyReal.id);
      }
    }
  }, [bundleId, brokers, activeBrokerId, manualBrokerChosen]);

  const selectedTier = FIREPOWER_TIERS.find((t) => t.id === riskProfile) || FIREPOWER_TIERS[0];
  const baseEquity = account && account.equity > 0 ? account.equity : 1000000;
  const effectiveCapital = customCapital > 0 ? customCapital : Math.round(baseEquity * (selectedTier.pct / 100));
  const selectedBrokerObj = brokers.find((b) => b.id === brokerId);
  const selectedIsRealDirect = Boolean(selectedBrokerObj && isRealDirectBroker(selectedBrokerObj));
  const selectedIsConnectedReal = Boolean(selectedBrokerObj && isConnectedRealBroker(selectedBrokerObj));
  const accountLabel = brokerId === 'paper' ? '免费模拟盘' : formatBrokerShortName(brokerId, brokers);

  const activeSymbols = singleMode
    ? [singleSym]
    : MARKET_BUNDLES.find((b) => b.id === bundleId)?.symbols || ['sh600519', 'sz300750', 'sz002594'];

  const handlePreview = async () => {
    setBusyMode('preview');
    setLaunchNotes([]);
    setStatusText('正在用真实历史行情测算收益率和最大回撤，请稍候...');
    try {
      const res = await api.runSymbolMatrix(activeSymbols, riskProfile, 2400);
      setReports(res.reports || []);
      setStatusText(`测算完成！下方展示这 ${res.count} 个品种的真实历史模拟成绩`);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`提示：${msg}`);
      onNotify(`历史测算失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  const handleLaunch = async () => {
    setBusyMode('launch');
    setLaunchNotes([]);
    setStatusText('正在自动匹配最佳策略并启动全自动操盘，马上跳回首页看实时运行...');
    try {
      const res = await api.launchOneClickAutopilot({
        symbols: activeSymbols,
        riskProfile,
        totalCapital: customCapital > 0 ? customCapital : 0,
        capitalPct: selectedTier.pct,
        brokerId,
      });
      setReports(res.reports || []);
      setLaunchNotes(res.notes || []);
      const plainSummary = selectedIsRealDirect
        ? `🚀 已开启 ${res.createdBots.length} 个实盘全自动策略（直连 ${formatBrokerShortName(brokerId, brokers)}），正在首页实时盯盘买卖！`
        : selectedIsConnectedReal
          ? `🚀 已开启 ${res.createdBots.length} 个实盘账本量化策略（${formatBrokerShortName(brokerId, brokers)}），正在首页实时跟踪操盘！`
          : `🚀 已开启 ${res.createdBots.length} 个全自动策略！可在首页实时看运行、持仓和随时手动结束。`;
      setStatusText(plainSummary);
      onLaunched(res.bots, res.risk, res.account, plainSummary, res.positions, res.orders);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`提示：${msg}`);
      onNotify(`启动失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Clean Sub-Mode Strip: Autopilot | Smart Orders/Grid/TWAP | External Webhook */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
        <div className="qp-seg" id="seg-autopilot-subtabs">
          <button
            type="button"
            id="subtab-autopilot-bots"
            className={`qp-seg-btn ${subTab === 'autopilot' ? 'active' : ''}`}
            onClick={() => setSubTab('autopilot')}
          >
            🤖 一键全自动炒股
          </button>
          <button
            type="button"
            id="subtab-smart-orders"
            className={`qp-seg-btn ${subTab === 'smart_orders' ? 'active' : ''}`}
            onClick={() => setSubTab('smart_orders')}
          >
            ⚡ 条件单 · 网格 · TWAP {smartOrders.filter((s) => s.status === 'active').length > 0 ? `(${smartOrders.filter((s) => s.status === 'active').length})` : ''}
          </button>
          <button
            type="button"
            id="subtab-webhook-signals"
            className={`qp-seg-btn ${subTab === 'webhook' ? 'active' : ''}`}
            onClick={() => setSubTab('webhook')}
          >
            🔗 TradingView / 外部信号
          </button>
        </div>
      </div>

      {subTab !== 'autopilot' ? (
        <SmartOrdersStudio
          mode={subTab}
          watchlist={watchlist}
          quotes={quotes}
          brokers={brokers}
          defaultBrokerId={brokerId}
          smartOrders={smartOrders}
          webhookToken={webhookToken}
          onSmartOrdersChanged={(list) => onSmartOrdersChanged?.(list)}
          onWebhookTokenChanged={(tok) => onWebhookTokenChanged?.(tok)}
          onNotify={onNotify}
        />
      ) : (
      <>
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '22px 24px', display: 'flex', flexDirection: 'column', gap: 18 }}>
        {/* Step 1: Pick Stocks */}
        <div>
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 4 }}>1. 选想让软件自动炒的股票</div>
          <div style={{ fontSize: 12.5, color: 'var(--text-muted)', marginBottom: 12 }}>
            选好组合后，软件会自动盯盘买卖；你随时可以在「首页」手动结束量化或平掉任意一笔单子
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10 }}>
            {MARKET_BUNDLES.map((b) => {
              const active = !singleMode && bundleId === b.id;
              return (
                <button
                  key={b.id}
                  type="button"
                  onClick={() => {
                    setSingleMode(false);
                    setBundleId(b.id);
                  }}
                  style={{
                    textAlign: 'left',
                    padding: '12px 14px',
                    borderRadius: 12,
                    border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                    background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                    cursor: 'pointer',
                    color: 'var(--text-primary)',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                    <span style={{ fontWeight: 700, fontSize: 13.5 }}>{b.label}</span>
                    <span className={`qp-tag ${active ? 'blue' : ''}`} style={{ fontSize: 10.5 }}>
                      {b.tag}
                    </span>
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{b.sub}</div>
                </button>
              );
            })}
          </div>
        </div>

        {/* Step 2: Pick Firepower / Position Sizing */}
        <div>
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 10 }}>2. 选投入仓位与风格</div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10 }}>
            {FIREPOWER_TIERS.map((tier) => {
              const active = riskProfile === tier.id;
              return (
                <button
                  key={tier.id}
                  type="button"
                  id={`btn-risk-${tier.id}`}
                  onClick={() => {
                    setRiskProfile(tier.id);
                    setCustomCapital(0);
                  }}
                  style={{
                    textAlign: 'left',
                    padding: '12px 14px',
                    borderRadius: 12,
                    border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                    background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                    cursor: 'pointer',
                    color: 'var(--text-primary)',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                    <span style={{ fontWeight: 700, fontSize: 13.5 }}>{tier.title}</span>
                    <span className={`qp-tag ${active ? 'blue' : ''}`} style={{ fontSize: 10.5 }}>
                      {tier.tag}
                    </span>
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.5 }}>{tier.desc}</div>
                </button>
              );
            })}
          </div>
        </div>

        {/* Clean Launch Strip */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            flexWrap: 'wrap',
            padding: '14px 16px',
            borderRadius: 12,
            background: selectedIsRealDirect ? 'var(--emerald-soft)' : 'var(--bg-canvas)',
            border: `1px solid ${selectedIsRealDirect ? 'var(--emerald-border)' : 'var(--border-hairline)'}`,
          }}
        >
          <div style={{ fontSize: 13, color: 'var(--text-secondary)', display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <span className={`qp-tag ${selectedIsConnectedReal ? 'green' : 'blue'}`}>
              {selectedIsRealDirect && selectedBrokerObj
                ? `实盘直连 · ${accountLabel}（${formatBrokerMode(selectedBrokerObj.mode)}）`
                : selectedIsConnectedReal
                  ? `实盘账本 · ${accountLabel}`
                  : `当前账户：${accountLabel}`}
            </span>
            <span>
              拟投入资金：<strong className="num">{formatMoney(effectiveCapital, account?.currency || 'CNY')}</strong>
              {customCapital <= 0 && <span style={{ color: 'var(--text-muted)' }}>（账户 {selectedTier.pct}%）</span>}
            </span>
            {singleMode && <span className="qp-tag">单只：{singleSym}</span>}
          </div>

          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            {!selectedIsRealDirect && onOpenConnectWizard && (
              <button type="button" className="qp-btn" style={{ height: 42 }} onClick={onOpenConnectWizard}>
                {selectedIsConnectedReal ? '⚡ 升级为实盘自动下单' : '⚡ 连我的实盘券商'}
              </button>
            )}
            <button
              type="button"
              id="btn-one-click-autopilot"
              className="qp-btn qp-btn-primary"
              style={{ height: 42, padding: '0 28px', fontSize: 14.5, fontWeight: 700 }}
              disabled={busyMode !== '' || killSwitchActive}
              onClick={handleLaunch}
            >
              {busyMode === 'launch'
                ? '正在启动全自动炒股...'
                : selectedIsRealDirect
                  ? '🚀 启动实盘全自动炒股'
                  : selectedIsConnectedReal
                    ? '🚀 启动实盘账本量化策略'
                    : '🚀 开始全自动炒股（模拟试跑）'}
            </button>
          </div>
        </div>

        {statusText && (
          <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
            <div>{statusText}</div>
            {launchNotes.map((nt, i) => (
              <div key={i} style={{ fontSize: 12, color: 'var(--amber)', marginTop: 3 }}>
                提示：{nt}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Folded Optional Settings */}
      <details className="qp-drawer" id="drawer-autopilot-settings">
        <summary>
          <span>🎛️ 更多选项：指定单只股票、手输预算、切换账户或先看历史回测</span>
          <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
        </summary>
        <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div style={{ display: 'flex', alignItems: 'flex-end', gap: 16, flexWrap: 'wrap' }}>
            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>自定义总预算（留空按仓位比例自动算）</div>
              <input
                type="number"
                className="qp-input num"
                style={{ width: 180, height: 34 }}
                value={customCapital || ''}
                min={5000}
                step={10000}
                placeholder={`自动 ${effectiveCapital.toLocaleString()}`}
                onChange={(e) => setCustomCapital(Number(e.target.value) || 0)}
              />
            </div>

            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>下单账户</div>
              <select
                className="qp-select"
                style={{ width: 220, height: 34 }}
                value={brokerId}
                onChange={(e) => {
                  setBrokerId(e.target.value);
                  setManualBrokerChosen(true);
                }}
              >
                <option value="paper">免费模拟盘（练手）</option>
                <option value="ths">{formatBrokerShortName('ths', brokers)}</option>
                <option value="tencent">{formatBrokerShortName('tencent', brokers)}</option>
                <option value="mt5">{formatBrokerShortName('mt5', brokers)}</option>
                <option value="mt4">{formatBrokerShortName('mt4', brokers)}</option>
                <option value="binance">{formatBrokerShortName('binance', brokers)}</option>
                <option value="okx">{formatBrokerShortName('okx', brokers)}</option>
                <option value="bybit">{formatBrokerShortName('bybit', brokers)}</option>
                <option value="alpaca">{formatBrokerShortName('alpaca', brokers)}</option>
              </select>
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', paddingTop: 6, borderTop: '1px dashed var(--border-hairline)' }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer' }}>
              <input type="checkbox" checked={singleMode} onChange={(e) => setSingleMode(e.target.checked)} />
              只自动炒单只股票
            </label>
            {singleMode && (
              <select className="qp-select" style={{ width: 240, height: 32 }} value={singleSym} onChange={(e) => setSingleSym(e.target.value)}>
                {watchlist.map((w) => (
                  <option key={w.symbol} value={w.symbol}>
                    {w.name} ({w.symbol})
                  </option>
                ))}
              </select>
            )}
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              style={{ marginLeft: 'auto' }}
              disabled={busyMode !== ''}
              onClick={handlePreview}
            >
              {busyMode === 'preview' ? '正在测算...' : '📊 先看看历史回测成绩'}
            </button>
          </div>
        </div>
      </details>

      {reports.length > 0 && (
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h3 className="qp-card-title">真实历史行情测算成绩</h3>
              <div className="qp-card-sub">历史回测仅供参考，实盘交易请结合风险承受能力</div>
            </div>
          </div>
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>股票 / 品种</th>
                  <th>周期</th>
                  <th className="qp-right">历史模拟收益</th>
                  <th className="qp-right">最大回撤</th>
                  <th>数据来源</th>
                </tr>
              </thead>
              <tbody>
                {reports.map((r) => (
                  <tr key={r.symbol}>
                    <td>
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm"
                        style={{ padding: '0 8px', height: 26 }}
                        onClick={() => onOpenSymbol(r.symbol)}
                      >
                        <strong>{r.displayName || r.symbol}</strong>
                        <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>{r.symbol}</span>
                      </button>
                    </td>
                    <td>{formatInterval(r.interval)}</td>
                    <td className={`qp-right mono ${r.full.totalReturnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700 }}>
                      {r.full.totalReturnPct >= 0 ? '+' : ''}{r.full.totalReturnPct.toFixed(1)}%
                    </td>
                    <td className="qp-right mono">-{r.full.maxDrawdownPct.toFixed(1)}%</td>
                    <td style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                      {formatDataSource(r.dataSource)} · {r.totalBars} 根行情
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
      </>
      )}
    </div>
  );
};
