package localruntime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const geminiConvID = "c_0123456789abcdef"

type fakeGeminiUIBackend struct {
	mu sync.Mutex

	trustErr         error
	pid              int
	findPIDErr       error
	windowCount      int
	sidebarCollapsed bool
	hasConversation  bool
	convSelected     bool
	busy             bool
	hasComposer      bool
	composerText     string
	sendEnabled      bool
	setErr           error
	pressSendClears  bool
	pressSendBusies  bool

	pressed   []string
	delivered []string
}

func newReadyGeminiBackend() *fakeGeminiUIBackend {
	return &fakeGeminiUIBackend{
		pid:             4242,
		windowCount:     1,
		hasConversation: true,
		hasComposer:     true,
		pressSendClears: true,
	}
}

func (f *fakeGeminiUIBackend) CheckTrusted() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.trustErr
}

func (f *fakeGeminiUIBackend) FindPID(string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findPIDErr != nil {
		return 0, f.findPIDErr
	}
	return f.pid, nil
}

func (f *fakeGeminiUIBackend) WindowCount(int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.windowCount
}

func (f *fakeGeminiUIBackend) Inspect(_ int, _ string) (geminiUIState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sidebarCount := 0
	hasConv := false
	if !f.sidebarCollapsed {
		sidebarCount = 3
		hasConv = f.hasConversation
	}
	return geminiUIState{
		HasConversation:  hasConv,
		ConvSelected:     f.convSelected,
		SidebarConvCount: sidebarCount,
		HasSidebarToggle: true,
		Busy:             f.busy,
		HasComposer:      f.hasComposer,
		ComposerNonEmpty: strings.TrimSpace(f.composerText) != "",
		HasSendEnabled:   f.sendEnabled || strings.TrimSpace(f.composerText) != "",
	}, nil
}

func (f *fakeGeminiUIBackend) PressByIdentifier(_ int, identifier string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pressed = append(f.pressed, identifier)
	switch identifier {
	case geminiSidebarToggleID:
		f.sidebarCollapsed = !f.sidebarCollapsed
		return nil
	case geminiSidebarConvPrefix + geminiConvID:
		if f.sidebarCollapsed || !f.hasConversation {
			return errors.New("not found")
		}
		f.convSelected = true
		return nil
	case geminiSendButtonID:
		if strings.TrimSpace(f.composerText) == "" {
			return errors.New("empty composer")
		}
		f.delivered = append(f.delivered, f.composerText)
		if f.pressSendClears {
			f.composerText = ""
			f.sendEnabled = false
		}
		if f.pressSendBusies {
			f.busy = true
		}
		return nil
	default:
		return errors.New("unknown identifier")
	}
}

func (f *fakeGeminiUIBackend) SetComposerValue(_ int, prompt string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.composerText = prompt
	f.sendEnabled = true
	return nil
}

func (f *fakeGeminiUIBackend) ComposerIsEmpty(int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.TrimSpace(f.composerText) == "", nil
}

func (f *fakeGeminiUIBackend) snapshotDelivered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.delivered...)
}

