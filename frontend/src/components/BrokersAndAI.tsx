import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode, formatBrokerShortName } from '../lib/plainText';
import type {
  AIConfig,
  AIProviderPreset,
  AccountSnapshot,
  BotInstance,
  BridgeFile,
  BrokerProfile,
  CNBrokerPreset,
  LocalEnvScanResult,
  LoginWatchStatus,
  OneClickConnectResponse,
  Position,
  PrivilegeStatus,
  Quote,
  WatchlistItem,
} from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  initialBridges?: BridgeFile[];
  envScan?: LocalEnvScanResult;
  loginWatch?: LoginWatchStatus;
  privilege?: PrivilegeStatus;
  liveSyncPortfolios?: Record<string, { account: AccountSnapshot; positions: Position[] }>;
  quotes?: Quote[];
  watchlist?: WatchlistItem[];
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  uiMode?: 'beginner' | 'pro';
  onBrokersChanged: (b: BrokerProfile[]) => void;
  onAccountConnected?: (
    acct: AccountSnapshot,
    positions?: Position[],
    watchlist?: WatchlistItem[],
    autopilotBots?: BotInstance[]
  ) => void;
  onPrivilegeRequired?: (reason: string, target?: string, autoTrigger?: boolean) => void;
  onSwitchToAccount?: (brokerId: string) => Promise<void>;
  onGoHome?: () => void;
  onAIConfigChanged: (c: AIConfig) => void;
  onNotify: (msg: string) => void;
}

type PlatformKind = 'cn' | 'mt5' | 'mt4' | 'alpaca' | 'binance' | 'okx' | 'bybit';
type CNLoginStyle = 'desktop' | 'quick_live';
type CNDirectChannel = 'qmt' | 'native_win32' | 'direct_api';

interface UnifiedPlatformOption {
  key: string; // e.g. "cn:guotou", "mt5", "mt4", "alpaca", "binance", "okx", "bybit"
  kind: PlatformKind;
  cnId?: string;
  label: string;
  badge: string;
  keywords: string[];
  featured?: boolean;
}

const GLOBAL_PLATFORMS: UnifiedPlatformOption[] = [
  { key: 'mt5', kind: 'mt5', label: 'MT5 外汇 / 黄金', badge: '外汇黄金', keywords: ['mt5', 'metatrader', '外汇', '黄金', 'xau', 'fx'], featured: true },
  { key: 'mt4', kind: 'mt4', label: 'MT4 外汇 / 黄金', badge: '外汇黄金', keywords: ['mt4', 'metatrader', '外汇', '黄金', 'xau', 'fx'], featured: true },
  { key: 'alpaca', kind: 'alpaca', label: '美股 Alpaca', badge: '美股', keywords: ['美股', 'alpaca', 'us', 'nasdaq', '苹果', '英伟达'], featured: true },
  { key: 'binance', kind: 'binance', label: '币安 Binance', badge: '数字货币', keywords: ['币安', 'binance', 'btc', 'eth', '合约', '永续', '炒币', '数字货币'], featured: true },
  { key: 'okx', kind: 'okx', label: '欧易 OKX', badge: '数字货币', keywords: ['欧易', 'okx', 'okex', 'btc', '合约', '永续', '炒币', '数字货币'], featured: true },
  { key: 'bybit', kind: 'bybit', label: 'Bybit V5', badge: '数字货币', keywords: ['bybit', 'btc', 'eth', '合约', '永续', 'uta', '数字货币'], featured: true },
];

