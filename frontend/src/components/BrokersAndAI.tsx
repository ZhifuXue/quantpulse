import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import type {
  AIConfig,
  AIProviderPreset,
  AccountSnapshot,
  BridgeFile,
  BrokerProfile,
  CNBrokerPreset,
  OneClickConnectResponse,
} from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  initialBridges?: BridgeFile[];
  aiConfig: AIConfig;
  aiProviders: AIProviderPreset[];
  uiMode?: 'beginner' | 'pro';
  onBrokersChanged: (b: BrokerProfile[]) => void;
  onAccountConnected?: (acct: AccountSnapshot) => void;
  onAIConfigChanged: (c: AIConfig) => void;
  onNotify: (msg: string) => void;
}

const BROKER_SETUP_GUIDES: Record<string, { badge: string; steps: string[]; cmd?: string }> = {
  paper: {
    badge: '新手第一步 · 免费练手',
    steps: [
      '什么账号钥匙都不用填！软件连的是真实实时行情，花的是虚拟钱，一分真钱都不会扣。',
      '自带 A股 T+1、手续费与滑点模拟，建议先跑几天确认满意，再切去接自己的真钱户。',
    ],
  },
  tencent: {
    badge: 'A股全券商 · 一键自动直连',
    steps: [
      '推荐使用上方「⚡ 30秒极简接入真实账户向导」：支持国投证券（原安信）等全国 100+ 家券商。',
      'Windows 电脑点「一键自动扫描」自动定位 QMT 自带环境（免装 Python/xtquant）；手机 App 或 Mac 点「3秒免客户端实盘同步」直接接通！',
    ],
    cmd: 'python quantpulse_ths_qmt_bridge.py --mode qmt --port 18666 --broker-name "国投证券" --account-id 你的资金账号',
  },
  ths: {
    badge: '全国100+券商 · 含国投/同花顺',
    steps: [
      '推荐使用上方「⚡ 30秒极简接入真实账户向导」：选中您的券商（如国投证券[原安信]），无需手动下载 zip 或敲黑框命令！',
      'Windows 已装同花顺/智远一户通/QMT 点「一键扫描后台直连」；手机 App 或 Mac 点「3秒启用免客户端实盘持仓同步」100% 必通。',
    ],
    cmd: 'python quantpulse_ths_qmt_bridge.py --mode auto --port 18668 --broker-name "国投证券"',
  },
  mt5: {
    badge: '黄金/外汇 · 原生免Python直连',
    steps: [
      '点上方「黄金/外汇」卡片里的「⚡ 一键自动安装插件并原生直连」：软件自动写入并编译 QuantPulse_MT5_Bridge.mq5，纯 Go 原生直连无需安装 Python！',
      '在 MT5 图表拖入插件并点亮顶部绿色 ▶「算法交易」，已内置自动识别黄金后缀（如 XAUUSDm / XAUUSD.pro）。',
    ],
    cmd: 'pip install MetaTrader5 && python quantpulse_mt5_bridge.py --port 18675 --token 你的口令',
  },
  mt4: {
    badge: '黄金/外汇 · 原生免Python直连',
    steps: [
      '点上方「黄金/外汇」选 MT4 →「⚡ 一键自动安装插件并原生直连」：自动将 QuantPulse_MT4_Bridge.mq4 写入 MT4 Experts 目录，纯 Go 原生直连无需 Python！',
      '在 MT4 刷新导航器拖入图表看到右上角微笑小脸 🙂，即可 1 秒连通实时余额与自动下单。',
    ],
    cmd: 'python3 quantpulse_mt4_bridge.py --port 18674 --token 你的口令',
  },
  binance: {
    badge: '炒币 · 自动找代理 + 严禁勾提币',
    steps: [
      '去币安官网「API 管理 → 创建 API」，只勾「读取 + 现货交易」，严禁勾「提现」；上方可直接「一键复制本机出口 IP」填进白名单！',
      '在上方粘贴 API Key & Secret 点「⚡ 一键连接」：软件自动清理空格、自动扫描本机 Clash/v2rayN 代理并自动识别实盘/测试网。',
    ],
  },
  okx: {
    badge: '炒币 · 自动找代理 + 严禁勾提币',
    steps: [
      '去欧易官网「API → 申请 V5 API」，只勾「读取 + 交易」，严禁勾「提币」，记住你自设的 Passphrase。',
      '在上方填入 API Key / Secret / Passphrase 点「⚡ 一键连接」：软件自动发现本地代理并自动识别正式实盘与模拟盘！',
    ],
  },
  alpaca: {
    badge: '美股 · 自动识别模拟/实盘',
    steps: [
      '去 alpaca.markets 免费注册即送 10 万美元 Paper 模拟盘（真钱开 Live Account 后重新生成 Live Keys）。',
      '在上方粘贴 Key ID 与 Secret 点「⚡ 一键连接」：自动匹配 paper / live 环境并自动探测本地代理。',
    ],
  },
};

