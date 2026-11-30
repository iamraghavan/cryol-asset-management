import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { z } from 'zod'
import { DataTable } from './components/data-table'
import { RecordDrawer } from './components/record-drawer'
import { request } from './lib/api'
import { useDebounced } from './lib/inventory'

export type MaintenanceMode = 'work-orders' | 'locations' | 'qualifications' | 'asset-details' | 'parts' | 'stock' | 'movements' | 'plans' | 'notifications' | 'jobs'
type EditorKind = MaintenanceMode | 'readings'
type Row = Record<string, unknown>
type Field = { key: string; label: string; kind?: string; options?: string[]; required?: boolean }
type Info = { title: string; description: string; columns: string[]; fields: Field[]; permission?: string }
const field = (key: string, label: string, kind = 'text', required = false): Field => ({ key, label, kind, required })
const config: Record<EditorKind, Info> = {
  'work-orders': { title: 'Work orders', description: 'Assign qualified technicians and track planned, unplanned, reactive and corrective work through completion.', columns: ['number', 'title', 'asset', 'kind', 'priority', 'status', 'dueAt', 'actualCost', 'currency'], permission: 'maintenance.manage', fields: [
    field('assetId', 'Asset', 'asset', true), field('title', 'Work order title', 'text', true),
    { key: 'kind', label: 'Work type', options: ['planned', 'unplanned', 'reactive', 'corrective'], required: true },
    { key: 'priority', label: 'Priority', options: ['low', 'normal', 'high', 'critical'] },
    { key: 'status', label: 'Status', options: ['open', 'assigned', 'in_progress', 'on_hold', 'completed', 'cancelled'] },
    field('technicianId', 'Technician', 'employee'), field('requiredSkill', 'Required skill code'),
    field('dueAt', 'Due at', 'datetime-local'), field('notes', 'Completion notes', 'textarea'),
    field('laborHours', 'Labor hours', 'amount'), field('actualCost', 'Cost excluding spare parts', 'amount'), field('currency', 'Currency code'),
  ] },
  locations: { title: 'Locations and storerooms', description: 'Build a location hierarchy and designate stores that hold spare parts.', columns: ['code', 'name', 'storeroom'], permission: 'maintenance.manage', fields: [field('code', 'Location code', 'text', true), field('name', 'Location name', 'text', true), field('parentId', 'Parent location', 'location'), field('storeroom', 'Storeroom', 'checkbox')] },
  qualifications: { title: 'Technician qualifications', description: 'Track skills, certificate references and expiry dates used to authorize work assignments.', columns: ['employee', 'skill', 'certificate', 'expiresOn'], permission: 'maintenance.manage', fields: [field('employeeId', 'Employee or contractor', 'employee', true), field('skill', 'Skill code', 'text', true), field('certificate', 'Certificate reference'), field('expiresOn', 'Certificate expires', 'date')] },
  'asset-details': { title: 'Asset hierarchy and financials', description: 'Record parent assets, location, technician, specifications, acquisition cost and warranty.', columns: ['asset', 'acquisitionCost', 'currency', 'warrantyUntil', 'specifications'], permission: 'maintenance.manage', fields: [field('assetId', 'Asset', 'asset', true), field('parentId', 'Parent asset', 'asset'), field('locationId', 'Location', 'location'), field('technicianId', 'Responsible technician', 'employee'), field('acquisitionCost', 'Acquisition cost', 'amount'), field('currency', 'Currency code'), field('warrantyUntil', 'Warranty expires', 'date'), field('specifications', 'Specifications (JSON object)', 'json')] },
  parts: { title: 'Spare parts', description: 'Maintain part references, criticality and unit costs. Balances are tracked by storeroom.', columns: ['sku', 'name', 'critical', 'unitCost', 'currency'], permission: 'stock.manage', fields: [field('sku', 'Part SKU', 'text', true), field('name', 'Part name', 'text', true), field('critical', 'Critical spare', 'checkbox'), field('unitCost', 'Unit cost', 'amount'), field('currency', 'Currency code')] },
  stock: { title: 'Storeroom stock', description: 'Create a stock record per part and storeroom. Record receipts, issues and transfers through Stock movements.', columns: ['sku', 'name', 'location', 'quantity', 'reorderLevel', 'critical', 'low'], permission: 'stock.manage', fields: [field('partId', 'Spare part', 'part', true), field('locationId', 'Storeroom', 'location', true), field('reorderLevel', 'Reorder level', 'number', true)] },
  movements: { title: 'Stock movements', description: 'Whole-unit receipts, issues and transfers. Quantities cannot become negative; identical retries cannot duplicate stock.', columns: ['sku', 'location', 'delta', 'reason', 'unitCost', 'currency', 'occurredAt'], permission: 'stock.manage', fields: [field('stockId', 'Source stock', 'stock', true), field('destinationStockId', 'Destination stock for transfer', 'stock'), field('workOrderId', 'Work order for issue', 'work-order'), field('delta', 'Quantity change (negative for issue or transfer)', 'number', true), field('reason', 'Movement reason', 'textarea', true)] },
  plans: { title: 'Maintenance plans', description: 'Schedule inspections and optionally trigger corrective work from condition readings. Interval also controls alert cooldown.', columns: ['title', 'asset', 'intervalHours', 'dueAt', 'metric', 'threshold', 'unit', 'enabled'], permission: 'maintenance.manage', fields: [field('assetId', 'Asset', 'asset', true), field('title', 'Plan title', 'text', true), field('intervalHours', 'Interval / cooldown hours', 'number', true), field('dueAt', 'Next due at', 'datetime-local', true), field('requiredSkill', 'Required skill code'), field('metric', 'Condition metric'), field('threshold', 'Condition threshold', 'threshold'), { key: 'direction', label: 'Threshold direction', options: ['above', 'below'] }, field('unit', 'Metric unit'), field('enabled', 'Enabled', 'checkbox')] },
  notifications: { title: 'Maintenance notifications', description: 'Low-stock alerts are created by the background worker once per low-stock episode.', columns: ['title', 'createdAt', 'readAt'], permission: 'maintenance.manage', fields: [] },
  jobs: { title: 'Background jobs', description: 'PostgreSQL retains pending events if Redis is unavailable. Review failed jobs and retry after resolving the cause.', columns: ['kind', 'state', 'createdAt', 'attempts', 'lastError'], permission: 'maintenance.manage', fields: [] },
  readings: { title: 'Condition reading', description: 'Record a measurement in the plan’s configured unit. Readings must be recent and use a unique submission identifier.', columns: [], permission: 'maintenance.manage', fields: [field('value', 'Measured value', 'threshold', true), field('unit', 'Metric unit', 'text', true), field('observedAt', 'Observed at', 'datetime-local', true)] },
}
const labels: Record<string, string> = { asset: 'Asset', name: 'Name', title: 'Title', code: 'Code', sku: 'SKU', status: 'Status', kind: 'Type', number: 'Number', dueAt: 'Due', actualCost: 'Cost excluding parts', currency: 'Currency', critical: 'Critical', low: 'Below reorder level', quantity: 'Quantity', reorderLevel: 'Reorder level', employee: 'Employee / contractor', skill: 'Skill', expiresOn: 'Expires', certificate: 'Certificate', acquisitionCost: 'Acquisition cost', warrantyUntil: 'Warranty expires', specifications: 'Specifications', unitCost: 'Unit cost', location: 'Storeroom', delta: 'Quantity change', reason: 'Reason', intervalHours: 'Interval (hours)', metric: 'Metric', threshold: 'Threshold', enabled: 'Enabled', unit: 'Unit', state: 'State', attempts: 'Attempts', lastError: 'Last error', createdAt: 'Created', occurredAt: 'Occurred', readAt: 'Read', priority: 'Priority', storeroom: 'Storeroom' }
function display(value: unknown) { return value == null || value === '' ? '—' : typeof value === 'boolean' ? value ? 'Yes' : 'No' : typeof value === 'object' ? JSON.stringify(value) : String(value) }
const endpoint = (kind: string) => '/maintenance/' + kind

