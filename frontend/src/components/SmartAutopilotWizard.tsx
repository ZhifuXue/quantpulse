import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode, formatBrokerShortName, formatDataSource, formatInterval } from '../lib/plainText';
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
  preferredBrokers: string[];
}

const MARKET_BUNDLES: MarketBundle[] = [
  {
    id: 'cn_flagship',
    label: 'A股核心龙头（推荐）',
    sub: '贵州茅台 · 宁德时代 · 比亚迪',
    symbols: ['sh600519', 'sz300750', 'sz002594'],
    tag: '最受欢迎',
    preferredBrokers: ['ths', 'tencent'],
  },
  {
    id: 'cn_low_cost',
    label: 'A股低门槛稳健',
    sub: '沪深300ETF · 中国平安 · 招商银行',
    symbols: ['sh510300', 'sh601318', 'sh600036'],
    tag: '几百元可买',
    preferredBrokers: ['ths', 'tencent'],
  },
  {
    id: 'us_tech',
    label: '美股科技巨头',
    sub: '英伟达 · 苹果 · 特斯拉',
    symbols: ['usNVDA', 'usAAPL', 'usTSLA'],
    tag: '美股热门',
    preferredBrokers: ['alpaca'],
  },
  {
    id: 'hk_core',
    label: '港股互联网龙头',
    sub: '腾讯控股 · 美团 · 阿里巴巴',
    symbols: ['hk00700', 'hk03690', 'hk09988'],
    tag: '港股核心',
    preferredBrokers: ['tencent', 'ths'],
  },
  {
    id: 'fx_gold',
    label: '黄金与外汇',
    sub: '现货黄金 · 欧元/美元',
    symbols: ['XAUUSD', 'EURUSD'],
    tag: '涨跌都能赚',
    preferredBrokers: ['mt5', 'mt4'],
  },
  {
    id: 'crypto_bi',
    label: '数字货币（全天交易）',
    sub: '比特币 · 以太坊 · SOL',
    symbols: ['BTCUSDT', 'ETHUSDT', 'SOLUSDT'],
    tag: '24小时运行',
    preferredBrokers: ['binance', 'okx'],
  },
];

const RISK_PROFILES: {
  id: 'conservative' | 'balanced' | 'aggressive';
  short: string;
  desc: string;
}[] = [
  { id: 'aggressive', short: '最高收益（推荐）', desc: '牛市多赚、熊市自动防守' },
  { id: 'balanced', short: '稳健均衡', desc: '收益与安稳兼顾' },
  { id: 'conservative', short: '安全保本优先', desc: '宁可少赚，严控亏损' },
];

const CAPITAL_CHIPS = [100000, 500000, 1000000];

