import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, Boxes, CircleAlert, Monitor, Plus, RefreshCw, Tag } from 'lucide-react'
import { lazy, Suspense } from 'react'
import type { ReactNode } from 'react'
const InventoryChart = lazy(() => import('./components/inventory-chart'))
import { Link } from 'react-router'
import { MaintenanceOverview } from './maintenance-overview'
import { request } from './lib/api'
import { dashboardKey } from './lib/inventory'

type AssetSummary = {
  totalAssets: number; activeAssets: number; archivedAssets: number
  unclassifiedAssets: number; missingSerialAssets: number
  tags: { tag: string; assetCount: number; endpointCount?: number }[]
}
type EndpointSummary = {
  total: number; online: number; offline: number; revoked: number
  neverScanned: number; staleInventory: number; unlinked?: number; pendingTokens?: number
  osCounts: Record<string, number>
}
export function Dashboard({ user }: { user: { username: string; permissions: string[] } }) {
  const client = useQueryClient()
  const canAssets = user.permissions.includes('assets.read')
  const canAgents = user.permissions.includes('agents.read')
  const canProfile = user.permissions.includes('settings.read')
  const profile = useQuery({
    queryKey: ['organization-profile'], queryFn: () => request<{ name: string }>('/organization/profile'),
    enabled: canProfile, retry: false,
  })
  const assets = useQuery({
    queryKey: dashboardKey, queryFn: () => request<AssetSummary>('/dashboard/summary'),
    enabled: canAssets, refetchInterval: 60_000, retry: false,
  })
  const endpoints = useQuery({
    queryKey: ['agents', 'summary'], queryFn: () => request<EndpointSummary>('/agents/summary'),
    enabled: canAgents, refetchInterval: 60_000, retry: false,
  })
  const business = useQuery({
    queryKey: ['operations', 'summary'],
    queryFn: () => request<Record<string, number>>('/operations/summary'),
    enabled: user.permissions.includes('people.read') || user.permissions.includes('licenses.read'),
    refetchInterval: 60_000, retry: false,
  })
  const data = assets.data
  const fleet = endpoints.data
  const activeEndpoints = (fleet?.online ?? 0) + (fleet?.offline ?? 0)
  const updated = Math.max(assets.dataUpdatedAt, endpoints.dataUpdatedAt)
  const refresh = () => {
    if (user.permissions.includes('maintenance.read')) void client.invalidateQueries({ queryKey: ['maintenance'] })
    if (canAssets) void assets.refetch()
    if (canAgents) void endpoints.refetch()
    if (user.permissions.includes('people.read') || user.permissions.includes('licenses.read')) void business.refetch()
  }
  return <div className="dashboard">
    <header className="page-heading dashboard-heading">
      <div><span className="eyebrow">Inventory overview</span><h1>Dashboard</h1>
        <p>{profile.data?.name || 'Your organization'} · Assets, endpoint coverage and operational priorities.</p></div>
      <div className="row-actions">
        <button onClick={refresh} disabled={(canAssets && assets.isFetching) || (canAgents && endpoints.isFetching)}><RefreshCw size={16} /> Refresh</button>
        {canAssets && user.permissions.includes('assets.create') && <Link className="button button-primary" to="/console/assets?mode=create"><Plus size={16} /> Add asset</Link>}
      </div>
    </header>
    {profile.isError && <p role="alert">{profile.error.message}</p>}
    {profile.data && !profile.data.name && user.permissions.includes('settings.manage') &&
      <div className="dashboard-notice"><CircleAlert size={20} /><p><Link to="/console/settings/organization">Set up your organization</Link> to start registering assets.</p></div>}
    {((canAssets && assets.isPending) || (canAgents && endpoints.isPending)) && <p role="status">Loading inventory overview…</p>}
    {assets.isError && <p role="alert">{assets.error.message} <button onClick={() => void assets.refetch()}>Retry assets</button></p>}
    {endpoints.isError && <p role="alert">{endpoints.error.message} <button onClick={() => void endpoints.refetch()}>Retry endpoints</button></p>}
    <section className="dashboard-metrics" aria-label="Inventory totals">
      {data && <>
        <Metric title="Total assets" value={data.totalAssets} note="All registered records" to="/console/assets" icon={<Boxes size={19} />} />
        <Metric title="Active assets" value={data.activeAssets ?? 0} note="Unarchived registry records" to="/console/assets?state=active" icon={<Boxes size={19} />} />
        <Metric title="Archived assets" value={data.archivedAssets ?? 0} note="Retained for audit history" to="/console/assets?state=archived" icon={<Boxes size={19} />} />
      </>}
      {fleet && <>
        <Metric title="Total endpoints" value={fleet.total} note="Including revoked agents" to="/console/agents" icon={<Monitor size={19} />} />
        <Metric title="Online endpoints" value={fleet.online} note="Seen in the last 15 minutes" to="/console/agents?status=online" icon={<Monitor size={19} />} />
        <Metric title="Offline endpoints" value={fleet.offline} note="No heartbeat for 15 minutes" to="/console/agents?status=offline" icon={<Monitor size={19} />} />
      </>}
    </section>
    <div className="dashboard-columns">
      {data && <section className="dashboard-panel" aria-label="Tag classification">
        <header className="panel-heading"><div><h2><Tag size={18} /> Tag classification</h2><p>Active assets and their linked, non-revoked endpoints.</p></div></header>
        {data.tags?.length ? <div className="classification-grid">{data.tags.map(item => <article className="classification-card" key={item.tag}>
          <span className="tag-pill">{item.tag}</span>
          <div><Link to={'/console/assets?' + new URLSearchParams({ state: 'active', tag: item.tag })}><strong>{item.assetCount}</strong> assets <ArrowUpRight size={14} /></Link>
            {canAgents && item.endpointCount !== undefined && <Link to={'/console/agents?' + new URLSearchParams({ tag: item.tag })}><strong>{item.endpointCount}</strong> endpoints <ArrowUpRight size={14} /></Link>}</div>
        </article>)}</div> : <div className="dashboard-empty"><Tag size={26} /><h3>Organize your inventory with tags</h3><p>Add department, location or priority tags when creating or editing an asset.</p><Link to="/console/assets">Classify assets</Link></div>}
        <p className="panel-footnote">Top 24 tags. An asset can belong to more than one classification.</p>
      </section>}
      {fleet && <section className="dashboard-panel" aria-label="Endpoint health">
        <header className="panel-heading"><div><h2><Monitor size={18} /> Endpoint health</h2><p>Live coverage across enrolled computers.</p></div></header>
        <div className="health-total"><strong>{activeEndpoints}</strong><span>non-revoked endpoints</span></div>
        <div className="health-bar" role="img" aria-label={fleet.online + ' online and ' + fleet.offline + ' offline endpoints'}>
          <span style={{ width: (activeEndpoints ? fleet.online / activeEndpoints * 100 : 0) + '%' }} />
        </div>
        <div className="health-legend"><Link to="/console/agents?status=online"><i />{fleet.online} online</Link><Link to="/console/agents?status=offline"><i />{fleet.offline} offline</Link><Link to="/console/agents?status=revoked">{fleet.revoked} revoked</Link></div>
        <Suspense fallback={<p role="status">Loading platform chart…</p>}><InventoryChart title="Endpoint platforms" rows={Object.entries(fleet.osCounts).map(([os, value]) => ({ name: ({ windows: 'Windows', linux: 'Linux', darwin: 'macOS', other: 'Other / awaiting inventory' }[os] ?? os), value }))} /></Suspense>
        {user.permissions.includes('agents.enroll') && <Link className="button" to="/console/agents?downloads=1">Enroll an endpoint <ArrowUpRight size={15} /></Link>}
      </section>}
    </div>
    {(data || fleet) && <section className="dashboard-panel" aria-label="Needs attention">
      <header className="panel-heading"><div><h2><CircleAlert size={18} /> Needs attention</h2><p>Data quality and coverage gaps to review.</p></div></header>
      <div className="attention-grid">
        {data && <><Attention title="Unclassified assets" count={data.unclassifiedAssets ?? 0} description="Active assets without a classification tag." /><Attention title="Missing serial numbers" count={data.missingSerialAssets ?? 0} description="Active assets without a serial number." /></>}
        {fleet && <><Attention title="Awaiting first scan" count={fleet.neverScanned} description="Enrolled endpoints with no inventory yet." /><Attention title="Stale inventory" count={fleet.staleInventory} description="Last inventory received over 24 hours ago." />
          {fleet.unlinked !== undefined && <Attention title="Unlinked endpoints" count={fleet.unlinked} description="Endpoints not linked to an asset record." />}
          {fleet.pendingTokens !== undefined && <Attention title="Pending enrollment tokens" count={fleet.pendingTokens} description="Unexpired tokens that have not been used." />}</>}
      </div>
      <div className="row-actions panel-links">{canAssets && <Link to="/console/assets?state=active">Review active assets <ArrowUpRight size={14} /></Link>}{canAgents && <Link to="/console/agents">Review endpoints <ArrowUpRight size={14} /></Link>}</div>
    </section>}
    {business.isError && <p role="alert">{business.error.message} <button onClick={() => void business.refetch()}>Retry business summary</button></p>}
    {business.data && <section className="dashboard-panel business-summary" aria-label="People and entitlements">
      <header className="panel-heading"><div><h2>People and entitlements</h2><p>Ownership coverage and software renewal priorities.</p></div></header>
      <div className="attention-grid">
        {business.data.activeEmployees !== undefined && <Attention title="Active employees" alert={false} count={business.data.activeEmployees} description={'Across ' + business.data.departments + ' departments.'} />}
        {business.data.assignedAssets !== undefined && <Attention title="Assigned assets" alert={false} count={business.data.assignedAssets} description="Assets with an active recorded owner." />}
        {business.data.allocatedSeats !== undefined && <Attention title="Allocated license seats" alert={false} count={business.data.allocatedSeats} description={'Of ' + business.data.purchasedSeats + ' purchased seats, including expired entitlements.'} />}
        {business.data.renewalsDue !== undefined && <Attention title="Renewals due" count={business.data.renewalsDue} description="License entitlements expiring in the next 30 days." />}
        {business.data.expiredLicenses !== undefined && <Attention title="Expired entitlements" count={business.data.expiredLicenses} description="Review software renewal and allocation records." />}
      </div>
      <div className="row-actions panel-links">{user.permissions.includes('people.read') && <Link to="/console/operations/employees">Manage employees</Link>}{user.permissions.includes('licenses.read') && <Link to="/console/operations/licenses">Review licenses</Link>}</div>
    </section>}
    {user.permissions.includes('maintenance.read') && <MaintenanceOverview />}
    <footer className="dashboard-footer">{canAssets && <Link to="/console/assets">Open asset registry</Link>}<span>{updated ? 'Updated ' + new Date(updated).toLocaleTimeString() + ' · Refreshes every minute' : 'Inventory updates appear here after records are added.'}</span></footer>
    {!canProfile && !canAssets && !canAgents && <p>Your account has no dashboard modules enabled.</p>}
  </div>
}
function Metric({ title, value, note, to, icon }: { title: string; value: number; note: string; to: string; icon: ReactNode }) {
  return <Link className="dashboard-metric" to={to}><span className="metric-label">{title}{icon}</span><strong>{value.toLocaleString()}</strong><span className="metric-note">{note}</span></Link>
}
function Attention({ title, count, description, alert = true }: { title: string; count: number; description: string; alert?: boolean }) {
  return <article className="attention-item"><strong className={count > 0 && alert ? 'attention-count' : ''}>{count}</strong><div><h3>{title}</h3><p>{description}</p></div></article>
}
