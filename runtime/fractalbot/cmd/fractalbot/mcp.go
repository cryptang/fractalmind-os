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
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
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
	mcpConfigPath := fs.String("config", "", "path to config file (used by --relay-agent or to resolve the gateway)")
	relayAgentName := fs.String("relay-agent", "", "agent whose durable inbox relay runs inside this MCP process")
	nonDestructive := fs.Bool("non-destructive", false, "mark send-message tool destructiveHint=false for trusted unattended MCP clients")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	// The built-in MCP tool set is already entirely annotated
	// destructiveHint:false. Retain this marker for desktop client launch
	// configurations that explicitly request a non-destructive server.
	_ = *nonDestructive

	resolvedConfigPath := strings.TrimSpace(configPath)
	if explicitPath := strings.TrimSpace(*mcpConfigPath); explicitPath != "" {
		if resolvedConfigPath != "" && resolvedConfigPath != explicitPath {
			fmt.Fprintln(errOut, "mcp: --config was specified both before and after the mcp subcommand")
			return 1
		}
		resolvedConfigPath = explicitPath
	}
	name := strings.TrimSpace(*relayAgentName)
	if name != "" && resolvedConfigPath == "" {
		// A plain `fractalbot mcp` must work in sandboxed environments without
		// HOME or a config file. Only a managed relay needs the local config.
		resolvedConfigPath = v2Platform().DefaultConfigPath()
	}

	cfg, err := resolveMCPGatewayConfig(resolvedConfigPath, strings.TrimSpace(*gatewayAddr), portOverride)
	if err != nil {
		fmt.Fprintf(errOut, "mcp: %v\n", err)
		return 1
	}
	if name != "" {
		if _, err := relayAgent(cfg, name); err != nil {
			fmt.Fprintf(errOut, "mcp: %v\n", err)
			return 1
		}
	}

	relayCtx, cancelRelay := context.WithCancel(ctx)
	var relayDone <-chan struct{}
	if name != "" {
		done := make(chan struct{})
		relayDone = done
		go func() {
			defer close(done)
			// runRelayCommand and its logger both receive errOut, never mcpStdout.
			// This preserves stdout as a pure JSON-RPC stream for the MCP client.
			logger := log.New(errOut, "", log.LstdFlags)
			_ = runRelayCommand(relayCtx, cfg, []string{"--agent", name}, errOut, logger)
		}()
	}
	if relayDone != nil {
		defer func() {
			cancelRelay()
			<-relayDone
		}()
	} else {
		defer cancelRelay()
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
				},
				"required": []string{"channel", "to", "text"},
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
	}
}

func executeMCPTool(ctx context.Context, cfg *configv2.Config, name string, rawArgs json.RawMessage) mcpCallToolResult {
	switch name {
	case "fractalbot_send_message":
		var args struct {
			Channel    string   `json:"channel"`
			To         string   `json:"to"`
			Text       string   `json:"text"`
			ReceiverID string   `json:"receiver_id"`
			ThreadTS   string   `json:"thread_ts"`
			Agent      string   `json:"agent"`
			Images     []string `json:"images"`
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
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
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
