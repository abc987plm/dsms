// 任务包管理：列表（分页/搜索/来源过滤）+ 上传（表单+文件）+ 删除
import { useCallback, useEffect, useState } from 'react'
import {
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  MenuItem,
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TablePagination,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { CloudUpload as UploadIcon, Delete as DeleteIcon, Refresh as RefreshIcon } from '@mui/icons-material'
import { packageAdminApi, type TaskPackageItem } from '../api'
import { bizError, fmtSize, fmtTime, useNotice } from '../components/admin-common'

export default function PackagesPage() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<TaskPackageItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [source, setSource] = useState('')
  const [loading, setLoading] = useState(false)

  const [uploadOpen, setUploadOpen] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [pkgName, setPkgName] = useState('')
  const [version, setVersion] = useState('')
  const [osArch, setOsArch] = useState('linux-amd64')
  const [desc, setDesc] = useState('')
  const [file, setFile] = useState<File | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await packageAdminApi.list({ page, size, keyword, source })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, keyword, source])

  useEffect(() => { void load() }, [load])

  const upload = async () => {
    if (!pkgName.trim()) return fail('请填写包名称')
    if (!version.trim()) return fail('请填写版本号')
    if (!file) return fail('请选择要上传的二进制文件')
    setUploading(true)
    try {
      const resp = await packageAdminApi.upload(
        { package_name: pkgName.trim(), version: version.trim(), os_arch: osArch, description: desc.trim() || undefined },
        file,
      )
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('任务包上传成功')
      setUploadOpen(false)
      setPkgName(''); setVersion(''); setDesc(''); setFile(null)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setUploading(false)
    }
  }

  const remove = async (row: TaskPackageItem) => {
    if (!window.confirm(`确定删除任务包「${row.package_name} v${row.version}」？\n被任务引用的包不可删除。`)) return
    try {
      const resp = await packageAdminApi.remove(row.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('任务包已删除')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          任务包管理
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {total} 个包
          </Typography>
        </Typography>
        <TextField size="small" placeholder="搜索包名 / 版本" value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(1) }} sx={{ width: 200 }} />
        <TextField select size="small" value={source} onChange={(e) => { setSource(e.target.value); setPage(1) }} sx={{ width: 120 }}>
          <MenuItem value="">全部来源</MenuItem>
          <MenuItem value="builtin">内置</MenuItem>
          <MenuItem value="external">外部</MenuItem>
        </TextField>
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
        <Button size="small" variant="contained" startIcon={<UploadIcon />} onClick={() => setUploadOpen(true)}>上传任务包</Button>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>包名</TableCell>
              <TableCell>版本</TableCell>
              <TableCell>架构</TableCell>
              <TableCell>来源</TableCell>
              <TableCell>大小</TableCell>
              <TableCell>SHA-256</TableCell>
              <TableCell>引用任务数</TableCell>
              <TableCell>上传时间</TableCell>
              <TableCell>备注</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无任务包</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{r.package_name}</TableCell>
                  <TableCell>v{r.version}</TableCell>
                  <TableCell>{r.os_arch}</TableCell>
                  <TableCell>
                    {r.source === 'builtin' ? (
                      <Typography component="span" color="#A78BFA" variant="body2">内置</Typography>
                    ) : (
                      <Typography component="span" color="text.secondary" variant="body2">外部</Typography>
                    )}
                  </TableCell>
                  <TableCell>{fmtSize(r.file_size)}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 11, maxWidth: 160, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {r.sha256 ? r.sha256.slice(0, 16) + '…' : '-'}
                  </TableCell>
                  <TableCell>{r.task_refs ?? '-'}</TableCell>
                  <TableCell>{fmtTime(r.uploaded_at)}</TableCell>
                  <TableCell sx={{ maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {r.description || '-'}
                  </TableCell>
                  <TableCell align="right">
                    <Tooltip title="删除">
                      <IconButton size="small" color="error" onClick={() => void remove(r)}><DeleteIcon fontSize="small" /></IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        component="div" count={total} page={page - 1} rowsPerPage={size}
        onPageChange={(_, p) => setPage(p + 1)}
        onRowsPerPageChange={(e) => { setSize(Number(e.target.value)); setPage(1) }}
        rowsPerPageOptions={[10, 20, 50]}
      />

      <Dialog open={uploadOpen} onClose={() => setUploadOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>上传任务包</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gap: 2 }}>
          <TextField label="包名称 *" size="small" value={pkgName} onChange={(e) => setPkgName(e.target.value)} />
          <Box sx={{ display: 'flex', gap: 2 }}>
            <TextField label="版本号 *" size="small" value={version} onChange={(e) => setVersion(e.target.value)} sx={{ flex: 1 }} />
            <TextField select label="架构 *" size="small" value={osArch} onChange={(e) => setOsArch(e.target.value)} sx={{ flex: 1 }}>
              <MenuItem value="linux-amd64">linux-amd64</MenuItem>
              <MenuItem value="linux-arm64">linux-arm64</MenuItem>
              <MenuItem value="windows-amd64">windows-amd64</MenuItem>
            </TextField>
          </Box>
          <TextField label="备注" size="small" multiline rows={2} value={desc} onChange={(e) => setDesc(e.target.value)} />
          <Button variant="outlined" component="label" sx={{ borderStyle: 'dashed', py: 2 }}>
            {file ? `已选择：${file.name}（${fmtSize(file.size)}）` : '点击选择二进制文件 *'}
            <input type="file" hidden onChange={(e) => setFile(e.target.files?.[0] || null)} />
          </Button>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setUploadOpen(false)}>取消</Button>
          <Button variant="contained" disabled={uploading} startIcon={<UploadIcon />} onClick={() => void upload()}>
            {uploading ? '上传中…' : '上传'}
          </Button>
        </DialogActions>
      </Dialog>
      {node}
    </Box>
  )
}
