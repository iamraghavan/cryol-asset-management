import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { AlertCircle, Bell, Check, CheckCheck, ChevronRight, Clock, Headphones, Keyboard, Monitor, Mouse, RefreshCw, Search, Usb } from 'lucide-react'
import { request } from './lib/api'
import { useDebounced } from './lib/inventory'
import { Pagination } from './asset-operations'
import { RecordDrawer } from './components/record-drawer'
import { ClassificationEditor, TagChips } from './components/classification-tags'

export type Peripheral = { id: string; agentId: string; hostname: string; osFamily: string; name: string; class: string; transport: string; manufacturer: string; serial: string; health: string; connected: boolean; firstSeen: string; lastSeen: string; changedAt: string; agentStatus: string; collectionStatus: string; observationFresh: boolean; lastCollectedAt: string | null; tags: string[]; inheritedTags: string[]; effectiveTags: string[]; revision: number; openAlerts: number }
type DeviceEvent = { id: string; agentId: string; deviceId: string; hostname: string; name: string; kind: string; isNew: boolean | null; severity: string; class: string; transport: string; observedAt: string; receivedAt: string; acknowledgedAt: string | null; acknowledgedBy?: string; acknowledgementNote: string; resolvedAt: string | null; tags: string[]; inheritedTags: string[] }
type DevicePage = { items: Peripheral[]; hasNext: boolean }
type EventPage = { items: DeviceEvent[]; hasNext: boolean }
type Section = 'devices' | 'alerts' | 'history'
const date = (value: string | null) => value ? new Date(value).toLocaleString() : 'Not reported yet'
const classNames: Record<string, string> = { keyboard: 'Keyboard', mouse: 'Mouse / touchpad', hid: 'Input device', display: 'Display', audio: 'Audio', printer: 'Printer', camera: 'Camera', storage: 'Storage', hub: 'USB hub', bluetooth: 'Bluetooth', other: 'Other device' }
const eventTitle = (event: DeviceEvent) => event.kind === 'discovered' ? 'First observed' : event.kind === 'disconnected' ? 'Disconnected' : event.isNew === true ? 'New device connected' : event.isNew === false ? 'Reconnected' : 'Connected'
const pending = (event: DeviceEvent) => event.kind !== 'discovered' && !event.acknowledgedAt && !event.resolvedAt

function DeviceIcon({ category }: { category: string }) { const Icon = ({ keyboard: Keyboard, mouse: Mouse, display: Monitor, audio: Headphones } as Record<string, typeof Usb>)[category] ?? Usb; return <Icon size={21} aria-hidden="true" /> }

export function Peripherals({ permissions }: { permissions: string[] }) {
  const [params, setParams] = useSearchParams()
  const agentId = params.get('agent') ?? ''
  const [find, setFind] = useState('')
  const q = useDebounced(find.trim())
  const agents = useQuery({ queryKey: ['agents', 'scope-picker', q], queryFn: () => request<{ items: { id: string; hostname: string }[] }>('/agents?' + new URLSearchParams({ q })), enabled: permissions.includes('agents.read'), retry: false })
  const selected = useQuery({ queryKey: ['agents', 'detail', agentId], queryFn: () => request<{ id: string; hostname: string }>('/agents/' + agentId), enabled: Boolean(agentId) && permissions.includes('agents.read'), retry: false })
  const section = params.get('section')
  return <>
    <header className="page-heading"><div><h1>Connected devices</h1><p>See what is attached, review changes, and keep every endpoint classified.</p></div><Link className="button" to="/console/agents">Endpoint agents <ChevronRight size={15} /></Link></header>
    {permissions.includes('agents.read') && <div className="endpoint-scope"><label>Find endpoint<input value={find} maxLength={120} onChange={event => setFind(event.target.value)} placeholder="Search by hostname…" /></label><label>Endpoint<select aria-label="Endpoint scope" value={agentId} onChange={event => { setParams(current => { if (event.target.value) current.set('agent', event.target.value); else current.delete('agent'); return current }) }}><option value="">All endpoints</option>{agentId && !agents.data?.items.some(item => item.id === agentId) && <option value={agentId}>{selected.data?.hostname || 'Selected endpoint'}</option>}{agents.data?.items.map(item => <option key={item.id} value={item.id}>{item.hostname || 'Awaiting first scan'}</option>)}</select></label>{agentId && <Link className="text-button" to={'/console/agents?' + new URLSearchParams({ agent: agentId, tab: 'devices' })}>Open endpoint overview</Link>}</div>}
    <PeripheralInventory key={agentId + ':' + (params.get('tag') ?? '') + ':' + section} permissions={permissions} agentId={agentId} initialSection={section === 'alerts' || section === 'history' ? section : 'devices'} initialTag={params.get('tag') ?? ''} />
  </>
}

