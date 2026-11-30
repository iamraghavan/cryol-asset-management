import { useQuery } from '@tanstack/react-query'
import { z } from 'zod'
import { request } from '../lib/api'
import { switchOrganization, useUIState } from '../lib/ui-state'

const catalogSchema = z.object({ items: z.array(z.object({
  slug: z.string().regex(/^[a-z0-9][a-z0-9-]{0,47}$/), name: z.string(), ssoEnabled: z.boolean().optional(),
})).max(16) })

export function OrganizationSwitcher() {
  const organization = useUIState(state => state.organization)
  const catalog = useQuery({
    queryKey: ['organization-catalog'], retry: false, staleTime: 60_000,
    queryFn: async ({ signal }) => catalogSchema.parse(await request('/system/organizations', 'GET', undefined, signal)),
  })
  if (!catalog.data || catalog.data.items.length < 2) return null
  return <label className="organization-switcher">Organization
    <select aria-label="Organization" value={organization} onChange={event => switchOrganization(event.target.value)}>
      {!catalog.data.items.some(item => item.slug === organization) && <option value={organization}>Unavailable organization</option>}
      {catalog.data.items.map(item => <option key={item.slug} value={item.slug}>{item.name}</option>)}
    </select>
  </label>
}

export function SSOSignIn() {
  const organization = useUIState(state => state.organization)
  const methods = useQuery({
    queryKey: ['auth-methods'], retry: false,
    queryFn: () => request<{ oidc: boolean }>('/auth/methods'),
  })
  if (!methods.data?.oidc) return null
  return <a className="button auth-sso" href={'/api/v1/auth/oidc/start?organization=' + encodeURIComponent(organization)}>Sign in with your organization</a>
}
