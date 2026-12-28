import React, { useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import {
  Avatar,
  Button,
  ConfigProvider,
  Divider,
  Popover,
  Space,
  Spin,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import enUS from 'antd/locale/en_US';
import {
  CloudServerOutlined,
  ClusterOutlined,
  DashboardOutlined,
  DownOutlined,
  FileTextOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  MoonOutlined,
  SettingOutlined,
  StopOutlined,
  SunOutlined,
  TeamOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { AppProvider, useApp } from './context/AppContext';
import { SetupPage } from './pages/SetupPage';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
import { SubscriptionsPage } from './pages/SubscriptionsPage';
import { PoolsListenersPage } from './pages/PoolsListenersPage';
import { AccountsPage } from './pages/AccountsPage';
import { BlacklistPage } from './pages/BlacklistPage';
import { LogsPage } from './pages/LogsPage';
import { SettingsPage } from './pages/SettingsPage';

const { Text } = Typography;

const MainShell: React.FC = () => {
  const { t, locale, setLocale, username, logout, themeMode, setThemeMode } = useApp();
  const [expanded, setExpanded] = useState(false);
  const location = useLocation();
  const navigate = useNavigate();
  const isDark = themeMode === 'dark';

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
    <div
      className={`c2p-shell ${isDark ? 'is-dark' : ''}`}
      style={{ background: isDark ? '#0d1017' : '#f4f6f9' }}
    >
      {/* Left Floating Capsule Navigation Rail */}
      <aside className={`c2p-rail ${expanded ? 'is-expanded' : 'is-compact'}`}>
        <Tooltip title={!expanded ? 'clash2proxy' : undefined} placement="right">
          <div
            className="c2p-capsule c2p-logo-btn"
            onClick={() => navigate('/')}
            role="button"
            tabIndex={0}
          >
            <img
              src="/logo.png"
              alt="logo"
              style={{ width: 32, height: 32, borderRadius: 9, objectFit: 'cover', flexShrink: 0 }}
            />
            {expanded && (
              <Text strong style={{ fontSize: 15, whiteSpace: 'nowrap' }}>
                clash2proxy
              </Text>
            )}
          </div>
        </Tooltip>

        <nav className="c2p-capsule c2p-nav-pill" aria-label="Primary Navigation">
          {items.map((item) => {
            const active = location.pathname === item.key;
            const btn = (
              <button
                key={item.key}
                type="button"
                className={`c2p-rail-item ${active ? 'is-active' : ''}`}
                onClick={() => navigate(item.key)}
                aria-label={item.label}
                aria-current={active ? 'page' : undefined}
              >
                <span style={{ display: 'inline-flex', fontSize: 17 }}>{item.icon}</span>
                {expanded && (
                  <span style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {item.label}
                  </span>
                )}
              </button>
            );
            return expanded ? (
              btn
            ) : (
              <Tooltip key={item.key} title={item.label} placement="right">
                {btn}
              </Tooltip>
            );
          })}
        </nav>

        <div style={{ flex: 1 }} />

        {/* Bottom Utility Capsule: Expand/Collapse + Theme Switch */}
        <div className="c2p-capsule c2p-bottom-pill">
          <Tooltip title={expanded ? t('collapseSidebar') : t('expandSidebar')} placement="right">
            <button
              type="button"
              className="c2p-rail-item"
              onClick={() => setExpanded((v) => !v)}
              aria-label={expanded ? t('collapseSidebar') : t('expandSidebar')}
            >
              {expanded ? <MenuFoldOutlined /> : <MenuUnfoldOutlined />}
            </button>
          </Tooltip>
          <Tooltip title={isDark ? t('lightMode') : t('darkMode')} placement="right">
            <button
              type="button"
              className="c2p-rail-item"
              onClick={() => setThemeMode(isDark ? 'light' : 'dark')}
              aria-label={isDark ? t('lightMode') : t('darkMode')}
            >
              {isDark ? <SunOutlined /> : <MoonOutlined />}
            </button>
          </Tooltip>
        </div>
      </aside>

      {/* Main Column: Top Floating Capsule Header + Page Content */}
      <div className="c2p-main">
        <header className="c2p-capsule c2p-topbar">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <span
              onClick={() => navigate('/')}
              style={{
                fontWeight: 700,
                fontSize: 14,
                cursor: 'pointer',
                color: isDark ? '#f8fafc' : '#0f172a',
                letterSpacing: '-0.01em',
              }}
            >
              clash2proxy
            </span>
            <span style={{ color: isDark ? 'rgba(255,255,255,0.25)' : 'rgba(15,23,42,0.22)', fontSize: 13 }}>
              /
            </span>
            <span
              style={{
                fontSize: 13.5,
                fontWeight: 500,
                color: isDark ? 'rgba(255,255,255,0.78)' : '#475569',
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              {currentNav.label}
            </span>
          </div>

          <Space size={8} align="center">
            {/* Segmented Language Capsule */}
            <div className="c2p-inner-pill" role="group" aria-label="Language">
              <button
                type="button"
                className={`c2p-seg-btn ${locale === 'zh-CN' ? 'is-active' : ''}`}
                onClick={() => setLocale('zh-CN')}
              >
                中文
              </button>
              <button
                type="button"
                className={`c2p-seg-btn ${locale === 'en-US' ? 'is-active' : ''}`}
                onClick={() => setLocale('en-US')}
              >
                EN
              </button>
            </div>

            {/* Admin User Pill */}
            <Popover content={userPopover} trigger="click" placement="bottomRight">
              <div className="c2p-user-pill">
                <Avatar
                  size={24}
                  icon={<UserOutlined style={{ fontSize: 13 }} />}
                  style={{
                    backgroundColor: '#1677ff',
                    display: 'inline-flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                  }}
                />
                <span
                  style={{
                    fontSize: 12.5,
                    fontWeight: 500,
                    color: isDark ? '#e2e8f0' : '#1e293b',
                  }}
                >
                  {username || 'admin'}
                </span>
                <DownOutlined style={{ fontSize: 10, color: isDark ? 'rgba(255,255,255,0.45)' : '#94a3b8' }} />
              </div>
            </Popover>
          </Space>
        </header>

        <main style={{ flex: 1, minWidth: 0 }}>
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
        </main>
      </div>
    </div>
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
          borderRadius: 10,
          borderRadiusLG: 14,
        },
        components: {
          Card: {
            borderRadiusLG: 14,
          },
          ...(themeMode === 'dark'
            ? {
                Layout: {
                  siderBg: '#161a23',
                },
              }
            : {}),
        },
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
