import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Download, Pencil, Plus, RefreshCw } from 'lucide-react'
import { SSOAccountLink } from './components/sso-account-link'
import { RecordDrawer } from './components/record-drawer'
import { request } from './lib/api'
import { dashboardKey, useDebounced } from './lib/inventory'

export type OperationsMode = 'departments' | 'employees' | 'assignments' | 'licenses' | 'allocations' | 'hardware' | 'software' | 'changes' | 'accounts'
type Row = Record<string, unknown>
type Page = { items: Row[]; hasNext: boolean }
type Field = { key: string; label: string; type?: string; required?: boolean }
const config: Record<OperationsMode, { title: string; description: string; read: string; write?: string; columns: string[]; fields: Field[] }> = {
  departments: { title: 'Departments', description: 'Maintain the teams responsible for your organization’s assets.', read: 'people.read', write: 'people.manage', columns: ['name', 'code'], fields: [{ key: 'name', label: 'Department name', required: true }, { key: 'code', label: 'Department code', required: true }] },
  employees: { title: 'Employees', description: 'Keep ownership records tied to an employee and department.', read: 'people.read', write: 'people.manage', columns: ['name', 'code', 'email', 'department', 'employmentType', 'active'], fields: [{ key: 'name', label: 'Employee name', required: true }, { key: 'code', label: 'Employee number', required: true }, { key: 'email', label: 'Email', type: 'email' }, { key: 'departmentId', label: 'Department', type: 'department' }, { key: 'employmentType', label: 'Employment type', type: 'employment-type' }, { key: 'active', label: 'Active employee', type: 'checkbox' }] },
  assignments: { title: 'Asset assignments', description: 'Assign available assets, record returns and retain ownership history.', read: 'assets.read', write: 'assets.update', columns: ['asset', 'employee', 'assignedAt', 'returnedAt', 'notes'], fields: [{ key: 'assetId', label: 'Asset', type: 'asset', required: true }, { key: 'employeeId', label: 'Employee', type: 'employee', required: true }, { key: 'notes', label: 'Handover notes' }] },
  licenses: { title: 'Software licenses', description: 'Track entitlements, seat capacity, purchase references and renewal dates.', read: 'licenses.read', write: 'licenses.manage', columns: ['product', 'vendor', 'seats', 'allocated', 'expiresOn', 'reference'], fields: [{ key: 'product', label: 'Software product', required: true }, { key: 'vendor', label: 'Vendor' }, { key: 'reference', label: 'Entitlement reference' }, { key: 'seats', label: 'Purchased seats', type: 'number', required: true }, { key: 'expiresOn', label: 'Expiry date', type: 'date' }, { key: 'notes', label: 'Notes' }] },
  allocations: { title: 'License allocations', description: 'Allocate purchased seats to employees and release seats when no longer needed.', read: 'licenses.read', write: 'licenses.manage', columns: ['product', 'employee', 'assignedAt', 'releasedAt'], fields: [{ key: 'licenseId', label: 'License', type: 'license', required: true }, { key: 'employeeId', label: 'Employee', type: 'employee', required: true }] },
  hardware: { title: 'Hardware report', description: 'Latest reported hardware components and network inventory. Export the current page for review.', read: 'reports.read', columns: ['hostname', 'osFamily', 'manufacturer', 'model', 'serial', 'cpu', 'memoryBytes', 'volumes', 'network', 'scannedAt'], fields: [] },
  software: { title: 'Installed software report', description: 'Latest complete software inventory per endpoint. Purchased entitlements are managed separately in Software licenses.', read: 'reports.read', columns: ['hostname', 'name', 'version', 'publisher', 'source', 'scannedAt'], fields: [] },
  changes: { title: 'Inventory changes', description: 'Hardware and software changes between scans. Free disk space fluctuations are excluded.', read: 'reports.read', columns: ['hostname', 'scannedAt', 'hardwareChanged', 'softwareChanged'], fields: [] },
  accounts: { title: 'User access', description: 'Manage administrators, inventory teams, maintenance managers, stock controllers and scoped condition integrations. Keep at least one active administrator.', read: 'accounts.manage', write: 'accounts.manage', columns: ['username', 'roles', 'active'], fields: [{ key: 'username', label: 'Username', required: true }, { key: 'password', label: 'Initial password', type: 'password', required: true }, { key: 'role', label: 'Role', type: 'role', required: true }, { key: 'active', label: 'Active account', type: 'checkbox' }] },
}
const labels: Record<string, string> = { name: 'Name', code: 'Number / code', email: 'Email', department: 'Department', active: 'Active', asset: 'Asset', employee: 'Employee', assignedAt: 'Assigned', returnedAt: 'Returned', releasedAt: 'Released', notes: 'Notes', product: 'Product', vendor: 'Vendor', seats: 'Purchased seats', allocated: 'Allocated seats', expiresOn: 'Expires', reference: 'Entitlement reference', hostname: 'Hostname', osFamily: 'OS', manufacturer: 'Manufacturer', model: 'Model', serial: 'Serial', cpu: 'CPU', memoryBytes: 'Memory (bytes)', volumes: 'Volumes', network: 'Network interfaces', scannedAt: 'Scanned', hardwareChanged: 'Hardware changed', softwareChanged: 'Software changed', username: 'Username', roles: 'Roles' }
function endpoint(mode: OperationsMode) { return ['hardware', 'software', 'changes'].includes(mode) ? '/reports/' + mode : mode === 'accounts' ? '/administration/accounts' : '/operations/' + mode }
function display(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'boolean') return value ? 'Yes' : 'No'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}
function exportPage(mode: string, columns: string[], rows: Row[]) {
  const cell = (value: unknown) => {
    const text = display(value)
    const safe = /^[=+@\-\t\r\n]/.test(text.trimStart()) ? "'" + text : text
    return '"' + safe.replaceAll('"', '""') + '"'
  }
  const csv = [columns.map(c => labels[c] ?? c), ...rows.map(row => columns.map(c => row[c]))].map(row => row.map(cell).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url; link.download = 'cryol-' + mode + '-page.csv'; link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
export function Operations({ mode, permissions }: { mode: OperationsMode; permissions: string[] }) {
  const info = config[mode]
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [editor, setEditor] = useState<Row | null>(null)
  const [message, setMessage] = useState('')
  const search = useDebounced(query.trim())
  const client = useQueryClient()
  const canRead = permissions.includes(info.read) && (!['assignments', 'allocations'].includes(mode) || permissions.includes('people.read'))
  const canWrite = canRead && Boolean(info.write && permissions.includes(info.write))
  const list = useQuery({
    queryKey: ['operations', mode, search, page], enabled: canRead, retry: false,
    queryFn: () => request<Page>(endpoint(mode) + '?' + new URLSearchParams({ q: search, page: String(page) })),
  })
  async function refresh() {
    await Promise.all([client.invalidateQueries({ queryKey: ['operations'] }), client.invalidateQueries({ queryKey: ['assets'] }), client.invalidateQueries({ queryKey: dashboardKey }), client.invalidateQueries({ queryKey: ['account'] })])
  }
  const release = useMutation({
    mutationFn: (row: Row) => request(endpoint(mode) + '/' + String(row.id), 'PUT', {}),
    onSuccess: async () => { setMessage('Record updated.'); await refresh() },
  })
  if (!canRead) return <p>You do not have permission to view this module.</p>
  return <>
    <header className="page-heading"><div><h1>{info.title}</h1><p>{info.description}</p></div><div className="row-actions">
      <button onClick={() => void list.refetch()} disabled={list.isFetching}><RefreshCw size={16} /> Refresh</button>
      {canWrite && <button className="button-primary" onClick={() => setEditor({})}><Plus size={16} /> Add record</button>}
    </div></header>
    <section className="table-panel" aria-label={info.title}>
      <div className="table-toolbar"><label className="search-field"><input aria-label={'Search ' + info.title} placeholder="Search records" value={query} maxLength={120} onChange={e => { setQuery(e.target.value); setPage(1) }} /></label>
        <button disabled={!list.data?.items.length} onClick={() => exportPage(mode, info.columns, list.data?.items ?? [])}><Download size={16} /> Export current page</button></div>
      {message && <p role="status" className="success-message">{message}</p>}
      {list.isPending && <p className="table-state" role="status">Loading records…</p>}
      {list.isError && <p className="table-state" role="alert">{list.error.message}</p>}
      {release.isError && <p className="table-state" role="alert">{release.error.message}</p>}
      {list.data?.items.length === 0 && <p className="table-state">No matching records.{['hardware', 'software', 'changes'].includes(mode) && ' Reports populate after endpoint scans.'}</p>}
      {!!list.data?.items.length && <div className="asset-table-wrap"><table className="asset-table operations-table">
        <thead><tr>{info.columns.map(c => <th key={c} scope="col">{labels[c] ?? c}</th>)}{canWrite && <th scope="col">Actions</th>}</tr></thead>
        <tbody>{list.data.items.map((row, i) => <tr key={String(row.id ?? i)}>{info.columns.map(c => <td key={c}>{display(row[c])}</td>)}
          {canWrite && <td>{mode === 'assignments' || mode === 'allocations'
            ? !(row.returnedAt || row.releasedAt) && <button disabled={release.isPending} onClick={() => { if (window.confirm(mode === 'assignments' ? 'Confirm this asset has been returned?' : 'Release this allocated license seat?')) release.mutate(row) }}>{mode === 'assignments' ? 'Record return' : 'Release seat'}</button>
            : <button onClick={() => setEditor(row)}><Pencil size={14} /> Edit</button>}</td>}
        </tr>)}</tbody>
      </table></div>}
      <div className="table-pagination"><span>Page {page} · Up to 50 records per page</span><button disabled={page === 1} onClick={() => setPage(page - 1)}>Previous</button><button disabled={!list.data?.hasNext} onClick={() => setPage(page + 1)}>Next</button></div>
    </section>
    {editor && <OperationEditor key={mode + String(editor.id ?? 'new')} mode={mode} initial={editor} onClose={() => setEditor(null)} onSaved={async () => { setEditor(null); setMessage('Record saved.'); await refresh() }} />}
  </>
}
function OperationEditor({ mode, initial, onClose, onSaved }: { mode: OperationsMode; initial: Row; onClose: () => void; onSaved: () => Promise<void> }) {
  const editing = Boolean(initial.id)
  const [values, setValues] = useState<Row>({ active: true, role: Array.isArray(initial.roles) ? initial.roles[0] : 'inventory-operator', employmentType: 'employee', ...initial })
  const [dirty, setDirty] = useState(false)
  const fields = config[mode].fields.filter(field => !(mode === 'accounts' && ((editing && ['username', 'password'].includes(field.key)) || (!editing && field.key === 'active'))))
  const change = (key: string, value: unknown) => { setValues(current => ({ ...current, [key]: value })); setDirty(true) }
  const save = useMutation({
    gcTime: 0,
    mutationFn: () => {
      const body = Object.fromEntries(fields.map(field => [field.key, field.type === 'checkbox' ? Boolean(values[field.key]) : field.type === 'number' ? Number(values[field.key]) : String(values[field.key] ?? '')]))
      return request(endpoint(mode) + (editing ? '/' + String(initial.id) : ''), editing ? 'PUT' : 'POST', body)
    },
    onSuccess: onSaved,
  })
  const close = () => { if (!save.isPending && (!dirty || window.confirm('Discard unsaved changes?'))) onClose() }
  return <RecordDrawer title={(editing ? 'Edit ' : 'Add ') + config[mode].title.toLowerCase()} description="Changes are recorded in the audit history." onClose={close}>
    <form className="drawer-form" onSubmit={e => { e.preventDefault(); save.mutate() }}><fieldset className="drawer-body field-grid" disabled={save.isPending}>
      {fields.map(field => <label key={field.key} className="field-wide">{field.label}
        {['employee', 'asset', 'department', 'license'].includes(field.type ?? '') ? <RecordPicker kind={field.type ?? ''} value={String(values[field.key] ?? '')} required={field.required} onChange={value => change(field.key, value)} />
          : field.type === 'role' ? <select aria-label={field.label} required value={String(values[field.key] ?? '')} onChange={e => change(field.key, e.target.value)}><option value="system-administrator">System administrator</option><option value="inventory-operator">Inventory operator</option><option value="inventory-auditor">Read-only auditor</option><option value="maintenance-manager">Maintenance manager</option><option value="stock-controller">Stock controller</option><option value="condition-integration">Condition integration (readings only)</option></select>
          : field.type === 'employment-type' ? <select aria-label={field.label} value={String(values[field.key] ?? 'employee')} onChange={e => change(field.key, e.target.value)}><option value="employee">Employee</option><option value="contractor">Contractor</option></select>
          : field.type === 'checkbox' ? <input type="checkbox" checked={Boolean(values[field.key])} onChange={e => change(field.key, e.target.checked)} />
          : <input type={field.type ?? 'text'} required={field.required} min={field.type === 'number' ? 1 : undefined} max={field.type === 'number' ? 1000000 : undefined} minLength={field.type === 'password' ? 15 : undefined} maxLength={field.type === 'password' ? 1024 : 1000} autoComplete={field.type === 'password' ? 'new-password' : undefined} value={String(values[field.key] ?? '')} onChange={e => change(field.key, e.target.value)} />}
      </label>)}
      {save.isError && <p role="alert" className="field-error">{save.error.message}</p>}
    </fieldset><footer className="drawer-footer"><button type="button" onClick={close}>Cancel</button><button className="button-primary" disabled={save.isPending}>{save.isPending ? 'Saving…' : 'Save record'}</button></footer></form>
 {mode === 'accounts' && editing && <SSOAccountLink accountID={String(initial.id)} />}
  </RecordDrawer>
}
function RecordPicker({ kind, value, required, onChange }: { kind: string; value: string; required?: boolean; onChange: (value: string) => void }) {
  const [query, setQuery] = useState('')
  const search = useDebounced(query)
  const path = kind === 'asset' ? '/assets' : '/operations/' + ({ employee: 'employees', department: 'departments', license: 'licenses' }[kind] ?? '')
  const list = useQuery({ queryKey: ['operations', 'picker', kind, search], retry: false, queryFn: () => request<Page>(path + '?' + new URLSearchParams({ q: search, state: 'active' })) })
  return <span className="record-picker"><input aria-label={'Search ' + kind + ' choices'} placeholder={'Search ' + kind} value={query} onChange={e => setQuery(e.target.value)} />
    <select aria-label={'Select ' + kind} required={required} value={value} onChange={e => onChange(e.target.value)}><option value="">Select {kind}</option>
      {value && !list.data?.items.some(row => row.id === value) && <option value={value}>Current selection</option>}
      {list.data?.items.map(row => <option key={String(row.id)} value={String(row.id)}>{String(row.name ?? row.product)}{row.number || row.code ? ' · ' + String(row.number ?? row.code) : ''}</option>)}
    </select>{list.isError && <small role="alert">{list.error.message}</small>}<small className="muted">Search narrows the first 25–50 matching records.</small></span>
}
