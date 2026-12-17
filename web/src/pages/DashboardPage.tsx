import React, { useEffect, useMemo, useState } from 'react';
import { Button, Card, Col, Input, Row, Space, Statistic, Table, Tag, Tooltip, Typography } from 'antd';
import {
  CloudServerOutlined,
  GlobalOutlined,
  LinkOutlined,
  ReloadOutlined,
  SwapOutlined,
  TeamOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { api } from '../api';
import { DashboardData, HourlyTrafficPoint, RegionStat } from '../types';
import { useApp } from '../context/AppContext';
import { formatBytes } from '../utils/format';
import { RegionTag } from '../components/RegionTag';
import { formatRegionLabel } from '../utils/regions';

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
  const [data, setData] = useState<DashboardData | null>(null);
  const [loading, setLoading] = useState(false);
  const [regionQuery, setRegionQuery] = useState('');

  const load = async () => {
    setLoading(true);
    try {
      const res = await api.get<DashboardData>('/api/v1/dashboard');
      setData(res);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    const timer = setInterval(load, 8000);
    return () => clearInterval(timer);
  }, []);

  const filteredRegions = useMemo(() => {
    const q = regionQuery.trim().toLowerCase();
    const list = data?.region_stats || [];
    if (!q) return list;
    return list.filter((item) => {
      const label = formatRegionLabel(item.region, locale).toLowerCase();
      return item.region.toLowerCase().includes(q) || label.includes(q);
    });
  }, [data, regionQuery, locale]);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('healthyNodes')}
              value={data?.healthy_nodes ?? 0}
              suffix={`/ ${data?.enabled_nodes ?? 0}`}
              prefix={<CloudServerOutlined />}
              styles={{ content: { color: '#52c41a' } }}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('uniqueExitIPs')}
              value={data?.unique_exit_ips ?? 0}
              prefix={<GlobalOutlined />}
              styles={{ content: { color: '#1677ff' } }}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('activeConns')}
              value={data?.active_connections ?? 0}
              prefix={<ThunderboltOutlined />}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('activeSticky')}
              value={data?.active_sticky_sessions ?? 0}
              prefix={<LinkOutlined />}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('totalTraffic')}
              value={formatBytes(data?.total_traffic_bytes)}
              prefix={<SwapOutlined />}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={8}>
          <Card>
            <Statistic
              title={t('totalAccounts')}
              value={data?.total_accounts ?? 0}
              suffix={`/ ${data?.total_subscriptions ?? 0}`}
              prefix={<TeamOutlined />}
            />
          </Card>
        </Col>
      </Row>

      <Card
        title={t('hourlyTraffic')}
        extra={
          <Button icon={<ReloadOutlined />} onClick={load} loading={loading}>
            {t('refresh')}
          </Button>
        }
      >
        <HourlyTrafficChart points={data?.hourly_stats || []} isDark={themeMode === 'dark'} />
      </Card>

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
