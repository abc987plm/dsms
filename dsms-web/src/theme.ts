// MUI 主题：宇宙玻璃态 × 紫罗兰霓虹粉
// 深靛蓝宇宙底色 / 紫粉渐变 CTA / 青色第三色 / Inter + JetBrains Mono
// 支持动态品牌配置覆盖 + dark/light 模式（与落地页共享 dsms-theme）
import { createTheme } from '@mui/material/styles'
import type { BrandingConfig } from './api'
import { DEFAULT_BRANDING } from './api'
import type { ThemeMode } from './contexts/ThemeModeContext'

// 各模式下的表面/文字色板（亮色值与落地页 [data-theme="light"] 对齐）
const SURFACE = {
  dark: {
    paper: 'rgba(255, 255, 255, 0.045)',
    border: 'rgba(255, 255, 255, 0.08)',
    borderStrong: 'rgba(255, 255, 255, 0.16)',
    drawerAppBar: 'rgba(17, 19, 42, 0.95)',
    tableHeadBg: 'rgba(17, 19, 42, 0.95)',
    inputBg: 'rgba(0, 0, 0, 0.2)',
    tooltipBg: 'rgba(17, 19, 42, 0.95)',
    tooltipBorder: 'rgba(255, 255, 255, 0.12)',
    textPrimary: '#F8FAFC',
    textSecondary: 'rgba(248, 250, 252, 0.72)',
    textFaint: 'rgba(248, 250, 252, 0.48)',
    hoverBg: 'rgba(255, 255, 255, 0.07)',
  },
  light: {
    paper: 'rgba(255, 255, 255, 0.72)',
    border: 'rgba(15, 23, 42, 0.08)',
    borderStrong: 'rgba(15, 23, 42, 0.16)',
    drawerAppBar: 'rgba(255, 255, 255, 0.88)',
    tableHeadBg: 'rgba(255, 255, 255, 0.95)',
    inputBg: 'rgba(15, 23, 42, 0.04)',
    tooltipBg: 'rgba(15, 23, 42, 0.92)',
    tooltipBorder: 'rgba(255, 255, 255, 0.12)',
    textPrimary: '#0F172A',
    textSecondary: 'rgba(15, 23, 42, 0.7)',
    textFaint: 'rgba(15, 23, 42, 0.5)',
    hoverBg: 'rgba(15, 23, 42, 0.05)',
  },
} as const

/**
 * 创建动态 MUI 主题
 * @param branding 品牌配置，未传入时使用 DEFAULT_BRANDING（bg/text 颜色仅 dark 模式生效）
 * @param mode 明暗模式，默认 dark
 * @returns MUI Theme 对象
 */
