import React, { useEffect, useState } from 'react';
import { api } from '../lib/api';
import type { AuditEvent, RiskConfig, UpdaterStatus } from '../types/quant';

interface Props {
  risk: RiskConfig;
  auditEvents: AuditEvent[];
  updater: UpdaterStatus;
  onRiskChanged: (r: RiskConfig) => void;
  onUpdaterChanged: (u: UpdaterStatus) => void;
  onPaperReset: () => Promise<void>;
  onNotify: (msg: string) => void;
}

function formatBytes(b: number): string {
  if (b <= 0) return '0 B';
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
  return `${(b / (1024 * 1024)).toFixed(2)} MB`;
}

export const RiskAndUpdates: React.FC<Props> = ({
  risk,
  auditEvents,
  updater,
  onRiskChanged,
  onUpdaterChanged,
  onPaperReset,
  onNotify,
}) => {
  const [form, setForm] = useState<RiskConfig>(risk);
  const [checking, setChecking] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [applying, setApplying] = useState(false);

  useEffect(() => {
    setForm(risk);
  }, [risk]);

  const handleSaveRisk = async () => {
    try {
      const res = await api.saveRisk(form);
      onRiskChanged(res.risk);
      onNotify('硬风控守护参数已实时生效（不可被任何策略或 AI 绕过）');
    } catch (e: unknown) {
      onNotify(String(e));
    }
  };

  const handleExportAuditCSV = () => {
    const header = 'Time,Level,Category,Message,Details\n';
    const rows = auditEvents
      .map((e) =>
        [e.timeStr, e.level, e.category, e.message, e.details || '']
          .map((v) => `"${String(v).replace(/"/g, '""')}"`)
          .join(',')
      )
      .join('\n');
    const blob = new Blob(['\ufeff' + header + rows], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `QuantPulse-Audit-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleCheckUpdate = async () => {
    setChecking(true);
    try {
      const res = await api.checkUpdates();
      onUpdaterChanged(res.status);
      onNotify(res.status.hasUpdate ? `发现新版本 v${res.status.latestManifest?.version}，可一键原地无感升级` : '当前已是最新正式版本');
    } catch (e: unknown) {
      onNotify(String(e));
    } finally {
      setChecking(false);
    }
  };

  const handleDownloadUpdate = async () => {
    setDownloading(true);
    try {
      const res = await api.downloadUpdate(updater.recommendedKey);
      onUpdaterChanged(res.status);
      onNotify('更新包已下载并通过 SHA-256 完整性校验，点击「立即原地无感替换」即可完成升级');
    } catch (e: unknown) {
      onNotify(`下载失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setDownloading(false);
    }
  };

  const handleApplyUpdate = async () => {
    setApplying(true);
    try {
      const res = await api.applyUpdate(false);
      onNotify(res.result.message);
    } catch (e: unknown) {
      onNotify(`升级提示：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setApplying(false);
    }
  };

  const handleCleanup = async () => {
    const res = await api.cleanupUpdateCache();
    onUpdaterChanged(res.status);
    onNotify(`空间清理完成：移除 ${res.removed} 项临时缓存，释放 ${formatBytes(res.freedBytes)}（当前残留 0 B）`);
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div className="qp-grid-2">
        {/* Hard Risk Guardian */}
        <div className="qp-card">
          <div className="qp-card-header">
            <div>
              <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>本地硬风控防火墙 (Pre-Trade Risk Guardian)</h2>
              <div className="qp-card-sub">所有手动下单、托管策略、自定义脚本及 AI 决策发单前 100% 强制经过此引擎</div>
            </div>
            <span className={`qp-tag ${form.killSwitchActive ? 'red' : 'green'}`}>
              {form.killSwitchActive ? '熔断锁定' : '正常守护'}
            </span>
          </div>

          <div className="qp-grid-2" style={{ gap: 10 }}>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>单笔委托净值占比上限 (%)</label>
              <input className="qp-input num" type="number" value={form.maxSingleOrderPct} onChange={(e) => setForm({ ...form, maxSingleOrderPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>单一标的持仓集中度上限 (%)</label>
              <input className="qp-input num" type="number" value={form.maxSymbolExposurePct} onChange={(e) => setForm({ ...form, maxSymbolExposurePct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>单日最大亏损熔断线 (%)</label>
              <input className="qp-input num" type="number" step="0.5" value={form.maxDailyLossPct} onChange={(e) => setForm({ ...form, maxDailyLossPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>账户最大回撤强制停机线 (%)</label>
              <input className="qp-input num" type="number" step="0.5" value={form.maxDrawdownPct} onChange={(e) => setForm({ ...form, maxDrawdownPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>防乌龙指限价偏离上限 (%)</label>
              <input className="qp-input num" type="number" step="0.5" value={form.maxPriceDeviationPct} onChange={(e) => setForm({ ...form, maxPriceDeviationPct: Number(e.target.value) })} />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'block', marginBottom: 4 }}>每分钟最大委托频率 (次)</label>
              <input className="qp-input num" type="number" value={form.maxOrdersPerMinute} onChange={(e) => setForm({ ...form, maxOrdersPerMinute: Number(e.target.value) })} />
            </div>
          </div>

          <div style={{ display: 'flex', gap: 18, marginTop: 12, fontSize: 12.5 }}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
              <input type="checkbox" checked={form.enforceCnTPlus1} onChange={(e) => setForm({ ...form, enforceCnTPlus1: e.target.checked })} />
              严格强制 A 股 T+1 卖出校验
            </label>
            <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
              <input type="checkbox" checked={form.allowShortSelling} onChange={(e) => setForm({ ...form, allowShortSelling: e.target.checked })} />
              允许外汇/加密/美股双向卖空
            </label>
          </div>

          <div style={{ display: 'flex', gap: 8, marginTop: 14 }}>
            <button className="qp-btn qp-btn-primary" style={{ flex: 1 }} onClick={handleSaveRisk}>保存风控规则</button>
            <button className="qp-btn" onClick={onPaperReset}>重置模拟盘 ¥100万</button>
          </div>
        </div>

        {/* Zero-Bloat In-Place Seamless Auto-Updater */}
        <div className="qp-card" style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between' }}>
          <div>
            <div className="qp-card-header">
              <div>
                <h2 className="qp-card-title" style={{ fontSize: 15.5 }}>原地无感热更新 & 零残留空间洁净引擎</h2>
                <div className="qp-card-sub">
                  原子原地覆盖安装 · 自动销毁旧包与临时文件 · 升级 100 次硬盘占用依然恒定，100% 保留密钥/策略/持仓
                </div>
              </div>
              <span className="qp-tag green">缓存 {formatBytes(updater.updateCacheBytes)}</span>
            </div>

            <div style={{ background: 'var(--bg-canvas)', border: '1px solid var(--border-hairline)', borderRadius: 10, padding: 12, fontSize: 12.5, display: 'flex', flexDirection: 'column', gap: 6 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>当前本地版本</span>
                <span className="mono" style={{ fontWeight: 650 }}>v{updater.localVersion} ({updater.localCommit || 'release'})</span>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>更新状态</span>
                <span className={`qp-tag ${updater.hasUpdate ? 'amber' : 'green'}`}>
                  {updater.hasUpdate ? `发现新版本 v${updater.latestManifest?.version}` : '已是最新版本'}
                </span>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>100% 受保护用户数据目录</span>
                <span className="mono" style={{ fontSize: 11.5 }}>{updater.preservedDir}</span>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span style={{ color: 'var(--text-muted)' }}>当前残留更新垃圾 / 累计自动清理</span>
                <span className="mono">
                  <strong style={{ color: 'var(--emerald)' }}>{formatBytes(updater.updateCacheBytes)}</strong>
                  {' / '}{updater.cleanedItemsTotal} 项 ({formatBytes(updater.cleanedBytesTotal)})
                </span>
              </div>
            </div>

            {updater.latestManifest?.notes && (
              <div style={{ marginTop: 10, fontSize: 12, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                最新发行说明：{updater.latestManifest.notes}
              </div>
            )}
          </div>

          <div style={{ display: 'flex', gap: 8, marginTop: 14, flexWrap: 'wrap' }}>
            <button className="qp-btn" disabled={checking} onClick={handleCheckUpdate}>
              {checking ? '巡检中...' : '检查云端更新'}
            </button>
            {updater.hasUpdate && updater.downloadState !== 'ready' && (
              <button className="qp-btn qp-btn-primary" disabled={downloading} onClick={handleDownloadUpdate}>
                {downloading ? `下载中 ${updater.progressPct}%` : '下载并校验 SHA-256'}
              </button>
            )}
            {updater.downloadState === 'ready' && (
              <button className="qp-btn qp-btn-primary" disabled={applying} onClick={handleApplyUpdate}>
                {applying ? '原地替换重启中...' : '立即原地无感替换'}
              </button>
            )}
            <button className="qp-btn" onClick={handleCleanup}>立即清理缓存</button>
            <a
              className="qp-btn"
              style={{ textDecoration: 'none' }}
              href={updater.portalUrl || 'https://zhifuxue.github.io/quantpulse/'}
              target="_blank"
              rel="noreferrer"
            >
              官方下载门户 ↗
            </a>
          </div>
        </div>
      </div>

      {/* Audit Trail */}
      <div className="qp-card">
        <div className="qp-card-header">
          <div>
            <h3 className="qp-card-title">全链路交易、风控与 AI 决策审计日志 ({auditEvents.length})</h3>
            <div className="qp-card-sub">本地循环落盘（自动 5MB 截断轮转，杜绝日志无限膨胀占用硬盘）</div>
          </div>
          <button className="qp-btn qp-btn-sm" onClick={handleExportAuditCSV}>导出 CSV 审计报表</button>
        </div>

        <div className="qp-table-wrap" style={{ maxHeight: 320, overflowY: 'auto' }}>
          <table className="qp-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>级别</th>
                <th>模块</th>
                <th>事件详情</th>
              </tr>
            </thead>
            <tbody>
              {auditEvents.slice(0, 60).map((ev) => (
                <tr key={ev.id}>
                  <td className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>{ev.timeStr}</td>
                  <td>
                    <span className={`qp-tag ${ev.level === 'RISK' || ev.level === 'ERROR' ? 'red' : ev.level === 'TRADE' ? 'blue' : ev.level === 'AI' ? 'amber' : ''}`}>
                      {ev.level}
                    </span>
                  </td>
                  <td className="mono" style={{ fontSize: 11.5 }}>{ev.category}</td>
                  <td>
                    <div style={{ fontWeight: 550 }}>{ev.message}</div>
                    {ev.details && <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{ev.details}</div>}
                  </td>
                </tr>
              ))}
              {auditEvents.length === 0 && (
                <tr>
                  <td colSpan={4} style={{ textAlign: 'center', color: 'var(--text-muted)', padding: 18 }}>
                    系统运行平稳，暂无风险拦截或异常日志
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
