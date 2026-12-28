import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Badge,
  Button,
  Card,
  Col,
  Empty,
  Row,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import {
  CompassOutlined,
  GlobalOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { FlowRoute, TrafficMapData } from '../types';
import { useApp } from '../context/AppContext';
import { formatBytes } from '../utils/format';
import { COMMON_REGION_CODES, formatRegionLabel, getRegionName, regionCodeToFlag } from '../utils/regions';
import { getCountryCoords, getWorldLandPixels, lonLatToUnitVec } from '../utils/worldMapData';

const { Text } = Typography;

type MapMode = '3d' | '2d';
type SideTab = 'targets' | 'routes' | 'active';

interface MarkerInfo {
  code: string;
  lon: number;
  lat: number;
  vec: [number, number, number];
  isOrigin: boolean;
  isExit: boolean;
  isTarget: boolean;
  healthyNodes: number;
  totalNodes: number;
  uniqueIPs: number;
  exitRequests: number;
  targetRequests: number;
  activeConns: number;
  txBytes: number;
  rxBytes: number;
  sampleTargets: string[];
}

interface ProjectedMarker {
  marker: MarkerInfo;
  sx: number;
  sy: number;
  z: number;
  radius: number;
}

interface ArcSpec {
  fromVec: [number, number, number];
  toVec: [number, number, number];
  fromCode: string;
  toCode: string;
  hop: 1 | 2;
  active: boolean;
  weight: number;
  phaseOffset: number;
  highlighted: boolean;
  dimmed: boolean;
}

const DEG2RAD = Math.PI / 180;
const RAD2DEG = 180 / Math.PI;
const FLAT_LAT_MAX = 82;
const FLAT_LAT_MIN = -56;
const FRAME_INTERVAL_MS = 42; // ~24 fps cap for ultra-low CPU

function slerpVec(
  a: [number, number, number],
  b: [number, number, number],
  t: number
): [number, number, number] {
  const dot = Math.max(-1, Math.min(1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]));
  const omega = Math.acos(dot);
  if (omega < 1e-4) {
    return a;
  }
  const sinO = Math.sin(omega);
  const wA = Math.sin((1 - t) * omega) / sinO;
  const wB = Math.sin(t * omega) / sinO;
  return [wA * a[0] + wB * b[0], wA * a[1] + wB * b[1], wA * a[2] + wB * b[2]];
}

function unitVecToLonLat(v: [number, number, number]): [number, number] {
  const lat = Math.asin(Math.max(-1, Math.min(1, v[1]))) * RAD2DEG;
  const lon = Math.atan2(v[0], v[2]) * RAD2DEG;
  return [lon, lat];
}

interface Props {
  data: TrafficMapData | null;
  windowSec: number;
  onWindowSecChange: (sec: number) => void;
  onOriginChange: (region: string) => Promise<void>;
  isDark: boolean;
}

