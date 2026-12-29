import React, { useEffect, useMemo, useState } from 'react';
import {
  AutoComplete,
  Button,
  Card,
  Col,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Radio,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import { CopyOutlined, DeleteOutlined, EditOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { api } from '../api';
import { NodePool, ProxyAccount, ProxyListener, ProxyNode, SystemSettings } from '../types';
import { useApp } from '../context/AppContext';
import { formatBytes } from '../utils/format';
import { buildRegionOptions } from '../utils/regions';

const { Text } = Typography;

function randomStr(length: number, alphabet: string): string {
  const bytes = new Uint8Array(length);
  crypto.getRandomValues(bytes);
  let out = '';
  for (let i = 0; i < length; i++) {
    out += alphabet[bytes[i] % alphabet.length];
  }
  return out;
}

function genUsername(): string {
  return 'u_' + randomStr(8, 'abcdefghijklmnopqrstuvwxyz0123456789');
}

function genPassword(): string {
  return randomStr(16, 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789');
}

export const AccountsPage: React.FC = () => {
  const { t, locale } = useApp();
  const [accounts, setAccounts] = useState<ProxyAccount[]>([]);
  const [pools, setPools] = useState<NodePool[]>([]);
  const [listeners, setListeners] = useState<ProxyListener[]>([]);
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(false);

  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<ProxyAccount | null>(null);
  const [form] = Form.useForm();

  // Generator state
  const [genAccountId, setGenAccountId] = useState<number | undefined>();
  const [genHost, setGenHost] = useState(
    () => localStorage.getItem('c2p_proxy_host') || window.location.hostname || '127.0.0.1'
  );
  const [genPort, setGenPort] = useState(() => localStorage.getItem('c2p_proxy_port') || '10800');
  const [genScheme, setGenScheme] = useState<'http' | 'socks5'>('http');
  const [genRegion, setGenRegion] = useState<string | undefined>(undefined);
  const [genMode, setGenMode] = useState<'rotating' | 'sticky'>('rotating');
  const [genSid, setGenSid] = useState('job01');
  const [genTTL, setGenTTL] = useState<number>(10);
  const [genStrict, setGenStrict] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      const [a, p, l, n, s] = await Promise.all([
        api.get<ProxyAccount[]>('/api/v1/accounts'),
        api.get<NodePool[]>('/api/v1/pools'),
        api.get<ProxyListener[]>('/api/v1/listeners'),
        api.get<ProxyNode[]>('/api/v1/nodes'),
        api.get<SystemSettings>('/api/v1/settings'),
      ]);
      setAccounts(a || []);
      setPools(p || []);
      setListeners(l || []);
      setNodes(n || []);
      if (s?.proxy_host?.trim()) {
        setGenHost(s.proxy_host.trim());
      }
      if (s?.proxy_port?.trim()) {
        setGenPort(s.proxy_port.trim());
      } else if (!localStorage.getItem('c2p_proxy_port') && l?.length) {
        const primary = l.find((x) => x.is_primary) || l[0];
        const parts = primary.listen_addr.split(':');
        if (parts.length >= 2) setGenPort(parts[parts.length - 1]);
      }
      if (a?.length && !genAccountId) setGenAccountId(a[0].id);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const regionOptions = useMemo(() => {
    const existing = nodes.map((n) => n.effective_region).filter(Boolean);
    return buildRegionOptions(existing, locale);
  }, [nodes, locale]);

  const handleSave = async () => {
    try {
      const v = await form.validateFields();
      const wl = String(v.ip_whitelist_text || '')
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter(Boolean);
      const payload = {
        username: v.username,
        password: v.password,
        enabled: v.enabled ?? true,
        traffic_limit_bytes: Math.round((v.traffic_limit_gb || 0) * 1024 * 1024 * 1024),
        max_concurrency: v.max_concurrency || 0,
        default_pool_id: v.default_pool_id || 0,
        ip_whitelist: wl,
        remark: v.remark || '',
      };
      if (editing) {
        await api.put(`/api/v1/accounts/${editing.id}`, payload);
      } else {
        await api.post('/api/v1/accounts', payload);
      }
      message.success(t('saved'));
      setOpen(false);
      setEditing(null);
      form.resetFields();
      load();
    } catch (err: any) {
      if (err?.message) message.error(err.message);
    }
  };

  const generated = useMemo(() => {
    const acc = accounts.find((a) => a.id === genAccountId);
    if (!acc) return { url: '', curl: '' };
    let user = acc.username;
    if (genRegion) {
      user += `-region-${genRegion}`;
    }
    if (genMode === 'sticky' && genSid.trim()) {
      user += `-sid-${genSid.trim()}-t-${genTTL || 10}`;
      if (genStrict) user += '-strict';
    }
    const url = `${genScheme}://${user}:${acc.password}@${genHost}:${genPort}`;
    const curl = `curl -x "${url}" https://cp.cloudflare.com/cdn-cgi/trace`;
    return { url, curl };
  }, [accounts, genAccountId, genHost, genPort, genScheme, genRegion, genMode, genSid, genTTL, genStrict]);

  const copyText = (txt: string) => {
    navigator.clipboard.writeText(txt);
    message.success(t('copied'));
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <Card
        title={t('navAccounts')}
        extra={
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              setEditing(null);
              form.resetFields();
              form.setFieldsValue({
                username: genUsername(),
                password: genPassword(),
                enabled: true,
                traffic_limit_gb: 0,
                max_concurrency: 0,
                default_pool_id: 0,
              });
              setOpen(true);
            }}
          >
            {t('addAccount')}
          </Button>
        }
      >
        <Table<ProxyAccount>
          rowKey="id"
          dataSource={accounts}
          loading={loading}
          size="small"
          pagination={false}
          columns={[
            { title: t('username'), dataIndex: 'username' },
            {
              title: t('password'),
              dataIndex: 'password',
              render: (v: string) => (
                <Space>
                  <Text code>{'•'.repeat(Math.min(8, v.length))}</Text>
                  <Button size="small" type="text" icon={<CopyOutlined />} onClick={() => copyText(v)} />
                </Space>
              ),
            },
            {
              title: t('colTraffic'),
              render: (_, r) =>
                `${formatBytes(r.traffic_used_bytes)} / ${r.traffic_limit_bytes > 0 ? formatBytes(r.traffic_limit_bytes) : '∞'}`,
            },
            {
              title: t('activeConns'),
              render: (_, r) => `${r.active_connections || 0} / ${r.max_concurrency > 0 ? r.max_concurrency : '∞'}`,
            },
            {
              title: t('ipWhitelist'),
              dataIndex: 'ip_whitelist',
              render: (wl: string[]) => (wl?.length ? wl.map((x) => <Tag key={x}>{x}</Tag>) : '-'),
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
                      setEditing(r);
                      const poolIds = new Set(pools.map((p) => p.id));
                      form.setFieldsValue({
                        ...r,
                        default_pool_id: r.default_pool_id && poolIds.has(r.default_pool_id) ? r.default_pool_id : 0,
                        traffic_limit_gb: r.traffic_limit_bytes ? +(r.traffic_limit_bytes / 1024 ** 3).toFixed(2) : 0,
                        ip_whitelist_text: (r.ip_whitelist || []).join('\n'),
                      });
                      setOpen(true);
                    }}
                  />
                  <Popconfirm
                    title={t('confirmDelete')}
                    onConfirm={async () => {
                      await api.del(`/api/v1/accounts/${r.id}`);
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

      <Card title={t('urlGenerator')}>
        <div style={{ marginBottom: 16 }}>
          <Radio.Group value={genMode} onChange={(e) => setGenMode(e.target.value)}>
            <Radio.Button value="rotating">{t('modeRotating')}</Radio.Button>
            <Radio.Button value="sticky">{t('modeSticky')}</Radio.Button>
          </Radio.Group>
        </div>

        <Row gutter={[16, 12]}>
          <Col xs={24} md={5}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('navAccounts')}</Text>
            <Select
              style={{ width: '100%', marginTop: 4 }}
              value={genAccountId}
              onChange={setGenAccountId}
              options={accounts.map((a) => ({ label: a.username, value: a.id }))}
            />
          </Col>
          <Col xs={24} md={5}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('proxyHost')}</Text>
            <Input
              style={{ marginTop: 4 }}
              value={genHost}
              onChange={(e) => {
                setGenHost(e.target.value);
                localStorage.setItem('c2p_proxy_host', e.target.value);
              }}
            />
          </Col>
          <Col xs={12} md={4}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('port')}</Text>
            <AutoComplete
              style={{ width: '100%', marginTop: 4 }}
              value={genPort}
              onChange={(val) => {
                setGenPort(val);
                localStorage.setItem('c2p_proxy_port', val);
              }}
              options={listeners.map((l) => {
                const p = l.listen_addr.split(':').pop() || '10800';
                return { label: `${l.listen_addr} (${l.name})`, value: p };
              })}
              placeholder="10800"
            />
          </Col>
          <Col xs={12} md={4}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('protocol')}</Text>
            <Select
              style={{ width: '100%', marginTop: 4 }}
              value={genScheme}
              onChange={setGenScheme}
              options={[
                { label: 'HTTP / HTTPS', value: 'http' },
                { label: 'SOCKS5', value: 'socks5' },
              ]}
            />
          </Col>
          <Col xs={24} md={6}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('region')}</Text>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              style={{ width: '100%', marginTop: 4 }}
              placeholder={t('selectRegion')}
              value={genRegion}
              onChange={setGenRegion}
              options={regionOptions}
            />
          </Col>

          {genMode === 'sticky' && (
            <>
              <Col xs={12} md={8}>
                <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('sessionIDLabel')}</Text>
                <Input style={{ marginTop: 4 }} value={genSid} onChange={(e) => setGenSid(e.target.value)} />
              </Col>
              <Col xs={12} md={8}>
                <Text type="secondary" style={{ fontSize: 12, display: 'block' }}>{t('stickyMinutesLabel')}</Text>
                <InputNumber
                  min={1}
                  max={1440}
                  value={genTTL}
                  onChange={(v) => setGenTTL(v || 10)}
                  style={{ width: '100%', marginTop: 4 }}
                />
              </Col>
              <Col xs={24} md={8} style={{ display: 'flex', alignItems: 'flex-end', paddingBottom: 5 }}>
                <Space>
                  <Switch checked={genStrict} onChange={setGenStrict} />
                  <Text>{t('strictMode')}</Text>
                </Space>
              </Col>
            </>
          )}
        </Row>

        {generated.url && (
          <div style={{ marginTop: 16, display: 'flex', flexDirection: 'column', gap: 8 }}>
            <Space.Compact style={{ width: '100%' }}>
              <Input readOnly value={generated.url} />
              <Button icon={<CopyOutlined />} onClick={() => copyText(generated.url)}>{t('copy')}</Button>
            </Space.Compact>
            <Space.Compact style={{ width: '100%' }}>
              <Input readOnly value={generated.curl} />
              <Button icon={<CopyOutlined />} onClick={() => copyText(generated.curl)}>cURL</Button>
            </Space.Compact>
          </div>
        )}
      </Card>

      <Modal
        title={editing ? t('editAccount') : t('addAccount')}
        open={open}
        onCancel={() => setOpen(false)}
        onOk={handleSave}
      >
        <Form form={form} layout="vertical">
          <Form.Item label={t('username')} required>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="username"
                noStyle
                rules={[{ required: true, pattern: /^[a-zA-Z0-9_]{2,64}$/ }]}
              >
                <Input />
              </Form.Item>
              {!editing && (
                <Tooltip title={t('regenerate')}>
                  <Button
                    icon={<ReloadOutlined />}
                    onClick={() => form.setFieldValue('username', genUsername())}
                  />
                </Tooltip>
              )}
            </Space.Compact>
          </Form.Item>
          <Form.Item label={t('password')} required>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item name="password" noStyle rules={[{ required: true, min: 4 }]}>
                <Input.Password />
              </Form.Item>
              <Tooltip title={t('regenerate')}>
                <Button
                  icon={<ReloadOutlined />}
                  onClick={() => form.setFieldValue('password', genPassword())}
                />
              </Tooltip>
            </Space.Compact>
          </Form.Item>
          <Form.Item name="default_pool_id" label={t('bindPool')}>
            <Select
              options={[
                { label: t('globalPool'), value: 0 },
                ...pools.map((p) => ({ label: p.name, value: p.id })),
              ]}
            />
          </Form.Item>
          <Row gutter={12}>
            <Col span={12}>
              <Form.Item name="traffic_limit_gb" label={t('trafficLimitGB')}>
                <InputNumber min={0} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="max_concurrency" label={t('maxConcurrency')}>
                <InputNumber min={0} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="ip_whitelist_text" label={t('ipWhitelist')} extra={t('ipWhitelistTip')}>
            <Input.TextArea rows={3} placeholder="203.0.113.10&#10;198.51.100.0/24" />
          </Form.Item>
          <Form.Item name="remark" label={t('remark')}>
            <Input />
          </Form.Item>
          <Form.Item name="enabled" label={t('enabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
};
