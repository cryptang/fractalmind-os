// Real DSH integration, isolated from ~/.dsh and every network service. It
// starts a disposable headless profile with this plugin and a loopback-only
// OpenAI Responses fake, then proves a running turn queues one duplicate-safe
// FractalBot followup for the next turn.
import assert from 'node:assert/strict'
import http from 'node:http'
import { mkdtemp, mkdir, rm, symlink, writeFile, access, chmod, readdir } from 'node:fs/promises'
import { spawn } from 'node:child_process'
import { homedir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const plugin = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const dsh = '/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh'
const piAdapter = join(homedir(), '.dsh/local-plugins/ornith-timeout-adapter/llm-pi-ai')
// Opt-in stress mode for the incident shape: a reasoning-only Responses turn
// that ends at its output limit. It is intentionally off in the normal
// integration test, but runs entirely against this loopback fake when enabled.
const longReasoningDeltas = Number.parseInt(process.env.DSH_LONG_REASONING_DELTAS ?? '0', 10) || 0
const longReasoningOrdinal = Number.parseInt(process.env.DSH_LONG_REASONING_ORDINAL ?? '2', 10) || 2
// Opt-in only: simulate a disk append rejection in the disposable home. This
// pins DSH's actual error without ever changing a desktop profile or its
// session artifacts.
const forceWriterError = process.env.DSH_FORCE_WRITER_ERROR === '1'

function sleep(ms) { return new Promise(resolveSleep => setTimeout(resolveSleep, ms)) }

async function waitFor(check, label, timeout = 15_000) {
  const deadline = Date.now() + timeout
  let last
  while (Date.now() < deadline) {
    try {
      const value = await check()
      if (value) return value
    } catch (error) { last = error }
    await sleep(40)
  }
  throw new Error(`timed out waiting for ${label}${last ? `: ${last.message}` : ''}`)
}

function sse(response, event) {
  response.write(`data: ${JSON.stringify(event)}\n\n`)
}

async function sessionArtifact(home, sessionId) {
  const sessions = join(home, 'sessions')
  const entries = await readdir(sessions, { recursive: true })
  const suffix = `${sessionId}/session.v4.jsonl.zstd`
  const entry = entries.find(candidate => candidate.endsWith(suffix))
  assert.ok(entry, `missing persisted session artifact for ${sessionId}`)
  return join(sessions, entry)
}

async function startFake() {
  const requests = []
  let holdSecond
  let secondStarted
  const secondSeen = new Promise(resolveSecond => { secondStarted = resolveSecond })
  const server = http.createServer(async (request, response) => {
    if (request.method !== 'POST' || request.url !== '/v1/responses') {
      response.writeHead(404).end()
      return
    }
    const chunks = []
    for await (const chunk of request) chunks.push(chunk)
    const body = JSON.parse(Buffer.concat(chunks).toString('utf8'))
    requests.push(body)
    const ordinal = requests.length
    if (ordinal === 2) {
      secondStarted()
      await new Promise(resolveHold => { holdSecond = resolveHold })
    }
    response.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache' })
    sse(response, { type: 'response.created', response: { id: `response-${ordinal}` } })
    if (ordinal === longReasoningOrdinal && longReasoningDeltas > 0) {
      const reasoning = { type: 'reasoning', id: `reasoning-${ordinal}`, summary: [] }
      sse(response, { type: 'response.output_item.added', output_index: 0, item: reasoning })
      for (let index = 0; index < longReasoningDeltas; index++) {
        sse(response, { type: 'response.reasoning_summary_text.delta', output_index: 0, delta: 'r ' })
      }
      const completeReasoning = { ...reasoning, summary: [{ type: 'summary_text', text: 'r '.repeat(longReasoningDeltas) }] }
      sse(response, { type: 'response.output_item.done', output_index: 0, item: completeReasoning })
      // The real adapter reports `finish_reason: length` from this completed
      // response shape. Some Responses servers also emit response.incomplete,
      // but `response.completed` makes the test cover the Ornith adapter's
      // actual terminal path instead of its malformed-stream retry path.
      sse(response, {
        type: 'response.completed',
        response: {
          id: `response-${ordinal}`, status: 'incomplete', output: [completeReasoning],
          incomplete_details: { reason: 'max_output_tokens' },
          usage: { input_tokens: 10, output_tokens: longReasoningDeltas, total_tokens: longReasoningDeltas + 10 },
        },
      })
    } else {
      const item = {
        type: 'message', id: `message-${ordinal}`, role: 'assistant',
        content: [{ type: 'output_text', text: `LOCAL_FAKE_OK_${ordinal}`, annotations: [] }],
      }
      sse(response, { type: 'response.output_item.added', output_index: 0, item })
      sse(response, { type: 'response.output_item.done', output_index: 0, item })
      sse(response, { type: 'response.completed', response: { id: `response-${ordinal}`, status: 'completed', output: [item], usage: { input_tokens: 10, output_tokens: 3, total_tokens: 13 } } })
    }
    response.end()
  })
  await new Promise((resolveListen, rejectListen) => server.listen(0, '127.0.0.1', resolveListen).once('error', rejectListen))
  return {
    baseURL: `http://127.0.0.1:${server.address().port}/v1`,
    requests,
    secondSeen,
    releaseSecond: () => holdSecond?.(),
    close: () => new Promise(resolveClose => server.close(resolveClose)),
  }
}

function startDSH(home, args) {
  const child = spawn(dsh, ['--profile', 'headless', ...args], {
    cwd: plugin,
    env: {
      ...process.env,
      DSH_HOME: home,
      LOCAL_DSH_FAKE_API_KEY: 'local-fake-only',
      NO_PROXY: '127.0.0.1,localhost,::1', no_proxy: '127.0.0.1,localhost,::1',
      HTTP_PROXY: '', HTTPS_PROXY: '', http_proxy: '', https_proxy: '',
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  let stdout = ''
  let stderr = ''
  let sessionId
  child.stdout.on('data', chunk => {
    stdout += chunk
    for (const line of stdout.split('\n').slice(0, -1)) {
      try {
        const event = JSON.parse(line)
        if (event.type === 'session' && typeof event.sessionId === 'string') sessionId = event.sessionId
      } catch {}
    }
  })
  child.stderr.on('data', chunk => { stderr += chunk })
  const done = new Promise((resolveDone, rejectDone) => child.once('exit', code => {
    if (code === 0) resolveDone({ stdout, stderr, sessionId })
    else rejectDone(new Error(`headless DSH exited ${code}: ${[stderr, stdout].filter(Boolean).join('\n').slice(-3000)}`))
  }))
  return { child, done, session: () => sessionId }
}

async function unixRequest(socketPath, method, path, body) {
  const payload = body === undefined ? '' : JSON.stringify(body)
  return await new Promise((resolveRequest, rejectRequest) => {
    const request = http.request({ method, path, socketPath, headers: body === undefined ? {} : { 'content-type': 'application/json', 'content-length': Buffer.byteLength(payload) } }, response => {
      const chunks = []
      response.on('data', chunk => chunks.push(chunk))
      response.on('end', () => resolveRequest({ status: response.statusCode, body: JSON.parse(Buffer.concat(chunks).toString('utf8')) }))
    })
    request.on('error', rejectRequest)
    request.end(payload)
  })
}

async function makeProfile(home, baseURL) {
  const profile = join(home, 'profiles', 'headless')
  const scope = join(profile, 'node_modules', '@yubing')
  await mkdir(scope, { recursive: true })
  await symlink(plugin, join(scope, 'dsh-fractalbot-bridge'))
  await symlink(piAdapter, join(scope, 'dsh-llm-pi-ai'))
  await writeFile(join(profile, 'package.json'), JSON.stringify({
    name: 'fractalbot-bridge-isolated-headless', private: true,
    dependencies: {
      '@yubing/dsh-fractalbot-bridge': `link:${plugin}`,
      '@yubing/dsh-llm-pi-ai': `link:${piAdapter}`,
    },
    dsh: { profile: { bundles: ['@deepseek-ai/dsh-base', '@deepseek-ai/dsh-headless'] } },
  }, null, 2) + '\n')
  await writeFile(join(profile, 'cordis.patch.yml'), `
- id: llm-pi-ai
  disabled: true
- id: credentials
  disabled: false
- insert:
    - id: llm-pi-ai-local-fake
      name: '@yubing/dsh-llm-pi-ai'
      config:
        providers:
          local-fake:
            displayName: Local fake
            apiKeyEnv: LOCAL_DSH_FAKE_API_KEY
            api: openai-responses
            baseURL: ${baseURL}
            defaultMaxTokens: 1024
            models:
              - id: local-fake
                name: Local fake
                contextWindow: 32768
                maxTokens: 1024
- id: agent-default-model
  name: '@deepseek-ai/dsh-agent-default-model'
  config:
    provider: local-fake
    model: local-fake
- insert:
    # Headless normally runs the direct Agent driver and deliberately omits
    # the desktop session-control plane. Mount the same public controller
    # dependencies in this disposable profile so the bridge is exercised
    # against real DSH APIs, never against an app or Studio process.
    - id: workspace-local
      name: '@deepseek-ai/dsh-workspace'
    - id: file-upload-local
      name: '@deepseek-ai/dsh-client-file-upload'
    - id: connection-local
      name: '@deepseek-ai/dsh-client-connection'
    - id: session-controller-local
      name: '@deepseek-ai/dsh-api-session-controller'
      config:
        nativeOpen: false
    - id: fractalbot-bridge-isolated
      name: '@yubing/dsh-fractalbot-bridge'
      config: {}
`.trimStart())
}

async function main() {
  await access(dsh)
  await access(piAdapter)
  // macOS limits Unix-domain socket paths to 104 bytes. /tmp is deliberate:
  // the default Darwin temporary root is considerably longer.
  const root = await mkdtemp('/tmp/dsh-fractalbot-bridge-')
  const fake = await startFake()
  try {
    const home = join(root, 'dsh-home')
    await makeProfile(home, fake.baseURL)

    const seed = startDSH(home, ['--json', 'LOCAL_SEED'])
    const seeded = await seed.done
    const sessionId = seeded.sessionId || seed.session()
    assert.match(sessionId || '', /^session-/)
    const artifact = forceWriterError ? await sessionArtifact(home, sessionId) : undefined
    if (artifact !== undefined) await chmod(artifact, 0o400)

    const active = startDSH(home, ['--session-id', sessionId, '--json', 'LOCAL_RUNNING'])
    if (artifact !== undefined) {
      // The only deliberate fault injection in this script: a write-open of
      // the isolated session artifact fails before a turn can begin. It pins
      // DSH's actual append exception without ever modifying a real profile.
      let writerError
      try {
        await active.done
      } catch (error) {
        writerError = error instanceof Error ? error.message : String(error)
      }
      assert.match(writerError || '', /(EACCES|permission denied)/i)
      process.stderr.write(`isolated DSH writer failure: ${writerError}\n`)
      process.stdout.write(JSON.stringify({ ok: true, writerError: true, sessionId }) + '\n')
      return
    }
    await fake.secondSeen
    const socket = join(home, 'run', 'fractalbot.sock')
    await waitFor(async () => {
      const settled = await Promise.race([
        active.done.then(result => ({ ended: true, result }), error => ({ error })),
        sleep(0).then(() => undefined),
      ])
      if (settled?.error) throw settled.error
      if (settled?.ended) throw new Error(`headless DSH exited before bridge socket: ${(settled.result?.stderr || settled.result?.stdout || active.session() || 'session unknown').slice(-1500)}`)
      await access(socket)
      return true
    }, 'bridge socket')
    const health = await unixRequest(socket, 'GET', '/v1/health')
    assert.equal(health.body.ok, true)
    await waitFor(async () => {
      const sessionState = await unixRequest(socket, 'GET', `/v1/sessions/${sessionId}`)
      assert.equal(sessionState.status, 200, JSON.stringify(sessionState.body))
      return sessionState.body.exists === true && sessionState.body.status === 'running'
    }, 'running session state')

    const envelope = { sessionId, text: 'LOCAL_BRIDGE_FOLLOWUP', requestId: 'local-envelope-1', mode: 'followup' }
    const first = await unixRequest(socket, 'POST', '/v1/deliver', envelope)
    const duplicate = await unixRequest(socket, 'POST', '/v1/deliver', envelope)
    assert.equal(first.status, 200, JSON.stringify(first.body))
    assert.equal(first.body.accepted, true)
    assert.equal(first.body.queued, true)
    assert.equal(duplicate.status, 200)
    const queued = await unixRequest(socket, 'GET', '/v1/deliveries/local-envelope-1')
    assert.match(queued.body.status, /^(pending|queued|running)$/)

    fake.releaseSecond()
    await active.done
    const followups = fake.requests.filter(request => JSON.stringify(request).includes('LOCAL_BRIDGE_FOLLOWUP'))
    assert.ok(fake.requests.length >= 3, 'the seed, active turn, and followup must each reach the local fake')
    assert.equal(followups.length, 1, 'duplicate requestId must create exactly one followup provider turn')
    if (longReasoningDeltas > 0) {
      assert.ok(fake.requests.length >= 4, 'a max-tokens reasoning turn must leave the session able to make later requests')
    }
    process.stdout.write(JSON.stringify({ ok: true, requests: fake.requests.length, followups: followups.length, sessionId }) + '\n')
  } finally {
    await fake.close()
    if (process.env.KEEP_DSH_BRIDGE_TEST !== '1') await rm(root, { recursive: true, force: true })
    else process.stderr.write(`kept isolated DSH home at ${root}\n`)
  }
}

await main()
