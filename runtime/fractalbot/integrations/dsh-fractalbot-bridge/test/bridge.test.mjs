import assert from 'node:assert/strict'
import http from 'node:http'
import net from 'node:net'
import { lstat, readFile, stat } from 'node:fs/promises'
import { test } from 'node:test'
import { join } from 'node:path'
import { tmpdir } from 'node:os'

import { FractalBotBridge } from '../lib/index.js'

function fixture() {
  const agents = new Map()
  const services = new Map([['agents', agents]])
  const sessionQuery = {
    async observeSession(sessionId) {
      if (!['session-burry', 'session-xin-assistant'].includes(sessionId)) {
        const error = new Error('session not found')
        error.code = 'SESSION_QUERY_SESSION_NOT_FOUND'
        throw error
      }
      return { [Symbol.dispose]() {} }
    },
  }
  const controller = {
    prompts: [],
    signals: [],
    cancels: [],
    async prompt(request, signal) {
      this.prompts.push(request)
      this.signals.push(signal)
      return { accepted: true }
    },
    cancel(request) {
      this.cancels.push(request)
      return { accepted: true }
    },
  }
  const ctx = {
    get: name => services.get(name),
    agents: { get: id => agents.get(id) },
    logger: { info() {}, warn() {} },
  }
  return {
    ctx, controller, sessionQuery, agents,
    setPersistence: persistence => services.set('sessionPersistence', persistence),
    setSessions: sessions => services.set('sessions', sessions),
  }
}

async function request(socketPath, method, path, body) {
  const payload = body === undefined ? '' : JSON.stringify(body)
  return await new Promise((resolveRequest, rejectRequest) => {
    const req = http.request({
      method,
      path,
      socketPath,
      headers: body === undefined ? {} : { 'content-type': 'application/json', 'content-length': Buffer.byteLength(payload) },
    }, response => {
      const chunks = []
      response.on('data', chunk => chunks.push(chunk))
      response.on('end', () => resolveRequest({ status: response.statusCode, body: JSON.parse(Buffer.concat(chunks).toString('utf8')) }))
    })
    req.on('error', rejectRequest)
    req.end(payload)
  })
}

async function bridgeFixture(t) {
  const { ctx, controller, sessionQuery, agents, setPersistence, setSessions } = fixture()
  const home = await new Promise((resolveHome, rejectHome) => {
    const prefix = join(tmpdir(), 'dsh-fractalbot-bridge-')
    import('node:fs/promises').then(({ mkdtemp }) => mkdtemp(prefix).then(resolveHome, rejectHome), rejectHome)
  })
  const bridge = new FractalBotBridge({ ctx, controller, sessionQuery, home, dshVersion: 'test' })
  await bridge.start()
  t.after(async () => { await bridge.close() })
  return { bridge, controller, agents, setPersistence, setSessions }
}

test('host socket is private and reports health', async t => {
  const { bridge } = await bridgeFixture(t)
  const directory = await stat(join(bridge.home, 'run'))
  const socket = await lstat(bridge.socketPath)
  assert.equal(directory.mode & 0o777, 0o700)
  assert.equal(socket.mode & 0o777, 0o600)
  assert.equal(socket.isSocket(), true)
  const status = JSON.parse(await readFile(bridge.statusPath, 'utf8'))
  assert.equal(status.ok, true)
  assert.equal(status.state, 'listening')
  assert.equal((await stat(bridge.statusPath)).mode & 0o777, 0o600)
  const reply = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.deepEqual(reply, { status: 200, body: { ok: true, version: '0.1.0', dshVersion: 'test' } })
})

test('health and session checks cover two configured targets without delivering a prompt', async t => {
  const { bridge, controller, agents } = await bridgeFixture(t)
  const targets = [
    { id: 'session-burry', status: 'idle' },
    { id: 'session-xin-assistant', status: 'running' },
  ]
  for (const target of targets) agents.set(target.id, target)

  const health = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.equal(health.status, 200)
  assert.equal(health.body.ok, true)
  for (const target of targets) {
    const session = await request(bridge.socketPath, 'GET', `/v1/sessions/${target.id}`)
    assert.equal(session.status, 200)
    assert.equal(session.body.exists, true)
    assert.equal(session.body.status, target.status)
  }
  assert.equal(controller.prompts.length, 0, 'health/session inspection must not enqueue a user prompt')
})

