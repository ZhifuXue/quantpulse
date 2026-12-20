import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import type {
  AccountSnapshot,
  Bar,
  BrokerProfile,
  Order,
  Position,
  Quote,
  SearchResult,
  WatchlistItem,
} from '../types/quant';
import { KLineChart } from './KLineChart';

interface Props {
  activeSymbol: string;
  activeInterval: string;
  watchlist: WatchlistItem[];
  quotes: Quote[];
  brokers: BrokerProfile[];
  account: AccountSnapshot;
  positions: Position[];
  orders: Order[];
  theme: 'light' | 'dark';
  colorScheme: 'cn_red_up' | 'intl_green_up';
  onSelectSymbol: (sym: string) => void;
  onSelectInterval: (iv: string) => void;
  onWatchlistChanged: (wl: WatchlistItem[]) => void;
  onOrderSuccess: (acct?: AccountSnapshot, positions?: Position[]) => void;
  onNotify: (msg: string) => void;
}

const INTERVALS = [
  { id: '5m', label: '5分' },
  { id: '15m', label: '15分' },
  { id: '60m', label: '60分' },
  { id: '4h', label: '4小时' },
  { id: '1d', label: '日线' },
  { id: '1w', label: '周线' },
];

export const TradeTerminal: React.FC<Props> = ({
  activeSymbol,
  activeInterval,
  watchlist,
  quotes,
  brokers,
  positions,
  orders,
  theme,
  colorScheme,
  onSelectSymbol,
  onSelectInterval,
  onWatchlistChanged,
  onOrderSuccess,
  onNotify,
}) => {
  const [bars, setBars] = useState<Bar[]>([]);
  const [liveQuote, setLiveQuote] = useState<Quote | null>(null);
  const [klineSource, setKlineSource] = useState('');
  const [showEMA, setShowEMA] = useState(true);
  const [showVWAP, setShowVWAP] = useState(true);

  const [searchText, setSearchText] = useState('');
  const [searchResults, setSearchResults] = useState<SearchResult[]>([]);

  // Order ticket state
  const [brokerId, setBrokerId] = useState('paper');
  const [side, setSide] = useState<'BUY' | 'SELL'>('BUY');
  const [ordType, setOrdType] = useState<'MARKET' | 'LIMIT'>('MARKET');
  const [qty, setQty] = useState<string>('100');
  const [limitPx, setLimitPx] = useState<string>('');
  const [stopLoss, setStopLoss] = useState<string>('');
  const [takeProfit, setTakeProfit] = useState<string>('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let alive = true;
    api
      .getKlines(activeSymbol, activeInterval, 220)
      .then((res) => {
        if (!alive) return;
        setBars(res.bars || []);
        setLiveQuote(res.quote || null);
        setKlineSource(res.source || '');
        if (res.quote && res.quote.price > 0) {
          setLimitPx(res.quote.price.toFixed(res.quote.price < 10 ? 4 : 2));
          if (res.quote.market === 'CN_STOCK') setQty('100');
          else if (res.quote.market === 'CRYPTO') setQty('0.1');
          else if (res.quote.market === 'FOREX') setQty('0.5');
          else setQty('10');
        }
      })
      .catch((e) => onNotify(`行情拉取失败: ${e.message}`));
    return () => {
      alive = false;
    };
  }, [activeSymbol, activeInterval]);

  useEffect(() => {
    const q = searchText.trim();
    if (!q) {
      setSearchResults([]);
      return;
    }
    const t = window.setTimeout(() => {
      api
        .searchSymbols(q)
        .then((res) => setSearchResults(res.results || []))
        .catch(() => setSearchResults([]));
    }, 220);
    return () => window.clearTimeout(t);
  }, [searchText]);

  const quoteMap = new Map(quotes.map((q) => [q.symbol, q]));
  const currentQuote = quoteMap.get(activeSymbol) || liveQuote;

  const submitOrder = async (dryRun: boolean) => {
    setSubmitting(true);
    try {
      const res = await api.placeOrder({
        brokerId,
        symbol: activeSymbol,
        side,
        type: ordType,
        quantity: Number(qty),
        price: ordType === 'LIMIT' ? Number(limitPx) : currentQuote?.price || 0,
        stopLoss: stopLoss ? Number(stopLoss) : 0,
        takeProfit: takeProfit ? Number(takeProfit) : 0,
        reason: dryRun ? '风控预检' : '实盘终端手动委托',
        dryRun,
      });
      if (dryRun) {
        onNotify(`风控预检通过：规范手数 ${res.risk.normalizedQty}，预估税费 ${res.risk.estimatedCost.toFixed(2)}`);
      } else {
        onNotify(`委托成功 [${res.order.brokerId.toUpperCase()}] ${res.order.side} ${res.order.symbol} × ${res.order.quantity} @ ${res.order.avgFillPrice.toFixed(2)}`);
        onOrderSuccess(res.account, res.positions);
      }
    } catch (e: unknown) {
      onNotify(`风控/委托提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleImportTHS = async () => {
    const sample = window.prompt('粘贴同花顺自选股代码列表 (.blk / .ebk 内容或代码，逗号/换行分隔)：', '600519\n000858\n300750\n601318');
    if (!sample) return;
    try {
      const res = await api.importTHSBlock(sample);
      onWatchlistChanged(res.watchlist);
      onNotify(`已从同花顺清单成功导入 ${res.imported} 只 A 股自选`);
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  return (
    <div style={{ display: 'grid', gridTemplateColumns: '232px 1fr 286px', gap: 14, alignItems: 'start' }}>
      {/* Left: Search + Watchlist */}
      <div className="qp-card" style={{ padding: 12 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
          <span style={{ fontWeight: 650, fontSize: 13 }}>自选股与多市场行情</span>
          <button className="qp-btn qp-btn-sm" onClick={handleImportTHS}>导入同花顺</button>
        </div>
        <div style={{ position: 'relative', marginBottom: 10 }}>
          <input
            className="qp-input"
            placeholder="搜索代码/拼音 (茅台/NVDA/BTC)..."
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
          />
          {searchResults.length > 0 && (
            <div
              style={{
                position: 'absolute',
                top: 38,
                left: 0,
                right: 0,
                zIndex: 20,
                background: 'var(--bg-surface)',
                border: '1px solid var(--border-strong)',
                borderRadius: 10,
                boxShadow: 'var(--shadow-md)',
                maxHeight: 280,
                overflowY: 'auto',
              }}
            >
              {searchResults.map((r) => (
                <div
                  key={r.symbol}
                  onClick={async () => {
                    onSelectSymbol(r.symbol);
                    setSearchText('');
                    setSearchResults([]);
                    const wl = await api.addWatchlist({
                      symbol: r.symbol,
                      name: r.name,
                      market: r.market,
                      source: r.source,
                      directChina: r.directChina,
                    });
                    onWatchlistChanged(wl.watchlist);
                  }}
                  style={{
                    padding: '8px 10px',
                    cursor: 'pointer',
                    borderBottom: '1px solid var(--border-hairline)',
                    display: 'flex',
                    justifyContent: 'space-between',
                    fontSize: 12,
                  }}
                >
                  <div>
                    <div style={{ fontWeight: 600 }}>{r.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>{r.symbol}</div>
                  </div>
                  <span className={`qp-tag ${r.directChina ? 'green' : ''}`}>{r.directChina ? '免翻墙' : r.source}</span>
                </div>
              ))}
            </div>
          )}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 590, overflowY: 'auto' }}>
          {watchlist.map((w) => {
            const q = quoteMap.get(w.symbol);
            const active = w.symbol === activeSymbol;
            const up = (q?.changePct || 0) >= 0;
            return (
              <div
                key={w.symbol}
                onClick={() => onSelectSymbol(w.symbol)}
                style={{
                  padding: '8px 10px',
                  borderRadius: 8,
                  cursor: 'pointer',
                  border: `1px solid ${active ? 'var(--accent-border)' : 'transparent'}`,
                  background: active ? 'var(--accent-soft)' : 'transparent',
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                }}
              >
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 600, fontSize: 12.5, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {q?.displayName || w.name}
                  </div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                    {w.symbol}
                  </div>
                </div>
                <div className="mono" style={{ textAlign: 'right' }}>
                  <div style={{ fontWeight: 650, fontSize: 12.5 }}>
                    {q ? (q.price < 10 ? q.price.toFixed(4) : q.price.toFixed(2)) : '--'}
                  </div>
                  <div className={up ? 'pos' : 'neg'} style={{ fontSize: 11 }}>
                    {q ? `${up ? '+' : ''}${q.changePct.toFixed(2)}%` : '--'}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* Center: High-FPS K-Line + Positions & Orders */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14, minWidth: 0 }}>
        <div className="qp-card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10, marginBottom: 12 }}>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <h2 className="qp-card-title" style={{ fontSize: 16 }}>
                  {currentQuote?.displayName || activeSymbol}
                </h2>
                <span className="qp-tag mono">{activeSymbol}</span>
                {currentQuote?.directChina && <span className="qp-tag green">免翻墙直连 · {klineSource || currentQuote.source}</span>}
              </div>
              {currentQuote && (
                <div className="mono" style={{ display: 'flex', alignItems: 'baseline', gap: 10, marginTop: 4 }}>
                  <span style={{ fontSize: 22, fontWeight: 700 }}>
                    {currentQuote.price < 10 ? currentQuote.price.toFixed(4) : currentQuote.price.toFixed(2)}
                  </span>
                  <span className={currentQuote.changePct >= 0 ? 'pos' : 'neg'} style={{ fontWeight: 650 }}>
                    {currentQuote.change >= 0 ? '+' : ''}{currentQuote.change.toFixed(2)} ({currentQuote.changePct >= 0 ? '+' : ''}{currentQuote.changePct.toFixed(2)}%)
                  </span>
                  <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                    延迟 {currentQuote.latencyMs}ms
                  </span>
                </div>
              )}
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <div className="qp-seg">
                {INTERVALS.map((iv) => (
                  <button
                    key={iv.id}
                    className={`qp-seg-btn ${activeInterval === iv.id ? 'active' : ''}`}
                    onClick={() => onSelectInterval(iv.id)}
                  >
                    {iv.label}
                  </button>
                ))}
              </div>
              <button className={`qp-btn qp-btn-sm ${showEMA ? 'qp-btn-primary' : ''}`} onClick={() => setShowEMA(!showEMA)}>EMA</button>
              <button className={`qp-btn qp-btn-sm ${showVWAP ? 'qp-btn-primary' : ''}`} onClick={() => setShowVWAP(!showVWAP)}>VWAP</button>
            </div>
          </div>

          <KLineChart
            bars={bars}
            height={360}
            theme={theme}
            colorScheme={colorScheme}
            showEMA={showEMA}
            showVWAP={showVWAP}
          />
        </div>

        {/* Open Positions & Recent Orders */}
        <div className="qp-card">
          <div className="qp-card-header">
            <h3 className="qp-card-title">当前持仓 ({positions.length}) 与近期委托 ({orders.length})</h3>
            <span className="qp-card-sub">A股严格执行 T+1 可卖股数校验</span>
          </div>
          {positions.length > 0 && (
            <div className="qp-table-wrap" style={{ marginBottom: 14 }}>
              <table className="qp-table">
                <thead>
                  <tr>
                    <th>标的</th>
                    <th className="qp-right">持仓 / 可卖</th>
                    <th className="qp-right">成本均价</th>
                    <th className="qp-right">最新价</th>
                    <th className="qp-right">浮动盈亏</th>
                  </tr>
                </thead>
                <tbody>
                  {positions.map((p) => (
                    <tr key={`${p.brokerId}-${p.symbol}`}>
                      <td className="mono" style={{ fontWeight: 600 }}>{p.symbol}</td>
                      <td className="qp-right mono">{p.quantity} / {p.availableQty}</td>
                      <td className="qp-right mono">{p.avgCost.toFixed(3)}</td>
                      <td className="qp-right mono">{p.currentPrice.toFixed(3)}</td>
                      <td className={`qp-right mono ${p.unrealizedPnl >= 0 ? 'pos' : 'neg'}`}>
                        {p.unrealizedPnl >= 0 ? '+' : ''}{p.unrealizedPnl.toFixed(2)} ({p.unrealizedPct.toFixed(2)}%)
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>通道 / 标的</th>
                  <th>方向</th>
                  <th className="qp-right">数量</th>
                  <th className="qp-right">成交均价</th>
                  <th className="qp-right">税费</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                {orders.slice(0, 8).map((o) => (
                  <tr key={o.id}>
                    <td className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                      {new Date(o.createdAt * 1000).toLocaleTimeString()}
                    </td>
                    <td className="mono">{o.brokerId.toUpperCase()} · {o.symbol}</td>
                    <td>
                      <span className={`qp-tag ${o.side === 'BUY' ? 'blue' : 'amber'}`}>{o.side}</span>
                    </td>
                    <td className="qp-right mono">{o.quantity}</td>
                    <td className="qp-right mono">{o.avgFillPrice.toFixed(3)}</td>
                    <td className="qp-right mono">{o.commission.toFixed(2)}</td>
                    <td><span className="qp-tag green">{o.status}</span></td>
                  </tr>
                ))}
                {orders.length === 0 && (
                  <tr>
                    <td colSpan={7} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: 16 }}>
                      暂无委托记录，可在右侧下单面板执行风控预检或实盘/模拟交易
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Right: L5 Order Book + Precision Execution Ticket */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {/* Order Ticket */}
        <div className="qp-card">
          <div className="qp-card-header">
            <h3 className="qp-card-title">极速风控下单面板</h3>
            <span className="qp-tag blue">硬风控护航</span>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>执行接口</label>
              <select className="qp-select" value={brokerId} onChange={(e) => setBrokerId(e.target.value)}>
                {brokers.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name} [{b.mode}]
                  </option>
                ))}
              </select>
            </div>

            <div className="qp-grid-2">
              <button
                className={`qp-btn ${side === 'BUY' ? 'qp-btn-buy' : ''}`}
                onClick={() => setSide('BUY')}
              >
                买入 / 做多
              </button>
              <button
                className={`qp-btn ${side === 'SELL' ? 'qp-btn-sell' : ''}`}
                onClick={() => setSide('SELL')}
              >
                卖出 / 做空
              </button>
            </div>

            <div className="qp-seg" style={{ width: '100%' }}>
              <button
                className={`qp-seg-btn ${ordType === 'MARKET' ? 'active' : ''}`}
                style={{ flex: 1 }}
                onClick={() => setOrdType('MARKET')}
              >
                市价极速成交
              </button>
              <button
                className={`qp-seg-btn ${ordType === 'LIMIT' ? 'active' : ''}`}
                style={{ flex: 1 }}
                onClick={() => setOrdType('LIMIT')}
              >
                限价委托
              </button>
            </div>

            {ordType === 'LIMIT' && (
              <div>
                <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>委托限价</label>
                <input className="qp-input num" type="number" step="0.01" value={limitPx} onChange={(e) => setLimitPx(e.target.value)} />
              </div>
            )}

            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                委托数量 {currentQuote?.market === 'CN_STOCK' ? '(A股 100 股整数倍)' : ''}
              </label>
              <input className="qp-input num" type="number" step="any" value={qty} onChange={(e) => setQty(e.target.value)} />
            </div>

            <div className="qp-grid-2">
              <div>
                <label style={{ fontSize: 11.5, color: 'var(--text-muted)', display: 'block', marginBottom: 3 }}>保护止损价 (可选)</label>
                <input className="qp-input num" type="number" step="any" placeholder="自动" value={stopLoss} onChange={(e) => setStopLoss(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11.5, color: 'var(--text-muted)', display: 'block', marginBottom: 3 }}>目标止盈价 (可选)</label>
                <input className="qp-input num" type="number" step="any" placeholder="自动" value={takeProfit} onChange={(e) => setTakeProfit(e.target.value)} />
              </div>
            </div>

            <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
              <button className="qp-btn" style={{ flex: 1 }} disabled={submitting} onClick={() => submitOrder(true)}>
                风控预检
              </button>
              <button
                className={`qp-btn ${side === 'BUY' ? 'qp-btn-buy' : 'qp-btn-sell'}`}
                style={{ flex: 1.5 }}
                disabled={submitting}
                onClick={() => submitOrder(false)}
              >
                {submitting ? '路由中...' : side === 'BUY' ? '确认买入' : '确认卖出'}
              </button>
            </div>
          </div>
        </div>

        {/* L5 Order Book */}
        <div className="qp-card">
          <div className="qp-card-header">
            <h3 className="qp-card-title">实时盘口五档 (L5)</h3>
            <span className="qp-card-sub">{currentQuote?.source || '--'}</span>
          </div>
          <div className="mono" style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12 }}>
            {(currentQuote?.asks || []).slice().reverse().map((a, idx) => (
              <div key={`a${idx}`} style={{ display: 'flex', justifyContent: 'space-between', padding: '2px 4px', borderRadius: 4, background: 'var(--negative-soft)' }}>
                <span style={{ color: 'var(--text-muted)' }}>卖{(currentQuote?.asks?.length || 0) - idx}</span>
                <span className="neg" style={{ fontWeight: 600 }}>{a.price.toFixed(a.price < 10 ? 4 : 2)}</span>
                <span>{Math.round(a.volume)}</span>
              </div>
            ))}
            <div style={{ textAlign: 'center', padding: '6px 0', fontWeight: 700, fontSize: 15, borderTop: '1px solid var(--border-hairline)', borderBottom: '1px solid var(--border-hairline)' }}>
              {currentQuote ? (currentQuote.price < 10 ? currentQuote.price.toFixed(4) : currentQuote.price.toFixed(2)) : '--'}
            </div>
            {(currentQuote?.bids || []).map((b, idx) => (
              <div key={`b${idx}`} style={{ display: 'flex', justifyContent: 'space-between', padding: '2px 4px', borderRadius: 4, background: 'var(--positive-soft)' }}>
                <span style={{ color: 'var(--text-muted)' }}>买{idx + 1}</span>
                <span className="pos" style={{ fontWeight: 600 }}>{b.price.toFixed(b.price < 10 ? 4 : 2)}</span>
                <span>{Math.round(b.volume)}</span>
              </div>
            ))}
            {(!currentQuote?.bids || currentQuote.bids.length === 0) && (
              <div style={{ textAlign: 'center', color: 'var(--text-muted)', fontSize: 11.5, padding: 8 }}>
                当前标的为指数/外汇基准报价，展示最新买卖价差
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
