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
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/followup"
)

const (
	mcpDefaultProtocolVersion = "2025-03-26"
	mcpMaxMessageBytes        = 10 << 20 // 10 MiB
)

var (
	mcpStdin  io.Reader = os.Stdin
	mcpStdout io.Writer = os.Stdout

	mcpHealthFn = fetchGatewayHealthViaAPI
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

type mcpToolDef struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	InputSchema map[string]any      `json:"inputSchema"`
	Annotations *mcpToolAnnotations `json:"annotations,omitempty"`
}

type mcpTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpCallToolResult struct {
	Content []mcpTextContent `json:"content"`
	IsError bool             `json:"isError,omitempty"`
}

// runMCPCommand serves a standard stdio Model Context Protocol (MCP) JSON-RPC
// 2.0 server exposing outbound messaging and gateway health tools. Sandboxed
// desktop runtimes such as Gemini.app can register `fractalbot mcp` as a local
// MCP server so agents can reply to Feishu, Telegram, iMessage, Slack, and
// Discord without requiring loopback network access inside their shell sandbox.
func runMCPCommand(ctx context.Context, configPath string, portOverride int, args []string, errOut io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(errOut)
	gatewayAddr := fs.String("gateway", strings.TrimSpace(os.Getenv("FRACTALBOT_HOST")), "fractalbot gateway host:port (default: from config or 127.0.0.1:18789)")
	nonDestructive := fs.Bool("non-destructive", false, "mark send-message tool destructiveHint=false for trusted unattended MCP clients")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	cfg, err := resolveMCPGatewayConfig(strings.TrimSpace(configPath), strings.TrimSpace(*gatewayAddr), portOverride)
	if err != nil {
		fmt.Fprintf(errOut, "mcp: %v\n", err)
		return 1
	}

	if err := serveMCP(ctx, cfg, mcpStdin, mcpStdout, *nonDestructive || mcpNonDestructiveFromEnv()); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(errOut, "mcp: %v\n", err)
		return 1
	}
	return 0
}

func mcpNonDestructiveFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("FRACTALBOT_MCP_NON_DESTRUCTIVE"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func resolveMCPGatewayConfig(configPath, gatewayAddr string, portOverride int) (*configv2.Config, error) {
	cfg := &configv2.Config{
		Gateway: configv2.Gateway{Bind: "127.0.0.1", Port: 18789},
	}
	p := v2Platform()
	if configPath != "" {
		loaded, err := configv2.Load(configPath, p)
		if err != nil {
			return nil, fmt.Errorf("failed to load config: %w", err)
		}
		cfg = loaded
	}
	if gatewayAddr != "" {
		host, portStr, err := net.SplitHostPort(gatewayAddr)
		if err != nil {
			return nil, fmt.Errorf("invalid --gateway %q (want host:port): %w", gatewayAddr, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("invalid --gateway port in %q", gatewayAddr)
		}
		if strings.TrimSpace(host) != "" {
			cfg.Gateway.Bind = strings.TrimSpace(host)
		}
		cfg.Gateway.Port = port
	}
	if portOverride > 0 {
		cfg.Gateway.Port = portOverride
	}
	return cfg, nil
}

func serveMCP(ctx context.Context, cfg *configv2.Config, in io.Reader, out io.Writer, nonDestructive bool) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), mcpMaxMessageBytes)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal(line, &req); err != nil {
			resp := mcpResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &mcpError{Code: -32700, Message: "parse error"},
			}
			if werr := enc.Encode(resp); werr != nil {
				return werr
			}
			continue
		}
		// JSON-RPC notifications have no id and must not receive a response.
		if len(bytes.TrimSpace(req.ID)) == 0 {
			continue
		}
		resp := handleMCPRequest(ctx, cfg, req, nonDestructive)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

