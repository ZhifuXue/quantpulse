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

type WizardMarket = 'cn' | 'us' | 'mt' | 'crypto';
type CNDirectChannel = 'qmt' | 'native_win32' | 'direct_api';

const QUICK_CN_PILLS = [
  { id: 'auto', label: '✨ 自动识别本机券商' },
  { id: 'guotou', label: '国投证券' },
  { id: 'dongcai', label: '东方财富' },
  { id: 'huatai', label: '华泰证券' },
  { id: 'citic', label: '中信证券' },
  { id: 'cms', label: '招商证券' },
  { id: 'galaxy', label: '银河证券' },
  { id: 'gtja', label: '国泰君安' },
];

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['安信证券', '国投安信'],
    featured: true,
    qmtSupported: true,
    officialDownloadUrl: 'https://www.essence.com.cn/download?type=1',
    thsNameHint: '同花顺列表选【国投证券】（老版本叫【安信证券】，同一资金账号直接登录）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信'],
    note: '支持国投证券官方 miniQMT、免费同花顺电脑版免 Python 原生直连及远程券商网关直连。',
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
  const [selectedCNBrand, setSelectedCNBrand] = useState<string>('auto');
  const [customCNBroker, setCustomCNBroker] = useState<string>('');
  const [scanState, setScanState] = useState<LocalEnvScanResult | undefined>(envScan);
  const [watchState, setWatchState] = useState<LoginWatchStatus | undefined>(loginWatch);
  const [scanningEnv, setScanningEnv] = useState(false);

  // Manual channel override fields (tucked inside collapsed Advanced drawer)
  const [cnChannel, setCnChannel] = useState<CNDirectChannel>(() => {
    if (envScan?.os && envScan.os !== 'windows') return 'direct_api';
    if (envScan?.nativeWin32Window && (!envScan.qmtDirs || envScan.qmtDirs.length === 0)) return 'native_win32';
    return 'qmt';
  });
  const [cnAccountId, setCnAccountId] = useState<string>('');
  const [cnClientPath, setCnClientPath] = useState<string>('');
  const [cnGatewayUrl, setCnGatewayUrl] = useState<string>(() => {
    const ths = brokers.find((b) => b.id === 'ths');
    return ths?.endpoint || 'http://127.0.0.1:18668';
  });
  const [cnGatewayToken, setCnGatewayToken] = useState<string>('');

  const [mtPlatform, setMtPlatform] = useState<'mt5' | 'mt4'>('mt5');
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
        note: `支持【${customCNBroker.trim()}】官方 miniQMT、免费同花顺免 Python 原生直连及远程网关。`,
      } as CNBrokerPreset;
    }
    if (selectedCNBrand === 'auto') {
      return cnCatalog[0];
    }
    return cnCatalog.find((c) => c.id === selectedCNBrand) || cnCatalog[0];
  }, [cnCatalog, selectedCNBrand, customCNBroker]);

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
  const hasWin32 = Boolean(scanState?.nativeWin32Window) || (scanState?.xiadanPaths?.length || 0) > 0;
  const isMacOrLinux = Boolean(scanState?.os && scanState.os !== 'windows');

  const handleRescanLocalEnv = async () => {
    setScanningEnv(true);
    try {
      const res = await api.scanLocalTradingEnv(selectedCNBrand === 'auto' ? '' : activeCNPreset.shortName);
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
      const res = await api.smartConnectBroker(payload);
      setWizResult(res);
      if (res.scan) setScanState(res.scan);
      if (res.watch) setWatchState(res.watch);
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
        setSmartSplitTip('✅ 已自动拆分填好 3 段密钥，直接点一键连上！');
      } else {
        setSmartSplitTip('✅ 已自动拆分填好两行密钥，直接点一键连上！');
      }
      onNotify('已自动识别并填好密钥');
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
        onNotify(`已复制你当前上网 IP：${res.ip}`);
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
    onNotify(`已复制话术，发给你的${activeCNPreset.shortName}客户经理即可免费开通官方接口`);
  };

  const copyRemoteGatewayCmd = () => {
    const tok = cnGatewayToken.trim() || 'qp2026';
    const cmd = `python quantpulse_ths_qmt_bridge.py --mode auto --host 0.0.0.0 --port 18668 --token ${tok} --broker-name "${activeCNPreset.shortName}"`;
    navigator.clipboard?.writeText(cmd).catch(() => {});
    onNotify('已复制 Windows 远程网关启动命令');
  };

  const handleSaveAI = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.saveAIConfig({ ...aiForm, apiKey: aiKeyInput || undefined });
      onAIConfigChanged(res.config);
      setAiKeyInput('');
      onNotify('AI 助手设置已保存');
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

  const marketTabs: { id: WizardMarket; label: string }[] = [
    { id: 'cn', label: '🇨🇳 A 股券商' },
    { id: 'us', label: '🇺🇸 美股' },
    { id: 'mt', label: '🥇 黄金 / 外汇' },
    { id: 'crypto', label: '₿ 数字货币' },
  ];

  const primaryCNLabel =
    wizBusy === 'cn_smart'
      ? '正在秒速搜索并连上券商...'
      : watchState?.active
        ? '🟢 正在等您登录券商客户端（登完 3 秒自动接管）...'
        : selectedCNBrand === 'auto' && scanState?.detectedBrokerName
          ? `⚡ 一键秒连已打开的【${scanState.detectedBrokerName}】`
          : selectedCNBrand === 'auto'
            ? '⚡ 一键自动搜索并连上我的券商'
            : `⚡ 一键连上【${activeCNPreset.shortName}】`;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Connected Real-Broker Strip */}
      {connectedRealBrokers.length > 0 && (
        <div
          id="connected-real-accounts-strip"
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
            flexWrap: 'wrap',
            padding: '12px 16px',
            borderRadius: 12,
            background: 'var(--positive-soft)',
            border: '1px solid #a7f3d0',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 13.5, fontWeight: 700, color: '#065f46' }}>✅ 已接通实盘账户：</span>
            {connectedRealBrokers.map((rb) => (
              <button
                key={rb.id}
                type="button"
                className="qp-btn qp-btn-sm"
                style={{ background: '#ffffff', borderColor: '#6ee7b7', color: '#065f46', fontWeight: 650 }}
                onClick={() => onSwitchToAccount?.(rb.id)}
              >
                <span className="qp-dot green" />
                {formatBrokerShortName(rb.id, brokers)} · 回首页看持仓 →
              </button>
            ))}
          </div>
          <span style={{ fontSize: 12, color: '#047857' }}>断线后台自动重连</span>
        </div>
      )}

      {/* MAIN ULTRA-CLEAN 1-CLICK CONNECT CARD */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '22px 24px', display: 'flex', flexDirection: 'column', gap: 18 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
          <div className="qp-seg">
            {marketTabs.map((m) => (
              <button
                key={m.id}
                type="button"
                id={`tab-market-${m.id}`}
                className={`qp-seg-btn ${wizMarket === m.id ? 'active' : ''}`}
                style={{ padding: '0 14px', height: 34, fontSize: 13 }}
                onClick={() => {
                  setWizMarket(m.id);
                  setWizResult(null);
                  setSmartSplitTip('');
                }}
              >
                {m.label}
              </button>
            ))}
          </div>

          <a
            href="https://zhifuxue.github.io/quantpulse/#accounts"
            target="_blank"
            rel="noreferrer"
            style={{ fontSize: 12.5, color: 'var(--accent)', fontWeight: 600, textDecoration: 'none' }}
          >
            图文教程 ↗
          </a>
        </div>

        {/* ========== MARKET 1: CHINA A-SHARES (3-STEP VISUAL + 1 GIANT BUTTON) ========== */}
        {wizMarket === 'cn' && (
          <div id="card-broker-login-entry" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div className="qp-steps-strip">
              <div className="qp-step-pill">
                <span className="qp-step-num">1</span>
                <div>
                  <div style={{ fontWeight: 650, fontSize: 13 }}>打开并登录券商端</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>免费同花顺电脑版 / 官方 miniQMT</div>
                </div>
              </div>
              <div className="qp-step-pill">
                <span className="qp-step-num">2</span>
                <div>
                  <div style={{ fontWeight: 650, fontSize: 13 }}>点下方蓝色按钮</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>自动识别全国 100+ 券商免配置</div>
                </div>
              </div>
              <div className="qp-step-pill">
                <span className="qp-step-num">3</span>
                <div>
                  <div style={{ fontWeight: 650, fontSize: 13 }}>自动接管开始炒股</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>读持仓、自动买卖、随时可手动平仓</div>
                </div>
              </div>
            </div>

            {/* Quick Major Broker Pills */}
            <div>
              <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--text-secondary)', marginBottom: 8 }}>
                点选你的券商（不选也能自动识别）：
              </div>
              <div className="qp-broker-pills">
                {QUICK_CN_PILLS.map((p) => {
                  const active = !customCNBroker.trim() && selectedCNBrand === p.id;
                  return (
                    <button
                      key={p.id}
                      type="button"
                      className={`qp-broker-pill ${active ? 'active' : ''}`}
                      onClick={() => {
                        setCustomCNBroker('');
                        setSelectedCNBrand(p.id);
                      }}
                    >
                      {p.label}
                    </button>
                  );
                })}
                <select
                  id="select-cn-broker"
                  className="qp-select"
                  style={{ width: 175, height: 36, fontSize: 12.5, borderRadius: 999 }}
                  value={customCNBroker.trim() ? '__custom__' : selectedCNBrand === 'auto' ? 'guotou' : selectedCNBrand}
                  onChange={(e) => {
                    if (e.target.value !== '__custom__') {
                      setCustomCNBroker('');
                      setSelectedCNBrand(e.target.value);
                    }
                  }}
                >
                  {cnCatalog.map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.id === 'guotou' ? '★ 国投证券（原安信）' : b.name}
                    </option>
                  ))}
                  {customCNBroker.trim() && <option value="__custom__">{customCNBroker.trim()}</option>}
                </select>
              </div>
            </div>

            {/* Giant 1-Click Connect Action */}
            <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
              <button
                type="button"
                id="btn-smart-connect-cn"
                className="qp-btn qp-btn-primary"
                style={{ height: 46, padding: '0 30px', fontSize: 15, fontWeight: 700, borderRadius: 11 }}
                disabled={wizBusy !== ''}
                onClick={() =>
                  runSmartConnect('cn_smart', {
                    brokerId: 'ths',
                    brokerBrand: selectedCNBrand === 'auto' && !customCNBroker.trim() ? 'auto' : activeCNPreset.name,
                    accountId: cnAccountId.trim(),
                    clientPath: cnClientPath.trim(),
                    endpoint: cnChannel === 'direct_api' && cnGatewayUrl.trim() !== 'http://127.0.0.1:18668' ? cnGatewayUrl.trim() : '',
                    apiKey: cnGatewayToken.trim(),
                  })
                }
              >
                {primaryCNLabel}
              </button>

              {watchState?.active && (
                <button
                  type="button"
                  id="btn-stop-login-watch"
                  className="qp-btn"
                  style={{ height: 46 }}
                  onClick={handleStopLoginWatch}
                >
                  停止等待
                </button>
              )}

              {isMacOrLinux && (
                <span style={{ fontSize: 12.5, color: 'var(--text-muted)' }}>
                  Mac 系统点下方「更多设置」填远程网关，或直接切上方「美股 / 数字货币」免客户端直连
                </span>
              )}
            </div>

            {/* Live Watcher / Quick Install Prompt */}
            {watchState && watchState.phase !== 'idle' && (
              <div
                id="login-watch-status"
                style={{
                  padding: '13px 16px',
                  borderRadius: 11,
                  fontSize: 13,
                  lineHeight: 1.6,
                  background: watchState.phase === 'connected' ? 'var(--positive-soft)' : 'var(--accent-soft)',
                  border: `1px solid ${watchState.phase === 'connected' ? '#6ee7b7' : 'var(--accent-border)'}`,
                  color: watchState.phase === 'connected' ? '#065f46' : 'var(--text-primary)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 10,
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                  <span>{watchState.message}</span>
                  {watchState.phase === 'connected' && onGoHome && (
                    <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                      回首页看真钱持仓 →
                    </button>
                  )}
                </div>

                {watchState.phase !== 'connected' && !hasQMT && !hasWin32 && (
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <a
                      href="https://download.10jqka.com.cn/ths/windows/"
                      target="_blank"
                      rel="noreferrer"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      style={{ textDecoration: 'none' }}
                    >
                      📥 下载免费同花顺电脑版（支持全国 100+ 券商）↗
                    </a>
                    {activeCNPreset.officialDownloadUrl && (
                      <a
                        href={activeCNPreset.officialDownloadUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="qp-btn qp-btn-sm"
                        style={{ background: '#ffffff', textDecoration: 'none' }}
                      >
                        {activeCNPreset.shortName}官网电脑端 ↗
                      </a>
                    )}
                    <button type="button" className="qp-btn qp-btn-sm" style={{ background: '#ffffff' }} onClick={copyQMTActivationMsg}>
                      📋 复制免费开 QMT 话术
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {/* ========== MARKET 2: FOREX & GOLD (MT5 / MT4) ========== */}
        {wizMarket === 'mt' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
              <div className="qp-seg">
                <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt5' ? 'active' : ''}`} onClick={() => setMtPlatform('mt5')}>
                  MT5（推荐）
                </button>
                <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt4' ? 'active' : ''}`} onClick={() => setMtPlatform('mt4')}>
                  MT4
                </button>
              </div>
              <button
                type="button"
                id="btn-connect-mt-native"
                className="qp-btn qp-btn-primary"
                style={{ height: 44, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
                disabled={wizBusy !== ''}
                onClick={() => runSmartConnect('mt_native', { brokerId: mtPlatform, connectStyle: 'native_mt' })}
              >
                {wizBusy === 'mt_native' ? '正在安装并直连...' : `⚡ 一键连上 ${mtPlatform.toUpperCase()}（免 Python）`}
              </button>
            </div>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
              自动部署插件到本机 {mtPlatform.toUpperCase()} 目录并直连，无需安装 Python。
            </div>
          </div>
        )}

        {/* ========== MARKET 3 & 4: US STOCKS & CRYPTO (ZERO CLIENT) ========== */}
        {(wizMarket === 'crypto' || wizMarket === 'us') && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            {wizMarket === 'crypto' && (
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
                <div className="qp-seg">
                  <button type="button" className={`qp-seg-btn ${cryptoExchange === 'binance' ? 'active' : ''}`} onClick={() => setCryptoExchange('binance')}>
                    币安 Binance
                  </button>
                  <button type="button" className={`qp-seg-btn ${cryptoExchange === 'okx' ? 'active' : ''}`} onClick={() => setCryptoExchange('okx')}>
                    欧易 OKX
                  </button>
                </div>
                <span style={{ fontSize: 12, color: 'var(--danger)', fontWeight: 600 }}>
                  🛡️ 密钥只勾选「读取 + 交易」，切勿勾选提币
                </span>
              </div>
            )}

            {smartSplitTip && <div style={{ fontSize: 12.5, color: 'var(--positive)', fontWeight: 600 }}>{smartSplitTip}</div>}

            <div style={{ display: 'grid', gridTemplateColumns: wizMarket === 'crypto' && cryptoExchange === 'okx' ? '1fr 1fr 1fr' : '1fr 1fr', gap: 10 }}>
              <input
                className="qp-input mono"
                style={{ height: 42 }}
                value={restKey}
                onPaste={handleSmartKeyPaste}
                onChange={(e) => setRestKey(e.target.value)}
                placeholder="粘贴第一把钥匙（支持两行一起粘贴自动拆分）"
              />
              <input
                type="password"
                className="qp-input mono"
                style={{ height: 42 }}
                value={restSecret}
                onChange={(e) => setRestSecret(e.target.value)}
                placeholder="粘贴第二把密钥"
              />
              {wizMarket === 'crypto' && cryptoExchange === 'okx' && (
                <input
                  type="password"
                  className="qp-input"
                  style={{ height: 42 }}
                  value={restPassphrase}
                  onChange={(e) => setRestPassphrase(e.target.value)}
                  placeholder="欧易自设口令"
                />
              )}
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
              <button
                type="button"
                id="btn-connect-rest-api"
                className="qp-btn qp-btn-primary"
                style={{ height: 44, padding: '0 26px', fontSize: 14.5, fontWeight: 700 }}
                disabled={wizBusy !== '' || !restKey.trim()}
                onClick={() =>
                  runSmartConnect('rest_api', {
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
                  ? '正在自动找代理并连上...'
                  : `⚡ 一键连上${wizMarket === 'us' ? '美股 Alpaca' : cryptoExchange === 'binance' ? '币安' : '欧易'}`}
              </button>
              <span style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                {scanState?.detectedProxy ? `已自动识别代理 ${scanState.detectedProxy}` : '免客户端云端直连，自动区分实盘/测试盘'}
              </span>
            </div>
          </div>
        )}

        {/* Result Feedback Banner */}
        {wizResult && (!watchState || watchState.phase === 'idle' || wizMarket !== 'cn') && (
          <div
            style={{
              padding: '12px 14px',
              borderRadius: 10,
              border: `1px solid ${wizResult.connected ? '#a7f3d0' : '#fde68a'}`,
              background: wizResult.connected ? 'var(--positive-soft)' : 'var(--amber-soft)',
              fontSize: 13,
              lineHeight: 1.6,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ fontWeight: 650 }}>{wizResult.message}</div>
              {wizResult.connected && onGoHome && (
                <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                  回首页看实盘持仓 →
                </button>
              )}
            </div>
            {wizResult.nextSteps && wizResult.nextSteps.length > 0 && (
              <ul style={{ margin: '6px 0 0 18px', padding: 0, fontSize: 12.5 }}>
                {wizResult.nextSteps.map((s, i) => (
                  <li key={i}>{s}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* ========== CLEAN COLLAPSED DRAWERS (KEEPS PAGE ULTRA-CLEAN!) ========== */}
      {wizMarket === 'cn' && (
        <details className="qp-drawer" id="drawer-cn-downloads">
          <summary>
            <span>📥 还没装电脑交易端？正版客户端下载 &amp; 免费开通官方 QMT</span>
            <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
          </summary>
          <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.65 }}>
              <strong>最省事方案</strong>：装一个免费「同花顺电脑版」，顶部点「委托」→ 选【{activeCNPreset.shortName}】登录，1 个软件支持全国 100+ 券商！
              <br />
              <strong>最稳方案（机构级）</strong>：联系客户经理免费开通【{activeCNPreset.shortName}】<strong>miniQMT 极简版</strong>，支持锁屏 24 小时稳定自动下单。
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
              <button type="button" id="btn-copy-qmt-script" className="qp-btn qp-btn-sm" onClick={copyQMTActivationMsg}>
                📋 复制免费开 QMT 话术
              </button>
            </div>
          </div>
        </details>
      )}

      <details className="qp-drawer" id="drawer-cn-advanced">
        <summary>
          <span>⚙️ 更多设置：手动指定通道 / 远程 Mac 网关 / AI 看盘助手 / 通道状态</span>
          <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>点此展开</span>
        </summary>
        <div className="qp-drawer-body" style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
          {/* A-share manual override */}
          {wizMarket === 'cn' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <div className="qp-seg">
                  <button type="button" id="tab-cn-qmt" className={`qp-seg-btn ${cnChannel === 'qmt' ? 'active' : ''}`} onClick={() => setCnChannel('qmt')}>
                    官方 QMT
                  </button>
                  <button type="button" id="tab-cn-win32" className={`qp-seg-btn ${cnChannel === 'native_win32' ? 'active' : ''}`} onClick={() => setCnChannel('native_win32')}>
                    同花顺原生
                  </button>
                  <button type="button" id="tab-cn-gateway" className={`qp-seg-btn ${cnChannel === 'direct_api' ? 'active' : ''}`} onClick={() => setCnChannel('direct_api')}>
                    远程网关 (Win &amp; Mac)
                  </button>
                </div>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                  <input
                    className="qp-input"
                    style={{ width: 170, height: 30, fontSize: 12 }}
                    value={customCNBroker}
                    onChange={(e) => setCustomCNBroker(e.target.value)}
                    placeholder="手输其它券商名"
                  />
                  <button type="button" id="btn-rescan-env" className="qp-btn qp-btn-sm" disabled={scanningEnv} onClick={handleRescanLocalEnv}>
                    {scanningEnv ? '扫描中...' : '🔄 重新扫描本机'}
                  </button>
                </div>
              </div>

              {cnChannel === 'qmt' && (
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'flex-end' }}>
                  <div style={{ flex: 1, minWidth: 160 }}>
                    <label style={{ display: 'block', fontSize: 12, color: 'var(--text-muted)', marginBottom: 4 }}>资金账号（选填）</label>
                    <input className="qp-input mono" value={cnAccountId} onChange={(e) => setCnAccountId(e.target.value)} placeholder="留空自动识别" />
                  </div>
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
                    指定同花顺免 Python 原生直连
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
          {(wizMarket === 'crypto' || wizMarket === 'us') && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                <a
                  href={
                    wizMarket === 'us'
                      ? 'https://app.alpaca.markets/signup'
                      : cryptoExchange === 'binance'
                        ? 'https://www.binance.com/zh-CN/my/settings/api-management'
                        : 'https://www.okx.com/cn/account/my-api'
                  }
                  target="_blank"
                  rel="noreferrer"
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  去官网创建密钥 ↗
                </a>
                {wizMarket === 'crypto' && (
                  <button type="button" className="qp-btn qp-btn-sm" disabled={fetchingIp} onClick={handleCopyPublicIP}>
                    {fetchingIp ? '获取中...' : '📋 复制本机上网 IP'}
                  </button>
                )}
                {publicIpInfo && <span className="mono" style={{ fontSize: 12, color: 'var(--positive)' }}>{publicIpInfo}</span>}
              </div>
              <div className="qp-grid-2">
                <select
                  className="qp-select"
                  value={wizMarket === 'us' && restMode === 'testnet' ? 'paper' : restMode}
                  onChange={(e) => setRestMode(e.target.value as 'live' | 'testnet' | 'paper')}
                >
                  <option value="live">真钱实盘</option>
                  <option value={wizMarket === 'us' ? 'paper' : 'testnet'}>免费测试盘</option>
                </select>
                <input className="qp-input mono" value={restProxy} onChange={(e) => setRestProxy(e.target.value)} placeholder={scanState?.detectedProxy || '上网代理（留空自动探测）'} />
              </div>
            </div>
          )}

          {/* MT manual EA download */}
          {wizMarket === 'mt' && (
            <div>
              <a
                href={`/api/bridges?id=${mtPlatform === 'mt5' ? 'mt5_ea' : 'mt4_ea'}&download=1`}
                className="qp-btn qp-btn-sm"
                style={{ textDecoration: 'none' }}
              >
                手动下载 {mtPlatform.toUpperCase()} 插件文件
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
                  placeholder={aiForm.hasApiKey ? '已安全保存密钥（留空不改）' : '粘贴 AI 接口密钥（如 sk-...）'}
                />
                <button type="submit" className="qp-btn qp-btn-primary qp-btn-sm">保存 AI</button>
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
