import React, { useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../lib/api';
import {
  formatBotSignal,
  formatBotStatus,
  formatBrokerMode,
  formatBrokerShortName,
  formatMoney,
  formatOrderSide,
  formatOrderStatus,
  formatPrice,
  formatStrategyName,
  formatSymbolName,
} from '../lib/plainText';
import type {
  AccountSnapshot,
  BotInstance,
  BrokerProfile,
  EquityPoint,
  MarketClass,
  MarketSessionInfo,
  NewsItem,
  Order,
  Position,
  Quote,
  RiskConfig,
  TradeHealthReport,
  TradingPlanSnapshot,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';

interface Props {
  activeBrokerId: string;
  account: AccountSnapshot;
  positions: Position[];
  orders: Order[];
  equityHistory: EquityPoint[];
  bots: BotInstance[];
  quotes: Quote[];
  watchlist: WatchlistItem[];
  brokers: BrokerProfile[];
  risk: RiskConfig;
  riskProfile: 'conservative' | 'balanced' | 'aggressive';
  riskChanging?: boolean;
  tradingPlan: TradingPlanSnapshot | null;
  planLoading?: boolean;
  marketSession?: MarketSessionInfo;
  portfolioCached?: boolean;
  offlineReason?: string;
  theme: 'light' | 'dark';
  uiMode: 'beginner' | 'pro';
  onSwitchAccount: (
    brokerId: string,
    interactive?: boolean
  ) => Promise<{ cached?: boolean; offlineReason?: string } | void>;
  onWakeBroker?: () => Promise<void>;
  onChangeRiskProfile: (profile: 'conservative' | 'balanced' | 'aggressive') => Promise<void>;
  onRebalanceBudgets?: () => Promise<void>;
  onRotateOpportunities?: () => Promise<void>;
  onRefreshPlan: () => Promise<void>;
  onOpenSymbol: (symbol: string) => void;
  onBotAction: (id: string, action: 'start' | 'pause' | 'run_once') => Promise<void>;
  onDeleteBot: (id: string) => Promise<void>;
  onStopAllBots: (deleteAll?: boolean) => Promise<void>;
  onClosePosition: (payload: {
    brokerId: string;
    symbol: string;
    ratio?: number;
    quantity?: number;
    pauseBot?: boolean;
    reason?: string;
  }) => Promise<void>;
  onCancelOrder: (order: Order) => Promise<void>;
  onNotify: (msg: string) => void;
  onJumpTab: (tab: string) => void;
}

type SortKey = 'value' | 'pnl';
type OrderFilter = 'all' | 'open' | 'quant';

const PALETTE = ['#4f6bff', '#8b5cf6', '#06b6d4', '#f59e0b', '#ec4899', '#14b8a6', '#6366f1', '#f97316'];
const CASH_COLOR = 'var(--pf-cash)';
const PRIVACY_KEY = 'qp_hide_amounts';

const MARKET_LABEL: Record<MarketClass, string> = {
  CN_STOCK: 'A股',
  HK_STOCK: '港股',
  US_STOCK: '美股',
  FOREX: '外汇/黄金',
  CRYPTO: '数字货币',
};

function formatPct(v: number, digits = 2): string {
  if (!Number.isFinite(v)) return '0.00%';
  return `${v > 0 ? '+' : ''}${v.toFixed(digits)}%`;
}

function avatarText(name: string): string {
  if (!name) return '?';
  if (!/^[\x00-\x7F]/.test(name)) return name.slice(0, 1);
  return name.replace(/^(sh|sz|bj|hk|us)\.?/i, '').slice(0, 2).toUpperCase();
}

function formatClock(ts: number): string {
  if (!ts) return '';
  const ms = ts < 1e12 ? ts * 1000 : ts;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('zh-CN', { hour12: false });
}

function formatRelativeTime(ts: number): string {
  if (!ts) return '刚创建';
  const diff = Math.max(0, Math.floor(Date.now() / 1000 - ts));
  if (diff < 10) return '刚刚检查';
  if (diff < 60) return `${diff} 秒前`;
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  return formatClock(ts);
}

const Sparkline: React.FC<{ points: EquityPoint[] }> = ({ points }) => {
  const W = 240;
  const H = 68;
  const data = points.slice(-140).map((p) => p.equity).filter((v) => Number.isFinite(v));
  if (data.length < 2) {
    return (
      <div className="pf-spark-empty">
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
          <path d={`M0 ${H * 0.62} C ${W * 0.3} ${H * 0.5}, ${W * 0.55} ${H * 0.72}, ${W} ${H * 0.4}`} />
        </svg>
        <span>成交后实时绘制走势</span>
      </div>
    );
  }
  const rawMin = Math.min(...data);
  const rawMax = Math.max(...data);
  const minSpan = Math.abs(rawMax) * 0.004 || 1;
  const mid = (rawMin + rawMax) / 2;
  const span = Math.max(rawMax - rawMin, minSpan);
  const min = mid - span / 2;
  const xy = data.map((v, i) => {
    const x = (i / (data.length - 1)) * W;
    const y = H - 6 - ((v - min) / span) * (H - 12);
    return [x, y] as const;
  });
  const line = xy.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)} ${y.toFixed(1)}`).join(' ');
  const area = `${line} L${W} ${H} L0 ${H} Z`;
  const last = xy[xy.length - 1];
  return (
    <svg className="pf-spark" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-label="资产走势">
      <defs>
        <linearGradient id="pf-spark-fill" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="#ffffff" stopOpacity="0.32" />
          <stop offset="100%" stopColor="#ffffff" stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={area} fill="url(#pf-spark-fill)" />
      <path d={line} fill="none" stroke="#ffffff" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
      <circle cx={last[0]} cy={last[1]} r="3.5" fill="#ffffff" />
    </svg>
  );
};

interface Slice {
  key: string;
  label: string;
  value: number;
  color: string;
}

const Donut: React.FC<{ slices: Slice[]; centerTop: string; centerBottom: string }> = ({
  slices,
  centerTop,
  centerBottom,
}) => {
  const R = 54;
  const C = 2 * Math.PI * R;
  const total = slices.reduce((s, x) => s + Math.max(0, x.value), 0) || 1;
  let offset = 0;
  return (
    <div className="pf-donut">
      <svg viewBox="0 0 140 140" aria-label="资金分布">
        <circle cx="70" cy="70" r={R} fill="none" stroke="var(--bg-subtle)" strokeWidth="16" />
        {slices.map((s) => {
          const frac = Math.max(0, s.value) / total;
          const len = frac * C;
          const gap = slices.length > 1 && len > 3 ? 2 : 0;
          const el = (
            <circle
              key={s.key}
              cx="70"
              cy="70"
              r={R}
              fill="none"
              stroke={s.color}
              strokeWidth="16"
              strokeDasharray={`${Math.max(0, len - gap)} ${C}`}
              strokeDashoffset={-offset}
              transform="rotate(-90 70 70)"
            />
          );
          offset += len;
          return el;
        })}
      </svg>
      <div className="pf-donut-center">
        <div className="pf-donut-top num">{centerTop}</div>
        <div className="pf-donut-bottom">{centerBottom}</div>
      </div>
    </div>
  );
};

const RISK_PROFILES: {
  id: 'conservative' | 'balanced' | 'aggressive';
  emoji: string;
  label: string;
  shortDesc: string;
  detail: string;
}[] = [
  {
    id: 'conservative',
    emoji: '🛡️',
    label: '稳健保本',
    shortDesc: '保本优先 · 低回撤',
    detail: '目标仓位 45% · 单票硬止损 -3.5% · 浮盈 +2.5% 保本 · 日亏保护 -1.8%',
  },
  {
    id: 'balanced',
    emoji: '⚖️',
    label: '均衡成长',
    shortDesc: '攻守兼备 · 推荐',
    detail: '目标仓位 68% · 单票硬止损 -5.5% · 浮盈 +3.2% 保本 · 日亏保护 -3.2%',
  },
  {
    id: 'aggressive',
    emoji: '🚀',
    label: '进取猛攻',
    shortDesc: '主升浪重仓 · 冲高收益',
    detail: '目标仓位 86% · 单票硬止损 -7.5% · 浮盈 +3.8% 保本 · 日亏保护 -5.0%',
  },
];

function formatCountdown(nextOpenAt?: number, nowSec?: number): string {
  if (!nextOpenAt || !nowSec) return '';
  const diff = nextOpenAt - nowSec;
  if (diff <= 0) return '即将开盘';
  const days = Math.floor(diff / 86400);
  const hours = Math.floor((diff % 86400) / 3600);
  const mins = Math.floor((diff % 3600) / 60);
  if (days > 0) return `${days}天 ${hours}小时 ${mins}分`;
  if (hours > 0) return `${hours}小时 ${mins}分`;
  return `${Math.max(1, mins)}分钟`;
}

export const CommandCenter: React.FC<Props> = ({
  activeBrokerId,
  account,
  positions,
  orders,
  equityHistory,
  bots,
  quotes,
  watchlist,
  brokers,
  risk,
  riskProfile,
  riskChanging,
  tradingPlan,
  planLoading,
  marketSession,
  portfolioCached,
  offlineReason,
  theme,
  onSwitchAccount,
  onWakeBroker,
  onChangeRiskProfile,
  onRebalanceBudgets,
  onRotateOpportunities,
  onRefreshPlan,
  onOpenSymbol,
  onBotAction,
  onDeleteBot,
  onStopAllBots,
  onClosePosition,
  onCancelOrder,
  onNotify,
  onJumpTab,
}) => {
  const [switchingBroker, setSwitchingBroker] = useState(false);
  const [refreshingLive, setRefreshingLive] = useState(false);
  const [wakingBroker, setWakingBroker] = useState(false);
  const [rebalancingBudgets, setRebalancingBudgets] = useState(false);
  const [rotatingStocks, setRotatingStocks] = useState(false);
  const [tradeHealth, setTradeHealth] = useState<TradeHealthReport | null>(null);
  const [healthLoading, setHealthLoading] = useState(false);
  const healthReqIdRef = useRef<number>(0);
  const [sortKey, setSortKey] = useState<SortKey>('value');
  const [orderFilter, setOrderFilter] = useState<OrderFilter>('all');
  const [confirmPosKey, setConfirmPosKey] = useState<string>('');
  const [confirmOrderId, setConfirmOrderId] = useState<string>('');
  const [confirmStopAll, setConfirmStopAll] = useState(false);
  const [busyKey, setBusyKey] = useState<string>('');
  const [newsSymbol, setNewsSymbol] = useState<string>('');
  const [newsName, setNewsName] = useState<string>('');
  const [newsItems, setNewsItems] = useState<NewsItem[]>([]);
  const [newsLoading, setNewsLoading] = useState(false);
  const newsReqIdRef = useRef<number>(0);
  const [nowSec, setNowSec] = useState<number>(() => Math.floor(Date.now() / 1000));
  const [hideAmounts, setHideAmounts] = useState<boolean>(() => {
    try {
      return localStorage.getItem(PRIVACY_KEY) === '1';
    } catch {
      return false;
    }
  });

  useEffect(() => {
    const id = window.setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 30000);
    return () => window.clearInterval(id);
  }, []);

  useEffect(() => {
    try {
      localStorage.setItem(PRIVACY_KEY, hideAmounts ? '1' : '0');
    } catch {
      /* ignore */
    }
  }, [hideAmounts]);

  const quoteMap = useMemo(() => new Map(quotes.map((q) => [q.symbol.toLowerCase(), q])), [quotes]);

  // Strict Live vs. Paper account isolation: NEVER show paper simulation bots or orders when viewing a real broker!
  const accountBots = useMemo(
    () => bots.filter((b) => (b.brokerId || 'paper').toLowerCase() === activeBrokerId.toLowerCase()),
    [bots, activeBrokerId]
  );
  const accountOrders = useMemo(
    () => (orders || []).filter((o) => (o.brokerId || 'paper').toLowerCase() === activeBrokerId.toLowerCase()),
    [orders, activeBrokerId]
  );

  const botTelemetrySig = useMemo(
    () =>
      accountBots
        .map(
          (b) =>
            `${b.id}:${b.symbol}:${b.status}:${Math.round(b.allocatedCash || 0)}:${b.todayOpenCycles || 0}:${b.todayErrorCycles || 0}:${b.todaySkippedCycles || 0}:${b.tradesExecuted || 0}`
        )
        .join('|'),
    [accountBots]
  );

  const runTradeHealthCheck = async (probe: boolean, announce = false) => {
    const reqId = ++healthReqIdRef.current;
    setHealthLoading(true);
    try {
      const res = await api.getTradeHealth(activeBrokerId, probe);
      if (healthReqIdRef.current === reqId && res.ok && res.health) {
        setTradeHealth(res.health);
        if (announce) {
          onNotify(`交易链路体检完成：${res.health.verdictBadge}`);
        }
      }
    } catch (e: unknown) {
      if (announce) {
        onNotify(`自检暂未完成：${e instanceof Error ? e.message : String(e)}`);
      }
    } finally {
      if (healthReqIdRef.current === reqId) {
        setHealthLoading(false);
      }
    }
  };

  const handleRebalanceBudgetsClick = async () => {
    if (!onRebalanceBudgets || rebalancingBudgets) return;
    setRebalancingBudgets(true);
    try {
      await onRebalanceBudgets();
      await runTradeHealthCheck(false, false);
    } finally {
      setRebalancingBudgets(false);
    }
  };

  const handleRotateOpportunitiesClick = async () => {
    if (!onRotateOpportunities || rotatingStocks) return;
    setRotatingStocks(true);
    try {
      await onRotateOpportunities();
      await runTradeHealthCheck(false, false);
    } finally {
      setRotatingStocks(false);
    }
  };

  useEffect(() => {
    runTradeHealthCheck(false, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeBrokerId, botTelemetrySig, accountOrders.length, risk.killSwitchActive, portfolioCached]);

  const realBrokers = brokers.filter((b) => {
    if (b.id === 'paper') return false;
    if (b.id === activeBrokerId) return true;
    if (b.mode === 'live_sync' || b.mode === 'native_win32') return true;
    if (b.mode === 'bridge') {
      return Boolean(b.connected || b.accountId || (b.meta && Object.keys(b.meta).length > 0));
    }
    if (b.mode === 'live' || b.mode === 'testnet' || b.mode === 'futures' || b.mode === 'futures_testnet') {
      return Boolean(b.connected || b.enabled || b.hasApiKey);
    }
    if (b.id === 'alpaca' && b.hasApiKey) return true;
    return false;
  });
  const activeBrokerObj = brokers.find((b) => b.id === activeBrokerId);
  const isRealMode = activeBrokerId !== 'paper';
  const isDirectOffline = Boolean(
    isRealMode &&
      activeBrokerObj?.mode !== 'live_sync' &&
      (portfolioCached || (activeBrokerObj && !activeBrokerObj.connected))
  );
  const curCurrency = account.currency || 'CNY';

  const enrichedPositions = useMemo(
    () =>
      positions.map((p) => {
        const q = quoteMap.get(p.symbol.toLowerCase());
        const livePx = q && q.price > 0 ? q.price : p.currentPrice > 0 ? p.currentPrice : p.avgCost;
        const cost = p.avgCost > 0 ? p.avgCost : livePx;
        const marketVal = p.quantity * livePx;
        const pnl = (livePx - cost) * p.quantity;
        const pnlPct = cost > 0 ? ((livePx - cost) / cost) * 100 : 0;
        const dayPct = q && Number.isFinite(q.changePct) ? q.changePct : null;
        let dayChangeAmt = 0;
        if (q && q.price > 0) {
          if (Number.isFinite(q.change) && q.change !== 0) dayChangeAmt = q.change * p.quantity;
          else if (dayPct !== null && dayPct > -100) dayChangeAmt = (marketVal * dayPct) / (100 + dayPct);
        }
        return {
          ...p,
          displayName: formatSymbolName(p.symbol, watchlist, q?.displayName || p.displayName),
          livePrice: livePx,
          costPrice: cost,
          dayChangePct: dayPct,
          dayPnl: dayChangeAmt,
          liveMarketValue: marketVal,
          livePnl: pnl,
          livePnlPct: pnlPct,
        };
      }),
    [positions, quoteMap, watchlist]
  );

  const posBySymbol = useMemo(
    () => new Map(enrichedPositions.map((p) => [p.symbol.toLowerCase(), p])),
    [enrichedPositions]
  );
  const runningBotSymbols = useMemo(
    () => new Set(accountBots.filter((b) => b.status === 'running').map((b) => b.symbol.toLowerCase())),
    [accountBots]
  );

  const hasLeveragedCFD = enrichedPositions.some((p) => p.market === 'FOREX');
  const computedLiveMV = enrichedPositions.reduce((sum, p) => sum + p.liveMarketValue, 0);
  const liveTotalMV = enrichedPositions.length > 0 ? computedLiveMV : account.marketValue || 0;
  const liveTotalUnreal =
    enrichedPositions.length > 0
      ? enrichedPositions.reduce((sum, p) => sum + p.livePnl, 0)
      : account.unrealizedPnl || 0;
  const displayEquity =
    hasLeveragedCFD || (enrichedPositions.length === 0 && account.equity > 0)
      ? account.equity > 0
        ? account.equity
        : account.cash + liveTotalUnreal
      : account.cash + liveTotalMV;
  const totalPnl = liveTotalUnreal + (account.realizedPnl || 0);
  const baseCost =
    account.cash + enrichedPositions.reduce((sum, p) => sum + p.quantity * (p.avgCost || p.livePrice), 0);
  const totalPnlPct = baseCost > 0 ? (totalPnl / baseCost) * 100 : account.todayPnlPct || 0;

  const hasLiveDay = enrichedPositions.some((p) => p.dayChangePct !== null);
  const todayPnl = hasLiveDay ? enrichedPositions.reduce((s, p) => s + p.dayPnl, 0) : account.todayPnl || 0;
  const todayBase = displayEquity - todayPnl;
  const todayPnlPct = hasLiveDay ? (todayBase > 0 ? (todayPnl / todayBase) * 100 : 0) : account.todayPnlPct || 0;

  const positionRatio = displayEquity > 0 ? Math.min(100, (liveTotalMV / displayEquity) * 100) : 0;
  const runningBots = accountBots.filter((b) => b.status === 'running').length;

  const byValue = [...enrichedPositions].sort((a, b) => b.liveMarketValue - a.liveMarketValue);
  const colorOf = new Map(byValue.map((p, i) => [`${p.brokerId}-${p.symbol}`, PALETTE[i % PALETTE.length]]));

  const sortedPositions = [...enrichedPositions].sort((a, b) =>
    sortKey === 'pnl' ? b.livePnl - a.livePnl : b.liveMarketValue - a.liveMarketValue
  );

  const slices: Slice[] = byValue.slice(0, 5).map((p) => ({
    key: `${p.brokerId}-${p.symbol}`,
    label: p.displayName,
    value: p.liveMarketValue,
    color: colorOf.get(`${p.brokerId}-${p.symbol}`) || PALETTE[0],
  }));
  const others = byValue.slice(5).reduce((s, p) => s + p.liveMarketValue, 0);
  if (others > 0) slices.push({ key: 'others', label: `其他 ${byValue.length - 5} 只`, value: others, color: '#94a3b8' });
  if (account.cash > 0) slices.push({ key: 'cash', label: '可用现金', value: account.cash, color: CASH_COLOR });

  const filteredOrders = useMemo(() => {
    const list = accountOrders.slice(0, 40);
    if (orderFilter === 'open') {
      return list.filter((o) => {
        const st = (o.status || '').toUpperCase();
        return st === 'NEW' || st === 'SUBMITTED' || st === 'PARTIAL' || st === 'PENDING';
      });
    }
    if (orderFilter === 'quant') {
      return list.filter((o) => Boolean(o.botId || o.strategyId));
    }
    return list;
  }, [accountOrders, orderFilter]);

  const openOrderCount = useMemo(
    () =>
      accountOrders.filter((o) => {
        const st = (o.status || '').toUpperCase();
        return st === 'NEW' || st === 'SUBMITTED' || st === 'PARTIAL' || st === 'PENDING';
      }).length,
    [accountOrders]
  );

  const activeSession = tradingPlan?.marketSession || marketSession;
  const openCountdown = formatCountdown(activeSession?.nextOpenAt, nowSec);
  const activeRiskMeta = RISK_PROFILES.find((r) => r.id === riskProfile) || RISK_PROFILES[1];

  const money = (v: number, sign = false) => (hideAmounts ? '****' : formatMoney(v, curCurrency, sign));
  const tone = (v: number) => (v > 0 ? 'pos' : v < 0 ? 'neg' : '');
  const heroTone = (v: number) => (v > 0 ? 'pf-up' : v < 0 ? 'pf-down' : '');

  const accountLabel = isRealMode
    ? activeBrokerObj?.meta?.brokerLabel
      ? `${activeBrokerObj.meta.brokerLabel}实盘`
      : formatBrokerShortName(activeBrokerId, brokers)
    : '免费模拟盘';
  const syncTime = formatClock(account.updatedAt);

  const handleSelectAccount = async (bid: string) => {
    if (bid === activeBrokerId) return;
    setSwitchingBroker(true);
    try {
      await onSwitchAccount(bid, false);
    } finally {
      setSwitchingBroker(false);
    }
  };

  const handleRefreshDirectAccount = async () => {
    setRefreshingLive(true);
    try {
      const res = await onSwitchAccount(activeBrokerId, true);
      if (res && res.cached) {
        onNotify(
          `⚠️ 暂未获取到券商实时登录态（当前展示上次离线快照）：${
            res.offlineReason || offlineReason || '请先打开并登录券商客户端'
          }`
        );
      } else {
        onNotify('✅ 已同步最新实盘资金与持仓');
      }
    } finally {
      setRefreshingLive(false);
    }
  };

  const handleWakeBrokerClick = async () => {
    if (!onWakeBroker) {
      onJumpTab('brokers');
      return;
    }
    setWakingBroker(true);
    try {
      await onWakeBroker();
    } finally {
      setWakingBroker(false);
    }
  };

  const runBusy = async (key: string, fn: () => Promise<void>) => {
    setBusyKey(key);
    try {
      await fn();
    } finally {
      setBusyKey('');
    }
  };

  const openHoldingNews = async (sym: string, displayName: string) => {
    if (newsSymbol === sym) {
      newsReqIdRef.current += 1;
      setNewsSymbol('');
      setNewsLoading(false);
      return;
    }
    const reqId = ++newsReqIdRef.current;
    setNewsSymbol(sym);
    setNewsName(displayName);
    setNewsLoading(true);
    try {
      const res = await api.getStockNews(sym, 8, displayName);
      if (newsReqIdRef.current !== reqId) return;
      setNewsItems(res.items || []);
    } catch {
      if (newsReqIdRef.current !== reqId) return;
      setNewsItems([]);
    } finally {
      if (newsReqIdRef.current === reqId) {
        setNewsLoading(false);
      }
    }
  };

  return (
    <div className="pf-page">
      {/* ───────── 1. CLEAN TOTAL ASSETS HERO ───────── */}
      <section className="pf-hero" id="card-portfolio-hero">
        <div className="pf-hero-top">
          <div className="pf-hero-acct">
            <span className="pf-hero-acct-label">切换账户</span>
            <div className="qp-seg pf-seg">
              <button
                type="button"
                id="btn-acct-paper"
                className={`qp-seg-btn ${activeBrokerId === 'paper' ? 'active' : ''}`}
                disabled={switchingBroker}
                onClick={() => handleSelectAccount('paper')}
              >
                模拟盘
              </button>
              {realBrokers.map((rb) => {
                const rbOnline = rb.mode === 'live_sync' || rb.connected;
                return (
                  <button
                    key={rb.id}
                    type="button"
                    id={`btn-acct-${rb.id}`}
                    className={`qp-seg-btn ${activeBrokerId === rb.id ? 'active' : ''}`}
                    disabled={switchingBroker}
                    onClick={() => handleSelectAccount(rb.id)}
                  >
                    {rbOnline ? '🟢 ' : '🟡 '}
                    {rb.meta?.brokerLabel ? `${rb.meta.brokerLabel}实盘` : formatBrokerShortName(rb.id, brokers)}
                  </button>
                );
              })}
            </div>
            {(syncTime || isDirectOffline) && (
              <span
                className="pf-hero-sync"
                style={isDirectOffline ? { background: 'rgba(245, 158, 11, 0.24)', color: '#fef3c7' } : undefined}
              >
                <i
                  className="pf-live-dot"
                  style={isDirectOffline ? { background: '#fbbf24', boxShadow: '0 0 0 3px rgba(251,191,36,0.28)' } : undefined}
                />
                {isRealMode
                  ? isDirectOffline
                    ? '上次离线快照 · 券商未登录在线'
                    : '实盘已直连'
                  : '实时行情'}
                {syncTime ? ` · ${syncTime}` : ''}
              </span>
            )}
          </div>
          <div className="pf-hero-actions">
            <button
              type="button"
              id="btn-toggle-privacy"
              className="pf-ghost-btn"
              onClick={() => setHideAmounts((v) => !v)}
            >
              {hideAmounts ? '👁 显示' : '🙈 隐藏'}
            </button>
            {isRealMode && (
              <button
                type="button"
                id="btn-refresh-direct-portfolio"
                className="pf-ghost-btn"
                disabled={refreshingLive}
                onClick={handleRefreshDirectAccount}
              >
                {refreshingLive ? '检测中...' : isDirectOffline ? '🔄 重新检测' : '🔄 刷新'}
              </button>
            )}
            <button
              type="button"
              id="btn-go-connect-broker"
              className="pf-ghost-btn"
              onClick={() => onJumpTab('brokers')}
            >
              + 换/连账户
            </button>
            <button type="button" className="pf-solid-btn" onClick={() => onJumpTab('autopilot')}>
              去自动炒股 →
            </button>
          </div>
        </div>

        <div className="pf-hero-body">
          <div className="pf-hero-main">
            <div className="pf-hero-label">
              总资产（{curCurrency === 'CNY' ? '元' : curCurrency}）
              <span className="pf-hero-badge">
                {isRealMode
                  ? `${accountLabel} · ${
                      isDirectOffline ? '离线快照（待登录接管）' : formatBrokerMode(activeBrokerObj?.mode || 'bridge')
                    }`
                  : '免费模拟盘'}
              </span>
            </div>
            <div className="pf-hero-equity num">{money(displayEquity)}</div>
            {isRealMode && displayEquity === 0 && account.brokerName?.includes('等待券商客户端在线') && (
              <div style={{ fontSize: 12, opacity: 0.9, marginTop: 4 }}>
                已记住您的实盘账户，打开并登录电脑上的券商交易端后将自动同步真实余额与持仓
              </div>
            )}
            <div className="pf-hero-pnl">
              <div className="pf-hero-pnl-item">
                <span className="pf-hero-pnl-label">今日盈亏</span>
                <span className={`pf-hero-pnl-val num ${heroTone(todayPnl)}`}>
                  {money(todayPnl, true)}
                  <em>{formatPct(todayPnlPct)}</em>
                </span>
              </div>
              <div className="pf-hero-divider" />
              <div className="pf-hero-pnl-item">
                <span className="pf-hero-pnl-label">累计盈亏</span>
                <span className={`pf-hero-pnl-val num ${heroTone(totalPnl)}`}>
                  {money(totalPnl, true)}
                  <em>{formatPct(totalPnlPct)}</em>
                </span>
              </div>
            </div>
          </div>
          <div className="pf-hero-chart">
            <Sparkline points={equityHistory} />
          </div>
        </div>

        {isDirectOffline && (
          <div
            id="banner-offline-snapshot"
            style={{
              margin: '2px 0 12px',
              padding: '10px 14px',
              borderRadius: 11,
              background: 'rgba(245, 158, 11, 0.2)',
              border: '1px solid rgba(251, 191, 36, 0.45)',
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              gap: 12,
              flexWrap: 'wrap',
              fontSize: 12.5,
              lineHeight: 1.55,
            }}
          >
            <div style={{ flex: 1, minWidth: 220 }}>
              <strong>🟡 未获取到【{accountLabel}】实时登录态 · 当前展示上次离线快照</strong>
              <div style={{ opacity: 0.92, marginTop: 2 }}>
                持仓涨跌正按实时行情动态估算；在券商客户端完成登录/解锁前系统已自动锁定不盲目发单，保护实盘资金安全。打开并登录券商客户端后软件会在后台自动无缝恢复连接！
              </div>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                id="btn-hero-wake-broker"
                className="pf-solid-btn"
                disabled={wakingBroker}
                onClick={handleWakeBrokerClick}
              >
                {wakingBroker ? '正在唤醒重连...' : '⚡ 一键唤醒/重连券商'}
              </button>
            </div>
          </div>
        )}

        <div className="pf-hero-stats-3">
          <div className="pf-stat">
            <span className="pf-stat-label">股票市值</span>
            <span className="pf-stat-val num">{money(liveTotalMV)}</span>
          </div>
          <div className="pf-stat">
            <span className="pf-stat-label">可用现金</span>
            <span className="pf-stat-val num">{money(account.cash)}</span>
          </div>
          <div className="pf-stat">
            <span className="pf-stat-label">当前仓位</span>
            <span className="pf-stat-val num">
              {positionRatio.toFixed(1)}%
              <span className="pf-ratio-track">
                <span className="pf-ratio-fill" style={{ width: `${Math.min(100, positionRatio)}%` }} />
              </span>
            </span>
          </div>
        </div>
      </section>

      {/* ───────── 2. NEXT-OPEN / LIVE AUTOMATIC TRADING PLAN + CAPITAL SHIELD ───────── */}
      <section className="pf-card pf-plan-card" id="card-trading-plan">
        <div className="pf-card-head" style={{ marginBottom: 10 }}>
          <div>
            <h2 className="pf-card-title" style={{ flexWrap: 'wrap' }}>
              <span>{activeSession?.isOpen ? '📡 盘中自动交易计划' : '🌙 休市静默待机 · 下次开盘自动交易计划'}</span>
              {activeSession && (
                <span className={`qp-tag ${activeSession.isOpen ? 'green' : 'amber'}`}>
                  {activeSession.statusLabel}
                  {!activeSession.isOpen && openCountdown ? ` · 距开盘 ${openCountdown}` : ''}
                </span>
              )}
              <span className={`qp-tag ${tradingPlan?.autoOpenArmed ? 'green' : 'blue'}`}>
                {tradingPlan?.autoOpenArmed
                  ? '🤖 已武装：开盘自动执行'
                  : runningBots > 0
                    ? '🤖 策略已就绪'
                    : '⏸ 暂未开启自动执行'}
              </span>
            </h2>
            <div className="pf-card-sub">
              {tradingPlan?.summary ||
                (activeSession && !activeSession.isOpen
                  ? `${activeSession.statusLabel}，${activeSession.nextOpenLabel || '下次开盘'}自动唤醒执行（休市期间静默休眠，不反复巡检、绝不抢焦点）。`
                  : '实时跟踪当前账户托管标的的买卖计划与 4 道防亏护盾，开盘期间全自动执行。')}
            </div>
          </div>
          <button
            type="button"
            id="btn-refresh-trading-plan"
            className="qp-btn qp-btn-sm"
            disabled={planLoading}
            onClick={() => onRefreshPlan()}
          >
            {planLoading ? '生成计划中...' : '🔄 刷新计划'}
          </button>
        </div>

        {/* 4 Anti-Loss Capital Protection Shield Badges */}
        <div className="pf-plan-guards">
          {(tradingPlan?.capitalGuards && tradingPlan.capitalGuards.length > 0
            ? tradingPlan.capitalGuards
            : [
                '单票硬止损底线（绝不深套）',
                '浮盈达标自动上移保本线（绝不倒亏）',
                'A股高开拒追 + 开盘90秒稳态护盾',
                '同股当日止损冷静期 + 休市静默不抢焦点',
              ]
          ).map((g, idx) => (
            <span key={idx} className="pf-guard-chip">
              🛡️ {g}
            </span>
          ))}
        </div>

        {/* Live Trade-Health Verdict: Instantly tells the user "No Setup" vs "Blocked/Bug" */}
        {tradeHealth && (() => {
          const healthTone =
            tradeHealth.verdict === 'error_blocked'
              ? 'error'
              : tradeHealth.verdict === 'warning_skipped' || tradeHealth.verdict === 'warning_idle'
                ? 'warn'
                : 'ok';
          const badgeTone = healthTone === 'error' ? 'red' : healthTone === 'warn' ? 'amber' : 'green';
          return (
            <div className={`pf-health-box ${healthTone}`} id="panel-trade-health">
              <div className="pf-health-top">
                <div style={{ flex: 1, minWidth: 230 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--text-muted)' }}>
                      🩺 今日未下单原因诊断（没机会 vs 有故障）
                    </span>
                    <span className={`qp-tag ${badgeTone}`} id="badge-trade-health-verdict">
                      {tradeHealth.verdictBadge}
                    </span>
                    {tradeHealth.probedLive && (
                      <span className="qp-tag blue" style={{ fontSize: 10.5 }}>
                        已实时实测 · {formatClock(tradeHealth.checkedAt)}
                      </span>
                    )}
                  </div>
                  <div className="pf-health-headline">{tradeHealth.headline}</div>
                  <div className="pf-health-desc">{tradeHealth.explanation}</div>
                </div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                  {tradeHealth.actionType === 'wake_broker' && isRealMode && (
                    <button
                      type="button"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      disabled={wakingBroker}
                      onClick={handleWakeBrokerClick}
                    >
                      {wakingBroker ? '唤醒中...' : '⚡ 一键唤醒/重连券商'}
                    </button>
                  )}
                  {tradeHealth.actionType === 'unlock_risk' && (
                    <button type="button" className="qp-btn qp-btn-sm qp-btn-danger" onClick={() => onJumpTab('risk')}>
                      前往解除风控 →
                    </button>
                  )}
                  {tradeHealth.actionType === 'start_autopilot' && (
                    <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
                      调整标的/启动托管 →
                    </button>
                  )}
                  {tradeHealth.actionType === 'optimize_budget' && onRebalanceBudgets && (
                    <button
                      type="button"
                      id="btn-health-rebalance-budgets"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      disabled={rebalancingBudgets}
                      onClick={handleRebalanceBudgetsClick}
                      title="按每只股票 100 股（1手）门槛将总预算动态水桶重排到最优"
                    >
                      {rebalancingBudgets ? '重算预算中...' : '✨ 一键最优重算预算'}
                    </button>
                  )}
                  {tradeHealth.actionType === 'rotate_stocks' && onRotateOpportunities && (
                    <button
                      type="button"
                      id="btn-health-rotate-stocks"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      disabled={rotatingStocks}
                      onClick={handleRotateOpportunitiesClick}
                      title="扫描全市场 57 只高流动性 A 股个股与 ETF，将空仓观望槽位换入正在触发买点的活跃个股（绝不动已持仓股票）"
                    >
                      {rotatingStocks ? '扫描活跃个股中...' : '🔍 换入活跃个股'}
                    </button>
                  )}
                  <button
                    type="button"
                    id="btn-run-trade-health"
                    className="qp-btn qp-btn-sm"
                    disabled={healthLoading}
                    onClick={() => runTradeHealthCheck(true, true)}
                    title="零资金消耗，2秒实测行情、券商连接、100股门槛与风控是否完全畅通"
                  >
                    {healthLoading ? '实测体检中...' : '🩺 一键链路自检（不发真单）'}
                  </button>
                </div>
              </div>

              <div className="pf-health-chips">
                {tradeHealth.checks.map((c) => (
                  <span key={c.key} className={`pf-health-chip ${c.status}`} title={c.detail || c.summary}>
                    <span>{c.status === 'ok' ? '✅' : c.status === 'warn' ? '⚠️' : '❌'}</span>
                    <span>{c.label}</span>
                  </span>
                ))}
                <span className="pf-health-chip" style={{ fontWeight: 500 }}>
                  今日盘中巡检 <strong>{tradeHealth.todayOpenCycles}</strong> 次 · 观望{' '}
                  <strong>{tradeHealth.todayHoldCycles}</strong> · 买点{' '}
                  <strong>{tradeHealth.todayBuySignals}</strong> · 跳过{' '}
                  <strong>{tradeHealth.todaySkippedCycles}</strong> · 报错{' '}
                  <strong>{tradeHealth.todayErrorCycles}</strong>
                </span>
              </div>

              <details
                className="pf-health-drawer"
                open={healthTone === 'error' || (tradeHealth.recentIssues && tradeHealth.recentIssues.length > 0 && healthTone === 'warn')}
              >
                <summary>
                  📋 查看 5 项实盘体检明细与今日异常/拦截记录
                  {tradeHealth.recentIssues && tradeHealth.recentIssues.length > 0
                    ? `（今日共 ${tradeHealth.recentIssues.length} 条记录）`
                    : '（今日 0 次系统异常）'}
                </summary>
                <div className="pf-health-detail-list">
                  {tradeHealth.checks.map((c) => (
                    <div key={c.key} className="pf-health-detail-row">
                      <strong>
                        {c.status === 'ok' ? '✅' : c.status === 'warn' ? '⚠️' : '❌'} {c.label}：
                      </strong>
                      <span>{c.summary}</span>
                      {c.detail && <div style={{ marginTop: 2, opacity: 0.9 }}>{c.detail}</div>}
                    </div>
                  ))}
                  {tradeHealth.recentIssues && tradeHealth.recentIssues.length > 0 && (
                    <div className="pf-health-detail-row" style={{ borderColor: 'rgba(245, 158, 11, 0.35)' }}>
                      <strong>📌 今日拦截/报错时间线：</strong>
                      {tradeHealth.recentIssues.slice(0, 6).map((iss, idx) => (
                        <div key={idx} style={{ marginTop: 3 }}>
                          <span className="mono" style={{ marginRight: 6 }}>
                            {formatClock(iss.timestamp) || iss.timeStr}
                          </span>
                          <span>{iss.message}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </details>
            </div>
          );
        })()}

        {planLoading && !tradingPlan ? (
          <div style={{ padding: '14px 4px', fontSize: 13, color: 'var(--text-muted)' }}>
            正在基于最新真实行情与多专家模型生成【{accountLabel}】开盘自动交易计划...
          </div>
        ) : tradingPlan && tradingPlan.items && tradingPlan.items.length > 0 ? (
          <div className="pf-plan-list">
            {tradingPlan.items.map((item) => {
              const badgeTone =
                item.plannedAction === 'BUY'
                  ? 'red'
                  : item.plannedAction === 'SELL'
                    ? 'green'
                    : item.plannedAction === 'HOLD_PROFIT'
                      ? 'blue'
                      : '';
              return (
                <div key={item.symbol} className="pf-plan-item" onClick={() => onOpenSymbol(item.symbol)}>
                  <div className="pf-plan-item-top">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                      <strong style={{ fontSize: 14 }}>{item.displayName}</strong>
                      <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                        {item.symbol}
                      </span>
                      <span className={`qp-tag ${badgeTone}`}>{item.actionLabel}</span>
                    </div>
                    <div className="pf-plan-prices num">
                      <span>现价 {formatPrice(item.currentPrice)}</span>
                      {item.maxBuyPrice && item.maxBuyPrice > 0 && item.plannedAction === 'BUY' && (
                        <span className="pf-plan-kv">最高买价 ≤ {formatPrice(item.maxBuyPrice)}</span>
                      )}
                      {item.plannedQty > 0 && (item.plannedAction === 'BUY' || item.plannedAction === 'SELL') && (
                        <span className="pf-plan-kv">计划 {item.plannedQty.toLocaleString()} 股</span>
                      )}
                      {item.stopLossPrice && item.stopLossPrice > 0 && (
                        <span className="pf-plan-kv stop">🛡️ 止损 {formatPrice(item.stopLossPrice)}</span>
                      )}
                      {item.breakevenPrice && item.breakevenPrice > 0 && (
                        <span className="pf-plan-kv lock">🔒 保本触发 {formatPrice(item.breakevenPrice)}</span>
                      )}
                    </div>
                  </div>
                  <div className="pf-plan-reason">{item.plainReason}</div>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="pf-plan-empty">
            <span>
              当前【{accountLabel}】还没有托管标的计划。点右侧「去自动炒股」选定标的，休市期间将自动排好下次开盘买入/止盈/止损计划，开盘后全自动执行。
            </span>
            <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
              + 生成自动交易计划
            </button>
          </div>
        )}
      </section>

      {/* ───────── 3. VISUAL LIVE QUANT EXECUTION STAGE + RISK PROFILE LEVER ───────── */}
      <section className="pf-card" id="card-live-quant-stage">
        <div className="pf-card-head">
          <div>
            <h2 className="pf-card-title">
              <span className={`pf-pulse-ring ${runningBots > 0 ? '' : 'paused'}`} />
              {runningBots > 0 ? `正在自动炒股（${accountLabel}）` : `自动炒股状态（${accountLabel}）`}
              <span className="pf-count">{runningBots > 0 ? `${runningBots} 个运行中` : `${accountBots.length} 个策略`}</span>
            </h2>
            <div className="pf-card-sub">
              {accountBots.length > 0
                ? '仅显示当前所选账户的策略；盘中自动扫描全市场活跃个股并支持动态借调闲置资金补足整手，休市时自动静默休眠'
                : `当前【${accountLabel}】暂无托管策略；开启后将在这里实时显示信号、仓位与止损保护线`}
            </div>
          </div>

          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            {(activeBrokerId === 'ths' || activeBrokerId === 'tencent' || activeBrokerId === 'paper') &&
              onRotateOpportunities && (
                <button
                  type="button"
                  id="btn-rotate-stocks"
                  className="qp-btn qp-btn-sm"
                  style={{ borderColor: 'rgba(16, 185, 129, 0.6)', color: '#10b981', fontWeight: 600 }}
                  disabled={rotatingStocks}
                  onClick={handleRotateOpportunitiesClick}
                  title="扫描全市场 57 只高流动性 A 股个股与 ETF，将空仓观望槽位一键换入正在触发买点的活跃个股（绝不动已持仓股票）"
                >
                  {rotatingStocks ? '扫描活跃个股...' : '🔍 换入活跃个股'}
                </button>
              )}
            {accountBots.length >= 2 && onRebalanceBudgets && (
              <button
                type="button"
                id="btn-rebalance-budgets"
                className="qp-btn qp-btn-sm"
                style={{ borderColor: 'var(--accent)', color: 'var(--accent)', fontWeight: 600 }}
                disabled={rebalancingBudgets}
                onClick={handleRebalanceBudgetsClick}
                title="按每只股票 100 股（1手）门槛将总预算动态水桶重排到最优，绝不浪费小额资金"
              >
                {rebalancingBudgets ? '重算中...' : '✨ 一键最优重算预算'}
              </button>
            )}
            {accountBots.length > 0 &&
              (confirmStopAll ? (
                <div className="pf-inline-confirm">
                  <button
                    type="button"
                    id="btn-confirm-stop-all-pause"
                    className="qp-btn qp-btn-sm qp-btn-danger"
                    disabled={busyKey === 'stop_all'}
                    onClick={() =>
                      runBusy('stop_all', async () => {
                        await onStopAllBots(false);
                        setConfirmStopAll(false);
                      })
                    }
                  >
                    全部暂停
                  </button>
                  <button
                    type="button"
                    id="btn-confirm-stop-all-delete"
                    className="qp-btn qp-btn-sm qp-btn-danger armed"
                    disabled={busyKey === 'stop_all'}
                    onClick={() =>
                      runBusy('stop_all', async () => {
                        await onStopAllBots(true);
                        setConfirmStopAll(false);
                      })
                    }
                  >
                    全部结束移除
                  </button>
                  <button type="button" className="qp-btn qp-btn-sm" onClick={() => setConfirmStopAll(false)}>
                    取消
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  id="btn-stop-all-bots"
                  className="qp-btn qp-btn-sm qp-btn-danger"
                  onClick={() => setConfirmStopAll(true)}
                >
                  ⏹ 结束本账户量化
                </button>
              ))}
            <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
              + 开启新策略
            </button>
          </div>
        </div>

        {/* Sleek 3-Position Homepage Risk-Profile Lever (Conservative / Balanced / Aggressive) */}
        <div className="pf-risk-bar" id="risk-profile-lever">
          <div className="pf-risk-bar-head">
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <strong style={{ fontSize: 13.5 }}>🎛️ 自动交易风险拨杆</strong>
              <span className="pf-risk-meta-line">{activeRiskMeta.detail}</span>
            </div>
            {riskChanging && <span style={{ fontSize: 12, color: 'var(--accent)' }}>正在实时调整策略参数...</span>}
          </div>
          <div className="pf-risk-lever" role="radiogroup" aria-label="交易风险风格拨杆">
            {RISK_PROFILES.map((rp) => {
              const active = riskProfile === rp.id;
              return (
                <button
                  key={rp.id}
                  type="button"
                  id={`btn-risk-${rp.id}`}
                  role="radio"
                  aria-checked={active}
                  disabled={riskChanging}
                  className={`pf-risk-opt ${rp.id} ${active ? 'active' : ''}`}
                  onClick={() => onChangeRiskProfile(rp.id)}
                >
                  <span className="pf-risk-opt-title">
                    {rp.emoji} {rp.label}
                  </span>
                  <span className="pf-risk-opt-sub">{rp.shortDesc}</span>
                </button>
              );
            })}
          </div>
        </div>

        {accountBots.length === 0 ? (
          <div className="pf-strip" style={{ padding: '4px 0 0' }}>
            <span>当前【{accountLabel}】还没有运行中的量化策略。去「自动炒股」选好股票，点一下软件就会全自动帮您买卖。</span>
          </div>
        ) : (
          <div className="pf-quant-grid">
            {accountBots.map((b) => {
              const st = formatBotStatus(b.status);
              const pos = posBySymbol.get(b.symbol.toLowerCase());
              const q = quoteMap.get(b.symbol.toLowerCase());
              const livePx = q && q.price > 0 ? q.price : b.lastPrice || pos?.livePrice || 0;
              const invested = pos ? pos.liveMarketValue : 0;
              const budget = b.allocatedCash > 0 ? b.allocatedCash : Math.max(invested, 100000);
              const fillPct = Math.min(100, Math.round((invested / budget) * 100));
              const isRun = b.status === 'running';
              return (
                <div key={b.id} className={`pf-quant-card ${isRun ? 'running' : ''}`} data-bot-id={b.id}>
                  <div className="pf-quant-head">
                    <button type="button" className="pf-quant-title-btn" onClick={() => onOpenSymbol(b.symbol)}>
                      <span className={`pf-pulse-ring ${isRun ? '' : b.status === 'halted' ? 'halted' : 'paused'}`} />
                      <div style={{ minWidth: 0 }}>
                        <div style={{ fontWeight: 750, fontSize: 14.5, display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                          <span>{b.displayName || formatSymbolName(b.symbol, watchlist)}</span>
                          <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)', fontWeight: 500 }}>
                            {b.symbol}
                          </span>
                        </div>
                        <div style={{ fontSize: 11.5, color: 'var(--text-muted)', marginTop: 2 }}>
                          {formatStrategyName(b.strategyId, b.name)} · {formatBrokerShortName(b.brokerId, brokers)}
                        </div>
                      </div>
                    </button>
                    <span className={`qp-tag ${st.tone}`}>{st.label}</span>
                  </div>

                  {/* Visual Live Metrics */}
                  <div className="pf-quant-metrics">
                    <div>
                      <div className="pf-qm-label">实时现价</div>
                      <div className="pf-qm-val num">
                        {formatPrice(livePx)}
                        {q && Number.isFinite(q.changePct) && (
                          <span className={tone(q.changePct)} style={{ fontSize: 11, marginLeft: 4 }}>
                            {formatPct(q.changePct, 1)}
                          </span>
                        )}
                      </div>
                    </div>
                    <div>
                      <div className="pf-qm-label">本策略盈亏</div>
                      <div className={`pf-qm-val num ${pos ? tone(pos.livePnl) : ''}`}>
                        {pos ? money(pos.livePnl, true) : money(b.realizedPnl || 0, true)}
                      </div>
                    </div>
                    <div>
                      <div className="pf-qm-label">已自动成交</div>
                      <div className="pf-qm-val num">{b.tradesExecuted || 0} 笔</div>
                    </div>
                  </div>

                  {/* Visual Capital Deployment Progress Bar */}
                  <div className="pf-bar-wrap">
                    <div className="pf-bar-meta">
                      <span>
                        已买仓位：<strong>{money(invested)}</strong> / 预算 {money(budget)}
                      </span>
                      <span className="num" style={{ fontWeight: 650 }}>
                        {fillPct}%
                      </span>
                    </div>
                    <div className="pf-bar-track">
                      <div className="pf-bar-fill" style={{ width: `${fillPct}%` }} />
                    </div>
                    {invested <= 0 &&
                      livePx > 0 &&
                      (b.market === 'CN_STOCK' || b.market === 'HK_STOCK') &&
                      budget < livePx * 100 * 1.015 && (
                        <div style={{ marginTop: 4, fontSize: 11, color: 'var(--warn, #d97706)', lineHeight: 1.4 }}>
                          💡 单手约需 {money(Math.ceil(livePx * 100 * 1.015))} · 盘中买点将自动借调空仓标的闲置预算补足 100 股
                        </div>
                      )}
                  </div>

                  {/* Live Signal, Plain-Chinese Reason & Today's Telemetry */}
                  <div className="pf-quant-signal">
                    <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                      <span>
                        <strong>{formatBotSignal(b.lastSignal)}</strong>
                        {b.trailingStopPrice && b.trailingStopPrice > 0 ? ` · 🛡 止损线 ${formatPrice(b.trailingStopPrice)}` : ''}
                      </span>
                      <span style={{ color: 'var(--text-muted)', fontSize: 11 }}>
                        {formatRelativeTime(b.lastRunAt)} · 累计巡检 {b.cyclesRun || 0} 次
                      </span>
                    </div>
                    {(b.lastNoTradeDetail || b.lastReason) && (
                      <div className="pf-bot-why">
                        {b.lastNoTradeDetail || b.lastReason}
                      </div>
                    )}
                    {((b.todayOpenCycles || 0) > 0 || (b.todayErrorCycles || 0) > 0 || (b.todaySkippedCycles || 0) > 0) && (
                      <div className="pf-bot-tele">
                        <span>今日盘中巡检 {b.todayOpenCycles || 0} 次</span>
                        <span>· 观望 {b.todayHoldCycles || 0}</span>
                        <span>· 买点 {b.todayBuySignals || 0}</span>
                        {(b.todaySkippedCycles || 0) > 0 && <span>· 跳过 {b.todaySkippedCycles}</span>}
                        {(b.todayErrorCycles || 0) > 0 && (
                          <span style={{ color: 'var(--danger)', fontWeight: 650 }}>
                            · 报错 {b.todayErrorCycles}
                          </span>
                        )}
                      </div>
                    )}
                    {b.lastError && <div className="pf-bot-err">当前异常：{b.lastError}</div>}
                    {!b.lastError && b.lastIssueReason && b.lastIssueReason !== (b.lastNoTradeDetail || b.lastReason) && (
                      <div className="pf-bot-issue">
                        今日曾记录受阻{b.lastIssueAt ? `（${formatClock(b.lastIssueAt)}）` : ''}：{b.lastIssueReason}
                      </div>
                    )}
                  </div>

                  {/* Direct Per-Script Manual Controls */}
                  <div className="pf-quant-foot">
                    <div className="pf-bot-actions">
                      {isRun ? (
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          disabled={busyKey === b.id}
                          onClick={() => runBusy(b.id, () => onBotAction(b.id, 'pause'))}
                        >
                          暂停
                        </button>
                      ) : (
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm qp-btn-primary"
                          disabled={busyKey === b.id}
                          onClick={() => runBusy(b.id, () => onBotAction(b.id, 'start'))}
                        >
                          继续运行
                        </button>
                      )}
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm"
                        disabled={busyKey === b.id}
                        onClick={() => runBusy(b.id, () => onBotAction(b.id, 'run_once'))}
                      >
                        立即检查
                      </button>
                    </div>
                    <button
                      type="button"
                      className="qp-btn qp-btn-sm qp-btn-danger"
                      disabled={busyKey === b.id}
                      onClick={() => runBusy(b.id, () => onDeleteBot(b.id))}
                    >
                      结束该量化
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* ───────── 3. CLEAN FULL-WIDTH HOLDINGS WITH 1-CLICK SELL ───────── */}
      <section className="pf-card" id="card-my-holdings">
        <div className="pf-card-head">
          <div>
            <h2 className="pf-card-title">
              我的持仓 <span className="pf-count">{enrichedPositions.length} 只</span>
            </h2>
            <div className="pf-card-sub">每只股票可直接一键卖出平仓（自动暂停该股托管，绝不反复买回）</div>
          </div>
          {enrichedPositions.length > 0 && (
            <div className="qp-seg pf-sort">
              <button
                type="button"
                id="btn-sort-value"
                className={`qp-seg-btn ${sortKey === 'value' ? 'active' : ''}`}
                onClick={() => setSortKey('value')}
              >
                按市值
              </button>
              <button
                type="button"
                id="btn-sort-pnl"
                className={`qp-seg-btn ${sortKey === 'pnl' ? 'active' : ''}`}
                onClick={() => setSortKey('pnl')}
              >
                按盈亏
              </button>
            </div>
          )}
        </div>

        {enrichedPositions.length === 0 ? (
          <div style={{ textAlign: 'center', padding: '26px 12px' }}>
            <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 6 }}>
              {isRealMode ? '实盘账户当前空仓，等待策略抓住买点' : '当前暂无持仓'}
            </div>
            <div style={{ fontSize: 13, color: 'var(--text-secondary)', marginBottom: 16 }}>
              去「自动炒股」一键启动全自动策略，或者去「手动买卖」买入第一只股票
            </div>
            <div style={{ display: 'flex', justifyContent: 'center', gap: 10, flexWrap: 'wrap' }}>
              <button type="button" className="qp-btn qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
                🚀 一键自动炒股
              </button>
              <button type="button" className="qp-btn" onClick={() => onJumpTab('terminal')}>
                去手动买卖
              </button>
            </div>
          </div>
        ) : (
          <>
            <div className="pf-list-head-ctrl">
              <span>股票</span>
              <span className="r">持有 / 可卖</span>
              <span className="r">现价 / 成本</span>
              <span className="r">市值 / 占比</span>
              <span className="r">实时盈亏</span>
              <span className="r">手动操作</span>
            </div>

            <div className="pf-list">
              {sortedPositions.map((p) => {
                const key = `${p.brokerId}-${p.symbol}`;
                const color = colorOf.get(key) || PALETTE[0];
                const weight = displayEquity > 0 ? (p.liveMarketValue / displayEquity) * 100 : 0;
                const isQuantManaged = runningBotSymbols.has(p.symbol.toLowerCase());
                const t1Locked = p.market === 'CN_STOCK' && p.availableQty < 100;
                const confirming = confirmPosKey === key;

                return (
                  <div
                    key={key}
                    className="pf-row-ctrl"
                    onClick={() => onOpenSymbol(p.symbol)}
                    title="点击看 K 线走势"
                  >
                    <div className="pf-cell-name">
                      <span className="pf-avatar" style={{ background: color }}>
                        {avatarText(p.displayName)}
                      </span>
                      <div className="pf-name-wrap">
                        <div className="pf-name" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                          <span>{p.displayName}</span>
                          {isQuantManaged && (
                            <span className="qp-tag green" style={{ fontSize: 10.5, padding: '1px 6px' }}>
                              量化托管中
                            </span>
                          )}
                        </div>
                        <div className="pf-code">
                          <span className="mono">{p.symbol}</span>
                          <span className="pf-mkt">{MARKET_LABEL[p.market] || ''}</span>
                        </div>
                      </div>
                    </div>

                    <div className="pf-cell r">
                      <span className="pf-m-label">持有</span>
                      <div className="num pf-strong">{p.quantity.toLocaleString()}</div>
                      {p.market === 'CN_STOCK' && p.availableQty < p.quantity && (
                        <div className="pf-hint">可卖 {p.availableQty.toLocaleString()}</div>
                      )}
                    </div>

                    <div className="pf-cell r">
                      <span className="pf-m-label">现价 / 成本</span>
                      <div className="num pf-strong">{formatPrice(p.livePrice)}</div>
                      <div className="pf-sub num">成本 {formatPrice(p.costPrice)}</div>
                    </div>

                    <div className="pf-cell r">
                      <span className="pf-m-label">市值 / 占比</span>
                      <div className="num pf-strong">{money(p.liveMarketValue)}</div>
                      <div className="pf-weight">
                        <span className="pf-weight-track">
                          <span className="pf-weight-fill" style={{ width: `${Math.min(100, weight)}%`, background: color }} />
                        </span>
                        <span className="num">{weight.toFixed(1)}%</span>
                      </div>
                    </div>

                    <div className="pf-cell r">
                      <span className="pf-m-label">实时盈亏</span>
                      <div className={`num pf-pnl ${tone(p.livePnl)}`}>{money(p.livePnl, true)}</div>
                      <div className={`num pf-sub ${tone(p.livePnl)}`}>{formatPct(p.livePnlPct)}</div>
                    </div>

                    <div className="pf-inline-confirm" onClick={(e) => e.stopPropagation()}>
                      <button
                        type="button"
                        className={`qp-btn qp-btn-sm ${newsSymbol === p.symbol ? 'qp-btn-primary' : ''}`}
                        data-news-symbol={p.symbol}
                        onClick={() => openHoldingNews(p.symbol, p.displayName)}
                      >
                        📰 资讯
                      </button>
                      {t1Locked ? (
                        <span className="qp-tag amber" style={{ fontSize: 11 }}>
                          明日可卖 (T+1)
                        </span>
                      ) : confirming ? (
                        <>
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            disabled={busyKey === key}
                            onClick={() =>
                              runBusy(key, async () => {
                                await onClosePosition({ brokerId: p.brokerId || activeBrokerId, symbol: p.symbol, ratio: 0.5, pauseBot: true });
                                setConfirmPosKey('');
                              })
                            }
                          >
                            卖一半
                          </button>
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm qp-btn-danger armed"
                            disabled={busyKey === key}
                            onClick={() =>
                              runBusy(key, async () => {
                                await onClosePosition({ brokerId: p.brokerId || activeBrokerId, symbol: p.symbol, ratio: 1, pauseBot: true });
                                setConfirmPosKey('');
                              })
                            }
                          >
                            全卖
                          </button>
                          <button type="button" className="qp-btn qp-btn-sm" onClick={() => setConfirmPosKey('')}>
                            取消
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm qp-btn-danger"
                          data-close-symbol={p.symbol}
                          onClick={() => setConfirmPosKey(key)}
                        >
                          卖出平仓
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>

            {newsSymbol && (
              <div
                id="panel-holding-news"
                style={{
                  marginTop: 14,
                  padding: 14,
                  borderRadius: 12,
                  background: 'var(--bg-canvas)',
                  border: '1px solid var(--border-hairline)',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, marginBottom: 10, flexWrap: 'wrap' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <strong style={{ fontSize: 14 }}>📰 {newsName}（{newsSymbol}）最新新闻与公告</strong>
                  </div>
                  <div style={{ display: 'flex', gap: 6 }}>
                    <button
                      type="button"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      onClick={() => onOpenSymbol(newsSymbol)}
                    >
                      看 K 线与更多资讯 →
                    </button>
                    <button type="button" className="qp-btn qp-btn-sm" onClick={() => setNewsSymbol('')}>
                      收起
                    </button>
                  </div>
                </div>
                {newsLoading ? (
                  <div style={{ fontSize: 13, color: 'var(--text-muted)', padding: '10px 0' }}>
                    正在拉取 {newsName} 最新资讯与公告...
                  </div>
                ) : newsItems.length === 0 ? (
                  <div style={{ fontSize: 13, color: 'var(--text-muted)', padding: '10px 0' }}>
                    暂未获取到该标的的新闻，点击「看 K 线与更多资讯」可手动刷新
                  </div>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                    {newsItems.slice(0, 6).map((item) => (
                      <a
                        key={item.id}
                        href={item.url || '#'}
                        target="_blank"
                        rel="noopener noreferrer"
                        onClick={(e) => {
                          if (!item.url) e.preventDefault();
                        }}
                        style={{
                          display: 'flex',
                          justifyContent: 'space-between',
                          alignItems: 'flex-start',
                          gap: 10,
                          padding: '6px 8px',
                          borderRadius: 8,
                          background: 'var(--bg-surface)',
                          border: '1px solid var(--border-hairline)',
                          textDecoration: 'none',
                          color: 'inherit',
                        }}
                      >
                        <div style={{ minWidth: 0 }}>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 2 }}>
                            <span className={`qp-tag ${item.category === '公告' ? 'amber' : item.category === '研报' ? 'blue' : ''}`} style={{ fontSize: 10.5, padding: '1px 5px' }}>
                              {item.category || '资讯'}
                            </span>
                            {item.sentiment === 'positive' && (
                              <span className="qp-tag green" style={{ fontSize: 10.5, padding: '1px 5px' }}>
                                偏利好
                              </span>
                            )}
                            {item.sentiment === 'negative' && (
                              <span className="qp-tag red" style={{ fontSize: 10.5, padding: '1px 5px' }}>
                                偏利空
                              </span>
                            )}
                            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                              {item.source} · {item.timeStr}
                            </span>
                          </div>
                          <div style={{ fontSize: 13, fontWeight: 600, color: 'var(--text-primary)', lineHeight: 1.4 }}>
                            {item.title}
                          </div>
                        </div>
                      </a>
                    ))}
                  </div>
                )}
              </div>
            )}
          </>
        )}
      </section>

      {/* ───────── 5. VISUAL LIVE QUANT & MANUAL ORDERS FEED (PER-ORDER CANCEL / CLOSE) ───────── */}
      <section className="pf-card" id="card-live-orders">
        <div className="pf-card-head">
          <div>
            <h2 className="pf-card-title">
              实时下单与成交记录（{accountLabel}） <span className="pf-count">{accountOrders.length} 笔</span>
            </h2>
            <div className="pf-card-sub">仅展示当前所选账户的委托记录（实盘与模拟盘完全隔离）；每笔挂单可一键撤单，已成交买单可单独平仓</div>
          </div>
          <div className="qp-seg">
            <button
              type="button"
              className={`qp-seg-btn ${orderFilter === 'all' ? 'active' : ''}`}
              onClick={() => setOrderFilter('all')}
            >
              全部
            </button>
            <button
              type="button"
              className={`qp-seg-btn ${orderFilter === 'open' ? 'active' : ''}`}
              onClick={() => setOrderFilter('open')}
            >
              挂单中{openOrderCount > 0 ? ` (${openOrderCount})` : ''}
            </button>
            <button
              type="button"
              className={`qp-seg-btn ${orderFilter === 'quant' ? 'active' : ''}`}
              onClick={() => setOrderFilter('quant')}
            >
              量化自动单
            </button>
          </div>
        </div>

        {filteredOrders.length === 0 ? (
          <div style={{ padding: '14px 4px', fontSize: 13, color: 'var(--text-muted)', textAlign: 'center' }}>
            当前【{accountLabel}】暂无相关委托记录；量化策略下单或手动买卖后，这里会立刻实时显示
          </div>
        ) : (
          <div className="pf-orders-list">
            {filteredOrders.slice(0, 15).map((o) => {
              const st = formatOrderStatus(o.status);
              const upperSt = (o.status || '').toUpperCase();
              const isOpen = upperSt === 'NEW' || upperSt === 'SUBMITTED' || upperSt === 'PARTIAL' || upperSt === 'PENDING';
              const isQuant = Boolean(o.botId || o.strategyId);
              const px = o.avgFillPrice > 0 ? o.avgFillPrice : o.price;
              const held = posBySymbol.get(o.symbol.toLowerCase());
              const canCloseSingleBuy =
                !isOpen &&
                upperSt === 'FILLED' &&
                (o.side || '').toUpperCase() === 'BUY' &&
                held &&
                (held.market !== 'CN_STOCK' ? held.quantity > 0 : held.availableQty >= 100);
              const confirmingOrd = confirmOrderId === o.id;

              return (
                <div key={o.id} className="pf-order-row" data-order-id={o.id}>
                  <div className="pf-order-left">
                    <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                      {formatClock(o.createdAt)}
                    </span>
                    <span className={`qp-tag ${isQuant ? 'blue' : ''}`}>
                      {isQuant ? '🤖 量化自动' : '👤 手动'}
                    </span>
                    <span className={`qp-tag ${(o.side || '').toUpperCase() === 'BUY' ? 'red' : 'green'}`}>
                      {formatOrderSide(o.side)}
                    </span>
                    <strong style={{ fontSize: 13.5 }}>{formatSymbolName(o.symbol, watchlist)}</strong>
                    <span className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                      {o.quantity} 股 @ {formatPrice(px)}
                    </span>
                    {o.reason && (
                      <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>· {o.reason}</span>
                    )}
                  </div>

                  <div className="pf-order-right">
                    <span className="num" style={{ fontSize: 13, fontWeight: 650 }}>
                      {money(o.quantity * px)}
                    </span>
                    <span className={`qp-tag ${st.tone}`}>{st.label}</span>

                    {isOpen && (
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm qp-btn-danger"
                        disabled={busyKey === o.id}
                        onClick={() => runBusy(o.id, () => onCancelOrder(o))}
                      >
                        撤单
                      </button>
                    )}

                    {canCloseSingleBuy &&
                      (confirmingOrd ? (
                        <div className="pf-inline-confirm">
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm qp-btn-danger armed"
                            disabled={busyKey === o.id}
                            onClick={() =>
                              runBusy(o.id, async () => {
                                await onClosePosition({
                                  brokerId: o.brokerId || activeBrokerId,
                                  symbol: o.symbol,
                                  quantity: o.quantity,
                                  pauseBot: true,
                                  reason: `手动平掉单笔委托 (${o.quantity})`,
                                });
                                setConfirmOrderId('');
                              })
                            }
                          >
                            确认平掉这笔
                          </button>
                          <button type="button" className="qp-btn qp-btn-sm" onClick={() => setConfirmOrderId('')}>
                            取消
                          </button>
                        </div>
                      ) : (
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          onClick={() => setConfirmOrderId(o.id)}
                        >
                          平掉这笔
                        </button>
                      ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* ───────── 5. FOLDED ANALYTICS DRAWER (ZERO CLUTTER) ───────── */}
      {(enrichedPositions.length > 0 || equityHistory.length > 1) && (
        <details className="qp-drawer" id="drawer-portfolio-analytics">
          <summary>
            <span>📊 查看资金分布图与完整收益曲线</span>
            <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
          </summary>
          <div className="qp-drawer-body" style={{ display: 'grid', gridTemplateColumns: enrichedPositions.length > 0 ? '260px minmax(0, 1fr)' : '1fr', gap: 18, alignItems: 'center' }}>
            {enrichedPositions.length > 0 && (
              <div>
                <Donut slices={slices} centerTop={`${positionRatio.toFixed(0)}%`} centerBottom="已买股票" />
                <ul className="pf-legend">
                  {slices.map((s) => {
                    const pct = displayEquity > 0 ? (s.value / displayEquity) * 100 : 0;
                    return (
                      <li key={s.key}>
                        <i style={{ background: s.color }} />
                        <span className="pf-legend-name">{s.label}</span>
                        <span className="num pf-legend-pct">{pct.toFixed(1)}%</span>
                      </li>
                    );
                  })}
                </ul>
              </div>
            )}
            <div>
              {equityHistory.length > 1 ? (
                <EquityChart points={equityHistory} theme={theme} height={220} />
              ) : (
                <div style={{ fontSize: 13, color: 'var(--text-muted)', textAlign: 'center', padding: 24 }}>
                  产生多笔交易后，这里会自动绘制完整净值走势图
                </div>
              )}
            </div>
          </div>
        </details>
      )}
    </div>
  );
};
