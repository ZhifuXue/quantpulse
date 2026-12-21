import React, { useState } from 'react';
import type {
  AccountSnapshot,
  BotInstance,
  BrokerProfile,
  EquityPoint,
  MarketFrequencyProfile,
  Position,
  Quote,
  RiskConfig,
  StrategyMeta,
  WatchlistItem,
} from '../types/quant';
import { EquityChart } from './EquityChart';
import { SmartAutopilotWizard } from './SmartAutopilotWizard';

interface Props {
  account: AccountSnapshot;
  positions: Position[];
  equityHistory: EquityPoint[];
  bots: BotInstance[];
  quotes: Quote[];
  watchlist: WatchlistItem[];
  brokers: BrokerProfile[];
  strategies: StrategyMeta[];
  marketPresets: MarketFrequencyProfile[];
  risk: RiskConfig;
  theme: 'light' | 'dark';
  uiMode: 'beginner' | 'pro';
  onOpenSymbol: (symbol: string) => void;
  onBotAction: (id: string, action: 'start' | 'pause' | 'run_once') => Promise<void>;
  onDeleteBot: (id: string) => Promise<void>;
  onQuickCreateBot: (payload: Record<string, unknown>) => Promise<void>;
  onAutopilotLaunched: (bots: BotInstance[], risk: RiskConfig, account: AccountSnapshot, msg: string) => void;
  onNotify: (msg: string) => void;
  onJumpTab: (tab: string) => void;
}

