package localruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// DefaultGeminiAppBundleID is the macOS bundle identifier of Google's native
// Gemini desktop app.
const DefaultGeminiAppBundleID = "com.google.GeminiMacOS"

const (
	defaultGeminiAppDeliveryTimeout = 30 * time.Second
	geminiUIPollInterval            = 100 * time.Millisecond
	geminiSidebarWait               = 2 * time.Second
	geminiSelectWait                = 2 * time.Second
	geminiSendReadyWait             = 2 * time.Second
	geminiSubmitConfirmWait         = 3 * time.Second
)

const (
	geminiSidebarConvPrefix = "sidebar.conversation."
	geminiSidebarToggleID   = "sidebar_toggle"
	geminiSendButtonID      = "send_button"
)

// geminiSessionPattern matches Gemini conversation IDs exposed by Gemini.app's
// sidebar Accessibility identifiers (e.g. "c_0123456789abcdef").
var geminiSessionPattern = regexp.MustCompile(`^c_[0-9a-f]{8,64}$`)

// GeminiApp delivers through the agent's inbox. A relay (`RunGeminiAppRelay`)
// moves each envelope into the pinned Gemini macOS App conversation via macOS
// Accessibility (AXUIElement) without activating the window or touching the
// clipboard, so delivery waits durably while Gemini is closed or busy
// generating a turn and resumes automatically once idle.
type GeminiApp struct{}

func (GeminiApp) Name() string { return "geminiApp" }

func (GeminiApp) Capabilities() Capabilities {
	return Capabilities{DurableQueue: true, WakesIdle: true, PresenceKnown: true}
}

func (GeminiApp) Deliver(_ context.Context, target Target, req Request) Result {
	if req.Mode != Assign {
		return failed(req, errors.New("geminiApp supports assign only"))
	}
	session := strings.TrimSpace(target.Session)
	if !geminiSessionPattern.MatchString(session) {
		return failed(req, errors.New("geminiApp needs the Gemini conversation ID (c_<hex>) as the agent's session"))
	}
	path, err := WriteInbox(target.Inbox, req.Envelope, req.Prompt)
	if err != nil {
		return failed(req, err)
	}
	return Result{Status: Queued, EnvelopeID: req.Envelope.ID, Location: path}
}

// Presence is Online while a live relay consumes the agent's inbox.
func (GeminiApp) Presence(_ context.Context, target Target) Presence {
	if RelayRunning(target.Inbox) {
		return Online
	}
	return Offline
}

// GeminiAppRelayOptions configure one Gemini macOS App inbox relay.
type GeminiAppRelayOptions struct {
	Inbox string
	// Session is the target Gemini conversation ID (e.g. `c_0123456789abcdef`).
	Session string
	// BundleID is the macOS bundle identifier of Gemini.app; default
	// DefaultGeminiAppBundleID (`com.google.GeminiMacOS`).
	BundleID string
	// DeliveryTimeout bounds one delivery attempt; default 30s.
	DeliveryTimeout time.Duration
	PollInterval    time.Duration
	// Batch controls durable inbox batching and deduplication behavior.
	Batch           BatchOptions
	// Once processes what is queued and returns.
	Once bool
	Logf func(string, ...any)

	// backend overrides the native macOS Accessibility UI bridge in tests.
	backend geminiUIBackend
}

// geminiUIState is a single snapshot of the target Gemini.app window.
type geminiUIState struct {
	HasConversation  bool
	ConvSelected     bool
	SidebarConvCount int
	HasSidebarToggle bool
	Busy             bool
	HasComposer      bool
	ComposerNonEmpty bool
	HasSendEnabled   bool
}

// geminiUIBackend abstracts the macOS Accessibility operations on Gemini.app
// so the delivery state machine is fully testable on every OS.
type geminiUIBackend interface {
	CheckTrusted() error
	FindPID(bundleID string) (int, error)
	WindowCount(pid int) int
	Inspect(pid int, session string) (geminiUIState, error)
	PressByIdentifier(pid int, identifier string) error
	SetComposerValue(pid int, prompt string) error
	ComposerIsEmpty(pid int) (bool, error)
}

