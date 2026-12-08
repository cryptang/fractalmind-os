package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/secrets"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

func TestRunMissingConfig(t *testing.T) {
	var buf bytes.Buffer
	code := runWithContext(context.Background(), []string{"--config", "/nope/config.yaml"}, &buf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code")
	}
	out := buf.String()
	if !strings.Contains(out, "failed to load config") && !strings.Contains(out, "failed to read config") {
		t.Fatalf("unexpected error output: %q", out)
	}
}

func TestRunMinimalConfigExitsOnCancel(t *testing.T) {
	configPath := writeMinimalConfig(t)
	useV2Host(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	var buf bytes.Buffer
	code := runWithContext(ctx, []string{"--config", configPath, "--port", strconv.Itoa(freePort(t))}, &buf)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestRunRelay(t *testing.T) {
	configPath := writeMinimalConfig(t)
	useV2Host(t, "")
	cfg, err := configv2.Load(configPath, v2Platform())
	if err != nil {
		t.Fatal(err)
	}
	original := relayFn
	t.Cleanup(func() { relayFn = original })
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "/tmp/cc-socks/test.sock")
	t.Setenv("CLAUDE_CODE_MESSAGING_TOKEN", "session-secret")

	called := false
	relayFn = func(ctx context.Context, opts localruntime.RelayOptions) error {
		called = true
		if opts.Inbox != cfg.Paths().Inbox("desk") || opts.SocketPath != "/tmp/cc-socks/test.sock" || opts.Token != "session-secret" {
			t.Fatalf("unexpected relay options: %#v", opts)
		}
		if opts.PollInterval != 250*time.Millisecond || !opts.Once {
			t.Fatalf("unexpected relay timing: %#v", opts)
		}
		return nil
	}
	var buf bytes.Buffer
	code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "desk", "--poll-interval", "250ms", "--once"}, &buf)
	if code != 0 || !called {
		t.Fatalf("code=%d called=%t output=%q", code, called, buf.String())
	}
	if strings.Contains(buf.String(), "session-secret") {
		t.Fatal("CLI output exposed the session token")
	}

	// From inside the agent's workspace, --agent is not needed.
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(cfg.Agents["desk"].Workspace); err != nil {
		t.Fatal(err)
	}
	called = false
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--poll-interval", "250ms", "--once"}, &buf); code != 0 || !called {
		t.Fatalf("workspace match: code=%d output=%q", code, buf.String())
	}
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "bot"}, &buf); code != 1 {
		t.Fatalf("a non-claudeDesktop agent must be refused, got %d", code)
	}
}

func TestRelayBatchOptions(t *testing.T) {
	window := 125
	cfg := &configv2.Config{Runtimes: configv2.Runtimes{Inbox: configv2.InboxRuntime{BatchWindowMs: &window, MaxBatchSize: 4}}}
	got := relayBatchOptions(cfg)
	if got.Disabled || got.BatchWindow != 125*time.Millisecond || got.MaxBatchSize != 4 {
		t.Fatalf("batch options: %+v", got)
	}
	disabled := 0
	cfg.Runtimes.Inbox.BatchWindowMs = &disabled
	got = relayBatchOptions(cfg)
	if !got.Disabled {
		t.Fatalf("zero batch window must disable batching: %+v", got)
	}
}

func TestRunRelayAlreadyRunningIsSuccess(t *testing.T) {
	configPath := writeMinimalConfig(t)
	useV2Host(t, "")
	original := relayFn
	t.Cleanup(func() { relayFn = original })
	relayFn = func(context.Context, localruntime.RelayOptions) error {
		return fmt.Errorf("%w (pid 123)", localruntime.ErrRelayRunning)
	}
	var buf bytes.Buffer
	code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "desk"}, &buf)
	if code != 0 || !strings.Contains(buf.String(), "already consumes") {
		t.Fatalf("code=%d output=%q", code, buf.String())
	}
}

