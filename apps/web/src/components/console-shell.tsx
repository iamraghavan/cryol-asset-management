import * as Dialog from '@radix-ui/react-dialog'
import { useQuery } from '@tanstack/react-query'
import { Activity, Boxes, Building2, ChevronDown, LayoutDashboard, LogOut, Monitor, PanelLeft, Plus, Search, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, NavLink, useNavigate } from 'react-router'
import { OrganizationSwitcher } from './organization-switcher'
import { useUIState } from '../lib/ui-state'
import { maintenanceModes, maintenanceLabels } from '../lib/maintenance-routes'
import { request } from '../lib/api'
import { DeviceNotifications } from './device-notifications'
import { useDebounced } from '../lib/inventory'

export function ConsoleShell({ page, user, permissions, signingOut, onSignOut, children }: {
  page: 'dashboard' | 'assets' | 'agents' | 'organization' | 'operations' | 'maintenance' | 'classifications' | 'assignments' | 'peripherals'; user: string; permissions: string[];
  signingOut: boolean; onSignOut: () => void; children: ReactNode
}) {
  const compact = useUIState(state => state.compact)
 const setCompact = useUIState(state => state.setCompact)
  const [searchOpen, setSearchOpen] = useState(false)
  const canRead = permissions.includes('assets.read')
  const canSearch = canRead || permissions.includes('agents.read') || permissions.includes('peripherals.read')
  const canCreate = canRead && permissions.includes('assets.create')
  const canSettings = permissions.includes('settings.read')
  useEffect(() => {
    if (!canSearch) return
    function shortcut(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setSearchOpen(true)
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [canSearch])
  return (
    <div className={compact ? 'shell shell-compact' : 'shell'}>
      {permissions.includes('peripherals.read') && <DeviceNotifications />}
      {!compact && <button className="mobile-nav-backdrop" aria-label="Close navigation" onClick={() => setCompact(true)} />}
      <aside className="shell-sidebar" onClick={event => {
        if (window.innerWidth <= 760 && (event.target as HTMLElement).closest('a')) setCompact(true)
      }}>
        <button className="mobile-nav-close icon-button" aria-label="Close sidebar" onClick={() => setCompact(true)}><X size={18} /></button>
        <Link to="/console/dashboard" className="shell-brand" title="Cryol Asset Management">
          <span className="brand-icon"><Boxes size={20} /></span><span className="nav-label">Cryol</span>
        </Link>
        <nav aria-label="Main navigation">
          <NavLink to="/console/dashboard" title="Dashboard"><LayoutDashboard /><span className="nav-label">Dashboard</span></NavLink>
          {canRead && <NavLink to="/console/assets" title="Assets"><Boxes /><span className="nav-label">Assets</span></NavLink>}
          {canRead && <NavLink to="/console/classifications" title="Classification catalog"><Boxes /><span className="nav-label">Classifications</span></NavLink>}
          {permissions.includes('assignments.read') && <NavLink to="/console/assignments" title="Asset checkout and return"><Boxes /><span className="nav-label">Asset custody</span></NavLink>}
          {permissions.includes('agents.read') && <NavLink to="/console/agents" title="Endpoint agents"><Monitor /><span className="nav-label">Endpoint agents</span></NavLink>}
          {permissions.includes('people.read') && <>
            <NavLink to="/console/operations/departments" title="Departments"><Building2 /><span className="nav-label">Departments</span></NavLink>
            <NavLink to="/console/operations/employees" title="Employees"><Building2 /><span className="nav-label">Employees</span></NavLink>
          </>}
          {canRead && permissions.includes('people.read') && <NavLink to="/console/operations/assignments" title="Assignments"><Boxes /><span className="nav-label">Assignments</span></NavLink>}
          {permissions.includes('licenses.read') && <>
            <NavLink to="/console/operations/licenses" title="Software licenses"><Boxes /><span className="nav-label">Software licenses</span></NavLink>
            {permissions.includes('people.read') && <NavLink to="/console/operations/allocations" title="License allocations"><Boxes /><span className="nav-label">License allocations</span></NavLink>}
          </>}
          {permissions.includes('reports.read') && <>
            {permissions.includes('hardware.read') && <NavLink to="/console/operations/hardware" title="Hardware report"><Monitor /><span className="nav-label">Hardware report</span></NavLink>}
            {permissions.includes('software.read') && <NavLink to="/console/operations/software" title="Software report"><Monitor /><span className="nav-label">Software report</span></NavLink>}
            {permissions.includes('hardware.read') && permissions.includes('software.read') && <NavLink to="/console/operations/changes" title="Inventory changes"><Activity /><span className="nav-label">Inventory changes</span></NavLink>}
          </>}
          {permissions.includes('maintenance.read') && <details open><summary title="Maintenance"><Boxes /><span className="nav-label">Maintenance</span><ChevronDown className="group-chevron" /></summary>
            {maintenanceModes.map(mode => <NavLink key={mode} to={'/console/maintenance/' + mode} title={maintenanceLabels[mode]}><Boxes /><span className="nav-label">{maintenanceLabels[mode]}</span></NavLink>)}
          </details>}
          <details open>
            <summary title="Administration"><Building2 /><span className="nav-label">Administration</span><ChevronDown className="group-chevron" /></summary>
            {canSettings && <NavLink to="/console/settings/organization" title="Organization settings"><Building2 /><span className="nav-label">Organization settings</span></NavLink>}
            {permissions.includes('accounts.manage') && <NavLink to="/console/operations/accounts" title="User access"><Building2 /><span className="nav-label">User access</span></NavLink>}
            <NavLink to="/system" title="System status"><Activity /><span className="nav-label">System status</span></NavLink>
          </details>
        </nav>
        <ApplicationVersion />
      </aside>
      <div className="shell-main">
        <header className="topbar">
          <button className="icon-button" aria-label={compact ? 'Expand sidebar' : 'Collapse sidebar'} onClick={() => {

            setCompact(!compact)
          }}><PanelLeft size={18} /></button>
          <nav className="top-crumb" aria-label="Breadcrumb">
            <Link to="/console/dashboard">Console</Link>
            <span aria-hidden="true">/</span>
            <span aria-current="page">{{ dashboard: 'Dashboard', assets: 'Assets', agents: 'Endpoint agents', organization: 'Organization settings', operations: 'Operations', maintenance: 'Maintenance', classifications: 'Classifications', assignments: 'Asset custody', peripherals: 'Device inventory' }[page]}</span>
          </nav>
          <div className="top-actions">
 <OrganizationSwitcher />
            {canSearch && <SearchPalette open={searchOpen} onOpenChange={setSearchOpen} />}
            {canCreate && page !== 'assets' && <Link className="button" to="/console/assets?mode=create"><Plus size={16} /> Add asset</Link>}
            <details className="account-menu">
              <summary><span className="avatar" aria-hidden="true">{user.slice(0, 2).toUpperCase()}</span><span className="account-name">{user}</span><ChevronDown size={14} /></summary>
              <div className="account-popover">
                {canSettings && <Link to="/console/settings/organization">Organization settings</Link>}
                <button onClick={onSignOut} disabled={signingOut}><LogOut size={15} /> Sign out</button>
              </div>
            </details>
          </div>
        </header>
        <main className="shell-content">{children}</main>
      </div>
    </div>
  )
}

type SearchRecord = { kind: 'asset' | 'endpoint' | 'peripheral'; key: string; name: string; tags: string[] }

function ApplicationVersion() {
  const version = useQuery({ queryKey: ['system', 'version'], queryFn: ({ signal }) => request<{ version: string }>('/system/version', 'GET', undefined, signal), staleTime: Infinity, retry: false })
  return version.data ? <small className="nav-label" style={{ padding: '12px 16px' }}>Version {version.data.version}</small> : null
}

function searchDestination(record: SearchRecord) {
  if (record.kind === 'asset') return '/console/assets?' + new URLSearchParams({ asset: record.key })
  if (record.kind === 'endpoint') return '/console/agents?' + new URLSearchParams({ agent: record.key })
  return '/console/agents?' + new URLSearchParams({ agent: record.key.split(':')[0], tab: 'devices' })
}

function SearchPalette({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [query, setQuery] = useState('')
  const q = useDebounced(query.trim())
  const navigate = useNavigate()
  const results = useQuery({
    queryKey: ['global-search', q],
    queryFn: ({ signal }) => request<{ items: SearchRecord[] }>('/search?' + new URLSearchParams({ q }), 'GET', undefined, signal),
    enabled: open && q.length >= 2, retry: false,
  })
  function change(next: boolean) {
    if (!next) setQuery('')
    onOpenChange(next)
  }
  function go(url: string) {
    change(false)
    void navigate(url)
  }
  return (
    <Dialog.Root open={open} onOpenChange={change}>
      <Dialog.Trigger asChild><button className="top-search" aria-label="Search inventory"><Search size={16} /><span>Search inventory</span><kbd>Ctrl / ⌘ K</kbd></button></Dialog.Trigger>
      {open && <Dialog.Portal>
        <Dialog.Overlay className="overlay" />
        <Dialog.Content className="search-palette" onKeyDown={(event) => {
          if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
          const targets = [...event.currentTarget.querySelectorAll<HTMLElement>('input, [data-search-result]')]
          if (targets.length < 2) return
          event.preventDefault()
          const index = targets.indexOf(document.activeElement as HTMLElement)
          targets[(index + (event.key === 'ArrowDown' ? 1 : targets.length - 1)) % targets.length]?.focus()
        }}>
          <header><div><Dialog.Title>Search inventory</Dialog.Title><Dialog.Description>Find assets, endpoints and peripherals by name, classification or serial number.</Dialog.Description></div><Dialog.Close asChild><button className="icon-button" aria-label="Close search"><X size={18} /></button></Dialog.Close></header>
          <form onSubmit={(event) => { event.preventDefault(); if (query.trim() === q && results.data?.items[0]) go(searchDestination(results.data.items[0])) }}>
            <input aria-label="Inventory search query" placeholder="Enter at least two characters" maxLength={120} value={query} onChange={(event) => setQuery(event.target.value)} />
          </form>
          <div className="search-results" aria-live="polite">
            {q.length >= 2 && query.trim() === q && (results.isPending ? <p>Searching…</p> : results.isError ? <p role="alert">{results.error.message}</p> : results.data?.items.length ? <>
              <h3>Matching records</h3>
              {results.data.items.map(record => <button data-search-result key={record.kind + ':' + record.key} onClick={() => go(searchDestination(record))}>{record.kind === 'asset' ? <Boxes size={16} /> : <Monitor size={16} />}<span>{record.name}</span><small>{{ asset: 'Asset', endpoint: 'Endpoint', peripheral: 'Peripheral' }[record.kind]}</small></button>)}
            </> : <p>No matching records. Try a name, serial number or classification tag.</p>)}
          </div>
        </Dialog.Content>
      </Dialog.Portal>}
    </Dialog.Root>
  )
}
