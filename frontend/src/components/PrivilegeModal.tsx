import React, { useEffect, useRef, useState } from 'react';
import { api } from '../lib/api';
import type { PrivilegeStatus } from '../types/quant';

interface Props {
  open: boolean;
  reason: string;
  target?: string;
  privilege?: PrivilegeStatus;
  autoTrigger?: boolean;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

let lastAutoElevateMs = 0;

export const PrivilegeModal: React.FC<Props> = ({
  open,
  reason,
  target,
  privilege,
  autoTrigger = false,
  onClose,
  onNotify,
}) => {
  const [stage, setStage] = useState<'idle' | 'requesting' | 'restarting' | 'cancelled' | 'manual' | 'error'>('idle');
  const [statusMsg, setStatusMsg] = useState<string>('');
  const autoFiredRef = useRef<boolean>(false);

  useEffect(() => {
    if (!open) {
      setStage('idle');
      setStatusMsg('');
      autoFiredRef.current = false;
      return;
    }
    const now = Date.now();
    if (
      autoTrigger &&
      !autoFiredRef.current &&
      now - lastAutoElevateMs > 3000 &&
      privilege?.canElevate !== false &&
      !privilege?.isAdmin
    ) {
      autoFiredRef.current = true;
      lastAutoElevateMs = now;
      void handleRequestElevation();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, autoTrigger]);

  // After UAC elevation is approved, poll /api/health until the newly elevated Admin process takes over and reload seamlessly!
  useEffect(() => {
    if (stage !== 'restarting') return;
    let sawDown = false;
    const timer = window.setInterval(async () => {
      try {
        const r = await fetch('/api/health', { cache: 'no-store' });
        if (r.ok) {
          const payload = (await r.json().catch(() => null)) as { isAdmin?: boolean } | null;
          if (payload?.isAdmin || sawDown) {
            window.clearInterval(timer);
            window.location.reload();
          }
        }
      } catch {
        sawDown = true;
      }
    }, 900);
    return () => window.clearInterval(timer);
  }, [stage]);

  const handleRequestElevation = async () => {
    if (privilege?.canElevate === false) {
      setStage('manual');
      setStatusMsg('当前系统不支持自动拉起管理员授权弹窗，请手动使用管理员权限启动 QuantPulse。');
      return;
    }
    setStage('requesting');
    setStatusMsg('正在弹出系统管理员授权确认框，请在系统弹窗中点击「是 (Yes)」...');
    try {
      const res = await api.requestElevation(reason || '接管管理员权限运行的券商交易客户端');
      if (res.isAdmin) {
        onNotify(res.message || '当前已具备管理员权限');
        onClose();
        return;
      }
      if (res.elevating) {
        setStage('restarting');
        setStatusMsg(res.message || '✅ 您已同意管理员授权，正在无缝重启切换至管理员模式，持仓与策略 100% 保留...');
        onNotify('正在为您切换至管理员模式并自动重新打开...');
        return;
      }
      if (res.userCancelled) {
        setStage('cancelled');
        setStatusMsg(res.message || '您刚才在系统授权弹窗中点了「否」。点击下方按钮随时可重新申请。');
        return;
      }
      if (res.requiresManual) {
        setStage('manual');
        setStatusMsg(res.message || '请在系统设置中授予辅助功能权限，或右键本软件选择「以管理员身份运行」。');
        return;
      }
      setStage('error');
      setStatusMsg(res.message || '未能拉起管理员授权弹窗，请右键 QuantPulse 选择「以管理员身份运行」。');
    } catch (e: unknown) {
      setStage('error');
      setStatusMsg(e instanceof Error ? e.message : String(e));
    }
  };

  if (!open) return null;

  const busy = stage === 'requesting' || stage === 'restarting';
  const canElevate = privilege?.canElevate !== false;
  const isWin = !privilege?.os || privilege.os === 'windows';

  return (
    <div
      id="privilege-request-modal"
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 95,
        background: 'rgba(15, 23, 42, 0.5)',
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
          maxWidth: 496,
          padding: '22px 24px',
          boxShadow: '0 20px 50px rgba(15, 23, 42, 0.24)',
          borderColor: 'var(--amber)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, marginBottom: 14 }}>
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <h2 className="qp-card-title" style={{ fontSize: 18 }}>
                🛡️ 需要向您申请管理员权限
              </h2>
              <span
                className="qp-tag"
                style={{
                  background: 'var(--amber-soft)',
                  color: 'var(--amber)',
                  borderColor: 'var(--amber)',
                  fontSize: 11,
                }}
              >
                {isWin ? 'Windows 安全机制拦截' : '系统权限申请'}
              </span>
            </div>
            {target && (
              <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 5 }}>
                涉及对象：<strong>{target}</strong>
              </div>
            )}
          </div>
          {!busy && (
            <button
              type="button"
              className="qp-btn qp-btn-sm"
              style={{ padding: '0 10px' }}
              onClick={onClose}
              aria-label="关闭权限申请窗口"
            >
              ✕
            </button>
          )}
        </div>

        {/* Clear explanation box */}
        <div
          style={{
            background: 'var(--amber-soft)',
            border: '1px solid var(--amber)',
            borderRadius: 10,
            padding: '12px 14px',
            fontSize: 13,
            lineHeight: 1.65,
            color: 'var(--text-primary)',
            marginBottom: 14,
          }}
        >
          <div style={{ fontWeight: 650, marginBottom: 6 }}>
            为什么需要管理员权限？（我们绝不静默失败，主动向您说明原因）
          </div>
          <div style={{ color: 'var(--text-secondary)' }}>
            {reason ||
              '检测到券商交易客户端正在以 Windows 管理员身份运行，系统安全隔离机制禁止普通权限程序读取其持仓或代为自动下单。'}
          </div>
          <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 8 }}>
            点下方按钮后会弹出系统官方 UAC 确认框，点「是」后 QuantPulse 会自动重启并无缝恢复所有设置与策略，您的资金账号密码不会离开本机。
          </div>
        </div>

        {/* Live Status Banner */}
        {statusMsg && (
          <div
            id="privilege-status-banner"
            style={{
              background:
                stage === 'restarting'
                  ? 'var(--emerald-soft)'
                  : stage === 'requesting'
                    ? 'var(--accent-soft)'
                    : 'var(--danger-soft)',
              border: `1px solid ${
                stage === 'restarting'
                  ? 'var(--emerald-border)'
                  : stage === 'requesting'
                    ? 'var(--accent-border)'
                    : 'var(--danger-border)'
              }`,
              borderRadius: 9,
              padding: '10px 12px',
              fontSize: 12.5,
              color:
                stage === 'restarting'
                  ? 'var(--emerald)'
                  : stage === 'requesting'
                    ? 'var(--accent)'
                    : 'var(--danger)',
              marginBottom: 14,
              lineHeight: 1.55,
              fontWeight: 550,
            }}
          >
            {statusMsg}
          </div>
        )}

        {/* Action Row */}
        <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end', flexWrap: 'wrap' }}>
          {!busy && (
            <button type="button" id="btn-privilege-later" className="qp-btn" onClick={onClose}>
              暂不授权
            </button>
          )}
          <button
            type="button"
            id="btn-privilege-elevate-now"
            className="qp-btn qp-btn-primary"
            style={{ fontWeight: 700, padding: '0 18px' }}
            disabled={busy || !canElevate}
            onClick={handleRequestElevation}
          >
            {!canElevate
              ? '当前系统需手动管理员启动'
              : stage === 'restarting'
                ? '正在自动重启进入管理员模式...'
                : stage === 'requesting'
                  ? '请在系统弹窗中点「是」...'
                  : stage === 'cancelled' || stage === 'error'
                    ? '🛡️ 重新申请管理员权限'
                    : '🛡️ 立即向系统申请管理员权限'}
          </button>
        </div>
      </div>
    </div>
  );
};