func TestRunRelayAntigravity(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "burry")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	const convID = "20d000f4-f0f4-4d83-9926-98476d1f8324"
	configPath := filepath.Join(dir, "config.yaml")
	contents := "version: 2\ndataDir: " + filepath.Join(dir, "data") + "\n" +
		"runtimes:\n  antigravity: {agentapi: /opt/bin/agentapi, deliveryTimeoutSeconds: 45}\n" +
		"agents:\n  burry: {workspace: " + ws + ", runtime: antigravity, session: " + convID + "}\n"
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	useV2Host(t, "")
	cfg, err := configv2.Load(configPath, v2Platform())
	if err != nil {
		t.Fatal(err)
	}

	original := antigravityRelayFn
	t.Cleanup(func() { antigravityRelayFn = original })
	called := false
	antigravityRelayFn = func(_ context.Context, opts localruntime.AntigravityRelayOptions) error {
		called = true
		if opts.Inbox != cfg.Paths().Inbox("burry") || opts.Session != convID || opts.AgentAPI != "/opt/bin/agentapi" {
			t.Fatalf("unexpected antigravity relay options: %#v", opts)
		}
		if opts.DeliveryTimeout != 45*time.Second || opts.PollInterval != 250*time.Millisecond || !opts.Once {
			t.Fatalf("unexpected antigravity relay timing: %#v", opts)
		}
		return nil
	}
	var buf bytes.Buffer
	code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "burry", "--poll-interval", "250ms", "--once"}, &buf)
	if code != 0 || !called {
		t.Fatalf("code=%d called=%t output=%q", code, called, buf.String())
	}

	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(ws); err != nil {
		t.Fatal(err)
	}
	called = false
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--poll-interval", "250ms", "--once"}, &buf); code != 0 || !called {
		t.Fatalf("workspace match: code=%d output=%q", code, buf.String())
	}

	antigravityRelayFn = func(context.Context, localruntime.AntigravityRelayOptions) error {
		return fmt.Errorf("%w (pid 456)", localruntime.ErrRelayRunning)
	}
	buf.Reset()
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "burry"}, &buf); code != 0 || !strings.Contains(buf.String(), "already consumes") {
		t.Fatalf("already running: code=%d output=%q", code, buf.String())
	}
}

func TestRunRelayGeminiApp(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "gemini")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	const convID = "c_0123456789abcdef"
	configPath := filepath.Join(dir, "config.yaml")
	contents := "version: 2\ndataDir: " + filepath.Join(dir, "data") + "\n" +
		"runtimes:\n  inbox: {batchWindowMs: 125, maxBatchSize: 4}\n  geminiApp: {bundleId: com.google.GeminiMacOS, deliveryTimeoutSeconds: 45}\n" +
		"agents:\n  gemini: {workspace: " + ws + ", runtime: geminiApp, session: " + convID + "}\n"
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	useV2Host(t, "")
	cfg, err := configv2.Load(configPath, v2Platform())
	if err != nil {
		t.Fatal(err)
	}

	original := geminiAppRelayFn
	t.Cleanup(func() { geminiAppRelayFn = original })
	called := false
	geminiAppRelayFn = func(_ context.Context, opts localruntime.GeminiAppRelayOptions) error {
		called = true
		if opts.Inbox != cfg.Paths().Inbox("gemini") || opts.Session != convID || opts.BundleID != "com.google.GeminiMacOS" {
			t.Fatalf("unexpected geminiApp relay options: %#v", opts)
		}
		if opts.DeliveryTimeout != 45*time.Second || opts.PollInterval != 250*time.Millisecond || !opts.Once {
			t.Fatalf("unexpected geminiApp relay timing: %#v", opts)
		}
		if opts.Batch.BatchWindow != 125*time.Millisecond || opts.Batch.MaxBatchSize != 4 || opts.Batch.Disabled {
			t.Fatalf("geminiApp must receive runtimes.inbox batching: %#v", opts.Batch)
		}
		return nil
	}
	var buf bytes.Buffer
	code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "gemini", "--poll-interval", "250ms", "--once"}, &buf)
	if code != 0 || !called {
		t.Fatalf("code=%d called=%t output=%q", code, called, buf.String())
	}

	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(ws); err != nil {
		t.Fatal(err)
	}
	called = false
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--poll-interval", "250ms", "--once"}, &buf); code != 0 || !called {
		t.Fatalf("workspace match: code=%d output=%q", code, buf.String())
	}

	geminiAppRelayFn = func(context.Context, localruntime.GeminiAppRelayOptions) error {
		return fmt.Errorf("%w (pid 789)", localruntime.ErrRelayRunning)
	}
	buf.Reset()
	if code := runWithContext(context.Background(), []string{"--config", configPath, "relay", "--agent", "gemini"}, &buf); code != 0 || !strings.Contains(buf.String(), "already consumes") {
		t.Fatalf("already running: code=%d output=%q", code, buf.String())
	}
}