func TestGeminiAppDeliverAndRelay(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "gemini")
	target := Target{Agent: "gemini", Inbox: inbox, Session: geminiConvID}
	g := GeminiApp{}

	if g.Name() != "geminiApp" {
		t.Fatalf("name=%q", g.Name())
	}
	caps := g.Capabilities()
	if !caps.DurableQueue || !caps.WakesIdle || !caps.PresenceKnown {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	for _, bad := range []string{"", "main", "c_xyz", "20d000f4-f0f4-4d83-9926-98476d1f8324"} {
		badTarget := target
		badTarget.Session = bad
		if res := g.Deliver(context.Background(), badTarget, request("hi")); res.Status != Failed {
			t.Fatalf("bad session %q accepted: %+v", bad, res)
		}
	}
	badMode := request("hi")
	badMode.Mode = HeartbeatRun
	if res := g.Deliver(context.Background(), target, badMode); res.Status != Failed {
		t.Fatalf("non-assign mode accepted: %+v", res)
	}

	res := g.Deliver(context.Background(), target, request("你好 Gemini\n第二行"))
	if res.Status != Queued || res.Err != nil || !strings.HasPrefix(res.Location, inbox) {
		t.Fatalf("deliver: %+v", res)
	}
	if g.Presence(context.Background(), target) != Offline {
		t.Fatal("no relay yet: expected offline")
	}
	if err := os.WriteFile(filepath.Join(inbox, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Collapsed sidebar is expanded automatically, conversation is selected,
	// prompt is written and submitted, and invalid envelope is quarantined.
	backend := newReadyGeminiBackend()
	backend.sidebarCollapsed = true
	if err := RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	}); err != nil {
		t.Fatal(err)
	}
	got := backend.snapshotDelivered()
	if len(got) != 1 || got[0] != "你好 Gemini\n第二行" {
		t.Fatalf("delivered=%q", got)
	}
	if done, _ := os.ReadDir(filepath.Join(inbox, "done")); len(done) != 1 {
		t.Fatalf("done: %d entries", len(done))
	}
	if bad, _ := os.ReadDir(filepath.Join(inbox, "failed")); len(bad) != 1 {
		t.Fatalf("failed: %d entries", len(bad))
	}

	// Busy conversation keeps the envelope queued until idle.
	g.Deliver(context.Background(), target, request("wait for turn"))
	backend.busy = true
	err := RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	})
	if err == nil || !strings.Contains(err.Error(), "busy generating") {
		t.Fatalf("expected busy error, got %v", err)
	}
	backend.busy = false
	if err := RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	}); err != nil {
		t.Fatalf("retry after idle failed: %v", err)
	}

	// Unsent human draft is never overwritten.
	g.Deliver(context.Background(), target, request("secret-prompt-text"))
	backend.composerText = "human draft"
	err = RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	})
	if err == nil || !strings.Contains(err.Error(), "unsent draft") || strings.Contains(err.Error(), "secret-prompt-text") {
		t.Fatalf("expected unsent draft error without echoing prompt, got %v", err)
	}
	backend.composerText = ""

	// Write failure never echoes prompt text.
	backend.setErr = errors.New("AXUIElementSetAttributeValue rejected composer update")
	err = RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	})
	if err == nil || strings.Contains(err.Error(), "secret-prompt-text") {
		t.Fatalf("write error leaked prompt or succeeded: %v", err)
	}
	backend.setErr = nil

	// Clear queued envelope before running live relay test.
	entries, _ := os.ReadDir(inbox)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			_ = os.Remove(filepath.Join(inbox, e.Name()))
		}
	}

	// Missing Accessibility permission, app stopped, and 0 open windows fail cleanly.
	backend.trustErr = errors.New("macOS Accessibility permission is required")
	if err := deliverToGeminiApp(context.Background(), backend, DefaultGeminiAppBundleID, geminiConvID, "hi"); err == nil || !strings.Contains(err.Error(), "Accessibility") {
		t.Fatalf("expected trust error, got %v", err)
	}
	backend.trustErr = nil

	backend.pid = 0
	if err := deliverToGeminiApp(context.Background(), backend, DefaultGeminiAppBundleID, geminiConvID, "hi"); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("expected not running error, got %v", err)
	}
	backend.pid = 4242

	backend.windowCount = 0
	if err := deliverToGeminiApp(context.Background(), backend, DefaultGeminiAppBundleID, geminiConvID, "hi"); err == nil || !strings.Contains(err.Error(), "no open window") {
		t.Fatalf("expected no open window error, got %v", err)
	}
	backend.windowCount = 1

	// Running relay holds the inbox: presence is online, a second relay stops
	// with ErrRelayRunning, and newly queued prompts are delivered automatically.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		stopped <- RunGeminiAppRelay(ctx, GeminiAppRelayOptions{
			Inbox: inbox, Session: geminiConvID, PollInterval: 10 * time.Millisecond, backend: backend,
		})
	}()
	deadline := time.Now().Add(3 * time.Second)
	for g.Presence(context.Background(), target) != Online {
		if time.Now().After(deadline) {
			t.Fatal("geminiApp relay never came online")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := RunGeminiAppRelay(context.Background(), GeminiAppRelayOptions{
		Inbox: inbox, Session: geminiConvID, Once: true, backend: backend,
	}); !errors.Is(err, ErrRelayRunning) {
		t.Fatalf("second relay: %v", err)
	}
	g.Deliver(context.Background(), target, request("while online"))
	deadline = time.Now().Add(3 * time.Second)
	for {
		delivered := backend.snapshotDelivered()
		if len(delivered) > 0 && delivered[len(delivered)-1] == "while online" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("running relay did not deliver, got=%v", delivered)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-stopped
	if g.Presence(context.Background(), target) != Offline {
		t.Fatal("stopped relay must release the inbox")
	}
}
