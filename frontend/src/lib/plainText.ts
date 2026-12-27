import type { BrokerProfile, WatchlistItem } from '../types/quant';

/**
 * 全站统一大白话转换工具：
 * 彻底杜绝 FILLED / SUBMITTED / REJECTED / BUY / SELL / HOLD / PAPER / live_sync / 1d 等英文和专业黑话直接暴露给用户。
 */

export function formatOrderStatus(status: string): { label: string; tone: 'green' | 'blue' | 'red' | 'amber' | '' } {
  const s = (status || '').toUpperCase();
  switch (s) {
    case 'FILLED':
      return { label: '已成交', tone: 'green' };
    case 'PARTIAL':
    case 'PARTIALLY_FILLED':
      return { label: '部分成交', tone: 'blue' };
    case 'SUBMITTED':
    case 'NEW':
    case 'PENDING':
      return { label: '已提交', tone: 'blue' };
    case 'REJECTED':
      return { label: '风控未通过', tone: 'red' };
    case 'CANCELED':
    case 'CANCELLED':
      return { label: '已撤单', tone: 'amber' };
    default:
      return { label: status || '处理中', tone: '' };
  }
}

export function formatOrderSide(side: string): string {
  const s = (side || '').toUpperCase();
  if (s === 'BUY') return '买入';
  if (s === 'SELL') return '卖出';
  return side || '--';
}

export function formatBotSignal(sig: string): string {
  const s = (sig || '').toUpperCase();
  switch (s) {
    case 'INIT':
    case '':
      return '准备就绪，等待行情';
    case 'HOLD':
      return '暂不操作（继续观望）';
    case 'BUY':
      return '发现买点（建议买入）';
    case 'SELL':
      return '发现卖点（建议卖出）';
    case 'CLOSE':
      return '触发保护（建议卖出落袋）';
    case 'SHORT':
      return '发现看空机会（做空）';
    case 'PLAN_BUY':
      return '📅 已预约开盘逢低买入';
    case 'PLAN_SELL':
      return '📅 已预约开盘自动卖出';
    case 'PLAN_HOLD':
      return '🌙 休市守护 · 开盘自动执行';
    default:
      return sig;
  }
}

export function formatBotStatus(status: string): { label: string; tone: 'green' | 'red' | 'amber' } {
  switch ((status || '').toLowerCase()) {
    case 'running':
      return { label: '自动运行中', tone: 'green' };
    case 'halted':
      return { label: '已触发安全保护', tone: 'red' };
    default:
      return { label: '已暂停', tone: 'amber' };
  }
}

export function formatBrokerMode(mode: string): string {
  switch ((mode || '').toLowerCase()) {
    case 'paper':
      return '免费模拟盘';
    case 'native_win32':
      return '原生免Python直连';
    case 'bridge':
      return '券商接口直连';
    case 'live':
      return '现货实盘直连';
    case 'testnet':
      return '现货测试盘';
    case 'futures':
      return '永续合约实盘';
    case 'futures_testnet':
      return '永续合约测试盘';
    case 'live_sync':
      return '实盘账本';
    default:
      return '模拟盘';
  }
}

export function formatSmartOrderKind(kind: string): string {
  switch ((kind || '').toUpperCase()) {
    case 'PRICE_ABOVE':
      return '涨破触发条件单';
    case 'PRICE_BELOW':
      return '跌破触发条件单';
    case 'TRAILING_TP':
      return '创高回落止盈';
    case 'TRAILING_REBOUND':
      return '创低反弹抄底';
    case 'GRID':
      return '自动网格交易';
    case 'TWAP':
      return '机构拆单 TWAP';
    case 'SCHEDULED':
      return '定时条件委托';
    default:
      return '智能条件单';
  }
}