func TestStartEmbeddedGeminiAppRelays(t *testing.T) {
	original := geminiAppRelayFn
	t.Cleanup(func() { geminiAppRelayFn = original })

	batchWindow := 125
	cfg := &configv2.Config{
		DataDir: t.TempDir(),
		Runtimes: configv2.Runtimes{
			Inbox: configv2.InboxRuntime{BatchWindowMs: &batchWindow, MaxBatchSize: 4},
			GeminiApp: configv2.GeminiAppRuntime{
				BundleID:               "com.google.GeminiMacOS.beta",
				DeliveryTimeoutSeconds: 45,
			},
		},
		Agents: map[string]configv2.Agent{
			"one":   {Runtime: configv2.RuntimeGeminiApp, Session: "c_0123456789abcdef"},
			"two":   {Runtime: configv2.RuntimeGeminiApp, Session: "c_abcdef0123456789"},
			"other": {Runtime: configv2.RuntimeClaudeDesktop},
		},
	}
	logger := log.New(io.Discard, "", 0)
	called := make(chan localruntime.GeminiAppRelayOptions, 2)
	geminiAppRelayFn = func(ctx context.Context, opts localruntime.GeminiAppRelayOptions) error {
		called <- opts
		<-ctx.Done()
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	wait := startEmbeddedGeminiAppRelays(ctx, cfg, logger)
	select {
	case <-called:
		t.Fatal("embedded relay started while disabled")
	case <-time.After(25 * time.Millisecond):
	}
	wait()

	cfg.Runtimes.GeminiApp.EmbeddedRelay = true
	wait = startEmbeddedGeminiAppRelays(ctx, cfg, logger)
	seen := map[string]bool{}
	for range 2 {
		select {
		case opts := <-called:
			if opts.BundleID != "com.google.GeminiMacOS.beta" || opts.DeliveryTimeout != 45*time.Second || opts.Logf == nil || opts.Batch.BatchWindow != 125*time.Millisecond || opts.Batch.MaxBatchSize != 4 {
				t.Fatalf("unexpected embedded relay options: %#v", opts)
			}
			seen[opts.Inbox] = true
		case <-time.After(time.Second):
			t.Fatal("embedded relays did not start")
		}
	}
	for _, name := range []string{"one", "two"} {
		if !seen[cfg.Paths().Inbox(name)] {
			t.Fatalf("missing embedded relay for %s: %#v", name, seen)
		}
	}

	cancel()
	done := make(chan struct{})
	go func() {
		wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("embedded relays did not stop with the gateway context")
	}
}

func TestRunMessageSend(t *testing.T) {
	configPath := writeMinimalConfig(t)
	original := messageSendFn
	originalWithReceiver := messageSendWithReceiverFn
	originalExtras := messageSendExtrasFn
	t.Cleanup(func() {
		messageSendFn = original
		messageSendWithReceiverFn = originalWithReceiver
		messageSendExtrasFn = originalExtras
	})

	t.Run("success", func(t *testing.T) {
		called := false
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			called = true
			if channel != "telegram" {
				t.Fatalf("channel=%q", channel)
			}
			if to != "5088760910" {
				t.Fatalf("to=%s", to)
			}
			if text != "hello from cli" {
				t.Fatalf("text=%q", text)
			}
			if threadTS != "" {
				t.Fatalf("threadTS=%q", threadTS)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "telegram",
			"--to", "5088760910",
			"--text", "hello from cli",
		}, &buf)

		if code != 0 {
			t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
		}
		if !called {
			t.Fatalf("expected message send function to be called")
		}
		if !strings.Contains(buf.String(), "Message sent via telegram to 5088760910") {
			t.Fatalf("unexpected output: %q", buf.String())
		}
	})

	t.Run("success with thread ts", func(t *testing.T) {
		called := false
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			called = true
			if channel != "slack" {
				t.Fatalf("channel=%q", channel)
			}
			if to != "C0A8ESWV7D0" {
				t.Fatalf("to=%s", to)
			}
			if text != "thread reply" {
				t.Fatalf("text=%q", text)
			}
			if threadTS != "1234567890.123456" {
				t.Fatalf("threadTS=%q", threadTS)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "slack",
			"--to", "C0A8ESWV7D0",
			"--thread-ts", "1234567890.123456",
			"--text", "thread reply",
		}, &buf)

		if code != 0 {
			t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
		}
		if !called {
			t.Fatalf("expected message send function to be called")
		}
	})

	t.Run("success with Feishu receiver identity", func(t *testing.T) {
		called := false
		messageSendWithReceiverFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string, receiverID, agent string) error {
			_ = ctx
			_ = cfg
			called = true
			if channel != "feishu" || to != "oc_shared" || text != "reply from receiving bot" || receiverID != "cli_support" {
				t.Fatalf("unexpected receiver-aware arguments: channel=%q to=%q text=%q receiver=%q", channel, to, text, receiverID)
			}
			if threadTS != "" || len(images) != 0 {
				t.Fatalf("unexpected extras: thread=%q images=%v", threadTS, images)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "feishu",
			"--receiver-id", "cli_support",
			"--to", "oc_shared",
			"--text", "reply from receiving bot",
		}, &buf)
		if code != 0 || !called {
			t.Fatalf("code=%d called=%t output=%q", code, called, buf.String())
		}
	})

	t.Run("success with repeatable images and text caption", func(t *testing.T) {
		var gotImages []string
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			gotImages = images
			if channel != "feishu" {
				t.Fatalf("channel=%q", channel)
			}
			if to != "oc_1" {
				t.Fatalf("to=%s", to)
			}
			if text != "架构对比图" {
				t.Fatalf("text=%q", text)
			}
			if len(images) != 2 {
				t.Fatalf("expected 2 images, got %v", images)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "feishu",
			"--to", "oc_1",
			"--text", "架构对比图",
			"--image", "/tmp/arch-compare.png",
			"--image", "/tmp/loss-curve.png",
		}, &buf)

		if code != 0 {
			t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
		}
		if len(gotImages) != 2 {
			t.Fatalf("expected images forwarded to send fn, got %v", gotImages)
		}
	})

	t.Run("images only (no text)", func(t *testing.T) {
		called := false
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			called = true
			if text != "" {
				t.Fatalf("expected empty text, got %q", text)
			}
			if len(images) != 1 || images[0] != "/tmp/a.png" {
				t.Fatalf("unexpected images: %v", images)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "feishu",
			"--to", "oc_2",
			"--image", "/tmp/a.png",
		}, &buf)

		if code != 0 {
			t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
		}
		if !called {
			t.Fatalf("expected message send function to be called")
		}
	})

	t.Run("async outbox", func(t *testing.T) {
		syncCalled := false
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			syncCalled = true
			return nil
		}
		var got messageExtras
		messageSendExtrasFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string, receiverID, agent string, extras messageExtras) (messageSendOutcome, error) {
			got = extras
			if channel != "telegram" || to != "1" || text != "queued" || !extras.Async || extras.DedupeKey != "alert-1" || !extras.Urgent {
				t.Fatalf("unexpected outbox send: channel=%s to=%s text=%q extras=%+v", channel, to, text, extras)
			}
			return messageSendOutcome{Status: "queued", ID: "abc"}, nil
		}
		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "telegram",
			"--to", "1",
			"--text", "queued",
			"--async",
			"--dedupe-key", "alert-1",
			"--urgent",
		}, &buf)
		if code != 0 || syncCalled || !strings.Contains(buf.String(), "Message queued via telegram to 1 (id abc)") {
			t.Fatalf("code=%d sync=%t output=%q extras=%+v", code, syncCalled, buf.String(), got)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		cases := []struct {
			name          string
			args          []string
			expectedError string
		}{
			{
				name:          "missing to",
				args:          []string{"--channel", "telegram", "--text", "hello"},
				expectedError: "--to is required",
			},
			{
				name:          "missing text and image",
				args:          []string{"--channel", "telegram", "--to", "5088760910"},
				expectedError: "--text or --image is required",
			},
			{
				name:          "svg image rejected",
				args:          []string{"--channel", "feishu", "--to", "oc_1", "--text", "caption", "--image", "/tmp/chart.svg"},
				expectedError: "does not support SVG",
			},
		}

		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
					_ = ctx
					_ = cfg
					_ = channel
					_ = to
					_ = text
					_ = threadTS
					t.Fatalf("messageSendFn should not be called for validation error")
					return nil
				}

				var buf bytes.Buffer
				args := append([]string{"--config", configPath, "message", "send"}, testCase.args...)
				code := runWithContext(context.Background(), args, &buf)
				if code == 0 {
					t.Fatalf("expected non-zero exit code for %s", testCase.name)
				}
				if !strings.Contains(buf.String(), testCase.expectedError) {
					t.Fatalf("expected output to contain %q, got %q", testCase.expectedError, buf.String())
				}
			})
		}
	})

	t.Run("unknown subcommand", func(t *testing.T) {
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			_ = channel
			_ = to
			_ = text
			_ = threadTS
			t.Fatalf("messageSendFn should not be called")
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "ping",
		}, &buf)
		if code == 0 {
			t.Fatalf("expected non-zero exit code")
		}
		if !strings.Contains(buf.String(), "unknown message subcommand") {
			t.Fatalf("unexpected output: %q", buf.String())
		}
	})

	t.Run("send failure", func(t *testing.T) {
		messageSendFn = func(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
			_ = ctx
			_ = cfg
			_ = channel
			_ = to
			_ = text
			_ = threadTS
			return fmt.Errorf("gateway down")
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"message", "send",
			"--channel", "telegram",
			"--to", "5088760910",
			"--text", "hello",
		}, &buf)

		if code == 0 {
			t.Fatalf("expected non-zero exit code")
		}
		if !strings.Contains(buf.String(), "failed to send message") {
			t.Fatalf("unexpected output: %q", buf.String())
		}
	})
}

