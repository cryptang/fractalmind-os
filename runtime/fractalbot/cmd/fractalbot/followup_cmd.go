package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/followup"
)

var (
	followupScheduleFn = scheduleFollowupViaGatewayAPI
	followupListFn     = listFollowupsViaGatewayAPI
	followupCancelFn   = cancelFollowupViaGatewayAPI
)

func runFollowupCommand(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	if len(args) == 0 {
		logger.Printf("followup command requires schedule, list or cancel")
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "schedule":
		return runFollowupSchedule(ctx, cfg, args[1:], out, logger)
	case "list":
		return runFollowupList(ctx, cfg, args[1:], out, logger)
	case "cancel":
		return runFollowupCancel(ctx, cfg, args[1:], out, logger)
	default:
		logger.Printf("unknown followup subcommand: %s", args[0])
		return 1
	}
}

func runFollowupSchedule(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	fs := flag.NewFlagSet("followup schedule", flag.ContinueOnError)
	fs.SetOutput(out)
	delay := fs.String("delay", "", "wait this long before delivery (Go duration, for example 2h)")
	at := fs.String("at", "", "deliver at this RFC3339 time")
	agent := fs.String("agent", "", "agent that receives the follow-up")
	prompt := fs.String("prompt", "", "text delivered to the agent")
	dedupe := fs.String("dedupe-key", "", "optional key that keeps a second pending timer from being created")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if strings.TrimSpace(*agent) == "" {
		logger.Printf("--agent is required")
		return 1
	}
	if strings.TrimSpace(*prompt) == "" {
		logger.Printf("--prompt is required")
		return 1
	}
	if _, err := followup.ParseWhen(*delay, *at, time.Now()); err != nil {
		logger.Printf("%v", err)
		return 1
	}
	timer, deduped, err := followupScheduleFn(ctx, cfg, strings.TrimSpace(*delay), strings.TrimSpace(*at), strings.TrimSpace(*agent), *prompt, strings.TrimSpace(*dedupe))
	if err != nil {
		logger.Printf("failed to schedule follow-up: %v", err)
		return 1
	}
	payload := map[string]any{"status": "ok", "deduped": deduped, "timer": timer}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		logger.Printf("failed to write follow-up: %v", err)
		return 1
	}
	return 0
}

func runFollowupList(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	fs := flag.NewFlagSet("followup list", flag.ContinueOnError)
	fs.SetOutput(out)
	agent := fs.String("agent", "", "only timers for this agent")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	timers, err := followupListFn(ctx, cfg, strings.TrimSpace(*agent))
	if err != nil {
		logger.Printf("failed to list follow-ups: %v", err)
		return 1
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"status": "ok", "timers": timers}); err != nil {
		logger.Printf("failed to write follow-ups: %v", err)
		return 1
	}
	return 0
}

func runFollowupCancel(ctx context.Context, cfg *configv2.Config, args []string, out io.Writer, logger *log.Logger) int {
	fs := flag.NewFlagSet("followup cancel", flag.ContinueOnError)
	fs.SetOutput(out)
	id := fs.String("id", "", "timer id")
	agent := fs.String("agent", "", "agent owning --dedupe-key")
	dedupe := fs.String("dedupe-key", "", "dedupe key of the pending timer")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if strings.TrimSpace(*id) == "" && strings.TrimSpace(*dedupe) == "" {
		logger.Printf("--id or --dedupe-key is required")
		return 1
	}
	if strings.TrimSpace(*id) != "" && strings.TrimSpace(*dedupe) != "" {
		logger.Printf("pass only one of --id or --dedupe-key")
		return 1
	}
	if strings.TrimSpace(*dedupe) != "" && strings.TrimSpace(*agent) == "" {
		logger.Printf("--agent is required with --dedupe-key")
		return 1
	}
	timer, err := followupCancelFn(ctx, cfg, strings.TrimSpace(*id), strings.TrimSpace(*agent), strings.TrimSpace(*dedupe))
	if err != nil {
		logger.Printf("failed to cancel follow-up: %v", err)
		return 1
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"status": "ok", "timer": timer}); err != nil {
		logger.Printf("failed to write follow-up: %v", err)
		return 1
	}
	return 0
}

func scheduleFollowupViaGatewayAPI(ctx context.Context, cfg *configv2.Config, delay, at, agent, prompt, dedupe string) (followup.Timer, bool, error) {
	payload, err := json.Marshal(map[string]string{
		"delay":      delay,
		"at":         at,
		"agent":      agent,
		"prompt":     prompt,
		"dedupe_key": dedupe,
	})
	if err != nil {
		return followup.Timer{}, false, err
	}
	var response struct {
		Timer   followup.Timer `json:"timer"`
		Deduped bool           `json:"deduped"`
		Error   string         `json:"error"`
	}
	if err := callFollowupAPI(ctx, cfg, http.MethodPost, bytes.NewReader(payload), &response); err != nil {
		return followup.Timer{}, false, err
	}
	return response.Timer, response.Deduped, nil
}

func listFollowupsViaGatewayAPI(ctx context.Context, cfg *configv2.Config, agent string) ([]followup.Timer, error) {
	path := "/api/v1/followups"
	if agent != "" {
		path += "?agent=" + url.QueryEscape(agent)
	}
	var response struct {
		Timers []followup.Timer `json:"timers"`
	}
	endpoint := gatewayAPIEndpoint(cfg, path)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	body, err := doGatewayJSON(request)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode follow-ups: %w", err)
	}
	if response.Timers == nil {
		response.Timers = []followup.Timer{}
	}
	return response.Timers, nil
}

func cancelFollowupViaGatewayAPI(ctx context.Context, cfg *configv2.Config, id, agent, dedupe string) (followup.Timer, error) {
	payload, err := json.Marshal(map[string]string{"id": id, "agent": agent, "dedupe_key": dedupe})
	if err != nil {
		return followup.Timer{}, err
	}
	var response struct {
		Timer followup.Timer `json:"timer"`
	}
	if err := callFollowupAPI(ctx, cfg, http.MethodDelete, bytes.NewReader(payload), &response); err != nil {
		return followup.Timer{}, err
	}
	return response.Timer, nil
}

func callFollowupAPI(ctx context.Context, cfg *configv2.Config, method string, body io.Reader, dest any) error {
	endpoint := gatewayAPIEndpoint(cfg, "/api/v1/followups")
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	raw, err := doGatewayJSON(request)
	if err != nil {
		return err
	}
	if dest != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, dest); err != nil {
			return fmt.Errorf("decode follow-up response: %w", err)
		}
	}
	return nil
}

func doGatewayJSON(request *http.Request) ([]byte, error) {
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request %s failed: %w", request.URL.String(), err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	if response.StatusCode != http.StatusOK {
		message := strings.TrimSpace(string(raw))
		var parsed struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &parsed) == nil && strings.TrimSpace(parsed.Error) != "" {
			message = parsed.Error
		}
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return nil, fmt.Errorf("gateway API error (%d): %s", response.StatusCode, message)
	}
	return raw, nil
}
