import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { Bell, Download, Monitor, RefreshCw, Search, Usb } from 'lucide-react'
import { request } from './lib/api'
import { useDebounced } from './lib/inventory'
import { TagChips } from './components/classification-tags'
import { Pagination } from './asset-operations'

export type EndpointRecord = { id: string; deviceId: string; hostname: string; osFamily: string; osName?: string; serial?: string; architecture: string; version: string; lastSeen: string; lastInventoryAt: string | null; status: string; assetId: string; assetNumber: string; tags: string[]; inheritedTags: string[]; effectiveTags: string[]; revision: number; connectedCount: number; alertCount: number; lastPeripheralAt: string | null }
const osNames: Record<string, string> = { windows: 'Windows', linux: 'Linux', darwin: 'macOS' }

export function EndpointRegistry({ permissions, renderDownloads, renderDetails }: { permissions: string[]; renderDownloads: (open: boolean, close: () => void) => ReactNode; renderDetails: (item: EndpointRecord, tab: string, section: string, close: () => void) => ReactNode }) {
  const [params, setParams] = useSearchParams()
  const [downloadsOpen, setDownloadsOpen] = useState(false)
  const q = params.get('q') ?? ''
  const tag = params.get('tag') ?? ''
  const state = params.get('state') ?? ''
  const page = Math.max(1, Number(params.get('page')) || 1)
  const selectedId = params.get('agent') ?? ''
  const search = useDebounced(q.trim())
  const tagFilter = useDebounced(tag.trim().toLowerCase())
  const clientQuery = new URLSearchParams({ q: search, tag: tagFilter, state, page: String(page) }).toString()
  const list = useQuery({ queryKey: ['agents', 'list', clientQuery], queryFn: ({ signal }) => request<{ items: EndpointRecord[]; hasNext: boolean }>('/agents?' + clientQuery, 'GET', undefined, signal), refetchInterval: 10000, retry: false })
  const detail = useQuery({ queryKey: ['agents', 'detail', selectedId], queryFn: () => request<EndpointRecord>('/agents/' + selectedId), enabled: Boolean(selectedId), refetchInterval: 5000, retry: false })
  function update(values: Record<string, string>, replace = false) { setParams(current => { for (const [key, value] of Object.entries(values)) { if (value) current.set(key, value); else current.delete(key) }; return current }, { replace, preventScrollReset: true }) }
  const devicesAvailable = permissions.includes('peripherals.read')
  const open = (id: string, tab = devicesAvailable ? 'devices' : 'hardware', section = 'devices') => update({ agent: id, tab, section })
  const filtered = Boolean(q || tag || state)
  return <>
    <header className="page-heading"><div><span className="page-eyebrow">Infrastructure / Endpoint operations</span><h1>Endpoint agents</h1><p>Classify endpoints, manage peripherals, and review connection incidents.</p></div><div className="row-actions">{devicesAvailable && <Link className="button" to="/console/peripherals">All peripherals</Link>}{permissions.includes('agents.enroll') && <button className="button-primary" onClick={() => setDownloadsOpen(true)}><Download size={16} /> Agent downloads</button>}</div></header>
    {permissions.includes('agents.enroll') && renderDownloads(downloadsOpen, () => setDownloadsOpen(false))}
    <section className="table-panel endpoint-registry" aria-label="Registered agents">
      <div className="endpoint-toolbar"><label className="search-field"><Search size={16} /><input aria-label="Search endpoints" placeholder="Hostname, asset tag, serial, or classification" value={q} maxLength={120} onChange={event => update({ q: event.target.value, page: '' }, true)} /></label><button className="icon-button" aria-label="Refresh endpoints" disabled={list.isFetching} onClick={() => void list.refetch()}><RefreshCw size={16} /></button></div>
      <div className="endpoint-filters"><label>Classification tag<input value={tag} maxLength={48} placeholder="e.g. department:finance" onChange={event => update({ tag: event.target.value, page: '' }, true)} /></label><label>Status<select aria-label="Endpoint status filter" value={state} onChange={event => update({ state: event.target.value, page: '' })}><option value="">All endpoints</option><option value="online">Online</option><option value="offline">Offline</option><option value="revoked">Revoked</option>{devicesAvailable && <option value="alerts">Needs device review</option>}</select></label>{filtered && <button className="text-button" onClick={() => update({ q: '', tag: '', state: '', page: '' })}>Clear filters</button>}<span className="endpoint-refresh-note"><span className="live-dot" />Connection changes update automatically</span></div>
      {list.isPending && <p className="table-state" role="status">Loading endpoints…</p>}
      {list.isError && <div className="device-empty" role="alert"><h3>Could not load endpoints</h3><p>{list.error.message}</p><button onClick={() => void list.refetch()}>Try again</button></div>}
      {list.data?.items.length === 0 && <div className="device-empty"><Monitor size={28} /><h3>{filtered ? 'No matching endpoints' : 'Enroll your first endpoint'}</h3><p>{filtered ? 'Try another hostname, tag, or status.' : 'Download the matching agent, generate an enrollment token, and run setup on the device.'}</p>{filtered ? <button onClick={() => update({ q: '', tag: '', state: '', page: '' })}>Clear filters</button> : permissions.includes('agents.enroll') && <button onClick={() => setDownloadsOpen(true)}>Open agent downloads</button>}</div>}
      {!!list.data?.items.length && <div className="endpoint-list"><div className="endpoint-list-head" aria-hidden="true"><span>Endpoint</span><span>Platform & status</span><span>Classification</span><span>Connected devices</span><span>Actions</span></div>{list.data.items.map(item => <article className="endpoint-row" key={item.id} aria-label={item.hostname || 'Endpoint awaiting inventory'}>
        <div className="endpoint-identity"><span className="endpoint-icon"><Monitor size={22} /></span><div><button className="text-button endpoint-name" onClick={() => open(item.id)}>{item.hostname || 'Awaiting first inventory'}</button>{item.assetNumber && <Link className="cell-detail" to={'/console/assets?asset=' + item.assetId}>{item.assetNumber}</Link>}<small className="cell-detail">{item.serial ? 'Serial: ' + item.serial : 'Last seen ' + new Date(item.lastSeen).toLocaleString()}</small></div></div>
        <div className="endpoint-platform"><span>{osNames[item.osFamily] || item.osFamily || 'Waiting for scan'}</span><span className={item.status === 'online' ? 'badge' : 'badge badge-muted'}>{item.status}</span></div>
        <div className="endpoint-classification">{item.effectiveTags.length ? <><TagChips tags={item.tags} limit={2} /><TagChips tags={item.inheritedTags.filter(tag => !item.tags.includes(tag))} inherited limit={2} /></> : <span className="muted">Not classified</span>}</div>
        <div className="endpoint-connections">{devicesAvailable ? <><button className="text-button" onClick={() => open(item.id, 'devices')}><Usb size={14} />{item.connectedCount} connected</button>{item.alertCount > 0 ? <button className="endpoint-alert-button" onClick={() => open(item.id, 'devices', 'alerts')}><Bell size={13} />{item.alertCount} need review</button> : <small className="muted">{item.lastPeripheralAt ? 'No pending alerts' : 'Awaiting device baseline'}</small>}</> : <span className="muted">No device access</span>}</div>
        <div className="endpoint-actions"><button onClick={() => open(item.id)}>View endpoint</button></div>
      </article>)}</div>}
      <Pagination page={page} next={list.data?.hasNext} setPage={value => update({ page: value === 1 ? '' : String(value) })} />
    </section>
    {selectedId && detail.isError && <p role="alert" className="field-error">{detail.error.message} <button onClick={() => update({ agent: '', tab: '', section: '' })}>Close endpoint</button></p>}
    {selectedId && detail.isPending && <p role="status">Opening endpoint…</p>}
    {detail.data && selectedId && renderDetails(detail.data, params.get('tab') ?? '', params.get('section') ?? '', () => update({ agent: '', tab: '', section: '' }, true))}
  </>
}
