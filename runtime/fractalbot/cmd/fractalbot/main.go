package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/gateway"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/secrets"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

var messageSendFn = sendMessageViaGatewayAPI
var messageSendWithReceiverFn = sendMessageWithReceiverViaGatewayAPI
var messageSendExtrasFn = sendMessageExtrasViaGatewayAPI

// messageExtras opts one CLI or MCP send into the durable outbox.
type messageExtras struct {
	Async        bool
	DeliveryMode string
	DedupeKey    string
	Urgent       bool
}

type messageSendOutcome struct {
	Status  string
	ID      string
	Deduped bool
}

var fileDownloadFn = downloadFileViaHTTP
var heartbeatCronSetFn = setHeartbeatCronViaGatewayAPI
var heartbeatCronResetFn = resetHeartbeatCronViaGatewayAPI
var heartbeatOutcomeFn = reportHeartbeatOutcomeViaGatewayAPI
var approvalRequestFn = requestApprovalViaGatewayAPI
var approvalDecisionFn = decideApprovalViaGatewayAPI
var relayFn = localruntime.RunRelay
var antigravityRelayFn = localruntime.RunAntigravityRelay
var geminiAppRelayFn = localruntime.RunGeminiAppRelay

// stringSliceFlag implements flag.Value so a flag can be specified multiple
// times (e.g. --image a.png --image b.png) and accumulate into a slice.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	if s == nil {
		return ""
	}
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func (s *stringSliceFlag) trimmed() []string {
	if s == nil || len(*s) == 0 {
		return nil
	}
	out := make([]string, 0, len(*s))
	for _, value := range *s {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// isSVGPath reports whether path points to an SVG file. Feishu's im/v1/images
// upload does not accept SVG, and rasterizing it would be the caller's job.
func isSVGPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".svg")
}

const (
	// gatewayTextRequestTimeout keeps the existing fast failure for normal
	// low-latency text replies.
	gatewayTextRequestTimeout = 10 * time.Second
	// gatewayImageRequestTimeout covers the sequential Feishu token, image
	// upload, and image-message requests. A 10s whole-request deadline can
	// cancel a healthy upload before the gateway returns a response.
	gatewayImageRequestTimeout = 45 * time.Second
)

func gatewayMessageRequestTimeout(images []string) time.Duration {
	if len(images) > 0 {
		return gatewayImageRequestTimeout
	}
	return gatewayTextRequestTimeout
}

const exitCodeRestartRequested = 75

const defaultApprovalLifetime = 15 * time.Minute

var shutdownSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

func main() {
	os.Exit(Run(os.Args[1:], os.Stderr))
}

// Run executes the fractalbot CLI.
func Run(args []string, out io.Writer) int {
	ctx, stop, observedSignal := newShutdownContext(context.Background())
	code := runWithContext(ctx, args, out)
	stop()

	sig, ok := <-observedSignal
	return exitCodeForShutdown(code, sig, ok)
}

func exitCodeForShutdown(code int, sig os.Signal, hasSignal bool) int {
	if code == 0 && hasSignal && sig == syscall.SIGHUP {
		return exitCodeRestartRequested
	}
	return code
}

func newShutdownContext(parent context.Context) (context.Context, func(), <-chan os.Signal) {
	ctx, cancel := context.WithCancel(parent)
	sigCh := make(chan os.Signal, 1)
	observed := make(chan os.Signal, 1)
	signal.Notify(sigCh, shutdownSignals...)

	go func() {
		defer close(observed)
		select {
		case <-ctx.Done():
			return
		case <-parent.Done():
			cancel()
			return
		case sig := <-sigCh:
			observed <- sig
			cancel()
			return
		}
	}()

	cleanup := func() {
		signal.Stop(sigCh)
		cancel()
	}
	return ctx, cleanup, observed
}

func runWithContext(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("fractalbot", flag.ContinueOnError)
	fs.SetOutput(out)

	configPath := fs.String("config", "", "path to config file (default: ~/.config/fractalbot/config.yaml)")
	portOverride := fs.Int("port", 0, "override gateway port")
	verbose := fs.Bool("verbose", false, "enable verbose logging")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	logger := log.New(out, "", log.LstdFlags)
	if *verbose {
		logger.SetFlags(log.LstdFlags | log.Lshortfile)
	}

	if isV2Command(fs.Args()) {
		return runV2Command(*configPath, fs.Args(), out)
	}
	if len(fs.Args()) > 0 && strings.EqualFold(strings.TrimSpace(fs.Args()[0]), "mcp") {
		return runMCPCommand(ctx, strings.TrimSpace(*configPath), *portOverride, fs.Args()[1:], out)
	}

	p := v2Platform()
	path := strings.TrimSpace(*configPath)
	if path == "" {
		path = p.DefaultConfigPath()
	}
	cfg, err := configv2.Load(path, p)
	if err != nil {
		logger.Printf("failed to load config: %v", err)
		return 1
	}

	remaining := fs.Args()
	if len(remaining) > 0 {
		return runCommand(ctx, cfg, remaining, out, logger)
	}
	if *portOverride > 0 {
		cfg.Gateway.Port = *portOverride
	}
	return runGateway(ctx, cfg, out, logger)
}

