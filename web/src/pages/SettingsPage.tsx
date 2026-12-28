import React, { useEffect, useState } from 'react';
import { Button, Card, Col, Form, Input, InputNumber, Row, Select, Tabs, message } from 'antd';
import { FilterOutlined, LockOutlined, RetweetOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { api } from '../api';
import { SystemSettings } from '../types';
import { useApp } from '../context/AppContext';
import { COMMON_REGION_CODES, formatRegionLabel } from '../utils/regions';

export const SettingsPage: React.FC = () => {
  const { t, locale, setAuth, username } = useApp();
  const [form] = Form.useForm<SystemSettings>();
  const [passForm] = Form.useForm();
  const [saving, setSaving] = useState(false);
  const [changingPass, setChangingPass] = useState(false);

  useEffect(() => {
    api.get<SystemSettings>('/api/v1/settings').then((s) => form.setFieldsValue(s));
  }, [form]);

  const onSave = async () => {
    try {
      const values = await form.validateFields();
      setSaving(true);
      await api.put('/api/v1/settings', {
        ...values,
        origin_region: values.origin_region || '',
        block_private_ips: true,
      });
      message.success(t('saved'));
    } catch (err: any) {
      if (err?.message) message.error(err.message);
    } finally {
      setSaving(false);
    }
  };

  const onChangePass = async (values: { old_password: string; new_password: string }) => {
    setChangingPass(true);
    try {
      const res = await api.put<{ ok: boolean; token?: string }>('/api/v1/auth/password', {
        old_password: values.old_password,
        new_password: values.new_password,
      });
      if (res.token && username) {
        setAuth(res.token, username);
      }
      message.success(t('passwordUpdated'));
      passForm.resetFields();
    } catch (err: any) {
      message.error(err.message);
    } finally {
      setChangingPass(false);
    }
  };

  return (
    <Card>
      <Form form={form} layout="vertical">
        <Tabs
          items={[
            {
              key: 'probe',
              label: (
                <span>
                  <ThunderboltOutlined /> {t('tabProbe')}
                </span>
              ),
              forceRender: true,
              children: (
                <div style={{ maxWidth: 760, paddingTop: 8 }}>
                  <Row gutter={16}>
                    <Col xs={24} md={12}>
                      <Form.Item name="probe_url" label={t('probeURL')}>
                        <Input />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item name="probe_fallback_url" label={t('probeFallbackURL')}>
                        <Input />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name="probe_interval_sec" label={t('probeIntervalSec')}>
                        <InputNumber min={30} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name="probe_timeout_sec" label={t('probeTimeoutSec')}>
                        <InputNumber min={2} max={60} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name="probe_concurrency" label={t('probeConcurrency')}>
                        <InputNumber min={1} max={128} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                  </Row>
                  <Button type="primary" loading={saving} onClick={onSave}>
                    {t('save')}
                  </Button>
                </div>
              ),
            },
            {
              key: 'retry',
              label: (
                <span>
                  <RetweetOutlined /> {t('tabRetry')}
                </span>
              ),
              forceRender: true,
              children: (
                <div style={{ maxWidth: 760, paddingTop: 8 }}>
                  <Row gutter={16}>
                    <Col xs={24} md={8}>
                      <Form.Item name="dial_timeout_sec" label={t('dialTimeoutSec')}>
                        <InputNumber min={1} max={60} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name="max_retry_count" label={t('maxRetryCount')}>
                        <InputNumber min={1} max={10} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name="default_sticky_ttl_min" label={t('defaultStickyTTLMin')}>
                        <InputNumber min={1} max={1440} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item name="circuit_break_threshold" label={t('circuitBreakThreshold')}>
                        <InputNumber min={1} max={20} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item name="circuit_break_cooldown_sec" label={t('circuitBreakCooldownSec')}>
                        <InputNumber min={10} max={3600} style={{ width: '100%' }} />
                      </Form.Item>
                    </Col>
                  </Row>
                  <Button type="primary" loading={saving} onClick={onSave}>
                    {t('save')}
                  </Button>
                </div>
              ),
            },
            {
              key: 'filter',
              label: (
                <span>
                  <FilterOutlined /> {t('tabFilter')}
                </span>
              ),
              forceRender: true,
              children: (
                <div style={{ maxWidth: 760, paddingTop: 8 }}>
                  <Row gutter={16}>
                    <Col xs={24} md={10}>
                      <Form.Item name="proxy_host" label={t('defaultProxyHost')}>
                        <Input placeholder={t('defaultProxyHostPlaceholder')} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={7}>
                      <Form.Item name="proxy_port" label={t('defaultProxyPort')}>
                        <Input placeholder={t('defaultProxyPortPlaceholder')} />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={7}>
                      <Form.Item name="origin_region" label={t('originRegionSetting')}>
                        <Select
                          allowClear
                          showSearch
                          optionFilterProp="label"
                          placeholder={t('originRegionPlaceholder')}
                          options={COMMON_REGION_CODES.filter((c) => c !== 'OTHER').map((code) => ({
                            value: code,
                            label: formatRegionLabel(code, locale),
                          }))}
                        />
                      </Form.Item>
                    </Col>
                  </Row>
                  <Form.Item name="default_exclude_regex" label={t('defaultExcludeRegex')}>
                    <Input.TextArea rows={3} />
                  </Form.Item>
                  <Button type="primary" loading={saving} onClick={onSave}>
                    {t('save')}
                  </Button>
                </div>
              ),
            },
            {
              key: 'security',
              label: (
                <span>
                  <LockOutlined /> {t('tabSecurity')}
                </span>
              ),
              children: (
                <div style={{ maxWidth: 420, paddingTop: 8 }}>
                  <Form form={passForm} layout="vertical" onFinish={onChangePass}>
                    <Form.Item name="old_password" label={t('oldPassword')} rules={[{ required: true }]}>
                      <Input.Password />
                    </Form.Item>
                    <Form.Item name="new_password" label={t('newPassword')} rules={[{ required: true, min: 6 }]}>
                      <Input.Password />
                    </Form.Item>
                    <Form.Item
                      name="confirm_password"
                      label={t('confirmNewPassword')}
                      dependencies={['new_password']}
                      rules={[
                        { required: true },
                        ({ getFieldValue }) => ({
                          validator(_, value) {
                            if (!value || getFieldValue('new_password') === value) return Promise.resolve();
                            return Promise.reject(new Error(t('setupPassMismatch')));
                          },
                        }),
                      ]}
                    >
                      <Input.Password />
                    </Form.Item>
                    <Button type="primary" htmlType="submit" loading={changingPass}>
                      {t('save')}
                    </Button>
                  </Form>
                </div>
              ),
            },
          ]}
        />
      </Form>
    </Card>
  );
};
