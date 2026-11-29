import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { request } from './lib/api'

export const enrollmentPolicyKey = ['enrollment-policy']
type Policy = { enrollmentTokenHours: number }
export function EnrollmentPolicySettings({ canEdit }: { canEdit: boolean }) {
  const policy = useQuery({ queryKey: enrollmentPolicyKey, queryFn: () => request<Policy>('/administration/enrollment-policy'), retry: false })
  return <section className="dashboard-panel policy-settings" aria-label="Agent enrollment policy">
    <header className="panel-heading"><div><h2>Agent enrollment policy</h2><p>Choose how long a newly generated enrollment token remains valid.</p></div></header>
    {policy.isPending && <p role="status">Loading enrollment policy…</p>}
    {policy.isError && <p role="alert">{policy.error.message} <button onClick={() => void policy.refetch()}>Retry policy</button></p>}
    {policy.data && <PolicyForm initial={policy.data} canEdit={canEdit} />}
  </section>
}
function PolicyForm({ initial, canEdit }: { initial: Policy; canEdit: boolean }) {
  const client = useQueryClient()
  const [hours, setHours] = useState(String(initial.enrollmentTokenHours))
  const save = useMutation({
    mutationFn: () => request<Policy>('/administration/enrollment-policy', 'PUT', { enrollmentTokenHours: Number(hours) }),
    onSuccess: value => { client.setQueryData(enrollmentPolicyKey, value) },
  })
  return <form onSubmit={event => { event.preventDefault(); save.mutate() }}>
    <fieldset disabled={!canEdit || save.isPending}>
      <label>Enrollment token lifetime (hours)<input type="number" required min={1} max={168} step={1} value={hours} onChange={event => setHours(event.target.value)} /></label>
      <p className="muted">Default: 5 hours. Allowed: 1–168 hours. Existing tokens keep their original expiry and remain single-use.</p>
      {canEdit && <button className="button-primary" type="submit">{save.isPending ? 'Saving…' : 'Save enrollment policy'}</button>}
    </fieldset>
    {save.isSuccess && <p role="status">Enrollment policy saved.</p>}
    {save.isError && <p role="alert">{save.error.message}</p>}
  </form>
}
