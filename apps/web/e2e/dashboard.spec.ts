import { expect, test } from '@playwright/test'

for (const width of [320, 390, 768, 1440]) {
  test('dashboard, classification and settings at ' + width + 'px', async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 })
    let policy = 5
    let assetsQuery = ''
    const permissions = ['settings.read', 'settings.manage', 'assets.read', 'assets.create', 'assets.update', 'agents.read', 'agents.enroll']
    await page.route('**/api/v1/**', async route => {
      const url = new URL(route.request().url())
      const path = url.pathname.replace('/api/v1', '')
      if (path === '/system/version') { await route.fulfill({ json: { version: '0.2.0' } }); return }
      let result: unknown = {}
      if (path === '/auth/me') result = { username: 'administrator-with-a-long-name', permissions }
      else if (path === '/system/organizations') result = { items: [{ slug: 'default', name: 'Test organization', ssoEnabled: false }] }
      else if (path === '/auth/methods') result = { oidc: false }
      else if (path === '/organization/profile') result = { name: 'Cryol enterprise operations', address: '', contact: '', timezone: 'UTC', currency: 'USD', financialYearMonth: 1, assetPrefix: 'CRY' }
      else if (path === '/dashboard/summary') result = { totalAssets: 42, activeAssets: 40, archivedAssets: 2, unclassifiedAssets: 3, missingSerialAssets: 2, tags: [{ tag: 'department:finance', assetCount: 12, endpointCount: 10 }, { tag: 'site:chennai', assetCount: 28, endpointCount: 24 }] }
      else if (path === '/agents/summary') result = { total: 35, online: 30, offline: 4, revoked: 1, neverScanned: 2, staleInventory: 1, unlinked: 3, pendingTokens: 2, osCounts: { windows: 25, linux: 8, darwin: 1, other: 0 } }
      else if (path === '/administration/enrollment-policy') {
        if (route.request().method() === 'PUT') policy = route.request().postDataJSON().enrollmentTokenHours
        result = { enrollmentTokenHours: policy }
      } else if (path === '/assets') {
        assetsQuery = url.search
        result = { items: [], hasNext: false, page: 1 }
      } else if (path === '/agents') result = { items: [], hasNext: false }
      else throw new Error('Unexpected browser API request: ' + path)
      await route.fulfill({ json: result })
    })
    await page.goto('/console/dashboard')
    await expect(page.getByRole('heading', { name: 'Dashboard', exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: /Total endpoints/ })).toContainText('35')
    await expect(page.getByRole('region', { name: 'Tag classification' })).toBeVisible()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)
    expect(overflow, 'Dashboard must fit the viewport').toBe(false)
    await page.screenshot({ path: testInfo.outputPath('dashboard-' + width + '.png'), fullPage: true })
    await page.getByRole('region', { name: 'Tag classification' }).getByRole('link', { name: '12 assets' }).click()
    await expect.poll(() => assetsQuery).toContain('tag=department%3Afinance')
    if (width <= 760) await page.getByRole('button', { name: 'Expand sidebar' }).click()
    await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Organization settings' }).click()
    await expect(page.getByLabel('Enrollment token lifetime (hours)')).toHaveValue('5')
    await page.getByLabel('Enrollment token lifetime (hours)').fill('8')
    await page.getByRole('button', { name: 'Save enrollment policy' }).click()
    await expect(page.getByText('Enrollment policy saved.')).toBeVisible()
    expect(policy).toBe(8)
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath('settings-' + width + '.png'), fullPage: true })
  })
}
