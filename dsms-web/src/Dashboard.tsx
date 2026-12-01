import { useEffect, useMemo, useState } from 'react'
import {
  clearAuth,
  getUserName,
  monitorApi,
  serverApi,
  type Alert,
  type ApiResp,
  type GroupTrend,
  type LoadEvent,
  type Overview,
  type ServerOption,
  type ServerRealtime,
  type ServerTrend,
} from './api'
import { useBranding } from './contexts/BrandingContext'
import { useThemeMode } from './contexts/ThemeModeContext'
import { usePolling } from './hooks/usePolling'
import EChart, { PALETTE, chartTheme } from './components/EChart'
import ServerSearchSelect from './components/ServerSearchSelect'
import dayjs from 'dayjs'
import GridLayout, { WidthProvider, type Layout } from 'react-grid-layout'
import 'react-grid-layout/css/styles.css'
import 'react-resizable/css/styles.css'

const ReactGrid = WidthProvider(GridLayout)

// ========== 顶栏 ==========
function Header() {
  const { branding } = useBranding()
  const [now, setNow] = useState(dayjs())
  useEffect(() => {
    const t = setInterval(() => setNow(dayjs()), 1000)
    return () => clearInterval(t)
  }, [])
  const logout = () => {
    clearAuth()
    window.location.reload()
  }
  return (
    <header className="dash-header">
      <div className="header-title">
        <span className="header-pulse" />
        <span className="title-main">{branding.platform_name}</span>
        <span className="title-sub">{branding.company_name_en || '监控大屏 · MONITORING'}</span>
      </div>
      <div className="header-right">
        <span className="header-clock">{now.format('YYYY-MM-DD HH:mm:ss')}</span>
        <span>{getUserName()}</span>
        <button className="btn-ghost btn-sm" onClick={() => (window.location.href = '/admin/servers')}>
          管理控制台
        </button>
        <button className="btn-ghost btn-sm" onClick={logout}>
          退出
        </button>
      </div>
    </header>
  )
}

// ========== 指标卡 ==========
function StatCards({ ov }: { ov: Overview }) {
  const cards = [
    { label: '服务器总数', value: ov.total_servers, color: PALETTE.cyan, grad: 'linear-gradient(135deg, #06B6D4 0%, #22D3EE 100%)' },
    { label: '在线服务器', value: ov.online_servers, color: PALETTE.green, grad: 'linear-gradient(135deg, #34D399 0%, #10B981 100%)' },
    { label: '任务总数', value: ov.total_tasks, color: PALETTE.blue, grad: 'linear-gradient(135deg, #60A5FA 0%, #3B82F6 100%)' },
    { label: '已绑定任务', value: ov.bound_tasks, color: PALETTE.violet, grad: 'linear-gradient(135deg, #7C3AED 0%, #A78BFA 100%)' },
    { label: '未确认告警', value: ov.unacked_alerts, color: PALETTE.red, grad: 'linear-gradient(135deg, #EC4899 0%, #F87171 100%)' },
    { label: '平均 CPU', value: ov.avg_cpu, suffix: '%', color: PALETTE.violet, grad: 'linear-gradient(135deg, #7C3AED 0%, #A78BFA 100%)' },
    { label: '平均内存', value: ov.avg_mem, suffix: '%', color: PALETTE.cyan, grad: 'linear-gradient(135deg, #06B6D4 0%, #22D3EE 100%)' },
    { label: '平均磁盘', value: ov.avg_disk, suffix: '%', color: PALETTE.orange, grad: 'linear-gradient(135deg, #FBBF24 0%, #F59E0B 100%)' },
    { label: '执行中任务', value: ov.executing_servers, color: PALETTE.green, grad: 'linear-gradient(135deg, #34D399 0%, #10B981 100%)' },
  ]
  return (
    <div className="panel">
      <div className="panel-title">核心指标</div>
      <div className="stat-grid">
        {cards.map((c) => (
          <div key={c.label} className="stat-card">
            <div className="stat-value" style={{ background: c.grad, WebkitBackgroundClip: 'text', WebkitTextFillColor: 'transparent', backgroundClip: 'text' }}>
              {c.value}{c.suffix || ''}
            </div>
            <div className="stat-label">{c.label}</div>
          </div>
        ))}
      </div>
    </div>
  )
}