// runGateway resolves this machine's secrets, masks them in every log line
// and runs the gateway. A channel whose secret is missing stays stopped; the
// others run.
func runGateway(ctx context.Context, cfg *configv2.Config, out io.Writer, logger *log.Logger) int {
	redactor := secrets.NewRedactor()
	logger.SetOutput(redactor.Writer(out))
	log.SetOutput(redactor.Writer(log.Writer()))
	// Channel SDKs log to standard output with their own loggers.
	defer redactStdout(redactor)()
	resolver, err := secrets.NewResolver(cfg.Secrets, cfg.DataDir, v2CheckOptions().Secrets)
	if err != nil {
		logger.Printf("failed to load secrets: %v", err)
		return 1
	}
	values := map[string]string{}
	for _, res := range resolver.Resolve(cfg.SecretNames()) {
		if res.Err != nil {
			logger.Printf("secret %s (%s store): %v", res.Name, res.Store, res.Err)
			continue
		}
		redactor.Add(res.Name, res.Value)
		values[res.Name] = res.Value
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		logger.Printf("failed to create data directory: %v", err)
		return 1
	}

	server, err := gateway.NewServer(cfg, gateway.Options{Secrets: values, Redactor: redactor})
	if err != nil {
		logger.Printf("failed to initialize gateway: %v", err)
		return 1
	}
	// Embedded Gemini relays share the gateway lifetime, but run independently
	// so a busy Gemini conversation cannot delay channel polling or delivery.
	relayCtx, cancelRelays := context.WithCancel(ctx)
	waitRelays := startEmbeddedGeminiAppRelays(relayCtx, cfg, logger)
	defer func() {
		cancelRelays()
		waitRelays()
	}()
	if err := server.Start(ctx); err != nil {
		logger.Printf("gateway error: %v", err)
		if err := server.Stop(); err != nil {
			logger.Printf("gateway shutdown error: %v", err)
		}
		return 1
	}
	if err := server.Stop(); err != nil {
		logger.Printf("gateway shutdown error: %v", err)
		return 1
	}
	return 0
}

// startEmbeddedGeminiAppRelays starts one durable relay per geminiApp agent
// when configured. Its returned function waits for all relays to release their
// inbox locks; callers must cancel ctx before invoking it.
func startEmbeddedGeminiAppRelays(ctx context.Context, cfg *configv2.Config, logger *log.Logger) func() {
	if cfg == nil || !cfg.Runtimes.GeminiApp.EmbeddedRelay {
		return func() {}
	}

	var wg sync.WaitGroup
	for name, agent := range cfg.Agents {
		if agent.Runtime != configv2.RuntimeGeminiApp {
			continue
		}
		name, agent := name, agent
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := geminiAppRelayFn(ctx, localruntime.GeminiAppRelayOptions{
				Inbox:           cfg.Paths().Inbox(name),
				Session:         agent.Session,
				BundleID:        cfg.Runtimes.GeminiApp.BundleID,
				DeliveryTimeout: time.Duration(cfg.Runtimes.GeminiApp.DeliveryTimeoutSeconds) * time.Second,
				Batch:           relayBatchOptions(cfg),
				Logf:            logger.Printf,
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Printf("geminiApp embedded relay for %s stopped: %v", name, err)
			}
		}()
	}
	return wg.Wait
}

func runCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "message":
		return runMessageCommand(ctx, cfg, args[1:], out, logger)
	case "file":
		return runFileCommand(ctx, cfg, args[1:], out, logger)
	case "heartbeat":
		return runHeartbeatCommand(ctx, cfg, args[1:], out, logger)
	case "followup":
		return runFollowupCommand(ctx, cfg, args[1:], out, logger)
	case "approval":
		return runApprovalCommand(ctx, cfg, args[1:], out, logger)
	case "relay":
		return runRelayCommand(ctx, cfg, args[1:], out, logger)
	case "service":
		return runServiceCommand(cfg, args[1:], out)
	case "reload":
		return runServiceCommand(cfg, []string{"restart"}, out)
	default:
		logger.Printf("unknown command: %s", args[0])
		return 1
	}
}

type approvalCLIResult struct {
	ApprovalID string `json:"approval_id"`
	Status     string `json:"status"`
	ExpiresAt  string `json:"expires_at"`
}

func runApprovalCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	if len(args) == 0 {
		logger.Printf("approval command requires request or decide")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "request":
		fs := flag.NewFlagSet("approval request", flag.ContinueOnError)
		fs.SetOutput(out)
		agent := fs.String("agent", "", "target agent to resume after a decision")
		channel := fs.String("channel", "", "approval channel: feishu or telegram")
		chatID := fs.String("chat-id", "", "target channel chat ID")
		receiverID := fs.String("receiver-id", "", "Feishu receiver App ID for a named bot")
		summary := fs.String("summary", "", "human-readable summary of the action requiring approval")
		expiresIn := fs.Duration("expires-in", defaultApprovalLifetime, "approval lifetime (maximum 24h)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if strings.TrimSpace(*agent) == "" || strings.TrimSpace(*channel) == "" || strings.TrimSpace(*chatID) == "" || strings.TrimSpace(*summary) == "" {
			logger.Printf("--agent, --channel, --chat-id and --summary are required")
			return 1
		}
		if *expiresIn <= 0 || *expiresIn > 24*time.Hour {
			logger.Printf("--expires-in must be greater than zero and at most 24h")
			return 1
		}
		result, err := approvalRequestFn(ctx, cfg, strings.TrimSpace(*agent), strings.TrimSpace(*channel), strings.TrimSpace(*chatID), strings.TrimSpace(*receiverID), strings.TrimSpace(*summary), int64(expiresIn.Seconds()))
		if err != nil {
			logger.Printf("failed to request approval: %v", err)
			return 1
		}
		fmt.Fprintf(out, "Approval %s is %s (expires %s)\n", result.ApprovalID, result.Status, result.ExpiresAt)
		return 0
	case "decide":
		fs := flag.NewFlagSet("approval decide", flag.ContinueOnError)
		fs.SetOutput(out)
		id := fs.String("id", "", "approval ID")
		decision := fs.String("decision", "", "approved or rejected")
		actor := fs.String("actor", "cli", "human actor identifier")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if strings.TrimSpace(*id) == "" || strings.TrimSpace(*decision) == "" {
			logger.Printf("--id and --decision are required")
			return 1
		}
		result, err := approvalDecisionFn(ctx, cfg, strings.TrimSpace(*id), strings.TrimSpace(*decision), strings.TrimSpace(*actor))
		if err != nil {
			logger.Printf("failed to record approval decision: %v", err)
			return 1
		}
		fmt.Fprintf(out, "Approval %s is %s\n", result.ApprovalID, result.Status)
		return 0
	default:
		logger.Printf("unknown approval subcommand: %s", args[0])
		return 1
	}
}

// runRelayCommand moves a Claude Desktop, Antigravity, or Gemini App agent's
// inbox into its session. The agent is named with --agent, or found by the
// current directory matching its workspace.
func runRelayCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	relayFS := flag.NewFlagSet("relay", flag.ContinueOnError)
	relayFS.SetOutput(out)
	agentName := relayFS.String("agent", "", "claudeDesktop, antigravity or geminiApp agent to relay for (default: the agent whose workspace is the current directory)")
	pollInterval := relayFS.Duration("poll-interval", 500*time.Millisecond, "inbox polling interval")
	once := relayFS.Bool("once", false, "process queued envelopes once and exit")
	if err := relayFS.Parse(args); err != nil {
		return 1
	}
	if *pollInterval <= 0 {
		logger.Printf("--poll-interval must be greater than zero")
		return 1
	}
	name, err := relayAgent(cfg, strings.TrimSpace(*agentName))
	if err != nil {
		logger.Printf("%v", err)
		return 1
	}
	agent := cfg.Agents[name]
	switch agent.Runtime {
	case configv2.RuntimeClaudeDesktop:
		opts := localruntime.RelayOptions{
			Inbox:        cfg.Paths().Inbox(name),
			SocketPath:   os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET"),
			Token:        os.Getenv("CLAUDE_CODE_MESSAGING_TOKEN"),
			PollInterval: *pollInterval,
			Batch:        relayBatchOptions(cfg),
			Once:         *once,
			Logf:         logger.Printf,
		}
		err = relayFn(ctx, opts)
	case configv2.RuntimeAntigravity:
		opts := localruntime.AntigravityRelayOptions{
			Inbox:           cfg.Paths().Inbox(name),
			Session:         agent.Session,
			AgentAPI:        cfg.Runtimes.Antigravity.AgentAPI,
			DeliveryTimeout: time.Duration(cfg.Runtimes.Antigravity.DeliveryTimeoutSeconds) * time.Second,
			PollInterval:    *pollInterval,
			Batch:           relayBatchOptions(cfg),
			Once:            *once,
			Logf:            logger.Printf,
		}
		err = antigravityRelayFn(ctx, opts)
	case configv2.RuntimeGeminiApp:
		opts := localruntime.GeminiAppRelayOptions{
			Inbox:           cfg.Paths().Inbox(name),
			Session:         agent.Session,
			BundleID:        cfg.Runtimes.GeminiApp.BundleID,
			DeliveryTimeout: time.Duration(cfg.Runtimes.GeminiApp.DeliveryTimeoutSeconds) * time.Second,
			PollInterval:    *pollInterval,
			Batch:           relayBatchOptions(cfg),
			Once:            *once,
			Logf:            logger.Printf,
		}
		err = geminiAppRelayFn(ctx, opts)
	}
	if err != nil {
		if errors.Is(err, localruntime.ErrRelayRunning) {
			fmt.Fprintln(out, err)
			return 0
		}
		logger.Printf("relay failed: %v", err)
		return 1
	}
	return 0
}

