import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import {
  formatBrokerShortName,
  formatOrderSide,
  formatPrice,
  formatSmartOrderKind,
  formatSymbolName,
} from '../lib/plainText';
import type {
  BrokerProfile,
  Quote,
  SmartOrder,
  SmartOrderKind,
  WatchlistItem,
} from '../types/quant';

interface Props {
  mode: 'smart_orders' | 'webhook';
  watchlist: WatchlistItem[];
  quotes: Quote[];
  brokers: BrokerProfile[];
  defaultBrokerId: string;
  smartOrders: SmartOrder[];
  webhookToken: string;
  onSmartOrdersChanged: (list: SmartOrder[]) => void;
  onWebhookTokenChanged: (tok: string) => void;
  onNotify: (msg: string) => void;
}

const KIND_PRESETS: {
  id: SmartOrderKind;
  icon: string;
  title: string;
  sub: string;
}[] = [
  { id: 'PRICE_ABOVE', icon: '📈', title: '涨破价格触发', sub: '突破关键压力位自动买/卖' },
  { id: 'PRICE_BELOW', icon: '📉', title: '跌破价格触发', sub: '回踩支撑低吸或跌破止损' },
  { id: 'TRAILING_TP', icon: '🛡️', title: '创高回落止盈', sub: '涨不停一直拿，高点回撤 N% 自动卖' },
  { id: 'TRAILING_REBOUND', icon: '🎯', title: '创低反弹抄底', sub: '跌完止跌反弹 N% 自动抄底' },
  { id: 'GRID', icon: '📊', title: '自动网格交易', sub: '震荡区间自动低吸高抛循环赚差价' },
  { id: 'TWAP', icon: '🏛️', title: '机构拆单 TWAP', sub: '大单按时间均匀拆批减少滑点' },
  { id: 'SCHEDULED', icon: '⏰', title: '定时尾盘委托', sub: '例如 14:55 自动买入或卖出' },
];

