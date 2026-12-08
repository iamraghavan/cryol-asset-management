import { createHash } from 'node:crypto'

export function searchIndex(instanceID, organizationID) {
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
  if (!uuid.test(instanceID) || !uuid.test(organizationID)) throw new Error('INVALID_SEARCH_SCOPE')
  return 'cryol-' + instanceID.replaceAll('-', '') + '-' + organizationID.replaceAll('-', '')
}

export function createSearchIndexer({ address, username, password, instanceID, organizationID, fetcher = fetch }) {
  const url = new URL(address)
  if (url.username || url.password || url.search || url.hash || !['https:', 'http:'].includes(url.protocol)) throw new Error('INVALID_SEARCH_URL')
  if (url.protocol === 'http:' && process.env.CRYOL_INTERNAL_NETWORK !== '1' && !['127.0.0.1', 'localhost'].includes(url.hostname)) throw new Error('SEARCH_TLS_REQUIRED')
  const index = searchIndex(instanceID, organizationID)
  const headers = { 'Content-Type': 'application/json' }
  if (username) headers.Authorization = 'Basic ' + Buffer.from(username + ':' + password).toString('base64')
  let ready = false
  async function request(path, method, body) {
    return fetcher(new URL(path, url.origin), { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(8000) })
  }
  return {
    async index(row) {
      if (!ready) {
        const properties = { kind: { type: 'keyword' }, key: { type: 'keyword' }, name: { type: 'text' }, tags: { type: 'keyword' }, serial: { type: 'text' } }
        const result = await request('/' + index, 'PUT', { mappings: { dynamic: 'strict', properties } })
        if (!result.ok) {
          const body = await result.json().catch(() => ({}))
          if (result.status !== 400 || body.error?.type !== 'resource_already_exists_exception') throw new Error('SEARCH_INDEX_UNAVAILABLE_' + result.status)
          const mapping = await request('/' + index + '/_mapping', 'PUT', { properties })
          if (!mapping.ok) throw new Error('SEARCH_MAPPING_UNAVAILABLE_' + mapping.status)
        }
        ready = true
      }
      if (!/^\d+$/.test(String(row.sequence))) throw new Error('INVALID_SEARCH_VERSION')
      const id = createHash('sha256').update(row.kind + ':' + row.entity_key).digest('hex')
      const result = await request('/' + index + '/_doc/' + id + '?version=' + row.sequence + '&version_type=external_gte', 'PUT', row.document)
      // A newer event is already indexed; this older delivery is safely complete.
      if (!result.ok && result.status !== 409) throw new Error('SEARCH_WRITE_FAILED_' + result.status)
    },
  }
}
