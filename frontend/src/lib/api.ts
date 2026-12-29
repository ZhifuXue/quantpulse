import type {
  AIConfig,
  AccountSnapshot,
  BacktestResult,
  Bar,
  BootstrapData,
  BotInstance,
  BridgeFile,
  BrokerProfile,
  CustomScript,
  ElevationResult,
  MultiBatchReport,
  OneClickAutopilotResponse,
  Order,
  Position,
  PrivilegeStatus,
  Quote,
  RiskConfig,
  SearchResult,
  SymbolFusionSpec,
  UpdaterStatus,
  UserPreferences,
  WatchlistItem,
} from '../types/quant';

export class ApiError extends Error {
  needsElevation?: boolean;
  elevatedTarget?: string;
  elevationReason?: string;
  status?: number;

  constructor(message: string, extras?: { needsElevation?: boolean; elevatedTarget?: string; elevationReason?: string; status?: number }) {
    super(message);
    this.name = 'ApiError';
    this.needsElevation = extras?.needsElevation;
    this.elevatedTarget = extras?.elevatedTarget;
    this.elevationReason = extras?.elevationReason;
    this.status = extras?.status;
  }
}

export function extractElevationError(err: unknown): { reason: string; target?: string } | null {
  if (err instanceof ApiError && err.needsElevation) {
    return {
      reason: err.elevationReason || err.message,
      target: err.elevatedTarget,
    };
  }
  return null;
}

async function request<T>(url: string, opts?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    headers: { 'Content-Type': 'application/json' },
    ...opts,
  });
  const text = await res.text();
  let data: Record<string, unknown> | null = null;
  try {
    data = text ? (JSON.parse(text) as Record<string, unknown>) : null;
  } catch {
    if (!res.ok) {
      throw new ApiError(`服务暂时无法访问 (状态码 ${res.status})`, { status: res.status });
    }
    throw new Error('返回数据格式异常，请稍后重试');
  }
  if (!res.ok) {
    const errMsg =
      data && typeof data.error === 'string' && data.error.trim()
        ? data.error
        : `服务请求失败 (状态码 ${res.status})`;
    throw new ApiError(errMsg, {
      status: res.status,
      needsElevation: Boolean(data?.needsElevation),
      elevatedTarget: typeof data?.elevatedTarget === 'string' ? data.elevatedTarget : undefined,
      elevationReason: typeof data?.elevationReason === 'string' ? data.elevationReason : undefined,
    });
  }
  return data as T;
}

