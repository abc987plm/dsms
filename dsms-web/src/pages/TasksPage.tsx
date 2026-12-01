// 任务管理：列表（分页/搜索/状态）+ 新建/编辑/删除 + 详情（绑定/解绑服务器）
import { useCallback, useEffect, useState } from 'react'
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  MenuItem,
  Paper,
  Switch,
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
  Delete as DeleteIcon,
  Edit as EditIcon,
  Link as LinkIcon,
  Pause as PauseIcon,
  PlayArrow as PlayArrowIcon,
  Refresh as RefreshIcon,
  Visibility as ViewIcon,
} from '@mui/icons-material'
import {
  serverAdminApi,
  taskAdminApi,
  packageAdminApi,
  monitorApi,
  type ManagedServer,
  type ManagedTask,
  type ServerGroup,
  type TaskBoundServer,
  type TaskExecutionRecord,
  type TaskPackageItem,
} from '../api'
import { bizError, fmtTime, OnlineChip, StatusChip, useNotice } from '../components/admin-common'
import { PALETTE } from '../components/EChart'

interface TaskForm {
  task_name: string
  process_name: string
  package_id: string
  cpu_min: string
  cpu_max: string
  mem_min: string
  mem_max: string
  duration: string
  status: boolean
  run_start: string
  run_end: string
  args_text: string
  env_text: string
  description: string
}

const emptyForm: TaskForm = {
  task_name: '', process_name: '', package_id: '',
  cpu_min: '', cpu_max: '', mem_min: '', mem_max: '',
  duration: '', status: true, run_start: '', run_end: '', args_text: '', env_text: '', description: '',
}

// 与后端 service.archCompatible 对齐：任务包架构已知时仅放行兼容服务器，服务器架构缺失不拦截
function archCompatible(pkgOSArch: string, osInfo: string, arch: string): boolean {
  if (pkgOSArch !== 'linux-arm64' && pkgOSArch !== 'linux-amd64' && pkgOSArch !== 'windows-amd64') return true
  if (!arch) return true
  const osLower = osInfo.toLowerCase()
  const archLower = arch.toLowerCase()
  // 发行版名称（Ubuntu/CentOS 等）可能不含 "linux"，按"非 Windows 即 Linux"判定（与后端一致）
  const isWindows = osLower.includes('windows')
  const isARM64 = archLower === 'aarch64' || archLower === 'arm64'
  const isAMD64 = archLower === 'x86_64' || archLower === 'amd64'
  if (pkgOSArch === 'linux-arm64') return !isWindows && isARM64
  if (pkgOSArch === 'linux-amd64') return !isWindows && isAMD64
  return isWindows && isAMD64
}

// 与后端 osArchLabels 对齐，用于绑定下拉的过滤提示
const OS_ARCH_LABELS: Record<string, string> = {
  'linux-arm64': 'Linux ARM64（aarch64）',
  'linux-amd64': 'Linux AMD64（x86_64）',
  'windows-amd64': 'Windows AMD64（x86_64）',
}