test('local session cancellation keeps bridge inspection and delivery separate', async t => {
  const { bridge, controller, agents } = await bridgeFixture(t)
  agents.set('session-burry', { id: 'session-burry', status: 'running' })

  const reply = await request(bridge.socketPath, 'POST', '/v1/sessions/session-burry/cancel')

  assert.deepEqual(reply, { status: 200, body: { accepted: true } })
  assert.deepEqual(controller.cancels, [{ sessionId: 'session-burry' }])
  assert.equal(controller.prompts.length, 0, 'cancellation must not submit a replacement prompt')
})

test('idle delivery is accepted as a normal text followup and completes with its turn', async t => {
  const { bridge, controller, agents } = await bridgeFixture(t)
  agents.set('session-burry', { id: 'session-burry', status: 'idle' })
  const reply = await request(bridge.socketPath, 'POST', '/v1/deliver', {
    sessionId: 'session-burry', text: 'new work', requestId: 'env-idle', mode: 'followup',
  })
  assert.equal(reply.status, 200)
  assert.equal(reply.body.accepted, true)
  assert.equal(reply.body.sessionStatus, 'idle')
  assert.equal(controller.prompts.length, 1)
  assert.deepEqual(controller.prompts[0], {
    sessionId: 'session-burry', requestId: 'env-idle', content: [{ type: 'text', text: 'new work' }], mode: 'followup',
  })
  assert.ok(controller.signals[0] instanceof AbortSignal)
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn: 8 } })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/end', data: { turn: 8, reason: { kind: 'completed' } }, time: Date.now() })
  const delivery = await request(bridge.socketPath, 'GET', '/v1/deliveries/env-idle')
  assert.equal(delivery.body.status, 'done')
  assert.equal(delivery.body.turn, 8)
})

test('a delivery during a running turn queues a followup through compaction and is idempotent', async t => {
  const { bridge, controller, agents } = await bridgeFixture(t)
  agents.set('session-burry', { id: 'session-burry', status: 'running' })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn: 9 } })
  const body = { sessionId: 'session-burry', text: 'owner message', requestId: 'env-running', mode: 'followup' }
  const first = await request(bridge.socketPath, 'POST', '/v1/deliver', body)
  const duplicate = await request(bridge.socketPath, 'POST', '/v1/deliver', body)
  assert.equal(first.body.queued, true)
  assert.equal(first.body.sessionStatus, 'running')
  assert.equal(duplicate.body.accepted, true)
  assert.equal(controller.prompts.length, 1, 'request id must enter DSH only once')

  // A compaction remains inside turn 9. The queued followup must not be
  // consumed until the next turn begins.
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'compaction/start', data: { turn: 9 } })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'compaction/end', data: { turn: 9 } })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/end', data: { turn: 9, reason: { kind: 'completed' } } })
  assert.equal((await request(bridge.socketPath, 'GET', '/v1/deliveries/env-running')).body.status, 'queued')
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn: 10 } })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/end', data: { turn: 10, reason: { kind: 'completed' } } })
  assert.equal((await request(bridge.socketPath, 'GET', '/v1/deliveries/env-running?wait=1s')).body.status, 'done')
})

test('two consecutive fast-failed delivery turns degrade health and a later healthy delivery clears it', async t => {
  const { bridge, agents } = await bridgeFixture(t)
  agents.set('session-burry', { id: 'session-burry', status: 'idle' })
  let now = Date.UTC(2026, 10, 6, 12, 0, 0)
  bridge.now = () => now

  for (const [turn, requestId] of [[20, 'fast-1'], [21, 'fast-2']]) {
    const accepted = await request(bridge.socketPath, 'POST', '/v1/deliver', {
      sessionId: 'session-burry', text: requestId, requestId, mode: 'followup',
    })
    assert.equal(accepted.status, 200)
    bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn }, time: now })
    now += 4_999
    bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/end', data: { turn, reason: { kind: 'error' } }, time: now })
    now += 1
  }
  const degraded = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.deepEqual(degraded.body, {
    ok: false,
    degraded: 'turn-fast-fail',
    sessions: [{ sessionId: 'session-burry', consecutiveFastFailures: 2 }],
    version: '0.1.0',
    dshVersion: 'test',
  })

  await request(bridge.socketPath, 'POST', '/v1/deliver', {
    sessionId: 'session-burry', text: 'healthy', requestId: 'healthy-3', mode: 'followup',
  })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn: 22 }, time: now })
  now += 5_001
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/end', data: { turn: 22, reason: { kind: 'completed' } }, time: now })
  assert.equal((await request(bridge.socketPath, 'GET', '/v1/health')).body.ok, true)
})

