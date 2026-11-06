# DSH FractalBot bridge

This host plugin gives FractalBot a private, local route to a DeepSeek Harness
session. It does not use CDP or open a TCP listener. The socket is
`$DSH_HOME/run/fractalbot.sock` (`~/.dsh/run/fractalbot.sock` for the desktop
profile), with `0700` on `run/` and `0600` on the socket.

## Install in the desktop DSH profile

From this checkout, link the package into the DSH-local plugin directory. Do
not replace a live plugin directory blindly.

```sh
mkdir -p ~/.dsh/local-plugins
ln -s /absolute/path/to/fractalmind-os/runtime/fractalbot/integrations/dsh-fractalbot-bridge ~/.dsh/local-plugins/dsh-fractalbot-bridge
cd ~/.dsh/profiles/desktop
pnpm add --save 'link:../../local-plugins/dsh-fractalbot-bridge'
```

Add this exact entry to `~/.dsh/profiles/desktop/cordis.patch.yml` (as a new
top-level list item):

```yaml
- insert:
    - id: fractalbot-bridge
      name: '@yubing/dsh-fractalbot-bridge'
      config: {}
```

Restart DeepSeek Harness Desktop. It creates no remote-debugging port. For a
separate headless profile, make the same dependency and patch entry under that
profile; its own `DSH_HOME` gets a separate socket.

## FractalBot configuration

Use the bridge socket as the runtime transport:

```yaml
runtimes:
  deepseekHarness:
    bridgeSocket: ~/.dsh/run/fractalbot.sock
    deliveryTimeoutSeconds: 20
    # Background Assign watcher and synchronous heartbeat run; default 45 min.
    completionTimeoutSeconds: 2700

agents:
  burry:
    workspace: ~/burry-claw
    runtime: deepseekHarness
    session: session-00000000-0000-0000-0000-000000000000
    channels: [feishu.burry]
```

`cdpEndpoint` is optional and retained only as a compatibility fallback. If it
is also configured, FractalBot uses it only after the bridge cannot be reached;
it never opens a debugging port itself. A bridge delivery while a turn is
generating or compacting is queued as a DSH `followup`. For an inbound Assign,
FractalBot acknowledges the sender as soon as the bridge accepts it and watches
the terminal DSH turn in the background, so a long turn cannot block later
messages. A terminal failure still notifies the original sender. Scheduled
`heartbeatRun` deliveries wait synchronously. If the bridge remains unavailable
after bounded exponential backoff, FractalBot tells the sender the message was
not delivered and must be resent.

## Rebuild FractalBot with a recoverable backup

```sh
target="$HOME/.local/bin/fractalbot-multibot"
backup="$target.before-dsh-bridge-$(date +%Y%m%d-%H%M%S)"
if [ -e "$target" ]; then cp -p "$target" "$backup"; fi
(cd /absolute/path/to/fractalmind-os/runtime/fractalbot && go build -o "$target" ./cmd/fractalbot)
```

Keep the printed `backup` path until the bridge has been verified with
`fractalbot config check` and one real inbound message.

## Roll back

1. Remove the `fractalbot-bridge` YAML item above and restart DSH.
2. Run `cd ~/.dsh/profiles/desktop && pnpm remove @yubing/dsh-fractalbot-bridge`.
3. Remove only the bridge symlink: `unlink ~/.dsh/local-plugins/dsh-fractalbot-bridge`.
4. If needed, restore the recorded binary backup with `mv "$backup" "$target"`.

Removing the plugin socket is unnecessary: DSH removes its own socket on
clean shutdown, and a later instance removes a stale socket only after a local
connection probe proves no live owner exists.
