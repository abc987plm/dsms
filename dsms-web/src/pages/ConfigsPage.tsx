// 系统配置：配置项列表 + 编辑（config_value / description）
import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useLocation } from 'react-router-dom'
import {
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  Paper,
  Tab,
  Tabs,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { Edit as EditIcon, Refresh as RefreshIcon } from '@mui/icons-material'
import { configAdminApi, type ConfigItem } from '../api'
import { bizError, fmtTime, useNotice } from '../components/admin-common'

export default function ConfigsPage() {
  const navigate = useNavigate()
  const location = useLocation()
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<ConfigItem[]>([])
  const [loading, setLoading] = useState(false)
  const [editing, setEditing] = useState<ConfigItem | null>(null)
  const [value, setValue] = useState('')
  const [desc, setDesc] = useState('')
  const [saving, setSaving] = useState(false)

  // Tab 索引
  const currentTab = location.pathname === '/admin/configs/branding' ? 1 : 0

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await configAdminApi.list()
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data)
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { void load() }, [load])

  const openEdit = (row: ConfigItem) => {
    setEditing(row)
    setValue(row.config_value || '')
    setDesc(row.description || '')
  }

  const save = async () => {
    if (!editing) return
    setSaving(true)
    try {
      const resp = await configAdminApi.update(editing.config_key, value)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('配置已更新')
      setEditing(null)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2 }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          系统配置
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {rows.length} 项
          </Typography>
        </Typography>
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
      </Box>

      <Tabs
        value={currentTab}
        onChange={(_e, v) => {
          if (v === 0) navigate('/admin/configs')
          else if (v === 1) navigate('/admin/configs/branding')
        }}
        sx={{ mb: 2, borderBottom: '1px solid', borderColor: 'divider' }}
      >
        <Tab label="键值对配置" />
        <Tab label="品牌定制" />
      </Tabs>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>配置键</TableCell>
              <TableCell>配置值</TableCell>
              <TableCell>说明</TableCell>
              <TableCell>更新时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading ? (
              <TableRow><TableCell colSpan={5} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={5} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无配置</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.config_key} hover>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 12, fontWeight: 600 }}>{r.config_key}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 12, maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {r.config_value || '-'}
                  </TableCell>
                  <TableCell>{r.description || '-'}</TableCell>
                  <TableCell>{fmtTime(r.updated_at)}</TableCell>
                  <TableCell align="right">
                    <Tooltip title="编辑">
                      <IconButton size="small" onClick={() => openEdit(r)}><EditIcon fontSize="small" /></IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </TableContainer>

      <Dialog open={!!editing} onClose={() => setEditing(null)} maxWidth="sm" fullWidth>
        <DialogTitle>编辑配置：{editing?.config_key}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gap: 2 }}>
          <TextField label="配置值" size="small" value={value} onChange={(e) => setValue(e.target.value)} />
          <TextField label="说明" size="small" multiline rows={2} value={desc} onChange={(e) => setDesc(e.target.value)} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEditing(null)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void save()}>{saving ? '保存中…' : '保存'}</Button>
        </DialogActions>
      </Dialog>
      {node}
    </Box>
  )
}
