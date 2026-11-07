import http from 'node:http'
import net from 'node:net'
import { randomUUID } from 'node:crypto'
import { lstat, mkdir, chmod, rename, unlink, writeFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { dirname, join, resolve } from 'node:path'

export const name = '@yubing/dsh-fractalbot-bridge'
export const inject = ['sessionController', 'sessionQuery']

const VERSION = '0.1.0'
const MAX_BODY_BYTES = 256 * 1024
const MAX_WAIT_MS = 30_000
const MAX_DELIVERIES = 1000
const TERMINAL_RETENTION_MS = 24 * 60 * 60 * 1000
const CLEANUP_INTERVAL_MS = 60 * 60 * 1000
// A normal in-memory→disk write is deliberately batched by DSH. Do not call
// that short window a failure; this catches a writer that has actually stopped
// advancing while the agent continues to emit events.
const PERSISTENCE_STALE_MS = 5_000
const FAST_FAILURE_MS = 5_000
const FLUSH_RETRY_MIN_MS = 60_000
const FLUSH_RETRY_MAX_MS = 15 * 60_000
const instances = globalThis[Symbol.for('yubing.dsh.fractalbot-bridge.instances')]
  ?? (globalThis[Symbol.for('yubing.dsh.fractalbot-bridge.instances')] = new Map())

class BridgeError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

function hasOwn(value, key) {
  return Object.prototype.hasOwnProperty.call(value, key)
}

function text(value, field) {
  if (typeof value !== 'string' || value.trim() === '') {
    throw new BridgeError(400, 'invalid_request', `${field} is required`)
  }
  return value
}

function socketHome() {
  return resolve(process.env.DSH_HOME || join(homedir(), '.dsh'))
}

function sameFile(left, right) {
  return left.dev === right.dev && left.ino === right.ino
}

async function socketIsLive(path) {
  return await new Promise((resolveProbe, rejectProbe) => {
    const socket = net.createConnection({ path })
    const finish = (value) => {
      socket.removeAllListeners()
      socket.destroy()
      resolveProbe(value)
    }
    socket.once('connect', () => finish(true))
    socket.once('error', error => {
      if (error?.code === 'ENOENT' || error?.code === 'ECONNREFUSED') finish(false)
      else rejectProbe(error)
    })
    socket.setTimeout(750, () => {
      const error = new Error(`timed out probing ${path}`)
      error.code = 'ETIMEDOUT'
      socket.destroy(error)
    })
  })
}

async function readJSON(request) {
  const declared = Number(request.headers['content-length'])
  if (Number.isFinite(declared) && declared > MAX_BODY_BYTES) {
    throw new BridgeError(413, 'body_too_large', `request body exceeds ${MAX_BODY_BYTES} bytes`)
  }
  let size = 0
  const chunks = []
  for await (const chunk of request) {
    size += chunk.length
    if (size > MAX_BODY_BYTES) {
      throw new BridgeError(413, 'body_too_large', `request body exceeds ${MAX_BODY_BYTES} bytes`)
    }
    chunks.push(chunk)
  }
  try {
    const value = JSON.parse(Buffer.concat(chunks).toString('utf8'))
    if (value === null || Array.isArray(value) || typeof value !== 'object') {
      throw new Error('not an object')
    }
    return value
  } catch {
    throw new BridgeError(400, 'invalid_json', 'request body must be a JSON object')
  }
}

function send(response, status, body) {
  const json = JSON.stringify(body)
  response.writeHead(status, {
    'content-type': 'application/json; charset=utf-8',
    'content-length': Buffer.byteLength(json),
    'cache-control': 'no-store',
  })
  response.end(json)
}

function errorBody(error) {
  if (error instanceof BridgeError) {
    return { status: error.status, body: { ok: false, error: error.code, message: error.message } }
  }
  return { status: 500, body: { ok: false, error: 'internal_error', message: 'bridge request failed' } }
}

function completionState(reason) {
  const kind = reason?.kind
  return kind === 'error' || kind === 'aborted' || kind === 'blocked' ? 'failed' : 'done'
}

function statusOf(agent, fallback = 'idle') {
  return agent?.status === 'running' ? 'running' : fallback
}

function eventTime(event, fallback) {
  return Number.isFinite(event?.time) ? event.time : fallback
}

function latestSequence(inspection) {
  if (!Array.isArray(inspection?.events)) return undefined
  for (let index = inspection.events.length - 1; index >= 0; index--) {
    const sequence = inspection.events[index]?.seq
    if (Number.isSafeInteger(sequence) && sequence >= 0) return sequence
  }
  return undefined
}

function errorText(error) {
  return error instanceof Error ? error.message : String(error)
}

/**
 * A host-scoped bridge. It talks only to DSH public host services: the
 * session controller handles resume, correct user-message attribution, and
 * request-id deduplication. Session Query is the public read-only existence
 * check; current DSH Session Controller deliberately has no inspect() API.
 */
export class FractalBotBridge {
  constructor({ ctx, controller, sessionQuery, home = socketHome(), dshVersion = process.versions.electron || 'unknown', now = () => Date.now() }) {
    this.ctx = ctx
    this.controller = controller
    this.sessionQuery = sessionQuery
    this.home = resolve(home)
    this.socketPath = join(this.home, 'run', 'fractalbot.sock')
    this.statusPath = join(this.home, 'run', 'fractalbot-bridge.status.json')
    this.dshVersion = dshVersion
    this.now = now
    this.server = undefined
    this.started = false
    this.ownsSocket = false
    this.connections = new Set()
    this.cleanupTimer = undefined
    this.deliveries = new Map()
    this.statuses = new Map()
    this.lastTurnEndedAt = new Map()
    this.turnDeliveries = new Map()
    this.turnStartedAt = new Map()
    this.fastFailures = new Map()
    this.observedSequences = new Map()
    this.persistence = new Map()
    this.liveSessions = new Map()
    this.flushes = new Map()
    this.waiters = new Set()
  }

  async start() {
    if (this.started) return
    const owner = instances.get(this.socketPath)
    if (owner !== undefined && owner !== this) {
      throw new Error(`a FractalBot bridge is already mounted for ${this.home}`)
    }
    const runDir = dirname(this.socketPath)
    await mkdir(runDir, { recursive: true, mode: 0o700 })
    await chmod(runDir, 0o700)
    try {
      // Clear an old host's node before checking later dependencies. Otherwise
      // a failed cold start leaves a misleading socket that only refuses.
      await this.removeStaleSocket()
      if (!this.controller || typeof this.controller.prompt !== 'function') {
        throw new Error('FractalBot bridge requires DSH sessionController.prompt()')
      }
      if (!this.sessionQuery || typeof this.sessionQuery.observeSession !== 'function') {
        throw new Error('FractalBot bridge requires DSH sessionQuery.observeSession()')
      }
      const server = http.createServer((request, response) => {
        void this.handle(request, response)
      })
      server.on('connection', socket => {
        this.connections.add(socket)
        socket.once('close', () => this.connections.delete(socket))
      })
      server.on('clientError', (_error, socket) => socket.end('HTTP/1.1 400 Bad Request\r\n\r\n'))
      await new Promise((resolveListen, rejectListen) => {
        server.once('error', rejectListen)
        server.listen({ path: this.socketPath, exclusive: true }, () => {
          server.removeListener('error', rejectListen)
          resolveListen()
        })
      })
      try {
        await chmod(this.socketPath, 0o600)
      } catch (error) {
        await new Promise(resolveClose => server.close(resolveClose))
        throw error
      }
      this.server = server
      this.ownsSocket = true
      this.started = true
      instances.set(this.socketPath, this)
      this.cleanupTimer = setInterval(() => this.pruneDeliveries(), CLEANUP_INTERVAL_MS)
      this.cleanupTimer.unref?.()
      await this.writeStatus('listening')
      this.ctx.logger?.info?.(`FractalBot bridge listening on ${this.socketPath}`)
    } catch (error) {
      await this.writeStatus('failed', error)
      throw error
    }
  }

  async writeStatus(state, error) {
    const body = {
      ok: state === 'listening',
      state,
      at: new Date().toISOString(),
      pid: process.pid,
      version: VERSION,
      socketPath: this.socketPath,
      ...(error === undefined ? {} : { error: errorText(error).slice(0, 512) }),
    }
    const temporary = `${this.statusPath}.${process.pid}.${randomUUID()}.tmp`
    try {
      await writeFile(temporary, `${JSON.stringify(body)}\n`, { mode: 0o600 })
      await rename(temporary, this.statusPath)
      await chmod(this.statusPath, 0o600)
    } catch (statusError) {
      try { await unlink(temporary) } catch {}
      this.ctx.logger?.warn?.(`FractalBot bridge could not write runtime status: ${errorText(statusError)}`)
    }
  }

  async removeStaleSocket() {
    let before
    try {
      before = await lstat(this.socketPath)
    } catch (error) {
      if (error?.code === 'ENOENT') return
      throw error
    }
    if (!before.isSocket()) {
      throw new Error(`refusing to replace non-socket bridge path ${this.socketPath}`)
    }
    if (await socketIsLive(this.socketPath)) {
      throw new Error(`a live FractalBot bridge already owns ${this.socketPath}`)
    }
    const after = await lstat(this.socketPath)
    if (!after.isSocket() || !sameFile(before, after)) {
      throw new Error(`bridge socket changed while checking ${this.socketPath}`)
    }
    await unlink(this.socketPath)
  }

  async close() {
    const server = this.server
    this.server = undefined
    this.started = false
    if (this.cleanupTimer !== undefined) clearInterval(this.cleanupTimer)
    this.cleanupTimer = undefined
    if (instances.get(this.socketPath) === this) instances.delete(this.socketPath)
    if (server !== undefined) {
      // A waiting /deliveries request must not delay DSH shutdown for its
      // long-poll timeout. These are local bridge clients, so terminating
      // them is safe and lets the plugin relinquish its socket promptly.
      for (const socket of this.connections) socket.destroy()
      await new Promise(resolveClose => server.close(resolveClose))
    }
    if (!this.ownsSocket) return
    this.ownsSocket = false
    try {
      const current = await lstat(this.socketPath)
      if (current.isSocket()) await unlink(this.socketPath)
    } catch (error) {
      if (error?.code !== 'ENOENT') throw error
    }
    await this.writeStatus('stopped')
  }

  observeAgentStatus(agent, status) {
    if (!agent?.id || (status !== 'idle' && status !== 'running')) return
    this.statuses.set(agent.id, status)
    this.publish()
  }

  observeSessionEvent(session, event) {
    const sessionId = session?.id
    if (!sessionId || !event || typeof event.type !== 'string') return
    this.liveSessions.set(sessionId, session)
    if (Number.isSafeInteger(event.seq) && event.seq >= 0) {
      this.observedSequences.set(sessionId, { seq: event.seq, observedAt: this.now() })
    }
    if (event.type === 'turn/start') {
      this.statuses.set(sessionId, 'running')
      const ids = []
      for (const delivery of this.deliveries.values()) {
        if (delivery.sessionId === sessionId && (delivery.state === 'pending' || delivery.state === 'queued')) {
          delivery.state = 'running'
          delivery.sessionStatus = 'running'
          delivery.turn = event.data?.turn
          ids.push(delivery.requestId)
        }
      }
      const key = `${sessionId}:${event.data?.turn}`
      this.turnDeliveries.set(key, ids)
      this.turnStartedAt.set(key, eventTime(event, this.now()))
      this.publish()
      return
    }
    if (event.type === 'turn/end') {
      this.statuses.set(sessionId, 'idle')
      // Sequence divergence is meaningful only while the writer should be
      // keeping up with a running turn. Do not leave an old transient lag as
      // a permanent degraded state once that turn has ended.
      this.persistence.delete(sessionId)
      const endedAt = eventTime(event, this.now())
      this.lastTurnEndedAt.set(sessionId, new Date(endedAt).toISOString())
      const key = `${sessionId}:${event.data?.turn}`
      const requestIds = this.turnDeliveries.get(key) || []
      const state = completionState(event.data?.reason)
      for (const requestId of requestIds) {
        const delivery = this.deliveries.get(requestId)
        if (delivery?.state === 'running') {
          delivery.state = state
          delivery.sessionStatus = 'idle'
          delivery.turn = event.data?.turn
          delivery.completedAt = new Date(endedAt).toISOString()
          if (delivery.state === 'failed') delivery.error = event.data?.reason?.kind || 'turn_failed'
        }
      }
      if (requestIds.length > 0) {
        const startedAt = this.turnStartedAt.get(key)
        const fastFailure = state === 'failed' && startedAt !== undefined && endedAt - startedAt >= 0 && endedAt - startedAt < FAST_FAILURE_MS
        if (fastFailure) {
          const failures = (this.fastFailures.get(sessionId) || 0) + 1
          this.fastFailures.set(sessionId, failures)
          if (failures === 2) this.ctx.logger?.warn?.(`FractalBot bridge detected two consecutive fast-failed delivery turns for ${sessionId}`)
        } else {
          this.fastFailures.delete(sessionId)
        }
      }
      this.turnDeliveries.delete(key)
      this.turnStartedAt.delete(key)
      this.publish()
    }
  }

  async handle(request, response) {
    try {
      const url = new URL(request.url || '/', 'http://unix')
      if (request.method === 'GET' && url.pathname === '/v1/health') {
        send(response, 200, await this.health())
        return
      }
      if (request.method === 'POST' && url.pathname === '/v1/deliver') {
        send(response, 200, await this.deliver(await readJSON(request)))
        return
      }
      const cancelMatch = request.method === 'POST' && /^\/v1\/sessions\/([^/]+)\/cancel$/.exec(url.pathname)
      if (cancelMatch) {
        send(response, 200, this.cancel(decodeURIComponent(cancelMatch[1])))
        return
      }
      if (request.method === 'GET' && url.pathname.startsWith('/v1/sessions/')) {
        const sessionId = decodeURIComponent(url.pathname.slice('/v1/sessions/'.length))
        send(response, 200, await this.session(sessionId))
        return
      }
      if (request.method === 'GET' && url.pathname.startsWith('/v1/deliveries/')) {
        const requestId = decodeURIComponent(url.pathname.slice('/v1/deliveries/'.length))
        send(response, 200, await this.delivery(requestId, url.searchParams.get('wait')))
        return
      }
      throw new BridgeError(404, 'not_found', 'bridge route not found')
    } catch (error) {
      const output = errorBody(error)
      this.ctx.logger?.warn?.(`FractalBot bridge request failed: ${error instanceof Error ? error.message : 'unknown error'}`)
      send(response, output.status, output.body)
    }
  }

  cancel(sessionId) {
    text(sessionId, 'sessionId')
    if (!this.controller || typeof this.controller.cancel !== 'function') {
      throw new BridgeError(503, 'cancel_unavailable', 'DSH session cancellation is temporarily unavailable')
    }
    try {
      const result = this.controller.cancel({ sessionId })
      if (result?.accepted !== true) throw new Error('DSH did not accept cancellation')
      return { accepted: true }
    } catch (error) {
      if (error?.code === 'session/not-found' || /not found/i.test(String(error?.message))) {
        throw new BridgeError(404, 'session_not_found', 'target session does not exist')
      }
      throw new BridgeError(503, 'cancel_unavailable', 'DSH session cancellation is temporarily unavailable')
    }
  }

  async session(sessionId) {
    text(sessionId, 'sessionId')
    let observation
    try {
      observation = await this.sessionQuery.observeSession(sessionId, { projectionMode: 'none' })
    } catch (error) {
      if (error?.code === 'SESSION_QUERY_SESSION_NOT_FOUND' || error?.code === 'session/not-found' || /not found/i.test(String(error?.message))) {
        return { exists: false, live: false, status: 'idle' }
      }
      throw new BridgeError(503, 'session_unavailable', 'session state is temporarily unavailable')
    } finally {
      if (typeof observation?.[Symbol.asyncDispose] === 'function') await observation[Symbol.asyncDispose]()
      else observation?.[Symbol.dispose]?.()
    }
    // Cordis exposes injected services through ctx.get(); desktop also
    // supplies ctx.agents. Prefer the public lookup so this host plugin works
    // in a minimal headless composition as well as the desktop host.
    const registry = this.ctx.get?.('agents') ?? this.ctx.agents
    const agent = registry?.get?.(sessionId)
    const status = statusOf(agent, this.statuses.get(sessionId) || 'idle')
    this.statuses.set(sessionId, status)
    await this.observePersistence(sessionId, status)
    const persistence = this.persistence.get(sessionId)
    return {
      exists: true,
      live: agent !== undefined,
      status,
      ...(this.lastTurnEndedAt.has(sessionId) ? { lastTurnEndedAt: this.lastTurnEndedAt.get(sessionId) } : {}),
      ...(persistence?.stale ? {
        persistedSeqStale: true,
        observedSeq: persistence.observedSeq,
        persistedSeq: persistence.persistedSeq,
      } : {}),
    }
  }

  async observePersistence(sessionId, status) {
    const observed = this.observedSequences.get(sessionId)
    // Session Query only proves existence. readFrom() is the public
    // persistence service's detached physical-log read and remains
    // non-mutating, which is required to detect a stopped writer.
    const persistence = this.ctx.get?.('sessionPersistence') ?? this.ctx.sessionPersistence
    if (observed === undefined || typeof persistence?.readFrom !== 'function') return
    const abort = new AbortController()
    const timeout = setTimeout(() => abort.abort(), 1_000)
    timeout.unref?.()
    let persisted
    try {
      persisted = await persistence.readFrom(sessionId, 0, abort.signal)
    } catch {
      // A transient persistence read must not itself mark DSH unhealthy.
      return
    } finally {
      clearTimeout(timeout)
    }
    const persistedSeq = latestSequence(persisted)
    if (persistedSeq === undefined) return
    const stale = status === 'running'
      && persistedSeq < observed.seq
      && this.now() - observed.observedAt >= PERSISTENCE_STALE_MS
    this.persistence.set(sessionId, { observedSeq: observed.seq, persistedSeq, stale })
    if (stale) this.maybeFlush(sessionId)
  }

  maybeFlush(sessionId) {
    const now = this.now()
    const state = this.flushes.get(sessionId) ?? { failures: 0, nextAt: 0, running: false }
    if (state.running || now < state.nextAt) return
    const sessions = this.ctx.get?.('sessions') ?? this.ctx.sessions
    const session = sessions?.get?.(sessionId) ?? this.liveSessions.get(sessionId)
    if (typeof sessions?.flush !== 'function' || session === undefined) return

    state.running = true
    // Set the floor before dispatching work: even a fast rejection may not
    // generate another write attempt for at least one minute.
    state.nextAt = now + FLUSH_RETRY_MIN_MS
    this.flushes.set(sessionId, state)
    void Promise.resolve().then(async () => {
      try {
        await sessions.flush(session)
        state.failures = 0
        state.lastError = undefined
        this.ctx.logger?.info?.(`FractalBot bridge flushed stale session ${sessionId}`)
        // A successful flush is only a repair once the physical read catches
        // up; observePersistence clears the stale flag when that is true.
        await this.observePersistence(sessionId, this.statuses.get(sessionId) || 'idle')
      } catch (error) {
        state.failures += 1
        state.lastError = errorText(error)
        const backoff = Math.min(FLUSH_RETRY_MIN_MS * 2 ** Math.max(0, state.failures - 1), FLUSH_RETRY_MAX_MS)
        state.nextAt = this.now() + backoff
        this.ctx.logger?.warn?.(`FractalBot bridge flush failed for ${sessionId}: ${state.lastError}`)
      } finally {
        state.running = false
        this.publish()
      }
    })
  }

  forgetSession(session) {
    const sessionId = session?.id
    if (!sessionId) return
    this.liveSessions.delete(sessionId)
  }

  async health() {
    // Refresh active sessions here so a caller does not need to poll each
    // session endpoint separately. session() compares the live event stream
    // with the persistence service's physical read-only log.
    const running = [...this.observedSequences.keys()]
      .filter(sessionId => this.statuses.get(sessionId) === 'running')
    await Promise.all(running.map(async sessionId => {
      try { await this.session(sessionId) } catch {}
    }))

    const sessions = []
    for (const [sessionId, failures] of this.fastFailures) {
      if (failures >= 2) sessions.push({ sessionId, consecutiveFastFailures: failures })
    }
    for (const [sessionId, persistence] of this.persistence) {
      if (!persistence.stale) continue
      const flush = this.flushes.get(sessionId)
      const current = sessions.find(session => session.sessionId === sessionId)
      if (current !== undefined) {
        current.persistedSeqStale = true
        current.observedSeq = persistence.observedSeq
        current.persistedSeq = persistence.persistedSeq
        if (flush?.lastError !== undefined) current.flushError = flush.lastError
      } else {
        sessions.push({
          sessionId, persistedSeqStale: true, observedSeq: persistence.observedSeq, persistedSeq: persistence.persistedSeq,
          ...(flush?.lastError === undefined ? {} : { flushError: flush.lastError }),
        })
      }
    }
    const fastFailure = sessions.some(session => session.consecutiveFastFailures !== undefined)
    const stale = sessions.some(session => session.persistedSeqStale === true)
    if (fastFailure || stale) {
      return {
        ok: false,
        degraded: fastFailure ? 'turn-fast-fail' : 'persisted-seq-stale',
        sessions,
        version: VERSION,
        dshVersion: this.dshVersion,
      }
    }
    return { ok: true, version: VERSION, dshVersion: this.dshVersion }
  }

  async deliver(input) {
    if (hasOwn(input, 'attachments') || hasOwn(input, 'content')) {
      throw new BridgeError(400, 'attachments_unsupported', 'FractalBot bridge accepts text only')
    }
    const sessionId = text(input.sessionId, 'sessionId')
    const prompt = text(input.text, 'text')
    const requestId = text(input.requestId, 'requestId')
    const mode = input.mode === undefined ? 'followup' : input.mode
    if (mode !== 'followup' && mode !== 'steer') {
      throw new BridgeError(400, 'invalid_mode', 'mode must be followup or steer')
    }
    this.pruneDeliveries()
    const existing = this.deliveries.get(requestId)
    if (existing !== undefined) {
      if (existing.sessionId !== sessionId || existing.text !== prompt || existing.mode !== mode) {
        throw new BridgeError(409, 'request_id_conflict', 'requestId was already used for another delivery')
      }
      return this.accepted(existing)
    }
    if (this.deliveries.size >= MAX_DELIVERIES) {
      throw new BridgeError(503, 'delivery_capacity', 'too many active bridge deliveries')
    }
    const before = await this.session(sessionId)
    if (!before.exists) throw new BridgeError(404, 'session_not_found', 'target session does not exist')
    const delivery = {
      requestId, sessionId, text: prompt, mode,
      state: before.status === 'running' ? 'queued' : 'pending',
      sessionStatus: before.status,
      createdAt: new Date().toISOString(),
    }
    this.deliveries.set(requestId, delivery)
    this.publish()
    try {
      // SessionController.prompt is DSH's public host API. It resumes cold
      // sessions, writes a valid normal user message, and deduplicates rpcId.
      await this.controller.prompt({
        sessionId,
        requestId,
        content: [{ type: 'text', text: prompt }],
        mode,
      }, new AbortController().signal)
    } catch (error) {
      delivery.state = 'failed'
      delivery.error = 'prompt_rejected'
      delivery.completedAt = new Date().toISOString()
      this.publish()
      throw new BridgeError(409, 'prompt_rejected', 'DSH did not accept the delivery')
    }
    const after = await this.session(sessionId)
    delivery.sessionStatus = after.status
    if (delivery.state === 'pending' && after.status === 'running') delivery.state = 'queued'
    this.publish()
    return this.accepted(delivery)
  }

  accepted(delivery) {
    return {
      accepted: true,
      queued: delivery.state === 'queued' || delivery.state === 'pending' || delivery.state === 'running',
      sessionStatus: delivery.sessionStatus || this.statuses.get(delivery.sessionId) || 'idle',
      delivery: this.deliveryBody(delivery),
    }
  }

  async delivery(requestId, wait) {
    text(requestId, 'requestId')
    this.pruneDeliveries()
    const initial = this.deliveries.get(requestId)
    if (initial === undefined) throw new BridgeError(404, 'delivery_not_found', 'delivery requestId is unknown')
    const timeout = waitDuration(wait)
    if (timeout > 0 && !terminal(initial.state)) {
      await this.waitForChange(initial.version || 0, timeout)
    }
    return this.deliveryBody(this.deliveries.get(requestId))
  }

  deliveryBody(delivery) {
    return {
      requestId: delivery.requestId,
      sessionId: delivery.sessionId,
      status: delivery.state,
      ...(delivery.turn === undefined ? {} : { turn: delivery.turn }),
      ...(delivery.completedAt === undefined ? {} : { completedAt: delivery.completedAt }),
      ...(delivery.error === undefined ? {} : { error: delivery.error }),
    }
  }

  waitForChange(version, timeout) {
    return new Promise(resolveWait => {
      const waiter = () => {
        clearTimeout(timer)
        this.waiters.delete(waiter)
        resolveWait()
      }
      const timer = setTimeout(waiter, timeout)
      this.waiters.add(waiter)
      if (this.version > version) waiter()
    })
  }

  publish() {
    this.version = (this.version || 0) + 1
    for (const delivery of this.deliveries.values()) delivery.version = this.version
    for (const waiter of [...this.waiters]) waiter()
  }

  // Completed delivery records retain their requestId only long enough for
  // idempotent retries and heartbeat polling. Never evict queued/running
  // work; when all 1000 slots are active, reject the new delivery so the
  // caller can notify its sender rather than silently forgetting it.
  pruneDeliveries() {
    const cutoff = this.now() - TERMINAL_RETENTION_MS
    let removed = false
    for (const [requestId, delivery] of this.deliveries) {
      if (terminal(delivery.state) && terminalAt(delivery) <= cutoff) {
        this.deliveries.delete(requestId)
        removed = true
      }
    }
    if (this.deliveries.size >= MAX_DELIVERIES) {
      const completed = [...this.deliveries]
        .filter(([, delivery]) => terminal(delivery.state))
        .sort(([, left], [, right]) => terminalAt(left) - terminalAt(right))
      for (const [requestId] of completed) {
        if (this.deliveries.size < MAX_DELIVERIES) break
        this.deliveries.delete(requestId)
        removed = true
      }
    }
    if (removed) this.publish()
    return this.deliveries.size < MAX_DELIVERIES
  }
}

function terminal(state) {
  return state === 'done' || state === 'failed'
}

function terminalAt(delivery) {
  const at = Date.parse(delivery.completedAt || delivery.createdAt || '')
  return Number.isFinite(at) ? at : Number.NEGATIVE_INFINITY
}

function waitDuration(raw) {
  if (!raw) return 0
  const match = /^(\d+)(?:s)?$/.exec(raw)
  if (!match) throw new BridgeError(400, 'invalid_wait', 'wait must be seconds up to 30s')
  return Math.min(Number(match[1]) * 1000, MAX_WAIT_MS)
}

export function apply(ctx) {
  const bridge = new FractalBotBridge({
    ctx,
    controller: ctx.get('sessionController'),
    sessionQuery: ctx.get('sessionQuery'),
  })
  const stopSessionEvents = ctx.on('session/event', (session, event) => bridge.observeSessionEvent(session, event))
  const stopSessionDisposed = ctx.on('session/disposed', session => bridge.forgetSession(session))
  const stopAgentStatus = ctx.on('agent/status', ({ agent, status }) => bridge.observeAgentStatus(agent, status))
  return ctx.effect(async () => {
    await bridge.start()
    return async () => {
      stopSessionEvents?.()
      stopSessionDisposed?.()
      stopAgentStatus?.()
      await bridge.close()
    }
  }, 'FractalBot Unix-socket bridge')
}

// Make test fakes able to use the same input shape without reaching internals.
export function newRequestID() {
  return randomUUID()
}