func relayBatchOptions(cfg *configv2.Config) localruntime.BatchOptions {
	runtime := cfg.Runtimes.Inbox
	opts := localruntime.BatchOptions{MaxBatchSize: runtime.MaxBatchSize}
	if runtime.BatchWindowMs == nil {
		return opts
	}
	if *runtime.BatchWindowMs == 0 {
		opts.Disabled = true
		return opts
	}
	opts.BatchWindow = time.Duration(*runtime.BatchWindowMs) * time.Millisecond
	return opts
}

func isRelayRuntime(rt string) bool {
	return rt == configv2.RuntimeClaudeDesktop || rt == configv2.RuntimeAntigravity || rt == configv2.RuntimeGeminiApp
}

// relayAgent picks the claudeDesktop, antigravity, or geminiApp agent a relay serves.
func relayAgent(cfg *configv2.Config, named string) (string, error) {
	if named != "" {
		if a, ok := cfg.Agents[named]; !ok || !isRelayRuntime(a.Runtime) {
			return "", fmt.Errorf("--agent %s is not a claudeDesktop, antigravity or geminiApp agent", named)
		}
		return named, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	cwd, _ = filepath.EvalSymlinks(cwd)
	var matches []string
	for name, a := range cfg.Agents {
		ws, _ := filepath.EvalSymlinks(a.Workspace)
		if isRelayRuntime(a.Runtime) && ws == cwd {
			matches = append(matches, name)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", errors.New("no claudeDesktop, antigravity or geminiApp agent uses this directory as its workspace; pass --agent")
	default:
		return "", fmt.Errorf("several claudeDesktop, antigravity or geminiApp agents use this workspace (%s); pass --agent", strings.Join(matches, ", "))
	}
}

func runHeartbeatCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	if len(args) >= 1 && strings.ToLower(strings.TrimSpace(args[0])) == "outcome" {
		return runHeartbeatOutcomeCommand(ctx, cfg, args[1:], out, logger)
	}
	if len(args) < 2 || strings.ToLower(strings.TrimSpace(args[0])) != "cron" {
		logger.Printf("heartbeat command requires a cron subcommand (set or reset) or outcome")
		return 1
	}

	switch strings.ToLower(strings.TrimSpace(args[1])) {
	case "set":
		setFS := flag.NewFlagSet("heartbeat cron set", flag.ContinueOnError)
		setFS.SetOutput(out)
		job := setFS.String("job", "", "heartbeat job ID")
		profile := setFS.String("profile", "", "operator-approved cron profile")
		reason := setFS.String("reason", "", "reason for reducing heartbeat frequency")
		if err := setFS.Parse(args[2:]); err != nil {
			return 1
		}
		jobID := strings.TrimSpace(*job)
		profileName := strings.TrimSpace(*profile)
		reasonText := strings.TrimSpace(*reason)
		if jobID == "" {
			logger.Printf("--job is required")
			return 1
		}
		if profileName == "" {
			logger.Printf("--profile is required")
			return 1
		}
		if reasonText == "" {
			logger.Printf("--reason is required")
			return 1
		}
		if err := heartbeatCronSetFn(ctx, cfg, jobID, profileName, reasonText); err != nil {
			logger.Printf("failed to set heartbeat cron: %v", err)
			return 1
		}
		fmt.Fprintf(out, "Heartbeat job %s now uses cron profile %s\n", jobID, profileName)
		return 0

	case "reset":
		resetFS := flag.NewFlagSet("heartbeat cron reset", flag.ContinueOnError)
		resetFS.SetOutput(out)
		job := resetFS.String("job", "", "heartbeat job ID")
		if err := resetFS.Parse(args[2:]); err != nil {
			return 1
		}
		jobID := strings.TrimSpace(*job)
		if jobID == "" {
			logger.Printf("--job is required")
			return 1
		}
		if err := heartbeatCronResetFn(ctx, cfg, jobID); err != nil {
			logger.Printf("failed to reset heartbeat cron: %v", err)
			return 1
		}
		fmt.Fprintf(out, "Heartbeat job %s restored to its default cron\n", jobID)
		return 0

	default:
		logger.Printf("unknown heartbeat cron subcommand: %s", args[1])
		return 1
	}
}

// runHeartbeatOutcomeCommand reports what the Agent did with a heartbeat run.
func runHeartbeatOutcomeCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	outcomeFS := flag.NewFlagSet("heartbeat outcome", flag.ContinueOnError)
	outcomeFS.SetOutput(out)
	job := outcomeFS.String("job", "", "heartbeat job ID")
	run := outcomeFS.String("run", "", "heartbeat run ID from the wakeup")
	result := outcomeFS.String("result", "", "noop, acted, notified or failed")
	summary := outcomeFS.String("summary", "", "one line on what happened")
	if err := outcomeFS.Parse(args); err != nil {
		return 1
	}
	jobID, runID, resultName := strings.TrimSpace(*job), strings.TrimSpace(*run), strings.TrimSpace(*result)
	if jobID == "" || runID == "" || resultName == "" {
		logger.Printf("--job, --run and --result are required")
		return 1
	}
	if err := heartbeatOutcomeFn(ctx, cfg, jobID, runID, resultName, strings.TrimSpace(*summary)); err != nil {
		logger.Printf("failed to report heartbeat outcome: %v", err)
		return 1
	}
	fmt.Fprintf(out, "Heartbeat job %s run %s: %s\n", jobID, runID, resultName)
	return 0
}

func runMessageCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	if len(args) == 0 {
		logger.Printf("message command requires a subcommand (send)")
		return 1
	}

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	if subcmd != "send" {
		logger.Printf("unknown message subcommand: %s", args[0])
		return 1
	}

	sendFS := flag.NewFlagSet("message send", flag.ContinueOnError)
	sendFS.SetOutput(out)
	channel := sendFS.String("channel", "telegram", "target channel (e.g. telegram, slack, feishu, discord, imessage)")
	to := sendFS.String("to", "", "target chat ID")
	text := sendFS.String("text", "", "message text")
	threadTS := sendFS.String("thread-ts", "", "optional Slack thread timestamp for threaded reply")
	receiverID := sendFS.String("receiver-id", "", "receiving bot identity for multi-instance Feishu replies")
	agentName := sendFS.String("agent", "", "sending agent; on a shared channel its name prefixes the message")
	asyncSend := sendFS.Bool("async", false, "queue on the durable outbox instead of sending immediately")
	dedupeKey := sendFS.String("dedupe-key", "", "idempotency key; the same key is not delivered twice")
	urgent := sendFS.Bool("urgent", false, "deliver during quiet hours (outbox only)")
	var imagePaths stringSliceFlag
	sendFS.Var(&imagePaths, "image", "local image path to attach (repeatable; issue #374)")

	if err := sendFS.Parse(args[1:]); err != nil {
		return 1
	}

	toValue := strings.TrimSpace(*to)
	if toValue == "" {
		logger.Printf("--to is required")
		return 1
	}

	messageText := strings.TrimSpace(*text)
	imageValues := imagePaths.trimmed()
	if messageText == "" && len(imageValues) == 0 {
		logger.Printf("--text or --image is required")
		return 1
	}
	for _, imagePath := range imageValues {
		if isSVGPath(imagePath) {
			logger.Printf("unsupported image format: %s\nFeishu image send does not support SVG; convert to PNG/JPEG first (issue #374)", imagePath)
			return 1
		}
	}

	channelName := strings.ToLower(strings.TrimSpace(*channel))
	if channelName == "" {
		logger.Printf("--channel is required")
		return 1
	}

	threadTSValue := strings.TrimSpace(*threadTS)
	receiverIDValue := strings.TrimSpace(*receiverID)

	agentValue := strings.TrimSpace(*agentName)
	extras := messageExtras{
		Async:     *asyncSend,
		DedupeKey: strings.TrimSpace(*dedupeKey),
		Urgent:    *urgent,
	}
	if extras.DedupeKey != "" {
		extras.Async = true
	}
	if cfg != nil && strings.EqualFold(cfg.DeliveryMode, configv2.DeliveryOutbox) {
		extras.Async = true
	}
	var err error
	if extras.Async {
		outcome, sendErr := messageSendExtrasFn(ctx, cfg, channelName, toValue, messageText, threadTSValue, imageValues, receiverIDValue, agentValue, extras)
		err = sendErr
		if err != nil {
			logger.Printf("failed to send message: %v", err)
			return 1
		}
		switch outcome.Status {
		case "queued":
			if outcome.Deduped {
				fmt.Fprintf(out, "✅ Message already queued via %s to %s (id %s)\n", channelName, toValue, outcome.ID)
			} else {
				fmt.Fprintf(out, "✅ Message queued via %s to %s (id %s)\n", channelName, toValue, outcome.ID)
			}
		case "dead":
			logger.Printf("failed to send message: %s", outcome.Status)
			return 1
		default:
			if outcome.Deduped {
				fmt.Fprintf(out, "✅ Message already delivered via %s to %s (id %s)\n", channelName, toValue, outcome.ID)
			} else {
				fmt.Fprintf(out, "✅ Message sent via %s to %s\n", channelName, toValue)
			}
		}
		return 0
	}
	if receiverIDValue != "" || agentValue != "" {
		err = messageSendWithReceiverFn(ctx, cfg, channelName, toValue, messageText, threadTSValue, imageValues, receiverIDValue, agentValue)
	} else {
		err = messageSendFn(ctx, cfg, channelName, toValue, messageText, threadTSValue, imageValues)
	}
	if err != nil {
		logger.Printf("failed to send message: %v", err)
		return 1
	}

	fmt.Fprintf(out, "✅ Message sent via %s to %s\n", channelName, toValue)
	return 0
}

func runFileCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	if len(args) == 0 {
		logger.Printf("file command requires a subcommand (download)")
		return 1
	}

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	if subcmd != "download" {
		logger.Printf("unknown file subcommand: %s", args[0])
		return 1
	}

	downloadFS := flag.NewFlagSet("file download", flag.ContinueOnError)
	downloadFS.SetOutput(out)
	channel := downloadFS.String("channel", "", "source channel (slack or telegram)")
	fileURL := downloadFS.String("url", "", "file URL")
	output := downloadFS.String("output", "", "local output path")

	if err := downloadFS.Parse(args[1:]); err != nil {
		return 1
	}

	channelName := strings.ToLower(strings.TrimSpace(*channel))
	if channelName == "" {
		logger.Printf("--channel is required")
		return 1
	}
	urlValue := strings.TrimSpace(*fileURL)
	if urlValue == "" {
		logger.Printf("--url is required")
		return 1
	}
	outputPath := strings.TrimSpace(*output)
	if outputPath == "" {
		logger.Printf("--output is required")
		return 1
	}

	if err := fileDownloadFn(ctx, cfg, channelName, urlValue, outputPath); err != nil {
		logger.Printf("failed to download file: %v", err)
		return 1
	}

	fmt.Fprintf(out, "✅ File downloaded via %s to %s\n", channelName, outputPath)
	return 0
}

func sendMessageViaGatewayAPI(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string) error {
	return sendMessageWithReceiverViaGatewayAPI(ctx, cfg, channel, to, text, threadTS, images, "", "")
}

func sendMessageWithReceiverViaGatewayAPI(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string, receiverID, agent string) error {
	outcome, err := postGatewayMessage(ctx, cfg, channel, to, text, threadTS, images, receiverID, agent, messageExtras{})
	if err != nil {
		return err
	}
	if outcome.Status == "error" || (outcome.HTTPStatus != 0 && outcome.HTTPStatus != http.StatusOK) {
		message := outcome.Error
		if message == "" {
			message = outcome.Status
		}
		return fmt.Errorf("gateway API error (%d): %s", outcome.HTTPStatus, message)
	}
	return nil
}

func sendMessageExtrasViaGatewayAPI(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string, receiverID, agent string, extras messageExtras) (messageSendOutcome, error) {
	if extras.Async && extras.DeliveryMode == "" {
		extras.DeliveryMode = configv2.DeliveryOutbox
	}
	outcome, err := postGatewayMessage(ctx, cfg, channel, to, text, threadTS, images, receiverID, agent, extras)
	if err != nil {
		return messageSendOutcome{}, err
	}
	if outcome.HTTPStatus != http.StatusOK && outcome.HTTPStatus != http.StatusAccepted {
		message := outcome.Error
		if message == "" {
			message = outcome.Status
		}
		return messageSendOutcome{}, fmt.Errorf("gateway API error (%d): %s", outcome.HTTPStatus, message)
	}
	return messageSendOutcome{Status: outcome.Status, ID: outcome.ID, Deduped: outcome.Deduped}, nil
}

type gatewayPostOutcome struct {
	Status     string
	ID         string
	Deduped    bool
	Error      string
	HTTPStatus int
}

