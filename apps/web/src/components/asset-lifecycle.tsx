import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { request } from '../lib/api'
import { dashboardKey } from '../lib/inventory'
import type { Asset } from '../lib/inventory'

export function AssetLifecycle({ asset, canEdit, canDispose }: { asset: Asset; canEdit: boolean; canDispose: boolean }) {
  const client = useQueryClient()
  const [target, setTarget] = useState('')
  const [reason, setReason] = useState('')
  const history = useQuery({
    queryKey: ['assets', 'lifecycle', asset.id], retry: false,
    queryFn: () => request<{ items: { state: string; previousState: string; reason: string; occurredAt: string }[] }>('/assets/' + asset.id + '/lifecycle'),
  })
  const save = useMutation({
    mutationFn: () => request('/assets/' + asset.id + '/lifecycle', 'POST', { state: target, notes: reason }),
    onSuccess: async () => {
      setTarget(''); setReason('')
      await Promise.all([client.invalidateQueries({ queryKey: ['assets'] }), client.invalidateQueries({ queryKey: ['operations'] }), client.invalidateQueries({ queryKey: dashboardKey })])
    },
  })
  const state = asset.lifecycleState ?? 'available'
  const choices: Record<string, string[]> = { available: ['maintenance', 'retired'], in_use: ['maintenance', 'retired'], maintenance: ['available', 'in_use', 'retired'], retired: canDispose ? ['available', 'disposed'] : ['available'], disposed: [] }
  return <section className="lifecycle-panel" aria-label="Asset lifecycle"><h3>Asset lifecycle</h3><p>Current state: <strong>{state.replaceAll('_', ' ')}</strong></p>
    <p className="muted">Assignments and returns control ownership. Retirement closes active assignments; disposal is final.</p>
    {canEdit && !asset.archivedAt && choices[state]?.length > 0 && <form onSubmit={e => { e.preventDefault(); save.mutate() }} className="lifecycle-form">
      <label>Next lifecycle state<select required value={target} onChange={e => setTarget(e.target.value)}><option value="">Choose a state</option>{choices[state].map(choice => <option key={choice} value={choice}>{choice.replaceAll('_', ' ')}</option>)}</select></label>
      <label>Lifecycle reason<input required maxLength={1000} value={reason} onChange={e => setReason(e.target.value)} /></label>
      <button disabled={save.isPending} className="button-primary">{save.isPending ? 'Saving…' : 'Update lifecycle'}</button>
      {save.isError && <p role="alert" className="field-error">{save.error.message}</p>}
    </form>}
    {history.isError && <p role="alert">{history.error.message}</p>}
    {history.data?.items.length ? <ol className="activity-log">{history.data.items.map((event, i) => <li key={event.occurredAt + i}>{event.previousState} → {event.state}<p>{event.reason}</p><time dateTime={event.occurredAt}>{new Date(event.occurredAt).toLocaleString()}</time></li>)}</ol> : <p className="muted">No lifecycle transitions recorded.</p>}
  </section>
}
