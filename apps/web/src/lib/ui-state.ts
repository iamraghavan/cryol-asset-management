import { create } from 'zustand'

function selectedOrganization() {
  const fromURL = new URLSearchParams(window.location.search).get('organization')
  if (fromURL && /^[a-z0-9][a-z0-9-]{0,47}$/.test(fromURL)) {
    window.localStorage.setItem('cryol.organization', fromURL)
    return fromURL
  }
  return window.localStorage.getItem('cryol.organization') || 'default'
}

// Only client preferences belong here. API records and sessions stay out of Zustand.
export const useUIState = create<{
  organization: string
  compact: boolean
  setCompact: (value: boolean) => void
}>(set => ({
  organization: selectedOrganization(),
  compact: window.innerWidth <= 760 || window.localStorage.getItem('cryol.sidebar.compact') === 'true',
  setCompact: value => {
    window.localStorage.setItem('cryol.sidebar.compact', String(value))
    set({ compact: value })
  },
}))

export function switchOrganization(slug: string) {
  if (!/^[a-z0-9][a-z0-9-]{0,47}$/.test(slug)) return
  window.localStorage.setItem('cryol.organization', slug)
  // A document navigation destroys the old QueryClient and in-flight component state.
  // Keep the old routing context until navigation so old mutations cannot target the new tenant.
  window.location.assign('/console/dashboard')
}