// ========== 服务器组分布（环形饼图） ==========
const GROUP_COLORS = [PALETTE.violet, PALETTE.pink, PALETTE.cyan, PALETTE.green, PALETTE.orange]

function GroupPie({ ov }: { ov: Overview }) {
  const { mode } = useThemeMode()
  const items = useMemo(
    () => ov.group_stats
      .filter((g) => g.total > 0)
      .map((g, i) => ({ name: g.group_name, value: g.total, color: GROUP_COLORS[i % GROUP_COLORS.length] })),
    [ov],
  )
  const option = useMemo(() => {
    const t = chartTheme(mode)
    return {
      tooltip: {
        trigger: 'item',
        backgroundColor: t.tooltipBg,
        borderColor: t.tooltipBorder,
        borderWidth: 1,
        textStyle: { color: t.tooltipText, fontSize: 12 },
        extraCssText: 'backdrop-filter: blur(12px); border-radius: 10px; box-shadow: 0 12px 36px -12px rgba(0,0,0,0.6);',
      },
      series: [
        {
          type: 'pie',
          radius: ['48%', '72%'],
          center: ['50%', '44%'],
          avoidLabelOverlap: true,
          itemStyle: { borderColor: t.pieBorder, borderWidth: 2 },
          // 分组名与数量改为右下角图例展示，圆环不再用指线引出标签
          label: { show: false },
          labelLine: { show: false },
          emphasis: { scale: true, scaleSize: 4, label: { show: false } },
          data: items.map((it) => ({
            name: it.name,
            value: it.value,
            itemStyle: { color: it.color },
          })),
        },
      ],
      graphic: {
        type: 'text',
        left: 'center',
        top: '38%',
        style: {
          text: `在线 ${ov.online_servers}`,
          fill: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: '#A78BFA' }, { offset: 0.55, color: '#F472B6' }, { offset: 1, color: '#22D3EE' }] } as any,
          fontSize: 22,
          fontWeight: 700,
          textAlign: 'center',
        },
      },
    } as echarts.EChartsOption
  }, [items, ov, mode])
  return (
    <div className="panel">
      <div className="panel-title">服务器组分布</div>
      <div className="panel-body">
        <div className="group-pie-chart">
          <EChart option={option} height="100%" />
        </div>
        <div className="group-pie-legend">
          {items.map((it) => (
            <div key={it.name} className="group-pie-legend-item">
              <span className="group-pie-legend-dot" style={{ background: it.color }} />
              <span className="group-pie-legend-name">{it.name}</span>
              <span className="group-pie-legend-count">{it.value}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

// ========== 告警级别分布（横向柱状图） ==========
function SeverityBar({ ov }: { ov: Overview }) {
  const { mode } = useThemeMode()
  const option = useMemo(() => {
    const t = chartTheme(mode)
    const sevOrder = ['critical', 'warning', 'info']
    const names: Record<string, string> = { critical: '严重', warning: '警告', info: '提示' }
    const grads: Record<string, object> = {
      critical: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: '#EC4899' }, { offset: 1, color: '#F87171' }] },
      warning: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: '#FBBF24' }, { offset: 1, color: '#F59E0B' }] },
      info: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: '#06B6D4' }, { offset: 1, color: '#22D3EE' }] },
    }
    const data = sevOrder.map((k) => ({ name: names[k] || k, value: ov.alert_by_severity[k] || 0, itemStyle: { color: grads[k] as any } }))
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        backgroundColor: t.tooltipBg,
        borderColor: t.tooltipBorder,
        textStyle: { color: t.tooltipText, fontSize: 12 },
        extraCssText: 'backdrop-filter: blur(12px); border-radius: 10px;',
      },
      grid: { left: 40, right: 20, top: 10, bottom: 24 },
      xAxis: { type: 'value', axisLabel: t.axisLabel, splitLine: t.splitLine },
      yAxis: { type: 'category', data: data.map((d) => d.name), axisLine: t.axisLine, axisLabel: t.axisLabel },
      series: [{ type: 'bar', barWidth: 14, data, itemStyle: { borderRadius: [0, 4, 4, 0] }, label: { show: true, position: 'right', color: t.labelDim } }],
    } as echarts.EChartsOption
  }, [ov, mode])
  return (
    <div className="panel">
      <div className="panel-title">告警级别分布</div>
      <div className="panel-body">
        <EChart option={option} height="100%" />
      </div>
    </div>
  )
}

