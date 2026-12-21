import React, { useState } from 'react';
import { api } from '../lib/api';
import type {
  AccountSnapshot,
  BotInstance,
  BrokerProfile,
  MultiBatchReport,
  RiskConfig,
  WatchlistItem,
} from '../types/quant';

interface Props {
  watchlist: WatchlistItem[];
  brokers?: BrokerProfile[];
  killSwitchActive: boolean;
  onLaunched: (bots: BotInstance[], risk: RiskConfig, account: AccountSnapshot, message: string) => void;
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
}

const MARKET_BUNDLES: MarketBundle[] = [
  {
    id: 'cn_flagship',
    label: 'A股最强蓝筹旗舰',
    sub: '贵州茅台 · 宁德时代 · 比亚迪',
    symbols: ['sh600519', 'sz300750', 'sz002594'],
    tag: '默认最强',
  },
  {
    id: 'cn_low_cost',
    label: 'A股低门槛免翻墙',
    sub: '沪深300ETF · 中国平安 · 招商银行',
    symbols: ['sh510300', 'sh601318', 'sh600036'],
    tag: '国内直连',
  },
  {
    id: 'us_tech',
    label: '美股科技龙头',
    sub: 'NVDA · AAPL · TSLA',
    symbols: ['usNVDA', 'usAAPL', 'usTSLA'],
    tag: 'T+0 复利',
  },
  {
    id: 'hk_core',
    label: '港股核心资产',
    sub: '腾讯控股 · 美团 · 阿里巴巴',
    symbols: ['hk00700', 'hk03690', 'hk09988'],
    tag: '双向抗跌',
  },
  {
    id: 'fx_gold',
    label: '黄金与主流外汇',
    sub: '现货黄金 XAUUSD · EURUSD',
    symbols: ['XAUUSD', 'EURUSD'],
    tag: '息差双吃',
  },
  {
    id: 'crypto_bi',
    label: '币圈 7×24 双吃',
    sub: 'BTC · ETH · SOL',
    symbols: ['BTCUSDT', 'ETHUSDT', 'SOLUSDT'],
    tag: '牛熊通吃',
  },
];

const RISK_PROFILES: {
  id: 'conservative' | 'balanced' | 'aggressive';
  title: string;
  short: string;
  ddHint: string;
}[] = [
  {
    id: 'aggressive',
    title: '进取最高收益 · 跨周期牛熊通吃 (默认)',
    short: '进取最高收益',
    ddHint: '默认推荐',
  },
  {
    id: 'balanced',
    title: '均衡稳赢',
    short: '均衡稳赢',
    ddHint: '收益回撤比',
  },
  {
    id: 'conservative',
    title: '稳健保本',
    short: '稳健保本',
    ddHint: '回撤优先',
  },
];

const CAPITAL_CHIPS = [100000, 500000, 1000000];

const REGIME_SHORT: Record<string, string> = {
  crash: '崩盘',
  vol_shock: '闪崩',
  whipsaw: '绞肉',
  v_reversal: 'V反',
  bull_impulse: '主升',
};

