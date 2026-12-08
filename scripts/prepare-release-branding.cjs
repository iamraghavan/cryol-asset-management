const { generateKeyPairSync, createPublicKey } = require('node:crypto')
const { readFileSync, writeFileSync, existsSync, mkdirSync } = require('node:fs')
const { resolve } = require('node:path')
const key = resolve('.cryol-local/release-signing-private.pem')
mkdirSync(resolve('.cryol-local'), { recursive: true })
if (!existsSync(key)) {
  const pair = generateKeyPairSync('rsa', { modulusLength: 3072, privateKeyEncoding: { type: 'pkcs8', format: 'pem' }, publicKeyEncoding: { type: 'spki', format: 'pem' } })
  writeFileSync(key, pair.privateKey, { flag: 'wx', mode: 0o600 })
}
writeFileSync(resolve('installer/engine/release-public.pem'), createPublicKey(readFileSync(key)).export({ type: 'spki', format: 'pem' }))
console.log('Release verification public key prepared. Private key remains in ignored local storage.')
