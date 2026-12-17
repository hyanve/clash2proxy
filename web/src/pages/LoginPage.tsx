import React, { useState } from 'react';
import { Button, Form, Input, Space, Typography, message } from 'antd';
import { ArrowRightOutlined, LockOutlined, UserOutlined } from '@ant-design/icons';
import { useNavigate } from 'react-router-dom';
import { api } from '../api';
import { useApp } from '../context/AppContext';
import { ThemeLangBar } from '../components/ThemeLangBar';

const { Title } = Typography;

export const LoginPage: React.FC = () => {
  const { t, setAuth, themeMode } = useApp();
  const navigate = useNavigate();
  const [loading, setLoading] = useState(false);
  const isDark = themeMode === 'dark';

  const onFinish = async (values: { username: string; password: string }) => {
    setLoading(true);
    try {
      const res = await api.post<{ token: string; username: string }>('/api/v1/auth/login', values);
      setAuth(res.token, res.username);
      navigate('/', { replace: true });
    } catch (err: any) {
      message.error(err.message || 'Login failed');
    } finally {
      setLoading(false);
    }
  };

  const pageBg = isDark
    ? 'radial-gradient(circle at 20% 20%, rgba(22, 119, 255, 0.14), transparent 45%), radial-gradient(circle at 80% 80%, rgba(19, 194, 194, 0.10), transparent 45%), #0b0e14'
    : 'radial-gradient(circle at 20% 20%, rgba(22, 119, 255, 0.08), transparent 45%), radial-gradient(circle at 80% 80%, rgba(19, 194, 194, 0.08), transparent 45%), #f3f6fb';

  const cardStyle: React.CSSProperties = {
    width: '100%',
    maxWidth: 400,
    borderRadius: 20,
    padding: '36px 36px 32px',
    border: isDark ? '1px solid rgba(255,255,255,0.08)' : '1px solid rgba(15,23,42,0.08)',
    boxShadow: isDark
      ? '0 24px 64px rgba(0, 0, 0, 0.55)'
      : '0 20px 56px rgba(15, 23, 42, 0.08)',
    background: isDark ? '#141820' : '#ffffff',
  };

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
              {t('appTitle')}
            </Title>
          </Space>
          <ThemeLangBar />
        </div>

        <Form layout="vertical" size="large" onFinish={onFinish}>
          <Form.Item name="username" rules={[{ required: true, message: t('setupAdminUser') }]}>
            <Input prefix={<UserOutlined />} placeholder={t('setupAdminUser')} autoFocus />
          </Form.Item>
          <Form.Item name="password" rules={[{ required: true, message: t('setupAdminPass') }]}>
            <Input.Password prefix={<LockOutlined />} placeholder={t('setupAdminPass')} />
          </Form.Item>
          <Button
            type="primary"
            htmlType="submit"
            block
            loading={loading}
            icon={<ArrowRightOutlined />}
            iconPlacement="end"
            style={{ height: 44, fontWeight: 600, marginTop: 6 }}
          >
            {t('loginSubmit')}
          </Button>
        </Form>
      </div>
    </div>
  );
};
