// 批量安装：客户端下发安装客户端（导入文件解析 → 创建执行 → 任务列表/详情/日志/重试）
// 对接后端 /api/v1/admin/installs 全部 8 个端点，响应统一 {code, message, data, request_id}（模板下载为文件流，例外）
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
  MenuItem,
  Paper,
  Step,
  StepLabel,
  Stepper,
  Switch,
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
import {
  Article as ArticleIcon,
  CloudUpload as CloudUploadIcon,
  Delete as DeleteIcon,
  Download as DownloadIcon,
  Refresh as RefreshIcon,
  Replay as ReplayIcon,
  Visibility as VisibilityIcon,
} from '@mui/icons-material'
import {
  installApi,
  type ApiResp,
  type BatchInstallJob,
  type BatchInstallTarget,
  type ImportPreview,
  type ImportPreviewRow,
  type TargetLog,
} from '../api'
import { bizError, fmtTime, useNotice } from '../components/admin-common'

// ========== 状态枚举映射（与后端约定一致） ==========

const JOB_STATUS: Record<string, { label: string; color: 'default' | 'primary' | 'success' | 'warning' | 'error' }> = {
  pending: { label: '等待', color: 'default' },
  running: { label: '运行中', color: 'primary' },
  completed: { label: '已完成', color: 'success' },
  partial: { label: '部分成功', color: 'warning' },
  failed: { label: '失败', color: 'error' },
}

const TARGET_STATUS: Record<string, { label: string; color: 'default' | 'primary' | 'success' | 'error' }> = {
  pending: { label: '等待', color: 'default' },
  running: { label: '运行中', color: 'primary' },
  success: { label: '成功', color: 'success' },
  failed: { label: '失败', color: 'error' },
}

// 终态任务：仅终态可删除
const JOB_TERMINAL = ['completed', 'partial', 'failed']

function jobChip(status: string) {
  const s = JOB_STATUS[status] ?? { label: status, color: 'default' as const }
  return <Chip size="small" color={s.color} variant="outlined" label={s.label} />
}

function targetChip(status: string) {
  const s = TARGET_STATUS[status] ?? { label: status, color: 'default' as const }
  return <Chip size="small" color={s.color} variant="outlined" label={s.label} />
}

function osLabel(os: string): string {
  if (os === 'windows') return 'Windows'
  if (os === 'linux') return 'Linux'
  return os || '-'
}

function osTag(os: string) {
  const color = os === 'windows' ? '#38BDF8' : os === 'linux' ? '#A3E635' : undefined
  return (
    <Typography component="span" variant="body2" sx={{ fontWeight: 600, color: color ?? 'text.secondary' }}>
      {osLabel(os)}
    </Typography>
  )
}

// 统一业务错误处理：403 提示无权限，其余透传后端 message
function handleBiz(resp: ApiResp<unknown>, fail: (msg: string) => void): boolean {
  if (resp.code === 'SUCCESS') return true
  if (resp.code === 'FORBIDDEN' || resp.code === 'PERMISSION_DENIED') {
    fail('无权限')
  } else {
    fail(resp.message || '操作失败')
  }
  return false
}