// ========== 负载状态分布（饼图） ==========
function LoadPie({ ov }: { ov: Overview }) {
  const { mode } = useThemeMode()
  const option = useMemo(() => {
    const t = chartTheme(mode)
    const names: Record<string, string> = { normal: '正常', overloaded: '过载', paused: '暂停' }
    const colors: Record<string, string> = { normal: PALETTE.green, overloaded: PALETTE.red, paused: PALETTE.orange }
    const data = Object.entries(ov.load_distribution || {}).map(([k, v]) => ({
      name: names[k] || k,
      value: v,
      itemStyle: { color: colors[k] || PALETTE.cyan },
    }))
    return {
      tooltip: {
        trigger: 'item',
        backgroundColor: t.tooltipBg,
        borderColor: t.tooltipBorder,
        textStyle: { color: t.tooltipText, fontSize: 12 },
        extraCssText: 'backdrop-filter: blur(12px); border-radius: 10px;',
      },
      legend: {
        bottom: 0,
        textStyle: { color: t.legendText, fontSize: 11 },
        itemWidth: 10,
        itemHeight: 10,
      },
      series: [{
        type: 'pie',
        radius: ['48%', '72%'],
        center: ['50%', '44%'],
        itemStyle: { borderColor: t.pieBorder, borderWidth: 2 },
        label: { show: true, color: t.labelText, fontSize: 11, formatter: '{b}\n{c}' },
        data,
      }],
    } as echarts.EChartsOption
  }, [ov, mode])
  return (
    <div className="panel">
      <div className="panel-title">负载状态分布</div>
      <div className="panel-body">
        <EChart option={option} height="100%" />
      </div>
    </div>
  )
}

// ========== 资源趋势折线图 ==========
// 时间维度：60分钟 / 12小时 / 24小时 / 7天（降采样粒度与轮询间隔随窗口自适应）
const TIME_RANGES = [
  { label: '60分钟', minutes: 60, interval: '5m', poll: 60000 },
  { label: '12小时', minutes: 720, interval: '10m', poll: 120000 },
  { label: '24小时', minutes: 1440, interval: '15m', poll: 300000 },
  { label: '7天', minutes: 10080, interval: '1h', poll: 600000 },
  { label: '30天', minutes: 43200, interval: '1d', poll: 600000 },
] as const

// 支持的降采样粒度（与后端白名单一致；不支持的档位回退 5m）
const SUPPORTED_INTERVALS = new Set(['1m', '5m', '10m', '15m', '30m', '1h', '3h', '6h', '12h', '1d'])
const normInterval = (i: string) => (SUPPORTED_INTERVALS.has(i) ? i : '5m')