export function PeripheralInventory({ permissions, agentId = '', embedded = false, initialSection = 'devices', initialTag = '' }: { permissions: string[]; agentId?: string; embedded?: boolean; initialSection?: Section; initialTag?: string }) {
  const [section, setSection] = useState<Section>(initialSection)
  const [search, setSearch] = useState('')
  const [state, setState] = useState('')
  const [tag, setTag] = useState(initialTag)
  const [category, setCategory] = useState('')
  const [view, setView] = useState('user')
  const [filtersExpanded, setFiltersExpanded] = useState(false)
  const [page, setPage] = useState(1)
  const [selection, setSelection] = useState<{ scope: string; ids: string[] }>({ scope: '', ids: [] })
  const [reviewing, setReviewing] = useState<DeviceEvent[]>([])
  const [selectedDevice, setSelectedDevice] = useState<{ agent: string; device: string } | null>(null)
  const [message, setMessage] = useState('')
  const q = useDebounced(search.trim())
  const tagFilter = useDebounced(tag.trim().toLowerCase())
  const client = useQueryClient()
  const id = useId()
  const summary = useQuery({ queryKey: ['peripherals', 'summary', agentId, view], queryFn: () => request<{ connected: number; disconnected: number; unacknowledged: number; critical: number; systemCount: number; lastObservedAt: string | null }>('/peripherals/summary?' + new URLSearchParams({ agent: agentId, view })), refetchInterval: 5000, retry: false })
  const filter = section === 'alerts' ? 'unacknowledged' : state
  const query = new URLSearchParams({ q, state: filter, agent: agentId, tag: tagFilter, class: category, view, page: String(page) }).toString()
  const devices = useQuery({ queryKey: ['peripherals', 'devices', query], queryFn: ({ signal }) => request<DevicePage>('/peripherals?' + query, 'GET', undefined, signal), enabled: section === 'devices', refetchInterval: 5000, retry: false })
  const events = useQuery({ queryKey: ['peripherals', 'events', query], queryFn: ({ signal }) => request<EventPage>('/peripheral-events?' + query, 'GET', undefined, signal), enabled: section !== 'devices', refetchInterval: 5000, retry: false })
  const deviceDetail = useQuery({ queryKey: ['peripherals', 'detail', selectedDevice], queryFn: () => request<DevicePage>('/peripherals?' + new URLSearchParams({ agent: selectedDevice!.agent, device: selectedDevice!.device, view: 'all' })), enabled: Boolean(selectedDevice), refetchInterval: 5000, retry: false })
  const canReview = permissions.includes('peripherals.manage')
  const scope = [query, section].join(':')
  const selectedIds = selection.scope === scope ? selection.ids : []
  const visibleAlerts = events.data?.items.filter(pending) ?? []
  const list = section === 'devices' ? devices : events
  const changeSection = (value: Section) => { setSection(value); setPage(1); setState('') }
  const filtered = Boolean(search || tag || category || state)
  const openDevice = (agent: string, device: string) => setSelectedDevice({ agent, device })
  return <div className={embedded ? 'peripheral-inventory peripheral-inventory-embedded' : 'peripheral-inventory'}>
    <div className="device-metrics" aria-label="Device connection summary">
      <button onClick={() => { changeSection('devices'); setState('connected') }}><span>Connected</span><strong>{summary.data?.connected ?? '—'}</strong><small>Last known state</small></button>
      <button onClick={() => { changeSection('devices'); setState('disconnected') }}><span>Disconnected</span><strong>{summary.data?.disconnected ?? '—'}</strong><small>Previously seen devices</small></button>
      <button className={summary.data?.unacknowledged ? 'metric-alert' : ''} onClick={() => changeSection('alerts')}><span>Needs review</span><strong>{summary.data?.unacknowledged ?? '—'}</strong><small>{summary.data?.critical ? summary.data.critical + ' critical' : 'Connection changes'}</small></button>
    </div>
    {summary.isError && <p role="alert" className="field-error">{summary.error.message}</p>}
    <section className="table-panel device-panel">
      <div className="device-tabs" role="tablist" aria-label="Connected device sections">{(['devices', 'alerts', 'history'] as const).map(tab => <button role="tab" id={id + tab} aria-controls={id + '-panel'} aria-selected={section === tab} key={tab} onClick={() => changeSection(tab)}>{tab === 'devices' ? <Usb size={16} /> : tab === 'alerts' ? <Bell size={16} /> : <Clock size={16} />}{ { devices: 'Devices', alerts: 'Connection alerts', history: 'Connection history' }[tab]}{tab === 'alerts' && !!summary.data?.unacknowledged && <span className="alert-count">{summary.data.unacknowledged}</span>}</button>)}</div>
      <div className="device-filter-bar"><label className="search-field"><Search size={16} /><input aria-label="Search connected devices" value={search} maxLength={120} onChange={event => { setSearch(event.target.value); setPage(1) }} placeholder="Search devices, serials, or hostnames" /></label><button className="icon-button" aria-label="Refresh device inventory" title="Refresh device inventory" disabled={list.isFetching} onClick={() => { void client.invalidateQueries({ queryKey: ['peripherals'] }) }}><RefreshCw size={16} className={list.isFetching ? 'auth-spinner' : ''} /></button></div>
      <div className={filtersExpanded ? "device-filters device-filters-expanded" : "device-filters"}><label>View<select aria-label="Device inventory view" value={view} onChange={event => { setView(event.target.value); setPage(1); setState('') }}><option value="user">User peripherals</option><option value="system">System devices &amp; interfaces</option><option value="all">All OS devices</option></select></label><button type="button" className="device-extra-filter-toggle" aria-label="More device filters" aria-expanded={filtersExpanded} onClick={() => setFiltersExpanded(!filtersExpanded)}>Filters{[category,tag,state].some(Boolean) ? " · active" : ""}</button><label>Device type<select value={category} onChange={event => { setCategory(event.target.value); setPage(1) }}><option value="">All types</option>{Object.entries(classNames).map(([value, label]) => <option value={value} key={value}>{label}</option>)}</select></label><label>Classification tag<input value={tag} maxLength={48} onChange={event => { setTag(event.target.value); setPage(1) }} placeholder="e.g. department:finance" /></label>{section !== 'alerts' && <label>{section === 'devices' ? 'Connection state' : 'History filter'}<select aria-label={section === 'devices' ? 'Connection state' : 'History filter'} value={state} onChange={event => { setState(event.target.value); setPage(1) }}><option value="">All {section === 'devices' ? 'states' : 'events'}</option><option value="connected">{section === 'devices' ? 'Last known connected' : 'Connections'}</option><option value="disconnected">Disconnections</option>{section === 'history' && <><option value="discovered">First observations</option><option value="reviewed">Reviewed</option><option value="resolved">Automatically resolved</option></>}</select></label>}{filtered && <button className="text-button" onClick={() => { setSearch(''); setTag(''); setCategory(''); setState(''); setPage(1) }}>Clear filters</button>}</div>
      {view === 'user' && !!summary.data?.systemCount && <div className="system-device-notice">{summary.data.systemCount} OS controllers and interfaces are kept in the system view.<button className="text-button" onClick={() => { setView('system'); setPage(1); setState('') }}>Show system devices</button></div>}<div className="inventory-freshness"><span><span className="live-dot" />Updates automatically</span><small>Last successful observation: {date(summary.data?.lastObservedAt ?? null)}</small></div>
      {message && <p className="inline-success review-success" role="status">{message}</p>}
      {list.isError && <div className="device-empty" role="alert"><AlertCircle /><h3>Could not load device data</h3><p>{list.error.message}</p><button onClick={() => void list.refetch()}>Try again</button></div>}
      {list.isPending && <p className="table-state" role="status">Loading devices…</p>}
      <div id={id + '-panel'} role="tabpanel" aria-labelledby={id + section}>
        {section === 'devices' && devices.data && (devices.data.items.length ? <div className="device-groups">{[...new Set(devices.data.items.map(item => item.class))].sort((a,b) => (['keyboard','mouse','display','printer','camera','audio','storage'].indexOf(a) + 1 || 99) - (['keyboard','mouse','display','printer','camera','audio','storage'].indexOf(b) + 1 || 99)).map(group => <details className="device-group" key={group} open={Boolean(category || search) || (view === 'user' && ['keyboard','mouse','display'].includes(group))}><summary><DeviceIcon category={group} /><strong>{classNames[group] || group}</strong><span>{devices.data!.items.filter(item => item.class === group).length} records</span></summary><div className="device-card-grid">{devices.data!.items.filter(item => item.class === group).map(device => {
          const unconfirmed = !device.observationFresh
          return <article className={'device-card ' + (!device.connected ? 'device-card-disconnected' : '')} key={device.agentId + device.id}>
            <div className="device-card-title"><span className="device-category-icon"><DeviceIcon category={device.class} /></span><div><h3>{device.name}</h3><span>{classNames[device.class] || device.class} · {device.transport.toUpperCase()}</span></div></div>
            <div className="device-card-state"><span className={device.connected ? 'badge' : 'badge badge-warning'}>{unconfirmed ? 'Last known ' : ''}{device.connected ? 'Connected' : 'Disconnected'}</span>{device.openAlerts > 0 && <button className="text-button alert-text" onClick={() => { changeSection('alerts'); setSearch(device.name) }}>{device.openAlerts} alert{device.openAlerts === 1 ? '' : 's'}</button>}</div>
            {!embedded && <p className="device-endpoint"><Monitor size={13} />{permissions.includes('agents.read') ? <Link to={'/console/agents?' + new URLSearchParams({ agent: device.agentId, tab: 'devices' })}>{device.hostname || 'Endpoint'}</Link> : device.hostname}</p>}
            {unconfirmed && <p className="device-state-note">{device.agentStatus === 'revoked' ? 'Agent revoked' : device.agentStatus === 'offline' ? 'Endpoint is offline' : device.collectionStatus !== 'complete' ? 'Collector unavailable' : 'Waiting for a fresh observation'}; current connection is unconfirmed.</p>}
            <TagChips tags={device.tags} limit={2} /><TagChips tags={device.inheritedTags.filter(tag => !device.tags.includes(tag))} inherited limit={2} />
            <footer><small>{device.serial ? 'Serial: ' + device.serial : 'Observed ' + date(device.lastSeen)}</small><button className="text-button" onClick={() => openDevice(device.agentId, device.id)}>History and tags <ChevronRight size={14} /></button></footer>
          </article>
        })}</div></details>)}</div> : <div className="device-empty"><Usb size={28} /><h3>{filtered ? 'No devices match these filters' : 'No connected-device inventory yet'}</h3><p>{filtered ? 'Try another tag, type, or search term.' : 'Run an updated agent on this endpoint. Its first scan will establish the device baseline.'}</p>{filtered && <button onClick={() => { setSearch(''); setTag(''); setCategory(''); setState('') }}>Clear filters</button>}</div>)}
        {section !== 'devices' && events.data && <>
          {section === 'alerts' && canReview && visibleAlerts.length > 0 && <div className="alert-review-toolbar"><label><input type="checkbox" aria-label="Select all visible alerts" checked={visibleAlerts.every(event => selectedIds.includes(event.id))} onChange={event => setSelection({ scope, ids: event.target.checked ? visibleAlerts.map(event => event.id) : [] })} />Select visible alerts</label><button disabled={!selectedIds.length} onClick={() => setReviewing(visibleAlerts.filter(event => selectedIds.includes(event.id)))}><CheckCheck size={15} />Review selected{selectedIds.length ? ' (' + selectedIds.length + ')' : ''}</button></div>}
          {events.data.items.length ? <EventTimeline events={events.data.items} embedded={embedded} canReview={canReview} selectedIds={section === 'alerts' ? selectedIds : undefined} onSelect={event => setSelection({ scope, ids: selectedIds.includes(event.id) ? selectedIds.filter(id => id !== event.id) : [...selectedIds, event.id] })} onReview={event => setReviewing([event])} onDevice={event => openDevice(event.agentId, event.deviceId)} /> : <div className="device-empty">{section === 'alerts' ? <CheckCheck size={28} /> : <Clock size={28} />}<h3>{section === 'alerts' ? 'No alerts need review' : 'No connection events found'}</h3><p>{section === 'alerts' ? 'New device connections and disconnections will appear here automatically.' : 'History begins with the first successful device observation.'}</p></div>}
        </>}
      </div>
      <Pagination page={page} next={list.data?.hasNext} setPage={setPage} />
    </section>
    <details className="tracking-help"><summary>How device tracking works</summary><p>The agent checks for changes every five seconds by default. Live notifications appear after successful collection and upload. Initial discovery is quiet; later connections and disconnections create alerts. Failed scans and offline endpoints preserve the last known state. OS device nodes can include multiple interfaces for one physical device.</p></details>
    {selectedDevice && <RecordDrawer title={deviceDetail.data?.items[0]?.name ?? 'Device details'} description="Connection history and classification" onClose={() => setSelectedDevice(null)} wide><div className="drawer-body">{deviceDetail.isPending && <p role="status">Loading device…</p>}{deviceDetail.isError && <p role="alert">{deviceDetail.error.message}</p>}{deviceDetail.data?.items[0] && <DeviceDetails device={deviceDetail.data.items[0]} permissions={permissions} onReview={event => setReviewing([event])} />}</div></RecordDrawer>}
    {reviewing.length > 0 && <ReviewAlerts events={reviewing} close={() => setReviewing([])} onReviewed={count => { setReviewing([]); setSelection({ scope, ids: [] }); setPage(1); setMessage(count ? count + ' alert' + (count === 1 ? '' : 's') + ' marked reviewed.' : 'These alerts were already reviewed or resolved.'); }} />}
  </div>
}

