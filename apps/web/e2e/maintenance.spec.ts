import { expect, test } from '@playwright/test'

for (const width of [390, 1440]) {
  test('maintenance work order form and stock views at ' + width + 'px', async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 })
    const orders: Record<string, unknown>[] = []
    await page.route('**/api/v1/**', async route => {
      const path = new URL(route.request().url()).pathname.replace('/api/v1', '')
      if (path === '/system/version') { await route.fulfill({ json: { version: '0.2.0' } }); return }
      let result: unknown
      if (path === '/auth/me') result = { username: 'maintenance-admin', permissions: ['maintenance.read', 'maintenance.manage', 'stock.manage', 'assets.read', 'people.read'] }
      else if (path === '/system/organizations') result = { items: [{ slug: 'default', name: 'Maintenance organization' }] }
      else if (path === '/assets') result = { items: [{ id: '00000000-0000-4000-8000-000000000001', number: 'IT-1', name: 'Test laptop' }], hasNext: false }
      else if (path === '/operations/employees') result = { items: [], hasNext: false }
      else if (path === '/maintenance/work-orders') {
        if (route.request().method() === 'POST') {
          const data = route.request().postDataJSON()
          orders.push({ ...data, id: '00000000-0000-4000-8000-000000000002', number: 1, asset: 'IT-1', revision: 1 })
          result = { status: 'saved', id: orders[0].id }
        } else result = { items: orders, hasNext: false }
      } else if (path === '/maintenance/stock') result = { items: [{ id: 'stock-1', sku: 'MEM-1', name: 'Memory module', location: 'Primary store', quantity: 1, reorderLevel: 2, critical: true, low: true }], hasNext: false }
      else throw new Error('Unexpected maintenance API request ' + path)
      await route.fulfill({ json: result })
    })
    await page.goto('/console/maintenance/work-orders')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Asset', { exact: true }).selectOption('00000000-0000-4000-8000-000000000001')
    await page.getByLabel('Work order title', { exact: true }).fill('Inspect memory module')
    await page.getByLabel('Work type', { exact: true }).selectOption('planned')
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Inspect memory module', exact: true })).toBeVisible()
    expect(orders[0].kind).toBe('planned')
    expect(orders[0].status).toBe('open')
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath('work-orders-' + width + '.png'), fullPage: true })
    await page.goto('/console/maintenance/stock')
    await expect(page.getByRole('cell', { name: 'Memory module', exact: true })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath('stock-' + width + '.png'), fullPage: true })
  })
}
