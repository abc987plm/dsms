import { useEffect, useMemo, useRef, useState } from 'react'
import type { ServerOption } from '../api'

interface ServerSearchSelectProps {
  /** 当前分组下的全部服务器（已按组拉全量） */
  servers: ServerOption[]
  /** 当前选中 server_id；空串表示「组内汇总」 */
  value: string
  onChange: (serverId: string) => void
  /** 分组名，用于「组内汇总」项展示 */
  groupName: string
  /** 服务器列表是否仍在加载 */
  loading?: boolean
}

/**
 * 大屏服务器搜索下拉：替代原生 <select>。
 * - 输入框按 IP / 主机名前端过滤
 * - 列表项固定行高 + CSS content-visibility，千台级也流畅（虚拟滚动）
 * - 键盘 ↑↓/Enter/Esc、点击外部收起、focus 展开，形成最小可用交互闭环
 */
export default function ServerSearchSelect({
  servers,
  value,
  onChange,
  groupName,
  loading,
}: ServerSearchSelectProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [activeIdx, setActiveIdx] = useState(0)
  const containerRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const selected = servers.find((s) => s.server_id === value)

  const matched = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return servers
    return servers.filter(
      (s) =>
        (s.ip || '').toLowerCase().includes(q) ||
        s.hostname.toLowerCase().includes(q),
    )
  }, [servers, query])

  // 选项总数：1（汇总项）+ 匹配到的服务器数
  const totalOpts = 1 + matched.length

  // 打开时用当前选中项文本初始化搜索词，方便在其基础上修改
  const openDropdown = () => {
    setQuery(selected ? selected.ip || selected.hostname : '')
    setActiveIdx(0)
    setOpen(true)
  }

  const select = (serverId: string) => {
    onChange(serverId)
    setOpen(false)
    inputRef.current?.blur()
  }

  // 点击外部收起
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  // active 项滚动到可视区
  useEffect(() => {
    if (!open || !listRef.current) return
    const el = listRef.current.querySelector<HTMLElement>(`[data-idx="${activeIdx}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  }, [activeIdx, open])

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'Enter') {
        e.preventDefault()
        openDropdown()
      }
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActiveIdx((i) => Math.min(i + 1, totalOpts - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActiveIdx((i) => Math.max(i - 1, 0))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (activeIdx === 0) {
        select('')
      } else {
        const s = matched[activeIdx - 1]
        if (s) select(s.server_id)
      }
    } else if (e.key === 'Escape') {
      e.preventDefault()
      setOpen(false)
      inputRef.current?.blur()
    }
  }

  // 输入框展示：展开时显示搜索词，收起时显示当前选中项
  const displayValue = open ? query : selected ? selected.ip || selected.hostname : ''

  return (
    <div className="srv-search" ref={containerRef}>
      <input
        ref={inputRef}
        type="text"
        className="server-select srv-search-input"
        value={displayValue}
        placeholder={selected ? '' : '搜索 IP / 主机名…'}
        onFocus={openDropdown}
        onChange={(e) => {
          setQuery(e.target.value)
          if (!open) setOpen(true)
          setActiveIdx(0)
        }}
        onKeyDown={onKeyDown}
        readOnly={false}
        autoComplete="off"
      />
      {open && (
        <div
          className="srv-dropdown"
          ref={listRef}
          // 阻止 mousedown 默认行为：点击选项时输入框不失焦，确保 click 稳定触发
          onMouseDown={(e) => e.preventDefault()}
        >
          <div
            className={`srv-option srv-summary${activeIdx === 0 ? ' active' : ''}`}
            data-idx={0}
            onMouseEnter={() => setActiveIdx(0)}
            onClick={() => select('')}
          >
            <span className="srv-summary-text">— {groupName}（组内汇总） —</span>
          </div>
          {loading && matched.length === 0 && (
            <div className="srv-empty">加载中…</div>
          )}
          {!loading && matched.length === 0 && (
            <div className="srv-empty">无匹配服务器</div>
          )}
          {matched.map((s, i) => {
            const idx = i + 1
            return (
              <div
                key={s.server_id}
                className={`srv-option${activeIdx === idx ? ' active' : ''}`}
                data-idx={idx}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => select(s.server_id)}
                title={`${s.ip || '未知IP'}（${s.hostname}）`}
              >
                <span className="srv-ip">{s.ip || '未知IP'}</span>
                <span className="srv-host">{s.hostname}</span>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
