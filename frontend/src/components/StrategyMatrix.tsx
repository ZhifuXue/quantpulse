import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import type {
  BacktestResult,
  MarketFrequencyProfile,
  MultiBatchReport,
  StrategyMeta,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';
import { KLineChart } from './KLineChart';

interface Props {
  strategies: StrategyMeta[];
  watchlist: WatchlistItem[];
  marketPresets: MarketFrequencyProfile[];
  activeSymbol: string;
  activeBrokerId?: string;
  accountEquity?: number;
  theme: 'light' | 'dark';
  colorScheme: 'cn_red_up' | 'intl_green_up';
  onDeployBot: (payload: Record<string, unknown>) => Promise<void>;
  onNotify: (msg: string) => void;
}

const RISK_PRESETS = [
  { label: '低熵潜伏', val: 20, desc: '巨鲸暗盘吸筹 · 零冲击低撤' },
  { label: '反扫损猎手', val: 36, desc: '假破收回弹簧 · 强平逆向' },
  { label: '分形相变', val: 52, desc: '零滞后 HMA · 抛物线先撤' },
  { label: '凸性棘轮', val: 72, desc: '免 Theta 期权凸性 + 踏空抢跑' },
  { label: '巅峰融合 · 最高收益', val: 88, desc: '12专核牛熊双吃 · 默认进取档' },
];

export const StrategyMatrix: React.FC<Props> = ({
  strategies,
  watchlist,
  marketPresets,
  activeSymbol,
  activeBrokerId,
  accountEquity,
  theme,
  colorScheme,
  onDeployBot,
  onNotify,
}) => {
  const [symbol, setSymbol] = useState(activeSymbol || 'sh600519');
  const [interval, setInterval] = useState('1d');
  const [riskLevel, setRiskLevel] = useState(88);
  const [selectedStrat, setSelectedStrat] = useState('symbol_apex_fusion');
  const [leaderboard, setLeaderboard] = useState<BacktestResult[]>([]);
  const [detail, setDetail] = useState<BacktestResult | null>(null);
  const [loadingBoard, setLoadingBoard] = useState(false);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [deployBroker, setDeployBroker] = useState(activeBrokerId || 'paper');
  const [matrixReports, setMatrixReports] = useState<MultiBatchReport[]>([]);
  const [matrixLoading, setMatrixLoading] = useState(false);
  const [matrixProfile, setMatrixProfile] = useState<'conservative' | 'balanced' | 'aggressive'>('aggressive');
  const [expandedMatrixSym, setExpandedMatrixSym] = useState('');

  useEffect(() => {
    if (activeBrokerId) {
      setDeployBroker(activeBrokerId);
    }
  }, [activeBrokerId]);

  const runFullMatrix = async (prof = matrixProfile) => {
    setMatrixLoading(true);
    try {
      const res = await api.runSymbolMatrix(
        watchlist.map((w) => w.symbol),
        prof,
        2400
      );
      setMatrixReports(res.reports || []);
      onNotify(`已完成全部 ${res.count} 个品种的 10 批次长周期 + 5 大极端行情压测寻优`);
    } catch (e: unknown) {
      onNotify(`多品种体检失败: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setMatrixLoading(false);
    }
  };

  // Auto-suggest optimal market interval when switching symbol
  const currentWl = watchlist.find((w) => w.symbol === symbol);
  const matchedPreset = marketPresets.find((p) => p.market === currentWl?.market);

  const runBoard = async (sym = symbol, iv = interval, rl = riskLevel) => {
    setLoadingBoard(true);
    try {
      const res = await api.runLeaderboard(sym, iv, rl);
      setLeaderboard(res.leaderboard || []);
    } catch (e: unknown) {
      onNotify(`排行榜回测失败: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setLoadingBoard(false);
    }
  };

  const runSingleDetail = async (stratId = selectedStrat, sym = symbol, iv = interval, rl = riskLevel) => {
    setLoadingDetail(true);
    try {
      const res = await api.runBacktest({
        symbol: sym,
        interval: iv,
        strategyId: stratId,
        riskLevel: rl,
        initialCapital: 1000000,
        slippageBps: 3.0,
        limit: 260,
      });
      setDetail(res.result);
    } catch (e: unknown) {
      onNotify(`策略详情回测失败: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setLoadingDetail(false);
    }
  };

  useEffect(() => {
    runBoard(symbol, interval, riskLevel);
    runSingleDetail(selectedStrat, symbol, interval, riskLevel);
  }, []);

  const handleDeploy = async (stratId: string, stratName: string) => {
    const targetBid = deployBroker || activeBrokerId || 'paper';
    const alloc =
      accountEquity && accountEquity > 0
        ? Math.max(1000, Math.round(accountEquity * 0.25))
        : targetBid === 'paper'
          ? 200000
          : 25000;
    await onDeployBot({
      name: `${symbol} · ${stratName}`,
      brokerId: targetBid,
      symbol,
      interval: matchedPreset?.optimalInterval || interval,
      pollIntervalSec: matchedPreset?.recommendedPollSec || 10,
      strategyId: stratId,
      riskLevel,
      allocatedCash: alloc,
      autoStart: true,
    });
  };

  const activeMeta = strategies.find((s) => s.id === selectedStrat);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Risk Spectrum Control Bar */}
      <div className="qp-card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12, marginBottom: 14 }}>
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>反机构超额掠食与跨周期巅峰融合策略矩阵 · 默认进取最高收益</h2>
            <div className="qp-card-sub">
              严格零前视偏差回测（次根开盘成交 + 滑点/印花税/A股T+1/外汇与加密双向做空），实时对比全部 8 套原创策略（含 12 专核牛熊双吃巅峰融合）
            </div>
          </div>

          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <select
              className="qp-select"
              style={{ width: 190 }}
              value={symbol}
              onChange={(e) => {
                const nextSym = e.target.value;
                setSymbol(nextSym);
                const wl = watchlist.find((x) => x.symbol === nextSym);
                const pre = marketPresets.find((p) => p.market === wl?.market);
                const nextIv = pre?.optimalInterval || '1d';
                setInterval(nextIv);
                runBoard(nextSym, nextIv, riskLevel);
                runSingleDetail(selectedStrat, nextSym, nextIv, riskLevel);
              }}
            >
              {watchlist.map((w) => (
                <option key={w.symbol} value={w.symbol}>
                  {w.name} ({w.symbol})
                </option>
              ))}
            </select>

            <select className="qp-select" style={{ width: 98 }} value={interval} onChange={(e) => setInterval(e.target.value)}>
              <option value="5m">5分钟</option>
              <option value="15m">15分钟</option>
              <option value="60m">60分钟</option>
              <option value="4h">4小时</option>
              <option value="1d">日线</option>
            </select>

            <button
              className="qp-btn qp-btn-primary"
              disabled={loadingBoard}
              onClick={() => {
                runBoard(symbol, interval, riskLevel);
                runSingleDetail(selectedStrat, symbol, interval, riskLevel);
              }}
            >
              {loadingBoard ? '全量回测计算中...' : '实时真行情全量跑分'}
            </button>
          </div>
        </div>

        {/* Continuous Conservative -> Ultra-Aggressive Risk Slider */}
        <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 10, padding: '12px 14px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8, flexWrap: 'wrap', gap: 8 }}>
            <div style={{ fontWeight: 600, fontSize: 13 }}>
              全局风控激进度滑块：<span className="mono" style={{ color: 'var(--accent)', fontSize: 15 }}>{riskLevel} / 100</span>
              <span style={{ fontSize: 12, color: 'var(--text-muted)', marginLeft: 10 }}>
                {riskLevel <= 25 ? '保守稳健型（低波复利）' : riskLevel <= 50 ? '均衡套利型（高夏普）' : riskLevel <= 75 ? '成长进取型（主升波段）' : '进取最高收益（浮盈加速 + 跨周期牛熊双吃）'}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {RISK_PRESETS.map((p) => (
                <button
                  key={p.val}
                  className={`qp-btn qp-btn-sm ${Math.abs(riskLevel - p.val) <= 8 ? 'qp-btn-primary' : ''}`}
                  onClick={() => setRiskLevel(p.val)}
                  title={p.desc}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>
          <input
            type="range"
            className="qp-slider"
            min={5}
            max={100}
            value={riskLevel}
            onChange={(e) => setRiskLevel(Number(e.target.value))}
          />
          {matchedPreset && (
            <div style={{ marginTop: 8, fontSize: 12, color: 'var(--text-secondary)', display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
              <span>
                当前市场最优频率建议：<strong>{matchedPreset.marketName}</strong> · 推荐 K 线 <span className="qp-tag blue mono">{matchedPreset.optimalInterval}</span> · 托管巡检 <span className="qp-tag mono">每{matchedPreset.recommendedPollSec}秒</span>
              </span>
              <span style={{ color: 'var(--text-muted)' }}>{matchedPreset.cadenceRationale}</span>
            </div>
          )}
        </div>
      </div>

      {/* Per-Symbol 10-Batch + 5-Extreme-Regime Live Real-Data Matrix */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)' }}>
        <div className="qp-card-header">
          <div>
            <h3 className="qp-card-title">全品种逐一 10 批次长周期 + 5 大极端行情抗压寻优总表</h3>
            <div className="qp-card-sub">自动拉取自选列表全部标的多年真实 K 线（最高 2,400 根），逐个完成 10 批次零重叠盲测与 5 大极端窗口压测</div>
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <select
              className="qp-select"
              style={{ width: 190, height: 30 }}
              value={matrixProfile}
              onChange={(e) => setMatrixProfile(e.target.value as 'conservative' | 'balanced' | 'aggressive')}
            >
              <option value="aggressive">进取最高收益 · 默认推荐</option>
              <option value="balanced">均衡稳赢推荐</option>
              <option value="conservative">稳健保本优先</option>
            </select>
            <button
              className="qp-btn qp-btn-sm qp-btn-primary"
              disabled={matrixLoading}
              onClick={() => runFullMatrix(matrixProfile)}
            >
              {matrixLoading ? '10批次+极端压测中...' : '一键全品种全量体检'}
            </button>
          </div>
        </div>

        {matrixReports.length > 0 ? (
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>交易品种 / 数据源</th>
                  <th>最优入选脚本 / 周期</th>
                  <th>10 批次热力条</th>
                  <th>5 大极端行情存活</th>
                  <th className="qp-right">全周期收益 / 基准</th>
                  <th className="qp-right">最大回撤</th>
                  <th>评级</th>
                  <th className="qp-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {matrixReports.map((r) => {
                  const isOpen = expandedMatrixSym === r.symbol;
                  const stress = r.stressRegimes || [];
                  const regShort: Record<string, string> = { crash: '崩盘', vol_shock: '闪崩', whipsaw: '绞肉', v_reversal: 'V反', bull_impulse: '主升' };
                  return (
                    <React.Fragment key={r.symbol}>
                      <tr>
                        <td>
                          <div style={{ fontWeight: 650 }}>{r.displayName || r.symbol}</div>
                          <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                            {r.symbol} · {r.dataSource} · {r.totalBars}根
                          </div>
                        </td>
                        <td style={{ maxWidth: 240 }}>
                          <div style={{ fontWeight: 600, fontSize: 12 }}>{r.strategyName}</div>
                          <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap', marginTop: 2 }}>
                            <span className="qp-tag blue mono">{r.interval} · 风险{r.riskLevel}</span>
                            {r.fusedGenes && r.fusedGenes.length > 0 && (
                              <span className="qp-tag green" title={r.fusedGenes.join(' · ')}>
                                一品种一策融合
                              </span>
                            )}
                          </div>
                          {r.symbolArchetype && (
                            <div style={{ fontSize: 10.5, color: 'var(--text-muted)', marginTop: 2 }}>{r.symbolArchetype}</div>
                          )}
                        </td>
                        <td style={{ minWidth: 155 }}>
                          <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-secondary)', marginBottom: 4 }}>
                            盈利 {r.positiveBatches}/{r.batches.length} · 不亏 {r.nonNegativeBatches}/{r.batches.length}
                          </div>
                          <div style={{ display: 'flex', gap: 3, flexWrap: 'wrap' }}>
                            {r.batches.map((bm) => {
                              const bg = bm.returnPct > 0.05 ? 'var(--emerald)' : bm.returnPct >= -0.05 ? 'var(--text-muted)' : 'var(--danger)';
                              return (
                                <span
                                  key={bm.batchIndex}
                                  title={`${bm.label} (${bm.startTime}~${bm.endTime}): ${bm.returnPct >= 0 ? '+' : ''}${bm.returnPct.toFixed(2)}% (基准 ${bm.benchmarkPct >= 0 ? '+' : ''}${bm.benchmarkPct.toFixed(1)}%, DD -${bm.maxDrawdownPct.toFixed(1)}%)`}
                                  style={{ display: 'inline-block', width: 11, height: 11, borderRadius: 3, background: bg, opacity: bm.returnPct > 0.05 || bm.returnPct < -0.05 ? 0.9 : 0.45 }}
                                />
                              );
                            })}
                          </div>
                        </td>
                        <td style={{ minWidth: 165 }}>
                          <div style={{ display: 'flex', gap: 3, flexWrap: 'wrap', marginBottom: 3 }}>
                            {stress.map((sr) => (
                              <span
                                key={sr.regimeId}
                                className={`qp-tag ${sr.survived ? 'green' : 'red'}`}
                                style={{ fontSize: 10, padding: '1px 5px' }}
                                title={`${sr.label}: ${sr.returnPct >= 0 ? '+' : ''}${sr.returnPct.toFixed(2)}% vs 基准 ${sr.benchmarkPct >= 0 ? '+' : ''}${sr.benchmarkPct.toFixed(1)}% (DD -${sr.maxDrawdownPct.toFixed(1)}%)`}
                              >
                                {regShort[sr.regimeId] || sr.regimeId}
                              </span>
                            ))}
                          </div>
                          <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                            Alpha <strong className={r.crisisAlphaPct >= 0 ? 'pos' : 'neg'}>{r.crisisAlphaPct >= 0 ? '+' : ''}{r.crisisAlphaPct.toFixed(1)}%</strong> · 极端DD -{r.worstExtremeDdPct.toFixed(1)}%
                          </div>
                        </td>
                        <td className="qp-right mono">
                          <strong className={r.full.totalReturnPct >= 0 ? 'pos' : 'neg'}>
                            {r.full.totalReturnPct >= 0 ? '+' : ''}{r.full.totalReturnPct.toFixed(2)}%
                          </strong>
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
                          <div style={{ display: 'flex', gap: 5, justifyContent: 'flex-end' }}>
                            <button
                              className="qp-btn qp-btn-sm"
                              onClick={() => setExpandedMatrixSym(isOpen ? '' : r.symbol)}
                            >
                              {isOpen ? '收起' : '明细'}
                            </button>
                            <button
                              className="qp-btn qp-btn-sm qp-btn-primary"
                              onClick={() =>
                                onDeployBot({
                                  name: `智驾 ${r.displayName || r.symbol} · ${r.strategyName}`,
                                  brokerId: deployBroker,
                                  symbol: r.symbol,
                                  interval: r.interval,
                                  strategyId: r.strategyId,
                                  riskLevel: r.riskLevel,
                                  allocatedCash: 200000,
                                  autoStart: true,
                                })
                              }
                            >
                              一键托管
                            </button>
                          </div>
                        </td>
                      </tr>
                      {isOpen && (
                        <tr>
                          <td colSpan={8} style={{ background: 'var(--bg-canvas)', padding: '12px 14px' }}>
                            <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginBottom: 8 }}>{r.plainExplanation}</div>
                            {r.fusedGenes && r.fusedGenes.length > 0 && (
                              <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap', alignItems: 'center', marginBottom: 8 }}>
                                <span style={{ fontSize: 11.5, fontWeight: 650 }}>融合基因：</span>
                                {r.symbolArchetype && <span className="qp-tag blue">{r.symbolArchetype}</span>}
                                {r.fusedGenes.map((g) => (
                                  <span key={g} className="qp-tag green">{g}</span>
                                ))}
                              </div>
                            )}
                            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 8, marginBottom: 10 }}>
                              {stress.map((sr) => (
                                <div key={sr.regimeId} style={{ padding: '7px 9px', borderRadius: 8, border: `1px solid ${sr.survived ? 'var(--border-hairline)' : 'var(--danger)'}`, background: 'var(--bg-surface)' }}>
                                  <div style={{ fontSize: 11, fontWeight: 650, display: 'flex', justifyContent: 'space-between' }}>
                                    <span>{sr.label}</span>
                                    <span className={sr.survived ? 'pos' : 'neg'}>{sr.survived ? '通过' : '警戒'}</span>
                                  </div>
                                  <div className="mono" style={{ fontSize: 10, color: 'var(--text-muted)' }}>{sr.startTime.slice(0, 10)} ~ {sr.endTime.slice(0, 10)}</div>
                                  <div className={`mono ${sr.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700, fontSize: 13.5, marginTop: 3 }}>
                                    {sr.returnPct >= 0 ? '+' : ''}{sr.returnPct.toFixed(2)}%
                                  </div>
                                  <div className="mono" style={{ fontSize: 10, color: 'var(--text-muted)' }}>基准 {sr.benchmarkPct >= 0 ? '+' : ''}{sr.benchmarkPct.toFixed(1)}% · DD -{sr.maxDrawdownPct.toFixed(1)}%</div>
                                </div>
                              ))}
                            </div>
                            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 6 }}>
                              {r.batches.map((bm) => (
                                <div key={bm.batchIndex} style={{ padding: '5px 8px', borderRadius: 6, border: '1px solid var(--border-hairline)', background: 'var(--bg-surface)', fontSize: 11 }}>
                                  <div style={{ color: 'var(--text-muted)' }}>{bm.label}</div>
                                  <div className={`mono ${bm.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700 }}>
                                    {bm.returnPct >= 0 ? '+' : ''}{bm.returnPct.toFixed(2)}% <span style={{ fontWeight: 400, color: 'var(--text-muted)' }}>/ {bm.benchmarkPct >= 0 ? '+' : ''}{bm.benchmarkPct.toFixed(1)}%</span>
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
        ) : (
          <div style={{ fontSize: 12.5, color: 'var(--text-muted)', padding: '8px 0' }}>
            点击右上角「一键全品种全量体检」，软件将自动对自选池中每一个标的执行 10 批次零重叠真数据盲测 + 5 大极端行情压测，挑出收益最高且最抗极端暴跌/绞肉的专属策略与周期。
          </div>
        )}
      </div>

      {/* All-7 Beyond-Institutional Predator Strategies Live Leaderboard */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h3 className="qp-card-title">8 大原创反机构与巅峰融合策略排行榜（按综合评分/夏普 · {symbol} / {interval}）</h3>
            <div className="qp-card-sub">点击任意策略查看精确多空买卖点 K 线图、水下回撤与样本外 Walk-Forward 稳健度</div>
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>部署目标接口：</span>
            <select className="qp-select" style={{ width: 150, height: 30 }} value={deployBroker} onChange={(e) => setDeployBroker(e.target.value)}>
              <option value="paper">高仿真托管模拟盘</option>
              <option value="tencent">腾讯自选股 (免翻墙)</option>
              <option value="ths">同花顺 / QMT</option>
              <option value="alpaca">美股 Alpaca</option>
              <option value="mt5">MetaTrader 5</option>
              <option value="mt4">MetaTrader 4</option>
              <option value="binance">币安 Binance</option>
              <option value="okx">欧易 OKX</option>
              <option value="bybit">Bybit V5</option>
            </select>
          </div>
        </div>

        <div className="qp-table-wrap">
          <table className="qp-table">
            <thead>
              <tr>
                <th>策略名称 / 风格</th>
                <th>风险等级</th>
                <th className="qp-right">总收益率</th>
                <th className="qp-right">超额 Alpha</th>
                <th className="qp-right">夏普比率</th>
                <th className="qp-right">最大回撤</th>
                <th className="qp-right">胜率 / 盈亏比</th>
                <th className="qp-right">样本外 OOS</th>
                <th className="qp-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {(leaderboard.length > 0 ? leaderboard : strategies.map((m) => ({
                strategyId: m.id,
                strategyName: m.name,
                totalReturnPct: 0,
                alphaPct: 0,
                sharpeRatio: 0,
                maxDrawdownPct: 0,
                winRatePct: 0,
                profitFactor: 0,
                walkForwardOosPct: 0,
                totalTrades: 0,
              } as BacktestResult))).map((row) => {
                const meta = strategies.find((m) => m.id === row.strategyId);
                const isSelected = selectedStrat === row.strategyId;
                return (
                  <tr
                    key={row.strategyId}
                    onClick={() => {
                      setSelectedStrat(row.strategyId);
                      runSingleDetail(row.strategyId, symbol, interval, riskLevel);
                    }}
                    style={{
                      cursor: 'pointer',
                      background: isSelected ? 'var(--accent-soft)' : undefined,
                    }}
                  >
                    <td>
                      <div style={{ fontWeight: 650, display: 'flex', alignItems: 'center', gap: 6 }}>
                        {row.strategyName}
                        {meta?.recommended && <span className="qp-tag blue">旗舰王牌</span>}
                      </div>
                      <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{meta?.style}</div>
                    </td>
                    <td>
                      <span className={`qp-tag ${(meta?.riskTier || 3) <= 2 ? 'green' : (meta?.riskTier || 3) >= 5 ? 'red' : 'amber'}`}>
                        {meta?.riskLabel || '均衡'}
                      </span>
                    </td>
                    <td className={`qp-right mono ${row.totalReturnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700 }}>
                      {row.totalReturnPct >= 0 ? '+' : ''}{row.totalReturnPct.toFixed(2)}%
                    </td>
                    <td className={`qp-right mono ${row.alphaPct >= 0 ? 'pos' : 'neg'}`}>
                      {row.alphaPct >= 0 ? '+' : ''}{row.alphaPct.toFixed(2)}%
                    </td>
                    <td className="qp-right mono" style={{ fontWeight: 650 }}>{row.sharpeRatio.toFixed(2)}</td>
                    <td className="qp-right mono neg">-{row.maxDrawdownPct.toFixed(2)}%</td>
                    <td className="qp-right mono" style={{ whiteSpace: 'nowrap' }}>{row.winRatePct.toFixed(1)}% / {row.profitFactor.toFixed(2)}</td>
                    <td className={`qp-right mono ${row.walkForwardOosPct >= 0 ? 'pos' : 'neg'}`} style={{ whiteSpace: 'nowrap' }}>
                      {row.walkForwardOosPct >= 0 ? '+' : ''}{row.walkForwardOosPct.toFixed(2)}%
                    </td>
                    <td className="qp-right" style={{ whiteSpace: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                      <button
                        className="qp-btn qp-btn-sm qp-btn-primary"
                        onClick={() => handleDeploy(row.strategyId, row.strategyName)}
                      >
                        一键托管
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>

      {/* Detailed Backtest Inspector */}
      {detail && (
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h3 className="qp-card-title">
                深度回测诊断：{detail.strategyName} ({detail.symbol} · {detail.interval} · 数据源 {detail.dataSource})
              </h3>
              <div className="qp-card-sub">{activeMeta?.summary}</div>
            </div>
            <div style={{ display: 'flex', gap: 8 }}>
              <span className="qp-tag mono">共 {detail.barsAnalyzed} 根K线 · {detail.totalTrades} 笔成交</span>
              <button
                className="qp-btn qp-btn-sm qp-btn-primary"
                onClick={() => handleDeploy(detail.strategyId, detail.strategyName)}
              >
                用此策略开启全托管
              </button>
            </div>
          </div>

          {activeMeta && (
            <div style={{ padding: '9px 12px', borderRadius: 8, background: 'var(--bg-subtle)', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 14 }}>
              <strong>核心数学优势 (Alpha Edge)：</strong>{activeMeta.mathEdge}
            </div>
          )}

          <div className="qp-grid-4" style={{ marginBottom: 14 }}>
            <div style={{ padding: 12, borderRadius: 9, border: '1px solid var(--border-hairline)' }}>
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>年化复合收益 / 总收益</div>
              <div className={`mono ${detail.totalReturnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontSize: 18, fontWeight: 700, marginTop: 4 }}>
                {detail.annualizedPct >= 0 ? '+' : ''}{detail.annualizedPct.toFixed(2)}% <span style={{ fontSize: 12, fontWeight: 500 }}>({detail.totalReturnPct.toFixed(2)}%)</span>
              </div>
            </div>
            <div style={{ padding: 12, borderRadius: 9, border: '1px solid var(--border-hairline)' }}>
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>夏普 / 索提诺 / 卡玛比率</div>
              <div className="mono" style={{ fontSize: 18, fontWeight: 700, marginTop: 4 }}>
                {detail.sharpeRatio.toFixed(2)} / {detail.sortinoRatio.toFixed(2)} / {detail.calmarRatio.toFixed(2)}
              </div>
            </div>
            <div style={{ padding: 12, borderRadius: 9, border: '1px solid var(--border-hairline)' }}>
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>最大回撤 / 基准买入持有</div>
              <div className="mono" style={{ fontSize: 18, fontWeight: 700, marginTop: 4 }}>
                <span className="neg">-{detail.maxDrawdownPct.toFixed(2)}%</span>
                <span style={{ fontSize: 12, color: 'var(--text-muted)', marginLeft: 8 }}>基准 {detail.benchmarkPct.toFixed(2)}%</span>
              </div>
            </div>
            <div style={{ padding: 12, borderRadius: 9, border: '1px solid var(--border-hairline)' }}>
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>胜率 / 盈亏比 / 样本外OOS</div>
              <div className="mono" style={{ fontSize: 18, fontWeight: 700, marginTop: 4 }}>
                {detail.winRatePct.toFixed(1)}% · PF {detail.profitFactor.toFixed(2)}
              </div>
            </div>
          </div>

          <div className="qp-grid-2">
            <div>
              <div style={{ fontSize: 12.5, fontWeight: 600, marginBottom: 6 }}>策略净值 vs 买入持有基准 & 水下回撤</div>
              <EquityChart points={detail.equityCurve} height={270} theme={theme} showBenchmark />
            </div>
            <div>
              <div style={{ fontSize: 12.5, fontWeight: 600, marginBottom: 6 }}>
                K 线信号复盘（<span style={{ color: 'var(--accent)' }}>▲ 买入</span> / <span style={{ color: '#f97316' }}>▼ 卖出</span>）
              </div>
              {loadingDetail ? (
                <div style={{ padding: 40, textAlign: 'center', color: 'var(--text-muted)' }}>计算中...</div>
              ) : (
                <KLineChart
                  bars={detail.bars || []}
                  trades={detail.trades}
                  height={240}
                  theme={theme}
                  colorScheme={colorScheme}
                  showEMA
                />
              )}
            </div>
          </div>

          <div style={{ marginTop: 12, fontSize: 11.5, color: 'var(--text-muted)' }}>
            风险提示：历史回测已计入滑点、交易佣金与 A 股 T+1/印花税约束，但历史业绩不代表未来收益保证；实盘托管前建议先在仿真托管盘验证并配置最大回撤硬熔断。
          </div>
        </div>
      )}
    </div>
  );
};
