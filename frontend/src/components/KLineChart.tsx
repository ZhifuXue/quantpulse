import React, { useEffect, useRef, useState } from 'react';
import type { Bar, TradeMarker } from '../types/quant';

interface Props {
  bars: Bar[];
  trades?: TradeMarker[];
  height?: number;
  theme: 'light' | 'dark';
  colorScheme: 'cn_red_up' | 'intl_green_up';
  showEMA?: boolean;
  showVWAP?: boolean;
}

function calcEMA(values: number[], period: number): number[] {
  const out = new Array<number>(values.length);
  if (!values.length) return out;
  const k = 2 / (period + 1);
  out[0] = values[0];
  for (let i = 1; i < values.length; i++) {
    out[i] = values[i] * k + out[i - 1] * (1 - k);
  }
  return out;
}

function calcRollingVWAP(bars: Bar[], win: number): number[] {
  const out = new Array<number>(bars.length);
  for (let i = 0; i < bars.length; i++) {
    let pv = 0;
    let vv = 0;
    const start = Math.max(0, i - win + 1);
    for (let j = start; j <= i; j++) {
      const tp = (bars[j].high + bars[j].low + bars[j].close) / 3;
      const v = Math.max(1, bars[j].volume || 1);
      pv += tp * v;
      vv += v;
    }
    out[i] = vv > 0 ? pv / vv : bars[i].close;
  }
  return out;
}