// RunGeminiAppRelay moves envelopes from an inbox into a pinned Gemini macOS
// App conversation until the context ends. One relay holds an inbox at a time;
// a second returns ErrRelayRunning.
func RunGeminiAppRelay(ctx context.Context, opts GeminiAppRelayOptions) error {
	inbox := strings.TrimSpace(opts.Inbox)
	session := strings.TrimSpace(opts.Session)
	switch {
	case inbox == "":
		return errors.New("relay inbox is required")
	case !geminiSessionPattern.MatchString(session):
		return errors.New("geminiApp relay requires a Gemini conversation ID (c_<hex>)")
	}
	if err := prepareRelayInbox(inbox); err != nil {
		return err
	}
	release, err := acquireRelayLock(inbox, "")
	if err != nil {
		return err
	}
	defer release()

	bundleID := strings.TrimSpace(opts.BundleID)
	if bundleID == "" {
		bundleID = DefaultGeminiAppBundleID
	}
	timeout := opts.DeliveryTimeout
	if timeout <= 0 {
		timeout = defaultGeminiAppDeliveryTimeout
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = defaultRelayPoll
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	backend := opts.backend
	if backend == nil {
		backend = defaultGeminiUIBackend()
	}
	deliver := func(prompt string) error {
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return deliverToGeminiApp(runCtx, backend, bundleID, session, prompt)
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

// deliverToGeminiApp selects the pinned Gemini conversation, checks that it is
// idle with an empty composer, writes prompt via AXValue, clicks send_button,
// and verifies submission — all without activating the app or touching the
// clipboard. Error messages never echo prompt content.
func deliverToGeminiApp(ctx context.Context, backend geminiUIBackend, bundleID, session, prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return errors.New("prompt is empty")
	}
	if err := backend.CheckTrusted(); err != nil {
		return err
	}
	pid, err := backend.FindPID(bundleID)
	if err != nil {
		return err
	}
	if pid <= 0 {
		return fmt.Errorf("Gemini app (%s) is not running", bundleID)
	}
	if backend.WindowCount(pid) == 0 {
		return errors.New("Gemini app has no open window")
	}

	releaseWindow, err := acquireGeminiWindowLock(ctx, bundleID)
	if err != nil {
		return err
	}
	defer releaseWindow()

	state, err := backend.Inspect(pid, session)
	if err != nil {
		return fmt.Errorf("inspect Gemini app window: %w", err)
	}

	// If the sidebar is collapsed, expand it in the background so the pinned
	// conversation button is exposed in the AX tree.
	if !state.HasConversation && state.SidebarConvCount == 0 && state.HasSidebarToggle {
		if err := backend.PressByIdentifier(pid, geminiSidebarToggleID); err != nil {
			return fmt.Errorf("expand Gemini sidebar: %w", err)
		}
		state, err = waitForGeminiState(ctx, geminiSidebarWait, func() (geminiUIState, error) {
			return backend.Inspect(pid, session)
		}, func(s geminiUIState) bool {
			return s.HasConversation || s.SidebarConvCount > 0
		})
		if err != nil {
			return fmt.Errorf("wait for Gemini sidebar: %w", err)
		}
	}

	if !state.HasConversation {
		return fmt.Errorf("Gemini conversation %s was not found in the sidebar", session)
	}

	if !state.ConvSelected {
		if err := backend.PressByIdentifier(pid, geminiSidebarConvPrefix+session); err != nil {
			return fmt.Errorf("select Gemini conversation %s: %w", session, err)
		}
		state, err = waitForGeminiState(ctx, geminiSelectWait, func() (geminiUIState, error) {
			return backend.Inspect(pid, session)
		}, func(s geminiUIState) bool {
			return s.ConvSelected
		})
		if err != nil || !state.ConvSelected {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("Gemini conversation %s did not become selected", session)
		}
	}

	if state.Busy {
		return fmt.Errorf("Gemini conversation %s is busy generating a response", session)
	}
	if !state.HasComposer {
		return errors.New("Gemini prompt composer was not found")
	}
	if state.ComposerNonEmpty {
		return fmt.Errorf("Gemini conversation %s composer has an unsent draft", session)
	}

	if err := backend.SetComposerValue(pid, prompt); err != nil {
		return fmt.Errorf("write Gemini prompt composer: %w", err)
	}

	state, err = waitForGeminiState(ctx, geminiSendReadyWait, func() (geminiUIState, error) {
		return backend.Inspect(pid, session)
	}, func(s geminiUIState) bool {
		return s.HasSendEnabled
	})
	if err != nil || !state.HasSendEnabled {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("Gemini send button did not become enabled")
	}

	if err := backend.PressByIdentifier(pid, geminiSendButtonID); err != nil {
		return fmt.Errorf("press Gemini send button: %w", err)
	}

	submitted, err := waitForGeminiSubmit(ctx, geminiSubmitConfirmWait, backend, pid, session)
	if err != nil {
		return err
	}
	if !submitted {
		return errors.New("Gemini send button did not submit the prompt")
	}
	return nil
}

func waitForGeminiState(ctx context.Context, maxWait time.Duration, inspect func() (geminiUIState, error), ready func(geminiUIState) bool) (geminiUIState, error) {
	deadline := time.Now().Add(maxWait)
	var last geminiUIState
	for {
		st, err := inspect()
		if err != nil {
			return last, err
		}
		last = st
		if ready(st) {
			return st, nil
		}
		if time.Now().After(deadline) {
			return last, nil
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(geminiUIPollInterval):
		}
	}
}

func waitForGeminiSubmit(ctx context.Context, maxWait time.Duration, backend geminiUIBackend, pid int, session string) (bool, error) {
	deadline := time.Now().Add(maxWait)
	for {
		empty, err := backend.ComposerIsEmpty(pid)
		if err == nil && empty {
			return true, nil
		}
		if st, err := backend.Inspect(pid, session); err == nil && st.Busy {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(geminiUIPollInterval):
		}
	}
}

// acquireGeminiWindowLock serializes concurrent geminiApp relays on the same
// host during the brief conversation-switch and submit critical section so two
// agents never race on Gemini.app's shared window.
func acquireGeminiWindowLock(ctx context.Context, bundleID string) (func(), error) {
	safeID := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_").Replace(bundleID)
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fractalbot-gemini-window-%d-%s.lock", os.Getuid(), safeID))
	for {
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			data, _ := json.Marshal(relayLock{PID: os.Getpid()})
			if err := os.WriteFile(filepath.Join(dir, "owner.json"), data, 0o600); err != nil {
				_ = os.RemoveAll(dir)
				return nil, fmt.Errorf("write Gemini window lock: %w", err)
			}
			return func() {
				if data, err := os.ReadFile(filepath.Join(dir, "owner.json")); err == nil {
					var owner relayLock
					if json.Unmarshal(data, &owner) == nil && owner.PID == os.Getpid() {
						_ = os.RemoveAll(dir)
					}
				}
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create Gemini window lock: %w", err)
		}
		if data, readErr := os.ReadFile(filepath.Join(dir, "owner.json")); readErr == nil {
			var owner relayLock
			if json.Unmarshal(data, &owner) == nil && owner.PID > 0 && !processIsAlive(owner.PID) {
				_ = os.RemoveAll(dir)
				continue
			}
		} else if info, statErr := os.Stat(dir); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			// Guard against a crash between Mkdir and WriteFile.
			_ = os.RemoveAll(dir)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for Gemini window lock: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}
