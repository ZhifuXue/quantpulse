import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, connectLiveSocket } from './lib/api';
import { formatBotSignal } from './lib/plainText';
import type { AccountSnapshot, BootstrapData, Position, Quote, UpdaterStatus } from './types/quant';
import { CommandCenter } from './components/CommandCenter';
import { SmartAutopilotWizard } from './components/SmartAutopilotWizard';
import { TradeTerminal } from './components/TradeTerminal';
import { StrategyMatrix } from './components/StrategyMatrix';
import { ScriptStudio } from './components/ScriptStudio';
import { BrokersAndAI } from './components/BrokersAndAI';
import { RiskAndUpdates } from './components/RiskAndUpdates';
import { UpdatePromptModal } from './components/UpdatePromptModal';

type TabKey = 'overview' | 'autopilot' | 'terminal' | 'brokers' | 'strategies' | 'scripts' | 'risk';

interface NavDef {
  key: TabKey;
  label: string;
  title: string;
  proOnly?: boolean;
  icon: React.ReactNode;
}

const NAV_ITEMS: NavDef[] = [
  {
    key: 'overview',
    label: '首页',
    title: '资产与实盘监控',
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
    key: 'autopilot',
    label: '自动炒股',
    title: '一键自动炒股',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2" />
      </svg>
    ),
  },
  {
    key: 'terminal',
    label: '手动买卖',
    title: '看行情手动买卖',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <path d="M3 17l6-6 4 4 8-8" />
        <path d="M17 7h4v4" />
      </svg>
    ),
  },
  {
    key: 'brokers',
    label: '连券商',
    title: '一键连上我的券商',
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
        <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
      </svg>
    ),
  },
  {
    key: 'strategies',
    label: '策略回测',
    title: '历史回测验证',
    proOnly: true,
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
    label: '写策略',
    title: '自定义量化脚本',
    proOnly: true,
    icon: (
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
        <polyline points="16 18 22 12 16 6" />
        <polyline points="8 6 2 12 8 18" />
      </svg>
    ),
  },
];

