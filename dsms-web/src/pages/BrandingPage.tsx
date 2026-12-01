// 品牌定制配置页面（P0 + P1）
// 管理员可视化修改平台名称、Logo、颜色等品牌外观配置
import { useCallback, useEffect, useState, useRef } from 'react'
import {
  Box,
  Button,
  Grid,
  Paper,
  TextField,
  Typography,
  Alert,
  CircularProgress,
  Divider,
} from '@mui/material'
import { useBranding } from '../contexts/BrandingContext'
import { bizError, useNotice } from '../components/admin-common'
import type { BrandingConfig } from '../api'

const LOGO_MAX_SIZE = 500 * 1024  // 500KB
const FAVICON_MAX_SIZE = 100 * 1024 // 100KB

/** 颜色选择器组件：原生 <input type="color"> + HEX 文本输入双向绑定 */
function ColorPicker({
  label,
  value,
  onChange,
}: {
  label: string
  value: string
  onChange: (v: string) => void
}) {
  const colorInputRef = useRef<HTMLInputElement>(null)

  const handleColorInput = (e: React.ChangeEvent<HTMLInputElement>) => {
    onChange(e.target.value)
  }

  const handleTextChange = (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    let v = e.target.value.trim()
    if (v && !v.startsWith('#')) {
      v = '#' + v
    }
    onChange(v)
  }

  const handleColorBlockClick = () => {
    colorInputRef.current?.click()
  }

  return (
    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2 }}>
      <Box
        onClick={handleColorBlockClick}
        sx={{
          width: 40,
          height: 40,
          borderRadius: 1,
          backgroundColor: value,
          border: '2px solid rgba(148, 163, 184, 0.3)',
          cursor: 'pointer',
          flexShrink: 0,
          '&:hover': { borderColor: 'rgba(148, 163, 184, 0.6)' },
        }}
      />
      <input
        ref={colorInputRef}
        type="color"
        value={value}
        onChange={handleColorInput}
        style={{ position: 'absolute', opacity: 0, width: 0, height: 0, pointerEvents: 'none' }}
      />
      <TextField
        label={label}
        size="small"
        value={value}
        onChange={handleTextChange}
        slotProps={{ htmlInput: { maxLength: 7 } }}
        sx={{ flex: 1 }}
      />
    </Box>
  )
}

/** 图片上传组件 */
function ImageUploader({
  label,
  currentUrl,
  accept,
  maxSize,
  maxSizeLabel,
  onUpload,
  uploading,
}: {
  label: string
  currentUrl: string
  accept: string
  maxSize: number
  maxSizeLabel: string
  onUpload: (file: File) => Promise<void>
  uploading: boolean
}) {
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [error, setError] = useState('')

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    setError('')

    if (file.size > maxSize) {
      setError(`文件大小超过限制（${maxSizeLabel}），当前大小：${(file.size / 1024).toFixed(1)}KB`)
      if (fileInputRef.current) {
        fileInputRef.current.value = ''
      }
      return
    }

    try {
      await onUpload(file)
    } catch (err) {
      setError((err as Error).message || '上传失败')
    }
    if (fileInputRef.current) {
      fileInputRef.current.value = ''
    }
  }

  const fullUrl = currentUrl
    ? (currentUrl.startsWith('http') ? currentUrl : `${window.location.origin}${currentUrl}`)
    : ''

  return (
    <Box sx={{ mb: 2 }}>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 0.5 }}>
        {label}
      </Typography>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 2 }}>
        {fullUrl ? (
          <Box
            component="img"
            src={fullUrl}
            alt={label}
            sx={{
              width: label === 'Favicon' ? 32 : 120,
              height: label === 'Favicon' ? 32 : 48,
              objectFit: 'contain',
              border: '1px solid rgba(148, 163, 184, 0.2)',
              borderRadius: 1,
              bgcolor: 'var(--glass-bg-strong)',
            }}
          />
        ) : (
          <Box
            sx={{
              width: label === 'Favicon' ? 32 : 120,
              height: label === 'Favicon' ? 32 : 48,
              border: '1px dashed rgba(148, 163, 184, 0.3)',
              borderRadius: 1,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              color: 'text.disabled',
              fontSize: 12,
            }}
          >
            未设置
          </Box>
        )}
        <Box>
          <Button
            variant="outlined"
            size="small"
            disabled={uploading}
            onClick={() => fileInputRef.current?.click()}
          >
            {uploading ? <CircularProgress size={16} sx={{ mr: 1 }} /> : null}
            {fullUrl ? '更换' : '上传'}
          </Button>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
            {accept.replace(/,/g, ' / ')}，≤{maxSizeLabel}
          </Typography>
        </Box>
        <input
          ref={fileInputRef}
          type="file"
          accept={accept}
          onChange={handleFileChange}
          style={{ display: 'none' }}
        />
      </Box>
      {error && (
        <Typography variant="caption" color="error" sx={{ display: 'block', mt: 0.5 }}>
          {error}
        </Typography>
      )}
    </Box>
  )
}

