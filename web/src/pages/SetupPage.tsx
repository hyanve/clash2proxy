import React, { useMemo, useState } from 'react';
import {
  Button,
  Form,
  Input,
  Progress,
  Space,
  Steps,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  ApiOutlined,
  ArrowRightOutlined,
  LockOutlined,
  RocketOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useNavigate } from 'react-router-dom';
import { api } from '../api';
import { useApp } from '../context/AppContext';
import { ThemeLangBar } from '../components/ThemeLangBar';

const { Title, Text } = Typography;

function calcPasswordScore(pw: string): number {
  if (!pw) return 0;
  let score = 0;
  if (pw.length >= 6) score += 30;
  if (pw.length >= 10) score += 20;
  if (/[A-Z]/.test(pw) && /[a-z]/.test(pw)) score += 20;
  if (/\d/.test(pw)) score += 15;
  if (/[^A-Za-z0-9]/.test(pw)) score += 15;
  return Math.min(100, score);
}

export const SetupPage: React.FC = () => {
  const { t, setAuth, themeMode } = useApp();
  const navigate = useNavigate();
  const [step, setStep] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [form] = Form.useForm();
  const passwordVal = Form.useWatch('password', form) || '';
  const listenAddrVal = Form.useWatch('listen_addr', form) || ':10800';
  const isDark = themeMode === 'dark';

  const pwStrength = useMemo(() => {
    const score = calcPasswordScore(passwordVal);
    if (score < 45) return { score, color: '#ff4d4f', label: t('setupPassWeak') };
    if (score < 75) return { score, color: '#faad14', label: t('setupPassMedium') };
    return { score, color: '#52c41a', label: t('setupPassStrong') };
  }, [passwordVal, t]);

  const handleNext = async () => {
    try {
      await form.validateFields(['username', 'password', 'confirmPassword']);
      setStep(1);
    } catch {
      // Field errors displayed automatically
    }
  };

  const handleFinish = async () => {
    try {
      const values = await form.validateFields();
      setSubmitting(true);
      const res = await api.post<{ token: string; username: string }>('/api/v1/setup', {
        username: values.username,
        password: values.password,
        listen_addr: values.listen_addr || ':10800',
        block_private_ips: true,
      });
      setAuth(res.token, res.username);
      message.success('OK');
      navigate('/', { replace: true });
    } catch (err: any) {
      message.error(err.message || 'Setup failed');
    } finally {
      setSubmitting(false);
    }
  };

  const pageBg = isDark
    ? 'radial-gradient(circle at 20% 20%, rgba(22, 119, 255, 0.14), transparent 45%), radial-gradient(circle at 80% 80%, rgba(19, 194, 194, 0.10), transparent 45%), #0b0e14'
    : 'radial-gradient(circle at 20% 20%, rgba(22, 119, 255, 0.08), transparent 45%), radial-gradient(circle at 80% 80%, rgba(19, 194, 194, 0.08), transparent 45%), #f3f6fb';

  const cardStyle: React.CSSProperties = {
    width: '100%',
    maxWidth: 440,
    borderRadius: 20,
    padding: '36px 36px 32px',
    border: isDark ? '1px solid rgba(255,255,255,0.08)' : '1px solid rgba(15,23,42,0.08)',
    boxShadow: isDark
      ? '0 24px 64px rgba(0, 0, 0, 0.55)'
      : '0 20px 56px rgba(15, 23, 42, 0.08)',
    background: isDark ? '#141820' : '#ffffff',
  };

  const portPresets = [':10800', ':7890', ':1080'];

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 24,
        background: pageBg,
      }}
    >
      <div style={cardStyle}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 28 }}>
          <Space size={12}>
            <img
              src="/logo.png"
              alt="logo"
              style={{ width: 38, height: 38, borderRadius: 10, objectFit: 'cover', display: 'block' }}
            />
            <Title level={3} style={{ margin: 0, fontWeight: 700 }}>
              {t('setupTitle')}
            </Title>
          </Space>
          <ThemeLangBar />
        </div>

        <Steps
          current={step}
          size="small"
          style={{ marginBottom: 28 }}
          items={[
            { title: t('setupStep1') },
            { title: t('setupStep2') },
          ]}
        />

        <Form
          form={form}
          layout="vertical"
          size="large"
          initialValues={{ username: 'admin', listen_addr: ':10800' }}
        >
          <div style={{ display: step === 0 ? 'block' : 'none' }}>
            <Form.Item
              name="username"
              rules={[{ required: true, min: 3, message: t('setupAdminUser') }]}
            >
              <Input prefix={<UserOutlined />} placeholder={t('setupAdminUser')} autoFocus />
            </Form.Item>

            <Form.Item
              name="password"
              rules={[{ required: true, min: 6, message: t('setupAdminPass') }]}
              style={{ marginBottom: passwordVal ? 8 : 20 }}
            >
              <Input.Password prefix={<LockOutlined />} placeholder={t('setupAdminPass')} />
            </Form.Item>

            {passwordVal && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 18 }}>
                <Progress
                  percent={pwStrength.score}
                  showInfo={false}
                  strokeColor={pwStrength.color}
                  size="small"
                  style={{ flex: 1, margin: 0 }}
                />
                <Text style={{ fontSize: 12, color: pwStrength.color, minWidth: 32, textAlign: 'right' }}>
                  {pwStrength.label}
                </Text>
              </div>
            )}

            <Form.Item
              name="confirmPassword"
              dependencies={['password']}
              rules={[
                { required: true, message: t('setupAdminPassConfirm') },
                ({ getFieldValue }) => ({
                  validator(_, value) {
                    if (!value || getFieldValue('password') === value) return Promise.resolve();
                    return Promise.reject(new Error(t('setupPassMismatch')));
                  },
                }),
              ]}
            >
              <Input.Password prefix={<LockOutlined />} placeholder={t('setupAdminPassConfirm')} />
            </Form.Item>

            <Button
              type="primary"
              block
              icon={<ArrowRightOutlined />}
              iconPlacement="end"
              onClick={handleNext}
              style={{ height: 44, fontWeight: 600, marginTop: 6 }}
            >
              {t('setupNext')}
            </Button>
          </div>

          <div style={{ display: step === 1 ? 'block' : 'none' }}>
            <Form.Item
              name="listen_addr"
              rules={[{ required: true }]}
              style={{ marginBottom: 12 }}
            >
              <Input prefix={<ApiOutlined />} placeholder={t('setupListenAddr')} />
            </Form.Item>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 26 }}>
              <Text type="secondary" style={{ fontSize: 12 }}>{t('setupPortPresets')}:</Text>
              {portPresets.map((p) => (
                <Tag
                  key={p}
                  color={listenAddrVal === p ? 'blue' : undefined}
                  style={{ cursor: 'pointer', margin: 0, borderRadius: 6 }}
                  onClick={() => form.setFieldValue('listen_addr', p)}
                >
                  {p}
                </Tag>
              ))}
            </div>

            <div style={{ display: 'flex', gap: 12 }}>
              <Button onClick={() => setStep(0)} style={{ height: 44, minWidth: 96 }}>
                {t('setupPrev')}
              </Button>
              <Button
                type="primary"
                block
                loading={submitting}
                icon={<RocketOutlined />}
                onClick={handleFinish}
                style={{ height: 44, fontWeight: 600 }}
              >
                {t('setupFinish')}
              </Button>
            </div>
          </div>
        </Form>
      </div>
    </div>
  );
};
