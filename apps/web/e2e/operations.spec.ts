import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

type Row = Record<string, unknown>
async function fixture(page: Page, readOnly = false) {
  const permissions = ['assets.read', 'people.read', 'licenses.read', 'reports.read', 'agents.read', 'hardware.read', 'software.read',
    ...(readOnly ? [] : ['assets.create', 'assets.update', 'people.manage', 'licenses.manage', 'accounts.manage', 'settings.manage'])]
  const rows: Record<string, Row[]> = { departments: [], employees: [], licenses: [], assignments: [], allocations: [] }
  const assets: Row[] = [{ id: '00000000-0000-4000-8000-000000000001', number: 'CRY-000001', name: 'Test laptop', serial: '', model: '', manufacturer: '', notes: '', purchaseDate: '', tags: [], revision: 1, lifecycleState: 'available', archivedAt: null, createdAt: '2026-01-01T00:00:00Z' }]
  let counter = 10
  const external: string[] = []
  await page.route('**/*', async route => {
    const host = new URL(route.request().url()).hostname
    if (host && host !== '127.0.0.1' && host !== 'localhost') {
      external.push(route.request().url()); await route.abort()
    } else await route.continue()
  })
  await page.route('**/api/v1/**', async route => {
    const url = new URL(route.request().url())
    const path = url.pathname.replace('/api/v1', '')
    if (path === '/system/version') { await route.fulfill({ json: { version: '0.2.0' } }); return }
    const method = route.request().method()
    let result: unknown
    if (path === '/auth/me') result = { id: 'operator', username: 'test-operator', permissions }
    else if (path === '/system/organizations') result = { items: [{ slug: 'default', name: 'Test organization', ssoEnabled: false }] }
    else if (path === '/auth/methods') result = { oidc: false }
    else if (path === '/classification-tags') result = { items: [] }
    else if (path === '/classification-options') result = { categories: [{ code: 'type', label: 'Type', options: [] }, { code: 'department', label: 'Department', options: [{ tag: 'department:finance', value: 'finance', label: 'Finance' }] }] }
    else if (path === '/assets') {
      if (method === 'POST') {
        const body = route.request().postDataJSON() as Row
        const item = { ...assets[0], ...body, id: '00000000-0000-4000-8000-' + String(++counter).padStart(12, '0'), number: 'CRY-' + counter, history: [] }
        assets.push(item); result = item
      } else result = { items: assets, hasNext: false, page: 1 }
    } else if (path.startsWith('/assets/')) {
      const parts = path.split('/')
      const item = assets.find(a => a.id === parts[2])
      if (parts[3] === 'endpoints') result = { items: [] }
      else if (parts[3] === 'lifecycle') {
        if (method === 'POST' && item) { item.lifecycleState = route.request().postDataJSON().state; item.revision = Number(item.revision) + 1 }
        result = { items: [] }
      } else result = { ...item, history: [] }
    } else if (path === '/reports/hardware') result = { items: [{ hostname: 'Test endpoint', osFamily: 'windows', cpu: 'Test CPU', memoryBytes: 17179869184, volumes: [{ mount: 'C:', capacityBytes: 1000000000 }], network: [{ name: 'Ethernet', addresses: ['192.0.2.1/24'] }], scannedAt: '2026-01-01T00:00:00Z' }], hasNext: false }
    else if (path.startsWith('/operations/')) {
      const [, , resource, id] = path.split('/')
      const table = rows[resource]
      if (!table) throw new Error('Unexpected resource: ' + resource)
      if (method === 'POST') {
        const body = route.request().postDataJSON() as Row
        const item: Row = { id: '00000000-0000-4000-8000-' + String(++counter).padStart(12, '0'), ...body }
        if (resource === 'employees') item.department = rows.departments.find(d => d.id === item.departmentId)?.name ?? ''
        if (resource === 'licenses') item.allocated = 0
        if (resource === 'assignments') {
          item.asset = 'CRY-000001 · Test laptop'; item.employee = rows.employees.find(e => e.id === item.employeeId)?.name
          item.assignedAt = '2026-01-01T00:00:00Z'; item.returnedAt = null
        }
        if (resource === 'allocations') {
          item.product = rows.licenses.find(l => l.id === item.licenseId)?.product
          item.employee = rows.employees.find(e => e.id === item.employeeId)?.name
          item.assignedAt = '2026-01-01T00:00:00Z'; item.releasedAt = null
        }
        table.push(item); result = { id: item.id, status: 'saved' }
      } else if (method === 'PUT') {
        const item = table.find(item => item.id === id)
        if (item) item[resource === 'assignments' ? 'returnedAt' : 'releasedAt'] = '2026-01-02T00:00:00Z'
        result = { status: 'saved' }
      } else result = { items: table, hasNext: false }
    } else throw new Error('Unexpected request: ' + method + ' ' + path)
    await route.fulfill({ status: method === 'POST' && path === '/assets' ? 201 : 200, json: result })
  })
  return { rows, assets, external }
}
for (const width of [390, 1440]) {
  test('people, ownership, licenses and lifecycle at ' + width + 'px', async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 })
    const data = await fixture(page)
    await page.goto('/console/operations/departments')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Department name', { exact: true }).fill('Engineering')
    await page.getByLabel('Department code', { exact: true }).fill('ENG')
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Engineering', exact: true })).toBeVisible()
    await page.goto('/console/operations/employees')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Employee name', { exact: true }).fill('Jane Example')
    await page.getByLabel('Employee number', { exact: true }).fill('E-001')
    await page.getByLabel('Select department', { exact: true }).selectOption(String(data.rows.departments[0].id))
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Jane Example', exact: true })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath('employees-' + width + '.png'), fullPage: true })
    await page.goto('/console/operations/assignments')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Select asset', { exact: true }).selectOption(String(data.assets[0].id))
    await page.getByLabel('Select employee', { exact: true }).selectOption(String(data.rows.employees[0].id))
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Jane Example', exact: true })).toBeVisible()
    page.once('dialog', dialog => dialog.accept())
    await page.getByRole('button', { name: 'Record return' }).click()
    await expect(page.getByRole('button', { name: 'Record return' })).toHaveCount(0)
    await page.goto('/console/operations/licenses')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Software product', { exact: true }).fill('Design suite')
    await page.getByLabel('Purchased seats', { exact: true }).fill('1')
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Design suite', exact: true })).toBeVisible()
    const exportReady = page.waitForEvent('download')
    await page.getByRole('button', { name: 'Export current page' }).click()
    const exported = await exportReady
    expect(exported.suggestedFilename()).toBe('cryol-licenses-page.csv')
    const stream = await exported.createReadStream()
    let csv = ''
    if (stream) for await (const chunk of stream) csv += chunk.toString()
    expect(csv).toContain('Design suite')
    await page.goto('/console/operations/allocations')
    await page.getByRole('button', { name: 'Add record' }).click()
    await page.getByLabel('Select license', { exact: true }).selectOption(String(data.rows.licenses[0].id))
    await page.getByLabel('Select employee', { exact: true }).selectOption(String(data.rows.employees[0].id))
    await page.getByRole('button', { name: 'Save record' }).click()
    await expect(page.getByRole('cell', { name: 'Design suite', exact: true })).toBeVisible()
    await page.goto('/console/assets?asset=' + String(data.assets[0].id))
    const lifecycle = page.getByRole('region', { name: 'Asset lifecycle' })
    await lifecycle.getByLabel('Next lifecycle state').selectOption('maintenance')
    await lifecycle.getByLabel('Lifecycle reason').fill('Scheduled repair')
    await lifecycle.getByRole('button', { name: 'Update lifecycle' }).click()
    await expect(lifecycle).toContainText('Current state: maintenance')
    await page.getByRole('button', { name: 'Close panel' }).click()
    await page.getByRole('button', { name: 'Add asset', exact: true }).click()
    await page.getByLabel('Asset name', { exact: true }).fill('New tagged laptop')
    await page.getByRole('combobox', { name: 'Tag category' }).selectOption('department')
    await page.getByRole('combobox', { name: 'Choose classification tag' }).selectOption('department:finance')
    await page.getByRole('textbox', { name: 'Classification tags', exact: true }).fill('site:Chennai')
    await page.getByRole('textbox', { name: 'Classification tags', exact: true }).press('Enter')
    await page.getByRole('button', { name: 'Save asset' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(data.assets.at(-1)?.tags).toEqual(['department:finance', 'site:chennai'])
    await page.goto('/console/operations/hardware')
    await expect(page.getByRole('cell', { name: 'Test endpoint', exact: true })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath('hardware-report-' + width + '.png'), fullPage: true })
    expect(data.external, 'The local application must not require external runtime requests').toEqual([])
  })
}
test('auditor cannot edit business records', async ({ page }) => {
  await fixture(page, true)
  await page.goto('/console/operations/employees')
  await expect(page.getByRole('heading', { name: 'Employees', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Add record' })).toHaveCount(0)
})