export const CommandCenter: React.FC<Props> = ({
  account,
  positions,
  equityHistory,
  bots,
  quotes,
  watchlist,
  brokers,
  strategies,
  marketPresets,
  risk,
  theme,
  uiMode,
  onOpenSymbol,
  onBotAction,
  onDeleteBot,
  onQuickCreateBot,
  onAutopilotLaunched,
  onNotify,
  onJumpTab,
}) => {
  const [quickSym, setQuickSym] = useState('sh600519');
  const [quickStrat, setQuickStrat] = useState('symbol_apex_fusion');
  const [quickBroker, setQuickBroker] = useState('paper');
  const [quickCash, setQuickCash] = useState(300000);
  const [creating, setCreating] = useState(false);

  const runningBots = bots.filter((b) => b.status === 'running').length;
  const pnlClass = account.todayPnl >= 0 ? 'pos' : 'neg';

  const handleQuickDeploy = async () => {
    setCreating(true);
    try {
      await onQuickCreateBot({
        symbol: quickSym,
        strategyId: quickStrat,
        brokerId: quickBroker,
        allocatedCash: quickCash,
        riskLevel: 88,
        autoStart: true,
      });
    } finally {
      setCreating(false);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Top 4 Institutional KPI Cards */}
      <div className="qp-grid-4">
        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>总资产净值 ({account.currency})</span>
            <span className="qp-tag blue">{account.mode === 'paper' ? '仿真托管' : '实盘直连'}</span>
          </div>
          <div className="qp-kpi-val num">
            {account.equity.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
          </div>
          <div className="qp-kpi-foot num">
            <span>可用资金 {account.cash.toLocaleString(undefined, { maximumFractionDigits: 0 })}</span>
            <span>·</span>
            <span>持仓 {positions.length} 笔</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>累计 / 当日净盈亏</span>
            <span className={`qp-tag ${account.todayPnl >= 0 ? 'green' : 'red'}`}>
              {account.todayPnlPct >= 0 ? '+' : ''}{account.todayPnlPct.toFixed(2)}%
            </span>
          </div>
          <div className={`qp-kpi-val num ${pnlClass}`}>
            {account.todayPnl >= 0 ? '+' : ''}
            {account.todayPnl.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
          </div>
          <div className="qp-kpi-foot num">
            <span>已实现 {account.realizedPnl >= 0 ? '+' : ''}{account.realizedPnl.toFixed(2)}</span>
            <span>·</span>
            <span>浮动 {account.unrealizedPnl >= 0 ? '+' : ''}{account.unrealizedPnl.toFixed(2)}</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>全托管机器人集群</span>
            <span className={`qp-tag ${runningBots > 0 ? 'green' : ''}`}>{runningBots} 运行中</span>
          </div>
          <div className="qp-kpi-val num">
            {runningBots} <span style={{ fontSize: 15, fontWeight: 500, color: 'var(--text-muted)' }}>/ {bots.length}</span>
          </div>
          <div className="qp-kpi-foot">
            <span>已按多批次真数据最优频率自动调度</span>
          </div>
        </div>

        <div className="qp-card">
          <div className="qp-kpi-label">
            <span>硬风控守护水位</span>
            <span className={`qp-tag ${risk.killSwitchActive ? 'red' : 'green'}`}>
              {risk.killSwitchActive ? '熔断已激活' : '守护正常'}
            </span>
          </div>
          <div className="qp-kpi-val num">
            -{account.drawdownPct.toFixed(2)}%
          </div>
          <div className="qp-kpi-foot num">
            <span>回撤红线 -{risk.maxDrawdownPct}%</span>
            <span>·</span>
            <span>日亏熔断 -{risk.maxDailyLossPct}%</span>
          </div>
        </div>
      </div>

      {/* Zero-Friction Beginner 3-Step Smart Autopilot Wizard */}
      <SmartAutopilotWizard
        watchlist={watchlist}
        brokers={brokers}
        killSwitchActive={risk.killSwitchActive}
        onLaunched={onAutopilotLaunched}
        onNotify={onNotify}
        onOpenSymbol={onOpenSymbol}
        onOpenConnectWizard={() => onJumpTab('brokers')}
      />

      {/* Main Split: Equity Curve + (Pro mode only) Manual Quick Deploy */}
      <div style={{ display: 'grid', gridTemplateColumns: uiMode === 'pro' ? '1.65fr 1fr' : '1fr', gap: 14 }}>
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title">账户实时净值与水下回撤曲线</h2>
              <div className="qp-card-sub">本地零延迟撮合与实盘同步 · 严格复式记账校验</div>
            </div>
            <button className="qp-btn qp-btn-sm" onClick={() => onJumpTab('strategies')}>
              进入逐品种真数据体检总表 →
            </button>
          </div>
          <EquityChart points={equityHistory} height={240} theme={theme} showBenchmark />
        </div>

        {uiMode === 'pro' && (
          <div className="qp-card" style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between' }}>
            <div>
              <div className="qp-card-header">
                <div>
                  <h2 className="qp-card-title">专业手动部署托管实例</h2>
                  <div className="qp-card-sub">自定义指定单一标的、策略与资金</div>
                </div>
                <span className="qp-tag amber">默认进取最高收益 · 牛熊全周期</span>
              </div>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>交易标的</label>
                  <select className="qp-select" value={quickSym} onChange={(e) => setQuickSym(e.target.value)}>
                    {watchlist.map((w) => (
                      <option key={w.symbol} value={w.symbol}>{w.name} ({w.symbol})</option>
                    ))}
                  </select>
                </div>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>核心策略</label>
                  <select className="qp-select" value={quickStrat} onChange={(e) => setQuickStrat(e.target.value)}>
                    {strategies.map((s) => (
                      <option key={s.id} value={s.id}>
                        [{s.riskLabel}] {s.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="qp-grid-2">
                  <div>
                    <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>交易通道</label>
                    <select className="qp-select" value={quickBroker} onChange={(e) => setQuickBroker(e.target.value)}>
                      <option value="paper">高仿真模拟托管</option>
                      <option value="tencent">腾讯自选股 (免翻墙)</option>
                      <option value="ths">同花顺 / QMT (免翻墙)</option>
                      <option value="mt5">MetaTrader 5</option>
                      <option value="mt4">MetaTrader 4</option>
                      <option value="binance">币安 Binance</option>
                      <option value="okx">欧易 OKX</option>
                    </select>
                  </div>
                  <div>
                    <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>分配托管资金</label>
                    <input
                      type="number"
                      className="qp-input num"
                      value={quickCash}
                      min={1000}
                      step={10000}
                      onChange={(e) => setQuickCash(Number(e.target.value))}
                    />
                  </div>
                </div>
              </div>
            </div>

            <button
              className="qp-btn qp-btn-primary"
              style={{ width: '100%', marginTop: 14, height: 38 }}
              disabled={creating || risk.killSwitchActive}
              onClick={handleQuickDeploy}
            >
              {creating ? '正在初始化托管引擎...' : '立即启动全托管机器人'}
            </button>
          </div>
        )}
      </div>

      {/* Active Autonomous Bots */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title">正在运行的全托管策略实例</h2>
            <div className="qp-card-sub">内置 T+1 防误卖、防乌龙指、最大回撤熔断及可选 AI 协同决策</div>
          </div>
          <span className="qp-tag">{marketPresets.length} 大市场频率已自动校准</span>
        </div>

        {bots.length === 0 ? (
          <div style={{ padding: '22px 0', textAlign: 'center', color: 'var(--text-muted)' }}>
            暂无托管机器人。可在上方「一键启动全托管交易」或进入「策略矩阵」回测后一键部署。
          </div>
        ) : (
          <div className="qp-table-wrap">
            <table className="qp-table">
              <thead>
                <tr>
                  <th>实例名称</th>
                  <th>标的 / 通道</th>
                  <th>市场定制频率</th>
                  <th>状态</th>
                  <th>最新信号与决策依据</th>
                  <th className="qp-right">巡检 / 成交</th>
                  <th className="qp-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {bots.map((b) => (
                  <tr key={b.id}>
                    <td style={{ fontWeight: 600 }}>{b.name}</td>
                    <td>
                      <button
                        className="qp-btn qp-btn-sm"
                        style={{ padding: '0 8px' }}
                        onClick={() => onOpenSymbol(b.symbol)}
                      >
                        <span className="mono">{b.symbol}</span> · {b.brokerId.toUpperCase()}
                      </button>
                    </td>
                    <td>
                      <span className="qp-tag blue mono">
                        {b.interval} / 每{b.pollIntervalSec || 10}s
                      </span>
                    </td>
                    <td>
                      <span className={`qp-tag ${b.status === 'running' ? 'green' : b.status === 'halted' ? 'red' : 'amber'}`}>
                        {b.status === 'running' ? '托管运行中' : b.status === 'halted' ? '风控挂起' : '已暂停'}
                      </span>
                    </td>
                    <td style={{ maxWidth: 340 }}>
                      <div style={{ fontWeight: 600, fontSize: 12 }}>
                        {b.lastSignal} {b.lastPrice > 0 ? <span className="mono">@ {b.lastPrice.toFixed(2)}</span> : null}
                      </div>
                      <div style={{ fontSize: 11.5, color: 'var(--text-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {b.lastError || b.lastReason}
                      </div>
                    </td>
                    <td className="qp-right mono">
                      {b.cyclesRun} / {b.tradesExecuted}
                    </td>
                    <td className="qp-right">
                      <div style={{ display: 'inline-flex', gap: 6 }}>
                        <button className="qp-btn qp-btn-sm" onClick={() => onBotAction(b.id, 'run_once')}>立即巡检</button>
                        {b.status === 'running' ? (
                          <button className="qp-btn qp-btn-sm" onClick={() => onBotAction(b.id, 'pause')}>暂停</button>
                        ) : (
                          <button className="qp-btn qp-btn-sm qp-btn-primary" onClick={() => onBotAction(b.id, 'start')}>启动</button>
                        )}
                        <button className="qp-btn qp-btn-sm qp-btn-danger" onClick={() => onDeleteBot(b.id)}>移除</button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Live Multi-Market Watchlist Grid */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title">全球多市场实时行情看板</h2>
            <div className="qp-card-sub">A股/港股/美股通过腾讯自选股与同花顺免翻墙直连 · 外汇/黄金与币安/OKX 毫秒同步</div>
          </div>
          <button className="qp-btn qp-btn-sm" onClick={() => onJumpTab('terminal')}>打开实盘终端 →</button>
        </div>
        <div className="qp-grid-4">
          {quotes.map((q) => {
            const up = q.changePct >= 0;
            return (
              <div
                key={q.symbol}
                onClick={() => onOpenSymbol(q.symbol)}
                style={{
                  border: '1px solid var(--border-hairline)',
                  borderRadius: 10,
                  padding: '11px 13px',
                  cursor: 'pointer',
                  background: 'var(--bg-canvas)',
                  transition: 'border-color 0.12s ease',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                  <span style={{ fontWeight: 650, fontSize: 13 }}>{q.displayName || q.symbol}</span>
                  <span className={`qp-tag ${q.directChina ? 'green' : ''}`} style={{ fontSize: 10.5 }}>
                    {q.directChina ? '免翻墙' : q.source.toUpperCase()}
                  </span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline' }}>
                  <span className="mono" style={{ fontSize: 16, fontWeight: 700 }}>
                    {q.price < 10 ? q.price.toFixed(4) : q.price.toFixed(2)}
                  </span>
                  <span className={`mono ${up ? 'pos' : 'neg'}`} style={{ fontWeight: 650, fontSize: 12.5 }}>
                    {up ? '+' : ''}{q.changePct.toFixed(2)}%
                  </span>
                </div>
                <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 3 }}>
                  {q.symbol} · {q.source} · {q.latencyMs > 0 ? `${q.latencyMs}ms` : '缓存'}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};