const FEATURED_CN_IDS = ['guotou', 'dongcai', 'huatai', 'citic', 'cms', 'galaxy', 'gtja'];

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['国投交易', '安翼', '安信证券', '国投安信', '安睿版'],
    featured: true,
    qmtSupported: true,
    ptradeSupported: true,
    officialDownloadUrl: 'https://www.essence.com.cn/download?type=2',
    thsNameHint: '同花顺列表选【国投证券】（老版本叫【安信证券】，同一资金账号直接登录）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信'],
    note: '支持国投证券官方 miniQMT、恒生 PTrade 桥接、同花顺免配置直连及 3 秒免客户端实盘。',
  },
];

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  cnBrokers,
  initialBridges,
  envScan,
  loginWatch,
  privilege,
  liveSyncPortfolios,
  aiConfig,
  aiProviders,
  onBrokersChanged,
  onAccountConnected,
  onPrivilegeRequired,
  onSwitchToAccount,
  onGoHome,
  onAIConfigChanged,
  onNotify,
}) => {
  const [cnCatalog, setCnCatalog] = useState<CNBrokerPreset[]>(
    cnBrokers && cnBrokers.length > 0 ? cnBrokers : FALLBACK_CN_BROKERS
  );
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedKey, setSelectedKey] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths' && b.mode !== 'paper');
    const savedBrand = ths?.meta?.brokerBrand;
    if (savedBrand && savedBrand !== 'custom_cn' && savedBrand !== 'ths_universal') {
      return `cn:${savedBrand}`;
    }
    return 'cn:guotou';
  });
  const [customCNBroker, setCustomCNBroker] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths' && b.mode !== 'paper');
    return ths?.meta?.brokerBrand === 'custom_cn' ? ths.meta?.brokerLabel || '' : '';
  });

  const [scanState, setScanState] = useState<LocalEnvScanResult | undefined>(envScan);
  const [watchState, setWatchState] = useState<LoginWatchStatus | undefined>(loginWatch);
  const [scanningEnv, setScanningEnv] = useState(false);

  const isMacOrLinux = Boolean(scanState?.os && scanState.os !== 'windows');
  const [cnLoginStyle, setCnLoginStyle] = useState<CNLoginStyle>('desktop');
  const [autoStartAutopilot, setAutoStartAutopilot] = useState<boolean>(true);

  // MT4/MT5-style simple login fields (pre-filled from saved broker profile so users never re-enter)
  const [cnAccountId, setCnAccountId] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths' && b.mode !== 'paper');
    return ths?.accountId || '';
  });
  const [quickCash, setQuickCash] = useState<string>('100000');
  const [quickHoldingsText, setQuickHoldingsText] = useState<string>('');

  const [mtAccountId, setMtAccountId] = useState<string>(() => {
    const mt = brokers.find((b) => (b.id === 'mt5' || b.id === 'mt4') && b.accountId);
    return mt?.accountId || '';
  });
  const [mtServer, setMtServer] = useState<string>('');

  const [restMode, setRestMode] = useState<'live' | 'testnet' | 'futures' | 'futures_testnet' | 'paper'>('live');
  const [restKey, setRestKey] = useState<string>('');
  const [restSecret, setRestSecret] = useState<string>('');
  const [restPassphrase, setRestPassphrase] = useState<string>('');
  const [restProxy, setRestProxy] = useState<string>('');
  const [smartSplitTip, setSmartSplitTip] = useState<string>('');
  const [publicIpInfo, setPublicIpInfo] = useState<string>('');
  const [fetchingIp, setFetchingIp] = useState<boolean>(false);

  // Advanced manual channel override (tucked inside collapsed drawer)
  const [cnChannel, setCnChannel] = useState<CNDirectChannel>('qmt');
  const [cnClientPath, setCnClientPath] = useState<string>('');
  const [cnGatewayUrl, setCnGatewayUrl] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths');
    return ths?.endpoint || 'http://127.0.0.1:18668';
  });
  const [cnGatewayToken, setCnGatewayToken] = useState<string>('');

  const [wizBusy, setWizBusy] = useState<string>('');
  const [wizResult, setWizResult] = useState<OneClickConnectResponse | null>(null);
  const [bridges, setBridges] = useState<BridgeFile[]>(initialBridges || []);
  const [switchingId, setSwitchingId] = useState<string>('');

  const [aiForm, setAiForm] = useState<AIConfig>(aiConfig);
  const [aiKeyInput, setAiKeyInput] = useState('');
  const [aiSaving, setAiSaving] = useState(false);
  const [aiTesting, setAiTesting] = useState(false);

  useEffect(() => {
    setAiForm(aiConfig);
  }, [aiConfig]);

  useEffect(() => {
    if (cnBrokers && cnBrokers.length > 0) setCnCatalog(cnBrokers);
  }, [cnBrokers]);

  useEffect(() => {
    if (initialBridges && initialBridges.length > 0) setBridges(initialBridges);
  }, [initialBridges]);

  useEffect(() => {
    if (envScan) {
      setScanState(envScan);
      if (envScan.detectedProxy && !restProxy) {
        setRestProxy(envScan.detectedProxy);
      }
      if (envScan.os && envScan.os !== 'windows') {
        setCnChannel('direct_api');
      }
    }
  }, [envScan]);

  useEffect(() => {
    if (loginWatch) setWatchState(loginWatch);
  }, [loginWatch]);

  // Unified searchable directory of ALL A-share brokers + MT5/MT4 + US + Crypto
  const allPlatforms = useMemo<UnifiedPlatformOption[]>(() => {
    const cnOpts: UnifiedPlatformOption[] = cnCatalog.map((b) => ({
      key: `cn:${b.id}`,
      kind: 'cn',
      cnId: b.id,
      label: b.shortName || b.name,
      badge: 'A股',
      keywords: [b.id, b.name, b.shortName, ...(b.aliases || []), 'a股', '证券', '券商'],
      featured: FEATURED_CN_IDS.includes(b.id),
    }));
    const thsOpt: UnifiedPlatformOption = {
      key: 'cn:auto',
      kind: 'cn',
      cnId: 'auto',
      label: '同花顺 / 自动识别',
      badge: 'A股通用',
      keywords: ['同花顺', 'ths', '自动识别', 'xiadan', 'a股', '券商'],
      featured: true,
    };
    return [...cnOpts, thsOpt, ...GLOBAL_PLATFORMS];
  }, [cnCatalog]);

  const filteredPills = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) {
      return allPlatforms.filter((p) => p.featured);
    }
    return allPlatforms
      .filter(
        (p) =>
          p.label.toLowerCase().includes(q) ||
          p.badge.toLowerCase().includes(q) ||
          p.keywords.some((k) => k.toLowerCase().includes(q))
      )
      .slice(0, 14);
  }, [allPlatforms, searchQuery]);

  const selectedOption = useMemo(() => {
    return allPlatforms.find((p) => p.key === selectedKey) || allPlatforms[0];
  }, [allPlatforms, selectedKey]);

  const activeKind: PlatformKind = selectedOption?.kind || 'cn';

  const activeCNPreset = useMemo(() => {
    if (customCNBroker.trim()) {
      const custom = customCNBroker.trim();
      return {
        id: 'custom_cn',
        name: custom,
        shortName: custom,
        aliases: [],
        qmtSupported: true,
        ptradeSupported: true,
        thsNameHint: `在免费同花顺电脑版顶部点「委托」→ 选【${custom}】登录即可`,
        qmtKeywords: [],
        tdxKeywords: [],
        note: `支持【${custom}】桌面客户端直连、同花顺直连、QMT/PTrade 及 3 秒免客户端实盘登录。`,
      } as CNBrokerPreset;
    }
    const cid = selectedOption?.cnId;
    if (!cid || cid === 'auto') {
      return cnCatalog[0];
    }
    return cnCatalog.find((c) => c.id === cid) || cnCatalog[0];
  }, [cnCatalog, selectedOption, customCNBroker]);

  const isAutoCN = selectedOption?.cnId === 'auto' && !customCNBroker.trim();

  const loggedInAccounts = useMemo(() => {
    return brokers.filter((b) => {
      if (b.id === 'paper' || Boolean(liveSyncPortfolios?.[b.id]?.account)) return true;
      if (b.mode === 'live_sync' || b.mode === 'native_win32') return true;
      if (b.mode === 'bridge') {
        return Boolean(b.connected || b.accountId || (b.meta && Object.keys(b.meta).length > 0));
      }
      if (b.mode === 'live' || b.mode === 'testnet' || b.mode === 'futures' || b.mode === 'futures_testnet') {
        return Boolean(b.connected || b.enabled || b.hasApiKey);
      }
      if (b.id === 'alpaca' && b.hasApiKey) return true;
      return false;
    });
  }, [brokers, liveSyncPortfolios]);

  const selectPlatform = (key: string) => {
    setSelectedKey(key);
    setCustomCNBroker('');
    setWizResult(null);
    setSmartSplitTip('');
    // Security & UX: clear secrets, reset mode, and hide stale non-active watch banners when switching platforms
    setRestKey('');
    setRestSecret('');
    setRestPassphrase('');
    setRestMode('live');
    if (!key.startsWith('cn:')) {
      setWatchState((prev) => (prev && !prev.active ? undefined : prev));
    }
  };

  const handleRescanLocalEnv = async () => {
    setScanningEnv(true);
    try {
      const res = await api.scanLocalTradingEnv(isAutoCN ? '' : activeCNPreset.shortName);
      if (res.scan) {
        setScanState(res.scan);
        onNotify(`扫描完成：${res.scan.summary}`);
      }
    } catch (e: unknown) {
      onNotify(`扫描提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setScanningEnv(false);
    }
  };

  const runSmartConnect = async (busyKey: string, payload: Parameters<typeof api.smartConnectBroker>[0]) => {
    setWizBusy(busyKey);
    setWizResult(null);
    try {
      const res = await api.smartConnectBroker({
        ...payload,
        autoStartAutopilot: payload.autoStartAutopilot ?? autoStartAutopilot,
      });
      setWizResult(res);
      if (res.scan) setScanState(res.scan);
      if (res.watch) setWatchState(res.watch);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.needsElevation) {
        onPrivilegeRequired?.(res.elevationReason || res.message, res.elevatedTarget, true);
      }
      if (res.connected && res.account) {
        onAccountConnected?.(res.account, res.positions, undefined, res.autopilotBots);
      }
      onNotify(res.message);
    } catch (e: unknown) {
      onNotify(`登录提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const handleQuickLiveSyncLogin = async () => {
    setWizBusy('cn_quick_live');
    setWizResult(null);
    try {
      const parsedCash = Number(quickCash);
      let cashVal =
        quickCash.trim() !== '' && Number.isFinite(parsedCash) && parsedCash >= 0 ? parsedCash : 100000;
      let parsedHoldings: { symbol: string; quantity: number; avgCost: number }[] = [];
      if (quickHoldingsText.trim()) {
        try {
          const parsed = await api.parseHoldingsText(quickHoldingsText.trim());
          const detCash = parsed.detectedCash ?? 0;
          if (parsed.hasCash && detCash > 0 && (!quickCash.trim() || quickCash === '100000')) {
            cashVal = detCash;
          }
          if (parsed.holdings && parsed.holdings.length > 0) {
            parsedHoldings = parsed.holdings.map((h) => ({
              symbol: h.symbol,
              quantity: h.quantity,
              avgCost: h.avgCost,
            }));
          }
        } catch {
          /* continue with cash only if text parse failed */
        }
      }
      const brandLabel = isAutoCN ? '国投证券（原安信证券）' : activeCNPreset.name;
      const res = await api.oneClickConnectBroker({
        brokerId: 'ths',
        brokerBrand: brandLabel,
        connectStyle: 'live_sync',
        accountId: cnAccountId.trim(),
        initialCash: cashVal,
        holdings: parsedHoldings,
        autoStartAutopilot,
      });
      setWizResult(res);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.connected && res.account) {
        onAccountConnected?.(res.account, res.positions, undefined, res.autopilotBots);
      }
      onNotify(res.message);
    } catch (e: unknown) {
      onNotify(`登录失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const handleStopLoginWatch = async () => {
    try {
      const res = await api.stopLoginWatch();
      if (res.watch) setWatchState(res.watch);
    } catch {
      setWatchState((prev) => (prev ? { ...prev, active: false, phase: 'stopped' } : prev));
    }
  };

  const handleSmartKeyPaste = (e: React.ClipboardEvent<HTMLInputElement>) => {
    const raw = e.clipboardData.getData('text');
    const lines = raw
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (lines.length >= 2) {
      e.preventDefault();
      const clean = (s: string) =>
        s.replace(/^(api\s*key|secret\s*key|api\s*secret|secret|passphrase)\s*[:=]\s*/i, '').trim();
      setRestKey(clean(lines[0]));
      setRestSecret(clean(lines[1]));
      if (lines.length >= 3 && activeKind === 'okx') {
        setRestPassphrase(clean(lines[2]));
        setSmartSplitTip('✅ 已自动拆分填好 3 段凭证，直接点立即登录！');
      } else {
        setSmartSplitTip('✅ 已自动拆分填好两行凭证，直接点立即登录！');
      }
      onNotify('已自动拆分填好登录凭证');
    }
  };

  const handleCopyPublicIP = async () => {
    setFetchingIp(true);
    try {
      const res = await api.getPublicExitIP(restProxy.trim());
      if (res.ok && res.ip) {
        setPublicIpInfo(res.ip + (res.proxyUsed ? `（代理 ${res.proxyUsed}）` : ''));
        if (res.proxyUsed && !restProxy) setRestProxy(res.proxyUsed);
        navigator.clipboard?.writeText(res.ip).catch(() => {});
        onNotify(`已复制当前上网 IP：${res.ip}`);
      } else {
        onNotify(res.error || '未能获取当前上网 IP，请先打开代理后再试');
      }
    } catch (e: unknown) {
      onNotify(`获取失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setFetchingIp(false);
    }
  };

  const copyQMTActivationMsg = () => {
    const msg = `你好，请帮我的【${activeCNPreset.shortName}】资金账号免费开通个人迅投 miniQMT 极简量化交易权限，并发给我客户端安装包，谢谢！`;
    navigator.clipboard?.writeText(msg).catch(() => {});
    onNotify(`已复制话术，发给你的${activeCNPreset.shortName}客户经理即可免费开通`);
  };

  const copyRemoteGatewayCmd = () => {
    const tok = cnGatewayToken.trim() || 'qp2026';
    const cmd = `python quantpulse_ths_qmt_bridge.py --mode auto --host 0.0.0.0 --port 18668 --token ${tok} --broker-name "${activeCNPreset.shortName}"`;
    navigator.clipboard?.writeText(cmd).catch(() => {});
    onNotify('已复制 Windows 远程网关启动命令');
  };

  const handleSaveAI = async (e: React.FormEvent) => {
    e.preventDefault();
    if (aiSaving) return;
    setAiSaving(true);
    try {
      const res = await api.saveAIConfig({ ...aiForm, apiKey: aiKeyInput || undefined });
      onAIConfigChanged(res.config);
      setAiKeyInput('');
      onNotify('AI 助手设置已保存');
    } catch (err: unknown) {
      onNotify(`保存失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setAiSaving(false);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    try {
      const res = await api.testAI('sh600519');
      if (!res.ok) {
        onNotify(`AI 测试未通过：${res.error || '请检查模型地址与 API 密钥'}`);
        return;
      }
      const conf = Number(res.decision?.confidence || 0);
      onNotify(`AI 测试成功：建议「${String(res.decision?.action || 'HOLD')}」（信心度 ${(conf * 100).toFixed(0)}%）`);
    } catch (err: unknown) {
      onNotify(`AI 测试失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setAiTesting(false);
    }
  };

  const handleSwitchAccount = async (id: string) => {
    setSwitchingId(id);
    try {
      await onSwitchToAccount?.(id);
      onGoHome?.();
    } finally {
      setSwitchingId('');
    }
  };

  const cnDisplayTitle = isAutoCN
    ? scanState?.detectedBrokerName
      ? `自动识别（${scanState.detectedBrokerName}）`
      : '本机已装券商'
    : activeCNPreset.shortName;

  const restPlatformName =
    activeKind === 'alpaca'
      ? '美股 Alpaca'
      : activeKind === 'binance'
        ? '币安 Binance'
        : activeKind === 'bybit'
          ? 'Bybit V5'
          : '欧易 OKX';

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* ───────── 1. MT4/MT5-STYLE UNIFIED BROKER LOGIN CARD ───────── */}
      <div
        className="qp-card"
        id="card-broker-login-entry"
        style={{
          borderColor: 'var(--accent-border)',
          padding: '22px 24px',
          display: 'flex',
          flexDirection: 'column',
          gap: 18,
        }}
      >
        {/* Clean Header */}
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, flexWrap: 'wrap' }}>
          <div>
            <h2 style={{ margin: 0, fontSize: 18, fontWeight: 750, letterSpacing: '-0.02em' }}>
              登录交易账户
            </h2>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 4 }}>
              像 MT4 / MT5 一样简单：搜券商 → 选方式 → 点一下立即登录实盘（覆盖 A 股 100+ 券商 QMT/PTrade、MT5/MT4、美股、币安/欧易/Bybit 现货与永续）
            </div>
          </div>
          <a
            href="https://zhifuxue.github.io/quantpulse/#accounts"
            target="_blank"
            rel="noreferrer"
            style={{ fontSize: 12.5, color: 'var(--accent)', fontWeight: 600, textDecoration: 'none', whiteSpace: 'nowrap' }}
          >
            图文教程 ↗
          </a>
        </div>

        {/* Explicit Zero-Silent Elevation Alert Banner whenever an elevated broker client is detected */}
        {scanState?.needsElevation && !privilege?.isAdmin && (
          <div
            id="banner-broker-elevation-needed"
            style={{
              padding: '12px 15px',
              borderRadius: 11,
              background: 'var(--amber-soft)',
              border: '1px solid var(--amber)',
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              gap: 12,
              flexWrap: 'wrap',
            }}
          >
            <div style={{ flex: 1, minWidth: 220, fontSize: 12.5, lineHeight: 1.6, color: 'var(--text-primary)' }}>
              <strong style={{ color: 'var(--amber)' }}>
                🛡️ 检测到管理员权限运行的券商客户端{scanState.elevatedTarget ? `【${scanState.elevatedTarget}】` : ''}
              </strong>
              <div style={{ color: 'var(--text-secondary)', marginTop: 2 }}>
                {scanState.elevationReason ||
                  'Windows 安全隔离机制要求 QuantPulse 也以管理员权限运行，才能自动读取持仓并代为下单。'}
              </div>
            </div>
            <button
              type="button"
              id="btn-broker-request-elevation"
              className="qp-btn qp-btn-primary qp-btn-sm"
              style={{ fontWeight: 700, whiteSpace: 'nowrap' }}
              onClick={() =>
                onPrivilegeRequired?.(
                  scanState.elevationReason ||
                    '检测到券商客户端以管理员身份运行，需向您申请 Windows 管理员权限以接管交易与持仓。',
                  scanState.elevatedTarget,
                  true
                )
              }
            >
              🛡️ 立即向系统申请管理员权限
            </button>
          </div>
        )}

        {/* Step 1: Unified Search + Quick Broker Pills + Full Dropdown */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
            <input
              id="input-broker-search"
              className="qp-input"
              style={{ flex: 1, minWidth: 240, height: 40, fontSize: 13.5 }}
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="🔍 搜任意券商或交易平台（如：国投、国泰海通富易、中信至信、招商智远、东财、华泰、银河海王星、MT5、币安...）"
            />
            <select
              id="select-cn-broker"
              className="qp-select"
              style={{ width: 220, height: 40, fontSize: 13 }}
              value={customCNBroker.trim() ? '__custom__' : selectedKey}
              onChange={(e) => {
                if (e.target.value !== '__custom__') {
                  selectPlatform(e.target.value);
                }
              }}
            >
              <optgroup label="🇨🇳 A 股证券公司（支持全国 100+ 券商）">
                {cnCatalog.map((b) => (
                  <option key={b.id} value={`cn:${b.id}`}>
                    {b.id === 'guotou' ? '★ 国投证券（原安信）' : b.name}
                  </option>
                ))}
                <option value="cn:auto">同花顺通用 / 自动识别本机</option>
              </optgroup>
              <optgroup label="🌍 外汇黄金 / 美股 / 数字货币">
                {GLOBAL_PLATFORMS.map((gp) => (
                  <option key={gp.key} value={gp.key}>
                    {gp.label}
                  </option>
                ))}
              </optgroup>
              {customCNBroker.trim() && <option value="__custom__">{customCNBroker.trim()}</option>}
            </select>
          </div>

          {/* Unified Quick Pills */}
          <div className="qp-broker-pills">
            {filteredPills.map((opt) => {
              const active = !customCNBroker.trim() && selectedKey === opt.key;
              return (
                <button
                  key={opt.key}
                  type="button"
                  data-platform-key={opt.key}
                  className={`qp-broker-pill ${active ? 'active' : ''}`}
                  onClick={() => selectPlatform(opt.key)}
                >
                  <span>{opt.label}</span>
                </button>
              );
            })}
            {searchQuery.trim() && filteredPills.length === 0 && (
              <button
                type="button"
                className="qp-broker-pill active"
                onClick={() => {
                  setSelectedKey('cn:auto');
                  setCustomCNBroker(searchQuery.trim());
                }}
              >
                ➕ 直接登录「{searchQuery.trim()}」
              </button>
            )}
          </div>
        </div>

        {/* Step 2: Clean MT4/MT5-Style Login Form Panel */}
        <div
          style={{
            padding: '16px 18px',
            borderRadius: 12,
            background: 'var(--bg-canvas)',
            border: '1px solid var(--border-hairline)',
            display: 'flex',
            flexDirection: 'column',
            gap: 14,
          }}
        >
          {/* ─── CASE A: CHINA A-SHARE BROKERS ─── */}
          {activeKind === 'cn' && (
            <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <span style={{ fontWeight: 700, fontSize: 15 }}>🇨🇳 {cnDisplayTitle} · 实盘登录</span>
                  {activeCNPreset.qmtSupported && <span className="qp-tag blue" style={{ fontSize: 11 }}>支持 miniQMT</span>}
                  {activeCNPreset.ptradeSupported && <span className="qp-tag green" style={{ fontSize: 11 }}>支持恒生 PTrade</span>}
                </div>
                <div className="qp-seg">
                  <button
                    type="button"
                    id="tab-cn-login-desktop"
                    className={`qp-seg-btn ${cnLoginStyle === 'desktop' ? 'active' : ''}`}
                    onClick={() => setCnLoginStyle('desktop')}
                  >
                    ⚡ 直连本机客户端（自动买卖）
                  </button>
                  <button
                    type="button"
                    id="tab-cn-login-quick"
                    className={`qp-seg-btn ${cnLoginStyle === 'quick_live' ? 'active' : ''}`}
                    onClick={() => setCnLoginStyle('quick_live')}
                  >
                    📱 3 秒免客户端实盘登录
                  </button>
                </div>
              </div>

              {cnLoginStyle === 'desktop' ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ display: 'flex', gap: 10, alignItems: 'flex-end', flexWrap: 'wrap' }}>
                    <div style={{ flex: 1, minWidth: 200 }}>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                        资金账号（选填，留空自动识别已登录窗口）
                      </label>
                      <input
                        id="input-cn-account-id"
                        className="qp-input mono"
                        style={{ height: 42 }}
                        value={cnAccountId}
                        onChange={(e) => setCnAccountId(e.target.value)}
                        placeholder={`输入您的${cnDisplayTitle}资金账号，或直接留空`}
                      />
                    </div>
                    <button
                      type="button"
                      id="btn-smart-connect-cn"
                      className="qp-btn qp-btn-primary"
                      style={{ height: 42, padding: '0 28px', fontSize: 14.5, fontWeight: 700 }}
                      disabled={wizBusy !== ''}
                      onClick={() =>
                        runSmartConnect('cn_smart', {
                          brokerId: 'ths',
                          brokerBrand: isAutoCN ? 'auto' : activeCNPreset.name,
                          accountId: cnAccountId.trim(),
                          clientPath: cnClientPath.trim(),
                          endpoint:
                            cnChannel === 'direct_api' && cnGatewayUrl.trim() !== 'http://127.0.0.1:18668'
                              ? cnGatewayUrl.trim()
                              : '',
                          apiKey: cnGatewayToken.trim(),
                        })
                      }
                    >
                      {wizBusy === 'cn_smart'
                        ? '正在搜索并登录...'
                        : watchState?.active
                          ? '🟢 正在等待客户端登录完成...'
                          : `⚡ 立即登录【${cnDisplayTitle}】`}
                    </button>
                    {watchState?.active && (
                      <button type="button" id="btn-stop-login-watch" className="qp-btn" style={{ height: 42 }} onClick={handleStopLoginWatch}>
                        停止等待
                      </button>
                    )}
                  </div>

                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                    {isMacOrLinux ? (
                      <>
                        当前为 Mac/Linux 系统（A 股券商桌面端仅提供 Windows 版）。可点右上方<strong>「📱 3 秒免客户端实盘登录」</strong>立刻管理实盘持仓，或在上方选<strong>美股 / 外汇黄金 / 币安 / 欧易</strong>免客户端直接全自动买卖。
                      </>
                    ) : (
                      <>
                        全面支持全国 22+ 主流及 100+ 券商电脑端（<strong>国投交易/安翼/安睿、国泰海通富易/锐智/通财、中信至信、招商智远、东财终端、华泰专业版、银河海王星、广发操盘手、平安智投、国信金太阳、同花顺、miniQMT、恒生 PTrade</strong>）：点登录自动识别并接管，未打开时自动唤起登录窗口！
                        {scanState?.detectedBrokerName && (
                          <span style={{ color: 'var(--emerald)', fontWeight: 650, marginLeft: 6 }}>
                            （已发现本机运行中的【{scanState.detectedBrokerName}】）
                          </span>
                        )}
                      </>
                    )}
                  </div>
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                    电脑没装券商软件、Mac 电脑或客户端界面加密时，用此入口 <strong>3 秒建立独立实盘账本</strong>（与免费模拟盘完全隔离，严格遵循 A 股 T+1 规则，实时按真实行情算盈亏）。
                  </div>
                  <div className="qp-grid-2">
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                        资金账号 / 备注名（选填）
                      </label>
                      <input
                        id="input-quick-account-id"
                        className="qp-input"
                        style={{ height: 40 }}
                        value={cnAccountId}
                        onChange={(e) => setCnAccountId(e.target.value)}
                        placeholder={`例如：${cnDisplayTitle}实盘`}
                      />
                    </div>
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                        当前可用资金（元）
                      </label>
                      <input
                        id="input-quick-cash"
                        type="number"
                        className="qp-input num"
                        style={{ height: 40 }}
                        value={quickCash}
                        onChange={(e) => setQuickCash(e.target.value)}
                        placeholder="100000"
                      />
                    </div>
                  </div>
                  <div>
                    <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                      当前持仓（选填，直接粘贴手机 App 持仓文字即可自动识别）
                    </label>
                    <textarea
                      id="input-quick-holdings"
                      className="qp-input"
                      rows={2}
                      style={{ fontSize: 12.5, resize: 'vertical' }}
                      value={quickHoldingsText}
                      onChange={(e) => setQuickHoldingsText(e.target.value)}
                      placeholder="例如：贵州茅台 100股 成本1520（可留空，后续随时在首页增减）"
                    />
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-connect-cn-livesync"
                      className="qp-btn qp-btn-primary"
                      style={{ height: 42, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
                      disabled={wizBusy !== ''}
                      onClick={handleQuickLiveSyncLogin}
                    >
                      {wizBusy === 'cn_quick_live' ? '正在登录...' : `✅ 立即登录【${cnDisplayTitle}】实盘`}
                    </button>
                  </div>
                </div>
              )}
            </>
          )}

          {/* ─── CASE B: MT5 / MT4 FOREX & GOLD ─── */}
          {(activeKind === 'mt5' || activeKind === 'mt4') && (
            <>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <span style={{ fontWeight: 700, fontSize: 15 }}>
                  🥇 {activeKind.toUpperCase()} 外汇 / 黄金实盘登录
                </span>
                <span className="qp-tag blue" style={{ fontSize: 11 }}>自动适配 FOK/IOC 成交模式</span>
                <span className="qp-tag green" style={{ fontSize: 11 }}>支持锁仓精准平仓 · 品种后缀自动识别</span>
              </div>
              <div className="qp-grid-2">
                <div>
                  <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                    交易账号（选填，留空自动对接本机已登录终端）
                  </label>
                  <input
                    className="qp-input mono"
                    style={{ height: 40 }}
                    value={mtAccountId}
                    onChange={(e) => setMtAccountId(e.target.value)}
                    placeholder="例如：51028839"
                  />
                </div>
                <div>
                  <label style={{ display: 'block', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 4 }}>
                    交易商服务器（选填）
                  </label>
                  <input
                    className="qp-input"
                    style={{ height: 40 }}
                    value={mtServer}
                    onChange={(e) => setMtServer(e.target.value)}
                    placeholder="例如：ICMarketsSC-Live"
                  />
                </div>
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                <button
                  type="button"
                  id="btn-connect-mt-native"
                  className="qp-btn qp-btn-primary"
                  style={{ height: 42, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
                  disabled={wizBusy !== ''}
                  onClick={() =>
                    runSmartConnect('mt_native', {
                      brokerId: activeKind,
                      connectStyle: 'native_mt',
                      accountId: mtAccountId.trim(),
                      brokerBrand: mtServer.trim(),
                    })
                  }
                >
                  {wizBusy === 'mt_native' ? '正在自动部署并登录...' : `⚡ 立即登录 ${activeKind.toUpperCase()} 实盘`}
                </button>
                <span style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                  自动将插件写入本机 {activeKind.toUpperCase()} 目录并直连，无需装 Python
                </span>
              </div>
            </>
          )}

          {/* ─── CASE C: US ALPACA / BINANCE / OKX / BYBIT (ZERO CLIENT) ─── */}
          {(activeKind === 'alpaca' || activeKind === 'binance' || activeKind === 'okx' || activeKind === 'bybit') && (
            <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <div style={{ fontWeight: 700, fontSize: 15 }}>
                  {activeKind === 'alpaca' ? '🇺🇸' : '₿'} {restPlatformName} · 直连登录（免装客户端 · 精度自动对齐）
                </div>
                {activeKind === 'alpaca' ? (
                  <div className="qp-seg">
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode === 'live' ? 'active' : ''}`}
                      onClick={() => setRestMode('live')}
                    >
                      真钱实盘
                    </button>
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode !== 'live' ? 'active' : ''}`}
                      onClick={() => setRestMode('paper')}
                    >
                      免费 Paper 模拟
                    </button>
                  </div>
                ) : (
                  <div className="qp-seg">
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode === 'live' ? 'active' : ''}`}
                      onClick={() => setRestMode('live')}
                    >
                      现货实盘
                    </button>
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode === 'futures' ? 'active' : ''}`}
                      onClick={() => setRestMode('futures')}
                    >
                      USDT永续实盘
                    </button>
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode === 'testnet' ? 'active' : ''}`}
                      onClick={() => setRestMode('testnet')}
                    >
                      现货测试盘
                    </button>
                    <button
                      type="button"
                      className={`qp-seg-btn ${restMode === 'futures_testnet' ? 'active' : ''}`}
                      onClick={() => setRestMode('futures_testnet')}
                    >
                      永续测试盘
                    </button>
                  </div>
                )}
              </div>

              {smartSplitTip && <div style={{ fontSize: 12.5, color: 'var(--emerald)', fontWeight: 600 }}>{smartSplitTip}</div>}

              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: activeKind === 'okx' ? '1fr 1fr 1fr' : '1fr 1fr',
                  gap: 10,
                }}
              >
                <input
                  id="input-rest-key"
                  className="qp-input mono"
                  style={{ height: 42 }}
                  value={restKey}
                  onPaste={handleSmartKeyPaste}
                  onChange={(e) => setRestKey(e.target.value)}
                  placeholder="粘贴第一把钥匙（支持多行粘贴自动拆分）"
                />
                <input
                  id="input-rest-secret"
                  type="password"
                  className="qp-input mono"
                  style={{ height: 42 }}
                  value={restSecret}
                  onChange={(e) => setRestSecret(e.target.value)}
                  placeholder="粘贴第二把安全密钥"
                />
                {activeKind === 'okx' && (
                  <input
                    id="input-rest-passphrase"
                    type="password"
                    className="qp-input"
                    style={{ height: 42 }}
                    value={restPassphrase}
                    onChange={(e) => setRestPassphrase(e.target.value)}
                    placeholder="欧易自设口令"
                  />
                )}
              </div>

              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    id="btn-connect-rest-api"
                    className="qp-btn qp-btn-primary"
                    style={{ height: 42, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
                    disabled={
                      wizBusy !== '' ||
                      !restKey.trim() ||
                      !restSecret.trim() ||
                      (activeKind === 'okx' && !restPassphrase.trim())
                    }
                    onClick={() =>
                      runSmartConnect('rest_api', {
                        brokerId: activeKind,
                        connectStyle: 'api_auto',
                        mode: activeKind === 'alpaca' && restMode !== 'live' ? 'paper' : restMode,
                        apiKey: restKey,
                        apiSecret: restSecret,
                        passphrase: restPassphrase,
                        proxyUrl: restProxy,
                      })
                    }
                  >
                    {wizBusy === 'rest_api' ? '正在验证并登录...' : `⚡ 立即登录【${restPlatformName}】`}
                  </button>
                  <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    {scanState?.detectedProxy ? `已自动识别代理 ${scanState.detectedProxy}` : '自动校偏防 -1021 · 自动对齐精度防拒单 · 支持现货/永续'}
                  </span>
                </div>
                <span style={{ fontSize: 12, color: 'var(--danger)', fontWeight: 600 }}>
                  🛡️ 仅勾选「查询 + 交易」，切勿勾选提币
                </span>
              </div>
            </>
          )}
        </div>

        {/* Default-ON Zero-Effort Full Autopilot Toggle (applies to ALL brokers & markets) */}
        <label
          htmlFor="toggle-auto-start-autopilot"
          style={{
            display: 'flex',
            alignItems: 'flex-start',
            gap: 10,
            padding: '11px 14px',
            borderRadius: 10,
            background: autoStartAutopilot ? 'var(--emerald-soft)' : 'var(--bg-canvas)',
            border: `1px solid ${autoStartAutopilot ? 'var(--emerald-border)' : 'var(--border-hairline)'}`,
            cursor: 'pointer',
            userSelect: 'none',
          }}
        >
          <input
            id="toggle-auto-start-autopilot"
            type="checkbox"
            checked={autoStartAutopilot}
            onChange={(e) => setAutoStartAutopilot(e.target.checked)}
            style={{ marginTop: 3, width: 16, height: 16, accentColor: 'var(--emerald)', cursor: 'pointer' }}
          />
          <div style={{ flex: 1, minWidth: 0 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span style={{ fontWeight: 700, fontSize: 13.5, color: 'var(--text-primary)' }}>
                🤖 接通后自动开启全权托管（全程自动买卖，零操心）
              </span>
              <span className={`qp-tag ${autoStartAutopilot ? 'green' : ''}`} style={{ fontSize: 11 }}>
                {autoStartAutopilot ? '已开启 · 推荐' : '已关闭'}
              </span>
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 3, lineHeight: 1.55 }}>
              实盘一接通，立刻自动接管您已有持仓并按实际资金在全市场跨板块动态智能选股（不局限于单一行业或固定名单），休市静默待机、开盘自动买卖与移动止盈止损（随时可在首页调节风格、一键暂停或单独平仓）。
            </div>
          </div>
        </label>

        {/* Live Watcher / Connection Result + Elevation Action + Autopilot Summary + 1-Click Zero-Client Fallback */}
        {((activeKind === 'cn' && watchState && watchState.phase !== 'idle') || wizResult) && (() => {
          const isConnected = Boolean(wizResult?.connected || watchState?.phase === 'connected');
          const needsElev = Boolean(!isConnected && (wizResult?.needsElevation || watchState?.needsElevation));
          const elevReason = wizResult?.elevationReason || watchState?.elevationReason || wizResult?.message || watchState?.message || '';
          const elevTarget = wizResult?.elevatedTarget || watchState?.elevatedTarget || watchState?.brokerLabel;
          const startedBots = wizResult?.autopilotBots || watchState?.autopilotBots || [];
          const autopilotOn = Boolean(isConnected && (wizResult?.autopilotStarted || watchState?.autopilotStarted || startedBots.length > 0));
          return (
            <div
              id="login-watch-status"
              style={{
                padding: '13px 16px',
                borderRadius: 11,
                fontSize: 13,
                lineHeight: 1.6,
                background: isConnected
                  ? 'var(--emerald-soft)'
                  : needsElev
                    ? 'var(--amber-soft)'
                    : 'var(--accent-soft)',
                border: `1px solid ${
                  isConnected
                    ? 'var(--emerald-border)'
                    : needsElev
                      ? 'var(--amber)'
                      : 'var(--accent-border)'
                }`,
                color: 'var(--text-primary)',
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <span
                  style={{
                    fontWeight: 650,
                    color: isConnected ? 'var(--emerald)' : needsElev ? 'var(--amber)' : 'var(--text-primary)',
                  }}
                >
                  {wizResult?.message || watchState?.message}
                </span>
                {isConnected && onGoHome && (
                  <button type="button" id="btn-goto-home-after-connect" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                    {autopilotOn ? '去首页看全自动托管 →' : '回首页看实盘持仓 →'}
                  </button>
                )}
              </div>

              {autopilotOn && startedBots.length > 0 && (
                <div
                  id="autopilot-started-summary"
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    flexWrap: 'wrap',
                    paddingTop: 6,
                    borderTop: '1px solid var(--emerald-border)',
                    fontSize: 12.5,
                  }}
                >
                  <span style={{ fontWeight: 700, color: 'var(--emerald)' }}>🤖 正在全自动运行的托管标的：</span>
                  {startedBots.map((b) => (
                    <span key={b.id} className="qp-tag green" style={{ fontSize: 11.5 }}>
                      {b.displayName || b.symbol}
                    </span>
                  ))}
                </div>
              )}

              {needsElev && (
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    id="btn-watch-request-elevation"
                    className="qp-btn qp-btn-sm qp-btn-primary"
                    style={{ fontWeight: 700 }}
                    onClick={() => onPrivilegeRequired?.(elevReason, elevTarget, true)}
                  >
                    🛡️ 立即向系统申请管理员权限并自动接管
                  </button>
                </div>
              )}

              {activeKind === 'cn' && !isConnected && (
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  {cnLoginStyle === 'desktop' && (
                    <button
                      type="button"
                      id="btn-switch-quick-fallback"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      onClick={() => setCnLoginStyle('quick_live')}
                    >
                      👉 3 秒免客户端先登录【{cnDisplayTitle}】实盘
                    </button>
                  )}
                  <a
                    href="https://download.10jqka.com.cn/ths/windows/"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                  >
                    📥 下载免费同花顺电脑版（支持 100+ 券商）↗
                  </a>
                  {activeCNPreset.officialDownloadUrl && (
                    <a
                      href={activeCNPreset.officialDownloadUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="qp-btn qp-btn-sm"
                    >
                      📥 {activeCNPreset.shortName}官网电脑端 ↗
                    </a>
                  )}
                </div>
              )}
            </div>
          );
        })()}
      </div>

      {/* ───────── 2. MT4/MT5-STYLE "我的已登录账户" SWITCHER CARD ───────── */}
      <div className="qp-card" id="card-my-accounts" style={{ padding: '18px 22px' }}>
        <div className="qp-card-header" style={{ marginBottom: 12 }}>
          <div>
            <h3 className="qp-card-title">我的已登录账户 ({loggedInAccounts.length})</h3>
            <span className="qp-card-sub">像 MT4 / MT5 一样一键切换任意已登录的模拟盘或实盘账户</span>
          </div>
          <button type="button" id="btn-rescan-env" className="qp-btn qp-btn-sm" disabled={scanningEnv} onClick={handleRescanLocalEnv}>
            {scanningEnv ? '扫描中...' : '🔄 重新扫描本机'}
          </button>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(260px, 1fr))', gap: 10 }}>
          {loggedInAccounts.map((acc) => {
            const isPaper = acc.id === 'paper';
            const isLiveOnline = isPaper || acc.mode === 'live_sync' || acc.connected;
            const title = acc.meta?.brokerLabel
              ? `${acc.meta.brokerLabel}实盘`
              : formatBrokerShortName(acc.id, brokers);
            return (
              <div
                key={acc.id}
                style={{
                  padding: '12px 14px',
                  borderRadius: 10,
                  border: '1px solid var(--border-hairline)',
                  background: 'var(--bg-canvas)',
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  gap: 10,
                }}
              >
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 700, fontSize: 13.5 }}>
                    <span className={`qp-dot ${isLiveOnline ? 'ok' : 'warn'}`} />
                    <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{title}</span>
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)', marginTop: 3 }}>
                    {isPaper
                      ? '免费百万练手账户'
                      : `${formatBrokerMode(acc.mode)} · ${isLiveOnline ? '实时在线' : '离线快照 · 待登录客户端'}`}
                    {acc.accountId ? ` · 账号 ${acc.accountId}` : ''}
                  </div>
                </div>
                <button
                  type="button"
                  className="qp-btn qp-btn-sm qp-btn-primary"
                  disabled={switchingId === acc.id}
                  onClick={() => handleSwitchAccount(acc.id)}
                >
                  {switchingId === acc.id ? '切换中...' : '查看持仓 →'}
                </button>
              </div>
            );
          })}
        </div>
      </div>

      {/* ───────── 3. CLEAN COLLAPSED DRAWERS (DOWNLOADS & ADVANCED) ───────── */}
      {activeKind === 'cn' && (
        <details className="qp-drawer" id="drawer-cn-downloads">
          <summary>
            <span>📥 还没装电脑交易端？正版客户端下载 &amp; 免费开通官方 QMT / 恒生 PTrade</span>
            <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
          </summary>
          <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.65 }}>
              <strong>最省事方案</strong>：装一个免费「同花顺电脑版」，顶部点「委托」→ 选【{activeCNPreset.shortName}】登录，1 个软件支持全国 100+ 券商！
              <br />
              <strong>最稳方案（机构级）</strong>：联系客户经理免费开通【{activeCNPreset.shortName}】<strong>miniQMT 极简版</strong>或<strong>恒生 PTrade</strong>，支持锁屏 24 小时稳定自动下单。
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <a
                href="https://download.10jqka.com.cn/ths/windows/"
                target="_blank"
                rel="noreferrer"
                className="qp-btn qp-btn-sm qp-btn-primary"
                style={{ textDecoration: 'none' }}
              >
                📥 下载免费同花顺电脑版 ↗
              </a>
              {activeCNPreset.officialDownloadUrl && (
                <a
                  href={activeCNPreset.officialDownloadUrl}
                  target="_blank"
                  rel="noreferrer"
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  📥 {activeCNPreset.shortName}官网电脑端 ↗
                </a>
              )}
              <a
                href="/api/bridges?id=ptrade_bridge&download=1"
                className="qp-btn qp-btn-sm"
                style={{ textDecoration: 'none' }}
              >
                📥 下载恒生 PTrade 桥接脚本
              </a>
              <button type="button" id="btn-copy-qmt-script" className="qp-btn qp-btn-sm" onClick={copyQMTActivationMsg}>
                📋 复制免费开 QMT 话术
              </button>
            </div>
          </div>
        </details>
      )}

      <details className="qp-drawer" id="drawer-cn-advanced">
        <summary>
          <span>⚙️ 更多设置：手动指定通道 / 远程 Mac 网关 / AI 看盘助手 / 全部通道状态</span>
          <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
        </summary>
        <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
          {/* A-share manual override */}
          {activeKind === 'cn' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <div className="qp-seg">
                  <button type="button" id="tab-cn-qmt" className={`qp-seg-btn ${cnChannel === 'qmt' ? 'active' : ''}`} onClick={() => setCnChannel('qmt')}>
                    官方 QMT
                  </button>
                  <button type="button" id="tab-cn-win32" className={`qp-seg-btn ${cnChannel === 'native_win32' ? 'active' : ''}`} onClick={() => setCnChannel('native_win32')}>
                    桌面端直连
                  </button>
                  <button type="button" id="tab-cn-gateway" className={`qp-seg-btn ${cnChannel === 'direct_api' ? 'active' : ''}`} onClick={() => setCnChannel('direct_api')}>
                    远程网关 (Win &amp; Mac)
                  </button>
                </div>
                <input
                  className="qp-input"
                  style={{ width: 180, height: 32, fontSize: 12 }}
                  value={customCNBroker}
                  onChange={(e) => setCustomCNBroker(e.target.value)}
                  placeholder="手输其它券商名称"
                />
              </div>

              {cnChannel === 'qmt' && (
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'flex-end' }}>
                  <div style={{ flex: 1, minWidth: 180 }}>
                    <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>miniQMT 目录（选填）</label>
                    <input className="qp-input mono" value={cnClientPath} onChange={(e) => setCnClientPath(e.target.value)} placeholder={scanState?.qmtDirs?.[0] || '留空自动定位 userdata_mini'} />
                  </div>
                  <button
                    type="button"
                    id="btn-connect-cn-qmt"
                    className="qp-btn qp-btn-primary qp-btn-sm"
                    style={{ height: 34 }}
                    disabled={wizBusy !== ''}
                    onClick={() =>
                      runSmartConnect('cn_qmt', {
                        brokerId: 'ths',
                        brokerBrand: activeCNPreset.name,
                        connectStyle: 'qmt',
                        accountId: cnAccountId.trim(),
                        clientPath: cnClientPath.trim(),
                      })
                    }
                  >
                    指定 QMT 连接
                  </button>
                </div>
              )}

              {cnChannel === 'native_win32' && (
                <div>
                  <button
                    type="button"
                    id="btn-connect-cn-native"
                    className="qp-btn qp-btn-primary qp-btn-sm"
                    disabled={wizBusy !== ''}
                    onClick={() =>
                      runSmartConnect('cn_win32', {
                        brokerId: 'ths',
                        brokerBrand: activeCNPreset.name,
                        connectStyle: 'native_win32',
                        accountId: cnAccountId.trim(),
                      })
                    }
                  >
                    指定桌面客户端免 Python 原生直连
                  </button>
                </div>
              )}

              {cnChannel === 'direct_api' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <div style={{ display: 'grid', gridTemplateColumns: '1.35fr 1fr 0.85fr', gap: 10 }}>
                    <input id="input-direct-gateway-url" className="qp-input mono" value={cnGatewayUrl} onChange={(e) => setCnGatewayUrl(e.target.value)} placeholder="http://127.0.0.1:18668" />
                    <input id="input-direct-gateway-token" type="password" className="qp-input mono" value={cnGatewayToken} onChange={(e) => setCnGatewayToken(e.target.value)} placeholder="安全口令（选填）" />
                    <input className="qp-input mono" value={cnAccountId} onChange={(e) => setCnAccountId(e.target.value)} placeholder="资金账号（选填）" />
                  </div>
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-connect-cn-gateway"
                      className="qp-btn qp-btn-primary qp-btn-sm"
                      disabled={wizBusy !== ''}
                      onClick={() =>
                        runSmartConnect('cn_gateway', {
                          brokerId: 'ths',
                          brokerBrand: activeCNPreset.name,
                          connectStyle: 'direct_api',
                          endpoint: cnGatewayUrl.trim(),
                          apiKey: cnGatewayToken.trim(),
                          accountId: cnAccountId.trim(),
                        })
                      }
                    >
                      直连该网关
                    </button>
                    <button type="button" className="qp-btn qp-btn-sm" onClick={copyRemoteGatewayCmd}>
                      📋 复制启动命令
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Crypto / US optional proxy & IP helper */}
          {(activeKind === 'alpaca' || activeKind === 'binance' || activeKind === 'okx' || activeKind === 'bybit') && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                <a
                  href={
                    activeKind === 'alpaca'
                      ? 'https://app.alpaca.markets/signup'
                      : activeKind === 'binance'
                        ? 'https://www.binance.com/zh-CN/my/settings/api-management'
                        : activeKind === 'bybit'
                          ? 'https://www.bybit.com/app/user/api-management'
                          : 'https://www.okx.com/cn/account/my-api'
                  }
                  target="_blank"
                  rel="noreferrer"
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  去官网创建登录密钥 ↗
                </a>
                {activeKind !== 'alpaca' && (
                  <button type="button" className="qp-btn qp-btn-sm" disabled={fetchingIp} onClick={handleCopyPublicIP}>
                    {fetchingIp ? '获取中...' : '📋 复制本机上网 IP'}
                  </button>
                )}
                {publicIpInfo && <span className="mono" style={{ fontSize: 12, color: 'var(--emerald)' }}>{publicIpInfo}</span>}
              </div>
              <input className="qp-input mono" value={restProxy} onChange={(e) => setRestProxy(e.target.value)} placeholder={scanState?.detectedProxy || '上网代理地址（留空自动探测）'} />
            </div>
          )}

          {/* MT manual EA download */}
          {(activeKind === 'mt5' || activeKind === 'mt4') && (
            <div>
              <a
                href={`/api/bridges?id=${activeKind === 'mt5' ? 'mt5_ea' : 'mt4_ea'}&download=1`}
                className="qp-btn qp-btn-sm"
                style={{ textDecoration: 'none' }}
              >
                手动下载 {activeKind.toUpperCase()} 插件文件
              </a>
            </div>
          )}

          {/* Optional AI Brain */}
          <div style={{ paddingTop: 12, borderTop: '1px solid var(--border-hairline)' }}>
            <div style={{ fontWeight: 650, fontSize: 13, marginBottom: 10 }}>
              🤖 可选：AI 看盘助手（支持 DeepSeek / 通义千问 / OpenAI 等 12 家模型，默认关闭）
            </div>
            <form onSubmit={handleSaveAI} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div className="qp-grid-3">
                <select
                  className="qp-select"
                  value={aiForm.mode}
                  onChange={(e) => {
                    const m = e.target.value as AIConfig['mode'];
                    setAiForm({ ...aiForm, mode: m, enabled: m !== 'off' });
                  }}
                >
                  <option value="off">关闭（纯量化最快免费）</option>
                  <option value="advisory">仅提建议</option>
                  <option value="copilot">策略与 AI 双确认</option>
                  <option value="full_ai">AI 主导买卖</option>
                </select>
                <select
                  className="qp-select"
                  value={aiForm.provider}
                  onChange={(e) => {
                    const p = aiProviders.find((x) => x.id === e.target.value);
                    setAiForm({
                      ...aiForm,
                      provider: e.target.value,
                      model: p?.defaultModel || aiForm.model,
                      baseUrl: p?.baseUrl || aiForm.baseUrl,
                    });
                  }}
                >
                  {aiProviders.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name} {p.directChina ? '(免翻墙)' : ''}
                    </option>
                  ))}
                </select>
                <input className="qp-input" value={aiForm.model} onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })} placeholder="模型名称" />
              </div>
              <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                <input
                  type="password"
                  className="qp-input mono"
                  style={{ flex: 1, minWidth: 220 }}
                  value={aiKeyInput}
                  onChange={(e) => setAiKeyInput(e.target.value)}
                  placeholder={aiForm.hasApiKey ? '已安全保存密钥（留空不改）' : '粘贴 AI 模型密钥（如 sk-...）'}
                />
                <button type="submit" className="qp-btn qp-btn-primary qp-btn-sm" disabled={aiSaving}>
                  {aiSaving ? '保存中...' : '保存 AI'}
                </button>
                <button type="button" className="qp-btn qp-btn-sm" disabled={aiTesting} onClick={handleTestAI}>
                  {aiTesting ? '测试中...' : '测试'}
                </button>
              </div>
            </form>
          </div>

          {/* Compact Broker Status Table */}
          <div style={{ paddingTop: 12, borderTop: '1px solid var(--border-hairline)' }}>
            <div style={{ fontWeight: 650, fontSize: 13, marginBottom: 8 }}>
              全部通道状态（内置 {bridges.length} 个离线桥接文件）
            </div>
            <div className="qp-table-wrap">
              <table className="qp-table">
                <thead>
                  <tr>
                    <th>通道</th>
                    <th>状态</th>
                    <th>模式</th>
                    <th>说明</th>
                  </tr>
                </thead>
                <tbody>
                  {brokers.map((b) => (
                    <tr key={b.id}>
                      <td><strong>{formatBrokerShortName(b.id, brokers)}</strong></td>
                      <td><span className={`qp-tag ${b.connected ? 'green' : ''}`}>{b.connected ? '已接通' : '未连接'}</span></td>
                      <td>{formatBrokerMode(b.mode)}</td>
                      <td style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{b.statusMessage || '--'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </details>
    </div>
  );
};
