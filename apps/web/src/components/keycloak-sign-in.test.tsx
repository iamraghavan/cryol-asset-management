// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { KeycloakSignIn } from './keycloak-sign-in'
import { redirectToIdentity } from '../lib/navigation'

vi.mock('../lib/navigation', () => ({ redirectToIdentity: vi.fn() }))
afterEach(() => { cleanup(); vi.clearAllMocks(); window.history.replaceState({}, '', '/') })

it('keeps the signed-out page available until the user signs in again', () => {
 window.history.replaceState({}, '', '/console/dashboard?signedOut=1')
 render(<KeycloakSignIn />)
 expect(screen.getByRole('heading', { name: 'You have signed out' })).toBeTruthy()
 expect(screen.getByRole('link', { name: 'Sign in again' }).getAttribute('href')).toContain('/auth/oidc/start?')
 expect(redirectToIdentity).not.toHaveBeenCalled()
})

it('shows a retry after an identity-provider error without a redirect loop', () => {
 window.history.replaceState({}, '', '/console/assets?signInError=1')
 render(<KeycloakSignIn />)
 expect(screen.getByRole('heading', { name: 'Sign-in unavailable' })).toBeTruthy()
 expect(screen.getByRole('link', { name: 'Continue to Keycloak' })).toBeTruthy()
 expect(redirectToIdentity).not.toHaveBeenCalled()
})