function EventTimeline({ events, embedded, canReview, selectedIds, onSelect, onReview, onDevice }: { events: DeviceEvent[]; embedded?: boolean; canReview: boolean; selectedIds?: string[]; onSelect?: (event: DeviceEvent) => void; onReview: (event: DeviceEvent) => void; onDevice?: (event: DeviceEvent) => void }) {
  return <ol className="connection-timeline">{events.map(event => <li className={'connection-event ' + event.severity} key={event.id}>
    <div className="event-marker">{selectedIds && pending(event) ? <input type="checkbox" aria-label={'Select alert for ' + event.name} checked={selectedIds.includes(event.id)} onChange={() => onSelect?.(event)} /> : event.kind === 'disconnected' ? <AlertCircle size={18} /> : <Usb size={18} />}</div>
    <div className="event-body"><div className="event-title"><strong>{eventTitle(event)}</strong>{event.severity === 'critical' && <span className="badge badge-critical">Critical device</span>}<time dateTime={event.observedAt}>{date(event.observedAt)}</time></div><p>{event.name}{!embedded && <span> · {event.hostname || 'Endpoint'}</span>}</p><TagChips tags={[...(event.tags ?? []), ...(event.inheritedTags ?? [])]} limit={4} />
      {event.acknowledgedAt ? <small className="event-resolution"><Check size={13} />Reviewed{event.acknowledgedBy ? ' by ' + event.acknowledgedBy : ''} · {date(event.acknowledgedAt)}{event.acknowledgementNote && ' · ' + event.acknowledgementNote}</small> : event.resolvedAt ? <small className="event-resolution">Resolved automatically when the connection changed · {date(event.resolvedAt)}</small> : event.kind === 'discovered' ? <small className="event-resolution">Baseline observation · no action needed</small> : <small className="event-resolution alert-text">Needs review</small>}
      <details className="event-receipt"><summary>Observation details</summary><p>Received {date(event.receivedAt)}{event.class && ' · ' + (classNames[event.class] || event.class)}{event.transport && ' · ' + event.transport}</p></details>
    </div><div className="event-actions">{pending(event) && canReview && <button onClick={() => onReview(event)}>Review</button>}{onDevice && <button className="text-button" onClick={() => onDevice(event)}>Device history</button>}</div>
  </li>)}</ol>
}

