import { test } from 'node:test'
import assert from 'node:assert/strict'
import pg from 'pg'
import { randomUUID } from 'node:crypto'
import { createTenantWorker, jobSchema, scopedPool } from '../src/platform.mjs'

test('jobs reject client-supplied tenant selectors and SQL', () => {
  assert.equal(jobSchema.safeParse({ outboxID: randomUUID(), organizationID: randomUUID() }).success, false)
  assert.equal(jobSchema.safeParse({ outboxID: 'SELECT * FROM app_user' }).success, false)
})

test('durable outbox dispatch is idempotent and organization-scoped', {
  skip: !process.env.CRYOL_WORKER_TEST_DATABASE_URL || !process.env.CRYOL_WORKER_TEST_REDIS_URL,
  timeout: 60000,
}, async () => {
  const databaseURL = process.env.CRYOL_WORKER_TEST_DATABASE_URL
  const redisURL = process.env.CRYOL_WORKER_TEST_REDIS_URL
  const root = new pg.Pool({ connectionString: databaseURL, max: 1 })
  let instanceID
  try { instanceID = (await root.query('SELECT id FROM installation_info')).rows[0].id }
  finally { await root.end() }
  const organizationID = randomUUID()
  const pool = scopedPool(databaseURL, organizationID)
  const slug = 'worker-' + randomUUID().slice(0, 8)
  const workers = []
  try {
    await pool.query('INSERT INTO organization(id,slug,name) VALUES($1,$2,$3)', [organizationID, slug, 'Worker test'])
    const asset = (await pool.query("INSERT INTO asset(asset_number,name) VALUES('WORKER-1','Worker asset') RETURNING id")).rows[0].id
    const plan = (await pool.query("INSERT INTO maintenance_plan(asset_id,title,interval_hours,next_due_at) VALUES($1,'Scheduled inspection',1,now()-interval '1 minute') RETURNING id", [asset])).rows[0].id
    const tenant = await createTenantWorker({ databaseURL, redisURL, instanceID, organization: { id: organizationID, slug } })
    workers.push(tenant)
    await tenant.queue.waitUntilReady()
    await tenant.worker.waitUntilReady()
    await tenant.tick()
    async function until(check, message) {
      const deadline = Date.now() + 15000
      while (Date.now() < deadline) {
        if (await check()) return
        await new Promise(resolve => setTimeout(resolve, 100))
      }
      assert.fail(message)
    }
    await until(async () => Number((await pool.query('SELECT count(*) AS count FROM work_order')).rows[0].count) === 1, 'scheduled order not processed')
    const event = (await pool.query("SELECT id FROM domain_outbox WHERE target_id=$1 AND kind='maintenance.due'", [plan])).rows[0].id
    await tenant.queue.add('dispatch', { outboxID: event }, { jobId: randomUUID() })
    await until(async () => (await tenant.queue.getActiveCount()) === 0, 'replayed job did not finish')
    assert.equal(Number((await pool.query('SELECT count(*) AS count FROM work_order')).rows[0].count), 1)
    // Reconciliation recovers a queued PostgreSQL event after Redis lost its job.
    const lostEvent = randomUUID()
    await pool.query("INSERT INTO domain_outbox(id,kind,target_id,source_key,state,dispatched_at) VALUES($1,'maintenance.due',$2,$3,'queued',now()-interval '2 minutes')", [lostEvent, plan, 'lost:' + lostEvent])
    await tenant.tick()
    await until(async () => (await pool.query('SELECT state FROM domain_outbox WHERE id=$1', [lostEvent])).rows[0].state === 'completed', 'lost queue job was not reconciled')
    assert.equal(Number((await pool.query('SELECT count(*) AS count FROM work_order')).rows[0].count), 2)
    const foreignPool = scopedPool(databaseURL, instanceID)
    let foreignEvent
    try {
      const foreignAsset = (await foreignPool.query("INSERT INTO asset(asset_number,name) VALUES($1,'Private default asset') RETURNING id", ['FOREIGN-' + randomUUID()])).rows[0].id
      const foreignPlan = (await foreignPool.query("INSERT INTO maintenance_plan(asset_id,title,interval_hours,next_due_at) VALUES($1,'Do not cross tenant',1,now()+interval '1 day') RETURNING id", [foreignAsset])).rows[0].id
      foreignEvent = (await foreignPool.query("INSERT INTO domain_outbox(kind,target_id,source_key) VALUES('maintenance.due',$1,$2) RETURNING id", [foreignPlan, 'foreign:' + randomUUID()])).rows[0].id
      const forgedJob = await tenant.queue.add('dispatch', { outboxID: foreignEvent }, { jobId: randomUUID(), attempts: 1 })
      await until(async () => await forgedJob.getState() === 'failed', 'foreign event job was not rejected')
      assert.equal((await foreignPool.query('SELECT state FROM domain_outbox WHERE id=$1', [foreignEvent])).rows[0].state, 'pending')
      assert.equal(Number((await foreignPool.query('SELECT count(*) AS count FROM work_order WHERE source_event_id=$1', [foreignEvent])).rows[0].count), 0)
    } finally { await foreignPool.end() }
    assert.equal(Number((await pool.query('SELECT count(*) AS count FROM work_order')).rows[0].count), 2)
  } finally {
    await Promise.allSettled(workers.map(worker => worker.close()))
    await pool.end()
  }
})