func postGatewayMessage(ctx context.Context, cfg *configv2.Config, channel string, to string, text string, threadTS string, images []string, receiverID, agent string, extras messageExtras) (gatewayPostOutcome, error) {
	type requestPayload struct {
		Channel      string   `json:"channel"`
		To           string   `json:"to"`
		Text         string   `json:"text"`
		ThreadTS     string   `json:"thread_ts,omitempty"`
		Images       []string `json:"images,omitempty"`
		ReceiverID   string   `json:"receiver_id,omitempty"`
		Agent        string   `json:"agent,omitempty"`
		Async        bool     `json:"async,omitempty"`
		DeliveryMode string   `json:"delivery_mode,omitempty"`
		DedupeKey    string   `json:"dedupe_key,omitempty"`
		Urgent       bool     `json:"urgent,omitempty"`
	}

	type responsePayload struct {
		Status  string `json:"status"`
		ID      string `json:"id"`
		Deduped bool   `json:"deduped"`
		Error   string `json:"error"`
	}

	requestBody, err := json.Marshal(requestPayload{
		Channel:      channel,
		To:           to,
		Text:         text,
		ThreadTS:     threadTS,
		Images:       images,
		ReceiverID:   receiverID,
		Agent:        agent,
		Async:        extras.Async,
		DeliveryMode: extras.DeliveryMode,
		DedupeKey:    extras.DedupeKey,
		Urgent:       extras.Urgent,
	})
	if err != nil {
		return gatewayPostOutcome{}, fmt.Errorf("marshal request: %w", err)
	}

	endpoint := gatewaySendEndpoint(cfg)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return gatewayPostOutcome{}, fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")

	// Bypass HTTP_PROXY/HTTPS_PROXY for loopback gateway API requests.
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   gatewayMessageRequestTimeout(images),
	}
	response, err := client.Do(request)
	if err != nil {
		return gatewayPostOutcome{}, fmt.Errorf("request %s failed: %w", endpoint, err)
	}
	defer response.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	var parsed responsePayload
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	outcome := gatewayPostOutcome{
		Status:     parsed.Status,
		ID:         parsed.ID,
		Deduped:    parsed.Deduped,
		Error:      strings.TrimSpace(parsed.Error),
		HTTPStatus: response.StatusCode,
	}
	if outcome.Error == "" && response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		outcome.Error = strings.TrimSpace(string(body))
		if outcome.Error == "" {
			outcome.Error = http.StatusText(response.StatusCode)
		}
	}
	return outcome, nil
}

func gatewaySendEndpoint(cfg *configv2.Config) string {
	return gatewayAPIEndpoint(cfg, "/api/v1/message/send")
}

func gatewayApprovalEndpoint(cfg *configv2.Config, path string) string {
	return gatewayAPIEndpoint(cfg, "/api/v1/approvals"+path)
}

func requestApprovalViaGatewayAPI(ctx context.Context, cfg *configv2.Config, agent, channel, chatID, receiverID, summary string, expiresInSeconds int64) (approvalCLIResult, error) {
	payload := map[string]any{"agent": agent, "channel": channel, "chat_id": chatID, "receiver_id": receiverID, "summary": summary, "expires_in_seconds": expiresInSeconds}
	return callApprovalGatewayAPI(ctx, cfg, http.MethodPost, "", payload)
}

func decideApprovalViaGatewayAPI(ctx context.Context, cfg *configv2.Config, id, decision, actor string) (approvalCLIResult, error) {
	return callApprovalGatewayAPI(ctx, cfg, http.MethodPost, "/"+url.PathEscape(id)+"/decision", map[string]any{"decision": decision, "actor": actor})
}

