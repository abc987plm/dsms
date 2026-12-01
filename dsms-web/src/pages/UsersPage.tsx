// 用户管理：列表（分页/搜索）+ 新建/编辑/重置密码/删除
import { useCallback, useEffect, useState } from 'react'
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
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
import { Add as AddIcon, Delete as DeleteIcon, Edit as EditIcon, Key as KeyIcon, Refresh as RefreshIcon } from '@mui/icons-material'
import { roleAdminApi, userAdminApi, type RoleItem, type UserItem } from '../api'
import { bizError, fmtTime, StatusChip, useNotice } from '../components/admin-common'

export default function UsersPage() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<UserItem[]>([])
  const [roles, setRoles] = useState<RoleItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [loading, setLoading] = useState(false)

  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<UserItem | null>(null)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [email, setEmail] = useState('')
  const [roleIds, setRoleIds] = useState<number[]>([])
  const [saving, setSaving] = useState(false)

  const [resetUser, setResetUser] = useState<UserItem | null>(null)
  const [newPwd, setNewPwd] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await userAdminApi.list({ page, size, keyword })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, keyword])

  const loadRoles = useCallback(async () => {
    try {
      const resp = await roleAdminApi.list()
      if (resp.code === 'SUCCESS') setRoles(resp.data)
    } catch { /* ignore */ }
  }, [])

  useEffect(() => { void load() }, [load])
  useEffect(() => { void loadRoles() }, [loadRoles])

  const openCreate = () => {
    setEditing(null)
    setUsername(''); setPassword(''); setEmail(''); setRoleIds([])
    setOpen(true)
  }
  const openEdit = (row: UserItem) => {
    setEditing(row)
    setUsername(row.username)
    setPassword('')
    setEmail(row.email || '')
    setRoleIds([])
    setOpen(true)
  }

  const toggleRole = (id: number) =>
    setRoleIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))

  const save = async () => {
    if (editing) {
      try {
        const resp = await userAdminApi.update(editing.id, {
          email: email.trim() || undefined,
          role_ids: roleIds.length ? roleIds : undefined,
        })
        if (resp.code !== 'SUCCESS') return fail(resp.message)
        ok('用户已更新')
        setOpen(false)
        void load()
      } catch (e) {
        fail(bizError(e))
      }
      return
    }
    if (!username.trim()) return fail('请填写用户名')
    if (!password || password.length < 6) return fail('密码至少 6 位')
    setSaving(true)
    try {
      const resp = await userAdminApi.create({
        username: username.trim(),
        password,
        email: email.trim() || undefined,
        role_ids: roleIds,
      })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('用户已创建')
      setOpen(false)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  const toggleStatus = async (row: UserItem) => {
    try {
      const resp = await userAdminApi.update(row.id, { status: row.status === 1 ? 0 : 1 })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(row.status === 1 ? '用户已禁用' : '用户已启用')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  const doReset = async () => {
    if (!resetUser) return
    if (!newPwd || newPwd.length < 6) return fail('新密码至少 6 位')
    try {
      const resp = await userAdminApi.resetPassword(resetUser.id, newPwd)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(`已重置「${resetUser.username}」的密码`)
      setResetUser(null)
      setNewPwd('')
    } catch (e) {
      fail(bizError(e))
    }
  }

  const remove = async (row: UserItem) => {
    if (!window.confirm(`确定删除用户「${row.username}」？`)) return
    try {
      const resp = await userAdminApi.remove(row.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('用户已删除')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          用户管理
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {total} 个用户
          </Typography>
        </Typography>
        <TextField size="small" placeholder="搜索用户名" value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(1) }} sx={{ width: 200 }} />
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
        <Button size="small" variant="contained" startIcon={<AddIcon />} onClick={openCreate}>新建用户</Button>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>用户名</TableCell>
              <TableCell>邮箱</TableCell>
              <TableCell>角色</TableCell>
              <TableCell>状态</TableCell>
              <TableCell>最后登录</TableCell>
              <TableCell>创建时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无用户</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{r.username}</TableCell>
                  <TableCell>{r.email || '-'}</TableCell>
                  <TableCell>
                    {(r.roles || []).map((x) => (
                      <Chip key={x} size="small" label={x} sx={{ mr: 0.5, mb: 0.5 }} />
                    ))}
                    {(r.roles || []).length === 0 && <Typography component="span" variant="body2" color="text.secondary">-</Typography>}
                  </TableCell>
                  <TableCell><StatusChip status={r.status} /></TableCell>
                  <TableCell>{fmtTime(r.last_login_at)}</TableCell>
                  <TableCell>{fmtTime(r.created_at)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title={r.status === 1 ? '禁用' : '启用'}>
                      <IconButton size="small" onClick={() => void toggleStatus(r)}><EditIcon fontSize="small" sx={{ color: 'text.secondary' }} /></IconButton>
                    </Tooltip>
                    <Tooltip title="编辑">
                      <IconButton size="small" onClick={() => openEdit(r)}><EditIcon fontSize="small" /></IconButton>
                    </Tooltip>
                    <Tooltip title="重置密码">
                      <IconButton size="small" onClick={() => { setResetUser(r); setNewPwd('') }}><KeyIcon fontSize="small" /></IconButton>
                    </Tooltip>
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

      {/* 新建 / 编辑 */}
      <Dialog open={open} onClose={() => setOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{editing ? `编辑用户：${editing.username}` : '新建用户'}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gap: 2 }}>
          {!editing && (
            <>
              <TextField label="用户名 *" size="small" value={username} onChange={(e) => setUsername(e.target.value)} />
              <TextField label="初始密码 *" type="password" size="small" value={password} onChange={(e) => setPassword(e.target.value)} />
            </>
          )}
          <TextField label="邮箱" size="small" value={email} onChange={(e) => setEmail(e.target.value)} />
          <Typography variant="subtitle2" color="text.secondary">分配角色（{editing ? '编辑时需重新勾选' : '可选'}）</Typography>
          <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
            {roles.map((r) => (
              <Chip
                key={r.id}
                label={r.role_name}
                color={roleIds.includes(r.id) ? 'primary' : 'default'}
                variant={roleIds.includes(r.id) ? 'filled' : 'outlined'}
                onClick={() => toggleRole(r.id)}
              />
            ))}
            {roles.length === 0 && <Typography variant="caption" color="text.secondary">暂无角色</Typography>}
          </Box>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void save()}>{saving ? '保存中…' : '保存'}</Button>
        </DialogActions>
      </Dialog>

      {/* 重置密码 */}
      <Dialog open={!!resetUser} onClose={() => setResetUser(null)} maxWidth="xs" fullWidth>
        <DialogTitle>重置密码：{resetUser?.username}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important' }}>
          <TextField label="新密码（至少 6 位）" type="password" size="small" fullWidth value={newPwd} onChange={(e) => setNewPwd(e.target.value)} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setResetUser(null)}>取消</Button>
          <Button variant="contained" onClick={() => void doReset()}>重置</Button>
        </DialogActions>
      </Dialog>
      {node}
    </Box>
  )
}