export default function BatchInstallPage() {
  const { ok, fail, node } = useNotice()
  const [rows, setRows] = useState<BatchInstallJob[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(10)
  const [status, setStatus] = useState('')
  const [loading, setLoading] = useState(false)

  const [createOpen, setCreateOpen] = useState(false)
  const [detail, setDetail] = useState<{ id: number; job_name?: string } | null>(null)
  const [deleteJob, setDeleteJob] = useState<BatchInstallJob | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [tplLoading, setTplLoading] = useState(false)

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true)
    try {
      const resp = await installApi.list({ page, size, status })
      if (!handleBiz(resp, fail)) return
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      if (!silent) setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, status])

  useEffect(() => { void load() }, [load])

  // 列表存在 running 任务时每 5s 静默轮询（卸载时自动清理）
  const hasRunning = rows.some((r) => r.status === 'running')
  useEffect(() => {
    if (!hasRunning) return
    const timer = window.setInterval(() => { void load(true) }, 5000)
    return () => window.clearInterval(timer)
  }, [hasRunning, load])

  const doDelete = async () => {
    if (!deleteJob) return
    setDeleting(true)
    try {
      const resp = await installApi.remove(deleteJob.id)
      if (!handleBiz(resp, fail)) return
      ok('安装任务已删除')
      setDeleteJob(null)
      void load()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setDeleting(false)
    }
  }

  // 创建成功：刷新列表并打开该任务详情
  const onCreated = (jobId: number) => {
    setDetail({ id: jobId })
    void load()
  }

  // 下载导入模板（CSV 文件流）
  const downloadTemplate = async () => {
    setTplLoading(true)
    try {
      await installApi.downloadTemplate()
      ok('模板已下载，请按模板填写主机清单')
    } catch (e) {
      fail(bizError(e))
    } finally {
      setTplLoading(false)
    }
  }

  return (
    <Box>
      {/* 顶部工具栏 */}
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: 'auto', fontWeight: 600 }}>
          批量安装
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {total} 个任务
          </Typography>
        </Typography>
        <TextField select size="small" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1) }} sx={{ width: 130 }}>
          <MenuItem value="">全部状态</MenuItem>
          <MenuItem value="pending">等待</MenuItem>
          <MenuItem value="running">运行中</MenuItem>
          <MenuItem value="completed">已完成</MenuItem>
          <MenuItem value="partial">部分成功</MenuItem>
          <MenuItem value="failed">失败</MenuItem>
        </TextField>
        <Tooltip title="刷新">
          <IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton>
        </Tooltip>
        <Button
          size="small"
          variant="outlined"
          startIcon={<DownloadIcon />}
          disabled={tplLoading}
          onClick={() => void downloadTemplate()}
        >
          {tplLoading ? '下载中…' : '下载模板'}
        </Button>
        <Button size="small" variant="contained" startIcon={<CloudUploadIcon />} onClick={() => setCreateOpen(true)}>
          新建安装
        </Button>
      </Box>

      {/* 任务列表 */}
      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>任务名</TableCell>
              <TableCell>状态</TableCell>
              <TableCell>总数 / 成功 / 失败</TableCell>
              <TableCell>自动审批</TableCell>
              <TableCell>创建时间</TableCell>
              <TableCell align="right">操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={6} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={6} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无安装任务，点击右上角「新建安装」开始</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell sx={{ fontWeight: 600 }}>{r.job_name}</TableCell>
                  <TableCell>{jobChip(r.status)}</TableCell>
                  <TableCell sx={{ whiteSpace: 'nowrap' }}>
                    <Box component="span" sx={{ color: 'text.secondary' }}>{r.total}</Box>
                    {' / '}
                    <Box component="span" sx={{ color: '#34D399' }}>{r.success}</Box>
                    {' / '}
                    <Box component="span" sx={{ color: '#F87171' }}>{r.failed}</Box>
                  </TableCell>
                  <TableCell>
                    {r.auto_approve === 1 ? (
                      <Chip size="small" color="success" variant="outlined" label="是" />
                    ) : (
                      <Chip size="small" color="default" variant="outlined" label="否" />
                    )}
                  </TableCell>
                  <TableCell>{fmtTime(r.created_at)}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title="查看详情">
                      <IconButton size="small" onClick={() => setDetail({ id: r.id, job_name: r.job_name })}>
                        <VisibilityIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={JOB_TERMINAL.includes(r.status) ? '删除任务' : '仅终态可删除'}>
                      <span>
                        <IconButton size="small" color="error" disabled={!JOB_TERMINAL.includes(r.status)} onClick={() => setDeleteJob(r)}>
                          <DeleteIcon fontSize="small" />
                        </IconButton>
                      </span>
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

      {/* 新建安装（两步对话框） */}
      <CreateInstallDialog open={createOpen} onClose={() => setCreateOpen(false)} onCreated={onCreated} />

      {/* 任务详情 */}
      <DetailDialog
        open={!!detail}
        jobId={detail?.id ?? 0}
        initialName={detail?.job_name}
        onClose={() => setDetail(null)}
        onChanged={() => void load()}
      />

      {/* 删除确认 */}
      <ConfirmDialog
        open={!!deleteJob}
        title="删除安装任务"
        content={`确定删除安装任务「${deleteJob?.job_name}」？\n删除后不可恢复。`}
        confirmText="删除"
        busy={deleting}
        onClose={() => setDeleteJob(null)}
        onConfirm={() => void doDelete()}
      />
      {node}
    </Box>
  )
}

