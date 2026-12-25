import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import type { AuditEvent, RiskConfig, UpdaterStatus } from '../types/quant';

interface Props {
  risk: RiskConfig;
  auditEvents: AuditEvent[];
  updater: UpdaterStatus;
  onRiskChanged: (r: RiskConfig) => void;
  onUpdaterChanged: (u: UpdaterStatus) => void;
  onOpenUpdateModal?: () => void;
  onPaperReset: () => Promise<void>;
  onNotify: (msg: string) => void;
}

function formatBytes(b: number): string {
  if (b <= 0) return '0 B';
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
  return `${(b / (1024 * 1024)).toFixed(2)} MB`;
}

function formatAuditLevel(lvl: string): { label: string; tone: 'red' | 'blue' | 'amber' | '' } {
  switch ((lvl || '').toUpperCase()) {
    case 'RISK':
      return { label: '安全拦截', tone: 'red' };
    case 'ERROR':
      return { label: '异常提示', tone: 'red' };
    case 'TRADE':
      return { label: '买卖成交', tone: 'blue' };
    case 'AI':
      return { label: 'AI建议', tone: 'amber' };
    default:
      return { label: '系统记录', tone: '' };
  }
}

function formatAuditCategory(cat: string): string {
  switch ((cat || '').toUpperCase()) {
    case 'BROKER':
      return '账户通道';
    case 'BOT':
      return '自动策略';
    case 'RISK':
      return '安全保护';
    case 'ORDER':
      return '交易下单';
    case 'AI':
      return 'AI助手';
    default:
      return cat || '系统';
  }
}

