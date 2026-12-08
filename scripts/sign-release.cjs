const fs = require('node:fs')
const path = require('node:path')
const crypto = require('node:crypto')
const root = path.resolve(process.argv[2])
const platform = process.argv[3] ?? 'windows-x64'
const components = (process.argv[4] ?? 'client,server,postgres,keycloak').split(',')
const keyPath = process.env.CRYOL_RELEASE_KEY_PATH ?? path.resolve('.cryol-local/release-signing-private.pem')
const version = fs.readFileSync('VERSION', 'utf8').trim()
function files(folder) { return fs.readdirSync(folder, { withFileTypes: true }).flatMap(entry => { const absolute = path.join(folder, entry.name); if (entry.isSymbolicLink()) throw new Error('Release payload contains a symbolic link'); return entry.isDirectory() ? files(absolute) : [absolute] }) }
async function main() {
  const entries = []
  for (const file of files(root).filter(file => !['manifest.json', 'manifest.sig'].includes(path.relative(root, file)))) {
    const relative = path.relative(root, file).split(path.sep).join('/')
    if (/(^|\/)(\.env|credentials|access\.local|data|postgresql\.auto\.conf)(\/|\.|$)/i.test(relative)) throw new Error('Private runtime data must not enter a release: ' + relative)
    const hash = crypto.createHash('sha256')
    for await (const chunk of fs.createReadStream(file)) hash.update(chunk)
    entries.push({ path: relative, size: fs.statSync(file).size, sha256: hash.digest('hex') })
  }
  entries.sort((a, b) => a.path.localeCompare(b.path))
  const manifest = Buffer.from(JSON.stringify({ schemaVersion: 1, version, platform, lineage: 'unified-v14', components, files: entries }, null, 2))
  const signature = crypto.sign('sha256', manifest, { key: fs.readFileSync(keyPath), padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: 32 })
  fs.writeFileSync(path.join(root, 'manifest.json'), manifest)
  fs.writeFileSync(path.join(root, 'manifest.sig'), signature.toString('base64'))
  console.log('Signed release ' + version + ': ' + entries.length + ' verified files, ' + platform)
}
main().catch(error => { console.error(error.message); process.exitCode = 1 })