// ========== 新建安装（两步：上传文件 → 确认创建） ==========
function CreateInstallDialog({ open, onClose, onCreated }: {
  open: boolean
  onClose: () => void
  onCreated: (jobId: number) => void
}) {
  const { ok, fail, node } = useNotice()
  const [step, setStep] = useState(0)
  const [parsing, setParsing] = useState(false)
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [jobName, setJobName] = useState('')
  const [autoApprove, setAutoApprove] = useState(true)
  const [creating, setCreating] = useState(false)
  const [tplLoading, setTplLoading] = useState(false)

  // 每次打开时重置状态
  useEffect(() => {
    if (!open) return
    setStep(0)
    setPreview(null)
    setJobName('')
    setAutoApprove(true)
    setTplLoading(false)
  }, [open])

  const parseFile = async (file: File) => {
    setParsing(true)
    try {
      const resp = await installApi.parse(file)
      if (!handleBiz(resp, fail)) return
      setPreview(resp.data)
    } catch (e) {
      fail(bizError(e))
    } finally {
      setParsing(false)
    }
  }

  // 下载导入模板（CSV 文件流），供用户参考格式后再上传
  const downloadTemplate = async () => {
    setTplLoading(true)
    try {
      await installApi.downloadTemplate()
      ok('模板已下载，请按模板填写主机清单')
    } catch (e) {
      fail(bizError(e))
    } finally {
      setTplLoading(false)
    }
  }

  const validRows: ImportPreviewRow[] = (preview?.rows ?? []).filter((r) => r.valid)

  const create = async () => {
    if (!preview) return
    if (!jobName.trim()) return fail('请填写任务名称')
    if (validRows.length === 0) return fail('没有可执行的有效行')
    setCreating(true)
    try {
      // 仅有效行参与创建；密码取自导入文件中每行的「用户密码」与「sudo密码」列
      const resp = await installApi.create({
        job_name: jobName.trim(),
        auto_approve: autoApprove ? 1 : 0,
        rows: validRows.map((r) => ({
          line_no: r.line_no,
          hostname: r.hostname,
          os_type: r.os_type,
          ip: r.ip,
          port: r.port,
          remote_user: r.remote_user,
          password: r.password,
          sudo_password: r.sudo_password,
        })),
      })
      if (!handleBiz(resp, fail)) return
      ok('安装任务已创建并开始执行')
      onCreated(resp.data.job_id)
      onClose()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setCreating(false)
    }
  }

  return (
    <>
      <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
        <DialogTitle>新建批量安装</DialogTitle>
        <DialogContent sx={{ pt: '16px !important' }}>
          <Stepper activeStep={step} sx={{ mb: 2 }}>
            <Step><StepLabel>上传文件</StepLabel></Step>
            <Step><StepLabel>确认创建</StepLabel></Step>
          </Stepper>

          {step === 0 ? (
            <Box>
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap', mb: 2 }}>
                <Button variant="outlined" component="label" disabled={parsing} sx={{ borderStyle: 'dashed', py: 1.5 }}>
                  {parsing ? '解析中…' : preview ? `已选择：${preview.filename}（点击重新选择）` : '选择文件（.csv / .xlsx）'}
                  <input
                    type="file"
                    hidden
                    accept=".csv,.xlsx"
                    onChange={(e) => {
                      const f = e.target.files?.[0]
                      if (f) void parseFile(f)
                      e.target.value = ''
                    }}
                  />
                </Button>
                <Button
                  size="small"
                  startIcon={<DownloadIcon fontSize="small" />}
                  disabled={tplLoading}
                  onClick={() => void downloadTemplate()}
                >
                  {tplLoading ? '下载中…' : '下载 CSV 模板'}
                </Button>
              </Box>
              {preview ? (
                <Box>
                  <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                    共 {preview.total} 行，有效 {preview.valid_count} 行
                  </Typography>
                  <TableContainer component={Paper} sx={{ maxHeight: 340 }}>
                    <Table size="small" stickyHeader>
                      <TableHead>
                        <TableRow>
                          <TableCell>行号</TableCell>
                          <TableCell>主机名</TableCell>
                          <TableCell>系统</TableCell>
                          <TableCell>IP</TableCell>
                          <TableCell>端口</TableCell>
                          <TableCell>远程用户</TableCell>
                          <TableCell>密码</TableCell>
                          <TableCell>sudo 密码</TableCell>
                          <TableCell>校验结果</TableCell>
                        </TableRow>
                      </TableHead>
                      <TableBody>
                        {preview.rows.map((r) => (
                          <TableRow key={r.line_no} sx={r.valid ? {} : { bgcolor: 'rgba(248,113,113,0.08)' }}>
                            <TableCell sx={{ color: 'text.secondary' }}>{r.line_no}</TableCell>
                            <TableCell sx={{ fontWeight: 600, color: r.valid ? undefined : '#F87171' }}>{r.hostname || '-'}</TableCell>
                            <TableCell>{osTag(r.os_type)}</TableCell>
                            <TableCell sx={{ color: r.valid ? undefined : '#F87171' }}>{r.ip || '-'}</TableCell>
                            <TableCell>{r.port}</TableCell>
                            <TableCell>{r.remote_user}</TableCell>
                            <TableCell>{r.has_password ? '有' : '无'}</TableCell>
                            <TableCell>{r.has_sudo_password ? '有' : '无'}</TableCell>
                            <TableCell>
                              {r.valid ? (
                                <Typography component="span" sx={{ color: '#34D399', fontWeight: 600 }}>有效 ✓</Typography>
                              ) : (
                                <Tooltip title={r.errors.join('\n')}>
                                  <Typography component="span" sx={{ color: '#F87171', fontWeight: 600, cursor: 'help' }}>无效 ✗</Typography>
                                </Tooltip>
                              )}
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </TableContainer>
                </Box>
              ) : (
                <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>
                  请选择包含目标主机的 CSV / Excel 文件，支持字段：主机名、系统类型、IP、端口、远程用户、密码、sudo 密码。不清楚格式可先「下载 CSV 模板」。
                </Typography>
              )}
            </Box>
          ) : (
            <Box sx={{ display: 'grid', gap: 2 }}>
              <TextField label="任务名称 *" size="small" value={jobName} onChange={(e) => setJobName(e.target.value)} />
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Switch checked={autoApprove} onChange={(e) => setAutoApprove(e.target.checked)} />
                <Typography variant="body2">自动审批（无需人工确认，直接安装）</Typography>
              </Box>
              <Typography variant="caption" color="text.secondary">
                密码取自导入文件中每行的「用户密码」与「sudo密码」列，仅用于本次安装，不会回显保存；Linux 非 root 用户执行 sudo 时如未填 sudo 密码将回退使用该行用户密码。
              </Typography>
              <Box>
                <Typography variant="subtitle2" sx={{ mb: 0.5 }}>将安装 {validRows.length} 台主机</Typography>
                <Paper variant="outlined" sx={{ p: 1, maxHeight: 160, overflow: 'auto', bgcolor: 'rgba(0,0,0,0.2)' }}>
                  {validRows.length === 0 ? (
                    <Typography variant="body2" color="text.secondary" sx={{ py: 1 }}>无有效行</Typography>
                  ) : (
                    validRows.map((r) => (
                      <Box key={r.line_no} sx={{ display: 'flex', gap: 1.5, alignItems: 'center', py: 0.4, fontSize: 13, borderBottom: '1px solid var(--hairline)' }}>
                        <Typography component="span" sx={{ color: 'text.secondary', fontFamily: 'monospace', fontSize: 12 }}>#{r.line_no}</Typography>
                        <Typography component="span" sx={{ fontWeight: 600 }}>{r.hostname}</Typography>
                        <Typography component="span" sx={{ color: 'text.secondary' }}>{r.ip}:{r.port}</Typography>
                        {osTag(r.os_type)}
                        <Typography component="span" sx={{ color: 'text.secondary' }}>{r.remote_user}</Typography>
                      </Box>
                    ))
                  )}
                </Paper>
              </Box>
            </Box>
          )}
        </DialogContent>
        <DialogActions>
          {step === 0 ? (
            <>
              <Button onClick={onClose}>取消</Button>
              <Button variant="contained" disabled={!preview || preview.valid_count <= 0} onClick={() => setStep(1)}>
                下一步
              </Button>
            </>
          ) : (
            <>
              <Button onClick={() => setStep(0)} disabled={creating}>上一步</Button>
              <Button onClick={onClose} disabled={creating}>取消</Button>
              <Button variant="contained" disabled={creating || validRows.length === 0} startIcon={<CloudUploadIcon />} onClick={() => void create()}>
                {creating ? '创建中…' : '创建并执行'}
              </Button>
            </>
          )}
        </DialogActions>
      </Dialog>
      {node}
    </>
  )
}

// ========== 任务详情（概要 + 目标分页 + 日志 + 重试） ==========
function DetailDialog({ open, jobId, initialName, onClose, onChanged }: {
  open: boolean
  jobId: number
  initialName?: string
  onClose: () => void
  onChanged: () => void
}) {
  const { ok, fail, node } = useNotice()
  const [detail, setDetail] = useState<BatchInstallJob | null>(null)
  const [targets, setTargets] = useState<BatchInstallTarget[]>([])
  const [targetTotal, setTargetTotal] = useState(0)
  const [tPage, setTPage] = useState(1)
  const [tSize, setTSize] = useState(10)
  const [tStatus, setTStatus] = useState('')
  const [loading, setLoading] = useState(false)

  const [logOpen, setLogOpen] = useState(false)
  const [logTarget, setLogTarget] = useState<BatchInstallTarget | null>(null)
  const [logData, setLogData] = useState<TargetLog | null>(null)
  const [logLoading, setLogLoading] = useState(false)

  const [retryTarget, setRetryTarget] = useState<BatchInstallTarget | null>(null)
  const [retrying, setRetrying] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await installApi.detail(jobId, { page: tPage, size: tSize, status: tStatus })
      if (!handleBiz(resp, fail)) return
      setDetail(resp.data.job)
      setTargets(resp.data.targets.items)
      setTargetTotal(Number(resp.data.targets.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jobId, tPage, tSize, tStatus])

  useEffect(() => { if (open) void load() }, [load, open])

  // 任务或目标运行中时每 5s 轮询（卸载/关闭时自动清理）
  const running = detail?.status === 'running' || targets.some((t) => t.status === 'running')
  useEffect(() => {
    if (!open || !running) return
    const timer = window.setInterval(() => { void load() }, 5000)
    return () => window.clearInterval(timer)
  }, [open, running, load])

  const openLog = async (t: BatchInstallTarget) => {
    setLogTarget(t)
    setLogOpen(true)
    setLogData(null)
    setLogLoading(true)
    try {
      const resp = await installApi.log(jobId, t.id)
      if (!handleBiz(resp, fail)) return
      setLogData(resp.data)
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLogLoading(false)
    }
  }

  const doRetry = async () => {
    if (!retryTarget) return
    setRetrying(true)
    try {
      const resp = await installApi.retry(jobId, retryTarget.id)
      if (!handleBiz(resp, fail)) return
      ok('重试已开始')
      setRetryTarget(null)
      void load()
      onChanged()
    } catch (e) {
      fail(bizError(e))
    } finally {
      setRetrying(false)
    }
  }

  return (
    <>
      <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
        <DialogTitle>{initialName ?? detail?.job_name ?? '任务详情'}</DialogTitle>
        <DialogContent sx={{ pt: '16px !important', display: 'grid', gap: 1.5 }}>
          {/* 任务概要 */}
          {detail ? (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexWrap: 'wrap' }}>
              {jobChip(detail.status)}
              <Typography variant="body2" color="text.secondary">
                成功 <Box component="span" sx={{ color: '#34D399', fontWeight: 600 }}>{detail.success}</Box>
                {' / 失败 '}
                <Box component="span" sx={{ color: '#F87171', fontWeight: 600 }}>{detail.failed}</Box>
                {' / 总数 '}
                <Box component="span" sx={{ fontWeight: 600 }}>{detail.total}</Box>
              </Typography>
              {detail.auto_approve === 1 ? (
                <Chip size="small" color="success" variant="outlined" label="自动审批" />
              ) : (
                <Chip size="small" color="default" variant="outlined" label="手动审批" />
              )}
              <Typography variant="caption" color="text.secondary">创建于 {fmtTime(detail.created_at)}</Typography>
              {detail.finished_at ? <Typography variant="caption" color="text.secondary">完成于 {fmtTime(detail.finished_at)}</Typography> : null}
            </Box>
          ) : (
            <Typography variant="body2" color="text.secondary">加载中…</Typography>
          )}

          {/* 目标过滤器 */}
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mt: 1 }}>
            <Typography variant="subtitle2" sx={{ mr: 'auto' }}>目标明细（{targetTotal}）</Typography>
            <TextField select size="small" value={tStatus} onChange={(e) => { setTStatus(e.target.value); setTPage(1) }} sx={{ width: 120 }}>
              <MenuItem value="">全部状态</MenuItem>
              <MenuItem value="pending">等待</MenuItem>
              <MenuItem value="running">运行中</MenuItem>
              <MenuItem value="success">成功</MenuItem>
              <MenuItem value="failed">失败</MenuItem>
            </TextField>
          </Box>

          {/* 目标明细表 */}
          <TableContainer component={Paper} sx={{ maxHeight: 360 }}>
            <Table size="small" stickyHeader>
              <TableHead>
                <TableRow>
                  <TableCell>主机名</TableCell>
                  <TableCell>系统</TableCell>
                  <TableCell>IP</TableCell>
                  <TableCell>远程用户</TableCell>
                  <TableCell>状态</TableCell>
                  <TableCell>错误信息</TableCell>
                  <TableCell align="right">操作</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {loading && targets.length === 0 ? (
                  <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
                ) : targets.length === 0 ? (
                  <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无目标</TableCell></TableRow>
                ) : (
                  targets.map((t) => (
                    <TableRow key={t.id} hover>
                      <TableCell sx={{ fontWeight: 600 }}>{t.hostname}</TableCell>
                      <TableCell>{osTag(t.os_type)}</TableCell>
                      <TableCell>{t.ip || '-'}</TableCell>
                      <TableCell>{t.remote_user || '-'}</TableCell>
                      <TableCell>{targetChip(t.status)}</TableCell>
                      <TableCell sx={{ maxWidth: 220 }}>
                        {t.error_msg ? (
                          <Tooltip title={t.error_msg}>
                            <Typography variant="caption" sx={{ color: '#F87171', display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', cursor: 'help' }}>
                              {t.error_msg}
                            </Typography>
                          </Tooltip>
                        ) : (
                          <Typography variant="caption" color="text.secondary">-</Typography>
                        )}
                      </TableCell>
                      <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                        <Tooltip title="查看日志">
                          <IconButton size="small" onClick={() => void openLog(t)}><ArticleIcon fontSize="small" /></IconButton>
                        </Tooltip>
                        <Tooltip title={t.status === 'failed' ? '重试' : '仅失败可重试'}>
                          <span>
                            <IconButton size="small" color="warning" disabled={t.status !== 'failed'} onClick={() => setRetryTarget(t)}>
                              <ReplayIcon fontSize="small" />
                            </IconButton>
                          </span>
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
            count={targetTotal}
            page={tPage - 1}
            rowsPerPage={tSize}
            onPageChange={(_, p) => setTPage(p + 1)}
            onRowsPerPageChange={(e) => { setTSize(Number(e.target.value)); setTPage(1) }}
            rowsPerPageOptions={[10, 20, 50]}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose}>关闭</Button>
        </DialogActions>

        {/* 日志对话框 */}
        <Dialog open={logOpen} onClose={() => setLogOpen(false)} maxWidth="md" fullWidth>
          <DialogTitle>安装日志 — {logTarget?.hostname}</DialogTitle>
          <DialogContent sx={{ pt: '16px !important' }}>
            {logLoading ? (
              <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>加载中…</Typography>
            ) : logData ? (
              <Box>
                <Box sx={{ display: 'flex', gap: 1, mb: 1, alignItems: 'center', flexWrap: 'wrap' }}>
                  {targetChip(logData.status)}
                  {logData.error_msg ? <Typography variant="caption" sx={{ color: '#F87171' }}>{logData.error_msg}</Typography> : null}
                </Box>
                <Paper variant="outlined" sx={{ p: 1.5, bgcolor: 'rgba(0,0,0,0.45)', maxHeight: 400, overflow: 'auto' }}>
                  <pre style={{ margin: 0, fontFamily: '"JetBrains Mono", monospace', fontSize: 12, lineHeight: 1.6, whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
                    {logData.log || '（暂无日志）'}
                  </pre>
                </Paper>
              </Box>
            ) : (
              <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>日志为空</Typography>
            )}
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setLogOpen(false)}>关闭</Button>
          </DialogActions>
        </Dialog>

        {/* 重试确认 */}
        <ConfirmDialog
          open={!!retryTarget}
          title="重试安装"
          content={`确定对「${retryTarget?.hostname}」(${retryTarget?.ip}) 重新发起安装？`}
          confirmText="重试"
          color="primary"
          busy={retrying}
          onClose={() => setRetryTarget(null)}
          onConfirm={() => void doRetry()}
        />
      </Dialog>
      {node}
    </>
  )
}

// ========== 通用确认对话框 ==========
function ConfirmDialog({ open, title, content, confirmText = '确认', color = 'error', busy = false, onClose, onConfirm }: {
  open: boolean
  title: string
  content: string
  confirmText?: string
  color?: 'primary' | 'error'
  busy?: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  return (
    <Dialog open={open} onClose={busy ? undefined : onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent sx={{ pt: '16px !important' }}>
        <Typography variant="body2" sx={{ whiteSpace: 'pre-line' }}>{content}</Typography>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>取消</Button>
        <Button variant="contained" color={color} disabled={busy} onClick={onConfirm}>
          {busy ? '处理中…' : confirmText}
        </Button>
      </DialogActions>
    </Dialog>
  )
}
