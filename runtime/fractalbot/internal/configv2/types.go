// Package configv2 is FractalBot's version 2 configuration: channels (how to
// reach a chat platform), agents (who receives: a workspace, one runtime and
// the channels it is bound to), runtimes (how to deliver) and schedules (when
// to wake an agent). It holds no secret values and no runtime data paths;
// secrets are `secret:<name>` references and data paths derive from dataDir.
// Version 1 configurations are rejected, not translated.
package configv2

import (
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/secrets"
	"gopkg.in/yaml.v3"
)

// Version is the only configuration version this package accepts.
const Version = 2

// Runtime names.
const (
	RuntimeClaudeDesktop   = "claudeDesktop"
	RuntimeCodexApp        = "codexApp"
	RuntimeDeepSeekHarness = "deepseekHarness"
	RuntimeAntigravity     = "antigravity"
	RuntimeGeminiApp       = "geminiApp"
	RuntimeAgentManager    = "agentManager"
)

// Channel types.
const (
	ChannelFeishu   = "feishu"
	ChannelTelegram = "telegram"
	ChannelIMessage = "imessage"
	ChannelSlack    = "slack"
	ChannelDiscord  = "discord"
	ChannelDemail   = "demail"
)

// ChannelTypes lists every channel type in a stable order.
var ChannelTypes = []string{ChannelFeishu, ChannelTelegram, ChannelIMessage, ChannelSlack, ChannelDiscord, ChannelDemail}

// Config is a loaded, validated version 2 configuration. Paths are absolute.
type Config struct {
	Version  int    `yaml:"version"`
	DataDir  string `yaml:"dataDir,omitempty"`
	Timezone string `yaml:"timezone,omitempty"`

	Gateway   Gateway          `yaml:"gateway,omitempty"`
	Inbound   Inbound          `yaml:"inbound,omitempty"`
	Channels  Channels         `yaml:"channels,omitempty"`
	Secrets   secrets.Config   `yaml:"secrets,omitempty"`
	Runtimes  Runtimes         `yaml:"runtimes,omitempty"`
	Agents    map[string]Agent `yaml:"agents,omitempty"`
	Schedules Schedules        `yaml:"schedules,omitempty"`

	// DeliveryMode is sync (default) or outbox. Outbox queues proactive sends
	// in <dataDir>/outbox. Immediate replies stay synchronous unless a send
	// opts in with --async or delivery_mode outbox, or this field is outbox.
	DeliveryMode string `yaml:"deliveryMode,omitempty"`
	// Outbox tunes retries for the durable queue.
	Outbox Outbox `yaml:"outbox,omitempty"`
	// QuietHours hold non-urgent queued notifications until the window ends.
	QuietHours []QuietWindow `yaml:"quietHours,omitempty"`

	// Path is the file this configuration was loaded from.
	Path string `yaml:"-"`
}

// Delivery modes.
const (
	DeliverySync   = "sync"
	DeliveryOutbox = "outbox"
)

// Default retry budget for the durable outbox. The synchronous channel path
// keeps its own in-memory retries and is unchanged.
const (
	DefaultOutboxMaxAttempts = 5
	DefaultOutboxBaseDelay   = "500ms"
	DefaultOutboxMaxDelay    = "8s"
)

// Outbox is the durable queue's retry budget.
type Outbox struct {
	// MaxAttempts counts failed deliveries before the entry is dead-lettered.
	MaxAttempts int `yaml:"maxAttempts,omitempty"`
	// BaseDelay and MaxDelay are Go durations. Backoff is base * 2^(n-1).
	BaseDelay string `yaml:"baseDelay,omitempty"`
	MaxDelay  string `yaml:"maxDelay,omitempty"`
}

// QuietWindow is a local-time range. A window that passes midnight, such as
// 22:00–08:00, holds notifications until end on the next morning. Channel is
// a type or type.name. Agent limits the window to that agent. Empty channel
// and agent apply to every queued send.
type QuietWindow struct {
	Channel  string `yaml:"channel,omitempty"`
	Agent    string `yaml:"agent,omitempty"`
	Timezone string `yaml:"timezone,omitempty"`
	Start    string `yaml:"start"`
	End      string `yaml:"end"`
}