export function formatBrokerShortName(brokerId: string, brokers: BrokerProfile[] = []): string {
  const id = (brokerId || 'paper').toLowerCase();
  if (id === 'paper') return '免费模拟盘';
  const found = brokers.find((b) => b.id === id);
  const customLabel = found?.meta?.brokerLabel;
  if (customLabel) {
    const clean = customLabel.replace(/（[^）]*）/g, '').trim() || customLabel;
    const tag =
      found?.mode === 'native_win32'
        ? '原生直连'
        : found?.mode === 'bridge' || found?.mode === 'live'
          ? '实盘直连'
          : '实盘账户';
    return `${clean}（${tag}）`;
  }
  switch (id) {
    case 'ths':
      return 'A股券商直连';
    case 'tencent':
      return 'A股 QMT 专道';
    case 'mt5':
      return '黄金/外汇 (MT5)';
    case 'mt4':
      return '黄金/外汇 (MT4)';
    case 'binance':
      return '币安 Binance';
    case 'okx':
      return '欧易 OKX';
    case 'bybit':
      return 'Bybit V5';
    case 'alpaca':
      return '美股 Alpaca';
    default:
      return found?.name || brokerId;
  }
}

export function formatInterval(iv: string): string {
  switch ((iv || '').toLowerCase()) {
    case '1m':
      return '1分钟';
    case '5m':
      return '5分钟';
    case '15m':
      return '15分钟';
    case '30m':
      return '30分钟';
    case '60m':
    case '1h':
      return '1小时';
    case '4h':
      return '4小时';
    case '1d':
      return '每天（日线）';
    case '1w':
      return '每周（周线）';
    default:
      return iv || '日线';
  }
}

export function formatDataSource(src: string, directChina?: boolean): string {
  if (directChina) return '国内直连';
  switch ((src || '').toLowerCase()) {
    case 'tencent':
    case 'ths':
    case 'sina':
    case 'eastmoney':
      return '国内直连';
    case 'yahoo':
      return '国际行情';
    case 'binance':
      return '币安行情';
    case 'okx':
      return '欧易行情';
    case 'bybit':
      return 'Bybit行情';
    case 'mt4':
    case 'mt5':
      return '黄金外汇行情';
    default:
      return '实时行情';
  }
}

export function formatSymbolName(
  symbol: string,
  watchlist: WatchlistItem[] = [],
  quoteName?: string
): string {
  if (quoteName && quoteName.trim() && quoteName !== symbol) return quoteName;
  const hit = watchlist.find((w) => w.symbol.toLowerCase() === (symbol || '').toLowerCase());
  if (hit && hit.name) return hit.name;
  return symbol;
}

export function formatCurrencySymbol(currency?: string): string {
  switch ((currency || 'CNY').toUpperCase()) {
    case 'USD':
    case 'USDT':
      return '$';
    case 'HKD':
      return 'HK$';
    default:
      return '¥';
  }
}

export function formatMoney(val: number, currency = 'CNY', showSign = false): string {
  const safe = Number.isFinite(val) ? val : 0;
  const sym = formatCurrencySymbol(currency);
  const abs = Math.abs(safe).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  if (safe < 0) return `-${sym}${abs}`;
  if (showSign && safe > 0) return `+${sym}${abs}`;
  return `${sym}${abs}`;
}

export function formatPrice(price: number): string {
  if (!price || !Number.isFinite(price)) return '--';
  if (price < 0.01) return price.toFixed(6);
  if (price < 2 && Math.abs(price * 1000 - Math.round(price * 1000)) > 1e-4) {
    return price.toFixed(4);
  }
  if (price < 10) return price.toFixed(3);
  return price.toFixed(2);
}

export function formatStrategyName(strategyId: string, botName = ''): string {
  const s = (strategyId || '').toLowerCase();
  if (s.startsWith('fusion:') || s === 'symbol_apex_fusion') return '单票基因融合引擎';
  if (s.startsWith('custom:')) return '自定义量化脚本';
  switch (s) {
    case 'whale_footprint_sniper':
      return '主力资金狙击';
    case 'liquidity_sweep_hunter':
      return '诱空反转捕手';
    case 'phase_transition_resonator':
      return '趋势启动共振';
    case 'asymmetric_convexity_ratchet':
      return '波段棘轮止盈';
    case 'crowding_squeeze_frontrunner':
      return '蓄势挤仓突破';
    case 'adaptive_pulse_harvester':
      return '自适应波段收割';
    case 'evo_bandit_alpha_predator':
      return '进化多因子择时';
  }
  if (botName && botName.includes('·')) {
    const part = botName.split('·').slice(1).join('·').trim();
    if (part && !part.includes('_')) return part;
  }
  return '智能趋势策略';
}
