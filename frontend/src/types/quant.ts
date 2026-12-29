export type MarketClass = 'CN_STOCK' | 'HK_STOCK' | 'US_STOCK' | 'FOREX' | 'CRYPTO';

export interface Bar {
  timestamp: number;
  timeStr: string;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
  turnover?: number;
}

export interface Level {
  price: number;
  volume: number;
}

export interface Quote {
  symbol: string;
  displayName: string;
  market: MarketClass;
  source: string;
  directChina: boolean;
  price: number;
  prevClose: number;
  open: number;
  high: number;
  low: number;
  change: number;
  changePct: number;
  volume: number;
  turnover: number;
  bids?: Level[];
  asks?: Level[];
  latencyMs: number;
  updatedAt: number;
  currency: string;
}

export interface SearchResult {
  symbol: string;
  name: string;
  market: MarketClass;
  source: string;
  directChina: boolean;
}

export interface WatchlistItem {
  symbol: string;
  name: string;
  market: MarketClass;
  source: string;
  directChina: boolean;
}

export interface NewsItem {
  id: string;
  symbol: string;
  title: string;
  summary?: string;
  source: string;
  category: '资讯' | '公告' | '研报' | '快讯' | string;
  url: string;
  publishedAt: number;
  timeStr: string;
  sentiment: 'positive' | 'negative' | 'neutral';
}

export interface UserPreferences {
  theme: 'light' | 'dark';
  colorScheme: 'cn_red_up' | 'intl_green_up';
  defaultBroker: string;
  activeSymbol: string;
  activeInterval: string;
  uiMode?: 'beginner' | 'pro';
  riskProfile?: 'aggressive' | 'balanced' | 'conservative';
}

export interface AccountSnapshot {
  brokerId: string;
  brokerName: string;
  mode: string;
  currency: string;
  initialEquity: number;
  cash: number;
  marketValue: number;
  equity: number;
  unrealizedPnl: number;
  realizedPnl: number;
  todayPnl: number;
  todayPnlPct: number;
  peakEquity: number;
  drawdownPct: number;
  buyingPower: number;
  updatedAt: number;
}

export interface Position {
  brokerId: string;
  symbol: string;
  displayName?: string;
  market: MarketClass;
  quantity: number;
  availableQty: number;
  avgCost: number;
  currentPrice: number;
  marketValue: number;
  unrealizedPnl: number;
  unrealizedPct: number;
  realizedPnl: number;
  stopLoss?: number;
  takeProfit?: number;
  strategyId?: string;
}

export interface Order {
  id: string;
  clientOrderId: string;
  brokerId: string;
  symbol: string;
  market: MarketClass;
  side: 'BUY' | 'SELL';
  type: 'MARKET' | 'LIMIT' | 'STOP';
  quantity: number;
  filledQty: number;
  price: number;
  avgFillPrice: number;
  commission: number;
  slippageBps: number;
  stopLoss?: number;
  takeProfit?: number;
  status: string;
  strategyId?: string;
  botId?: string;
  reason?: string;
  aiSummary?: string;
  errorMessage?: string;
  createdAt: number;
  updatedAt: number;
}

export interface EquityPoint {
  timestamp: number;
  timeStr: string;
  equity: number;
  benchmark?: number;
  drawdownPct: number;
}

export interface BrokerProfile {
  id: string;
  name: string;
  category: string;
  directChina: boolean;
  enabled: boolean;
  connected: boolean;
  mode: string;
  endpoint?: string;
  proxyUrl?: string;
  accountId?: string;
  hasApiKey: boolean;
  apiKeyMasked?: string;
  hasSecret: boolean;
  hasPassphrase: boolean;
  latencyMs: number;
  lastCheckAt?: number;
  statusMessage?: string;
  capabilities: string[];
  meta?: Record<string, string>;
}