export default function App() {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [activeBrokerId, setActiveBrokerId] = useState<string>('paper');
  const [quotes, setQuotes] = useState<Quote[]>([]);
  const [tab, setTab] = useState<TabKey>('overview');
  const [toast, setToast] = useState<string>('');
  const [wsLive, setWsLive] = useState(true);
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const promptedBuildRef = useRef<string>('');
  const paperSnapshotRef = useRef<{ account: AccountSnapshot; positions: Position[] } | null>(null);
  const activeBrokerRef = useRef<string>('paper');
  const lastWsAccountBrokerRef = useRef<string>('paper');

  useEffect(() => {
    activeBrokerRef.current = activeBrokerId;
  }, [activeBrokerId]);

  const notify = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => {
      setToast((cur) => (cur === msg ? '' : cur));
    }, 4200);
  }, []);

  // Automatically pop up the update dialog whenever a newer build is detected (per session, never permanently muted!)
  const maybeAutoPopupUpdate = useCallback((upd: UpdaterStatus) => {
    if (!upd.hasUpdate) return;
    const buildKey = `${upd.latestManifest?.version || ''}:${upd.latestManifest?.buildTimestamp || 0}:${upd.latestManifest?.commit || ''}`;
    if (promptedBuildRef.current === buildKey) return;
    promptedBuildRef.current = buildKey;
    setUpdateModalOpen(true);
  }, []);

  const loadBootstrap = useCallback(async () => {
    const boot = await api.bootstrap();
    paperSnapshotRef.current = { account: boot.account, positions: boot.positions };
    const prefBroker = boot.preferences.defaultBroker || 'paper';
    let initialAcct = boot.account;
    let initialPos = boot.positions;
    let resolvedBroker = 'paper';

    if (prefBroker && prefBroker !== 'paper') {
      const cached = boot.liveSyncPortfolios?.[prefBroker];
      if (cached && cached.account) {
        initialAcct = cached.account;
        initialPos = cached.positions || [];
        resolvedBroker = prefBroker;
      } else {
        try {
          const pf = await api.getPortfolio(prefBroker);
          if (pf.ok && pf.account) {
            initialAcct = pf.account;
            initialPos = pf.positions || [];
            resolvedBroker = prefBroker;
          }
        } catch {
          // fallback cleanly to paper if external client offline
        }
      }
    }

    setActiveBrokerId(resolvedBroker);
    setData({ ...boot, account: initialAcct, positions: initialPos });
    document.documentElement.setAttribute('data-theme', boot.preferences.theme || 'light');
    document.documentElement.setAttribute('data-color-scheme', boot.preferences.colorScheme || 'cn_red_up');
    maybeAutoPopupUpdate(boot.updater);

    const quoteSyms = Array.from(
      new Set([...boot.watchlist.map((w) => w.symbol), ...initialPos.map((p) => p.symbol)].filter(Boolean))
    );
    api
      .getQuotes(quoteSyms)
      .then((qRes) => setQuotes(qRes.quotes || []))
      .catch(() => {});
  }, [maybeAutoPopupUpdate]);

  useEffect(() => {
    loadBootstrap().catch((e) => notify(`启动失败: ${e.message}`));
  }, [loadBootstrap, notify]);

  // Fast automatic update check right after opening app (retries once if network was warming up; auto-pops modal on update!)
  useEffect(() => {
    let retryTimer: number | undefined;
    const runCheck = (allowRetry: boolean) => {
      api
        .checkUpdates()
        .then((res) => {
          if (res.status) {
            setData((prev) => (prev ? { ...prev, updater: res.status } : prev));
            maybeAutoPopupUpdate(res.status);
            if (allowRetry && !res.status.hasUpdate && res.status.checkError) {
              retryTimer = window.setTimeout(() => runCheck(false), 15000);
            }
          }
        })
        .catch(() => {
          if (allowRetry) {
            retryTimer = window.setTimeout(() => runCheck(false), 15000);
          }
        });
    };
    const timer = window.setTimeout(() => runCheck(true), 1200);
    return () => {
      window.clearTimeout(timer);
      if (retryTimer) window.clearTimeout(retryTimer);
    };
  }, [maybeAutoPopupUpdate]);

  useEffect(() => {
    const stop = connectLiveSocket((topic, payload) => {
      setWsLive(true);
      const curActiveBroker = activeBrokerRef.current;
      if (topic === 'quotes' && Array.isArray(payload)) {
        setQuotes(payload as Quote[]);
      } else if (topic === 'account' && payload) {
        const incoming = payload as AccountSnapshot;
        if (incoming.brokerId) {
          lastWsAccountBrokerRef.current = incoming.brokerId;
        }
        if (incoming.brokerId === 'paper' && paperSnapshotRef.current) {
          paperSnapshotRef.current = { ...paperSnapshotRef.current, account: incoming };
        }
        setData((prev) => {
          if (!prev) return prev;
          if (incoming.brokerId && incoming.brokerId !== curActiveBroker && prev.account.brokerId === curActiveBroker) {
            return prev;
          }
          return { ...prev, account: incoming };
        });
      } else if (topic === 'positions' && Array.isArray(payload)) {
        const incomingPos = payload as Position[];
        const posBroker = incomingPos[0]?.brokerId || lastWsAccountBrokerRef.current;
        if (posBroker === 'paper' && paperSnapshotRef.current) {
          paperSnapshotRef.current = { ...paperSnapshotRef.current, positions: incomingPos };
        }
        setData((prev) => {
          if (!prev) return prev;
          if (posBroker && posBroker !== curActiveBroker) {
            return prev;
          }
          return { ...prev, positions: incomingPos };
        });
      } else if (topic === 'bots' && Array.isArray(payload)) {
        setData((prev) => (prev ? { ...prev, bots: payload as BootstrapData['bots'] } : prev));
      } else if (topic === 'smartOrders' && Array.isArray(payload)) {
        setData((prev) => (prev ? { ...prev, smartOrders: payload as BootstrapData['smartOrders'] } : prev));
      } else if (topic === 'orders' && Array.isArray(payload)) {
        setData((prev) => (prev ? { ...prev, orders: payload as BootstrapData['orders'] } : prev));
      } else if (topic === 'updater' && payload) {
        const upd = payload as UpdaterStatus;
        setData((prev) => (prev ? { ...prev, updater: upd } : prev));
        maybeAutoPopupUpdate(upd);
      } else if (topic === 'envScan' && payload) {
        setData((prev) => (prev ? { ...prev, envScan: payload as BootstrapData['envScan'] } : prev));
      } else if (topic === 'brokers' && Array.isArray(payload)) {
        setData((prev) => (prev ? { ...prev, brokers: payload as BootstrapData['brokers'] } : prev));
      } else if (topic === 'loginWatch' && payload) {
        const lw = payload as BootstrapData['loginWatch'];
        setData((prev) => {
          if (!prev) return prev;
          if (lw?.phase === 'connected' && lw.account) {
            const nextBid = lw.brokerId || 'ths';
            activeBrokerRef.current = nextBid;
            setActiveBrokerId(nextBid);
            notify(lw.message || '已自动接管券商实盘接口！');
            return {
              ...prev,
              loginWatch: lw,
              account: lw.account,
              positions: lw.positions ?? [],
              preferences: { ...prev.preferences, defaultBroker: nextBid },
            };
          }
          return { ...prev, loginWatch: lw };
        });
      }
    });
    return stop;
  }, [maybeAutoPopupUpdate, notify]);

  const handleSwitchAccount = async (brokerId: string) => {
    // 0ms instant switch from cached snapshot first, then refresh live in background
    let switchedLocally = false;
    if (brokerId === 'paper' && paperSnapshotRef.current) {
      const snap = paperSnapshotRef.current;
      setActiveBrokerId('paper');
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: snap.account,
              positions: snap.positions,
              preferences: { ...prev.preferences, defaultBroker: 'paper' },
            }
          : prev
      );
      switchedLocally = true;
    } else if (data?.liveSyncPortfolios?.[brokerId]?.account) {
      const cached = data.liveSyncPortfolios[brokerId];
      setActiveBrokerId(brokerId);
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: cached.account,
              positions: cached.positions || [],
              preferences: { ...prev.preferences, defaultBroker: brokerId },
            }
          : prev
      );
      switchedLocally = true;
    }

    try {
      const pf = await api.getPortfolio(brokerId);
      if (brokerId === 'paper') {
        paperSnapshotRef.current = { account: pf.account, positions: pf.positions || [] };
      }
      setActiveBrokerId(brokerId);
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: pf.account,
              positions: pf.positions || [],
              orders: pf.orders || prev.orders,
              liveSyncPortfolios:
                brokerId !== 'paper'
                  ? { ...(prev.liveSyncPortfolios || {}), [brokerId]: { account: pf.account, positions: pf.positions || [] } }
                  : prev.liveSyncPortfolios,
              preferences: { ...prev.preferences, defaultBroker: brokerId },
            }
          : prev
      );
      api.savePreferences({ defaultBroker: brokerId }).catch(() => {});
    } catch (e: unknown) {
      if (!switchedLocally) {
        notify(`切换账户失败：${e instanceof Error ? e.message : String(e)}`);
      }
    }
  };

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

  const setUIMode = async (next: 'beginner' | 'pro') => {
    if (!data) return;
    document.documentElement.setAttribute('data-ui-mode', next);
    setData({ ...data, preferences: { ...data.preferences, uiMode: next } });
    if (next === 'beginner' && (tab === 'scripts' || tab === 'strategies')) {
      setTab('overview');
    }
    await api.savePreferences({ uiMode: next }).catch(() => {});
    notify(next === 'beginner' ? '已切回极简模式，只保留最常用功能' : '已开启专业模式，左侧新增策略回测与脚本工坊');
  };

  const handleToggleKillSwitch = async () => {
    if (!data) return;
    try {
      const next = !data.risk.killSwitchActive;
      const res = await api.setKillSwitch(next);
      setData((prev) => (prev ? { ...prev, risk: res.risk, bots: res.bots } : prev));
      notify(next ? '已全部暂停！所有自动策略均已停止下单' : '已解除暂停保护，可以正常交易');
    } catch (e: unknown) {
      notify(`操作失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleDeployBot = async (payload: Record<string, unknown>) => {
    try {
      const res = await api.createBot(payload);
      setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
      notify(`已开启自动盯盘：${res.bot.displayName || res.bot.symbol}`);
    } catch (e: unknown) {
      notify(`启动失败: ${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleCloseUpdateModal = () => {
    // Snooze for this session only — reopening the app (or a newer build arriving) will prompt again automatically!
    setUpdateModalOpen(false);
  };

  if (!data) {
    return (
      <div style={{ height: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', color: 'var(--text-secondary)' }}>
        正在打开 QuantPulse 脉动量化...
      </div>
    );
  }

  const uiMode: 'beginner' | 'pro' = data.preferences.uiMode === 'pro' ? 'pro' : 'beginner';
  const visibleNavItems = NAV_ITEMS.filter((item) => !item.proOnly || uiMode === 'pro');
  const runningCount = data.bots.filter((b) => b.status === 'running').length;
  const pageTitle =
    tab === 'risk'
      ? '安全保护与版本管理'
      : visibleNavItems.find((n) => n.key === tab)?.title || '我的持仓与盈亏';

  return (
    <div className="qp-shell" onClick={() => settingsOpen && setSettingsOpen(false)}>
      {/* Minimal, Calm Left Sidebar */}
      <aside className="qp-sidebar">
        <div className="qp-brand">
          <img src="/favicon.svg" alt="QuantPulse" className="qp-brand-logo" />
          <div>
            <div className="qp-brand-title">QuantPulse</div>
            <div className="qp-brand-sub">脉动量化</div>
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
            </button>
          ))}
        </nav>

        {/* Minimal Bottom-Left Status Foot */}
        <div className="qp-sidebar-foot">
          <div className="qp-health-card" style={{ gap: 6, padding: '10px 12px' }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12 }}>
              <span style={{ fontWeight: 600, color: 'var(--text-primary)', display: 'flex', alignItems: 'center' }}>
                <span className={`qp-dot ${wsLive ? 'ok' : 'warn'}`} />
                {wsLive ? '行情与引擎正常' : '正在重连...'}
              </span>
              <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                v{data.updater.localVersion}
              </span>
            </div>

            {data.updater.hasUpdate && (
              <button
                type="button"
                id="btn-sidebar-update"
                className="qp-btn qp-btn-sm qp-btn-primary"
                style={{ width: '100%', height: 30, fontWeight: 650 }}
                onClick={() => setUpdateModalOpen(true)}
              >
                <span className="qp-update-dot" />
                发现新版本 · 点此更新
              </button>
            )}
          </div>
        </div>
      </aside>

      {/* Main Workspace */}
      <div className="qp-main">
        {/* Ultra-Clean Top Header: Title + Update Button + Emergency Stop + Settings Menu */}
        <header className="qp-header">
          <div className="qp-header-left">
            <h1 className="qp-page-title">{pageTitle}</h1>
            {data.risk.killSwitchActive && <span className="qp-tag red">已暂停全部下单</span>}
          </div>

          <div className="qp-header-right">
            <button
              type="button"
              id="btn-header-update"
              className={`qp-btn qp-btn-sm ${data.updater.hasUpdate ? 'qp-btn-primary' : ''}`}
              onClick={() => setUpdateModalOpen(true)}
            >
              {data.updater.hasUpdate ? (
                <>
                  <span className="qp-update-dot" />
                  有新版本 · 一键更新
                </>
              ) : (
                '检查更新'
              )}
            </button>

            <button
              type="button"
              id="btn-kill-switch"
              className={`qp-btn qp-btn-sm qp-btn-danger ${data.risk.killSwitchActive ? 'armed' : ''}`}
              onClick={handleToggleKillSwitch}
            >
              {data.risk.killSwitchActive ? '恢复自动交易' : '紧急全部停止'}
            </button>

            <div style={{ position: 'relative' }} onClick={(e) => e.stopPropagation()}>
              <button
                type="button"
                id="btn-header-settings"
                className="qp-btn qp-btn-sm"
                onClick={() => setSettingsOpen((v) => !v)}
              >
                ⚙ 更多
              </button>
              {settingsOpen && (
                <div
                  className="qp-card"
                  style={{
                    position: 'absolute',
                    top: 38,
                    right: 0,
                    width: 230,
                    maxWidth: 'calc(100vw - 24px)',
                    padding: 12,
                    zIndex: 60,
                    boxShadow: '0 12px 32px rgba(15, 23, 42, 0.16)',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 8,
                  }}
                >
                  <button type="button" className="qp-btn qp-btn-sm" style={{ justifyContent: 'space-between' }} onClick={toggleTheme}>
                    <span>界面颜色</span>
                    <strong>{data.preferences.theme === 'dark' ? '深色护眼' : '浅色清爽'}</strong>
                  </button>
                  <button type="button" className="qp-btn qp-btn-sm" style={{ justifyContent: 'space-between' }} onClick={toggleColorScheme}>
                    <span>涨跌颜色</span>
                    <strong>{data.preferences.colorScheme === 'cn_red_up' ? '红涨绿跌' : '绿涨红跌'}</strong>
                  </button>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    style={{ justifyContent: 'space-between' }}
                    onClick={() => {
                      setUIMode(uiMode === 'pro' ? 'beginner' : 'pro');
                      setSettingsOpen(false);
                    }}
                  >
                    <span>专业极客菜单</span>
                    <strong>{uiMode === 'pro' ? '已开启' : '已收纳'}</strong>
                  </button>
                  <button
                    type="button"
                    id="nav-risk"
                    className="qp-btn qp-btn-sm"
                    style={{ justifyContent: 'space-between' }}
                    onClick={() => {
                      setTab('risk');
                      setSettingsOpen(false);
                    }}
                  >
                    <span>安全风控与缓存</span>
                    <strong>打开 →</strong>
                  </button>
                  <a
                    href="https://zhifuxue.github.io/quantpulse/#quickstart"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ justifyContent: 'space-between', textDecoration: 'none' }}
                    onClick={() => setSettingsOpen(false)}
                  >
                    <span>新手图文教程</span>
                    <strong>查看 ↗</strong>
                  </a>
                </div>
              )}
            </div>
          </div>
        </header>

        <main className="qp-content">
          {tab === 'overview' && (
            <CommandCenter
              activeBrokerId={activeBrokerId}
              account={data.account}
              positions={data.positions}
              orders={data.orders}
              equityHistory={data.equityHistory}
              bots={data.bots}
              quotes={quotes}
              watchlist={data.watchlist}
              brokers={data.brokers}
              risk={data.risk}
              theme={data.preferences.theme}
              uiMode={uiMode}
              onSwitchAccount={handleSwitchAccount}
              onOpenSymbol={(sym) => {
                setData({ ...data, preferences: { ...data.preferences, activeSymbol: sym } });
                setTab('terminal');
              }}
              onBotAction={async (id, action) => {
                try {
                  const res = await api.botAction(id, action);
                  setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                  if (action === 'run_once') {
                    notify(`已刷新策略状态：${formatBotSignal(res.bot.lastSignal)}`);
                  } else {
                    notify(action === 'pause' ? '已暂停该条量化策略' : '已继续运行该条量化策略');
                  }
                } catch (e: unknown) {
                  notify(`操作失败：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onDeleteBot={async (id) => {
                try {
                  const res = await api.deleteBot(id);
                  setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                  notify('已结束并移除该条量化策略');
                } catch (e: unknown) {
                  notify(`移除失败：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onStopAllBots={async (deleteAll = false) => {
                try {
                  const res = await api.stopAllBots(deleteAll);
                  setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                  notify(deleteAll ? '已结束并清空全部量化策略' : '已暂停全部量化策略（仍可随时手动买卖）');
                } catch (e: unknown) {
                  notify(`操作失败：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onClosePosition={async (payload) => {
                try {
                  const res = await api.closePosition(payload);
                  if (!res.ok) {
                    notify(`平仓提示：${res.error || '请稍后重试'}`);
                    return;
                  }
                  setData((prev) =>
                    prev
                      ? {
                          ...prev,
                          account: res.account || prev.account,
                          positions: res.positions ?? prev.positions,
                          orders: res.orders ?? prev.orders,
                          bots: res.bots ?? prev.bots,
                        }
                      : prev
                  );
                  if (res.account?.brokerId === 'paper' && res.positions) {
                    paperSnapshotRef.current = { account: res.account, positions: res.positions };
                  }
                  notify(
                    res.pausedBots && res.pausedBots > 0
                      ? `✅ 已平仓卖出，并自动暂停该股 ${res.pausedBots} 个量化策略防止买回`
                      : '✅ 平仓卖出委托已提交'
                  );
                } catch (e: unknown) {
                  notify(`平仓提示：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onCancelOrder={async (ord) => {
                try {
                  const res = await api.cancelOrder({
                    orderId: ord.id,
                    brokerId: ord.brokerId || activeBrokerId,
                    symbol: ord.symbol,
                  });
                  if (!res.ok) {
                    notify(`撤单提示：${res.error || '撤单失败'}`);
                    return;
                  }
                  setData((prev) => (prev ? { ...prev, orders: res.orders } : prev));
                  notify('✅ 已撤销该笔订单');
                } catch (e: unknown) {
                  notify(`撤单提示：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onNotify={notify}
              onJumpTab={(t) => setTab(t as TabKey)}
            />
          )}

          {tab === 'autopilot' && (
            <SmartAutopilotWizard
              watchlist={data.watchlist}
              quotes={quotes}
              brokers={data.brokers}
              account={data.account}
              activeBrokerId={activeBrokerId}
              smartOrders={data.smartOrders || []}
              webhookToken={data.webhookToken || ''}
              killSwitchActive={data.risk.killSwitchActive}
              onLaunched={(bots, risk, account, msg, positions, orders) => {
                const targetBid = account?.brokerId || activeBrokerRef.current;
                if (targetBid && targetBid !== activeBrokerRef.current) {
                  activeBrokerRef.current = targetBid;
                  setActiveBrokerId(targetBid);
                }
                if (targetBid === 'paper' && account && positions) {
                  paperSnapshotRef.current = { account, positions };
                }
                setData((prev) =>
                  prev
                    ? {
                        ...prev,
                        bots,
                        risk,
                        account: account || prev.account,
                        positions: positions ?? prev.positions,
                        orders: orders ?? prev.orders,
                        preferences: targetBid
                          ? { ...prev.preferences, defaultBroker: targetBid }
                          : prev.preferences,
                      }
                    : prev
                );
                notify(msg);
                setTab('overview');
              }}
              onSmartOrdersChanged={(smartOrders) => setData((prev) => (prev ? { ...prev, smartOrders } : prev))}
              onWebhookTokenChanged={(webhookToken) => setData((prev) => (prev ? { ...prev, webhookToken } : prev))}
              onNotify={notify}
              onOpenSymbol={(sym) => {
                setData({ ...data, preferences: { ...data.preferences, activeSymbol: sym } });
                setTab('terminal');
              }}
              onOpenConnectWizard={() => setTab('brokers')}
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
              uiMode={uiMode}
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
                try {
                  const curBid = activeBrokerRef.current;
                  const pf = await api.getPortfolio(curBid);
                  if (acct?.brokerId === 'paper' && positions) {
                    paperSnapshotRef.current = { account: acct, positions };
                  } else if (curBid === 'paper' && pf.account && pf.positions) {
                    paperSnapshotRef.current = { account: pf.account, positions: pf.positions };
                  }
                  const sameBroker = !acct?.brokerId || acct.brokerId === curBid;
                  setData((prev) =>
                    prev
                      ? {
                          ...prev,
                          account: sameBroker ? acct || pf.account : pf.account,
                          positions: sameBroker ? positions || pf.positions : pf.positions,
                          orders: pf.orders,
                        }
                      : prev
                  );
                } catch (e: unknown) {
                  notify(`刷新持仓提示：${e instanceof Error ? e.message : String(e)}`);
                }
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
              envScan={data.envScan}
              loginWatch={data.loginWatch}
              liveSyncPortfolios={data.liveSyncPortfolios}
              quotes={quotes}
              watchlist={data.watchlist}
              aiConfig={data.aiConfig}
              aiProviders={data.aiProviders}
              uiMode={uiMode}
              onBrokersChanged={(brokers) => setData((prev) => (prev ? { ...prev, brokers } : prev))}
              onAccountConnected={(account, positions, watchlist) => {
                const bid = account.brokerId || 'ths';
                const nextPos = positions ?? [];
                activeBrokerRef.current = bid;
                setActiveBrokerId(bid);
                setData((prev) =>
                  prev
                    ? {
                        ...prev,
                        account,
                        positions: nextPos,
                        watchlist: watchlist ?? prev.watchlist,
                        liveSyncPortfolios:
                          bid !== 'paper'
                            ? { ...(prev.liveSyncPortfolios || {}), [bid]: { account, positions: nextPos } }
                            : prev.liveSyncPortfolios,
                        preferences: { ...prev.preferences, defaultBroker: bid },
                      }
                    : prev
                );
                api.savePreferences({ defaultBroker: bid }).catch(() => {});
              }}
              onSwitchToAccount={async (bid) => {
                await handleSwitchAccount(bid);
                setTab('overview');
              }}
              onGoHome={() => setTab('overview')}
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
              onOpenUpdateModal={() => setUpdateModalOpen(true)}
              onPaperReset={async () => {
                try {
                  const res = await api.resetPaper(1000000);
                  activeBrokerRef.current = 'paper';
                  setActiveBrokerId('paper');
                  paperSnapshotRef.current = { account: res.account, positions: [] };
                  setData((prev) =>
                    prev
                      ? {
                          ...prev,
                          account: res.account,
                          positions: [],
                          preferences: { ...prev.preferences, defaultBroker: 'paper' },
                        }
                      : prev
                  );
                  api.savePreferences({ defaultBroker: 'paper' }).catch(() => {});
                  notify('免费模拟盘已重置为 ¥1,000,000');
                } catch (e: unknown) {
                  notify(`重置模拟盘失败：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onNotify={notify}
            />
          )}
        </main>
      </div>

      {/* Automatic New-Version Update Popup Modal */}
      <UpdatePromptModal
        open={updateModalOpen}
        updater={data.updater}
        onUpdaterChanged={(updater) => setData((prev) => (prev ? { ...prev, updater } : prev))}
        onClose={handleCloseUpdateModal}
        onNotify={notify}
      />

      {toast && <div className="qp-toast">{toast}</div>}
    </div>
  );
}