func TestRunApprovalRequestCommand(t *testing.T) {
	orig := approvalRequestFn
	t.Cleanup(func() { approvalRequestFn = orig })
	var got struct {
		agent, channel, chatID, receiverID, summary string
		expires                                     int64
	}
	approvalRequestFn = func(_ context.Context, _ *configv2.Config, agent, channel, chatID, receiverID, summary string, expires int64) (approvalCLIResult, error) {
		got.agent, got.channel, got.chatID, got.receiverID, got.summary, got.expires = agent, channel, chatID, receiverID, summary, expires
		return approvalCLIResult{ApprovalID: "apr_cli", Status: "pending", ExpiresAt: "2026-12-07T12:15:00Z"}, nil
	}
	var out bytes.Buffer
	code := runApprovalCommand(context.Background(), &configv2.Config{}, []string{"request", "--agent", "xiaoyi", "--channel", "feishu.xiaoyi", "--chat-id", "ou_42", "--receiver-id", "cli_xiaoyi", "--summary", "Deploy", "--expires-in", "1m"}, &out, log.New(&out, "", 0))
	if code != 0 || got.agent != "xiaoyi" || got.channel != "feishu.xiaoyi" || got.chatID != "ou_42" || got.receiverID != "cli_xiaoyi" || got.summary != "Deploy" || got.expires != 60 || !strings.Contains(out.String(), "apr_cli") {
		t.Fatalf("code=%d args=%+v out=%q", code, got, out.String())
	}
}