export interface CNBrokerPreset {
  id: string;
  name: string;
  shortName: string;
  aliases: string[];
  featured?: boolean;
  qmtSupported: boolean;
  ptradeSupported?: boolean;
  officialDownloadUrl?: string;
  thsNameHint: string;
  qmtKeywords: string[];
  tdxKeywords: string[];
  note: string;
}

export interface PrivilegeStatus {
  os: string;
  isAdmin: boolean;
  canElevate: boolean;
  message?: string;
}

export interface ElevationResult {
  ok: boolean;
  isAdmin: boolean;
  elevating: boolean;
  userCancelled?: boolean;
  requiresManual?: boolean;
  message: string;
}

export interface PrivilegePromptPayload {
  needsElevation: boolean;
  target?: string;
  reason: string;
  source?: string;
  privilege?: PrivilegeStatus;
}

export interface LoginWatchStatus {
  active: boolean;
  brokerId: string;
  brokerBrand: string;
  brokerLabel: string;
  phase: 'idle' | 'launched' | 'awaiting_install' | 'elevation_required' | 'connected' | 'timeout' | 'stopped';
  launchedExe?: string;
  officialDownloadUrl?: string;
  thsDownloadUrl: string;
  needsElevation?: boolean;
  elevatedTarget?: string;
  elevationReason?: string;
  autopilotStarted?: boolean;
  autopilotMessage?: string;
  autopilotBots?: BotInstance[];
  message: string;
  startedAt?: number;
  expiresAt?: number;
  connectedMode?: string;
  account?: AccountSnapshot;
  positions?: Position[];
}

export interface LocalEnvScanResult {
  os: string;
  isAdmin?: boolean;
  needsElevation?: boolean;
  elevatedTarget?: string;
  elevationReason?: string;
  qmtDirs: string[];
  qmtPython?: string;
  xiadanPaths: string[];
  tdxPaths: string[];
  nativeWin32Window?: string;
  detectedBrokerName?: string;
  runningBrokers?: string[];
  mt4ExpertsDirs: string[];
  mt5ExpertsDirs: string[];
  mt4StateReady: boolean;
  mt5StateReady: boolean;
  mt4CommonDir?: string;
  mt5CommonDir?: string;
  systemPython?: string;
  detectedProxy?: string;
  summary: string;
}

export interface OneClickConnectPayload {
  brokerId: string;
  brokerBrand?: string;
  connectStyle?: 'auto_pc' | 'qmt' | 'native_win32' | 'ths_tdx' | 'direct_api' | 'live_sync' | 'native_mt' | 'api_auto';
  mode?: string;
  endpoint?: string;
  accountId?: string;
  clientPath?: string;
  commonDir?: string;
  proxyUrl?: string;
  apiKey?: string;
  apiSecret?: string;
  passphrase?: string;
  initialCash?: number;
  holdings?: { symbol: string; quantity: number; avgCost: number }[];
  webhookUrl?: string;
  allowLiveSyncFallback?: boolean;
  autoStartAutopilot?: boolean;
}

export interface OneClickConnectResponse {
  ok: boolean;
  connected: boolean;
  modeUsed: string;
  brokerLabel?: string;
  proxyDetected?: string;
  isAdmin?: boolean;
  needsElevation?: boolean;
  elevatedTarget?: string;
  elevationReason?: string;
  autopilotStarted?: boolean;
  autopilotMessage?: string;
  autopilotBots?: BotInstance[];
  message: string;
  nextSteps?: string[];
  deployedFiles?: string[];
  scan?: LocalEnvScanResult;
  broker: BrokerProfile;
  brokers: BrokerProfile[];
  account?: AccountSnapshot;
  positions?: Position[];
  watch?: LoginWatchStatus;
}

export interface StrategyMeta {
  id: string;
  name: string;
  englishName: string;
  riskTier: number;
  riskLabel: string;
  defaultRisk: number;
  style: string;
  targetSharpe: string;
  targetDrawdown: string;
  bestMarkets: string[];
  summary: string;
  mathEdge: string;
  recommended?: boolean;
}

