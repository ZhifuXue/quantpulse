import React, { useEffect, useMemo, useRef, useState } from 'react';
import { api, extractElevationError } from '../lib/api';
import {
  formatBrokerShortName,
  formatDataSource,
  formatOrderSide,
  formatOrderStatus,
  formatPrice,
  formatSymbolName,
} from '../lib/plainText';
import type {
  AccountSnapshot,
  Bar,
  BrokerProfile,
  NewsItem,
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
  killSwitchActive?: boolean;
  theme: 'light' | 'dark';
  colorScheme: 'cn_red_up' | 'intl_green_up';
  uiMode?: 'beginner' | 'pro';
  onSelectSymbol: (sym: string) => void;
  onSelectInterval: (iv: string) => void;
  onWatchlistChanged: (wl: WatchlistItem[]) => void;
  onOrderSuccess: (acct?: AccountSnapshot, positions?: Position[]) => void;
  onPrivilegeRequired?: (reason: string, target?: string, autoTrigger?: boolean) => void;
  onNotify: (msg: string) => void;
}

const INTERVALS = [
  { id: '15m', label: '15分' },
  { id: '60m', label: '1小时' },
  { id: '1d', label: '日线' },
  { id: '1w', label: '周线' },
];

export const TradeTerminal: React.FC<Props> = ({
  activeSymbol,
  activeInterval,
  watchlist,
  quotes,
  brokers,
  account,
  positions,
  orders,
  killSwitchActive = false,
  theme,
  colorScheme,
  uiMode = 'beginner',
  onSelectSymbol,
  onSelectInterval,
  onWatchlistChanged,
  onOrderSuccess,
  onPrivilegeRequired,
  onNotify,
}) => {
  const [bars, setBars] = useState<Bar[]>([]);
  const [liveQuote, setLiveQuote] = useState<Quote | null>(null);
  const [showEMA, setShowEMA] = useState(true);
  const [showVWAP, setShowVWAP] = useState(false);

  // Live per-stock news & announcements state
  const [bottomTab, setBottomTab] = useState<'news' | 'orders'>('news');
  const [newsItems, setNewsItems] = useState<NewsItem[]>([]);
  const [newsSource, setNewsSource] = useState('');
  const [newsLoading, setNewsLoading] = useState(false);
  const [newsCategory, setNewsCategory] = useState<string>('全部');
  const newsReqIdRef = useRef<number>(0);

  const [searchText, setSearchText] = useState('');
  const [searchResults, setSearchResults] = useState<SearchResult[]>([]);
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState('600519\n000858\n300750\n601318');

  // Order ticket state (defaults cleanly to currently active account!)
  const [brokerId, setBrokerId] = useState(account.brokerId || 'paper');
  const [side, setSide] = useState<'BUY' | 'SELL'>('BUY');
  const [ordType, setOrdType] = useState<'MARKET' | 'LIMIT'>('MARKET');
  const [qty, setQty] = useState<string>('100');
  const [limitPx, setLimitPx] = useState<string>('');
  const [stopLoss, setStopLoss] = useState<string>('');
  const [takeProfit, setTakeProfit] = useState<string>('');
  const [confirmLiveOrder, setConfirmLiveOrder] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const prevSymbolRef = useRef<string>(activeSymbol);

  useEffect(() => {
    if (account.brokerId) setBrokerId(account.brokerId);
  }, [account.brokerId]);

  // Reset symbol-scoped ticket inputs only when the symbol itself changes (NOT when switching chart interval!)
  useEffect(() => {
    setStopLoss('');
    setTakeProfit('');
    setLiveQuote(null);
    setConfirmLiveOrder(false);
  }, [activeSymbol]);

  const accountOrders = useMemo(
    () => (orders || []).filter((o) => (o.brokerId || 'paper').toLowerCase() === (brokerId || 'paper').toLowerCase()),
    [orders, brokerId]
  );

  useEffect(() => {
    let alive = true;
    const symbolChanged = prevSymbolRef.current !== activeSymbol;
    prevSymbolRef.current = activeSymbol;
    api
      .getKlines(activeSymbol, activeInterval, 220)
      .then((res) => {
        if (!alive) return;
        setBars(res.bars || []);
        setLiveQuote(res.quote || null);
        if (symbolChanged && res.quote && res.quote.price > 0) {
          setLimitPx(res.quote.price.toFixed(res.quote.price < 10 ? 3 : 2));
          if (res.quote.market === 'CN_STOCK') setQty('100');
          else if (res.quote.market === 'CRYPTO') setQty('0.1');
          else if (res.quote.market === 'FOREX') setQty('0.5');
          else setQty('10');
        }
      })
      .catch((e) => onNotify(`拉取行情失败：${e.message}`));
    return () => {
      alive = false;
    };
  }, [activeSymbol, activeInterval]);

  const quoteMap = new Map(quotes.map((q) => [q.symbol.toLowerCase(), q]));
  const currentQuote = quoteMap.get(activeSymbol.toLowerCase()) || liveQuote;
  const activeName = formatSymbolName(activeSymbol, watchlist, currentQuote?.displayName);

  const loadStockNews = (sym: string, nameHint: string) => {
    const reqId = ++newsReqIdRef.current;
    setNewsLoading(true);
    api
      .getStockNews(sym, 18, nameHint)
      .then((res) => {
        if (newsReqIdRef.current !== reqId) return;
        setNewsItems(res.items || []);
        setNewsSource(res.source || '实时财经资讯');
      })
      .catch(() => {
        if (newsReqIdRef.current !== reqId) return;
        setNewsItems([]);
      })
      .finally(() => {
        if (newsReqIdRef.current === reqId) {
          setNewsLoading(false);
        }
      });
  };

  useEffect(() => {
    setNewsCategory('全部');
    loadStockNews(activeSymbol, formatSymbolName(activeSymbol, watchlist));
  }, [activeSymbol]);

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
    }, 200);
    return () => window.clearTimeout(t);
  }, [searchText]);

  const isRealBrokerSelected = (brokerId || 'paper').toLowerCase() !== 'paper';

  const submitOrder = async (dryRun: boolean) => {
    if (killSwitchActive) {
      onNotify('当前处于「紧急全部停止」保护状态，请先解除暂停后再下单');
      return;
    }
    const qtyNum = Number(qty);
    if (!Number.isFinite(qtyNum) || qtyNum <= 0) {
      onNotify('请填写大于 0 的有效委托数量');
      return;
    }
    const limitNum = ordType === 'LIMIT' ? Number(limitPx) : currentQuote?.price || 0;
    if (ordType === 'LIMIT' && (!Number.isFinite(limitNum) || limitNum <= 0)) {
      onNotify('限价单请填写大于 0 的有效委托价格');
      return;
    }
    const slNum = stopLoss.trim() ? Number(stopLoss) : 0;
    const tpNum = takeProfit.trim() ? Number(takeProfit) : 0;
    if ((stopLoss.trim() && (!Number.isFinite(slNum) || slNum <= 0)) || (takeProfit.trim() && (!Number.isFinite(tpNum) || tpNum <= 0))) {
      onNotify('止损价 / 止盈价必须为大于 0 的有效数字');
      return;
    }
    if (!dryRun && isRealBrokerSelected && !confirmLiveOrder) {
      setConfirmLiveOrder(true);
      return;
    }
    setConfirmLiveOrder(false);
    setSubmitting(true);
    try {
      const res = await api.placeOrder({
        brokerId,
        symbol: activeSymbol,
        side,
        type: ordType,
        quantity: qtyNum,
        price: limitNum,
        stopLoss: slNum,
        takeProfit: tpNum,
        reason: dryRun ? '下单前安全检查' : '手动下单',
        dryRun,
      });
      if (dryRun) {
        onNotify(`检查通过：数量 ${res.risk.normalizedQty}，预估手续费约 ${res.risk.estimatedCost.toFixed(2)} 元`);
      } else {
        const sideCN = formatOrderSide(res.order.side);
        const ordSt = (res.order.status || '').toUpperCase();
        if (ordSt === 'FILLED') {
          onNotify(
            `✅ ${sideCN}已成交：${activeName} × ${res.order.quantity}，成交价 ${formatPrice(
              res.order.avgFillPrice || res.order.price || limitNum
            )}`
          );
        } else {
          onNotify(
            `📩 ${sideCN}委托已提交至券商：${activeName} × ${res.order.quantity}（委托价 ${formatPrice(
              res.order.price || limitNum
            )}，可在首页委托记录查看实时成交）`
          );
        }
        onOrderSuccess(res.account, res.positions);
      }
    } catch (e: unknown) {
      const elev = extractElevationError(e);
      if (elev) {
        onPrivilegeRequired?.(elev.reason, elev.target, true);
      }
      onNotify(`下单提醒：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleSubmitImportTHS = async () => {
    const sample = importText.trim();
    if (!sample) return;
    try {
      const res = await api.importTHSBlock(sample);
      onWatchlistChanged(res.watchlist);
      setImportOpen(false);
      onNotify(`已成功添加 ${res.imported} 只自选股`);
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  return (
    <div className="qp-terminal-grid">
      {/* Left: Search + Watchlist */}
      <div className="qp-card" style={{ padding: 12 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
          <span style={{ fontWeight: 700, fontSize: 13.5 }}>我的自选股</span>
          <button
            type="button"
            id="btn-open-batch-import"
            className="qp-btn qp-btn-sm"
            onClick={() => setImportOpen((v) => !v)}
          >
            {importOpen ? '收起' : '批量导入'}
          </button>
        </div>
        {importOpen && (
          <div
            id="panel-batch-import"
            style={{
              marginBottom: 10,
              padding: 8,
              borderRadius: 8,
              background: 'var(--bg-canvas)',
              border: '1px solid var(--border-hairline)',
              display: 'flex',
              flexDirection: 'column',
              gap: 6,
            }}
          >
            <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>粘贴股票代码（每行一个）：</div>
            <textarea
              className="qp-input mono"
              rows={4}
              value={importText}
              onChange={(e) => setImportText(e.target.value)}
              style={{ fontSize: 12, resize: 'vertical' }}
            />
            <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end' }}>
              <button type="button" className="qp-btn qp-btn-sm" onClick={() => setImportOpen(false)}>
                取消
              </button>
              <button type="button" id="btn-confirm-batch-import" className="qp-btn qp-btn-sm qp-btn-primary" onClick={handleSubmitImportTHS}>
                确认导入
              </button>
            </div>
          </div>
        )}
        <div style={{ position: 'relative', marginBottom: 10 }}>
          <input
            className="qp-input"
            placeholder="搜股票名字或代码..."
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
                maxHeight: 260,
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
                    try {
                      const wl = await api.addWatchlist({
                        symbol: r.symbol,
                        name: r.name,
                        market: r.market,
                        source: r.source,
                        directChina: r.directChina,
                      });
                      onWatchlistChanged(wl.watchlist);
                    } catch (e: unknown) {
                      onNotify(`加入自选失败：${e instanceof Error ? e.message : String(e)}`);
                    }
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
                  <div>
                    <div style={{ fontWeight: 600 }}>{r.name}</div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>{r.symbol}</div>
                  </div>
                  <span className="qp-tag green">{formatDataSource(r.source, r.directChina)}</span>
                </div>
              ))}
            </div>
          )}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 560, overflowY: 'auto' }}>
          {watchlist.map((w) => {
            const q = quoteMap.get(w.symbol.toLowerCase());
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
                  <div style={{ fontWeight: 600, fontSize: 13, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {q?.displayName || w.name}
                  </div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                    {w.symbol}
                  </div>
                </div>
                <div className="mono" style={{ textAlign: 'right' }}>
                  <div style={{ fontWeight: 650, fontSize: 13 }}>
                    {q ? formatPrice(q.price) : '--'}
                  </div>
                  <div className={up ? 'pos' : 'neg'} style={{ fontSize: 11.5 }}>
                    {q ? `${up ? '+' : ''}${q.changePct.toFixed(2)}%` : '--'}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* Center: Clean K-Line + Recent Trades (100% Plain Chinese!) */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14, minWidth: 0 }}>
        <div className="qp-card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10, marginBottom: 12 }}>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <h2 className="qp-card-title" style={{ fontSize: 17 }}>{activeName}</h2>
                <span className="qp-tag mono">{activeSymbol}</span>
                {currentQuote?.directChina && <span className="qp-tag green">国内直连行情</span>}
              </div>
              {currentQuote && (
                <div className="mono" style={{ display: 'flex', alignItems: 'baseline', gap: 10, marginTop: 4 }}>
                  <span style={{ fontSize: 22, fontWeight: 700 }}>{formatPrice(currentQuote.price)}</span>
                  <span className={currentQuote.changePct >= 0 ? 'pos' : 'neg'} style={{ fontWeight: 650 }}>
                    {currentQuote.change >= 0 ? '+' : ''}{currentQuote.change.toFixed(2)} ({currentQuote.changePct >= 0 ? '+' : ''}{currentQuote.changePct.toFixed(2)}%)
                  </span>
                </div>
              )}
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <div className="qp-seg">
                {INTERVALS.map((iv) => (
                  <button
                    key={iv.id}
                    type="button"
                    className={`qp-seg-btn ${activeInterval === iv.id ? 'active' : ''}`}
                    onClick={() => onSelectInterval(iv.id)}
                  >
                    {iv.label}
                  </button>
                ))}
              </div>
              {uiMode === 'pro' && (
                <>
                  <button type="button" className={`qp-btn qp-btn-sm ${showEMA ? 'qp-btn-primary' : ''}`} onClick={() => setShowEMA(!showEMA)}>
                    均线
                  </button>
                  <button type="button" className={`qp-btn qp-btn-sm ${showVWAP ? 'qp-btn-primary' : ''}`} onClick={() => setShowVWAP(!showVWAP)}>
                    均价线
                  </button>
                </>
              )}
            </div>
          </div>

          <KLineChart
            bars={bars}
            height={340}
            theme={theme}
            colorScheme={colorScheme}
            showEMA={showEMA}
            showVWAP={showVWAP}
          />
        </div>

        {/* Live Per-Stock News, Announcements & Research Reports + Recent Orders */}
        <div className="qp-card" id="card-stock-news">
          <div className="qp-card-header" style={{ flexWrap: 'wrap', gap: 8 }}>
            <div className="qp-seg">
              <button
                type="button"
                id="tab-terminal-news"
                className={`qp-seg-btn ${bottomTab === 'news' ? 'active' : ''}`}
                onClick={() => setBottomTab('news')}
              >
                📰 {activeName}最新资讯 ({newsItems.length})
              </button>
              <button
                type="button"
                id="tab-terminal-orders"
                className={`qp-seg-btn ${bottomTab === 'orders' ? 'active' : ''}`}
                onClick={() => setBottomTab('orders')}
              >
                📋 最近买卖 ({accountOrders.length})
              </button>
            </div>

            {bottomTab === 'news' ? (
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                {(['全部', '资讯', '公告', '研报', '快讯'] as const).map((cat) => {
                  const count = cat === '全部' ? newsItems.length : newsItems.filter((n) => n.category === cat).length;
                  if (cat !== '全部' && count === 0) return null;
                  return (
                    <button
                      key={cat}
                      type="button"
                      className={`qp-btn qp-btn-sm ${newsCategory === cat ? 'qp-btn-primary' : ''}`}
                      onClick={() => setNewsCategory(cat)}
                    >
                      {cat}
                      {cat !== '全部' ? ` ${count}` : ''}
                    </button>
                  );
                })}
                <button
                  type="button"
                  id="btn-refresh-stock-news"
                  className="qp-btn qp-btn-sm"
                  disabled={newsLoading}
                  onClick={() => loadStockNews(activeSymbol, activeName)}
                >
                  {newsLoading ? '加载中...' : '🔄 刷新'}
                </button>
              </div>
            ) : (
              <span className="qp-card-sub">当前账户持仓 {positions.length} 只</span>
            )}
          </div>

          {bottomTab === 'news' ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {newsSource && (
                <div style={{ fontSize: 11.5, color: 'var(--text-muted)', display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 6 }}>
                  <span>实时直连来源：{newsSource}</span>
                  <span>点击任意标题即可查看原文</span>
                </div>
              )}
              {newsLoading && newsItems.length === 0 ? (
                <div style={{ padding: '22px 10px', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
                  正在拉取 {activeName} 最新新闻、官方公告与机构研报...
                </div>
              ) : (
                (() => {
                  const visibleNews =
                    newsCategory === '全部'
                      ? newsItems
                      : newsItems.filter((n) => n.category === newsCategory);
                  if (visibleNews.length === 0) {
                    return (
                      <div style={{ padding: '22px 10px', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
                        暂时没有更多「{newsCategory}」内容，点击右上角「🔄 刷新」或切换分类查看
                      </div>
                    );
                  }
                  return (
                    <div style={{ display: 'flex', flexDirection: 'column', maxHeight: 360, overflowY: 'auto' }}>
                      {visibleNews.map((item) => {
                        const catTone =
                          item.category === '公告'
                            ? 'amber'
                            : item.category === '研报'
                              ? 'blue'
                              : item.category === '快讯'
                                ? 'green'
                                : '';
                        return (
                          <a
                            key={item.id}
                            href={item.url || '#'}
                            target="_blank"
                            rel="noopener noreferrer"
                            onClick={(e) => {
                              if (!item.url) e.preventDefault();
                            }}
                            style={{
                              display: 'block',
                              padding: '10px 8px',
                              borderBottom: '1px solid var(--border-hairline)',
                              textDecoration: 'none',
                              color: 'inherit',
                              borderRadius: 6,
                              transition: 'background 0.15s ease',
                            }}
                          >
                            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginBottom: 4 }}>
                              <span className={`qp-tag ${catTone}`} style={{ fontSize: 10.5, padding: '1px 6px' }}>
                                {item.category || '资讯'}
                              </span>
                              {item.sentiment === 'positive' && (
                                <span className="qp-tag green" style={{ fontSize: 10.5, padding: '1px 6px' }}>
                                  偏利好
                                </span>
                              )}
                              {item.sentiment === 'negative' && (
                                <span className="qp-tag red" style={{ fontSize: 10.5, padding: '1px 6px' }}>
                                  偏利空
                                </span>
                              )}
                              <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                                {item.source} · {item.timeStr}
                              </span>
                            </div>
                            <div style={{ fontWeight: 650, fontSize: 13.5, lineHeight: 1.45, color: 'var(--text-primary)' }}>
                              {item.title}
                            </div>
                            {item.summary && (
                              <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 3, lineHeight: 1.45 }}>
                                {item.summary}
                              </div>
                            )}
                          </a>
                        );
                      })}
                    </div>
                  );
                })()
              )}
            </div>
          ) : (
            <div className="qp-table-wrap">
              <table className="qp-table">
                <thead>
                  <tr>
                    <th>股票 / 时间</th>
                    <th>买卖</th>
                    <th className="qp-right">数量</th>
                    <th className="qp-right">成交价</th>
                    <th className="qp-right">状态</th>
                  </tr>
                </thead>
                <tbody>
                  {accountOrders.slice(0, 8).map((o) => {
                    const st = formatOrderStatus(o.status);
                    const sideCN = formatOrderSide(o.side);
                    const stockName = formatSymbolName(o.symbol, watchlist);
                    return (
                      <tr key={o.id}>
                        <td>
                          <div style={{ fontWeight: 600, fontSize: 12.5 }}>{stockName}</div>
                          <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                            {formatBrokerShortName(o.brokerId, brokers)} · {new Date(o.createdAt * 1000).toLocaleTimeString()}
                          </div>
                        </td>
                        <td>
                          <span className={`qp-tag ${o.side === 'BUY' ? 'blue' : 'amber'}`}>{sideCN}</span>
                        </td>
                        <td className="qp-right mono">{o.quantity}</td>
                        <td className="qp-right mono">{formatPrice(o.avgFillPrice)}</td>
                        <td className="qp-right">
                          <span className={`qp-tag ${st.tone}`}>{st.label}</span>
                        </td>
                      </tr>
                    );
                  })}
                  {accountOrders.length === 0 && (
                    <tr>
                      <td colSpan={5} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: 18 }}>
                        当前账户还没有买卖记录，可以在右侧直接买入或卖出
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>

      {/* Right: Super Simple Buy / Sell Card */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        <div className="qp-card">
          <div className="qp-card-header">
            <h3 className="qp-card-title">快速买卖</h3>
            <span className="qp-tag green">自带防误买保护</span>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                用哪个账户下单
              </label>
              <select className="qp-select" value={brokerId} onChange={(e) => setBrokerId(e.target.value)}>
                {brokers.map((b) => (
                  <option key={b.id} value={b.id}>
                    {formatBrokerShortName(b.id, brokers)}
                  </option>
                ))}
              </select>
            </div>

            <div className="qp-grid-2">
              <button
                type="button"
                className={`qp-btn ${side === 'BUY' ? 'qp-btn-buy' : ''}`}
                onClick={() => setSide('BUY')}
              >
                买入
              </button>
              <button
                type="button"
                className={`qp-btn ${side === 'SELL' ? 'qp-btn-sell' : ''}`}
                onClick={() => setSide('SELL')}
              >
                卖出
              </button>
            </div>

            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                数量 {currentQuote?.market === 'CN_STOCK' ? '（A股需填 100 股的倍数）' : ''}
              </label>
              <input
                className="qp-input num"
                type="number"
                step="any"
                value={qty}
                onChange={(e) => setQty(e.target.value)}
              />
            </div>

            {/* Advanced Limit / Stop-Loss tucked cleanly inside collapsible */}
            <details open={uiMode === 'pro'} style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
              <summary style={{ cursor: 'pointer', fontWeight: 600, marginBottom: 6 }}>
                更多设置（指定价格 / 止盈止损，选填）
              </summary>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 4 }}>
                <div className="qp-seg" style={{ width: '100%' }}>
                  <button
                    type="button"
                    className={`qp-seg-btn ${ordType === 'MARKET' ? 'active' : ''}`}
                    style={{ flex: 1 }}
                    onClick={() => setOrdType('MARKET')}
                  >
                    按当前价立刻买/卖
                  </button>
                  <button
                    type="button"
                    className={`qp-seg-btn ${ordType === 'LIMIT' ? 'active' : ''}`}
                    style={{ flex: 1 }}
                    onClick={() => setOrdType('LIMIT')}
                  >
                    自己定价格
                  </button>
                </div>

                {ordType === 'LIMIT' && (
                  <input
                    className="qp-input num"
                    type="number"
                    step="0.01"
                    value={limitPx}
                    onChange={(e) => setLimitPx(e.target.value)}
                    placeholder="填写委托价格"
                  />
                )}

                <div className="qp-grid-2">
                  <input
                    className="qp-input num"
                    type="number"
                    step="any"
                    placeholder="跌到多少自动卖"
                    value={stopLoss}
                    onChange={(e) => setStopLoss(e.target.value)}
                  />
                  <input
                    className="qp-input num"
                    type="number"
                    step="any"
                    placeholder="涨到多少自动卖"
                    value={takeProfit}
                    onChange={(e) => setTakeProfit(e.target.value)}
                  />
                </div>
              </div>
            </details>

            {confirmLiveOrder ? (
              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: 10,
                  background: 'var(--danger-soft)',
                  border: '1px solid var(--danger-border)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 8,
                }}
              >
                <div style={{ fontSize: 12, fontWeight: 650, color: 'var(--danger)', lineHeight: 1.5 }}>
                  ⚠️ 确认向实盘账户【{formatBrokerShortName(brokerId, brokers)}】提交：
                  {side === 'BUY' ? '买入' : '卖出'} {activeName} × {qty}？
                </div>
                <div className="qp-grid-2">
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    onClick={() => setConfirmLiveOrder(false)}
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm qp-btn-danger armed"
                    style={{ fontWeight: 700 }}
                    disabled={submitting || killSwitchActive}
                    onClick={() => submitOrder(false)}
                  >
                    {submitting ? '提交中...' : '确认实盘下单'}
                  </button>
                </div>
              </div>
            ) : (
              <button
                type="button"
                className={`qp-btn ${side === 'BUY' ? 'qp-btn-buy' : 'qp-btn-sell'}`}
                style={{ width: '100%', height: 40, fontSize: 14, fontWeight: 700, marginTop: 2 }}
                disabled={submitting || killSwitchActive}
                onClick={() => submitOrder(false)}
              >
                {killSwitchActive
                  ? '已触发紧急暂停（无法下单）'
                  : submitting
                    ? '正在提交...'
                    : side === 'BUY'
                      ? `确认买入 ${activeName}`
                      : `确认卖出 ${activeName}`}
              </button>
            )}
          </div>
        </div>

        {/* Interactive L5 Order Book (五档盘口 + 涨跌停价 + 委比 + 一键点价填单) */}
        {(uiMode === 'pro' ||
          (currentQuote?.asks && currentQuote.asks.length > 0) ||
          (currentQuote?.bids && currentQuote.bids.length > 0)) && (() => {
          const asks = currentQuote?.asks || [];
          const bids = currentQuote?.bids || [];
          const totalBidVol = bids.reduce((s, b) => s + (b.volume || 0), 0);
          const totalAskVol = asks.reduce((s, a) => s + (a.volume || 0), 0);
          const weibi =
            totalBidVol + totalAskVol > 0 ? ((totalBidVol - totalAskVol) / (totalBidVol + totalAskVol)) * 100 : 0;
          const isCN = currentQuote?.market === 'CN_STOCK';
          const code6 = (currentQuote?.symbol || '').slice(-6);
          const limitPct =
            code6.startsWith('300') || code6.startsWith('301') || code6.startsWith('688') || code6.startsWith('689')
              ? 0.2
              : /^(43|83|87|88|92)/.test(code6)
                ? 0.3
                : 0.1;
          const prevC = currentQuote?.prevClose || 0;
          const limitUp = isCN && prevC > 0 ? prevC * (1 + limitPct) : 0;
          const limitDown = isCN && prevC > 0 ? prevC * (1 - limitPct) : 0;
          const pickPrice = (px: number) => {
            if (px <= 0) return;
            setOrdType('LIMIT');
            setLimitPx(px.toFixed(px < 10 ? 3 : 2));
            onNotify(`已将限价填入 ${formatPrice(px)}（点击上方确认下单即可）`);
          };
          return (
            <div className="qp-card" id="card-l5-orderbook">
              <div className="qp-card-header" style={{ marginBottom: 8 }}>
                <div>
                  <h3 className="qp-card-title">实时买卖五档</h3>
                  <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>点任意档位自动填入限价</div>
                </div>
                {totalBidVol + totalAskVol > 0 && (
                  <span className={`qp-tag ${weibi >= 0 ? 'green' : 'red'}`} style={{ fontSize: 11 }}>
                    委比 {weibi >= 0 ? '+' : ''}
                    {weibi.toFixed(1)}%
                  </span>
                )}
              </div>
              {limitUp > 0 && (
                <div
                  className="mono"
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    fontSize: 11.5,
                    padding: '4px 6px',
                    borderRadius: 6,
                    background: 'var(--bg-canvas)',
                    marginBottom: 8,
                  }}
                >
                  <span style={{ cursor: 'pointer' }} onClick={() => pickPrice(limitUp)}>
                    涨停 <strong className="pos">{formatPrice(limitUp)}</strong>
                  </span>
                  <span style={{ cursor: 'pointer' }} onClick={() => pickPrice(limitDown)}>
                    跌停 <strong className="neg">{formatPrice(limitDown)}</strong>
                  </span>
                </div>
              )}
              <div className="mono" style={{ display: 'flex', flexDirection: 'column', gap: 3, fontSize: 12 }}>
                {asks.slice().reverse().map((a, idx) => (
                  <button
                    key={`a${idx}`}
                    type="button"
                    onClick={() => pickPrice(a.price)}
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      padding: '3px 6px',
                      borderRadius: 4,
                      background: 'var(--negative-soft)',
                      border: 'none',
                      cursor: 'pointer',
                      color: 'inherit',
                      font: 'inherit',
                    }}
                  >
                    <span style={{ color: 'var(--text-muted)' }}>卖{asks.length - idx}</span>
                    <span className="neg" style={{ fontWeight: 600 }}>{formatPrice(a.price)}</span>
                    <span>{Math.round(a.volume)}</span>
                  </button>
                ))}
                <div
                  style={{
                    textAlign: 'center',
                    padding: '6px 0',
                    fontWeight: 700,
                    fontSize: 15,
                    borderTop: '1px solid var(--border-hairline)',
                    borderBottom: '1px solid var(--border-hairline)',
                  }}
                >
                  {currentQuote ? formatPrice(currentQuote.price) : '--'}
                </div>
                {bids.map((b, idx) => (
                  <button
                    key={`b${idx}`}
                    type="button"
                    onClick={() => pickPrice(b.price)}
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      padding: '3px 6px',
                      borderRadius: 4,
                      background: 'var(--positive-soft)',
                      border: 'none',
                      cursor: 'pointer',
                      color: 'inherit',
                      font: 'inherit',
                    }}
                  >
                    <span style={{ color: 'var(--text-muted)' }}>买{idx + 1}</span>
                    <span className="pos" style={{ fontWeight: 600 }}>{formatPrice(b.price)}</span>
                    <span>{Math.round(b.volume)}</span>
                  </button>
                ))}
              </div>
            </div>
          );
        })()}
      </div>
    </div>
  );
};
