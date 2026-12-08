import { useEffect, useRef } from 'react'
import { useUIState } from '../lib/ui-state'
import { redirectToIdentity } from '../lib/navigation'

export function KeycloakSignIn() {
  const organization = useUIState(state => state.organization)
  const started = useRef(false)
  const signedOut = new URLSearchParams(window.location.search).has('signedOut')
  const signInError = new URLSearchParams(window.location.search).has('signInError')
  const returnTo = window.location.pathname + window.location.search
  const destination = '/api/v1/auth/oidc/start?organization=' + encodeURIComponent(organization) + '&returnTo=' + encodeURIComponent(returnTo)
  useEffect(() => {
    if (!signedOut && !signInError && !started.current) {
      started.current = true
      redirectToIdentity(destination)
    }
  }, [destination, signedOut, signInError])
  return <div role="status" aria-live="polite">
    <h1>{signInError ? 'Sign-in unavailable' : signedOut ? 'You have signed out' : 'Opening Keycloak…'}</h1>
    <p>{signInError ? 'Keycloak could not complete sign-in. Try again, or contact your administrator if this continues.' : signedOut ? 'Your Cryol session has ended.' : 'Continue securely with your organization account.'}</p>
    <a className="button-primary auth-submit" href={destination}>{signedOut ? 'Sign in again' : 'Continue to Keycloak'}</a>
  </div>
}
