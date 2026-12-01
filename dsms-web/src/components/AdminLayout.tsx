import { useState } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import {
  AppBar,
  Box,
  Drawer,
  IconButton,
  List,
  ListItem,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Toolbar,
  Tooltip,
  Typography,
} from '@mui/material'
import {
  BarChart as BarChartIcon,
  DarkMode as DarkModeIcon,
  Dns as DnsIcon,
  Extension as ExtensionIcon,
  Inventory2 as InventoryIcon,
  AdminPanelSettings as RoleIcon,
  LightMode as LightModeIcon,
  People as PeopleIcon,
  ReceiptLong as AuditIcon,
  Settings as SettingsIcon,
  CloudUpload as CloudUploadIcon,
  ChevronLeft as ChevronLeftIcon,
  Menu as MenuIcon,
  Logout as LogoutIcon,
} from '@mui/icons-material'
import { clearAuth, getUserName } from '../api'
import { useBranding } from '../contexts/BrandingContext'
import { useThemeMode } from '../contexts/ThemeModeContext'

const NAV_ITEMS = [
  { path: '/admin/servers', label: '服务器管理', icon: <DnsIcon /> },
  { path: '/admin/tasks', label: '任务管理', icon: <ExtensionIcon /> },
  { path: '/admin/packages', label: '任务包管理', icon: <InventoryIcon /> },
  { path: '/admin/installs', label: '批量安装', icon: <CloudUploadIcon /> },
  { path: '/admin/roles', label: '角色权限', icon: <RoleIcon /> },
  { path: '/admin/users', label: '用户管理', icon: <PeopleIcon /> },
  { path: '/admin/audit', label: '审计日志', icon: <AuditIcon /> },
  { path: '/admin/configs', label: '系统配置', icon: <SettingsIcon /> },
]

const DRAWER_WIDTH = 230