func callApprovalGatewayAPI(ctx context.Context, cfg *configv2.Config, method, suffix string, payload any) (approvalCLIResult, error) {
	var result approvalCLIResult
	body, err := json.Marshal(payload)
	if err != nil {
		return result, fmt.Errorf("marshal approval request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, gatewayApprovalEndpoint(cfg, suffix), bytes.NewReader(body))
	if err != nil {
		return result, fmt.Errorf("create approval request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("approval request failed: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var decoded struct {
		Status   string            `json:"status"`
		Approval approvalCLIResult `json:"approval"`
		Error    string            `json:"error"`
	}
	_ = json.Unmarshal(data, &decoded)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(decoded.Error)
		if message == "" {
			message = strings.TrimSpace(string(data))
		}
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return result, fmt.Errorf("gateway approval API error (%d): %s", resp.StatusCode, message)
	}
	if decoded.Status != "ok" || strings.TrimSpace(decoded.Approval.ApprovalID) == "" {
		return result, errors.New("gateway approval API returned an invalid response")
	}
	return decoded.Approval, nil
}

func gatewayAPIEndpoint(cfg *configv2.Config, path string) string {
	bind := "127.0.0.1"
	port := 18789

	if cfg != nil {
		if trimmedBind := strings.TrimSpace(cfg.Gateway.Bind); trimmedBind != "" {
			bind = trimmedBind
		}
		if cfg.Gateway.Port > 0 {
			port = cfg.Gateway.Port
		}
	}

	if bind == "0.0.0.0" || bind == "::" {
		bind = "127.0.0.1"
	}

	return fmt.Sprintf("http://%s%s", net.JoinHostPort(bind, strconv.Itoa(port)), path)
}

func setHeartbeatCronViaGatewayAPI(ctx context.Context, cfg *configv2.Config, jobID, profile, reason string) error {
	payload, err := json.Marshal(heartbeatCronRequest{Profile: profile, Reason: reason})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	return callHeartbeatCronAPI(ctx, cfg, http.MethodPut, jobID, bytes.NewReader(payload))
}

func resetHeartbeatCronViaGatewayAPI(ctx context.Context, cfg *configv2.Config, jobID string) error {
	return callHeartbeatCronAPI(ctx, cfg, http.MethodDelete, jobID, nil)
}

func reportHeartbeatOutcomeViaGatewayAPI(ctx context.Context, cfg *configv2.Config, jobID, runID, result, summary string) error {
	payload, err := json.Marshal(heartbeatOutcomeRequest{RunID: runID, Result: result, Summary: summary})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	return callHeartbeatJobAPI(ctx, cfg, http.MethodPost, jobID, "outcome", bytes.NewReader(payload))
}

type heartbeatOutcomeRequest struct {
	RunID   string `json:"run_id"`
	Result  string `json:"result"`
	Summary string `json:"summary,omitempty"`
}

type heartbeatCronRequest struct {
	Profile string `json:"profile"`
	Reason  string `json:"reason"`
}

func callHeartbeatCronAPI(ctx context.Context, cfg *configv2.Config, method, jobID string, body io.Reader) error {
	return callHeartbeatJobAPI(ctx, cfg, method, jobID, "cron", body)
}

func callHeartbeatJobAPI(ctx context.Context, cfg *configv2.Config, method, jobID, endpointName string, body io.Reader) error {
	path := "/api/v1/heartbeat/jobs/" + url.PathEscape(strings.TrimSpace(jobID)) + "/" + endpointName
	endpoint := gatewayAPIEndpoint(cfg, path)
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	// Bypass HTTP_PROXY/HTTPS_PROXY for loopback gateway API requests.
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   10 * time.Second,
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request %s failed: %w", endpoint, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
		message := strings.TrimSpace(string(responseBody))
		var parsed struct {
			Error string `json:"error"`
		}
		if len(responseBody) > 0 && json.Unmarshal(responseBody, &parsed) == nil && strings.TrimSpace(parsed.Error) != "" {
			message = parsed.Error
		}
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return fmt.Errorf("gateway API error (%d): %s", response.StatusCode, message)
	}
	return nil
}

func downloadFileViaHTTP(ctx context.Context, cfg *configv2.Config, channel, fileURL, outputPath string) error {
	channelName := strings.ToLower(strings.TrimSpace(channel))
	if channelName != "slack" && channelName != "telegram" {
		return fmt.Errorf("unsupported channel %q (expected slack or telegram)", channel)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(fileURL), nil)
	if err != nil {
		return fmt.Errorf("create download request: %w", err)
	}
	if channelName == "slack" {
		token, err := slackBotTokenFromConfig(cfg)
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download request failed: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return fmt.Errorf("download failed (%d): %s", response.StatusCode, message)
	}

	outputPath = strings.TrimSpace(outputPath)
	outputDir := filepath.Dir(outputPath)
	if outputDir != "." {
		if err := os.MkdirAll(outputDir, 0755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
	}

	tmpFile, err := os.CreateTemp(outputDir, ".fractalbot-download-*")
	if err != nil {
		return fmt.Errorf("create temp output file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := io.Copy(tmpFile, response.Body); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write output file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close output file: %w", err)
	}
	if err := os.Rename(tmpPath, outputPath); err != nil {
		return fmt.Errorf("finalize output file: %w", err)
	}
	return nil
}

func slackBotTokenFromConfig(cfg *configv2.Config) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("a configured Slack channel is required for Slack file download")
	}
	for _, c := range cfg.Channels.Slack {
		resolver, err := secrets.NewResolver(cfg.Secrets, cfg.DataDir, v2CheckOptions().Secrets)
		if err != nil {
			return "", err
		}
		res := resolver.Resolve([]string{c.BotToken.Name()})[0]
		if res.Err != nil {
			return "", fmt.Errorf("secret %s: %w", res.Name, res.Err)
		}
		return res.Value, nil
	}
	return "", fmt.Errorf("a configured Slack channel is required for Slack file download")
}

// redactStdout routes standard output through the redactor line by line and
// returns a function that restores it.
func redactStdout(redactor *secrets.Redactor) func() {
	original := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	os.Stdout = w
	done := make(chan struct{})
	go func() {
		defer close(done)
		out := redactor.Writer(original)
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			_, _ = out.Write(append(scanner.Bytes(), '\n'))
		}
	}()
	return func() {
		os.Stdout = original
		_ = w.Close()
		<-done
		_ = r.Close()
	}
}
