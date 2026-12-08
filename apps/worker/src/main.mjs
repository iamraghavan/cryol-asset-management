import { createServer } from 'node:http'
import { readFile } from 'node:fs/promises'
import pg from 'pg'
import { z } from 'zod'
import { createTenantWorker, organizationSchema } from './platform.mjs'
import { createRabbitWorker } from './rabbit.mjs'

const databaseURL = process.env.CRYOL_DATABASE_URL
const redisURL = process.env.CRYOL_REDIS_URL
const rabbitURL = process.env.CRYOL_RABBITMQ_URL
if (!databaseURL || (!redisURL && !rabbitURL)) throw new Error('Worker requires a database and RabbitMQ or Redis queue endpoint')
const bootstrap = new pg.Pool({ connectionString: databaseURL, max: 1, connectionTimeoutMillis: 3000 })
const identity = await bootstrap.query('SELECT id FROM installation_info WHERE singleton')
await bootstrap.end()
const instanceID = z.string().uuid().parse(identity.rows[0]?.id)
let organizations = [{ id: instanceID, slug: 'default' }]
if (process.env.CRYOL_ORGANIZATIONS_FILE) {
  const text = await readFile(process.env.CRYOL_ORGANIZATIONS_FILE, 'utf8')
  if (text.length > 32768) throw new Error('Organization registry is too large')
  organizations.push(...z.array(organizationSchema).max(15).parse(JSON.parse(text)))
}
const workers = []
let lastErrorAt = 0
const reportError = code => {
  if (Date.now() - lastErrorAt > 30000) {
    lastErrorAt = Date.now()
    console.error(JSON.stringify({ level: 'warn', code, message: 'Maintenance dispatch will retry; PostgreSQL retains pending events.' }))
  }
}
try {
  const create = rabbitURL ? createRabbitWorker : createTenantWorker
  for (const organization of organizations) workers.push(await create({ databaseURL, redisURL, rabbitURL, instanceID, organization, reportError }))
} catch {
  for (const worker of workers) await worker.close()
  throw new Error('Cannot initialize maintenance worker; check organization registry and database access')
}
const healthPort = z.coerce.number().int().min(1024).max(65535).parse(process.env.CRYOL_WORKER_HEALTH_PORT ?? 9090)
const health = createServer((request, response) => {
  if (request.method !== 'GET' || request.url !== '/health') { response.writeHead(404); response.end(); return }
  const ready = workers.every(worker => worker.isReady())
  response.writeHead(ready ? 200 : 503, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' })
  response.end(JSON.stringify({ status: ready ? 'ready' : 'not_ready' }))
})
health.listen(healthPort, '127.0.0.1')
console.info(JSON.stringify({ status: 'running', organizations: workers.length }))
let closing = false
async function close() {
  if (closing) return
  closing = true
  const deadline = setTimeout(() => process.exit(1), 15000)
  deadline.unref()
  await new Promise(resolve => health.close(resolve))
  await Promise.allSettled(workers.map(worker => worker.close()))
  clearTimeout(deadline)
}
process.on('SIGINT', () => { void close() })
process.on('SIGTERM', () => { void close() })
