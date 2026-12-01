// API 封装：对接 dsms-server /api/v1，token 管理 + 轮询友好

const TOKEN_KEY = 'dsms_dash_token'
const USER_KEY = 'dsms_dash_user'
const EXPIRES_KEY = 'dsms_dash_expires_at'

export interface ApiResp<T> {
  code: string
  message: string
  data: T
  request_id: string
}

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY)
}
export function setToken(token: string, expiresIn?: number): void {
  localStorage.setItem(TOKEN_KEY, token)
  if (expiresIn && expiresIn > 0) {
    localStorage.setItem(EXPIRES_KEY, String(Date.now() + expiresIn * 1000))
  } else {
    localStorage.removeItem(EXPIRES_KEY)
  }
}
export function getExpiresAt(): number | null {
  const v = localStorage.getItem(EXPIRES_KEY)
  return v ? Number(v) : null
}
export function getUserName(): string {
  return localStorage.getItem(USER_KEY) || ''
}
export function setUserName(name: string): void {
  localStorage.setItem(USER_KEY, name)
}
export function clearAuth(): void {
  localStorage.removeItem(TOKEN_KEY)
  localStorage.removeItem(USER_KEY)
  localStorage.removeItem(EXPIRES_KEY)
}

async function request<T>(path: string, init?: RequestInit): Promise<ApiResp<T>> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(init?.headers as Record<string, string> | undefined),
  }
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`

  const resp = await fetch(`/api/v1${path}`, { ...init, headers })
  if (resp.status === 401) {
    clearAuth()
    window.dispatchEvent(new CustomEvent('dsms:unauthorized'))
  }
  return (await resp.json()) as ApiResp<T>
}

// ========== 类型定义（与后端 JSON 对齐） ==========

export interface GroupStat {
  group_id: number
  group_name: string
  total: number
  online: number
}

export interface Overview {
  total_servers: number
  online_servers: number
  offline_servers: number
  disabled_servers: number
  total_tasks: number
  enabled_tasks: number
  bound_tasks: number
  unacked_alerts: number
  alert_by_severity: Record<string, number>
  group_stats: GroupStat[]
  avg_cpu: number
  avg_mem: number
  avg_disk: number
  executing_servers: number
  load_distribution: Record<string, number>
}

export interface ServerRealtime {
  server_id: string
  hostname: string
  ip: string
  status: string
  group_id: number
  cpu_usage: number
  mem_usage: number
  disk_usage: number
  load_status: string
  last_beat_ts: number
  task_id?: string
}

export interface TrendPoint {
  ts: string
  cpu_avg: number
  cpu_max: number
  mem_avg: number
  mem_max: number
  disk_avg: number
  disk_max: number
  load_1m: number
  net_rx_sum: number
  net_tx_sum: number
}

export interface ServerTrend {
  server_id: string
  hostname: string
  interval: string
  samples: TrendPoint[]
}

export interface GroupTrend {
  group_id: number
  group_name: string
  server_count: number
  interval: string
  samples: TrendPoint[]
}

export interface LoadEvent {
  ts: string
  server_id: string
  event_type: string
  cpu_usage: number
  load_1m: number
  load_5m: number
  load_15m: number
  message: string
}

export interface Alert {
  id: number
  alert_type: string
  server_id: string
  metric: string
  value: string
  threshold: string
  severity: string
  message: string
  acknowledged: number
  created_at: string
}

export interface PageResp<T> {
  total: number
  page: number
  page_size: number
  items: T[]
}

// 大屏服务器选择下拉所需的轻量服务器字段
export interface ServerOption {
  server_id: string
  hostname: string
  ip?: string
  group_id?: number
}

export interface LoginUser {
  id: number
  username: string
  email: string
  status: number
  must_change_pwd: number
  last_login_at?: string
  created_at: string
  updated_at: string
}

export interface LoginResp {
  access_token: string
  refresh_token: string
  expires_in: number
  user_info: {
    user: LoginUser
    roles: string[]
    permissions: string[]
    group_ids: number[]
  }
}

// ========== 接口 ==========

export const authApi = {
  login: (username: string, password: string) =>
    request<LoginResp>('/admin/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
}

export const monitorApi = {
  overview: () => request<Overview>('/admin/monitor/overview'),
  realtime: () => request<ServerRealtime[]>('/admin/monitor/realtime'),
  trend: (serverId: string, minutes = 60, interval = '5m') =>
    request<ServerTrend>(
      `/admin/monitor/servers/${serverId}/trend?minutes=${minutes}&interval=${interval}`,
    ),
  groupTrend: (groupId = 0, minutes = 60, interval = '5m') =>
    request<GroupTrend>(
      `/admin/monitor/groups/${groupId}/trend?minutes=${minutes}&interval=${interval}`,
    ),
  loadEvents: (minutes = 1440, limit = 50) =>
    request<LoadEvent[]>(`/admin/monitor/load-events?minutes=${minutes}&limit=${limit}`),
  alerts: (page = 1, size = 20, acked?: number) =>
    request<PageResp<Alert>>(
      `/admin/monitor/alerts?page=${page}&size=${size}${acked === undefined ? '' : `&acknowledged=${acked}`}`,
    ),
  taskExecutions: (params: { server_id?: string; task_id?: string; status?: string; minutes?: number; page?: number; size?: number }) => {
    const q = new URLSearchParams()
    if (params.server_id) q.set('server_id', params.server_id)
    if (params.task_id) q.set('task_id', params.task_id)
    if (params.status) q.set('status', params.status)
    if (params.minutes) q.set('minutes', String(params.minutes))
    if (params.page) q.set('page', String(params.page))
    if (params.size) q.set('size', String(params.size))
    return request<PageResp<TaskExecutionRecord>>(`/admin/monitor/task-executions?${q.toString()}`)
  },
}

export const serverApi = {
  list: () => request<PageResp<ServerOption>>('/admin/servers?page=1&size=100'),
  groups: () => request<ServerGroup[]>('/admin/servers/groups/list'),
  /**
   * 按组分页拉取全部服务器（后端单页上限 200，循环翻页直到取完）。
   * 供大屏「资源使用趋势」服务器选择下拉使用，避免单页截断导致找不到服务器。
   */
  listAllByGroup: async (groupId: number): Promise<ServerOption[]> => {
    const all: ServerOption[] = []
    const size = 200
    let page = 1
    const maxPages = 100 // 安全上限 20000 台，防止异常死循环
    while (page <= maxPages) {
      const r = await request<PageResp<ServerOption>>(
        `/admin/servers?page=${page}&size=${size}&group_id=${groupId}`,
      )
      const items = r.data?.items || []
      all.push(...items)
      if (items.length < size) break
      page++
    }
    return all
  },
}

// ========== 管理端类型（与后端 /api/v1/admin/* 对齐） ==========

export interface ServerGroup {
  id: number
  group_name: string
  description?: string
  created_at: string
  updated_at: string
}

export interface ManagedServer {
  id: number
  server_id: string
  hostname: string
  os_info?: string
  arch?: string
  ip?: string
  mac?: string
  cpu_cores?: number
  mem_total_mb?: number
  disk_total_gb?: number
  description?: string
  status: number // 1启用 0禁用
  group_id?: number
  last_heartbeat_at?: string
  client_version?: string
  registered_at?: string
  approved_at?: string
  created_at: string
  updated_at: string
  online?: boolean
  load_status?: string
  cpu_usage?: number
  mem_usage?: number
  disk_usage?: number
  task_id?: string
  task_name?: string
}

// 客户端注册审批记录（F2.2/F2.3，对应后端 auth_requests 表）
export interface AuthRequestItem {
  id: number
  register_id: string
  hostname: string
  os_info?: string
  arch?: string
  ip?: string
  mac?: string
  cpu_cores?: number
  mem_total_mb?: number
  disk_total_gb?: number
  client_version?: string
  status: string // pending / approved / rejected / expired
  server_id?: string
  reject_reason?: string
  approved_by?: number
  approved_at?: string
  created_at: string
}

export interface ServerDetailResp {
  server: ManagedServer
  online: boolean
  realtime?: {
    server_id: string
    hostname: string
    status: string
    cpu_usage: number
    mem_usage: number
    disk_usage: number
    load_status: string
    last_beat_ts: number
  }
  task?: TaskBrief
}

export interface TaskBrief {
  task_id: string
  task_name: string
  process_name: string
  status: number
}

export interface CreateServerPayload {
  hostname?: string
  os_info?: string
  arch?: string
  ip?: string
  mac?: string
  cpu_cores?: number
  mem_total_mb?: number
  disk_total_gb?: number
  description?: string
  group_id?: number
}

export interface ManagedTask {
  id: number
  task_id: string
  task_name: string
  package_id?: number
  process_name: string
  cpu_min: number
  cpu_max: number
  mem_min: number
  mem_max: number
  duration: number
  status: number // 0禁用 1启用 2暂停
  run_start?: string // 每日运行开始 "HH:MM"，空=全天
  run_end?: string // 每日运行结束 "HH:MM"，空=全天
  args?: string
  env?: string
  description?: string
  created_at: string
  updated_at: string
  bound_servers?: number
}

export interface TaskDetailResp {
  task: ManagedTask
  bound_servers: TaskBoundServer[]
  package_name?: string
  package_version?: string
  package_os_arch?: string // linux-arm64/linux-amd64/windows-amd64，绑定下拉按此过滤兼容服务器
}

export interface TaskBoundServer {
  server_id: string
  hostname: string
  ip: string
  online: boolean
  bound_at?: string
}

export interface TaskExecutionRecord {
  server_id: string
  hostname: string
  task_id: string
  task_name: string
  process_name: string
  status: string
  elapsed_sec: number
  cpu_usage: number
  mem_usage: number
  pid: number
  ts: string
}

export interface CreateTaskPayload {
  task_name: string
  package_id?: number
  process_name: string
  cpu_min: number
  cpu_max: number
  mem_min: number
  mem_max: number
  duration: number
  status: number
  // 每日运行时间段 "HH:MM"：两者须同时填写或同时留空（空=全天）；
  // 更新时传空串 "" 表示清除时间段（后端 *string 语义）
  run_start?: string
  run_end?: string
  args?: string[]
  env?: Record<string, string>
  description?: string
}

export interface TaskPackageItem {
  id: number
  package_name: string
  version: string
  source: string
  os_arch: string
  file_size: number
  sha256: string
  description?: string
  is_latest: number
  uploaded_at: string
  created_at: string
  task_refs?: number
}

export interface UserItem {
  id: number
  username: string
  email?: string
  status: number
  must_change_pwd?: number
  last_login_at?: string
  created_at: string
  updated_at: string
  roles?: string[]
}

export interface RoleItem {
  id: number
  role_name: string
  description?: string
  is_builtin: number
  created_at: string
  updated_at: string
}

export interface RoleDetailResp extends RoleItem {
  permission_ids: number[]
  group_ids: number[]
}

export interface PermissionItem {
  id: number
  permission_key: string
  module: string
  description?: string
}

export interface AuditLogItem {
  id: number
  user_id?: number
  username?: string
  action: string
  target_type?: string
  target_id?: string
  target_name?: string
  detail?: string
  source_ip?: string
  request_id?: string
  created_at: string
}

export interface ConfigItem {
  config_key: string
  config_value?: string
  description?: string
  updated_by?: number
  updated_at?: string
}

// ========== 批量操作结果（对应后端 service.BatchOperationResult / BatchSetGroupResult） ==========
export interface BatchOperationResult {
  total: number
  succeeded: number
  failed: number
  errors?: { id: number; error: string }[]
}

export interface BatchSetGroupResult {
  total: number
  succeeded: number
  failed: number
  errors?: { server_id: string; error: string }[]
}

// ========== 管理端接口 ==========

export const serverAdminApi = {
  list: (params: { page: number; size: number; keyword?: string; status?: string; group_id?: string }) => {
    const q = new URLSearchParams({
      page: String(params.page),
      size: String(params.size),
    })
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.status) q.set('status', params.status)
    if (params.group_id) q.set('group_id', params.group_id)
    return request<PageResp<ManagedServer>>(`/admin/servers?${q.toString()}`)
  },
  detail: (serverId: string) => request<ServerDetailResp>(`/admin/servers/${serverId}`),
  create: (payload: CreateServerPayload) =>
    request<unknown>('/admin/servers', { method: 'POST', body: JSON.stringify(payload) }),
  update: (serverId: string, payload: Partial<CreateServerPayload> & { status?: number }) =>
    request<unknown>(`/admin/servers/${serverId}`, { method: 'PUT', body: JSON.stringify(payload) }),
  remove: (serverId: string) =>
    request<unknown>(`/admin/servers/${serverId}`, { method: 'DELETE' }),
  groups: () => request<ServerGroup[]>('/admin/servers/groups/list'),
  createGroup: (payload: { group_name: string; description?: string }) =>
    request<unknown>('/admin/servers/groups/create', { method: 'POST', body: JSON.stringify(payload) }),
  updateGroup: (id: number, payload: { group_name?: string; description?: string }) =>
    request<unknown>(`/admin/servers/groups/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteGroup: (id: number) => request<unknown>(`/admin/servers/groups/${id}`, { method: 'DELETE' }),
  setGroupBatch: (serverIds: string[], groupId: number) =>
    request<BatchSetGroupResult>('/admin/servers/group-batch', {
      method: 'POST',
      body: JSON.stringify({ server_ids: serverIds, group_id: groupId }),
    }),
}