test('health reports a persisted sequence that stays behind a running session', async t => {
  const { bridge, agents, setPersistence } = await bridgeFixture(t)
  let now = Date.UTC(2026, 10, 6, 13, 0, 0)
  bridge.now = () => now
  agents.set('session-burry', { id: 'session-burry', status: 'running' })
  setPersistence({ readFrom: async sessionId => ({ meta: { id: sessionId }, events: [{ seq: 1657 }] }) })
  bridge.observeSessionEvent({ id: 'session-burry' }, { type: 'turn/start', data: { turn: 62 }, seq: 1658, time: now })
  now += 5_001

  const health = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.deepEqual(health.body, {
    ok: false,
    degraded: 'persisted-seq-stale',
    sessions: [{ sessionId: 'session-burry', persistedSeqStale: true, observedSeq: 1658, persistedSeq: 1657 }],
    version: '0.1.0',
    dshVersion: 'test',
  })
  const session = await request(bridge.socketPath, 'GET', '/v1/sessions/session-burry')
  assert.equal(session.body.persistedSeqStale, true)

  bridge.observeSessionEvent({ id: 'session-burry' }, {
    type: 'turn/end', data: { turn: 62, reason: { kind: 'completed' } }, seq: 1659, time: now,
  })
  assert.equal((await request(bridge.socketPath, 'GET', '/v1/health')).body.ok, true)
})

test('a stale writer retries public session flush with EACCES backoff and clears after recovery', async t => {
  const { bridge, agents, setPersistence, setSessions } = await bridgeFixture(t)
  let now = Date.UTC(2026, 10, 6, 14, 0, 0)
  bridge.now = () => now
  const live = { id: 'session-burry' }
  let persistedSeq = 1657
  let writable = false
  let flushes = 0
  agents.set('session-burry', { id: 'session-burry', status: 'running' })
  setPersistence({ readFrom: async sessionId => ({ meta: { id: sessionId }, events: [{ seq: persistedSeq }] }) })
  setSessions({
    get: sessionId => sessionId === 'session-burry' ? live : undefined,
    async flush(session) {
      assert.equal(session, live)
      flushes += 1
      if (!writable) {
        const error = new Error('EACCES: permission denied, open /isolated/session.v4.jsonl.zstd')
        error.code = 'EACCES'
        throw error
      }
      persistedSeq = 1658
      return true
    },
  })
  bridge.observeSessionEvent(live, { type: 'turn/start', data: { turn: 62 }, seq: 1658, time: now })
  now += 5_001

  const first = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.equal(first.body.degraded, 'persisted-seq-stale')
  await new Promise(resolve => setImmediate(resolve))
  const failed = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.equal(flushes, 1, 'a failed flush is not retried before one minute')
  assert.match(failed.body.sessions[0].flushError, /EACCES/)

  writable = true // restored permissions
  now += 60_000
  await request(bridge.socketPath, 'GET', '/v1/health')
  await new Promise(resolve => setImmediate(resolve))
  const healed = await request(bridge.socketPath, 'GET', '/v1/health')
  assert.equal(flushes, 2)
  assert.equal(healed.body.ok, true, JSON.stringify(healed.body))
})

test('the bridge rejects attachments and does not replace a live socket', async t => {
  const { bridge } = await bridgeFixture(t)
  const attachments = await request(bridge.socketPath, 'POST', '/v1/deliver', {
    sessionId: 'session-burry', text: 'x', requestId: 'attachments', attachments: [],
  })
  assert.equal(attachments.status, 400)
  assert.equal(attachments.body.error, 'attachments_unsupported')

  const contender = new FractalBotBridge({ ctx: { logger: {} }, controller: { prompt() {}, inspect() {} }, home: bridge.home })
  await assert.rejects(contender.start(), /already (mounted|owns)/)
})

