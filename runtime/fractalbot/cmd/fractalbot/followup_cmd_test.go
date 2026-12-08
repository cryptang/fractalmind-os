package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strings"
	"testing"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/followup"
)

func TestFollowupCLIValidatesAndSchedules(t *testing.T) {
	cfg := &configv2.Config{}
	var output bytes.Buffer
	loggerOut := &bytes.Buffer{}
	logger := log.New(loggerOut, "", 0)
	if code := runFollowupSchedule(context.Background(), cfg, []string{"--agent", "xiaoyi"}, &output, logger); code != 1 || !strings.Contains(loggerOut.String(), "--prompt is required") {
		t.Fatalf("missing prompt: code=%d log=%q", code, loggerOut.String())
	}
	loggerOut.Reset()
	if code := runFollowupSchedule(context.Background(), cfg, []string{"--agent", "xiaoyi", "--prompt", "hi", "--delay", "2h", "--at", "2026-12-08T00:00:00Z"}, &output, logger); code != 1 || !strings.Contains(loggerOut.String(), "only one") {
		t.Fatalf("both times: code=%d log=%q", code, loggerOut.String())
	}

	orig := followupScheduleFn
	t.Cleanup(func() { followupScheduleFn = orig })
	followupScheduleFn = func(_ context.Context, _ *configv2.Config, delay, at, agent, prompt, dedupe string) (followup.Timer, bool, error) {
		if delay != "2h" || at != "" || agent != "xiaoyi" || prompt != "recheck" || dedupe != "job" {
			t.Fatalf("schedule args: %s %s %s %s %s", delay, at, agent, prompt, dedupe)
		}
		return followup.Timer{ID: "abc", Agent: agent, Prompt: prompt, DedupeKey: dedupe, Status: followup.StatusPending}, false, nil
	}
	output.Reset()
	loggerOut.Reset()
	if code := runFollowupSchedule(context.Background(), cfg, []string{"--delay", "2h", "--agent", "xiaoyi", "--prompt", "recheck", "--dedupe-key", "job"}, &output, logger); code != 0 {
		t.Fatalf("schedule code=%d log=%q", code, loggerOut.String())
	}
	var payload struct {
		Status string         `json:"status"`
		Timer  followup.Timer `json:"timer"`
	}
	if err := json.Unmarshal(output.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Status != "ok" || payload.Timer.ID != "abc" {
		t.Fatalf("payload: %+v", payload)
	}

	if code := runFollowupCancel(context.Background(), cfg, nil, &output, logger); code != 1 {
		t.Fatalf("cancel without id: %d", code)
	}
}

func TestMCPFollowupToolValidation(t *testing.T) {
	origIn, origOut := mcpStdin, mcpStdout
	origSchedule := followupScheduleFn
	origList := followupListFn
	origCancel := followupCancelFn
	t.Cleanup(func() {
		mcpStdin, mcpStdout = origIn, origOut
		followupScheduleFn = origSchedule
		followupListFn = origList
		followupCancelFn = origCancel
	})
	var scheduled []string
	followupScheduleFn = func(_ context.Context, _ *configv2.Config, delay, at, agent, prompt, dedupe string) (followup.Timer, bool, error) {
		scheduled = []string{delay, at, agent, prompt, dedupe}
		return followup.Timer{ID: "tid", Agent: agent, Prompt: prompt, Status: followup.StatusPending}, false, nil
	}
	followupListFn = func(context.Context, *configv2.Config, string) ([]followup.Timer, error) {
		return []followup.Timer{{ID: "tid", Agent: "xiaoyi", Status: followup.StatusPending}}, nil
	}
	followupCancelFn = func(_ context.Context, _ *configv2.Config, id, agent, dedupe string) (followup.Timer, error) {
		if id != "" || agent != "xiaoyi" || dedupe != "job" {
			t.Fatalf("cancel %q %q %q", id, agent, dedupe)
		}
		return followup.Timer{ID: "tid", Status: followup.StatusCancelled, DedupeKey: dedupe}, nil
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fractalbot_schedule_followup","arguments":{"agent":"xiaoyi"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fractalbot_schedule_followup","arguments":{"delay":"2h","at":"2026-12-08T00:00:00Z","agent":"xiaoyi","prompt":"hi"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"fractalbot_schedule_followup","arguments":{"delay":"2h","agent":"xiaoyi","prompt":"recheck","dedupe_key":"job"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"fractalbot_list_followups","arguments":{"agent":"xiaoyi"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"fractalbot_cancel_followup","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"fractalbot_cancel_followup","arguments":{"agent":"xiaoyi","dedupe_key":"job"}}}`,
	}, "\n") + "\n"
	var stdout, stderr bytes.Buffer
	mcpStdin = strings.NewReader(input)
	mcpStdout = &stdout
	if code := runWithContext(context.Background(), []string{"mcp", "--gateway", "127.0.0.1:18789"}, &stderr); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("responses: %d\n%s", len(lines), stdout.String())
	}
	isError := func(i int) bool {
		var resp map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &resp); err != nil {
			t.Fatal(err)
		}
		result, _ := resp["result"].(map[string]any)
		return result["isError"] == true
	}
	if !isError(0) || !isError(1) || isError(2) || isError(3) || !isError(4) || isError(5) {
		t.Fatalf("error flags: %v %v %v %v %v %v\n%s", isError(0), isError(1), isError(2), isError(3), isError(4), isError(5), stdout.String())
	}
	if len(scheduled) != 5 || scheduled[0] != "2h" || scheduled[2] != "xiaoyi" || scheduled[3] != "recheck" || scheduled[4] != "job" {
		t.Fatalf("scheduled: %#v", scheduled)
	}
}
