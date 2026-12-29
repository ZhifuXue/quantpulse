import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../lib/api';
import {
  formatBrokerMode,
  formatBrokerShortName,
  formatDataSource,
  formatInterval,
  formatMoney,
  formatPrice,
} from '../lib/plainText';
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
  SmartPickCandidate,
  WatchlistItem,
} from '../types/quant';
import { SmartOrdersStudio } from './SmartOrdersStudio';

interface Props {
  watchlist: WatchlistItem[];
  quotes?: Quote[];
  brokers?: BrokerProfile[];
  account?: AccountSnapshot;
  activeBrokerId?: string;
  initialRiskProfile?: 'conservative' | 'balanced' | 'aggressive';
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
  dynamicCN?: boolean;
  tag: string;
  preferredBrokers: string[];
}

const MARKET_BUNDLES: MarketBundle[] = [
  {
    id: 'cn_smart_auto',
    label: '🤖 A股全市场智能选股',
    sub: '不限行业与板块 · 按实盘资金与多因子实时评分自动精选',
    symbols: [],
    dynamicCN: true,
    tag: 'AI 智能精选',
    preferredBrokers: ['ths', 'tencent'],
  },
  {
    id: 'us_tech',
    label: '美股热门标的',
    sub: '英伟达 · 苹果 · 特斯拉',
    symbols: ['usNVDA', 'usAAPL', 'usTSLA'],
    tag: '美股市场',
    preferredBrokers: ['alpaca'],
  },
  {
    id: 'hk_core',
    label: '港股活跃科技',
    sub: '腾讯控股 · 美团 · 阿里巴巴',
    symbols: ['hk00700', 'hk03690', 'hk09988'],
    tag: '港股市场',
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
  id: 'conservative' | 'balanced' | 'aggressive';
  title: string;
  pct: number;
  tag: string;
  desc: string;
}[] = [
  {
    id: 'conservative',
    title: '🛡️ 稳健保本',
    pct: 45,
    tag: '严控回撤',
    desc: '动用 45% 资金轻仓稳跑，单票止损 -4%，浮盈 +2.5% 上移保本',
  },
  {
    id: 'balanced',
    title: '⚖️ 均衡成长',
    pct: 65,
    tag: '推荐 · 攻守兼备',
    desc: '动用 65% 资金稳步做波段，单票止损 -6%，浮盈 +3.5% 上移保本',
  },
  {
    id: 'aggressive',
    title: '🚀 进取猛攻',
    pct: 85,
    tag: '高仓位冲锋',
    desc: '动用 85% 资金重仓捕捉主升浪，单票止损 -8%，浮盈 +4.5% 锁盈',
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
  initialRiskProfile = 'balanced',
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
  const [bundleId, setBundleId] = useState<string>('cn_smart_auto');
  const [singleMode, setSingleMode] = useState(false);
  const [singleSym, setSingleSym] = useState<string>('sh510300');
  const [riskProfile, setRiskProfile] = useState<'conservative' | 'balanced' | 'aggressive'>(initialRiskProfile);
  const [customCapital, setCustomCapital] = useState<number>(0);
  const [brokerId, setBrokerId] = useState<string>(() => {
    if (activeBrokerId === 'paper') return 'paper';
    if (activeBrokerId) {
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
  const [confirmLiveLaunch, setConfirmLiveLaunch] = useState(false);
  const [busyMode, setBusyMode] = useState<'' | 'preview' | 'launch'>('');
  const [smartPicks, setSmartPicks] = useState<SmartPickCandidate[]>([]);
  const [smartPickLoading, setSmartPickLoading] = useState(false);
  const [smartPickSummary, setSmartPickSummary] = useState<string>('');
  const smartPickReqRef = useRef<number>(0);
  const [reports, setReports] = useState<MultiBatchReport[]>([]);
  const [launchNotes, setLaunchNotes] = useState<string[]>([]);
  const [statusText, setStatusText] = useState<string>('');

  useEffect(() => {
    setRiskProfile(initialRiskProfile);
  }, [initialRiskProfile]);

  useEffect(() => {
    if (manualBrokerChosen) return;
    if (activeBrokerId === 'paper') {
      setBrokerId('paper');
      return;
    }
    if (activeBrokerId) {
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
    }
  }, [bundleId, brokers, activeBrokerId, manualBrokerChosen]);

  const selectedTier = FIREPOWER_TIERS.find((t) => t.id === riskProfile) || FIREPOWER_TIERS[1];
  const baseEquity = account && account.equity > 0 ? account.equity : brokerId === 'paper' ? 1000000 : 0;
  const effectiveCapital =
    customCapital > 0 ? customCapital : baseEquity > 0 ? Math.round(baseEquity * (selectedTier.pct / 100)) : 0;
  const selectedBrokerObj = brokers.find((b) => b.id === brokerId);
  const selectedIsRealDirect = Boolean(selectedBrokerObj && isRealDirectBroker(selectedBrokerObj));
  const selectedIsConnectedReal = Boolean(selectedBrokerObj && isConnectedRealBroker(selectedBrokerObj));
  const accountLabel = brokerId === 'paper' ? '免费模拟盘' : formatBrokerShortName(brokerId, brokers);
  const isDynamicCN = !singleMode && bundleId === 'cn_smart_auto';

  const loadSmartPicks = useCallback(
    async (bid: string, prof: string, cap: number) => {
      const reqId = ++smartPickReqRef.current;
      setSmartPickLoading(true);
      try {
        const res = await api.smartPickCN(bid, prof, cap, 3);
        if (smartPickReqRef.current !== reqId) return;
        if (res.ok && Array.isArray(res.candidates)) {
          setSmartPicks(res.candidates);
          setSmartPickSummary(res.summary || '');
        }
      } catch {
        // keep last valid candidates on transient network hiccup
      } finally {
        if (smartPickReqRef.current === reqId) {
          setSmartPickLoading(false);
        }
      }
    },
    []
  );

  useEffect(() => {
    if (subTab === 'autopilot' && isDynamicCN) {
      loadSmartPicks(brokerId, riskProfile, customCapital > 0 ? customCapital : baseEquity).catch(() => {});
    }
  }, [subTab, isDynamicCN, brokerId, riskProfile, customCapital, baseEquity, loadSmartPicks]);

  const activeSymbols = singleMode
    ? [singleSym]
    : isDynamicCN
      ? smartPicks.map((p) => p.symbol)
      : MARKET_BUNDLES.find((b) => b.id === bundleId)?.symbols || [];

  const handlePreview = async () => {
    const symsToTest = activeSymbols.length > 0 ? activeSymbols : ['sh510300', 'sz159915', 'sh518880'];
    setBusyMode('preview');
    setLaunchNotes([]);
    setStatusText('正在用真实历史行情测算收益率和最大回撤，请稍候...');
    try {
      const res = await api.runSymbolMatrix(symsToTest, riskProfile, 2400);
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
    if (killSwitchActive) {
      onNotify('当前处于「紧急全部停止」保护状态，请先解除暂停后再启动');
      return;
    }
    if (brokerId !== 'paper' && !selectedIsConnectedReal) {
      onNotify('所选券商尚未连上实盘，请先去「连券商」登录后再开启实盘自动炒股');
      return;
    }
    if (selectedIsConnectedReal && !confirmLiveLaunch) {
      setConfirmLiveLaunch(true);
      return;
    }
    setConfirmLiveLaunch(false);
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
        {/* Step 1: Pick Market / Smart Cross-Sector A-Share Selector */}
        <div>
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 4 }}>1. 选想让软件自动炒的市场（A股全市场跨板块智能选股）</div>
          <div style={{ fontSize: 12.5, color: 'var(--text-muted)', marginBottom: 12 }}>
            A 股不再僵化划分行业或固定名单，而是按您真实资金承受力与多因子趋势评分自动跨板块精选，避开追高、严控回撤
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 10 }}>
            {MARKET_BUNDLES.map((b) => {
              const active = !singleMode && bundleId === b.id;
              return (
                <button
                  key={b.id}
                  type="button"
                  id={`btn-bundle-${b.id}`}
                  onClick={() => {
                    setSingleMode(false);
                    setBundleId(b.id);
                    setConfirmLiveLaunch(false);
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
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.45 }}>{b.sub}</div>
                </button>
              );
            })}
          </div>

          {/* Live Dynamic Smart-Pick Preview Panel for A-Share */}
          {isDynamicCN && (
            <div
              id="panel-cn-smart-picks"
              style={{
                marginTop: 12,
                padding: '12px 14px',
                borderRadius: 12,
                background: 'var(--bg-canvas)',
                border: '1px solid var(--accent-border)',
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                  <strong style={{ color: 'var(--text-primary)' }}>✨ 本次智能筛选结果</strong>
                  {smartPickSummary
                    ? ` · ${smartPickSummary}`
                    : ' · 实时扫描 57 只跨板块高流动性 A 股个股与 ETF（小资金也能优先选到活跃个股）'}
                </div>
                <button
                  type="button"
                  id="btn-refresh-smart-pick"
                  className="qp-btn qp-btn-sm"
                  disabled={smartPickLoading}
                  onClick={() => loadSmartPicks(brokerId, riskProfile, customCapital > 0 ? customCapital : baseEquity)}
                >
                  {smartPickLoading ? '正在实时选股...' : '🔄 重新智能选股'}
                </button>
              </div>
              {smartPicks.length > 0 ? (
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 8 }}>
                  {smartPicks.map((pk) => (
                    <div
                      key={pk.symbol}
                      style={{
                        padding: '10px 12px',
                        borderRadius: 10,
                        background: 'var(--bg-surface)',
                        border: '1px solid var(--border-hairline)',
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 4,
                      }}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0, flexWrap: 'wrap' }}>
                          <strong style={{ fontSize: 13.5 }}>{pk.name}</strong>
                          <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                            {pk.symbol}
                          </span>
                          <span className={`qp-tag ${pk.isEtf ? '' : 'green'}`} style={{ fontSize: 10 }}>
                            {pk.isEtf ? 'ETF' : '活跃个股'}
                          </span>
                          {pk.signalHint === 'BUY' && (
                            <span className="qp-tag red" style={{ fontSize: 10 }}>
                              🔥买点触发
                            </span>
                          )}
                        </div>
                        <span className="qp-tag blue" style={{ fontSize: 10.5 }}>
                          {pk.sector}
                        </span>
                      </div>
                      <div className="mono" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12 }}>
                        <span>
                          现价 {formatPrice(pk.price)} · 1手约 ¥{Math.round(pk.lotCost).toLocaleString()}
                        </span>
                        <span style={{ fontWeight: 700, color: 'var(--accent)' }}>评分 {pk.score.toFixed(0)}</span>
                      </div>
                      <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>
                        {pk.reason}
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <div style={{ fontSize: 12.5, color: 'var(--text-muted)' }}>
                  {smartPickLoading ? '正在实时扫描 A 股全市场趋势与多因子评分...' : '点「开始全自动炒股」将实时跨板块智能优选最适合当前资金的标的。'}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Step 2: Pick Firepower / Position Sizing */}
        <div>
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 10 }}>2. 选投入仓位与风格</div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 10 }}>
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
                    setConfirmLiveLaunch(false);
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
              拟投入资金：
              <strong className="num">
                {effectiveCapital > 0 ? formatMoney(effectiveCapital, account?.currency || 'CNY') : '按实盘净值自动核算'}
              </strong>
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
            {confirmLiveLaunch ? (
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <span style={{ fontSize: 12.5, fontWeight: 650, color: 'var(--danger)' }}>
                  确认以实盘账户【{accountLabel}】启动自动交易？
                </span>
                <button
                  type="button"
                  id="btn-confirm-live-autopilot"
                  className="qp-btn qp-btn-danger armed"
                  style={{ height: 38, fontWeight: 700 }}
                  disabled={busyMode !== ''}
                  onClick={handleLaunch}
                >
                  ✅ 确认启动实盘
                </button>
                <button
                  type="button"
                  className="qp-btn"
                  style={{ height: 38 }}
                  onClick={() => setConfirmLiveLaunch(false)}
                >
                  取消
                </button>
              </div>
            ) : (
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
            )}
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
                placeholder={`自动 ${effectiveCapital > 0 ? effectiveCapital.toLocaleString() : '按净值'}`}
                onChange={(e) => {
                  const v = Number(e.target.value);
                  setCustomCapital(Number.isFinite(v) && v > 0 ? v : 0);
                }}
              />
            </div>

            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>下单账户（仅已连接账户可选）</div>
              <select
                className="qp-select"
                style={{ width: 240, height: 34 }}
                value={brokerId}
                onChange={(e) => {
                  setBrokerId(e.target.value);
                  setManualBrokerChosen(true);
                  setConfirmLiveLaunch(false);
                }}
              >
                <option value="paper">🧪 免费模拟盘（练手）</option>
                {brokers
                  .filter((b) => b.id !== 'paper')
                  .map((b) => {
                    const ready = isConnectedRealBroker(b);
                    return (
                      <option key={b.id} value={b.id} disabled={!ready}>
                        {ready ? '🟢 ' : '⚪ '}
                        {formatBrokerShortName(b.id, brokers)}
                        {ready ? '' : '（未连接）'}
                      </option>
                    );
                  })}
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
