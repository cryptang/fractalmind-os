# Configuration (version 2)

FractalBot's configuration has four concepts:

| Concept | Section | Answers |
| --- | --- | --- |
| Channel | `channels.<type>.<name>` | How to reach a chat platform: credentials, allowlists, polling |
| Agent | `agents.<name>` | Who receives: a workspace, one runtime, the channels it is bound to |
| Runtime | `runtimes` | How to deliver: tuning for Claude Desktop, Codex App, DeepSeek Harness and agent-manager |
| Schedule | `schedules.jobs.<id>` | When to wake an agent, and with what prompt |

The file holds no secret values and no runtime data paths. Secrets are `secret:<name>` references resolved on each machine. Inboxes, deduplication records, polling offsets, approval state, schedule state and the optional outbox live under `dataDir` at fixed paths.

Version 1 files are not loaded. `fractalbot config check` names the version 2 replacement for each version 1 field it finds (see [Rewriting a version 1 file](#rewriting-a-version-1-file)).

## Example

```yaml
version: 2
dataDir: ~/.fractalbot          # inboxes, dedupe, polling offsets, schedule state
timezone: Asia/Shanghai

# ── Channels: how to reach each chat platform ───────────────
channels:
  feishu:
    xiaoyi:
      appId: cli_xxx
      appSecret: secret:feishu-xiaoyi
      allowedUsers: [ou_xxx]
    burry:
      appId: cli_yyy
      appSecret: secret:feishu-burry

  # Shared by the three agents: messages that name no one go to xiaoyi.
  telegram:
    main:
      botToken: secret:telegram-main
      allowedUsers: [5088760910]
      default: xiaoyi
      chats: {"-100123456789": burry}   # this group always goes to burry
  imessage:
    main:
      recipient: "+8600000000000"
      default: xiaoyi

# ── Agents: who receives messages and schedules ─────────────
agents:
  xiaoyi:                       # a Claude Desktop session (its start hook runs `fractalbot relay`)
    workspace: ~/xiaoyi-clawd
    runtime: claudeDesktop
    channels: [feishu.xiaoyi, telegram.main, imessage.main]

  burry:                        # a pinned Codex App thread
    workspace: ~/burry-claw
    runtime: codexApp
    session: 01a15696-d74e-7740-825f-911aee042f56
    channels: [feishu.burry, telegram.main, imessage.main]

  builder:                      # a tmux agent run by agent-manager
    workspace: ~/workspace/builder
    runtime: agentManager
    channels: [telegram.main, imessage.main]

# ── Schedules: when to wake which agent ─────────────────────
schedules:
  maxConcurrent: 3
  jobs:
    xiaoyi-heartbeat:
      agent: xiaoyi
      cron: "11 * * * *"
      backoff: {idle: "11 */3 * * *", deep-idle: "11 9 * * *"}
      resetOnInbound: true      # a message to xiaoyi restores hourly runs
      prompt: Read HEARTBEAT.md and follow it.

    burry-btc-risk-radar:
      agent: burry
      cron: "5 */2 * * *"
      promptFile: tasks/schedules/btc-risk-radar.md   # read on every run
```

## Top level

| Field | Default | Notes |
| --- | --- | --- |
| `version` | required | Must be `2`. |
| `dataDir` | per OS, see below | Absolute path or `~`. |
| `timezone` | system time zone | Default for schedules. Use an IANA name. |
| `gateway.bind`, `gateway.port` | `127.0.0.1`, `18789` | `gateway.allowedOrigins` limits WebSocket origins. |
| `inbound.ackEnabled`, `inbound.ackMessage` | `true`, `处理中…` | The acknowledgment sent before a message is delivered. |
| `secrets` | `store: auto` | Where this machine keeps secret values. See [Secrets](#secrets). |

## Channels

A configured instance is enabled. Each instance is referenced as `type.name`. Feishu supports several applications. Telegram, Slack, Discord, iMessage and demail have one instance each for now, which several agents can share.

| Type | Fields |
| --- | --- |
| `feishu` | `appId`, `appSecret` (secret), `domain` (`feishu` or `lark`), `allowedUsers` |
| `telegram` | `botToken` (secret), `allowedUsers`, `allowedChats`, `adminId`, `mode` (`polling` or `webhook`), `pollingTimeoutSeconds`, `pollingLimit`, `webhook` (`listenAddr`, `publicUrl`, `path`, `secretToken` (secret), `registerOnStart`, `deleteOnStop`) |
| `imessage` | `recipient`, `service`, `pollIntervalSeconds`, `pollLimit`, `databasePath`. macOS only. |
| `slack` | `botToken`, `appToken` (secrets), `allowedUsers`, `allowedChannels` |
| `discord` | `token` (secret), `allowedUsers` |
| `demail` | `graphqlUrl`, `packageId`, `address`, `identityKey` (secret), `sponsorAddress`, `gasCoin`, `pollIntervalSeconds`, `allowedSenders`, `peers` |

Every instance also accepts these sharing fields:

- `default`: the agent that receives messages that pick no one. It is required when several agents are bound to the channel.
- `chats`: pins a chat, group or conversation ID to one agent.

Every channel instance must be bound to at least one agent.

### Who receives a message

On a channel bound to one agent, that agent receives every message. On a shared channel, the receiver is chosen in this order:

1. **Mention.** `@burry …` at the start of the message, or `/agent burry …` / `/to burry …`. This applies to that one message only.
2. **Pinned chat.** The channel's `chats` entry for the conversation.
3. **`/use`.** After `/use burry`, the conversation goes to burry until `/use` is sent with no name. The choice survives restarts.
4. **Default.** The channel's `default`.

`/who` replies with the current receiver and the agents on the channel. Only agents bound to the channel can be chosen.

When several agents share a channel, an agent replies with `fractalbot message send --agent <name>`. The gateway then prefixes the text with `[name]`.

## Outbound delivery

Replies are sent synchronously. That path is unchanged: the gateway calls the channel and returns when the channel accepts the message.

Proactive notifications can opt into a durable outbox instead. The queue is `<dataDir>/outbox/` (`~/.fractalbot/outbox/` when `dataDir` is `~/.fractalbot`). A background dispatcher delivers due entries in the order they were queued. Enable it per send, or for every send API call:

- `fractalbot message send --async` (with optional `--dedupe-key` and `--urgent`)
- HTTP `POST /api/v1/message/send` fields `async`, `delivery_mode` (`sync` or `outbox`), `dedupe_key`, `urgent`
- MCP `fractalbot_send_message` with the same fields
- `deliveryMode: outbox` in this file, so sends use the queue unless a request sets `delivery_mode: sync`

`dedupe_key` is scoped to the resolved channel identity, recipient, and agent. In particular, a Feishu send resolves its `receiver_id` to its named bot identity (for example `feishu.xiaoyi`) before quiet-hour matching and deduplication, so one bot never suppresses another. A later matching send does not call the channel again while its completed record is retained.

A transient channel error such as HTTP 502 is retried with exponential backoff (`outbox.baseDelay`, capped at `outbox.maxDelay`, default 500ms and 8s). After `outbox.maxAttempts` failures (default 5) the entry is moved to `<dataDir>/outbox/dead/` and `last_error` records why. A permanent error, such as unauthorized, is dead-lettered on the first failure. Entries still pending or claimed when the process stops are loaded again on the next start. This is at-least-once delivery: a process crash after a channel accepts a send but before its `sent` state is persisted can replay it. Corrupt queue records are moved to `<dataDir>/outbox/corrupt/` so healthy entries still recover; completed `sent` records are bounded to 1,000 entries.

`quietHours` holds non-urgent queued notifications until the window ends, then releases them in queue order. A window may name a channel (`telegram` or `telegram.main`), an agent, or both. Empty channel and agent apply to every queued send. `start` and `end` are `HH:MM` in the window's time zone, or the file's `timezone` when the window omits it. A window that passes midnight, such as 22:00–08:00, runs until `end` the next morning. `urgent: true` (or `--urgent`) is sent during the window.

```yaml
deliveryMode: sync          # sync (default) or outbox
outbox:
  maxAttempts: 5
  baseDelay: 500ms
  maxDelay: 8s
quietHours:
  - channel: telegram.main
    agent: xiaoyi
    timezone: Asia/Shanghai
    start: "22:00"
    end: "08:00"
```

## Agents

| Field | Notes |
| --- | --- |
| `workspace` | Required, and must exist. `promptFile` paths and `fractalbot relay` are resolved against it. |
| `runtime` | `claudeDesktop`, `codexApp`, `deepseekHarness`, `antigravity`, `geminiApp` or `agentManager`. |
| `channels` | Channel instances as `type.name`. An agent with no channels only runs schedules. |
| `session` | `codexApp`: the Codex thread ID (required). `deepseekHarness`: the DSH session ID (`session-<UUID>`, required). `antigravity`: the Antigravity conversation ID (required). `geminiApp`: the Gemini App conversation ID (`c_<hex>`, required). `agentManager`: the agent-manager agent (default `main`). `claudeDesktop`: none. |

An agent has one runtime. To send one workspace's messages to one runtime and its schedules to another, configure two agents with the same workspace (for example `xiaoyi` with `runtime: codexApp` and channels, and `xiaoyi-desktop` with `runtime: claudeDesktop` and only schedules).

## Runtimes

| Runtime | How it delivers | Tuning (`runtimes.<name>`) |
| --- | --- | --- |
| `inbox` | Common behavior for Durable Inbox relays. | `batchWindowMs` (default 250; `0` disables batching), `maxBatchSize` (default 8). |
| `claudeDesktop` | Writes the agent's inbox `<dataDir>/inbox/<agent>/`. `fractalbot relay`, started inside the agent's Claude Desktop session, moves each envelope into that session. | `deliveryTimeoutSeconds` |
| `codexApp` | Runs `codex queue --thread <session>` in the workspace. Codex's own queue holds the message until the thread is free. | `codex` (executable, default `codex` on PATH), `deliveryTimeoutSeconds` |
| `antigravity` | Writes the agent's inbox `<dataDir>/inbox/<agent>/`. `fractalbot relay`, started as an Antigravity sidecar, forwards each envelope to `<session>` with `agentapi send-message`. | `agentapi` (executable, default `agentapi` on PATH), `deliveryTimeoutSeconds` |
| `geminiApp` | macOS only. Writes the agent's inbox `<dataDir>/inbox/<agent>/`. `fractalbot relay` delivers each envelope to the pinned Gemini macOS App conversation via macOS Accessibility (`AXUIElement`) without activating the window or touching the clipboard. | `bundleId` (default `com.google.GeminiMacOS`), `deliveryTimeoutSeconds`, `embeddedRelay` (default `false`) |
| `deepseekHarness` | Uses the DSH host bridge to resume the configured session and queue a valid user followup. A followup arriving during generation or compaction waits for the next turn. It has no durable queue while DSH is closed. | `bridgeSocket` (preferred private Unix socket), optional `cdpEndpoint` compatibility fallback, `targetSelector`, `deliveryTimeoutSeconds`, `completionTimeoutSeconds` (45 minutes by default after bridge acceptance) |
| `agentManager` | Runs the workspace's agent-manager `assign <session>`. | `script` (default `.claude/skills/agent-manager/scripts/main.py`), `assignTimeoutSeconds`, `startIfMissing` |

The inbox format is specified in [inbox-protocol.md](inbox-protocol.md).

To use `deepseekHarness`, install and mount
[`dsh-fractalbot-bridge`](../integrations/dsh-fractalbot-bridge/INSTALL.md) in
the DSH profile, then configure its private Unix socket:

```yaml
runtimes:
  deepseekHarness:
    bridgeSocket: ~/.dsh/run/fractalbot.sock
```

No `--remote-debugging-port` is required. The bridge uses the public DSH
session-controller API, so it can resume a non-visible session and enqueue a
followup while the current turn is generating or compacting. Set
`cdpEndpoint` only if you intentionally retain the old loopback-CDP fallback;
FractalBot selects it only after the bridge socket is unavailable. Each Harness
agent still needs its stable DSH session ID (`session-<UUID>`). An inbound
bridge-backed delivery returns as soon as DSH accepts it, then FractalBot
watches its terminal DSH turn in the background (up to
`completionTimeoutSeconds`). This keeps one long generation or compaction from
blocking the gateway; a terminal failure is still reported to the original
sender. Scheduled `mode: heartbeatRun` deliveries wait synchronously for that
same terminal outcome.

For example, to limit each delivery to four consecutive messages from one conversation while retaining the default behavior for all other inboxes:

```yaml
runtimes:
  inbox:
    batchWindowMs: 250
    maxBatchSize: 4
```

Set `batchWindowMs: 0` to disable batching. Delivery deduplication remains enabled in every mode: relays keep a bounded owner-only index under each inbox and fall back to its retained `done/` envelopes after restart.

Start the relay from a Claude Desktop session's start hook:

```sh
fractalbot relay              # finds the agent whose workspace is the current directory
fractalbot relay --agent xiaoyi
```

For an `antigravity` agent, run `fractalbot relay --agent <name>` as an [Antigravity sidecar](https://antigravity.google/docs/sidecars.md) so `agentapi` is on `PATH`:

```json
// ~/.gemini/config/sidecars/fractalbot-relay/sidecar.json
{
  "display_name": "FractalBot Relay",
  "description": "Delivers queued FractalBot inbox envelopes to an Antigravity conversation.",
  "command": "/path/to/fractalbot",
  "args": ["relay", "--agent", "burry"],
  "restart_policy": "always"
}
```

Enable the sidecar under `sidecars` in `~/.gemini/config/config.json`:

```json
{
  "sidecars": {
    "fractalbot-relay": {
      "enabled": true
    }
  }
}
```

For a `geminiApp` agent (macOS only):

1. Grant **System Settings → Privacy & Security → Accessibility** to the `fractalbot` executable (or the terminal / launchd host running `fractalbot relay`).
2. Pin a conversation in Gemini.app and set `session` to its `c_<hex>` conversation ID (matching the sidebar Accessibility identifier `sidebar.conversation.c_<hex>` or `c_` prefixed to the ID in the Gemini web URL `gemini.google.com/app/<hex>`).
3. Either run the relay while Gemini.app has an open window:

```sh
fractalbot relay --agent gemini
```

   Or let the long-running gateway own one relay for every `geminiApp` agent:

```yaml
runtimes:
  geminiApp:
    embeddedRelay: true # default false
```

   `embeddedRelay` keeps the relay in the gateway process, so it inherits the
   gateway/launchd host's Accessibility permission and stops cleanly with the
   gateway. The standalone `fractalbot relay --agent <name>` form remains
   available when this setting is false.

The relay switches to the pinned conversation in the background, waits while Gemini is generating a response (`stop_button` active) or while the composer contains an unsent draft, writes the prompt directly via `AXValue`, presses `send_button`, and verifies submission before archiving the envelope to `done/`.

Because Gemini.app's `run_command` sandbox blocks loopback TCP (`127.0.0.1:18789`), register FractalBot's built-in stdio MCP server in Gemini.app's **Customize → Local MCP Servers** so the agent can send outbound replies without relaxing its shell sandbox:

- **Command**: `/path/to/fractalbot`
- **Args**: `mcp` (or `--config /path/to/config.yaml mcp`)

This exposes `fractalbot_send_message` and `fractalbot_gateway_health` over standard MCP JSON-RPC 2.0 stdio.

## Schedules

| Field | Notes |
| --- | --- |
| `agent` | Required. The runtime and destination follow from the agent. |
| `cron` | Five-field cron in `timezone`. |
| `prompt` / `promptFile` | Exactly one. `promptFile` is relative to the agent's workspace and is read on every run. |
| `backoff` | Lower-frequency levels the agent may switch to with `fractalbot heartbeat cron set`. |
| `resetOnInbound` | A message to this job's agent restores `cron`. Other agents' messages do not. |
| `mode: heartbeatRun` | `agentManager` and bridge-backed `deepseekHarness` agents. Waits for the runtime's terminal outcome. |
| `timezone`, `timeoutSeconds` | Optional overrides. |

The gateway appends to every scheduled prompt the commands for reporting an outcome and, when `backoff` is set, for changing the frequency. See [heartbeat.md](heartbeat.md).

## Secrets

Secret fields only accept `secret:<name>`; a plaintext value fails validation. The name uses lower-case letters, digits and hyphens. Each machine decides where values live:

```yaml
secrets:
  store: auto           # auto | os | file | env | command
  namespace: fractalbot # service name in the OS credential store
  command: [op, read]   # store: command; the secret name is appended
  overrides:
    telegram-main:
      command: [op, read, "op://Private/FractalBot Telegram/token"]
```

| Store | Where |
| --- | --- |
| `os` | macOS keychain, Windows Credential Manager or Linux Secret Service. Service is `namespace`, account is the secret name. |
| `file` | `<dataDir>/secrets/<name>`. The directory must be `0700` and the file `0600`, owned by you. |
| `env` | `FRACTALBOT_SECRET_<NAME>` (upper case, hyphens become underscores). Read only. |
| `command` | An external password manager. It runs without a shell and has 5 seconds. The first output line is the value; error output is never recorded. |

`auto` picks a store as follows:

- `env` in containers;
- `file` on Linux without a session bus;
- `os` everywhere else.

Commands:

```sh
fractalbot secret set feishu-xiaoyi    # reads the value from stdin (hidden on a terminal)
fractalbot secret list                 # name, store, set or missing, which channels use it
fractalbot secret check                # exits 1 if any is missing
fractalbot secret rm feishu-xiaoyi
```

The gateway resolves secrets at startup and keeps them only in memory.

- **Logs and errors are masked.** Every resolved value, and known token shapes such as Telegram bot tokens, are masked in logs and API errors.
- **A missing secret stops only its channel.** That channel stays stopped and `/status` gives the reason; the other channels still run.

## Data directory

| OS | Configuration file | `dataDir` default |
| --- | --- | --- |
| macOS | `~/.config/fractalbot/config.yaml` | `~/Library/Application Support/FractalBot` |
| Linux | `$XDG_CONFIG_HOME/fractalbot/config.yaml` | `$XDG_STATE_HOME/fractalbot` |
| Windows | `%APPDATA%\FractalBot\config.yaml` | `%LOCALAPPDATA%\FractalBot` |

```
<dataDir>/
├── inbox/<agent>/                  claudeDesktop, antigravity and geminiApp agents' inboxes
├── approvals/<approval_id>.json       pending and resolved human approvals (owner-only)
├── state/channels/<type>-<name>.json  deduplication, polling offset or cursor
├── state/selections.json           /use choices
├── state/schedules.json            schedule state and reported outcomes
├── outbox/                         durable notification queue
│   └── dead/                       entries that will not be retried
└── secrets/                        the file store
```

## Follow-up timers

`fractalbot followup schedule` and the corresponding MCP tools persist
one-shot timers in `<dataDir>/timers/`. A `dedupe_key` is scoped to its agent:
the same key can be used independently by different agents. Cancelling by key
therefore requires the agent name.

Follow-up delivery is **at-least-once**, not exactly-once. If the gateway
crashes after a runtime accepts a timer but before the timer is recorded as
done, it replays the delivery after restart. Inbox runtimes coalesce a pending
envelope by timer ID; direct runtimes can observe the retry and should treat a
timer ID as idempotent.

## Human approvals

`fractalbot approval request --agent <name> --channel feishu|telegram --chat-id <id> --summary <text>` sends an Approve/Reject card. The request is persisted in `<dataDir>/approvals/`; a button decision is recorded once and atomically written as a structured result event to that agent's durable inbox. The gateway only routes the human decision—it does not execute the proposed action. `fractalbot_request_approval` exposes the same request through the local stdio MCP server.

## Checking

```sh
fractalbot config check
```

`config check` validates the file and checks this machine. It then prints:

- where each channel goes;
- each agent's runtime, inbox or thread, and schedules;
- whether each secret is set (never the value);
- the state files.

It exits 1 on any problem. It checks that:

- every channel reaches an agent;
- shared channels have a valid `default`;
- workspaces and prompt files exist;
- cron expressions and time zones parse;
- the channels and runtimes work on this OS (iMessage and `geminiApp` need macOS; `claudeDesktop`, `codexApp` and `deepseekHarness` need macOS or Windows; `agentManager` needs tmux, so it does not run on Windows outside WSL);
- the `codex` and `tmux` executables exist;
- every secret is set.

## Running as a service

```sh
fractalbot service install   # macOS launchd agent, Linux systemd user unit, Windows logon task
fractalbot service status
fractalbot reload            # restart so the gateway reads the configuration and secrets again
fractalbot service uninstall
```

The service starts this executable with this configuration file. It restarts the gateway when it exits and writes its log to `<dataDir>/logs/fractalbot.log`. The service definition holds no secrets.

On macOS, the Automation permission (iMessage controls Messages and System Events) and Full Disk Access belong to the executable's path. The service resolves symlinks and runs the real file, so upgrade by replacing that file rather than moving the service to a new path. A new path needs the permissions granted again; until then, iMessage fails to start with `AppleEvent timed out (-1712)`.

To rotate a secret:

1. Generate a new value on the platform.
2. Run `fractalbot secret set <name>`, then `fractalbot reload`.
3. Confirm the channel in `/status`, then revoke the old value.

## Rewriting a version 1 file

| Version 1 | Version 2 |
| --- | --- |
| `channels.feishu.bots.<name>` | `channels.feishu.<name>` |
| `channels.*.enabled`, singleton Feishu `appId` | a configured instance is enabled |
| `appSecret`, `botToken`, … in plain text | `secret:<name>`, then `fractalbot secret set <name>` |
| `dedupeFile`, `pollingOffsetFile`, `cursorFile`, `heartbeat.statePath`, `inboxPath`, `claudeDesktopInboxPath` | derived from `dataDir` |
| `agents.router`, global `agents.ohMyCode.workspace` fallback | each channel lists its agents; a channel without one is an error |
| `agents.ohMyCode.targets.<name>` with `receivers` | `agents.<name>` with `channels` |
| target `workspace`, `runtime` | `agents.<name>.workspace`, `runtime` |
| `agentManagerScript`, `assignTimeoutSeconds` | `runtimes.agentManager.script`, `assignTimeoutSeconds` |
| `agents.codexAppCDP` (CDP or inbox relay) and per-workspace `fractalbot-codex-app-route.py` | `runtime: codexApp` with `session: <thread ID>` |
| `agents.claudeDesktop` | `runtime: claudeDesktop` |
| `defaultAgent`, `allowedAgents` | `agents.<name>.session`; a channel reaches the agents bound to it |
| `agents.heartbeat.jobs[]` (`id`, `runtime`, `target`, `agent`, `text`) | `schedules.jobs.<id>` with `agent`, `prompt` or `promptFile` |
| `agentCronProfiles`, `resetCronOnInbound`, `dispatchMode` | `backoff`, `resetOnInbound`, `mode` |
| `demail.identityKeyFile` | `identityKey: secret:<name>` |
| `fractalbot claude-desktop relay --inbox-path …` | `fractalbot relay [--agent name]` |

After rewriting:

1. Move the old inboxes, deduplication files and Telegram offset to their `dataDir` paths.
2. Restart the gateway.
3. Change each Claude Desktop workspace's start hook to `fractalbot relay`.