export const api = {
  bootstrap: () => request<BootstrapData>('/api/bootstrap'),

  getPrivilegeStatus: () =>
    request<{
      ok: boolean;
      privilege: PrivilegeStatus;
      needsElevation: boolean;
      elevatedTarget?: string;
      elevationReason?: string;
    }>('/api/system/privilege'),

  requestElevation: (reason: string) =>
    request<ElevationResult>('/api/system/request-elevation', {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),

  savePreferences: (pref: Partial<UserPreferences>) =>
    request<{ ok: boolean; preferences: UserPreferences }>('/api/preferences', {
      method: 'POST',
      body: JSON.stringify(pref),
    }),

  getQuotes: (symbols?: string[]) =>
    request<{ ok: boolean; quotes: Quote[] }>(
      symbols && symbols.length > 0
        ? `/api/market/quotes?symbols=${encodeURIComponent(symbols.join(','))}`
        : '/api/market/quotes'
    ),

  getKlines: (symbol: string, interval = '1d', limit = 220, source = '') =>
    request<{ ok: boolean; symbol: string; interval: string; source: string; quote: Quote; bars: Bar[] }>(
      `/api/market/klines?symbol=${encodeURIComponent(symbol)}&interval=${encodeURIComponent(interval)}&limit=${limit}&source=${encodeURIComponent(source)}`
    ),

  searchSymbols: (q: string) =>
    request<{ ok: boolean; results: SearchResult[] }>(`/api/market/search?q=${encodeURIComponent(q)}`),

  getStockNews: (symbol: string, limit = 18, name = '') =>
    request<{
      ok: boolean;
      symbol: string;
      displayName: string;
      source: string;
      items: import('../types/quant').NewsItem[];
    }>(
      `/api/market/news?symbol=${encodeURIComponent(symbol)}&limit=${limit}${
        name ? `&name=${encodeURIComponent(name)}` : ''
      }`
    ),

  addWatchlist: (item: WatchlistItem) =>
    request<{ ok: boolean; watchlist: WatchlistItem[] }>('/api/watchlist', {
      method: 'POST',
      body: JSON.stringify(item),
    }),

  removeWatchlist: (symbol: string) =>
    request<{ ok: boolean; watchlist: WatchlistItem[] }>(`/api/watchlist?symbol=${encodeURIComponent(symbol)}`, {
      method: 'DELETE',
    }),

  importTHSBlock: (content: string) =>
    request<{ ok: boolean; imported: number; codes: string[]; watchlist: WatchlistItem[] }>('/api/watchlist/import-ths', {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  getPortfolio: (brokerId = 'paper', interactive = false) =>
    request<{
      ok: boolean;
      cached?: boolean;
      waitingClient?: boolean;
      offlineReason?: string;
      needsElevation?: boolean;
      elevatedTarget?: string;
      elevationReason?: string;
      account: AccountSnapshot;
      positions: Position[];
      orders: Order[];
      equityHistory?: import('../types/quant').EquityPoint[];
    }>(`/api/portfolio?brokerId=${encodeURIComponent(brokerId)}${interactive ? '&interactive=1' : ''}`),

  placeOrder: (payload: Record<string, unknown>) =>
    request<{ ok: boolean; order: Order; risk: { allowed: boolean; normalizedQty: number; estimatedCost: number; warnings?: string[]; rejectReason?: string }; account?: AccountSnapshot; positions?: Position[]; orders?: Order[] }>(
      '/api/orders',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  cancelOrder: (payload: { orderId: string; brokerId?: string; symbol?: string }) =>
    request<{ ok: boolean; order?: Order; orders: Order[]; error?: string }>('/api/orders/cancel', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  closePosition: (payload: {
    brokerId: string;
    symbol: string;
    ratio?: number;
    quantity?: number;
    pauseBot?: boolean;
    reason?: string;
  }) =>
    request<{
      ok: boolean;
      order?: Order;
      account?: AccountSnapshot;
      positions?: Position[];
      orders?: Order[];
      bots?: BotInstance[];
      pausedBots?: number;
      error?: string;
    }>('/api/positions/close', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  resetPaper: (initialEquity: number) =>
    request<{ ok: boolean; account: AccountSnapshot }>('/api/paper/reset', {
      method: 'POST',
      body: JSON.stringify({ initialEquity }),
    }),

  configureBroker: (payload: Record<string, unknown>) =>
    request<{ ok: boolean; broker: BrokerProfile; brokers: BrokerProfile[] }>('/api/brokers/configure', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  testBroker: (id: string) =>
    request<{ ok: boolean; latencyMs: number; message: string; broker: BrokerProfile }>('/api/brokers/test', {
      method: 'POST',
      body: JSON.stringify({ id }),
    }),

  getCNBrokerCatalog: () =>
    request<{ ok: boolean; brokers: import('../types/quant').CNBrokerPreset[] }>('/api/brokers/cn-catalog'),

  scanLocalTradingEnv: (brokerHint = '') =>
    request<{ ok: boolean; scan: import('../types/quant').LocalEnvScanResult }>('/api/brokers/scan', {
      method: 'POST',
      body: JSON.stringify({ brokerHint }),
    }),

  oneClickConnectBroker: (payload: import('../types/quant').OneClickConnectPayload) =>
    request<import('../types/quant').OneClickConnectResponse>('/api/brokers/one-click-connect', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  smartConnectBroker: (payload: import('../types/quant').OneClickConnectPayload) =>
    request<import('../types/quant').OneClickConnectResponse>('/api/brokers/smart-connect', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  launchBrokerLogin: (payload: { brokerId?: string; brokerBrand: string; accountId?: string; endpoint?: string }) =>
    request<{ ok: boolean; watch: import('../types/quant').LoginWatchStatus; brokers: BrokerProfile[] }>(
      '/api/brokers/login-launch',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),

  stopLoginWatch: () =>
    request<{ ok: boolean; watch: import('../types/quant').LoginWatchStatus }>('/api/brokers/login-watch/stop', {
      method: 'POST',
      body: JSON.stringify({}),
    }),

  getPublicExitIP: (proxyUrl = '') =>
    request<{ ok: boolean; ip: string; proxyUsed?: string; error?: string }>(
      `/api/brokers/public-ip${proxyUrl ? `?proxyUrl=${encodeURIComponent(proxyUrl)}` : ''}`
    ),

  getBridges: () => request<{ ok: boolean; bridges: BridgeFile[] }>('/api/bridges'),

  runBacktest: (payload: Record<string, unknown>) =>
    request<{ ok: boolean; result: BacktestResult }>('/api/backtest', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  runLeaderboard: (symbol: string, interval = '1d', riskLevel = 0) =>
    request<{ ok: boolean; symbol: string; interval: string; dataSource: string; leaderboard: BacktestResult[] }>(
      `/api/backtest/leaderboard?symbol=${encodeURIComponent(symbol)}&interval=${encodeURIComponent(interval)}&riskLevel=${riskLevel}`
    ),

  runMultiBatchBacktest: (payload: Record<string, unknown>) =>
    request<{ ok: boolean; report: MultiBatchReport }>('/api/backtest/multi-batch', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  runSymbolMatrix: (symbols: string[], riskProfile = 'balanced', limit = 2400) =>
    request<{ ok: boolean; riskProfile: string; count: number; reports: MultiBatchReport[] }>('/api/backtest/matrix', {
      method: 'POST',
      body: JSON.stringify({ symbols, riskProfile, limit }),
    }),

  getSmartPlan: (symbol: string, riskProfile = 'balanced', capital = 100000) =>
    request<{
      ok: boolean;
      best: MultiBatchReport;
      alternatives: MultiBatchReport[];
      recommendedRisk: RiskConfig;
      affordabilityNote?: string;
      suggestedAffordableSymbol?: string;
    }>('/api/autopilot/smart-plan', {
      method: 'POST',
      body: JSON.stringify({ symbol, riskProfile, capital }),
    }),

  smartPickCN: (brokerId = 'paper', riskProfile = '', capital = 0, count = 3) => {
    const qs = new URLSearchParams();
    if (brokerId) qs.set('brokerId', brokerId);
    if (riskProfile) qs.set('riskProfile', riskProfile);
    if (capital > 0) qs.set('capital', String(Math.round(capital)));
    if (count > 0) qs.set('count', String(count));
    return request<import('../types/quant').SmartPickResponse>(`/api/autopilot/smart-pick?${qs.toString()}`);
  },

  launchOneClickAutopilot: (payload: {
    symbols: string[];
    riskProfile: 'conservative' | 'balanced' | 'aggressive';
    totalCapital?: number;
    capitalPct?: number;
    brokerId: string;
    useAi?: boolean;
  }) =>
    request<OneClickAutopilotResponse>('/api/autopilot/one-click', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  getTradingPlan: (brokerId: string, riskProfile = '') =>
    request<{ ok: boolean; plan: import('../types/quant').TradingPlanSnapshot }>(
      `/api/autopilot/plan?brokerId=${encodeURIComponent(brokerId)}${
        riskProfile ? `&riskProfile=${encodeURIComponent(riskProfile)}` : ''
      }`
    ),

  getTradeHealth: (brokerId: string, probe = false) =>
    request<{ ok: boolean; health: import('../types/quant').TradeHealthReport }>(
      `/api/diagnostics/trade-health?brokerId=${encodeURIComponent(brokerId)}${probe ? '&probe=1' : ''}`
    ),

  setRiskProfile: (riskProfile: 'conservative' | 'balanced' | 'aggressive', brokerId: string) =>
    request<{
      ok: boolean;
      message: string;
      preferences: UserPreferences;
      risk: RiskConfig;
      bots: BotInstance[];
      plan: import('../types/quant').TradingPlanSnapshot;
    }>('/api/autopilot/risk-profile', {
      method: 'POST',
      body: JSON.stringify({ riskProfile, brokerId }),
    }),

  rebalanceBudgets: (brokerId: string, riskProfile = '') =>
    request<{
      ok: boolean;
      message: string;
      result: import('../types/quant').BudgetOptimizeResult;
      bots: BotInstance[];
      plan: import('../types/quant').TradingPlanSnapshot;
    }>('/api/autopilot/rebalance-budgets', {
      method: 'POST',
      body: JSON.stringify({ brokerId, riskProfile }),
    }),

  rotateOpportunities: (brokerId: string, riskProfile = '') =>
    request<{
      ok: boolean;
      message: string;
      result: import('../types/quant').OpportunityRotationResult;
      bots: BotInstance[];
      plan: import('../types/quant').TradingPlanSnapshot;
    }>('/api/autopilot/rotate-opportunities', {
      method: 'POST',
      body: JSON.stringify({ brokerId, riskProfile }),
    }),

  saveScript: (script: Partial<CustomScript>) =>
    request<{ ok: boolean; script: CustomScript; scripts: CustomScript[] }>('/api/scripts', {
      method: 'POST',
      body: JSON.stringify(script),
    }),

  deleteScript: (id: string) =>
    request<{ ok: boolean; scripts: CustomScript[] }>(`/api/scripts?id=${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  validateScript: (language: string, code: string) =>
    request<{ ok: boolean; message?: string; error?: string }>('/api/scripts/validate', {
      method: 'POST',
      body: JSON.stringify({ language, code }),
    }),

  getSymbolFusionScript: (symbol: string, save = false) =>
    save
      ? request<{ ok: boolean; dataSource: string; spec: SymbolFusionSpec; script: CustomScript; scripts: CustomScript[]; flagships: SymbolFusionSpec[] }>('/api/scripts/symbol-fusion', {
          method: 'POST',
          body: JSON.stringify({ symbol, save: true }),
        })
      : request<{ ok: boolean; dataSource: string; spec: SymbolFusionSpec; script: CustomScript; flagships: SymbolFusionSpec[] }>(
          `/api/scripts/symbol-fusion?symbol=${encodeURIComponent(symbol)}`
        ),

  createBot: (payload: Record<string, unknown>) =>
    request<{ ok: boolean; bot: BotInstance; bots: BotInstance[] }>('/api/bots', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  botAction: (id: string, action: 'start' | 'pause' | 'run_once') =>
    request<{ ok: boolean; bot: BotInstance; bots: BotInstance[] }>('/api/bots/action', {
      method: 'POST',
      body: JSON.stringify({ id, action }),
    }),

  stopAllBots: (deleteAll = false, brokerId = '') =>
    request<{ ok: boolean; bots: BotInstance[] }>('/api/bots/stop-all', {
      method: 'POST',
      body: JSON.stringify({ deleteAll, brokerId }),
    }),

  deleteBot: (id: string) =>
    request<{ ok: boolean; bots: BotInstance[] }>(`/api/bots?id=${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  saveAIConfig: (cfg: Partial<AIConfig> & { apiKey?: string }) =>
    request<{ ok: boolean; config: AIConfig }>('/api/ai/config', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),

  testAI: (symbol: string) =>
    request<{ ok: boolean; decision: Record<string, unknown>; quantSignal: Record<string, unknown>; error?: string }>('/api/ai/test', {
      method: 'POST',
      body: JSON.stringify({ symbol }),
    }),

  saveRisk: (cfg: RiskConfig) =>
    request<{ ok: boolean; risk: RiskConfig }>('/api/risk', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),

  setKillSwitch: (active: boolean) =>
    request<{ ok: boolean; risk: RiskConfig; bots: BotInstance[] }>('/api/risk/kill-switch', {
      method: 'POST',
      body: JSON.stringify({ active }),
    }),

  syncLiveHoldings: (payload: {
    brokerId?: string;
    brokerBrand?: string;
    updateCash?: boolean;
    cash?: number;
    replaceAll?: boolean;
    webhookUrl?: string;
    holdings?: { symbol: string; quantity: number; avgCost: number }[];
  }) =>
    request<{ ok: boolean; account: AccountSnapshot; positions: Position[]; brokers: BrokerProfile[]; watchlist: WatchlistItem[] }>(
      '/api/portfolio/sync-holdings',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  parseHoldingsText: (text: string) =>
    request<import('../types/quant').ParseHoldingsResponse>('/api/portfolio/parse-holdings', {
      method: 'POST',
      body: JSON.stringify({ text }),
    }),

  testWebhook: (webhookUrl: string, brokerLabel = '') =>
    request<{ ok: boolean; message?: string; error?: string }>('/api/brokers/test-webhook', {
      method: 'POST',
      body: JSON.stringify({ webhookUrl, brokerLabel }),
    }),

  getUpdaterStatus: () =>
    request<{ ok: boolean; status: UpdaterStatus }>('/api/updater/status'),

  checkUpdates: (manifestUrl = '') =>
    request<{ ok: boolean; status: UpdaterStatus; error?: string }>('/api/updater/check', {
      method: 'POST',
      body: JSON.stringify({ manifestUrl }),
    }),

  downloadUpdate: (key = '', asyncMode = false) =>
    request<{ ok: boolean; status: UpdaterStatus }>('/api/updater/download', {
      method: 'POST',
      body: JSON.stringify({ key, async: asyncMode }),
    }),

  cancelUpdateDownload: () =>
    request<{ ok: boolean; status: UpdaterStatus }>('/api/updater/cancel', {
      method: 'POST',
      body: JSON.stringify({}),
    }),

  applyUpdate: (dryRun = false) =>
    request<{
      ok: boolean;
      error?: string;
      needsElevation?: boolean;
      elevationReason?: string;
      result: {
        ok: boolean;
        message: string;
        relaunching: boolean;
        needsElevation?: boolean;
        elevationReason?: string;
        userCancelled?: boolean;
      };
    }>('/api/updater/apply', {
      method: 'POST',
      body: JSON.stringify({ dryRun }),
    }),

  cleanupUpdateCache: () =>
    request<{ ok: boolean; removed: number; freedBytes: number; status: UpdaterStatus }>('/api/updater/cleanup', {
      method: 'POST',
    }),

  getSmartOrders: () =>
    request<{ ok: boolean; smartOrders: import('../types/quant').SmartOrder[] }>('/api/smart-orders'),

  createSmartOrder: (payload: Partial<import('../types/quant').SmartOrder>) =>
    request<{ ok: boolean; smartOrder: import('../types/quant').SmartOrder; smartOrders: import('../types/quant').SmartOrder[] }>(
      '/api/smart-orders',
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  smartOrderAction: (id: string, action: 'pause' | 'resume') =>
    request<{ ok: boolean; smartOrder: import('../types/quant').SmartOrder; smartOrders: import('../types/quant').SmartOrder[] }>(
      '/api/smart-orders/action',
      { method: 'POST', body: JSON.stringify({ id, action }) }
    ),

  deleteSmartOrder: (id: string) =>
    request<{ ok: boolean; smartOrders: import('../types/quant').SmartOrder[] }>(
      `/api/smart-orders?id=${encodeURIComponent(id)}`,
      { method: 'DELETE' }
    ),

  getWebhookConfig: () =>
    request<{ ok: boolean; webhookToken: string; endpoint: string }>('/api/webhook/config'),

  rotateWebhookToken: () =>
    request<{ ok: boolean; webhookToken: string; endpoint: string }>('/api/webhook/config', {
      method: 'POST',
    }),

  sendWebhookSignal: (payload: Record<string, unknown>, token: string) =>
    request<{ ok: boolean; order?: Order; message?: string; error?: string }>('/api/webhook/signal', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-QP-Token': token },
      body: JSON.stringify(payload),
    }),
};

export function connectLiveSocket(
  onMessage: (topic: string, data: unknown) => void,
  onStatus?: (connected: boolean) => void
): () => void {
  let ws: WebSocket | null = null;
  let closed = false;
  let retryTimer: number | undefined;

  const open = () => {
    if (closed) return;
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    ws = new WebSocket(`${proto}//${window.location.host}/api/ws`);
    ws.onopen = () => {
      if (!closed) onStatus?.(true);
    };
    ws.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data);
        if (parsed && parsed.topic) {
          onMessage(parsed.topic, parsed.data);
        }
      } catch {
        // ignore malformed frames
      }
    };
    ws.onerror = () => {
      if (!closed) onStatus?.(false);
    };
    ws.onclose = () => {
      if (!closed) {
        onStatus?.(false);
        retryTimer = window.setTimeout(open, 2500);
      }
    };
  };
  open();

  return () => {
    closed = true;
    if (retryTimer) window.clearTimeout(retryTimer);
    if (ws) ws.close();
  };
}
