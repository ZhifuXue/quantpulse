import React, { useCallback, useEffect, useState } from 'react';
import { api, connectLiveSocket } from './lib/api';
import type { BootstrapData, Quote } from './types/quant';
import { CommandCenter } from './components/CommandCenter';
import { TradeTerminal } from './components/TradeTerminal';
import { StrategyMatrix } from './components/StrategyMatrix';
import { ScriptStudio } from './components/ScriptStudio';
import { BrokersAndAI } from './components/BrokersAndAI';
import { RiskAndUpdates } from './components/RiskAndUpdates';

type TabKey = 'overview' | 'terminal' | 'strategies' | 'scripts' | 'brokers' | 'risk';

const NAV_ITEMS: { key: TabKey; label: string; title: string; icon: React.ReactNode }[] = [
  {
    key: 'overview',
    label: '总览驾驶舱',
    title: '资产总览与全托管集群',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <rect x="3" y="3" width="7" height="9" rx="2" />
        <rect x="14" y="3" width="7" height="5" rx="2" />
        <rect x="14" y="12" width="7" height="9" rx="2" />
        <rect x="3" y="16" width="7" height="5" rx="2" />
      </svg>
    ),
  },
  {
    key: 'terminal',
    label: '行情与实盘',
    title: '多市场实时行情与风控下单终端',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <path d="M3 17l6-6 4 4 8-8" />
        <path d="M17 7h4v4" />
      </svg>
    ),
  },
  {
    key: 'strategies',
    label: '反机构策略矩阵',
    title: '反机构超额掠食策略矩阵 · 保守到激进',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <polygon points="12 2 2 7 12 12 22 7 12 2" />
        <polyline points="2 17 12 22 22 17" />
        <polyline points="2 12 12 17 22 12" />
      </svg>
    ),
  },
  {
    key: 'scripts',
    label: '分市场脚本工坊',
    title: '分市场最优频率定制脚本工坊',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <polyline points="16 18 22 12 16 6" />
        <polyline points="8 6 2 12 8 18" />
      </svg>
    ),
  },
  {
    key: 'brokers',
    label: '接口与 AI 大脑',
    title: '交易接口与 AI 决策中心',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
      </svg>
    ),
  },
  {
    key: 'risk',
    label: '风控与原地更新',
    title: '硬风控防火墙、审计与零残留原地热更新',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
      </svg>
    ),
  },
];