// Gateway is the local HTTP and WebSocket endpoint.
type Gateway struct {
	Bind           string   `yaml:"bind,omitempty"`
	Port           int      `yaml:"port,omitempty"`
	AllowedOrigins []string `yaml:"allowedOrigins,omitempty"`
}

// Inbound controls the acknowledgment sent before a message is delivered.
type Inbound struct {
	// AckEnabled defaults to true.
	AckEnabled *bool  `yaml:"ackEnabled,omitempty"`
	AckMessage string `yaml:"ackMessage,omitempty"`
}

// SecretRef is a `secret:<name>` reference. Decoding rejects a plaintext
// value without echoing it.
type SecretRef string

// Name is the referenced secret's name.
func (r SecretRef) Name() string {
	name, _ := secrets.ParseRef(string(r))
	return name
}

// UnmarshalYAML accepts only a valid reference.
func (r *SecretRef) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return &fieldError{line: node.Line, msg: "must be a secret reference (secret:<name>)"}
	}
	if _, err := secrets.ParseRef(node.Value); err != nil {
		return &fieldError{line: node.Line, msg: err.Error()}
	}
	*r = SecretRef(node.Value)
	return nil
}

// Sharing is common to every channel instance. A channel bound to more than
// one agent is shared: each message picks one receiver by explicit mention,
// then a pinned chat, then the conversation's /use selection, then Default.
type Sharing struct {
	// Default receives messages on a shared channel that select no agent.
	Default string `yaml:"default,omitempty"`
	// Chats pins a chat, contact or conversation ID to one agent.
	Chats map[string]string `yaml:"chats,omitempty"`
}

// Channels holds channel instances by type, then by instance name. A
// configured instance is enabled.
type Channels struct {
	Feishu   map[string]Feishu   `yaml:"feishu,omitempty"`
	Telegram map[string]Telegram `yaml:"telegram,omitempty"`
	IMessage map[string]IMessage `yaml:"imessage,omitempty"`
	Slack    map[string]Slack    `yaml:"slack,omitempty"`
	Discord  map[string]Discord  `yaml:"discord,omitempty"`
	Demail   map[string]Demail   `yaml:"demail,omitempty"`
}

// Feishu is one Feishu or Lark application.
type Feishu struct {
	Sharing      `yaml:",inline"`
	AppID        string    `yaml:"appId"`
	AppSecret    SecretRef `yaml:"appSecret"`
	Domain       string    `yaml:"domain,omitempty"` // feishu (default) or lark
	AllowedUsers []string  `yaml:"allowedUsers,omitempty"`
}

// Telegram is one Telegram bot.
type Telegram struct {
	Sharing               `yaml:",inline"`
	BotToken              SecretRef `yaml:"botToken"`
	AllowedUsers          []int64   `yaml:"allowedUsers,omitempty"`
	AllowedChats          []int64   `yaml:"allowedChats,omitempty"`
	AdminID               int64     `yaml:"adminId,omitempty"`
	Mode                  string    `yaml:"mode,omitempty"` // polling (default) or webhook
	PollingTimeoutSeconds int       `yaml:"pollingTimeoutSeconds,omitempty"`
	PollingLimit          int       `yaml:"pollingLimit,omitempty"`
	Webhook               *Webhook  `yaml:"webhook,omitempty"`
}

// Webhook receives Telegram updates over HTTPS.
type Webhook struct {
	ListenAddr      string    `yaml:"listenAddr"`
	Path            string    `yaml:"path,omitempty"`
	PublicURL       string    `yaml:"publicUrl"`
	SecretToken     SecretRef `yaml:"secretToken,omitempty"`
	RegisterOnStart bool      `yaml:"registerOnStart,omitempty"`
	DeleteOnStop    bool      `yaml:"deleteOnStop,omitempty"`
}

// IMessage is the Mac's iMessage account. macOS only.
type IMessage struct {
	Sharing             `yaml:",inline"`
	Recipient           string `yaml:"recipient"`
	Service             string `yaml:"service,omitempty"`
	PollIntervalSeconds int    `yaml:"pollIntervalSeconds,omitempty"`
	PollLimit           int    `yaml:"pollLimit,omitempty"`
	DatabasePath        string `yaml:"databasePath,omitempty"`
}