// ========== 客户端注册审批（F2.2 未认证列表 / F2.3 审批操作） ==========
export const authAdminApi = {
  approvals: (params: { page: number; size: number; status?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.status) q.set('status', params.status)
    return request<PageResp<AuthRequestItem>>(`/admin/auth/approvals?${q.toString()}`)
  },
  approve: (id: number) =>
    request<{ server_id: string; hostname: string; message: string }>('/admin/auth/approve', {
      method: 'POST',
      body: JSON.stringify({ id }),
    }),
  reject: (id: number, reason: string) =>
    request<unknown>('/admin/auth/reject', { method: 'POST', body: JSON.stringify({ id, reason }) }),
  approveBatch: (ids: number[]) =>
    request<BatchOperationResult>('/admin/auth/approve-batch', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),
  rejectBatch: (ids: number[], reason: string) =>
    request<BatchOperationResult>('/admin/auth/reject-batch', {
      method: 'POST',
      body: JSON.stringify({ ids, reason }),
    }),
  revoke: (serverId: string) =>
    request<unknown>('/admin/auth/revoke', { method: 'POST', body: JSON.stringify({ server_id: serverId }) }),
}

export const taskAdminApi = {
  list: (params: { page: number; size: number; keyword?: string; status?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.status) q.set('status', params.status)
    return request<PageResp<ManagedTask>>(`/admin/tasks?${q.toString()}`)
  },
  detail: (taskId: string) => request<TaskDetailResp>(`/admin/tasks/${taskId}`),
  create: (payload: CreateTaskPayload) =>
    request<unknown>('/admin/tasks', { method: 'POST', body: JSON.stringify(payload) }),
  update: (taskId: string, payload: Partial<CreateTaskPayload>) =>
    request<unknown>(`/admin/tasks/${taskId}`, { method: 'PUT', body: JSON.stringify(payload) }),
  remove: (taskId: string) => request<unknown>(`/admin/tasks/${taskId}`, { method: 'DELETE' }),
  bind: (taskId: string, serverId: string) =>
    request<unknown>(`/admin/tasks/${taskId}/bind`, { method: 'POST', body: JSON.stringify({ server_id: serverId }) }),
  unbind: (taskId: string, serverId: string) =>
    request<unknown>(`/admin/tasks/${taskId}/unbind`, { method: 'POST', body: JSON.stringify({ server_id: serverId }) }),
  // 暂停（启用→暂停）：客户端跑完当前正在执行的任务后不再接收新任务
  pause: (taskId: string) =>
    request<unknown>(`/admin/tasks/${taskId}/pause`, { method: 'POST' }),
  // 恢复（暂停/禁用→启用）：继续向绑定且未完成的服务器分发任务
  resume: (taskId: string) =>
    request<unknown>(`/admin/tasks/${taskId}/resume`, { method: 'POST' }),
}