export const KLineChart: React.FC<Props> = ({
  bars,
  trades = [],
  height = 380,
  theme,
  colorScheme,
  showEMA = true,
  showVWAP = false,
}) => {
  const wrapRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const [visibleCount, setVisibleCount] = useState<number>(110);

  const sliceStart = Math.max(0, bars.length - visibleCount);
  const visible = bars.slice(sliceStart);

  useEffect(() => {
    const canvas = canvasRef.current;
    const wrap = wrapRef.current;
    if (!canvas || !wrap) return;

    const draw = () => {
      const width = wrap.clientWidth || 720;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.floor(width * dpr);
      canvas.height = Math.floor(height * dpr);
      canvas.style.width = `${width}px`;
      canvas.style.height = `${height}px`;

      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.scale(dpr, dpr);

      const isDark = theme === 'dark';
      const upColor = colorScheme === 'cn_red_up' ? (isDark ? '#f04438' : '#d92d20') : (isDark ? '#22c55e' : '#099250');
      const dnColor = colorScheme === 'cn_red_up' ? (isDark ? '#12b76a' : '#099250') : (isDark ? '#ef4444' : '#d92d20');
      const gridColor = isDark ? 'rgba(148,163,184,0.10)' : 'rgba(15,23,42,0.06)';
      const textColor = isDark ? '#94a3b8' : '#64748b';
      const bg = isDark ? '#131922' : '#ffffff';

      ctx.fillStyle = bg;
      ctx.fillRect(0, 0, width, height);

      if (visible.length === 0) {
        ctx.fillStyle = textColor;
        ctx.font = '13px Inter, sans-serif';
        ctx.textAlign = 'center';
        ctx.fillText('正在加载实时行情 K 线...', width / 2, height / 2);
        return;
      }

      const padL = 12;
      const padR = 72;
      const padT = 16;
      const padB = 26;
      const chartW = Math.max(80, width - padL - padR);
      const totalH = height - padT - padB;
      const priceH = totalH * 0.77;
      const volTop = padT + priceH + 10;
      const volH = totalH * 0.19;

      let minP = Infinity;
      let maxP = -Infinity;
      let maxV = 1;
      for (const b of visible) {
        if (b.low < minP) minP = b.low;
        if (b.high > maxP) maxP = b.high;
        if (b.volume > maxV) maxV = b.volume;
      }
      const range = Math.max(maxP - minP, maxP * 0.005, 1e-6);
      minP -= range * 0.06;
      maxP += range * 0.06;

      const yOf = (p: number) => padT + ((maxP - p) / (maxP - minP)) * priceH;
      const step = chartW / visible.length;
      const bodyW = Math.max(2, Math.min(11, step * 0.68));
      const xOf = (i: number) => padL + i * step + step * 0.5;

      // Horizontal price grid
      ctx.strokeStyle = gridColor;
      ctx.lineWidth = 1;
      ctx.font = '11px JetBrains Mono, monospace';
      ctx.fillStyle = textColor;
      ctx.textAlign = 'left';
      for (let g = 0; g <= 4; g++) {
        const y = padT + (priceH * g) / 4;
        const pVal = maxP - ((maxP - minP) * g) / 4;
        ctx.beginPath();
        ctx.moveTo(padL, Math.round(y) + 0.5);
        ctx.lineTo(padL + chartW, Math.round(y) + 0.5);
        ctx.stroke();
        const decimals = pVal < 10 ? 4 : pVal < 1000 ? 2 : 2;
        ctx.fillText(pVal.toFixed(decimals), padL + chartW + 8, y + 4);
      }

      // Volume bars
      for (let i = 0; i < visible.length; i++) {
        const b = visible[i];
        const isUp = b.close >= b.open;
        const vh = Math.max(1, (b.volume / maxV) * volH);
        const x = xOf(i);
        ctx.fillStyle = isUp ? `${upColor}44` : `${dnColor}44`;
        ctx.fillRect(x - bodyW / 2, volTop + volH - vh, bodyW, vh);
      }

      // Candlesticks
      for (let i = 0; i < visible.length; i++) {
        const b = visible[i];
        const isUp = b.close >= b.open;
        const color = isUp ? upColor : dnColor;
        const x = Math.round(xOf(i)) + 0.5;
        const yH = yOf(b.high);
        const yL = yOf(b.low);
        const yO = yOf(b.open);
        const yC = yOf(b.close);

        ctx.strokeStyle = color;
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.moveTo(x, yH);
        ctx.lineTo(x, yL);
        ctx.stroke();

        const top = Math.min(yO, yC);
        const h = Math.max(1.5, Math.abs(yC - yO));
        ctx.fillStyle = color;
        ctx.fillRect(x - bodyW / 2, top, bodyW, h);
      }

      // Indicator overlays computed over full bars then sliced cleanly
      if (showEMA && bars.length > 5) {
        const closes = bars.map((b) => b.close);
        const ema20 = calcEMA(closes, 20).slice(sliceStart);
        const ema60 = calcEMA(closes, 60).slice(sliceStart);
        const drawLine = (arr: number[], stroke: string) => {
          ctx.strokeStyle = stroke;
          ctx.lineWidth = 1.5;
          ctx.beginPath();
          for (let i = 0; i < arr.length; i++) {
            const x = xOf(i);
            const y = yOf(arr[i]);
            if (i === 0) ctx.moveTo(x, y);
            else ctx.lineTo(x, y);
          }
          ctx.stroke();
        };
        drawLine(ema20, isDark ? '#60a5fa' : '#2563eb');
        drawLine(ema60, '#f59e0b');
      }

      if (showVWAP && bars.length > 5) {
        const vwap = calcRollingVWAP(bars, 20).slice(sliceStart);
        ctx.strokeStyle = '#0ea5e9';
        ctx.lineWidth = 1.5;
        ctx.setLineDash([4, 3]);
        ctx.beginPath();
        for (let i = 0; i < vwap.length; i++) {
          const x = xOf(i);
          const y = yOf(vwap[i]);
          if (i === 0) ctx.moveTo(x, y);
          else ctx.lineTo(x, y);
        }
        ctx.stroke();
        ctx.setLineDash([]);
      }

      // Strategy Buy / Sell Trade Markers
      if (trades.length > 0) {
        for (const tr of trades) {
          const localIdx = tr.index - sliceStart;
          if (localIdx < 0 || localIdx >= visible.length) continue;
          const x = xOf(localIdx);
          const b = visible[localIdx];
          if (tr.side === 'BUY') {
            const y = yOf(b.low) + 12;
            ctx.fillStyle = isDark ? '#60a5fa' : '#1d5bff';
            ctx.beginPath();
            ctx.moveTo(x, y - 7);
            ctx.lineTo(x - 5, y + 3);
            ctx.lineTo(x + 5, y + 3);
            ctx.closePath();
            ctx.fill();
          } else {
            const y = yOf(b.high) - 12;
            ctx.fillStyle = '#f97316';
            ctx.beginPath();
            ctx.moveTo(x, y + 7);
            ctx.lineTo(x - 5, y - 3);
            ctx.lineTo(x + 5, y - 3);
            ctx.closePath();
            ctx.fill();
          }
        }
      }

      // X-axis date labels (responsive spacing to prevent overlap on narrow canvases)
      ctx.fillStyle = textColor;
      ctx.font = '10.5px JetBrains Mono, monospace';
      ctx.textAlign = 'center';
      const maxLabels = Math.max(2, Math.floor(chartW / 96));
      const labelStep = Math.max(1, Math.ceil(visible.length / maxLabels));
      for (let i = Math.floor(labelStep / 2); i < visible.length; i += labelStep) {
        const x = xOf(i);
        if (x < padL + 36 || x > padL + chartW - 28) continue;
        const lbl = (visible[i].timeStr || '').slice(0, 10);
        ctx.fillText(lbl, x, height - 8);
      }

      // Interactive Crosshair
      if (hoverIdx !== null && hoverIdx >= 0 && hoverIdx < visible.length) {
        const x = Math.round(xOf(hoverIdx)) + 0.5;
        const y = Math.round(yOf(visible[hoverIdx].close)) + 0.5;
        ctx.strokeStyle = isDark ? 'rgba(226,232,240,0.32)' : 'rgba(15,23,42,0.28)';
        ctx.lineWidth = 1;
        ctx.setLineDash([3, 3]);
        ctx.beginPath();
        ctx.moveTo(x, padT);
        ctx.lineTo(x, height - padB);
        ctx.moveTo(padL, y);
        ctx.lineTo(padL + chartW, y);
        ctx.stroke();
        ctx.setLineDash([]);
      }
    };

    draw();
    const ro = new ResizeObserver(draw);
    ro.observe(wrap);
    return () => ro.disconnect();
  }, [bars, visible, trades, height, theme, colorScheme, showEMA, showVWAP, hoverIdx, sliceStart]);

  const activeBar = hoverIdx !== null && visible[hoverIdx] ? visible[hoverIdx] : visible[visible.length - 1];

  const handleMove = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const x = e.clientX - rect.left - 12;
    const chartW = Math.max(80, rect.width - 84);
    if (x < 0 || x > chartW || visible.length === 0) {
      setHoverIdx(null);
      return;
    }
    const idx = Math.min(visible.length - 1, Math.max(0, Math.floor((x / chartW) * visible.length)));
    setHoverIdx(idx);
  };

  return (
    <div ref={wrapRef} style={{ position: 'relative', width: '100%' }}>
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
          marginBottom: 8,
          flexWrap: 'wrap',
          fontSize: 12,
        }}
      >
        <div className="mono" style={{ display: 'flex', gap: 12, flexWrap: 'wrap', color: 'var(--text-secondary)' }}>
          {activeBar ? (
            <>
              <span>{activeBar.timeStr}</span>
              <span>开 <strong style={{ color: 'var(--text-primary)' }}>{activeBar.open.toFixed(activeBar.open < 10 ? 4 : 2)}</strong></span>
              <span>高 <strong className="pos">{activeBar.high.toFixed(activeBar.high < 10 ? 4 : 2)}</strong></span>
              <span>低 <strong className="neg">{activeBar.low.toFixed(activeBar.low < 10 ? 4 : 2)}</strong></span>
              <span>收 <strong style={{ color: 'var(--text-primary)' }}>{activeBar.close.toFixed(activeBar.close < 10 ? 4 : 2)}</strong></span>
              <span>量 <strong>{Math.round(activeBar.volume).toLocaleString()}</strong></span>
            </>
          ) : (
            <span>等待 K 线数据...</span>
          )}
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {showEMA && (
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
              <span style={{ color: 'var(--accent)' }}>● EMA20</span>{' '}
              <span style={{ color: '#f59e0b' }}>● EMA60</span>
            </span>
          )}
          {showVWAP && <span style={{ fontSize: 11, color: '#0ea5e9' }}>--- VWAP</span>}
          <button className="qp-btn qp-btn-sm" onClick={() => setVisibleCount((c) => Math.max(40, c - 30))}>+</button>
          <button className="qp-btn qp-btn-sm" onClick={() => setVisibleCount((c) => Math.min(bars.length || 240, c + 30))}>-</button>
        </div>
      </div>
      <canvas
        ref={canvasRef}
        onMouseMove={handleMove}
        onMouseLeave={() => setHoverIdx(null)}
        style={{ display: 'block', borderRadius: 8, cursor: 'crosshair' }}
      />
    </div>
  );
};
