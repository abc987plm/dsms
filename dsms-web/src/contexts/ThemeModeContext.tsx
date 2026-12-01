import React, { createContext, useCallback, useContext, useEffect, useState } from 'react'

/**
 * 全局明暗主题模式。
 * 与落地页（dsms-server/web/landing）共享 localStorage 键 `dsms-theme`，
 * 落地页切换后进入系统时保持一致。
 */
export type ThemeMode = 'dark' | 'light'

export const THEME_STORAGE_KEY = 'dsms-theme'

interface ThemeModeContextValue {
  mode: ThemeMode
  toggle: () => void
}

const ThemeModeContext = createContext<ThemeModeContextValue>({ mode: 'dark', toggle: () => {} })

function readInitialMode(): ThemeMode {
  try {
    const v = localStorage.getItem(THEME_STORAGE_KEY)
    return v === 'light' ? 'light' : 'dark'
  } catch {
    return 'dark'
  }
}

export function ThemeModeProvider({ children }: { children: React.ReactNode }) {
  const [mode, setMode] = useState<ThemeMode>(readInitialMode)

  useEffect(() => {
    document.documentElement.dataset.theme = mode
  }, [mode])

  const toggle = useCallback(() => {
    setMode((prev) => {
      const next = prev === 'dark' ? 'light' : 'dark'
      try { localStorage.setItem(THEME_STORAGE_KEY, next) } catch { /* ignore */ }
      return next
    })
  }, [])

  return React.createElement(ThemeModeContext.Provider, { value: { mode, toggle } }, children)
}

export function useThemeMode(): ThemeModeContextValue {
  return useContext(ThemeModeContext)
}
