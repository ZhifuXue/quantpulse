import React, { useEffect, useMemo, useState } from 'react';
import {
  formatBotSignal,
  formatBotStatus,
  formatBrokerMode,
  formatBrokerShortName,
  formatMoney,
  formatPrice,
  formatSymbolName,
} from '../lib/plainText';
import type {
  AccountSnapshot,
  BotInstance,
  BrokerProfile,
  EquityPoint,
  MarketClass,
  Position,
  Quote,
  RiskConfig,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';

interface Props {
  activeBrokerId: string;
  account: AccountSnapshot;
  positions: Position[];
  equityHistory: EquityPoint[];
  bots: BotInstance[];
  quotes: Quote[];
  watchlist: WatchlistItem[];
  brokers: BrokerProfile[];
  risk: RiskConfig;
  theme: 'light' | 'dark';
  uiMode: 'beginner' | 'pro';
  onSwitchAccount: (brokerId: string) => Promise<void>;
  onHoldingsSynced?: (
    brokerId: string,
    acct: AccountSnapshot,
    positions: Position[],
    brokers: BrokerProfile[],
    watchlist: WatchlistItem[]
  ) => void;
  onOpenSymbol: (symbol: string) => void;
  onBotAction: (id: string, action: 'start' | 'pause' | 'run_once') => Promise<void>;
  onDeleteBot: (id: string) => Promise<void>;
  onNotify: (msg: string) => void;
  onJumpTab: (tab: string) => void;
}

type SortKey = 'value' | 'pnl' | 'day';

// Premium allocation palette (shared by donut slices, legend dots and holding avatars)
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
  // Chinese names → first character; codes / tickers → first 2 meaningful letters
  if (!/^[\x00-\x7F]/.test(name)) return name.slice(0, 1);
  return name.replace(/^(sh|sz|bj|hk|us)\.?/i, '').slice(0, 2).toUpperCase();
}

function formatSyncTime(ts: number): string {
  if (!ts) return '';
  const ms = ts < 1e12 ? ts * 1000 : ts;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('zh-CN', { hour12: false });
}