export default function AdminLayout() {
  const { branding } = useBranding()
  const { mode, toggle } = useThemeMode()
  const [collapsed, setCollapsed] = useState(false)
  const location = useLocation()
  const navigate = useNavigate()
  const primaryColor = branding.primary_color
  const primaryRgba = (alpha: number): string => {
    const clean = primaryColor.replace('#', '')
    const r = parseInt(clean.slice(0, 2), 16)
    const g = parseInt(clean.slice(2, 4), 16)
    const b = parseInt(clean.slice(4, 6), 16)
    return `rgba(${r}, ${g}, ${b}, ${alpha})`
  }

  const logout = () => {
    clearAuth()
    navigate('/')
  }

  return (
    <Box sx={{ display: 'flex', height: '100vh', bgcolor: 'background.default' }}>
      <AppBar
        position="fixed"
        elevation={0}
        sx={{
          width: `calc(100% - ${collapsed ? 64 : DRAWER_WIDTH}px)`,
          ml: collapsed ? '64px' : `${DRAWER_WIDTH}px`,
          transition: 'width .2s cubic-bezier(0.16, 1, 0.3, 1), margin .2s cubic-bezier(0.16, 1, 0.3, 1)',
        }}
      >
        <Toolbar sx={{ minHeight: 56, gap: 2, px: 3 }}>
          <Typography variant="subtitle1" sx={{ flex: 1, fontWeight: 700, letterSpacing: '-0.02em' }}>
            {branding.platform_name} <span style={{ color: 'var(--text-tertiary)', fontWeight: 500, fontSize: 13 }}>管理控制台</span>
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ fontFamily: '"JetBrains Mono", monospace', fontSize: 13 }}>
            {getUserName()}
          </Typography>
          <Tooltip title={mode === 'dark' ? '切换为亮色主题' : '切换为暗色主题'}>
            <IconButton onClick={toggle} size="small" sx={{ color: 'text.secondary', '&:hover': { color: primaryColor, bgcolor: primaryRgba(0.08) } }}>
              {mode === 'dark' ? <LightModeIcon /> : <DarkModeIcon />}
            </IconButton>
          </Tooltip>
          <Tooltip title="返回监控大屏">
            <IconButton component={Link} to="/" size="small" sx={{ color: 'text.secondary', '&:hover': { color: primaryColor, bgcolor: primaryRgba(0.08) } }}>
              <BarChartIcon />
            </IconButton>
          </Tooltip>
          <Tooltip title="退出登录">
            <IconButton onClick={logout} size="small" sx={{ color: 'text.secondary', '&:hover': { color: '#F87171', bgcolor: 'rgba(248, 113, 113, 0.08)' } }}>
              <LogoutIcon />
            </IconButton>
          </Tooltip>
        </Toolbar>
      </AppBar>

      <Drawer
        variant="permanent"
        sx={{
          width: collapsed ? 64 : DRAWER_WIDTH,
          flexShrink: 0,
          '& .MuiDrawer-paper': {
            width: collapsed ? 64 : DRAWER_WIDTH,
            boxSizing: 'border-box',
            transition: 'width .2s cubic-bezier(0.16, 1, 0.3, 1)',
            overflowX: 'hidden',
          },
        }}
      >
        <Toolbar sx={{ minHeight: 56, display: 'flex', alignItems: 'center', justifyContent: 'space-between', px: 2, borderBottom: '1px solid var(--hairline)' }}>
          {!collapsed && (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
              <Box sx={{
                width: 26, height: 26, borderRadius: 1.5,
                background: 'linear-gradient(135deg, #7C3AED 0%, #EC4899 100%)',
                display: 'grid', placeItems: 'center',
                boxShadow: '0 4px 16px -4px rgba(124, 58, 237, 0.6)',
              }}>
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" style={{ color: '#fff' }}>
                  <path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 17l10 5 10-5"/><path d="M2 12l10 5 10-5"/>
                </svg>
              </Box>
              <Typography sx={{ fontSize: 14, whiteSpace: 'nowrap', fontWeight: 700, letterSpacing: '-0.02em' }}>
                {branding.platform_name}
              </Typography>
            </Box>
          )}
          <IconButton size="small" onClick={() => setCollapsed(!collapsed)} sx={{ color: 'text.secondary', '&:hover': { color: primaryColor, bgcolor: primaryRgba(0.08) } }}>
            {collapsed ? <MenuIcon /> : <ChevronLeftIcon />}
          </IconButton>
        </Toolbar>
        <List sx={{ px: 1.5, mt: 1.5 }}>
          {NAV_ITEMS.map((item) => {
            const active = location.pathname.startsWith(item.path)
            return (
              <ListItem key={item.path} disablePadding sx={{ display: 'block', mb: 0.5 }}>
                <ListItemButton
                  component={Link}
                  to={item.path}
                  sx={{
                    minHeight: 40,
                    borderRadius: 1.25,
                    justifyContent: collapsed ? 'center' : 'flex-start',
                    px: collapsed ? 1 : 1.5,
                    bgcolor: active ? primaryRgba(0.12) : 'transparent',
                    color: active ? primaryColor : 'text.secondary',
                    position: 'relative',
                    overflow: 'hidden',
                    '&:hover': {
                      bgcolor: active ? primaryRgba(0.16) : 'var(--glass-bg)',
                      color: active ? primaryColor : 'var(--text-primary)',
                    },
                    '&::before': active ? {
                      content: '""',
                      position: 'absolute',
                      left: 0,
                      top: '20%',
                      bottom: '20%',
                      width: 3,
                      borderRadius: 2,
                      background: 'linear-gradient(180deg, #7C3AED 0%, #EC4899 100%)',
                    } : {},
                  }}
                >
                  <ListItemIcon
                    sx={{
                      minWidth: 0,
                      mr: collapsed ? 0 : 1.5,
                      justifyContent: 'center',
                      color: 'inherit',
                      fontSize: 20,
                    }}
                  >
                    {item.icon}
                  </ListItemIcon>
                  {!collapsed && <ListItemText primary={<span style={{ fontSize: 13.5, fontWeight: 500, letterSpacing: '-0.01em' }}>{item.label}</span>} />}
                </ListItemButton>
              </ListItem>
            )
          })}
        </List>
      </Drawer>

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          p: 3,
          mt: '56px',
          overflow: 'auto',
          height: 'calc(100vh - 56px)',
        }}
      >
        <Outlet />
      </Box>
    </Box>
  )
}