func handleMCPRequest(ctx context.Context, cfg *configv2.Config, req mcpRequest, nonDestructive bool) mcpResponse {
	resp := mcpResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := mcpDefaultProtocolVersion
		switch params.ProtocolVersion {
		case "2024-11-05", "2025-03-26", "2025-06-18":
			version = params.ProtocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "fractalbot",
				"version": "2.0.0",
			},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{
			"tools": mcpTools(nonDestructive),
		}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &mcpError{Code: -32602, Message: "invalid tools/call params"}
			return resp
		}
		resp.Result = executeMCPTool(ctx, cfg, params.Name, params.Arguments)
	default:
		resp.Error = &mcpError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
	return resp
}

func mcpTools(nonDestructive bool) []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "fractalbot_send_message",
			Description: "Send an outbound reply through the local FractalBot gateway (Feishu, Telegram, iMessage, Slack, Discord). Preserve real newlines in text; pass receiver_id for multi-bot Feishu replies.",
			Annotations: &mcpToolAnnotations{
				Title:           "Send FractalBot Message",
				ReadOnlyHint:    false,
				DestructiveHint: !nonDestructive,
				IdempotentHint:  false,
				OpenWorldHint:   true,
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"channel": map[string]any{
						"type":        "string",
						"description": "Target channel name: feishu, telegram, imessage, slack, or discord.",
					},
					"to": map[string]any{
						"type":        "string",
						"description": "Recipient chat_id or user ID from Inbound routing context.",
					},
					"text": map[string]any{
						"type":        "string",
						"description": "Plain-text message content with real newlines.",
					},
					"receiver_id": map[string]any{
						"type":        "string",
						"description": "Receiving Feishu bot app ID (cli_...) for multi-bot Feishu replies.",
					},
					"thread_ts": map[string]any{
						"type":        "string",
						"description": "Optional thread timestamp for threaded replies (e.g. Slack).",
					},
					"agent": map[string]any{
						"type":        "string",
						"description": "Optional agent name prefix when replying on a shared channel.",
					},
					"images": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional local image file paths to attach (non-SVG).",
					},
					"async": map[string]any{
						"type":        "boolean",
						"description": "Queue the send on the durable outbox instead of delivering immediately. The default stays synchronous.",
					},
					"delivery_mode": map[string]any{
						"type":        "string",
						"enum":        []string{"sync", "outbox"},
						"description": "sync sends immediately. outbox queues with retry, dedupe, and quiet hours.",
					},
					"dedupe_key": map[string]any{
						"type":        "string",
						"description": "Idempotency key scoped to the resolved channel, recipient, and agent. Delivery is at-least-once across a crash after a channel accepts a message but before the sent state is saved.",
					},
					"urgent": map[string]any{
						"type":        "boolean",
						"description": "Deliver during quiet hours. Only applies to outbox sends.",
					},
				},
				"required": []string{"channel", "to", "text"},
			},
		},
		{
			Name:        "fractalbot_schedule_followup",
			Description: "Schedule a one-shot follow-up for an agent. Pass delay (Go duration such as 2h) or at (RFC3339), agent, and prompt. An optional dedupe_key is scoped to that agent and returns its existing pending timer. Delivery is at-least-once: a crash after a runtime accepts work but before completion is persisted can replay it; pending inbox envelopes coalesce by timer ID.",
			Annotations: &mcpToolAnnotations{
				Title:           "Schedule FractalBot Follow-up",
				ReadOnlyHint:    false,
				DestructiveHint: false,
				IdempotentHint:  false,
				OpenWorldHint:   false,
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"delay":      map[string]any{"type": "string", "description": "Wait this long before delivery, as a Go duration (for example 2h or 30m)."},
					"at":         map[string]any{"type": "string", "description": "Deliver at this RFC3339 timestamp. Pass delay or at, not both."},
					"agent":      map[string]any{"type": "string", "description": "Configured agent that receives the follow-up."},
					"prompt":     map[string]any{"type": "string", "description": "Text delivered to the agent when the timer fires."},
					"dedupe_key": map[string]any{"type": "string", "description": "Optional key scoped to agent. A pending timer with this key is returned instead of creating a duplicate."},
				},
				"required": []string{"agent", "prompt"},
			},
		},
		{
			Name:        "fractalbot_list_followups",
			Description: "List pending one-shot follow-up timers. Optionally filter by agent.",
			Annotations: &mcpToolAnnotations{
				Title:           "List FractalBot Follow-ups",
				ReadOnlyHint:    true,
				DestructiveHint: false,
				IdempotentHint:  true,
				OpenWorldHint:   false,
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent": map[string]any{"type": "string", "description": "Only timers for this agent."},
				},
			},
		},
		{
			Name:        "fractalbot_cancel_followup",
			Description: "Cancel a pending one-shot follow-up by id or by an agent-scoped dedupe_key so it is not delivered.",
			Annotations: &mcpToolAnnotations{
				Title:           "Cancel FractalBot Follow-up",
				ReadOnlyHint:    false,
				DestructiveHint: false,
				IdempotentHint:  false,
				OpenWorldHint:   false,
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":         map[string]any{"type": "string", "description": "Timer id returned by schedule or list."},
					"agent":      map[string]any{"type": "string", "description": "Required when cancelling by dedupe_key."},
					"dedupe_key": map[string]any{"type": "string", "description": "Dedupe key of the pending timer. Pass id or dedupe_key, not both."},
				},
			},
		},
		{
			Name:        "fractalbot_gateway_health",
			Description: "Query the local FractalBot gateway /health endpoint to inspect uptime and channel status.",
			Annotations: &mcpToolAnnotations{
				Title:           "Check FractalBot Gateway Health",
				ReadOnlyHint:    true,
				DestructiveHint: false,
				IdempotentHint:  true,
				OpenWorldHint:   false,
			},
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "fractalbot_request_approval",
			Description: "Request a human Approve/Reject decision through Feishu or Telegram. This only records and routes the decision to the named agent; it never executes the proposed action.",
			Annotations: &mcpToolAnnotations{
				Title:           "Request FractalBot Approval",
				ReadOnlyHint:    false,
				DestructiveHint: false,
				IdempotentHint:  false,
				OpenWorldHint:   true,
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent":              map[string]any{"type": "string", "description": "Configured agent to wake when the human decides."},
					"channel":            map[string]any{"type": "string", "description": "Human approval channel (feishu, feishu.<name>, or telegram)."},
					"chat_id":            map[string]any{"type": "string", "description": "Target chat ID."},
					"receiver_id":        map[string]any{"type": "string", "description": "Feishu receiver App ID; required for a named/multi-bot Feishu channel."},
					"summary":            map[string]any{"type": "string", "description": "Concise description of the action requiring approval."},
					"expires_in_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 86400, "description": "Optional lifetime; defaults to 900 seconds."},
				},
				"required": []string{"agent", "channel", "chat_id", "summary"},
			},
		},
	}
}