// Slack is one Slack app in Socket Mode.
type Slack struct {
	Sharing         `yaml:",inline"`
	BotToken        SecretRef `yaml:"botToken"`
	AppToken        SecretRef `yaml:"appToken"`
	AllowedUsers    []string  `yaml:"allowedUsers,omitempty"`
	AllowedChannels []string  `yaml:"allowedChannels,omitempty"`
}

// Discord is one Discord bot.
type Discord struct {
	Sharing      `yaml:",inline"`
	Token        SecretRef `yaml:"token"`
	AllowedUsers []string  `yaml:"allowedUsers,omitempty"`
}

// Demail is one on-chain mail identity on Sui.
type Demail struct {
	Sharing             `yaml:",inline"`
	GraphQLURL          string            `yaml:"graphqlUrl"`
	PackageID           string            `yaml:"packageId"`
	Address             string            `yaml:"address"`
	IdentityKey         SecretRef         `yaml:"identityKey"`
	SponsorAddress      string            `yaml:"sponsorAddress,omitempty"`
	GasCoin             string            `yaml:"gasCoin,omitempty"`
	PollIntervalSeconds int               `yaml:"pollIntervalSeconds,omitempty"`
	AllowedSenders      []string          `yaml:"allowedSenders,omitempty"`
	Peers               map[string]string `yaml:"peers,omitempty"`
}

// Runtimes tunes how each runtime delivers. A runtime is used when an agent
// names it; this section only changes defaults.
type Runtimes struct {
	Inbox           InboxRuntime           `yaml:"inbox,omitempty"`
	ClaudeDesktop   ClaudeDesktopRuntime   `yaml:"claudeDesktop,omitempty"`
	CodexApp        CodexAppRuntime        `yaml:"codexApp,omitempty"`
	DeepSeekHarness DeepSeekHarnessRuntime `yaml:"deepseekHarness,omitempty"`
	Antigravity     AntigravityRuntime     `yaml:"antigravity,omitempty"`
	GeminiApp       GeminiAppRuntime       `yaml:"geminiApp,omitempty"`
	AgentManager    AgentManagerRuntime    `yaml:"agentManager,omitempty"`
}

// InboxRuntime controls batching for every Durable Inbox relay. Omit both
// fields for the small default batch window. Set batchWindowMs: 0 to disable
// batching without changing the durable queue or deduplication behavior.
type InboxRuntime struct {
	BatchWindowMs *int `yaml:"batchWindowMs,omitempty"`
	MaxBatchSize  int  `yaml:"maxBatchSize,omitempty"`
}

// ClaudeDesktopRuntime delivers through the agent's inbox, which the relay in
// the agent's Claude Desktop session consumes.
type ClaudeDesktopRuntime struct {
	DeliveryTimeoutSeconds int `yaml:"deliveryTimeoutSeconds,omitempty"`
}

// CodexAppRuntime queues into a pinned Codex App thread with `codex queue`.
type CodexAppRuntime struct {
	// Codex is the codex executable. Default: `codex` on PATH.
	Codex                  string `yaml:"codex,omitempty"`
	DeliveryTimeoutSeconds int    `yaml:"deliveryTimeoutSeconds,omitempty"`
}

// AntigravityRuntime delivers through the agent's inbox, which an Antigravity
// sidecar running `fractalbot relay` forwards to the pinned conversation with
// `agentapi send-message`.
type AntigravityRuntime struct {
	// AgentAPI is the agentapi executable. Default: `agentapi` on PATH
	// (provided inside an Antigravity sidecar).
	AgentAPI               string `yaml:"agentapi,omitempty"`
	DeliveryTimeoutSeconds int    `yaml:"deliveryTimeoutSeconds,omitempty"`
}

