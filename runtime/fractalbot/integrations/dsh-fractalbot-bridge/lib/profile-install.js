import { readFile } from 'node:fs/promises'
import { join, resolve } from 'node:path'

export const packageName = '@yubing/dsh-fractalbot-bridge'

function rootImporter(lockfile) {
  const lines = lockfile.split('\n')
  const importers = lines.findIndex(line => line === 'importers:')
  if (importers < 0) return ''
  const root = lines.findIndex((line, index) => index > importers && line === '  .:')
  if (root < 0) return ''
  const end = lines.findIndex((line, index) => index > root && /^  \S/.test(line))
  return lines.slice(root + 1, end < 0 ? undefined : end).join('\n')
}

function dependencyInRootImporter(lockfile, dependency) {
  const escaped = dependency.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return new RegExp(`^      ['\"]?${escaped}['\"]?:\\n`, 'm').test(rootImporter(lockfile))
}

/**
 * Check the three pieces of a DSH profile installation without changing it:
 * package.json, pnpm-lock.yaml, and the package that Node will resolve.
 *
 * DSH starts profiles from their locked dependency graph. A hand-created
 * node_modules symlink is not enough: if the importer lacks the dependency,
 * DSH can start without loading the plugin even though that symlink exists.
 */
export async function inspectProfileInstall({ profile, dependency = packageName } = {}) {
  if (!profile) throw new TypeError('profile is required')
  const manifestPath = join(profile, 'package.json')
  const lockfilePath = join(profile, 'pnpm-lock.yaml')
  const packagePath = join(profile, 'node_modules', ...dependency.split('/'))
  const checks = []
  let manifest

  try {
    manifest = JSON.parse(await readFile(manifestPath, 'utf8'))
  } catch (error) {
    checks.push({ check: 'manifest', ok: false, detail: error.message })
  }
  if (manifest) {
    checks.push({
      check: 'manifest',
      ok: Boolean(manifest.dependencies?.[dependency]),
      detail: manifest.dependencies?.[dependency] ?? 'dependency missing',
    })
  }

  try {
    const lockfile = await readFile(lockfilePath, 'utf8')
    checks.push({
      check: 'lockfile',
      ok: dependencyInRootImporter(lockfile, dependency),
      detail: dependencyInRootImporter(lockfile, dependency) ? 'root importer contains dependency' : 'dependency missing from root importer',
    })
  } catch (error) {
    checks.push({ check: 'lockfile', ok: false, detail: error.message })
  }

  try {
    const installed = JSON.parse(await readFile(join(packagePath, 'package.json'), 'utf8'))
    checks.push({
      check: 'node_modules',
      ok: installed.name === dependency,
      detail: installed.name ?? 'package name missing',
    })
  } catch (error) {
    checks.push({ check: 'node_modules', ok: false, detail: error.message })
  }

  return { profile: resolve(profile), dependency, checks, ok: checks.every(check => check.ok) }
}

export function describeProfileInstall(result) {
  const lines = [`${result.ok ? 'PASS' : 'FAIL'} ${result.dependency} in ${result.profile}`]
  for (const check of result.checks) {
    lines.push(`  ${check.ok ? 'PASS' : 'FAIL'} ${check.check}: ${check.detail}`)
  }
  if (!result.ok) {
    lines.push(`Repair with: node <dsh-pnpm.mjs> --dir ${result.profile} install --offline --lockfile-only`)
  }
  return lines.join('\n')
}
