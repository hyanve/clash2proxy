import React, { useEffect, useMemo, useState } from 'react';
import { Button, Card, Space, Switch, Table, Tag, Tooltip } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { api } from '../api';
import { AccessLog } from '../types';
import { useApp } from '../context/AppContext';
import { formatBytes } from '../utils/format';
import { RegionTag } from '../components/RegionTag';
import { regionCodeToFlag } from '../utils/regions';

function formatTime24(iso: string): string {
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export const LogsPage: React.FC = () => {
  const { t } = useApp();
  const [logs, setLogs] = useState<AccessLog[]>([]);
  const [loading, setLoading] = useState(false);
  const [auto, setAuto] = useState(true);
  const [hidePreflight, setHidePreflight] = useState<boolean>(() => {
    const saved = localStorage.getItem('c2p_hide_407');
    return saved === null ? true : saved === 'true';
  });

  const load = async () => {
    setLoading(true);
    try {
      const res = await api.get<AccessLog[]>('/api/v1/logs?limit=200');
      setLogs(res || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  useEffect(() => {
    if (!auto) return;
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [auto]);

  const displayedLogs = useMemo(() => {
    if (!hidePreflight) return logs;
    return logs.filter(
      (l) => !(l.status === 'auth_failed' && l.error === 'proxy authentication required')
    );
  }, [logs, hidePreflight]);

  const statusMeta = (st: string) => {
    switch (st) {
      case 'ok':
        return { color: 'green', label: t('statusOk') };
      case 'rejected':
        return { color: 'orange', label: t('statusRejected') };
      case 'auth_failed':
        return { color: 'orange', label: t('statusAuthFailed') };
      case 'no_node':
        return { color: 'red', label: t('statusNoNode') };
      default:
        return { color: 'red', label: t('statusDialFailed') };
    }
  };

  return (
    <Card
      title={t('liveLogs')}
      extra={
        <Space>
          <Switch
            checked={hidePreflight}
            onChange={(checked) => {
              setHidePreflight(checked);
              localStorage.setItem('c2p_hide_407', String(checked));
            }}
            checkedChildren={t('hideAuthPreflight')}
            unCheckedChildren={t('hideAuthPreflight')}
          />
          <Switch checked={auto} onChange={setAuto} checkedChildren={t('autoRefresh')} unCheckedChildren="Off" />
          <Button icon={<ReloadOutlined />} onClick={load} loading={loading}>
            {t('refresh')}
          </Button>
        </Space>
      }
    >
      <Table<AccessLog>
        rowKey="id"
        dataSource={displayedLogs}
        loading={loading && logs.length === 0}
        size="small"
        scroll={{ x: 1120 }}
        pagination={{ pageSize: 25 }}
        columns={[
          {
            title: t('colTime'),
            dataIndex: 'timestamp',
            width: 90,
            render: (v: string) => formatTime24(v),
          },
          { title: t('colClientIP'), dataIndex: 'client_ip', width: 125, render: (v: string) => v || '-' },
          { title: t('colAccount'), dataIndex: 'account_name', width: 110, render: (v: string) => v || '-' },
          {
            title: t('colProtocol'),
            dataIndex: 'protocol',
            width: 80,
            render: (v: string) => <Tag>{v.toUpperCase()}</Tag>,
          },
          {
            title: t('colTarget'),
            dataIndex: 'target',
            ellipsis: true,
            render: (v: string, r) =>
              r.target_region && r.target_region !== 'OTHER' ? (
                <span>
                  {regionCodeToFlag(r.target_region)} {v}
                </span>
              ) : (
                v
              ),
          },
          {
            title: t('colRegion'),
            width: 145,
            render: (_, r) => <RegionTag code={r.node_region || r.req_region} />,
          },
          { title: t('colNode'), dataIndex: 'node_name', ellipsis: true, render: (v: string) => v || '-' },
          { title: t('colExitIP'), dataIndex: 'exit_ip', width: 125, render: (v: string) => v || '-' },
          { title: t('colRetries'), dataIndex: 'retries', width: 65 },
          { title: t('colDuration'), dataIndex: 'duration_ms', width: 80, render: (v: number) => `${v}ms` },
          { title: t('colTraffic'), width: 95, render: (_, r) => formatBytes(r.tx_bytes + r.rx_bytes) },
          {
            title: t('status'),
            dataIndex: 'status',
            width: 105,
            render: (st: string, r) => {
              const meta = statusMeta(st);
              return (
                <Tooltip title={r.error}>
                  <Tag color={meta.color}>{meta.label}</Tag>
                </Tooltip>
              );
            },
          },
        ]}
      />
    </Card>
  );
};
