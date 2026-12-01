// 审计日志：分页查询 + 操作/对象类型/用户/时间过滤
import { useCallback, useEffect, useState } from 'react'
import {
  Box,
  Chip,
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
import { Refresh as RefreshIcon } from '@mui/icons-material'
import { auditApi, type AuditLogItem } from '../api'
import { bizError, fmtTime, useNotice } from '../components/admin-common'

const ACTION_COLOR: Record<string, 'info' | 'success' | 'error' | 'warning' | 'default'> = {
  CREATE: 'info',
  UPDATE: 'warning',
  DELETE: 'error',
  LOGIN: 'success',
  LOGOUT: 'default',
}

export default function AuditPage() {
  const { fail, node } = useNotice()
  const [rows, setRows] = useState<AuditLogItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [size, setSize] = useState(20)
  const [action, setAction] = useState('')
  const [targetType, setTargetType] = useState('')
  const [username, setUsername] = useState('')
  const [startTime, setStartTime] = useState('')
  const [endTime, setEndTime] = useState('')
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const resp = await auditApi.list({
        page, size, action, target_type: targetType, username,
        start_time: startTime || undefined, end_time: endTime || undefined,
      })
      if (resp.code !== 'SUCCESS') return fail(resp.message)
      setRows(resp.data.items)
      setTotal(Number(resp.data.total))
    } catch (e) {
      fail(bizError(e))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, size, action, targetType, username, startTime, endTime])

  useEffect(() => { void load() }, [load])

  return (
    <Box>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2, flexWrap: 'wrap' }}>
        <Typography variant="h6" sx={{ mr: "auto", fontWeight: 600 }}>
          审计日志
          <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1.5 }}>
            共 {total} 条
          </Typography>
        </Typography>
        <TextField select size="small" value={action} onChange={(e) => { setAction(e.target.value); setPage(1) }} sx={{ width: 120 }}>
          <MenuItem value="">全部操作</MenuItem>
          <MenuItem value="CREATE">CREATE</MenuItem>
          <MenuItem value="UPDATE">UPDATE</MenuItem>
          <MenuItem value="DELETE">DELETE</MenuItem>
          <MenuItem value="LOGIN">LOGIN</MenuItem>
          <MenuItem value="LOGOUT">LOGOUT</MenuItem>
        </TextField>
        <TextField select size="small" value={targetType} onChange={(e) => { setTargetType(e.target.value); setPage(1) }} sx={{ width: 120 }}>
          <MenuItem value="">全部对象</MenuItem>
          <MenuItem value="user">user</MenuItem>
          <MenuItem value="role">role</MenuItem>
          <MenuItem value="server">server</MenuItem>
          <MenuItem value="task">task</MenuItem>
          <MenuItem value="package">package</MenuItem>
          <MenuItem value="config">config</MenuItem>
        </TextField>
        <TextField size="small" placeholder="操作人" value={username} onChange={(e) => { setUsername(e.target.value); setPage(1) }} sx={{ width: 130 }} />
        <TextField size="small" type="datetime-local" value={startTime} onChange={(e) => { setStartTime(e.target.value); setPage(1) }} />
        <TextField size="small" type="datetime-local" value={endTime} onChange={(e) => { setEndTime(e.target.value); setPage(1) }} />
        <Tooltip title="刷新"><IconButton size="small" onClick={() => void load()}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
      </Box>

      <TableContainer component={Paper} sx={{ bgcolor: 'var(--glass-bg)' }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>时间</TableCell>
              <TableCell>操作人</TableCell>
              <TableCell>动作</TableCell>
              <TableCell>对象</TableCell>
              <TableCell>对象名</TableCell>
              <TableCell>来源 IP</TableCell>
              <TableCell>详情</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>加载中…</TableCell></TableRow>
            ) : rows.length === 0 ? (
              <TableRow><TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>暂无审计日志</TableCell></TableRow>
            ) : (
              rows.map((r) => (
                <TableRow key={r.id} hover>
                  <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmtTime(r.created_at)}</TableCell>
                  <TableCell>{r.username || '-'}</TableCell>
                  <TableCell>
                    <Chip size="small" variant="outlined" color={ACTION_COLOR[r.action] || 'default'} label={r.action} />
                  </TableCell>
                  <TableCell>{r.target_type || '-'}</TableCell>
                  <TableCell sx={{ maxWidth: 180, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {r.target_name || r.target_id || '-'}
                  </TableCell>
                  <TableCell>{r.source_ip || '-'}</TableCell>
                  <TableCell sx={{ maxWidth: 320, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {r.detail || '-'}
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
        rowsPerPageOptions={[10, 20, 50, 100]}
      />
      {node}
    </Box>
  )
}