function DeviceDetails({ device, permissions, onReview }: { device: Peripheral; permissions: string[]; onReview: (event: DeviceEvent) => void }) {
  const [page, setPage] = useState(1)
  const history = useQuery({ queryKey: ['peripherals', 'device-history', device.agentId, device.id, page], queryFn: () => request<EventPage>('/peripheral-events?' + new URLSearchParams({ agent: device.agentId, device: device.id, page: String(page) })), refetchInterval: 5000, retry: false })
  return <>
    <div className="device-detail-summary"><span className="device-category-icon"><DeviceIcon category={device.class} /></span><div><strong>{device.hostname || 'Endpoint'}</strong><p>{classNames[device.class] || device.class} · {device.transport.toUpperCase()} · {device.connected ? 'Last seen connected' : 'Last seen disconnected'}</p></div></div>
    <dl className="asset-details"><div><dt>First observed</dt><dd>{date(device.firstSeen)}</dd></div><div><dt>Last observed connected</dt><dd>{date(device.lastSeen)}</dd></div><div><dt>Last connection change</dt><dd>{date(device.changedAt)}</dd></div><div><dt>Device health</dt><dd>{device.health === 'ok' ? 'OK' : device.health === 'error' ? 'OS reported an error' : 'Not reported'}</dd></div></dl>
    <ClassificationEditor tags={device.tags} inheritedTags={device.inheritedTags} revision={device.revision} canEdit={permissions.includes('peripherals.manage') && device.agentStatus !== 'revoked'} endpoint={'/agents/' + device.agentId + '/peripherals/' + encodeURIComponent(device.id) + '/tags'} />
    <h3>Connection timeline</h3>{history.isPending && <p role="status">Loading history…</p>}{history.isError && <p role="alert">{history.error.message}</p>}{history.data && <><EventTimeline events={history.data.items} embedded canReview={permissions.includes('peripherals.manage')} onReview={onReview} /><Pagination page={page} next={history.data.hasNext} setPage={setPage} /></>}
    <details className="technical-details"><summary>Technical identifiers</summary><dl><dt>Endpoint agent</dt><dd><code>{device.agentId}</code></dd><dt>Device identity</dt><dd><code>{device.id}</code></dd>{device.serial && <><dt>Serial number</dt><dd>{device.serial}</dd></>}</dl></details>
  </>
}

