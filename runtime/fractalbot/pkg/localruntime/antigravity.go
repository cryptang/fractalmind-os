package localruntime

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const defaultAntigravityDeliveryTimeout = 30 * time.Second

// Antigravity delivers through the agent's inbox. A relay started as an
// Antigravity sidecar (RunAntigravityRelay) moves each envelope into the
// pinned conversation with `agentapi send-message <session> <prompt>`, so
// delivery waits durably while Antigravity is closed and resumes once the
// sidecar is running.
type Antigravity struct{}

func (Antigravity) Name() string { return "antigravity" }

func (Antigravity) Capabilities() Capabilities {
	return Capabilities{DurableQueue: true, WakesIdle: true, PresenceKnown: true}
}

func (Antigravity) Deliver(_ context.Context, target Target, req Request) Result {
	if req.Mode != Assign {
		return failed(req, errors.New("antigravity supports assign only"))
	}
	session := strings.TrimSpace(target.Session)
	if !codexThreadPattern.MatchString(session) {
		return failed(req, errors.New("antigravity needs the Antigravity conversation ID as the agent's session"))
	}
	path, err := WriteInbox(target.Inbox, req.Envelope, req.Prompt)
	if err != nil {
		return failed(req, err)
	}
	return Result{Status: Queued, EnvelopeID: req.Envelope.ID, Location: path}
}

// Presence is Online while a live relay consumes the agent's inbox.
func (Antigravity) Presence(_ context.Context, target Target) Presence {
	if RelayRunning(target.Inbox) {
		return Online
	}
	return Offline
}

// AntigravityRelayOptions configure one Antigravity sidecar relay.
type AntigravityRelayOptions struct {
	Inbox string
	// Session is the target Antigravity conversation ID (lower-case UUID).
	Session string
	// AgentAPI is the agentapi executable; default `agentapi` on PATH
	// (provided automatically inside an Antigravity sidecar).
	AgentAPI string
	// DeliveryTimeout bounds one `agentapi send-message` call; default 30s.
	DeliveryTimeout time.Duration
	PollInterval    time.Duration
	Batch           BatchOptions
	// Once processes what is queued and returns.
	Once bool
	Logf func(string, ...any)
}

// RunAntigravityRelay moves envelopes from an inbox into a pinned Antigravity
// conversation using `agentapi send-message` until the context ends. One relay
// holds an inbox at a time; a second returns ErrRelayRunning.
func RunAntigravityRelay(ctx context.Context, opts AntigravityRelayOptions) error {
	inbox := strings.TrimSpace(opts.Inbox)
	session := strings.TrimSpace(opts.Session)
	switch {
	case inbox == "":
		return errors.New("relay inbox is required")
	case !codexThreadPattern.MatchString(session):
		return errors.New("antigravity relay requires a lower-case UUID conversation ID")
	}
	if err := prepareRelayInbox(inbox); err != nil {
		return err
	}
	release, err := acquireRelayLock(inbox, "")
	if err != nil {
		return err
	}
	defer release()

	agentapi := strings.TrimSpace(opts.AgentAPI)
	if agentapi == "" {
		agentapi = "agentapi"
	}
	timeout := opts.DeliveryTimeout
	if timeout <= 0 {
		timeout = defaultAntigravityDeliveryTimeout
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = defaultRelayPoll
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	deliver := func(prompt string) error {
		return sendToAntigravity(ctx, agentapi, session, prompt, timeout)
	}
	for {
		n, err := drainInboxWithOptions(inbox, opts.Batch, deliver, logf)
		if err != nil {
			if opts.Once {
				return err
			}
			if ctx.Err() != nil {
				return nil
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
	}
}

func sendToAntigravity(ctx context.Context, agentapi, session, prompt string, timeout time.Duration) error {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, agentapi, "send-message", session, prompt)
	// Output is dropped so error messages never echo prompt content or secrets.
	if err := cmd.Run(); err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("agentapi send-message timed out after %s", timeout)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("agentapi send-message failed (exit code %d)", exit.ExitCode())
		}
		return fmt.Errorf("agentapi send-message could not run: %w", err)
	}
	return nil
}
