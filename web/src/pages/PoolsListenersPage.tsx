import React, { useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  message,
} from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { api } from '../api';
import { NodePool, ProxyListener, ProxyNode, Subscription } from '../types';
import { useApp } from '../context/AppContext';
import { RegionTag } from '../components/RegionTag';
import { COMMON_REGION_CODES, buildRegionOptions } from '../utils/regions';

export const PoolsListenersPage: React.FC = () => {
  const { t, locale } = useApp();
  const [pools, setPools] = useState<NodePool[]>([]);
  const [listeners, setListeners] = useState<ProxyListener[]>([]);
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(false);

  const [poolModal, setPoolModal] = useState(false);
  const [editingPool, setEditingPool] = useState<NodePool | null>(null);
  const [poolForm] = Form.useForm();
  const [probingPoolId, setProbingPoolId] = useState<number | null>(null);

  const [lnModal, setLnModal] = useState(false);
  const [editingLn, setEditingLn] = useState<ProxyListener | null>(null);
  const [lnForm] = Form.useForm();
  const tlsWatch = Form.useWatch('tls_enabled', lnForm);

  const load = async () => {
    setLoading(true);
    try {
      const [p, l, s, n] = await Promise.all([
        api.get<NodePool[]>('/api/v1/pools'),
        api.get<ProxyListener[]>('/api/v1/listeners'),
        api.get<Subscription[]>('/api/v1/subscriptions'),
        api.get<ProxyNode[]>('/api/v1/nodes'),
      ]);
      setPools(p || []);
      setListeners(l || []);
      setSubs(s || []);
      setNodes(n || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const regionOptions = useMemo(() => {
    const existing = nodes.map((n) => n.effective_region).filter(Boolean);
    return buildRegionOptions(existing.length > 0 ? existing : COMMON_REGION_CODES, locale);
  }, [nodes, locale]);

  const subNameMap = useMemo(() => new Map<number, string>(subs.map((s) => [s.id, s.name])), [subs]);
  const poolNameMap = useMemo(() => new Map<number, string>(pools.map((p) => [p.id, p.name])), [pools]);

  const savePool = async () => {
    const v = await poolForm.validateFields();
    const payload = {
      name: v.name,
      description: v.description || '',
      subscription_ids: v.subscription_ids || [],
      regions: v.regions || [],
      node_ids: [],
      target_probe_url: v.target_probe_url || '',
      target_probe_ua: v.target_probe_ua || '',
      exclude_cf_blocked: v.exclude_cf_blocked ?? true,
    };
    if (editingPool) {
      await api.put(`/api/v1/pools/${editingPool.id}`, payload);
    } else {
      await api.post('/api/v1/pools', payload);
    }
    message.success(t('saved'));
    setPoolModal(false);
    setEditingPool(null);
    poolForm.resetFields();
    load();
  };

  const handleProbePool = async (poolId: number) => {
    setProbingPoolId(poolId);
    try {
      const res = await api.post<{ total: number; passed: number; excluded: number }>(`/api/v1/pools/${poolId}/probe`);
      message.success(
        t('poolProbeResult')
          .replace('{passed}', String(res.passed))
          .replace('{total}', String(res.total))
          .replace('{excluded}', String(res.excluded))
      );
      load();
    } catch (err: any) {
      message.error(err.message);
    } finally {
      setProbingPoolId(null);
    }
  };

  const saveListener = async () => {
    const v = await lnForm.validateFields();
    try {
      const payload = { ...v, default_region: v.default_region || '' };
      if (editingLn) {
        await api.put(`/api/v1/listeners/${editingLn.id}`, payload);
      } else {
        await api.post('/api/v1/listeners', payload);
      }
      message.success(t('saved'));
      setLnModal(false);
      setEditingLn(null);
      lnForm.resetFields();
      load();
    } catch (err: any) {
      message.error(err.message);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <Card
        title={t('proxyListeners')}
        extra={
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              setEditingLn(null);
              lnForm.resetFields();
              lnForm.setFieldsValue({ enabled: true, tls_enabled: false, default_pool_id: 0 });
              setLnModal(true);
            }}
          >
            {t('addListener')}
          </Button>
        }
      >
        <Table<ProxyListener>
          rowKey="id"
          dataSource={listeners}
          loading={loading}
          pagination={false}
          size="small"
          columns={[
            {
              title: t('name'),
              render: (_, r) => (
                <Space>
                  {r.name}
                  {r.is_primary && <Tag color="blue">{t('primaryPort')}</Tag>}
                </Space>
              ),
            },
            { title: t('listenAddr'), dataIndex: 'listen_addr' },
            {
              title: 'TLS',
              dataIndex: 'tls_enabled',
              render: (v: boolean) => (v ? <Tag color="green">TLS</Tag> : <Tag>{t('tlsPlain')}</Tag>),
            },
            {
              title: t('bindPool'),
              dataIndex: 'default_pool_id',
              render: (id: number) => (id ? <Tag color="purple">{poolNameMap.get(id) || `#${id}`}</Tag> : t('globalPool')),
            },
            {
              title: t('defaultRegion'),
              dataIndex: 'default_region',
              render: (v: string) => <RegionTag code={v} />,
            },
            {
              title: t('status'),
              dataIndex: 'enabled',
              render: (v: boolean) => (v ? <Tag color="green">{t('enabled')}</Tag> : <Tag>{t('disabled')}</Tag>),
            },
            {
              title: t('actions'),
              render: (_, r) => (
                <Space size="small">
                  <Button
                    size="small"
                    icon={<EditOutlined />}
                    onClick={() => {
                      setEditingLn(r);
                      lnForm.setFieldsValue({
                        ...r,
                        default_pool_id: r.default_pool_id && poolNameMap.has(r.default_pool_id) ? r.default_pool_id : 0,
                        default_region: r.default_region || undefined,
                      });
                      setLnModal(true);
                    }}
                  />
                  {!r.is_primary && (
                    <Popconfirm
                      title={t('confirmDelete')}
                      onConfirm={async () => {
                        await api.del(`/api/v1/listeners/${r.id}`);
                        load();
                      }}
                    >
                      <Button size="small" danger icon={<DeleteOutlined />} />
                    </Popconfirm>
                  )}
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Card
        title={t('nodePools')}
        extra={
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              setEditingPool(null);
              poolForm.resetFields();
              poolForm.setFieldsValue({ exclude_cf_blocked: true });
              setPoolModal(true);
            }}
          >
            {t('addPool')}
          </Button>
        }
      >
        <Table<NodePool>
          rowKey="id"
          dataSource={pools}
          loading={loading}
          pagination={false}
          size="small"
          columns={[
            { title: t('name'), dataIndex: 'name' },
            { title: t('remark'), dataIndex: 'description', render: (v: string) => v || '-' },
            {
              title: t('subscriptions'),
              dataIndex: 'subscription_ids',
              render: (ids: number[]) => {
                const validIds = (ids || []).filter((id) => subNameMap.has(id));
                return validIds.length
                  ? validIds.map((id) => <Tag key={id}>{subNameMap.get(id)}</Tag>)
                  : t('all');
              },
            },
            {
              title: t('region'),
              dataIndex: 'regions',
              render: (regs: string[]) =>
                regs?.length ? regs.map((r) => <RegionTag key={r} code={r} />) : t('all'),
            },
            {
              title: t('poolTargetProbe'),
              render: (_, r) =>
                r.target_probe_url ? (
                  <Space size={4} wrap>
                    <Tag color="cyan">{r.target_probe_url}</Tag>
                    {(r.blocked_node_count || 0) > 0 && (
                      <Tag color="volcano">
                        {t('poolExcludedCount').replace('{count}', String(r.blocked_node_count))}
                      </Tag>
                    )}
                  </Space>
                ) : (
                  '-'
                ),
            },
            {
              title: t('actions'),
              render: (_, r) => (
                <Space size="small">
                  {r.target_probe_url && (
                    <Button
                      size="small"
                      icon={<SafetyCertificateOutlined />}
                      loading={probingPoolId === r.id}
                      onClick={() => handleProbePool(r.id)}
                    >
                      {t('poolProbeNow')}
                    </Button>
                  )}
                  <Button
                    size="small"
                    icon={<EditOutlined />}
                    onClick={() => {
                      setEditingPool(r);
                      poolForm.setFieldsValue({
                        ...r,
                        subscription_ids: (r.subscription_ids || []).filter((id) => subNameMap.has(id)),
                        exclude_cf_blocked: r.exclude_cf_blocked ?? true,
                      });
                      setPoolModal(true);
                    }}
                  />
                  <Popconfirm
                    title={t('confirmDelete')}
                    onConfirm={async () => {
                      await api.del(`/api/v1/pools/${r.id}`);
                      load();
                    }}
                  >
                    <Button size="small" danger icon={<DeleteOutlined />} />
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        title={editingPool ? t('editPool') : t('addPool')}
        open={poolModal}
        onCancel={() => setPoolModal(false)}
        onOk={savePool}
      >
        <Form form={poolForm} layout="vertical">
          <Form.Item name="name" label={t('name')} rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="description" label={t('remark')}>
            <Input />
          </Form.Item>
          <Form.Item name="subscription_ids" label={t('subscriptions')}>
            <Select
              mode="multiple"
              allowClear
              options={subs.map((s) => ({ label: s.name, value: s.id }))}
            />
          </Form.Item>
          <Form.Item name="regions" label={t('region')}>
            <Select
              mode="multiple"
              allowClear
              showSearch
              optionFilterProp="label"
              options={regionOptions}
              placeholder={t('selectRegion')}
            />
          </Form.Item>
          <Form.Item name="target_probe_url" label={t('poolTargetProbeURL')}>
            <Input placeholder={t('poolTargetProbeURLPlaceholder')} />
          </Form.Item>
          <Form.Item name="target_probe_ua" label={t('poolTargetProbeUA')}>
            <Input placeholder="Mozilla/5.0 ..." />
          </Form.Item>
          <Form.Item name="exclude_cf_blocked" label={t('poolExcludeCF')} valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={editingLn ? t('editListener') : t('addListener')}
        open={lnModal}
        onCancel={() => setLnModal(false)}
        onOk={saveListener}
        width={560}
      >
        <Form form={lnForm} layout="vertical">
          <Form.Item name="name" label={t('name')} rules={[{ required: true }]}>
            <Input placeholder="JP Dedicated Port" />
          </Form.Item>
          <Form.Item name="listen_addr" label={t('listenAddr')} rules={[{ required: true }]}>
            <Input placeholder=":10801" />
          </Form.Item>
          <Form.Item name="default_pool_id" label={t('bindPool')}>
            <Select
              options={[
                { label: t('globalPool'), value: 0 },
                ...pools.map((p) => ({ label: p.name, value: p.id })),
              ]}
            />
          </Form.Item>
          <Form.Item name="default_region" label={t('defaultRegion')}>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              options={regionOptions}
              placeholder={t('selectRegion')}
            />
          </Form.Item>
          <Form.Item name="enabled" label={t('enabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
          <Form.Item name="tls_enabled" label={t('tlsEnabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
          {tlsWatch && (
            <>
              <Form.Item name="tls_cert_pem" label={t('tlsCert')}>
                <Input.TextArea rows={3} placeholder="-----BEGIN CERTIFICATE-----" />
              </Form.Item>
              <Form.Item name="tls_key_pem" label={t('tlsKey')}>
                <Input.TextArea rows={3} placeholder="-----BEGIN PRIVATE KEY-----" />
              </Form.Item>
            </>
          )}
        </Form>
      </Modal>
    </div>
  );
};