func TestSendMessageWithReceiverViaGatewayAPIForwardsReceiverIdentity(t *testing.T) {
	type requestPayload struct {
		Channel    string `json:"channel"`
		To         string `json:"to"`
		Text       string `json:"text"`
		ReceiverID string `json:"receiver_id"`
	}
	seen := requestPayload{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/message/send" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	host, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatalf("split test server address: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}
	cfg := &configv2.Config{Gateway: configv2.Gateway{Bind: host, Port: port}}
	if err := sendMessageWithReceiverViaGatewayAPI(context.Background(), cfg, "feishu", "oc_shared", "reply", "", nil, "cli_support", ""); err != nil {
		t.Fatalf("sendMessageWithReceiverViaGatewayAPI: %v", err)
	}
	if seen.Channel != "feishu" || seen.To != "oc_shared" || seen.Text != "reply" || seen.ReceiverID != "cli_support" {
		t.Fatalf("unexpected forwarded request: %#v", seen)
	}
}

func TestGatewayMessageRequestTimeout(t *testing.T) {
	if got := gatewayMessageRequestTimeout(nil); got != gatewayTextRequestTimeout {
		t.Fatalf("text-only timeout = %s, want %s", got, gatewayTextRequestTimeout)
	}
	if got := gatewayMessageRequestTimeout([]string{"/tmp/diagram.png"}); got != gatewayImageRequestTimeout {
		t.Fatalf("image timeout = %s, want %s", got, gatewayImageRequestTimeout)
	}
	if gatewayImageRequestTimeout <= gatewayTextRequestTimeout {
		t.Fatalf("image timeout (%s) must exceed text timeout (%s)", gatewayImageRequestTimeout, gatewayTextRequestTimeout)
	}
}

