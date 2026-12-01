import { useEffect, useRef } from 'react'
import * as echarts from 'echarts'

// 通用 ECharts 容器组件：自动 init / setOption / resize / dispose
// resize 由 ResizeObserver 驱动，支持仪表盘网格内面板拖拽缩放后图表自适应
interface Props {
  option: echarts.EChartsOption
  height?: string
  onChartReady?: (chart: echarts.ECharts) => void
}

export default function EChart({ option, height = '100%', onChartReady }: Props) {
  const ref = useRef<HTMLDivElement>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)

  useEffect(() => {
    if (!ref.current) return
    const chart = echarts.init(ref.current)
    chartRef.current = chart
    onChartReady?.(chart)
    const ro = new ResizeObserver(() => chart.resize())
    ro.observe(ref.current)
    return () => {
      ro.disconnect()
      chart.dispose()
      chartRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    chartRef.current?.setOption(option, { notMerge: true })
  }, [option])

  return <div ref={ref} style={{ width: '100%', height }} />
}

// 宇宙玻璃态配色 — 紫罗兰/霓虹粉/青色 三色体系
export const PALETTE = {
  violet: '#7C3AED',
  pink: '#EC4899',
  cyan: '#06B6D4',
  green: '#34D399',
  orange: '#FBBF24',
  red: '#F87171',
  blue: '#60A5FA',
  lavender: '#A78BFA',
  // 向后兼容别名（旧代码引用 PALETTE.cyan / PALETTE.blue 等）
  purple: '#A78BFA',
  gray: 'rgba(248, 250, 252, 0.48)',
}

// 明暗模式相关的图表配色（tooltip/图例/标签/轴线/饼图描边）
export function chartTheme(mode: 'dark' | 'light') {
  if (mode === 'light') {
    return {
      tooltipBg: 'rgba(255, 255, 255, 0.95)',
      tooltipBorder: 'rgba(15, 23, 42, 0.12)',
      tooltipText: '#0F172A',
      legendText: 'rgba(15, 23, 42, 0.7)',
      labelText: '#0F172A',
      labelDim: 'rgba(15, 23, 42, 0.7)',
      pieBorder: '#FFFFFF',
      axisLine: { lineStyle: { color: 'rgba(15, 23, 42, 0.16)' } },
      splitLine: { lineStyle: { color: 'rgba(15, 23, 42, 0.06)' } },
      axisLabel: { color: 'rgba(15, 23, 42, 0.7)', fontSize: 11 },
    }
  }
  return {
    tooltipBg: 'rgba(17, 19, 42, 0.95)',
    tooltipBorder: 'rgba(255, 255, 255, 0.12)',
    tooltipText: '#F8FAFC',
    legendText: 'rgba(248, 250, 252, 0.72)',
    labelText: '#F8FAFC',
    labelDim: 'rgba(248, 250, 252, 0.72)',
    pieBorder: '#0A0B1A',
    axisLine: { lineStyle: { color: 'rgba(255, 255, 255, 0.16)' } },
    splitLine: { lineStyle: { color: 'rgba(255, 255, 255, 0.06)' } },
    axisLabel: { color: 'rgba(248, 250, 252, 0.72)', fontSize: 11 },
  }
}