export const SmartOrdersStudio: React.FC<Props> = ({
  mode,
  watchlist,
  quotes,
  brokers,
  defaultBrokerId,
  smartOrders,
  webhookToken,
  onSmartOrdersChanged,
  onWebhookTokenChanged,
  onNotify,
}) => {
  const [kind, setKind] = useState<SmartOrderKind>('GRID');
  const [symbol, setSymbol] = useState<string>(watchlist[0]?.symbol || 'sh600519');
  const [brokerId, setBrokerId] = useState<string>(defaultBrokerId || 'paper');
  const [side, setSide] = useState<'BUY' | 'SELL'>('BUY');
  const [quantity, setQuantity] = useState<string>('100');
  const [triggerPrice, setTriggerPrice] = useState<string>('');
  const [trailPct, setTrailPct] = useState<string>('2.0');
  const [lowerPrice, setLowerPrice] = useState<string>('');
  const [upperPrice, setUpperPrice] = useState<string>('');
  const [gridCount, setGridCount] = useState<string>('8');
  const [slices, setSlices] = useState<string>('5');
  const [intervalSec, setIntervalSec] = useState<string>('30');
  const [scheduleTime, setScheduleTime] = useState<string>('14:55');
  const [busy, setBusy] = useState(false);

  // Webhook panel state
  const [whTesting, setWhTesting] = useState(false);
  const [whLastResult, setWhLastResult] = useState('');

  useEffect(() => {
    if (defaultBrokerId) setBrokerId(defaultBrokerId);
  }, [defaultBrokerId]);

  const quoteMap = useMemo(() => new Map(quotes.map((q) => [q.symbol.toLowerCase(), q])), [quotes]);
  const liveQuote = quoteMap.get(symbol.toLowerCase());
  const curPrice = liveQuote?.price || 0;

  useEffect(() => {
    if (curPrice > 0) {
      const dec = curPrice < 10 ? 3 : 2;
      setTriggerPrice((curPrice * (kind === 'PRICE_BELOW' ? 0.98 : 1.02)).toFixed(dec));
      setLowerPrice((curPrice * 0.92).toFixed(dec));
      setUpperPrice((curPrice * 1.08).toFixed(dec));
      if (liveQuote?.market === 'CN_STOCK') setQuantity('100');
      else if (liveQuote?.market === 'CRYPTO') setQuantity('0.05');
      else if (liveQuote?.market === 'FOREX') setQuantity('0.2');
      else setQuantity('10');
    }
  }, [symbol, kind, curPrice > 0]);

  useEffect(() => {
    if (kind === 'TRAILING_TP') setSide('SELL');
    else if (kind === 'TRAILING_REBOUND') setSide('BUY');
  }, [kind]);

  const handleCreate = async () => {
    setBusy(true);
    try {
      const payload: Partial<SmartOrder> = {
        brokerId,
        symbol,
        displayName: formatSymbolName(symbol, watchlist, liveQuote?.displayName),
        kind,
        side,
        quantity: Number(quantity) || 0,
        triggerPrice: Number(triggerPrice) || 0,
        trailPct: Number(trailPct) || 0,
        lowerPrice: Number(lowerPrice) || 0,
        upperPrice: Number(upperPrice) || 0,
        gridCount: Number(gridCount) || 8,
        slices: Number(slices) || 5,
        intervalSec: Number(intervalSec) || 30,
        scheduleTime,
      };
      const res = await api.createSmartOrder(payload);
      onSmartOrdersChanged(res.smartOrders || []);
      onNotify(`✅ 已开启「${res.smartOrder.name}」，后台将每 2 秒自动盯盘执行`);
    } catch (e: unknown) {
      onNotify(`创建失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
    }
  };

  const handleToggle = async (so: SmartOrder) => {
    try {
      const act = so.status === 'active' ? 'pause' : 'resume';
      const res = await api.smartOrderAction(so.id, act);
      onSmartOrdersChanged(res.smartOrders || []);
      onNotify(act === 'pause' ? `已暂停「${so.name}」` : `已恢复运行「${so.name}」`);
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  const handleDelete = async (id: string) => {
    try {
      const res = await api.deleteSmartOrder(id);
      onSmartOrdersChanged(res.smartOrders || []);
      onNotify('已删除该条智能条件单');
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  const tvSampleJson = useMemo(() => {
    return JSON.stringify(
      {
        token: webhookToken || '<您的本地Webhook密钥>',
        brokerId: brokerId || 'paper',
        symbol: symbol || 'sh600519',
        action: 'buy',
        quantity: Number(quantity) || 100,
        type: 'MARKET',
        comment: 'TradingView突破信号',
      },
      null,
      2
    );
  }, [webhookToken, brokerId, symbol, quantity]);

  const handleCopy = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      onNotify(`已复制${label}`);
    } catch {
      onNotify(`请手动选中复制${label}`);
    }
  };

  const handleRotateToken = async () => {
    try {
      const res = await api.rotateWebhookToken();
      onWebhookTokenChanged(res.webhookToken);
      onNotify('已重新生成 Webhook 安全密钥（旧密钥立即失效）');
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  const handleTestWebhook = async () => {
    setWhTesting(true);
    setWhLastResult('');
    try {
      const res = await api.sendWebhookSignal(
        {
          brokerId: 'paper',
          symbol: symbol || 'sh600519',
          action: 'buy',
          quantity: liveQuote?.market === 'CN_STOCK' || !liveQuote ? 100 : Number(quantity) || 1,
          type: 'MARKET',
          dryRun: true,
          comment: '页面一键连通演练',
        },
        webhookToken
      );
      const msg = `✅ 外部信号接口校验通过！（单号 ${res.order?.id || 'DRY-RUN-OK'}，未实际扣款）`;
      setWhLastResult(msg);
      onNotify(msg);
    } catch (e: unknown) {
      const msg = `测试未通过：${e instanceof Error ? e.message : String(e)}`;
      setWhLastResult(msg);
      onNotify(msg);
    } finally {
      setWhTesting(false);
    }
  };

  if (mode === 'webhook') {
    return (
      <div className="qp-card" id="card-webhook-studio" style={{ padding: '20px 24px', display: 'flex', flexDirection: 'column', gap: 16 }}>
        <div className="qp-card-header" style={{ marginBottom: 0 }}>
          <div>
            <h3 className="qp-card-title">🔗 TradingView / 通达信 / 外部量化信号自动下单</h3>
            <div className="qp-card-sub">
              把 TradingView 指标警报、通达信预警或自有 Python 策略信号发到本机接口，经过风控守卫后自动向 A股 / 黄金外汇 / 美股 / 币圈下单
            </div>
          </div>
          <span className="qp-tag green">全程过风控守卫</span>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
          <div style={{ padding: 12, borderRadius: 10, background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)' }}>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>本机接收地址（POST JSON）</div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <code className="mono" style={{ fontSize: 12.5, flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                http://127.0.0.1:18890/api/webhook/signal
              </code>
              <button
                type="button"
                className="qp-btn qp-btn-sm"
                onClick={() => handleCopy('http://127.0.0.1:18890/api/webhook/signal', '接收地址')}
              >
                复制
              </button>
            </div>
          </div>

          <div style={{ padding: 12, borderRadius: 10, background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)' }}>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>本机专属安全密钥（防误触发）</div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <code id="webhook-token-value" className="mono" style={{ fontSize: 12.5, flex: 1, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                {webhookToken || '生成中...'}
              </code>
              <button type="button" className="qp-btn qp-btn-sm" onClick={() => handleCopy(webhookToken, '安全密钥')}>
                复制
              </button>
              <button type="button" className="qp-btn qp-btn-sm" onClick={handleRotateToken}>
                重置
              </button>
            </div>
          </div>
        </div>

        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
            <span style={{ fontSize: 12.5, fontWeight: 600 }}>直接可用的 TradingView / 外部 JSON 信号模板（支持 buy / sell / close）</span>
            <button type="button" className="qp-btn qp-btn-sm" onClick={() => handleCopy(tvSampleJson, 'JSON 模板')}>
              📋 复制 JSON 模板
            </button>
          </div>
          <pre
            className="mono"
            style={{
              margin: 0,
              padding: '12px 14px',
              borderRadius: 10,
              background: 'var(--bg-canvas)',
              border: '1px solid var(--border-hairline)',
              fontSize: 12,
              lineHeight: 1.55,
              overflowX: 'auto',
            }}
          >
            {tvSampleJson}
          </pre>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <button
            type="button"
            id="btn-test-webhook-signal"
            className="qp-btn qp-btn-primary"
            disabled={whTesting}
            onClick={handleTestWebhook}
          >
            {whTesting ? '正在演练...' : '⚡ 一键发送模拟演练信号（不扣款）'}
          </button>
          <span style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
            支持请求头 <code className="mono">X-QP-Token</code> 或 JSON 内 <code className="mono">token</code> 鉴权；公网 TradingView 警报可配合 Cloudflare Tunnel / frp 转发至 18890 端口
          </span>
        </div>
        {whLastResult && (
          <div style={{ fontSize: 13, fontWeight: 600, color: whLastResult.startsWith('✅') ? 'var(--emerald)' : 'var(--danger)' }}>
            {whLastResult}
          </div>
        )}
      </div>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Creator Card */}
      <div className="qp-card" id="card-smart-orders-studio" style={{ padding: '20px 24px', display: 'flex', flexDirection: 'column', gap: 16 }}>
        <div className="qp-card-header" style={{ marginBottom: 0 }}>
          <div>
            <h3 className="qp-card-title">⚡ 智能条件单 · 自动网格 · 机构拆单 TWAP</h3>
            <div className="qp-card-sub">
              对标 QMT / 同花顺超级条件单 / Pionex 网格：选一种玩法，后台全天候自动盯盘触发并严守风控
            </div>
          </div>
          <span className="qp-tag blue">全市场通用</span>
        </div>

        {/* Preset Picker */}
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(185px, 1fr))', gap: 8 }}>
          {KIND_PRESETS.map((p) => {
            const active = kind === p.id;
            return (
              <button
                key={p.id}
                type="button"
                data-smart-kind={p.id}
                onClick={() => setKind(p.id)}
                style={{
                  textAlign: 'left',
                  padding: '10px 12px',
                  borderRadius: 10,
                  border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                  background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                  cursor: 'pointer',
                  color: 'var(--text-primary)',
                }}
              >
                <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 2 }}>
                  {p.icon} {p.title}
                </div>
                <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.4 }}>{p.sub}</div>
              </button>
            );
          })}
        </div>

        {/* Clean Dynamic Form */}
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(175px, 1fr))', gap: 12, padding: 14, borderRadius: 12, background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)' }}>
          <div>
            <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>标的品种</label>
            <select className="qp-select" value={symbol} onChange={(e) => setSymbol(e.target.value)}>
              {watchlist.map((w) => (
                <option key={w.symbol} value={w.symbol}>
                  {w.name} ({w.symbol})
                </option>
              ))}
            </select>
            {curPrice > 0 && (
              <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 3 }}>
                当前实时价：<strong className="num">{formatPrice(curPrice)}</strong>
              </div>
            )}
          </div>

          <div>
            <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>执行账户</label>
            <select className="qp-select" value={brokerId} onChange={(e) => setBrokerId(e.target.value)}>
              {brokers.map((b) => (
                <option key={b.id} value={b.id}>
                  {formatBrokerShortName(b.id, brokers)}
                </option>
              ))}
            </select>
          </div>

          {kind !== 'GRID' && kind !== 'TRAILING_TP' && kind !== 'TRAILING_REBOUND' && (
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>买卖方向</label>
              <div className="qp-seg" style={{ width: '100%' }}>
                <button type="button" className={`qp-seg-btn ${side === 'BUY' ? 'active' : ''}`} style={{ flex: 1 }} onClick={() => setSide('BUY')}>
                  买入
                </button>
                <button type="button" className={`qp-seg-btn ${side === 'SELL' ? 'active' : ''}`} style={{ flex: 1 }} onClick={() => setSide('SELL')}>
                  卖出
                </button>
              </div>
            </div>
          )}

          <div>
            <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
              {kind === 'TWAP' ? '拆单总数量' : kind === 'GRID' ? '每格买卖数量' : '触发委托数量'}
            </label>
            <input className="qp-input num" type="number" step="any" value={quantity} onChange={(e) => setQuantity(e.target.value)} />
          </div>

          {(kind === 'PRICE_ABOVE' || kind === 'PRICE_BELOW') && (
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                {kind === 'PRICE_ABOVE' ? '涨破触发价' : '跌破触发价'}
              </label>
              <input className="qp-input num" type="number" step="any" value={triggerPrice} onChange={(e) => setTriggerPrice(e.target.value)} />
            </div>
          )}

          {(kind === 'TRAILING_TP' || kind === 'TRAILING_REBOUND') && (
            <>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                  {kind === 'TRAILING_TP' ? '高点回撤比例 (%)' : '低点反弹比例 (%)'}
                </label>
                <input className="qp-input num" type="number" step="0.1" value={trailPct} onChange={(e) => setTrailPct(e.target.value)} />
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                  启动激活价（留空立即盯盘）
                </label>
                <input className="qp-input num" type="number" step="any" value={triggerPrice} onChange={(e) => setTriggerPrice(e.target.value)} placeholder="选填" />
              </div>
            </>
          )}

          {kind === 'GRID' && (
            <>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>网格下限价</label>
                <input className="qp-input num" type="number" step="any" value={lowerPrice} onChange={(e) => setLowerPrice(e.target.value)} />
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>网格上限价</label>
                <input className="qp-input num" type="number" step="any" value={upperPrice} onChange={(e) => setUpperPrice(e.target.value)} />
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>网格格数（2~60格）</label>
                <input className="qp-input num" type="number" min={2} max={60} value={gridCount} onChange={(e) => setGridCount(e.target.value)} />
              </div>
            </>
          )}

          {kind === 'TWAP' && (
            <>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>拆分批数</label>
                <input className="qp-input num" type="number" min={2} max={100} value={slices} onChange={(e) => setSlices(e.target.value)} />
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>每批间隔（秒）</label>
                <input className="qp-input num" type="number" min={5} value={intervalSec} onChange={(e) => setIntervalSec(e.target.value)} />
              </div>
            </>
          )}

          {kind === 'SCHEDULED' && (
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>触发时间（北京时间 HH:MM）</label>
              <input className="qp-input mono" value={scheduleTime} onChange={(e) => setScheduleTime(e.target.value)} placeholder="14:55" />
            </div>
          )}
        </div>

        <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
          <button
            type="button"
            id="btn-create-smart-order"
            className="qp-btn qp-btn-primary"
            style={{ height: 40, padding: '0 24px', fontWeight: 700 }}
            disabled={busy}
            onClick={handleCreate}
          >
            {busy ? '正在创建...' : `✅ 启动【${formatSmartOrderKind(kind)}】`}
          </button>
        </div>
      </div>

      {/* Active & Historical Smart Orders Table */}
      <div className="qp-card">
        <div className="qp-card-header">
          <h3 className="qp-card-title">正在盯盘的智能条件单 ({smartOrders.length})</h3>
          <span className="qp-card-sub">重启软件后自动恢复，随时可一键暂停或删除</span>
        </div>
        <div className="qp-table-wrap">
          <table className="qp-table">
            <thead>
              <tr>
                <th>标的 / 规则</th>
                <th>账户</th>
                <th>参数摘要</th>
                <th className="qp-right">状态 / 进度</th>
                <th className="qp-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {smartOrders.map((so) => (
                <tr key={so.id}>
                  <td>
                    <div style={{ fontWeight: 700, fontSize: 13 }}>
                      {so.displayName || formatSymbolName(so.symbol, watchlist)}
                      <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)', marginLeft: 6 }}>
                        {so.symbol}
                      </span>
                    </div>
                    <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
                      {formatSmartOrderKind(so.kind)} · {so.kind === 'GRID' ? '自动高抛低吸' : `${formatOrderSide(so.side)} ${so.quantity}`}
                    </div>
                  </td>
                  <td style={{ fontSize: 12 }}>{formatBrokerShortName(so.brokerId, brokers)}</td>
                  <td style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    {so.kind === 'GRID' && `区间 ${so.lowerPrice}~${so.upperPrice} · ${so.gridCount} 格`}
                    {(so.kind === 'PRICE_ABOVE' || so.kind === 'PRICE_BELOW') && `触发价 ${so.triggerPrice}`}
                    {(so.kind === 'TRAILING_TP' || so.kind === 'TRAILING_REBOUND') && `回撤/反弹 ${so.trailPct}%${so.peakPrice ? `（极值 ${formatPrice(so.peakPrice)}）` : ''}`}
                    {so.kind === 'TWAP' && `第 ${so.executedSlices || 0}/${so.slices || 0} 批 · 每 ${so.intervalSec}s`}
                    {so.kind === 'SCHEDULED' && `定时 ${so.scheduleTime}`}
                    {so.lastNote && <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 2 }}>{so.lastNote}</div>}
                  </td>
                  <td className="qp-right">
                    <span
                      className={`qp-tag ${
                        so.status === 'active' ? 'green' : so.status === 'completed' ? 'blue' : 'amber'
                      }`}
                    >
                      {so.status === 'active'
                        ? `盯盘中 (${so.triggeredCount}次)`
                        : so.status === 'completed'
                          ? '已完成'
                          : '已暂停'}
                    </span>
                  </td>
                  <td className="qp-right" style={{ whiteSpace: 'nowrap' }}>
                    {so.status !== 'completed' && (
                      <button type="button" className="qp-btn qp-btn-sm" style={{ marginRight: 6 }} onClick={() => handleToggle(so)}>
                        {so.status === 'active' ? '暂停' : '继续'}
                      </button>
                    )}
                    <button type="button" className="qp-btn qp-btn-sm" onClick={() => handleDelete(so.id)}>
                      删除
                    </button>
                  </td>
                </tr>
              ))}
              {smartOrders.length === 0 && (
                <tr>
                  <td colSpan={5} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: 20 }}>
                    暂无智能条件单，请在上方选择网格交易、移动止盈或 TWAP 一键创建
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
};
