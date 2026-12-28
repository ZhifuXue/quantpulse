import React, { useState } from 'react';
import { api } from '../lib/api';
import type {
  CustomScript,
  MarketFrequencyProfile,
  MultiBatchReport,
  SymbolFusionSpec,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';

interface Props {
  scripts: CustomScript[];
  marketPresets: MarketFrequencyProfile[];
  watchlist: WatchlistItem[];
  activeBrokerId?: string;
  accountEquity?: number;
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

const FUSION_QUICK_SYMS = [
  'sh600519', 'sz300750', 'sz002594', 'sh601318', 'sh510300', 'sz000858',
  'sz000001', 'sh600036', 'sh601899', 'sz000333', 'sh600900', 'sz300059',
  'usNVDA', 'usTSLA', 'hk00700', 'XAUUSD', 'BTCUSDT', 'ETHUSDT',
];

export const ScriptStudio: React.FC<Props> = ({
  scripts,
  marketPresets,
  watchlist,
  activeBrokerId,
  accountEquity,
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
  const [testSymbol, setTestSymbol] = useState('sh600519');
  const [testInterval, setTestInterval] = useState('1d');
  const [riskLevel, setRiskLevel] = useState(88);
  const [validationMsg, setValidationMsg] = useState('');
  const [mbReport, setMbReport] = useState<MultiBatchReport | null>(null);
  const [running, setRunning] = useState(false);
  const [fusionSym, setFusionSym] = useState('sh600519');
  const [fusionBusy, setFusionBusy] = useState(false);
  const [activeFusionSpec, setActiveFusionSpec] = useState<SymbolFusionSpec | null>(null);

  const handleSynthesizeFusion = async (symArg?: string, save = false) => {
    const sym = (symArg || fusionSym).trim();
    if (!sym) return;
    setFusionBusy(true);
    try {
      const res = await api.getSymbolFusionScript(sym, save);
      setActiveFusionSpec(res.spec);
      loadScript(res.script, res.spec.symbol, res.spec.recommendedInterval);
      if (save && 'scripts' in res && Array.isArray(res.scripts) && res.scripts.length > 0) {
        onScriptsChanged(res.scripts);
      }
      setValidationMsg(`已为【${res.spec.displayName || res.spec.symbol}】融合生成专属 JS 策略（原型：${res.spec.archetypeLabel} · 推荐周期：${res.spec.recommendedInterval} · 数据源：${res.dataSource}），点击「10批+5极端回测」即可实盘验证！`);
      onNotify(`已合成 ${res.spec.symbol} 专属多基因融合策略脚本`);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setValidationMsg(`合成失败：${msg}`);
      onNotify(`合成失败：${msg}`);
    } finally {
      setFusionBusy(false);
    }
  };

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
      onNotify(`策略脚本《${res.script.name}》已保存并实时同步至运行引擎`);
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
    try {
      // Always validate & save the current editor buffer BEFORE deploying so unsaved edits never deploy stale code!
      const saved = await api.saveScript({
        id: selectedId || undefined,
        name,
        language,
        description,
        riskTier: 3,
        code,
      });
      onScriptsChanged(saved.scripts);
      const sid = saved.script.id;
      setSelectedId(sid);

      const targetBroker = activeBrokerId || 'paper';
      const alloc =
        accountEquity && accountEquity > 0
          ? Math.max(1000, Math.round(accountEquity * 0.25))
          : targetBroker === 'paper'
            ? 200000
            : 25000;

      await onDeployBot({
        name: `${testSymbol} · ${name}`,
        brokerId: targetBroker,
        symbol: testSymbol,
        interval: testInterval,
        strategyId: `custom:${sid}`,
        riskLevel,
        allocatedCash: alloc,
        autoStart: true,
      });
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setValidationMsg(`部署失败：${msg}`);
      onNotify(`部署失败：${msg}`);
    }
  };

  const handleDeleteScript = async (sc: CustomScript, e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      const res = await api.deleteScript(sc.id);
      onScriptsChanged(res.scripts);
      if (selectedId === sc.id) {
        if (res.scripts.length > 0) {
          loadScript(res.scripts[0]);
        } else {
          setSelectedId('');
        }
      }
      onNotify(`已删除脚本「${sc.name}」`);
    } catch (err: unknown) {
      onNotify(`删除失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const hasTestSymbolInWatchlist = watchlist.some((w) => w.symbol.toLowerCase() === testSymbol.toLowerCase());

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* One-Symbol-One-Strategy Apex Fusion Generator */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)' }}>
        <div className="qp-card-header" style={{ marginBottom: 10 }}>
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>一品种一策 · 全脚本优点融合专属生成器</h2>
            <div className="qp-card-sub">
              自动融合巨鲸低熵滤波、Pocket-Pivot 凸性突破、RSI(3) 弹簧晋升主升、洗盘二进宫、外汇 ATR 双模反扫损与三阶变色龙棘轮（23 大主力预标定 + 任意代码自适应 DNA）
            </div>
          </div>
          <span className="qp-tag green">零切片反射 · 极速沙箱</span>
        </div>

        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center', marginBottom: 10 }}>
          <input
            className="qp-input mono"
            style={{ width: 145 }}
            value={fusionSym}
            onChange={(e) => setFusionSym(e.target.value)}
            placeholder="如 usNVDA / sh600519"
          />
          <button
            className="qp-btn qp-btn-primary"
            disabled={fusionBusy}
            onClick={() => handleSynthesizeFusion(fusionSym, false)}
          >
            {fusionBusy ? '正在合成...' : '一键融合生成该品种最强脚本'}
          </button>
          <button
            className="qp-btn"
            disabled={fusionBusy}
            onClick={() => handleSynthesizeFusion(fusionSym, true)}
          >
            合成并保存到脚本库
          </button>
        </div>

        <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap', marginBottom: activeFusionSpec ? 10 : 0 }}>
          {FUSION_QUICK_SYMS.map((sym) => (
            <button
              key={sym}
              type="button"
              className={`qp-btn qp-btn-sm mono ${fusionSym.toLowerCase() === sym.toLowerCase() ? 'qp-btn-primary' : ''}`}
              style={{ height: 24, padding: '0 8px', fontSize: 11 }}
              onClick={() => {
                setFusionSym(sym);
                handleSynthesizeFusion(sym, false);
              }}
            >
              {sym}
            </button>
          ))}
        </div>

        {activeFusionSpec && (
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center', paddingTop: 8, borderTop: '1px solid var(--border-hairline)', fontSize: 11.5 }}>
            <strong className="mono">{activeFusionSpec.symbol}</strong>
            <span className="qp-tag blue">{activeFusionSpec.archetypeLabel}</span>
            <span className="qp-tag mono">推荐 {activeFusionSpec.recommendedInterval}</span>
            {activeFusionSpec.fusedGenes.map((g) => (
              <span key={g} className="qp-tag green">{g}</span>
            ))}
          </div>
        )}
      </div>

      {/* Dedicated Per-Market Optimal Frequency Custom Scripts Showcase */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>分市场最优频率定制脚本（一键加载 · 针对各市场微结构量身打造）</h2>
            <div className="qp-card-sub">
              A股避开 T+1 与印花税磨损（1d/60m） · 美股吃透 T+0 长波复利（1d/60m） · 外汇/黄金与币圈 24h 双向频段（1d/4h/1h）
            </div>
          </div>
          <span className="qp-tag blue">5 大市场专属脚本内置</span>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(165px, 1fr))', gap: 10 }}>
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
      <div style={{ display: 'grid', gridTemplateColumns: '250px minmax(0, 1fr)', gap: 14, alignItems: 'start' }}>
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
                  <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                    <span className="qp-tag mono" style={{ fontSize: 10 }}>{sc.language.toUpperCase()}</span>
                    {!sc.id.startsWith('tpl_') && (
                      <button
                        type="button"
                        title="删除自定义脚本"
                        onClick={(e) => handleDeleteScript(sc, e)}
                        style={{
                          border: 'none',
                          background: 'transparent',
                          color: 'var(--text-muted)',
                          cursor: 'pointer',
                          fontSize: 12,
                          lineHeight: 1,
                          padding: '1px 3px',
                        }}
                      >
                        ✕
                      </button>
                    )}
                  </div>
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
              downsideVol(p) · upsideVol(p) · ofi(p) · pocketPivot(p)<br />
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
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14, minWidth: 0 }}>
          <div className="qp-card">
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(120px, 1fr))', gap: 8, marginBottom: 10 }}>
              <input className="qp-input" value={name} onChange={(e) => setName(e.target.value)} placeholder="策略名称" />
              <select className="qp-select" value={language} onChange={(e) => setLanguage(e.target.value as 'js' | 'python')}>
                <option value="js">JS 沙箱</option>
                <option value="python">Python 3</option>
              </select>
              <select className="qp-select" value={testSymbol} onChange={(e) => setTestSymbol(e.target.value)}>
                {!hasTestSymbolInWatchlist && testSymbol && (
                  <option value={testSymbol}>{testSymbol}（自定义）</option>
                )}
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
              <div style={{ fontSize: 12, color: /错误|失败|error|超时|熔断|异常|拦截|无法|必须/i.test(validationMsg) ? 'var(--danger)' : 'var(--emerald)', fontWeight: 550 }}>
                {validationMsg || '提示：内置池化高速 Go JS 沙箱（260根滑窗，120ms 防卡死熔断），默认拉取最高 2,400 根真数据执行 10 批次 + 5 大极端行情全量验证。'}
              </div>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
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
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 8 }}>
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
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 7, marginBottom: 12 }}>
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
