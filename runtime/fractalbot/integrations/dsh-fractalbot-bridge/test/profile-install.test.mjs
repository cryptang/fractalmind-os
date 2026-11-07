import assert from 'node:assert/strict'
import { mkdtemp, mkdir, readFile, symlink, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'

import { inspectProfileInstall, packageName } from '../lib/profile-install.js'

async function fixture(t) {
  const profile = await mkdtemp(join(tmpdir(), 'dsh-fractalbot-profile-'))
  const plugin = join(profile, 'plugin')
  await mkdir(plugin)
  await writeFile(join(plugin, 'package.json'), JSON.stringify({ name: packageName }))
  await mkdir(join(profile, 'node_modules', '@yubing'), { recursive: true })
  await symlink(plugin, join(profile, 'node_modules', '@yubing', 'dsh-fractalbot-bridge'))
  await writeFile(join(profile, 'package.json'), JSON.stringify({
    name: 'fixture-profile',
    dependencies: { [packageName]: 'link:../../local-plugins/dsh-fractalbot-bridge' },
  }))
  t.after(async () => {
    await import('node:fs/promises').then(({ rm }) => rm(profile, { recursive: true, force: true }))
  })
  return profile
}

const lockfileWithoutBridge = `lockfileVersion: '9.0'

importers:

  .:
    dependencies:
      '@yubing/another-plugin':
        specifier: link:../../local-plugins/another-plugin
        version: link:../../local-plugins/another-plugin
`

test('profile preflight rejects a stale node_modules bridge link missing from pnpm importer', async t => {
  const profile = await fixture(t)
  await writeFile(join(profile, 'pnpm-lock.yaml'), lockfileWithoutBridge)

  const result = await inspectProfileInstall({ profile })
  assert.equal(result.ok, false)
  assert.deepEqual(result.checks.map(({ check, ok }) => ({ check, ok })), [
    { check: 'manifest', ok: true },
    { check: 'lockfile', ok: false },
    { check: 'node_modules', ok: true },
  ])
})

test('profile preflight accepts a package declared in manifest, lock importer, and node_modules', async t => {
  const profile = await fixture(t)
  await writeFile(join(profile, 'pnpm-lock.yaml'), `${lockfileWithoutBridge}      '@yubing/dsh-fractalbot-bridge':
        specifier: link:../../local-plugins/dsh-fractalbot-bridge
        version: link:../../local-plugins/dsh-fractalbot-bridge
`)

  const result = await inspectProfileInstall({ profile })
  assert.equal(result.ok, true)
  assert.equal(result.checks.every(check => check.ok), true)
  assert.equal(JSON.parse(await readFile(join(profile, 'package.json'), 'utf8')).dependencies[packageName].startsWith('link:'), true)
})
