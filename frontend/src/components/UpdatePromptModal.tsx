import React, { useEffect, useRef, useState } from 'react';
import { api } from '../lib/api';
import type { UpdaterStatus } from '../types/quant';

interface Props {
  open: boolean;
  updater: UpdaterStatus;
  onUpdaterChanged: (u: UpdaterStatus) => void;
  onPrivilegeRequired?: (reason: string, target?: string, autoTrigger?: boolean) => void;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

function formatMB(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function formatSpeed(bps?: number): string {
  if (!bps || bps <= 0) return '';
  if (bps < 1024 * 1024) return `${Math.max(1, Math.round(bps / 1024))} KB/s`;
  return `${(bps / (1024 * 1024)).toFixed(1)} MB/s`;
}

export const UpdatePromptModal: React.FC<Props> = ({
  open,
  updater,
  onUpdaterChanged,
  onPrivilegeRequired,
  onClose,
  onNotify,
}) => {
  const [checking, setChecking] = useState(false);
  const [stage, setStage] = useState<'idle' | 'downloading' | 'applying' | 'restarting' | 'error'>('idle');
  const [errMsg, setErrMsg] = useState('');
  const [needsElev, setNeedsElev] = useState(false);
  const [statusMsg, setStatusMsg] = useState('');
  const pollRef = useRef<number | null>(null);
  const autoAppliedRef = useRef(false);

  const stopPolling = () => {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  };

  const startPolling = () => {
    stopPolling();
    pollRef.current = window.setInterval(async () => {
      try {
        const stRes = await api.getUpdaterStatus();
        if (stRes.status) onUpdaterChanged(stRes.status);
      } catch {
        // ignore transient poll error while restarting
      }
    }, 300);
  };

  useEffect(() => {
    return () => stopPolling();
  }, []);

  useEffect(() => {
    if (!open) {
      stopPolling();
      autoAppliedRef.current = false;
      setNeedsElev(false);
      if (stage === 'error') {
        setStage('idle');
        setErrMsg('');
      }
      return;
    }
    // If a download is already running in the background (e.g., modal reopened), attach immediately!
    if (updater.downloadState === 'downloading') {
      setStage('downloading');
      setErrMsg('');
      setNeedsElev(false);
      startPolling();
      return;
    }
    // When manually opened with no check result yet (or previous network error), check immediately
    if (!updater.hasUpdate && (!updater.lastCheckedAt || updater.checkError)) {
      setChecking(true);
      setErrMsg('');
      api
        .checkUpdates()
        .then((res) => {
          if (res.status) onUpdaterChanged(res.status);
          if (res.error && !res.status?.hasUpdate) setErrMsg(res.error);
        })
        .catch(() => {})
        .finally(() => setChecking(false));
    }
  }, [open]);

  // React to live WebSocket / polled status transitions during one-click update
  useEffect(() => {
    if (open && updater.downloadState === 'downloading' && stage === 'idle') {
      setStage('downloading');
      setErrMsg('');
      setNeedsElev(false);
      return;
    }
    if (stage !== 'downloading') return;
    if (updater.downloadState === 'idle') {
      stopPolling();
      setStage('idle');
      return;
    }
    if (updater.downloadState === 'error') {
      stopPolling();
      setStage('error');
      setErrMsg(updater.downloadError || '下载新版失败，请检查网络后重试，或点下方按钮去官网下载覆盖安装');
      return;
    }
    if (updater.downloadState === 'ready' && !autoAppliedRef.current) {
      autoAppliedRef.current = true;
      stopPolling();
      setStage('applying');
      setStatusMsg('下载与完整性校验通过，正在原地替换旧程序并自动重启...');
      api
        .applyUpdate(false)
        .then((res) => {
          const elevFlag = Boolean(res.needsElevation || res.result?.needsElevation);
          if (!res.ok || !res.result?.ok) {
            setStage('error');
            const msg = res.elevationReason || res.result?.elevationReason || res.result?.message || res.error || '更新安装需要管理员权限或未能完成替换，请重试。';
            setErrMsg(msg);
            setNeedsElev(elevFlag);
            if (elevFlag) {
              onPrivilegeRequired?.(msg, '系统程序目录原地更新', false);
            }
            return;
          }
          setNeedsElev(false);
          setStage('restarting');
          setStatusMsg(res.result.message || '正在自动重启进入新版本，请稍候 3 秒...');
          onNotify('正在为您原地更新并重启，持仓与设置 100% 保留');
        })
        .catch((e: unknown) => {
          setStage('error');
          setErrMsg(e instanceof Error ? e.message : String(e));
        });
    }
  }, [updater.downloadState, updater.downloadError, stage, onNotify, onPrivilegeRequired, open]);

  // If user is viewing in a browser tab during restart, auto-reload cleanly only once the old process actually went down OR the new version/commit is confirmed online
  useEffect(() => {
    if (stage !== 'restarting') return;
    let sawDown = false;
    const oldVer = updater.localVersion;
    const oldCommit = updater.localCommit;
    const timer = window.setInterval(async () => {
      try {
        const r = await fetch('/api/health', { cache: 'no-store' });
        if (r.ok) {
          const payload = (await r.json().catch(() => null)) as { version?: string; commit?: string } | null;
          const verChanged =
            Boolean(payload?.version && payload.version !== oldVer) ||
            Boolean(payload?.commit && oldCommit && payload.commit !== oldCommit);
          if (sawDown || verChanged) {
            window.clearInterval(timer);
            window.location.reload();
          }
        }
      } catch {
        sawDown = true;
      }
    }, 1200);
    return () => window.clearInterval(timer);
  }, [stage, updater.localVersion, updater.localCommit]);

  if (!open) return null;

  const handleRecheck = async () => {
    setChecking(true);
    setErrMsg('');
    try {
      const res = await api.checkUpdates();
      onUpdaterChanged(res.status);
      if (res.status.hasUpdate) {
        onNotify(`发现新版本 v${res.status.latestManifest?.version || '最新'}，点一下即可一键更新`);
      } else if (res.error) {
        setErrMsg(res.error);
      } else {
        onNotify('当前已经是最新版本啦');
      }
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : String(e));
    } finally {
      setChecking(false);
    }
  };

  const handleOneClickUpdate = async () => {
    setErrMsg('');
    autoAppliedRef.current = false;
    setStage('downloading');
    setStatusMsg('正在并发测速，自动选择最快的国内高速线路...');
    try {
      const res = await api.downloadUpdate(updater.recommendedKey, true);
      onUpdaterChanged(res.status);
      startPolling();
    } catch (e: unknown) {
      stopPolling();
      setStage('error');
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const handleCancelDownload = async () => {
    stopPolling();
    try {
      const res = await api.cancelUpdateDownload();
      if (res.status) onUpdaterChanged(res.status);
    } catch {
      // ignore
    }
    setStage('idle');
    setStatusMsg('');
    setErrMsg('');
    onNotify('已取消本次下载');
  };

  const busy = stage === 'downloading' || stage === 'applying' || stage === 'restarting';
  const latestVer = updater.latestManifest?.version || updater.localVersion;
  const localDate = updater.localBuildTimeISO ? updater.localBuildTimeISO.slice(0, 10) : '';
  const latestDate = updater.latestManifest?.buildTimeISO ? updater.latestManifest.buildTimeISO.slice(0, 10) : '';
  const versionChanged = latestVer !== updater.localVersion;
  const latestCommit =
    !versionChanged && updater.latestManifest?.commit && updater.latestManifest.commit !== 'main'
      ? ` (${updater.latestManifest.commit.slice(0, 7)})`
      : '';
  const localCommit =
    !versionChanged && updater.localCommit && updater.localCommit !== 'dev'
      ? ` (${updater.localCommit.slice(0, 7)})`
      : '';

  const phase = updater.downloadPhase || (updater.downloadedBytes > 0 ? 'downloading' : 'connecting');
  const isConnecting = stage === 'downloading' && phase === 'connecting' && updater.downloadedBytes === 0;
  const isVerifying = stage === 'downloading' && phase === 'verifying';
  const rawPct =
    updater.totalBytes > 0 && updater.downloadedBytes > 0
      ? Math.min(99, Math.max(1, Math.round((updater.downloadedBytes * 100) / updater.totalBytes)))
      : Number.isFinite(updater.progressPct)
        ? updater.progressPct
        : 0;
  const safeRawPct = Number.isFinite(rawPct) ? rawPct : 0;
  const pct = stage === 'downloading' ? (isVerifying ? 99 : Math.max(0, Math.min(100, safeRawPct))) : 100;
  const speedText = formatSpeed(updater.downloadSpeedBps);
  const directPkgUrl =
    (updater.recommendedKey && updater.latestManifest?.packages?.[updater.recommendedKey]?.url) ||
    updater.portalUrl ||
    'https://zhifuxue.github.io/quantpulse/';

  const progressHeading =
    stage === 'applying'
      ? '正在原地替换旧程序...'
      : stage === 'restarting'
      ? '✅ 更新完成，正在自动重新打开软件...'
      : isConnecting
      ? '正在并发测速，挑选最快国内线路...'
      : isVerifying
      ? '下载完成，正在核对文件完整性...'
      : `正在下载 v${latestVer}（${pct}%）${speedText ? ` · ${speedText}` : ''}`;

  const progressSubText =
    stage === 'downloading'
      ? isConnecting
        ? updater.downloadSource || '同时测速多条国内免翻墙线路，最快线路接通后立即开始下载...'
        : isVerifying
        ? '正在检查安装包完整性，核对通过后自动覆盖重启...'
        : `当前线路：${updater.downloadSource || '国内高速线路'}${
            updater.downloadAttemptsTotal && updater.downloadAttemptsTotal > 1 && updater.downloadAttempt
              ? `（第 ${updater.downloadAttempt}/${updater.downloadAttemptsTotal} 路）`
              : ''
          }`
      : statusMsg;

  return (
    <div
      id="update-prompt-modal"
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 90,
        background: 'rgba(15, 23, 42, 0.45)',
        backdropFilter: 'blur(3px)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 16,
      }}
      onClick={() => {
        if (!busy) onClose();
      }}
    >
      <div
        className="qp-card"
        style={{
          width: '100%',
          maxWidth: 492,
          padding: '22px 24px',
          boxShadow: '0 20px 50px rgba(15, 23, 42, 0.22)',
          borderColor: updater.hasUpdate ? 'var(--accent)' : 'var(--border-strong)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, marginBottom: 14 }}>
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <h2 className="qp-card-title" style={{ fontSize: 18 }}>
                {updater.hasUpdate ? `🎉 发现新版本 v${latestVer}` : '版本检查与一键更新'}
              </h2>
              {updater.hasUpdate && <span className="qp-tag blue">有新版</span>}
            </div>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 5 }}>
              当前：<span className="mono">v{updater.localVersion}</span>
              {localDate ? ` (${localDate})` : ''}
              {localCommit}
              {updater.hasUpdate && (
                <>
                  {' → '}
                  <strong className="mono" style={{ color: 'var(--accent)' }}>
                    最新：v{latestVer}
                  </strong>
                  {latestDate ? <span style={{ color: 'var(--accent)' }}>{` (${latestDate})`}</span> : ''}
                  {latestCommit}
                </>
              )}
            </div>
          </div>
          {!busy && (
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              style={{ padding: '0 10px' }}
              onClick={onClose}
              aria-label="关闭更新窗口"
            >
              ✕
            </button>
          )}
        </div>

        {/* Plain reassurance box */}
        <div
          style={{
            background: 'var(--bg-canvas)',
            border: '1px solid var(--border-hairline)',
            borderRadius: 10,
            padding: '12px 14px',
            fontSize: 13,
            lineHeight: 1.6,
            color: 'var(--text-secondary)',
            marginBottom: 14,
          }}
        >
          {updater.hasUpdate ? (
            <>
              <div style={{ fontWeight: 650, color: 'var(--text-primary)', marginBottom: 4 }}>
                点一下下方按钮自动覆盖升级并重启（无需卸载、不占额外硬盘、持仓与设置 100% 保留）
              </div>
              <div>
                {updater.latestManifest?.notes ||
                  '包含全新高级持仓首页、国内高速多线一键更新与券商实盘自动重连优化。'}
              </div>
            </>
          ) : (
            <div style={{ color: 'var(--emerald)', fontWeight: 600 }}>
              {checking
                ? '正在并发连接多条线路检查新版本...'
                : `✅ 您当前已经是最新版本（v${updater.localVersion}${localDate ? ` · ${localDate}` : ''}）。每次启动及后台每 30 分钟都会自动检测，有新版会直接弹窗提醒。`}
            </div>
          )}
        </div>

        {/* Live Progress Bar during 1-Click Update */}
        {busy && (
          <div id="update-progress-panel" style={{ marginBottom: 16 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, fontSize: 12.5, marginBottom: 7 }}>
              <span id="update-progress-heading" style={{ fontWeight: 650, color: 'var(--text-primary)' }}>
                {progressHeading}
              </span>
              {stage === 'downloading' && updater.totalBytes > 0 && (
                <span id="update-progress-bytes" className="mono" style={{ color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                  {formatMB(updater.downloadedBytes)} / {formatMB(updater.totalBytes)}
                </span>
              )}
            </div>
            <div
              style={{
                height: 9,
                borderRadius: 999,
                background: 'var(--border-hairline)',
                overflow: 'hidden',
                position: 'relative',
              }}
            >
              {isConnecting ? (
                <div className="qp-progress-indeterminate" />
              ) : (
                <div
                  id="update-progress-bar"
                  className={stage === 'downloading' ? 'qp-progress-active' : ''}
                  style={{
                    width: `${pct}%`,
                    height: '100%',
                    borderRadius: 999,
                    background: stage === 'restarting' ? 'var(--emerald)' : 'var(--accent)',
                    transition: 'width 0.2s linear',
                  }}
                />
              )}
            </div>
            <div id="update-progress-sub" style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 7 }}>
              {progressSubText}
            </div>
          </div>
        )}

        {/* Friendly error banner with instant fallback */}
        {(errMsg || updater.checkError) && !busy && (
          <div
            style={{
              background: 'var(--danger-soft)',
              border: '1px solid var(--danger-border)',
              borderRadius: 9,
              padding: '10px 12px',
              fontSize: 12.5,
              color: 'var(--danger)',
              marginBottom: 14,
              lineHeight: 1.5,
            }}
          >
            {errMsg || updater.checkError}
          </div>
        )}

        {/* Clear Action Row */}
        <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
          {stage === 'downloading' && (
            <button
              type="button"
              id="btn-modal-cancel-download"
              className="qp-btn"
              onClick={handleCancelDownload}
            >
              取消下载
            </button>
          )}

          {!busy && (
            <a
              href={updater.hasUpdate ? directPkgUrl : updater.portalUrl || 'https://zhifuxue.github.io/quantpulse/'}
              target="_blank"
              rel="noreferrer"
              className="qp-btn"
              style={{ textDecoration: 'none' }}
            >
              {updater.hasUpdate ? '浏览器直接下载安装包 ↗' : '去官网下载覆盖安装 ↗'}
            </a>
          )}

          {!updater.hasUpdate && !busy && (
            <button type="button" className="qp-btn qp-btn-primary" disabled={checking} onClick={handleRecheck}>
              {checking ? '正在检查...' : '重新检查更新'}
            </button>
          )}

          {updater.hasUpdate && !busy && (
            <>
              <button type="button" className="qp-btn" onClick={onClose}>
                稍后提醒
              </button>
              {needsElev && onPrivilegeRequired && (
                <button
                  type="button"
                  id="btn-modal-update-elevate"
                  className="qp-btn"
                  style={{ borderColor: 'var(--amber)', color: 'var(--amber)', fontWeight: 650 }}
                  onClick={() => onPrivilegeRequired(errMsg || '更新程序目录需要系统管理员权限', '系统程序目录原地更新', true)}
                >
                  🛡️ 申请管理员权限
                </button>
              )}
              <button
                type="button"
                id="btn-modal-oneclick-update"
                className="qp-btn qp-btn-primary"
                style={{ fontWeight: 700, padding: '0 18px' }}
                onClick={handleOneClickUpdate}
              >
                {stage === 'error' ? '重试一键更新' : `立即升级到 v${latestVer}`}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