export interface MarketFrequencyProfile {
  market: MarketClass;
  marketName: string;
  tradingHours: string;
  settlementRule: string;
  optimalInterval: string;
  supportedIntervals: string[];
  recommendedPollSec: number;
  recommendedStrategy: string;
  tailoredScriptId: string;
  feeStructure: string;
  cadenceRationale: string;
}

export interface TradeMarker {
  index: number;
  timestamp: number;
  timeStr: string;
  side: 'BUY' | 'SELL';
  price: number;
  quantity: number;
  fee: number;
  pnl: number;
  returnPct: number;
  reason: string;
}

export interface BacktestResult {
  strategyId: string;
  strategyName: string;
  symbol: string;
  interval: string;
  dataSource: string;
  barsAnalyzed: number;
  initialCapital: number;
  finalEquity: number;
  totalReturnPct: number;
  annualizedPct: number;
  benchmarkPct: number;
  alphaPct: number;
  sharpeRatio: number;
  sortinoRatio: number;
  calmarRatio: number;
  maxDrawdownPct: number;
  winRatePct: number;
  profitFactor: number;
  totalTrades: number;
  winningTrades: number;
  losingTrades: number;
  avgWinPct: number;
  avgLossPct: number;
  walkForwardOosPct: number;
  equityCurve: EquityPoint[];
  trades: TradeMarker[];
  bars?: Bar[];
}

export interface BatchMetrics {
  batchIndex: number;
  label: string;
  startTime: string;
  endTime: string;
  barsCount: number;
  returnPct: number;
  benchmarkPct: number;
  alphaPct: number;
  maxDrawdownPct: number;
  sharpeRatio: number;
  winRatePct: number;
  totalTrades: number;
}

export interface ExtremeRegimeMetrics {
  regimeId: 'crash' | 'vol_shock' | 'whipsaw' | 'v_reversal' | 'bull_impulse';
  label: string;
  startTime: string;
  endTime: string;
  barsCount: number;
  returnPct: number;
  benchmarkPct: number;
  crisisAlphaPct: number;
  maxDrawdownPct: number;
  winRatePct: number;
  totalTrades: number;
  survived: boolean;
}

export interface MultiBatchReport {
  symbol: string;
  displayName: string;
  market: MarketClass;
  interval: string;
  dataSource: string;
  totalBars: number;
  strategyId: string;
  strategyName: string;
  isCustomScript: boolean;
  riskLevel: number;
  numBatches: number;
  full: BacktestResult;
  batches: BatchMetrics[];
  positiveBatches: number;
  nonNegativeBatches: number;
  outperformBatches: number;
  batchConsistencyPct: number;
  medianBatchReturnPct: number;
  worstBatchReturnPct: number;
  bestBatchReturnPct: number;
  worstBatchDdPct: number;
  stressRegimes?: ExtremeRegimeMetrics[];
  extremeSurvivalPct: number;
  crisisAlphaPct: number;
  worstExtremeDdPct: number;
  safetyGrade: string;
  score: number;
  plainExplanation: string;
  fusedGenes?: string[];
  symbolArchetype?: string;
}

export interface SymbolFusionSpec {
  symbol: string;
  displayName: string;
  market: MarketClass;
  archetype: string;
  archetypeLabel: string;
  strategyId: string;
  strategyName: string;
  recommendedInterval: string;
  fusedGenes: string[];
  fastHma: number;
  slowHma: number;
  midEma: number;
  macroEma: number;
  erMin: number;
  entropyCap: number;
  whaleMin: number;
  skewMin: number;
  springRsi3: number;
  minStopFloor: number;
  baseAtrStopMult: number;
  ratchetMidMult: number;
  ratchetTightMult: number;
  targetDownVol: number;
  enableTrendReentry: boolean;
  enableRangeSweepBiDir: boolean;
  allowShortWaterfall: boolean;
  allowCapitulationBounce: boolean;
}

