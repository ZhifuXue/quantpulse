import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../lib/api';
import { formatBrokerMode, formatBrokerShortName, formatMoney, formatPrice } from '../lib/plainText';
import type {
  AIConfig,
  AIProviderPreset,
  AccountSnapshot,
  BridgeFile,
  BrokerProfile,
  CNBrokerPreset,
  LocalEnvScanResult,
  OneClickConnectResponse,
  Position,
  Quote,
  SearchResult,
  WatchlistItem,
} from '../types/quant';

interface Props {
  brokers: BrokerProfile[];
  cnBrokers?: CNBrokerPreset[];
  initialBridges?: BridgeFile[];
  envScan?: LocalEnvScanResult;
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

interface HoldingDraftRow {
  symbol: string;
  name: string;
  quantity: string;
  avgCost: string;
  livePrice?: number;
}

const QUICK_CN_STOCKS = [
  { symbol: 'sh510300', name: '沪深300ETF', defaultQty: '2000' },
  { symbol: 'sh600519', name: '贵州茅台', defaultQty: '100' },
  { symbol: 'sz300750', name: '宁德时代', defaultQty: '200' },
  { symbol: 'sz000001', name: '平安银行', defaultQty: '1000' },
  { symbol: 'sh600036', name: '招商银行', defaultQty: '500' },
  { symbol: 'sz002594', name: '比亚迪', defaultQty: '200' },
];

const FALLBACK_CN_BROKERS: CNBrokerPreset[] = [
  {
    id: 'guotou',
    name: '国投证券（原安信证券）',
    shortName: '国投证券',
    aliases: ['安信证券', '国投安信'],
    featured: true,
    qmtSupported: true,
    thsNameHint: '同花顺列表选【国投证券】（老版本叫【安信证券】，同一个账号直接登）',
    qmtKeywords: ['国投', '安信'],
    tdxKeywords: ['国投', '安信'],
    note: '无需下载任何电脑端，填一下资金和持仓 3 秒建好实仓；想电脑自动下单也可直接用免费同花顺电脑版登录国投证券。',
  },
];

export const BrokersAndAI: React.FC<Props> = ({
  brokers,
  cnBrokers,
  initialBridges,
  envScan,
  liveSyncPortfolios,
  quotes = [],
  watchlist = [],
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
  const savedThs = liveSyncPortfolios?.ths;
  const [wizMarket, setWizMarket] = useState<WizardMarket>('cn');
  const [cnCatalog, setCnCatalog] = useState<CNBrokerPreset[]>(
    cnBrokers && cnBrokers.length > 0 ? cnBrokers : FALLBACK_CN_BROKERS
  );
  const [selectedCNBrand, setSelectedCNBrand] = useState<string>('guotou');
  const [customCNBroker, setCustomCNBroker] = useState<string>('');
  const [cnCash, setCnCash] = useState<number>(savedThs?.account ? Math.round(savedThs.account.cash) : 100000);
  const [cnRows, setCnRows] = useState<HoldingDraftRow[]>(() =>
    savedThs?.positions && savedThs.positions.length > 0
      ? savedThs.positions.map((p) => {
          const hitName =
            watchlist.find((w) => w.symbol.toLowerCase() === p.symbol.toLowerCase())?.name ||
            QUICK_CN_STOCKS.find((s) => s.symbol.toLowerCase() === p.symbol.toLowerCase())?.name ||
            p.symbol;
          return {
            symbol: p.symbol,
            name: hitName,
            quantity: String(p.quantity),
            avgCost: p.avgCost > 0 ? String(Number(p.avgCost.toFixed(3))) : '',
            livePrice: p.currentPrice > 0 ? p.currentPrice : undefined,
          };
        })
      : [{ symbol: '', name: '', quantity: '', avgCost: '' }]
  );
  const [cnWebhook, setCnWebhook] = useState<string>('');
  const [testingWebhook, setTestingWebhook] = useState(false);
  const [cnAccountId, setCnAccountId] = useState<string>('');

  // Smart multi-line paste drawer state
  const [showSmartPaste, setShowSmartPaste] = useState(false);
  const [pasteText, setPasteText] = useState('');
  const [parsingPaste, setParsingPaste] = useState(false);

  // Per-row live stock search autocomplete
  const [activeSearchRow, setActiveSearchRow] = useState<number>(-1);
  const [rowSearchHits, setRowSearchHits] = useState<SearchResult[]>([]);

  const [mtPlatform, setMtPlatform] = useState<'mt5' | 'mt4'>('mt5');
  const [mtCash, setMtCash] = useState<number>(10000);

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

  const quoteMap = useMemo(
    () => new Map(quotes.map((q) => [q.symbol.toLowerCase(), q])),
    [quotes]
  );

  useEffect(() => {
    setAiForm(aiConfig);
  }, [aiConfig]);

  useEffect(() => {
    if (cnBrokers && cnBrokers.length > 0) setCnCatalog(cnBrokers);
  }, [cnBrokers]);

  useEffect(() => {
    if (initialBridges && initialBridges.length > 0) setBridges(initialBridges);
  }, [initialBridges]);

  // Auto-fill detected proxy if present
  useEffect(() => {
    if (envScan?.detectedProxy && !restProxy) {
      setRestProxy(envScan.detectedProxy);
    }
  }, [envScan?.detectedProxy]);

  // Live stock autocomplete for whichever holding row the user is typing in
  useEffect(() => {
    if (activeSearchRow < 0 || activeSearchRow >= cnRows.length) {
      setRowSearchHits([]);
      return;
    }
    const q = (cnRows[activeSearchRow]?.symbol || '').trim();
    if (!q || /^(sh|sz|hk|us)\d{5,6}$/i.test(q)) {
      setRowSearchHits([]);
      return;
    }
    // Instant local match from watchlist first (zero flicker!)
    const localHits: SearchResult[] = watchlist
      .filter((w) => w.name.includes(q) || w.symbol.toLowerCase().includes(q.toLowerCase()))
      .slice(0, 5)
      .map((w) => ({
        symbol: w.symbol,
        name: w.name,
        market: w.market,
        source: w.source,
        directChina: w.directChina,
      }));
    if (localHits.length > 0) {
      setRowSearchHits(localHits);
    }
    const t = window.setTimeout(() => {
      api
        .searchSymbols(q)
        .then((res) => {
          if (res.results && res.results.length > 0) {
            setRowSearchHits(res.results.slice(0, 6));
          }
        })
        .catch(() => {});
    }, 180);
    return () => window.clearTimeout(t);
  }, [activeSearchRow, cnRows, watchlist]);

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
        thsNameHint: `如果电脑上没装【${q}】客户端，直接用上面的「免装软件 3 秒建实仓」，或装免费同花顺电脑版登录即可`,
        qmtKeywords: [q],
        tdxKeywords: [q],
        note: `已选中【${q}】：不用下载任何电脑客户端，3 秒就能建好你的真实持仓账本。`,
      };
    }
    return cnCatalog.find((b) => b.id === selectedCNBrand) || cnCatalog[0];
  }, [cnCatalog, selectedCNBrand, customCNBroker]);

  const featuredCNBrokers = useMemo(() => cnCatalog.filter((b) => b.featured).slice(0, 12), [cnCatalog]);

  const connectedRealBrokers = useMemo(
    () => brokers.filter((b) => b.id !== 'paper' && (b.mode === 'live_sync' || (b.connected && b.mode !== 'paper'))),
    [brokers]
  );

  const hasWindowsPCClient =
    (envScan?.qmtDirs?.length || 0) > 0 ||
    (envScan?.xiadanPaths?.length || 0) > 0 ||
    (envScan?.tdxPaths?.length || 0) > 0;

  const hasLocalMT =
    Boolean(envScan?.mt5StateReady || envScan?.mt4StateReady) ||
    (envScan?.mt5ExpertsDirs?.length || 0) > 0 ||
    (envScan?.mt4ExpertsDirs?.length || 0) > 0;

  const handleQuickAddStock = (stock: { symbol: string; name: string; defaultQty: string }) => {
    const livePx = quoteMap.get(stock.symbol.toLowerCase())?.price;
    const costStr = livePx && livePx > 0 ? formatPrice(livePx) : '';
    setCnRows((prev) => {
      // Replace first empty row if available
      const emptyIdx = prev.findIndex((r) => !r.symbol.trim() && !r.quantity.trim());
      const nextRow: HoldingDraftRow = {
        symbol: stock.symbol,
        name: stock.name,
        quantity: stock.defaultQty,
        avgCost: costStr,
        livePrice: livePx,
      };
      if (emptyIdx >= 0) {
        return prev.map((r, i) => (i === emptyIdx ? nextRow : r));
      }
      if (prev.some((r) => r.symbol.toLowerCase() === stock.symbol.toLowerCase())) {
        onNotify(`${stock.name} 已经在列表里啦，直接修改股数和成本价即可`);
        return prev;
      }
      return [...prev, nextRow];
    });
  };

  const handlePickRowSuggestion = (rowIdx: number, hit: SearchResult) => {
    const livePx = quoteMap.get(hit.symbol.toLowerCase())?.price;
    setCnRows((prev) =>
      prev.map((r, i) =>
        i === rowIdx
          ? {
              ...r,
              symbol: hit.symbol,
              name: hit.name,
              quantity: r.quantity || (hit.market === 'CN_STOCK' ? '1000' : '10'),
              avgCost: r.avgCost || (livePx && livePx > 0 ? formatPrice(livePx) : ''),
              livePrice: livePx,
            }
          : r
      )
    );
    setActiveSearchRow(-1);
    setRowSearchHits([]);
  };

  const parseHoldingsLocally = (raw: string) => {
    const lines = raw.split(/\r?\n|；|;/).map((s) => s.trim()).filter(Boolean);
    let detectedCash: number | undefined;
    const rows: HoldingDraftRow[] = [];
    const seen = new Set<string>();
    const knownAliases: Array<{ key: string; symbol: string; name: string }> = [
      ...QUICK_CN_STOCKS.map((s) => ({ key: s.name, symbol: s.symbol, name: s.name })),
      { key: '茅台', symbol: 'sh600519', name: '贵州茅台' },
      { key: '宁德', symbol: 'sz300750', name: '宁德时代' },
      { key: '沪深300', symbol: 'sh510300', name: '沪深300ETF' },
      { key: '中国平安', symbol: 'sh601318', name: '中国平安' },
      { key: '招行', symbol: 'sh600036', name: '招商银行' },
      { key: '平安', symbol: 'sz000001', name: '平安银行' },
      { key: '长江电力', symbol: 'sh600900', name: '长江电力' },
      { key: '五粮液', symbol: 'sz000858', name: '五粮液' },
      { key: '中芯国际', symbol: 'sh688981', name: '中芯国际' },
      { key: '腾讯', symbol: 'hk00700', name: '腾讯控股' },
      ...watchlist.map((w) => ({ key: w.name, symbol: w.symbol, name: w.name })),
    ];
    for (const line of lines) {
      if (/(可用|资金|现金|余额|本金)/.test(line)) {
        const m = line.match(/([0-9]+(?:\.[0-9]+)?)\s*(万|w|W)?/);
        if (m) {
          const val = parseFloat(m[1]) * (m[2] ? 10000 : 1);
          if (val >= 0) detectedCash = val;
        }
        continue;
      }
      let sym = '';
      let name = '';
      const codeMatch = line.match(/(?:^|[^0-9])((?:sh|sz)?[0356]\d{5})(?:[^0-9]|$)/i);
      if (codeMatch) {
        const rawCode = codeMatch[1].toLowerCase();
        sym = /^(sh|sz)/.test(rawCode)
          ? rawCode
          : rawCode.startsWith('6') || rawCode.startsWith('5')
            ? `sh${rawCode}`
            : `sz${rawCode}`;
        const hit = knownAliases.find((a) => a.symbol === sym);
        name = hit?.name || sym;
      } else {
        const hit = knownAliases.find((a) => a.key && line.includes(a.key));
        if (hit) {
          sym = hit.symbol;
          name = hit.name;
        }
      }
      if (!sym || seen.has(sym)) continue;
      // Strip symbol code before scanning numbers
      const stripped = line.replace(codeMatch ? codeMatch[1] : '', ' ').replace(/300ETF/gi, ' ');
      const nums = Array.from(stripped.matchAll(/[0-9]+(?:\.[0-9]+)?/g)).map((m) => parseFloat(m[0]));
      const qty = nums[0] && nums[0] > 0 ? nums[0] : 100;
      const cost = nums[1] && nums[1] > 0 ? nums[1] : 0;
      const livePx = quoteMap.get(sym.toLowerCase())?.price;
      seen.add(sym);
      rows.push({
        symbol: sym,
        name,
        quantity: String(qty),
        avgCost: cost > 0 ? String(Number(cost.toFixed(3))) : livePx ? formatPrice(livePx) : '',
        livePrice: livePx,
      });
    }
    return { detectedCash, rows };
  };

  const handleParseSmartPaste = async () => {
    if (!pasteText.trim()) {
      onNotify('请先在框里粘贴你的持仓文字（例如：贵州茅台 100 1520）');
      return;
    }
    setParsingPaste(true);
    try {
      const res = await api.parseHoldingsText(pasteText);
      if (res.hasCash && typeof res.detectedCash === 'number') {
        setCnCash(res.detectedCash);
      }
      if (res.holdings && res.holdings.length > 0) {
        setCnRows(
          res.holdings.map((h) => ({
            symbol: h.symbol,
            name: h.name || h.symbol,
            quantity: String(h.quantity),
            avgCost: h.avgCost > 0 ? String(Number(h.avgCost.toFixed(3))) : '',
            livePrice: h.currentPrice > 0 ? h.currentPrice : undefined,
          }))
        );
        setShowSmartPaste(false);
        setPasteText('');
      }
      onNotify(res.message);
    } catch {
      // Seamless local fallback when network/proxy blocks secondary API
      const local = parseHoldingsLocally(pasteText);
      if (typeof local.detectedCash === 'number') {
        setCnCash(local.detectedCash);
      }
      if (local.rows.length > 0) {
        setCnRows(local.rows);
        setShowSmartPaste(false);
        setPasteText('');
        onNotify(
          `已瞬间识别 ${local.rows.length} 只股票${typeof local.detectedCash === 'number' ? ` + 可用资金 ¥${local.detectedCash.toLocaleString()}` : ''}，核对后点下方蓝色按钮保存！`
        );
      } else if (typeof local.detectedCash === 'number') {
        onNotify(`已识别可用资金 ¥${local.detectedCash.toLocaleString()}，请检查下方股票名称或 6 位代码`);
      } else {
        onNotify('未能从粘贴文字中识别出股票代码或资金，请按「股票名 股数 成本价」一行一条粘贴');
      }
    } finally {
      setParsingPaste(false);
    }
  };

  const handleTestPhoneAlert = async () => {
    if (!cnWebhook.trim()) {
      onNotify('请先粘贴企业微信、钉钉或飞书群机器人提醒地址');
      return;
    }
    setTestingWebhook(true);
    try {
      const res = await api.testWebhook(cnWebhook.trim(), activeCNPreset.shortName);
      onNotify(res.ok ? res.message || '✅ 测试提醒已发送到你的手机！' : res.error || '发送失败，请检查地址');
    } catch (e: unknown) {
      onNotify(`发送失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setTestingWebhook(false);
    }
  };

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
      setSmartSplitTip('✅ 已自动识别并拆分好你的钥匙和密钥！直接点「一键连接」即可');
      onNotify('已自动帮你拆分交易钥匙和密码！');
      return;
    }
    setSmartSplitTip('');
    setRestKey(val);
  };

  const handleSyncCNPhoneAccount = async () => {
    setWizBusy('cn_sync');
    setWizResult(null);
    try {
      const holdings = cnRows
        .map((r) => ({
          symbol: r.symbol.trim(),
          quantity: Number(r.quantity),
          avgCost: Number(r.avgCost) || 0,
        }))
        .filter((h) => h.symbol !== '' && Number.isFinite(h.quantity) && h.quantity > 0);

      const res = await api.syncLiveHoldings({
        brokerId: 'ths',
        brokerBrand: activeCNPreset.name,
        updateCash: true,
        cash: cnCash,
        replaceAll: true,
        webhookUrl: cnWebhook.trim() || undefined,
        holdings,
      });

      onBrokersChanged(res.brokers);
      if (onAccountConnected) {
        onAccountConnected(res.account, res.positions, res.watchlist);
      }
      setWizResult({
        ok: true,
        connected: true,
        modeUsed: 'live_sync',
        brokerLabel: activeCNPreset.name,
        message: `🎉 已丝滑接通【${activeCNPreset.shortName}】实仓！共同步 ${res.positions.length} 只持仓，总资产 ${formatMoney(res.account.equity)}（盈亏 ${formatMoney(res.account.todayPnl, 'CNY', true)}）。`,
        nextSteps: [
          '点击右侧蓝色按钮回「我的持仓」，立刻查看每只股票的最新价与实时赚亏',
          '以后手机上加减仓，随时点首页「+ 录入/改我的真实持仓」或整段粘贴即可 1 秒同步',
        ],
        broker: res.brokers.find((b) => b.id === 'ths') || brokers[0],
        brokers: res.brokers,
        account: res.account,
      });
      onNotify(`✅ 【${activeCNPreset.shortName}】实仓已同步，首页已更新实时盈亏！`);
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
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
      onNotify(`连接失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setWizBusy('');
    }
  };

  const handleFetchPublicIP = async () => {
    setFetchingIp(true);
    try {
      const res = await api.getPublicExitIP(restProxy);
      if (res.ok && res.ip) {
        setPublicIpInfo(res.ip + (res.proxyUsed ? '（已自动识别本机代理）' : ''));
        if (res.proxyUsed && !restProxy) setRestProxy(res.proxyUsed);
        navigator.clipboard?.writeText(res.ip).catch(() => {});
        onNotify(`已复制你的上网 IP：${res.ip}，直接粘贴进交易所白名单即可！`);
      } else {
        setPublicIpInfo(res.error || '暂时查不到公网 IP，请先打开上网代理后再试');
      }
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setFetchingIp(false);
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
      onNotify('AI 助手设置已加密保存');
    } catch (e: unknown) {
      onNotify(`保存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  const handleTestAI = async () => {
    setAiTesting(true);
    try {
      const res = await api.testAI('sh600519');
      onNotify(res.ok ? '✅ AI 助手连接正常！' : `AI 提示：${res.error || '当前未开启 AI'}`);
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setAiTesting(false);
    }
  };

  const activePreset = aiProviders.find((p) => p.id === aiForm.provider);

  // Estimate live preview equity for user confidence before clicking save
  const draftHoldingsValue = cnRows.reduce((sum, r) => {
    const q = Number(r.quantity);
    if (!Number.isFinite(q) || q <= 0) return sum;
    const px = r.livePrice || quoteMap.get(r.symbol.toLowerCase())?.price || Number(r.avgCost) || 0;
    return sum + q * px;
  }, 0);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Connected Real Accounts Quick Strip */}
      {connectedRealBrokers.length > 0 && (
        <div
          className="qp-card"
          style={{
            padding: '12px 16px',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
            flexWrap: 'wrap',
            background: 'rgba(5, 150, 105, 0.06)',
            borderColor: 'rgba(5, 150, 105, 0.28)',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 13, fontWeight: 700, color: 'var(--emerald)' }}>✅ 已接通的真实账户：</span>
            {connectedRealBrokers.map((rb) => (
              <button
                key={rb.id}
                type="button"
                className="qp-btn qp-btn-sm"
                style={{ borderColor: 'rgba(5, 150, 105, 0.35)' }}
                onClick={() => (onSwitchToAccount ? onSwitchToAccount(rb.id) : onGoHome?.())}
              >
                <span className="qp-dot ok" />
                {formatBrokerShortName(rb.id, brokers)} · 看持仓 →
              </button>
            ))}
          </div>
          <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>随时可在下方补充或切换其它市场账户</span>
        </div>
      )}

      {/* Main Silky 4-Market Real Account Wizard */}
      <div className="qp-card" style={{ borderColor: 'var(--accent-border)', padding: '20px 22px' }}>
        <div className="qp-card-header" style={{ marginBottom: 14 }}>
          <div>
            <h2 className="qp-card-title" style={{ fontSize: 18 }}>⚡ 30 秒丝滑接入你的真实账户</h2>
            <div className="qp-card-sub" style={{ marginTop: 3 }}>
              打开即自动检测本机环境：不用敲命令、不用配端口、支持整段粘贴持仓秒识别。
            </div>
          </div>
          <a
            href="https://zhifuxue.github.io/quantpulse/#accounts"
            target="_blank"
            rel="noreferrer"
            className="qp-btn qp-btn-sm"
            style={{ textDecoration: 'none', whiteSpace: 'nowrap' }}
          >
            看图文教程 ↗
          </a>
        </div>

        {/* 4 Clean Market Tabs */}
        <div className="qp-grid-4" style={{ marginBottom: 14 }}>
          {[
            { id: 'cn' as const, title: '🇨🇳 A 股（全国券商）', sub: '国投证券等100+家 · 支持整段粘贴持仓' },
            { id: 'mt' as const, title: '🥇 黄金 / 外汇', sub: hasLocalMT ? '✨ 已检测到本机 MT 终端' : 'MT5 / MT4 一键装插件直连' },
            { id: 'crypto' as const, title: '₿ 炒币（币安/欧易）', sub: envScan?.detectedProxy ? '✨ 已自动发现本机代理' : '粘贴钥匙自动找代理' },
            { id: 'us' as const, title: '🇺🇸 美股直连', sub: 'Alpaca 免费10万模拟 / 真钱' },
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
                <div style={{ fontWeight: 700, fontSize: 14, marginBottom: 3 }}>{item.title}</div>
                <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.45 }}>{item.sub}</div>
              </button>
            );
          })}
        </div>

        {/* --- MARKET 1: CHINA A-SHARES --- */}
        {wizMarket === 'cn' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            {/* Automatic Environment Radar Pill */}
            <div
              style={{
                padding: '9px 13px',
                borderRadius: 9,
                fontSize: 12.5,
                background: hasWindowsPCClient ? 'rgba(5, 150, 105, 0.08)' : 'var(--bg-canvas)',
                border: `1px solid ${hasWindowsPCClient ? 'rgba(5, 150, 105, 0.3)' : 'var(--border-hairline)'}`,
                color: 'var(--text-secondary)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                flexWrap: 'wrap',
              }}
            >
              <span>
                {hasWindowsPCClient
                  ? '✨ 自动体检惊喜：已在你电脑上发现券商客户端，既可直接用下方「3 秒手机跟单」，也可展开最下方一键电脑全自动下单！'
                  : '✨ 自动体检完成：未检测到本机券商电脑端，已直接为你准备好最省事的「免装软件 · 3 秒手机跟单实仓」，完全不用费劲找客户端！'}
              </span>
            </div>

            {/* Step 1: Pick Broker */}
            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '12px 14px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                <strong style={{ fontSize: 13.5 }}>第 1 步：选一下你用的券商（全国 100+ 家全部支持）</strong>
                <input
                  className="qp-input"
                  style={{ width: 230, height: 32, fontSize: 12 }}
                  value={customCNBroker}
                  onChange={(e) => setCustomCNBroker(e.target.value)}
                  placeholder="搜不到？直接输入券商名（如 安信）"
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
            </div>

            {/* PRIMARY RECOMMENDED PATH: Zero-Client Silky Multi-Holding Sync */}
            <div
              style={{
                background: 'var(--bg-canvas)',
                border: '1.5px solid var(--accent)',
                borderRadius: 12,
                padding: '16px 18px',
                display: 'flex',
                flexDirection: 'column',
                gap: 12,
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <strong style={{ fontSize: 15 }}>
                    🌟 第 2 步：录入【{activeCNPreset.shortName}】资金与持仓（不用装任何券商软件）
                  </strong>
                  <span className="qp-tag green">手机 / Mac / Win 通用</span>
                </div>
                <button
                  type="button"
                  id="btn-toggle-smart-paste"
                  className={`qp-btn qp-btn-sm ${showSmartPaste ? 'qp-btn-primary' : ''}`}
                  onClick={() => setShowSmartPaste((v) => !v)}
                >
                  {showSmartPaste ? '收起整段粘贴' : '📋 整段粘贴一键识别（最省事）'}
                </button>
              </div>

              {/* Silky Smart Multi-Line Paste Box */}
              {showSmartPaste && (
                <div
                  style={{
                    background: 'var(--bg-surface)',
                    border: '1px solid var(--accent-border)',
                    borderRadius: 10,
                    padding: '12px 14px',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 8,
                  }}
                >
                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                    直接把手机国投 App / 同花顺 / 备忘录 / 微信里的持仓文字一整段粘进来，软件自动拆出<strong>可用资金 + 每只股票中文名、股数和成本价</strong>：
                  </div>
                  <textarea
                    id="textarea-smart-paste"
                    className="qp-input"
                    rows={4}
                    style={{ height: 'auto', padding: '8px 10px', fontSize: 12.5, lineHeight: 1.5, resize: 'vertical' }}
                    value={pasteText}
                    onChange={(e) => setPasteText(e.target.value)}
                    placeholder={`直接粘贴，格式随意，例如：\n可用资金 18万\n贵州茅台 100股 成本1520\n510300 2000 3.85\n平安银行 1000 11.20`}
                  />
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      id="btn-run-smart-paste"
                      className="qp-btn qp-btn-sm qp-btn-primary"
                      disabled={parsingPaste}
                      onClick={handleParseSmartPaste}
                    >
                      {parsingPaste ? '正在智能识别并拉最新股价...' : '✨ 一键智能识别并填入下方'}
                    </button>
                    <button
                      type="button"
                      className="qp-btn qp-btn-sm"
                      onClick={() =>
                        setPasteText('可用资金 18万\n沪深300ETF 2000 3.85\n平安银行 1000 11.20')
                      }
                    >
                      填入示例体验一下
                    </button>
                  </div>
                </div>
              )}

              {/* Cash + Phone Notification Row with 1-Click Test Ping */}
              <div style={{ display: 'grid', gridTemplateColumns: '0.82fr 1.18fr', gap: 10 }}>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                    手机 App 里的可用资金（元）
                  </label>
                  <input
                    className="qp-input num"
                    type="number"
                    style={{ height: 36 }}
                    value={cnCash}
                    onChange={(e) => setCnCash(Number(e.target.value))}
                    placeholder="例如 100000"
                  />
                </div>
                <div>
                  <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                    手机买卖提醒地址（选填 · 企业微信/钉钉/飞书机器人）
                  </label>
                  <div style={{ display: 'flex', gap: 6 }}>
                    <input
                      className="qp-input"
                      style={{ height: 36, flex: 1 }}
                      value={cnWebhook}
                      onChange={(e) => setCnWebhook(e.target.value)}
                      placeholder="留空也能用（软件内自动弹窗提醒）"
                    />
                    {cnWebhook.trim() && (
                      <button
                        type="button"
                        className="qp-btn qp-btn-sm"
                        style={{ height: 36, whiteSpace: 'nowrap' }}
                        disabled={testingWebhook}
                        onClick={handleTestPhoneAlert}
                      >
                        {testingWebhook ? '发送中...' : '🔔 发条测试到手机'}
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {/* Quick-Add Popular Stock Chips */}
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>点一下快速加常见股：</span>
                {QUICK_CN_STOCKS.map((st) => (
                  <button
                    key={st.symbol}
                    type="button"
                    className="qp-btn qp-btn-sm"
                    style={{ height: 26, padding: '0 9px', fontSize: 11.5 }}
                    onClick={() => handleQuickAddStock(st)}
                  >
                    + {st.name}
                  </button>
                ))}
              </div>

              {/* Multi-Stock Rows with Chinese Name Autocomplete + Live Market Value Preview */}
              <div>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                  <span style={{ fontSize: 12.5, fontWeight: 650 }}>
                    我现在手里持有的股票（支持直接打中文名如“茅台”，选中自动带最新价）
                  </span>
                  <button
                    type="button"
                    className="qp-btn qp-btn-sm"
                    onClick={() => setCnRows((prev) => [...prev, { symbol: '', name: '', quantity: '', avgCost: '' }])}
                  >
                    + 再加一行
                  </button>
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
                  {cnRows.map((row, idx) => {
                    const livePx = row.livePrice || quoteMap.get(row.symbol.toLowerCase())?.price || 0;
                    const qNum = Number(row.quantity) || 0;
                    const estVal = qNum > 0 && (livePx > 0 || Number(row.avgCost) > 0)
                      ? qNum * (livePx > 0 ? livePx : Number(row.avgCost))
                      : 0;
                    return (
                      <div
                        key={idx}
                        style={{ display: 'grid', gridTemplateColumns: '1.45fr 0.78fr 0.85fr 0.78fr auto', gap: 8, alignItems: 'center' }}
                      >
                        <div style={{ position: 'relative' }}>
                          <input
                            className="qp-input"
                            style={{ height: 34, fontSize: 12.5 }}
                            value={row.name && row.name !== row.symbol ? `${row.name} (${row.symbol})` : row.symbol}
                            onFocus={() => setActiveSearchRow(idx)}
                            onChange={(e) => {
                              const v = e.target.value;
                              setActiveSearchRow(idx);
                              setCnRows((prev) =>
                                prev.map((r, i) => (i === idx ? { ...r, symbol: v, name: '', livePrice: undefined } : r))
                              );
                            }}
                            placeholder="打股票中文名或代码（如 茅台 / 510300）"
                          />
                          {activeSearchRow === idx && rowSearchHits.length > 0 && (
                            <div
                              style={{
                                position: 'absolute',
                                top: 36,
                                left: 0,
                                right: 0,
                                zIndex: 35,
                                background: 'var(--bg-surface)',
                                border: '1px solid var(--border-strong)',
                                borderRadius: 9,
                                boxShadow: 'var(--shadow-md)',
                                maxHeight: 190,
                                overflowY: 'auto',
                              }}
                            >
                              {rowSearchHits.map((hit) => {
                                const hPx = quoteMap.get(hit.symbol.toLowerCase())?.price;
                                return (
                                  <div
                                    key={hit.symbol}
                                    onMouseDown={(ev) => {
                                      ev.preventDefault();
                                      handlePickRowSuggestion(idx, hit);
                                    }}
                                    style={{
                                      padding: '7px 10px',
                                      cursor: 'pointer',
                                      borderBottom: '1px solid var(--border-hairline)',
                                      display: 'flex',
                                      justifyContent: 'space-between',
                                      fontSize: 12.5,
                                    }}
                                  >
                                    <span>
                                      <strong>{hit.name}</strong>{' '}
                                      <span className="mono" style={{ color: 'var(--text-muted)', fontSize: 11 }}>{hit.symbol}</span>
                                    </span>
                                    {hPx ? <span className="mono" style={{ color: 'var(--accent)' }}>{formatPrice(hPx)}</span> : null}
                                  </div>
                                );
                              })}
                            </div>
                          )}
                        </div>
                        <input
                          className="qp-input num"
                          type="number"
                          style={{ height: 34, fontSize: 12.5 }}
                          value={row.quantity}
                          onChange={(e) =>
                            setCnRows((prev) => prev.map((r, i) => (i === idx ? { ...r, quantity: e.target.value } : r)))
                          }
                          placeholder="持有股数"
                        />
                        <input
                          className="qp-input num"
                          type="number"
                          step="0.001"
                          style={{ height: 34, fontSize: 12.5 }}
                          value={row.avgCost}
                          onChange={(e) =>
                            setCnRows((prev) => prev.map((r, i) => (i === idx ? { ...r, avgCost: e.target.value } : r)))
                          }
                          placeholder={livePx > 0 ? `现价 ${formatPrice(livePx)}` : '买入成本价'}
                        />
                        <div className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)', textAlign: 'right' }}>
                          {estVal > 0 ? `≈ ¥${Math.round(estVal).toLocaleString()}` : '--'}
                        </div>
                        {cnRows.length > 1 ? (
                          <button
                            type="button"
                            className="qp-btn qp-btn-sm"
                            onClick={() => setCnRows((prev) => prev.filter((_, i) => i !== idx))}
                          >
                            删
                          </button>
                        ) : (
                          <span style={{ width: 32 }} />
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap', paddingTop: 2 }}>
                <button
                  type="button"
                  id="btn-cn-live-sync"
                  className="qp-btn qp-btn-primary"
                  style={{ height: 40, padding: '0 24px', fontWeight: 700 }}
                  disabled={wizBusy !== ''}
                  onClick={handleSyncCNPhoneAccount}
                >
                  {wizBusy === 'cn_sync'
                    ? '正在联网算盈亏并建好实仓...'
                    : `⚡ 3秒建好【${activeCNPreset.shortName}】实仓并算盈亏`}
                </button>
                <span className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  预计同步总资产：<strong>{formatMoney((cnCash || 0) + draftHoldingsValue)}</strong>
                </span>
              </div>
            </div>

            {/* OPTIONAL PATH 2: Windows PC Auto-Trading (auto-opened if PC client was already detected!) */}
            <details
              open={hasWindowsPCClient}
              style={{
                background: 'var(--bg-canvas)',
                border: `1px solid ${hasWindowsPCClient ? 'var(--emerald)' : 'var(--border-hairline)'}`,
                borderRadius: 11,
                padding: '12px 16px',
              }}
            >
              <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 13.5, color: 'var(--text-primary)' }}>
                {hasWindowsPCClient
                  ? '✨ 已在电脑上发现券商客户端：点此一键开启 Windows 全自动下单'
                  : '电脑进阶方式：我想让 Windows 电脑全自动下单（没装国投电脑端点这里 1 分钟搞定）'}
              </summary>
              <div style={{ marginTop: 12, display: 'flex', flexDirection: 'column', gap: 10, fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                <div>
                  <strong>找不到国投证券电脑端？</strong> 不用去官网翻安装包——直接装免费的<strong>「同花顺电脑版」</strong>最省事：打开同花顺 → 点顶部「委托」→ 选<strong>【国投证券】</strong>（老版本叫<strong>【安信证券】</strong>），用你手机上的资金账号直接登录，回来点下方按钮就能自动连上！
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                  <a
                    href="https://download.10jqka.com.cn/"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    去官网下载免费「同花顺电脑版」↗
                  </a>
                  <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                    （支持国投证券、华泰、中信、招商等全国 90%+ 券商）
                  </span>
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                  <input
                    className="qp-input mono"
                    style={{ width: 260, height: 34, fontSize: 12 }}
                    value={cnAccountId}
                    onChange={(e) => setCnAccountId(e.target.value)}
                    placeholder="选填：如已开通 QMT 可填资金账号"
                  />
                  <button
                    type="button"
                    id="btn-cn-auto-connect"
                    className="qp-btn qp-btn-primary"
                    style={{ height: 34 }}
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
                    {wizBusy === 'cn_pc' ? '正在扫描电脑端...' : `⚡ 自动扫描并连接本机【${activeCNPreset.shortName}】客户端`}
                  </button>
                </div>
              </div>
            </details>
          </div>
        )}

        {/* --- MARKET 2: MT5 / MT4 --- */}
        {wizMarket === 'mt' && (
          <div className="qp-grid-2">
            <div style={{ background: 'var(--bg-canvas)', border: '1.5px solid var(--accent)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <strong style={{ fontSize: 14 }}>电脑版 MT5 / MT4 一键直连</strong>
                <div className="qp-seg">
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt5' ? 'active' : ''}`} onClick={() => setMtPlatform('mt5')}>MT5 (推荐)</button>
                  <button type="button" className={`qp-seg-btn ${mtPlatform === 'mt4' ? 'active' : ''}`} onClick={() => setMtPlatform('mt4')}>MT4</button>
                </div>
              </div>
              {hasLocalMT && (
                <div style={{ fontSize: 12, color: 'var(--emerald)', fontWeight: 600 }}>
                  ✨ 已自动检测到你电脑上的 MT 终端目录，点下方按钮直接装好插件！
                </div>
              )}
              <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                点一下下方按钮，软件会自动把连接插件装进你电脑里的 {mtPlatform.toUpperCase()} 目录（完全不用装 Python），并自动适配不同平台的黄金代码后缀。
              </div>
              <button
                type="button"
                id="btn-mt-oneclick"
                className="qp-btn qp-btn-primary"
                disabled={wizBusy !== ''}
                onClick={() => runOneClick('mt_native', { brokerId: mtPlatform, connectStyle: 'native_mt' })}
              >
                {wizBusy === 'mt_native' ? '正在安装插件并连接...' : `⚡ 一键自动安装 ${mtPlatform.toUpperCase()} 插件并连接`}
              </button>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <strong style={{ fontSize: 14 }}>只用手机炒黄金？3 秒免插件同步</strong>
              <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                电脑上没装 MT4/MT5 也没关系：填一下你的美元余额，3 秒建好独立实仓账本，策略到点推送买卖提示。
              </div>
              <input
                className="qp-input num"
                type="number"
                style={{ height: 34 }}
                value={mtCash}
                onChange={(e) => setMtCash(Number(e.target.value))}
                placeholder="真实账户余额（美元）"
              />
              <button
                type="button"
                className="qp-btn"
                disabled={wizBusy !== ''}
                onClick={() => runOneClick('mt_sync', { brokerId: mtPlatform, connectStyle: 'live_sync', initialCash: mtCash })}
              >
                {wizBusy === 'mt_sync' ? '正在建立...' : `3秒建好 ${mtPlatform.toUpperCase()} 手机跟单实仓`}
              </button>
            </div>
          </div>
        )}

        {/* --- MARKET 3 & 4: CRYPTO & US STOCKS --- */}
        {(wizMarket === 'crypto' || wizMarket === 'us') && (
          <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 11, padding: '16px', display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <strong style={{ fontSize: 14 }}>
                  {wizMarket === 'crypto' ? '粘贴交易所交易钥匙，软件自动找代理并连接' : '粘贴美股交易钥匙，自动识别模拟或真钱'}
                </strong>
                {wizMarket === 'crypto' && (
                  <div className="qp-seg">
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'binance' ? 'active' : ''}`} onClick={() => setCryptoExchange('binance')}>币安</button>
                    <button type="button" className={`qp-seg-btn ${cryptoExchange === 'okx' ? 'active' : ''}`} onClick={() => setCryptoExchange('okx')}>欧易</button>
                  </div>
                )}
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {wizMarket === 'crypto' ? (
                  <>
                    <a
                      href={
                        cryptoExchange === 'binance'
                          ? 'https://www.binance.com/zh-CN/my/settings/api-management'
                          : 'https://www.okx.com/zh-hans/account/my-api'
                      }
                      target="_blank"
                      rel="noreferrer"
                      className="qp-btn qp-btn-sm"
                      style={{ textDecoration: 'none' }}
                    >
                      去{cryptoExchange === 'binance' ? '币安' : '欧易'}创建钥匙 ↗
                    </a>
                    <button type="button" className="qp-btn qp-btn-sm" disabled={fetchingIp} onClick={handleFetchPublicIP}>
                      {fetchingIp ? '查询中...' : '📋 一键复制我的上网 IP'}
                    </button>
                  </>
                ) : (
                  <a
                    href="https://app.alpaca.markets/signup"
                    target="_blank"
                    rel="noreferrer"
                    className="qp-btn qp-btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    去 Alpaca 免费领 10 万美元模拟盘 ↗
                  </a>
                )}
              </div>
            </div>

            {envScan?.detectedProxy && (
              <div style={{ fontSize: 12, color: 'var(--emerald)', fontWeight: 600 }}>
                ✨ 已自动检测到你电脑上的上网代理（{envScan.detectedProxy}），无需手动设置，直接粘钥匙即可！
              </div>
            )}

            {publicIpInfo && wizMarket === 'crypto' && (
              <div style={{ fontSize: 12.5, color: 'var(--emerald)', fontWeight: 600 }}>
                已复制你的上网 IP：{publicIpInfo}
              </div>
            )}

            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
              {wizMarket === 'crypto'
                ? '🛡️ 安全提醒：建钥匙时只勾选「读取」和「交易」，千万不要勾选「提币」！把两行钥匙一起粘到第一格会自动拆分。'
                : '💡 注册后把生成的两行钥匙粘进来点一键连接，软件会自动区分模拟盘和真钱实盘。'}
            </div>

            <div className="qp-grid-3">
              <input
                className="qp-input mono"
                style={{ height: 36, fontSize: 12.5 }}
                value={restKey}
                onChange={(e) => handleSmartKeyChange(e.target.value)}
                placeholder="粘贴第一把钥匙（支持整段粘贴自动拆）"
              />
              <input
                className="qp-input mono"
                type="password"
                style={{ height: 36, fontSize: 12.5 }}
                value={restSecret}
                onChange={(e) => setRestSecret(e.target.value)}
                placeholder="粘贴第二把密钥 (Secret)"
              />
              {wizMarket === 'crypto' && cryptoExchange === 'okx' ? (
                <input
                  className="qp-input mono"
                  type="password"
                  style={{ height: 36, fontSize: 12.5 }}
                  value={restPassphrase}
                  onChange={(e) => setRestPassphrase(e.target.value)}
                  placeholder="填写你在欧易自设的口令"
                />
              ) : (
                <input
                  className="qp-input mono"
                  style={{ height: 36, fontSize: 12.5 }}
                  value={restProxy}
                  onChange={(e) => setRestProxy(e.target.value)}
                  placeholder={envScan?.detectedProxy ? `已自动填 ${envScan.detectedProxy}` : '上网代理（留空软件自动找）'}
                />
              )}
            </div>

            {smartSplitTip && (
              <div style={{ fontSize: 12, color: 'var(--emerald)', fontWeight: 600 }}>{smartSplitTip}</div>
            )}

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <span style={{ fontSize: 12.5, color: 'var(--text-muted)' }}>账户类型：</span>
                <select
                  className="qp-select"
                  style={{ width: 205, height: 34, fontSize: 12.5 }}
                  value={restMode}
                  onChange={(e) => setRestMode(e.target.value as 'live' | 'testnet' | 'paper')}
                >
                  <option value="live">真钱实盘（自动核验）</option>
                  {wizMarket === 'crypto' ? (
                    <option value="testnet">免费测试盘</option>
                  ) : (
                    <option value="paper">免费 10 万美元模拟盘</option>
                  )}
                </select>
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
                {wizBusy === 'rest_api' ? '正在自动找代理并连接...' : '⚡ 一键连接'}
              </button>
            </div>
          </div>
        )}

        {/* Clear Result Banner */}
        {wizResult && (
          <div
            style={{
              marginTop: 14,
              padding: '14px 16px',
              borderRadius: 10,
              border: `1px solid ${wizResult.connected ? 'var(--emerald)' : 'var(--border-hairline)'}`,
              background: wizResult.connected ? 'rgba(5,150,105,0.08)' : 'var(--bg-canvas)',
              fontSize: 13,
              lineHeight: 1.6,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ fontWeight: 700, color: wizResult.connected ? 'var(--emerald)' : 'var(--text-primary)' }}>
                {wizResult.message}
              </div>
              {wizResult.connected && onGoHome && (
                <button type="button" className="qp-btn qp-btn-sm qp-btn-primary" onClick={onGoHome}>
                  立刻去「我的持仓」看盈亏 →
                </button>
              )}
            </div>
            {wizResult.nextSteps && wizResult.nextSteps.length > 0 && (
              <ul style={{ margin: '8px 0 0 18px', padding: 0, fontSize: 12, color: 'var(--text-secondary)' }}>
                {wizResult.nextSteps.map((st, idx) => (
                  <li key={idx}>{st}</li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* Collapsible Optional AI Decision Assistant */}
      <details className="qp-card" style={{ padding: '14px 18px' }} open={uiMode === 'pro'}>
        <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 14, color: 'var(--text-primary)' }}>
          🤖 可选功能：接入 AI 大模型辅助判断（默认关闭，不填也能完整自动赚钱）
        </summary>
        <div style={{ marginTop: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div className="qp-grid-3">
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>AI 参与方式</label>
              <select
                className="qp-select"
                value={aiForm.mode}
                onChange={(e) => setAiForm({ ...aiForm, mode: e.target.value as AIConfig['mode'] })}
              >
                <option value="off">关闭（纯量化策略，默认推荐）</option>
                <option value="confirm">让 AI 二次把关（可拦下风险单）</option>
                <option value="advisory">只看 AI 建议，不影响自动下单</option>
              </select>
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>选择 AI 平台</label>
              <select
                className="qp-select"
                value={aiForm.provider}
                onChange={(e) => {
                  const p = aiProviders.find((x) => x.id === e.target.value);
                  setAiForm({
                    ...aiForm,
                    provider: e.target.value,
                    baseUrl: p?.baseUrl || aiForm.baseUrl,
                    model: p?.defaultModel || aiForm.model,
                  });
                }}
              >
                {aiProviders.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} {p.directChina ? '（国内直连）' : ''}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-muted)', display: 'block', marginBottom: 4 }}>
                AI 钥匙 {aiForm.hasApiKey ? `（已保存 ${aiForm.apiKeyMasked}）` : ''}
              </label>
              <input
                className="qp-input mono"
                type="password"
                value={aiKeyInput}
                onChange={(e) => setAiKeyInput(e.target.value)}
                placeholder={activePreset?.id === 'ollama' ? '本地 Ollama 无需填写' : '粘贴对应平台的钥匙'}
              />
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" className="qp-btn qp-btn-primary qp-btn-sm" onClick={handleSaveAI}>
              保存 AI 设置
            </button>
            <button type="button" className="qp-btn qp-btn-sm" disabled={aiTesting} onClick={handleTestAI}>
              {aiTesting ? '测试中...' : '测试 AI 是否连通'}
            </button>
          </div>
        </div>
      </details>

      {/* Pro Mode Only: Connected Status & Offline Bridge Downloads */}
      {uiMode === 'pro' && (
        <details className="qp-card" style={{ padding: '14px 18px' }}>
          <summary style={{ cursor: 'pointer', fontWeight: 650, fontSize: 13.5, color: 'var(--text-secondary)' }}>
            🔧 专业工具：查看全部通道状态与导出离线桥接文件 ({bridges.length})
          </summary>
          <div style={{ marginTop: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="qp-grid-4">
              {brokers.map((b) => (
                <div key={b.id} style={{ padding: 10, borderRadius: 9, border: '1px solid var(--border-hairline)', background: 'var(--bg-canvas)', fontSize: 12 }}>
                  <div style={{ fontWeight: 650, marginBottom: 4 }}>{b.meta?.brokerLabel || b.name}</div>
                  <div style={{ color: 'var(--text-muted)' }}>
                    模式：{formatBrokerMode(b.mode)} · {b.connected ? '已接通' : '未连接'}
                  </div>
                </div>
              ))}
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {bridges.map((br) => (
                <a
                  key={br.id}
                  href={`/api/bridges?id=${encodeURIComponent(br.id)}&download=1`}
                  download={br.filename}
                  className="qp-btn qp-btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  下载 {br.filename}
                </a>
              ))}
            </div>
          </div>
        </details>
      )}
    </div>
  );
};