export default function BrandingPage() {
  const { branding, saveAll, uploadImage, refresh } = useBranding()
  const { ok, fail, node } = useNotice()
  const [saving, setSaving] = useState(false)
  const [uploadingLogo, setUploadingLogo] = useState(false)
  const [uploadingFavicon, setUploadingFavicon] = useState(false)
  const [formData, setFormData] = useState<BrandingConfig>({ ...branding })

  // 同步 branding 到 formData
  useEffect(() => {
    setFormData({ ...branding })
  }, [branding])

  const updateForm = useCallback(
    (key: keyof BrandingConfig, value: string) => {
      setFormData((prev) => ({ ...prev, [key]: value }))
    },
    [],
  )

  // 保存
  const handleSave = async () => {
    setSaving(true)
    try {
      await saveAll(formData)
      ok('品牌配置已保存，刷新页面即可生效')
      await refresh()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  // 上传 Logo
  const handleLogoUpload = async (file: File) => {
    setUploadingLogo(true)
    try {
      const result = await uploadImage(file, 'logo')
      updateForm('logo_url', result.url)
    } finally {
      setUploadingLogo(false)
    }
  }

  // 上传 Favicon
  const handleFaviconUpload = async (file: File) => {
    setUploadingFavicon(true)
    try {
      const result = await uploadImage(file, 'favicon')
      updateForm('favicon_url', result.url)
    } finally {
      setUploadingFavicon(false)
    }
  }

  return (
    <Box>
      {/* 标题栏 */}
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2 }}>
        <Typography variant="h6" sx={{ mr: 'auto', fontWeight: 600 }}>
          品牌定制
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            自定义平台品牌外观
          </Typography>
        </Typography>
        <Button variant="contained" disabled={saving} onClick={handleSave}>
          {saving ? '保存中…' : '保存'}
        </Button>
      </Box>

      {/* 提示条 */}
      <Alert severity="info" sx={{ mb: 2 }}>
        修改后刷新页面即可生效，无需重启服务。
      </Alert>

      {/* 表单区域 */}
      <Grid container spacing={3}>
        {/* 左栏：品牌信息 */}
        <Grid size={{ xs: 12, md: 6 }}>
          <Paper sx={{ p: 3, bgcolor: 'var(--glass-bg)' }}>
            <Typography variant="subtitle1" sx={{ fontWeight: 600, mb: 2 }}>
              品牌信息
            </Typography>
            <Divider sx={{ mb: 2.5 }} />

            <TextField
              label="平台名称 *"
              size="small"
              fullWidth
              value={formData.platform_name}
              onChange={(e) => updateForm('platform_name', e.target.value)}
              slotProps={{ htmlInput: { maxLength: 30 } }}
              sx={{ mb: 2 }}
              required
            />
            <TextField
              label="企业名称"
              size="small"
              fullWidth
              value={formData.company_name}
              onChange={(e) => updateForm('company_name', e.target.value)}
              sx={{ mb: 2 }}
            />
            <TextField
              label="企业英文名称"
              size="small"
              fullWidth
              value={formData.company_name_en}
              onChange={(e) => updateForm('company_name_en', e.target.value)}
              sx={{ mb: 2 }}
            />
            <TextField
              label="登录页说明"
              size="small"
              fullWidth
              multiline
              rows={2}
              value={formData.login_description}
              onChange={(e) => updateForm('login_description', e.target.value)}
              slotProps={{ htmlInput: { maxLength: 100 } }}
              sx={{ mb: 2 }}
            />
            <TextField
              label="服务电话"
              size="small"
              fullWidth
              value={formData.service_phone}
              onChange={(e) => updateForm('service_phone', e.target.value)}
              sx={{ mb: 2 }}
            />
            <TextField
              label="购买电话"
              size="small"
              fullWidth
              value={formData.sales_phone}
              onChange={(e) => updateForm('sales_phone', e.target.value)}
              sx={{ mb: 2 }}
            />
            <TextField
              label="支持邮箱"
              size="small"
              fullWidth
              value={formData.support_email}
              onChange={(e) => updateForm('support_email', e.target.value)}
              sx={{ mb: 2 }}
            />
          </Paper>
        </Grid>

        {/* 右栏：视觉定制 */}
        <Grid size={{ xs: 12, md: 6 }}>
          <Paper sx={{ p: 3, bgcolor: 'var(--glass-bg)' }}>
            <Typography variant="subtitle1" sx={{ fontWeight: 600, mb: 2 }}>
              视觉定制
            </Typography>
            <Divider sx={{ mb: 2.5 }} />

            <ColorPicker
              label="主色调 *"
              value={formData.primary_color}
              onChange={(v) => updateForm('primary_color', v)}
            />
            <ColorPicker
              label="背景色"
              value={formData.bg_color}
              onChange={(v) => updateForm('bg_color', v)}
            />
            <ColorPicker
              label="文字颜色"
              value={formData.text_color}
              onChange={(v) => updateForm('text_color', v)}
            />
            <ColorPicker
              label="图标颜色"
              value={formData.icon_color}
              onChange={(v) => updateForm('icon_color', v)}
            />

            <Divider sx={{ my: 2 }} />

            <ImageUploader
              label="平台 Logo"
              currentUrl={formData.logo_url}
              accept="image/png,image/jpeg,image/svg+xml"
              maxSize={LOGO_MAX_SIZE}
              maxSizeLabel="500KB"
              onUpload={handleLogoUpload}
              uploading={uploadingLogo}
            />
            <ImageUploader
              label="Favicon"
              currentUrl={formData.favicon_url}
              accept="image/png,image/x-icon"
              maxSize={FAVICON_MAX_SIZE}
              maxSizeLabel="100KB"
              onUpload={handleFaviconUpload}
              uploading={uploadingFavicon}
            />
          </Paper>
        </Grid>
      </Grid>

      {node}
    </Box>
  )
}