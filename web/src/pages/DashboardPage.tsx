import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Button, Card, Col, Input, Row, Space, Statistic, Table, Tag, Tooltip, Typography, message } from 'antd';
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  CheckCircleOutlined,
  CloudServerOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  GlobalOutlined,
  LinkOutlined,
  ReloadOutlined,
  SwapOutlined,
  SyncOutlined,
  TeamOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { api } from '../api';
import { CoreUpdateInfo, DashboardData, DashboardRealtimeData, HourlyTrafficPoint, RegionStat } from '../types';
import { useApp } from '../context/AppContext';
import { formatBytes, formatSpeed, formatUptime } from '../utils/format';
import { RegionTag } from '../components/RegionTag';
import { formatRegionLabel } from '../utils/regions';
import { RealtimeSpeedChart } from '../components/RealtimeSpeedChart';
import { TrafficMapCard } from '../components/TrafficMapCard';

const { Text } = Typography;

const HourlyTrafficChart: React.FC<{ points: HourlyTrafficPoint[]; isDark: boolean }> = ({ points, isDark }) => {
  const { t } = useApp();
  const maxBytes = useMemo(() => {
    const m = Math.max(...points.map((p) => p.total_bytes), 0);
    return m > 0 ? m : 1;
  }, [points]);

  const sumBytes = useMemo(() => points.reduce((acc, p) => acc + p.total_bytes, 0), [points]);
  const sumReqs = useMemo(() => points.reduce((acc, p) => acc + p.requests, 0), [points]);

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14 }}>
        <Space size={16}>
          <Text type="secondary">
            24h {t('colTraffic')}: <Text strong>{formatBytes(sumBytes)}</Text>
          </Text>
          <Text type="secondary">
            24h {t('hourlyRequests')}: <Text strong>{sumReqs}</Text>
          </Text>
        </Space>
        <Text type="secondary" style={{ fontSize: 12 }}>
          Max: {formatBytes(maxBytes === 1 && sumBytes === 0 ? 0 : maxBytes)}/h
        </Text>
      </div>

      <div
        style={{
          height: 170,
          display: 'flex',
          alignItems: 'flex-end',
          gap: 6,
          padding: '12px 6px 4px',
          borderRadius: 10,
          background: isDark ? 'rgba(255,255,255,0.025)' : '#fafbfd',
          border: isDark ? '1px solid rgba(255,255,255,0.06)' : '1px solid #f0f0f0',
        }}
      >
        {points.map((pt, idx) => {
          const pct = pt.total_bytes > 0 ? Math.max(6, Math.round((pt.total_bytes / maxBytes) * 100)) : 2;
          const showLabel = idx % 3 === 0 || idx === points.length - 1;
          return (
            <Tooltip
              key={pt.hour + idx}
              title={
                <div style={{ fontSize: 12 }}>
                  <div style={{ fontWeight: 600, marginBottom: 4 }}>{pt.hour}</div>
                  <div>{t('colTraffic')}: {formatBytes(pt.total_bytes)}</div>
                  <div>{t('hourlyUpload')}: {formatBytes(pt.tx_bytes)} · {t('hourlyDownload')}: {formatBytes(pt.rx_bytes)}</div>
                  <div>{t('hourlyRequests')}: {pt.requests}</div>
                </div>
              }
            >
              <div
                style={{
                  flex: 1,
                  height: '100%',
                  display: 'flex',
                  flexDirection: 'column',
                  justifyContent: 'flex-end',
                  alignItems: 'center',
                  cursor: 'pointer',
                }}
              >
                <div style={{ flex: 1, width: '100%', display: 'flex', alignItems: 'flex-end', justifyContent: 'center' }}>
                  <div
                    style={{
                      width: '72%',
                      maxWidth: 22,
                      height: `${pct}%`,
                      borderRadius: '4px 4px 2px 2px',
                      background:
                        pt.total_bytes > 0
                          ? 'linear-gradient(180deg, #36cfc9 0%, #1677ff 100%)'
                          : isDark
                          ? 'rgba(255,255,255,0.08)'
                          : '#e6ecf5',
                      transition: 'height 0.25s ease',
                    }}
                  />
                </div>
                <div
                  style={{
                    height: 18,
                    marginTop: 6,
                    fontSize: 10,
                    color: isDark ? 'rgba(255,255,255,0.45)' : 'rgba(0,0,0,0.45)',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {showLabel ? pt.hour : ''}
                </div>
              </div>
            </Tooltip>
          );
        })}
      </div>
    </div>
  );
};