export const TrafficMapCard: React.FC<Props> = ({
  data,
  windowSec,
  onWindowSecChange,
  onOriginChange,
  isDark,
}) => {
  const { t, locale } = useApp();

  const [mode, setMode] = useState<MapMode>('3d');
  const [sideTab, setSideTab] = useState<SideTab>('targets');
  const [showIdleNodes, setShowIdleNodes] = useState(true);
  const [autoRotate, setAutoRotate] = useState(true);
  const [selectedCountry, setSelectedCountry] = useState<string | null>(null);
  const [savingOrigin, setSavingOrigin] = useState(false);

  const canvasWrapRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  // Rotation angles in radians for 3D globe (lon0, lat0)
  const rotRef = useRef({ lon: 108 * DEG2RAD, lat: 20 * DEG2RAD });
  const targetRotRef = useRef<{ lon: number; lat: number } | null>(null);
  const dragRef = useRef({ active: false, moved: false, startX: 0, startY: 0, startLon: 0, startLat: 0 });
  const projectedMarkersRef = useRef<ProjectedMarker[]>([]);
  const isVisibleRef = useRef(true);
  const wakeAnimRef = useRef<(() => void) | null>(null);
  const renderStateRef = useRef<{
    mode: MapMode;
    isDark: boolean;
    markers: MarkerInfo[];
    arcs: ArcSpec[];
    autoRotate: boolean;
    selectedCountry: string | null;
  }>({
    mode,
    isDark,
    markers: [],
    arcs: [],
    autoRotate,
    selectedCountry,
  });

  const [hoverInfo, setHoverInfo] = useState<{ marker: MarkerInfo; x: number; y: number } | null>(null);
  const hoverCodeRef = useRef<string | null>(null);

  const originCode = data?.origin?.region || 'CN';
  const originInitialCentered = useRef(false);

  useEffect(() => {
    if (!originInitialCentered.current && data?.origin?.region) {
      const coords = getCountryCoords(data.origin.region);
      if (coords) {
        rotRef.current = {
          lon: coords[0] * DEG2RAD,
          lat: Math.max(-45, Math.min(45, coords[1] * 0.65)) * DEG2RAD,
        };
      }
      originInitialCentered.current = true;
    }
  }, [data?.origin?.region]);

  // Build deduplicated markers and 3-hop arc specs
  const { markers, arcs, activeRouteCount } = useMemo(() => {
    const map = new Map<string, MarkerInfo>();

    const ensure = (rawCode: string): MarkerInfo | null => {
      const code = (rawCode || '').trim().toUpperCase();
      if (!code || code === 'OTHER') return null;
      const norm = code === 'UK' ? 'GB' : code;
      const existing = map.get(norm);
      if (existing) return existing;
      const coords = getCountryCoords(norm);
      if (!coords) return null;
      const info: MarkerInfo = {
        code: norm,
        lon: coords[0],
        lat: coords[1],
        vec: lonLatToUnitVec(coords[0], coords[1]),
        isOrigin: false,
        isExit: false,
        isTarget: false,
        healthyNodes: 0,
        totalNodes: 0,
        uniqueIPs: 0,
        exitRequests: 0,
        targetRequests: 0,
        activeConns: 0,
        txBytes: 0,
        rxBytes: 0,
        sampleTargets: [],
      };
      map.set(norm, info);
      return info;
    };

    const origMarker = ensure(originCode);
    if (origMarker) {
      origMarker.isOrigin = true;
    }

    if (data?.nodes_by_region) {
      for (const rs of data.nodes_by_region) {
        if (!showIdleNodes && rs.healthy_nodes === 0) continue;
        const m = ensure(rs.region);
        if (m) {
          m.totalNodes = rs.total_nodes;
          m.healthyNodes = rs.healthy_nodes;
          m.uniqueIPs = rs.unique_exit_ips;
          if (showIdleNodes && rs.healthy_nodes > 0) {
            m.isExit = true;
          }
        }
      }
    }

    const flows = data?.flows || [];
    const hop1Dedup = new Map<string, ArcSpec>();
    const hop2Dedup = new Map<string, ArcSpec>();
    let liveRoutes = 0;

    for (const f of flows) {
      if (f.active_conns > 0) liveRoutes++;
      const oCode = (f.origin_region || originCode).toUpperCase();
      const eCode = (f.exit_region || '').toUpperCase();
      const tCode = (f.target_region || '').toUpperCase();

      const oM = ensure(oCode);
      if (oM) oM.isOrigin = true;

      const eM = ensure(eCode);
      if (eM) {
        eM.isExit = true;
        eM.exitRequests += f.requests;
        eM.activeConns += f.active_conns;
        eM.txBytes += f.tx_bytes;
        eM.rxBytes += f.rx_bytes;
        if (f.sample_targets) {
          for (const st of f.sample_targets) {
            if (eM.sampleTargets.length < 4 && !eM.sampleTargets.includes(st)) {
              eM.sampleTargets.push(st);
            }
          }
        }
      }

      const tM = ensure(tCode);
      if (tM) {
        tM.isTarget = true;
        tM.targetRequests += f.requests;
        tM.activeConns += f.active_conns;
        tM.txBytes += f.tx_bytes;
        tM.rxBytes += f.rx_bytes;
        if (f.sample_targets) {
          for (const st of f.sample_targets) {
            if (tM.sampleTargets.length < 4 && !tM.sampleTargets.includes(st)) {
              tM.sampleTargets.push(st);
            }
          }
        }
      }

      const matchesFilter =
        !selectedCountry ||
        oCode === selectedCountry ||
        eCode === selectedCountry ||
        tCode === selectedCountry;
      const isDimmed = Boolean(selectedCountry && !matchesFilter);
      const isHighlighted = Boolean(selectedCountry && matchesFilter);

      // Hop 1: Origin -> Exit
      if (oM && eM && oM.code !== eM.code) {
        const key = `${oM.code}->${eM.code}`;
        const prev = hop1Dedup.get(key);
        const w = Math.min(3.2, 1 + Math.log10(1 + f.requests) * 0.9);
        if (!prev) {
          hop1Dedup.set(key, {
            fromVec: oM.vec,
            toVec: eM.vec,
            fromCode: oM.code,
            toCode: eM.code,
            hop: 1,
            active: f.active_conns > 0,
            weight: w,
            phaseOffset: (oM.code.charCodeAt(0) + eM.code.charCodeAt(0)) * 0.13,
            highlighted: isHighlighted,
            dimmed: isDimmed,
          });
        } else {
          prev.active = prev.active || f.active_conns > 0;
          prev.weight = Math.min(3.5, Math.max(prev.weight, w));
          prev.highlighted = prev.highlighted || isHighlighted;
          prev.dimmed = prev.dimmed && isDimmed;
        }
      }

      // Hop 2: Exit -> Target
      if (eM && tM && eM.code !== tM.code) {
        const key = `${eM.code}->${tM.code}`;
        const prev = hop2Dedup.get(key);
        const w = Math.min(3.2, 1 + Math.log10(1 + f.requests) * 0.9);
        if (!prev) {
          hop2Dedup.set(key, {
            fromVec: eM.vec,
            toVec: tM.vec,
            fromCode: eM.code,
            toCode: tM.code,
            hop: 2,
            active: f.active_conns > 0,
            weight: w,
            phaseOffset: 0.48 + (eM.code.charCodeAt(0) + tM.code.charCodeAt(0)) * 0.11,
            highlighted: isHighlighted,
            dimmed: isDimmed,
          });
        } else {
          prev.active = prev.active || f.active_conns > 0;
          prev.weight = Math.min(3.5, Math.max(prev.weight, w));
          prev.highlighted = prev.highlighted || isHighlighted;
          prev.dimmed = prev.dimmed && isDimmed;
        }
      }
    }

    // Filter out pure idle nodes if switch is off
    const finalMarkers = Array.from(map.values()).filter(
      (m) => m.isOrigin || m.exitRequests > 0 || m.targetRequests > 0 || (showIdleNodes && m.healthyNodes > 0)
    );

    return {
      markers: finalMarkers,
      arcs: [...hop1Dedup.values(), ...hop2Dedup.values()],
      activeRouteCount: liveRoutes,
    };
  }, [data, originCode, showIdleNodes, selectedCountry]);

  // Smoothly pan 3D globe to a country
  const focusCountry = (code: string) => {
    const coords = getCountryCoords(code);
    if (!coords) return;
    targetRotRef.current = {
      lon: coords[0] * DEG2RAD,
      lat: Math.max(-55, Math.min(55, coords[1] * 0.72)) * DEG2RAD,
    };
    wakeAnimRef.current?.();
  };

  // Visibility observer so off-screen map pauses RAF cleanly
  useEffect(() => {
    const el = canvasWrapRef.current;
    if (!el || typeof IntersectionObserver === 'undefined') return;
    const obs = new IntersectionObserver(
      (entries) => {
        const vis = entries[0]?.isIntersecting ?? true;
        isVisibleRef.current = vis;
        if (vis && wakeAnimRef.current) {
          wakeAnimRef.current();
        }
      },
      { threshold: 0.05 }
    );
    obs.observe(el);
    return () => obs.disconnect();
  }, []);

  // Keep latest render state in a ref so 1.5s data polls never tear down or resize the canvas
  renderStateRef.current = {
    mode,
    isDark,
    markers,
    arcs,
    autoRotate,
    selectedCountry,
  };

  useEffect(() => {
    wakeAnimRef.current?.();
  }, [mode, isDark, markers, arcs, autoRotate, selectedCountry]);

  // Main lightweight Canvas render loop (mounted once; throttled ~24fps, pauses when idle or hidden)
  useEffect(() => {
    const canvas = canvasRef.current;
    const wrap = canvasWrapRef.current;
    if (!canvas || !wrap) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const landPixels = getWorldLandPixels();
    let width = wrap.clientWidth || 640;
    let height = wrap.clientHeight || 400;
    let dpr = Math.min(window.devicePixelRatio || 1, 2);

    const drawFrame = (nowMs: number) => {
      const {
        mode: curMode,
        isDark: curDark,
        markers: curMarkers,
        arcs: curArcs,
        autoRotate: curAutoRotate,
        selectedCountry: curSelected,
      } = renderStateRef.current;

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, width, height);

      // Theme palette
      const palette = curDark
        ? {
            bgInner: '#101a30',
            bgOuter: '#090e1a',
            globeFillA: '#121f38',
            globeFillB: '#091020',
            globeRim: 'rgba(56, 189, 248, 0.28)',
            grid: 'rgba(148, 163, 184, 0.09)',
            landBack: 'rgba(100, 116, 139, 0.12)',
            landBaseR: 56,
            landBaseG: 92,
            landBaseB: 138,
            landHiR: 112,
            landHiG: 168,
            landHiB: 224,
            hop1: '#38bdf8',
            hop1Glow: 'rgba(56, 189, 248, 0.45)',
            hop2: '#fb923c',
            hop2Glow: 'rgba(251, 146, 60, 0.48)',
            origin: '#3b82f6',
            exit: '#10b981',
            exitIdle: 'rgba(16, 185, 129, 0.5)',
            target: '#f97316',
            labelBg: 'rgba(9, 14, 26, 0.78)',
            labelText: '#e2e8f0',
          }
        : {
            bgInner: '#f7faff',
            bgOuter: '#ecf2fa',
            globeFillA: '#ffffff',
            globeFillB: '#e5eefb',
            globeRim: 'rgba(22, 119, 255, 0.22)',
            grid: 'rgba(15, 23, 42, 0.065)',
            landBack: 'rgba(148, 163, 184, 0.14)',
            landBaseR: 158,
            landBaseG: 178,
            landBaseB: 204,
            landHiR: 102,
            landHiG: 129,
            landHiB: 166,
            hop1: '#1677ff',
            hop1Glow: 'rgba(22, 119, 255, 0.35)',
            hop2: '#ea580c',
            hop2Glow: 'rgba(234, 88, 12, 0.38)',
            origin: '#1677ff',
            exit: '#10b981',
            exitIdle: 'rgba(16, 185, 129, 0.52)',
            target: '#ea580c',
            labelBg: 'rgba(255, 255, 255, 0.88)',
            labelText: '#0f172a',
          };

      // Background subtle radial gradient
      const bgGrad = ctx.createRadialGradient(
        width * 0.5,
        height * 0.5,
        20,
        width * 0.5,
        height * 0.5,
        Math.max(width, height) * 0.65
      );
      bgGrad.addColorStop(0, palette.bgInner);
      bgGrad.addColorStop(1, palette.bgOuter);
      ctx.fillStyle = bgGrad;
      ctx.fillRect(0, 0, width, height);

      const pulse = (nowMs % 1800) / 1800;
      const packetPhase = (nowMs % 2800) / 2800;
      const projectedMarkers: ProjectedMarker[] = [];

      if (curMode === '3d') {
        // Smooth camera pan toward focused country if triggered
        if (targetRotRef.current && !dragRef.current.active) {
          const tgt = targetRotRef.current;
          let dLon = tgt.lon - rotRef.current.lon;
          while (dLon > Math.PI) dLon -= Math.PI * 2;
          while (dLon < -Math.PI) dLon += Math.PI * 2;
          const dLat = tgt.lat - rotRef.current.lat;
          if (Math.abs(dLon) < 0.01 && Math.abs(dLat) < 0.01) {
            rotRef.current.lon = tgt.lon;
            rotRef.current.lat = tgt.lat;
            targetRotRef.current = null;
          } else {
            rotRef.current.lon += dLon * 0.14;
            rotRef.current.lat += dLat * 0.14;
          }
        } else if (curAutoRotate && !dragRef.current.active && !hoverCodeRef.current) {
          rotRef.current.lon += 0.0038;
        }

        const cx = width * 0.5;
        const cy = height * 0.5;
        const R = Math.min(width, height) * 0.43;

        const cosY = Math.cos(rotRef.current.lon);
        const sinY = Math.sin(rotRef.current.lon);
        const cosP = Math.cos(rotRef.current.lat);
        const sinP = Math.sin(rotRef.current.lat);

        const project3D = (vx: number, vy: number, vz: number, scale = 1) => {
          const x1 = vx * cosY - vz * sinY;
          const z1 = vx * sinY + vz * cosY;
          const y2 = vy * cosP - z1 * sinP;
          const z2 = vy * sinP + z1 * cosP;
          return {
            sx: cx + x1 * R * scale,
            sy: cy - y2 * R * scale,
            x1: x1 * scale,
            y2: y2 * scale,
            z2: z2 * scale,
          };
        };

        // Globe sphere backdrop
        const sphereGrad = ctx.createRadialGradient(
          cx - R * 0.28,
          cy - R * 0.28,
          R * 0.08,
          cx,
          cy,
          R
        );
        sphereGrad.addColorStop(0, palette.globeFillA);
        sphereGrad.addColorStop(1, palette.globeFillB);
        ctx.beginPath();
        ctx.arc(cx, cy, R, 0, Math.PI * 2);
        ctx.fillStyle = sphereGrad;
        ctx.fill();

        // Outer rim glow
        ctx.beginPath();
        ctx.arc(cx, cy, R + 1, 0, Math.PI * 2);
        ctx.strokeStyle = palette.globeRim;
        ctx.lineWidth = 1.5;
        ctx.stroke();

        // Subtle pixel-grid latitude & longitude lines (every 30 deg)
        ctx.strokeStyle = palette.grid;
        ctx.lineWidth = 0.8;
        for (let lat = -60; lat <= 60; lat += 30) {
          ctx.beginPath();
          let started = false;
          const phi = lat * DEG2RAD;
          const cP = Math.cos(phi);
          const sP = Math.sin(phi);
          for (let lon = -180; lon <= 180; lon += 6) {
            const lam = lon * DEG2RAD;
            const p = project3D(cP * Math.sin(lam), sP, cP * Math.cos(lam));
            if (p.z2 > 0) {
              if (!started) {
                ctx.moveTo(p.sx, p.sy);
                started = true;
              } else {
                ctx.lineTo(p.sx, p.sy);
              }
            } else {
              started = false;
            }
          }
          ctx.stroke();
        }
        for (let lon = -180; lon < 180; lon += 30) {
          ctx.beginPath();
          let started = false;
          const lam = lon * DEG2RAD;
          const sL = Math.sin(lam);
          const cL = Math.cos(lam);
          for (let lat = -84; lat <= 84; lat += 6) {
            const phi = lat * DEG2RAD;
            const cP = Math.cos(phi);
            const p = project3D(cP * sL, Math.sin(phi), cP * cL);
            if (p.z2 > 0) {
              if (!started) {
                ctx.moveTo(p.sx, p.sy);
                started = true;
              } else {
                ctx.lineTo(p.sx, p.sy);
              }
            } else {
              started = false;
            }
          }
          ctx.stroke();
        }

        // Pixel land dots: back hemisphere (subtle holographic) + front hemisphere (crisp shaded squares)
        const basePx = Math.max(1.8, Math.min(3.3, R / 62));

        ctx.fillStyle = palette.landBack;
        for (let i = 0; i < landPixels.length; i++) {
          const lp = landPixels[i];
          const x1 = lp.x * cosY - lp.z * sinY;
          const z1 = lp.x * sinY + lp.z * cosY;
          const y2 = lp.y * cosP - z1 * sinP;
          const z2 = lp.y * sinP + z1 * cosP;
          if (z2 <= 0) {
            const sx = cx + x1 * R;
            const sy = cy - y2 * R;
            ctx.fillRect(sx - 0.8, sy - 0.8, 1.6, 1.6);
          }
        }

        // Front hemisphere crisp pixel squares (bucketed into 4 shade steps for fast batch fill)
        const buckets: Array<Array<[number, number, number]>> = [[], [], [], []];
        for (let i = 0; i < landPixels.length; i++) {
          const lp = landPixels[i];
          const x1 = lp.x * cosY - lp.z * sinY;
          const z1 = lp.x * sinY + lp.z * cosY;
          const y2 = lp.y * cosP - z1 * sinP;
          const z2 = lp.y * sinP + z1 * cosP;
          if (z2 > 0) {
            const sx = cx + x1 * R;
            const sy = cy - y2 * R;
            const bIdx = z2 > 0.78 ? 3 : z2 > 0.52 ? 2 : z2 > 0.25 ? 1 : 0;
            const sz = basePx * (0.68 + 0.36 * z2);
            buckets[bIdx].push([sx - sz * 0.5, sy - sz * 0.5, sz]);
          }
        }
        for (let b = 0; b < 4; b++) {
          const tShade = b / 3;
          const r = Math.round(palette.landBaseR + (palette.landHiR - palette.landBaseR) * tShade);
          const g = Math.round(palette.landBaseG + (palette.landHiG - palette.landBaseG) * tShade);
          const bl = Math.round(palette.landBaseB + (palette.landHiB - palette.landBaseB) * tShade);
          ctx.fillStyle = `rgba(${r},${g},${bl},${(0.48 + tShade * 0.44).toFixed(2)})`;
          const list = buckets[b];
          for (let j = 0; j < list.length; j++) {
            const [px, py, sz] = list[j];
            ctx.fillRect(px, py, sz, sz);
          }
        }

        // Draw 3D elevated 3-hop great-circle arcs
        for (const arc of curArcs) {
          const dot = Math.max(
            -1,
            Math.min(1, arc.fromVec[0] * arc.toVec[0] + arc.fromVec[1] * arc.toVec[1] + arc.fromVec[2] * arc.toVec[2])
          );
          const angle = Math.acos(dot);
          const lift = Math.min(0.28, 0.08 + (angle / Math.PI) * 0.22);
          const steps = 28;
          const color = arc.hop === 1 ? palette.hop1 : palette.hop2;
          const alpha = arc.dimmed ? 0.14 : arc.highlighted ? 0.96 : arc.active ? 0.88 : 0.52;

          ctx.save();
          ctx.strokeStyle = color;
          ctx.globalAlpha = alpha;
          ctx.lineWidth = arc.highlighted ? arc.weight + 0.8 : arc.active ? arc.weight : Math.max(1.1, arc.weight * 0.75);
          if (arc.hop === 2) {
            ctx.setLineDash([4, 3]);
          }
          ctx.beginPath();
          let penDown = false;
          for (let s = 0; s <= steps; s++) {
            const u = s / steps;
            const v = slerpVec(arc.fromVec, arc.toVec, u);
            const elev = 1 + lift * Math.sin(Math.PI * u);
            const p = project3D(v[0], v[1], v[2], elev);
            const visible = p.z2 > 0 || p.x1 * p.x1 + p.y2 * p.y2 > 1.0;
            if (visible) {
              if (!penDown) {
                ctx.moveTo(p.sx, p.sy);
                penDown = true;
              } else {
                ctx.lineTo(p.sx, p.sy);
              }
            } else {
              penDown = false;
            }
          }
          ctx.stroke();
          ctx.restore();

          // Animated glowing circular data packets flying along the arc
          if (!arc.dimmed) {
            const pktCount = arc.active ? 2 : 1;
            for (let k = 0; k < pktCount; k++) {
              const u = (packetPhase * (arc.active ? 1.35 : 0.8) + arc.phaseOffset + k / pktCount) % 1;
              const v = slerpVec(arc.fromVec, arc.toVec, u);
              const elev = 1 + lift * Math.sin(Math.PI * u);
              const p = project3D(v[0], v[1], v[2], elev);
              if (p.z2 > -0.05 || p.x1 * p.x1 + p.y2 * p.y2 > 1.0) {
                const pktR = arc.active ? 3.2 : 2.3;
                ctx.beginPath();
                ctx.arc(p.sx, p.sy, pktR * 2.1, 0, Math.PI * 2);
                ctx.fillStyle = arc.hop === 1 ? palette.hop1Glow : palette.hop2Glow;
                ctx.fill();

                ctx.beginPath();
                ctx.arc(p.sx, p.sy, pktR, 0, Math.PI * 2);
                ctx.fillStyle = color;
                ctx.fill();

                ctx.beginPath();
                ctx.arc(p.sx, p.sy, pktR * 0.5, 0, Math.PI * 2);
                ctx.fillStyle = '#ffffff';
                ctx.fill();
              }
            }
          }
        }

        // Project country markers
        for (const m of curMarkers) {
          const p = project3D(m.vec[0], m.vec[1], m.vec[2], 1.005);
          if (p.z2 > 0.02) {
            projectedMarkers.push({
              marker: m,
              sx: p.sx,
              sy: p.sy,
              z: p.z2,
              radius: m.isOrigin ? 5.5 : m.exitRequests > 0 || m.targetRequests > 0 ? 4.8 : 3.2,
            });
          }
        }
      } else {
        // --- 2D Pixel Flat Map Mode ---
        const padX = 16;
        const padY = 16;
        const availW = width - padX * 2;
        const availH = height - padY * 2;
        const latSpan = FLAT_LAT_MAX - FLAT_LAT_MIN; // 138 deg
        const mapAspect = 360 / latSpan;
        let mapW = availW;
        let mapH = mapW / mapAspect;
        if (mapH > availH) {
          mapH = availH;
          mapW = mapH * mapAspect;
        }
        const offsetX = (width - mapW) * 0.5;
        const offsetY = (height - mapH) * 0.5;

        const project2D = (lon: number, lat: number) => ({
          sx: offsetX + ((lon + 180) / 360) * mapW,
          sy: offsetY + ((FLAT_LAT_MAX - lat) / latSpan) * mapH,
        });

        // Subtle coordinate grid
        ctx.strokeStyle = palette.grid;
        ctx.lineWidth = 0.8;
        for (let lat = -30; lat <= 60; lat += 30) {
          const y = project2D(0, lat).sy;
          ctx.beginPath();
          ctx.moveTo(offsetX, y);
          ctx.lineTo(offsetX + mapW, y);
          ctx.stroke();
        }
        for (let lon = -120; lon <= 120; lon += 60) {
          const x = project2D(lon, 0).sx;
          ctx.beginPath();
          ctx.moveTo(x, offsetY);
          ctx.lineTo(x, offsetY + mapH);
          ctx.stroke();
        }

        // Crisp uniform pixel squares for land continents
        const cellW = mapW / 180;
        const cellH = mapH / (latSpan / 2);
        const sqW = Math.max(2, Math.floor(cellW * 0.74 * dpr) / dpr);
        const sqH = Math.max(2, Math.floor(cellH * 0.74 * dpr) / dpr);

        ctx.fillStyle = curDark ? 'rgba(84, 132, 186, 0.72)' : 'rgba(128, 154, 188, 0.75)';
        for (let i = 0; i < landPixels.length; i++) {
          const lp = landPixels[i];
          if (lp.lat < FLAT_LAT_MIN || lp.lat > FLAT_LAT_MAX) continue;
          const p = project2D(lp.lon, lp.lat);
          ctx.fillRect(p.sx - sqW * 0.5, p.sy - sqH * 0.5, sqW, sqH);
        }

        // Draw geodesic SLERP arcs projected onto 2D with clean antimeridian wrap
        for (const arc of curArcs) {
          const steps = 32;
          const color = arc.hop === 1 ? palette.hop1 : palette.hop2;
          const alpha = arc.dimmed ? 0.14 : arc.highlighted ? 0.96 : arc.active ? 0.88 : 0.54;

          ctx.save();
          ctx.strokeStyle = color;
          ctx.globalAlpha = alpha;
          ctx.lineWidth = arc.highlighted ? arc.weight + 0.8 : arc.active ? arc.weight : Math.max(1.2, arc.weight * 0.75);
          if (arc.hop === 2) {
            ctx.setLineDash([4, 3]);
          }
          ctx.beginPath();
          let prevX: number | null = null;
          for (let s = 0; s <= steps; s++) {
            const u = s / steps;
            const v = slerpVec(arc.fromVec, arc.toVec, u);
            const [lon, lat] = unitVecToLonLat(v);
            const clampedLat = Math.max(FLAT_LAT_MIN + 1, Math.min(FLAT_LAT_MAX - 1, lat));
            const p = project2D(lon, clampedLat);
            if (prevX === null || Math.abs(p.sx - prevX) > mapW * 0.45) {
              ctx.moveTo(p.sx, p.sy);
            } else {
              ctx.lineTo(p.sx, p.sy);
            }
            prevX = p.sx;
          }
          ctx.stroke();
          ctx.restore();

          if (!arc.dimmed) {
            const pktCount = arc.active ? 2 : 1;
            for (let k = 0; k < pktCount; k++) {
              const u = (packetPhase * (arc.active ? 1.35 : 0.8) + arc.phaseOffset + k / pktCount) % 1;
              const v = slerpVec(arc.fromVec, arc.toVec, u);
              const [lon, lat] = unitVecToLonLat(v);
              const p = project2D(lon, Math.max(FLAT_LAT_MIN + 1, Math.min(FLAT_LAT_MAX - 1, lat)));
              const pktR = arc.active ? 3.1 : 2.2;
              ctx.beginPath();
              ctx.arc(p.sx, p.sy, pktR * 2.1, 0, Math.PI * 2);
              ctx.fillStyle = arc.hop === 1 ? palette.hop1Glow : palette.hop2Glow;
              ctx.fill();

              ctx.beginPath();
              ctx.arc(p.sx, p.sy, pktR, 0, Math.PI * 2);
              ctx.fillStyle = color;
              ctx.fill();

              ctx.beginPath();
              ctx.arc(p.sx, p.sy, pktR * 0.5, 0, Math.PI * 2);
              ctx.fillStyle = '#ffffff';
              ctx.fill();
            }
          }
        }

        for (const m of curMarkers) {
          if (m.lat < FLAT_LAT_MIN || m.lat > FLAT_LAT_MAX) continue;
          const p = project2D(m.lon, m.lat);
          projectedMarkers.push({
            marker: m,
            sx: p.sx,
            sy: p.sy,
            z: 1,
            radius: m.isOrigin ? 5.5 : m.exitRequests > 0 || m.targetRequests > 0 ? 4.8 : 3.2,
          });
        }
      }

      // Painter's order for markers
      projectedMarkers.sort((a, b) => a.z - b.z);
      projectedMarkersRef.current = projectedMarkers;

      // Render circular country markers + rounded code badges
      const labelBoxes: Array<[number, number, number, number]> = [];
      for (const pm of projectedMarkers) {
        const { marker: m, sx, sy, radius } = pm;
        const isSelected = curSelected === m.code;
        const isHovered = hoverCodeRef.current === m.code;
        const hasTraffic = m.exitRequests > 0 || m.targetRequests > 0;
        const isActiveNode = m.activeConns > 0 || m.isOrigin;
        const r = isSelected || isHovered ? radius + 1.4 : radius;

        // Animated circular radar pulse ring for origin or active traffic nodes
        if (isActiveNode) {
          const ringR = r + 2 + pulse * 10;
          ctx.save();
          ctx.beginPath();
          ctx.arc(sx, sy, ringR, 0, Math.PI * 2);
          ctx.strokeStyle = m.isOrigin ? palette.origin : m.isTarget && !m.isExit ? palette.target : palette.exit;
          ctx.globalAlpha = (1 - pulse) * 0.65;
          ctx.lineWidth = 1.5;
          ctx.stroke();
          ctx.restore();
        }

        // Subtle soft halo behind origin & trafficked nodes
        if (m.isOrigin || hasTraffic || isSelected || isHovered) {
          ctx.save();
          ctx.beginPath();
          ctx.arc(sx, sy, r * 1.9, 0, Math.PI * 2);
          ctx.fillStyle = m.isOrigin ? palette.origin : m.isTarget && !m.isExit ? palette.target : palette.exit;
          ctx.globalAlpha = curDark ? 0.22 : 0.16;
          ctx.fill();
          ctx.restore();
        }

        // Core circular marker
        if (m.isOrigin) {
          ctx.beginPath();
          ctx.arc(sx, sy, r, 0, Math.PI * 2);
          ctx.fillStyle = palette.origin;
          ctx.fill();
          ctx.beginPath();
          ctx.arc(sx, sy, Math.max(1.8, r * 0.4), 0, Math.PI * 2);
          ctx.fillStyle = '#ffffff';
          ctx.fill();
        } else if (m.isExit && m.isTarget) {
          // Dual role: amber outer circle + emerald inner circle
          ctx.beginPath();
          ctx.arc(sx, sy, r * 1.15, 0, Math.PI * 2);
          ctx.fillStyle = palette.target;
          ctx.fill();
          ctx.beginPath();
          ctx.arc(sx, sy, r * 0.7, 0, Math.PI * 2);
          ctx.fillStyle = palette.exit;
          ctx.fill();
        } else if (m.isTarget) {
          ctx.beginPath();
          ctx.arc(sx, sy, r, 0, Math.PI * 2);
          ctx.fillStyle = palette.target;
          ctx.fill();
          ctx.beginPath();
          ctx.arc(sx, sy, Math.max(1.5, r * 0.36), 0, Math.PI * 2);
          ctx.fillStyle = '#fff7ed';
          ctx.fill();
        } else {
          // Exit node (active vs idle)
          ctx.beginPath();
          ctx.arc(sx, sy, r, 0, Math.PI * 2);
          ctx.fillStyle = hasTraffic ? palette.exit : palette.exitIdle;
          ctx.fill();
          if (hasTraffic) {
            ctx.beginPath();
            ctx.arc(sx, sy, Math.max(1.4, r * 0.34), 0, Math.PI * 2);
            ctx.fillStyle = '#ecfdf5';
            ctx.fill();
          }
        }

        if (isSelected || isHovered) {
          ctx.beginPath();
          ctx.arc(sx, sy, r + 2.8, 0, Math.PI * 2);
          ctx.strokeStyle = curDark ? '#ffffff' : palette.origin;
          ctx.lineWidth = 1.6;
          ctx.stroke();
        }

        // Compact rounded country code tag (prioritize origin, trafficked, hovered, or selected)
        if (m.isOrigin || hasTraffic || isSelected || isHovered) {
          const text = m.code;
          ctx.font = '600 10px ui-monospace, SFMono-Regular, Menlo, monospace';
          const tw = ctx.measureText(text).width + 8;
          const th = 15;
          const lx = sx + r + 5;
          const ly = sy - th * 0.5;

          const overlaps =
            !isSelected &&
            !isHovered &&
            !m.isOrigin &&
            labelBoxes.some(
              ([bx, by, bw, bh]) => lx < bx + bw + 2 && lx + tw + 2 > bx && ly < by + bh + 2 && ly + th + 2 > by
            );
          if (!overlaps) {
            labelBoxes.push([lx, ly, tw, th]);
            ctx.fillStyle = palette.labelBg;
            ctx.beginPath();
            if (typeof ctx.roundRect === 'function') {
              ctx.roundRect(lx, ly, tw, th, 4);
            } else {
              ctx.rect(lx, ly, tw, th);
            }
            ctx.fill();
            ctx.fillStyle = palette.labelText;
            ctx.fillText(text, lx + 4, ly + 11);
          }
        }
      }
    };

    const resize = (redrawNow: boolean) => {
      const nextW = Math.max(280, wrap.clientWidth);
      const nextH = Math.max(300, wrap.clientHeight);
      const nextDpr = Math.min(window.devicePixelRatio || 1, 2);
      const targetCW = Math.round(nextW * nextDpr);
      const targetCH = Math.round(nextH * nextDpr);
      if (canvas.width !== targetCW || canvas.height !== targetCH || width !== nextW || height !== nextH) {
        width = nextW;
        height = nextH;
        dpr = nextDpr;
        canvas.width = targetCW;
        canvas.height = targetCH;
        canvas.style.width = `${width}px`;
        canvas.style.height = `${height}px`;
        if (redrawNow) {
          drawFrame(performance.now());
        }
      }
    };
    resize(false);

    const ro = new ResizeObserver(() => resize(true));
    ro.observe(wrap);

    let rafId = 0;
    let lastTime = 0;
    const needsAnimation = () => {
      const st = renderStateRef.current;
      return (
        st.arcs.length > 0 ||
        (st.mode === '3d' && (st.autoRotate || dragRef.current.active || targetRotRef.current !== null))
      );
    };

    const loop = (ts: number) => {
      rafId = 0;
      if (document.hidden || !isVisibleRef.current) {
        return;
      }
      if (ts - lastTime >= FRAME_INTERVAL_MS) {
        lastTime = ts;
        drawFrame(ts);
      }
      if (needsAnimation()) {
        rafId = requestAnimationFrame(loop);
      }
    };

    const wake = () => {
      if (document.hidden || !isVisibleRef.current) return;
      if (!rafId) {
        lastTime = performance.now();
        drawFrame(lastTime);
        if (needsAnimation()) {
          rafId = requestAnimationFrame(loop);
        }
      }
    };
    wakeAnimRef.current = wake;

    drawFrame(performance.now());
    if (needsAnimation()) {
      rafId = requestAnimationFrame(loop);
    }

    const onVisibility = () => {
      if (!document.hidden) wake();
    };
    document.addEventListener('visibilitychange', onVisibility);

    // Trigger redraw on pointer drag even if idle
    const onPointerRedraw = () => wake();
    canvas.addEventListener('pointermove', onPointerRedraw);
    canvas.addEventListener('pointerup', onPointerRedraw);

    return () => {
      wakeAnimRef.current = null;
      if (rafId) cancelAnimationFrame(rafId);
      ro.disconnect();
      document.removeEventListener('visibilitychange', onVisibility);
      canvas.removeEventListener('pointermove', onPointerRedraw);
      canvas.removeEventListener('pointerup', onPointerRedraw);
    };
  }, []);

  // Pointer interaction for 3D drag + marker hover/click hit-testing
  const findNearestMarker = (x: number, y: number): ProjectedMarker | null => {
    let best: ProjectedMarker | null = null;
    let bestDist = 16;
    for (const pm of projectedMarkersRef.current) {
      const d = Math.hypot(pm.sx - x, pm.sy - y);
      if (d < bestDist) {
        bestDist = d;
        best = pm;
      }
    }
    return best;
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    dragRef.current = {
      active: true,
      moved: false,
      startX: e.clientX - rect.left,
      startY: e.clientY - rect.top,
      startLon: rotRef.current.lon,
      startLat: rotRef.current.lat,
    };
    targetRotRef.current = null;
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;

    if (dragRef.current.active && mode === '3d') {
      const dx = x - dragRef.current.startX;
      const dy = y - dragRef.current.startY;
      if (Math.hypot(dx, dy) > 3) {
        dragRef.current.moved = true;
      }
      rotRef.current.lon = dragRef.current.startLon - dx * 0.008;
      rotRef.current.lat = Math.max(
        -68 * DEG2RAD,
        Math.min(68 * DEG2RAD, dragRef.current.startLat + dy * 0.008)
      );
      setHoverInfo(null);
      hoverCodeRef.current = null;
      return;
    }

    const hit = findNearestMarker(x, y);
    if (hit) {
      hoverCodeRef.current = hit.marker.code;
      setHoverInfo({ marker: hit.marker, x: hit.sx, y: hit.sy });
    } else if (hoverCodeRef.current !== null) {
      hoverCodeRef.current = null;
      setHoverInfo(null);
    }
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const wasMoved = dragRef.current.moved;
    dragRef.current.active = false;
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    if (!wasMoved) {
      const rect = e.currentTarget.getBoundingClientRect();
      const hit = findNearestMarker(e.clientX - rect.left, e.clientY - rect.top);
      if (hit) {
        setSelectedCountry((prev) => (prev === hit.marker.code ? null : hit.marker.code));
      } else {
        setSelectedCountry(null);
      }
    }
  };

  const handlePointerLeave = () => {
    dragRef.current.active = false;
    hoverCodeRef.current = null;
    setHoverInfo(null);
  };

  const handleResetView = () => {
    setSelectedCountry(null);
    focusCountry(originCode);
  };

  const handleOriginSelect = async (val: string) => {
    setSavingOrigin(true);
    try {
      await onOriginChange(val === '__AUTO__' ? '' : val);
      if (val && val !== '__AUTO__') {
        focusCountry(val);
      }
    } finally {
      setSavingOrigin(false);
    }
  };

  const originSelectOptions = useMemo(() => {
    const autoLabel = `${t('mapOriginAuto')} (${originCode})`;
    return [
      { value: '__AUTO__', label: autoLabel },
      ...COMMON_REGION_CODES.filter((c) => c !== 'OTHER').map((code) => ({
        value: code,
        label: formatRegionLabel(code, locale),
      })),
    ];
  }, [locale, originCode, t]);

  const topTargets = data?.top_targets || [];
  const flows = useMemo(() => {
    const list = data?.flows || [];
    if (!selectedCountry) return list;
    return list.filter(
      (f) =>
        f.origin_region === selectedCountry ||
        f.exit_region === selectedCountry ||
        f.target_region === selectedCountry
    );
  }, [data?.flows, selectedCountry]);
  const activeList = data?.active_list || [];
  const maxTargetReq = useMemo(
    () => Math.max(...topTargets.map((x) => x.requests), 1),
    [topTargets]
  );

  const renderRouteRow = (f: FlowRoute, idx: number) => (
    <div
      key={`${f.origin_region}-${f.exit_region}-${f.target_region}-${idx}`}
      onClick={() => {
        const pick = f.target_region !== 'OTHER' ? f.target_region : f.exit_region;
        setSelectedCountry((prev) => (prev === pick ? null : pick));
        if (mode === '3d') focusCountry(pick);
      }}
      style={{
        padding: '8px 10px',
        borderRadius: 8,
        cursor: 'pointer',
        background: isDark ? 'rgba(255,255,255,0.03)' : '#f8fafc',
        border: isDark ? '1px solid rgba(255,255,255,0.06)' : '1px solid #eef2f7',
        display: 'flex',
        flexDirection: 'column',
        gap: 4,
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
        <Space size={4} style={{ fontSize: 12, fontWeight: 600 }}>
          {f.active_conns > 0 && <Badge status="processing" color="#10b981" />}
          <span>
            {regionCodeToFlag(f.origin_region)} {f.origin_region}
          </span>
          <span style={{ color: isDark ? '#38bdf8' : '#1677ff' }}>→</span>
          <span>
            {regionCodeToFlag(f.exit_region)} {f.exit_region}
          </span>
          <span style={{ color: isDark ? '#fb923c' : '#ea580c' }}>→</span>
          <span>
            {regionCodeToFlag(f.target_region)} {f.target_region}
          </span>
        </Space>
        <Tag
          color={f.active_conns > 0 ? 'green' : 'default'}
          style={{ margin: 0, fontSize: 11, lineHeight: '18px' }}
        >
          {f.requests} req
        </Tag>
      </div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          fontSize: 11,
          color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.5)',
        }}
      >
        <span
          style={{
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
            maxWidth: '64%',
          }}
          title={(f.sample_targets || []).join(', ')}
        >
          {(f.sample_targets || []).slice(0, 2).join(', ') || '-'}
        </span>
        <span>{formatBytes(f.tx_bytes + f.rx_bytes)}</span>
      </div>
    </div>
  );

  return (
    <Card
      title={
        <Space size={10} wrap>
          <GlobalOutlined style={{ color: '#1677ff' }} />
          <span>{t('trafficMapTitle')}</span>
          <Tag
            color={activeRouteCount > 0 ? 'green' : 'blue'}
            style={{ margin: 0, fontSize: 11 }}
          >
            {activeRouteCount > 0 ? `LIVE · ${activeRouteCount}` : `${data?.total_window_requests ?? 0} req`}
          </Tag>
          {selectedCountry && (
            <Tag
              closable
              color="geekblue"
              onClose={() => setSelectedCountry(null)}
              style={{ margin: 0 }}
            >
              {regionCodeToFlag(selectedCountry)} {getRegionName(selectedCountry, locale)}
            </Tag>
          )}
        </Space>
      }
      extra={
        <Space size={8} wrap>
          <Segmented
            size="small"
            value={mode}
            onChange={(v) => setMode(v as MapMode)}
            options={[
              { label: t('mapMode3D'), value: '3d' },
              { label: t('mapMode2D'), value: '2d' },
            ]}
          />
          <Select
            size="small"
            value={windowSec}
            onChange={onWindowSecChange}
            style={{ width: 78 }}
            options={[
              { value: 300, label: '5m' },
              { value: 600, label: '10m' },
              { value: 1800, label: '30m' },
              { value: 3600, label: '60m' },
            ]}
          />
          <Tooltip title={t('mapOriginLabel')}>
            <Select
              size="small"
              showSearch
              loading={savingOrigin}
              value={data?.origin?.auto_detected ? '__AUTO__' : originCode}
              onChange={handleOriginSelect}
              style={{ width: 145 }}
              optionFilterProp="label"
              options={originSelectOptions}
            />
          </Tooltip>
          {mode === '3d' && (
            <>
              <Tooltip title={t('mapAutoRotate')}>
                <Button
                  size="small"
                  icon={autoRotate ? <PauseCircleOutlined /> : <PlayCircleOutlined />}
                  onClick={() => setAutoRotate((v) => !v)}
                />
              </Tooltip>
              <Tooltip title={t('mapResetView')}>
                <Button size="small" icon={<ReloadOutlined />} onClick={handleResetView} />
              </Tooltip>
            </>
          )}
        </Space>
      }
      styles={{ body: { padding: 14 } }}
    >
      <Row gutter={[14, 14]}>
        {/* Left: Pixel Canvas (3D Globe / 2D Map) */}
        <Col xs={24} lg={16} xl={17}>
          <div
            ref={canvasWrapRef}
            style={{
              position: 'relative',
              height: 410,
              borderRadius: 12,
              overflow: 'hidden',
              border: isDark ? '1px solid rgba(255,255,255,0.08)' : '1px solid #e5ebf3',
              userSelect: 'none',
            }}
          >
            <canvas
              ref={canvasRef}
              onPointerDown={handlePointerDown}
              onPointerMove={handlePointerMove}
              onPointerUp={handlePointerUp}
              onPointerLeave={handlePointerLeave}
              style={{
                display: 'block',
                cursor: mode === '3d' ? 'grab' : hoverInfo ? 'pointer' : 'default',
                touchAction: 'none',
              }}
            />

            {/* Top-left Legend overlay */}
            <div
              style={{
                position: 'absolute',
                top: 10,
                left: 10,
                display: 'flex',
                flexWrap: 'wrap',
                gap: 10,
                padding: '5px 10px',
                borderRadius: 8,
                fontSize: 11,
                backdropFilter: 'blur(6px)',
                background: isDark ? 'rgba(9,14,26,0.72)' : 'rgba(255,255,255,0.82)',
                border: isDark ? '1px solid rgba(255,255,255,0.08)' : '1px solid rgba(0,0,0,0.06)',
                color: isDark ? '#cbd5e1' : '#334155',
                pointerEvents: 'none',
              }}
            >
              <span>
                <span
                  style={{
                    display: 'inline-block',
                    width: 8,
                    height: 8,
                    borderRadius: '50%',
                    background: '#3b82f6',
                    marginRight: 5,
                  }}
                />
                {t('mapLegendOrigin')} ({originCode})
              </span>
              <span>
                <span
                  style={{
                    display: 'inline-block',
                    width: 8,
                    height: 8,
                    borderRadius: '50%',
                    background: '#10b981',
                    marginRight: 5,
                  }}
                />
                {t('mapLegendExit')}
              </span>
              <span>
                <span
                  style={{
                    display: 'inline-block',
                    width: 8,
                    height: 8,
                    borderRadius: '50%',
                    background: '#f97316',
                    marginRight: 5,
                  }}
                />
                {t('mapLegendTarget')}
              </span>
              <span>
                <span style={{ color: isDark ? '#38bdf8' : '#1677ff', fontWeight: 700 }}>━━</span>{' '}
                {t('mapLegendHop1')}
              </span>
              <span>
                <span style={{ color: isDark ? '#fb923c' : '#ea580c', fontWeight: 700 }}>┅┅</span>{' '}
                {t('mapLegendHop2')}
              </span>
            </div>

            {/* Bottom-left idle nodes switch + hint */}
            <div
              style={{
                position: 'absolute',
                bottom: 10,
                left: 10,
                right: 10,
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 8,
                pointerEvents: 'none',
              }}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 6,
                  padding: '4px 9px',
                  borderRadius: 7,
                  fontSize: 11,
                  pointerEvents: 'auto',
                  background: isDark ? 'rgba(9,14,26,0.72)' : 'rgba(255,255,255,0.82)',
                  border: isDark ? '1px solid rgba(255,255,255,0.08)' : '1px solid rgba(0,0,0,0.06)',
                  color: isDark ? '#cbd5e1' : '#334155',
                }}
              >
                <Switch size="small" checked={showIdleNodes} onChange={setShowIdleNodes} />
                <span>{t('mapShowIdleNodes')}</span>
              </div>

              <div
                style={{
                  padding: '4px 9px',
                  borderRadius: 7,
                  fontSize: 11,
                  background: isDark ? 'rgba(9,14,26,0.68)' : 'rgba(255,255,255,0.8)',
                  color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.52)',
                }}
              >
                <CompassOutlined style={{ marginRight: 5 }} />
                {mode === '3d' ? t('mapDragHint') : t('mapClickHint')}
              </div>
            </div>

            {/* Hover country tooltip */}
            {hoverInfo && (
              <div
                style={{
                  position: 'absolute',
                  left: Math.min(
                    Math.max(10, hoverInfo.x + 14),
                    (canvasWrapRef.current?.clientWidth || 400) - 220
                  ),
                  top: Math.max(10, hoverInfo.y - 16),
                  width: 210,
                  padding: '8px 10px',
                  borderRadius: 8,
                  fontSize: 12,
                  lineHeight: 1.55,
                  pointerEvents: 'none',
                  zIndex: 10,
                  background: isDark ? 'rgba(15,23,42,0.94)' : 'rgba(255,255,255,0.96)',
                  border: isDark ? '1px solid rgba(255,255,255,0.14)' : '1px solid rgba(0,0,0,0.08)',
                  boxShadow: '0 8px 20px rgba(0,0,0,0.18)',
                  color: isDark ? '#f1f5f9' : '#0f172a',
                }}
              >
                <div style={{ fontWeight: 600, marginBottom: 4 }}>
                  {formatRegionLabel(hoverInfo.marker.code, locale)}
                </div>
                <Space size={4} wrap style={{ marginBottom: 4 }}>
                  {hoverInfo.marker.isOrigin && <Tag color="blue" style={{ margin: 0, fontSize: 10 }}>{t('mapLegendOrigin')}</Tag>}
                  {hoverInfo.marker.isExit && <Tag color="green" style={{ margin: 0, fontSize: 10 }}>{t('mapLegendExit')}</Tag>}
                  {hoverInfo.marker.isTarget && <Tag color="orange" style={{ margin: 0, fontSize: 10 }}>{t('mapLegendTarget')}</Tag>}
                </Space>
                {hoverInfo.marker.totalNodes > 0 && (
                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                    {t('healthyNodesCol')}: {hoverInfo.marker.healthyNodes}/{hoverInfo.marker.totalNodes} · IP: {hoverInfo.marker.uniqueIPs}
                  </div>
                )}
                {(hoverInfo.marker.exitRequests > 0 || hoverInfo.marker.targetRequests > 0) && (
                  <div style={{ fontSize: 11, opacity: 0.85 }}>
                    {t('hourlyRequests')}: {Math.max(hoverInfo.marker.exitRequests, hoverInfo.marker.targetRequests)} ·{' '}
                    {formatBytes(hoverInfo.marker.txBytes + hoverInfo.marker.rxBytes)}
                  </div>
                )}
                {hoverInfo.marker.sampleTargets.length > 0 && (
                  <div
                    style={{
                      fontSize: 11,
                      opacity: 0.72,
                      marginTop: 2,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {hoverInfo.marker.sampleTargets.slice(0, 2).join(', ')}
                  </div>
                )}
              </div>
            )}
          </div>
        </Col>

        {/* Right: Country Destinations & 3-Hop Route Breakdown */}
        <Col xs={24} lg={8} xl={7}>
          <div
            style={{
              height: 410,
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <Segmented
              block
              size="small"
              value={sideTab}
              onChange={(v) => setSideTab(v as SideTab)}
              options={[
                { label: `${t('mapTopTargets')} (${topTargets.length})`, value: 'targets' },
                { label: `${t('mapRoutesTab')} (${flows.length})`, value: 'routes' },
                { label: `${t('mapLiveConnsTab')} (${activeList.length})`, value: 'active' },
              ]}
            />

            <div style={{ flex: 1, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 8, paddingRight: 2 }}>
              {sideTab === 'targets' && (
                topTargets.length === 0 ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={<span style={{ fontSize: 12 }}>{t('mapNoFlows')}</span>}
                    style={{ marginTop: 64 }}
                  />
                ) : (
                  topTargets.slice(0, 14).map((item) => {
                    const pct = Math.max(4, Math.round((item.requests / maxTargetReq) * 100));
                    const isSel = selectedCountry === item.region;
                    return (
                      <div
                        key={item.region}
                        onClick={() => {
                          setSelectedCountry((prev) => (prev === item.region ? null : item.region));
                          if (mode === '3d') focusCountry(item.region);
                        }}
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          cursor: 'pointer',
                          background: isSel
                            ? isDark
                              ? 'rgba(22,119,255,0.18)'
                              : '#e6f4ff'
                            : isDark
                            ? 'rgba(255,255,255,0.03)'
                            : '#f8fafc',
                          border: isSel
                            ? '1px solid #1677ff'
                            : isDark
                            ? '1px solid rgba(255,255,255,0.06)'
                            : '1px solid #eef2f7',
                        }}
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                          <Space size={6} style={{ fontSize: 12, fontWeight: 600 }}>
                            {item.active_conns > 0 && <Badge status="processing" color="#f97316" />}
                            <span>{formatRegionLabel(item.region, locale)}</span>
                          </Space>
                          <Text type="secondary" style={{ fontSize: 11 }}>
                            {item.requests} req · {formatBytes(item.tx_bytes + item.rx_bytes)}
                          </Text>
                        </div>
                        <div
                          style={{
                            height: 4,
                            borderRadius: 2,
                            background: isDark ? 'rgba(255,255,255,0.08)' : '#e5eaf2',
                            overflow: 'hidden',
                          }}
                        >
                          <div
                            style={{
                              width: `${pct}%`,
                              height: '100%',
                              background: 'linear-gradient(90deg, #1677ff 0%, #fb923c 100%)',
                              borderRadius: 2,
                            }}
                          />
                        </div>
                      </div>
                    );
                  })
                )
              )}

              {sideTab === 'routes' && (
                flows.length === 0 ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={<span style={{ fontSize: 12 }}>{t('mapNoFlows')}</span>}
                    style={{ marginTop: 64 }}
                  />
                ) : (
                  flows.slice(0, 24).map((f, i) => renderRouteRow(f, i))
                )
              )}

              {sideTab === 'active' && (
                activeList.length === 0 ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={<span style={{ fontSize: 12 }}>{t('mapNoActiveConns')}</span>}
                    style={{ marginTop: 64 }}
                  />
                ) : (
                  activeList.map((c) => (
                    <div
                      key={c.id}
                      style={{
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: isDark ? 'rgba(255,255,255,0.03)' : '#f8fafc',
                        border: isDark ? '1px solid rgba(255,255,255,0.06)' : '1px solid #eef2f7',
                        fontSize: 11,
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 3,
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                        <span
                          style={{
                            fontWeight: 600,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                          title={c.target}
                        >
                          {c.target_host || c.target}
                        </span>
                        <Tag color="cyan" style={{ margin: 0, fontSize: 10, lineHeight: '16px' }}>
                          {c.protocol.toUpperCase()}
                        </Tag>
                      </div>
                      <div
                        style={{
                          display: 'flex',
                          justifyContent: 'space-between',
                          color: isDark ? 'rgba(255,255,255,0.58)' : 'rgba(0,0,0,0.52)',
                        }}
                      >
                        <span>
                          {regionCodeToFlag(c.exit_region)} {c.exit_region} →{' '}
                          {regionCodeToFlag(c.target_region)} {c.target_region}
                        </span>
                        <span>{formatBytes(c.tx_bytes + c.rx_bytes)}</span>
                      </div>
                    </div>
                  ))
                )
              )}
            </div>
          </div>
        </Col>
      </Row>
    </Card>
  );
};