function TrendChart() {
  const { mode } = useThemeMode()
  const [groupId, setGroupId] = useState(-1) // -1 = 尚未确定默认分组
  const [serverId, setServerId] = useState('') // '' = 组汇总（聚合视图）
  const [timeIdx, setTimeIdx] = useState(0)

  // 加载分组列表
  const [groups] = usePolling(
    () => serverApi.groups().then((r) => r.data || []),
    600000,
    [],
  )

  // 分组列表就绪后，默认选中 default 组（找不到则取第一个）；不覆盖用户后续手动选择
  useEffect(() => {
    if (!groups || groups.length === 0) return
    if (groupId !== -1) return
    const def = groups.find((g) => g.group_name === 'default') || groups[0]
    setGroupId(def.id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [groups])

  // 选中分组后，按 group_id 从后端翻页拉取该组全部服务器（避免单页 100 条截断）
  const [groupServers, serversLoading] = usePolling<ServerOption[]>(
    () => (groupId > 0 ? serverApi.listAllByGroup(groupId) : Promise.resolve([])),
    60000,
    [groupId],
  )

  const groupName = groups?.find((g) => g.id === groupId)?.group_name || (groupId > 0 ? `分组 ${groupId}` : '')

  const tg = TIME_RANGES[timeIdx]
  const interval = normInterval(tg.interval)

  // serverId 为空 → 组聚合趋势；非空 → 单机趋势；分组未确定时不发请求
  const [trendResp] = usePolling<ApiResp<ServerTrend | GroupTrend>>(
    () => {
      if (groupId <= 0) return Promise.resolve(null as unknown as ApiResp<ServerTrend | GroupTrend>)
      return serverId
        ? monitorApi.trend(serverId, tg.minutes, interval)
        : monitorApi.groupTrend(groupId, tg.minutes, interval)
    },
    tg.poll,
    [serverId, groupId, timeIdx],
  )

  const samples = trendResp?.data?.samples || []
  const gd = trendResp?.data
  const servers = groupServers || []
  // 当前展示对象名称：单机 IP（与下拉菜单一致）或 组名（N 台汇总）
  const targetName =
    groupId <= 0
      ? '加载中…'
      : serverId
        ? servers.find((s) => s.server_id === serverId)?.ip || serverId
        : `${groupName}（${gd && 'server_count' in gd ? gd.server_count : servers.length} 台汇总）`

  const option = useMemo(() => {
    const t = chartTheme(mode)
    const times = samples.map((s) => s.ts.slice(5))
    const mk = (key: 'cpu_avg' | 'mem_avg' | 'disk_avg', color1: string, color2: string) => ({
      name: key === 'cpu_avg' ? 'CPU' : key === 'mem_avg' ? '内存' : '磁盘',
      type: 'line' as const,
      smooth: true,
      symbol: 'none',
      data: samples.map((s) => s[key]),
      itemStyle: { color: color1 },
      lineStyle: { width: 2.5, color: color1 },
      areaStyle: {
        opacity: 0.15,
        color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: color1 }, { offset: 1, color: 'transparent' }] } as any,
      },
    })
    return {
      tooltip: {
        trigger: 'axis',
        backgroundColor: t.tooltipBg,
        borderColor: t.tooltipBorder,
        textStyle: { color: t.tooltipText, fontSize: 12 },
        extraCssText: 'backdrop-filter: blur(12px); border-radius: 10px;',
        valueFormatter: (v: unknown) => `${v}%`,
      },
      legend: { top: 0, textStyle: { color: t.legendText, fontSize: 11 }, itemWidth: 14 },
      grid: { left: 40, right: 20, top: 30, bottom: 24 },
      xAxis: { type: 'category', data: times, axisLine: t.axisLine, axisLabel: t.axisLabel },
      yAxis: {
        type: 'value',
        max: 100,
        axisLabel: { ...t.axisLabel, formatter: '{value}%' },
        splitLine: t.splitLine,
      },
      series: [
        mk('cpu_avg', PALETTE.violet, PALETTE.pink),
        mk('mem_avg', PALETTE.cyan, PALETTE.green),
        mk('disk_avg', PALETTE.orange, PALETTE.red),
      ],
    } as echarts.EChartsOption
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [samples, mode])

  // 切换分组时回到组汇总视图（该组服务器列表会重新加载）
  useEffect(() => {
    setServerId('')
  }, [groupId])

  return (
    <div className="panel panel-trend">
      <div className="panel-title">
        资源使用趋势
        <div className="trend-controls">
          <span className="trend-label">分组</span>
          <select className="server-select" value={groupId} onChange={(e) => setGroupId(Number(e.target.value))}>
            {(!groups || groups.length === 0) && <option value={-1}>加载分组…</option>}
            {groups?.map((g) => (
              <option key={g.id} value={g.id}>{g.group_name}</option>
            ))}
          </select>
          <span className="trend-label">服务器</span>
          <ServerSearchSelect
            servers={servers}
            value={serverId}
            onChange={setServerId}
            groupName={groupName || '当前分组'}
            loading={serversLoading && servers.length === 0}
          />
          <span className="trend-label">时间</span>
          <select className="server-select" value={timeIdx} onChange={(e) => setTimeIdx(Number(e.target.value))}>
            {TIME_RANGES.map((t, i) => (
              <option key={i} value={i}>{t.label}</option>
            ))}
          </select>
        </div>
      </div>
      <div className="trend-target" title={targetName}>{targetName}</div>
      <div className="panel-body">
        {samples.length > 0 ? (
          <EChart option={option} height="100%" />
        ) : trendResp?.data ? (
          <div className="empty">暂无趋势数据（需客户端上报指标）</div>
        ) : (
          <div className="empty">加载中…</div>
        )}
      </div>
    </div>
  )
}

