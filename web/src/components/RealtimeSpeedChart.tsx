import React, { useMemo, useState } from 'react';
import { Space, Typography } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined } from '@ant-design/icons';
import { SpeedPoint } from '../types';
import { formatSpeed } from '../utils/format';
import { useApp } from '../context/AppContext';

const { Text } = Typography;

interface Props {
  points: SpeedPoint[];
  txRateBps: number;
  rxRateBps: number;
  peakTxRateBps: number;
  peakRxRateBps: number;
  isDark: boolean;
}

export const RealtimeSpeedChart: React.FC<Props> = ({
  points,
  txRateBps,
  rxRateBps,
  peakTxRateBps,
  peakRxRateBps,
  isDark,
}) => {
  const { t } = useApp();
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  const safePoints = useMemo(() => {
    if (points && points.length >= 2) return points;
    return Array.from({ length: 60 }, (_, i) => ({
      ts: i,
      time: '',
      tx_bps: 0,
      rx_bps: 0,
      active_conns: 0,
      requests: 0,
    }));
  }, [points]);

  const maxBps = useMemo(() => {
    let m = 0;
    for (const p of safePoints) {
      if (p.rx_bps > m) m = p.rx_bps;
      if (p.tx_bps > m) m = p.tx_bps;
    }
    return m > 0 ? m * 1.15 : 1024;
  }, [safePoints]);

  const W = 560;
  const H = 140;
  const padT = 10;
  const padB = 4;
  const plotH = H - padT - padB;

  const { rxLine, rxArea, txLine, txArea, pctCoords } = useMemo(() => {
    const n = safePoints.length;
    const stepX = n > 1 ? W / (n - 1) : W;
    const c: Array<{ xPct: number; yRxPct: number; yTxPct: number }> = [];
    const rxPts: string[] = [];
    const txPts: string[] = [];

    for (let i = 0; i < n; i++) {
      const p = safePoints[i];
      const x = i * stepX;
      const yRx = padT + plotH - Math.min(1, p.rx_bps / maxBps) * plotH;
      const yTx = padT + plotH - Math.min(1, p.tx_bps / maxBps) * plotH;
      c.push({
        xPct: (x / W) * 100,
        yRxPct: (yRx / H) * 100,
        yTxPct: (yTx / H) * 100,
      });
      rxPts.push(`${x.toFixed(1)},${yRx.toFixed(1)}`);
      txPts.push(`${x.toFixed(1)},${yTx.toFixed(1)}`);
    }

    const baseY = (padT + plotH).toFixed(1);

    return {
      rxLine: rxPts.join(' '),
      rxArea: `0,${baseY} ${rxPts.join(' ')} ${W},${baseY}`,
      txLine: txPts.join(' '),
      txArea: `0,${baseY} ${txPts.join(' ')} ${W},${baseY}`,
      pctCoords: c,
    };
  }, [safePoints, maxBps, plotH]);

  const hovered = hoverIdx !== null && safePoints[hoverIdx] ? safePoints[hoverIdx] : null;
  const hoveredPct = hoverIdx !== null && pctCoords[hoverIdx] ? pctCoords[hoverIdx] : null;

  const handleMouseMove = (e: React.MouseEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const idx = Math.round(ratio * (safePoints.length - 1));
    setHoverIdx(idx);
  };

  const tickIndices = useMemo(() => {
    const last = safePoints.length - 1;
    if (last <= 0) return [0];
    return [0, Math.round(last * 0.25), Math.round(last * 0.5), Math.round(last * 0.75), last];
  }, [safePoints.length]);

  const gridStroke = isDark ? 'rgba(255,255,255,0.07)' : 'rgba(0,0,0,0.06)';
  const labelColor = isDark ? 'rgba(255,255,255,0.45)' : 'rgba(0,0,0,0.45)';

  return (
    <div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          flexWrap: 'wrap',
          gap: 8,
          marginBottom: 14,
        }}
      >
        <Space size={16} wrap>
          <span style={{ fontSize: 13 }}>
            <ArrowDownOutlined style={{ color: '#13c2c2', marginRight: 4 }} />
            <Text type="secondary">{t('hourlyDownload')}: </Text>
            <Text strong style={{ color: '#13c2c2' }}>
              {formatSpeed(rxRateBps)}
            </Text>
          </span>
          <span style={{ fontSize: 13 }}>
            <ArrowUpOutlined style={{ color: '#1677ff', marginRight: 4 }} />
            <Text type="secondary">{t('hourlyUpload')}: </Text>
            <Text strong style={{ color: '#1677ff' }}>
              {formatSpeed(txRateBps)}
            </Text>
          </span>
        </Space>
        <Text type="secondary" style={{ fontSize: 12 }}>
          {t('peakLabel')}: ↓ {formatSpeed(peakRxRateBps)} · ↑ {formatSpeed(peakTxRateBps)}
        </Text>
      </div>

      <div
        style={{
          height: 170,
          display: 'flex',
          flexDirection: 'column',
          borderRadius: 10,
          padding: '4px 8px 4px',
          background: isDark ? 'rgba(255,255,255,0.025)' : '#fafbfd',
          border: isDark ? '1px solid rgba(255,255,255,0.06)' : '1px solid #f0f0f0',
          overflow: 'hidden',
        }}
      >
        {/* Plot Area (SVG only for lines/areas; HTML overlay for crisp unstretched dots & tooltips) */}
        <div
          style={{ position: 'relative', flex: 1, minHeight: 0, cursor: 'crosshair' }}
          onMouseMove={handleMouseMove}
          onMouseLeave={() => setHoverIdx(null)}
        >
          <svg
            viewBox={`0 0 ${W} ${H}`}
            preserveAspectRatio="none"
            style={{ width: '100%', height: '100%', display: 'block' }}
          >
            <defs>
              <linearGradient id="c2pRxGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="#13c2c2" stopOpacity={isDark ? 0.34 : 0.25} />
                <stop offset="100%" stopColor="#13c2c2" stopOpacity={0.02} />
              </linearGradient>
              <linearGradient id="c2pTxGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="#1677ff" stopOpacity={isDark ? 0.28 : 0.2} />
                <stop offset="100%" stopColor="#1677ff" stopOpacity={0.02} />
              </linearGradient>
            </defs>

            {[0, 0.5, 1].map((frac) => {
              const y = padT + plotH * frac;
              return (
                <line
                  key={frac}
                  x1={0}
                  y1={y}
                  x2={W}
                  y2={y}
                  stroke={gridStroke}
                  strokeDasharray={frac === 1 ? undefined : '3 3'}
                  strokeWidth={1}
                  vectorEffect="non-scaling-stroke"
                />
              );
            })}

            <polygon points={rxArea} fill="url(#c2pRxGrad)" />
            <polygon points={txArea} fill="url(#c2pTxGrad)" />

            <polyline
              points={rxLine}
              fill="none"
              stroke="#13c2c2"
              strokeWidth={1.8}
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
            />
            <polyline
              points={txLine}
              fill="none"
              stroke="#1677ff"
              strokeWidth={1.6}
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
            />
          </svg>

          {/* Crisp unstretched hover vertical line & circular markers */}
          {hoveredPct && (
            <>
              <div
                style={{
                  position: 'absolute',
                  top: 4,
                  bottom: 4,
                  left: `${hoveredPct.xPct}%`,
                  width: 1,
                  borderLeft: `1px dashed ${isDark ? 'rgba(255,255,255,0.28)' : 'rgba(0,0,0,0.22)'}`,
                  pointerEvents: 'none',
                }}
              />
              <div
                style={{
                  position: 'absolute',
                  left: `${hoveredPct.xPct}%`,
                  top: `${hoveredPct.yRxPct}%`,
                  width: 7,
                  height: 7,
                  borderRadius: '50%',
                  background: '#13c2c2',
                  transform: 'translate(-50%, -50%)',
                  pointerEvents: 'none',
                }}
              />
              <div
                style={{
                  position: 'absolute',
                  left: `${hoveredPct.xPct}%`,
                  top: `${hoveredPct.yTxPct}%`,
                  width: 6,
                  height: 6,
                  borderRadius: '50%',
                  background: '#1677ff',
                  transform: 'translate(-50%, -50%)',
                  pointerEvents: 'none',
                }}
              />
            </>
          )}

          {/* Scale label top-right */}
          <div
            style={{
              position: 'absolute',
              top: 4,
              right: 2,
              fontSize: 10,
              fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
              color: labelColor,
              pointerEvents: 'none',
            }}
          >
            {formatSpeed(maxBps === 1024 && peakRxRateBps === 0 && peakTxRateBps === 0 ? 0 : maxBps)}
          </div>

          {/* Hover tooltip */}
          {hovered && hoveredPct && (
            <div
              style={{
                position: 'absolute',
                top: 6,
                left: hoveredPct.xPct > 55 ? 6 : undefined,
                right: hoveredPct.xPct <= 55 ? 6 : undefined,
                padding: '6px 10px',
                borderRadius: 6,
                fontSize: 11,
                lineHeight: 1.55,
                pointerEvents: 'none',
                background: isDark ? 'rgba(15,23,42,0.92)' : 'rgba(255,255,255,0.96)',
                border: isDark ? '1px solid rgba(255,255,255,0.12)' : '1px solid rgba(0,0,0,0.08)',
                boxShadow: '0 4px 12px rgba(0,0,0,0.12)',
                color: isDark ? '#e5e7eb' : '#1f2937',
              }}
            >
              <div style={{ fontWeight: 600, fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', marginBottom: 2 }}>
                {hovered.time || '--:--:--'}
              </div>
              <div>
                <span style={{ color: '#13c2c2' }}>↓</span> {formatSpeed(hovered.rx_bps)} ·{' '}
                <span style={{ color: '#1677ff' }}>↑</span> {formatSpeed(hovered.tx_bps)}
              </div>
              <div style={{ opacity: 0.78 }}>
                {t('activeConns')}: {hovered.active_conns} · {t('hourlyRequests')}: {hovered.requests}/s
              </div>
            </div>
          )}
        </div>

        {/* Crisp HTML X-axis time labels (zero SVG aspect-ratio distortion) */}
        <div
          style={{
            height: 20,
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            fontSize: 10,
            fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
            color: labelColor,
            userSelect: 'none',
          }}
        >
          {tickIndices.map((idx, i) => (
            <span key={i} style={{ whiteSpace: 'nowrap' }}>
              {safePoints[idx]?.time || ''}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
};