export const DashboardPage: React.FC = () => {
  const { t, locale, themeMode } = useApp();
  const isDark = themeMode === 'dark';

  const [data, setData] = useState<DashboardData | null>(null);
  const [realtime, setRealtime] = useState<DashboardRealtimeData | null>(null);
  const [loading, setLoading] = useState(false);
  const [regionQuery, setRegionQuery] = useState('');
  const [windowSec, setWindowSec] = useState(600);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [coreUpdate, setCoreUpdate] = useState<CoreUpdateInfo | null>(null);

  const loadDashboard = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.get<DashboardData>('/api/v1/dashboard');
      setData(res);
    } finally {
      setLoading(false);
    }
  }, []);

  const loadRealtime = useCallback(async (winSec: number) => {
    try {
      const res = await api.get<DashboardRealtimeData>(`/api/v1/dashboard/realtime?window_sec=${winSec}`);
      setRealtime(res);
    } catch {
      // ignore transient poll errors
    }
  }, []);

  useEffect(() => {
    loadDashboard();
    const timer = setInterval(() => {
      if (!document.hidden) loadDashboard();
    }, 10000);
    return () => clearInterval(timer);
  }, [loadDashboard]);

  useEffect(() => {
    loadRealtime(windowSec);
    const timer = setInterval(() => {
      if (!document.hidden) loadRealtime(windowSec);
    }, 1500);
    const onVisible = () => {
      if (!document.hidden) loadRealtime(windowSec);
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [loadRealtime, windowSec]);

  const handleOriginChange = async (region: string) => {
    try {
      await api.put('/api/v1/dashboard/origin', { origin_region: region });
      await loadRealtime(windowSec);
      message.success(t('saved'));
    } catch (err: any) {
      message.error(err?.message || 'Failed');
    }
  };

  const handleCheckCoreUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const info = await api.get<CoreUpdateInfo>('/api/v1/system/core-update?force=1');
      setCoreUpdate(info);
      if (info.has_update) {
        message.info(`${t('coreUpdateAvailable')}: Mihomo ${info.latest_version}`);
      } else {
        message.success(`Mihomo ${info.current_version} · ${t('coreUpToDate')}`);
      }
    } catch (err: any) {
      message.error(err?.message || t('coreUpdateFailed'));
    } finally {
      setCheckingUpdate(false);
    }
  };

  const filteredRegions = useMemo(() => {
    const q = regionQuery.trim().toLowerCase();
    const list = data?.region_stats || [];
    if (!q) return list;
    return list.filter((item) => {
      const label = formatRegionLabel(item.region, locale).toLowerCase();
      return item.region.toLowerCase().includes(q) || label.includes(q);
    });
  }, [data, regionQuery, locale]);

  const rt = realtime?.runtime;
  const memInuse = rt?.mem_inuse_bytes ?? 0;
  const memAlloc = rt?.mem_alloc_bytes ?? 0;
  const memSys = rt?.mem_sys_bytes ?? 0;
  const memPct = memSys > 0 ? Math.min(100, Math.round((memInuse / memSys) * 100)) : 0;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Top Overview KPI Grid: Pool Summary + Real-time Speed, Core Memory & Runtime Telemetry */}
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <Statistic
              title={t('healthyNodes')}
              value={data?.healthy_nodes ?? 0}
              suffix={`/ ${data?.enabled_nodes ?? 0}`}
              prefix={<CloudServerOutlined />}
              styles={{ content: { color: '#52c41a', fontSize: 22 } }}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <Statistic
              title={t('uniqueExitIPs')}
              value={data?.unique_exit_ips ?? 0}
              prefix={<GlobalOutlined />}
              styles={{ content: { color: '#1677ff', fontSize: 22 } }}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <Statistic
              title={t('totalTraffic')}
              value={formatBytes(data?.total_traffic_bytes)}
              prefix={<SwapOutlined />}
              styles={{ content: { fontSize: 22 } }}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <Statistic
              title={t('totalAccounts')}
              value={data?.total_accounts ?? 0}
              suffix={`/ ${data?.total_subscriptions ?? 0}`}
              prefix={<TeamOutlined />}
              styles={{ content: { fontSize: 22 } }}
            />
          </Card>
        </Col>

        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <div style={{ fontSize: 12, color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.48)', marginBottom: 6 }}>
              <DashboardOutlined style={{ marginRight: 6, color: '#13c2c2' }} />
              {t('realtimeSpeed')}
            </div>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 14, flexWrap: 'wrap' }}>
              <span style={{ fontSize: 20, fontWeight: 700, color: '#13c2c2', fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>
                <ArrowDownOutlined style={{ fontSize: 14, marginRight: 3 }} />
                {formatSpeed(rt?.rx_rate_bps)}
              </span>
              <span style={{ fontSize: 15, fontWeight: 600, color: '#1677ff', fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>
                <ArrowUpOutlined style={{ fontSize: 12, marginRight: 2 }} />
                {formatSpeed(rt?.tx_rate_bps)}
              </span>
            </div>
            <div style={{ marginTop: 8, fontSize: 11, color: isDark ? 'rgba(255,255,255,0.48)' : 'rgba(0,0,0,0.45)' }}>
              {t('peakLabel')}: ↓ {formatSpeed(rt?.peak_rx_rate_bps)} · ↑ {formatSpeed(rt?.peak_tx_rate_bps)}
            </div>
          </Card>
        </Col>

        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <div style={{ fontSize: 12, color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.48)', marginBottom: 6 }}>
              <DatabaseOutlined style={{ marginRight: 6, color: '#722ed1' }} />
              {t('coreMemory')}
            </div>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 8 }}>
              <span style={{ fontSize: 20, fontWeight: 700, fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>
                {formatBytes(memInuse)}
              </span>
              <Text type="secondary" style={{ fontSize: 12 }}>
                / {formatBytes(memSys)} {t('sysMem')}
              </Text>
            </div>
            <div
              style={{
                marginTop: 8,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                fontSize: 11,
                color: isDark ? 'rgba(255,255,255,0.48)' : 'rgba(0,0,0,0.45)',
              }}
            >
              <span>
                {t('heapAlloc')}: {formatBytes(memAlloc)}
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <div
                  style={{
                    width: 56,
                    height: 5,
                    borderRadius: 3,
                    overflow: 'hidden',
                    background: isDark ? 'rgba(255,255,255,0.08)' : '#e8edf5',
                  }}
                >
                  <div
                    style={{
                      width: `${memPct}%`,
                      height: '100%',
                      borderRadius: 3,
                      background: 'linear-gradient(90deg, #722ed1 0%, #1677ff 100%)',
                    }}
                  />
                </div>
                <span style={{ fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>{memPct}%</span>
              </div>
            </div>
          </Card>
        </Col>

        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <div style={{ fontSize: 12, color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.48)', marginBottom: 6 }}>
              <ThunderboltOutlined style={{ marginRight: 6, color: '#fa8c16' }} />
              {t('activeConns')} / {t('requestRate1m')}
            </div>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 12 }}>
              <span style={{ fontSize: 20, fontWeight: 700, fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>
                {rt?.active_connections ?? data?.active_connections ?? 0}
              </span>
              <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                {rt?.requests_per_min ?? 0} req/min
              </Tag>
            </div>
            <div style={{ marginTop: 8, fontSize: 11, color: isDark ? 'rgba(255,255,255,0.48)' : 'rgba(0,0,0,0.45)' }}>
              <LinkOutlined style={{ marginRight: 4 }} />
              {t('activeSticky')}: {rt?.active_sticky_sessions ?? data?.active_sticky_sessions ?? 0}
            </div>
          </Card>
        </Col>

        <Col xs={24} sm={12} xl={6}>
          <Card size="small" style={{ height: '100%' }} styles={{ body: { padding: '14px 16px' } }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6, marginBottom: 6 }}>
              <span style={{ fontSize: 12, color: isDark ? 'rgba(255,255,255,0.55)' : 'rgba(0,0,0,0.48)', whiteSpace: 'nowrap' }}>
                <CloudServerOutlined style={{ marginRight: 6, color: '#52c41a' }} />
                {t('coreRuntime')}
              </span>
              <Space size={4} align="center">
                {rt?.core_version && (
                  <Tooltip title={rt.go_version ? `Mihomo ${rt.core_version} · ${rt.go_version}` : `Mihomo ${rt.core_version}`}>
                    <Tag
                      color={coreUpdate?.has_update ? 'orange' : 'default'}
                      style={{
                        margin: 0,
                        fontSize: 10.5,
                        lineHeight: '17px',
                        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
                      }}
                    >
                      Mihomo {rt.core_version}
                    </Tag>
                  </Tooltip>
                )}
                {coreUpdate?.has_update ? (
                  <Tooltip title={`${t('coreUpdateAvailable')}: ${coreUpdate.latest_version}`}>
                    <a
                      href={coreUpdate.release_url}
                      target="_blank"
                      rel="noreferrer"
                      style={{ fontSize: 11, fontWeight: 600, color: '#fa8c16', whiteSpace: 'nowrap' }}
                    >
                      {coreUpdate.latest_version} ↗
                    </a>
                  </Tooltip>
                ) : (
                  <Tooltip
                    title={
                      coreUpdate && !coreUpdate.has_update
                        ? `${t('coreUpToDate')} (${coreUpdate.latest_version})`
                        : t('checkCoreUpdate')
                    }
                  >
                    <Button
                      type="text"
                      size="small"
                      style={{ width: 20, height: 20, minWidth: 20, padding: 0 }}
                      icon={
                        checkingUpdate ? (
                          <SyncOutlined spin style={{ fontSize: 12 }} />
                        ) : coreUpdate && !coreUpdate.has_update ? (
                          <CheckCircleOutlined style={{ fontSize: 12, color: '#52c41a' }} />
                        ) : (
                          <SyncOutlined style={{ fontSize: 12, color: isDark ? 'rgba(255,255,255,0.5)' : '#8c8c8c' }} />
                        )
                      }
                      onClick={handleCheckCoreUpdate}
                    />
                  </Tooltip>
                )}
              </Space>
            </div>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 12, flexWrap: 'wrap' }}>
              <span style={{ fontSize: 20, fontWeight: 700, fontFamily: 'ui-monospace, SFMono-Regular, monospace' }}>
                {rt?.goroutines ?? 0}
              </span>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {t('goroutinesLabel')} · {rt?.loaded_adapters ?? 0} {t('adaptersLabel')}
              </Text>
            </div>
            <div style={{ marginTop: 8, fontSize: 11, color: isDark ? 'rgba(255,255,255,0.48)' : 'rgba(0,0,0,0.45)' }}>
              {t('uptimeLabel')}: {formatUptime(rt?.uptime_sec)}
            </div>
          </Card>
        </Col>
      </Row>

      {/* Row 2: Global 3-Hop Pixel Traffic Map (3D Globe + 2D Map Switchable) */}
      <TrafficMapCard
        data={realtime?.traffic_map ?? null}
        windowSec={windowSec}
        onWindowSecChange={setWindowSec}
        onOriginChange={handleOriginChange}
        isDark={isDark}
      />

      {/* Row 3: 60s Real-Time Speed Chart + 24h Hourly Traffic Chart */}
      <Row gutter={[16, 16]}>
        <Col xs={24} lg={12}>
          <Card title={t('realtimeSpeedChart')}>
            <RealtimeSpeedChart
              points={realtime?.speed_history || []}
              txRateBps={rt?.tx_rate_bps ?? 0}
              rxRateBps={rt?.rx_rate_bps ?? 0}
              peakTxRateBps={rt?.peak_tx_rate_bps ?? 0}
              peakRxRateBps={rt?.peak_rx_rate_bps ?? 0}
              isDark={isDark}
            />
          </Card>
        </Col>
        <Col xs={24} lg={12}>
          <Card
            title={t('hourlyTraffic')}
            extra={
              <Button size="small" icon={<ReloadOutlined />} onClick={loadDashboard} loading={loading}>
                {t('refresh')}
              </Button>
            }
          >
            <HourlyTrafficChart points={data?.hourly_stats || []} isDark={isDark} />
          </Card>
        </Col>
      </Row>

      {/* Region Distribution Table */}
      <Card
        title={t('regionDistribution')}
        extra={
          <Input.Search
            allowClear
            placeholder={t('searchRegion')}
            value={regionQuery}
            onChange={(e) => setRegionQuery(e.target.value)}
            style={{ width: 200 }}
          />
        }
      >
        <Table<RegionStat>
          rowKey="region"
          loading={loading && !data}
          dataSource={filteredRegions}
          pagination={{ pageSize: 8, showSizeChanger: false, showTotal: (total) => `${total}` }}
          scroll={{ y: 360 }}
          size="small"
          columns={[
            {
              title: t('region'),
              dataIndex: 'region',
              render: (v: string) => <RegionTag code={v} />,
            },
            {
              title: t('totalNodesCol'),
              dataIndex: 'total_nodes',
              sorter: (a, b) => a.total_nodes - b.total_nodes,
            },
            {
              title: t('healthyNodesCol'),
              dataIndex: 'healthy_nodes',
              sorter: (a, b) => a.healthy_nodes - b.healthy_nodes,
              render: (v: number) => <Tag color={v > 0 ? 'green' : 'default'}>{v}</Tag>,
            },
            {
              title: t('uniqueIPsCol'),
              dataIndex: 'unique_exit_ips',
              sorter: (a, b) => a.unique_exit_ips - b.unique_exit_ips,
              render: (v: number) => <Tag color="geekblue">{v}</Tag>,
            },
          ]}
        />
      </Card>
    </div>
  );
};