// ========== 实时状态表 ==========
function ServerTable({ list }: { list: ServerRealtime[] }) {
  const fmt = (ts: number) => dayjs(ts * 1000).format('HH:mm:ss')
  const loadColor = (s: string) =>
    s === 'normal' ? PALETTE.green : s === 'high' ? PALETTE.orange : PALETTE.red
  const sevName: Record<string, string> = { normal: '正常', high: '偏高', overload: '过载' }
  return (
    <div className="panel">
      <div className="panel-title">在线服务器实时状态</div>
      {list.length === 0 ? (
        <div className="empty">暂无在线服务器</div>
      ) : (
        <div className="table-wrap">
          <table className="dash-table">
            <thead>
              <tr>
                <th>主机</th>
                <th>CPU</th>
                <th>内存</th>
                <th>磁盘</th>
                <th>负载</th>
                <th>心跳</th>
              </tr>
            </thead>
            <tbody>
              {list.map((s) => (
                <tr key={s.server_id}>
                  <td title={`${s.hostname}（${s.server_id}）`}>
                    {s.hostname.slice(0, 12) || '-'}
                    {s.task_id && <span className="task-tag">{s.task_id}</span>}
                  </td>
                  <td>{s.cpu_usage.toFixed(1)}%</td>
                  <td>{s.mem_usage.toFixed(1)}%</td>
                  <td>{s.disk_usage.toFixed(1)}%</td>
                  <td>
                    <span className="load-badge" style={{ color: loadColor(s.load_status), borderColor: loadColor(s.load_status), background: `${loadColor(s.load_status)}14` }}>
                      {sevName[s.load_status] || s.load_status}
                    </span>
                  </td>
                  <td>{fmt(s.last_beat_ts)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

// ========== 告警列表 ==========
function AlertList({ alerts }: { alerts: Alert[] }) {
  const sevName: Record<string, string> = { critical: '严重', warning: '警告', info: '提示' }
  const sevColor: Record<string, string> = { critical: PALETTE.red, warning: PALETTE.orange, info: PALETTE.cyan }
  return (
    <div className="panel">
      <div className="panel-title">最新告警</div>
      {alerts.length === 0 ? (
        <div className="empty">暂无告警</div>
      ) : (
        <div className="scroll-list">
          {alerts.map((a) => (
            <div key={a.id} className={`alert-item ${a.acknowledged ? 'acked' : ''}`}>
              <span className="alert-sev" style={{ background: sevColor[a.severity] || 'var(--accent-violet)' }}>
                {sevName[a.severity] || a.severity}
              </span>
              <span className="alert-msg" title={a.message}>
                {a.message}
              </span>
              <span className="alert-time">{dayjs(a.created_at).format('MM-DD HH:mm')}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

// ========== 负载事件列表 ==========
function LoadEventList({ events }: { events: LoadEvent[] }) {
  return (
    <div className="panel">
      <div className="panel-title">负载事件（近 24h）</div>
      {events.length === 0 ? (
        <div className="empty">暂无负载事件</div>
      ) : (
        <div className="scroll-list">
          {events.map((e, i) => (
            <div key={i} className="event-item">
              <span className="event-time">{dayjs(e.ts).format('MM-DD HH:mm')}</span>
              <span className="event-srv">{e.server_id.slice(0, 16)}</span>
              <span className="event-msg" title={e.message}>
                {e.message || `${e.event_type} 负载 ${e.load_1m}`}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

// ========== 自定义仪表盘：面板注册表与默认布局 ==========
const PANELS = [
  { id: 'stats', title: '核心指标' },
  { id: 'trend', title: '资源使用趋势' },
  { id: 'alerts', title: '最新告警' },
  { id: 'group', title: '服务器组分布' },
  { id: 'severity', title: '告警级别分布' },
  { id: 'load', title: '负载状态分布' },
  { id: 'servers', title: '在线服务器实时状态' },
  { id: 'events', title: '负载事件（近 24h）' },
] as const
type PanelId = (typeof PANELS)[number]['id']

// 默认布局（12 列网格，行高 32px）：三列结构，22 行约等于 1080p 一屏
const DEFAULT_LAYOUT: Layout[] = [
  { i: 'stats', x: 0, y: 0, w: 12, h: 6, minW: 4, minH: 5 },
  { i: 'group', x: 0, y: 6, w: 3, h: 8, minW: 2, minH: 7 },
  { i: 'severity', x: 0, y: 14, w: 3, h: 4, minW: 2, minH: 4 },
  { i: 'load', x: 0, y: 18, w: 3, h: 4, minW: 2, minH: 6 },
  { i: 'trend', x: 3, y: 6, w: 6, h: 9, minW: 4, minH: 7 },
  { i: 'alerts', x: 3, y: 15, w: 6, h: 7, minW: 3, minH: 5 },
  { i: 'servers', x: 9, y: 6, w: 3, h: 10, minW: 3, minH: 6 },
  { i: 'events', x: 9, y: 16, w: 3, h: 6, minW: 2, minH: 5 },
]

// 布局持久化：按用户名隔离，存 localStorage
const layoutKey = () => `dsms.dash.layout.v1.${getUserName() || 'default'}`

interface SavedLayout {
  layout: Layout[]
  hidden: PanelId[]
}

function loadSaved(): SavedLayout | null {
  try {
    const raw = localStorage.getItem(layoutKey())
    if (!raw) return null
    const obj = JSON.parse(raw) as Partial<SavedLayout>
    const known = new Set<string>(PANELS.map((p) => p.id))
    // 校验合并：仅认已注册面板；新增面板回补默认布局；保留默认 minW/minH 约束
    const savedMap = new Map((obj.layout || []).filter((l) => known.has(l.i)).map((l) => [l.i, l]))
    const layout = DEFAULT_LAYOUT.map((d) => {
      const s = savedMap.get(d.i)
      return s ? { ...d, ...s } : d
    })
    const hidden = Array.isArray(obj.hidden) ? obj.hidden.filter((i): i is PanelId => known.has(i)) : []
    return { layout, hidden }
  } catch {
    return null
  }
}

function persist(layout: Layout[], hidden: PanelId[]) {
  try {
    localStorage.setItem(layoutKey(), JSON.stringify({ layout, hidden }))
  } catch {
    // localStorage 不可用（隐私模式/配额满）时静默降级为会话内生效
  }
}

// ========== 大屏主布局 ==========
export default function Dashboard() {
  const [ov] = usePolling(() => monitorApi.overview().then((r) => r.data), 15000)
  const [realtime] = usePolling(() => monitorApi.realtime().then((r) => r.data), 15000)
  const [alerts] = usePolling(() => monitorApi.alerts(1, 20).then((r) => r.data), 30000)
  const [events] = usePolling(() => monitorApi.loadEvents(1440, 50).then((r) => r.data), 60000)

  const [editing, setEditing] = useState(false)
  const [layout, setLayout] = useState<Layout[]>(() => loadSaved()?.layout || DEFAULT_LAYOUT)
  const [hidden, setHidden] = useState<PanelId[]>(() => loadSaved()?.hidden || [])

  const onLayoutChange = (next: Layout[]) => {
    if (!editing) return
    // RGL 回调项缺 minW/minH 静态字段，回补默认约束
    const merged = next.map((l) => ({ ...DEFAULT_LAYOUT.find((d) => d.i === l.i), ...l }))
    setLayout(merged)
    persist(merged, hidden)
  }

  const togglePanel = (id: PanelId) => {
    const next = hidden.includes(id) ? hidden.filter((x) => x !== id) : [...hidden, id]
    setHidden(next)
    persist(layout, next)
  }

  const resetLayout = () => {
    setLayout(DEFAULT_LAYOUT)
    setHidden([])
    try {
      localStorage.removeItem(layoutKey())
    } catch {
      // 忽略
    }
  }

  const ovData = ov || {
    total_servers: 0,
    online_servers: 0,
    offline_servers: 0,
    disabled_servers: 0,
    total_tasks: 0,
    enabled_tasks: 0,
    bound_tasks: 0,
    unacked_alerts: 0,
    alert_by_severity: {},
    group_stats: [],
    avg_cpu: 0,
    avg_mem: 0,
    avg_disk: 0,
    executing_servers: 0,
    load_distribution: {},
  }

  const renderPanel = (id: PanelId) => {
    switch (id) {
      case 'stats':
        return <StatCards ov={ovData} />
      case 'trend':
        return <TrendChart />
      case 'alerts':
        return <AlertList alerts={alerts?.items || []} />
      case 'group':
        return <GroupPie ov={ovData} />
      case 'severity':
        return <SeverityBar ov={ovData} />
      case 'load':
        return <LoadPie ov={ovData} />
      case 'servers':
        return <ServerTable list={realtime || []} />
      case 'events':
        return <LoadEventList events={events || []} />
    }
  }

  const visibleLayout = layout.filter((l) => !hidden.includes(l.i as PanelId))

  return (
    <div className="dash-wrap">
      <Header />
      <main className="dash-main">
        <div className="dash-toolbar">
          {editing ? (
            <>
              <span className="toolbar-hint">拖拽 ⠿ 排序 · 右下角缩放 · × 隐藏面板，布局自动保存</span>
              <div className="toolbar-panels">
                {PANELS.map((p) => (
                  <label key={p.id} className={hidden.includes(p.id) ? 'off' : ''}>
                    <input
                      type="checkbox"
                      checked={!hidden.includes(p.id)}
                      onChange={() => togglePanel(p.id)}
                    />
                    {p.title}
                  </label>
                ))}
              </div>
              <button className="btn-ghost btn-sm" onClick={resetLayout}>
                恢复默认
              </button>
              <button className="btn-ghost btn-sm toolbar-done" onClick={() => setEditing(false)}>
                ✓ 完成
              </button>
            </>
          ) : (
            <>
              <span className="toolbar-hint">面板布局按用户保存在本浏览器</span>
              <button className="btn-ghost btn-sm" onClick={() => setEditing(true)}>
                ⚙ 自定义布局
              </button>
            </>
          )}
        </div>
        <ReactGrid
          className="dash-grid"
          layout={visibleLayout}
          cols={12}
          rowHeight={32}
          margin={[12, 12]}
          isDraggable={editing}
          isResizable={editing}
          draggableHandle=".rgl-drag"
          compactType="vertical"
          onLayoutChange={onLayoutChange}
        >
          {visibleLayout.map((l) => (
            <div key={l.i} className={`rgl-cell${editing ? ' editing' : ''}`}>
              {editing && (
                <span className="rgl-tools">
                  <span className="rgl-drag" title="拖拽排序">
                    ⠿
                  </span>
                  <button className="rgl-hide" title="隐藏面板" onClick={() => togglePanel(l.i as PanelId)}>
                    ×
                  </button>
                </span>
              )}
              {renderPanel(l.i as PanelId)}
            </div>
          ))}
        </ReactGrid>
      </main>
    </div>
  )
}