export function Maintenance({ mode, permissions }: { mode: MaintenanceMode; permissions: string[] }) {
  const info = config[mode]
  const client = useQueryClient()
  const [page, setPage] = useState(1)
  const [historyID, setHistoryID] = useState<string | null>(null)
  const [search, setSearch] = useState('')
  const [editor, setEditor] = useState<{ kind: EditorKind; row: Row } | null>(null)
  const q = useDebounced(search.trim())
  const canRead = permissions.includes('maintenance.read')
  const canWrite = Boolean(info.permission && permissions.includes(info.permission))
  const list = useQuery({
    queryKey: ['maintenance', mode, page, q], enabled: canRead, retry: false,
    queryFn: ({ signal }) => request<{ items: Row[]; hasNext: boolean }>(endpoint(mode) + '?' + new URLSearchParams({ q, page: String(page) }), 'GET', undefined, signal),
  })
  const refresh = async () => { await Promise.all([client.invalidateQueries({ queryKey: ['maintenance'] }), client.invalidateQueries({ queryKey: ['dashboard'] })]) }
  const action = useMutation({
    mutationFn: (row: Row) => request(endpoint(mode) + '/' + String(row.id) + (mode === 'jobs' ? '/retry' : ''), mode === 'jobs' ? 'POST' : 'PUT', {}),
    onSuccess: refresh,
  })
  const columns = useMemo<ColumnDef<Row>[]>(() => [
    ...info.columns.map(key => ({ accessorKey: key, header: labels[key] ?? key, cell: ({ row }: { row: { original: Row } }) => display(row.original[key]) })),
    ...(canWrite || mode === 'work-orders' ? [{ id: 'actions', header: 'Actions', cell: ({ row }: { row: { original: Row } }) => {
      const record = row.original
      if (mode === 'notifications') return !record.readAt && <button disabled={action.isPending} onClick={() => action.mutate(record)}>Mark read</button>
      if (mode === 'jobs') return record.state === 'failed' && <button disabled={action.isPending} onClick={() => action.mutate(record)}>Retry job</button>
      if (mode === 'movements') return null
      if (mode === 'work-orders') return <div className="row-actions"><button onClick={() => setHistoryID(String(record.id))}>History</button>{canWrite && !['completed', 'cancelled'].includes(String(record.status)) && <button onClick={() => setEditor({ kind: mode, row: record })}>Edit</button>}</div>
      return <div className="row-actions"><button onClick={() => setEditor({ kind: mode, row: record })}>Edit</button>{mode === 'plans' && Boolean(record.metric) && <button onClick={() => setEditor({ kind: 'readings', row: { id: record.id, unit: record.unit } })}>Record condition</button>}</div>
    } }] : []),
  ], [info, canWrite, mode, action])
  if (!canRead) return <p>You do not have permission to view maintenance operations.</p>
  return <>
    <header className="page-heading"><div><h1>{info.title}</h1><p>{info.description}</p></div><div className="row-actions">
      <button onClick={() => void list.refetch()} disabled={list.isFetching}>Refresh</button>
      {canWrite && info.fields.length > 0 && <button className="button-primary" onClick={() => setEditor({ kind: mode, row: {} })}>{mode === 'movements' ? 'Record movement' : 'Add record'}</button>}
    </div></header>
    <section className="table-panel" aria-label={info.title}>
      <div className="table-toolbar"><label className="search-field"><input aria-label={'Search ' + info.title} maxLength={120} placeholder="Search records" value={search} onChange={event => { setSearch(event.target.value); setPage(1) }} /></label></div>
      {list.isPending && <p className="table-state" role="status">Loading records…</p>}
      {list.isError && <p className="table-state" role="alert">{list.error.message}</p>}
      {action.isError && <p role="alert">{action.error.message}</p>}
      {list.data?.items.length === 0 && <p className="table-state">No matching records.</p>}
      {!!list.data?.items.length && <DataTable rows={list.data.items} columns={columns} label={info.title} />}
      <div className="table-pagination"><span>Page {page} · Up to 50 records</span><button disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</button><button disabled={!list.data?.hasNext} onClick={() => setPage(page + 1)}>Next</button></div>
    </section>
    {historyID && <WorkOrderHistory id={historyID} onClose={() => setHistoryID(null)} />}
    {editor && <MaintenanceEditor key={editor.kind + String(editor.row.id ?? 'new')} kind={editor.kind} initial={editor.row} onClose={() => setEditor(null)} onSaved={async () => { setEditor(null); await refresh() }} />}
  </>
}