export function createDynamicTheme(
  branding: BrandingConfig = DEFAULT_BRANDING,
  mode: ThemeMode = 'dark',
): ReturnType<typeof createTheme> {
  const c = SURFACE[mode]
  const isDark = mode === 'dark'
  return createTheme({
    palette: {
      mode,
      primary: { main: branding.primary_color },
      secondary: { main: '#EC4899' },
      success: { main: '#34D399' },
      error: { main: isDark ? '#F87171' : '#DC2626' },
      warning: { main: isDark ? '#FBBF24' : '#D97706' },
      info: { main: '#06B6D4' },
      background: {
        default: isDark ? branding.bg_color : '#F4F5FB',
        paper: isDark ? '#11132A' : '#FFFFFF',
      },
      divider: c.border,
      text: {
        primary: isDark ? branding.text_color : c.textPrimary,
        secondary: c.textSecondary,
      },
    },
    typography: {
      fontFamily: '"Inter", "Noto Sans SC", "Microsoft YaHei", system-ui, sans-serif',
      h6: {
        fontWeight: 700,
        letterSpacing: '-0.02em',
      },
      h5: {
        fontWeight: 800,
        letterSpacing: '-0.025em',
      },
      subtitle1: {
        fontWeight: 600,
        letterSpacing: '-0.01em',
      },
      button: {
        textTransform: 'none',
        fontWeight: 600,
        letterSpacing: '-0.01em',
      },
    },
    shape: { borderRadius: 14 },
    components: {
      MuiPaper: {
        styleOverrides: {
          root: {
            backgroundImage: 'none',
            backgroundColor: c.paper,
            border: `1px solid ${c.border}`,
            backdropFilter: 'blur(20px) saturate(160%)',
            WebkitBackdropFilter: 'blur(20px) saturate(160%)',
            boxShadow: isDark
              ? '0 24px 60px -28px rgba(0, 0, 0, 0.65)'
              : '0 24px 60px -28px rgba(15, 23, 42, 0.18)',
          },
        },
      },
      MuiTableCell: {
        styleOverrides: {
          head: {
            fontWeight: 600,
            color: c.textSecondary,
            whiteSpace: 'nowrap',
            letterSpacing: '0.04em',
            fontSize: '11.5px',
            textTransform: 'uppercase',
            borderBottom: `1px solid ${c.border}`,
            backgroundColor: c.tableHeadBg,
          },
          root: {
            borderBottom: `1px solid ${isDark ? 'rgba(255, 255, 255, 0.06)' : 'rgba(15, 23, 42, 0.06)'}`,
            color: c.textPrimary,
          },
        },
      },
      MuiChip: {
        styleOverrides: {
          root: {
            fontWeight: 500,
            borderRadius: 8,
            border: `1px solid ${c.border}`,
          },
        },
      },
      MuiButton: {
        styleOverrides: {
          root: {
            textTransform: 'none',
            fontWeight: 600,
            borderRadius: 10,
            letterSpacing: '-0.01em',
            padding: '8px 18px',
            transition: 'transform .2s cubic-bezier(0.16, 1, 0.3, 1), box-shadow .25s cubic-bezier(0.16, 1, 0.3, 1)',
          },
          contained: {
            background: 'linear-gradient(135deg, #7C3AED 0%, #EC4899 100%)',
            color: '#fff',
            boxShadow: '0 8px 24px -8px rgba(124, 58, 237, 0.6)',
            '&:hover': {
              background: 'linear-gradient(135deg, #8B5CF6 0%, #F472B6 100%)',
              boxShadow: '0 14px 36px -10px rgba(236, 72, 153, 0.65)',
              transform: 'translateY(-2px)',
            },
          },
          outlined: {
            borderColor: c.borderStrong,
            color: c.textPrimary,
            background: isDark ? 'rgba(255, 255, 255, 0.045)' : 'rgba(255, 255, 255, 0.65)',
            backdropFilter: 'blur(10px)',
            '&:hover': {
              borderColor: isDark ? 'rgba(255, 255, 255, 0.32)' : 'rgba(15, 23, 42, 0.32)',
              backgroundColor: c.hoverBg,
              transform: 'translateY(-2px)',
            },
          },
        },
      },
      MuiTextField: {
        styleOverrides: {
          root: {
            '& .MuiOutlinedInput-root': {
              borderRadius: 10,
              backgroundColor: c.inputBg,
              '& .MuiOutlinedInput-notchedOutline': {
                borderColor: c.border,
              },
              '&:hover .MuiOutlinedInput-notchedOutline': {
                borderColor: c.borderStrong,
              },
              '&.Mui-focused .MuiOutlinedInput-notchedOutline': {
                borderColor: branding.primary_color,
                boxShadow: `0 0 0 3px ${branding.primary_color}26`,
              },
            },
            '& .MuiInputLabel-root': {
              color: c.textFaint,
              '&.Mui-focused': { color: branding.primary_color },
            },
          },
        },
      },
      MuiDrawer: {
        styleOverrides: {
          paper: {
            backgroundImage: 'none',
            backgroundColor: c.drawerAppBar,
            backdropFilter: 'blur(20px) saturate(160%)',
            WebkitBackdropFilter: 'blur(20px) saturate(160%)',
            borderRight: `1px solid ${c.border}`,
          },
        },
      },
      MuiAppBar: {
        styleOverrides: {
          root: {
            backgroundImage: 'none',
            backgroundColor: isDark ? 'rgba(17, 19, 42, 0.9)' : 'rgba(255, 255, 255, 0.85)',
            backdropFilter: 'blur(20px) saturate(160%)',
            WebkitBackdropFilter: 'blur(20px) saturate(160%)',
            borderBottom: `1px solid ${c.border}`,
          },
        },
      },
      MuiTooltip: {
        styleOverrides: {
          tooltip: {
            backgroundColor: c.tooltipBg,
            border: `1px solid ${c.tooltipBorder}`,
            color: '#F8FAFC',
            fontSize: 12,
            borderRadius: 8,
            backdropFilter: 'blur(10px)',
            WebkitBackdropFilter: 'blur(10px)',
          },
        },
      },
      MuiDialog: {
        styleOverrides: {
          paper: {
            border: `1px solid ${c.borderStrong}`,
            boxShadow: isDark
              ? '0 24px 60px -28px rgba(0, 0, 0, 0.65)'
              : '0 24px 60px -28px rgba(15, 23, 42, 0.25)',
            borderRadius: 20,
            backdropFilter: 'blur(24px) saturate(160%)',
            WebkitBackdropFilter: 'blur(24px) saturate(160%)',
            backgroundColor: isDark ? 'rgba(17, 19, 42, 0.88)' : 'rgba(255, 255, 255, 0.92)',
          },
        },
      },
      MuiDialogTitle: {
        styleOverrides: {
          root: {
            fontWeight: 700,
            letterSpacing: '-0.02em',
            borderBottom: `1px solid ${c.border}`,
          },
        },
      },
      MuiListItemButton: {
        styleOverrides: {
          root: {
            borderRadius: 10,
            transition: 'background .2s cubic-bezier(0.16, 1, 0.3, 1), color .2s cubic-bezier(0.16, 1, 0.3, 1)',
          },
        },
      },
      MuiIconButton: {
        styleOverrides: {
          root: {
            transition: 'color .2s cubic-bezier(0.16, 1, 0.3, 1), background .2s cubic-bezier(0.16, 1, 0.3, 1)',
          },
        },
      },
    },
  })
}

/**
 * 默认主题（向后兼容）
 * 未使用 BrandingProvider 时仍可使用此导出
 */
export const theme = createDynamicTheme()
