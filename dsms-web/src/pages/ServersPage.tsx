// 服务器管理：已注册服务器列表（分页/搜索/状态/分组过滤）+ 注册审批（F2）+ 分组管理
import { Fragment, useCallback, useEffect, useState } from 'react'
import {
  Box,
  Button,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  MenuItem,
  Paper,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TablePagination,
  TableRow,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import {
  Add as AddIcon,
  Block as BlockIcon,
  Check as CheckIcon,
  Close as CloseIcon,
  Delete as DeleteIcon,
  DriveFileMoveOutlined as MoveGroupIcon,
  Edit as EditIcon,
  Groups as GroupsIcon,
  PlayArrow as PlayArrowIcon,
  Refresh as RefreshIcon,
} from '@mui/icons-material'
import {
  authAdminApi,
  serverAdminApi,
  type AuthRequestItem,
  type BatchOperationResult,
  type CreateServerPayload,
  type ManagedServer,
  type ServerGroup,
} from '../api'
import { bizError, fmtTime, BatchResultDialog, OnlineChip, StatusChip, useNotice } from '../components/admin-common'

interface ServerForm {
  hostname: string
  ip: string
  mac: string
  os_info: string
  arch: string
  cpu_cores: string
  mem_total_mb: string
  disk_total_gb: string
  description: string
  group_id: string
}

const emptyForm: ServerForm = {
  hostname: '', 
  ip: '', mac: '', os_info: '', arch: '',
  cpu_cores: '', mem_total_mb: '', disk_total_gb: '', description: '', group_id: '',
}

export default function ServersPage() {
  const { ok, fail, node } = useNotice()
  const [tab, setTab] = useState(0)
  const [rows, setRows] = useState<ManagedServer[]>([])
  const [groups, setGroups] = useState<ServerGroup[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState('')
  const [groupID, setGroupID] = useState('')
  const [loading, setLoading] = useState(false)

  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<ManagedServer | null>(null)
  const [form, setForm] = useState<ServerForm>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [groupOpen, setGroupOpen] = useState(false)

  // 批量移动分组（group_id=0 表示移出分组）
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [groupBatchOpen, setGroupBatchOpen] = useState(false)
  const [groupBatchBusy, setGroupBatchBusy] = useState(false)
  const [groupBatchTarget, setGroupBatchTarget] = useState('')
  const [groupBatchResult, setGroupBatchResult] = useState<{ succeeded: number; failed: number; failures: { key: string; error: string }[] } | null>(null)

  // 筛选条件变化后清空选择，避免勾选集合与列表视图脱节
  useEffect(() => { setSelected(new Set()) }, [page, size, keyword, status, groupID])

  const toggleRow = (sid: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(sid)) next.delete(sid)
      else next.add(sid)
      return next
    })
  }
  const allChecked = rows.length > 0 && rows.every((r) => selected.has(r.server_id))
  const toggleAll = () => {
    setSelected(allChecked ? new Set() : new Set(rows.map((r) => r.server_id)))
  }
  const labelOfServer = (sid: string) => {
    const r = rows.find((x) => x.server_id === sid)
    return r ? `${r.hostname} (${r.ip || r.server_id})` : sid
  }

  const doGroupBatch = async () => {
    if (!groupBatchTarget) return fail('请选择目标分组')
    setGroupBatchBusy(true)
    try {
      const resp = await serverAdminApi.setGroupBatch([...selected], Number(groupBatchTarget))
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      const { succeeded, failed, errors } = resp.data
      if (failed > 0) {
        setGroupBatchResult({ succeeded, failed, failures: (errors || []).map((e) => ({ key: labelOfServer(e.server_id), error: e.error })) })
      } else {
        ok(`批量移动分组完成：${succeeded} 台`)
      }
      setSelected(new Set())
      setGroupBatchOpen(false)
      setGroupBatchTarget('')
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setGroupBatchBusy(false)
    }
  }

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await serverAdminApi.list({ page, size, keyword, status, group_id: groupID })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, keyword, status, groupID])

  const loadGroups = useCallback(async () => {
    try {
      const resp = await serverAdminApi.groups()
      if (resp.code === 'SUCCESS') setGroups(resp.data)
    } catch { /* 分组加载失败不阻塞列表 */ }
  }, [])

  useEffect(() => { void load() }, [load])
  useEffect(() => { void loadGroups() }, [loadGroups])

  const openCreate = () => {
    setEditing(null)
    setForm(emptyForm)
    setOpen(true)
  }
  const openEdit = (row: ManagedServer) => {
    setEditing(row)
    setForm({
      hostname: row.hostname || '',
      ip: row.ip || '',
      mac: row.mac || '',
      os_info: row.os_info || '',
      arch: row.arch || '',
      cpu_cores: row.cpu_cores !== undefined ? String(row.cpu_cores) : '',
      mem_total_mb: row.mem_total_mb !== undefined ? String(row.mem_total_mb) : '',
      disk_total_gb: row.disk_total_gb !== undefined ? String(row.disk_total_gb) : '',
      description: row.description || '',
      group_id: row.group_id !== undefined ? String(row.group_id) : '',
    })
    setOpen(true)
  }

  const save = async () => {
    if (!form.ip.trim()) return fail('请填写IP地址')
    setSaving(true)
    try {
      if (editing) {
        // 编辑模式：硬件信息（IP/OS/架构/CPU/内存/磁盘）不可通过编辑接口修改，
        // 前端已禁用 + 后端校验值是否被篡改，payload 中不提交硬件字段。
        const resp = await serverAdminApi.update(editing.server_id, {
          hostname: form.hostname.trim() || undefined,
          ip: form.ip.trim() || undefined,
          mac: form.mac.trim() || undefined,
          description: form.description.trim() || undefined,
          group_id: form.group_id ? Number(form.group_id) : undefined,
        })
        if (resp.code !== 'SUCCESS') return fail(resp.message)
      } else {
        // 新增模式：允许填写全部字段（硬件字段以客户端注册为准）
        const payload: CreateServerPayload = {
          hostname: form.hostname.trim() || undefined,
          ip: form.ip.trim() || undefined,
          mac: form.mac.trim() || undefined,
          os_info: form.os_info.trim() || undefined,
          arch: form.arch.trim() || undefined,
          cpu_cores: form.cpu_cores ? Number(form.cpu_cores) : undefined,
          mem_total_mb: form.mem_total_mb ? Number(form.mem_total_mb) : undefined,
          disk_total_gb: form.disk_total_gb ? Number(form.disk_total_gb) : undefined,
          description: form.description.trim() || undefined,
          group_id: form.group_id ? Number(form.group_id) : undefined,
        }
        const resp = await serverAdminApi.create(payload)
        if (resp.code !== 'SUCCESS') return fail(resp.message)
      }
      ok(editing ? '服务器已更新' : '服务器已添加')
      setOpen(false)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  const toggleStatus = async (row: ManagedServer) => {
    try {
      const resp = await serverAdminApi.update(row.server_id, { status: row.status === 1 ? 0 : 1 })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(row.status === 1 ? '已禁用' : '已启用')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  const remove = async (row: ManagedServer) => {
    if (!window.confirm(`确定删除服务器「${row.ip}」(${row.server_id})？\n删除后需重新注册审批。`)) return
    try {
      const resp = await serverAdminApi.remove(row.server_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('服务器已删除')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', mb: 1, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: 'auto', fontWeight: 600 }}>
          服务器管理
        </Typography>
        <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ minHeight: 40, '& .MuiTab-root': { minHeight: 40, py: 0.5 } }}>
          <Tab label="已注册服务器" />
          <Tab label="注册审批" />
        </Tabs>
      </Box>

      {tab === 0 ? (
        <Fragment>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
            <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto' }}>
              共 {total} 台
            </Typography>
            <TextField
              size="small" placeholder="搜索主机名 / IP" value={keyword}
              onChange={(e) => { setKeyword(e.target.value); setPage(1) }}
              sx={{ width: 220 }}
            />
            <TextField select size="small" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1) }} sx={{ width: 110 }}>
              <MenuItem value="">全部状态</MenuItem>
              <MenuItem value="1">启用</MenuItem>
              <MenuItem value="0">禁用</MenuItem>
            </TextField>
            <TextField select size="small" value={groupID} onChange={(e) => { setGroupID(e.target.value); setPage(1) }} sx={{ width: 130 }}>
              <MenuItem value="">全部分组</MenuItem>
              {groups.map((g) => (
                <MenuItem key={g.id} value={String(g.id)}>{g.group_name}</MenuItem>
              ))}
            </TextField>
            <Tooltip title="刷新">
              <IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton>
            </Tooltip>
            <Tooltip title="分组管理">
              <IconButton size="small" onClick={() => setGroupOpen(true)}><GroupsIcon fontSize="small" /></IconButton>
            </Tooltip>
            {selected.size > 0 ? (
              <Button
                size="small" variant="outlined" startIcon={<MoveGroupIcon />}
                onClick={() => setGroupBatchOpen(true)}
              >
                移动分组 ({selected.size})
              </Button>
            ) : null}
            <Button size="small" variant="contained" startIcon={<AddIcon />} onClick={openCreate}>
              新增服务器
            </Button>
          </Box>

          <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell padding="checkbox">
                    <Checkbox
                      size="small" color="primary"
                      checked={allChecked}
                      indeterminate={!allChecked && rows.some((r) => selected.has(r.server_id))}
                      onChange={toggleAll}
                    />
                  </TableCell>
                  <TableCell>主机名</TableCell>
                  <TableCell>Server ID</TableCell>
                  <TableCell>IP</TableCell>
                  <TableCell>分组</TableCell>
                  <TableCell>状态</TableCell>
                  <TableCell>在线</TableCell>
                  <TableCell>绑定任务</TableCell>
                  <TableCell>最后心跳</TableCell>
                  <TableCell align="right">操作</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {loading && rows.length === 0 ? (
                  <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
                ) : rows.length === 0 ? (
                  <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无服务器</TableCell></TableRow>
                ) : (
                  rows.map((r) => (
                    <TableRow key={r.server_id} hover>
                      <TableCell padding="checkbox">
                        <Checkbox
                          size="small" color="primary"
                          checked={selected.has(r.server_id)}
                          onChange={() => toggleRow(r.server_id)}
                        />
                      </TableCell>
                      <TableCell sx={{ fontWeight: 600 }}>{r.hostname}</TableCell>
                      <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{r.server_id}</TableCell>
                      <TableCell>{r.ip || '-'}</TableCell>
                      <TableCell>{groups.find((g) => g.id === r.group_id)?.group_name || '-'}</TableCell>
                      <TableCell><StatusChip status={r.status} /></TableCell>
                      <TableCell><OnlineChip online={r.online} /></TableCell>
                      <TableCell>{r.task_name || '-'}</TableCell>
                      <TableCell>{fmtTime(r.last_heartbeat_at)}</TableCell>
                      <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                        <Tooltip title={r.status === 1 ? '禁用' : '启用'}>
                          <IconButton size="small" onClick={() => void toggleStatus(r)}>
                            {r.status === 1
                              ? <BlockIcon fontSize="small" sx={{ color: '#F87171' }} />
                              : <PlayArrowIcon fontSize="small" sx={{ color: '#34D399' }} />}
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="编辑">
                          <IconButton size="small" onClick={() => openEdit(r)}>
                            <EditIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="删除">
                          <IconButton size="small" color="error" onClick={() => void remove(r)}>
                            <DeleteIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </TableContainer>
          <TablePagination
            component="div"
            count={total}
            page={page - 1}
            rowsPerPage={size}
            onPageChange={(_, p) => setPage(p + 1)}
            onRowsPerPageChange={(e) => { setSize(Number(e.target.value)); setPage(1) }}
            rowsPerPageOptions={[10, 20, 50]}
          />

          <Dialog open={open} onClose={() => setOpen(false)} maxWidth="sm" fullWidth>
            <DialogTitle>{editing ? '编辑服务器' : '新增服务器'}</DialogTitle>
            {editing ? (
              <DialogContent sx={{ pb: 0 }}>
                <Typography variant="caption" color="text.secondary">
                  硬件信息（OS / 架构 / IP / CPU / 内存 / 磁盘）由客户端注册上报，不可通过编辑修改。
                </Typography>
              </DialogContent>
            ) : null}
            <DialogContent sx={{ pt: '16px !important', display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 2 }}>
              <TextField label="主机名 *" size="small" value={form.hostname} onChange={(e) => setForm({ ...form, hostname: e.target.value })} />
              <TextField
                label="IP" size="small" value={form.ip} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, ip: e.target.value })}
              />
              <TextField label="MAC" size="small" value={form.mac} onChange={(e) => setForm({ ...form, mac: e.target.value })} />
              <TextField
                label="操作系统" size="small" value={form.os_info} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, os_info: e.target.value })}
              />
              <TextField
                label="架构" size="small" value={form.arch} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, arch: e.target.value })}
              />
              <TextField
                label="CPU 核数" type="number" size="small" value={form.cpu_cores} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, cpu_cores: e.target.value })}
              />
              <TextField
                label="内存 (MB)" type="number" size="small" value={form.mem_total_mb} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, mem_total_mb: e.target.value })}
              />
              <TextField
                label="磁盘 (GB)" type="number" size="small" value={form.disk_total_gb} disabled={!!editing}
                helperText={editing ? '只读：客户端上报' : ''}
                onChange={(e) => setForm({ ...form, disk_total_gb: e.target.value })}
              />
              <TextField
                select label="分组" size="small" value={form.group_id}
                onChange={(e) => setForm({ ...form, group_id: e.target.value })}
                sx={{ gridColumn: '1 / 3' }}
              >
                <MenuItem value="">未分组</MenuItem>
                {groups.map((g) => (
                  <MenuItem key={g.id} value={String(g.id)}>{g.group_name}</MenuItem>
                ))}
              </TextField>
              <TextField
                label="备注" size="small" multiline rows={2} value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                sx={{ gridColumn: '1 / 3' }}
              />
            </DialogContent>
            <DialogActions>
              <Button onClick={() => setOpen(false)}>取消</Button>
              <Button variant="contained" disabled={saving} onClick={() => void save()}>
                {saving ? '保存中…' : '保存'}
              </Button>
            </DialogActions>
          </Dialog>

          <Dialog open={groupBatchOpen} onClose={() => setGroupBatchOpen(false)} maxWidth="xs" fullWidth>
            <DialogTitle>批量移动分组</DialogTitle>
            <DialogContent sx={{ pt: '16px !important' }}>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
                将选中的 {selected.size} 台服务器移动到指定分组。
              </Typography>
              <TextField
                select fullWidth size="small" label="目标分组"
                value={groupBatchTarget}
                onChange={(e) => setGroupBatchTarget(e.target.value)}
              >
                <MenuItem value="0">未分组（移出分组）</MenuItem>
                {groups.map((g) => (
                  <MenuItem key={g.id} value={String(g.id)}>{g.group_name}</MenuItem>
                ))}
              </TextField>
            </DialogContent>
            <DialogActions>
              <Button onClick={() => setGroupBatchOpen(false)}>取消</Button>
              <Button variant="contained" disabled={groupBatchBusy} onClick={() => void doGroupBatch()}>
                {groupBatchBusy ? '移动中…' : '确认移动'}
              </Button>
            </DialogActions>
          </Dialog>

          <BatchResultDialog
            open={!!groupBatchResult}
            onClose={() => setGroupBatchResult(null)}
            title="批量移动分组结果"
            succeeded={groupBatchResult?.succeeded ?? 0}
            failed={groupBatchResult?.failed ?? 0}
            failures={groupBatchResult?.failures ?? []}
          />
        </Fragment>
      ) : (
        <ServerApprovalTab />
      )}

      <GroupDialog open={groupOpen} onClose={() => setGroupOpen(false)} groups={groups} onChanged={() => { void loadGroups(); void load() }} />
      {node}
    </Box>
  )
}

