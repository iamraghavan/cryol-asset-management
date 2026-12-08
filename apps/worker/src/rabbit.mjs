import amqp from 'amqplib'
import { jobSchema, organizationSchema, scopedPool } from './platform.mjs'
import { createSearchIndexer } from './search.mjs'

export async function createRabbitWorker({ databaseURL, rabbitURL, instanceID, organization, reportError = () => {}, connect = amqp.connect, poolFactory = scopedPool, autoStart = true }) {
  jobSchema.parse({ outboxID: instanceID })
  const broker = new URL(rabbitURL)
  if (!['amqp:', 'amqps:'].includes(broker.protocol) || (broker.protocol !== 'amqps:' && !['localhost', '127.0.0.1', '[::1]'].includes(broker.hostname))) throw new Error('RABBITMQ_TLS_REQUIRED')
  organization = organizationSchema.parse(organization)
  const pool = poolFactory(databaseURL, organization.id)
  const role = await pool.query('SELECT rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb AS unsafe FROM pg_roles WHERE rolname=current_user')
  if (role.rows[0]?.unsafe) { await pool.end(); throw new Error('UNSAFE_WORKER_ROLE') }
  const own = await pool.query('SELECT slug FROM organization WHERE id=cryol_organization_id()')
  if (own.rows[0]?.slug !== organization.slug) { await pool.end(); throw new Error('INVALID_WORKER_SCOPE') }
  const queue = 'cryol.' + instanceID + '.' + organization.id
  const indexer = process.env.CRYOL_OPENSEARCH_URL ? createSearchIndexer({ address: process.env.CRYOL_OPENSEARCH_URL, username: process.env.CRYOL_OPENSEARCH_USER, password: process.env.CRYOL_OPENSEARCH_PASSWORD ?? '', instanceID, organizationID: organization.id }) : null
  let connection, publisher, consumer, polling = false, closing = false, lastSuccess = 0
  const send = async (body, messageId) => {
    publisher.sendToQueue(queue, Buffer.from(JSON.stringify(body)), { persistent: true, contentType: 'application/json', messageId })
    await publisher.waitForConfirms()
  }
  async function receive(message, channel) {
    if (!message) return
    let table, key, value
    try {
      const body = JSON.parse(message.content.toString())
      if (body.type === 'domain') { value = jobSchema.parse({ outboxID: body.outboxID }).outboxID; table = 'domain_outbox'; key = 'id' }
      else if (body.type === 'search' && /^\d{1,19}$/.test(body.sequence)) { value = body.sequence; table = 'search_outbox'; key = 'sequence' }
      else throw new Error('INVALID_MESSAGE')
    } catch { channel.nack(message, false, false); return }
    try {
      if (table === 'domain_outbox') {
        const result = await pool.query('SELECT cryol_process_event($1) AS completed', [value])
        if (!result.rows[0]?.completed) throw new Error('UNKNOWN_EVENT')
      } else {
        const result = await pool.query('SELECT sequence,kind,entity_key,document,state FROM search_outbox WHERE sequence=$1', [value])
        if (!result.rows.length) throw new Error('UNKNOWN_EVENT')
        if (result.rows[0].state !== 'completed') {
          if (!indexer) throw new Error('SEARCH_NOT_CONFIGURED')
          await indexer.index(result.rows[0])
          await pool.query("UPDATE search_outbox SET state='completed',completed_at=now(),last_error='' WHERE sequence=$1", [value])
        }
      }
      channel.ack(message)
    } catch (error) {
      const code = /^SEARCH_[A-Z_]+_\d{3}$/.test(error?.message ?? '') ? error.message : 'PROCESSING_FAILED'
      reportError(code)
      try {
        const result = await pool.query(`UPDATE ${table} SET attempts=attempts+1,state=CASE WHEN attempts>=4 THEN 'failed' ELSE 'pending' END,last_error=$2,available_at=now()+make_interval(secs=>least(300,power(2,least(attempts,8))::integer)) WHERE ${key}=$1 AND state<>'completed' RETURNING state`, [value, code])
        if (result.rows[0]?.state === 'failed') channel.nack(message, false, false)
        else channel.ack(message) // PostgreSQL retains the retry until available_at.
      } catch { reportError('DATABASE_UNAVAILABLE'); await connection?.close().catch(() => {}) }
    }
  }
  async function tick() {
    if (polling || closing) return
    polling = true
    try {
      if (!connection) {
        connection = await connect(rabbitURL, { timeout: 5000 })
        connection.on('error', () => reportError('RABBITMQ_UNAVAILABLE'))
        connection.on('close', () => { connection = publisher = consumer = undefined; lastSuccess = 0 })
        publisher = await connection.createConfirmChannel()
        consumer = await connection.createChannel()
        publisher.on('error', () => reportError('RABBITMQ_CHANNEL_UNAVAILABLE'))
        consumer.on('error', () => reportError('RABBITMQ_CHANNEL_UNAVAILABLE'))
        await publisher.assertQueue(queue + '.failed', { durable: true })
        await publisher.assertQueue(queue, { durable: true, arguments: { 'x-dead-letter-exchange': '', 'x-dead-letter-routing-key': queue + '.failed' } })
        await consumer.prefetch(4)
        const channel = consumer
        await consumer.consume(queue, message => { void receive(message, channel).catch(() => reportError('CONSUMER_INTERRUPTED')) }, { noAck: false })
      }
      await pool.query('SELECT cryol_schedule_maintenance()')
      if (indexer) await pool.query("DELETE FROM search_outbox WHERE sequence IN (SELECT sequence FROM search_outbox WHERE state='completed' AND completed_at<now()-interval '7 days' ORDER BY sequence LIMIT 500)")
      for (const [table, key, type] of [['domain_outbox', 'id', 'domain'], ...(indexer ? [['search_outbox', 'sequence', 'search']] : [])]) {
        const result = await pool.query(`SELECT ${key} AS id FROM ${table} WHERE available_at<=now() AND (state='pending' OR (state='queued' AND dispatched_at<now()-interval '60 seconds')) ORDER BY created_at LIMIT 50`)
        for (const row of result.rows) {
          await send(type === 'domain' ? { type, outboxID: row.id } : { type, sequence: String(row.id) }, type + ':' + row.id)
          await pool.query(`UPDATE ${table} SET state='queued',dispatched_at=now() WHERE ${key}=$1 AND state IN ('pending','queued')`, [row.id])
        }
      }
      lastSuccess = Date.now()
    } catch { reportError('DISPATCH_DEFERRED'); if (connection) await connection.close().catch(() => {}); connection = publisher = consumer = undefined }
    finally { polling = false }
  }
  const timer = autoStart ? setInterval(() => { void tick() }, 5000) : null
  timer?.unref()
  if (autoStart) void tick()
  return { pool, tick, isReady: () => Boolean(connection && consumer && Date.now() - lastSuccess < 30000), async close() { closing = true; if (timer) clearInterval(timer); await connection?.close().catch(() => {}); await pool.end() } }
}