const recordSchema = z.record(z.string(), z.union([z.string(), z.boolean(), z.number(), z.null(), z.record(z.string(), z.string())]))
const amountSchema = z.string().regex(/^(0|[1-9][0-9]{0,13})(\.[0-9]{1,2})?$/, 'Use a nonnegative amount with at most two decimal places.')
const skillSchema = z.string().regex(/^[a-z0-9][a-z0-9._:-]{0,63}$/, 'Use a lowercase skill code.')
function localDateTime(value: string) {
  const date = value ? new Date(value) : new Date()
  return Number.isNaN(date.getTime()) ? '' : new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
function MaintenanceEditor({ kind, initial, onClose, onSaved }: { kind: EditorKind; initial: Row; onClose: () => void; onSaved: () => Promise<void> }) {
  const info = config[kind]
  const editing = Boolean(initial.id) && kind !== 'readings'
  const [values, setValues] = useState<Row>({
    kind: 'planned', priority: 'normal', status: 'open', currency: 'USD', enabled: true, direction: 'above',
    intervalHours: 720, reorderLevel: 0, ...initial,
    dueAt: initial.dueAt ? localDateTime(String(initial.dueAt)) : kind === 'plans' ? localDateTime('') : '',
    observedAt: localDateTime(''),
    specifications: JSON.stringify(initial.specifications ?? {}, null, 2),
    idempotencyKey: window.crypto.randomUUID(),
  })
  const [error, setError] = useState('')
  const [dirty, setDirty] = useState(false)
  const fields = info.fields.filter(f => !(kind === 'stock' && editing && ['partId', 'locationId'].includes(f.key)))
  const save = useMutation({
    mutationFn: () => {
      const body: Row = Object.fromEntries(fields.map(f => {
        const raw = values[f.key]
        if (f.kind === 'checkbox') return [f.key, Boolean(raw)]
        if (f.kind === 'number') {
          const value = z.coerce.number().int().min(f.key === 'delta' ? -1000000 : 0).max(1000000).parse(raw)
          return [f.key, value]
        }
        if (f.kind === 'threshold') return [f.key, raw === '' || raw == null ? null : z.coerce.number().finite().parse(raw)]
        if (f.kind === 'datetime-local') return [f.key, raw ? new Date(String(raw)).toISOString() : '']
        if (f.kind === 'json') return [f.key, z.record(z.string().max(80), z.string().max(500)).parse(JSON.parse(String(raw || '{}')))]
        const text = String(raw ?? '')
        if (f.kind === 'amount') return [f.key, amountSchema.parse(text || '0')]
        if (['skill', 'requiredSkill'].includes(f.key) && text) return [f.key, skillSchema.parse(text)]
        if (f.required && !text.trim()) throw new Error(f.label + ' is required.')
        return [f.key, text]
      }))
      body.revision = Number(initial.revision ?? 0)
      body.idempotencyKey = values.idempotencyKey
      if (kind === 'stock' && editing) { delete body.assetId; delete body.partId; delete body.locationId }
      if (kind === 'work-orders' && body.status === 'completed' && !String(body.notes ?? '').trim()) throw new Error('Completion notes are required.')
      const path = kind === 'readings' ? endpoint('plans') + '/' + String(initial.id) + '/readings' : endpoint(kind) + (editing ? '/' + String(initial.id) : '')
      return request(path, editing ? 'PUT' : 'POST', recordSchema.parse(body))
    },
    onSuccess: onSaved,
    onError: problem => setError(problem instanceof z.ZodError ? problem.issues.map(issue => issue.message).join(' ') : problem.message),
  })
  const close = () => { if (!save.isPending && (!dirty || window.confirm('Discard unsaved changes?'))) onClose() }
  return <RecordDrawer title={info.title} description={info.description} onClose={close}>
    <form className="drawer-form" onSubmit={event => { event.preventDefault(); setError(''); save.mutate() }}>
      <fieldset className="drawer-body field-grid" disabled={save.isPending}>
        {fields.map(f => <label className="field-wide" key={f.key}>{f.label}
          {f.options ? <select aria-label={f.label} value={String(values[f.key] ?? f.options[0])} onChange={event => { setDirty(true); setValues(v => ({ ...v, [f.key]: event.target.value })) }}>{(kind === 'work-orders' && !editing && f.key === 'status' ? ['open'] : f.options).map(option => <option key={option} value={option}>{option.replaceAll('_', ' ')}</option>)}</select>
            : ['asset', 'employee', 'location', 'part', 'stock', 'work-order'].includes(f.kind ?? '') ? <MaintenancePicker label={f.label} kind={f.kind ?? ''} required={f.required} value={String(values[f.key] ?? '')} disabled={editing && kind === 'asset-details' && f.key === 'assetId'} onChange={value => { setDirty(true); setValues(v => ({ ...v, [f.key]: value })) }} />
            : f.kind === 'textarea' || f.kind === 'json' ? <textarea aria-label={f.label} maxLength={16000} required={f.required} value={String(values[f.key] ?? '')} onChange={event => { setDirty(true); setValues(v => ({ ...v, [f.key]: event.target.value })) }} />
            : <input aria-label={f.label} type={f.kind === 'amount' || f.kind === 'threshold' ? 'number' : f.kind ?? 'text'} step={f.kind === 'number' ? 1 : 'any'} maxLength={4000} required={f.required} checked={f.kind === 'checkbox' ? Boolean(values[f.key]) : undefined} value={f.kind === 'checkbox' ? undefined : String(values[f.key] ?? '')} onChange={event => { setDirty(true); setValues(v => ({ ...v, [f.key]: f.kind === 'checkbox' ? event.target.checked : event.target.value })) }} />}
        </label>)}
        {error && <p className="field-error" role="alert">{error}</p>}
      </fieldset>
      <footer className="drawer-footer"><button type="button" onClick={close}>Cancel</button><button className="button-primary" disabled={save.isPending}>{save.isPending ? 'Saving…' : 'Save record'}</button></footer>
    </form>
  </RecordDrawer>
}
function MaintenancePicker({ kind, value, required, disabled, onChange, label }: { label: string; kind: string; value: string; required?: boolean; disabled?: boolean; onChange: (value: string) => void }) {
  const [search, setSearch] = useState('')
  const q = useDebounced(search)
  const paths: Record<string, string> = { asset: '/assets', employee: '/operations/employees', location: endpoint('locations'), part: endpoint('parts'), stock: endpoint('stock'), 'work-order': endpoint('work-orders') }
  const list = useQuery({ queryKey: ['maintenance', 'picker', kind, q], retry: false, queryFn: ({ signal }) => request<{ items: Row[]; hasNext: boolean }>(paths[kind] + '?' + new URLSearchParams({ q }), 'GET', undefined, signal) })
  return <span className="record-picker">
    <input aria-label={'Search ' + kind + ' choices'} disabled={disabled} value={search} maxLength={120} placeholder="Search choices" onChange={event => setSearch(event.target.value)} />
    <select aria-label={label} required={required} disabled={disabled} value={value} onChange={event => onChange(event.target.value)}>
      <option value="">Select…</option>
      {value && !list.data?.items.some(row => row.id === value) && <option value={value}>Current selection</option>}
      {list.data?.items.map(row => <option key={String(row.id)} value={String(row.id)}>{[row.sku ?? row.number ?? row.code, row.title ?? row.name, row.location, row.quantity == null ? '' : 'Qty ' + row.quantity].filter(Boolean).join(' · ')}</option>)}
    </select>
    {list.isError && <small role="alert">{list.error.message}</small>}
    {list.data?.hasNext && <small>Search to narrow the first 50 choices.</small>}
  </span>
}

function WorkOrderHistory({ id, onClose }: { id: string; onClose: () => void }) {
  const history = useQuery({
    queryKey: ['maintenance', 'work-order-history', id], retry: false,
    queryFn: ({ signal }) => request<{ items: Row[] }>('/maintenance/work-orders/' + id + '/history', 'GET', undefined, signal),
  })
  return <RecordDrawer title="Work order history" description="The most recent 50 status changes, including automated creation and completion evidence." onClose={onClose}>
    <div className="drawer-body">
      {history.isPending && <p role="status">Loading progress history…</p>}
      {history.isError && <p role="alert">{history.error.message}</p>}
      <ol className="work-order-history">{history.data?.items.map(row => <li key={String(row.id)}><strong>{String(row.previousStatus || 'Created')} → {String(row.status)}</strong><p>{String(row.actor)} · {String(row.occurredAt)}</p>{row.notes ? <p>{String(row.notes)}</p> : null}</li>)}</ol>
    </div>
  </RecordDrawer>
}
