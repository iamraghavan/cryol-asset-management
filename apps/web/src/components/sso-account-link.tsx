import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { request } from '../lib/api'

export function SSOAccountLink({ accountID }: { accountID: string }) {
  const methods = useQuery({ queryKey: ['auth-methods'], retry: false, queryFn: () => request<{ oidc: boolean }>('/auth/methods') })
  const link = useQuery({
    queryKey: ['sso-link', accountID], enabled: Boolean(methods.data?.oidc), retry: false,
    queryFn: () => request<{ issuer: string; subject: string }>('/administration/accounts/' + accountID + '/oidc'),
  })
  const [subject, setSubject] = useState<string | undefined>()
  const save = useMutation({
    mutationFn: () => request('/administration/accounts/' + accountID + '/oidc', 'PUT', { subject: subject ?? link.data?.subject ?? '' }),
    onSuccess: async () => { await link.refetch() },
  })
  if (!methods.data?.oidc) return null
  return <section className="lifecycle-panel">
    <h3>Single sign-on identity</h3>
    <p>Link the exact subject identifier supplied by your identity provider. Email does not grant access. Saving revokes this account’s current sessions. Clear the subject to unlink SSO.</p>
    {link.isPending && <p role="status">Loading SSO link…</p>}
    {link.isError && <p role="alert">{link.error.message}</p>}
    {link.data && <form className="lifecycle-form" onSubmit={event => { event.preventDefault(); save.mutate() }}>
      <p>Provider: {link.data.issuer}</p>
      <label>Provider subject<input maxLength={255} value={subject ?? link.data.subject} onChange={event => setSubject(event.target.value)} /></label>
      <button disabled={save.isPending}>{save.isPending ? 'Saving…' : 'Save SSO link'}</button>
      {save.isSuccess && <p role="status">SSO link saved. Active sessions for this account were revoked.</p>}
      {save.isError && <p role="alert">{save.error.message}</p>}
    </form>}
  </section>
}
