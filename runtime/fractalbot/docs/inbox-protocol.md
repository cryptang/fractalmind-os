# Agent inbox protocol (version 1)

An inbox is a directory that holds deliveries for one agent until a consumer moves them into the agent's session. FractalBot writes inboxes for `claudeDesktop` agents. The relay inside each Claude Desktop session consumes them. Any other process may produce or consume an inbox by following these rules. The reference implementation is `pkg/localruntime`.

## Layout

```
<dataDir>/inbox/<agent>/
├── <name>.json        queued envelopes
├── .dedupe.json        bounded, persistent delivered-ID index
├── done/              delivered envelopes, kept for inspection
├── failed/            envelopes the consumer could not read
└── .relay.lock/       present while a consumer holds the inbox
    └── owner.json
```

- Directories are mode `0700`, and files are mode `0600`. Both are owned by the user that runs FractalBot.
- Consumers ignore names that start with `.` and anything that is not a regular `.json` file.

## Envelope file

```json
{
  "version": 1,
  "envelope": {
    "id": "5f0c…",
    "message_id": "om_…",
    "received_at": "2026-10-20T01:11:00.123Z",
    "source": "heartbeat",
    "job_id": "xiaoyi-heartbeat",
    "run_id": "1632…",
    "scheduled_at": "2026-10-20T01:11:00Z",
    "expires_at": "2026-10-21T01:11:00Z",
    "coalesce_key": "heartbeat:xiaoyi-heartbeat",
    "channel": "heartbeat",
    "selected_agent": "xiaoyi-desktop",
    "text": "…"
  },
  "prompt": "the complete text the agent receives"
}
```

- `prompt` is what the consumer delivers. `envelope` is routing context for diagnostics and filtering. Its fields match `localruntime.Envelope`.
- `message_id`, when the channel provides one, is kept separately from FractalBot's generated envelope `id`. Consumers use the generated ID and, when `chat_id` is present, the scoped identity `message:<channel>:<chat_id>:<message_id>` to prevent replay after a restart. A message ID without a chat ID is not used as a cross-conversation dedupe key.
- `thread_ts` and `thread_id` are optional thread/topic identifiers. Consumers use either (preferring `thread_ts`) when separating batching conversations.
- Producers write each file atomically: write a temporary file whose name starts with `.` inside the inbox, then rename it to its final name.
- A file without `version` is version 1. A consumer must refuse a version newer than it understands and move the file to `failed/`.
- Files larger than 4 MiB are invalid.

## Names and ordering

- A message is named `<UTC time as 20060102T150405.000000000Z>-<id>.json`. Consumers deliver in name order, which is arrival order.
- A delivery with a `coalesce_key` is named `heartbeat-<first 12 bytes of SHA-256(key), hex>.json`. A newer wakeup for the same schedule therefore replaces one that is still waiting, rather than queuing behind it.

## Consuming

1. **Take the lock.** Create `.relay.lock` with `mkdir`, then write `owner.json` as `{"pid": <consumer pid>, "socket_path": "<session socket>"}`.
   - The lock is live while that process runs and the socket path is still a socket. If the lock is live, another consumer holds the inbox, so stop.
   - A stale lock may be removed and taken.
   - Producers read the lock to report presence: an agent with a live lock is online.
2. **Skip already delivered identities.** The consumer checks its bounded `.dedupe.json` hot index by `envelope.id` and chat-scoped `message_id`. When the index is first created it is preheated from retained `done/` envelopes. Only after the bounded index has evicted old entries does an index miss fall back to `done/`; a skipped duplicate is retained in `done/` for inspection.
3. **Deliver pending envelopes.**
   - Chat messages from the same agent and `(channel, chat_id, thread_ts-or-thread_id)` within the configured batch window may be delivered together, in timestamp order. The combined prompt retains each message's envelope ID, message ID, user ID and timestamp. Schedules and different conversations are never mixed.
   - After the session accepts a batch, the consumer writes a hidden batch-commit receipt and atomically renames each member into `done/`. A restart completes a committed archive without sending the batch again.
   - Move an unreadable or invalid file into `failed/`.
   - If the session cannot be reached, stop the pass and leave every member of that batch queued.
4. **Release the lock on exit.** Remove `.relay.lock`, but only if `owner.json` still names this process.

The session transport still cannot make a remote session acknowledgement and local file commit one distributed transaction. The batch receipt removes the replay window after a successful local commit; consumers should keep `done/` available as the durable deduplication fallback.