// ========== 注册审批（F2.2 未认证列表 / F2.3 审批操作，含批量） ==========
function ServerApprovalTab() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<AuthRequestItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [status, setStatus] = useState('pending')
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)

  // 批量审批：仅 pending 行可选；rejecting 泛化为 ids+label，单条/批量共用驳回对话框
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [rejecting, setRejecting] = useState<{ ids: number[]; label: string } | null>(null)
  const [reason, setReason] = useState('')
  const [batchResult, setBatchResult] = useState<{ succeeded: number; failed: number; failures: { key: string; error: string }[] } | null>(null)

  // 筛选/翻页变化后清空选择，避免勾选集合与列表视图脱节
  useEffect(() => { setSelected(new Set()) }, [page, size, status])

  const pendingRows = rows.filter((r) => r.status === 'pending')
  const allChecked = pendingRows.length > 0 && pendingRows.every((r) => selected.has(r.id))
  const toggleRow = (id: number) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }
  const toggleAll = () => {
    setSelected(allChecked ? new Set() : new Set(pendingRows.map((r) => r.id)))
  }
  const labelOf = (id: number) => {
    const r = rows.find((x) => x.id === id)
    return r ? `${r.hostname} (${r.ip || r.register_id})` : `#${id}`
  }

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await authAdminApi.approvals({ page, size, status })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
  }, [page, size, status, fail])

  useEffect(() => { void load() }, [load])

  const showBatchResult = (title: string, data: BatchOperationResult) => {
    if (data.failed > 0) {
      setBatchResult({ succeeded: data.succeeded, failed: data.failed, failures: (data.errors || []).map((e) => ({ key: labelOf(e.id), error: e.error })) })
    } else {
      ok(`${title}：${data.succeeded} 条`)
    }
  }

  const unselect = (id: number) => {
    setSelected((prev) => {
      const next = new Set(prev)
      next.delete(id)
      return next
    })
  }

  const approve = async (row: AuthRequestItem) => {
    if (!window.confirm(`审批通过「${row.ip}」(${row.register_id})？\n将生成 ServerID 并纳入服务器管理。`)) return
    setBusy(true)
    try {
      const resp = await authAdminApi.approve(row.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(`已通过：${row.ip} → ${resp.data.server_id}`)
      unselect(row.id)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setBusy(false)
    }
  }

  const approveBatch = async () => {
    const ids = [...selected]
    if (!window.confirm(`批量通过 ${ids.length} 条注册申请？\n将逐条生成 ServerID 并纳入服务器管理。`)) return
    setBusy(true)
    try {
      const resp = await authAdminApi.approveBatch(ids)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      showBatchResult('批量通过完成', resp.data)
      setSelected(new Set())
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setBusy(false)
    }
  }

  const doReject = async () => {
    if (!rejecting) return
    setBusy(true)
    try {
      if (rejecting.ids.length === 1) {
        const resp = await authAdminApi.reject(rejecting.ids[0], reason.trim())
        if (resp.code !== 'SUCCESS') return fail(resp.message)
        ok('已驳回注册请求')
        unselect(rejecting.ids[0])
      } else {
        const resp = await authAdminApi.rejectBatch(rejecting.ids, reason.trim())
        if (resp.code !== 'SUCCESS') return fail(resp.message)
        showBatchResult('批量驳回完成', resp.data)
        setSelected(new Set())
      }
      setRejecting(null)
      setReason('')
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setBusy(false)
    }
  }

  const revoke = async (row: AuthRequestItem) => {
    if (!row.server_id) return
    if (!window.confirm(`吊销服务器「${row.ip}」(${row.server_id})的认证？\n客户端将无法再拉取任务。`)) return
    setBusy(true)
    try {
      const resp = await authAdminApi.revoke(row.server_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('服务器认证已吊销')
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setBusy(false)
    }
  }

  const spec = (r: AuthRequestItem): string => {
    const parts: string[] = []
    if (r.cpu_cores !== undefined) parts.push(`${r.cpu_cores} 核`)
    if (r.mem_total_mb !== undefined) parts.push(`${r.mem_total_mb} MB`)
    if (r.disk_total_gb !== undefined) parts.push(`${r.disk_total_gb} GB`)
    return parts.length ? parts.join(' / ') : '-'
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto' }}>
          共 {total} 条注册申请{selected.size > 0 ? `，已选 ${selected.size} 条` : ''}
        </Typography>
        {selected.size > 0 ? (
          <Fragment>
            <Button size="small" variant="outlined" color="success" disabled={busy} onClick={() => void approveBatch()}>
              批量通过 ({selected.size})
            </Button>
            <Button
              size="small" variant="outlined" color="error" disabled={busy}
              onClick={() => { setRejecting({ ids: [...selected], label: `${selected.size} 条注册申请` }); setReason('') }}
            >
              批量驳回 ({selected.size})
            </Button>
          </Fragment>
        ) : null}
        <TextField
          select size="small" value={status}
          onChange={(e) => { setStatus(e.target.value); setPage(1) }}
          sx={{ width: 130 }}
        >
          <MenuItem value="pending">待审批</MenuItem>
          <MenuItem value="approved">已通过</MenuItem>
          <MenuItem value="rejected">已驳回</MenuItem>
          <MenuItem value="">全部状态</MenuItem>
        </TextField>
        <Tooltip title="刷新">
          <IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton>
        </Tooltip>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell padding="checkbox">
                <Checkbox
                  size="small" color="primary"
                  checked={allChecked}
                  indeterminate={!allChecked && pendingRows.some((r) => selected.has(r.id))}
                  onChange={toggleAll}
                />
              </TableCell>
              <TableCell>主机名</TableCell>
              <TableCell>注册 ID</TableCell>
              <TableCell>IP / MAC</TableCell>
              <TableCell>系统 / 架构</TableCell>
              <TableCell>配置</TableCell>
              <TableCell>客户端版本</TableCell>
              <TableCell>状态</TableCell>
              <TableCell>注册时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无注册申请</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell padding="checkbox">
                    <Checkbox
                      size="small" color="primary"
                      disabled={r.status !== 'pending'}
                      checked={selected.has(r.id)}
                      onChange={() => toggleRow(r.id)}
                    />
                  </TableCell>
                  <TableCell sx={{ fontWeight: 600 }}>{r.hostname}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{r.register_id}</TableCell>
                  <TableCell>
                    {r.ip || '-'}
                    {r.mac ? <Box component="span" sx={{ display: 'block', fontSize: 12, color: 'text.secondary' }}>{r.mac}</Box> : null}
                  </TableCell>
                  <TableCell>
                    {r.os_info || '-'}
                    {r.arch ? <Box component="span" sx={{ display: 'block', fontSize: 12, color: 'text.secondary' }}>{r.arch}</Box> : null}
                  </TableCell>
                  <TableCell sx={{ fontSize: 12 }}>{spec(r)}</TableCell>
                  <TableCell>{r.client_version || '-'}</TableCell>
                  <TableCell><ApproveStatusChip status={r.status} /></TableCell>
                  <TableCell>{fmtTime(r.created_at)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    {r.status === 'pending' ? (
                      <Fragment>
                        <Tooltip title="审批通过">
                          <IconButton size="small" color="success" disabled={busy} onClick={() => void approve(r)}>
                            <CheckIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="驳回">
                          <IconButton size="small" color="error" disabled={busy} onClick={() => { setRejecting({ ids: [r.id], label: `${r.hostname} (${r.register_id})` }); setReason('') }}>
                            <CloseIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </Fragment>
                    ) : r.status === 'approved' && r.server_id ? (
                      <Tooltip title="吊销认证">
                        <IconButton size="small" color="warning" disabled={busy} onClick={() => void revoke(r)}>
                          <DeleteIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    ) : (
                      <Typography variant="caption" color="text.secondary">
                        {r.status === 'rejected' ? (r.reject_reason || '已驳回') : '-'}
                      </Typography>
                    )}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        component="div"
        count={total}
        page={page - 1}
        rowsPerPage={size}
        onPageChange={(_, p) => setPage(p + 1)}
        onRowsPerPageChange={(e) => { setSize(Number(e.target.value)); setPage(1) }}
        rowsPerPageOptions={[10, 20, 50]}
      />

      <Dialog open={!!rejecting} onClose={() => setRejecting(null)} maxWidth="xs" fullWidth>
        <DialogTitle>驳回注册申请</DialogTitle>
        <DialogContent sx={{ pt: '16px !important' }}>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
            {rejecting?.ids.length === 1
              ? <>将驳回「{rejecting?.label}」的注册请求。</>
              : <>将驳回 {rejecting?.ids.length ?? 0} 条注册申请（{rejecting?.label}）。</>}
          </Typography>
          <TextField
            size="small" label="驳回原因（可选）" fullWidth multiline rows={2}
            value={reason} onChange={(e) => setReason(e.target.value)}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRejecting(null)}>取消</Button>
          <Button variant="contained" color="error" disabled={busy} onClick={() => void doReject()}>
            {busy ? '提交中…' : '确认驳回'}
          </Button>
        </DialogActions>
      </Dialog>

      <BatchResultDialog
        open={!!batchResult}
        onClose={() => setBatchResult(null)}
        title="批量审批结果"
        succeeded={batchResult?.succeeded ?? 0}
        failed={batchResult?.failed ?? 0}
        failures={batchResult?.failures ?? []}
      />
      {node}
    </Box>
  )
}

function ApproveStatusChip({ status }: { status: string }) {
  if (status === 'approved') return <Chip size="small" color="success" variant="outlined" label="已通过" />
  if (status === 'rejected') return <Chip size="small" color="error" variant="outlined" label="已驳回" />
  if (status === 'expired') return <Chip size="small" color="default" variant="outlined" label="已过期" />
  return <Chip size="small" color="warning" variant="outlined" label="待审批" />
}

// ========== 分组管理 ==========
function GroupDialog({ open, onClose, groups, onChanged }: {
  open: boolean
  onClose: () => void
  groups: ServerGroup[]
  onChanged: () => void
}) {
  const { ok, fail, node } = useNotice()
  const [name, setName] = useState('')
  const [desc, setDesc] = useState('')

  const create = async () => {
    if (!name.trim()) return fail('请填写分组名称')
    try {
      const resp = await serverAdminApi.createGroup({ group_name: name.trim(), description: desc.trim() || undefined })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('分组已创建')
      setName('')
      setDesc('')
      onChanged()
    } catch (e) {
      fail(bizError(e))
    }
  }

  const remove = async (g: ServerGroup) => {
    if (!window.confirm(`确定删除分组「${g.group_name}」？组内服务器将变为未分组。`)) return
    try {
      const resp = await serverAdminApi.deleteGroup(g.id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('分组已删除')
      onChanged()
    } catch (e) {
      fail(bizError(e))
    }
  }

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>服务器分组管理</DialogTitle>
      <DialogContent>
        <Box sx={{ display: 'flex', gap: 1, mb: 2 }}>
          <TextField size="small" label="分组名称" value={name} onChange={(e) => setName(e.target.value)} sx={{ flex: 1 }} />
          <TextField size="small" label="备注" value={desc} onChange={(e) => setDesc(e.target.value)} sx={{ flex: 1 }} />
          <Button variant="contained" onClick={() => void create()}>新增</Button>
        </Box>
        {groups.length === 0 ? (
          <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>暂无分组</Typography>
        ) : (
          groups.map((g) => (
            <Box key={g.id} sx={{ display: 'flex', alignItems: 'center', py: 0.8, borderBottom: '1px solid rgba(148,163,184,0.1)' }}>
              <Box sx={{ flex: 1 }}>
                <Typography variant="body2" sx={{ fontWeight: 600 }}>{g.group_name}</Typography>
                <Typography variant="caption" color="text.secondary">{g.description || '-'}</Typography>
              </Box>
              <IconButton size="small" color="error" onClick={() => void remove(g)}><DeleteIcon fontSize="small" /></IconButton>
            </Box>
          ))
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>关闭</Button>
      </DialogActions>
      {node}
    </Dialog>
  )
}