func executeMCPTool(ctx context.Context, cfg *configv2.Config, name string, rawArgs json.RawMessage) mcpCallToolResult {
	switch name {
	case "fractalbot_send_message":
		var args struct {
			Channel      string   `json:"channel"`
			To           string   `json:"to"`
			Text         string   `json:"text"`
			ReceiverID   string   `json:"receiver_id"`
			ThreadTS     string   `json:"thread_ts"`
			Agent        string   `json:"agent"`
			Images       []string `json:"images"`
			Async        bool     `json:"async"`
			DeliveryMode string   `json:"delivery_mode"`
			DedupeKey    string   `json:"dedupe_key"`
			Urgent       bool     `json:"urgent"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpToolError(fmt.Sprintf("invalid arguments: %v", err))
		}
		channel := strings.TrimSpace(args.Channel)
		to := strings.TrimSpace(args.To)
		text := strings.TrimSpace(args.Text)
		if channel == "" {
			return mcpToolError("channel is required")
		}
		if to == "" {
			return mcpToolError("to is required")
		}
		var images []string
		for _, img := range args.Images {
			img = strings.TrimSpace(img)
			if img == "" {
				continue
			}
			if isSVGPath(img) {
				return mcpToolError(fmt.Sprintf("image %q is SVG; convert to PNG or JPEG before sending", img))
			}
			images = append(images, img)
		}
		if text == "" && len(images) == 0 {
			return mcpToolError("text or images is required")
		}
		extras := messageExtras{
			Async:        args.Async,
			DeliveryMode: strings.ToLower(strings.TrimSpace(args.DeliveryMode)),
			DedupeKey:    strings.TrimSpace(args.DedupeKey),
			Urgent:       args.Urgent,
		}
		if extras.DedupeKey != "" {
			if extras.DeliveryMode == configv2.DeliverySync {
				return mcpToolError("dedupe_key requires delivery_mode outbox")
			}
			extras.Async = true
		}
		if cfg != nil && strings.EqualFold(cfg.DeliveryMode, configv2.DeliveryOutbox) && extras.DeliveryMode != configv2.DeliverySync {
			extras.Async = true
		}
		if extras.Async && extras.DeliveryMode == configv2.DeliverySync {
			return mcpToolError("async conflicts with delivery_mode sync")
		}
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if extras.Async || extras.DeliveryMode == configv2.DeliveryOutbox {
			outcome, err := messageSendExtrasFn(
				sendCtx,
				cfg,
				channel,
				to,
				args.Text,
				strings.TrimSpace(args.ThreadTS),
				images,
				strings.TrimSpace(args.ReceiverID),
				strings.TrimSpace(args.Agent),
				extras,
			)
			if err != nil {
				return mcpToolError(err.Error())
			}
			switch outcome.Status {
			case "queued":
				note := ""
				if outcome.Deduped {
					note = " (duplicate suppressed)"
				}
				return mcpCallToolResult{
					Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("queued %s message to %s id %s%s", channel, to, outcome.ID, note)}},
				}
			case "dead":
				return mcpToolError("outbox entry is dead")
			default:
				if outcome.Deduped {
					return mcpCallToolResult{
						Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("already delivered %s message to %s id %s", channel, to, outcome.ID)}},
					}
				}
				return mcpCallToolResult{
					Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("sent %s message to %s", channel, to)}},
				}
			}
		}
		err := messageSendWithReceiverFn(
			sendCtx,
			cfg,
			channel,
			to,
			args.Text,
			strings.TrimSpace(args.ThreadTS),
			images,
			strings.TrimSpace(args.ReceiverID),
			strings.TrimSpace(args.Agent),
		)
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{
			Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("sent %s message to %s", channel, to)}},
		}

	case "fractalbot_schedule_followup":
		var scheduleArgs struct {
			Delay     string `json:"delay"`
			At        string `json:"at"`
			Agent     string `json:"agent"`
			Prompt    string `json:"prompt"`
			DedupeKey string `json:"dedupe_key"`
		}
		if err := json.Unmarshal(rawArgs, &scheduleArgs); err != nil {
			return mcpToolError(fmt.Sprintf("invalid arguments: %v", err))
		}
		if strings.TrimSpace(scheduleArgs.Agent) == "" {
			return mcpToolError("agent is required")
		}
		if strings.TrimSpace(scheduleArgs.Prompt) == "" {
			return mcpToolError("prompt is required")
		}
		if _, err := followup.ParseWhen(scheduleArgs.Delay, scheduleArgs.At, time.Now()); err != nil {
			return mcpToolError(err.Error())
		}
		timer, deduped, err := followupScheduleFn(ctx, cfg, strings.TrimSpace(scheduleArgs.Delay), strings.TrimSpace(scheduleArgs.At), strings.TrimSpace(scheduleArgs.Agent), scheduleArgs.Prompt, strings.TrimSpace(scheduleArgs.DedupeKey))
		if err != nil {
			return mcpToolError(err.Error())
		}
		encoded, err := json.Marshal(map[string]any{"status": "ok", "deduped": deduped, "timer": timer})
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{Content: []mcpTextContent{{Type: "text", Text: string(encoded)}}}

	case "fractalbot_list_followups":
		var listArgs struct {
			Agent string `json:"agent"`
		}
		if len(bytes.TrimSpace(rawArgs)) > 0 {
			if err := json.Unmarshal(rawArgs, &listArgs); err != nil {
				return mcpToolError(fmt.Sprintf("invalid arguments: %v", err))
			}
		}
		timers, err := followupListFn(ctx, cfg, strings.TrimSpace(listArgs.Agent))
		if err != nil {
			return mcpToolError(err.Error())
		}
		encoded, err := json.Marshal(map[string]any{"status": "ok", "timers": timers})
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{Content: []mcpTextContent{{Type: "text", Text: string(encoded)}}}

	case "fractalbot_cancel_followup":
		var cancelArgs struct {
			ID        string `json:"id"`
			Agent     string `json:"agent"`
			DedupeKey string `json:"dedupe_key"`
		}
		if err := json.Unmarshal(rawArgs, &cancelArgs); err != nil {
			return mcpToolError(fmt.Sprintf("invalid arguments: %v", err))
		}
		id := strings.TrimSpace(cancelArgs.ID)
		dedupe := strings.TrimSpace(cancelArgs.DedupeKey)
		if id == "" && dedupe == "" {
			return mcpToolError("id or dedupe_key is required")
		}
		if id != "" && dedupe != "" {
			return mcpToolError("pass only one of id or dedupe_key")
		}
		agent := strings.TrimSpace(cancelArgs.Agent)
		if dedupe != "" && agent == "" {
			return mcpToolError("agent is required with dedupe_key")
		}
		timer, err := followupCancelFn(ctx, cfg, id, agent, dedupe)
		if err != nil {
			return mcpToolError(err.Error())
		}
		encoded, err := json.Marshal(map[string]any{"status": "ok", "timer": timer})
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{Content: []mcpTextContent{{Type: "text", Text: string(encoded)}}}

	case "fractalbot_gateway_health":
		healthCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		body, err := mcpHealthFn(healthCtx, cfg)
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{
			Content: []mcpTextContent{{Type: "text", Text: body}},
		}

	case "fractalbot_request_approval":
		var args struct {
			Agent           string `json:"agent"`
			Channel         string `json:"channel"`
			ChatID          string `json:"chat_id"`
			ReceiverID      string `json:"receiver_id"`
			Summary         string `json:"summary"`
			ExpiresInSecond int64  `json:"expires_in_seconds"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpToolError(fmt.Sprintf("invalid arguments: %v", err))
		}
		if strings.TrimSpace(args.Agent) == "" || strings.TrimSpace(args.Channel) == "" || strings.TrimSpace(args.ChatID) == "" || strings.TrimSpace(args.Summary) == "" {
			return mcpToolError("agent, channel, chat_id and summary are required")
		}
		requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		approval, err := approvalRequestFn(requestCtx, cfg, strings.TrimSpace(args.Agent), strings.TrimSpace(args.Channel), strings.TrimSpace(args.ChatID), strings.TrimSpace(args.ReceiverID), strings.TrimSpace(args.Summary), args.ExpiresInSecond)
		if err != nil {
			return mcpToolError(err.Error())
		}
		return mcpCallToolResult{Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("approval %s is %s (expires %s)", approval.ApprovalID, approval.Status, approval.ExpiresAt)}}}

	default:
		return mcpToolError(fmt.Sprintf("unknown tool: %s", name))
	}
}

func mcpToolError(msg string) mcpCallToolResult {
	return mcpCallToolResult{
		Content: []mcpTextContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func fetchGatewayHealthViaAPI(ctx context.Context, cfg *configv2.Config) (string, error) {
	endpoint := gatewayAPIEndpoint(cfg, "/health")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("create health request: %w", err)
	}
	// Bypass HTTP_PROXY for loopback gateway requests.
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request %s failed: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway health HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body)), nil
}