func TestRunFileDownload(t *testing.T) {
	configPath := writeMinimalConfig(t)
	original := fileDownloadFn
	t.Cleanup(func() { fileDownloadFn = original })

	t.Run("success", func(t *testing.T) {
		called := false
		fileDownloadFn = func(ctx context.Context, cfg *configv2.Config, channel string, fileURL string, output string) error {
			_ = ctx
			_ = cfg
			called = true
			if channel != "slack" {
				t.Fatalf("channel=%q", channel)
			}
			if fileURL != "https://example.com/file.png" {
				t.Fatalf("url=%q", fileURL)
			}
			if output != "/tmp/file.png" {
				t.Fatalf("output=%q", output)
			}
			return nil
		}

		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"file", "download",
			"--channel", "slack",
			"--url", "https://example.com/file.png",
			"--output", "/tmp/file.png",
		}, &buf)
		if code != 0 {
			t.Fatalf("expected exit code 0, got %d output=%q", code, buf.String())
		}
		if !called {
			t.Fatalf("expected file download function to be called")
		}
		if !strings.Contains(buf.String(), "File downloaded via slack to /tmp/file.png") {
			t.Fatalf("unexpected output: %q", buf.String())
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		cases := []struct {
			name          string
			args          []string
			expectedError string
		}{
			{
				name:          "missing channel",
				args:          []string{"--url", "https://example.com/x", "--output", "/tmp/x"},
				expectedError: "--channel is required",
			},
			{
				name:          "missing url",
				args:          []string{"--channel", "slack", "--output", "/tmp/x"},
				expectedError: "--url is required",
			},
			{
				name:          "missing output",
				args:          []string{"--channel", "slack", "--url", "https://example.com/x"},
				expectedError: "--output is required",
			},
		}

		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				fileDownloadFn = func(ctx context.Context, cfg *configv2.Config, channel string, fileURL string, output string) error {
					_ = ctx
					_ = cfg
					_ = channel
					_ = fileURL
					_ = output
					t.Fatalf("fileDownloadFn should not be called for validation error")
					return nil
				}

				var buf bytes.Buffer
				args := append([]string{"--config", configPath, "file", "download"}, testCase.args...)
				code := runWithContext(context.Background(), args, &buf)
				if code == 0 {
					t.Fatalf("expected non-zero exit code for %s", testCase.name)
				}
				if !strings.Contains(buf.String(), testCase.expectedError) {
					t.Fatalf("expected output to contain %q, got %q", testCase.expectedError, buf.String())
				}
			})
		}
	})

	t.Run("unknown subcommand", func(t *testing.T) {
		var buf bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"file", "inspect",
		}, &buf)
		if code == 0 {
			t.Fatalf("expected non-zero exit code")
		}
		if !strings.Contains(buf.String(), "unknown file subcommand") {
			t.Fatalf("unexpected output: %q", buf.String())
		}
	})
}

func TestRunHeartbeatCronCommands(t *testing.T) {
	configPath := writeMinimalConfig(t)
	originalSet := heartbeatCronSetFn
	originalReset := heartbeatCronResetFn
	t.Cleanup(func() {
		heartbeatCronSetFn = originalSet
		heartbeatCronResetFn = originalReset
	})

	t.Run("set", func(t *testing.T) {
		called := false
		heartbeatCronSetFn = func(ctx context.Context, cfg *configv2.Config, jobID, profile, reason string) error {
			called = true
			if jobID != "cloudbank-main" || profile != "idle" || reason != "no actionable tasks" {
				t.Fatalf("unexpected set arguments: job=%q profile=%q reason=%q", jobID, profile, reason)
			}
			return nil
		}
		var output bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"heartbeat", "cron", "set",
			"--job", "cloudbank-main",
			"--profile", "idle",
			"--reason", "no actionable tasks",
		}, &output)
		if code != 0 || !called {
			t.Fatalf("code=%d called=%t output=%q", code, called, output.String())
		}
		if !strings.Contains(output.String(), "now uses cron profile idle") {
			t.Fatalf("unexpected output: %q", output.String())
		}
	})

	t.Run("reset", func(t *testing.T) {
		called := false
		heartbeatCronResetFn = func(ctx context.Context, cfg *configv2.Config, jobID string) error {
			called = true
			if jobID != "cloudbank-main" {
				t.Fatalf("jobID=%q", jobID)
			}
			return nil
		}
		var output bytes.Buffer
		code := runWithContext(context.Background(), []string{
			"--config", configPath,
			"heartbeat", "cron", "reset",
			"--job", "cloudbank-main",
		}, &output)
		if code != 0 || !called {
			t.Fatalf("code=%d called=%t output=%q", code, called, output.String())
		}
		if !strings.Contains(output.String(), "restored to its default cron") {
			t.Fatalf("unexpected output: %q", output.String())
		}
	})

	t.Run("validation", func(t *testing.T) {
		for _, test := range []struct {
			name string
			args []string
			want string
		}{
			{name: "missing job", args: []string{"heartbeat", "cron", "set", "--profile", "idle", "--reason", "idle"}, want: "--job is required"},
			{name: "missing profile", args: []string{"heartbeat", "cron", "set", "--job", "job-1", "--reason", "idle"}, want: "--profile is required"},
			{name: "missing reason", args: []string{"heartbeat", "cron", "set", "--job", "job-1", "--profile", "idle"}, want: "--reason is required"},
			{name: "reset missing job", args: []string{"heartbeat", "cron", "reset"}, want: "--job is required"},
		} {
			t.Run(test.name, func(t *testing.T) {
				var output bytes.Buffer
				args := append([]string{"--config", configPath}, test.args...)
				if code := runWithContext(context.Background(), args, &output); code == 0 || !strings.Contains(output.String(), test.want) {
					t.Fatalf("code=%d output=%q want=%q", code, output.String(), test.want)
				}
			})
		}
	})
}