type WizardMarket = 'cn' | 'mt' | 'crypto' | 'us';

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['安信证券', '国投安信', '智远一户通'],
    featured: true,
    qmtSupported: true,
    thsNameHint: '同花顺委托列表中选【国投证券】（老版本中名为【安信证券】，同一资金账号直接通用）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信', '智远'],
    note: '支持国投/安信 QMT、同花顺/智远一户通 PC 端，或手机 App / Mac 3 秒免客户端实盘同步。',
  },
];

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  cnBrokers,
  initialBridges,
  aiConfig,
  aiProviders,
  uiMode = 'beginner',
  onBrokersChanged,
  onAccountConnected,
  onAIConfigChanged,
  onNotify,
}) => {
  // --- 30-Second One-Click Wizard State ---
  const [wizMarket, setWizMarket] = useState<WizardMarket>('cn');
  const [cnCatalog, setCnCatalog] = useState<CNBrokerPreset[]>(
    cnBrokers && cnBrokers.length > 0 ? cnBrokers : FALLBACK_CN_BROKERS
  );
  const [selectedCNBrand, setSelectedCNBrand] = useState<string>('guotou');
  const [customCNBroker, setCustomCNBroker] = useState<string>('');
  const [cnAccountId, setCnAccountId] = useState<string>('');
  const [cnCash, setCnCash] = useState<number>(100000);
  const [cnHoldSym, setCnHoldSym] = useState<string>('');
  const [cnHoldQty, setCnHoldQty] = useState<string>('');
  const [cnHoldCost, setCnHoldCost] = useState<string>('');
  const [cnWebhook, setCnWebhook] = useState<string>('');

  const [mtPlatform, setMtPlatform] = useState<'mt5' | 'mt4'>('mt5');
  const [mtCash, setMtCash] = useState<number>(10000);

  const [cryptoExchange, setCryptoExchange] = useState<'binance' | 'okx'>('binance');
  const [restMode, setRestMode] = useState<'live' | 'testnet' | 'paper'>('live');
  const [restKey, setRestKey] = useState<string>('');
  const [restSecret, setRestSecret] = useState<string>('');
  const [restPassphrase, setRestPassphrase] = useState<string>('');
  const [restProxy, setRestProxy] = useState<string>('');
  const [publicIpInfo, setPublicIpInfo] = useState<string>('');
  const [fetchingIp, setFetchingIp] = useState<boolean>(false);

  const [wizBusy, setWizBusy] = useState<string>('');
  const [wizResult, setWizResult] = useState<OneClickConnectResponse | null>(null);

  // --- Advanced / Legacy Manual Config State ---
  const [editingBroker, setEditingBroker] = useState<string>('ths');
  const [mode, setMode] = useState('paper');
  const [endpoint, setEndpoint] = useState('');
  const [proxyUrl, setProxyUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [apiSecret, setApiSecret] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [testingId, setTestingId] = useState('');
  const [bridges, setBridges] = useState<BridgeFile[]>(initialBridges || []);

  // --- AI Brain State ---
  const [aiForm, setAiForm] = useState<AIConfig>(aiConfig);
  const [aiKeyInput, setAiKeyInput] = useState('');
  const [aiTesting, setAiTesting] = useState(false);
  const [aiTestOut, setAiTestOut] = useState<string>('');

  useEffect(() => {
    setAiForm(aiConfig);
  }, [aiConfig]);

  useEffect(() => {
    if (cnBrokers && cnBrokers.length > 0) {
      setCnCatalog(cnBrokers);
    } else {
      api.getCNBrokerCatalog().then((r) => {
        if (r.brokers && r.brokers.length > 0) setCnCatalog(r.brokers);
      }).catch(() => {});
    }
  }, [cnBrokers]);

  useEffect(() => {
    if (initialBridges && initialBridges.length > 0) {
      setBridges(initialBridges);
    } else {
      api.getBridges().then((r) => setBridges(r.bridges || [])).catch(() => {});
    }
  }, [initialBridges]);

  useEffect(() => {
    const b = brokers.find((x) => x.id === editingBroker);
    if (b) {
      setMode(b.mode || 'paper');
      setEndpoint(b.endpoint || '');
      setProxyUrl(b.proxyUrl || '');
      setApiKey('');
      setApiSecret('');
      setPassphrase('');
    }
  }, [editingBroker, brokers]);

  const activeCNPreset = useMemo(() => {
    const q = customCNBroker.trim();
    if (q) {
      const hit = cnCatalog.find(
        (b) =>
          b.name.includes(q) ||
          b.shortName.includes(q) ||
          b.aliases.some((a) => a.toLowerCase().includes(q.toLowerCase()) || q.toLowerCase().includes(a.toLowerCase()))
      );
      if (hit) return hit;
      return {
        id: 'custom_cn',
        name: q,
        shortName: q,
        aliases: [],
        qmtSupported: true,
        thsNameHint: `在同花顺或券商电脑端登录【${q}】，或直接点右侧「3秒启用免客户端实盘同步」`,
        qmtKeywords: [q],
        tdxKeywords: [q],
        note: `已为【${q}】启用全国通用方案：支持 Windows 自动扫描或手机/Mac 3秒免客户端实盘同步。`,
      };
    }
    return cnCatalog.find((b) => b.id === selectedCNBrand) || cnCatalog[0];
  }, [cnCatalog, selectedCNBrand, customCNBroker]);

  const featuredCNBrokers = useMemo(
    () => cnCatalog.filter((b) => b.featured).slice(0, 12),
    [cnCatalog]
  );

  // Smart multi-line paste: if user pastes 2 lines (Key \n Secret), auto-split cleanly!
  const handleSmartKeyChange = (val: string) => {
    const lines = val
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (lines.length >= 2 && !restSecret) {
      setRestKey(lines[0]);
      setRestSecret(lines[1]);
      if (lines.length >= 3 && cryptoExchange === 'okx' && !restPassphrase) {
        setRestPassphrase(lines[2]);
      }
      onNotify('已智能识别并自动拆分 API Key 与 Secret！');
      return;
    }
    setRestKey(val);
  };

  const runOneClick = async (
    busyTag: string,
    payload: Parameters<typeof api.oneClickConnectBroker>[0]
  ) => {
    setWizBusy(busyTag);
    setWizResult(null);
    try {
      const res = await api.oneClickConnectBroker(payload);
      setWizResult(res);
      if (res.brokers) onBrokersChanged(res.brokers);
      if (res.account && onAccountConnected) onAccountConnected(res.account);
      onNotify(res.message);
      if (res.connected && (payload.brokerId === 'binance' || payload.brokerId === 'okx' || payload.brokerId === 'alpaca')) {
        setRestKey('');
        setRestSecret('');
        setRestPassphrase('');
      }
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      onNotify(`连接失败：${msg}`);
    } finally {
      setWizBusy('');
    }
  };

  const handleFetchPublicIP = async () => {
    setFetchingIp(true);
    try {
      const res = await api.getPublicExitIP(restProxy);
      if (res.ok && res.ip) {
        setPublicIpInfo(res.ip + (res.proxyUsed ? `（经由自动识别代理 ${res.proxyUsed}）` : '（直连出口）'));
        if (res.proxyUsed && !restProxy) setRestProxy(res.proxyUsed);
        navigator.clipboard?.writeText(res.ip).catch(() => {});
        onNotify(`已复制本机公网出口 IP：${res.ip}，可直接粘入交易所 IP 白名单！`);
      } else {
        setPublicIpInfo(res.error || '未能获取公网 IP，请先开启本地代理软件后再试');
        onNotify(res.error || '未能获取公网 IP');
      }
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setFetchingIp(false);
    }
  };

  const handleTestBroker = async (id: string) => {
    setTestingId(id);
    try {
      const res = await api.testBroker(id);
      onBrokersChanged(brokers.map((b) => (b.id === id ? res.broker : b)));
      onNotify(res.ok ? res.message : `测速提示：${res.message}`);
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setTestingId('');
    }
  };

  const handleSaveBroker = async () => {
    try {
      const res = await api.configureBroker({
        id: editingBroker,
        enabled: true,
        mode,
        endpoint,
        proxyUrl,
        apiKey: apiKey || undefined,
        apiSecret: apiSecret || undefined,
        passphrase: passphrase || undefined,
      });
      onBrokersChanged(res.brokers);
      setApiKey('');
      setApiSecret('');
      setPassphrase('');
      onNotify(`接口 ${res.broker.name} 配置已加密保存至本地 AES-256-GCM 保险库`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleSaveAI = async () => {
    try {
      const res = await api.saveAIConfig({
        ...aiForm,
        enabled: aiForm.mode !== 'off',
        apiKey: aiKeyInput || undefined,
      });
      onAIConfigChanged(res.config);
      setAiKeyInput('');
      onNotify(`AI 交易大脑配置已保存 (${res.config.provider} / ${res.config.model} · 模式: ${res.config.mode})`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    setAiTestOut('');
    try {
      const res = await api.testAI('sh600519');
      setAiTestOut(JSON.stringify({ ok: res.ok, decision: res.decision, quantBaseline: res.quantSignal, error: res.error }, null, 2));
      onNotify(res.ok ? 'AI 量化决策链路测试成功' : `AI 已安全降级回退：${res.error || '当前处于关闭态'}`);
    } catch (e: unknown) {
      setAiTestOut(String(e));
    } finally {
      setAiTesting(false);
    }
  };

  const activeBrokerObj = brokers.find((b) => b.id === editingBroker);
  const activeGuide = BROKER_SETUP_GUIDES[editingBroker] || BROKER_SETUP_GUIDES.paper;
  const activePreset = aiProviders.find((p) => p.id === aiForm.provider);

  const buildCNHoldings = () => {
    const sym = cnHoldSym.trim();
    const qty = Number(cnHoldQty);
    const cost = Number(cnHoldCost);
    if (sym && qty > 0) {
      return [{ symbol: sym, quantity: qty, avgCost: cost > 0 ? cost : 10 }];
    }
    return [];
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* ==================== 30-SECOND ONE-CLICK REAL ACCOUNT WIZARD ==================== */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '18px 20px' }}>
        <div className="qp-card-header" style={{ marginBottom: 14 }}>
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <h2 className="qp-card-title" style={{ fontSize: 17 }}>⚡ 30 秒极简接入真实账户（全市场免折腾）</h2>
              <span className="qp-tag green">支持国投证券等全国100+券商</span>
              <span className="qp-tag blue">告别黑框命令行 · 本地加密</span>
            </div>
            <div className="qp-card-sub" style={{ marginTop: 3 }}>
              不用手填端口、不用背命令、不用自己找代理！选你的市场，点一下按钮让软件全自动帮你接好。
            </div>
          </div>
          <a
            href="https://zhifuxue.github.io/quantpulse/#accounts"
            target="_blank"
            rel="noreferrer"
            className="qp-btn qp-btn-sm"
            style={{ textDecoration: 'none', whiteSpace: 'nowrap' }}
          >
            官网小白图文教程 ↗
          </a>
        </div>

        {/* 4 Market Selector Cards */}
        <div className="qp-grid-4" style={{ marginBottom: 14 }}>
          {[
            { id: 'cn' as const, title: '🇨🇳 A 股全券商', sub: '国投(原安信)/东财/华泰/中信等100+家 · 免翻墙' },
            { id: 'mt' as const, title: '🥇 黄金 / 外汇', sub: 'MT5 / MT4 原生免Python直连 · 自动适配后缀' },
            { id: 'crypto' as const, title: '₿ 比特币 / 炒币', sub: '币安 / 欧易 · 自动找本地代理 + 查出口IP' },
            { id: 'us' as const, title: '🇺🇸 美股直连', sub: 'Alpaca 零佣金 · 自动识别模拟/真钱' },
          ].map((item) => {
            const active = wizMarket === item.id;
            return (
              <button
                key={item.id}
                type="button"
                id={`wiz-market-${item.id}`}
                onClick={() => {
                  setWizMarket(item.id);
                  setWizResult(null);
                  if (item.id === 'us') setRestMode('paper');
                  if (item.id === 'crypto') setRestMode('live');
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
                <div style={{ fontWeight: 700, fontSize: 13.5, marginBottom: 3 }}>{item.title}</div>
                <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>{item.sub}</div>
              </button>
            );
          })}
        </div>

        {/* --- MARKET 1: CHINA A-SHARES (GUOTOU + 100+ BROKERS) --- */}
        {wizMarket === 'cn' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '12px 14px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                <strong style={{ fontSize: 13 }}>第 1 步：点选或输入您的 A 股券商（全国 100+ 家全部支持）</strong>
                <input
                  className="qp-input"
                  style={{ width: 240, height: 32, fontSize: 12 }}
                  value={customCNBroker}
                  onChange={(e) => setCustomCNBroker(e.target.value)}
                  placeholder="搜不到？直接输入券商名（如 安信/浙商）"
                />
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {featuredCNBrokers.map((b) => {
                  const selected = !customCNBroker.trim() && selectedCNBrand === b.id;
                  return (
                    <button
                      key={b.id}
                      type="button"
                      className={`qp-btn qp-btn-sm ${selected ? 'qp-btn-primary' : ''}`}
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
              <div style={{ marginTop: 9, fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.55 }}>
                <strong style={{ color: 'var(--text-primary)' }}>已匹配【{activeCNPreset.name}】：</strong>
                {activeCNPreset.note}（{activeCNPreset.thsNameHint}）
              </div>
            </div>

            <div className="qp-grid-2">
              {/* Path A: Windows PC Silent Auto-Scan */}
              <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '14px 16px', display: 'flex', flexDirection: 'column', gap: 9 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <strong style={{ fontSize: 13.5 }}>方式 A · Windows 电脑全自动下单</strong>
                  <span className="qp-tag blue">免敲命令 · 后台静默</span>
                </div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                  电脑已登录【{activeCNPreset.shortName}】QMT、智远一户通或同花顺客户端？点下方按钮，软件自动扫描路径并调用 QMT 内置环境在后台静默接通，绝不弹黑框！
                </div>
                <input
                  className="qp-input mono"
                  style={{ height: 34, fontSize: 12 }}
                  value={cnAccountId}
                  onChange={(e) => setCnAccountId(e.target.value)}
                  placeholder="可选：如使用 QMT 填资金账号（用同花顺/自动扫描可留空）"
                />
                <button
                  type="button"
                  id="btn-cn-auto-connect"
                  className="qp-btn qp-btn-primary"
                  disabled={wizBusy !== ''}
                  onClick={() =>
                    runOneClick('cn_pc', {
                      brokerId: 'ths',
                      brokerBrand: activeCNPreset.name,
                      connectStyle: 'auto_pc',
                      accountId: cnAccountId,
                    })
                  }
                >
                  {wizBusy === 'cn_pc' ? '正在自动扫描本机并拉起通道...' : `⚡ 一键自动扫描并连接【${activeCNPreset.shortName}】`}
                </button>
              </div>

              {/* Path B: 3-Second Zero-Client Real-Account Sync (Works for EVERY broker on Phone App / Mac / Win!) */}
              <div style={{ background: 'var(--bg-canvas)', border: '1.5px solid var(--accent-border)', borderRadius: 11, padding: '14px 16px', display: 'flex', flexDirection: 'column', gap: 9 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <strong style={{ fontSize: 13.5 }}>方式 B · 手机 App / Mac 免客户端 3 秒必通</strong>
                  <span className="qp-tag green">100% 券商零门槛</span>
                </div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                  不管你是用<strong>国投安信手机 App、苹果 Mac 还是冷门中小券商</strong>，填一下真实可用资金即可 3 秒建立独立 T+1 实盘同步账本（彻底隔离模拟盘，可配手机微信/钉钉/飞书提醒）！
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '0.78fr 1.22fr', gap: 6 }}>
                  <input
                    className="qp-input num"
                    type="number"
                    style={{ height: 34, fontSize: 12 }}
                    value={cnCash}
                    onChange={(e) => setCnCash(Number(e.target.value))}
                    placeholder="真实可用资金 (元)"
                  />
                  <input
                    className="qp-input"
                    style={{ height: 34, fontSize: 12 }}
                    value={cnWebhook}
                    onChange={(e) => setCnWebhook(e.target.value)}
                    placeholder="推送 Webhook (可选 · 企微/钉钉/飞书)"
                  />
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1.55fr 0.72fr 0.73fr', gap: 6 }}>
                  <input
                    className="qp-input mono"
                    style={{ height: 32, fontSize: 11.5 }}
                    value={cnHoldSym}
                    onChange={(e) => setCnHoldSym(e.target.value)}
                    placeholder="已有持仓代码 (如 sh510300)"
                  />
                  <input
                    className="qp-input num"
                    type="number"
                    style={{ height: 32, fontSize: 11.5 }}
                    value={cnHoldQty}
                    onChange={(e) => setCnHoldQty(e.target.value)}
                    placeholder="持股数"
                  />
                  <input
                    className="qp-input num"
                    type="number"
                    style={{ height: 32, fontSize: 11.5 }}
                    value={cnHoldCost}
                    onChange={(e) => setCnHoldCost(e.target.value)}
                    placeholder="成本价"
                  />
                </div>
                <button
                  type="button"
                  id="btn-cn-live-sync"
                  className="qp-btn qp-btn-primary"
                  disabled={wizBusy !== ''}
                  onClick={() =>
                    runOneClick('cn_sync', {
                      brokerId: 'ths',
                      brokerBrand: activeCNPreset.name,
                      connectStyle: 'live_sync',
                      initialCash: cnCash,
                      holdings: buildCNHoldings(),
                      webhookUrl: cnWebhook,
                    })
                  }
                >
                  {wizBusy === 'cn_sync' ? '正在初始化独立实盘账本...' : `⚡ 3秒启用【${activeCNPreset.shortName}】免客户端实盘同步`}
                </button>
              </div>
            </div>
          </div>
        )}

        {/* --- MARKET 2: MT5 / MT4 ZERO-PYTHON NATIVE IPC --- */}
        {wizMarket === 'mt' && (
          <div className="qp-grid-2">
            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '14px 16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong style={{ fontSize: 13.5 }}>原生免 Python 直连（软件自动装插件）</strong>
                <div className="qp-seg">
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt5' ? 'active' : ''}`} onClick={() => setMtPlatform('mt5')}>MT5 (推荐)</button>
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt4' ? 'active' : ''}`} onClick={() => setMtPlatform('mt4')}>MT4</button>
                </div>
              </div>
              <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.55 }}>
                QuantPulse 内置纯 Go 原生直连引擎，<strong>彻底告别 Python 和黑框</strong>！点下方按钮自动把 <code>{mtPlatform === 'mt5' ? 'QuantPulse_MT5_Bridge.mq5' : 'QuantPulse_MT4_Bridge.mq4'}</code> 安装到您电脑的 {mtPlatform.toUpperCase()} 插件目录并尝试自动编译，且自动识别 <code>XAUUSDm / XAUUSD.pro</code> 等黄金后缀。
              </div>
              <button
                type="button"
                id="btn-mt-oneclick"
                className="qp-btn qp-btn-primary"
                disabled={wizBusy !== ''}
                onClick={() =>
                  runOneClick('mt_native', {
                    brokerId: mtPlatform,
                    connectStyle: 'native_mt',
                  })
                }
              >
                {wizBusy === 'mt_native' ? '正在安装插件并探测原生通道...' : `⚡ 一键自动安装 ${mtPlatform.toUpperCase()} 插件并免 Python 直连`}
              </button>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '14px 16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong style={{ fontSize: 13.5 }}>手机 MT4/MT5 用户 · 3 秒免插件实盘同步</strong>
                <span className="qp-tag green">手机炒黄金也可用</span>
              </div>
              <div style={{ fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.55 }}>
                平时只用手机 MT4/MT5 下单？填入您的真实美元余额，3 秒建立独立的外汇/黄金实盘同步账本，实时推送策略买卖点。
              </div>
              <input
                className="qp-input num"
                type="number"
                style={{ height: 34, fontSize: 12 }}
                value={mtCash}
                onChange={(e) => setMtCash(Number(e.target.value))}
                placeholder="真实账户余额 (USD)"
              />
              <button
                type="button"
                className="qp-btn"
                disabled={wizBusy !== ''}
                onClick={() =>
                  runOneClick('mt_sync', {
                    brokerId: mtPlatform,
                    connectStyle: 'live_sync',
                    initialCash: mtCash,
                  })
                }
              >
                {wizBusy === 'mt_sync' ? '正在启用...' : `⚡ 3秒启用 ${mtPlatform.toUpperCase()} 免插件实盘同步`}
              </button>
            </div>
          </div>
        )}

        {/* --- MARKET 3 & 4: CRYPTO (BINANCE / OKX) & US STOCKS (ALPACA) --- */}
        {(wizMarket === 'crypto' || wizMarket === 'us') && (
          <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '14px 16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <strong style={{ fontSize: 13.5 }}>
                  {wizMarket === 'crypto' ? '粘贴交易所钥匙，软件自动找代理 + 自动认实盘/测试网' : '粘贴 Alpaca 钥匙，自动找代理 + 自动认模拟/真钱'}
                </strong>
                {wizMarket === 'crypto' && (
                  <div className="qp-seg">
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'binance' ? 'active' : ''}`} onClick={() => setCryptoExchange('binance')}>币安 Binance</button>
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'okx' ? 'active' : ''}`} onClick={() => setCryptoExchange('okx')}>欧易 OKX</button>
                  </div>
                )}
              </div>
              {wizMarket === 'crypto' && (
                <button type="button" className="qp-btn qp-btn-sm" disabled={fetchingIp} onClick={handleFetchPublicIP}>
                  {fetchingIp ? '查询出口 IP 中...' : '📋 一键复制本机出口 IP（绑白名单用）'}
                </button>
              )}
            </div>

            {publicIpInfo && wizMarket === 'crypto' && (
              <div style={{ fontSize: 12, color: 'var(--emerald)', fontWeight: 600 }}>
                当前出口 IP：{publicIpInfo}
              </div>
            )}

            <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
              {wizMarket === 'crypto'
                ? '🛡️ 安全铁律：在交易所建 API Key 时只勾选「读取 + 交易」，严禁勾选「提币」！支持把多行 Key/Secret 一起粘到第一格自动拆分。'
                : '💡 注册 alpaca.markets 免费送 10 万美元美股模拟盘；真钱开 Live Account 后重新生成钥匙粘入即可。'}
            </div>

            <div className="qp-grid-3">
              <input
                className="qp-input mono"
                style={{ height: 36, fontSize: 12 }}
                value={restKey}
                onChange={(e) => handleSmartKeyChange(e.target.value)}
                placeholder={wizMarket === 'us' ? '粘贴 Key ID (APCA-API-KEY-ID)' : '粘贴 API Key（支持多行整段粘贴自动拆分）'}
              />
              <input
                className="qp-input mono"
                type="password"
                style={{ height: 36, fontSize: 12 }}
                value={restSecret}
                onChange={(e) => setRestSecret(e.target.value)}
                placeholder="粘贴 Secret Key"
              />
              {wizMarket === 'crypto' && cryptoExchange === 'okx' ? (
                <input
                  className="qp-input mono"
                  type="password"
                  style={{ height: 36, fontSize: 12 }}
                  value={restPassphrase}
                  onChange={(e) => setRestPassphrase(e.target.value)}
                  placeholder="粘贴 OKX 自设 Passphrase 口令"
                />
              ) : (
                <input
                  className="qp-input mono"
                  style={{ height: 36, fontSize: 12 }}
                  value={restProxy}
                  onChange={(e) => setRestProxy(e.target.value)}
                  placeholder="代理留空即可（软件自动扫描本机 Clash/v2rayN）"
                />
              )}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>优先环境：</span>
                <select
                  className="qp-select"
                  style={{ width: 210, height: 34, fontSize: 12 }}
                  value={restMode}
                  onChange={(e) => setRestMode(e.target.value as 'live' | 'testnet' | 'paper')}
                >
                  <option value="live">真钱实盘 (自动核验)</option>
                  {wizMarket === 'crypto' ? (
                    <option value="testnet">免费测试网 (Testnet)</option>
                  ) : (
                    <option value="paper">免费 10 万美元模拟盘</option>
                  )}
                </select>
                {wizMarket === 'crypto' && cryptoExchange === 'okx' && (
                  <input
                    className="qp-input mono"
                    style={{ width: 220, height: 34, fontSize: 12 }}
                    value={restProxy}
                    onChange={(e) => setRestProxy(e.target.value)}
                    placeholder="代理留空自动探测 (如 127.0.0.1:7890)"
                  />
                )}
              </div>

              <button
                type="button"
                id="btn-rest-oneclick"
                className="qp-btn qp-btn-primary"
                disabled={wizBusy !== '' || !restKey.trim()}
                onClick={() =>
                  runOneClick('rest_api', {
                    brokerId: wizMarket === 'us' ? 'alpaca' : cryptoExchange,
                    connectStyle: 'api_auto',
                    mode: restMode,
                    apiKey: restKey,
                    apiSecret: restSecret,
                    passphrase: restPassphrase || undefined,
                    proxyUrl: restProxy || undefined,
                  })
                }
              >
                {wizBusy === 'rest_api' ? '正在自动探测代理并校验钥匙...' : '⚡ 一键自动找代理 + 自动识别环境并连接'}
              </button>
            </div>
          </div>
        )}

        {/* Unified Connection Feedback Banner */}
        {wizResult && (
          <div
            style={{
              marginTop: 12,
              padding: '12px 14px',
              borderRadius: 10,
              border: `1px solid ${wizResult.connected ? 'var(--emerald)' : 'var(--border-hairline)'}`,
              background: wizResult.connected ? 'rgba(5,150,105,0.08)' : 'var(--bg-canvas)',
              fontSize: 12.5,
              lineHeight: 1.55,
            }}
          >
            <div style={{ fontWeight: 700, color: wizResult.connected ? 'var(--emerald)' : 'var(--text-primary)' }}>
              {wizResult.message}
            </div>
            {wizResult.nextSteps && wizResult.nextSteps.length > 0 && (
              <ul style={{ margin: '6px 0 0 18px', padding: 0, color: 'var(--text-secondary)', fontSize: 12 }}>
                {wizResult.nextSteps.map((s, i) => (
                  <li key={i}>{s}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* ==================== ADVANCED MANUAL CONFIG & OFFLINE BRIDGE EXPORT ==================== */}
      <details open={uiMode === 'pro'}>
        <summary
          style={{
            cursor: 'pointer',
            fontSize: 13,
            fontWeight: 650,
            color: 'var(--text-secondary)',
            padding: '10px 14px',
            background: 'var(--bg-surface)',
            border: '1px solid var(--border-hairline)',
            borderRadius: 11,
            marginBottom: 12,
          }}
        >
          🔧 展开全部 8 大接口状态总览、高级手动参数与桥接脚本离线导出（专业用户按需使用）
        </summary>

        {/* Brokers Grid + Configuration */}
        <div style={{ display: 'grid', gridTemplateColumns: '1.35fr 1fr', gap: 14, alignItems: 'start' }}>
          <div className="qp-card">
            <div className="qp-card-header">
              <div>
                <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>多市场实盘 / 仿真交易接口中心</h2>
                <div className="qp-card-sub">
                  腾讯自选股 &amp; 同花顺（含国投证券等全国100+券商）严格锁定「国内免翻墙直连通道」(Proxy: nil)
                </div>
              </div>
            </div>

            <div className="qp-grid-2">
              {brokers.map((b) => {
                const selected = editingBroker === b.id;
                const displayTitle = b.meta?.brokerLabel ? `${b.meta.brokerLabel} (${b.id})` : b.name.split(' (')[0];
                return (
                  <div
                    key={b.id}
                    onClick={() => setEditingBroker(b.id)}
                    style={{
                      border: `1px solid ${selected ? 'var(--accent)' : 'var(--border-hairline)'}`,
                      background: selected ? 'var(--accent-soft)' : 'var(--bg-canvas)',
                      borderRadius: 11,
                      padding: '12px 14px',
                      cursor: 'pointer',
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 6,
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                      <span style={{ fontWeight: 650, fontSize: 13 }}>{displayTitle}</span>
                      <div style={{ display: 'flex', gap: 4 }}>
                        {b.directChina && <span className="qp-tag green">免翻墙</span>}
                        <span className={`qp-tag ${b.connected ? 'blue' : ''}`}>
                          {b.mode === 'live_sync' ? '实盘同步' : b.connected ? `${b.latencyMs || 1}ms` : b.mode}
                        </span>
                      </div>
                    </div>
                    <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>
                      {b.statusMessage}
                    </div>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 4 }}>
                      <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                        {b.hasApiKey ? `Key: ${b.apiKeyMasked}` : `模式: ${b.mode}`}
                      </span>
                      <button
                        className="qp-btn qp-btn-sm"
                        disabled={testingId === b.id}
                        onClick={(e) => {
                          e.stopPropagation();
                          handleTestBroker(b.id);
                        }}
                      >
                        {testingId === b.id ? '测速中...' : '连通性测速'}
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>

          {/* Selected Broker Config & Official EA / Bridge Export */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div className="qp-card">
              <div className="qp-card-header">
                <div>
                  <h3 className="qp-card-title">手动配置接口：{activeBrokerObj?.name}</h3>
                  <div className="qp-card-sub">所有 API Key / Secret 均使用本地 AES-256-GCM 加密存储，绝不上传云端</div>
                </div>
              </div>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <div
                  style={{
                    background: 'var(--bg-canvas)',
                    border: '1px solid var(--border-hairline)',
                    borderRadius: 9,
                    padding: '10px 12px',
                    fontSize: 12,
                    color: 'var(--text-secondary)',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 5 }}>
                    <strong style={{ color: 'var(--text-primary)' }}>接户要点</strong>
                    <span className="qp-tag blue" style={{ fontSize: 10 }}>{activeGuide.badge}</span>
                  </div>
                  <ol style={{ margin: '0 0 0 16px', padding: 0, lineHeight: 1.55 }}>
                    {activeGuide.steps.map((st, idx) => (
                      <li key={idx}>{st}</li>
                    ))}
                  </ol>
                  {activeGuide.cmd && (
                    <details style={{ marginTop: 7 }}>
                      <summary style={{ cursor: 'pointer', fontSize: 11, color: 'var(--text-muted)' }}>
                        🔧 极客手动命令行（普通用户点上方一键向导即可）
                      </summary>
                      <div style={{ marginTop: 6, display: 'flex', gap: 6, alignItems: 'center' }}>
                        <code
                          className="mono"
                          style={{
                            flex: 1,
                            fontSize: 10.5,
                            padding: '6px 8px',
                            borderRadius: 6,
                            background: 'var(--bg-subtle)',
                            overflowX: 'auto',
                            whiteSpace: 'nowrap',
                            color: 'var(--text-primary)',
                          }}
                        >
                          {activeGuide.cmd}
                        </code>
                        <button
                          type="button"
                          className="qp-btn qp-btn-sm"
                          onClick={() => {
                            navigator.clipboard?.writeText(activeGuide.cmd || '').then(
                              () => onNotify('已复制桥接启动命令'),
                              () => onNotify('复制失败，请手动选中命令复制'),
                            );
                          }}
                        >
                          复制
                        </button>
                      </div>
                    </details>
                  )}
                </div>

                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>运行模式</label>
                  <select
                    className="qp-select"
                    value={mode}
                    onChange={(e) => {
                      const nextMode = e.target.value;
                      setMode(nextMode);
                      if (editingBroker === 'binance') {
                        setEndpoint(nextMode === 'live' ? 'https://api.binance.com' : 'https://testnet.binance.vision');
                      } else if (editingBroker === 'alpaca') {
                        setEndpoint(nextMode === 'live' ? 'https://api.alpaca.markets' : 'https://paper-api.alpaca.markets');
                      } else if (editingBroker === 'okx' && !endpoint) {
                        setEndpoint('https://www.okx.com');
                      } else if (nextMode === 'bridge' && !endpoint) {
                        const bridgeDefaults: Record<string, string> = {
                          tencent: 'http://127.0.0.1:18666',
                          ths: 'http://127.0.0.1:18668',
                          mt4: 'http://127.0.0.1:18674',
                          mt5: 'http://127.0.0.1:18675',
                        };
                        if (bridgeDefaults[editingBroker]) setEndpoint(bridgeDefaults[editingBroker]);
                      }
                    }}
                  >
                    <option value="paper">托管仿真模拟盘 (Paper · 真实行情+零风险验证)</option>
                    <option value="live_sync">免客户端实盘持仓同步 (Live Sync · 100%券商适用)</option>
                    <option value="bridge">本地实盘桥接 / MT原生通道 (Bridge)</option>
                    <option value="testnet">交易所官方 Testnet / Demo 测试网</option>
                    <option value="live">实盘生产交易 (Live · 经过硬风控守护)</option>
                  </select>
                </div>

                {editingBroker !== 'paper' && (
                  <>
                    <div>
                      <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>接口地址 / 本地桥接 Endpoint</label>
                      <input className="qp-input mono" value={endpoint} onChange={(e) => setEndpoint(e.target.value)} placeholder="http://127.0.0.1:18675 或 https://api.binance.com" />
                    </div>

                    {!activeBrokerObj?.directChina && (
                      <div>
                        <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>可选代理地址 (仅海外接口生效，不影响腾讯/同花顺直连)</label>
                        <input className="qp-input mono" value={proxyUrl} onChange={(e) => setProxyUrl(e.target.value)} placeholder="http://127.0.0.1:7890 (留空则直连)" />
                      </div>
                    )}

                    <div>
                      <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                        API Key / 本地桥接 Token {activeBrokerObj?.hasApiKey ? `(已保存 ${activeBrokerObj.apiKeyMasked})` : ''}
                      </label>
                      <input className="qp-input mono" type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="留空保持不变，输入新密钥立即覆盖加密" />
                    </div>

                    {(editingBroker === 'binance' || editingBroker === 'okx' || editingBroker === 'alpaca') && (
                      <div>
                        <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
                          API Secret {activeBrokerObj?.hasSecret ? '(已加密保存)' : ''}
                        </label>
                        <input className="qp-input mono" type="password" value={apiSecret} onChange={(e) => setApiSecret(e.target.value)} placeholder="输入 Secret Key" />
                      </div>
                    )}

                    {editingBroker === 'okx' && (
                      <div>
                        <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>OKX Passphrase</label>
                        <input className="qp-input mono" type="password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} placeholder="输入 OKX API 口令" />
                      </div>
                    )}
                  </>
                )}

                <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
                  <button className="qp-btn qp-btn-primary" style={{ flex: 1 }} onClick={handleSaveBroker}>
                    加密保存配置
                  </button>
                  <button className="qp-btn" onClick={() => handleTestBroker(editingBroker)}>
                    立即测试连通
                  </button>
                </div>
              </div>
            </div>

            {/* Ready-to-Download Official EA & Domestic Broker Bridges */}
            <div className="qp-card">
              <div className="qp-card-header">
                <div>
                  <h3 className="qp-card-title">官方实盘桥接插件 &amp; EA 离线导出</h3>
                  <div className="qp-card-sub">已内置于客户端，上方一键向导会自动提取，亦可手动导出</div>
                </div>
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {bridges.map((br) => (
                  <div
                    key={br.id}
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      gap: 10,
                      padding: '9px 11px',
                      borderRadius: 8,
                      border: '1px solid var(--border-hairline)',
                      background: 'var(--bg-canvas)',
                    }}
                  >
                    <div>
                      <div className="mono" style={{ fontWeight: 650, fontSize: 12.2 }}>{br.filename}</div>
                      <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>{br.description}</div>
                    </div>
                    <a
                      className="qp-btn qp-btn-sm"
                      style={{ textDecoration: 'none' }}
                      href={`/api/bridges?id=${encodeURIComponent(br.id)}&download=1`}
                      download={br.filename}
                    >
                      下载
                    </a>
                  </div>
                ))}
              </div>
            </div>
          </div>
        </div>
      </details>

      {/* Universal Optional AI Decision Brain */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>通用 AI 交易决策大脑（完全可选 · 支持全球 12 大主流模型与本地 Ollama）</h2>
            <div className="qp-card-sub">
              可随时关闭运行纯数学量化，或开启「副驾风控共振 / AI 全权决策」；即使 AI 断网或超时也自动无缝降级，绝不中断交易，所有决策仍受本地硬风控约束
            </div>
          </div>
          <span className={`qp-tag ${aiForm.mode !== 'off' ? 'blue' : ''}`}>
            当前模式：{aiForm.mode === 'off' ? '已关闭 (纯量化)' : aiForm.mode === 'advisory' ? '辅助研判' : aiForm.mode === 'copilot' ? '副驾共振' : 'AI全托管'}
          </span>
        </div>

        <div className="qp-grid-3" style={{ marginBottom: 12 }}>
          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>AI 介入模式 (可选)</label>
            <select
              className="qp-select"
              value={aiForm.mode}
              onChange={(e) => setAiForm({ ...aiForm, mode: e.target.value as AIConfig['mode'], enabled: e.target.value !== 'off' })}
            >
              <option value="off">关闭 — 100% 纯数学量化策略独立运行</option>
              <option value="advisory">仅辅助建议 — 记录 AI 研判理由但不改单</option>
              <option value="copilot">副驾共振 (推荐) — AI 否决高危买点并微调仓位倍数</option>
              <option value="full_ai">AI 全权决策 — AI 直接输出买卖/止损/止盈 (硬风控兜底)</option>
            </select>
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>AI 服务商（前5个免翻墙直连）</label>
            <select
              className="qp-select"
              value={aiForm.provider}
              onChange={(e) => {
                const pr = aiProviders.find((p) => p.id === e.target.value);
                if (pr) {
                  setAiForm({
                    ...aiForm,
                    provider: pr.id,
                    model: pr.defaultModel,
                    baseUrl: pr.baseUrl,
                    directChina: pr.directChina,
                  });
                }
              }}
            >
              {aiProviders.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
            </select>
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>模型名称 (支持手动输入任意模型 ID)</label>
            <input
              className="qp-input mono"
              list="ai-model-suggestions"
              value={aiForm.model}
              onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
            />
            <datalist id="ai-model-suggestions">
              {(activePreset?.models || []).map((m) => <option key={m} value={m} />)}
            </datalist>
          </div>
        </div>

        <div className="qp-grid-3" style={{ marginBottom: 12 }}>
          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>API Base URL</label>
            <input className="qp-input mono" value={aiForm.baseUrl} onChange={(e) => setAiForm({ ...aiForm, baseUrl: e.target.value })} />
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
              AI API Key {aiConfig.hasApiKey ? `(已加密保存 ${aiConfig.apiKeyMasked})` : '(本地 Ollama 无需填写)'}
            </label>
            <input
              className="qp-input mono"
              type="password"
              value={aiKeyInput}
              onChange={(e) => setAiKeyInput(e.target.value)}
              placeholder="sk-...（仅加密存储于本机 ~/.quantpulse/vault.enc）"
            />
          </div>

          <div>
            <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>
              最低执行置信度阈值 ({Math.round((aiForm.minConfidence || 0.65) * 100)}%)
            </label>
            <input
              className="qp-input num"
              type="number"
              min={0.3}
              max={0.95}
              step={0.05}
              value={aiForm.minConfidence}
              onChange={(e) => setAiForm({ ...aiForm, minConfidence: Number(e.target.value) })}
            />
          </div>
        </div>

        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
            {activePreset?.note || '兼容所有 OpenAI / Anthropic 标准接口'}
          </span>
          <div style={{ display: 'flex', gap: 8 }}>
            <button className="qp-btn" disabled={aiTesting} onClick={handleTestAI}>
              {aiTesting ? '调用推理中...' : '测试 AI 结构化决策'}
            </button>
            <button className="qp-btn qp-btn-primary" onClick={handleSaveAI}>保存 AI 大脑配置</button>
          </div>
        </div>

        {aiTestOut && (
          <pre
            className="mono"
            style={{
              marginTop: 12,
              padding: 12,
              borderRadius: 9,
              background: 'var(--bg-subtle)',
              fontSize: 11.5,
              overflowX: 'auto',
              maxHeight: 220,
            }}
          >
            {aiTestOut}
          </pre>
        )}
      </div>
    </div>
  );
};
