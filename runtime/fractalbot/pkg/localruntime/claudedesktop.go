package localruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// ClaudeDesktop delivers through the agent's inbox. A relay started inside the
// agent's Claude Desktop session (RunRelay) moves each envelope into that
// session over its messaging socket, so delivery waits durably while the
// session is closed and starts work as soon as it is open.
type ClaudeDesktop struct{}

func (ClaudeDesktop) Name() string { return "claudeDesktop" }

func (ClaudeDesktop) Capabilities() Capabilities {
	return Capabilities{DurableQueue: true, WakesIdle: true, PresenceKnown: true}
}

func (ClaudeDesktop) Deliver(_ context.Context, target Target, req Request) Result {
	if req.Mode != Assign {
		return failed(req, errors.New("claudeDesktop supports assign only"))
	}
	path, err := WriteInbox(target.Inbox, req.Envelope, req.Prompt)
	if err != nil {
		return failed(req, err)
	}
	return Result{Status: Queued, EnvelopeID: req.Envelope.ID, Location: path}
}

// Presence is Online while a live relay consumes the agent's inbox.
func (ClaudeDesktop) Presence(_ context.Context, target Target) Presence {
	if RelayRunning(target.Inbox) {
		return Online
	}
	return Offline
}

// RelayOptions configure one relay.
type RelayOptions struct {
	Inbox string
	// SocketPath and Token are the session's CLAUDE_CODE_MESSAGING_SOCKET and
	// CLAUDE_CODE_MESSAGING_TOKEN.
	SocketPath   string
	Token        string
	PollInterval time.Duration
	Batch        BatchOptions
	// Once processes what is queued and returns.
	Once bool
	Logf func(string, ...any)
}

const (
	defaultRelayPoll         = 500 * time.Millisecond
	relayWriteTimeout        = 2 * time.Second
	messagingSocketPermsMask = 0o077
)

// RunRelay moves envelopes from an inbox into a Claude Desktop session until
// the context ends or the session's socket disappears. One relay holds an
// inbox at a time; a second returns ErrRelayRunning.
func RunRelay(ctx context.Context, opts RelayOptions) error {
	inbox := strings.TrimSpace(opts.Inbox)
	switch {
	case inbox == "":
		return errors.New("relay inbox is required")
	case strings.TrimSpace(opts.SocketPath) == "":
		return errors.New("CLAUDE_CODE_MESSAGING_SOCKET is required")
	case strings.TrimSpace(opts.Token) == "":
		return errors.New("CLAUDE_CODE_MESSAGING_TOKEN is required")
	}
	if err := checkMessagingSocket(opts.SocketPath); err != nil {
		return err
	}
	if err := prepareRelayInbox(inbox); err != nil {
		return err
	}
	release, err := acquireRelayLock(inbox, opts.SocketPath)
	if err != nil {
		return err
	}
	defer release()

	poll := opts.PollInterval
	if poll <= 0 {
		poll = defaultRelayPoll
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	deliver := func(prompt string) error {
		return sendToSession(opts.SocketPath, opts.Token, prompt)
	}
	for {
		n, err := drainInboxWithOptions(inbox, opts.Batch, deliver, logf)
		if err != nil {
			if opts.Once {
				return err
			}
			logf("relay delivery failed: %v", err)
		}
		if opts.Once {
			logf("relay processed %d envelope(s)", n)
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
		if err := checkMessagingSocket(opts.SocketPath); err != nil {
			logf("Claude Desktop messaging socket closed; relay exiting")
			return nil
		}
	}
}

func sendToSession(socketPath, token, prompt string) error {
	conn, err := net.DialTimeout("unix", socketPath, relayWriteTimeout)
	if err != nil {
		return fmt.Errorf("connect to the Claude Desktop messaging socket: %w", err)
	}
	defer conn.Close()
	if err := conn.SetWriteDeadline(time.Now().Add(relayWriteTimeout)); err != nil {
		return err
	}
	enc := json.NewEncoder(conn)
	if err := enc.Encode(map[string]string{"type": "auth", "token": token}); err != nil {
		return fmt.Errorf("authenticate to the messaging socket: %w", err)
	}
	frame := map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": prompt}}
	if err := enc.Encode(frame); err != nil {
		return fmt.Errorf("write to the messaging socket: %w", err)
	}
	return nil
}

func checkMessagingSocket(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect the Claude Desktop messaging socket: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("CLAUDE_CODE_MESSAGING_SOCKET must be a Unix socket, not a symlink")
	}
	if info.Mode().Perm()&messagingSocketPermsMask != 0 {
		return fmt.Errorf("messaging socket permissions %04o are too broad", info.Mode().Perm())
	}
	return checkSocketOwner(info)
}
