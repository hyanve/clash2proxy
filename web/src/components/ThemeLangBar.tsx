import React from 'react';
import { Button, Space, Tooltip } from 'antd';
import { GlobalOutlined, MoonOutlined, SunOutlined } from '@ant-design/icons';
import { useApp } from '../context/AppContext';

export const ThemeLangBar: React.FC = () => {
  const { locale, setLocale, themeMode, setThemeMode, t } = useApp();

  return (
    <Space size={4}>
      <Tooltip title={locale === 'zh-CN' ? 'Switch to English' : '切换为中文'}>
        <Button
          type="text"
          shape="circle"
          size="large"
          icon={<GlobalOutlined style={{ fontSize: 18 }} />}
          onClick={() => setLocale(locale === 'zh-CN' ? 'en-US' : 'zh-CN')}
        />
      </Tooltip>
      <Tooltip title={themeMode === 'dark' ? t('lightMode') : t('darkMode')}>
        <Button
          type="text"
          shape="circle"
          size="large"
          icon={
            themeMode === 'dark' ? (
              <SunOutlined style={{ fontSize: 18 }} />
            ) : (
              <MoonOutlined style={{ fontSize: 18 }} />
            )
          }
          onClick={() => setThemeMode(themeMode === 'dark' ? 'light' : 'dark')}
        />
      </Tooltip>
    </Space>
  );
};