/** Tiny dependency-free sparkline for the hero card. */
const Sparkline: React.FC<{ points: EquityPoint[] }> = ({ points }) => {
  const W = 260;
  const H = 72;
  const data = points.slice(-160).map((p) => p.equity).filter((v) => Number.isFinite(v));
  if (data.length < 2) {
    return (
      <div className="pf-spark-empty">
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
          <path d={`M0 ${H * 0.62} C ${W * 0.3} ${H * 0.5}, ${W * 0.55} ${H * 0.72}, ${W} ${H * 0.4}`} />
        </svg>
        <span>有交易后这里会画出资产走势</span>
      </div>
    );
  }
  const rawMin = Math.min(...data);
  const rawMax = Math.max(...data);
  // Keep a minimum visible range (≈0.4% of equity) so tiny moves don't look like a crash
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

/** Pure-SVG allocation donut (no chart library). */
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

export const CommandCenter: React.FC<Props> = ({
  activeBrokerId,
  account,
  positions,
  equityHistory,
  bots,
  quotes,
  watchlist,
  brokers,
  theme,
  uiMode,
  onSwitchAccount,
  onOpenSymbol,
  onBotAction,
  onDeleteBot,
  onNotify,
  onJumpTab,
}) => {
  const [switchingBroker, setSwitchingBroker] = useState(false);
  const [refreshingLive, setRefreshingLive] = useState(false);
  const [sortKey, setSortKey] = useState<SortKey>('value');
  const [hideAmounts, setHideAmounts] = useState<boolean>(() => {
    try {
      return localStorage.getItem(PRIVACY_KEY) === '1';
    } catch {
      return false;
    }
  });

  useEffect(() => {
    try {
      localStorage.setItem(PRIVACY_KEY, hideAmounts ? '1' : '0');
    } catch {
      /* ignore */
    }
  }, [hideAmounts]);

  const quoteMap = useMemo(() => new Map(quotes.map((q) => [q.symbol.toLowerCase(), q])), [quotes]);

  // Connected real broker accounts for the 1-click switcher
  const realBrokers = brokers.filter(
    (b) =>
      b.id !== 'paper' &&
      b.connected &&
      (b.mode === 'bridge' || b.mode === 'native_win32' || b.mode === 'live' || b.mode === 'testnet' || b.mode === 'live_sync')
  );
  const activeBrokerObj = brokers.find((b) => b.id === activeBrokerId);
  const isRealMode = activeBrokerId !== 'paper';
  const curCurrency = account.currency || 'CNY';

  // Live-enriched holdings: every stock always shows live price, today's move and exact profit/loss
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

  const liveTotalMV = enrichedPositions.reduce((sum, p) => sum + p.liveMarketValue, 0);
  const liveTotalUnreal = enrichedPositions.reduce((sum, p) => sum + p.livePnl, 0);
  const displayEquity = account.cash + liveTotalMV;
  const totalPnl = liveTotalUnreal + (account.realizedPnl || 0);
  const baseCost =
    account.cash + enrichedPositions.reduce((sum, p) => sum + p.quantity * (p.avgCost || p.livePrice), 0);
  const totalPnlPct = baseCost > 0 ? (totalPnl / baseCost) * 100 : account.todayPnlPct || 0;

  const hasLiveDay = enrichedPositions.some((p) => p.dayChangePct !== null);
  const todayPnl = hasLiveDay ? enrichedPositions.reduce((s, p) => s + p.dayPnl, 0) : account.todayPnl || 0;
  const todayBase = displayEquity - todayPnl;
  const todayPnlPct = hasLiveDay ? (todayBase > 0 ? (todayPnl / todayBase) * 100 : 0) : account.todayPnlPct || 0;

  const positionRatio = displayEquity > 0 ? (liveTotalMV / displayEquity) * 100 : 0;
  const runningBots = bots.filter((b) => b.status === 'running').length;
  const totalTrades = bots.reduce((s, b) => s + (b.tradesExecuted || 0), 0);

  // Stable colour per holding (by market value rank) so avatar, bar and donut slice match
  const byValue = [...enrichedPositions].sort((a, b) => b.liveMarketValue - a.liveMarketValue);
  const colorOf = new Map(byValue.map((p, i) => [`${p.brokerId}-${p.symbol}`, PALETTE[i % PALETTE.length]]));

  const sortedPositions = [...enrichedPositions].sort((a, b) => {
    if (sortKey === 'pnl') return b.livePnl - a.livePnl;
    if (sortKey === 'day') return (b.dayChangePct ?? -999) - (a.dayChangePct ?? -999);
    return b.liveMarketValue - a.liveMarketValue;
  });

  const winners = enrichedPositions.filter((p) => p.livePnl > 0).length;
  const losers = enrichedPositions.filter((p) => p.livePnl < 0).length;
  const best = enrichedPositions.length ? [...enrichedPositions].sort((a, b) => b.livePnlPct - a.livePnlPct)[0] : null;
  const worst = enrichedPositions.length > 1 ? [...enrichedPositions].sort((a, b) => a.livePnlPct - b.livePnlPct)[0] : null;

  // Allocation slices: top 5 holdings + "其他" + cash
  const slices: Slice[] = byValue.slice(0, 5).map((p) => ({
    key: `${p.brokerId}-${p.symbol}`,
    label: p.displayName,
    value: p.liveMarketValue,
    color: colorOf.get(`${p.brokerId}-${p.symbol}`) || PALETTE[0],
  }));
  const others = byValue.slice(5).reduce((s, p) => s + p.liveMarketValue, 0);
  if (others > 0) slices.push({ key: 'others', label: `其他 ${byValue.length - 5} 只`, value: others, color: '#94a3b8' });
  if (account.cash > 0) slices.push({ key: 'cash', label: '可用资金（现金）', value: account.cash, color: CASH_COLOR });

  const money = (v: number, sign = false) => (hideAmounts ? '****' : formatMoney(v, curCurrency, sign));
  const tone = (v: number) => (v > 0 ? 'pos' : v < 0 ? 'neg' : '');
  const heroTone = (v: number) => (v > 0 ? 'pf-up' : v < 0 ? 'pf-down' : '');

  const accountLabel = isRealMode
    ? activeBrokerObj?.meta?.brokerLabel
      ? `${activeBrokerObj.meta.brokerLabel}实盘`
      : formatBrokerShortName(activeBrokerId, brokers)
    : '免费模拟盘';
  const syncTime = formatSyncTime(account.updatedAt);

  const handleSelectAccount = async (bid: string) => {
    if (bid === activeBrokerId) return;
    setSwitchingBroker(true);
    try {
      await onSwitchAccount(bid);
    } finally {
      setSwitchingBroker(false);
    }
  };

  const handleRefreshDirectAccount = async () => {
    setRefreshingLive(true);
    try {
      await onSwitchAccount(activeBrokerId);
      onNotify('已从券商重新拉取最新资金与持仓');
    } finally {
      setRefreshingLive(false);
    }
  };

  return (
    <div className="pf-page">
      {/* ───────── HERO: total assets & P&L at a glance ───────── */}
      <section className="pf-hero" id="card-portfolio-hero">
        <div className="pf-hero-top">
          <div className="pf-hero-acct">
            <div className="qp-seg pf-seg">
              <button
                type="button"
                id="btn-acct-paper"
                className={`qp-seg-btn ${activeBrokerId === 'paper' ? 'active' : ''}`}
                disabled={switchingBroker}
                onClick={() => handleSelectAccount('paper')}
              >
                免费模拟盘
              </button>
              {realBrokers.map((rb) => (
                <button
                  key={rb.id}
                  type="button"
                  id={`btn-acct-${rb.id}`}
                  className={`qp-seg-btn ${activeBrokerId === rb.id ? 'active' : ''}`}
                  disabled={switchingBroker}
                  onClick={() => handleSelectAccount(rb.id)}
                >
                  {rb.meta?.brokerLabel ? `${rb.meta.brokerLabel}实盘` : formatBrokerShortName(rb.id, brokers)}
                </button>
              ))}
            </div>
            {syncTime && (
              <span className="pf-hero-sync">
                <i className="pf-live-dot" />
                {isRealMode ? '券商实时同步' : '行情实时刷新'} · {syncTime}
              </span>
            )}
          </div>
          <div className="pf-hero-actions">
            <button
              type="button"
              id="btn-toggle-privacy"
              className="pf-ghost-btn"
              title={hideAmounts ? '显示金额' : '隐藏金额'}
              onClick={() => setHideAmounts((v) => !v)}
            >
              {hideAmounts ? '👁 显示金额' : '🙈 隐藏金额'}
            </button>
            {isRealMode ? (
              <button
                type="button"
                id="btn-refresh-direct-portfolio"
                className="pf-ghost-btn"
                disabled={refreshingLive}
                onClick={handleRefreshDirectAccount}
              >
                {refreshingLive ? '同步中...' : '🔄 刷新持仓'}
              </button>
            ) : (
              <button
                type="button"
                id="btn-go-connect-broker"
                className="pf-ghost-btn"
                onClick={() => onJumpTab('brokers')}
              >
                ⚡ 连接我的券商
              </button>
            )}
            <button type="button" className="pf-solid-btn" onClick={() => onJumpTab('autopilot')}>
              开启全自动交易 →
            </button>
          </div>
        </div>

        <div className="pf-hero-body">
          <div className="pf-hero-main">
            <div className="pf-hero-label">
              总资产（{curCurrency === 'CNY' ? '元' : curCurrency}）
              <span className="pf-hero-badge">
                {isRealMode ? `${accountLabel} · ${formatBrokerMode(activeBrokerObj?.mode || 'bridge')}` : '免费模拟盘 · 零风险练手'}
              </span>
            </div>
            <div className="pf-hero-equity num">{money(displayEquity)}</div>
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
                <span className="pf-hero-pnl-label">一共赚/亏</span>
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

        <div className="pf-hero-stats">
          <div className="pf-stat">
            <span className="pf-stat-label">股票市值</span>
            <span className="pf-stat-val num">{money(liveTotalMV)}</span>
          </div>
          <div className="pf-stat">
            <span className="pf-stat-label">可用资金</span>
            <span className="pf-stat-val num">{money(account.cash)}</span>
          </div>
          <div className="pf-stat">
            <span className="pf-stat-label">仓位</span>
            <span className="pf-stat-val num">
              {positionRatio.toFixed(1)}%
              <span className="pf-ratio-track">
                <span className="pf-ratio-fill" style={{ width: `${Math.min(100, positionRatio)}%` }} />
              </span>
            </span>
          </div>
          <div className="pf-stat">
            <span className="pf-stat-label">自动托管</span>
            <span className="pf-stat-val">
              {runningBots > 0 ? (
                <>
                  <i className="pf-live-dot" /> {runningBots} 个运行中
                </>
              ) : (
                '未开启'
              )}
              {totalTrades > 0 && <small> · 已成交 {totalTrades} 笔</small>}
            </span>
          </div>
        </div>
      </section>

      {/* ───────── HOLDINGS + ALLOCATION ───────── */}
      {enrichedPositions.length === 0 ? (
        <section className="pf-card pf-empty" id="card-my-holdings">
          <div className="pf-empty-art" aria-hidden="true">
            <svg viewBox="0 0 120 80">
              <rect x="8" y="46" width="14" height="26" rx="3" />
              <rect x="30" y="34" width="14" height="38" rx="3" />
              <rect x="52" y="40" width="14" height="32" rx="3" />
              <rect x="74" y="22" width="14" height="50" rx="3" />
              <rect x="96" y="10" width="14" height="62" rx="3" />
              <path d="M10 40 L38 28 L60 34 L82 16 L108 6" />
            </svg>
          </div>
          <h2 className="pf-empty-title">
            {isRealMode ? '账户目前空仓，等待软件自动找买点' : '还没有持仓，3 步开始赚钱'}
          </h2>
          <p className="pf-empty-sub">
            {isRealMode
              ? '券商已连接。去「自动赚钱」选一个组合，软件会自己盯盘、自己买卖，不用你守着。'
              : '① 连接你的券商（或先用免费模拟盘） ② 选一个自动赚钱组合 ③ 软件自己买卖，这里实时显示每只股票赚了多少'}
          </p>
          <div className="pf-empty-actions">
            {!isRealMode && (
              <button type="button" className="qp-btn qp-btn-primary" onClick={() => onJumpTab('brokers')}>
                ⚡ 连接我的券商
              </button>
            )}
            <button
              type="button"
              className={isRealMode ? 'qp-btn qp-btn-primary' : 'qp-btn'}
              onClick={() => onJumpTab('autopilot')}
            >
              {isRealMode ? '🚀 立即开启全自动交易' : '先用模拟盘免费试试'}
            </button>
          </div>
        </section>
      ) : (
        <div className="pf-main">
          <section className="pf-card pf-holdings" id="card-my-holdings">
            <div className="pf-card-head">
              <div>
                <h2 className="pf-card-title">
                  我的持仓 <span className="pf-count">{enrichedPositions.length} 只</span>
                </h2>
                <div className="pf-card-sub">点任意一行看走势、买入或卖出</div>
              </div>
              <div className="qp-seg pf-sort" role="tablist" aria-label="排序">
                {(
                  [
                    ['value', '按市值'],
                    ['pnl', '按盈亏'],
                    ['day', '按今日涨跌'],
                  ] as [SortKey, string][]
                ).map(([k, label]) => (
                  <button
                    key={k}
                    type="button"
                    id={`btn-sort-${k}`}
                    className={`qp-seg-btn ${sortKey === k ? 'active' : ''}`}
                    onClick={() => setSortKey(k)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            <div className="pf-list-head">
              <span>股票</span>
              <span className="r">持有数量</span>
              <span className="r">成本 → 现价</span>
              <span className="r">今日</span>
              <span className="r">市值 / 占比</span>
              <span className="r">赚/亏</span>
            </div>

            <div className="pf-list">
              {sortedPositions.map((p) => {
                const key = `${p.brokerId}-${p.symbol}`;
                const color = colorOf.get(key) || PALETTE[0];
                const weight = displayEquity > 0 ? (p.liveMarketValue / displayEquity) * 100 : 0;
                const day = p.dayChangePct;
                return (
                  <div
                    key={key}
                    className="pf-row"
                    role="button"
                    tabIndex={0}
                    onClick={() => onOpenSymbol(p.symbol)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        onOpenSymbol(p.symbol);
                      }
                    }}
                    title="点击看走势 / 买卖"
                  >
                    <div className="pf-cell-name">
                      <span className="pf-avatar" style={{ background: color }}>
                        {avatarText(p.displayName)}
                      </span>
                      <div className="pf-name-wrap">
                        <div className="pf-name">{p.displayName}</div>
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
                        <div className="pf-hint">今日可卖 {p.availableQty.toLocaleString()}</div>
                      )}
                    </div>
                    <div className="pf-cell r">
                      <span className="pf-m-label">成本 → 现价</span>
                      <div className="num pf-strong">{formatPrice(p.livePrice)}</div>
                      <div className="pf-sub num">成本 {formatPrice(p.costPrice)}</div>
                    </div>
                    <div className="pf-cell r">
                      <span className="pf-m-label">今日</span>
                      {day !== null ? (
                        <span className={`pf-chip num ${tone(day)}`}>{formatPct(day)}</span>
                      ) : (
                        <span className="pf-sub">--</span>
                      )}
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
                      <span className="pf-m-label">赚/亏</span>
                      <div className={`num pf-pnl ${tone(p.livePnl)}`}>{money(p.livePnl, true)}</div>
                      <div className={`num pf-sub ${tone(p.livePnl)}`}>{formatPct(p.livePnlPct)}</div>
                    </div>
                  </div>
                );
              })}
            </div>

            <div className="pf-list-foot">
              <button type="button" className="qp-btn qp-btn-sm" onClick={() => onJumpTab('terminal')}>
                去手动买/卖股票 →
              </button>
            </div>
          </section>

          <aside className="pf-side">
            <section className="pf-card" id="card-allocation">
              <div className="pf-card-head">
                <h2 className="pf-card-title">钱都放在哪</h2>
              </div>
              <Donut
                slices={slices}
                centerTop={`${positionRatio.toFixed(0)}%`}
                centerBottom="已买股票"
              />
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
            </section>

            <section className="pf-card" id="card-highlights">
              <div className="pf-card-head">
                <h2 className="pf-card-title">持仓表现</h2>
              </div>
              <div className="pf-winloss">
                <div>
                  <span className="pf-wl-num pos num">{winners}</span>
                  <span className="pf-wl-label">只在赚钱</span>
                </div>
                <div>
                  <span className="pf-wl-num neg num">{losers}</span>
                  <span className="pf-wl-label">只在亏钱</span>
                </div>
              </div>
              {best && (
                <button type="button" className="pf-perf" onClick={() => onOpenSymbol(best.symbol)}>
                  <span className="pf-perf-tag">表现最好</span>
                  <span className="pf-perf-name">{best.displayName}</span>
                  <span className={`num ${tone(best.livePnlPct)}`}>{formatPct(best.livePnlPct)}</span>
                </button>
              )}
              {worst && worst.symbol !== best?.symbol && (
                <button type="button" className="pf-perf" onClick={() => onOpenSymbol(worst.symbol)}>
                  <span className="pf-perf-tag">表现最差</span>
                  <span className="pf-perf-name">{worst.displayName}</span>
                  <span className={`num ${tone(worst.livePnlPct)}`}>{formatPct(worst.livePnlPct)}</span>
                </button>
              )}
            </section>
          </aside>
        </div>
      )}

      {/* ───────── AUTO-TRADING STRATEGIES (compact) ───────── */}
      {bots.length === 0 ? (
        <div className="pf-card pf-strip">
          <span>
            <i className="pf-idle-dot" /> 全自动托管：暂未开启（选好组合后软件会自己低买高卖）
          </span>
          <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
            + 开启自动交易
          </button>
        </div>
      ) : (
        <section className="pf-card" id="card-running-bots">
          <div className="pf-card-head">
            <div>
              <h2 className="pf-card-title">
                正在自动交易 <span className="pf-count">{bots.length} 个</span>
              </h2>
              <div className="pf-card-sub">软件自己盯盘买卖，自带止损保护，断线会自动重连</div>
            </div>
            <button type="button" className="qp-btn qp-btn-sm" onClick={() => onJumpTab('autopilot')}>
              + 添加
            </button>
          </div>
          <div className="pf-bots">
            {bots.map((b) => {
              const st = formatBotStatus(b.status);
              return (
                <div key={b.id} className="pf-bot">
                  <button type="button" className="pf-bot-name" onClick={() => onOpenSymbol(b.symbol)}>
                    <strong>{b.displayName || formatSymbolName(b.symbol, watchlist)}</strong>
                    <span className="mono">{b.symbol}</span>
                  </button>
                  <span className={`qp-tag ${b.brokerId === 'paper' ? '' : 'green'}`}>
                    {formatBrokerShortName(b.brokerId, brokers)}
                  </span>
                  <span className={`qp-tag ${st.tone}`}>{st.label}</span>
                  <div className="pf-bot-signal">
                    <div>{formatBotSignal(b.lastSignal)}</div>
                    {b.lastError && <div className="pf-bot-err">注意：{b.lastError}</div>}
                  </div>
                  <span className="pf-bot-trades num">已成交 {b.tradesExecuted} 笔</span>
                  <div className="pf-bot-actions">
                    {b.status === 'running' ? (
                      <button type="button" className="qp-btn qp-btn-sm" onClick={() => onBotAction(b.id, 'pause')}>
                        暂停
                      </button>
                    ) : (
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm qp-btn-primary"
                        onClick={() => onBotAction(b.id, 'start')}
                      >
                        继续
                      </button>
                    )}
                    <button type="button" className="qp-btn qp-btn-sm" onClick={() => onBotAction(b.id, 'run_once')}>
                      立即检查
                    </button>
                    <button type="button" className="qp-btn qp-btn-sm" onClick={() => onDeleteBot(b.id)}>
                      移除
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* Folded full equity curve (1 click away, keeps the home page airy) */}
      {equityHistory.length > 1 && (
        <details className="qp-drawer" open={uiMode === 'pro'}>
          <summary>
            <span>📈 资产走势大图</span>
            <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
          </summary>
          <div className="qp-drawer-body">
            <EquityChart points={equityHistory} theme={theme} height={220} />
          </div>
        </details>
      )}
    </div>
  );
};