// GeminiAppRuntime delivers through the agent's inbox, which `fractalbot relay`
// forwards to the pinned Gemini macOS App conversation via macOS Accessibility
// (AXUIElement) without activating the window or touching the clipboard.
type GeminiAppRuntime struct {
	// BundleID is the macOS bundle identifier of Gemini.app. Default:
	// `com.google.GeminiMacOS`.
	BundleID               string `yaml:"bundleId,omitempty"`
	DeliveryTimeoutSeconds int    `yaml:"deliveryTimeoutSeconds,omitempty"`
	// EmbeddedRelay makes the gateway run a relay for every geminiApp agent.
	// It defaults to false so standalone `fractalbot relay` remains supported.
	EmbeddedRelay bool `yaml:"embeddedRelay,omitempty"`
}

// DeepSeekHarnessRuntime delivers to an explicitly configured DeepSeek Harness
// Desktop session. bridgeSocket is the preferred private host-plugin transport;
// cdpEndpoint remains a compatibility fallback for a separately enabled
// loopback DevTools endpoint.
type DeepSeekHarnessRuntime struct {
	// BridgeSocket is the private Unix socket exposed by the DSH FractalBot
	// bridge plugin, for example ~/.dsh/run/fractalbot.sock.
	BridgeSocket string `yaml:"bridgeSocket,omitempty"`
	// CDPEndpoint is the local Chromium DevTools endpoint, for example
	// http://127.0.0.1:9224. It is used only when BridgeSocket is unavailable.
	CDPEndpoint string `yaml:"cdpEndpoint,omitempty"`
	// TargetSelector optionally matches the DeepSeek Harness page title or URL.
	TargetSelector         string `yaml:"targetSelector,omitempty"`
	DeliveryTimeoutSeconds int    `yaml:"deliveryTimeoutSeconds,omitempty"`
	// CompletionTimeoutSeconds bounds a bridge-backed delivery after DSH
	// accepted it. Zero uses the 45-minute runtime default.
	CompletionTimeoutSeconds int `yaml:"completionTimeoutSeconds,omitempty"`
}

// AgentManagerRuntime assigns to tmux agents through agent-manager.
type AgentManagerRuntime struct {
	// Script is relative to the agent's workspace unless absolute. Default:
	// .claude/skills/agent-manager/scripts/main.py.
	Script               string `yaml:"script,omitempty"`
	AssignTimeoutSeconds int    `yaml:"assignTimeoutSeconds,omitempty"`
	// StartIfMissing starts a stopped agent before a schedule delivers to it.
	StartIfMissing bool `yaml:"startIfMissing,omitempty"`
}

// Agent is one message and schedule receiver.
type Agent struct {
	Workspace string `yaml:"workspace"`
	Runtime   string `yaml:"runtime"`
	// Channels are channel instances as `type.name`.
	Channels []string `yaml:"channels,omitempty"`
	// Session is the receiver inside the runtime: the agent-manager agent
	// (default main), the Codex App thread ID (required), the Antigravity
	// conversation ID (required), the Gemini App conversation ID (`c_<hex>`,
	// required), or the DeepSeek Harness session ID (`session-<UUID>`, required).
	// Claude Desktop agents have none.
	Session string `yaml:"session,omitempty"`
}

// Schedules wake agents on cron schedules.
type Schedules struct {
	MaxConcurrent int            `yaml:"maxConcurrent,omitempty"`
	Jobs          map[string]Job `yaml:"jobs,omitempty"`
}

// Job is one schedule. Its runtime and destination follow from Agent.
type Job struct {
	Agent string `yaml:"agent"`
	Cron  string `yaml:"cron"`
	// Timezone overrides the top-level timezone.
	Timezone string `yaml:"timezone,omitempty"`
	// Exactly one of Prompt and PromptFile. PromptFile is relative to the
	// agent's workspace and read on every run.
	Prompt     string `yaml:"prompt,omitempty"`
	PromptFile string `yaml:"promptFile,omitempty"`
	// Backoff names the lower-frequency schedules the agent may switch to.
	Backoff map[string]string `yaml:"backoff,omitempty"`
	// ResetOnInbound restores Cron when this job's agent receives a message.
	ResetOnInbound bool `yaml:"resetOnInbound,omitempty"`
	// Mode heartbeatRun waits for the runtime's terminal heartbeat outcome.
	// It is supported by agentManager and bridge-backed deepseekHarness agents.
	Mode           string `yaml:"mode,omitempty"`
	TimeoutSeconds int    `yaml:"timeoutSeconds,omitempty"`
}