export const RiskAndUpdates: React.FC<Props> = ({
  risk,
  auditEvents,
  updater,
  onRiskChanged,
  onUpdaterChanged,
  onOpenUpdateModal,
  onPaperReset,
  onNotify,
}) => {
  const [form, setForm] = useState<RiskConfig>(risk);
  const [checking, setChecking] = useState(false);

  useEffect(() => {
    setForm(risk);
  }, [risk]);

  const handleSaveRisk = async () => {
    try {
      const res = await api.saveRisk(form);
      onRiskChanged(res.risk);
      onNotify('✅ 资金安全保护规则已保存生效');
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  const handleExportAudit = () => {
    const header = '时间,类型,模块,说明,详情\n';
    const rows = auditEvents
      .map((e) =>
        [e.timeStr, formatAuditLevel(e.level).label, formatAuditCategory(e.category), e.message, e.details || '']
          .map((v) => `"${String(v).replace(/"/g, '""')}"`)
          .join(',')
      )
      .join('\n');
    const blob = new Blob(['\ufeff' + header + rows], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `脉动量化-操作记录-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleCheckAndOpen = async () => {
    setChecking(true);
    try {
      const res = await api.checkUpdates();
      onUpdaterChanged(res.status);
      if (onOpenUpdateModal) {
        onOpenUpdateModal();
      } else {
        onNotify(res.status.hasUpdate ? '发现新版本，请点击一键更新' : '当前已经是最新版本啦');
      }
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setChecking(false);
    }
  };

  const handleCleanup = async () => {
    try {
      const res = await api.cleanupUpdateCache();
      onUpdaterChanged(res.status);
      onNotify(`✅ 已清理 ${res.removed} 项临时缓存，当前残留 0 B`);
    } catch (e: unknown) {
      onNotify(`清理缓存失败：${e instanceof Error ? e.message : String(e)}`);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div className="qp-grid-2">
        {/* Safety Guard Rules */}
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title" style={{ fontSize: 16 }}>资金安全保护设置</h2>
              <div className="qp-card-sub">不管手动买卖还是自动策略，触发下方红线都会自动停手防大亏</div>
            </div>
            <span className={`qp-tag ${form.killSwitchActive ? 'red' : 'green'}`}>
              {form.killSwitchActive ? '已暂停下单' : '正常保护中'}
            </span>
          </div>

          <div className="qp-grid-2" style={{ gap: 10 }}>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>单次最多买总资金的 (%)</label>
              <input className="qp-input num" type="number" value={form.maxSingleOrderPct} onChange={(e) => setForm({ ...form, maxSingleOrderPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>单只股票最多占总资金 (%)</label>
              <input className="qp-input num" type="number" value={form.maxSymbolExposurePct} onChange={(e) => setForm({ ...form, maxSymbolExposurePct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>一天最多亏多少就停手 (%)</label>
              <input className="qp-input num" type="number" step="0.5" value={form.maxDailyLossPct} onChange={(e) => setForm({ ...form, maxDailyLossPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>累计最多回撤多少就停手 (%)</label>
              <input className="qp-input num" type="number" step="0.5" value={form.maxDrawdownPct} onChange={(e) => setForm({ ...form, maxDrawdownPct: Number(e.target.value) })} />
            </div>
          </div>

          <div style={{ display: 'flex', gap: 18, marginTop: 12, fontSize: 12.5 }}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
              <input type="checkbox" checked={form.enforceCnTPlus1} onChange={(e) => setForm({ ...form, enforceCnTPlus1: e.target.checked })} />
              严格遵守 A 股今天买明天才能卖（T+1）
            </label>
          </div>

          <div style={{ display: 'flex', gap: 8, marginTop: 14 }}>
            <button type="button" className="qp-btn qp-btn-primary" style={{ flex: 1 }} onClick={handleSaveRisk}>
              保存安全设置
            </button>
            <button type="button" className="qp-btn" onClick={onPaperReset}>
              重置免费模拟盘 ¥100万
            </button>
          </div>
        </div>

        {/* One-Click Seamless Updater Card */}
        <div className="qp-card" style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between' }}>
          <div>
            <div className="qp-card-header">
              <div>
                <h2 className="qp-card-title" style={{ fontSize: 16 }}>软件一键更新（不占额外硬盘）</h2>
                <div className="qp-card-sub">
                  每次打开软件自动检查更新，有新版直接弹窗提醒，点一下自动覆盖并保留你的全部持仓与设置
                </div>
              </div>
              <span className="qp-tag green">临时缓存 {formatBytes(updater.updateCacheBytes)}</span>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 10, padding: 12, fontSize: 13, display: 'flex', flexDirection: 'column', gap: 7 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>当前软件版本</span>
                <span className="mono" style={{ fontWeight: 650 }}>v{updater.localVersion}</span>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>最新版本状态</span>
                <span className={`qp-tag ${updater.hasUpdate ? 'amber' : 'green'}`}>
                  {updater.hasUpdate ? '发现新版本，可立即更新' : '已是最新版本'}
                </span>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>自动保留的数据目录</span>
                <span className="mono" style={{ fontSize: 11.5 }}>{updater.preservedDir}</span>
              </div>
            </div>
          </div>

          <div style={{ display: 'flex', gap: 8, marginTop: 14, flexWrap: 'wrap' }}>
            <button type="button" className="qp-btn qp-btn-primary" disabled={checking} onClick={handleCheckAndOpen}>
              {checking ? '正在检查...' : updater.hasUpdate ? '立即打开一键更新' : '检查软件更新'}
            </button>
            <button type="button" className="qp-btn" onClick={handleCleanup}>清理更新缓存</button>
            <a
              className="qp-btn"
              style={{ textDecoration: 'none' }}
              href={updater.portalUrl || 'https://zhifuxue.github.io/quantpulse/'}
              target="_blank"
              rel="noreferrer"
            >
              打开官网下载页 ↗
            </a>
          </div>
        </div>
      </div>

      {/* Plain-Chinese Activity Log */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h3 className="qp-card-title">最近操作与保护记录 ({auditEvents.length})</h3>
            <div className="qp-card-sub">自动清理过期旧记录，绝不无限占用硬盘</div>
          </div>
          <button type="button" className="qp-btn qp-btn-sm" onClick={handleExportAudit}>导出表格记录</button>
        </div>

        <div className="qp-table-wrap" style={{ maxHeight: 300, overflowY: 'auto' }}>
          <table className="qp-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>类型</th>
                <th>来源</th>
                <th>发生了什么</th>
              </tr>
            </thead>
            <tbody>
              {auditEvents.slice(0, 60).map((ev) => {
                const lv = formatAuditLevel(ev.level);
                return (
                  <tr key={ev.id}>
                    <td className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                      {ev.timeStr}
                    </td>
                    <td>
                      <span className={`qp-tag ${lv.tone}`}>{lv.label}</span>
                    </td>
                    <td style={{ fontSize: 12 }}>{formatAuditCategory(ev.category)}</td>
                    <td>
                      <div style={{ fontWeight: 550 }}>{ev.message}</div>
                      {ev.details && <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{ev.details}</div>}
                    </td>
                  </tr>
                );
              })}
              {auditEvents.length === 0 && (
                <tr>
                  <td colSpan={4} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: 18 }}>
                    一切正常，暂无记录
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
};
