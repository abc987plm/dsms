// 角色权限管理：角色列表 + 权限点展示 + 创建/编辑（分配权限与数据范围）
import { useCallback, useEffect, useState } from 'react'
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormGroup,
  FormControlLabel,
  IconButton,
  Paper,
  Switch,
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
import { Add as AddIcon, Delete as DeleteIcon, Edit as EditIcon, Refresh as RefreshIcon } from '@mui/icons-material'
import { roleAdminApi, serverAdminApi, type PermissionItem, type RoleDetailResp, type RoleItem, type ServerGroup } from '../api'
import { bizError, fmtTime, useNotice } from '../components/admin-common'

const MODULE_LABEL: Record<string, string> = {
  server: '服务器', task: '任务', package: '任务包', monitor: '监控',
  user: '用户', role: '角色', audit: '审计', auth: '认证', config: '配置',
}

export default function RolesPage() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<RoleItem[]>([])
  const [perms, setPerms] = useState<PermissionItem[]>([])
  const [groups, setGroups] = useState<ServerGroup[]>([])
  const [loading, setLoading] = useState(false)

  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<RoleDetailResp | null>(null)
  const [name, setName] = useState('')
  const [desc, setDesc] = useState('')
  const [permIds, setPermIds] = useState<number[]>([])
  const [groupIds, setGroupIds] = useState<number[]>([])
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await roleAdminApi.list()
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data)
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const loadMeta = useCallback(async () => {
    try {
      const [p, g] = await Promise.all([roleAdminApi.permissions(), serverAdminApi.groups()])
      if (p.code === 'SUCCESS') setPerms(p.data)
      if (g.code === 'SUCCESS') setGroups(g.data)
    } catch { /* ignore */ }
  }, [])

  useEffect(() => { void load(); void loadMeta() }, [load, loadMeta])

  const openCreate = () => {
    setEditing(null)
    setName(''); setDesc(''); setPermIds([]); setGroupIds([])
    setOpen(true)
  }
  const openEdit = async (row: RoleItem) => {
    try {
      const resp = await roleAdminApi.detail(row.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setEditing(resp.data)
      setName(resp.data.role_name)
      setDesc(resp.data.description || '')
      setPermIds(resp.data.permission_ids || [])
      setGroupIds(resp.data.group_ids || [])
      setOpen(true)
    } catch (e) {
      fail(bizError(e))
    }
  }

  const togglePerm = (id: number) =>
    setPermIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))

  const save = async () => {
    if (!name.trim()) return fail('请填写角色名称')
    setSaving(true)
    try {
      const resp = editing
        ? await roleAdminApi.update(editing.id, { role_name: name.trim(), description: desc.trim() || undefined, permission_ids: permIds, group_ids: groupIds })
        : await roleAdminApi.create({ role_name: name.trim(), description: desc.trim() || undefined, permission_ids: permIds, group_ids: groupIds })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(editing ? '角色已更新' : '角色已创建')
      setOpen(false)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  const remove = async (row: RoleItem) => {
    if (row.is_builtin === 1) return fail('内置角色不可删除')
    if (!window.confirm(`确定删除角色「${row.role_name}」？`)) return
    try {
      const resp = await roleAdminApi.remove(row.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('角色已删除')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  const permByModule = (module: string) => perms.filter((p) => p.module === module)
  const modules = Array.from(new Set(perms.map((p) => p.module)))

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          角色权限管理
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {rows.length} 个角色
          </Typography>
        </Typography>
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
        <Button size="small" variant="contained" startIcon={<AddIcon />} onClick={openCreate}>新建角色</Button>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>角色名</TableCell>
              <TableCell>说明</TableCell>
              <TableCell>类型</TableCell>
              <TableCell>创建时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading ? (
              <TableRow><TableCell colSpan={5} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={5} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无角色</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{r.role_name}</TableCell>
                  <TableCell>{r.description || '-'}</TableCell>
                  <TableCell>
                    {r.is_builtin === 1 ? <Chip size="small" label="内置" color="info" variant="outlined" /> : <Chip size="small" label="自定义" />}
                  </TableCell>
                  <TableCell>{fmtTime(r.created_at)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title="编辑"><IconButton size="small" onClick={() => void openEdit(r)}><EditIcon fontSize="small" /></IconButton></Tooltip>
                    <Tooltip title="删除">
                      <IconButton size="small" color="error" disabled={r.is_builtin === 1} onClick={() => void remove(r)}><DeleteIcon fontSize="small" /></IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </TableContainer>

      <Dialog open={open} onClose={() => setOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>{editing ? '编辑角色' : '新建角色'}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gap: 2 }}>
          <Box sx={{ display: 'flex', gap: 2 }}>
            <TextField label="角色名称 *" size="small" value={name} onChange={(e) => setName(e.target.value)} sx={{ flex: 1 }} />
            <TextField label="说明" size="small" value={desc} onChange={(e) => setDesc(e.target.value)} sx={{ flex: 1 }} />
          </Box>
          <Typography variant="subtitle2" color="text.secondary">权限点</Typography>
          {modules.map((m) => (
            <Box key={m}>
              <Typography variant="caption" color="#A78BFA">{MODULE_LABEL[m] || m}</Typography>
              <FormGroup row>
                {permByModule(m).map((p) => (
                  <FormControlLabel
                    key={p.id}
                    control={<Switch size="small" checked={permIds.includes(p.id)} onChange={() => togglePerm(p.id)} />}
                    label={`${p.permission_key}`}
                  />
                ))}
              </FormGroup>
            </Box>
          ))}
          <Typography variant="subtitle2" color="text.secondary">数据范围（服务器分组）</Typography>
          <FormGroup row>
            {groups.length === 0 && <Typography variant="caption" color="text.secondary">暂无分组</Typography>}
            {groups.map((g) => (
              <FormControlLabel
                key={g.id}
                control={<Switch size="small" checked={groupIds.includes(g.id)} onChange={() => setGroupIds((prev) => (prev.includes(g.id) ? prev.filter((x) => x !== g.id) : [...prev, g.id]))} />}
                label={g.group_name}
              />
            ))}
          </FormGroup>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void save()}>{saving ? '保存中…' : '保存'}</Button>
        </DialogActions>
      </Dialog>
      {node}
    </Box>
  )
}
