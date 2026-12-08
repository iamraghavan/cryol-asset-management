import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createSearchIndexer, searchIndex } from '../src/search.mjs'

const instance = '11111111-1111-4111-8111-111111111111'
const organization = '22222222-2222-4222-8222-222222222222'
test('search indexes are installation and organization scoped', () => {
  assert.notEqual(searchIndex(instance, organization), searchIndex(instance, instance))
  assert.throws(() => searchIndex('../../private', organization))
})
test('search retries preserve external versions and only accept an existing-index conflict', async () => {
  const calls = []
  const indexer = createSearchIndexer({ address: 'http://localhost:9200', instanceID: instance, organizationID: organization,
    fetcher: async (url, options) => { calls.push([url.toString(), options]); return calls.length === 1 ? new Response(JSON.stringify({ error: { type: 'resource_already_exists_exception' } }), { status: 400 }) : calls.length === 2 ? new Response('{}', { status: 200 }) : new Response('', { status: 409 }) } })
  await indexer.index({ sequence: '42', kind: 'asset', entity_key: instance, document: { kind: 'asset', key: instance, name: 'Laptop', tags: [] } })
  assert.match(calls[1][0], /\/_mapping$/)
  assert.match(calls[2][0], /version=42&version_type=external_gte/)
  assert.equal(calls[2][1].method, 'PUT')
})
test('authentication and network errors cannot be mistaken for an existing index', async () => {
  const indexer = createSearchIndexer({ address: 'http://localhost:9200', instanceID: instance, organizationID: organization,
    fetcher: async () => new Response('{}', { status: 401 }) })
  await assert.rejects(indexer.index({ sequence: '42', kind: 'asset', entity_key: instance, document: {} }), /SEARCH_INDEX_UNAVAILABLE/)
})
