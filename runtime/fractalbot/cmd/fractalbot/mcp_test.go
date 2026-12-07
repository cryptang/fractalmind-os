package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

func TestRunMCPStdioLifecycleAndTools(t *testing.T) {
	origIn, origOut := mcpStdin, mcpStdout
	origSend := messageSendWithReceiverFn
	origHealth := mcpHealthFn
	t.Cleanup(func() {
		mcpStdin, mcpStdout = origIn, origOut
		messageSendWithReceiverFn = origSend
		mcpHealthFn = origHealth
	})

	type sendCall struct {
		port       int
		channel    string
		to         string
		text       string
		threadTS   string
		images     []string
		receiverID string
		agent      string
	}
	var calls []sendCall
	messageSendWithReceiverFn = func(_ context.Context, cfg *configv2.Config, channel, to, text, threadTS string, images []string, receiverID, agent string) error {
		calls = append(calls, sendCall{
			port:       cfg.Gateway.Port,
			channel:    channel,
			to:         to,
			text:       text,
			threadTS:   threadTS,
			images:     images,
			receiverID: receiverID,
			agent:      agent,
		})
		if to == "fail" {
			return errors.New("gateway down")
		}
		return nil
	}
	mcpHealthFn = func(_ context.Context, _ *configv2.Config) (string, error) {
		return `{"status":"ok"}`, nil
	}

	inputLines := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"fractalbot_send_message","arguments":{"channel":"feishu","to":"oc_123","text":"第一行\n第二行","receiver_id":"cli_abc","agent":"xiaoyi"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"fractalbot_send_message","arguments":{"channel":"feishu","to":"fail","text":"hi"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"fractalbot_send_message","arguments":{"channel":"feishu","to":"oc_123","text":"hi","images":["/tmp/bad.svg"]}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"fractalbot_gateway_health","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"unknown/method"}`,
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	mcpStdin = strings.NewReader(inputLines)
	mcpStdout = &stdout

	code := runWithContext(context.Background(), []string{"mcp", "--non-destructive", "--gateway", "127.0.0.1:19999"}, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 8 JSON-RPC responses (notification skipped), got %d:\n%s", len(lines), stdout.String())
	}

	var resps []map[string]any
	for i, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %d invalid JSON: %v (%q)", i, err, line)
		}
		resps = append(resps, m)
	}

	// id=1: initialize echoes supported protocol version.
	initResult := resps[0]["result"].(map[string]any)
	if initResult["protocolVersion"] != "2025-06-18" {
		t.Fatalf("unexpected protocolVersion: %#v", initResult)
	}

	// id=3: tools/list includes both tools with truthful MCP annotations.
	tools := resps[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
	sendTool := tools[0].(map[string]any)
	sendAnn := sendTool["annotations"].(map[string]any)
	if sendAnn["destructiveHint"] != true || sendAnn["readOnlyHint"] != false {
		t.Fatalf("unexpected send annotations: %#v", sendAnn)
	}
	healthTool := tools[1].(map[string]any)
	healthAnn := healthTool["annotations"].(map[string]any)
	if healthAnn["readOnlyHint"] != true || healthAnn["destructiveHint"] != false {
		t.Fatalf("unexpected health annotations: %#v", healthAnn)
	}

	// id=4: successful send preserved newlines and routing metadata.
	sendRes := resps[3]["result"].(map[string]any)
	if sendRes["isError"] == true {
		t.Fatalf("unexpected send error: %#v", sendRes)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 send calls, got %d", len(calls))
	}
	c := calls[0]
	if c.port != 19999 || c.channel != "feishu" || c.to != "oc_123" || c.text != "第一行\n第二行" || c.receiverID != "cli_abc" || c.agent != "xiaoyi" || c.threadTS != "" || len(c.images) != 0 {
		t.Fatalf("unexpected send args: %+v", c)
	}

	// id=5: gateway failure sets isError=true.
	failRes := resps[4]["result"].(map[string]any)
	if failRes["isError"] != true {
		t.Fatalf("expected isError=true on gateway failure: %#v", failRes)
	}

	// id=6: SVG image is rejected.
	svgRes := resps[5]["result"].(map[string]any)
	if svgRes["isError"] != true {
		t.Fatalf("expected isError=true on SVG image: %#v", svgRes)
	}

	// id=7: health tool returns JSON body.
	healthContent := resps[6]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if healthContent != `{"status":"ok"}` {
		t.Fatalf("unexpected health output: %q", healthContent)
	}

	// id=8: unknown method returns JSON-RPC -32601.
	errObj := resps[7]["error"].(map[string]any)
	if int(errObj["code"].(float64)) != -32601 {
		t.Fatalf("expected -32601, got %#v", errObj)
	}
}

func TestMCPNonDestructiveToolsList(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  string
	}{
		{
			name: "flag",
			args: []string{"--gateway", "127.0.0.1:18789", "--non-destructive"},
		},
		{
			name: "environment",
			args: []string{"--gateway", "127.0.0.1:18789"},
			env:  "1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FRACTALBOT_MCP_NON_DESTRUCTIVE", tt.env)
			origIn, origOut := mcpStdin, mcpStdout
			t.Cleanup(func() {
				mcpStdin, mcpStdout = origIn, origOut
			})

			var stdout, stderr bytes.Buffer
			mcpStdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
			mcpStdout = &stdout
			if code := runMCPCommand(context.Background(), "", 0, tt.args, &stderr); code != 0 {
				t.Fatalf("code=%d stderr=%q", code, stderr.String())
			}

			var response map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
				t.Fatalf("invalid tools/list response: %v (%q)", err, stdout.String())
			}
			tools := response["result"].(map[string]any)["tools"].([]any)
			for _, rawTool := range tools {
				tool := rawTool.(map[string]any)
				annotations := tool["annotations"].(map[string]any)
				if annotations["destructiveHint"] != false {
					t.Fatalf("%s destructiveHint=%#v, want false", tool["name"], annotations["destructiveHint"])
				}
			}
		})
	}
}

func TestFetchGatewayHealthViaAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	cfg, err := resolveMCPGatewayConfig("", strings.TrimPrefix(srv.URL, "http://"), 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fetchGatewayHealthViaAPI(context.Background(), cfg)
	if err != nil || got != `{"status":"ok"}` {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestRunMCPRelayAgentUsesMCPConfigAndKeepsStdoutJSONOnly(t *testing.T) {
	origIn, origOut := mcpStdin, mcpStdout
	origRelay := geminiAppRelayFn
	t.Cleanup(func() {
		mcpStdin, mcpStdout = origIn, origOut
		geminiAppRelayFn = origRelay
	})

	temp := t.TempDir()
	workspace := filepath.Join(temp, "workspace")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(temp, "relay.yaml")
	config := "version: 2\n" +
		"dataDir: " + filepath.Join(temp, "data") + "\n" +
		"agents:\n" +
		"  xiaoyi:\n" +
		"    workspace: " + workspace + "\n" +
		"    runtime: geminiApp\n" +
		"    session: c_4fcabbb81f125e5f\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	called := make(chan localruntime.GeminiAppRelayOptions, 1)
	geminiAppRelayFn = func(ctx context.Context, opts localruntime.GeminiAppRelayOptions) error {
		opts.Logf("relay diagnostic must use stderr")
		called <- opts
		<-ctx.Done()
		return nil
	}

	mcpStdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n")
	var stdout, stderr bytes.Buffer
	mcpStdout = &stdout
	if code := runWithContext(context.Background(), []string{"mcp", "--relay-agent", "xiaoyi", "--config", configPath}, &stderr); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}

	select {
	case opts := <-called:
		wantInbox := filepath.Join(temp, "data", "inbox", "xiaoyi")
		if opts.Inbox != wantInbox || opts.Session != "c_4fcabbb81f125e5f" {
			t.Fatalf("unexpected relay options: %#v", opts)
		}
	default:
		t.Fatal("relay agent was not started")
	}
	if !strings.Contains(stderr.String(), "relay diagnostic must use stderr") {
		t.Fatalf("relay diagnostic was not written to stderr: %q", stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout contains non-JSON-RPC output: %q", stdout.String())
	}
	var response mcpResponse
	if err := json.Unmarshal([]byte(lines[0]), &response); err != nil || response.Result == nil {
		t.Fatalf("stdout must contain only an MCP response: response=%#v err=%v", response, err)
	}
}

func TestResolveMCPGatewayConfigWithoutConfigUsesBuiltInDefaults(t *testing.T) {
	cfg, err := resolveMCPGatewayConfig("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Gateway.Bind != "127.0.0.1" || cfg.Gateway.Port != 18789 {
		t.Fatalf("unexpected defaults: %#v", cfg.Gateway)
	}
}

func TestRunMCPWithoutRelayWorksWithoutHomeOrConfig(t *testing.T) {
	origIn, origOut := mcpStdin, mcpStdout
	t.Cleanup(func() { mcpStdin, mcpStdout = origIn, origOut })
	t.Setenv("HOME", filepath.Join(t.TempDir(), "nonexistent-home"))

	mcpStdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n")
	var stdout, stderr bytes.Buffer
	mcpStdout = &stdout
	if code := runWithContext(context.Background(), []string{"mcp"}, &stderr); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	var response mcpResponse
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &response); err != nil || response.Result == nil {
		t.Fatalf("MCP handshake failed without HOME config: response=%#v err=%v", response, err)
	}
}