export const packageAdminApi = {
  list: (params: { page: number; size: number; keyword?: string; source?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.source) q.set('source', params.source)
    return request<PageResp<TaskPackageItem>>(`/admin/packages?${q.toString()}`)
  },
  detail: (id: number) => request<TaskPackageItem>(`/admin/packages/${id}`),
  upload: (payload: { package_name: string; version: string; os_arch: string; description?: string }, file: File) => {
    const form = new FormData()
    form.append('package_name', payload.package_name)
    form.append('version', payload.version)
    form.append('os_arch', payload.os_arch)
    if (payload.description) form.append('description', payload.description)
    form.append('file', file)
    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) headers.Authorization = `Bearer ${token}`
    return fetch('/api/v1/admin/packages/upload', { method: 'POST', headers, body: form }).then((r) => r.json()) as Promise<ApiResp<TaskPackageItem>>
  },
  remove: (id: number) => request<unknown>(`/admin/packages/${id}`, { method: 'DELETE' }),
}

export const userAdminApi = {
  list: (params: { page: number; size: number; keyword?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.keyword) q.set('keyword', params.keyword)
    return request<PageResp<UserItem>>(`/admin/users?${q.toString()}`)
  },
  create: (payload: { username: string; password: string; email?: string; role_ids?: number[] }) =>
    request<unknown>('/admin/users', { method: 'POST', body: JSON.stringify(payload) }),
  update: (id: number, payload: { email?: string; status?: number; role_ids?: number[] }) =>
    request<unknown>(`/admin/users/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  resetPassword: (id: number, password: string) =>
    request<unknown>(`/admin/users/${id}/reset-password`, { method: 'POST', body: JSON.stringify({ password }) }),
  remove: (id: number) => request<unknown>(`/admin/users/${id}`, { method: 'DELETE' }),
}

export const roleAdminApi = {
  list: () => request<RoleItem[]>('/admin/roles'),
  permissions: () => request<PermissionItem[]>('/admin/roles/permissions'),
  detail: (id: number) => request<RoleDetailResp>(`/admin/roles/${id}`),
  create: (payload: { role_name: string; description?: string; permission_ids?: number[]; group_ids?: number[] }) =>
    request<unknown>('/admin/roles', { method: 'POST', body: JSON.stringify(payload) }),
  update: (id: number, payload: { role_name?: string; description?: string; permission_ids?: number[]; group_ids?: number[] }) =>
    request<unknown>(`/admin/roles/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  remove: (id: number) => request<unknown>(`/admin/roles/${id}`, { method: 'DELETE' }),
}

export const auditApi = {
  list: (params: { page: number; size: number; action?: string; target_type?: string; username?: string; start_time?: string; end_time?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.action) q.set('action', params.action)
    if (params.target_type) q.set('target_type', params.target_type)
    if (params.username) q.set('username', params.username)
    if (params.start_time) q.set('start_time', params.start_time)
    if (params.end_time) q.set('end_time', params.end_time)
    return request<PageResp<AuditLogItem>>(`/admin/audit/logs?${q.toString()}`)
  },
}

export const configAdminApi = {
  list: () => request<ConfigItem[]>('/admin/configs'),
  update: (key: string, value: string) =>
    request<unknown>(`/admin/configs/${key}`, { method: 'PUT', body: JSON.stringify({ config_value: value }) }),
  remove: (key: string) => request<unknown>(`/admin/configs/${key}`, { method: 'DELETE' }),
}

// ========== 批量安装（客户端下发安装）类型与接口 ==========

/**
 * 导入文件预览行。
 * has_password/has_sudo_password：仅用于预览表格展示，永不渲染密码明文到 DOM。
 * password/sudo_password：该行 CSV 中的密码明文，随预览响应回传前端持有，
 * 创建任务时按行回传后端用于按行加密落库；不落库、不写日志，仅本会话内存持有。
 */
export interface ImportPreviewRow {
  line_no: number
  hostname: string
  os_type: string // linux / windows
  ip: string
  port: number
  remote_user: string
  has_password: boolean
  has_sudo_password: boolean
  password: string
  sudo_password: string
  valid: boolean
  errors: string[]
}

/** 导入文件解析结果 */
export interface ImportPreview {
  filename: string
  total: number
  valid_count: number
  rows: ImportPreviewRow[]
}

/** 批量安装任务 */
export interface BatchInstallJob {
  id: number
  job_name: string
  total: number
  success: number
  failed: number
  status: string // pending / running / completed / partial / failed
  auto_approve: number // 1 自动审批 0 手动
  created_by?: number
  created_at: string
  updated_at: string
  finished_at?: string
}

/** 批量安装目标 */
export interface BatchInstallTarget {
  id: number
  job_id: number
  hostname: string
  os_type: string // linux / windows
  ip: string
  port: number
  remote_user: string
  status: string // pending / running / success / failed
  error_msg?: string
  server_id?: string
  started_at?: string
  finished_at?: string
  created_at: string
  updated_at: string
}

/** 目标安装日志 */
export interface TargetLog {
  target_id: number
  job_id: number
  hostname: string
  status: string
  error_msg?: string
  log: string
}

/** 创建任务时单行请求体（密码为明文，由用户本页输入） */
export interface CreateBatchInstallRow {
  line_no: number
  hostname: string
  os_type: string
  ip: string
  port: number
  remote_user: string
  password: string
  sudo_password: string
}

/** 创建批量安装任务请求体 */
export interface CreateBatchInstallRequest {
  job_name: string
  auto_approve: number
  rows: CreateBatchInstallRow[]
}

/** 任务详情 + 目标分页 */
export interface BatchInstallDetail {
  job: BatchInstallJob
  targets: PageResp<BatchInstallTarget>
}

/** 批量安装 API（8 个端点，全部位于 /api/v1/admin/installs） */
export const installApi = {
  /** 1. 解析导入文件（multipart/form-data，字段名 file） */
  parse: async (file: File): Promise<ApiResp<ImportPreview>> => {
    const form = new FormData()
    form.append('file', file)
    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) headers.Authorization = `Bearer ${token}`
    return fetch('/api/v1/admin/installs/parse', { method: 'POST', headers, body: form }).then((r) => r.json()) as Promise<ApiResp<ImportPreview>>
  },
  /** 2. 创建并启动批量安装任务 */
  create: (payload: CreateBatchInstallRequest) =>
    request<{ job_id: number }>('/admin/installs', { method: 'POST', body: JSON.stringify(payload) }),
  /** 3. 任务列表（status 可选：pending/running/completed/partial/failed） */
  list: (params: { page: number; size: number; status?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.status) q.set('status', params.status)
    return request<PageResp<BatchInstallJob>>(`/admin/installs?${q.toString()}`)
  },
  /** 4. 任务详情 + 目标分页（status 可选：pending/running/success/failed） */
  detail: (id: number, params: { page: number; size: number; status?: string }) => {
    const q = new URLSearchParams({ page: String(params.page), size: String(params.size) })
    if (params.status) q.set('status', params.status)
    return request<BatchInstallDetail>(`/admin/installs/${id}?${q.toString()}`)
  },
  /** 5. 目标安装日志 */
  log: (id: number, targetId: number) =>
    request<TargetLog>(`/admin/installs/${id}/targets/${targetId}/log`),
  /** 6. 重试失败目标 */
  retry: (id: number, targetId: number) =>
    request<unknown>(`/admin/installs/${id}/targets/${targetId}/retry`, { method: 'POST' }),
  /** 7. 删除任务（仅终态可删） */
  remove: (id: number) =>
    request<unknown>(`/admin/installs/${id}`, { method: 'DELETE' }),
  /**
   * 8. 下载批量安装导入模板（CSV）
   * 该端点返回的是文件流（text/csv + Content-Disposition: attachment），
   * 不是 {code,message,data} JSON 信封，因此不能使用通用 request<T>()，
   * 改为原生 fetch + blob + ObjectURL 触发浏览器下载（token 在 localStorage，无法用直链 <a href>）。
   * 失败时 throw Error，由调用方统一 catch (e) { fail(bizError(e)) } 处理。
   */
  downloadTemplate: async (): Promise<void> => {
    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) headers.Authorization = `Bearer ${token}`

    const resp = await fetch('/api/v1/admin/installs/template', { method: 'GET', headers })
    if (resp.status === 401) {
      clearAuth()
      window.dispatchEvent(new CustomEvent('dsms:unauthorized'))
      throw new Error('登录已过期，请重新登录')
    }
    if (!resp.ok) {
      // 业务错误（如无权限）仍是 JSON 信封，尽量透传后端 message
      let message = `下载模板失败（HTTP ${resp.status}）`
      try {
        const data = (await resp.json()) as ApiResp<unknown>
        if (data && data.message) message = data.message
      } catch {
        // 响应体非 JSON（纯文本错误页）时保留默认提示
      }
      throw new Error(resp.status === 403 ? '无权限' : message)
    }

    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'batch_install_template.csv'
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    // Firefox 下载管理器异步取 blob，立即 revoke 会导致下载失败/0 字节；延迟 1s 再释放
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  },
}