const isRealDirectBroker = (b: BrokerProfile) =>
  b.id !== 'paper' && b.connected && (b.mode === 'bridge' || b.mode === 'native_win32' || b.mode === 'live' || b.mode === 'testnet');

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
  const [brokerId, setBrokerId] = useState<string>(() => {
    const connectedReal =
      brokers.find((b) => (b.id === 'ths' || b.id === 'tencent') && isRealDirectBroker(b)) ||
      brokers.find(isRealDirectBroker);
    return connectedReal ? connectedReal.id : 'paper';
  });
  const [manualBrokerChosen, setManualBrokerChosen] = useState(false);
  const [busyMode, setBusyMode] = useState<'' | 'preview' | 'launch'>('');
  const [reports, setReports] = useState<MultiBatchReport[]>([]);
  const [launchNotes, setLaunchNotes] = useState<string[]>([]);
  const [statusText, setStatusText] = useState<string>('');

  // Auto-match connected real direct broker when switching market bundles (unless user manually picked one)
  useEffect(() => {
    if (manualBrokerChosen) return;
    const bundle = MARKET_BUNDLES.find((b) => b.id === bundleId);
    const prefs = bundle?.preferredBrokers || ['ths', 'tencent'];
    const match = prefs.map((pid) => brokers.find((b) => b.id === pid && isRealDirectBroker(b))).find(Boolean);
    if (match) {
      setBrokerId(match.id);
    } else {
      const anyReal = brokers.find(isRealDirectBroker);
      if (anyReal && brokerId === 'paper') {
        setBrokerId(anyReal.id);
      }
    }
  }, [bundleId, brokers, manualBrokerChosen]);

  const selectedBrokerObj = brokers.find((b) => b.id === brokerId);
  const selectedIsRealDirect = Boolean(selectedBrokerObj && isRealDirectBroker(selectedBrokerObj));
  const riskLabel = RISK_PROFILES.find((r) => r.id === riskProfile)?.short || '最高收益';
  const accountLabel = brokerId === 'paper' ? '免费模拟盘' : formatBrokerShortName(brokerId, brokers);

  const activeSymbols = singleMode
    ? [singleSym]
    : MARKET_BUNDLES.find((b) => b.id === bundleId)?.symbols || ['sh600519', 'sz300750', 'sz002594'];

  const handlePreview = async () => {
    setBusyMode('preview');
    setLaunchNotes([]);
    setStatusText('正在用过去多年的真实历史行情测算收益率和最大回撤，请稍等几秒...');
    try {
      const res = await api.runSymbolMatrix(activeSymbols, riskProfile, 2400);
      setReports(res.reports || []);
      setStatusText(`测算完成！下方展示这 ${res.count} 个品种过去多年的真实历史模拟成绩`);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`提示：${msg}`);
      onNotify(`历史测算失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  const handleLaunch = async () => {
    setBusyMode('launch');
    setLaunchNotes([]);
    setStatusText('正在自动匹配最佳策略并启动全自动托管下单，请稍候...');
    try {
      const res = await api.launchOneClickAutopilot({
        symbols: activeSymbols,
        riskProfile,
        totalCapital: capital,
        brokerId,
      });
      setReports(res.reports || []);
      setLaunchNotes(res.notes || []);
      const plainSummary = selectedIsRealDirect
        ? `已开启 ${res.createdBots.length} 个实盘全自动托管策略（直连 ${formatBrokerShortName(brokerId, brokers)}），软件将 24 小时自动买卖并掉线自愈！`
        : `已成功开启 ${res.createdBots.length} 个自动交易策略！你可以回到「我的持仓」随时查看收益。`;
      setStatusText(plainSummary);
      onLaunched(res.bots, res.risk, res.account, plainSummary);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      setStatusText(`提示：${msg}`);
      onNotify(`启动失败：${msg}`);
    } finally {
      setBusyMode('');
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      {/* CLEAN MAIN CARD: Pick Basket + 1 Giant Launch Button */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '20px 22px' }}>
        <div style={{ marginBottom: 14 }}>
          <h2 className="qp-card-title" style={{ fontSize: 17 }}>选好想买的组合，点一下就开始全自动交易</h2>
          <div className="qp-card-sub" style={{ marginTop: 3 }}>
            默认采用「最高收益 + 硬止损保护」，自动匹配你已直连的实盘账户；随时可在首页一键暂停。
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10, marginBottom: 16 }}>
          {MARKET_BUNDLES.map((b) => {
            const active = !singleMode && bundleId === b.id;
            return (
              <button
                key={b.id}
                type="button"
                onClick={() => {
                  setSingleMode(false);
                  setBundleId(b.id);
                }}
                style={{
                  textAlign: 'left',
                  padding: '12px 14px',
                  borderRadius: 11,
                  border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                  background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                  cursor: 'pointer',
                  color: 'var(--text-primary)',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                  <span style={{ fontWeight: 700, fontSize: 13.5 }}>{b.label}</span>
                  <span className={`qp-tag ${active ? 'blue' : ''}`} style={{ fontSize: 10.5, whiteSpace: 'nowrap' }}>
                    {b.tag}
                  </span>
                </div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{b.sub}</div>
              </button>
            );
          })}
        </div>

        {/* Concise Action Strip */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            flexWrap: 'wrap',
            padding: '12px 14px',
            borderRadius: 11,
            background: selectedIsRealDirect ? 'var(--positive-soft)' : 'var(--bg-canvas)',
            border: `1px solid ${selectedIsRealDirect ? '#a7f3d0' : 'var(--border-hairline)'}`,
          }}
        >
          <div style={{ fontSize: 13, color: 'var(--text-secondary)', display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span className={`qp-tag ${selectedIsRealDirect ? 'green' : 'blue'}`}>
              {selectedIsRealDirect && selectedBrokerObj
                ? `实盘直连 · ${accountLabel}（${formatBrokerMode(selectedBrokerObj.mode)}）`
                : `账户：${accountLabel}`}
            </span>
            <span>风格：<strong>{riskLabel}</strong></span>
            <span>预算：<strong>¥{(capital / 10000).toFixed(capital % 10000 === 0 ? 0 : 1)}万</strong></span>
            {singleMode && <span className="qp-tag">单股：{singleSym}</span>}
          </div>

          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            {!selectedIsRealDirect && onOpenConnectWizard && (
              <button type="button" className="qp-btn" style={{ height: 40 }} onClick={onOpenConnectWizard}>
                ⚡ 接真钱券商
              </button>
            )}
            <button
              type="button"
              id="btn-one-click-autopilot"
              className="qp-btn qp-btn-primary"
              style={{ height: 40, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
              disabled={busyMode !== '' || killSwitchActive}
              onClick={handleLaunch}
            >
              {busyMode === 'launch'
                ? '正在启动全自动交易...'
                : selectedIsRealDirect
                  ? '🚀 启动实盘全自动托管'
                  : '🚀 开始自动赚钱（模拟试跑）'}
            </button>
          </div>
        </div>

        {statusText && (
          <div style={{ marginTop: 12, fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
            <div>{statusText}</div>
            {launchNotes.map((nt, i) => (
              <div key={i} style={{ fontSize: 12, color: 'var(--amber)', marginTop: 3 }}>
                贴心提醒：{nt}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* FOLDED TUNING DRAWER: All custom options neatly tucked away (0 features lost!) */}
      <details className="qp-drawer" id="drawer-autopilot-settings">
        <summary>
          <span>🎛️ 调整预算、交易风格、自选单只股票，或先看历史回测成绩</span>
          <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
        </summary>
        <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div style={{ display: 'flex', alignItems: 'flex-end', gap: 16, flexWrap: 'wrap' }}>
            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>交易风格</div>
              <div className="qp-seg">
                {RISK_PROFILES.map((rp) => (
                  <button
                    key={rp.id}
                    type="button"
                    className={`qp-seg-btn ${riskProfile === rp.id ? 'active' : ''}`}
                    onClick={() => setRiskProfile(rp.id)}
                    title={rp.desc}
                  >
                    {rp.short}
                  </button>
                ))}
              </div>
            </div>

            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>投入预算（元）</div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <input
                  type="number"
                  className="qp-input num"
                  style={{ width: 120, height: 34 }}
                  value={capital}
                  min={5000}
                  step={10000}
                  onChange={(e) => setCapital(Number(e.target.value))}
                />
                {CAPITAL_CHIPS.map((amt) => (
                  <button
                    key={amt}
                    type="button"
                    className={`qp-btn qp-btn-sm ${capital === amt ? 'qp-btn-primary' : ''}`}
                    style={{ height: 32, padding: '0 10px' }}
                    onClick={() => setCapital(amt)}
                  >
                    {amt / 10000}万
                  </button>
                ))}
              </div>
            </div>

            <div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginBottom: 5 }}>执行账户</div>
              <select
                className="qp-select"
                style={{ width: 220, height: 34 }}
                value={brokerId}
                onChange={(e) => {
                  setBrokerId(e.target.value);
                  setManualBrokerChosen(true);
                }}
              >
                <option value="paper">免费模拟盘（新手练手）</option>
                <option value="ths">{formatBrokerShortName('ths', brokers)}</option>
                <option value="tencent">{formatBrokerShortName('tencent', brokers)}</option>
                <option value="mt5">{formatBrokerShortName('mt5', brokers)}</option>
                <option value="mt4">{formatBrokerShortName('mt4', brokers)}</option>
                <option value="binance">{formatBrokerShortName('binance', brokers)}</option>
                <option value="okx">{formatBrokerShortName('okx', brokers)}</option>
                <option value="alpaca">{formatBrokerShortName('alpaca', brokers)}</option>
              </select>
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', paddingTop: 4, borderTop: '1px dashed var(--border-hairline)' }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13, cursor: 'pointer' }}>
              <input type="checkbox" checked={singleMode} onChange={(e) => setSingleMode(e.target.checked)} />
              只托管单只股票
            </label>
            {singleMode && (
              <select className="qp-select" style={{ width: 240, height: 32 }} value={singleSym} onChange={(e) => setSingleSym(e.target.value)}>
                {watchlist.map((w) => (
                  <option key={w.symbol} value={w.symbol}>
                    {w.name} ({w.symbol})
                  </option>
                ))}
              </select>
            )}
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              style={{ marginLeft: 'auto' }}
              disabled={busyMode !== ''}
              onClick={handlePreview}
            >
              {busyMode === 'preview' ? '正在测算历史成绩...' : '📊 先看看历史回测赚了多少'}
            </button>
          </div>
        </div>
      </details>

      {/* Historical Performance Card (Only shown if user explicitly runs Preview) */}
      {reports.length > 0 && (
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h3 className="qp-card-title">真实历史行情测算成绩</h3>
              <div className="qp-card-sub">基于过去多年真实 K 线测算（已扣手续费和印花税）</div>
            </div>
          </div>
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>股票 / 品种</th>
                  <th>自动匹配周期</th>
                  <th className="qp-right">模拟总收益</th>
                  <th className="qp-right">历史上最多回撤</th>
                  <th className="qp-right">极端暴跌抗压</th>
                  <th>数据来源</th>
                </tr>
              </thead>
              <tbody>
                {reports.map((r) => (
                  <tr key={r.symbol}>
                    <td>
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm"
                        style={{ padding: '0 8px', height: 26 }}
                        onClick={() => onOpenSymbol(r.symbol)}
                      >
                        <strong>{r.displayName || r.symbol}</strong>
                        <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>{r.symbol}</span>
                      </button>
                    </td>
                    <td>{formatInterval(r.interval)}</td>
                    <td className={`qp-right mono ${r.full.totalReturnPct >= 0 ? 'pos' : 'neg'}`} style={{ fontWeight: 700 }}>
                      {r.full.totalReturnPct >= 0 ? '+' : ''}{r.full.totalReturnPct.toFixed(1)}%
                    </td>
                    <td className="qp-right mono">-{r.full.maxDrawdownPct.toFixed(1)}%</td>
                    <td className="qp-right mono">{r.extremeSurvivalPct.toFixed(0)}% 通过</td>
                    <td style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                      {formatDataSource(r.dataSource)} · {r.totalBars} 根行情
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
};