export interface OneClickAutopilotResponse {
  ok: boolean;
  summaryMessage: string;
  notes?: string[];
  reports: MultiBatchReport[];
  createdBots: BotInstance[];
  bots: BotInstance[];
  risk: RiskConfig;
  account: AccountSnapshot;
  positions?: Position[];
  orders?: Order[];
}

export interface CustomScript {
  id: string;
  name: string;
  language: 'js' | 'python';
  description: string;
  riskTier: number;
  code: string;
  updatedAt: number;
}

export interface AIDecision {
  provider: string;
  model: string;
  action: string;
  confidence: number;
  sizeMultiplier: number;
  stopLossPct: number;
  takeProfitPct: number;
  reasoning: string;
  latencyMs: number;
  fallbackUsed: boolean;
  timestamp: number;
}

export interface BotInstance {
  id: string;
  name: string;
  brokerId: string;
  symbol: string;
  displayName?: string;
  market: MarketClass;
  interval: string;
  pollIntervalSec: number;
  strategyId: string;
  riskLevel: number;
  allocatedCash: number;
  useAi: boolean;
  status: string;
  lastSignal: string;
  lastReason: string;
  lastAiDecision?: AIDecision;
  lastPrice: number;
  trailingStopPrice?: number;
  cyclesRun: number;
  tradesExecuted: number;
  realizedPnl: number;
  lastRunAt: number;
  createdAt: number;
  lastError?: string;
  telemetryDay?: string;
  todayOpenCycles?: number;
  todayHoldCycles?: number;
  todayBuySignals?: number;
  todaySellSignals?: number;
  todaySkippedCycles?: number;
  todayErrorCycles?: number;
  todayOrdersPlaced?: number;
  lastNoTradeCategory?: string;
  lastNoTradeDetail?: string;
  lastIssueAt?: number;
  lastIssueReason?: string;
}

export interface TradeHealthCheck {
  key: string;
  label: string;
  status: 'ok' | 'warn' | 'error' | string;
  summary: string;
  detail?: string;
}

export interface BotHealthDigest {
  botId: string;
  symbol: string;
  displayName: string;
  market: MarketClass;
  status: string;
  strategyId: string;
  lastPrice: number;
  minLotCost?: number;
  allocatedCash: number;
  affordable: boolean;
  heldQty: number;
  todayOpenCycles: number;
  todayHoldCycles: number;
  todayBuySignals: number;
  todaySellSignals: number;
  todaySkippedCycles: number;
  todayErrorCycles: number;
  todayOrdersPlaced: number;
  lastSignal: string;
  lastNoTradeCategory: string;
  lastNoTradeDetail: string;
  lastIssueAt?: number;
  lastIssueReason?: string;
  lastRunAt: number;
}

export interface TradeHealthIssue {
  timestamp: number;
  timeStr: string;
  level: string;
  category: string;
  message: string;
  details?: string;
}

export interface TradeHealthReport {
  brokerId: string;
  brokerLabel: string;
  tradingDay: string;
  checkedAt: number;
  probedLive: boolean;
  verdict: 'healthy_waiting' | 'healthy_traded' | 'warning_skipped' | 'warning_idle' | 'error_blocked' | string;
  verdictBadge: string;
  headline: string;
  explanation: string;
  actionHint?: string;
  actionType?: 'wake_broker' | 'elevate' | 'unlock_risk' | 'start_autopilot' | 'optimize_budget' | 'rotate_stocks' | 'none' | string;
  marketOpen: boolean;
  marketStatusLabel: string;
  totalRunningBots: number;
  todayOpenCycles: number;
  todayHoldCycles: number;
  todayBuySignals: number;
  todaySellSignals: number;
  todaySkippedCycles: number;
  todayErrorCycles: number;
  todayOrdersPlaced: number;
  checks: TradeHealthCheck[];
  botDigests: BotHealthDigest[];
  recentIssues?: TradeHealthIssue[];
}

