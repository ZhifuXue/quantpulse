import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import {
  formatBotSignal,
  formatBotStatus,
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
  Position,
  Quote,
  RiskConfig,
  SearchResult,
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
  onHoldingsSynced: (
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
  onHoldingsSynced,
  onOpenSymbol,
  onBotAction,
  onDeleteBot,
  onNotify,
  onJumpTab,
}) => {
  const [showAddForm, setShowAddForm] = useState(false);
  const [switchingBroker, setSwitchingBroker] = useState(false);

  // Quick zero-client real holding entry form (no PC broker software required!)
  const [symQuery, setSymQuery] = useState('');
  const [symSelected, setSymSelected] = useState('');
  const [searchHits, setSearchHits] = useState<SearchResult[]>([]);
  const [qtyInput, setQtyInput] = useState('1000');
  const [costInput, setCostInput] = useState('');
  const [cashInput, setCashInput] = useState('');
  const [savingHolding, setSavingHolding] = useState(false);

  useEffect(() => {
    const q = symQuery.trim();
    if (!q || q === symSelected) {
      setSearchHits([]);
      return;
    }
    const t = window.setTimeout(() => {
      api
        .searchSymbols(q)
        .then((res) => setSearchHits((res.results || []).slice(0, 6)))
        .catch(() => setSearchHits([]));
    }, 180);
    return () => window.clearTimeout(t);
  }, [symQuery, symSelected]);

  const quoteMap = new Map(quotes.map((q) => [q.symbol.toLowerCase(), q]));

  // Find connected real accounts for 1-click switcher
  const realBrokers = brokers.filter(
    (b) => b.id !== 'paper' && (b.mode === 'live_sync' || (b.connected && b.mode !== 'paper'))
  );
  const isRealMode = activeBrokerId !== 'paper';
  const curCurrency = account.currency || 'CNY';

  // Compute live enriched holdings so every single stock ALWAYS shows live price & exact profit/loss
  const enrichedPositions = positions.map((p) => {
    const q = quoteMap.get(p.symbol.toLowerCase());
    const livePx = q && q.price > 0 ? q.price : p.currentPrice > 0 ? p.currentPrice : p.avgCost;
    const cost = p.avgCost > 0 ? p.avgCost : livePx;
    const marketVal = p.quantity * livePx;
    const pnl = (livePx - cost) * p.quantity;
    const pnlPct = cost > 0 ? ((livePx - cost) / cost) * 100 : 0;
    const name = formatSymbolName(p.symbol, watchlist, q?.displayName);
    return {
      ...p,
      displayName: name,
      livePrice: livePx,
      dayChangePct: q?.changePct ?? null,
      liveMarketValue: marketVal,
      livePnl: pnl,
      livePnlPct: pnlPct,
    };
  });

  const liveTotalMV = enrichedPositions.reduce((sum, p) => sum + p.liveMarketValue, 0);
  const liveTotalUnreal = enrichedPositions.reduce((sum, p) => sum + p.livePnl, 0);
  const displayEquity = account.cash + liveTotalMV;
  const totalPnl = liveTotalUnreal + (account.realizedPnl || 0);
  const baseCost =
    account.cash + enrichedPositions.reduce((sum, p) => sum + p.quantity * (p.avgCost || p.livePrice), 0);
  const totalPnlPct = baseCost > 0 ? (totalPnl / baseCost) * 100 : account.todayPnlPct || 0;
  const pnlClass = totalPnl >= 0 ? 'pos' : 'neg';

  const handleSelectAccount = async (bid: string) => {
    if (bid === activeBrokerId) return;
    setSwitchingBroker(true);
    try {
      await onSwitchAccount(bid);
    } finally {
      setSwitchingBroker(false);
    }
  };

  const handleSaveRealHolding = async (e: React.FormEvent) => {
    e.preventDefault();
    const targetBroker = isRealMode ? activeBrokerId : 'ths';
    const rawSym = (symSelected || symQuery).trim();
    const qty = Number(qtyInput);
    const cost = Number(costInput);
    const hasCashEdit = cashInput.trim() !== '' && Number(cashInput) >= 0;

    if (!rawSym && !hasCashEdit) {
      onNotify('请输入股票代码/名称，或者填写可用资金');
      return;
    }
    if (rawSym && (!Number.isFinite(qty) || qty <= 0)) {
      onNotify('请填写正确的持股数量（例如 100、500、1000）');
      return;
    }

    setSavingHolding(true);
    try {
      const res = await api.syncLiveHoldings({
        brokerId: targetBroker,
        updateCash: hasCashEdit,
        cash: hasCashEdit ? Number(cashInput) : undefined,
        replaceAll: false,
        holdings: rawSym ? [{ symbol: rawSym, quantity: qty, avgCost: cost > 0 ? cost : 0 }] : [],
      });
      onHoldingsSynced(targetBroker, res.account, res.positions, res.brokers, res.watchlist);
      setSymQuery('');
      setSymSelected('');
      setCostInput('');
      setCashInput('');
      setShowAddForm(false);
      onNotify('已保存！现在就能在首页实时看到这只股票的最新价和盈亏啦');
    } catch (err: unknown) {
      onNotify(`保存失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setSavingHolding(false);
    }
  };

  const handleRemoveRealHolding = async (sym: string, name: string) => {
    if (!isRealMode) {
      onOpenSymbol(sym);
      return;
    }
    try {
      const res = await api.syncLiveHoldings({
        brokerId: activeBrokerId,
        replaceAll: false,
        holdings: [{ symbol: sym, quantity: 0, avgCost: 0 }],
      });
      onHoldingsSynced(activeBrokerId, res.account, res.positions, res.brokers, res.watchlist);
      onNotify(`已从实仓记录中移除 ${name}`);
    } catch (err: unknown) {
      onNotify(`移除失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const runningBots = bots.filter((b) => b.status === 'running').length;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Clean Account Switcher Bar */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 13, color: 'var(--text-secondary)', fontWeight: 600 }}>当前查看账户：</span>
          <div className="qp-seg">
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
                {rb.meta?.brokerLabel ? `${rb.meta.brokerLabel}实仓` : formatBrokerShortName(rb.id, brokers)}
              </button>
            ))}
          </div>
          {realBrokers.length === 0 && (
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              onClick={() => setShowAddForm(true)}
            >
              + 录入我的真实持仓（免装券商软件）
            </button>
          )}
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <button
            type="button"
            id="btn-open-record-holding"
            className="qp-btn qp-btn-sm"
            onClick={() => setShowAddForm((v) => !v)}
          >
            {showAddForm ? '收起录入' : '+ 录入/改我的真实持仓'}
          </button>
          <button
            type="button"
            className="qp-btn qp-btn-sm qp-btn-primary"
            onClick={() => onJumpTab('autopilot')}
          >
            开启自动赚钱 →
          </button>
        </div>
      </div>

      {/* Top 4 Crystal-Clear Asset Numbers */}
      <div className="qp-grid-4">
        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>总资产</span>
            <span className={`qp-tag ${isRealMode ? 'green' : 'blue'}`}>
              {isRealMode ? '我的实仓' : '免费模拟盘'}
            </span>
          </div>
          <div className="qp-kpi-val num">{formatMoney(displayEquity, curCurrency)}</div>
          <div className="qp-kpi-foot">
            <span>{isRealMode ? formatBrokerShortName(activeBrokerId, brokers) : '零风险练手，随时可切真钱实仓'}</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>一共赚/亏了多少钱</span>
            <span className={`qp-tag ${totalPnl >= 0 ? 'green' : 'red'}`}>
              {totalPnlPct >= 0 ? '+' : ''}{totalPnlPct.toFixed(2)}%
            </span>
          </div>
          <div
            className={`qp-kpi-val num ${pnlClass}`}
            style={{ color: totalPnl >= 0 ? 'var(--positive)' : 'var(--negative)' }}
          >
            {formatMoney(totalPnl, curCurrency, true)}
          </div>
          <div className="qp-kpi-foot num">
            <span>当前持仓浮盈 {formatMoney(liveTotalUnreal, curCurrency, true)}</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>手里股票值多少钱</span>
            <span className="qp-tag">{enrichedPositions.length} 只持仓</span>
          </div>
          <div className="qp-kpi-val num">{formatMoney(liveTotalMV, curCurrency)}</div>
          <div className="qp-kpi-foot">
            <span>行情价格每 3 秒自动刷新</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>账上还能买多少（可用资金）</span>
          </div>
          <div className="qp-kpi-val num">{formatMoney(account.cash, curCurrency)}</div>
          <div className="qp-kpi-foot">
            <span>正在自动盯盘：{runningBots} 个策略</span>
          </div>
        </div>
      </div>

      {/* Inline Zero-Client Real Holding Entry Drawer */}
      {showAddForm && (
        <form
          onSubmit={handleSaveRealHolding}
          className="qp-card"
          style={{ borderColor: 'var(--accent)', background: 'var(--bg-surface)', padding: '16px 18px' }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10, flexWrap: 'wrap', gap: 8 }}>
            <div>
              <strong style={{ fontSize: 14.5 }}>录入我手里的真实股票（不用装任何券商电脑软件）</strong>
              <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 2 }}>
                不管是国投证券还是其他手机 App，填上股票名称、持股数和成本价，软件立刻自动联网算每只股票赚了多少钱！
              </div>
            </div>
            <button type="button" className="qp-btn qp-btn-sm" onClick={() => setShowAddForm(false)}>
              取消
            </button>
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: '1.4fr 0.8fr 0.85fr 1fr auto', gap: 8, alignItems: 'start' }}>
            <div style={{ position: 'relative' }}>
              <input
                className="qp-input"
                value={symQuery}
                onChange={(e) => {
                  setSymQuery(e.target.value);
                  setSymSelected('');
                }}
                placeholder="搜股票名或代码（如 茅台 / 510300）"
              />
              {searchHits.length > 0 && (
                <div
                  style={{
                    position: 'absolute',
                    top: 38,
                    left: 0,
                    right: 0,
                    zIndex: 30,
                    background: 'var(--bg-surface)',
                    border: '1px solid var(--border-strong)',
                    borderRadius: 9,
                    boxShadow: 'var(--shadow-md)',
                    maxHeight: 210,
                    overflowY: 'auto',
                  }}
                >
                  {searchHits.map((r) => (
                    <div
                      key={r.symbol}
                      onClick={() => {
                        setSymSelected(r.symbol);
                        setSymQuery(`${r.name} (${r.symbol})`);
                        setSearchHits([]);
                      }}
                      style={{
                        padding: '8px 10px',
                        cursor: 'pointer',
                        borderBottom: '1px solid var(--border-hairline)',
                        display: 'flex',
                        justifyContent: 'space-between',
                        fontSize: 12.5,
                      }}
                    >
                      <strong>{r.name}</strong>
                      <span className="mono" style={{ color: 'var(--text-muted)' }}>{r.symbol}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
            <input
              className="qp-input num"
              type="number"
              value={qtyInput}
              onChange={(e) => setQtyInput(e.target.value)}
              placeholder="持有股数（如 1000）"
            />
            <input
              className="qp-input num"
              type="number"
              step="0.001"
              value={costInput}
              onChange={(e) => setCostInput(e.target.value)}
              placeholder="买入成本价（元）"
            />
            <input
              className="qp-input num"
              type="number"
              value={cashInput}
              onChange={(e) => setCashInput(e.target.value)}
              placeholder="账上可用资金（选填）"
            />
            <button
              type="submit"
              id="btn-save-real-holding"
              className="qp-btn qp-btn-primary"
              disabled={savingHolding}
              style={{ whiteSpace: 'nowrap' }}
            >
              {savingHolding ? '计算中...' : '保存并算盈亏'}
            </button>
          </div>
        </form>
      )}

      {/* MAIN HERO CARD: What Stocks I Hold, Exact Price, and Profit/Loss */}
      <div className="qp-card" id="card-my-holdings">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 16.5 }}>我现在持有的股票与盈亏</h2>
            <div className="qp-card-sub">
              清楚列出每只股票的持股数量、买入成本、现在最新价，以及到底赚了还是亏了多少钱
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              onClick={() => onJumpTab('terminal')}
            >
              去手动买/卖股票 →
            </button>
          </div>
        </div>

        {enrichedPositions.length === 0 ? (
          <div
            style={{
              padding: '32px 16px',
              textAlign: 'center',
              background: 'var(--bg-canvas)',
              borderRadius: 12,
              border: '1px dashed var(--border-strong)',
            }}
          >
            <div style={{ fontSize: 15, fontWeight: 650, color: 'var(--text-primary)', marginBottom: 6 }}>
              目前还没有持仓股票
            </div>
            <div style={{ fontSize: 13, color: 'var(--text-secondary)', marginBottom: 16 }}>
              你可以把手机券商 App（如国投证券）里现在拿着的股票记进来实时盯盈亏，也可以先用免费模拟盘让软件帮你自动买卖
            </div>
            <div style={{ display: 'flex', gap: 10, justifyContent: 'center', flexWrap: 'wrap' }}>
              <button
                type="button"
                className="qp-btn qp-btn-primary"
                onClick={() => setShowAddForm(true)}
              >
                + 录入我手里持有的股票（不用下券商软件）
              </button>
              <button
                type="button"
                className="qp-btn"
                onClick={() => onJumpTab('autopilot')}
              >
                去开启自动赚钱（模拟盘免费试）
              </button>
            </div>
          </div>
        ) : (
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>股票 / 品种</th>
                  <th className="qp-right">持有数量</th>
                  <th className="qp-right">买入成本价</th>
                  <th className="qp-right">现在最新价</th>
                  <th className="qp-right">最新市值</th>
                  <th className="qp-right">这只股票赚/亏多少</th>
                  <th className="qp-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {enrichedPositions.map((p) => {
                  const isUp = p.livePnl >= 0;
                  const dayUp = (p.dayChangePct ?? 0) >= 0;
                  return (
                    <tr key={`${p.brokerId}-${p.symbol}`}>
                      <td>
                        <div style={{ fontWeight: 700, fontSize: 13.5, color: 'var(--text-primary)' }}>
                          {p.displayName}
                        </div>
                        <button
                          type="button"
                          className="mono"
                          title="点一下复制代码，方便去手机券商 App 粘贴下单"
                          onClick={() => {
                            const bare = p.symbol.replace(/^(sh|sz|hk|us)/i, '');
                            navigator.clipboard?.writeText(bare).catch(() => {});
                            onNotify(`已复制代码 ${bare}（${p.displayName}），去手机券商 App 粘贴即可下单`);
                          }}
                          style={{
                            background: 'none',
                            border: 'none',
                            padding: 0,
                            cursor: 'pointer',
                            fontSize: 11.5,
                            color: 'var(--text-muted)',
                            textDecoration: 'underline dotted',
                          }}
                        >
                          {p.symbol} · 点此复制代码
                        </button>
                      </td>
                      <td className="qp-right mono">
                        <div style={{ fontWeight: 650 }}>{p.quantity.toLocaleString()}</div>
                        {p.market === 'CN_STOCK' && p.availableQty < p.quantity && (
                          <div style={{ fontSize: 11, color: 'var(--amber)' }}>
                            今日可卖 {p.availableQty}
                          </div>
                        )}
                      </td>
                      <td className="qp-right mono">{formatPrice(p.avgCost)}</td>
                      <td className="qp-right mono">
                        <div style={{ fontWeight: 700, fontSize: 13.5 }}>{formatPrice(p.livePrice)}</div>
                        {p.dayChangePct !== null && (
                          <div className={dayUp ? 'pos' : 'neg'} style={{ fontSize: 11.5 }}>
                            今日 {dayUp ? '+' : ''}{p.dayChangePct.toFixed(2)}%
                          </div>
                        )}
                      </td>
                      <td className="qp-right mono" style={{ fontWeight: 600 }}>
                        {formatMoney(p.liveMarketValue, curCurrency)}
                      </td>
                      <td className="qp-right mono">
                        <div className={isUp ? 'pos' : 'neg'} style={{ fontWeight: 750, fontSize: 14 }}>
                          {formatMoney(p.livePnl, curCurrency, true)}
                        </div>
                        <div className={isUp ? 'pos' : 'neg'} style={{ fontSize: 11.5 }}>
                          {isUp ? '+' : ''}{p.livePnlPct.toFixed(2)}%
                        </div>
                      </td>
                      <td className="qp-right">
                        <div style={{ display: 'inline-flex', gap: 6 }}>
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            onClick={() => onOpenSymbol(p.symbol)}
                          >
                            看走势 / 买卖
                          </button>
                          {isRealMode && (
                            <button
                              type="button"
                              className="qp-btn qp-btn-sm"
                              onClick={() => handleRemoveRealHolding(p.symbol, p.displayName)}
                              title="从实仓同步列表删除这条持仓"
                            >
                              删除
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Compact Active Auto-Trading Strategies List (Plain Chinese Only!) */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>正在自动帮我盯盘的策略 ({bots.length})</h2>
            <div className="qp-card-sub">全自动按行情买卖，触发风控自动保护，随时可以点暂停</div>
          </div>
          <button type="button" className="qp-btn qp-btn-sm" onClick={() => onJumpTab('autopilot')}>
            + 添加自动交易策略
          </button>
        </div>

        {bots.length === 0 ? (
          <div style={{ padding: '16px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            还没有开启自动交易。点击右上角「开启自动赚钱」，选几只喜欢的股票点一下就能自动运行。
          </div>
        ) : (
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>盯盘股票</th>
                  <th>使用账户</th>
                  <th>运行状态</th>
                  <th>最新提示</th>
                  <th className="qp-right">已成交次数</th>
                  <th className="qp-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {bots.map((b) => {
                  const st = formatBotStatus(b.status);
                  const symLabel = formatSymbolName(b.symbol, watchlist, b.displayName);
                  return (
                    <tr key={b.id}>
                      <td>
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          style={{ padding: '0 8px' }}
                          onClick={() => onOpenSymbol(b.symbol)}
                        >
                          <strong>{symLabel}</strong>
                          <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>{b.symbol}</span>
                        </button>
                      </td>
                      <td style={{ fontSize: 12.5 }}>{formatBrokerShortName(b.brokerId, brokers)}</td>
                      <td>
                        <span className={`qp-tag ${st.tone}`}>{st.label}</span>
                      </td>
                      <td style={{ maxWidth: 320 }}>
                        <div style={{ fontWeight: 600, fontSize: 12.5 }}>
                          {formatBotSignal(b.lastSignal)}
                          {b.lastPrice > 0 ? (
                            <span className="mono" style={{ color: 'var(--text-muted)', marginLeft: 6 }}>
                              参考价 {formatPrice(b.lastPrice)}
                            </span>
                          ) : null}
                        </div>
                        {(b.lastError || b.lastReason) && (
                          <div
                            style={{
                              fontSize: 11.5,
                              color: b.lastError ? '#dc2626' : 'var(--text-muted)',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {b.lastError || b.lastReason}
                          </div>
                        )}
                      </td>
                      <td className="qp-right mono">{b.tradesExecuted} 笔</td>
                      <td className="qp-right">
                        <div style={{ display: 'inline-flex', gap: 6 }}>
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
                              启动
                            </button>
                          )}
                          <button type="button" className="qp-btn qp-btn-sm qp-btn-danger" onClick={() => onDeleteBot(b.id)}>
                            删除
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Pro Mode Only: Equity Curve (kept hidden in Beginner mode so Home stays spotless!) */}
      {uiMode === 'pro' && (
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title">账户资产走势曲线</h2>
              <div className="qp-card-sub">专业视图：查看历史净值变化与回撤</div>
            </div>
            <button type="button" className="qp-btn qp-btn-sm" onClick={() => onJumpTab('strategies')}>
              打开策略回测实验室 →
            </button>
          </div>
          <EquityChart points={equityHistory} height={220} theme={theme} showBenchmark />
        </div>
      )}
    </div>
  );
};
