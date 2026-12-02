import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { Boxes, Monitor, Search, Tag, Usb } from 'lucide-react'
import { request } from './lib/api'

type Scope = 'assets' | 'endpoints' | 'peripherals'
type CatalogItem = { tag: string; assetCount: number; endpointCount: number; peripheralCount: number }
const scopes = { assets: { title: 'Assets', permission: 'assets.read', count: 'assetCount', path: '/console/assets', icon: Boxes }, endpoints: { title: 'Endpoints', permission: 'agents.read', count: 'endpointCount', path: '/console/agents', icon: Monitor }, peripherals: { title: 'Connected devices', permission: 'peripherals.read', count: 'peripheralCount', path: '/console/peripherals', icon: Usb } } as const

export function ClassificationCatalog({ permissions }: { permissions: string[] }) {
  const [params, setParams] = useSearchParams()
  const [find, setFind] = useState('')
  const available = (Object.keys(scopes) as Scope[]).filter(scope => permissions.includes(scopes[scope].permission))
  const requested = params.get('scope') as Scope
  const scope = available.includes(requested) ? requested : available[0] ?? 'assets'
  const config = scopes[scope]
  const tags = useQuery({ queryKey: ['classifications'], queryFn: () => request<{ items: CatalogItem[] }>('/classification-tags'), retry: false })
  const items = tags.data?.items.filter(item => item[config.count] > 0 && item.tag.includes(find.trim().toLowerCase())) ?? []
  return <>
    <header className="page-heading"><div><h1>Classifications</h1><p>One consistent way to organize assets, endpoints, and their connected devices.</p></div><Link className="button" to={config.path}>Open {config.title.toLowerCase()}</Link></header>
    <div className="classification-explainer"><Tag size={22} /><div><strong>Labels follow the asset</strong><p>Tags on a linked asset are inherited by its endpoint and connected devices. Add device-specific tags without changing the parent.</p></div></div>
    <section className="table-panel module-panel">
      <div className="catalog-toolbar"><div className="row-actions" aria-label="Classification scope">{available.map(value => { const Icon = scopes[value].icon; return <button key={value} aria-pressed={scope === value} onClick={() => setParams({ scope: value })}><Icon size={15} />{scopes[value].title}</button> })}</div><label className="search-field"><Search size={16} /><input aria-label="Find classification tag" maxLength={48} value={find} onChange={event => setFind(event.target.value)} placeholder="Find a tag…" /></label></div>
      {tags.isPending && <p role="status">Loading classifications…</p>}{tags.isError && <p role="alert">{tags.error.message} <button onClick={() => void tags.refetch()}>Try again</button></p>}
      {tags.data && items.length === 0 && <div className="device-empty"><Tag size={26} /><h3>{find ? 'No matching tags' : 'Start classifying your ' + config.title.toLowerCase()}</h3><p>Add labels such as <code>type:laptop</code>, <code>department:finance</code>, or <code>location:chennai</code> from a record's classification editor.</p><Link className="button" to={config.path}>Open {config.title.toLowerCase()}</Link></div>}
      <div className="classification-grid">{items.map(item => <Link key={item.tag} className="classification-card" to={config.path + '?' + new URLSearchParams({ tag: item.tag })}><strong><Tag size={15} />{item.tag}</strong><span>{item[config.count]} {scope === 'assets' ? 'active assets' : scope === 'endpoints' ? 'endpoints' : 'device nodes'}</span></Link>)}</div>
      <details className="tracking-help"><summary>Choosing useful classification tags</summary><p>Use a consistent prefix for related labels, such as <code>department:</code>, <code>location:</code>, and <code>type:</code>. Tags are lowercase and can be reused across modules. A <code>critical</code> or <code>required</code> tag makes a subsequent disconnection a critical alert. Inherited labels are shown separately from labels saved on the record.</p></details>
    </section>
  </>
}