function ReviewAlerts({ events, close, onReviewed }: { events: DeviceEvent[]; close: () => void; onReviewed: (count: number) => void }) {
  const [note, setNote] = useState('')
  const client = useQueryClient()
  const save = useMutation({ mutationFn: () => request<{ updated: number }>('/peripheral-events/acknowledge', 'POST', { ids: events.map(event => event.id), note }), onSuccess: async result => { await Promise.all([client.invalidateQueries({ queryKey: ['peripherals'] }), client.invalidateQueries({ queryKey: ['agents'] })]); onReviewed(result.updated) } })
  return <RecordDrawer title={'Review ' + events.length + ' device alert' + (events.length === 1 ? '' : 's')} description="Record that these connection changes have been checked." onClose={() => { if (!save.isPending) close() }}><form className="drawer-form" onSubmit={event => { event.preventDefault(); save.mutate() }}><div className="drawer-body"><ul className="review-device-list">{events.slice(0, 6).map(event => <li key={event.id}><strong>{event.name}</strong><span>{eventTitle(event)} · {event.hostname}</span></li>)}</ul>{events.length > 6 && <p>And {events.length - 6} more selected alerts.</p>}<label className="review-note">Review note (optional)<textarea value={note} maxLength={1000} onChange={event => setNote(event.target.value)} placeholder="e.g. Replacement keyboard approved by IT" /></label><p className="muted">Reviewing an alert records your acknowledgement. It does not change the device connection.</p>{save.isError && <p role="alert">{save.error.message}</p>}</div><footer className="drawer-footer"><button type="button" disabled={save.isPending} onClick={close}>Cancel</button><button className="button-primary" disabled={save.isPending}><CheckCheck size={15} />{save.isPending ? 'Saving…' : 'Mark reviewed'}</button></footer></form></RecordDrawer>
}