export const SmartAutopilotWizard: React.FC<Props> = ({
  watchlist,
  brokers = [],
  killSwitchActive,
  onLaunched,
  onNotify,
  onOpenSymbol,
  onOpenConnectWizard,
}) => {
  const [bundleId, setBundleId] = useState<string>('cn_flagship');
  const [singleMode, setSingleMode] = useState(false);
  const [singleSym, setSingleSym] = useState<string>('sh600519');
  const [riskProfile, setRiskProfile] = useState<'conservative' | 'balanced' | 'aggressive'>('aggressive');
  const [capital, setCapital] = useState<number>(500000);
  const [brokerId, setBrokerId] = useState<string>('paper');
  const [busyMode, setBusyMode] = useState<'' | 'preview' | 'launch'>('');
  const [reports, setReports] = useState<MultiBatchReport[]>([]);
  const [expandedSym, setExpandedSym] = useState<string>('');
  const [launchNotes, setLaunchNotes] = useState<string[]>([]);
  const [statusText, setStatusText] = useState<string>('');

  const activeSymbols = singleMode
    ? [singleSym]
    : MARKET_BUNDLES.find((b) => b.id === bundleId)?.symbols || ['sh600519', 'sz300750', 'sz002594'];

  const handlePreview = async () => {
    setBusyMode('preview');
    setLaunchNotes([]);
    setStatusText('正在拉取多年真实 K 线（最高 2,400 根），执行 10 批次盲测 + 5 大极端压测...');
    try {
      const res = await api.runSymbolMatrix(activeSymbols, riskProfile, 2400);
      setReports(res.reports || []);
      setStatusText(`已完成 ${res.count} 个品种的 10 批次 + 熊市周期 + 5 大极端行情体检`);
      onNotify(`体检完成：${res.count} 个品种已完成跨周期寻优`);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`体检提示：${msg}`);
      onNotify(`体检失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  const handleLaunch = async () => {
    setBusyMode('launch');
    setLaunchNotes([]);
    setStatusText('正在自动寻优 → 校验手数/资金 → 配置硬风控 → 启动全托管...');
    try {
      const res = await api.launchOneClickAutopilot({
        symbols: activeSymbols,
        riskProfile,
        totalCapital: capital,
        brokerId,
      });
      setReports(res.reports || []);
      setLaunchNotes(res.notes || []);
      setStatusText(res.summaryMessage);
      onLaunched(res.bots, res.risk, res.account, res.summaryMessage);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`启动提示：${msg}`);
      onNotify(`启动失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  return (
    <div className="qp-card" style={{ borderColor: 'var(--accent-border)', background: 'var(--bg-surface)', padding: '18px 20px' }}>
      <div className="qp-card-header" style={{ marginBottom: 14 }}>
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <h2 className="qp-card-title" style={{ fontSize: 17 }}>一键跨周期全托管智驾</h2>
            <span className="qp-tag amber">默认进取最高收益</span>
            <span className="qp-tag green">12专核 · 牛熊通吃</span>
          </div>
          <div className="qp-card-sub" style={{ marginTop: 3 }}>
            选市场，点启动；自动完成 10 批次盲测、熊市低迷反转验证、手数校验与硬风控熔断。
          </div>
        </div>

        <div className="qp-seg">
          <button
            type="button"
            className={`qp-seg-btn ${!singleMode ? 'active' : ''}`}
            onClick={() => setSingleMode(false)}
          >
            组合一键配
          </button>
          <button
            type="button"
            className={`qp-seg-btn ${singleMode ? 'active' : ''}`}
            onClick={() => setSingleMode(true)}
          >
            单品种精配
          </button>
        </div>
      </div>

      {/* Zone 1: Clean Market Bundle Selector */}
      <div style={{ marginBottom: 14 }}>
        {!singleMode ? (
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 9 }}>
            {MARKET_BUNDLES.map((b) => {
              const active = bundleId === b.id;
              return (
                <button
                  key={b.id}
                  type="button"
                  onClick={() => setBundleId(b.id)}
                  style={{
                    textAlign: 'left',
                    padding: '11px 13px',
                    borderRadius: 10,
                    border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                    background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                    cursor: 'pointer',
                    color: 'var(--text-primary)',
                    transition: 'all 0.13s ease',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                    <span style={{ fontWeight: 650, fontSize: 13 }}>{b.label}</span>
                    <span className={`qp-tag ${active ? 'blue' : b.id === 'cn_flagship' ? 'amber' : ''}`} style={{ fontSize: 10, whiteSpace: 'nowrap' }}>
                      {b.tag}
                    </span>
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
                    {b.sub}
                  </div>
                </button>
              );
            })}
          </div>
        ) : (
          <div style={{ maxWidth: 420 }}>
            <select className="qp-select" value={singleSym} onChange={(e) => setSingleSym(e.target.value)}>
              {watchlist.map((w) => (
                <option key={w.symbol} value={w.symbol}>
                  {w.name} ({w.symbol}) · {w.directChina ? '免翻墙直连' : w.source.toUpperCase()}
                </option>
              ))}
            </select>
          </div>
        )}
      </div>

      {/* Zone 2: Minimalist Unified Action Bar */}
      <div
        style={{
          background: 'var(--bg-canvas)',
          border: '1px solid var(--border-hairline)',
          borderRadius: 12,
          padding: '12px 14px',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div className="qp-seg" title="默认进取最高收益（跨周期牛熊双吃 · 浮盈加速 + 浴火凤凰反转）">
            {RISK_PROFILES.map((rp) => (
              <button
                key={rp.id}
                type="button"
                className={`qp-seg-btn ${riskProfile === rp.id ? 'active' : ''}`}
                onClick={() => setRiskProfile(rp.id)}
                title={rp.title}
              >
                {rp.short}
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <input
              type="number"
              className="qp-input num"
              style={{ width: 118, height: 34 }}
              value={capital}
              min={5000}
              step={10000}
              aria-label="总本金"
              onChange={(e) => setCapital(Number(e.target.value))}
            />
            {CAPITAL_CHIPS.map((amt) => (
              <button
                key={amt}
                type="button"
                className={`qp-btn qp-btn-sm ${capital === amt ? 'qp-btn-primary' : ''}`}
                style={{ height: 30, padding: '0 8px' }}
                onClick={() => setCapital(amt)}
              >
                {amt / 10000}万
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <select
              className="qp-select"
              style={{ width: 205, height: 34 }}
              value={brokerId}
              aria-label="执行通道"
              onChange={(e) => setBrokerId(e.target.value)}
            >
              {(() => {
                const labelFor = (id: string, fallback: string) => {
                  const found = brokers.find((b) => b.id === id);
                  const custom = found?.meta?.brokerLabel;
                  if (custom) {
                    return `${custom} (${found?.mode === 'live_sync' ? '实盘同步' : '已接通'})`;
                  }
                  if (found && found.mode !== 'paper' && found.connected) {
                    return `${fallback} · 已接通`;
                  }
                  return fallback;
                };
                return (
                  <>
                    <option value="paper">高仿真模拟盘 (默认)</option>
                    <option value="ths">{labelFor('ths', 'A股全券商 / 同花顺 (免翻墙)')}</option>
                    <option value="tencent">{labelFor('tencent', '腾讯自选股 / QMT (免翻墙)')}</option>
                    <option value="mt5">{labelFor('mt5', 'MetaTrader 5')}</option>
                    <option value="mt4">{labelFor('mt4', 'MetaTrader 4')}</option>
                    <option value="binance">{labelFor('binance', '币安 Binance')}</option>
                    <option value="okx">{labelFor('okx', '欧易 OKX')}</option>
                    <option value="alpaca">{labelFor('alpaca', '美股 Alpaca')}</option>
                  </>
                );
              })()}
            </select>
            {onOpenConnectWizard && (
              <button
                type="button"
                className="qp-btn qp-btn-sm"
                style={{ height: 34, whiteSpace: 'nowrap' }}
                onClick={onOpenConnectWizard}
                title="30秒一键接入国投证券等全国100+券商、MT4/MT5、币安/欧易、美股账户"
              >
                ⚡ 30秒接真钱户
              </button>
            )}
          </div>
        </div>

        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          <button
            type="button"
            className="qp-btn"
            style={{ height: 38, padding: '0 14px' }}
            disabled={busyMode !== ''}
            onClick={handlePreview}
          >
            {busyMode === 'preview' ? '压测计算中...' : '预览 10批+牛熊压测'}
          </button>
          <button
            type="button"
            id="btn-one-click-autopilot"
            className="qp-btn qp-btn-primary"
            style={{ height: 38, padding: '0 22px', fontWeight: 700 }}
            disabled={busyMode !== '' || killSwitchActive}
            onClick={handleLaunch}
          >
            {busyMode === 'launch' ? '寻优部署中...' : '一键寻优并启动全托管'}
          </button>
        </div>
      </div>

      {statusText && (
        <div style={{ marginTop: 10, fontSize: 12.5, color: 'var(--text-secondary)', display: 'flex', flexDirection: 'column', gap: 4 }}>
          <div><strong>智驾状态：</strong>{statusText}</div>
          {launchNotes.map((nt, i) => (
            <div key={i} style={{ fontSize: 12, color: 'var(--amber)' }}>自动优化提示：{nt}</div>
          ))}
        </div>
      )}

      {/* Per-Symbol 10-Batch + Bear-Cycle + 5-Extreme-Regime Scorecard */}
      {reports.length > 0 && (
        <div style={{ marginTop: 14 }}>
          <div style={{ fontSize: 12.5, fontWeight: 650, marginBottom: 8 }}>
            逐品种 10 批次独立盲测 · 熊市抗跌/盈利 · 5 大极端窗口成绩单
          </div>
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>交易品种 / 数据源</th>
                  <th>自动入选策略与周期</th>
                  <th>10 批次独立热力条</th>
                  <th>5 大极端行情存活</th>
                  <th className="qp-right">全周期收益 / 基准</th>
                  <th className="qp-right">最大回撤</th>
                  <th>安全评级</th>
                  <th className="qp-right">详情</th>
                </tr>
              </thead>
              <tbody>
                {reports.map((r) => {
                  const isOpen = expandedSym === r.symbol;
                  const stress = r.stressRegimes || [];
                  const bearBatches = r.batches.filter((bm) => bm.benchmarkPct < -5.0);
                  const bearPos = bearBatches.filter((bm) => bm.returnPct > 0.05).length;
                  const bearSafe = bearBatches.filter((bm) => bm.returnPct >= -0.05).length;
                  return (
                    <React.Fragment key={r.symbol}>
                      <tr>
                        <td>
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            style={{ padding: '0 8px', height: 24 }}
                            onClick={() => onOpenSymbol(r.symbol)}
                          >
                            <strong>{r.displayName || r.symbol}</strong>
                            <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>{r.symbol}</span>
                          </button>
                          <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-muted)', marginTop: 2 }}>
                            {r.dataSource} · {r.totalBars}根K线
                          </div>
                        </td>
                        <td style={{ maxWidth: 240 }}>
                          <div style={{ fontWeight: 600, fontSize: 12 }}>{r.strategyName}</div>
                          <div style={{ display: 'flex', gap: 5, marginTop: 2, flexWrap: 'wrap' }}>
                            <span className="qp-tag blue mono">{r.interval}</span>
                            <span className="qp-tag mono">风险 {r.riskLevel}</span>
                            {r.fusedGenes && r.fusedGenes.length > 0 && (
                              <span className="qp-tag green" title={r.fusedGenes.join(' · ')}>
                                12专核融合
                              </span>
                            )}
                          </div>
                          {r.symbolArchetype && (
                            <div style={{ fontSize: 10.5, color: 'var(--text-muted)', marginTop: 2 }}>
                              {r.symbolArchetype}
                            </div>
                          )}
                        </td>
                        <td style={{ minWidth: 168 }}>
                          <div style={{ fontSize: 11, color: 'var(--text-secondary)', marginBottom: 4 }} className="mono">
                            不亏 {r.nonNegativeBatches}/{r.batches.length} · 盈利 {r.positiveBatches}/{r.batches.length} · 跑赢 {r.outperformBatches}/{r.batches.length}
                          </div>
                          {bearBatches.length > 0 && (
                            <div style={{ fontSize: 10.5, color: bearPos > 0 ? 'var(--emerald)' : 'var(--text-muted)', marginBottom: 3 }} className="mono">
                              熊市抗跌 {bearSafe}/{bearBatches.length} · 逆势赚 {bearPos}/{bearBatches.length}
                            </div>
                          )}
                          <div style={{ display: 'flex', gap: 3, flexWrap: 'wrap' }}>
                            {r.batches.map((bm) => {
                              const bg = bm.returnPct > 0.05 ? 'var(--emerald)' : bm.returnPct >= -0.05 ? 'var(--text-muted)' : 'var(--danger)';
                              return (
                                <span
                                  key={bm.batchIndex}
                                  title={`${bm.label} (${bm.startTime} ~ ${bm.endTime})\n收益: ${bm.returnPct >= 0 ? '+' : ''}${bm.returnPct.toFixed(2)}% | 基准: ${bm.benchmarkPct >= 0 ? '+' : ''}${bm.benchmarkPct.toFixed(2)}% | 回撤: -${bm.maxDrawdownPct.toFixed(2)}%`}
                                  style={{
                                    display: 'inline-block',
                                    width: 12,
                                    height: 12,
                                    borderRadius: 3,
                                    background: bg,
                                    opacity: bm.returnPct > 0.05 || bm.returnPct < -0.05 ? 0.9 : 0.45,
                                  }}
                                />
                              );
                            })}
                          </div>
                        </td>
                        <td style={{ minWidth: 170 }}>
                          <div style={{ display: 'flex', gap: 3, flexWrap: 'wrap', marginBottom: 4 }}>
                            {stress.map((sr) => (
                              <span
                                key={sr.regimeId}
                                className={`qp-tag ${sr.survived ? 'green' : 'red'}`}
                                style={{ fontSize: 10, padding: '1px 5px' }}
                                title={`${sr.label} (${sr.startTime} ~ ${sr.endTime})\n收益: ${sr.returnPct >= 0 ? '+' : ''}${sr.returnPct.toFixed(2)}% | 基准: ${sr.benchmarkPct >= 0 ? '+' : ''}${sr.benchmarkPct.toFixed(2)}% | 危机Alpha: ${sr.crisisAlphaPct >= 0 ? '+' : ''}${sr.crisisAlphaPct.toFixed(2)}% | 回撤: -${sr.maxDrawdownPct.toFixed(2)}%`}
                              >
                                {REGIME_SHORT[sr.regimeId] || sr.regimeId}
                              </span>
                            ))}
                          </div>
                          <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                            Alpha <strong className={r.crisisAlphaPct >= 0 ? 'pos' : 'neg'}>{r.crisisAlphaPct >= 0 ? '+' : ''}{r.crisisAlphaPct.toFixed(1)}%</strong> · 极端DD -{r.worstExtremeDdPct.toFixed(1)}%
                          </div>
                        </td>
                        <td className="qp-right mono">
                          <div className={r.full.totalReturnPct >= 0 ? 'pos' : 'neg'} style={{ fontWeight: 700 }}>
                            {r.full.totalReturnPct >= 0 ? '+' : ''}{r.full.totalReturnPct.toFixed(2)}%
                          </div>
                          <div style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                            基准 {r.full.benchmarkPct >= 0 ? '+' : ''}{r.full.benchmarkPct.toFixed(2)}%
                          </div>
                        </td>
                        <td className="qp-right mono neg">-{r.full.maxDrawdownPct.toFixed(2)}%</td>
                        <td>
                          <span className={`qp-tag ${r.safetyGrade.startsWith('S') ? 'green' : r.safetyGrade.startsWith('A') ? 'blue' : 'amber'}`}>
                            {r.safetyGrade}
                          </span>
                        </td>
                        <td className="qp-right">
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            onClick={() => setExpandedSym(isOpen ? '' : r.symbol)}
                          >
                            {isOpen ? '收起' : '展开详情'}
                          </button>
                        </td>
                      </tr>
                      {isOpen && (
                        <tr>
                          <td colSpan={8} style={{ background: 'var(--bg-canvas)', padding: '12px 14px' }}>
                            <div style={{ fontSize: 12, marginBottom: 8, color: 'var(--text-secondary)' }}>
                              {r.plainExplanation}
                            </div>
                            {r.fusedGenes && r.fusedGenes.length > 0 && (
                              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center', marginBottom: 10 }}>
                                <span style={{ fontSize: 11.5, fontWeight: 650 }}>融合基因：</span>
                                {r.symbolArchetype && <span className="qp-tag blue">{r.symbolArchetype}</span>}
                                {r.fusedGenes.map((g) => (
                                  <span key={g} className="qp-tag green">{g}</span>
                                ))}
                              </div>
                            )}
                            <div style={{ fontWeight: 650, fontSize: 12, marginBottom: 6 }}>5 大真实历史极端行情窗口抗压明细</div>
                            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 8, marginBottom: 12 }}>
                              {stress.map((sr) => (
                                <div key={sr.regimeId} style={{ padding: '8px 10px', borderRadius: 8, border: `1px solid ${sr.survived ? 'var(--border-hairline)' : 'var(--danger)'}`, background: 'var(--bg-surface)' }}>
                                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 11.5, fontWeight: 650 }}>
                                    <span>{sr.label}</span>
                                    <span className={`qp-tag ${sr.survived ? 'green' : 'red'}`} style={{ fontSize: 10 }}>{sr.survived ? '通过' : '警戒'}</span>
                                  </div>
                                  <div className="mono" style={{ fontSize: 10, color: 'var(--text-muted)', marginTop: 2 }}>{sr.startTime.slice(0, 10)} ~ {sr.endTime.slice(0, 10)}</div>
                                  <div className={`mono ${sr.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontSize: 14, fontWeight: 700, marginTop: 4 }}>
                                    {sr.returnPct >= 0 ? '+' : ''}{sr.returnPct.toFixed(2)}%
                                  </div>
                                  <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-secondary)' }}>
                                    基准 {sr.benchmarkPct >= 0 ? '+' : ''}{sr.benchmarkPct.toFixed(1)}% · DD -{sr.maxDrawdownPct.toFixed(1)}%
                                  </div>
                                </div>
                              ))}
                            </div>
                            <div style={{ fontWeight: 650, fontSize: 12, marginBottom: 6 }}>10 批次零重叠时间分段盲测表</div>
                            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 6 }}>
                              {r.batches.map((bm) => (
                                <div key={bm.batchIndex} style={{ padding: '6px 8px', borderRadius: 7, border: '1px solid var(--border-hairline)', background: 'var(--bg-surface)', fontSize: 11 }}>
                                  <div style={{ color: 'var(--text-muted)', display: 'flex', justifyContent: 'space-between' }}>
                                    <span>{bm.label}</span>
                                    <span className="mono">{bm.barsCount}根</span>
                                  </div>
                                  <div className={`mono ${bm.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700, marginTop: 2 }}>
                                    {bm.returnPct >= 0 ? '+' : ''}{bm.returnPct.toFixed(2)}%
                                    <span style={{ color: 'var(--text-muted)', fontWeight: 400 }}> / 基准 {bm.benchmarkPct >= 0 ? '+' : ''}{bm.benchmarkPct.toFixed(1)}%</span>
                                  </div>
                                  <div className="mono" style={{ fontSize: 10, color: 'var(--text-muted)' }}>
                                    DD -{bm.maxDrawdownPct.toFixed(1)}% · 胜率 {bm.winRatePct.toFixed(0)}% · {bm.totalTrades}笔
                                  </div>
                                </div>
                              ))}
                            </div>
                          </td>
                        </tr>
                      )}
                    </React.Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
          <div style={{ marginTop: 8, fontSize: 11.5, color: 'var(--text-muted)' }}>
            以上每行均由本机 Go 引擎对多年真实历史 K 线执行严格零前视（次根开盘成交 + 跳空开盘诚实止损 + 滑点/税费/A股T+1）逐品种独立 10 批次盲测与 5 大极端窗口压测；历史表现不构成未来收益保证。
          </div>
        </div>
      )}
    </div>
  );
};
