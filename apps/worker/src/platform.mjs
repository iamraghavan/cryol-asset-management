import { Queue, Worker } from 'bullmq'
import pg from 'pg'
import Redis from 'ioredis'
import { z } from 'zod'

const identifier = z.string().uuid()
export const jobSchema = z.object({ outboxID: identifier }).strict()
export const organizationSchema = z.object({
  id: identifier, slug: z.string().regex(/^[a-z0-9][a-z0-9-]{0,47}$/), name: z.string().optional(),
}).strict()

export function scopedPool(databaseURL, organizationID) {
  identifier.parse(organizationID)
  return new pg.Pool({
    connectionString: databaseURL, max: 1, connectionTimeoutMillis: 3000,
    statement_timeout: 10000, options: '-c cryol.organization_id=' + organizationID,
  })
}

export async function createTenantWorker({ databaseURL, redisURL, instanceID, organization, reportError = () => {} }) {
  identifier.parse(instanceID)
  organization = organizationSchema.parse(organization)
  const pool = scopedPool(databaseURL, organization.id)
  const role = await pool.query('SELECT rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb AS unsafe FROM pg_roles WHERE rolname=current_user')
  if (role.rows[0]?.unsafe) { await pool.end(); throw new Error('Worker database role must not bypass organization policies') }
  const own = await pool.query('SELECT slug FROM organization WHERE id=cryol_organization_id()')
  if (own.rows[0]?.slug !== organization.slug) { await pool.end(); throw new Error('Worker organization does not match database') }
  const prefix = 'cryolq-' + instanceID + '-' + organization.id
  const producerConnection = new Redis(redisURL, { maxRetriesPerRequest: 1, enableOfflineQueue: false, connectTimeout: 1000 })
  const workerConnection = new Redis(redisURL, { maxRetriesPerRequest: null, connectTimeout: 3000 })
  producerConnection.on('error', () => reportError('QUEUE_UNAVAILABLE'))
  workerConnection.on('error', () => reportError('WORKER_UNAVAILABLE'))
  const queue = new Queue('maintenance', {
    prefix, connection: producerConnection,
    defaultJobOptions: { attempts: 5, backoff: { type: 'exponential', delay: 2000 }, removeOnComplete: { age: 86400, count: 10000 }, removeOnFail: { age: 604800, count: 10000 } },
  })
  queue.on('error', () => reportError('QUEUE_UNAVAILABLE'))
  const worker = new Worker('maintenance', async job => {
    if (job.name !== 'dispatch') throw new Error('UNSUPPORTED_JOB')
    const { outboxID } = jobSchema.parse(job.data)
    // No tenant selector, SQL, credentials or action details are trusted from Redis.
    const result = await pool.query('SELECT cryol_process_event($1) AS completed', [outboxID])
    if (!result.rows[0]?.completed) throw new Error('OUTBOX_NOT_FOUND')
  }, { prefix, connection: workerConnection, concurrency: 2 })
  worker.on('error', () => reportError('WORKER_UNAVAILABLE'))
  worker.on('failed', (job) => {
    if (!job) return
    const parsed = jobSchema.safeParse(job.data)
    if (!parsed.success) return
    const state = job.attemptsMade >= (job.opts.attempts ?? 5) ? 'failed' : 'queued'
    void pool.query("UPDATE domain_outbox SET attempts=attempts+1,state=$2,last_error='JOB_FAILED' WHERE id=$1 AND state<>'completed'", [parsed.data.outboxID, state]).catch(() => reportError('DATABASE_UNAVAILABLE'))
  })
  let polling = false
  let lastSuccess = 0
  async function tick() {
    if (polling) return
    polling = true
    try {
      await pool.query('SELECT cryol_schedule_maintenance()')
      await producerConnection.ping()
      const events = await pool.query("SELECT id FROM domain_outbox WHERE state='pending' OR (state='queued' AND dispatched_at<now()-interval '60 seconds') ORDER BY created_at,id LIMIT 100")
      for (const event of events.rows) {
        const existing = await queue.getJob(event.id)
        if (existing && await existing.getState() === 'failed') await existing.retry()
        else await queue.add('dispatch', { outboxID: event.id }, { jobId: event.id })
        await pool.query("UPDATE domain_outbox SET state='queued',dispatched_at=now() WHERE id=$1 AND state IN ('pending','queued')", [event.id])
      }
      lastSuccess = Date.now()
    } catch {
      // Events remain durable in PostgreSQL while Redis or a worker is unavailable.
      reportError('DISPATCH_DEFERRED')
    } finally { polling = false }
  }
  const timer = setInterval(() => { void tick() }, 10000)
  timer.unref()
  void tick()
  return {
    pool, queue, worker, tick,
    isReady: () => Date.now() - lastSuccess < 30000 && workerConnection.status === 'ready' && worker.isRunning(),
    async close() { clearInterval(timer); await worker.close(); await queue.close(); producerConnection.disconnect(); workerConnection.disconnect(); await pool.end() },
  }
}
