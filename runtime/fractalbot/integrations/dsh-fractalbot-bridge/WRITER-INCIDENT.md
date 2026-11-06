# DSH writer incident reproduction

This note records the isolated reproduction work for the 2026-11-06 stalled
session incident. All commands use a temporary `DSH_HOME`, the loopback fake
Responses server in `test/headless-integration.mjs`, and the real
`ornith-timeout-adapter` provider adapter. They do not open a desktop profile,
an owner session, or a network model endpoint.

```sh
# Normal bridge delivery while another turn is running.
node test/headless-integration.mjs

# Incident-shaped provider response: 12,288 reasoning deltas, no visible text,
# then the terminal max-output condition. It must still make the queued followup.
DSH_LONG_REASONING_DELTAS=12288 DSH_LONG_REASONING_ORDINAL=2 \
  node test/headless-integration.mjs

# Test-only physical append failure. The disposable session artifact is made
# read-only after its seed was persisted; DSH reports its real error.
DSH_FORCE_WRITER_ERROR=1 node test/headless-integration.mjs
```

The long reasoning run and a queued host-plugin `controller.prompt` followup
both persisted and continued to later fake-provider requests. The admission
guard's own regression suite also proves that its temporary `meter.measure`
override is restored after the forced compaction path. None of those three
incident hypotheses reproduced a stalled writer.

The append-fault run does reproduce DSH's exact failure shape in isolation:
`EACCES: permission denied, open .../session.v4.jsonl.zstd`. In the shipped DSH
writer, a failed background `persistContiguous` retains the batch and sets its
`drainPaused` latch; later live events remain buffered until an explicit
`session/flush` retries it. That core failure-latch behavior matches the
incident's frozen durable sequence and continuing fast-error turns. The
original append exception cannot be recovered from the incident log: it was
not persisted or surfaced through the host API.

The bridge mitigation compares observed live event sequence numbers with the
public `sessionPersistence.readFrom()` physical-log read. After five seconds
of a running session advancing beyond that durable sequence it reports
`persistedSeqStale`; two consecutive delivery turns failing in under five
seconds report `turn-fast-fail`. FractalBot treats either as degraded presence,
and waits for every bridge delivery's terminal turn so a failed delivery is
reported to its sender.

## Upstream follow-up

DSH should expose a durable writer-failure state (including the original append
exception and affected session ID) through a public host API, and retry
background writes with bounded backoff instead of leaving `drainPaused` until a
caller happens to flush. Until then, the bridge can detect the physical/logical
sequence divergence but cannot identify the original event payload that caused
the append rejection.
