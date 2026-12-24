import React, { useEffect, useRef, useState } from 'react';
import { api } from '../lib/api';
import type { UpdaterStatus } from '../types/quant';

interface Props {
  open: boolean;
  updater: UpdaterStatus;
  onUpdaterChanged: (u: UpdaterStatus) => void;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

function formatMB(bytes: number): string {
  if (!bytes || bytes <= 0) return '';
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export const UpdatePromptModal: React.FC<Props> = ({
  open,
  updater,
  onUpdaterChanged,
  onClose,
  onNotify,
}) => {
  const [checking, setChecking] = useState(false);
  const [stage, setStage] = useState<'idle' | 'downloading' | 'applying' | 'restarting' | 'error'>('idle');
  const [errMsg, setErrMsg] = useState('');
  const [statusMsg, setStatusMsg] = useState('');
  const pollRef = useRef<number | null>(null);
  const autoAppliedRef = useRef(false);

  const stopPolling = () => {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  };

  useEffect(() => {
    return () => stopPolling();
  }, []);

  useEffect(() => {
    if (!open) {
      stopPolling();
      autoAppliedRef.current = false;
      if (stage === 'error') {
        setStage('idle');
        setErrMsg('');
      }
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
    if (stage !== 'downloading') return;
    if (updater.downloadState === 'error') {
      stopPolling();
      setStage('error');
      setErrMsg(updater.downloadError || '下载新版失败，请检查网络或点击下方去官网下载覆盖安装');
      return;
    }
    if (updater.downloadState === 'ready' && !autoAppliedRef.current) {
      autoAppliedRef.current = true;
      stopPolling();
      setStage('applying');
      setStatusMsg('下载与安全校验完成，正在原地替换旧程序并自动重启...');
      api
        .applyUpdate(false)
        .then((res) => {
          setStage('restarting');
          setStatusMsg(res.result.message || '正在自动重启进入新版本，请稍候 3 秒...');
          onNotify('正在为您原地更新并重启，持仓与设置 100% 保留');
        })
        .catch((e: unknown) => {
          setStage('error');
          setErrMsg(e instanceof Error ? e.message : String(e));
        });
    }
  }, [updater.downloadState, updater.downloadError, stage, onNotify]);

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
    setStatusMsg('正在连接高速线路下载新版本（支持国内免翻墙镜像自动切换）...');
    try {
      const res = await api.downloadUpdate(updater.recommendedKey, true);
      onUpdaterChanged(res.status);
      stopPolling();
      pollRef.current = window.setInterval(async () => {
        try {
          const stRes = await api.getUpdaterStatus();
          if (stRes.status) onUpdaterChanged(stRes.status);
        } catch {
          // ignore transient poll error while restarting
        }
      }, 450);
    } catch (e: unknown) {
      stopPolling();
      setStage('error');
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const busy = stage === 'downloading' || stage === 'applying' || stage === 'restarting';
  const latestVer = updater.latestManifest?.version || updater.localVersion;
  const localDate = updater.localBuildTimeISO ? updater.localBuildTimeISO.slice(0, 10) : '';
  const latestDate = updater.latestManifest?.buildTimeISO ? updater.latestManifest.buildTimeISO.slice(0, 10) : '';
  const latestCommit = updater.latestManifest?.commit ? ` (${updater.latestManifest.commit.slice(0, 7)})` : '';
  const localCommit = updater.localCommit && updater.localCommit !== 'dev' ? ` (${updater.localCommit.slice(0, 7)})` : '';
  const pct = Math.max(2, Math.min(100, updater.progressPct || 0));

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
          maxWidth: 480,
          padding: '22px 24px',
          boxShadow: '0 20px 50px rgba(15, 23, 42, 0.22)',
          borderColor: updater.hasUpdate ? 'var(--accent)' : 'var(--border-strong)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, marginBottom: 14 }}>
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <h2 className="qp-card-title" style={{ fontSize: 18 }}>
                {updater.hasUpdate ? '🎉 发现新版本，建议立即升级' : '版本检查与一键更新'}
              </h2>
              {updater.hasUpdate && <span className="qp-tag blue">有新版</span>}
            </div>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 4 }}>
              当前：v{updater.localVersion}{localDate ? ` · ${localDate}` : ''}{localCommit}
              {updater.hasUpdate && (
                <>
                  {' → '}
                  <strong style={{ color: 'var(--accent)' }}>
                    最新：v{latestVer}{latestDate ? ` · ${latestDate}` : ''}{latestCommit}
                  </strong>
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
                  '包含最新界面简化、券商一键直连优化与自动托管稳定性升级。'}
              </div>
            </>
          ) : (
            <div style={{ color: 'var(--emerald)', fontWeight: 600 }}>
              {checking
                ? '正在并发连接多条线路检查新版本...'
                : `✅ 您当前已经是最新版本（v${latestVer}${latestDate ? ` · ${latestDate}` : ''}）。每次启动及后台每 30 分钟都会自动检测，有新版会直接弹窗提醒。`}
            </div>
          )}
        </div>

        {/* Live Progress Bar during 1-Click Update */}
        {busy && (
          <div style={{ marginBottom: 16 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12.5, marginBottom: 6 }}>
              <span style={{ fontWeight: 600, color: 'var(--text-primary)' }}>
                {stage === 'downloading'
                  ? `正在下载新版本（${pct}%）...`
                  : stage === 'applying'
                  ? '正在校验并原地替换程序...'
                  : '✅ 更新完成，正在自动重新打开软件...'}
              </span>
              {stage === 'downloading' && updater.totalBytes > 0 && (
                <span className="mono" style={{ color: 'var(--text-muted)' }}>
                  {formatMB(updater.downloadedBytes)} / {formatMB(updater.totalBytes)}
                </span>
              )}
            </div>
            <div
              style={{
                height: 8,
                borderRadius: 999,
                background: 'var(--border-hairline)',
                overflow: 'hidden',
              }}
            >
              <div
                style={{
                  width: `${stage === 'downloading' ? pct : 100}%`,
                  height: '100%',
                  background: stage === 'restarting' ? 'var(--emerald)' : 'var(--accent)',
                  transition: 'width 0.25s ease',
                }}
              />
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 6 }}>{statusMsg}</div>
          </div>
        )}

        {/* Friendly error banner with instant fallback */}
        {(errMsg || updater.checkError) && !busy && (
          <div
            style={{
              background: 'rgba(220, 38, 38, 0.08)',
              border: '1px solid rgba(220, 38, 38, 0.25)',
              borderRadius: 9,
              padding: '10px 12px',
              fontSize: 12.5,
              color: '#dc2626',
              marginBottom: 14,
              lineHeight: 1.5,
            }}
          >
            {errMsg || updater.checkError}
          </div>
        )}

        {/* Single Clear Action Row */}
        <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
          {!busy && (
            <a
              href={updater.portalUrl || 'https://zhifuxue.github.io/quantpulse/'}
              target="_blank"
              rel="noreferrer"
              className="qp-btn"
              style={{ textDecoration: 'none' }}
            >
              去官网下载覆盖安装 ↗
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
              <button
                type="button"
                id="btn-modal-oneclick-update"
                className="qp-btn qp-btn-primary"
                style={{ fontWeight: 700, padding: '0 18px' }}
                onClick={handleOneClickUpdate}
              >
                {stage === 'error' ? '重试一键更新' : '立即一键更新并重启'}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
