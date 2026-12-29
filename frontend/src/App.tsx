import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, connectLiveSocket, extractElevationError } from './lib/api';
import { formatBotSignal, formatBrokerShortName } from './lib/plainText';
import type {
  AccountSnapshot,
  BootstrapData,
  BotInstance,
  Position,
  PrivilegePromptPayload,
  Quote,
  RiskConfig,
  TradingPlanSnapshot,
  UpdaterStatus,
  UserPreferences,
  WatchlistItem,
} from './types/quant';
import { CommandCenter } from './components/CommandCenter';
import { SmartAutopilotWizard } from './components/SmartAutopilotWizard';
import { TradeTerminal } from './components/TradeTerminal';
import { StrategyMatrix } from './components/StrategyMatrix';
import { ScriptStudio } from './components/ScriptStudio';
import { BrokersAndAI } from './components/BrokersAndAI';
import { RiskAndUpdates } from './components/RiskAndUpdates';
import { UpdatePromptModal } from './components/UpdatePromptModal';
import { PrivilegeModal } from './components/PrivilegeModal';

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
  const [portfolioCached, setPortfolioCached] = useState<boolean>(false);
  const [portfolioOfflineReason, setPortfolioOfflineReason] = useState<string>('');
  const [tradingPlan, setTradingPlan] = useState<TradingPlanSnapshot | null>(null);
  const [planLoading, setPlanLoading] = useState(false);
  const [riskChanging, setRiskChanging] = useState(false);
  const [killSwitchBusy, setKillSwitchBusy] = useState(false);
  const [quotes, setQuotes] = useState<Quote[]>([]);
  const [tab, setTab] = useState<TabKey>('overview');
  const [toast, setToast] = useState<string>('');
  const [wsLive, setWsLive] = useState(true);
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [privilegeModal, setPrivilegeModal] = useState<{
    open: boolean;
    reason: string;
    target?: string;
    autoTrigger?: boolean;
  }>({ open: false, reason: '' });
  const [settingsOpen, setSettingsOpen] = useState(false);
  const promptedBuildRef = useRef<string>('');
  const sessionAutoElevateRef = useRef<boolean>(false);
  const paperSnapshotRef = useRef<{ account: AccountSnapshot; positions: Position[]; equityHistory: BootstrapData['equityHistory'] } | null>(null);
  const activeBrokerRef = useRef<string>('paper');
  const lastWsAccountBrokerRef = useRef<string>('paper');
  const planReqIdRef = useRef<number>(0);
  const switchReqIdRef = useRef<number>(0);
  const prefBrokerRef = useRef<string>('paper');
  const wasWsDisconnectedRef = useRef<boolean>(false);

  useEffect(() => {
    activeBrokerRef.current = activeBrokerId;
  }, [activeBrokerId]);

  const notify = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => {
      setToast((cur) => (cur === msg ? '' : cur));
    }, 4800);
  }, []);

  const refreshTradingPlan = useCallback(async (brokerId?: string, riskProfile?: string) => {
    const bid = brokerId || activeBrokerRef.current || 'paper';
    const reqId = ++planReqIdRef.current;
    setPlanLoading(true);
    try {
      const res = await api.getTradingPlan(bid, riskProfile || '');
      if (planReqIdRef.current === reqId && res.ok && res.plan) {
        setTradingPlan(res.plan);
      }
    } catch {
      // keep previous plan snapshot if transient timeout
    } finally {
      if (planReqIdRef.current === reqId) {
        setPlanLoading(false);
      }
    }
  }, []);

  const openPrivilegeModal = useCallback((reason: string, target?: string, autoTrigger = false) => {
    const shouldAuto = Boolean(autoTrigger && !sessionAutoElevateRef.current);
    if (shouldAuto) {
      sessionAutoElevateRef.current = true;
    }
    setPrivilegeModal({
      open: true,
      reason:
        reason ||
        '检测到券商交易客户端正在以 Windows 管理员身份运行，需向您申请管理员权限才能自动读取持仓并代为下单。',
      target,
      autoTrigger: shouldAuto,
    });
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
    paperSnapshotRef.current = {
      account: boot.account,
      positions: boot.positions,
      equityHistory: boot.equityHistory || [],
    };
    const prefBroker = boot.preferences.defaultBroker || 'paper';
    prefBrokerRef.current = prefBroker;
    let initialAcct = boot.account;
    let initialPos = boot.positions;
    let initialEqHist = boot.equityHistory || [];
    let resolvedBroker = 'paper';
    let initialCached = false;
    let initialOfflineReason = '';
    let fellBackFromReal = false;

    if (prefBroker && prefBroker !== 'paper') {
      const cached = boot.liveSyncPortfolios?.[prefBroker];
      const savedProf = boot.brokers.find((b) => b.id === prefBroker);
      if (cached && cached.account) {
        initialAcct = cached.account;
        initialPos = cached.positions || [];
        initialEqHist = [];
        resolvedBroker = prefBroker;
        initialCached = Boolean(
          cached.cached ?? (savedProf && savedProf.mode !== 'live_sync' && !savedProf.connected)
        );
        initialOfflineReason = cached.offlineReason || savedProf?.statusMessage || '';
      } else {
        try {
          const pf = await api.getPortfolio(prefBroker, false);
          if (pf.ok && pf.account) {
            initialAcct = pf.account;
            initialPos = pf.positions || [];
            initialEqHist = pf.equityHistory || [];
            resolvedBroker = prefBroker;
            initialCached = Boolean(pf.cached);
            initialOfflineReason = pf.offlineReason || '';
            if (pf.needsElevation) {
              openPrivilegeModal(pf.elevationReason || '', pf.elevatedTarget, true);
            }
          } else if (savedProf && savedProf.mode !== 'paper') {
            resolvedBroker = prefBroker;
            initialCached = savedProf.mode !== 'live_sync';
            initialOfflineReason = savedProf.statusMessage || '暂未获取到券商客户端登录态';
            initialAcct = {
              brokerId: prefBroker,
              brokerName: savedProf.meta?.brokerLabel || savedProf.name,
              mode: savedProf.mode,
              currency: prefBroker === 'ths' || prefBroker === 'tencent' ? 'CNY' : 'USD',
              initialEquity: 0,
              cash: 0,
              marketValue: 0,
              equity: 0,
              buyingPower: 0,
              realizedPnl: 0,
              unrealizedPnl: 0,
              todayPnl: 0,
              todayPnlPct: 0,
              peakEquity: 0,
              drawdownPct: 0,
              updatedAt: Math.floor(Date.now() / 1000),
            };
            initialPos = [];
            initialEqHist = [];
          } else {
            fellBackFromReal = true;
          }
        } catch {
          if (savedProf && savedProf.mode !== 'paper') {
            resolvedBroker = prefBroker;
            initialCached = savedProf.mode !== 'live_sync';
            initialOfflineReason = savedProf.statusMessage || '暂未获取到券商客户端登录态';
            initialAcct = {
              brokerId: prefBroker,
              brokerName: savedProf.meta?.brokerLabel || savedProf.name,
              mode: savedProf.mode,
              currency: prefBroker === 'ths' || prefBroker === 'tencent' ? 'CNY' : 'USD',
              initialEquity: 0,
              cash: 0,
              marketValue: 0,
              equity: 0,
              buyingPower: 0,
              realizedPnl: 0,
              unrealizedPnl: 0,
              todayPnl: 0,
              todayPnlPct: 0,
              peakEquity: 0,
              drawdownPct: 0,
              updatedAt: Math.floor(Date.now() / 1000),
            };
            initialPos = [];
            initialEqHist = [];
          } else {
            fellBackFromReal = true;
          }
        }
      }
      // If cached snapshot was used, quietly run ONE 100% silent live refresh in the background
      // (even during weekends / after-hours) so if the stock client is open, fresh balances sync automatically!
      if (cached && cached.account) {
        api
          .getPortfolio(prefBroker, false)
          .then((pf) => {
            if (pf.needsElevation) {
              openPrivilegeModal(pf.elevationReason || '', pf.elevatedTarget, true);
            }
            if (activeBrokerRef.current !== prefBroker || !pf.ok || !pf.account) return;
            const isPfCached = Boolean(pf.cached);
            setPortfolioCached(isPfCached);
            setPortfolioOfflineReason(isPfCached ? pf.offlineReason || '' : '');
            if (pf.waitingClient) return;
            setData((cur) =>
              cur
                ? {
                    ...cur,
                    account: pf.account,
                    positions: pf.positions || [],
                    equityHistory: pf.equityHistory || [],
                    liveSyncPortfolios: {
                      ...(cur.liveSyncPortfolios || {}),
                      [prefBroker]: {
                        account: pf.account,
                        positions: pf.positions || [],
                        cached: isPfCached,
                        offlineReason: pf.offlineReason,
                      },
                    },
                  }
                : cur
            );
          })
          .catch(() => {});
      }
    }

    activeBrokerRef.current = resolvedBroker;
    setActiveBrokerId(resolvedBroker);
    setPortfolioCached(initialCached);
    setPortfolioOfflineReason(initialOfflineReason);
    setData({ ...boot, account: initialAcct, positions: initialPos, equityHistory: initialEqHist });
    document.documentElement.setAttribute('data-theme', boot.preferences.theme || 'light');
    document.documentElement.setAttribute('data-color-scheme', boot.preferences.colorScheme || 'cn_red_up');
    maybeAutoPopupUpdate(boot.updater);
    if (fellBackFromReal) {
      notify('上次使用的实盘账户尚未完成配置，已先打开免费模拟盘视图');
    }

    const quoteSyms = Array.from(
      new Set([...boot.watchlist.map((w) => w.symbol), ...initialPos.map((p) => p.symbol)].filter(Boolean))
    );
    api
      .getQuotes(quoteSyms)
      .then((qRes) => setQuotes(qRes.quotes || []))
      .catch(() => {});
    refreshTradingPlan(resolvedBroker, boot.preferences.riskProfile || '').catch(() => {});
  }, [maybeAutoPopupUpdate, notify, openPrivilegeModal, refreshTradingPlan]);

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
    const stop = connectLiveSocket(
      (topic, payload) => {
        setWsLive(true);
        const curActiveBroker = activeBrokerRef.current;
        if (topic === 'quotes' && Array.isArray(payload)) {
          setQuotes(payload as Quote[]);
        } else if (topic === 'account' && payload) {
          const incoming = payload as AccountSnapshot;
          if (!incoming.brokerId) return;
          lastWsAccountBrokerRef.current = incoming.brokerId;
          if (incoming.brokerId === 'paper' && paperSnapshotRef.current) {
            paperSnapshotRef.current = { ...paperSnapshotRef.current, account: incoming };
          }
          if (incoming.brokerId.toLowerCase() !== curActiveBroker.toLowerCase()) {
            return;
          }
          setPortfolioCached(false);
          setPortfolioOfflineReason('');
          setData((prev) => (prev ? { ...prev, account: incoming } : prev));
        } else if (topic === 'positions' && Array.isArray(payload)) {
          const incomingPos = payload as Position[];
          const posBroker = incomingPos[0]?.brokerId || lastWsAccountBrokerRef.current;
          if (posBroker === 'paper' && paperSnapshotRef.current) {
            paperSnapshotRef.current = { ...paperSnapshotRef.current, positions: incomingPos };
          }
          if (posBroker && posBroker.toLowerCase() !== curActiveBroker.toLowerCase()) {
            return;
          }
          setData((prev) => (prev ? { ...prev, positions: incomingPos } : prev));
        } else if (topic === 'bots' && Array.isArray(payload)) {
          setData((prev) => (prev ? { ...prev, bots: payload as BotInstance[] } : prev));
        } else if (topic === 'watchlist' && Array.isArray(payload)) {
          setData((prev) => (prev ? { ...prev, watchlist: payload as WatchlistItem[] } : prev));
        } else if (topic === 'risk' && payload) {
          setData((prev) => (prev ? { ...prev, risk: payload as RiskConfig } : prev));
        } else if (topic === 'preferences' && payload) {
          const nextPref = payload as UserPreferences;
          if (nextPref.defaultBroker) {
            prefBrokerRef.current = nextPref.defaultBroker;
          }
          setData((prev) => (prev ? { ...prev, preferences: nextPref } : prev));
        } else if (topic === 'tradingPlan' && payload) {
          const incomingPlan = payload as TradingPlanSnapshot;
          if (!incomingPlan.brokerId || incomingPlan.brokerId.toLowerCase() === curActiveBroker.toLowerCase()) {
            setTradingPlan(incomingPlan);
          }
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
          const nextBrokers = payload as BootstrapData['brokers'];
          setData((prev) => (prev ? { ...prev, brokers: nextBrokers } : prev));
          const actProf = nextBrokers.find((b) => b.id.toLowerCase() === curActiveBroker.toLowerCase());
          if (actProf && curActiveBroker !== 'paper' && actProf.mode !== 'live_sync') {
            if (!actProf.connected) {
              setPortfolioCached(true);
              setPortfolioOfflineReason(actProf.statusMessage || '暂未检测到券商实时登录态');
            } else {
              setPortfolioCached(false);
              setPortfolioOfflineReason('');
            }
          }
          // Side effect safely OUTSIDE setData updater: auto-restore preferred real broker when it reconnects
          const prefBid = prefBrokerRef.current;
          if (
            prefBid &&
            prefBid !== 'paper' &&
            activeBrokerRef.current === 'paper' &&
            nextBrokers.some((b) => b.id === prefBid && b.connected)
          ) {
            const reqId = ++switchReqIdRef.current;
            api
              .getPortfolio(prefBid)
              .then((pf) => {
                if (switchReqIdRef.current !== reqId) return;
                if (pf.ok && pf.account) {
                  activeBrokerRef.current = prefBid;
                  setActiveBrokerId(prefBid);
                  setPortfolioCached(Boolean(pf.cached));
                  setPortfolioOfflineReason(pf.cached ? pf.offlineReason || '' : '');
                  setData((cur) =>
                    cur
                      ? {
                          ...cur,
                          account: pf.account,
                          positions: pf.positions || [],
                          equityHistory: pf.equityHistory || [],
                          orders: [
                            ...(pf.orders || []),
                            ...cur.orders.filter((o) => (o.brokerId || 'paper') !== prefBid),
                          ],
                        }
                      : cur
                  );
                  refreshTradingPlan(prefBid).catch(() => {});
                }
              })
              .catch(() => {});
          }
        } else if (topic === 'privilegeRequired' && payload) {
          const p = payload as PrivilegePromptPayload;
          if (p.privilege) {
            setData((prev) => (prev ? { ...prev, privilege: p.privilege } : prev));
          }
          const activeSource =
            p.source === 'startup_reconnect' ||
            p.source === 'portfolio_auto' ||
            p.source === 'portfolio_interactive' ||
            p.source === 'smart_connect' ||
            p.source === 'one_click_connect' ||
            p.source === 'order' ||
            p.source === 'cancel_order' ||
            p.source === 'close_position';
          openPrivilegeModal(p.reason, p.target, activeSource);
        } else if (topic === 'autopilotActivated' && payload) {
          const ap = payload as { brokerId?: string; allBots?: BotInstance[]; message?: string };
          if (Array.isArray(ap.allBots)) {
            setData((prev) => (prev ? { ...prev, bots: ap.allBots as BotInstance[] } : prev));
          }
          if (ap.message) {
            notify(ap.message);
          }
          refreshTradingPlan(ap.brokerId || activeBrokerRef.current).catch(() => {});
        } else if (topic === 'loginWatch' && payload) {
          const lw = payload as BootstrapData['loginWatch'];
          if (lw?.needsElevation) {
            openPrivilegeModal(lw.elevationReason || lw.message, lw.elevatedTarget || lw.brokerLabel, false);
          }
          if (lw?.phase === 'connected' && lw.account) {
            const nextBid = lw.brokerId || 'ths';
            activeBrokerRef.current = nextBid;
            prefBrokerRef.current = nextBid;
            setActiveBrokerId(nextBid);
            setPortfolioCached(false);
            setPortfolioOfflineReason('');
            setData((prev) =>
              prev
                ? {
                    ...prev,
                    loginWatch: lw,
                    account: lw.account as AccountSnapshot,
                    positions: lw.positions ?? [],
                    equityHistory: [],
                    preferences: { ...prev.preferences, defaultBroker: nextBid },
                  }
                : prev
            );
            notify(lw.autopilotMessage || lw.message || '已自动接管券商实盘接口！');
            refreshTradingPlan(nextBid).catch(() => {});
          } else {
            setData((prev) => (prev ? { ...prev, loginWatch: lw } : prev));
          }
        }
      },
      (connected) => {
        setWsLive(connected);
        if (!connected) {
          wasWsDisconnectedRef.current = true;
        } else if (wasWsDisconnectedRef.current) {
          wasWsDisconnectedRef.current = false;
          // Resync active account & trading plan cleanly after WS reconnection
          const curBid = activeBrokerRef.current || 'paper';
          api
            .getPortfolio(curBid, false)
            .then((pf) => {
              if (activeBrokerRef.current !== curBid || !pf.ok || !pf.account) return;
              const isPfCached = Boolean(curBid !== 'paper' && pf.cached);
              setPortfolioCached(isPfCached);
              setPortfolioOfflineReason(isPfCached ? pf.offlineReason || '' : '');
              if (pf.waitingClient) return;
              setData((prev) =>
                prev
                  ? {
                      ...prev,
                      account: pf.account,
                      positions: pf.positions || [],
                      equityHistory: pf.equityHistory ?? prev.equityHistory,
                    }
                  : prev
              );
            })
            .catch(() => {});
          refreshTradingPlan(curBid).catch(() => {});
        }
      }
    );
    return stop;
  }, [maybeAutoPopupUpdate, notify, openPrivilegeModal, refreshTradingPlan]);

  const handleSwitchAccount = async (
    brokerId: string,
    interactive = false
  ): Promise<{ cached?: boolean; offlineReason?: string } | void> => {
    const reqId = ++switchReqIdRef.current;
    // 0ms instant switch from cached snapshot first, then refresh live in background
    let switchedLocally = false;
    activeBrokerRef.current = brokerId;
    prefBrokerRef.current = brokerId;
    if (brokerId === 'paper' && paperSnapshotRef.current) {
      const snap = paperSnapshotRef.current;
      setActiveBrokerId('paper');
      setPortfolioCached(false);
      setPortfolioOfflineReason('');
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: snap.account,
              positions: snap.positions,
              equityHistory: snap.equityHistory,
              preferences: { ...prev.preferences, defaultBroker: 'paper' },
            }
          : prev
      );
      switchedLocally = true;
    } else if (!interactive && data?.liveSyncPortfolios?.[brokerId]?.account) {
      const cached = data.liveSyncPortfolios[brokerId];
      setActiveBrokerId(brokerId);
      setPortfolioCached(Boolean(cached.cached));
      setPortfolioOfflineReason(cached.offlineReason || '');
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: cached.account,
              positions: cached.positions || [],
              equityHistory: [],
              preferences: { ...prev.preferences, defaultBroker: brokerId },
            }
          : prev
      );
      switchedLocally = true;
    }

    refreshTradingPlan(brokerId).catch(() => {});

    try {
      const pf = await api.getPortfolio(brokerId, interactive);
      if (switchReqIdRef.current !== reqId) return;
      if (pf.needsElevation) {
        openPrivilegeModal(pf.elevationReason || '', pf.elevatedTarget, true);
      }
      if (brokerId === 'paper') {
        paperSnapshotRef.current = {
          account: pf.account,
          positions: pf.positions || [],
          equityHistory: pf.equityHistory || paperSnapshotRef.current?.equityHistory || [],
        };
      }
      const isCached = Boolean(brokerId !== 'paper' && pf.cached);
      activeBrokerRef.current = brokerId;
      prefBrokerRef.current = brokerId;
      setActiveBrokerId(brokerId);
      setPortfolioCached(isCached);
      setPortfolioOfflineReason(isCached ? pf.offlineReason || '' : '');
      setData((prev) =>
        prev
          ? {
              ...prev,
              account: pf.waitingClient && switchedLocally ? prev.account : pf.account,
              positions: pf.waitingClient && switchedLocally ? prev.positions : pf.positions || [],
              equityHistory: pf.equityHistory ?? (brokerId === 'paper' ? prev.equityHistory : []),
              orders: pf.orders
                ? [
                    ...pf.orders,
                    ...prev.orders.filter(
                      (o) => (o.brokerId || 'paper').toLowerCase() !== brokerId.toLowerCase()
                    ),
                  ]
                : prev.orders,
              liveSyncPortfolios:
                brokerId !== 'paper' && !pf.waitingClient
                  ? {
                      ...(prev.liveSyncPortfolios || {}),
                      [brokerId]: {
                        account: pf.account,
                        positions: pf.positions || [],
                        cached: isCached,
                        offlineReason: pf.offlineReason,
                      },
                    }
                  : prev.liveSyncPortfolios,
              preferences: { ...prev.preferences, defaultBroker: brokerId },
            }
          : prev
      );
      api.savePreferences({ defaultBroker: brokerId }).catch(() => {});
      return { cached: isCached, offlineReason: pf.offlineReason };
    } catch (e: unknown) {
      if (switchReqIdRef.current !== reqId) return;
      if (!switchedLocally) {
        notify(`切换账户失败：${e instanceof Error ? e.message : String(e)}`);
      }
    }
  };

  const handleWakeBroker = async () => {
    const bid = activeBrokerRef.current;
    if (!bid || bid === 'paper') return;
    const prof = data?.brokers.find((b) => b.id === bid);
    const brand = prof?.meta?.brokerLabel || prof?.meta?.brokerBrand || 'guotou';
    try {
      if (bid === 'ths' || bid === 'tencent') {
        const res = await api.smartConnectBroker({
          brokerId: bid,
          brokerBrand: brand,
          connectStyle: 'auto_pc',
          accountId: prof?.accountId,
          endpoint: prof?.endpoint,
          autoStartAutopilot: false,
        });
        if (res.needsElevation) {
          openPrivilegeModal(res.elevationReason || res.message, res.elevatedTarget, true);
          return;
        }
        if (res.connected && res.account) {
          setPortfolioCached(false);
          setPortfolioOfflineReason('');
          setData((prev) =>
            prev
              ? {
                  ...prev,
                  brokers: res.brokers || prev.brokers,
                  account: res.account as AccountSnapshot,
                  positions: res.positions || prev.positions,
                }
              : prev
          );
          notify(res.message || '✅ 实盘券商接口已恢复在线直连！');
          refreshTradingPlan(bid).catch(() => {});
          return;
        }
        // Attempt automatic desktop client launch + passive login watcher!
        const lw = await api.launchBrokerLogin({
          brokerId: bid,
          brokerBrand: brand,
          accountId: prof?.accountId,
          endpoint: prof?.endpoint,
        });
        if (lw.watch?.needsElevation) {
          openPrivilegeModal(lw.watch.elevationReason || lw.watch.message, lw.watch.elevatedTarget, true);
          return;
        }
        if (lw.watch?.phase === 'launched') {
          notify(lw.watch.message || '已为您拉起券商客户端，请在客户端输入密码完成登录，登录后将自动接管！');
          return;
        }
        notify(res.message || lw.watch?.message || '请打开并登录券商客户端，或在连接券商页查看详情');
        setTab('brokers');
        return;
      }

      if (bid === 'mt4' || bid === 'mt5') {
        const res = await api.oneClickConnectBroker({
          brokerId: bid,
          connectStyle: 'native_mt',
          commonDir: prof?.meta?.commonDir,
          autoStartAutopilot: false,
        });
        if (res.connected && res.account) {
          setPortfolioCached(false);
          setPortfolioOfflineReason('');
          setData((prev) =>
            prev
              ? {
                  ...prev,
                  brokers: res.brokers || prev.brokers,
                  account: res.account as AccountSnapshot,
                  positions: res.positions || prev.positions,
                }
              : prev
          );
          notify(res.message || `✅ ${bid.toUpperCase()} 实盘已恢复在线！`);
          refreshTradingPlan(bid).catch(() => {});
          return;
        }
        notify(res.message || `请先打开 ${bid.toUpperCase()} 终端并点亮顶部「自动交易」`);
        setTab('brokers');
        return;
      }

      // REST API brokers (binance / okx / bybit / alpaca) — trigger interactive reconnect + auto proxy probe
      const pf = await handleSwitchAccount(bid, true);
      if (pf && !pf.cached) {
        notify('✅ 交易所实盘接口已恢复在线直连！');
      } else {
        notify(pf?.offlineReason || '暂未连通交易所接口，请检查本地代理或 API 密钥状态');
        setTab('brokers');
      }
    } catch (e: unknown) {
      const elev = extractElevationError(e);
      if (elev) {
        openPrivilegeModal(elev.reason, elev.target, true);
        return;
      }
      notify(`唤醒重连提示：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleChangeRiskProfile = async (profile: 'conservative' | 'balanced' | 'aggressive') => {
    if (riskChanging) return;
    setRiskChanging(true);
    try {
      const res = await api.setRiskProfile(profile, activeBrokerRef.current);
      if (res.ok) {
        setData((prev) =>
          prev
            ? {
                ...prev,
                preferences: res.preferences || { ...prev.preferences, riskProfile: profile },
                risk: res.risk || prev.risk,
                bots: res.bots || prev.bots,
              }
            : prev
        );
        if (res.plan) {
          setTradingPlan(res.plan);
        }
        notify(res.message || '已切换交易风险风格，防亏护盾与托管参数已实时生效');
      }
    } catch (e: unknown) {
      notify(`切换风格失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setRiskChanging(false);
    }
  };

  const handleRebalanceBudgets = async () => {
    try {
      const bid = activeBrokerRef.current || 'paper';
      const prof = data?.preferences.riskProfile || 'balanced';
      const res = await api.rebalanceBudgets(bid, prof);
      if (res.ok) {
        setData((prev) => (prev ? { ...prev, bots: res.bots || prev.bots } : prev));
        if (res.plan) {
          setTradingPlan(res.plan);
        }
        notify(res.message || res.result?.summary || '已按 100 股整手门槛最优重算预算');
      }
    } catch (e: unknown) {
      notify(`重算预算失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleRotateOpportunities = async () => {
    try {
      const bid = activeBrokerRef.current || 'paper';
      const prof = data?.preferences.riskProfile || 'balanced';
      const res = await api.rotateOpportunities(bid, prof);
      if (res.ok) {
        setData((prev) => (prev ? { ...prev, bots: res.bots || prev.bots } : prev));
        if (res.plan) {
          setTradingPlan(res.plan);
        }
        notify(res.message || res.result?.summary || '已扫描全市场活跃个股并完成智能轮动');
      }
    } catch (e: unknown) {
      notify(`扫描换股失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const toggleTheme = async () => {
    if (!data) return;
    const next = data.preferences.theme === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, theme: next } } : prev));
    await api.savePreferences({ theme: next }).catch(() => {});
  };

  const toggleColorScheme = async () => {
    if (!data) return;
    const next = data.preferences.colorScheme === 'cn_red_up' ? 'intl_green_up' : 'cn_red_up';
    document.documentElement.setAttribute('data-color-scheme', next);
    setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, colorScheme: next } } : prev));
    await api.savePreferences({ colorScheme: next }).catch(() => {});
  };

  const setUIMode = async (next: 'beginner' | 'pro') => {
    if (!data) return;
    document.documentElement.setAttribute('data-ui-mode', next);
    setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, uiMode: next } } : prev));
    if (next === 'beginner' && (tab === 'scripts' || tab === 'strategies')) {
      setTab('overview');
    }
    await api.savePreferences({ uiMode: next }).catch(() => {});
    notify(next === 'beginner' ? '已切回极简模式，只保留最常用功能' : '已开启专业模式，左侧新增策略回测与脚本工坊');
  };

  const handleToggleKillSwitch = async () => {
    if (!data || killSwitchBusy) return;
    setKillSwitchBusy(true);
    try {
      const next = !data.risk.killSwitchActive;
      const res = await api.setKillSwitch(next);
      setData((prev) => (prev ? { ...prev, risk: res.risk, bots: res.bots } : prev));
      refreshTradingPlan(activeBrokerRef.current).catch(() => {});
      notify(next ? '已全部暂停！所有自动策略均已停止下单' : '已解除暂停保护，可以正常交易');
    } catch (e: unknown) {
      notify(`操作失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setKillSwitchBusy(false);
    }
  };

  const handleDeployBot = async (payload: Record<string, unknown>) => {
    try {
      const res = await api.createBot(payload);
      setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
      refreshTradingPlan(activeBrokerRef.current).catch(() => {});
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
  const riskProfile: 'conservative' | 'balanced' | 'aggressive' =
    data.preferences.riskProfile === 'conservative'
      ? 'conservative'
      : data.preferences.riskProfile === 'aggressive'
        ? 'aggressive'
        : 'balanced';
  const visibleNavItems = NAV_ITEMS.filter((item) => !item.proOnly || uiMode === 'pro');
  const runningCount = data.bots.filter(
    (b) => b.status === 'running' && (b.brokerId || 'paper').toLowerCase() === activeBrokerId.toLowerCase()
  ).length;
  const connectedRealBrokers = data.brokers.filter((b) => {
    if (b.id === 'paper') return false;
    const isRealMode =
      b.mode === 'bridge' ||
      b.mode === 'native_win32' ||
      b.mode === 'live' ||
      b.mode === 'testnet' ||
      b.mode === 'futures' ||
      b.mode === 'futures_testnet' ||
      b.mode === 'live_sync' ||
      (b.id === 'alpaca' && (b.mode === 'paper' || b.hasApiKey));
    if (!isRealMode) return false;
    if (b.mode === 'bridge') {
      const configuredBridge = Boolean(
        b.connected ||
          b.id === activeBrokerId ||
          b.accountId ||
          (b.meta && Object.keys(b.meta).length > 0) ||
          data.liveSyncPortfolios?.[b.id]?.account
      );
      if (!configuredBridge) return false;
    }
    if (b.connected || b.id === activeBrokerId) return true;
    if (data.liveSyncPortfolios?.[b.id]?.account) return true;
    return data.bots.some((bot) => (bot.brokerId || '').toLowerCase() === b.id.toLowerCase());
  });
  const activeRealBrokerObj = data.brokers.find((b) => b.id === activeBrokerId);
  const isActiveDirectOffline = Boolean(
    activeBrokerId !== 'paper' &&
      activeRealBrokerObj?.mode !== 'live_sync' &&
      (portfolioCached || (activeRealBrokerObj && !activeRealBrokerObj.connected))
  );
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
        {/* Ultra-Clean Top Header: Title + Always-Visible Global Account Switcher + Update + Emergency Stop + Settings */}
        <header className="qp-header">
          <div className="qp-header-left">
            <h1 className="qp-page-title">{pageTitle}</h1>
            <div className="qp-acct-switcher" title="随时切换模拟盘或不同券商实盘账户">
              <span
                className={`qp-acct-dot ${activeBrokerId !== 'paper' ? 'live' : 'paper'}`}
                style={isActiveDirectOffline ? { background: 'var(--amber)' } : undefined}
              />
              <span className="qp-acct-prefix">切换账户</span>
              <select
                id="select-global-account"
                aria-label="切换交易账户"
                className="qp-acct-select"
                value={activeBrokerId}
                onChange={(e) => {
                  const val = e.target.value;
                  if (val === '__add_broker__') {
                    setTab('brokers');
                    return;
                  }
                  handleSwitchAccount(val);
                }}
              >
                {connectedRealBrokers.map((rb) => {
                  const rbLive = rb.mode === 'live_sync' || rb.connected;
                  const rbName = rb.meta?.brokerLabel
                    ? `${rb.meta.brokerLabel}实盘`
                    : formatBrokerShortName(rb.id, data.brokers);
                  return (
                    <option key={rb.id} value={rb.id}>
                      {rbLive ? `🟢 ${rbName}` : `🟡 ${rbName}（离线快照 · 待登录）`}
                    </option>
                  );
                })}
                <option value="paper">🧪 免费模拟盘</option>
                <option value="__add_broker__">➕ 登录/添加其他券商账户...</option>
              </select>
            </div>
            {data.risk.killSwitchActive && <span className="qp-tag red">已暂停全部下单</span>}
          </div>

          <div className="qp-header-right">
            {!data.privilege?.isAdmin && data.envScan?.needsElevation && (
              <button
                type="button"
                id="btn-header-elevate"
                className="qp-btn qp-btn-sm"
                style={{
                  borderColor: 'var(--amber)',
                  background: 'var(--amber-soft)',
                  color: 'var(--amber)',
                  fontWeight: 700,
                }}
                onClick={() =>
                  openPrivilegeModal(
                    data.envScan?.elevationReason ||
                      '检测到券商交易客户端正在以 Windows 管理员身份运行，点击向系统申请管理员权限即可自动接管。',
                    data.envScan?.elevatedTarget,
                    true
                  )
                }
              >
                🛡️ 申请管理员权限
              </button>
            )}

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
              disabled={killSwitchBusy}
              onClick={handleToggleKillSwitch}
            >
              {killSwitchBusy ? '处理中...' : data.risk.killSwitchActive ? '恢复自动交易' : '紧急全部停止'}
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
              riskProfile={riskProfile}
              riskChanging={riskChanging}
              tradingPlan={tradingPlan}
              planLoading={planLoading}
              marketSession={data.marketSession}
              portfolioCached={portfolioCached}
              offlineReason={portfolioOfflineReason}
              theme={data.preferences.theme}
              uiMode={uiMode}
              onSwitchAccount={handleSwitchAccount}
              onWakeBroker={handleWakeBroker}
              onChangeRiskProfile={handleChangeRiskProfile}
              onRebalanceBudgets={handleRebalanceBudgets}
              onRotateOpportunities={handleRotateOpportunities}
              onRefreshPlan={() => refreshTradingPlan(activeBrokerId, riskProfile)}
              onOpenSymbol={(sym) => {
                setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, activeSymbol: sym } } : prev));
                setTab('terminal');
              }}
              onBotAction={async (id, action) => {
                try {
                  const res = await api.botAction(id, action);
                  setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                  refreshTradingPlan(activeBrokerId, riskProfile).catch(() => {});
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
                  refreshTradingPlan(activeBrokerId, riskProfile).catch(() => {});
                  notify('已结束并移除该条量化策略');
                } catch (e: unknown) {
                  notify(`移除失败：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onStopAllBots={async (deleteAll = false) => {
                try {
                  const res = await api.stopAllBots(deleteAll, activeBrokerId);
                  setData((prev) => (prev ? { ...prev, bots: res.bots } : prev));
                  refreshTradingPlan(activeBrokerId, riskProfile).catch(() => {});
                  notify(deleteAll ? '已结束并清空当前账户的全部量化策略' : '已暂停当前账户的全部量化策略（仍可随时手动买卖）');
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
                  if (res.account?.brokerId === 'paper' && res.positions && paperSnapshotRef.current) {
                    paperSnapshotRef.current = {
                      ...paperSnapshotRef.current,
                      account: res.account,
                      positions: res.positions,
                    };
                  }
                  notify(
                    res.pausedBots && res.pausedBots > 0
                      ? `✅ 已平仓卖出，并自动暂停该股 ${res.pausedBots} 个量化策略防止买回`
                      : '✅ 平仓卖出委托已提交'
                  );
                } catch (e: unknown) {
                  const elev = extractElevationError(e);
                  if (elev) {
                    openPrivilegeModal(elev.reason, elev.target, true);
                  }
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
                  const elev = extractElevationError(e);
                  if (elev) {
                    openPrivilegeModal(elev.reason, elev.target, true);
                  }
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
              initialRiskProfile={riskProfile}
              smartOrders={data.smartOrders || []}
              webhookToken={data.webhookToken || ''}
              killSwitchActive={data.risk.killSwitchActive}
              onLaunched={(bots, risk, account, msg, positions, orders) => {
                const targetBid = account?.brokerId || activeBrokerRef.current;
                if (targetBid && targetBid !== activeBrokerRef.current) {
                  activeBrokerRef.current = targetBid;
                  prefBrokerRef.current = targetBid;
                  setActiveBrokerId(targetBid);
                }
                if (targetBid === 'paper' && account && positions && paperSnapshotRef.current) {
                  paperSnapshotRef.current = {
                    ...paperSnapshotRef.current,
                    account,
                    positions,
                  };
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
                refreshTradingPlan(targetBid).catch(() => {});
                setTab('overview');
              }}
              onSmartOrdersChanged={(smartOrders) => setData((prev) => (prev ? { ...prev, smartOrders } : prev))}
              onWebhookTokenChanged={(webhookToken) => setData((prev) => (prev ? { ...prev, webhookToken } : prev))}
              onNotify={notify}
              onOpenSymbol={(sym) => {
                setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, activeSymbol: sym } } : prev));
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
              killSwitchActive={data.risk.killSwitchActive}
              theme={data.preferences.theme}
              colorScheme={data.preferences.colorScheme}
              uiMode={uiMode}
              onSelectSymbol={(sym) => {
                setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, activeSymbol: sym } } : prev));
                api.savePreferences({ activeSymbol: sym }).catch(() => {});
              }}
              onSelectInterval={(iv) => {
                setData((prev) => (prev ? { ...prev, preferences: { ...prev.preferences, activeInterval: iv } } : prev));
                api.savePreferences({ activeInterval: iv }).catch(() => {});
              }}
              onWatchlistChanged={(watchlist) => setData((prev) => (prev ? { ...prev, watchlist } : prev))}
              onOrderSuccess={async (acct, positions) => {
                try {
                  const curBid = activeBrokerRef.current;
                  const pf = await api.getPortfolio(curBid);
                  if (acct?.brokerId === 'paper' && positions && paperSnapshotRef.current) {
                    paperSnapshotRef.current = { ...paperSnapshotRef.current, account: acct, positions };
                  } else if (curBid === 'paper' && pf.account && pf.positions && paperSnapshotRef.current) {
                    paperSnapshotRef.current = {
                      ...paperSnapshotRef.current,
                      account: pf.account,
                      positions: pf.positions,
                    };
                  }
                  const sameBroker = !acct?.brokerId || acct.brokerId === curBid;
                  setData((prev) =>
                    prev
                      ? {
                          ...prev,
                          account: sameBroker ? acct || pf.account : pf.account,
                          positions: sameBroker ? positions || pf.positions : pf.positions,
                          orders: pf.orders
                            ? [
                                ...pf.orders,
                                ...prev.orders.filter(
                                  (o) => (o.brokerId || 'paper').toLowerCase() !== curBid.toLowerCase()
                                ),
                              ]
                            : prev.orders,
                        }
                      : prev
                  );
                  refreshTradingPlan(curBid).catch(() => {});
                } catch (e: unknown) {
                  notify(`刷新持仓提示：${e instanceof Error ? e.message : String(e)}`);
                }
              }}
              onPrivilegeRequired={openPrivilegeModal}
              onNotify={notify}
            />
          )}

          {tab === 'strategies' && (
            <StrategyMatrix
              strategies={data.strategies}
              watchlist={data.watchlist}
              marketPresets={data.marketPresets}
              activeSymbol={data.preferences.activeSymbol || 'sh600519'}
              activeBrokerId={activeBrokerId}
              accountEquity={data.account.equity}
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
              activeBrokerId={activeBrokerId}
              accountEquity={data.account.equity}
              theme={data.preferences.theme}
              onScriptsChanged={(scripts) => setData((prev) => (prev ? { ...prev, scripts } : prev))}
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
              privilege={data.privilege}
              liveSyncPortfolios={data.liveSyncPortfolios}
              quotes={quotes}
              watchlist={data.watchlist}
              aiConfig={data.aiConfig}
              aiProviders={data.aiProviders}
              uiMode={uiMode}
              onBrokersChanged={(brokers) => setData((prev) => (prev ? { ...prev, brokers } : prev))}
              onAccountConnected={(account, positions, watchlist, autopilotBots) => {
                const bid = account.brokerId || 'ths';
                const nextPos = positions ?? [];
                activeBrokerRef.current = bid;
                prefBrokerRef.current = bid;
                setActiveBrokerId(bid);
                setPortfolioCached(false);
                setPortfolioOfflineReason('');
                setData((prev) => {
                  if (!prev) return prev;
                  let nextBots = prev.bots.map((b) =>
                    bid !== 'paper' && (b.brokerId || 'paper') === 'paper' && b.status === 'running'
                      ? { ...b, status: 'paused', lastReason: '已切换到真实券商账户，自动暂停模拟盘策略' }
                      : b
                  );
                  if (autopilotBots && autopilotBots.length > 0) {
                    const replacedKeys = new Set(
                      autopilotBots.map((b) => `${b.brokerId.toLowerCase()}:${b.symbol.toLowerCase()}`)
                    );
                    nextBots = [
                      ...nextBots.filter((b) => !replacedKeys.has(`${b.brokerId.toLowerCase()}:${b.symbol.toLowerCase()}`)),
                      ...autopilotBots,
                    ];
                  }
                  return {
                    ...prev,
                    account,
                    positions: nextPos,
                    equityHistory: bid === 'paper' ? prev.equityHistory : [],
                    watchlist: watchlist ?? prev.watchlist,
                    bots: nextBots,
                    liveSyncPortfolios:
                      bid !== 'paper'
                        ? { ...(prev.liveSyncPortfolios || {}), [bid]: { account, positions: nextPos } }
                        : prev.liveSyncPortfolios,
                    preferences: { ...prev.preferences, defaultBroker: bid },
                  };
                });
                api.savePreferences({ defaultBroker: bid }).catch(() => {});
                refreshTradingPlan(bid).catch(() => {});
              }}
              onPrivilegeRequired={openPrivilegeModal}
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
              onRiskChanged={(risk) => setData((prev) => (prev ? { ...prev, risk } : prev))}
              onUpdaterChanged={(updater) => setData((prev) => (prev ? { ...prev, updater } : prev))}
              onOpenUpdateModal={() => setUpdateModalOpen(true)}
              onPaperReset={async () => {
                try {
                  const res = await api.resetPaper(1000000);
                  activeBrokerRef.current = 'paper';
                  prefBrokerRef.current = 'paper';
                  setActiveBrokerId('paper');
                  paperSnapshotRef.current = { account: res.account, positions: [], equityHistory: [] };
                  setData((prev) =>
                    prev
                      ? {
                          ...prev,
                          account: res.account,
                          positions: [],
                          equityHistory: [],
                          preferences: { ...prev.preferences, defaultBroker: 'paper' },
                        }
                      : prev
                  );
                  api.savePreferences({ defaultBroker: 'paper' }).catch(() => {});
                  refreshTradingPlan('paper').catch(() => {});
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
        onPrivilegeRequired={openPrivilegeModal}
        onClose={handleCloseUpdateModal}
        onNotify={notify}
      />

      {/* Explicit Zero-Silent OS Administrator Privilege Request Modal */}
      <PrivilegeModal
        open={privilegeModal.open}
        reason={privilegeModal.reason}
        target={privilegeModal.target}
        privilege={data.privilege}
        autoTrigger={privilegeModal.autoTrigger}
        onClose={() => setPrivilegeModal((prev) => ({ ...prev, open: false, autoTrigger: false }))}
        onNotify={notify}
      />

      {toast && <div className="qp-toast">{toast}</div>}
    </div>
  );
}
