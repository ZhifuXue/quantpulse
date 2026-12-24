import React, { useState } from 'react';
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

  const quoteMap = new Map(quotes.map((q) => [q.symbol.toLowerCase(), q]));

  // Find connected direct real broker accounts for 1-click switcher
  const realBrokers = brokers.filter(
    (b) => b.id !== 'paper' && b.connected && (b.mode === 'bridge' || b.mode === 'native_win32' || b.mode === 'live' || b.mode === 'testnet' || b.mode === 'live_sync')
  );
  const activeBrokerObj = brokers.find((b) => b.id === activeBrokerId);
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

  const handleRefreshDirectAccount = async () => {
    setRefreshingLive(true);
    try {
      await onSwitchAccount(activeBrokerId);
      onNotify('已从券商接口重新拉取最新真实资金与持仓');
    } finally {
      setRefreshingLive(false);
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
                {rb.meta?.brokerLabel ? `${rb.meta.brokerLabel}实盘` : formatBrokerShortName(rb.id, brokers)}
              </button>
            ))}
          </div>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {isRealMode ? (
            <button
              type="button"
              id="btn-refresh-direct-portfolio"
              className="qp-btn qp-btn-sm"
              disabled={refreshingLive}
              onClick={handleRefreshDirectAccount}
            >
              {refreshingLive ? '同步中...' : '🔄 刷新券商真实持仓'}
            </button>
          ) : (
            <button
              type="button"
              id="btn-go-connect-broker"
              className="qp-btn qp-btn-sm"
              onClick={() => onJumpTab('brokers')}
            >
              ⚡ 直连我的券商接口
            </button>
          )}
          <button
            type="button"
            className="qp-btn qp-btn-sm qp-btn-primary"
            onClick={() => onJumpTab('autopilot')}
          >
            开启全自动交易 →
          </button>
        </div>
      </div>

      {/* Top 4 Crystal-Clear Asset Numbers */}
      <div className="qp-grid-4">
        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>总资产</span>
            <span className={`qp-tag ${isRealMode ? 'green' : 'blue'}`}>
              {isRealMode ? formatBrokerMode(activeBrokerObj?.mode || 'bridge') : '免费模拟盘'}
            </span>
          </div>
          <div className="qp-kpi-val num">{formatMoney(displayEquity, curCurrency)}</div>
          <div className="qp-kpi-foot">
            <span>{isRealMode ? formatBrokerShortName(activeBrokerId, brokers) : '零风险练手，随时直连券商实盘'}</span>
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
            <span>{isRealMode ? '直接从券商接口实时同步' : '行情价格每 3 秒自动刷新'}</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>账上还能买多少（可用资金）</span>
          </div>
          <div className="qp-kpi-val num">{formatMoney(account.cash, curCurrency)}</div>
          <div className="qp-kpi-foot">
            <span>全自动托管中：{runningBots} 个策略</span>
          </div>
        </div>
      </div>

      {/* MAIN HERO CARD: What Stocks I Hold, Exact Price, and Profit/Loss */}
      <div className="qp-card" id="card-my-holdings">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 16.5 }}>我现在持有的股票与盈亏</h2>
            <div className="qp-card-sub">
              {isRealMode
                ? '直接对接券商实盘接口自动同步每只股票的持股数、买入成本、现在最新价和盈亏，策略全自动买卖无需人工操作'
                : '清楚列出每只股票的持股数量、买入成本、现在最新价，以及到底赚了还是亏了多少钱'}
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
              {isRealMode ? '当前实盘账户空仓（等待策略自动抓买点）' : '目前还没有持仓股票'}
            </div>
            <div style={{ fontSize: 13, color: 'var(--text-secondary)', marginBottom: 16 }}>
              {isRealMode
                ? '软件已直连券商实盘接口，去「自动赚钱」选好股票后，软件将 100% 无人值守自动下单买卖'
                : '点下方直连你的券商实盘接口让软件自己全自动托管买卖，或者先用免费模拟盘免费试跑'}
            </div>
            <div style={{ display: 'flex', gap: 10, justifyContent: 'center', flexWrap: 'wrap' }}>
              {!isRealMode && (
                <button
                  type="button"
                  className="qp-btn qp-btn-primary"
                  onClick={() => onJumpTab('brokers')}
                >
                  ⚡ 直连券商实盘接口（全自动买卖）
                </button>
              )}
              <button
                type="button"
                className={isRealMode ? 'qp-btn qp-btn-primary' : 'qp-btn'}
                onClick={() => onJumpTab('autopilot')}
              >
                {isRealMode ? '🚀 立即开启实盘全自动托管' : '去开启自动赚钱（模拟盘免费试）'}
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
                        <div className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                          {p.symbol}
                        </div>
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
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          onClick={() => onOpenSymbol(p.symbol)}
                        >
                          看走势 / 买卖
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Compact Active Auto-Trading Strategies (Slim 1-line strip when empty; full table when running!) */}
      {bots.length === 0 ? (
        <div
          className="qp-card"
          style={{
            padding: '12px 16px',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            flexWrap: 'wrap',
          }}
        >
          <span style={{ fontSize: 13, color: 'var(--text-secondary)' }}>
            全自动托管策略：暂未开启（点右侧按钮选好组合即可无人值守自动低买高卖）
          </span>
          <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onJumpTab('autopilot')}>
            + 开启自动交易
          </button>
        </div>
      ) : (
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>正在全自动托管的策略 ({bots.length})</h2>
              <div className="qp-card-sub">自动盯盘买卖并带止损保护，断线自动后台重连</div>
            </div>
            <button type="button" className="qp-btn qp-btn-sm" onClick={() => onJumpTab('autopilot')}>
              + 添加策略
            </button>
          </div>
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>托管股票</th>
                  <th>直连账户</th>
                  <th>运行状态</th>
                  <th>最新判断</th>
                  <th className="qp-right">已自动成交</th>
                  <th className="qp-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {bots.map((b) => {
                  const st = formatBotStatus(b.status);
                  return (
                    <tr key={b.id}>
                      <td>
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          style={{ padding: '0 8px', height: 26 }}
                          onClick={() => onOpenSymbol(b.symbol)}
                        >
                          <strong>{b.displayName || formatSymbolName(b.symbol, watchlist)}</strong>
                          <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>
                            {b.symbol}
                          </span>
                        </button>
                      </td>
                      <td>
                        <span className={`qp-tag ${b.brokerId === 'paper' ? '' : 'green'}`}>
                          {formatBrokerShortName(b.brokerId, brokers)}
                        </span>
                      </td>
                      <td>
                        <span className={`qp-tag ${st.tone}`}>{st.label}</span>
                      </td>
                      <td style={{ fontSize: 12.5, color: 'var(--text-secondary)', maxWidth: 280 }}>
                        <div>{formatBotSignal(b.lastSignal)}</div>
                        {b.lastError && (
                          <div style={{ fontSize: 11.5, color: 'var(--danger)', marginTop: 2 }}>
                            注意：{b.lastError}
                          </div>
                        )}
                      </td>
                      <td className="qp-right mono">{b.tradesExecuted} 笔</td>
                      <td className="qp-right">
                        <div style={{ display: 'inline-flex', gap: 6 }}>
                          {b.status === 'running' ? (
                            <button
                              type="button"
                              className="qp-btn qp-btn-sm"
                              onClick={() => onBotAction(b.id, 'pause')}
                            >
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
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            onClick={() => onBotAction(b.id, 'run_once')}
                          >
                            立即检查
                          </button>
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            onClick={() => onDeleteBot(b.id)}
                          >
                            移除
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Folded Equity Curve Drawer (keeps home page airy while staying 1 click away!) */}
      {equityHistory.length > 1 && (
        <details className="qp-drawer" open={uiMode === 'pro'}>
          <summary>
            <span>📈 资产走势曲线（实时净值变化）</span>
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
