import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { request } from './lib/api'
import { dashboardKey, useDebounced } from './lib/inventory'
import type { Asset } from './lib/inventory'
import { RecordDrawer } from './components/record-drawer'
import { ClassificationCatalog } from './classification-catalog'

export const parseTags = (value: unknown): string[] => typeof value === 'string' ? [...new Set(value.split(/[\s,]+/).filter(Boolean).map(tag => tag.toLowerCase()))].sort() : Array.isArray(value) ? value as string[] : []

export function Classifications({ permissions }: { permissions: string[] }) { return <ClassificationCatalog permissions={permissions} /> }
export function BulkTags({ assets, onSaved }: { assets: Asset[]; onSaved: () => void }) {
  const [add, setAdd] = useState('')
  const [remove, setRemove] = useState('')
  const update = useMutation({ mutationFn: () => request('/assets/tags', 'PATCH', { assets: assets.map(({ id, revision }) => ({ id, revision })), add: parseTags(add), remove: parseTags(remove) }), onSuccess: () => { setAdd(''); setRemove(''); onSaved() } })
  return <form className="bulk-tags" onSubmit={event => { event.preventDefault(); update.mutate() }}>
    <label>Add tags<input aria-label="Bulk add tags" value={add} onChange={event => setAdd(event.target.value)} maxLength={1600} placeholder="department:finance, critical" /></label>
    <label>Remove tags<input aria-label="Bulk remove tags" value={remove} onChange={event => setRemove(event.target.value)} maxLength={1600} /></label>
    <button disabled={update.isPending || (!parseTags(add).length && !parseTags(remove).length)}>Update {assets.length} selected assets</button>
    {update.isError && <p role="alert">{update.error.message}</p>}
  </form>
}

type Assignment = { id: string; assetId: string; assetNumber: string; assetName: string; assignee: string; department: string; location: string; dueDate: string; conditionOut: string; notes: string; checkedOutAt: string; returnedAt: string | null; conditionIn: string; returnNotes: string; status: 'returned' | 'overdue' | 'checked-out' }
type AssignmentPage = { items: Assignment[]; hasNext: boolean; page: number }
const conditions = ['new', 'good', 'fair', 'damaged']

export function Assignments({ permissions }: { permissions: string[] }) {
  const [search, setSearch] = useState('')
  const [state, setState] = useState('active')
  const [page, setPage] = useState(1)
  const q = useDebounced(search.trim())
  const [returning, setReturning] = useState<Assignment | null>(null)
  const list = useQuery({ queryKey: ['assignments', q, state, page], queryFn: () => request<AssignmentPage>('/assignments?' + new URLSearchParams({ q, state, page: String(page) })), retry: false })
  return <>
    <header className="page-heading"><div><h1>Assignments and returns</h1><p>Track custody, expected returns, and the condition of each asset.</p></div><Link className="button" to="/console/assets">Check out an asset</Link></header>
    <section className="table-panel">
      <div className="table-toolbar"><label>Search assignments<input value={search} maxLength={120} onChange={event => { setSearch(event.target.value); setPage(1) }} placeholder="Assignee, department, asset tag" /></label>
        <label>Status<select value={state} onChange={event => { setState(event.target.value); setPage(1) }}><option value="active">Checked out</option><option value="overdue">Overdue</option><option value="returned">Returned</option><option value="">All</option></select></label></div>
      {list.isPending && <p className="table-state" role="status">Loading assignments…</p>}
      {list.isError && <p className="table-state" role="alert">{list.error.message}</p>}
      {list.data && <AssignmentTable items={list.data.items} canManage={permissions.includes('assignments.manage')} onReturn={setReturning} />}
      <Pagination page={page} next={list.data?.hasNext} setPage={setPage} />
    </section>
    {returning && <ReturnAssignment item={returning} close={() => setReturning(null)} />}
  </>
}

function AssignmentTable({ items, canManage, onReturn }: { items: Assignment[]; canManage: boolean; onReturn: (item: Assignment) => void }) {
  if (!items.length) return <p className="table-state">No assignments found. Open an asset to check it out.</p>
  return <div className="asset-table-wrap"><table className="asset-table"><thead><tr><th>Asset tag</th><th>Assignee</th><th>Department / location</th><th>Due date (UTC)</th><th>Status</th><th>Condition</th><th>Actions</th></tr></thead>
    <tbody>{items.map(item => <tr key={item.id}><td><Link to={'/console/assets?asset=' + item.assetId}>{item.assetNumber}</Link><small className="cell-detail">{item.assetName}</small></td><td>{item.assignee}</td><td>{[item.department, item.location].filter(Boolean).join(' / ') || '—'}</td><td>{item.dueDate || 'No deadline'}</td><td><span className={item.status === 'overdue' ? 'badge badge-warning' : 'badge'}>{item.status}</span><small className="cell-detail">{new Date(item.returnedAt ?? item.checkedOutAt).toLocaleString()}</small></td><td>{item.returnedAt ? item.conditionIn : item.conditionOut}<small className="cell-detail">{item.returnedAt ? item.returnNotes : item.notes}</small></td><td>{!item.returnedAt && canManage && <button onClick={() => onReturn(item)}>Return</button>}</td></tr>)}</tbody></table></div>
}