func TestHeartbeatCronGatewayAPIRequests(t *testing.T) {
	type observedRequest struct {
		method  string
		path    string
		profile string
		reason  string
	}
	observed := make(chan observedRequest, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := observedRequest{method: r.Method, path: r.URL.Path}
		if r.Method == http.MethodPut {
			var payload heartbeatCronRequest
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			request.profile = payload.Profile
			request.reason = payload.Reason
		}
		observed <- request
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &configv2.Config{Gateway: configv2.Gateway{Bind: host, Port: port}}
	if err := setHeartbeatCronViaGatewayAPI(context.Background(), cfg, "cloudbank-main", "idle", "no actionable tasks"); err != nil {
		t.Fatalf("setHeartbeatCronViaGatewayAPI: %v", err)
	}
	if err := resetHeartbeatCronViaGatewayAPI(context.Background(), cfg, "cloudbank-main"); err != nil {
		t.Fatalf("resetHeartbeatCronViaGatewayAPI: %v", err)
	}
	setRequest := <-observed
	resetRequest := <-observed
	if setRequest.method != http.MethodPut || setRequest.path != "/api/v1/heartbeat/jobs/cloudbank-main/cron" || setRequest.profile != "idle" || setRequest.reason != "no actionable tasks" {
		t.Fatalf("unexpected set request: %#v", setRequest)
	}
	if resetRequest.method != http.MethodDelete || resetRequest.path != "/api/v1/heartbeat/jobs/cloudbank-main/cron" {
		t.Fatalf("unexpected reset request: %#v", resetRequest)
	}
}

func TestRunHeartbeatOutcomeCommand(t *testing.T) {
	configPath := writeMinimalConfig(t)
	original := heartbeatOutcomeFn
	t.Cleanup(func() { heartbeatOutcomeFn = original })

	called := false
	heartbeatOutcomeFn = func(ctx context.Context, cfg *configv2.Config, jobID, runID, result, summary string) error {
		called = true
		if jobID != "xiaoyi-heartbeat" || runID != "run-1" || result != "noop" || summary != "nothing changed" {
			t.Fatalf("unexpected arguments: %q %q %q %q", jobID, runID, result, summary)
		}
		return nil
	}
	var output bytes.Buffer
	code := runWithContext(context.Background(), []string{
		"--config", configPath,
		"heartbeat", "outcome",
		"--job", "xiaoyi-heartbeat",
		"--run", "run-1",
		"--result", "noop",
		"--summary", "nothing changed",
	}, &output)
	if code != 0 || !called || !strings.Contains(output.String(), "run run-1: noop") {
		t.Fatalf("code=%d called=%t output=%q", code, called, output.String())
	}

	called = false
	code = runWithContext(context.Background(), []string{"--config", configPath, "heartbeat", "outcome", "--job", "xiaoyi-heartbeat", "--result", "noop"}, &output)
	if code == 0 || called {
		t.Fatalf("missing --run should fail without calling the gateway: code=%d", code)
	}
}

func TestHeartbeatOutcomeGatewayAPIRequest(t *testing.T) {
	type observed struct {
		method, path string
		payload      heartbeatOutcomeRequest
	}
	requests := make(chan observed, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload heartbeatOutcomeRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests <- observed{method: r.Method, path: r.URL.Path, payload: payload}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &configv2.Config{Gateway: configv2.Gateway{Bind: host, Port: port}}
	if err := reportHeartbeatOutcomeViaGatewayAPI(context.Background(), cfg, "xiaoyi-heartbeat", "run-1", "notified", "sent the report"); err != nil {
		t.Fatalf("reportHeartbeatOutcomeViaGatewayAPI: %v", err)
	}
	got := <-requests
	if got.method != http.MethodPost || got.path != "/api/v1/heartbeat/jobs/xiaoyi-heartbeat/outcome" || got.payload != (heartbeatOutcomeRequest{RunID: "run-1", Result: "notified", Summary: "sent the report"}) {
		t.Fatalf("unexpected request: %#v", got)
	}
}

func TestDownloadFileViaHTTPSlackAuth(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("slack-file-data"))
	}))
	defer server.Close()

	useV2Host(t, "")
	cfg := &configv2.Config{
		DataDir:  t.TempDir(),
		Secrets:  secrets.Config{Store: "file"},
		Channels: configv2.Channels{Slack: map[string]configv2.Slack{"main": {BotToken: "secret:slack-bot"}}},
	}
	resolver, _ := secrets.NewResolver(cfg.Secrets, cfg.DataDir, v2CheckOptions().Secrets)
	if err := resolver.StoreFor("slack-bot").Set("slack-bot", "xoxb-secret"); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(t.TempDir(), "downloads", "file.bin")
	if err := downloadFileViaHTTP(context.Background(), cfg, "slack", server.URL+"/private/file", outputPath); err != nil {
		t.Fatalf("downloadFileViaHTTP: %v", err)
	}
	if gotAuth != "Bearer xoxb-secret" {
		t.Fatalf("authorization=%q", gotAuth)
	}
	if data, _ := os.ReadFile(outputPath); string(data) != "slack-file-data" {
		t.Fatalf("output data=%q", string(data))
	}
}