export interface BudgetAllocationItem {
  botId?: string;
  symbol: string;
  name: string;
  oldBudget: number;
  newBudget: number;
  minLotCost: number;
  estLots: number;
  affordable: boolean;
  note?: string;
}

export interface BudgetOptimizeResult {
  brokerId: string;
  totalEquity: number;
  deployBudget: number;
  utilizedBudget: number;
  utilizationPct: number;
  tradableCount: number;
  totalBots: number;
  summary: string;
  items: BudgetAllocationItem[];
}

export interface RotationSwapItem {
  oldBotId?: string;
  oldSymbol?: string;
  oldName?: string;
  oldWasEtf?: boolean;
  newBotId: string;
  newSymbol: string;
  newName: string;
  newSector: string;
  newPrice: number;
  newLotCost: number;
  newSignal: string;
  newReason: string;
}

export interface OpportunityRotationResult {
  brokerId: string;
  mode: 'manual' | 'auto' | string;
  scannedCount: number;
  rotatedCount: number;
  protectedHeld: number;
  swaps?: RotationSwapItem[];
  summary: string;
}

export interface RiskConfig {
  killSwitchActive: boolean;
  maxSingleOrderPct: number;
  maxSymbolExposurePct: number;
  maxDailyLossPct: number;
  maxDrawdownPct: number;
  maxPriceDeviationPct: number;
  maxOrdersPerMinute: number;
  enforceCnTPlus1: boolean;
  allowShortSelling: boolean;
  requirePaperFirst: boolean;
}

export interface AIConfig {
  enabled: boolean;
  mode: 'off' | 'advisory' | 'copilot' | 'full_ai';
  provider: string;
  model: string;
  baseUrl: string;
  directChina: boolean;
  hasApiKey: boolean;
  apiKeyMasked?: string;
  temperature: number;
  timeoutSeconds: number;
  minConfidence: number;
  systemPrompt?: string;
}

export interface AIProviderPreset {
  id: string;
  name: string;
  directChina: boolean;
  protocol: string;
  baseUrl: string;
  models: string[];
  defaultModel: string;
  note: string;
}

export interface AuditEvent {
  id: string;
  timestamp: number;
  timeStr: string;
  level: string;
  category: string;
  message: string;
  details?: string;
}

export interface UpdaterStatus {
  localVersion: string;
  localCommit?: string;
  localBuildTimestamp: number;
  localBuildTimeISO: string;
  portalUrl: string;
  pollIntervalSeconds: number;
  hasUpdate: boolean;
  reason: string;
  recommendedKey: string;
  latestManifest?: {
    app: string;
    version: string;
    buildTimestamp: number;
    buildTimeISO: string;
    commit?: string;
    portalUrl: string;
    githubUrl: string;
    driveFolderUrl?: string;
    notes: string;
    packages: Record<string, { name: string; url: string; sizeBytes: number; sha256: string }>;
  };
  lastCheckedAt?: string;
  checkError?: string;
  downloadState: string;
  downloadPhase?: string;
  downloadSource?: string;
  downloadSpeedBps?: number;
  downloadAttempt?: number;
  downloadAttemptsTotal?: number;
  downloadedBytes: number;
  totalBytes: number;
  progressPct: number;
  verifiedSha256: boolean;
  downloadError?: string;
  preservedDir: string;
  updateCacheBytes: number;
  cleanedItemsTotal: number;
  cleanedBytesTotal: number;
}

export interface BridgeFile {
  id: string;
  filename: string;
  platform: string;
  description: string;
  content: string;
}

export interface ParsedHoldingItem {
  symbol: string;
  name: string;
  quantity: number;
  avgCost: number;
  currentPrice: number;
  sourceLine?: string;
}

export interface ParseHoldingsResponse {
  ok: boolean;
  holdings: ParsedHoldingItem[];
  detectedCash?: number;
  hasCash: boolean;
  skippedLines?: string[];
  message: string;
}

