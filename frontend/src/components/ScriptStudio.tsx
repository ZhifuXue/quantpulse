import React, { useState } from 'react';
import { api } from '../lib/api';
import type {
  CustomScript,
  MarketFrequencyProfile,
  MultiBatchReport,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';

interface Props {
  scripts: CustomScript[];
  marketPresets: MarketFrequencyProfile[];
  watchlist: WatchlistItem[];
  theme: 'light' | 'dark';
  onScriptsChanged: (scripts: CustomScript[]) => void;
  onDeployBot: (payload: Record<string, unknown>) => Promise<void>;
  onNotify: (msg: string) => void;
}

const MARKET_SYMBOL_MAP: Record<string, string> = {
  CN_STOCK: 'sh601318',
  US_STOCK: 'usNVDA',
  HK_STOCK: 'hk00700',
  FOREX: 'XAUUSD',
  CRYPTO: 'BTCUSDT',
};

export const ScriptStudio: React.FC<Props> = ({
  scripts,
  marketPresets,
  watchlist,
  theme,
  onScriptsChanged,
  onDeployBot,
  onNotify,
}) => {
  const initial = scripts[0];
  const [selectedId, setSelectedId] = useState(initial?.id || '');
  const [name, setName] = useState(initial?.name || '我的自定义 Alpha 策略');
  const [language, setLanguage] = useState<'js' | 'python'>(initial?.language || 'js');
  const [description, setDescription] = useState(initial?.description || '');
  const [code, setCode] = useState(initial?.code || '');
  const [testSymbol, setTestSymbol] = useState('sh601318');
  const [testInterval, setTestInterval] = useState('1d');
  const [riskLevel, setRiskLevel] = useState(82);
  const [validationMsg, setValidationMsg] = useState('');
  const [mbReport, setMbReport] = useState<MultiBatchReport | null>(null);
  const [running, setRunning] = useState(false);

  const loadScript = (sc: CustomScript, recommendedSymbol?: string, recommendedInterval?: string) => {
    setSelectedId(sc.id);
    setName(sc.name);
    setLanguage(sc.language);
    setDescription(sc.description);
    setCode(sc.code);
    setValidationMsg('');
    if (recommendedSymbol) setTestSymbol(recommendedSymbol);
    if (recommendedInterval) setTestInterval(recommendedInterval);
  };

  const handleLoadMarketPreset = (preset: MarketFrequencyProfile) => {
    const sc = scripts.find((s) => s.id === preset.tailoredScriptId);
    const sym = MARKET_SYMBOL_MAP[preset.market] || 'sh601318';
    if (sc) {
      loadScript(sc, sym, preset.optimalInterval);
      onNotify(`已加载【${preset.marketName}】专属实证优化脚本（推荐周期 ${preset.optimalInterval}）`);
    } else {
      setTestSymbol(sym);
      setTestInterval(preset.optimalInterval);
    }
  };

  const handleValidate = async () => {
    try {
      const res = await api.validateScript(language, code);
      if (res.ok) {
        setValidationMsg(`校验通过：${res.message}`);
      } else {
        setValidationMsg(`语法错误：${res.error}`);
      }
    } catch (e: unknown) {
      setValidationMsg(String(e));
    }
  };

  const handleSave = async () => {
    try {
      const res = await api.saveScript({
        id: selectedId || undefined,
        name,
        language,
        description,
        riskTier: 3,
        code,
      });
      onScriptsChanged(res.scripts);
      setSelectedId(res.script.id);
      onNotify(`策略脚本《${res.script.name}》已保存至本地加密工作区`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleBacktest = async () => {
    if (language !== 'js') {
      onNotify('长周期 10 批次 + 5 大极端行情压测请使用内置零依赖池化 JS 沙箱引擎；Python 脚本可直接保存并挂载到全托管机器人实时运行。');
      return;
    }
    setRunning(true);
    try {
      const res = await api.runMultiBatchBacktest({
        symbol: testSymbol,
        interval: testInterval,
        customCode: code,
        riskLevel,
        initialCapital: 1000000,
        slippageBps: 3.0,
        limit: 2400,
      });
      setMbReport(res.report);
      setValidationMsg(res.report.plainExplanation);
    } catch (e: unknown) {
      setValidationMsg(`回测错误：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setRunning(false);
    }
  };

  const handleDeployCustom = async () => {
    let sid = selectedId;
    if (!sid) {
      const res = await api.saveScript({ name, language, description, riskTier: 3, code });
      onScriptsChanged(res.scripts);
      sid = res.script.id;
      setSelectedId(sid);
    }
    await onDeployBot({
      name: `${testSymbol} · ${name}`,
      brokerId: 'paper',
      symbol: testSymbol,
      interval: testInterval,
      strategyId: `custom:${sid}`,
      riskLevel,
      allocatedCash: 200000,
      autoStart: true,
    });
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Dedicated Per-Market Optimal Frequency Custom Scripts Showcase */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>分市场最优频率定制脚本（一键加载 · 针对各市场微结构量身打造）</h2>
            <div className="qp-card-sub">
              A股避开 T+1 与印花税磨损（60m/日线） · 美股吃透 T+0 零佣 VWAP（15m） · 外汇/黄金与币圈 24h 极速频段（5m/15m）
            </div>
          </div>
          <span className="qp-tag blue">5 大市场专属脚本内置</span>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 10 }}>
          {marketPresets.map((p) => {
            const active = selectedId === p.tailoredScriptId;
            return (
              <div
                key={p.market}
                onClick={() => handleLoadMarketPreset(p)}
                style={{
                  border: `1px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                  background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                  borderRadius: 10,
                  padding: '11px 12px',
                  cursor: 'pointer',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 6,
                }}
              >
                <div style={{ fontWeight: 650, fontSize: 12.5 }}>{p.marketName.split(' (')[0]}</div>
                <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                  <span className="qp-tag blue mono">{p.optimalInterval}</span>
                  <span className="qp-tag mono">巡检 {p.recommendedPollSec}s</span>
                </div>
                <div style={{ fontSize: 11, color: 'var(--text-secondary)', lineHeight: 1.45 }}>
                  {p.settlementRule}
                </div>
                <div style={{ fontSize: 11, color: 'var(--text-muted)', lineHeight: 1.4 }}>
                  {p.cadenceRationale}
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* Main IDE Workspace */}
      <div style={{ display: 'grid', gridTemplateColumns: '260px 1fr', gap: 14, alignItems: 'start' }}>
        {/* Saved Scripts List */}
        <div className="qp-card" style={{ padding: 12 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
            <span style={{ fontWeight: 650, fontSize: 13 }}>我的策略脚本库 ({scripts.length})</span>
            <button
              className="qp-btn qp-btn-sm qp-btn-primary"
              onClick={() => {
                setSelectedId('');
                setName('新自定义策略');
                setLanguage('js');
                setDescription('自定义量化脚本');
                setCode(`function onBar(ctx) {\n  if (ctx.barCount < 30) return { action: "HOLD", reason: "预热" };\n  const fast = ctx.ta.ema(10);\n  const slow = ctx.ta.ema(30);\n  if (ctx.positionWeight <= 0.01 && fast > slow) {\n    return { action: "BUY", weight: 0.6, stopLossPct: 0.04, takeProfitPct: 0.12, reason: "EMA金叉买入" };\n  }\n  if (ctx.positionWeight > 0.01 && fast < slow) {\n    return { action: "CLOSE", weight: 0, reason: "EMA死叉平仓" };\n  }\n  return { action: "HOLD", weight: ctx.positionWeight, reason: "观察" };\n}\n`);
              }}
            >
              + 新建
            </button>
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            {scripts.map((sc) => (
              <div
                key={sc.id}
                onClick={() => loadScript(sc)}
                style={{
                  padding: '9px 10px',
                  borderRadius: 8,
                  cursor: 'pointer',
                  border: `1px solid ${selectedId === sc.id ? 'var(--accent-border)' : 'var(--border-hairline)'}`,
                  background: selectedId === sc.id ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 6, alignItems: 'center' }}>
                  <span style={{ fontWeight: 600, fontSize: 12.2 }}>{sc.name}</span>
                  <span className="qp-tag mono" style={{ fontSize: 10 }}>{sc.language.toUpperCase()}</span>
                </div>
                <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 4, lineHeight: 1.4 }}>
                  {sc.description}
                </div>
              </div>
            ))}
          </div>

          <div style={{ marginTop: 14, padding: 10, borderRadius: 8, background: 'var(--bg-subtle)', fontSize: 11.5, color: 'var(--text-secondary)' }}>
            <div style={{ fontWeight: 650, marginBottom: 6 }}>内置反机构 TA 函数 (`ctx.ta.*`)</div>
            <div className="mono" style={{ lineHeight: 1.7, fontSize: 11 }}>
              downsideVol(p) · upsideVol(p)<br />
              hma(p) · hmaAt(p,lag) · emaAt(p,lag)<br />
              highest(p) · lowest(p) · peakHigh(p)<br />
              entropy(p) · fractalDim(p) · troughLow(p)<br />
              whaleFlow(p) · skew(p)<br />
              ema(p) · sma(p) · rsi(p) · atr(p)<br />
              vwap(p) · adx(p) · zscore(p) · er(p)<br />
              kalman() · supertrend(p,m) · bollinger(p,m)<br />
              action: BUY | SELL | CLOSE | SHORT
            </div>
          </div>
        </div>

        {/* Code Editor & Instant 10-Batch + 5-Extreme-Regime Backtest Output */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="qp-card">
            <div style={{ display: 'grid', gridTemplateColumns: '1.4fr 105px 145px 86px 108px', gap: 8, marginBottom: 10 }}>
              <input className="qp-input" value={name} onChange={(e) => setName(e.target.value)} placeholder="策略名称" />
              <select className="qp-select" value={language} onChange={(e) => setLanguage(e.target.value as 'js' | 'python')}>
                <option value="js">JS 沙箱</option>
                <option value="python">Python 3</option>
              </select>
              <select className="qp-select" value={testSymbol} onChange={(e) => setTestSymbol(e.target.value)}>
                {watchlist.map((w) => (
                  <option key={w.symbol} value={w.symbol}>{w.name} ({w.symbol})</option>
                ))}
              </select>
              <select className="qp-select" value={testInterval} onChange={(e) => setTestInterval(e.target.value)}>
                <option value="15m">15m</option>
                <option value="60m">60m</option>
                <option value="4h">4h</option>
                <option value="1d">1d</option>
              </select>
              <select className="qp-select" value={riskLevel} onChange={(e) => setRiskLevel(Number(e.target.value))}>
                <option value={32}>稳健 (32)</option>
                <option value={58}>均衡 (58)</option>
                <option value={82}>进取 (82)</option>
                <option value={94}>极端激进(94)</option>
              </select>
            </div>

            <textarea
              className="qp-textarea"
              rows={17}
              spellCheck={false}
              value={code}
              onChange={(e) => setCode(e.target.value)}
            />

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 10, flexWrap: 'wrap', gap: 8 }}>
              <div style={{ fontSize: 12, color: validationMsg.includes('错误') ? 'var(--danger)' : 'var(--emerald)', fontWeight: 550 }}>
                {validationMsg || '提示：内置池化高速 Go JS 沙箱（260根滑窗，120ms 防卡死熔断），默认拉取最高 2,400 根真数据执行 10 批次 + 5 大极端行情全量验证。'}
              </div>
              <div style={{ display: 'flex', gap: 8 }}>
                <button className="qp-btn" onClick={handleValidate}>语法校验</button>
                <button className="qp-btn" disabled={running} onClick={handleBacktest}>
                  {running ? '10批次+极端验证中...' : '10批次+极端行情全量验证'}
                </button>
                <button className="qp-btn" onClick={handleSave}>保存脚本</button>
                <button className="qp-btn qp-btn-primary" onClick={handleDeployCustom}>部署全托管</button>
              </div>
            </div>
          </div>

          {mbReport && (
            <div className="qp-card">
              <div className="qp-card-header">
                <div>
                  <h3 className="qp-card-title">
                    10 批次 + 5 大极端行情全量成绩单 ({mbReport.symbol} · {mbReport.interval} · 数据源 {mbReport.dataSource} · {mbReport.totalBars} 根真K线)
                  </h3>
                  <div className="qp-card-sub">{mbReport.plainExplanation}</div>
                </div>
                <span className={`qp-tag ${mbReport.safetyGrade.startsWith('S') ? 'green' : mbReport.safetyGrade.startsWith('A') ? 'blue' : 'amber'}`}>
                  {mbReport.safetyGrade}
                </span>
              </div>

              {(mbReport.stressRegimes || []).length > 0 && (
                <div style={{ marginBottom: 12 }}>
                  <div style={{ fontSize: 12, fontWeight: 650, marginBottom: 6 }}>5 大真实历史极端行情窗口抗压测试</div>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 8 }}>
                    {(mbReport.stressRegimes || []).map((sr) => (
                      <div key={sr.regimeId} style={{ padding: '8px 10px', borderRadius: 9, border: `1px solid ${sr.survived ? 'var(--border-hairline)' : 'var(--danger)'}`, background: 'var(--bg-canvas)' }}>
                        <div style={{ fontSize: 11.5, fontWeight: 650, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                          <span>{sr.label}</span>
                          <span className={`qp-tag ${sr.survived ? 'green' : 'red'}`} style={{ fontSize: 10 }}>{sr.survived ? '通过' : '警戒'}</span>
                        </div>
                        <div className="mono" style={{ fontSize: 10, color: 'var(--text-muted)', marginTop: 2 }}>{sr.startTime.slice(0, 10)} ~ {sr.endTime.slice(0, 10)}</div>
                        <div className={`mono ${sr.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontSize: 15, fontWeight: 700, marginTop: 3 }}>
                          {sr.returnPct >= 0 ? '+' : ''}{sr.returnPct.toFixed(2)}%
                        </div>
                        <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                          基准 {sr.benchmarkPct >= 0 ? '+' : ''}{sr.benchmarkPct.toFixed(1)}% · DD -{sr.maxDrawdownPct.toFixed(1)}%
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              <div style={{ fontSize: 12, fontWeight: 650, marginBottom: 6 }}>
                10 批次零重叠历史分段盲测（盈利 {mbReport.positiveBatches}/{mbReport.batches.length} · 不亏 {mbReport.nonNegativeBatches}/{mbReport.batches.length} · 全周期 {mbReport.full.totalReturnPct >= 0 ? '+' : ''}{mbReport.full.totalReturnPct.toFixed(2)}% · 回撤 -{mbReport.full.maxDrawdownPct.toFixed(2)}%）
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 7, marginBottom: 12 }}>
                {mbReport.batches.map((bm) => (
                  <div key={bm.batchIndex} style={{ padding: '7px 9px', borderRadius: 8, border: '1px solid var(--border-hairline)', background: 'var(--bg-canvas)' }}>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>{bm.label} ({bm.barsCount}根)</div>
                    <div className={`mono ${bm.returnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontSize: 14, fontWeight: 700, marginTop: 2 }}>
                      {bm.returnPct >= 0 ? '+' : ''}{bm.returnPct.toFixed(2)}%
                    </div>
                    <div className="mono" style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                      基准 {bm.benchmarkPct >= 0 ? '+' : ''}{bm.benchmarkPct.toFixed(1)}% · DD -{bm.maxDrawdownPct.toFixed(1)}%
                    </div>
                  </div>
                ))}
              </div>

              <EquityChart points={mbReport.full.equityCurve} height={210} theme={theme} showBenchmark />
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