export default function App() {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [quotes, setQuotes] = useState<Quote[]>([]);
  const [tab, setTab] = useState<TabKey>('overview');
  const [toast, setToast] = useState<string>('');
  const [wsLive, setWsLive] = useState(true);

  const notify = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => {
      setToast((cur) => (cur === msg ? '' : cur));
    }, 4200);
  }, []);

  const loadBootstrap = useCallback(async () => {
    const boot = await api.bootstrap();
    setData(boot);
    document.documentElement.setAttribute('data-theme', boot.preferences.theme || 'light');
    document.documentElement.setAttribute('data-color-scheme', boot.preferences.colorScheme || 'cn_red_up');
    const qRes = await api.getQuotes(boot.watchlist.map((w) => w.symbol));
    setQuotes(qRes.quotes || []);
  }, []);

  useEffect(() => {
    loadBootstrap().catch((e) => notify(`初始化失败: ${e.message}`));
  }, [loadBootstrap, notify]);

  useEffect(() => {
    const stop = connectLiveSocket((topic, payload) => {
      setWsLive(true);
      if (topic === 'quotes' && Array.isArray(payload)) {
        setQuotes(payload as Quote[]);
      } else if (topic === 'account' && payload) {
        setData((prev) => (prev ? { ...prev, account: payload as BootstrapData['account'] } : prev));
      } else if (topic === 'bots' && Array.isArray(payload)) {
        setData((prev) => (prev ? { ...prev, bots: payload as BootstrapData['bots'] } : prev));
      }
    });
    return stop;
  }, []);

  const toggleTheme = async () => {
    if (!data) return;
    const next = data.preferences.theme === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    setData({ ...data, preferences: { ...data.preferences, theme: next } });
    await api.savePreferences({ theme: next }).catch(() => {});
  };

  const toggleColorScheme = async () => {
    if (!data) return;
    const next = data.preferences.colorScheme === 'cn_red_up' ? 'intl_green_up' : 'cn_red_up';
    document.documentElement.setAttribute('data-color-scheme', next);
    setData({ ...data, preferences: { ...data.preferences, colorScheme: next } });
    await api.savePreferences({ colorScheme: next }).catch(() => {});
  };

  const handleToggleKillSwitch = async () => {
    if (!data) return;
    const next = !data.risk.killSwitchActive;
    const res = await api.setKillSwitch(next);
    setData({ ...data, risk: res.risk, bots: res.bots });
    notify(next ? '已触发紧急一键全停熔断：所有托管策略已停止且禁止发单！' : '紧急熔断已解除，系统恢复就绪');
  };

  const handleDeployBot = async (payload: Record<string, unknown>) => {
    try {
      const res = await api.createBot(payload);
      setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
      notify(`全托管机器人已启动：${res.bot.name}（${res.bot.interval} / 每 ${res.bot.pollIntervalSec}s 巡检）`);
    } catch (e: unknown) {
      notify(`启动失败: ${e instanceof Error ? e.message : String(e)}`);
    }
  };

  if (!data) {
    return (
      <div style={{ height: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', color: 'var(--text-secondary)' }}>
        正在启动 QuantPulse 脉动量化原生引擎...
      </div>
    );
  }

  const uiMode: 'beginner' | 'pro' = data.preferences.uiMode === 'pro' ? 'pro' : 'beginner';
  const visibleNavItems =
    uiMode === 'beginner'
      ? NAV_ITEMS.filter((n) => n.key !== 'scripts').map((n) => {
          if (n.key === 'overview') return { ...n, label: '一键智驾总览', title: '一键智驾总览' };
          if (n.key === 'strategies') return { ...n, label: '逐品种真数据体检', title: '逐品种真数据体检' };
          if (n.key === 'terminal') return { ...n, label: '实时行情看盘', title: '实时行情与风控看盘' };
          if (n.key === 'brokers') return { ...n, label: '接入真实账户', title: '接入真实账户与 AI 大脑' };
          if (n.key === 'risk') return { ...n, label: '安全护盾与更新', title: '安全护盾与原地热更新' };
          return n;
        })
      : NAV_ITEMS;

  const setUIMode = async (next: 'beginner' | 'pro') => {
    document.documentElement.setAttribute('data-ui-mode', next);
    setData({ ...data, preferences: { ...data.preferences, uiMode: next } });
    if (next === 'beginner' && tab === 'scripts') {
      setTab('overview');
    }
    await api.savePreferences({ uiMode: next }).catch(() => {});
    notify(next === 'beginner' ? '已切换至【新手极简智驾模式】：保留一键智驾与30秒极简接户向导' : '已切换至【专业极客终端模式】：开放全部脚本工坊与手动参数配置');
  };

  const runningCount = data.bots.filter((b) => b.status === 'running').length;
  const activeNav = visibleNavItems.find((n) => n.key === tab) || NAV_ITEMS.find((n) => n.key === tab) || NAV_ITEMS[0];

  return (
    <div className="qp-shell">
      {/* Crisp Left Sidebar */}
      <aside className="qp-sidebar">
        <div className="qp-brand">
          <img src="/favicon.svg" alt="QuantPulse" className="qp-brand-logo" />
          <div>
            <div className="qp-brand-title">QuantPulse</div>
            <div className="qp-brand-sub">脉动量化 · {uiMode === 'beginner' ? '智驾极简版' : 'Native Pro'}</div>
          </div>
        </div>

        <nav className="qp-nav-group">
          {visibleNavItems.map((item) => (
            <button
              key={item.key}
              id={`nav-${item.key}`}
              className={`qp-nav-item ${tab === item.key ? 'active' : ''}`}
              onClick={() => setTab(item.key)}
            >
              {item.icon}
              <span>{item.label}</span>
              {item.key === 'overview' && runningCount > 0 && <span className="qp-nav-badge">{runningCount}</span>}
              {item.key === 'risk' && data.updater.hasUpdate && <span className="qp-nav-badge">NEW</span>}
            </button>
          ))}
        </nav>

        <div className="qp-sidebar-foot">
          <div className="qp-health-card">
            <div style={{ fontWeight: 650, color: 'var(--text-primary)', display: 'flex', alignItems: 'center' }}>
              <span className={`qp-dot ${wsLive ? 'ok' : 'warn'}`} />
              原生 Go 引擎在线
            </div>
            <div className="qp-health-row">
              <span>国内腾讯/同花顺</span>
              <span style={{ color: 'var(--emerald)', fontWeight: 600 }}>免翻墙直连</span>
            </div>
            <div className="qp-health-row">
              <span>AI 决策大脑</span>
              <span className="mono">{data.aiConfig.mode === 'off' ? '纯量化' : data.aiConfig.provider}</span>
            </div>
            <div className="qp-health-row">
              <span>版本 / 缓存</span>
              <span className="mono">v{data.updater.localVersion} · {data.updater.updateCacheBytes}B</span>
            </div>
            <div className="qp-health-row" style={{ marginTop: 4 }}>
              <span>使用与接户说明</span>
              <a
                href="https://zhifuxue.github.io/quantpulse/#quickstart"
                target="_blank"
                rel="noreferrer"
                style={{ color: 'var(--accent)', fontWeight: 600, textDecoration: 'none' }}
              >
                官网教程 ↗
              </a>
            </div>
          </div>
        </div>
      </aside>

      {/* Main Workspace */}
      <div className="qp-main">
        <header className="qp-header">
          <div className="qp-header-left">
            <h1 className="qp-page-title">{activeNav.title}</h1>
            <span className="qp-tag green">免翻墙直连</span>
            {(tab === 'overview' || tab === 'strategies') && <span className="qp-tag amber">默认进取最高收益</span>}
            {data.risk.killSwitchActive && <span className="qp-tag red">熔断锁定中</span>}
          </div>

          <div className="qp-header-right">
            <div className="qp-seg" title="新手推荐极简智驾，专业用户可展开脚本工坊与实盘密钥管理">
              <button
                type="button"
                id="btn-mode-beginner"
                className={`qp-seg-btn ${uiMode === 'beginner' ? 'active' : ''}`}
                onClick={() => setUIMode('beginner')}
              >
                新手极简智驾
              </button>
              <button
                type="button"
                id="btn-mode-pro"
                className={`qp-seg-btn ${uiMode === 'pro' ? 'active' : ''}`}
                onClick={() => setUIMode('pro')}
              >
                专业极客终端
              </button>
            </div>
            <button
              id="btn-quick-guide"
              className="qp-btn qp-btn-sm"
              onClick={() => {
                if (tab === 'brokers') {
                  window.open('https://zhifuxue.github.io/quantpulse/#accounts', '_blank', 'noopener,noreferrer');
                  return;
                }
                setTab('brokers');
              }}
              title="一键接入国投证券等全国100+券商、MT4/MT5、币安/欧易、美股账户"
            >
              ⚡ 接入真实账户
            </button>
            <button
              id="btn-color-scheme"
              className="qp-btn qp-btn-sm"
              onClick={toggleColorScheme}
              title="切换红涨绿跌（A股习惯）或绿涨红跌（国际习惯）"
            >
              {data.preferences.colorScheme === 'cn_red_up' ? '红涨绿跌' : '绿涨红跌'}
            </button>
            <button
              id="btn-theme-toggle"
              className="qp-btn qp-btn-sm"
              onClick={toggleTheme}
              title="切换清爽浅色或深色护眼终端"
            >
              {data.preferences.theme === 'dark' ? '浅色清爽' : '深色专业'}
            </button>
            <button
              id="btn-kill-switch"
              className={`qp-btn qp-btn-sm qp-btn-danger ${data.risk.killSwitchActive ? 'armed' : ''}`}
              onClick={handleToggleKillSwitch}
            >
              {data.risk.killSwitchActive ? '解除紧急熔断' : '紧急一键全停'}
            </button>
          </div>
        </header>

        <main className="qp-content">
          {tab === 'overview' && (
            <CommandCenter
              account={data.account}
              positions={data.positions}
              equityHistory={data.equityHistory}
              bots={data.bots}
              quotes={quotes}
              watchlist={data.watchlist}
              brokers={data.brokers}
              strategies={data.strategies}
              marketPresets={data.marketPresets}
              risk={data.risk}
              theme={data.preferences.theme}
              uiMode={uiMode}
              onOpenSymbol={(sym) => {
                setData({ ...data, preferences: { ...data.preferences, activeSymbol: sym } });
                setTab('terminal');
              }}
              onBotAction={async (id, action) => {
                const res = await api.botAction(id, action);
                setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                if (action === 'run_once') notify(`已完成手动巡检：${res.bot.lastSignal} (${res.bot.lastReason})`);
              }}
              onDeleteBot={async (id) => {
                const res = await api.deleteBot(id);
                setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                notify('托管机器人已移除');
              }}
              onQuickCreateBot={handleDeployBot}
              onAutopilotLaunched={(bots, risk, account, msg) => {
                setData((prev) => (prev ? { ...prev, bots, risk, account } : prev));
                notify(msg);
              }}
              onNotify={notify}
              onJumpTab={(t) => setTab(t as TabKey)}
            />
          )}

          {tab === 'terminal' && (
            <TradeTerminal
              activeSymbol={data.preferences.activeSymbol || 'sh600519'}
              activeInterval={data.preferences.activeInterval || '1d'}
              watchlist={data.watchlist}
              quotes={quotes}
              brokers={data.brokers}
              account={data.account}
              positions={data.positions}
              orders={data.orders}
              theme={data.preferences.theme}
              colorScheme={data.preferences.colorScheme}
              onSelectSymbol={(sym) => {
                setData({ ...data, preferences: { ...data.preferences, activeSymbol: sym } });
                api.savePreferences({ activeSymbol: sym }).catch(() => {});
              }}
              onSelectInterval={(iv) => {
                setData({ ...data, preferences: { ...data.preferences, activeInterval: iv } });
                api.savePreferences({ activeInterval: iv }).catch(() => {});
              }}
              onWatchlistChanged={(watchlist) => setData({ ...data, watchlist })}
              onOrderSuccess={async (acct, positions) => {
                const pf = await api.getPortfolio('paper');
                setData((prev) =>
                  prev
                    ? {
                        ...prev,
                        account: acct || pf.account,
                        positions: positions || pf.positions,
                        orders: pf.orders,
                      }
                    : prev
                );
              }}
              onNotify={notify}
            />
          )}

          {tab === 'strategies' && (
            <StrategyMatrix
              strategies={data.strategies}
              watchlist={data.watchlist}
              marketPresets={data.marketPresets}
              activeSymbol={data.preferences.activeSymbol || 'sh600519'}
              theme={data.preferences.theme}
              colorScheme={data.preferences.colorScheme}
              onDeployBot={handleDeployBot}
              onNotify={notify}
            />
          )}

          {tab === 'scripts' && (
            <ScriptStudio
              scripts={data.scripts}
              marketPresets={data.marketPresets}
              watchlist={data.watchlist}
              theme={data.preferences.theme}
              onScriptsChanged={(scripts) => setData({ ...data, scripts })}
              onDeployBot={handleDeployBot}
              onNotify={notify}
            />
          )}

          {tab === 'brokers' && (
            <BrokersAndAI
              brokers={data.brokers}
              cnBrokers={data.cnBrokers}
              initialBridges={data.bridges}
              aiConfig={data.aiConfig}
              aiProviders={data.aiProviders}
              uiMode={uiMode}
              onBrokersChanged={(brokers) => setData((prev) => (prev ? { ...prev, brokers } : prev))}
              onAccountConnected={(account) => setData((prev) => (prev ? { ...prev, account } : prev))}
              onAIConfigChanged={(aiConfig) => setData((prev) => (prev ? { ...prev, aiConfig } : prev))}
              onNotify={notify}
            />
          )}

          {tab === 'risk' && (
            <RiskAndUpdates
              risk={data.risk}
              auditEvents={data.auditEvents}
              updater={data.updater}
              onRiskChanged={(risk) => setData({ ...data, risk })}
              onUpdaterChanged={(updater) => setData({ ...data, updater })}
              onPaperReset={async () => {
                const res = await api.resetPaper(1000000);
                setData((prev) => (prev ? { ...prev, account: res.account, positions: [] } : prev));
                notify('模拟托管账户已重置为 1,000,000 初始资金');
              }}
              onNotify={notify}
            />
          )}
        </main>
      </div>

      {toast && <div className="qp-toast">{toast}</div>}
    </div>
  );
}
