import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { lazy, Suspense } from 'react'
import { request } from './lib/api'

const InventoryChart = lazy(() => import('./components/inventory-chart'))
type Summary = {
  openWorkOrders: number; overdueWorkOrders: number; lowStock: number; criticalLowStock: number
  unreadNotifications: number; pendingJobs: number; failedJobs: number; meanRepairHours: number
  costs: { currency: string; amount: string }[]
}
export function MaintenanceOverview() {
  const summary = useQuery({
    queryKey: ['maintenance', 'summary'], retry: false, refetchInterval: 60_000,
    queryFn: ({ signal }) => request<Summary>('/maintenance/summary', 'GET', undefined, signal),
  })
  const data = summary.data
  return <section className="dashboard-panel business-summary" aria-label="Maintenance priorities">
    <header className="panel-heading"><div><h2>Maintenance and spare parts</h2><p>Open work, inventory thresholds and repair history for this organization.</p></div><Link to="/console/maintenance/work-orders">Open work orders</Link></header>
    {summary.isPending && <p role="status">Loading maintenance summary…</p>}
    {summary.isError && <p role="alert">{summary.error.message} <button onClick={() => void summary.refetch()}>Retry maintenance summary</button></p>}
    {data && <>
      <Suspense fallback={<p role="status">Loading maintenance chart…</p>}><InventoryChart title="Maintenance priorities" valueLabel="Count" rows={[
        { name: 'Open work orders', value: data.openWorkOrders }, { name: 'Overdue orders', value: data.overdueWorkOrders },
        { name: 'Low stock', value: data.lowStock }, { name: 'Critical low stock', value: data.criticalLowStock },
      ]} /></Suspense>
      <dl className="platform-list"><div><dt>Mean elapsed repair hours</dt><dd>{data.meanRepairHours}</dd></div>
        <div><dt>Unread notifications</dt><dd><Link to="/console/maintenance/notifications">{data.unreadNotifications}</Link></dd></div>
        <div><dt>Pending / queued jobs</dt><dd><Link to="/console/maintenance/jobs">{data.pendingJobs}</Link></dd></div>
        <div><dt>Failed jobs</dt><dd><Link to="/console/maintenance/jobs">{data.failedJobs}</Link></dd></div>
      </dl>
      <p className="panel-footnote">Elapsed repair duration includes time on hold. Costs include completed-order costs and issued spares, grouped by currency.</p>
      <div className="attention-grid">{data.costs.map(cost => <article className="attention-item" key={cost.currency}><strong>{cost.amount}</strong><div><h3>{cost.currency}</h3><p>Recorded maintenance spend</p></div></article>)}</div>
      <div className="row-actions panel-links"><Link to="/console/maintenance/plans">Maintenance plans</Link><Link to="/console/maintenance/stock">Review storeroom stock</Link><Link to="/console/maintenance/asset-details">Asset hierarchy and financials</Link></div>
    </>}
  </section>
}