export type SmartOrderKind =
  | 'PRICE_ABOVE'
  | 'PRICE_BELOW'
  | 'TRAILING_TP'
  | 'TRAILING_REBOUND'
  | 'GRID'
  | 'TWAP'
  | 'SCHEDULED';

export interface SmartOrder {
  id: string;
  name: string;
  brokerId: string;
  symbol: string;
  displayName?: string;
  market: MarketClass;
  kind: SmartOrderKind;
  side: 'BUY' | 'SELL';
  status: 'active' | 'paused' | 'completed' | 'error';
  quantity: number;
  orderAmount?: number;
  triggerPrice?: number;
  trailPct?: number;
  peakPrice?: number;
  lowerPrice?: number;
  upperPrice?: number;
  gridCount?: number;
  lastGridLevel: number;
  slices?: number;
  executedSlices?: number;
  intervalSec?: number;
  nextRunAt?: number;
  scheduleTime?: string;
  lastPrice?: number;
  triggeredCount: number;
  lastNote?: string;
  createdAt: number;
  updatedAt: number;
}

export interface MarketSessionInfo {
  market: MarketClass;
  marketLabel: string;
  isOpen: boolean;
  phase: 'OPEN' | 'PRE_MARKET' | 'LUNCH_BREAK' | 'CLOSED_AFTER_HOURS' | 'CLOSED_WEEKEND' | string;
  statusLabel: string;
  nextOpenAt?: number;
  nextOpenLabel?: string;
  secondsUntilOpen: number;
  checkedAt: number;
}

export interface TradingPlanItem {
  symbol: string;
  displayName: string;
  market: MarketClass;
  botId?: string;
  botStatus: string;
  heldQty: number;
  avgCost: number;
  currentPrice: number;
  plannedAction: 'BUY' | 'SELL' | 'HOLD_PROFIT' | 'PROTECT_CASH' | string;
  actionLabel: string;
  plannedBudget: number;
  plannedQty: number;
  maxBuyPrice?: number;
  stopLossPrice?: number;
  breakevenPrice?: number;
  takeProfitPrice?: number;
  confidence: number;
  plainReason: string;
}

export interface TradingPlanSnapshot {
  brokerId: string;
  riskProfile: 'conservative' | 'balanced' | 'aggressive' | string;
  riskProfileLabel: string;
  marketSession: MarketSessionInfo;
  autoOpenArmed: boolean;
  runningBotsCount: number;
  summary: string;
  capitalGuards: string[];
  items: TradingPlanItem[];
  generatedAt: number;
}

export interface SmartPickCandidate {
  symbol: string;
  name: string;
  sector: string;
  market: MarketClass;
  price: number;
  lotCost: number;
  changePct: number;
  score: number;
  signalHint: string;
  reason: string;
  affordable: boolean;
  held: boolean;
  isEtf?: boolean;
}

export interface SmartPickResponse {
  ok: boolean;
  brokerId: string;
  riskProfile: string;
  equity: number;
  candidates: SmartPickCandidate[];
  summary: string;
}

export interface BootstrapData {
  preferences: UserPreferences;
  watchlist: WatchlistItem[];
  account: AccountSnapshot;
  positions: Position[];
  liveSyncPortfolios?: Record<
    string,
    { account: AccountSnapshot; positions: Position[]; cached?: boolean; offlineReason?: string }
  >;
  orders: Order[];
  equityHistory: EquityPoint[];
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  bridges?: BridgeFile[];
  envScan?: LocalEnvScanResult;
  loginWatch?: LoginWatchStatus;
  privilege?: PrivilegeStatus;
  strategies: StrategyMeta[];
  marketPresets: MarketFrequencyProfile[];
  scripts: CustomScript[];
  bots: BotInstance[];
  smartOrders?: SmartOrder[];
  webhookToken?: string;
  risk: RiskConfig;
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  auditEvents: AuditEvent[];
  updater: UpdaterStatus;
  marketSession?: MarketSessionInfo;
}