export function AssetAssignments({ asset, permissions }: { asset: Asset; permissions: string[] }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [returning, setReturning] = useState<Assignment | null>(null)
  const [page, setPage] = useState(1)
  const list = useQuery({ queryKey: ['assignments', 'asset', asset.id, page], queryFn: () => request<AssignmentPage>('/assignments?' + new URLSearchParams({ asset: asset.id, page: String(page) })), retry: false })
  const checkout = useMutation({
    mutationFn: (data: Record<string, unknown>) => request('/assets/' + asset.id + '/assignments', 'POST', { ...data, revision: asset.revision }),
    onSuccess: async () => { setEditing(false); await Promise.all([client.invalidateQueries({ queryKey: ['assignments'] }), client.invalidateQueries({ queryKey: ['assets'] }), client.invalidateQueries({ queryKey: dashboardKey })]) },
  })
  const active = list.data?.items.find(item => !item.returnedAt)
  const canManage = permissions.includes('assignments.manage')
  return <section className="asset-custody"><h3>Custody and checkout history</h3>
    {list.isPending && <p role="status">Loading custody records…</p>}
    {list.isError && <p role="alert">{list.error.message}</p>}
    {list.data && <><AssignmentTable items={list.data.items} canManage={canManage} onReturn={setReturning} /><Pagination page={page} next={list.data.hasNext} setPage={setPage} /></>}
    {canManage && !asset.archivedAt && !active && list.data && !editing && page === 1 && <button onClick={() => setEditing(true)}>Check out asset</button>}
    {editing && <form className="record-form confirmation" onSubmit={event => { event.preventDefault(); const data = new FormData(event.currentTarget); checkout.mutate(Object.fromEntries(data)) }}>
      <h4>Check out {asset.number}</h4><fieldset disabled={checkout.isPending}>
        <label>Assignee<input name="assignee" required maxLength={200} /></label><label>Department<input name="department" maxLength={200} /></label><label>Location<input name="location" maxLength={200} /></label>
        <label>Expected return (UTC)<input name="dueDate" type="date" min={new Date().toISOString().slice(0, 10)} /></label><label>Checkout condition<select name="condition" defaultValue="good">{conditions.map(condition => <option key={condition}>{condition}</option>)}</select></label>
        <label>Checkout notes<textarea name="notes" maxLength={2000} placeholder="Required when damaged" /></label><button type="button" onClick={() => setEditing(false)}>Cancel</button><button className="button-primary">Confirm checkout</button>
      </fieldset>{checkout.isError && <p role="alert">{checkout.error.message}</p>}
    </form>}
    {returning && <ReturnAssignment item={returning} close={() => setReturning(null)} />}
  </section>
}

function ReturnAssignment({ item, close }: { item: Assignment; close: () => void }) {
  const client = useQueryClient()
  const save = useMutation({ mutationFn: (data: Record<string, unknown>) => request('/assets/' + item.assetId + '/assignments/' + item.id + '/return', 'POST', data), onSuccess: async () => { await Promise.all([client.invalidateQueries({ queryKey: ['assignments'] }), client.invalidateQueries({ queryKey: ['assets'] })]); close() } })
  return <RecordDrawer title={'Return ' + item.assetNumber} description={'Assigned to ' + item.assignee} onClose={() => { if (!save.isPending) close() }}>
    <form className="drawer-form" onSubmit={event => { event.preventDefault(); save.mutate(Object.fromEntries(new FormData(event.currentTarget))) }}><div className="drawer-body field-grid">
      <label>Return condition<select name="condition" defaultValue="good">{conditions.map(condition => <option key={condition}>{condition}</option>)}</select></label><label className="field-wide">Return notes<textarea name="notes" maxLength={2000} placeholder="Required when damaged" /></label>
      {save.isError && <p role="alert">{save.error.message}</p>}</div><footer className="drawer-footer"><button type="button" disabled={save.isPending} onClick={close}>Cancel</button><button className="button-primary" disabled={save.isPending}>Confirm return</button></footer></form>
  </RecordDrawer>
}

export function Pagination({ page, next, setPage }: { page: number; next?: boolean; setPage: (value: number) => void }) {
  if (page === 1 && !next) return null
  return <div className="table-pagination"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Previous</button><span>Page {page}</span><button disabled={!next} onClick={() => setPage(page + 1)}>Next</button></div>
}
