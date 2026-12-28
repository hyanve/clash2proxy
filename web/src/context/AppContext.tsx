import React, { createContext, useContext, useEffect, useState } from 'react';
import { api, getToken, setToken } from '../api';
import { Locale, TranslationKey, translations } from '../i18n/translations';

export type ThemeMode = 'light' | 'dark';

interface AppContextValue {
  locale: Locale;
  setLocale: (l: Locale) => void;
  t: (key: TranslationKey) => string;
  themeMode: ThemeMode;
  setThemeMode: (m: ThemeMode) => void;
  initialized: boolean | null;
  username: string | null;
  token: string | null;
  setAuth: (token: string, username: string) => void;
  logout: () => void;
  refreshSetupStatus: () => Promise<boolean>;
}

const AppContext = createContext<AppContextValue>(null as any);

export const AppProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [locale, setLocaleState] = useState<Locale>(() => {
    const saved = localStorage.getItem('c2p_locale');
    return saved === 'en-US' || saved === 'zh-CN' ? saved : 'zh-CN';
  });
  const [themeMode, setThemeModeState] = useState<ThemeMode>(() => {
    const saved = localStorage.getItem('c2p_theme');
    return saved === 'dark' || saved === 'light' ? saved : 'light';
  });
  const [initialized, setInitialized] = useState<boolean | null>(null);
  const [token, setTokenState] = useState<string | null>(() => getToken());
  const [username, setUsername] = useState<string | null>(() => localStorage.getItem('c2p_username'));

  const setLocale = (l: Locale) => {
    setLocaleState(l);
    localStorage.setItem('c2p_locale', l);
  };

  const setThemeMode = (m: ThemeMode) => {
    setThemeModeState(m);
    localStorage.setItem('c2p_theme', m);
  };

  const t = (key: TranslationKey) => translations[locale][key] || key;

  const setAuth = (newToken: string, user: string) => {
    setToken(newToken);
    setTokenState(newToken);
    setUsername(user);
    localStorage.setItem('c2p_username', user);
    setInitialized(true);
  };

  const logout = () => {
    setToken(null);
    setTokenState(null);
    setUsername(null);
    localStorage.removeItem('c2p_username');
  };

  const refreshSetupStatus = async () => {
    const res = await api.get<{ initialized: boolean }>('/api/v1/setup/status');
    setInitialized(res.initialized);
    return res.initialized;
  };

  useEffect(() => {
    refreshSetupStatus().catch(() => setInitialized(true));
  }, []);

  useEffect(() => {
    document.body.style.margin = '0';
    document.body.style.backgroundColor = themeMode === 'dark' ? '#0d1017' : '#f4f6f9';
  }, [themeMode]);

  return (
    <AppContext.Provider
      value={{
        locale,
        setLocale,
        t,
        themeMode,
        setThemeMode,
        initialized,
        username,
        token,
        setAuth,
        logout,
        refreshSetupStatus,
      }}
    >
      {children}
    </AppContext.Provider>
  );
};

export const useApp = () => useContext(AppContext);
