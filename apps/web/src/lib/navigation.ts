export function redirectToIdentity(url: string) { window.location.replace(url) }
export function showSignedOutPage() { window.location.assign('/console/dashboard?signedOut=1') }