// ========== 品牌配置类型与接口 ==========

/** 品牌配置前端类型 */
export interface BrandingConfig {
  platform_name: string
  company_name: string
  company_name_en: string
  login_description: string
  primary_color: string
  bg_color: string
  text_color: string
  icon_color: string
  logo_url: string
  favicon_url: string
  service_phone: string
  sales_phone: string
  support_email: string
}

/** 默认品牌配置（回退值）— 宇宙玻璃态紫罗兰 */
export const DEFAULT_BRANDING: BrandingConfig = {
  platform_name: 'DSMS 分布式调度管理系统',
  company_name: '',
  company_name_en: '',
  login_description: '请登录',
  primary_color: '#7C3AED',
  bg_color: '#0A0B1A',
  text_color: '#F8FAFC',
  icon_color: '#7C3AED',
  logo_url: '',
  favicon_url: '',
  service_phone: '',
  sales_phone: '',
  support_email: '',
}

/** 品牌配置 API 封装 */
export const brandingApi = {
  /**
   * 获取所有 branding.* 配置，合并为 BrandingConfig 对象
   * 使用 DEFAULT_BRANDING 作为默认值，用 API 返回值覆盖
   */
  get: async (): Promise<BrandingConfig> => {
    const resp = await configAdminApi.list()
    if (resp.code !== 'SUCCESS' || !resp.data) {
      return DEFAULT_BRANDING
    }

    const config: BrandingConfig = { ...DEFAULT_BRANDING }
    const keyMap: Record<string, keyof BrandingConfig> = {
      'branding.platform_name': 'platform_name',
      'branding.company_name': 'company_name',
      'branding.company_name_en': 'company_name_en',
      'branding.login_description': 'login_description',
      'branding.primary_color': 'primary_color',
      'branding.bg_color': 'bg_color',
      'branding.text_color': 'text_color',
      'branding.icon_color': 'icon_color',
      'branding.logo_url': 'logo_url',
      'branding.favicon_url': 'favicon_url',
      'branding.service_phone': 'service_phone',
      'branding.sales_phone': 'sales_phone',
      'branding.support_email': 'support_email',
    }

    for (const item of resp.data) {
      const mappedKey = keyMap[item.config_key]
      if (mappedKey && item.config_value !== undefined && item.config_value !== null) {
        ;(config as unknown as Record<string, string>)[mappedKey] = item.config_value
      }
    }

    return config
  },

  /**
   * 批量保存品牌配置
   * 遍历 config 的每个 key，对每个非空值调用 PUT /api/v1/admin/configs/branding.xxx
   */
  save: async (config: Partial<BrandingConfig>): Promise<void> => {
    const keyMap: Record<string, string> = {
      platform_name: 'branding.platform_name',
      company_name: 'branding.company_name',
      company_name_en: 'branding.company_name_en',
      login_description: 'branding.login_description',
      primary_color: 'branding.primary_color',
      bg_color: 'branding.bg_color',
      text_color: 'branding.text_color',
      icon_color: 'branding.icon_color',
      logo_url: 'branding.logo_url',
      favicon_url: 'branding.favicon_url',
      service_phone: 'branding.service_phone',
      sales_phone: 'branding.sales_phone',
      support_email: 'branding.support_email',
    }

    const promises: Promise<unknown>[] = []
    for (const [fieldKey, value] of Object.entries(config)) {
      if (value === undefined || value === null) {
        continue
      }
      const configKey = keyMap[fieldKey]
      if (!configKey) {
        continue
      }
      promises.push(configAdminApi.update(configKey, String(value)))
    }
    await Promise.all(promises)
  },

  /**
   * 上传品牌图片
   * @param file 图片文件
   * @param type 'logo' 或 'favicon'
   * @returns { url: "/static/branding/xxx.png" }
   */
  upload: async (file: File, type: 'logo' | 'favicon'): Promise<{ url: string }> => {
    const form = new FormData()
    form.append('file', file)
    form.append('type', type)

    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) {
      headers.Authorization = `Bearer ${token}`
    }

    const resp = await fetch('/api/v1/admin/configs/branding/upload', {
      method: 'POST',
      headers,
      body: form,
    })
    const data = (await resp.json()) as ApiResp<{ url: string }>
    if (data.code !== 'SUCCESS') {
      throw new Error(data.message || '上传失败')
    }
    return data.data
  },
}
