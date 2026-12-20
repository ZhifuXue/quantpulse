import React, { useEffect, useRef, useState } from 'react';
import type { EquityPoint } from '../types/quant';

interface Props {
  points: EquityPoint[];
  height?: number;
  theme: 'light' | 'dark';
  showBenchmark?: boolean;
}

export const EquityChart: React.FC<Props> = ({
  points,
  height = 230,
  theme,
  showBenchmark = true,
}) => {
  const wrapRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    const wrap = wrapRef.current;
    if (!canvas || !wrap) return;

    const draw = () => {
      const width = wrap.clientWidth || 640;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.floor(width * dpr);
      canvas.height = Math.floor(height * dpr);
      canvas.style.width = `${width}px`;
      canvas.style.height = `${height}px`;

      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.scale(dpr, dpr);

      const isDark = theme === 'dark';
      const bg = isDark ? '#131922' : '#ffffff';
      const gridColor = isDark ? 'rgba(148,163,184,0.10)' : 'rgba(15,23,42,0.06)';
      const textColor = isDark ? '#94a3b8' : '#64748b';
      const lineColor = isDark ? '#3b82f6' : '#1d5bff';

      ctx.fillStyle = bg;
      ctx.fillRect(0, 0, width, height);

      if (points.length < 2) {
        ctx.fillStyle = textColor;
        ctx.font = '12.5px Inter, sans-serif';
        ctx.textAlign = 'center';
        ctx.fillText('完成首笔交易或点击回测后将实时绘制净值与回撤曲线', width / 2, height / 2);
        return;
      }

      const padL = 10;
      const padR = 76;
      const padT = 14;
      const padB = 24;
      const chartW = width - padL - padR;
      const eqH = (height - padT - padB) * 0.74;
      const ddTop = padT + eqH + 10;
      const ddH = (height - padT - padB) * 0.21;

      let minE = Infinity;
      let maxE = -Infinity;
      let maxDD = 1;
      for (const p of points) {
        if (p.equity < minE) minE = p.equity;
        if (p.equity > maxE) maxE = p.equity;
        if (showBenchmark && p.benchmark) {
          if (p.benchmark < minE) minE = p.benchmark;
          if (p.benchmark > maxE) maxE = p.benchmark;
        }
        if (p.drawdownPct > maxDD) maxDD = p.drawdownPct;
      }
      const rng = Math.max(maxE - minE, maxE * 0.01, 1);
      minE -= rng * 0.08;
      maxE += rng * 0.08;

      const xOf = (i: number) => padL + (i / (points.length - 1)) * chartW;
      const yOf = (v: number) => padT + ((maxE - v) / (maxE - minE)) * eqH;

      // Grid
      ctx.strokeStyle = gridColor;
      ctx.fillStyle = textColor;
      ctx.font = '10.5px JetBrains Mono, monospace';
      ctx.textAlign = 'left';
      for (let g = 0; g <= 3; g++) {
        const y = padT + (eqH * g) / 3;
        const val = maxE - ((maxE - minE) * g) / 3;
        ctx.beginPath();
        ctx.moveTo(padL, Math.round(y) + 0.5);
        ctx.lineTo(padL + chartW, Math.round(y) + 0.5);
        ctx.stroke();
        ctx.fillText(val >= 10000 ? `${(val / 10000).toFixed(2)}万` : val.toFixed(0), padL + chartW + 8, y + 4);
      }

      // Benchmark dashed line
      if (showBenchmark && points.some((p) => (p.benchmark || 0) > 0)) {
        ctx.strokeStyle = isDark ? 'rgba(148,163,184,0.45)' : 'rgba(100,116,139,0.42)';
        ctx.lineWidth = 1.3;
        ctx.setLineDash([4, 4]);
        ctx.beginPath();
        points.forEach((p, i) => {
          const x = xOf(i);
          const y = yOf(p.benchmark || p.equity);
          if (i === 0) ctx.moveTo(x, y);
          else ctx.lineTo(x, y);
        });
        ctx.stroke();
        ctx.setLineDash([]);
      }

      // Strategy Equity Area Fill
      const grad = ctx.createLinearGradient(0, padT, 0, padT + eqH);
      grad.addColorStop(0, isDark ? 'rgba(59,130,246,0.24)' : 'rgba(29,91,255,0.16)');
      grad.addColorStop(1, 'rgba(29,91,255,0.0)');
      ctx.fillStyle = grad;
      ctx.beginPath();
      points.forEach((p, i) => {
        const x = xOf(i);
        const y = yOf(p.equity);
        if (i === 0) ctx.moveTo(x, y);
        else ctx.lineTo(x, y);
      });
      ctx.lineTo(xOf(points.length - 1), padT + eqH);
      ctx.lineTo(xOf(0), padT + eqH);
      ctx.closePath();
      ctx.fill();

      // Strategy Equity Stroke
      ctx.strokeStyle = lineColor;
      ctx.lineWidth = 2;
      ctx.beginPath();
      points.forEach((p, i) => {
        const x = xOf(i);
        const y = yOf(p.equity);
        if (i === 0) ctx.moveTo(x, y);
        else ctx.lineTo(x, y);
      });
      ctx.stroke();

      // Underwater Drawdown Area
      ctx.fillStyle = isDark ? 'rgba(239,68,68,0.22)' : 'rgba(220,38,38,0.14)';
      ctx.beginPath();
      ctx.moveTo(xOf(0), ddTop);
      points.forEach((p, i) => {
        const x = xOf(i);
        const y = ddTop + (Math.min(p.drawdownPct, maxDD) / maxDD) * ddH;
        ctx.lineTo(x, y);
      });
      ctx.lineTo(xOf(points.length - 1), ddTop);
      ctx.closePath();
      ctx.fill();

      ctx.fillStyle = textColor;
      ctx.fillText(`-${maxDD.toFixed(1)}% DD`, padL + chartW + 8, ddTop + ddH);

      // Hover Crosshair
      if (hoverIdx !== null && points[hoverIdx]) {
        const x = xOf(hoverIdx);
        const y = yOf(points[hoverIdx].equity);
        ctx.strokeStyle = isDark ? 'rgba(226,232,240,0.3)' : 'rgba(15,23,42,0.25)';
        ctx.setLineDash([3, 3]);
        ctx.beginPath();
        ctx.moveTo(x, padT);
        ctx.lineTo(x, ddTop + ddH);
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.fillStyle = lineColor;
        ctx.beginPath();
        ctx.arc(x, y, 4, 0, Math.PI * 2);
        ctx.fill();
      }
    };

    draw();
    const ro = new ResizeObserver(draw);
    ro.observe(wrap);
    return () => ro.disconnect();
  }, [points, height, theme, showBenchmark, hoverIdx]);

  const active = hoverIdx !== null && points[hoverIdx] ? points[hoverIdx] : points[points.length - 1];

  return (
    <div ref={wrapRef} style={{ width: '100%' }}>
      {active && (
        <div className="mono" style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, color: 'var(--text-secondary)', marginBottom: 6 }}>
          <span>
            {active.timeStr} · 策略净值 <strong style={{ color: 'var(--accent)' }}>{active.equity.toLocaleString(undefined, { maximumFractionDigits: 2 })}</strong>
            {showBenchmark && active.benchmark ? (
              <> · 基准 <strong style={{ color: 'var(--text-secondary)' }}>{active.benchmark.toLocaleString(undefined, { maximumFractionDigits: 2 })}</strong></>
            ) : null}
          </span>
          <span>回撤 <strong className="neg">-{active.drawdownPct.toFixed(2)}%</strong></span>
        </div>
      )}
      <canvas
        ref={canvasRef}
        onMouseMove={(e) => {
          const rect = e.currentTarget.getBoundingClientRect();
          const x = e.clientX - rect.left - 10;
          const chartW = Math.max(50, rect.width - 86);
          if (points.length < 2 || x < 0 || x > chartW) {
            setHoverIdx(null);
            return;
          }
          setHoverIdx(Math.round((x / chartW) * (points.length - 1)));
        }}
        onMouseLeave={() => setHoverIdx(null)}
        style={{ display: 'block', borderRadius: 8, cursor: 'crosshair' }}
      />
    </div>
  );
};
