import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { BrandingConfig } from '../api'
import { brandingApi, DEFAULT_BRANDING, getToken } from '../api'

/**
 * BrandingContext 提供全站品牌配置的读写能力。
 *
 * 使用方式：
 *   const { branding, loading, refresh, updateField, saveAll, uploadImage } = useBranding()
 *   branding 始终非空（加载中返回 DEFAULT_BRANDING）
 */

export interface BrandingContextValue {
  /** 当前生效的品牌配置（非空） */
  branding: BrandingConfig
  /** 是否正在从 API 加载配置 */
  loading: boolean
  /** 重新从 API 拉取配置并刷新 */
  refresh: () => Promise<void>
  /** 更新单个字段（仅修改内存中的 formData，不持久化） */
  updateField: (key: keyof BrandingConfig, value: string) => void
  /** 批量保存所有修改到后端 */
  saveAll: (config: Partial<BrandingConfig>) => Promise<void>
  /** 上传品牌图片 */
  uploadImage: (file: File, type: 'logo' | 'favicon') => Promise<{ url: string }>
}

const BrandingContext = createContext<BrandingContextValue>({
  branding: DEFAULT_BRANDING,
  loading: false,
  refresh: async () => {},
  updateField: () => {},
  saveAll: async () => {},
  uploadImage: async () => ({ url: '' }),
})

/**
 * 将 BrandingConfig 中的颜色注入到 CSS 变量
 */
function applyCSSVariables(config: BrandingConfig): void {
  const root = document.documentElement

  // 主色调 → --accent 系列
  root.style.setProperty('--accent', config.primary_color)
  // 基于主色调计算衍生色（亮度提升/降低）
  root.style.setProperty('--accent-bright', lightenHex(config.primary_color, 0.3))
  root.style.setProperty('--accent-soft', `${config.primary_color}26`) // 15% opacity
  root.style.setProperty('--accent-glow', `${config.primary_color}33`) // 20% opacity
  root.style.setProperty('--accent-line', `${config.primary_color}40`) // 25% opacity
  root.style.setProperty('--accent-faint', `${config.primary_color}0F`) // 6% opacity

  // 背景色
  root.style.setProperty('--bg', config.bg_color)
  root.style.setProperty('--panel-bg', `${config.bg_color}E0`) // 88% opacity

  // 文字颜色
  root.style.setProperty('--text', config.text_color)
  root.style.setProperty('--text-dim', `${config.text_color}99`) // 60% opacity

  // 图标颜色
  root.style.setProperty('--icon', config.icon_color)
}

/**
 * 将 HEX 颜色亮度提升指定比例
 * 返回新的 HEX 颜色字符串
 */
function lightenHex(hex: string, amount: number): string {
  const clean = hex.replace('#', '')
  const r = Math.min(255, Math.round(parseInt(clean.slice(0, 2), 16) * (1 + amount)))
  const g = Math.min(255, Math.round(parseInt(clean.slice(2, 4), 16) * (1 + amount)))
  const b = Math.min(255, Math.round(parseInt(clean.slice(4, 6), 16) * (1 + amount)))
  return `#${[r, g, b].map((c) => c.toString(16).padStart(2, '0')).join('')}`
}

/**
 * 动态更新 document.title
 */
function applyDocumentTitle(name: string): void {
  document.title = name || 'DSMS'
}

/**
 * 动态更新 favicon link
 */
function applyFavicon(url: string): void {
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }
  if (url) {
    link.href = url.startsWith('http') ? url : `${window.location.origin}${url}`
  } else {
    link.href = '/vite.svg' // 默认 favicon
  }
}

export function BrandingProvider({ children }: { children: React.ReactNode }) {
  const [branding, setBranding] = useState<BrandingConfig>(DEFAULT_BRANDING)
  const [loading, setLoading] = useState(false)

  // 从 API 加载品牌配置（仅当已有 token 时，避免登录页触发 401）
  const loadBranding = useCallback(async () => {
    if (!getToken()) {
      // 未登录时使用默认值，不发起 API 请求
      setBranding(DEFAULT_BRANDING)
      return
    }
    setLoading(true)
    try {
      const config = await brandingApi.get()
      setBranding(config)
    } catch {
      // 加载失败时保持 DEFAULT_BRANDING
      setBranding(DEFAULT_BRANDING)
    } finally {
      setLoading(false)
    }
  }, [])

  // 首次挂载时加载
  useEffect(() => {
    loadBranding()
  }, [loadBranding])

  // 监听登录成功事件，登录后重新加载品牌配置
  useEffect(() => {
    const onLogin = () => {
      loadBranding()
    }
    window.addEventListener('dsms:login', onLogin)
    return () => window.removeEventListener('dsms:login', onLogin)
  }, [loadBranding])

  // 每次 branding 变化时注入 CSS 变量、title 和 favicon
  useEffect(() => {
    applyCSSVariables(branding)
    applyDocumentTitle(branding.platform_name)
    applyFavicon(branding.favicon_url)
  }, [branding])

  const refresh = useCallback(async () => {
    await loadBranding()
  }, [loadBranding])

  const updateField = useCallback((key: keyof BrandingConfig, value: string) => {
    setBranding((prev) => ({ ...prev, [key]: value }))
  }, [])

  const saveAll = useCallback(async (config: Partial<BrandingConfig>) => {
    await brandingApi.save(config)
    // 保存后刷新全量配置
    await loadBranding()
  }, [loadBranding])

  const uploadImage = useCallback(async (file: File, type: 'logo' | 'favicon') => {
    return brandingApi.upload(file, type)
  }, [])

  const value = useMemo<BrandingContextValue>(
    () => ({
      branding,
      loading,
      refresh,
      updateField,
      saveAll,
      uploadImage,
    }),
    [branding, loading, refresh, updateField, saveAll, uploadImage],
  )

  return React.createElement(BrandingContext.Provider, { value }, children)
}

/**
 * 消费品牌配置的 hook
 * 可在任意组件中调用：const { branding, loading } = useBranding()
 */
export function useBranding(): BrandingContextValue {
  return useContext(BrandingContext)
}