export default function TasksPage() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<ManagedTask[]>([])
  const [packages, setPackages] = useState<TaskPackageItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState('')
  const [loading, setLoading] = useState(false)

  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<ManagedTask | null>(null)
  const [form, setForm] = useState<TaskForm>(emptyForm)
  const [saving, setSaving] = useState(false)

  const [detail, setDetail] = useState<{
    task: ManagedTask
    bound: TaskBoundServer[]
    package_name?: string
    package_version?: string
    package_os_arch?: string
  } | null>(null)
  const [bindTarget, setBindTarget] = useState('')
  const [unboundServers, setUnboundServers] = useState<ManagedServer[]>([])
  const [groups, setGroups] = useState<ServerGroup[]>([])
  const [bindGroup, setBindGroup] = useState('')
  const [groupBusy, setGroupBusy] = useState(false)
  const [detailTab, setDetailTab] = useState(0)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await taskAdminApi.list({ page, size, keyword, status })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, keyword, status])

  const loadPackages = useCallback(async () => {
    try {
      const resp = await packageAdminApi.list({ page: 1, size: 200 })
      if (resp.code === 'SUCCESS') setPackages(resp.data.items)
    } catch { /* ignore */ }
  }, [])

  const loadGroups = useCallback(async () => {
    try {
      const resp = await serverAdminApi.groups()
      if (resp.code === 'SUCCESS') setGroups(resp.data || [])
    } catch { /* ignore */ }
  }, [])

  useEffect(() => { void load() }, [load])
  useEffect(() => { void loadPackages() }, [loadPackages])
  useEffect(() => { void loadGroups() }, [loadGroups])

  const openCreate = () => {
    setEditing(null)
    setForm(emptyForm)
    setOpen(true)
  }
  const openEdit = (row: ManagedTask) => {
    setEditing(row)
    let argsText = ''
    let envText = ''
    try { argsText = row.args ? (JSON.parse(row.args) as string[]).join(' ') : '' } catch { /* ignore */ }
    try {
      if (row.env) {
        const envObj = JSON.parse(row.env) as Record<string, string>
        envText = Object.entries(envObj).map(([k, v]) => `${k}=${v}`).join('\n')
      }
    } catch { /* ignore */ }
    setForm({
      task_name: row.task_name,
      process_name: row.process_name,
      package_id: row.package_id !== undefined ? String(row.package_id) : '',
      cpu_min: String(row.cpu_min),
      cpu_max: String(row.cpu_max),
      mem_min: String(row.mem_min),
      mem_max: String(row.mem_max),
      duration: String(row.duration),
      status: row.status === 1,
      run_start: row.run_start || '',
      run_end: row.run_end || '',
      args_text: argsText,
      env_text: envText,
      description: row.description || '',
    })
    setOpen(true)
  }

  const save = async () => {
    if (!form.task_name.trim()) return fail('请填写任务名称')
    if (!form.process_name.trim()) return fail('请填写进程名')
    // 与后端 validateRunWindow 一致：两者须同时填写或同时留空
    if ((form.run_start === '') !== (form.run_end === '')) {
      return fail('每日运行开始/结束须同时填写，或同时留空表示全天')
    }
    setSaving(true)
    try {
      const argsArr = form.args_text.trim() ? form.args_text.trim().split(/\s+/) : undefined
      let envObj: Record<string, string> | undefined
      if (form.env_text.trim()) {
        const obj: Record<string, string> = {}
        for (const line of form.env_text.trim().split('\n')) {
          const idx = line.indexOf('=')
          if (idx > 0) obj[line.slice(0, idx).trim()] = line.slice(idx + 1).trim()
        }
        if (Object.keys(obj).length > 0) envObj = obj
      }
      const payload = {
        task_name: form.task_name.trim(),
        process_name: form.process_name.trim(),
        package_id: form.package_id ? Number(form.package_id) : undefined,
        cpu_min: form.cpu_min ? Number(form.cpu_min) : 0,
        cpu_max: form.cpu_max ? Number(form.cpu_max) : 100,
        mem_min: form.mem_min ? Number(form.mem_min) : 0,
        mem_max: form.mem_max ? Number(form.mem_max) : 100,
        duration: form.duration ? Number(form.duration) : 0,
        // 开关未勾选时保留原状态（禁用/暂停），避免编辑暂停中的任务时被静默改为禁用
        status: form.status ? 1 : (editing && editing.status === 2 ? 2 : 0),
        // 始终传字符串：创建时空串=全天；更新时空串=清除时间段（后端 *string 语义）
        run_start: form.run_start,
        run_end: form.run_end,
        args: argsArr,
        env: envObj,
        description: form.description.trim() || undefined,
      }
      const resp = editing
        ? await taskAdminApi.update(editing.task_id, payload)
        : await taskAdminApi.create(payload)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(editing ? '任务已更新' : '任务已创建')
      setOpen(false)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setSaving(false)
    }
  }

  const remove = async (row: ManagedTask) => {
    if (!window.confirm(`确定删除任务「${row.task_name}」？绑定的服务器将解除。`)) return
    try {
      const resp = await taskAdminApi.remove(row.task_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('任务已删除')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  // 暂停：启用→暂停，客户端跑完当前执行后不再接收新任务（禁用才是立即停止）
  const pause = async (row: ManagedTask) => {
    if (!window.confirm(`确定暂停任务「${row.task_name}」？客户端跑完当前正在执行的任务后将不再接收新任务。`)) return
    try {
      const resp = await taskAdminApi.pause(row.task_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(resp.message || '任务已暂停')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  // 恢复：暂停/禁用→启用，继续向绑定且未完成的服务器分发任务
  const resume = async (row: ManagedTask) => {
    if (!window.confirm(`确定恢复任务「${row.task_name}」？将恢复向绑定且未完成的服务器分发任务。`)) return
    try {
      const resp = await taskAdminApi.resume(row.task_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok(resp.message || '任务已恢复启用')
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  // ========== 详情 / 绑定 ==========
  const openDetail = async (row: ManagedTask) => {
    setDetailTab(0)
    try {
      const resp = await taskAdminApi.detail(row.task_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setDetail({
        task: resp.data.task,
        bound: resp.data.bound_servers,
        package_name: resp.data.package_name,
        package_version: resp.data.package_version,
        package_os_arch: resp.data.package_os_arch,
      })
      // 拉取未绑定服务器（全部服务器减去已绑定），再按任务包架构过滤兼容服务器
      const sr = await serverAdminApi.list({ page: 1, size: 200 })
      const boundIds = new Set(resp.data.bound_servers.map((b) => b.server_id))
      const pkgArch = resp.data.package_os_arch || ''
      setUnboundServers((sr.data?.items || []).filter((s) =>
        !boundIds.has(s.server_id) && archCompatible(pkgArch, s.os_info || '', s.arch || '')))
      setBindTarget('')
      setBindGroup('')
    } catch (e) {
      fail(bizError(e))
    }
  }

  // 分页拉取分组内全部服务器（后端单页上限 200）
  const fetchGroupServers = async (groupId: string): Promise<ManagedServer[]> => {
    const all: ManagedServer[] = []
    const pageSize = 200
    for (let p = 1; p <= 100; p++) {
      const resp = await serverAdminApi.list({ page: p, size: pageSize, group_id: groupId })
      const items = resp.data?.items || []
      all.push(...items)
      if (items.length < pageSize) break
    }
    return all
  }

  // 按服务器组批量绑定：仅绑定组内未绑定本任务且架构兼容的服务器
  const bindByGroup = async () => {
    if (!detail || !bindGroup) return fail('请选择服务器组')
    setGroupBusy(true)
    try {
      const servers = await fetchGroupServers(bindGroup)
      const boundIds = new Set(detail.bound.map((b) => b.server_id))
      const pkgArch = detail.package_os_arch || ''
      const candidates = servers.filter((s) =>
        !boundIds.has(s.server_id) && archCompatible(pkgArch, s.os_info || '', s.arch || ''))
      if (candidates.length === 0) return fail('该分组下没有可绑定的兼容服务器')
      const groupName = groups.find((g) => String(g.id) === bindGroup)?.group_name || bindGroup
      if (!window.confirm(`确定将任务「${detail.task.task_name}」绑定到分组「${groupName}」下的 ${candidates.length} 台服务器？`)) return

      let succeeded = 0
      const failures: string[] = []
      for (const s of candidates) {
        try {
          const resp = await taskAdminApi.bind(detail.task.task_id, s.server_id)
          if (resp.code === 'SUCCESS') succeeded++
          else failures.push(`${s.hostname || s.server_id}: ${resp.message}`)
        } catch (e) {
          failures.push(`${s.hostname || s.server_id}: ${bizError(e)}`)
        }
      }
      if (failures.length > 0) {
        fail(`批量绑定完成：成功 ${succeeded} 台，失败 ${failures.length} 台。${failures.slice(0, 3).join('；')}${failures.length > 3 ? ' …' : ''}`)
      } else {
        ok(`批量绑定成功：${succeeded} 台`)
      }
      setBindGroup('')
      await openDetail(detail.task)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setGroupBusy(false)
    }
  }

  const bind = async () => {
    if (!detail || !bindTarget) return fail('请选择要绑定的服务器')
    try {
      const resp = await taskAdminApi.bind(detail.task.task_id, bindTarget)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('绑定成功')
      await openDetail(detail.task)
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  const unbind = async (srv: TaskBoundServer) => {
    if (!detail) return
    if (!window.confirm(`确定解绑服务器「${srv.ip}」？`)) return
    try {
      const resp = await taskAdminApi.unbind(detail.task.task_id, srv.server_id)
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      ok('已解绑')
      await openDetail(detail.task)
      void load()
    } catch (e) {
      fail(bizError(e))
    }
  }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          任务管理
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {total} 个任务
          </Typography>
        </Typography>
        <TextField size="small" placeholder="搜索任务名 / 进程名" value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(1) }} sx={{ width: 220 }} />
        <TextField select size="small" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1) }} sx={{ width: 110 }}>
          <MenuItem value="">全部状态</MenuItem>
          <MenuItem value="1">启用</MenuItem>
          <MenuItem value="2">暂停</MenuItem>
          <MenuItem value="0">禁用</MenuItem>
        </TextField>
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
        <Button size="small" variant="contained" startIcon={<AddIcon />} onClick={openCreate}>新建任务</Button>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>任务名</TableCell>
              <TableCell>Task ID</TableCell>
              <TableCell>进程名</TableCell>
              <TableCell>CPU %</TableCell>
              <TableCell>内存 %</TableCell>
              <TableCell>时长(秒)</TableCell>
              <TableCell>状态</TableCell>
              <TableCell>绑定数</TableCell>
              <TableCell>创建时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={10} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无任务</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.task_id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{r.task_name}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{r.task_id}</TableCell>
                  <TableCell>{r.process_name}</TableCell>
                  <TableCell>{r.cpu_min} ~ {r.cpu_max}</TableCell>
                  <TableCell>{r.mem_min} ~ {r.mem_max}</TableCell>
                  <TableCell>{r.duration || '-'}</TableCell>
                  <TableCell><StatusChip status={r.status} /></TableCell>
                  <TableCell>{r.bound_servers ?? '-'}</TableCell>
                  <TableCell>{fmtTime(r.created_at)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title="详情 / 绑定">
                      <IconButton size="small" onClick={() => void openDetail(r)}><ViewIcon fontSize="small" /></IconButton>
                    </Tooltip>
                    <Tooltip title="编辑">
                      <IconButton size="small" onClick={() => openEdit(r)}><EditIcon fontSize="small" /></IconButton>
                    </Tooltip>
                    {r.status === 1 ? (
                      <Tooltip title="暂停（跑完当前执行后不再接收新任务）">
                        <IconButton size="small" onClick={() => void pause(r)}><PauseIcon fontSize="small" /></IconButton>
                      </Tooltip>
                    ) : (
                      <Tooltip title={r.status === 2 ? '恢复启用（继续向绑定且未完成的服务器分发）' : '恢复启用'}>
                        <IconButton size="small" color="success" onClick={() => void resume(r)}><PlayArrowIcon fontSize="small" /></IconButton>
                      </Tooltip>
                    )}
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
        <DialogTitle>{editing ? '编辑任务' : '新建任务'}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 2 }}>
          <TextField label="任务名称 *" size="small" value={form.task_name} onChange={(e) => setForm({ ...form, task_name: e.target.value })} />
          <TextField label="进程名 *" size="small" value={form.process_name} onChange={(e) => setForm({ ...form, process_name: e.target.value })} />
          <TextField
            select label="任务包" size="small" value={form.package_id}
            onChange={(e) => setForm({ ...form, package_id: e.target.value })}
            sx={{ gridColumn: '1 / 3' }}
          >
            <MenuItem value="">无（内置包）</MenuItem>
            {packages.map((p) => (
              <MenuItem key={p.id} value={String(p.id)}>{p.package_name} v{p.version} ({p.os_arch})</MenuItem>
            ))}
          </TextField>
          <TextField label="CPU 下限 %" type="number" size="small" value={form.cpu_min} onChange={(e) => setForm({ ...form, cpu_min: e.target.value })} />
          <TextField label="CPU 上限 %" type="number" size="small" value={form.cpu_max} onChange={(e) => setForm({ ...form, cpu_max: e.target.value })} />
          <TextField label="内存下限 %" type="number" size="small" value={form.mem_min} onChange={(e) => setForm({ ...form, mem_min: e.target.value })} />
          <TextField label="内存上限 %" type="number" size="small" value={form.mem_max} onChange={(e) => setForm({ ...form, mem_max: e.target.value })} />
          <TextField label="运行时长(秒)" type="number" size="small" value={form.duration} onChange={(e) => setForm({ ...form, duration: e.target.value })} />
          <FormControlLabel
            control={<Switch checked={form.status} onChange={(e) => setForm({ ...form, status: e.target.checked })} />}
            label="启用"
            sx={{ alignSelf: 'center' }}
          />
          <TextField
            label="每日运行开始" type="time" size="small" value={form.run_start}
            onChange={(e) => setForm({ ...form, run_start: e.target.value })}
            slotProps={{ inputLabel: { shrink: true } }}
            helperText="留空 = 全天"
          />
          <TextField
            label="每日运行结束" type="time" size="small" value={form.run_end}
            onChange={(e) => setForm({ ...form, run_end: e.target.value })}
            slotProps={{ inputLabel: { shrink: true } }}
            helperText="开始 > 结束 表示跨零点"
          />
          <TextField
            label="启动参数" size="small" value={form.args_text}
            placeholder='如 -mem 45（空格分隔）'
            onChange={(e) => setForm({ ...form, args_text: e.target.value })}
            sx={{ gridColumn: '1 / 3' }}
          />
          <TextField
            label="环境变量" size="small" multiline rows={2} value={form.env_text}
            placeholder='每行 KEY=VALUE'
            onChange={(e) => setForm({ ...form, env_text: e.target.value })}
            sx={{ gridColumn: '1 / 3' }}
          />
          <TextField
            label="备注" size="small" multiline rows={2} value={form.description}
            onChange={(e) => setForm({ ...form, description: e.target.value })}
            sx={{ gridColumn: '1 / 3' }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void save()}>{saving ? '保存中…' : '保存'}</Button>
        </DialogActions>
      </Dialog>

      {/* 详情 / 绑定 */}
      <Dialog open={!!detail} onClose={() => setDetail(null)} maxWidth="md" fullWidth>
        <DialogTitle>
          任务详情：{detail?.task.task_name}
          {detail?.package_name ? `（包：${detail.package_name} v${detail.package_version}）` : ''}
        </DialogTitle>
        <DialogContent>
          <Tabs value={detailTab} onChange={(_, v) => setDetailTab(v)} sx={{ mb: 2, minHeight: 36, '& .MuiTab-root': { minHeight: 36, py: 0.5 } }}>
            <Tab label="绑定服务器" />
            <Tab label="执行监控" />
          </Tabs>

          {detailTab === 0 ? (
            <>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                Task ID: <span style={{ fontFamily: 'monospace' }}>{detail?.task.task_id}</span>
                &nbsp;·&nbsp;进程: {detail?.task.process_name}
                &nbsp;·&nbsp;CPU: {detail?.task.cpu_min}-{detail?.task.cpu_max}% &nbsp;内存: {detail?.task.mem_min}-{detail?.task.mem_max}%
                &nbsp;·&nbsp;时长: {detail?.task.duration || '-'}s
                {detail?.task.run_start && detail?.task.run_end ? (
                  <>&nbsp;·&nbsp;运行时段: {detail.task.run_start}~{detail.task.run_end}</>
                ) : null}
              </Typography>
              {(detail?.task.args || detail?.task.env) && (
                <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                  {detail?.task.args && <>参数: <code style={{ fontSize: 12 }}>{detail.task.args}</code></>}
                  {detail?.task.args && detail?.task.env && <>&nbsp;·&nbsp;</>}
                  {detail?.task.env && <>环境: <code style={{ fontSize: 12 }}>{detail.task.env}</code></>}
                </Typography>
              )}
              <Box sx={{ display: 'flex', gap: 1, mb: 1.5, flexWrap: 'wrap', alignItems: 'flex-start' }}>
                <TextField
                  select size="small" value={bindTarget} label="绑定服务器（未绑定）"
                  onChange={(e) => setBindTarget(e.target.value)}
                  sx={{ flex: '1 1 260px', minWidth: 240 }}
                  helperText={
                    detail?.package_os_arch && OS_ARCH_LABELS[detail.package_os_arch]
                      ? `仅显示兼容架构：${OS_ARCH_LABELS[detail.package_os_arch]}`
                      : undefined
                  }
                >
                  <MenuItem value="">请选择…</MenuItem>
                  {unboundServers.map((s) => (
                    <MenuItem key={s.server_id} value={s.server_id}>
                      {s.hostname || s.server_id}（{s.ip || '-'}{s.arch ? ` · ${s.arch}` : ''}）
                    </MenuItem>
                  ))}
                </TextField>
                <Button variant="contained" startIcon={<LinkIcon />} onClick={() => void bind()}>绑定</Button>
                <TextField
                  select size="small" value={bindGroup} label="按服务器组批量绑定"
                  onChange={(e) => setBindGroup(e.target.value)}
                  sx={{ minWidth: 220 }}
                  helperText="仅绑定组内未绑定且架构兼容的服务器"
                >
                  <MenuItem value="">请选择分组…</MenuItem>
                  {groups.map((g) => (
                    <MenuItem key={g.id} value={String(g.id)}>{g.group_name}</MenuItem>
                  ))}
                </TextField>
                <Button
                  variant="outlined" startIcon={<LinkIcon />}
                  disabled={!bindGroup || groupBusy} onClick={() => void bindByGroup()}
                >
                  {groupBusy ? '绑定中…' : '批量绑定'}
                </Button>
              </Box>
              <TableContainer component={Paper} sx={{ bgcolor: 'rgba(18,22,36,0.4)' }}>
                <Table size="small">
                  <TableHead>
                    <TableRow>
                      <TableCell>主机名</TableCell>
                      <TableCell>Server ID</TableCell>
                      <TableCell>IP</TableCell>
                      <TableCell>在线</TableCell>
                      <TableCell>绑定时间</TableCell>
                      <TableCell align="right">操作</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {detail && detail.bound.length === 0 ? (
                      <TableRow><TableCell colSpan={6} align="center" sx={{ py: 3, color: 'text.secondary' }}>尚未绑定服务器</TableCell></TableRow>
                    ) : (
                      detail?.bound.map((b) => (
                        <TableRow key={b.server_id}>
                          <TableCell sx={{ fontWeight: 600 }}>{b.hostname || b.ip || '-'}</TableCell>
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{b.server_id}</TableCell>
                          <TableCell>{b.ip || '-'}</TableCell>
                          <TableCell><OnlineChip online={b.online} /></TableCell>
                          <TableCell>{fmtTime(b.bound_at)}</TableCell>
                          <TableCell align="right">
                            <Tooltip title="解绑">
                              <IconButton size="small" color="error" onClick={() => void unbind(b)}><DeleteIcon fontSize="small" /></IconButton>
                            </Tooltip>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </TableContainer>
            </>
          ) : (
            <ExecutionMonitor taskId={detail?.task.task_id || ''} />
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDetail(null)}>关闭</Button>
        </DialogActions>
      </Dialog>
      {node}
    </Box>
  )
}

// ========== F3.6-R: 执行监控组件 ==========
function ExecutionMonitor({ taskId }: { taskId: string }) {
  const [execRows, setExecRows] = useState<TaskExecutionRecord[]>([])
  const [execTotal, setExecTotal] = useState(0)
  const [execPage, setExecPage] = useState(1)
  const [execSize, setExecSize] = useState(20)
  const [execStatus, setExecStatus] = useState('')
  const [execLoading, setExecLoading] = useState(false)

  const loadExec = useCallback(async () => {
    setExecLoading(true)
    try {
      const resp = await monitorApi.taskExecutions({ task_id: taskId, status: execStatus || undefined, page: execPage, size: execSize, minutes: 1440 })
      if (resp.code === 'SUCCESS') {
        setExecRows(resp.data.items)
        setExecTotal(Number(resp.data.total))
      }
    } catch { /* ignore */ } finally {
      setExecLoading(false)
    }
  }, [taskId, execStatus, execPage, execSize])

  useEffect(() => { void loadExec() }, [loadExec])

  const statusColor = (s: string) => {
    if (s === 'running') return PALETTE.green
    if (s === 'stopped') return 'var(--text-tertiary)'
    if (s === 'error') return PALETTE.red
    if (s === 'completed' || s === 'finished') return PALETTE.cyan
    return 'var(--text-secondary)'
  }
  const statusName: Record<string, string> = { running: '运行中', stopped: '已停止', error: '异常', completed: '已完成', finished: '已完成' }

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
        <TextField select size="small" value={execStatus} onChange={(e) => { setExecStatus(e.target.value); setExecPage(1) }} sx={{ width: 120 }}>
          <MenuItem value="">全部状态</MenuItem>
          <MenuItem value="running">运行中</MenuItem>
          <MenuItem value="stopped">已停止</MenuItem>
          <MenuItem value="error">异常</MenuItem>
          <MenuItem value="completed">已完成</MenuItem>
        </TextField>
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void loadExec()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
      </Box>
      <TableContainer component={Paper} sx={{ bgcolor: 'rgba(18,22,36,0.4)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>主机名</TableCell>
              <TableCell>Server ID</TableCell>
              <TableCell>状态</TableCell>
              <TableCell>已运行</TableCell>
              <TableCell>CPU</TableCell>
              <TableCell>内存</TableCell>
              <TableCell>PID</TableCell>
              <TableCell>更新时间</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {execLoading && execRows.length === 0 ? (
              <TableRow><TableCell colSpan={8} align="center" sx={{ py: 3, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : execRows.length === 0 ? (
              <TableRow><TableCell colSpan={8} align="center" sx={{ py: 3, color: 'text.secondary' }}>暂无执行记录</TableCell></TableRow>
            ) : (
              execRows.map((e) => (
                <TableRow key={`${e.server_id}-${e.ts}`}>
                  <TableCell sx={{ fontWeight: 600 }}>{e.hostname || e.server_id.slice(0, 12)}</TableCell>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{e.server_id}</TableCell>
                  <TableCell>
                    <Chip size="small" label={statusName[e.status] || e.status} 
                      sx={{ color: statusColor(e.status), borderColor: statusColor(e.status), bgcolor: `${statusColor(e.status)}14` }} variant="outlined" />
                  </TableCell>
                  <TableCell>{e.elapsed_sec > 0 ? `${Math.floor(e.elapsed_sec / 60)}m ${e.elapsed_sec % 60}s` : '-'}</TableCell>
                  <TableCell>{e.cpu_usage.toFixed(1)}%</TableCell>
                  <TableCell>{e.mem_usage.toFixed(1)}%</TableCell>
                  <TableCell>{e.pid || '-'}</TableCell>
                  <TableCell>{e.ts}</TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        component="div" count={execTotal} page={execPage - 1} rowsPerPage={execSize}
        onPageChange={(_, p) => setExecPage(p + 1)}
        onRowsPerPageChange={(e) => { setExecSize(Number(e.target.value)); setExecPage(1) }}
        rowsPerPageOptions={[10, 20, 50]}
      />
    </Box>
  )
}