test('stale socket is removed only after its connection probe fails', async t => {
  const { ctx, controller } = fixture()
  const home = await new Promise((resolveHome, rejectHome) => {
    import('node:fs/promises').then(({ mkdtemp, mkdir }) => mkdtemp(join(tmpdir(), 'dsh-fractalbot-stale-')).then(async value => {
      await mkdir(join(value, 'run'), { mode: 0o700 })
      resolveHome(value)
    }, rejectHome), rejectHome)
  })
  const stale = join(home, 'run', 'fractalbot.sock')
  const listener = net.createServer()
  await new Promise((resolveListen, rejectListen) => listener.listen(stale, resolveListen).once('error', rejectListen))
  await new Promise(resolveClose => listener.close(resolveClose))
  const bridge = new FractalBotBridge({ ctx, controller, sessionQuery: { async observeSession() { return { [Symbol.dispose]() {} } } }, home })
  await bridge.start()
  t.after(async () => { await bridge.close() })
  assert.equal((await lstat(stale)).isSocket(), true)
})

test('failed startup clears a stale socket and records an observable runtime failure', async t => {
  const { ctx, controller } = fixture()
  const home = await new Promise((resolveHome, rejectHome) => {
    import('node:fs/promises').then(({ mkdtemp, mkdir }) => mkdtemp(join(tmpdir(), 'dsh-fractalbot-failed-start-')).then(async value => {
      await mkdir(join(value, 'run'), { mode: 0o700 })
      resolveHome(value)
    }, rejectHome), rejectHome)
  })
  const stale = join(home, 'run', 'fractalbot.sock')
  const listener = net.createServer()
  await new Promise((resolveListen, rejectListen) => listener.listen(stale, resolveListen).once('error', rejectListen))
  await new Promise(resolveClose => listener.close(resolveClose))
  const bridge = new FractalBotBridge({ ctx, controller, home })
  await assert.rejects(bridge.start(), /sessionQuery\.observeSession/)
  await assert.rejects(lstat(stale), error => error?.code === 'ENOENT')
  const status = JSON.parse(await readFile(bridge.statusPath, 'utf8'))
  assert.deepEqual({ ok: status.ok, state: status.state }, { ok: false, state: 'failed' })
  assert.match(status.error, /sessionQuery\.observeSession/)
  assert.equal((await stat(bridge.statusPath)).mode & 0o777, 0o600)
})

test('terminal deliveries expire after 24 hours and the in-memory map never exceeds 1000', async t => {
  const { bridge, agents } = await bridgeFixture(t)
  agents.set('session-burry', { id: 'session-burry', status: 'idle' })
  const now = Date.UTC(2026, 10, 6, 12, 0, 0)
  bridge.now = () => now
  bridge.deliveries.set('expired', {
    requestId: 'expired', sessionId: 'session-burry', state: 'done',
    createdAt: new Date(now - 25 * 60 * 60 * 1000).toISOString(),
    completedAt: new Date(now - 24 * 60 * 60 * 1000 - 1).toISOString(),
  })
  for (let i = 0; i < 1000; i++) {
    bridge.deliveries.set(`terminal-${i}`, {
      requestId: `terminal-${i}`, sessionId: 'session-burry', state: 'done',
      completedAt: new Date(now - 1000 + i).toISOString(),
    })
  }
  const accepted = await request(bridge.socketPath, 'POST', '/v1/deliver', {
    sessionId: 'session-burry', text: 'bounded delivery', requestId: 'bounded-new', mode: 'followup',
  })
  assert.equal(accepted.status, 200)
  assert.equal(bridge.deliveries.has('expired'), false)
  assert.equal(bridge.deliveries.has('terminal-0'), false, 'oldest terminal entry is evicted at the capacity cap')
  assert.equal(bridge.deliveries.has('bounded-new'), true)
  assert.equal(bridge.deliveries.size, 1000)

  bridge.deliveries.clear()
  for (let i = 0; i < 1000; i++) {
    bridge.deliveries.set(`active-${i}`, { requestId: `active-${i}`, sessionId: 'session-burry', state: 'queued' })
  }
  const full = await request(bridge.socketPath, 'POST', '/v1/deliver', {
    sessionId: 'session-burry', text: 'must not grow', requestId: 'over-capacity', mode: 'followup',
  })
  assert.equal(full.status, 503)
  assert.equal(full.body.error, 'delivery_capacity')
  assert.equal(bridge.deliveries.size, 1000)
})
