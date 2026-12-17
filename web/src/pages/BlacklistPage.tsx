import React, { useEffect, useState } from 'react';
import { Button, Card, Form, Input, Modal, Popconfirm, Select, Space, Switch, Table, Tag, message } from 'antd';
import { DeleteOutlined, LockOutlined, PlusOutlined, UploadOutlined } from '@ant-design/icons';
import { api } from '../api';
import { BlacklistRule } from '../types';
import { useApp } from '../context/AppContext';

export const BlacklistPage: React.FC = () => {
  const { t } = useApp();
  const [rules, setRules] = useState<BlacklistRule[]>([]);
  const [loading, setLoading] = useState(false);

  const [addOpen, setAddOpen] = useState(false);
  const [batchOpen, setBatchOpen] = useState(false);
  const [addForm] = Form.useForm();
  const [batchForm] = Form.useForm();

  const load = async () => {
    setLoading(true);
    try {
      const res = await api.get<BlacklistRule[]>('/api/v1/blacklist');
      setRules(res || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const ruleTypes = [
    { label: t('domainSuffix'), value: 'domain_suffix' },
    { label: t('domainWildcard'), value: 'domain_wildcard' },
    { label: t('ipCIDR'), value: 'ip_cidr' },
  ];

  return (
    <Card
      title={t('navBlacklist')}
      extra={
        <Space>
          <Button icon={<UploadOutlined />} onClick={() => setBatchOpen(true)}>
            {t('batchImport')}
          </Button>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              addForm.setFieldsValue({ rule_type: 'ip_cidr', enabled: true });
              setAddOpen(true);
            }}
          >
            {t('addBlacklist')}
          </Button>
        </Space>
      }
    >
      <Table<BlacklistRule>
        rowKey="id"
        dataSource={rules}
        loading={loading}
        size="small"
        columns={[
          {
            title: t('ruleType'),
            dataIndex: 'rule_type',
            render: (v: string, r) => (
              <Space size={4}>
                <Tag color={r.built_in ? 'volcano' : 'red'}>{v}</Tag>
                {r.built_in && (
                  <Tag icon={<LockOutlined />} color="default">
                    {t('builtInTag')}
                  </Tag>
                )}
              </Space>
            ),
          },
          { title: t('pattern'), dataIndex: 'pattern' },
          { title: t('remark'), dataIndex: 'remark', render: (v: string) => v || '-' },
          {
            title: t('enabled'),
            dataIndex: 'enabled',
            render: (v: boolean, r) => (
              <Switch
                size="small"
                checked={v}
                disabled={r.built_in}
                onChange={async (checked) => {
                  await api.put(`/api/v1/blacklist/${r.id}`, { ...r, enabled: checked });
                  load();
                }}
              />
            ),
          },
          {
            title: t('actions'),
            render: (_, r) =>
              r.built_in ? (
                <LockOutlined style={{ opacity: 0.4 }} />
              ) : (
                <Popconfirm
                  title={t('confirmDelete')}
                  onConfirm={async () => {
                    await api.del(`/api/v1/blacklist/${r.id}`);
                    load();
                  }}
                >
                  <Button size="small" danger icon={<DeleteOutlined />} />
                </Popconfirm>
              ),
          },
        ]}
      />

      <Modal
        title={t('addBlacklist')}
        open={addOpen}
        onCancel={() => setAddOpen(false)}
        onOk={async () => {
          const v = await addForm.validateFields();
          await api.post('/api/v1/blacklist', v);
          message.success(t('saved'));
          setAddOpen(false);
          addForm.resetFields();
          load();
        }}
      >
        <Form form={addForm} layout="vertical">
          <Form.Item name="rule_type" label={t('ruleType')} rules={[{ required: true }]}>
            <Select options={ruleTypes} />
          </Form.Item>
          <Form.Item name="pattern" label={t('pattern')} rules={[{ required: true }]}>
            <Input placeholder="example.com / *.ads.com / 203.0.113.0/24" />
          </Form.Item>
          <Form.Item name="remark" label={t('remark')}>
            <Input />
          </Form.Item>
          <Form.Item name="enabled" label={t('enabled')} valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={t('batchImport')}
        open={batchOpen}
        onCancel={() => setBatchOpen(false)}
        onOk={async () => {
          const v = await batchForm.validateFields();
          const res = await api.post<{ created: number }>('/api/v1/blacklist/batch', v);
          message.success(t('batchImportedMsg').replace('{count}', String(res.created ?? 0)));
          setBatchOpen(false);
          batchForm.resetFields();
          load();
        }}
      >
        <Form form={batchForm} layout="vertical" initialValues={{ rule_type: 'domain_suffix' }}>
          <Form.Item name="rule_type" label={t('ruleType')} rules={[{ required: true }]}>
            <Select options={ruleTypes} />
          </Form.Item>
          <Form.Item name="lines" label={t('pattern')} rules={[{ required: true }]}>
            <Input.TextArea rows={6} placeholder={t('batchPlaceholder')} />
          </Form.Item>
          <Form.Item name="remark" label={t('remark')}>
            <Input />
          </Form.Item>
        </Form>
      </Modal>
    </Card>
  );
};
