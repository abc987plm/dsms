// 管理端共用组件：操作结果提示 + 状态徽标 + 分页封装
import { useCallback, useState } from 'react'
import { Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Snackbar, Typography } from '@mui/material'

export function useNotice() {
  const [open, setOpen] = useState(false)
  const [severity, setSeverity] = useState<'success' | 'error'>('success')
  const [message, setMessage] = useState('')

  // ok/fail 必须保持引用稳定（useCallback）：
  // 调用方常把它们放进 useCallback/useEffect 依赖（如列表加载函数），
  // 若每次渲染都是新引用，会导致「渲染→新依赖→effect 重跑→请求→setState→再渲染」的无限请求循环
  const show = useCallback((msg: string, sev: 'success' | 'error' = 'success') => {
    setMessage(msg)
    setSeverity(sev)
    setOpen(true)
  }, [])
  const ok = useCallback((msg = '操作成功') => show(msg, 'success'), [show])
  const fail = useCallback((msg: string) => show(msg || '操作失败', 'error'), [show])

  const node = (
    <Snackbar
      open={open}
      autoHideDuration={3000}
      onClose={() => setOpen(false)}
      anchorOrigin={{ vertical: 'top', horizontal: 'center' }}
    >
      <Alert severity={severity} variant="filled" onClose={() => setOpen(false)} sx={{ minWidth: 240 }}>
        {message}
      </Alert>
    </Snackbar>
  )
  return { ok, fail, node }
}

// 通用业务错误提取：后端统一 {code, message}
export function bizError(e: unknown): string {
  if (e && typeof e === 'object' && 'message' in e) {
    return String((e as { message: string }).message)
  }
  return '网络错误，请稍后重试'
}

// 批量操作结果明细对话框：配合后端 BatchOperationResult / BatchSetGroupResult，
// failures 由调用方将 id/server_id 转换为可读标识（如 主机名 (IP)）
export function BatchResultDialog({ open, onClose, title, succeeded, failed, failures }: {
  open: boolean
  onClose: () => void
  title: string
  succeeded: number
  failed: number
  failures: { key: string; error: string }[]
}) {
  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent>
        <Typography variant="body2" sx={{ mb: 1.5 }}>
          成功 <Box component="b" sx={{ color: '#34D399' }}>{succeeded}</Box> 条，失败{' '}
          <Box component="b" sx={{ color: '#F87171' }}>{failed}</Box> 条
        </Typography>
        {failed > 0 ? (
          <Box sx={{ maxHeight: 320, overflow: 'auto', display: 'grid', gap: 1 }}>
            {failures.map((f, i) => (
              <Box key={i} sx={{ py: 0.8, px: 1.5, borderRadius: 1, bgcolor: 'var(--glass-bg)', border: '1px solid var(--hairline)', fontSize: 13 }}>
                <Box sx={{ fontWeight: 600 }}>{f.key}</Box>
                <Box sx={{ color: '#F87171', fontSize: 12 }}>{f.error}</Box>
              </Box>
            ))}
          </Box>
        ) : null}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>关闭</Button>
      </DialogActions>
    </Dialog>
  )
}

// status 语义随实体不同：任务 0禁用/1启用/2暂停；服务器/用户 仅 0禁用/1启用
export function StatusChip({ status }: { status: number | undefined }) {
  if (status === 1) return <Chip size="small" color="success" variant="outlined" label="启用" />
  if (status === 2) return <Chip size="small" color="warning" variant="outlined" label="暂停" />
  return <Chip size="small" color="error" variant="outlined" label="禁用" />
}

export function OnlineChip({ online }: { online?: boolean }) {
  return online === undefined ? (
    <Chip size="small" label="未知" />
  ) : online ? (
    <Chip size="small" color="success" variant="outlined" label="在线" />
  ) : (
    <Chip size="small" color="default" variant="outlined" label="离线" />
  )
}

export function fmtSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GB`
}

export function fmtTime(ts?: string): string {
  if (!ts) return '-'
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return ts
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
