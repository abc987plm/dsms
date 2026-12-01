import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ThemeProvider } from '@mui/material/styles'
import CssBaseline from '@mui/material/CssBaseline'
import App from './App'
import { createDynamicTheme } from './theme'
import { BrandingProvider, useBranding } from './contexts/BrandingContext'
import { ThemeModeProvider, useThemeMode } from './contexts/ThemeModeContext'
import './styles.css'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: 1,
      staleTime: 15_000,
    },
  },
})

/**
 * AppWrapper：从 BrandingContext 读取品牌配置、ThemeModeContext 读取明暗模式，动态创建 MUI Theme
 * 必须放在两个 Provider 内部，否则 useBranding() / useThemeMode() 无法工作
 */
function AppWrapper() {
  const { branding } = useBranding()
  const { mode } = useThemeMode()
  const dynamicTheme = React.useMemo(() => createDynamicTheme(branding, mode), [branding, mode])

  return (
    <ThemeProvider theme={dynamicTheme}>
      <CssBaseline />
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </ThemeProvider>
  )
}

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrandingProvider>
        <ThemeModeProvider>
          <AppWrapper />
        </ThemeModeProvider>
      </BrandingProvider>
    </QueryClientProvider>
  </React.StrictMode>,
)