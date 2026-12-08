import { useEffect, useRef } from 'react'
import { init, use } from 'echarts/core'
import { BarChart } from 'echarts/charts'
import { AriaComponent, GridComponent } from 'echarts/components'
import { SVGRenderer } from 'echarts/renderers'

use([BarChart, AriaComponent, GridComponent, SVGRenderer])

export default function InventoryChart({ title, rows, valueLabel = 'Endpoints' }: { title: string; valueLabel?: string; rows: { name: string; value: number }[] }) {
  const element = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!element.current || typeof ResizeObserver === 'undefined' || !rows.length) return
    const chart = init(element.current, undefined, { renderer: 'svg' })
    chart.setOption({
      animation: !window.matchMedia('(prefers-reduced-motion: reduce)').matches,
      aria: { enabled: true, label: { description: title + '. Exact counts are available in the data table.' } },
      grid: { top: 12, right: 40, left: 100, bottom: 28, containLabel: true },
      xAxis: { type: 'value', minInterval: 1 },
      yAxis: { type: 'category', data: rows.map(row => row.name), inverse: true, axisLabel: { width: 100, overflow: 'truncate' } },
      series: [{ type: 'bar', data: rows.map(row => row.value), itemStyle: { color: '#2965b8', borderRadius: [0, 4, 4, 0] }, label: { show: true, position: 'right' } }],
    })
    const observer = new ResizeObserver(() => chart.resize())
    observer.observe(element.current)
    return () => { observer.disconnect(); chart.dispose() }
  }, [title, rows])
  return <figure className="inventory-chart">
    <figcaption>{title}</figcaption>
    <div className="inventory-chart-plot" ref={element} aria-hidden="true" />
    <details><summary>View chart data</summary>
      <table><caption>{title}</caption><thead><tr><th scope="col">Platform</th><th scope="col">{valueLabel}</th></tr></thead>
        <tbody>{rows.map(row => <tr key={row.name}><th scope="row">{row.name}</th><td>{row.value}</td></tr>)}</tbody>
      </table>
    </details>
  </figure>
}
