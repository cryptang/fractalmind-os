package router

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/pkg/localruntime"
)

func TestEnqueueDurableWritesOneInboxFile(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "xiaoyi")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(home, "data")
	yaml := `version: 2
dataDir: ` + dataDir + `
channels:
  feishu:
    main: {appId: cli_x, appSecret: secret:feishu-main}
agents:
  xiaoyi:
    workspace: ` + workspace + `
    runtime: claudeDesktop
    channels: [feishu.main]
`
	p := configv2.HostPlatform()
	p.GOOS = "darwin"
	cfg, err := configv2.Parse([]byte(yaml), p)
	if err != nil {
		t.Fatal(err)
	}
	rt := New(cfg, nil)
	due := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	if err := rt.EnqueueDurable(context.Background(), "xiaoyi", "abc123", due, "recheck the build"); err != nil {
		t.Fatal(err)
	}
	if err := rt.EnqueueDurable(context.Background(), "xiaoyi", "abc123", due, "recheck the build"); err != nil {
		t.Fatal(err)
	}
	inbox := cfg.Paths().Inbox("xiaoyi")
	entries, err := os.ReadDir(inbox)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".json" {
			names = append(names, entry.Name())
		}
	}
	if len(names) != 1 {
		t.Fatalf("inbox files: %v", names)
	}
	env, prompt, err := localruntime.ReadInboxFile(filepath.Join(inbox, names[0]))
	if err != nil {
		t.Fatal(err)
	}
	if prompt != "recheck the build" || env.Source != "followup" || env.Channel != "followup" || env.CoalesceKey != "followup:abc123" || env.SelectedAgent != "xiaoyi" {
		t.Fatalf("envelope: %+v prompt=%q", env, prompt)
	}
}
