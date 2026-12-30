import React, { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Descriptions,
  Dropdown,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Progress,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
  message,
} from 'antd';
import {
  CheckCircleOutlined,
  ClockCircleOutlined,
  CloseCircleOutlined,
  CloudServerOutlined,
  DeleteOutlined,
  EditOutlined,
  ExclamationCircleOutlined,
  GlobalOutlined,
  InboxOutlined,
  PlusOutlined,
  QrcodeOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SyncOutlined,
  ThunderboltOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import { api } from '../api';
import { BatchURLTestResponse, ProxyNode, Subscription, URLTestResult } from '../types';
import { useApp } from '../context/AppContext';
import { decodeQRImageFile, formatBytes, formatDate, formatDateTime, getExpireInfo } from '../utils/format';
import { RegionTag } from '../components/RegionTag';
import { COMMON_REGION_CODES, buildRegionOptions } from '../utils/regions';

const { Text } = Typography;

export const SubscriptionsPage: React.FC = () => {
  const { t, locale } = useApp();
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(false);

  // Import modal
  const [addOpen, setAddOpen] = useState(false);
  const [importTab, setImportTab] = useState<'url' | 'file' | 'qr'>('url');
  const [qrDecoded, setQrDecoded] = useState('');
  const [addForm] = Form.useForm();
  const proxyModeWatch = Form.useWatch('proxy_mode', addForm) || 'direct';
  const [saving, setSaving] = useState(false);

  // Edit subscription modal
  const [editingSub, setEditingSub] = useState<Subscription | null>(null);
  const [editSubForm] = Form.useForm();
  const editProxyModeWatch = Form.useWatch('proxy_mode', editSubForm) || 'direct';

  // Edit node modal
  const [editNode, setEditNode] = useState<ProxyNode | null>(null);
  const [nodeForm] = Form.useForm();

  // Target URL & CF Shield test modal (single + batch)
  const [testNode, setTestNode] = useState<ProxyNode | null>(null);
  const [batchTestOpen, setBatchTestOpen] = useState(false);
  const [selectedNodeIds, setSelectedNodeIds] = useState<React.Key[]>([]);
  const [testURL, setTestURL] = useState('https://chatgpt.com');
  const [testUA, setTestUA] = useState(
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36'
  );
  const [testingURL, setTestingURL] = useState(false);
  const [testResult, setTestResult] = useState<URLTestResult | null>(null);
  const [batchTestResult, setBatchTestResult] = useState<BatchURLTestResponse | null>(null);

  // Node filters
  const [search, setSearch] = useState('');
  const [subFilter, setSubFilter] = useState<number | 'ALL'>('ALL');
  const [protoFilter, setProtoFilter] = useState<string>('ALL');
  const [regionFilter, setRegionFilter] = useState<string>('ALL');
  const [statusFilter, setStatusFilter] = useState<string>('ALL');

  const loadAll = async () => {
    setLoading(true);
    try {
      const [s, n] = await Promise.all([
        api.get<Subscription[]>('/api/v1/subscriptions'),
        api.get<ProxyNode[]>('/api/v1/nodes'),
      ]);
      setSubs(s || []);
      setNodes(n || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadAll();
  }, []);

  const subNameMap = useMemo(() => new Map<number, string>(subs.map((s) => [s.id, s.name])), [subs]);

  const handleQRFile = async (file: File) => {
    const text = await decodeQRImageFile(file);
    if (!text) {
      message.error(t('qrDecodeFail'));
      return false;
    }
    setQrDecoded(text);
    message.success(t('qrDecodedSuccess'));
    return false;
  };

  const handlePaste = async (e: React.ClipboardEvent) => {
    if (importTab !== 'qr') return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (let i = 0; i < items.length; i++) {
      if (items[i].type.startsWith('image/')) {
        const f = items[i].getAsFile();
        if (f) {
          await handleQRFile(f);
          break;
        }
      }
    }
  };

  const handleCreateSub = async () => {
    try {
      const values = await addForm.validateFields();
      setSaving(true);

      let source_type: 'url' | 'file' | 'manual' = importTab === 'url' ? 'url' : 'file';
      let url = values.url || '';
      let content = values.content || '';

      if (importTab === 'qr') {
        const trimmed = qrDecoded.trim();
        if (!trimmed) {
          message.warning(t('qrDecodeFail'));
          setSaving(false);
          return;
        }
        if (/^(https?|clash):\/\//i.test(trimmed)) {
          source_type = 'url';
          url = trimmed;
        } else {
          source_type = 'manual';
          content = trimmed;
        }
      }

      const res = await api.post('/api/v1/subscriptions', {
        name: values.name,
        source_type,
        url,
        proxy_mode: values.proxy_mode || 'direct',
        proxy_url: values.proxy_url || '',
        content,
        auto_update_minutes: values.auto_update_minutes ?? 720,
        include_regex: values.include_regex || '',
        exclude_regex: values.exclude_regex || '',
        enabled: true,
      });
      if (res.sync_error) {
        message.warning(res.sync_error);
      } else {
        message.success(t('syncSuccess').replace('{count}', String(res.synced_nodes ?? 0)));
      }
      setAddOpen(false);
      addForm.resetFields();
      setQrDecoded('');
      loadAll();
    } catch (err: any) {
      if (err?.message) message.error(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleUpdateSub = async () => {
    if (!editingSub) return;
    try {
      const v = await editSubForm.validateFields();
      await api.put(`/api/v1/subscriptions/${editingSub.id}`, v);
      message.success(t('saved'));
      setEditingSub(null);
      loadAll();
    } catch (err: any) {
      if (err?.message) message.error(err.message);
    }
  };

  const handleToggleSub = async (sub: Subscription, enabled: boolean) => {
    await api.put(`/api/v1/subscriptions/${sub.id}`, { enabled });
    loadAll();
  };

  const handleSync = async (id: number, overrideMode?: string) => {
    try {
      const body = overrideMode ? { proxy_mode: overrideMode } : undefined;
      const res = await api.post<{ synced_nodes: number }>(`/api/v1/subscriptions/${id}/sync`, body);
      message.success(t('syncSuccess').replace('{count}', String(res.synced_nodes ?? 0)));
      loadAll();
    } catch (err: any) {
      message.error(err.message);
    }
  };

  const handleProbeAll = async () => {
    await api.post('/api/v1/nodes/probe-all');
    message.success(t('probeStarted'));
    setTimeout(loadAll, 2500);
  };

  const handleProbeOne = async (id: number) => {
    const res = await api.post(`/api/v1/nodes/${id}/probe`);
    if (res.Alive) {
      message.success(
        t('probeAliveMsg')
          .replace('{ms}', String(res.LatencyMs))
          .replace('{ip}', res.ExitIP || '-')
      );
    } else {
      message.warning(t('probeOfflineMsg'));
    }
    loadAll();
  };

  const handleRunURLTest = async () => {
    if (!testNode || !testURL.trim()) return;
    setTestingURL(true);
    setTestResult(null);
    try {
      const res = await api.post<URLTestResult>(`/api/v1/nodes/${testNode.id}/test`, {
        url: testURL.trim(),
        user_agent: testUA.trim(),
      });
      setTestResult(res);
    } catch (err: any) {
      message.error(err.message);
    } finally {
      setTestingURL(false);
    }
  };

  const existingRegions = useMemo(() => {
    const set = new Set<string>();
    nodes.forEach((n) => set.add(n.effective_region));
    return Array.from(set).sort();
  }, [nodes]);

  const existingProtos = useMemo(() => {
    const set = new Set<string>();
    nodes.forEach((n) => {
      if (n.protocol) set.add(n.protocol);
    });
    return Array.from(set).sort();
  }, [nodes]);

  const manualRegionOptions = useMemo(
    () => buildRegionOptions([...existingRegions, ...COMMON_REGION_CODES], locale),
    [existingRegions, locale]
  );

  const filteredNodes = useMemo(() => {
    const q = search.trim().toLowerCase();
    return nodes.filter((n) => {
      if (subFilter !== 'ALL' && n.subscription_id !== subFilter) return false;
      if (protoFilter !== 'ALL' && n.protocol !== protoFilter) return false;
      if (regionFilter !== 'ALL' && n.effective_region !== regionFilter) return false;
      if (statusFilter === 'alive' && (!n.enabled || !n.alive || n.in_cooldown)) return false;
      if (statusFilter === 'offline' && (!n.enabled || n.alive)) return false;
      if (statusFilter === 'cooldown' && !n.in_cooldown) return false;
      if (statusFilter === 'disabled' && n.enabled) return false;
      if (q && !n.name.toLowerCase().includes(q) && !n.exit_ip.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [nodes, subFilter, protoFilter, regionFilter, statusFilter, search]);

  const batchTargetIds = useMemo(() => {
    if (selectedNodeIds.length > 0) return selectedNodeIds.map((k) => Number(k));
    return filteredNodes.filter((n) => n.enabled).map((n) => n.id);
  }, [selectedNodeIds, filteredNodes]);

  const handleRunBatchURLTest = async () => {
    if (!testURL.trim() || batchTargetIds.length === 0) return;
    setTestingURL(true);
    setBatchTestResult(null);
    try {
      const res = await api.post<BatchURLTestResponse>('/api/v1/nodes/test-batch', {
        url: testURL.trim(),
        user_agent: testUA.trim(),
        node_ids: batchTargetIds,
      });
      setBatchTestResult(res);
    } catch (err: any) {
      message.error(err.message);
    } finally {
      setTestingURL(false);
    }
  };

  const subscriptionsTab = (
    <div>
      <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginBottom: 16 }}>
        <Button icon={<ReloadOutlined />} onClick={loadAll} loading={loading}>
          {t('refresh')}
        </Button>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setAddOpen(true)}>
          {t('addSubscription')}
        </Button>
      </div>

      {subs.length === 0 ? (
        <Empty description={t('noSubscriptions')} style={{ padding: '48px 0' }} />
      ) : (
        <Row gutter={[16, 16]}>
          {subs.map((r) => {
            const used = r.upload_bytes + r.download_bytes;
            const pct = r.total_bytes > 0 ? Math.min(100, Math.round((used / r.total_bytes) * 100)) : 0;
            const expireInfo = getExpireInfo(r.expire_at);
            const expireCardClass =
              expireInfo && expireInfo.level !== 'normal'
                ? `c2p-sub-card is-expire-${expireInfo.level}`
                : 'c2p-sub-card';

            const expireBadge = (() => {
              if (!expireInfo || expireInfo.level === 'normal') return null;
              if (expireInfo.level === 'expired') {
                return (
                  <Tag color="error" icon={<CloseCircleOutlined />} style={{ margin: 0 }}>
                    {t('subExpired')}
                  </Tag>
                );
              }
              if (expireInfo.level === 'urgent') {
                const label =
                  expireInfo.hoursLeft >= 1
                    ? t('subExpireInHours').replace('{hours}', String(expireInfo.hoursLeft))
                    : t('subExpireSoon');
                return (
                  <Tag color="volcano" icon={<ExclamationCircleOutlined />} style={{ margin: 0 }}>
                    {label}
                  </Tag>
                );
              }
              return (
                <Tag color="warning" icon={<ClockCircleOutlined />} style={{ margin: 0 }}>
                  {t('subExpireInDays').replace('{days}', String(expireInfo.daysLeft))}
                </Tag>
              );
            })();

            const expireTextType =
              expireInfo?.level === 'expired' || expireInfo?.level === 'urgent'
                ? 'danger'
                : expireInfo?.level === 'warning'
                  ? 'warning'
                  : 'secondary';

            return (
              <Col xs={24} md={12} xl={8} key={r.id}>
                <Card
                  size="small"
                  className={expireCardClass}
                  style={{ opacity: r.enabled ? 1 : 0.65 }}
                  title={
                    <Space size={6} wrap>
                      <Text strong ellipsis style={{ maxWidth: 165 }}>{r.name}</Text>
                      <Tag style={{ margin: 0 }}>{r.source_type.toUpperCase()}</Tag>
                      {r.source_type === 'url' && r.proxy_mode && r.proxy_mode !== 'direct' && (
                        <Tag color={r.proxy_mode === 'pool' ? 'blue' : 'purple'} style={{ margin: 0 }}>
                          {r.proxy_mode.toUpperCase()}
                        </Tag>
                      )}
                      {expireBadge}
                    </Space>
                  }
                  extra={
                    <Switch
                      size="small"
                      checked={r.enabled}
                      onChange={(checked) => handleToggleSub(r, checked)}
                    />
                  }
                >
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
                      <Text type="secondary">{t('subNodesCount')}: <Text strong>{r.node_count}</Text></Text>
                      <Text type="secondary">
                        {t('subLastSync')}:{' '}
                        {r.last_sync_at ? formatDateTime(r.last_sync_at) : t('subNeverSync')}
                      </Text>
                    </div>

                    {(r.total_bytes > 0 || r.expire_at) && (
                      <div>
                        {r.total_bytes > 0 && (
                          <Progress
                            percent={pct}
                            size="small"
                            status={expireInfo?.level === 'expired' ? 'exception' : undefined}
                            style={{ marginBottom: 2 }}
                          />
                        )}
                        <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                          {r.total_bytes > 0 ? (
                            <Text type="secondary">
                              {formatBytes(used)} / {formatBytes(r.total_bytes)}
                            </Text>
                          ) : (
                            <span />
                          )}
                          {r.expire_at && (
                            <Tooltip title={formatDateTime(r.expire_at)}>
                              <Text type={expireTextType}>
                                {t('subExpire')}: {formatDate(r.expire_at)}
                              </Text>
                            </Tooltip>
                          )}
                        </div>
                      </div>
                    )}

                    {r.last_error && (
                      <Tag color="red" style={{ whiteSpace: 'normal', margin: 0 }}>
                        {r.last_error}
                      </Tag>
                    )}

                    <div
                      style={{
                        display: 'flex',
                        justifyContent: 'space-between',
                        alignItems: 'center',
                        paddingTop: 8,
                        borderTop: '1px solid rgba(128,128,128,0.12)',
                      }}
                    >
                      <div>
                        {r.source_type === 'url' && (
                          <Dropdown.Button
                            size="small"
                            icon={<SyncOutlined />}
                            onClick={() => handleSync(r.id)}
                            menu={{
                              items: [
                                { key: 'pool', label: t('syncViaPool') },
                                { key: 'direct', label: t('syncDirect') },
                              ],
                              onClick: ({ key }) => handleSync(r.id, key),
                            }}
                          >
                            {t('syncNow')}
                          </Dropdown.Button>
                        )}
                      </div>
                      <Space size={6}>
                        <Button
                          size="small"
                          icon={<EditOutlined />}
                          onClick={() => {
                            setEditingSub(r);
                            editSubForm.setFieldsValue(r);
                          }}
                        >
                          {t('edit')}
                        </Button>
                        <Popconfirm
                          title={t('confirmDelete')}
                          onConfirm={async () => {
                            await api.del(`/api/v1/subscriptions/${r.id}`);
                            loadAll();
                          }}
                        >
                          <Button size="small" danger icon={<DeleteOutlined />} />
                        </Popconfirm>
                      </Space>
                    </div>
                  </div>
                </Card>
              </Col>
            );
          })}
        </Row>
      )}
    </div>
  );

  const nodesTab = (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, marginBottom: 16 }}>
        <Space wrap>
          <Input.Search
            placeholder={t('searchNodes')}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ width: 210 }}
            allowClear
          />
          <Select
            value={subFilter}
            onChange={setSubFilter}
            style={{ width: 160 }}
            options={[
              { label: t('filterAllSubs'), value: 'ALL' },
              ...subs.map((s) => ({ label: s.name, value: s.id })),
            ]}
          />
          <Select
            value={protoFilter}
            onChange={setProtoFilter}
            style={{ width: 130 }}
            options={[
              { label: t('filterAllProtos'), value: 'ALL' },
              ...existingProtos.map((p) => ({ label: p.toUpperCase(), value: p })),
            ]}
          />
          <Select
            showSearch
            optionFilterProp="label"
            value={regionFilter}
            onChange={setRegionFilter}
            style={{ width: 185 }}
            options={[
              { label: t('filterAllRegions'), value: 'ALL' },
              ...buildRegionOptions(existingRegions, locale),
            ]}
          />
          <Select
            value={statusFilter}
            onChange={setStatusFilter}
            style={{ width: 135 }}
            options={[
              { label: t('filterAllStatus'), value: 'ALL' },
              { label: t('filterAlive'), value: 'alive' },
              { label: t('filterOffline'), value: 'offline' },
              { label: t('filterCooldown'), value: 'cooldown' },
              { label: t('filterDisabled'), value: 'disabled' },
            ]}
          />
        </Space>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={loadAll} loading={loading}>
            {t('refresh')}
          </Button>
          <Button
            icon={<GlobalOutlined />}
            disabled={batchTargetIds.length === 0}
            onClick={() => {
              setBatchTestResult(null);
              setBatchTestOpen(true);
            }}
          >
            {t('batchTestTarget')} ({batchTargetIds.length})
          </Button>
          <Button type="primary" icon={<ThunderboltOutlined />} onClick={handleProbeAll}>
            {t('probeAll')}
          </Button>
        </Space>
      </div>

      <Table<ProxyNode>
        rowKey="id"
        rowSelection={{
          selectedRowKeys: selectedNodeIds,
          onChange: setSelectedNodeIds,
        }}
        dataSource={filteredNodes}
        loading={loading}
        size="small"
        scroll={{ x: 980 }}
        pagination={{ pageSize: 20, showSizeChanger: true }}
        columns={[
          { title: t('name'), dataIndex: 'name', ellipsis: true },
          {
            title: t('belongSub'),
            dataIndex: 'subscription_id',
            width: 140,
            ellipsis: true,
            render: (sid: number) => <Tag>{subNameMap.get(sid) || `#${sid}`}</Tag>,
          },
          {
            title: t('protocol'),
            dataIndex: 'protocol',
            width: 90,
            render: (v: string) => <Tag>{v.toUpperCase()}</Tag>,
          },
          {
            title: t('region'),
            width: 160,
            render: (_, r) => (
              <RegionTag
                code={r.effective_region}
                color={r.manual_region ? 'purple' : r.probed_region ? 'blue' : 'default'}
              />
            ),
          },
          { title: t('exitIP'), dataIndex: 'exit_ip', width: 135, render: (v: string) => v || '-' },
          {
            title: t('latency'),
            dataIndex: 'latency_ms',
            width: 90,
            sorter: (a, b) => a.latency_ms - b.latency_ms,
            render: (v: number, r) => (r.alive ? `${v} ms` : '-'),
          },
          {
            title: t('status'),
            width: 100,
            render: (_, r) => {
              if (!r.enabled) return <Tag>{t('disabled')}</Tag>;
              if (r.in_cooldown) return <Tag color="orange">{t('cooldown')}</Tag>;
              return r.alive ? <Tag color="green">{t('alive')}</Tag> : <Tag color="red">{t('offline')}</Tag>;
            },
          },
          {
            title: t('actions'),
            width: 245,
            render: (_, r) => (
              <Space size="small">
                <Button size="small" icon={<ThunderboltOutlined />} onClick={() => handleProbeOne(r.id)}>
                  {t('probeOne')}
                </Button>
                <Button
                  size="small"
                  icon={<GlobalOutlined />}
                  onClick={() => {
                    setTestNode(r);
                    setTestResult(null);
                  }}
                >
                  {t('testTarget')}
                </Button>
                <Button
                  size="small"
                  icon={<EditOutlined />}
                  onClick={() => {
                    setEditNode(r);
                    nodeForm.setFieldsValue({ enabled: r.enabled, manual_region: r.manual_region || undefined });
                  }}
                />
                <Popconfirm
                  title={t('confirmDelete')}
                  onConfirm={async () => {
                    await api.del(`/api/v1/nodes/${r.id}`);
                    loadAll();
                  }}
                >
                  <Button size="small" danger icon={<DeleteOutlined />} />
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />
    </div>
  );

  return (
    <Card>
      <Tabs
        items={[
          {
            key: 'subs',
            label: (
              <span>
                <CloudServerOutlined /> {t('subscriptions')} ({subs.length})
              </span>
            ),
            children: subscriptionsTab,
          },
          {
            key: 'nodes',
            label: (
              <span>
                <UnorderedListOutlined /> {t('nodes')} ({nodes.length})
              </span>
            ),
            children: nodesTab,
          },
        ]}
      />

      {/* Import Subscription Modal */}
      <Modal
        title={t('addSubscription')}
        open={addOpen}
        onCancel={() => setAddOpen(false)}
        onOk={handleCreateSub}
        confirmLoading={saving}
        width={620}
      >
        <div onPaste={handlePaste}>
          <Form form={addForm} layout="vertical" initialValues={{ auto_update_minutes: 720, proxy_mode: 'direct' }}>
            <Form.Item name="name" label={t('name')} rules={[{ required: true }]}>
              <Input placeholder="Airport A" />
            </Form.Item>

            <Tabs
              activeKey={importTab}
              onChange={(k) => setImportTab(k as any)}
              items={[
                {
                  key: 'url',
                  label: t('tabURL'),
                  children: (
                    <>
                      <Form.Item name="url" label="URL">
                        <Input placeholder={t('subURLPlaceholder')} />
                      </Form.Item>
                      <Form.Item name="proxy_mode" label={t('syncProxyMode')}>
                        <Select
                          options={[
                            { label: t('proxyModeDirect'), value: 'direct' },
                            { label: t('proxyModePool'), value: 'pool' },
                            { label: t('proxyModeCustom'), value: 'custom' },
                          ]}
                        />
                      </Form.Item>
                      {proxyModeWatch === 'custom' && (
                        <Form.Item name="proxy_url" label="Proxy URL" rules={[{ required: true }]}>
                          <Input placeholder={t('customProxyPlaceholder')} />
                        </Form.Item>
                      )}
                      <Form.Item name="auto_update_minutes" label={t('autoUpdateMin')}>
                        <InputNumber min={0} style={{ width: '100%' }} />
                      </Form.Item>
                    </>
                  ),
                },
                {
                  key: 'file',
                  label: t('tabFile'),
                  children: (
                    <>
                      <Upload.Dragger
                        accept=".yaml,.yml,.txt"
                        maxCount={1}
                        beforeUpload={(file) => {
                          const reader = new FileReader();
                          reader.onload = () => {
                            addForm.setFieldValue('content', String(reader.result || ''));
                          };
                          reader.readAsText(file);
                          return false;
                        }}
                        style={{ marginBottom: 12 }}
                      >
                        <p className="ant-upload-drag-icon"><InboxOutlined /></p>
                        <p>{t('uploadYAMLFile')}</p>
                      </Upload.Dragger>
                      <Form.Item name="content" label="YAML / URI">
                        <Input.TextArea rows={5} placeholder={t('subContentPlaceholder')} />
                      </Form.Item>
                    </>
                  ),
                },
                {
                  key: 'qr',
                  label: t('tabQR'),
                  children: (
                    <>
                      <Upload.Dragger
                        accept="image/*"
                        maxCount={1}
                        beforeUpload={(file) => handleQRFile(file)}
                        style={{ marginBottom: 12 }}
                      >
                        <p className="ant-upload-drag-icon"><QrcodeOutlined /></p>
                        <p>{t('uploadQRFile')}</p>
                      </Upload.Dragger>
                      <Input.TextArea
                        rows={3}
                        value={qrDecoded}
                        onChange={(e) => setQrDecoded(e.target.value)}
                      />
                    </>
                  ),
                },
              ]}
            />

            <Form.Item name="include_regex" label={t('includeRegex')}>
              <Input placeholder="(?i)(HK|US|JP|SG)" />
            </Form.Item>
            <Form.Item name="exclude_regex" label={t('excludeRegex')}>
              <Input placeholder="(?i)(x5倍率|剩余流量|到期)" />
            </Form.Item>
          </Form>
        </div>
      </Modal>

      {/* Edit Subscription Modal */}
      <Modal
        title={t('editSubscription')}
        open={!!editingSub}
        onCancel={() => setEditingSub(null)}
        onOk={handleUpdateSub}
        width={560}
      >
        <Form form={editSubForm} layout="vertical">
          <Form.Item name="name" label={t('name')} rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          {editingSub?.source_type === 'url' && (
            <>
              <Form.Item name="url" label="URL" rules={[{ required: true }]}>
                <Input />
              </Form.Item>
              <Form.Item name="proxy_mode" label={t('syncProxyMode')}>
                <Select
                  options={[
                    { label: t('proxyModeDirect'), value: 'direct' },
                    { label: t('proxyModePool'), value: 'pool' },
                    { label: t('proxyModeCustom'), value: 'custom' },
                  ]}
                />
              </Form.Item>
              {editProxyModeWatch === 'custom' && (
                <Form.Item name="proxy_url" label="Proxy URL" rules={[{ required: true }]}>
                  <Input placeholder={t('customProxyPlaceholder')} />
                </Form.Item>
              )}
              <Form.Item name="auto_update_minutes" label={t('autoUpdateMin')}>
                <InputNumber min={0} style={{ width: '100%' }} />
              </Form.Item>
            </>
          )}
          <Form.Item name="include_regex" label={t('includeRegex')}>
            <Input />
          </Form.Item>
          <Form.Item name="exclude_regex" label={t('excludeRegex')}>
            <Input />
          </Form.Item>
          <Form.Item name="enabled" label={t('enabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      {/* Edit Node Modal */}
      <Modal
        title={t('editNode')}
        open={!!editNode}
        onCancel={() => setEditNode(null)}
        onOk={async () => {
          if (!editNode) return;
          const v = await nodeForm.validateFields();
          await api.put(`/api/v1/nodes/${editNode.id}`, {
            enabled: v.enabled,
            manual_region: v.manual_region || '',
          });
          message.success(t('saved'));
          setEditNode(null);
          loadAll();
        }}
      >
        <Form form={nodeForm} layout="vertical">
          <Form.Item name="enabled" label={t('enabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
          <Form.Item name="manual_region" label={t('manualRegion')}>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              options={manualRegionOptions}
              placeholder={t('selectRegion')}
            />
          </Form.Item>
        </Form>
      </Modal>
      {/* Target URL & Cloudflare Shield Test Modal */}
      <Modal
        title={
          <Space>
            <SafetyCertificateOutlined />
            <span>{t('testTargetTitle')}</span>
            {testNode && <Tag color="blue">{testNode.name}</Tag>}
          </Space>
        }
        open={!!testNode}
        onCancel={() => {
          setTestNode(null);
          setTestResult(null);
        }}
        footer={null}
        width={600}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14, marginTop: 12 }}>
          <Space.Compact style={{ width: '100%' }}>
            <Input
              value={testURL}
              onChange={(e) => setTestURL(e.target.value)}
              placeholder={t('testTargetPlaceholder')}
              onPressEnter={handleRunURLTest}
            />
            <Button type="primary" loading={testingURL} onClick={handleRunURLTest}>
              {t('startTest')}
            </Button>
          </Space.Compact>

          <Input
            addonBefore="User-Agent"
            size="small"
            value={testUA}
            onChange={(e) => setTestUA(e.target.value)}
          />

          <Space size={6} wrap>
            {['https://chatgpt.com', 'https://www.google.com', 'https://claude.ai', 'https://api.ipify.org'].map((u) => (
              <Tag key={u} style={{ cursor: 'pointer', margin: 0 }} onClick={() => setTestURL(u)}>
                {u.replace('https://', '')}
              </Tag>
            ))}
          </Space>

          {testResult && (
            <>
              {!testResult.reachable ? (
                <Alert type="error" showIcon title={testResult.error || t('probeOfflineMsg')} />
              ) : (
                <>
                  <Alert
                    type={testResult.cf_blocked ? 'error' : 'success'}
                    showIcon
                    icon={testResult.cf_blocked ? <SafetyCertificateOutlined /> : <CheckCircleOutlined />}
                    title={testResult.cf_blocked ? t('cfShieldBlocked') : t('cfShieldPassed')}
                    description={testResult.cf_reason || undefined}
                  />
                  <Descriptions bordered size="small" column={2}>
                    <Descriptions.Item label={t('httpStatus')}>
                      <Tag color={testResult.status_code >= 200 && testResult.status_code < 400 ? 'green' : 'red'}>
                        {testResult.status_code}
                      </Tag>
                    </Descriptions.Item>
                    <Descriptions.Item label={t('latency')}>{testResult.latency_ms} ms</Descriptions.Item>
                    <Descriptions.Item label={t('serverHeader')}>{testResult.server_header || '-'}</Descriptions.Item>
                    <Descriptions.Item label={t('pageTitle')}>{testResult.title || '-'}</Descriptions.Item>
                  </Descriptions>
                </>
              )}
            </>
          )}
        </div>
      </Modal>
      {/* Batch Target URL & Cloudflare Shield Test Modal */}
      <Modal
        title={
          <Space>
            <SafetyCertificateOutlined />
            <span>{t('batchTestTarget')}</span>
            <Tag color="blue">{t('batchTestScope')}: {batchTargetIds.length}</Tag>
          </Space>
        }
        open={batchTestOpen}
        onCancel={() => {
          setBatchTestOpen(false);
          setBatchTestResult(null);
        }}
        footer={null}
        width={900}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12, marginTop: 12 }}>
          <Space.Compact style={{ width: '100%' }}>
            <Input
              value={testURL}
              onChange={(e) => setTestURL(e.target.value)}
              placeholder={t('testTargetPlaceholder')}
              onPressEnter={handleRunBatchURLTest}
            />
            <Button type="primary" loading={testingURL} onClick={handleRunBatchURLTest}>
              {t('startTest')}
            </Button>
          </Space.Compact>

          <Input
            addonBefore="User-Agent"
            size="small"
            value={testUA}
            onChange={(e) => setTestUA(e.target.value)}
          />

          <Space size={6} wrap>
            {['https://chatgpt.com', 'https://www.google.com', 'https://claude.ai', 'https://api.ipify.org'].map((u) => (
              <Tag key={u} style={{ cursor: 'pointer', margin: 0 }} onClick={() => setTestURL(u)}>
                {u.replace('https://', '')}
              </Tag>
            ))}
          </Space>

          {batchTestResult && (
            <>
              <Space size={12}>
                <Tag color="green">{t('batchPassed')}: {batchTestResult.passed}</Tag>
                <Tag color="volcano">{t('batchCFBlocked')}: {batchTestResult.cf_blocked}</Tag>
                <Tag color="default">{t('batchFailed')}: {batchTestResult.failed}</Tag>
              </Space>

              <Table<URLTestResult>
                rowKey="node_id"
                dataSource={batchTestResult.results}
                size="small"
                pagination={{ pageSize: 10 }}
                scroll={{ x: 760, y: 360 }}
                columns={[
                  { title: t('name'), dataIndex: 'node_name', ellipsis: true },
                  {
                    title: t('region'),
                    dataIndex: 'node_region',
                    width: 140,
                    render: (v: string) => <RegionTag code={v} />,
                  },
                  { title: t('exitIP'), dataIndex: 'exit_ip', width: 125, render: (v: string) => v || '-' },
                  {
                    title: t('cfShieldStatus'),
                    width: 170,
                    render: (_, r) => {
                      if (!r.reachable) return <Tag color="red">{t('batchFailed')}</Tag>;
                      if (r.cf_blocked) return <Tag color="volcano">{r.cf_reason || t('batchCFBlocked')}</Tag>;
                      return <Tag color="green">{t('batchPassed')}</Tag>;
                    },
                  },
                  {
                    title: t('httpStatus'),
                    dataIndex: 'status_code',
                    width: 90,
                    render: (v: number, r) =>
                      r.reachable ? <Tag color={v >= 200 && v < 400 ? 'green' : 'red'}>{v}</Tag> : '-',
                  },
                  {
                    title: t('latency'),
                    dataIndex: 'latency_ms',
                    width: 85,
                    render: (v: number, r) => (r.reachable ? `${v} ms` : '-'),
                  },
                  {
                    title: t('pageTitle'),
                    ellipsis: true,
                    render: (_, r) => (r.reachable ? r.title || '-' : r.error || '-'),
                  },
                ]}
              />
            </>
          )}
        </div>
      </Modal>
    </Card>
  );
};