func TestDownloadFileViaHTTPTelegramNoAuthHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("telegram-file-data"))
	}))
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "tg.bin")
	if err := downloadFileViaHTTP(context.Background(), &configv2.Config{}, "telegram", server.URL+"/bot123/file", outputPath); err != nil {
		t.Fatalf("downloadFileViaHTTP: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("expected empty Authorization header, got %q", gotAuth)
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if string(data) != "telegram-file-data" {
		t.Fatalf("output data=%q", string(data))
	}
}

func TestDownloadFileViaHTTPSlackMissingToken(t *testing.T) {
	err := downloadFileViaHTTP(
		context.Background(),
		&configv2.Config{},
		"slack",
		"https://files.slack.com/files-pri/T/F",
		filepath.Join(t.TempDir(), "x.bin"),
	)
	if err == nil {
		t.Fatalf("expected missing token error")
	}
	if !strings.Contains(err.Error(), "Slack channel is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// writeMinimalConfig writes a version 2 configuration with an agentManager
// agent "bot" and a claudeDesktop agent "desk", and no channels.
func writeMinimalConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, ws := range []string{"bot", "desk"} {
		if err := os.MkdirAll(filepath.Join(dir, ws), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	contents := "version: 2\ndataDir: " + filepath.Join(dir, "data") + "\ngateway: {bind: 127.0.0.1, port: 18789}\nagents:\n" +
		"  bot: {workspace: " + filepath.Join(dir, "bot") + ", runtime: agentManager}\n" +
		"  desk: {workspace: " + filepath.Join(dir, "desk") + ", runtime: claudeDesktop}\n"
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath
}

func TestShutdownSignalsIncludeSIGHUP(t *testing.T) {
	if !containsSignal(shutdownSignals, syscall.SIGHUP) {
		t.Fatalf("expected shutdown signals to include SIGHUP")
	}
}

func TestExitCodeForShutdown(t *testing.T) {
	if got := exitCodeForShutdown(0, syscall.SIGHUP, true); got != exitCodeRestartRequested {
		t.Fatalf("expected restart code %d, got %d", exitCodeRestartRequested, got)
	}
	if got := exitCodeForShutdown(0, syscall.SIGTERM, true); got != 0 {
		t.Fatalf("expected normal exit code for SIGTERM, got %d", got)
	}
	if got := exitCodeForShutdown(1, syscall.SIGHUP, true); got != 1 {
		t.Fatalf("expected existing failure code to be preserved, got %d", got)
	}
}

func containsSignal(signals []os.Signal, target os.Signal) bool {
	for _, sig := range signals {
		if sig == target {
			return true
		}
	}
	return false
}

// TestMain checks configurations as macOS would, so test configurations with
// desktop runtimes load on every CI platform.
func TestMain(m *testing.M) {
	v2Platform = func() configv2.Platform {
		p := configv2.HostPlatform()
		p.GOOS = "darwin"
		return p
	}
	os.Exit(m.Run())
}

func TestRedactStdout(t *testing.T) {
	r, w, _ := os.Pipe()
	orig := os.Stdout
	os.Stdout = w
	redactor := secrets.NewRedactor()
	redactor.Add("feishu-x", "app-secret-value-123")
	restore := redactStdout(redactor)
	fmt.Println("sdk log app-secret-value-123 access_key=abcdef0123456789")
	restore()
	os.Stdout = orig
	w.Close()
	got, _ := io.ReadAll(r)
	if strings.Contains(string(got), "app-secret-value-123") || strings.Contains(string(got), "abcdef0123456789") || !strings.Contains(string(got), "sdk log") {
		t.Fatalf("stdout: %q", got)
	}
}
