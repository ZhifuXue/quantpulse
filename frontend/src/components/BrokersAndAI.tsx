import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode, formatBrokerShortName } from '../lib/plainText';
import type {
  AIConfig,
  AIProviderPreset,
  AccountSnapshot,
  BridgeFile,
  BrokerProfile,
  CNBrokerPreset,
  LocalEnvScanResult,
  LoginWatchStatus,
  OneClickConnectResponse,
  Position,
  Quote,
  WatchlistItem,
} from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  initialBridges?: BridgeFile[];
  envScan?: LocalEnvScanResult;
  loginWatch?: LoginWatchStatus;
  liveSyncPortfolios?: Record<string, { account: AccountSnapshot; positions: Position[] }>;
  quotes?: Quote[];
  watchlist?: WatchlistItem[];
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  uiMode?: 'beginner' | 'pro';
  onBrokersChanged: (b: BrokerProfile[]) => void;
  onAccountConnected?: (acct: AccountSnapshot, positions?: Position[], watchlist?: WatchlistItem[]) => void;
  onSwitchToAccount?: (brokerId: string) => Promise<void>;
  onGoHome?: () => void;
  onAIConfigChanged: (c: AIConfig) => void;
  onNotify: (msg: string) => void;
}

type WizardMarket = 'cn' | 'mt' | 'crypto' | 'us';
type CNDirectChannel = 'qmt' | 'native_win32' | 'direct_api';

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['安信证券', '国投安信'],
    featured: true,
    qmtSupported: true,
    officialDownloadUrl: 'https://www.essence.com.cn/download?type=1',
    thsNameHint: '同花顺列表选【国投证券】（老版本叫【安信证券】，同一个资金账号直接登录）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信'],
    note: '支持国投证券官方 miniQMT 毫秒直连、免费同花顺电脑版免 Python 原生直连及远程券商网关直连。',
  },
];

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  cnBrokers,
  initialBridges,
  envScan,
  loginWatch,
  aiConfig,
  aiProviders,
  uiMode = 'beginner',
  onBrokersChanged,
  onAccountConnected,
  onSwitchToAccount,
  onGoHome,
  onAIConfigChanged,
  onNotify,
}) => {
  const [wizMarket, setWizMarket] = useState<WizardMarket>('cn');
  const [cnCatalog, setCnCatalog] = useState<CNBrokerPreset[]>(
    cnBrokers && cnBrokers.length > 0 ? cnBrokers : FALLBACK_CN_BROKERS
  );
  const [selectedCNBrand, setSelectedCNBrand] = useState<string>('guotou');
  const [customCNBroker, setCustomCNBroker] = useState<string>('');
  const [scanState, setScanState] = useState<LocalEnvScanResult | undefined>(envScan);
  const [watchState, setWatchState] = useState<LoginWatchStatus | undefined>(loginWatch);
  const [launchingLogin, setLaunchingLogin] = useState(false);
  const [scanningEnv, setScanningEnv] = useState(false);

  // Pick optimal A-share direct broker channel automatically based on detected host environment
  const [cnChannel, setCnChannel] = useState<CNDirectChannel>(() => {
    if (envScan?.os && envScan.os !== 'windows') return 'direct_api';
    if (envScan?.nativeWin32Window && (!envScan.qmtDirs || envScan.qmtDirs.length === 0)) return 'native_win32';
    return 'qmt';
  });

  // A-share direct broker interface fields (100% unattended auto-trading!)
  const [cnAccountId, setCnAccountId] = useState<string>('');
  const [cnClientPath, setCnClientPath] = useState<string>('');
  const [cnGatewayUrl, setCnGatewayUrl] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths');
    return ths?.endpoint || 'http://127.0.0.1:18668';
  });
  const [cnGatewayToken, setCnGatewayToken] = useState<string>('');

  // MT5 / MT4 pure native zero-Python direct EA state
  const [mtPlatform, setMtPlatform] = useState<'mt5' | 'mt4'>('mt5');

  // Crypto (Binance / OKX) & US Stocks (Alpaca) pure direct REST API state
  const [cryptoExchange, setCryptoExchange] = useState<'binance' | 'okx'>('binance');
  const [restMode, setRestMode] = useState<'live' | 'testnet' | 'paper'>('live');
  const [restKey, setRestKey] = useState<string>('');
  const [restSecret, setRestSecret] = useState<string>('');
  const [restPassphrase, setRestPassphrase] = useState<string>('');
  const [restProxy, setRestProxy] = useState<string>('');
  const [smartSplitTip, setSmartSplitTip] = useState<string>('');
  const [publicIpInfo, setPublicIpInfo] = useState<string>('');
  const [fetchingIp, setFetchingIp] = useState<boolean>(false);

  const [wizBusy, setWizBusy] = useState<string>('');
  const [wizResult, setWizResult] = useState<OneClickConnectResponse | null>(null);
  const [bridges, setBridges] = useState<BridgeFile[]>(initialBridges || []);

  // Optional AI Brain state
  const [aiForm, setAiForm] = useState<AIConfig>(aiConfig);
  const [aiKeyInput, setAiKeyInput] = useState('');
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
    }
  }, [envScan]);

  useEffect(() => {
    if (loginWatch) {
      setWatchState(loginWatch);
    }
  }, [loginWatch]);

  const activeCNPreset = useMemo(() => {
    if (customCNBroker.trim()) {
      return {
        id: 'custom_cn',
        name: customCNBroker.trim(),
        shortName: customCNBroker.trim(),
        aliases: [],
        qmtSupported: true,
        thsNameHint: `在免费同花顺电脑版顶部点「委托」→ 选【${customCNBroker.trim()}】登录即可`,
        qmtKeywords: [],
        tdxKeywords: [],
        note: `支持【${customCNBroker.trim()}】官方 miniQMT、免费同花顺免 Python 原生直连及远程券商网关直连。`,
      } as CNBrokerPreset;
    }
    return cnCatalog.find((c) => c.id === selectedCNBrand) || cnCatalog[0];
  }, [cnCatalog, selectedCNBrand, customCNBroker]);

  const featuredCN = useMemo(() => cnCatalog.filter((c) => c.featured).slice(0, 12), [cnCatalog]);

  const connectedRealBrokers = useMemo(
    () =>
      brokers.filter(
        (b) =>
          b.id !== 'paper' &&
          b.connected &&
          (b.mode === 'bridge' || b.mode === 'native_win32' || b.mode === 'live' || b.mode === 'testnet')
      ),
    [brokers]
  );

  const hasQMT = (scanState?.qmtDirs?.length || 0) > 0;
  const hasWin32 = Boolean(scanState?.nativeWin32Window) || (scanState?.xiadanPaths?.length || 0) > 0 || (scanState?.tdxPaths?.length || 0) > 0;
  const hasLocalMT =
    Boolean(scanState?.mt5StateReady || scanState?.mt4StateReady) ||
    (scanState?.mt5ExpertsDirs?.length || 0) > 0 ||
    (scanState?.mt4ExpertsDirs?.length || 0) > 0;

  const handleRescanLocalEnv = async () => {
    setScanningEnv(true);
    try {
      const res = await api.scanLocalTradingEnv(activeCNPreset.shortName);
      if (res.scan) {
        setScanState(res.scan);
        onNotify(`本机雷达扫描完成：${res.scan.summary}`);
      }
    } catch (e: unknown) {
      onNotify(`扫描提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setScanningEnv(false);
    }
  };

  const handleLaunchBrokerLogin = async () => {
    setLaunchingLogin(true);
    try {
      const res = await api.launchBrokerLogin({
        brokerId: 'ths',
        brokerBrand: activeCNPreset.name,
        accountId: cnAccountId.trim(),
        endpoint: cnChannel === 'direct_api' ? cnGatewayUrl.trim() : '',
      });
      if (res.watch) setWatchState(res.watch);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.watch?.phase === 'connected' && res.watch.account) {
        onAccountConnected?.(res.watch.account, res.watch.positions);
      }
      if (res.watch?.message) onNotify(res.watch.message);
    } catch (e: unknown) {
      onNotify(`登录入口提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setLaunchingLogin(false);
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
      if (lines.length >= 3 && wizMarket === 'crypto' && cryptoExchange === 'okx') {
        setRestPassphrase(clean(lines[2]));
        setSmartSplitTip('✅ 已自动把你粘贴的多行内容拆成 3 段填入（第一把密钥 + 第二把密钥 + 口令）！');
      } else {
        setSmartSplitTip('✅ 已自动把你粘贴的两行密钥拆分填好，直接点下方蓝色按钮即可直连！');
      }
      onNotify('已自动识别并拆分好两串交易密钥，直接点下方蓝色按钮连接即可！');
    }
  };

  const handleCopyPublicIP = async () => {
    setFetchingIp(true);
    try {
      const res = await api.getPublicExitIP(restProxy.trim());
      if (res.ok && res.ip) {
        setPublicIpInfo(res.ip + (res.proxyUsed ? `（已自动走本机代理 ${res.proxyUsed}）` : ''));
        if (res.proxyUsed && !restProxy) setRestProxy(res.proxyUsed);
        navigator.clipboard?.writeText(res.ip).catch(() => {});
        onNotify(`已复制你当前上网 IP：${res.ip}，去币安粘贴进允许列表即可！`);
      } else {
        onNotify(res.error || '未能获取当前上网 IP，请先打开上网代理后再试');
      }
    } catch (e: unknown) {
      onNotify(`获取失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setFetchingIp(false);
    }
  };

  const runDirectConnect = async (busyKey: string, payload: Parameters<typeof api.oneClickConnectBroker>[0]) => {
    setWizBusy(busyKey);
    setWizResult(null);
    try {
      const res = await api.oneClickConnectBroker(payload);
      setWizResult(res);
      if (res.scan) setScanState(res.scan);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.connected && res.account) {
        onAccountConnected?.(res.account, res.positions);
      }
      onNotify(res.message);
    } catch (e: unknown) {
      onNotify(`连接失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const copyQMTActivationMsg = () => {
    const msg = `你好，请帮我的【${activeCNPreset.shortName}】资金账号免费开通个人迅投 miniQMT 极简量化交易权限，并发给我客户端安装包，谢谢！`;
    navigator.clipboard?.writeText(msg).catch(() => {});
    onNotify(`已复制开通话术，直接发给你的${activeCNPreset.shortName}客户经理即可免费开通官方接口！`);
  };

  const copyRemoteGatewayCmd = () => {
    const tok = cnGatewayToken.trim() || 'qp2026';
    const cmd = `python quantpulse_ths_qmt_bridge.py --mode auto --host 0.0.0.0 --port 18668 --token ${tok} --broker-name "${activeCNPreset.shortName}"`;
    navigator.clipboard?.writeText(cmd).catch(() => {});
    onNotify('已复制 Windows 远程网关启动命令！在装有 QMT/同花顺的电脑上运行后，填地址即可远程全自动交易。');
  };

  const handleSaveAI = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.saveAIConfig({ ...aiForm, apiKey: aiKeyInput || undefined });
      onAIConfigChanged(res.config);
      setAiKeyInput('');
      onNotify('AI 交易助手设置已安全保存');
    } catch (err: unknown) {
      onNotify(`保存失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    try {
      const res = await api.testAI('sh600519');
      const conf = Number(res.decision.confidence || 0);
      onNotify(`AI 测试成功：建议「${String(res.decision.action || '')}」（信心度 ${(conf * 100).toFixed(0)}%）`);
    } catch (err: unknown) {
      onNotify(`AI 测试失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setAiTesting(false);
    }
  };

  const marketTabs: { id: WizardMarket; icon: string; title: string; sub: string }[] = [
    { id: 'cn', icon: '🇨🇳', title: 'A 股券商直连', sub: '国投证券等全国 100+ 券商 · 全自动下单' },
    { id: 'mt', icon: '🥇', title: '黄金 / 外汇 (MT5/MT4)', sub: '原生免 Python 直连 · 全自动多空' },
    { id: 'crypto', icon: '₿', title: '炒币 (币安 / 欧易)', sub: '官方接口直连 · 自动找本地代理' },
    { id: 'us', icon: '🇺🇸', title: '美股直连 (Alpaca)', sub: '官方接口直连 · 零佣金 T+0 全自动' },
  ];

  const isMacOrLinux = scanState?.os && scanState.os !== 'windows';

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Connected Direct Real-Brokers Status Strip */}
      {connectedRealBrokers.length > 0 && (
        <div
          id="connected-real-accounts-strip"
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
            flexWrap: 'wrap',
            padding: '11px 16px',
            borderRadius: 12,
            background: 'var(--positive-soft)',
            border: '1px solid #a7f3d0',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 13, fontWeight: 700, color: '#065f46' }}>✅ 已直连的实盘券商接口（全自动托管就绪）：</span>
            {connectedRealBrokers.map((rb) => (
              <button
                key={rb.id}
                type="button"
                className="qp-btn qp-btn-sm"
                style={{
                  background: '#ffffff',
                  borderColor: '#6ee7b7',
                  color: '#065f46',
                  fontWeight: 650,
                  height: 28,
                }}
                onClick={() => onSwitchToAccount?.(rb.id)}
              >
                <span className="qp-dot green" />
                {formatBrokerShortName(rb.id, brokers)} · 看实盘持仓 →
              </button>
            ))}
          </div>
          <span style={{ fontSize: 12, color: '#047857' }}>策略将直接通过券商接口自动买卖，无需人工点击</span>
        </div>
      )}

      {/* MAIN DIRECT BROKER INTERFACE CARD */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '20px 22px' }}>
        <div className="qp-card-header" style={{ marginBottom: 14 }}>
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 18 }}>
              ⚡ 直连券商实盘接口（全自动托管 · 无需人工干预）
            </h2>
            <div className="qp-card-sub" style={{ marginTop: 4 }}>
              软件直接对接你的券商/交易所官方接口：自动读取真实余额与持仓、自动买进卖出并触发止损保护，全程不用触达到人。
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <button
              type="button"
              id="btn-rescan-env"
              className="qp-btn qp-btn-sm"
              disabled={scanningEnv}
              onClick={handleRescanLocalEnv}
            >
              {scanningEnv ? '扫描中...' : '🔄 重新扫描本机券商'}
            </button>
            <a
              href="https://zhifuxue.github.io/quantpulse/#accounts"
              target="_blank"
              rel="noreferrer"
              className="qp-btn qp-btn-sm"
              style={{ textDecoration: 'none' }}
            >
              看直连图文教程 ↗
            </a>
          </div>
        </div>

        {/* 4 Market Selector Cards */}
        <div className="qp-grid-4" style={{ marginBottom: 14 }}>
          {marketTabs.map((m) => {
            const active = wizMarket === m.id;
            return (
              <button
                key={m.id}
                type="button"
                id={`tab-market-${m.id}`}
                onClick={() => {
                  setWizMarket(m.id);
                  setWizResult(null);
                  setSmartSplitTip('');
                }}
                style={{
                  textAlign: 'left',
                  padding: '12px 14px',
                  borderRadius: 12,
                  cursor: 'pointer',
                  border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border-hairline)'}`,
                  background: active ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                  color: 'var(--text-primary)',
                }}
              >
                <div style={{ fontWeight: 750, fontSize: 14, marginBottom: 3 }}>
                  {m.icon} {m.title}
                </div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{m.sub}</div>
              </button>
            );
          })}
        </div>

        {/* Automatic Live Local Broker Process Radar Strip */}
        {scanState && (
          <div
            id="env-radar-banner"
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              flexWrap: 'wrap',
              padding: '9px 13px',
              borderRadius: 10,
              marginBottom: 14,
              background: hasQMT || hasWin32 || hasLocalMT || scanState.detectedProxy ? '#ecfdf5' : 'var(--bg-canvas)',
              border: `1px solid ${hasQMT || hasWin32 || hasLocalMT || scanState.detectedProxy ? '#a7f3d0' : 'var(--border-hairline)'}`,
              fontSize: 12.5,
              color: 'var(--text-secondary)',
            }}
          >
            <span>
              {wizMarket === 'cn' && hasQMT
                ? `🎯 雷达已发现本机券商官方 miniQMT（${scanState.qmtDirs[0]}），点下方按钮 1 秒全自动直连券商柜台！`
                : wizMarket === 'cn' && scanState.nativeWin32Window
                  ? `🎯 雷达已发现运行中的券商交易端「${scanState.nativeWin32Window}」，点方式二即可免 Python 原生直连自动下单！`
                  : wizMarket === 'cn' && isMacOrLinux
                    ? '🧭 当前为非 Windows 系统：国内 A 股券商官方接口（QMT / 同花顺）仅支持 Windows，已自动切至「远程券商网关直连」（Mac 填地址即可全自动买卖 A 股）！'
                    : wizMarket === 'mt' && hasLocalMT
                      ? '🎯 雷达已发现本机 MT5/MT4 终端，点下方蓝色按钮一键部署插件并免 Python 原生直连！'
                      : (wizMarket === 'crypto' || wizMarket === 'us') && scanState.detectedProxy
                        ? `🎯 雷达已自动识别本机代理 ${scanState.detectedProxy}，贴入密钥直接一键直连！`
                        : `🧭 雷达体检：${scanState.summary}`}
            </span>
            {scanState.runningBrokers && scanState.runningBrokers.length > 0 && (
              <span className="qp-tag green">运行中：{scanState.runningBrokers.join(' / ')}</span>
            )}
          </div>
        )}

        {/* ========== MARKET 1: CHINA A-SHARES (100% DIRECT UNATTENDED BROKER INTERFACES) ========== */}
        {wizMarket === 'cn' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            {/* Step 1: Pick Your Broker */}
            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 12, padding: '14px 16px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10, flexWrap: 'wrap', gap: 8 }}>
                <div style={{ fontSize: 13.5, fontWeight: 700 }}>
                  第 1 步：选一下你开户的券商（支持全国 100+ 家 A 股券商）
                </div>
                <input
                  className="qp-input"
                  style={{ width: 220, height: 32, fontSize: 12.5 }}
                  value={customCNBroker}
                  onChange={(e) => setCustomCNBroker(e.target.value)}
                  placeholder="搜不到？直接输入券商名（如 安信）"
                />
              </div>
              <div style={{ display: 'flex', gap: 7, flexWrap: 'wrap' }}>
                {featuredCN.map((b) => {
                  const active = !customCNBroker.trim() && selectedCNBrand === b.id;
                  return (
                    <button
                      key={b.id}
                      type="button"
                      className={`qp-btn qp-btn-sm ${active ? 'qp-btn-primary' : ''}`}
                      style={{ height: 30, padding: '0 12px', fontWeight: b.id === 'guotou' ? 700 : 500 }}
                      onClick={() => {
                        setCustomCNBroker('');
                        setSelectedCNBrand(b.id);
                      }}
                    >
                      {b.id === 'guotou' ? '★ 国投证券(原安信)' : b.shortName}
                    </button>
                  );
                })}
              </div>
            </div>

            {/* Direct In-App Broker Login Entry + Background Auto-Attach Watcher */}
            <div
              id="card-broker-login-entry"
              style={{
                background: 'linear-gradient(135deg, #f8fbff 0%, #eff6ff 100%)',
                border: '1.5px solid #93c5fd',
                borderRadius: 13,
                padding: '15px 18px',
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                <div style={{ flex: 1, minWidth: 260 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 4 }}>
                    <span style={{ fontSize: 15, fontWeight: 750, color: '#1e3a8a' }}>
                      🔐 一键登录【{activeCNPreset.shortName}】实盘账户
                    </span>
                    <span className="qp-tag green">登完 2 秒自动接管全自动交易</span>
                  </div>
                  <div style={{ fontSize: 12.5, color: '#334155', lineHeight: 1.55 }}>
                    按证监会安全规定，券商交易密码与验证码必须在券商官方安全窗内输入（绝不经过第三方，防封号盗号）。
                    点右侧按钮由软件自动拉起登录窗；若电脑还没装客户端，直接点下方正版一键获取，装完一登录本软件自动接管买卖！
                  </div>
                </div>

                <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    id="btn-launch-broker-login"
                    className="qp-btn qp-btn-primary"
                    style={{ height: 42, padding: '0 22px', fontSize: 14, fontWeight: 700, whiteSpace: 'nowrap' }}
                    disabled={launchingLogin}
                    onClick={handleLaunchBrokerLogin}
                  >
                    {launchingLogin
                      ? '正在拉起登录入口...'
                      : watchState?.active
                        ? `🟢 正在守望【${activeCNPreset.shortName}】登录...`
                        : hasQMT || hasWin32
                          ? `🔐 打开【${activeCNPreset.shortName}】官方登录窗`
                          : `🔐 开始登录【${activeCNPreset.shortName}】（并自动守望接管）`}
                  </button>
                  {watchState?.active && (
                    <button
                      type="button"
                      id="btn-stop-login-watch"
                      className="qp-btn"
                      style={{ height: 42 }}
                      onClick={handleStopLoginWatch}
                    >
                      停止等待
                    </button>
                  )}
                </div>
              </div>

              {/* Official Verified Installer Links when no local PC broker exe is installed yet */}
              {(!hasQMT && !hasWin32) && (
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    flexWrap: 'wrap',
                    paddingTop: 6,
                    borderTop: '1px dashed #bfdbfe',
                  }}
                >
                  <span style={{ fontSize: 12, fontWeight: 650, color: '#1e40af' }}>电脑还没装交易端？官方正版直达：</span>
                  {activeCNPreset.officialDownloadUrl && (
                    <a
                      href={activeCNPreset.officialDownloadUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="qp-btn qp-btn-sm"
                      style={{ background: '#ffffff', textDecoration: 'none' }}
                    >
                      📥 {activeCNPreset.shortName}官网电脑端下载 ↗
                    </a>
                  )}
                  <a
                    href="https://download.10jqka.com.cn/ths/windows/"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ background: '#ffffff', textDecoration: 'none' }}
                  >
                    📥 免费同花顺电脑版（支持国投等 100+ 券商）↗
                  </a>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    style={{ background: '#ffffff' }}
                    onClick={() => setWizMarket('us')}
                  >
                    零客户端直接登美股 Alpaca →
                  </button>
                </div>
              )}

              {/* Live Auto-Attach Watcher Feedback Strip */}
              {watchState && watchState.phase !== 'idle' && (
                <div
                  id="login-watch-status"
                  style={{
                    padding: '9px 12px',
                    borderRadius: 9,
                    fontSize: 12.5,
                    lineHeight: 1.55,
                    background: watchState.phase === 'connected' ? '#ecfdf5' : '#ffffff',
                    border: `1px solid ${watchState.phase === 'connected' ? '#6ee7b7' : '#bfdbfe'}`,
                    color: watchState.phase === 'connected' ? '#065f46' : '#1e3a8a',
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 10,
                    flexWrap: 'wrap',
                  }}
                >
                  <span>{watchState.message}</span>
                  {watchState.phase === 'connected' && onGoHome && (
                    <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                      查看真实持仓 →
                    </button>
                  )}
                </div>
              )}
            </div>

            {/* Step 2: Choose Direct Broker Auto-Trading Channel (3 100% Unattended Options) */}
            <div style={{ background: 'var(--bg-surface)', border: '1.5px solid var(--accent-border)', borderRadius: 13, padding: '16px 18px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap', marginBottom: 12 }}>
                <div style={{ fontSize: 14.5, fontWeight: 750 }}>
                  第 2 步：选择【{activeCNPreset.shortName}】全自动直连接口
                </div>
                <div className="qp-seg">
                  <button
                    type="button"
                    id="tab-cn-qmt"
                    className={`qp-seg-btn ${cnChannel === 'qmt' ? 'active' : ''}`}
                    onClick={() => setCnChannel('qmt')}
                  >
                    ⚡ 券商官方 QMT 接口（最稳）
                  </button>
                  <button
                    type="button"
                    id="tab-cn-win32"
                    className={`qp-seg-btn ${cnChannel === 'native_win32' ? 'active' : ''}`}
                    onClick={() => setCnChannel('native_win32')}
                  >
                    💻 同花顺/电脑端原生直连（免 QMT）
                  </button>
                  <button
                    type="button"
                    id="tab-cn-gateway"
                    className={`qp-seg-btn ${cnChannel === 'direct_api' ? 'active' : ''}`}
                    onClick={() => setCnChannel('direct_api')}
                  >
                    🌐 远程/本地券商网关（Win/Mac通用）
                  </button>
                </div>
              </div>

              {/* CHANNEL A: Official Broker miniQMT Direct Counter API */}
              {cnChannel === 'qmt' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.65, background: 'var(--bg-canvas)', padding: '11px 13px', borderRadius: 10, border: '1px solid var(--border-hairline)' }}>
                    <strong>毫秒级直连券商实盘柜台 · 100% 无人值守自动买卖（最推荐）：</strong>
                    只要在 Windows 登录了【{activeCNPreset.shortName}】官方 <strong>miniQMT 极简版</strong>，QuantPulse 会自动识别运行中的进程并调用 QMT 内置环境（<strong>免装 Python、免敲命令、锁屏也能跑</strong>），自动同步真实资金持仓、自动下单与撤单！
                  </div>

                  <div className="qp-grid-2">
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                        {activeCNPreset.shortName}资金账号（选填，留空自动识别）
                      </label>
                      <input
                        className="qp-input mono"
                        value={cnAccountId}
                        onChange={(e) => setCnAccountId(e.target.value)}
                        placeholder="例如 8801234567（留空则自动读取已登录账号）"
                      />
                    </div>
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                        miniQMT 安装目录（选填，留空自动全盘+进程扫描）
                      </label>
                      <input
                        className="qp-input mono"
                        value={cnClientPath}
                        onChange={(e) => setCnClientPath(e.target.value)}
                        placeholder={scanState?.qmtDirs?.[0] || '留空自动定位 userdata_mini'}
                      />
                    </div>
                  </div>

                  <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-connect-cn-qmt"
                      className="qp-btn qp-btn-primary"
                      style={{ height: 42, padding: '0 24px', fontSize: 14, fontWeight: 700 }}
                      disabled={wizBusy !== ''}
                      onClick={() =>
                        runDirectConnect('cn_qmt', {
                          brokerId: 'ths',
                          brokerBrand: activeCNPreset.name,
                          connectStyle: 'qmt',
                          accountId: cnAccountId.trim(),
                          clientPath: cnClientPath.trim(),
                        })
                      }
                    >
                      {wizBusy === 'cn_qmt'
                        ? '正在扫描并直连券商 QMT 接口...'
                        : `⚡ 一键自动直连【${activeCNPreset.shortName}】官方 QMT 接口`}
                    </button>
                    <button
                      type="button"
                      id="btn-copy-qmt-script"
                      className="qp-btn"
                      style={{ height: 42 }}
                      onClick={copyQMTActivationMsg}
                    >
                      📋 还没开通 QMT？复制话术找客户经理免费开
                    </button>
                  </div>
                </div>
              )}

              {/* CHANNEL B: Zero-Threshold Pure Go Native Win32 Direct Broker Client (同花顺 / 券商独立下单端) */}
              {cnChannel === 'native_win32' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.65, background: 'var(--bg-canvas)', padding: '11px 13px', borderRadius: 10, border: '1px solid var(--border-hairline)' }}>
                    <strong>无需向券商申请 QMT · 支持全国 100+ 家券商全自动下单（免装 Python）：</strong>
                    <br />
                    1. 打开免费 <strong>同花顺电脑版</strong>（或券商独立下单端），顶部点「委托」→ <strong>{activeCNPreset.thsNameHint}</strong>；
                    <br />
                    2. 保持下单窗口登录后，点下方按钮，QuantPulse 内置的 <strong>原生直连引擎</strong> 会直接接管读写真实资金持仓与全自动买卖委托，完全无需人工确认！
                  </div>

                  <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-connect-cn-native"
                      className="qp-btn qp-btn-primary"
                      style={{ height: 42, padding: '0 24px', fontSize: 14, fontWeight: 700 }}
                      disabled={wizBusy !== ''}
                      onClick={() =>
                        runDirectConnect('cn_win32', {
                          brokerId: 'ths',
                          brokerBrand: activeCNPreset.name,
                          connectStyle: 'native_win32',
                          accountId: cnAccountId.trim(),
                          clientPath: cnClientPath.trim(),
                        })
                      }
                    >
                      {wizBusy === 'cn_win32'
                        ? '正在接管本机券商交易端...'
                        : `⚡ 一键原生直连【${activeCNPreset.shortName}】下单端（免 Python）`}
                    </button>
                    <a
                      href="https://download.10jqka.com.cn/"
                      target="_blank"
                      rel="noreferrer"
                      className="qp-btn"
                      style={{ height: 42, textDecoration: 'none' }}
                    >
                      📥 免费下载同花顺电脑版（支持国投等 100+ 券商）↗
                    </a>
                  </div>
                </div>
              )}

              {/* CHANNEL C: Direct Local / Remote Broker HTTP Gateway (Works on BOTH Windows & macOS!) */}
              {cnChannel === 'direct_api' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.65, background: 'var(--bg-canvas)', padding: '11px 13px', borderRadius: 10, border: '1px solid var(--border-hairline)' }}>
                    <strong>Windows &amp; 苹果 Mac 通用 · 直连本机或远程 Windows 云主机上的券商实盘网关：</strong>
                    填入正在运行的 QMT / 同花顺 / PTrade 标准实盘网关地址和口令，QuantPulse 直接通过接口全自动查资金、读持仓、自动买卖与撤单！
                  </div>

                  <div style={{ display: 'grid', gridTemplateColumns: '1.35fr 1fr 0.85fr', gap: 10 }}>
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                        券商实盘网关地址
                      </label>
                      <input
                        id="input-direct-gateway-url"
                        className="qp-input mono"
                        value={cnGatewayUrl}
                        onChange={(e) => setCnGatewayUrl(e.target.value)}
                        placeholder="http://127.0.0.1:18668 或 http://你的Windows主机IP:18668"
                      />
                    </div>
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                        安全口令（选填，远程连接强烈建议填写）
                      </label>
                      <input
                        id="input-direct-gateway-token"
                        type="password"
                        className="qp-input mono"
                        value={cnGatewayToken}
                        onChange={(e) => setCnGatewayToken(e.target.value)}
                        placeholder="与网关 --token 参数一致"
                      />
                    </div>
                    <div>
                      <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                        券商资金账号（选填）
                      </label>
                      <input
                        className="qp-input mono"
                        value={cnAccountId}
                        onChange={(e) => setCnAccountId(e.target.value)}
                        placeholder="选填"
                      />
                    </div>
                  </div>

                  <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-connect-cn-gateway"
                      className="qp-btn qp-btn-primary"
                      style={{ height: 42, padding: '0 24px', fontSize: 14, fontWeight: 700 }}
                      disabled={wizBusy !== ''}
                      onClick={() =>
                        runDirectConnect('cn_gateway', {
                          brokerId: 'ths',
                          brokerBrand: activeCNPreset.name,
                          connectStyle: 'direct_api',
                          endpoint: cnGatewayUrl.trim(),
                          apiKey: cnGatewayToken.trim(),
                          accountId: cnAccountId.trim(),
                        })
                      }
                    >
                      {wizBusy === 'cn_gateway'
                        ? '正在直连券商实盘网关...'
                        : `⚡ 一键直连【${activeCNPreset.shortName}】实盘网关`}
                    </button>
                    <button
                      type="button"
                      className="qp-btn"
                      style={{ height: 42 }}
                      onClick={copyRemoteGatewayCmd}
                    >
                      📋 复制 Windows/云主机启动命令
                    </button>
                  </div>
                </div>
              )}
            </div>
          </div>
        )}

        {/* ========== MARKET 2: FOREX & GOLD (MT5 / MT4 — 100% NATIVE ZERO-PYTHON AUTO-TRADING) ========== */}
        {wizMarket === 'mt' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <span style={{ fontSize: 13.5, fontWeight: 700 }}>你用的是哪个软件？</span>
              <div className="qp-seg">
                <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt5' ? 'active' : ''}`} onClick={() => setMtPlatform('mt5')}>
                  MT5（推荐 · 全自动直连）
                </button>
                <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt4' ? 'active' : ''}`} onClick={() => setMtPlatform('mt4')}>
                  MT4（全自动直连）
                </button>
              </div>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1.5px solid var(--accent-border)', borderRadius: 12, padding: '16px 18px' }}>
              <div style={{ fontWeight: 750, fontSize: 14.5, marginBottom: 6 }}>
                ⚡ {mtPlatform.toUpperCase()} 原生免 Python 全自动直连（双向多空 · 自动适配黄金后缀）
              </div>
              <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.65, marginBottom: 14 }}>
                点一下下方按钮，软件自动把全自动交易插件安装进你的 {mtPlatform.toUpperCase()} 目录并尝试静默编译。
                你在 {mtPlatform.toUpperCase()} 里把插件拖上任意图表、点亮绿色「算法交易」按钮，即可 24 小时全自动开平多空（专属魔术码隔离，绝不动你的手动仓）。
              </div>
              <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                <button
                  type="button"
                  id="btn-connect-mt-native"
                  className="qp-btn qp-btn-primary"
                  style={{ height: 42, padding: '0 24px', fontSize: 14, fontWeight: 700 }}
                  disabled={wizBusy !== ''}
                  onClick={() => runDirectConnect('mt_native', { brokerId: mtPlatform, connectStyle: 'native_mt' })}
                >
                  {wizBusy === 'mt_native' ? '正在安装插件并直连...' : `⚡ 一键安装 ${mtPlatform.toUpperCase()} 插件并直连`}
                </button>
                <a
                  href={`/api/bridges?id=${mtPlatform === 'mt5' ? 'mt5_ea' : 'mt4_ea'}&download=1`}
                  className="qp-btn"
                  style={{ height: 42, textDecoration: 'none' }}
                >
                  手动下载插件文件
                </a>
              </div>
            </div>
          </div>
        )}

        {/* ========== MARKET 3 & 4: CRYPTO (BINANCE / OKX) & US STOCKS (ALPACA) — 100% DIRECT OFFICIAL API ========== */}
        {(wizMarket === 'crypto' || wizMarket === 'us') && (
          <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 12, padding: '16px 18px' }}>
            {wizMarket === 'crypto' ? (
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10, marginBottom: 12 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                  <span style={{ fontSize: 13.5, fontWeight: 700 }}>选交易所：</span>
                  <div className="qp-seg">
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'binance' ? 'active' : ''}`} onClick={() => setCryptoExchange('binance')}>
                      币安 Binance
                    </button>
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'okx' ? 'active' : ''}`} onClick={() => setCryptoExchange('okx')}>
                      欧易 OKX
                    </button>
                  </div>
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <a
                    href={
                      cryptoExchange === 'binance'
                        ? 'https://www.binance.com/zh-CN/my/settings/api-management'
                        : 'https://www.okx.com/cn/account/my-api'
                    }
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    去{cryptoExchange === 'binance' ? '币安' : '欧易'}创建官方接口钥匙 ↗
                  </a>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    disabled={fetchingIp}
                    onClick={handleCopyPublicIP}
                  >
                    {fetchingIp ? '获取中...' : '📋 一键复制我的上网 IP'}
                  </button>
                </div>
              </div>
            ) : (
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap', marginBottom: 12 }}>
                <div style={{ fontSize: 13, color: 'var(--text-secondary)' }}>
                  <strong>美股零佣金 T+0 官方原生接口（Alpaca）：</strong>无需任何桌面客户端，Win &amp; Mac 全自动买卖美股（免费注册送 10 万美元模拟盘）。
                </div>
                <a
                  href="https://app.alpaca.markets/signup"
                  target="_blank"
                  rel="noreferrer"
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none', whiteSpace: 'nowrap' }}
                >
                  去 Alpaca 官网免费开通 ↗
                </a>
              </div>
            )}

            {publicIpInfo && wizMarket === 'crypto' && (
              <div style={{ fontSize: 12, color: 'var(--positive)', marginBottom: 10 }}>
                当前上网 IP：<strong className="mono">{publicIpInfo}</strong>（已复制，去币安允许列表粘贴即可）
              </div>
            )}

            {smartSplitTip && (
              <div style={{ fontSize: 12.5, color: 'var(--positive)', fontWeight: 600, marginBottom: 10 }}>
                {smartSplitTip}
              </div>
            )}

            <div style={{ fontSize: 12.5, color: 'var(--danger)', fontWeight: 600, marginBottom: 10 }}>
              🛡️ 安全红线：在交易所建钥匙时，只勾选「读取 + 交易」，千万不要勾选「提币 / 划转」！
            </div>

            <div className="qp-grid-2" style={{ marginBottom: 12 }}>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                  粘贴第一把钥匙（支持把两行一起粘进来自动拆分）
                </label>
                <input
                  className="qp-input mono"
                  value={restKey}
                  onPaste={handleSmartKeyPaste}
                  onChange={(e) => setRestKey(e.target.value)}
                  placeholder="粘贴第一把钥匙"
                />
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                  粘贴第二把密钥
                </label>
                <input
                  type="password"
                  className="qp-input mono"
                  value={restSecret}
                  onChange={(e) => setRestSecret(e.target.value)}
                  placeholder="粘贴第二把密钥"
                />
              </div>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: wizMarket === 'crypto' && cryptoExchange === 'okx' ? '1fr 1fr 1fr' : '1fr 1fr', gap: 10, marginBottom: 14 }}>
              {wizMarket === 'crypto' && cryptoExchange === 'okx' && (
                <div>
                  <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                    欧易自设口令
                  </label>
                  <input
                    type="password"
                    className="qp-input"
                    value={restPassphrase}
                    onChange={(e) => setRestPassphrase(e.target.value)}
                    placeholder="建钥匙时自己设的密码"
                  />
                </div>
              )}
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                  环境（选错也能自动纠正）
                </label>
                <select
                  className="qp-select"
                  value={wizMarket === 'us' && restMode === 'testnet' ? 'paper' : restMode}
                  onChange={(e) => setRestMode(e.target.value as 'live' | 'testnet' | 'paper')}
                >
                  <option value="live">真钱实盘</option>
                  <option value={wizMarket === 'us' ? 'paper' : 'testnet'}>免费测试盘</option>
                </select>
              </div>
              <div>
                <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>
                  上网代理（留空自动探测本机代理）
                </label>
                <input
                  className="qp-input mono"
                  value={restProxy}
                  onChange={(e) => setRestProxy(e.target.value)}
                  placeholder={scanState?.detectedProxy || '留空自动检测'}
                />
              </div>
            </div>

            <button
              type="button"
              id="btn-connect-rest-api"
              className="qp-btn qp-btn-primary"
              style={{ height: 42, padding: '0 26px', fontSize: 14, fontWeight: 700 }}
              disabled={wizBusy !== '' || !restKey.trim()}
              onClick={() =>
                runDirectConnect('rest_api', {
                  brokerId: wizMarket === 'us' ? 'alpaca' : cryptoExchange,
                  connectStyle: 'api_auto',
                  mode: wizMarket === 'us' && restMode === 'testnet' ? 'paper' : restMode,
                  apiKey: restKey,
                  apiSecret: restSecret,
                  passphrase: restPassphrase,
                  proxyUrl: restProxy,
                })
              }
            >
              {wizBusy === 'rest_api'
                ? '正在自动找代理并直连官方接口...'
                : `⚡ 一键直连${wizMarket === 'us' ? '美股 Alpaca' : cryptoExchange === 'binance' ? '币安' : '欧易'}实盘接口`}
            </button>
          </div>
        )}

        {/* Result Feedback Banner */}
        {wizResult && (
          <div
            style={{
              marginTop: 14,
              padding: '13px 16px',
              borderRadius: 11,
              border: `1px solid ${wizResult.connected ? '#a7f3d0' : '#fde68a'}`,
              background: wizResult.connected ? 'var(--positive-soft)' : 'var(--amber-soft)',
              fontSize: 13,
              lineHeight: 1.65,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ fontWeight: 700 }}>{wizResult.message}</div>
              {wizResult.connected && onGoHome && (
                <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                  去「我的持仓」查看真实持仓 →
                </button>
              )}
            </div>
            {wizResult.nextSteps && wizResult.nextSteps.length > 0 && (
              <ul style={{ margin: '6px 0 0 18px', padding: 0 }}>
                {wizResult.nextSteps.map((s, i) => (
                  <li key={i}>{s}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* Optional AI Brain (Collapsed by default so beginners aren't overwhelmed!) */}
      <details className="qp-card" open={aiForm.enabled || uiMode === 'pro'}>
        <summary style={{ cursor: 'pointer', fontWeight: 700, fontSize: 14.5, listStyle: 'none', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>🤖 AI 辅助看盘军师（完全可选 · 不开也能全自动赚钱）</span>
          <span className={`qp-tag ${aiForm.enabled && aiForm.mode !== 'off' ? 'green' : ''}`}>
            {aiForm.enabled && aiForm.mode !== 'off' ? '已开启' : '默认关闭（点此展开）'}
          </span>
        </summary>
        <form onSubmit={handleSaveAI} style={{ marginTop: 14, display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
            内置 12 家主流模型（国内免翻墙 DeepSeek / 通义千问 / 智谱 / Kimi / 豆包，以及 OpenAI / Claude / Gemini / 本地 Ollama）。
          </div>
          <div className="qp-grid-3">
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>合作方式</label>
              <select
                className="qp-select"
                value={aiForm.mode}
                onChange={(e) => {
                  const m = e.target.value as AIConfig['mode'];
                  setAiForm({ ...aiForm, mode: m, enabled: m !== 'off' });
                }}
              >
                <option value="off">关闭（纯量化策略自动跑，最快免费）</option>
                <option value="advisory">仅提建议（不改策略买卖）</option>
                <option value="copilot">双保险共振（策略和 AI 都看好才买）</option>
                <option value="full_ai">AI 主导买卖（带硬止损兜底）</option>
              </select>
            </div>
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>AI 厂商</label>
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
            </div>
            <div>
              <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>模型名称</label>
              <input
                className="qp-input"
                value={aiForm.model}
                onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
              />
            </div>
          </div>
          <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
            <input
              type="password"
              className="qp-input mono"
              style={{ flex: 1, minWidth: 240 }}
              value={aiKeyInput}
              onChange={(e) => setAiKeyInput(e.target.value)}
              placeholder={aiForm.hasApiKey ? '已安全保存密钥（留空不改）' : '粘贴你的 AI 接口密钥（如 sk-...）'}
            />
            <button type="submit" className="qp-btn qp-btn-primary">保存 AI 设置</button>
            <button type="button" className="qp-btn" disabled={aiTesting} onClick={handleTestAI}>
              {aiTesting ? '测试中...' : '测试一下'}
            </button>
          </div>
        </form>
      </details>

      {/* Pro-only status & offline bridges */}
      {uiMode === 'pro' && (
        <details className="qp-card">
          <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 13.5 }}>
            高级：全部接口连接状态与离线桥接包（{bridges.length} 个文件）
          </summary>
          <div className="qp-table-wrap" style={{ marginTop: 10 }}>
            <table className="qp-table">
              <thead>
                <tr>
                  <th>通道</th>
                  <th>状态</th>
                  <th>当前模式</th>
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
        </details>
      )}
    </div>
  );
};
