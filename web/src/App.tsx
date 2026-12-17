import React, { useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import {
  Avatar,
  Breadcrumb,
  Button,
  ConfigProvider,
  Divider,
  Layout,
  Menu,
  Popover,
  Space,
  Spin,
  Tag,
  Typography,
  theme,
} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import enUS from 'antd/locale/en_US';
import {
  CloudServerOutlined,
  ClusterOutlined,
  DashboardOutlined,
  FileTextOutlined,
  HomeOutlined,
  LogoutOutlined,
  SettingOutlined,
  StopOutlined,
  TeamOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { AppProvider, useApp } from './context/AppContext';
import { ThemeLangBar } from './components/ThemeLangBar';
import { SetupPage } from './pages/SetupPage';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
import { SubscriptionsPage } from './pages/SubscriptionsPage';
import { PoolsListenersPage } from './pages/PoolsListenersPage';
import { AccountsPage } from './pages/AccountsPage';
import { BlacklistPage } from './pages/BlacklistPage';
import { LogsPage } from './pages/LogsPage';
import { SettingsPage } from './pages/SettingsPage';

const { Header, Sider, Content } = Layout;
const { Text } = Typography;

const MainShell: React.FC = () => {
  const { t, username, logout, themeMode } = useApp();
  const [collapsed, setCollapsed] = useState(false);
  const location = useLocation();
  const navigate = useNavigate();

  const items = [
    { key: '/', icon: <DashboardOutlined />, label: t('navDashboard') },
    { key: '/subscriptions', icon: <CloudServerOutlined />, label: t('navSubscriptions') },
    { key: '/pools', icon: <ClusterOutlined />, label: t('navPoolsListeners') },
    { key: '/accounts', icon: <TeamOutlined />, label: t('navAccounts') },
    { key: '/blacklist', icon: <StopOutlined />, label: t('navBlacklist') },
    { key: '/logs', icon: <FileTextOutlined />, label: t('navLogs') },
    { key: '/settings', icon: <SettingOutlined />, label: t('navSettings') },
  ];

  const currentNav = items.find((i) => i.key === location.pathname) || items[0];

  const userPopover = (
    <div style={{ minWidth: 168 }}>
      <Space style={{ marginBottom: 8 }}>
        <Avatar size={36} icon={<UserOutlined />} style={{ backgroundColor: '#1677ff' }} />
        <div>
          <div style={{ fontWeight: 600, lineHeight: 1.3 }}>{username || 'admin'}</div>
          <Tag color="blue" style={{ marginTop: 2, marginInlineEnd: 0, fontSize: 11 }}>{t('adminRole')}</Tag>
        </div>
      </Space>
      <Divider style={{ margin: '8px 0' }} />
      <Button
        type="text"
        danger
        block
        icon={<LogoutOutlined />}
        style={{ textAlign: 'left' }}
        onClick={() => {
          logout();
          navigate('/login', { replace: true });
        }}
      >
        {t('logout')}
      </Button>
    </div>
  );

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Sider
        collapsible
        collapsed={collapsed}
        onCollapse={setCollapsed}
        theme={themeMode === 'dark' ? 'dark' : 'light'}
        style={{
          position: 'sticky',
          top: 0,
          height: '100vh',
          overflowY: 'auto',
          background: themeMode === 'dark' ? '#141414' : '#ffffff',
          borderRight: themeMode === 'dark' ? '1px solid #262626' : '1px solid #f0f0f0',
        }}
      >
        <div style={{ height: 56, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 10, padding: '0 12px' }}>
          <img src="/logo.png" alt="logo" style={{ width: 28, height: 28, borderRadius: 7, objectFit: 'cover' }} />
          {!collapsed && <Text strong style={{ fontSize: 16 }}>clash2proxy</Text>}
        </div>
        <Menu
          mode="inline"
          selectedKeys={[location.pathname]}
          items={items}
          style={{ borderInlineEnd: 'none', background: 'transparent' }}
          onClick={({ key }) => navigate(key)}
        />
      </Sider>
      <Layout>
        <Header
          style={{
            position: 'sticky',
            top: 0,
            zIndex: 10,
            padding: '0 20px',
            height: 56,
            lineHeight: 'normal',
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            background: themeMode === 'dark' ? '#141414' : '#ffffff',
            borderBottom: themeMode === 'dark' ? '1px solid #262626' : '1px solid #f0f0f0',
          }}
        >
          <Breadcrumb
            items={[
              {
                title: (
                  <span style={{ cursor: 'pointer' }} onClick={() => navigate('/')}>
                    <HomeOutlined />
                  </span>
                ),
              },
              { title: currentNav.label },
            ]}
          />
          <Space size={8} align="center">
            <ThemeLangBar />
            <Popover content={userPopover} trigger="click" placement="bottomRight">
              <div
                style={{
                  width: 36,
                  height: 36,
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  cursor: 'pointer',
                }}
              >
                <Avatar
                  size={28}
                  icon={<UserOutlined style={{ fontSize: 15 }} />}
                  style={{
                    backgroundColor: '#1677ff',
                    display: 'inline-flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                  }}
                />
              </div>
            </Popover>
          </Space>
        </Header>
        <Content style={{ padding: 20 }}>
          <Routes>
            <Route path="/" element={<DashboardPage />} />
            <Route path="/subscriptions" element={<SubscriptionsPage />} />
            <Route path="/pools" element={<PoolsListenersPage />} />
            <Route path="/accounts" element={<AccountsPage />} />
            <Route path="/blacklist" element={<BlacklistPage />} />
            <Route path="/logs" element={<LogsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Content>
      </Layout>
    </Layout>
  );
};

const AppRouter: React.FC = () => {
  const { initialized, token } = useApp();

  if (initialized === null) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
        <Spin size="large" />
      </div>
    );
  }

  return (
    <BrowserRouter>
      <Routes>
        <Route
          path="/setup"
          element={initialized ? <Navigate to={token ? '/' : '/login'} replace /> : <SetupPage />}
        />
        <Route
          path="/login"
          element={!initialized ? <Navigate to="/setup" replace /> : token ? <Navigate to="/" replace /> : <LoginPage />}
        />
        <Route
          path="/*"
          element={!initialized ? <Navigate to="/setup" replace /> : !token ? <Navigate to="/login" replace /> : <MainShell />}
        />
      </Routes>
    </BrowserRouter>
  );
};

const ThemedApp: React.FC = () => {
  const { locale, themeMode } = useApp();
  return (
    <ConfigProvider
      locale={locale === 'zh-CN' ? zhCN : enUS}
      theme={{
        algorithm: themeMode === 'dark' ? theme.darkAlgorithm : theme.defaultAlgorithm,
        token: {
          colorPrimary: '#1677ff',
          borderRadius: 8,
        },
        components:
          themeMode === 'dark'
            ? {
                Layout: {
                  siderBg: '#141414',
                  triggerBg: '#1a1a1a',
                  triggerColor: 'rgba(255, 255, 255, 0.65)',
                },
                Menu: {
                  darkItemBg: '#141414',
                  darkSubMenuItemBg: '#141414',
                },
              }
            : undefined,
      }}
    >
      <AppRouter />
    </ConfigProvider>
  );
};

export const App: React.FC = () => (
  <AppProvider>
    <ThemedApp />
  </AppProvider>
);
