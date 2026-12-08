import { expect, test } from '@playwright/test'

test('organization switch creates fresh authenticated query state at mobile width', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 })
  const requests: string[] = []
  await page.route('**/api/v1/**', async route => {
    const path = new URL(route.request().url()).pathname.replace('/api/v1', '')
    if (path === '/system/version') { await route.fulfill({ json: { version: '0.2.0' } }); return }
    const slug = route.request().headers()['x-cryol-organization']
    requests.push(slug + ':' + path)
    const second = slug === 'second'
    let result: unknown
    if (path === '/system/organizations') result = { items: [{ slug: 'default', name: 'First organization' }, { slug: 'second', name: 'Second organization' }] }
    else if (path === '/auth/me') result = { username: second ? 'second-admin' : 'first-admin', permissions: ['assets.read', 'agents.read'] }
    else if (path === '/dashboard/summary') result = { totalAssets: second ? 7 : 42, activeAssets: second ? 7 : 42, archivedAssets: 0, tags: [], unclassifiedAssets: 0, missingSerialAssets: 0 }
    else if (path === '/agents/summary') result = { total: second ? 3 : 35, online: second ? 3 : 35, offline: 0, revoked: 0, neverScanned: 0, staleInventory: 0, osCounts: { windows: second ? 3 : 35 } }
    else throw new Error('Unexpected API route ' + path)
    await route.fulfill({ json: result })
  })
  await page.goto('/console/dashboard')
  await expect(page.getByRole('link', { name: /Total assets/ })).toContainText('42')
  await page.getByRole('combobox', { name: 'Organization', exact: true }).selectOption('second')
  await expect(page.getByRole('link', { name: /Total assets/ })).toContainText('7')
  await expect(page.getByRole('link', { name: /Total endpoints/ })).toContainText('3')
  expect(await page.evaluate(() => localStorage.getItem('cryol.organization'))).toBe('second')
  expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
  expect(requests).toContain('second:/auth/me')
  expect(requests).toContain('second:/dashboard/summary')
})
