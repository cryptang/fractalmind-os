package configv2

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/secrets"
)

const threadID = "01a15669-badd-7c31-b094-660961b49af7"

type fixture struct {
	home, xiaoyi, burry string
	platform            Platform
}

func newFixture(t *testing.T, goos string) fixture {
	t.Helper()
	home := t.TempDir()
	f := fixture{home: home, xiaoyi: filepath.Join(home, "xiaoyi-clawd"), burry: filepath.Join(home, "burry-claw")}
	for _, dir := range []string{f.xiaoyi, filepath.Join(f.burry, "tasks")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.burry, "tasks", "radar.md"), []byte("check BTC"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.platform = HostPlatform()
	f.platform.GOOS = goos
	f.platform.Home = home
	f.platform.Getenv = func(string) string { return "" }
	return f
}

// localConfig mirrors this machine's intended V2 configuration.
const localConfig = `version: 2
dataDir: ~/.fractalbot
timezone: Asia/Shanghai
channels:
  feishu:
    xiaoyi:
      appId: cli_xiaoyi
      appSecret: secret:feishu-xiaoyi
      allowedUsers: [ou_owner]
    burry:
      appId: cli_burry
      appSecret: secret:feishu-burry
  telegram:
    main:
      botToken: secret:telegram-main
      allowedUsers: [5088760910]
      default: xiaoyi
  imessage:
    main:
      recipient: "+8600000000000"
      default: xiaoyi
agents:
  xiaoyi:
    workspace: ~/xiaoyi-clawd
    runtime: codexApp
    session: ` + threadID + `
    channels: [feishu.xiaoyi, telegram.main, imessage.main]
  xiaoyi-desktop:
    workspace: ~/xiaoyi-clawd
    runtime: claudeDesktop
  burry:
    workspace: ~/burry-claw
    runtime: agentManager
    channels: [feishu.burry, telegram.main, imessage.main]
schedules:
  maxConcurrent: 3
  jobs:
    xiaoyi-heartbeat:
      agent: xiaoyi-desktop
      cron: "11 * * * *"
      backoff: {idle: "11 */3 * * *", deep-idle: "11 9 * * *"}
      resetOnInbound: true
      prompt: Read HEARTBEAT.md and follow it.
    burry-btc-risk-radar:
      agent: burry
      cron: "5 */2 * * *"
      promptFile: tasks/radar.md
`

func TestParseLocalConfig(t *testing.T) {
	f := newFixture(t, "darwin")
	cfg, err := Parse([]byte(localConfig), f.platform)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.DataDir != filepath.Join(f.home, ".fractalbot") || cfg.Gateway.Bind != "127.0.0.1" || cfg.Gateway.Port != 18789 {
		t.Fatalf("defaults: %+v %+v", cfg.DataDir, cfg.Gateway)
	}
	if got := cfg.Agents["burry"]; got.Session != "main" || got.Workspace != f.burry {
		t.Fatalf("burry agent: %+v", got)
	}
	if got := cfg.AgentManagerScript(cfg.Agents["burry"]); got != filepath.Join(f.burry, ".claude/skills/agent-manager/scripts/main.py") {
		t.Fatalf("script: %s", got)
	}
	if got := strings.Join(cfg.AgentsFor("telegram.main"), ","); got != "burry,xiaoyi" {
		t.Fatalf("telegram.main agents: %s", got)
	}
	if got := strings.Join(cfg.SecretNames(), ","); got != "feishu-burry,feishu-xiaoyi,telegram-main" {
		t.Fatalf("secret names: %s", got)
	}
	paths := cfg.Paths()
	if paths.Inbox("xiaoyi-desktop") != filepath.Join(f.home, ".fractalbot", "inbox", "xiaoyi-desktop") ||
		paths.ChannelState("feishu", "xiaoyi") != filepath.Join(f.home, ".fractalbot", "state", "channels", "feishu-xiaoyi.json") ||
		paths.Timers() != filepath.Join(f.home, ".fractalbot", "timers") ||
		paths.Outbox() != filepath.Join(f.home, ".fractalbot", "outbox") {
		t.Fatalf("derived paths: inbox=%s channel=%s timers=%s outbox=%s", paths.Inbox("xiaoyi-desktop"), paths.ChannelState("feishu", "xiaoyi"), paths.Timers(), paths.Outbox())
	}
	if cfg.DeliveryMode != DeliverySync || cfg.Outbox.MaxAttempts != DefaultOutboxMaxAttempts {
		t.Fatalf("delivery defaults: %+v", cfg.Outbox)
	}
}

func TestOutboxAndQuietHoursConfig(t *testing.T) {
	f := newFixture(t, "darwin")
	extra := `
deliveryMode: outbox
outbox:
  maxAttempts: 4
  baseDelay: 100ms
  maxDelay: 2s
quietHours:
  - channel: telegram
    agent: xiaoyi
    timezone: Asia/Shanghai
    start: "22:00"
    end: "08:00"
`
	cfg, err := Parse([]byte(localConfig+extra), f.platform)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DeliveryMode != DeliveryOutbox || cfg.Outbox.MaxAttempts != 4 || len(cfg.QuietHours) != 1 || cfg.QuietHours[0].Channel != "telegram" {
		t.Fatalf("parsed delivery: mode=%s outbox=%+v quiet=%+v", cfg.DeliveryMode, cfg.Outbox, cfg.QuietHours)
	}
	attempts, base, maxDelay := cfg.OutboxRetry()
	if attempts != 4 || base != 100*time.Millisecond || maxDelay != 2*time.Second {
		t.Fatalf("retry budget: %d %s %s", attempts, base, maxDelay)
	}
	for _, extra := range []string{
		"\ndeliveryMode: queue\n",
		"\noutbox: {maxAttempts: 4, baseDelay: 2s, maxDelay: 1s}\n",
		"\nquietHours: [{agent: nobody, start: \"22:00\", end: \"08:00\"}]\n",
		"\nquietHours: [{channel: telegram.main, start: \"25:00\", end: \"08:00\"}]\n",
		"\nquietHours: [{start: \"09:00\", end: \"09:00\"}]\n",
	} {
		if _, err := Parse([]byte(localConfig+extra), f.platform); err == nil {
			t.Fatalf("accepted invalid config %q", extra)
		}
	}
}

func TestRejectsVersion1WithRewrites(t *testing.T) {
	v1 := `agents:
  router: ohMyCode
  ohMyCode:
    enabled: true
    targets:
      burry: {receivers: [{channel: feishu, receiverId: cli_x}]}
  heartbeat:
    jobs: [{id: a, runtime: claudeDesktop, agent: main, text: hi}]
channels:
  feishu:
    enabled: true
    bots: {burry: {appId: x, appSecret: plaintext-value}}
`
	_, err := Parse([]byte(v1), newFixture(t, "darwin").platform)
	if err == nil {
		t.Fatal("expected a version 1 error")
	}
	for _, want := range []string{"version 1", "agents.router was removed", "channels.feishu.bots.<name> is now", "schedules.jobs", "text is now prompt"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "plaintext-value") {
		t.Fatalf("error echoes a secret: %v", err)
	}
	if _, err := Parse([]byte("version: 1\n"), newFixture(t, "darwin").platform); err == nil || !strings.Contains(err.Error(), "unsupported version") {
		t.Fatalf("version 1: %v", err)
	}
}

func TestUnknownFieldAndPlaintextSecret(t *testing.T) {
	f := newFixture(t, "darwin")
	withText := strings.Replace(localConfig, "prompt: Read HEARTBEAT.md and follow it.", "text: Read HEARTBEAT.md", 1)
	if _, err := Parse([]byte(withText), f.platform); err == nil || !strings.Contains(err.Error(), `unknown field "text" (text is now prompt`) {
		t.Fatalf("unknown field: %v", err)
	}
	plain := strings.Replace(localConfig, "secret:telegram-main", "1234:plaintext-token-value", 1)
	_, err := Parse([]byte(plain), f.platform)
	if err == nil || !strings.Contains(err.Error(), "secret reference") || strings.Contains(err.Error(), "plaintext-token-value") {
		t.Fatalf("plaintext secret: %v", err)
	}
}

func TestValidationProblems(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"unbound channel", "channels: [feishu.burry, telegram.main, imessage.main]", "channels: [telegram.main, imessage.main]", "channels.feishu.burry: no agent receives this channel"},
		{"shared without default", "      default: xiaoyi\nagents:", "agents:", "channels.imessage.main.default: required because burry, xiaoyi share"},
		{"default not bound", "      allowedUsers: [5088760910]\n      default: xiaoyi", "      allowedUsers: [5088760910]\n      default: xiaoyi-desktop", "channels.telegram.main.default: xiaoyi-desktop is not bound"},
		{"unknown channel ref", "[feishu.xiaoyi, telegram.main", "[feishu.xioayi, feishu.xiaoyi, telegram.main", "feishu.xioayi is not configured"},
		{"codex session", "session: " + threadID, "session: main", "need the Codex thread ID"},
		{"missing workspace", "~/burry-claw", "~/nowhere", "agents.burry.workspace"},
		{"relative workspace", "~/burry-claw", "burry-claw", "must be an absolute path"},
		{"both prompts", "promptFile: tasks/radar.md", "promptFile: tasks/radar.md\n      prompt: x", "set exactly one of prompt and promptFile"},
		{"prompt escapes", "promptFile: tasks/radar.md", "promptFile: ../secret.md", "must be a path inside the agent's workspace"},
		{"prompt missing", "promptFile: tasks/radar.md", "promptFile: tasks/none.md", "does not exist"},
		{"heartbeatRun runtime", "      resetOnInbound: true\n", "      resetOnInbound: true\n      mode: heartbeatRun\n", "heartbeatRun needs an agentManager or deepseekHarness agent"},
		{"bad cron", `cron: "5 */2 * * *"`, `cron: "61 * * * *"`, "schedules.jobs.burry-btc-risk-radar.cron"},
		{"unknown job agent", "agent: burry\n", "agent: bury\n", `"bury" is not a configured agent`},
	}
	f := newFixture(t, "darwin")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(localConfig, tc.from) {
				t.Fatalf("fixture lacks %q", tc.from)
			}
			_, err := Parse([]byte(strings.Replace(localConfig, tc.from, tc.to, 1)), f.platform)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestPlatformAvailability(t *testing.T) {
	f := newFixture(t, "linux")
	_, err := Parse([]byte(localConfig), f.platform)
	if err == nil {
		t.Fatal("expected Linux problems")
	}
	for _, want := range []string{"iMessage is only available on macOS", "codexApp needs the desktop app", "claudeDesktop needs the desktop app"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in %v", want, err)
		}
	}
	f = newFixture(t, "windows")
	f.platform.ExpandPath("C:/x") // compile check of the Windows branch below
	if got, err := f.platform.ExpandPath("C:/Users/me/bot"); err != nil || got != `C:\Users\me\bot` {
		t.Fatalf("windows path: %q %v", got, err)
	}
	if _, err := f.platform.ExpandPath("relative/bot"); err == nil {
		t.Fatal("windows relative path accepted")
	}
}

func TestDeepSeekHarnessRuntime(t *testing.T) {
	f := newFixture(t, "darwin")
	withHarness := strings.Replace(localConfig, "agents:\n", `runtimes:
  deepseekHarness:
    cdpEndpoint: http://127.0.0.1:9224
agents:
  harness:
    workspace: ~/xiaoyi-clawd
    runtime: deepseekHarness
    session: session-12345678-1234-1234-1234-123456789abc
`, 1)
	cfg, err := Parse([]byte(withHarness), f.platform)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Agents["harness"].Runtime; got != RuntimeDeepSeekHarness {
		t.Fatalf("runtime: %q", got)
	}
	withBridge := strings.Replace(withHarness, "cdpEndpoint: http://127.0.0.1:9224", "bridgeSocket: ~/.dsh/run/fractalbot.sock", 1)
	cfg, err = Parse([]byte(withBridge), f.platform)
	if err != nil {
		t.Fatalf("bridge-only runtime: %v", err)
	}
	if got := cfg.Runtimes.DeepSeekHarness.BridgeSocket; got != filepath.Join(f.home, ".dsh", "run", "fractalbot.sock") {
		t.Fatalf("bridge socket: %q", got)
	}
	withCompletion := strings.Replace(withBridge, "bridgeSocket: ~/.dsh/run/fractalbot.sock", "bridgeSocket: ~/.dsh/run/fractalbot.sock\n    completionTimeoutSeconds: 2700", 1)
	cfg, err = Parse([]byte(withCompletion), f.platform)
	if err != nil || cfg.Runtimes.DeepSeekHarness.CompletionTimeoutSeconds != 2700 {
		t.Fatalf("completion timeout: %d %v", cfg.Runtimes.DeepSeekHarness.CompletionTimeoutSeconds, err)
	}
	withHeartbeat := strings.Replace(withBridge, "agent: burry\n      cron: \"5 */2 * * *\"\n      promptFile: tasks/radar.md", `agent: harness
      cron: "5 */2 * * *"
      mode: heartbeatRun`, 1)
	if _, err := Parse([]byte(withHeartbeat), f.platform); err != nil {
		t.Fatalf("deepseek heartbeatRun: %v", err)
	}
	missingTransport := strings.Replace(withHarness, "    cdpEndpoint: http://127.0.0.1:9224\n", "", 1)
	if _, err := Parse([]byte(missingTransport), f.platform); err == nil || !strings.Contains(err.Error(), "bridgeSocket or cdpEndpoint") {
		t.Fatalf("missing DSH transport: %v", err)
	}

	invalidEndpoint := strings.Replace(withHarness, "http://127.0.0.1:9224", "http://192.168.1.2:9224", 1)
	if _, err := Parse([]byte(invalidEndpoint), f.platform); err == nil || !strings.Contains(err.Error(), "must use localhost") {
		t.Fatalf("non-loopback endpoint: %v", err)
	}
	invalidSession := strings.Replace(withHarness, "session: session-12345678-1234-1234-1234-123456789abc", "session: main", 1)
	if _, err := Parse([]byte(invalidSession), f.platform); err == nil || !strings.Contains(err.Error(), "need the DeepSeek Harness session ID") {
		t.Fatalf("invalid session: %v", err)
	}
}

func TestDefaultDirectories(t *testing.T) {
	env := map[string]string{"XDG_STATE_HOME": "/x/state", "LOCALAPPDATA": `C:\Users\me\AppData\Local`, "APPDATA": `C:\Users\me\AppData\Roaming`}
	for _, tc := range []struct{ goos, config, data string }{
		{"darwin", "/home/me/.config/fractalbot/config.yaml", "/home/me/Library/Application Support/FractalBot"},
		{"linux", "/home/me/.config/fractalbot/config.yaml", "/x/state/fractalbot"},
		{"windows", `C:\Users\me\AppData\Roaming\FractalBot\config.yaml`, `C:\Users\me\AppData\Local\FractalBot`},
	} {
		p := Platform{GOOS: tc.goos, Home: "/home/me", Getenv: func(k string) string { return env[k] }}
		if p.DefaultConfigPath() != tc.config || p.DefaultDataDir() != tc.data {
			t.Fatalf("%s: %s %s", tc.goos, p.DefaultConfigPath(), p.DefaultDataDir())
		}
	}
}

func TestCheckReportsSecretsWithoutValues(t *testing.T) {
	f := newFixture(t, "darwin")
	cfg, err := Parse([]byte(strings.Replace(localConfig, "timezone: Asia/Shanghai", "timezone: Asia/Shanghai\nsecrets: {store: env}", 1)), f.platform)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Path = "config.yaml"
	vars := map[string]string{
		secrets.EnvVar("feishu-xiaoyi"): "value-xiaoyi-123",
		secrets.EnvVar("feishu-burry"):  "value-burry-123",
	}
	opts := CheckOptions{
		Secrets: secrets.Environment{GOOS: "darwin", LookupEnv: func(k string) (string, bool) { v, ok := vars[k]; return v, ok }, Exists: func(string) bool { return false }},
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "", errors.New("not found")
			}
			return "/usr/bin/" + name, nil
		},
	}
	rep := Check(cfg, opts)
	var out bytes.Buffer
	rep.Write(&out)
	text := out.String()
	if rep.OK() || !strings.Contains(text, "telegram-main [env]: missing, used by telegram.main") ||
		!strings.Contains(text, `runtimes.codexApp.codex: "codex" was not found`) ||
		!strings.Contains(text, "telegram.main -> burry, xiaoyi (shared, default xiaoyi)") {
		t.Fatalf("report:\n%s", text)
	}
	if strings.Contains(text, "value-xiaoyi-123") {
		t.Fatalf("report prints a secret value:\n%s", text)
	}
	vars[secrets.EnvVar("telegram-main")] = "value-telegram-123"
	opts.LookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	if rep := Check(cfg, opts); !rep.OK() {
		t.Fatalf("expected OK, got %v", rep.Problems)
	}
}

func TestExampleConfigParses(t *testing.T) {
	data, err := os.ReadFile("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := Platform{GOOS: "darwin", Home: "/home/me", Getenv: func(string) string { return "" },
		DirExists: func(string) bool { return true }, FileExists: func(string) bool { return true }}
	cfg, err := Parse(data, p)
	if err != nil {
		t.Fatalf("config.example.yaml: %v", err)
	}
	if cfg.DataDir != "/home/me/.fractalbot" || len(cfg.Schedules.Jobs) != 2 {
		t.Fatalf("example: %+v", cfg)
	}
}

func TestDocExampleParses(t *testing.T) {
	data, err := os.ReadFile("../../docs/config-v2.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	_, after, ok := strings.Cut(doc, "## Example\n\n```yaml\n")
	if !ok {
		t.Fatal("docs/config-v2.md has no Example section")
	}
	example, _, _ := strings.Cut(after, "```")
	p := Platform{GOOS: "darwin", Home: "/home/me", Getenv: func(string) string { return "" },
		DirExists: func(string) bool { return true }, FileExists: func(string) bool { return true }}
	cfg, err := Parse([]byte(example), p)
	if err != nil {
		t.Fatalf("docs/config-v2.md example: %v", err)
	}
	if len(cfg.Agents) != 3 || len(cfg.Schedules.Jobs) != 2 {
		t.Fatalf("example: %d agents, %d jobs", len(cfg.Agents), len(cfg.Schedules.Jobs))
	}
}

func TestReadmeExampleParses(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(data), "```yaml\nversion: 2\n")
	if !ok {
		t.Fatal("README.md has no configuration example")
	}
	example, _, _ := strings.Cut(after, "```")
	p := Platform{GOOS: "darwin", Home: "/home/me", Getenv: func(string) string { return "" },
		DirExists: func(string) bool { return true }, FileExists: func(string) bool { return true }}
	if _, err := Parse([]byte("version: 2\n"+example), p); err != nil {
		t.Fatalf("README.md example: %v", err)
	}
}

func TestAntigravityRuntimeConfig(t *testing.T) {
	raw := `version: 2
dataDir: ~/.fractalbot
runtimes:
  antigravity:
    agentapi: ~/bin/agentapi
    deliveryTimeoutSeconds: 45
agents:
  burry:
    workspace: ~/burry-claw
    runtime: antigravity
    session: ` + threadID + `
`
	for _, goos := range []string{"darwin", "linux"} {
		f := newFixture(t, goos)
		cfg, err := Parse([]byte(raw), f.platform)
		if err != nil {
			t.Fatalf("%s Parse: %v", goos, err)
		}
		if cfg.Runtimes.Antigravity.AgentAPI != filepath.Join(f.home, "bin", "agentapi") || cfg.Runtimes.Antigravity.DeliveryTimeoutSeconds != 45 {
			t.Fatalf("runtimes.antigravity: %+v", cfg.Runtimes.Antigravity)
		}
		if cfg.Agents["burry"].Session != threadID {
			t.Fatalf("session: %+v", cfg.Agents["burry"])
		}
		rep := Check(cfg, CheckOptions{
			Secrets:  secrets.Environment{GOOS: goos, LookupEnv: func(string) (string, bool) { return "", false }, Exists: func(string) bool { return false }},
			LookPath: func(string) (string, error) { return "", errors.New("not found") },
		})
		if !rep.OK() {
			t.Fatalf("antigravity config check should not require agentapi on gateway PATH: %v", rep.Problems)
		}
		var out bytes.Buffer
		rep.Write(&out)
		if !strings.Contains(out.String(), "Antigravity conversation "+threadID) {
			t.Fatalf("report missing antigravity session:\n%s", out.String())
		}
	}

	// Default agentapi is "agentapi", bad session and negative timeout are rejected.
	f := newFixture(t, "darwin")
	minimal := `version: 2
agents:
  burry:
    workspace: ~/burry-claw
    runtime: antigravity
    session: ` + threadID + `
`
	cfg, err := Parse([]byte(minimal), f.platform)
	if err != nil || cfg.Runtimes.Antigravity.AgentAPI != "agentapi" {
		t.Fatalf("default agentapi: cfg=%+v err=%v", cfg, err)
	}
	badSession := strings.Replace(minimal, threadID, "not-a-uuid", 1)
	if _, err := Parse([]byte(badSession), f.platform); err == nil || !strings.Contains(err.Error(), "Antigravity conversation ID") {
		t.Fatalf("bad session: %v", err)
	}
	negTimeout := strings.Replace(raw, "deliveryTimeoutSeconds: 45", "deliveryTimeoutSeconds: -1", 1)
	if _, err := Parse([]byte(negTimeout), f.platform); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Fatalf("negative timeout: %v", err)
	}
}

func TestGeminiAppRuntimeConfig(t *testing.T) {
	const convID = "c_0123456789abcdef"
	raw := `version: 2
dataDir: ~/.fractalbot
runtimes:
  geminiApp:
    bundleId: com.google.GeminiMacOS.beta
    deliveryTimeoutSeconds: 45
agents:
  gemini:
    workspace: ~/burry-claw
    runtime: geminiApp
    session: ` + convID + `
`
	f := newFixture(t, "darwin")
	cfg, err := Parse([]byte(raw), f.platform)
	if err != nil {
		t.Fatalf("darwin Parse: %v", err)
	}
	if cfg.Runtimes.GeminiApp.BundleID != "com.google.GeminiMacOS.beta" || cfg.Runtimes.GeminiApp.DeliveryTimeoutSeconds != 45 || cfg.Runtimes.GeminiApp.EmbeddedRelay {
		t.Fatalf("runtimes.geminiApp: %+v", cfg.Runtimes.GeminiApp)
	}
	if cfg.Agents["gemini"].Session != convID {
		t.Fatalf("session: %+v", cfg.Agents["gemini"])
	}
	rep := Check(cfg, CheckOptions{
		Secrets:  secrets.Environment{GOOS: "darwin", LookupEnv: func(string) (string, bool) { return "", false }, Exists: func(string) bool { return false }},
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
	})
	if !rep.OK() {
		t.Fatalf("geminiApp config check should not require extra executables: %v", rep.Problems)
	}
	var out bytes.Buffer
	rep.Write(&out)
	if !strings.Contains(out.String(), "Gemini App conversation "+convID) || !strings.Contains(out.String(), "embeddedRelay false") {
		t.Fatalf("report missing geminiApp session:\n%s", out.String())
	}

	embedded, err := Parse([]byte(strings.Replace(raw, "deliveryTimeoutSeconds: 45", "deliveryTimeoutSeconds: 45\n    embeddedRelay: true", 1)), f.platform)
	if err != nil || !embedded.Runtimes.GeminiApp.EmbeddedRelay {
		t.Fatalf("embeddedRelay Parse: cfg=%+v err=%v", embedded, err)
	}

	// Non-macOS platforms are rejected.
	linuxFixture := newFixture(t, "linux")
	if _, err := Parse([]byte(raw), linuxFixture.platform); err == nil || !strings.Contains(err.Error(), "runs on macOS") {
		t.Fatalf("linux should reject geminiApp, got: %v", err)
	}
	winPlatform := Platform{
		GOOS:       "windows",
		Home:       `C:\Users\me`,
		Getenv:     func(string) string { return "" },
		DirExists:  func(string) bool { return true },
		FileExists: func(string) bool { return true },
	}
	if _, err := Parse([]byte(raw), winPlatform); err == nil || !strings.Contains(err.Error(), "runs on macOS") {
		t.Fatalf("windows should reject geminiApp, got: %v", err)
	}

	// Default bundleId, bad session, and negative timeout.
	minimal := `version: 2
agents:
  gemini:
    workspace: ~/burry-claw
    runtime: geminiApp
    session: ` + convID + `
`
	cfg, err = Parse([]byte(minimal), f.platform)
	if err != nil || cfg.Runtimes.GeminiApp.BundleID != "com.google.GeminiMacOS" {
		t.Fatalf("default bundleId: cfg=%+v err=%v", cfg, err)
	}
	badSession := strings.Replace(minimal, convID, "not-a-conv", 1)
	if _, err := Parse([]byte(badSession), f.platform); err == nil || !strings.Contains(err.Error(), "Gemini conversation ID") {
		t.Fatalf("bad session: %v", err)
	}
	negTimeout := strings.Replace(raw, "deliveryTimeoutSeconds: 45", "deliveryTimeoutSeconds: -1", 1)
	if _, err := Parse([]byte(negTimeout), f.platform); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Fatalf("negative timeout: %v", err)
	}
}

func TestInboxBatchingRuntimeConfig(t *testing.T) {
	f := newFixture(t, "darwin")
	raw := `version: 2
runtimes:
  inbox:
    batchWindowMs: 125
    maxBatchSize: 4
agents:
  xiaoyi:
    workspace: ~/xiaoyi-clawd
    runtime: claudeDesktop
`
	cfg, err := Parse([]byte(raw), f.platform)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Runtimes.Inbox.BatchWindowMs == nil || *cfg.Runtimes.Inbox.BatchWindowMs != 125 || cfg.Runtimes.Inbox.MaxBatchSize != 4 {
		t.Fatalf("inbox batching config: %+v", cfg.Runtimes.Inbox)
	}

	disabled := strings.Replace(raw, "batchWindowMs: 125", "batchWindowMs: 0", 1)
	cfg, err = Parse([]byte(disabled), f.platform)
	if err != nil || cfg.Runtimes.Inbox.BatchWindowMs == nil || *cfg.Runtimes.Inbox.BatchWindowMs != 0 {
		t.Fatalf("disabled inbox batching: cfg=%+v err=%v", cfg.Runtimes.Inbox, err)
	}

	for _, field := range []string{"batchWindowMs: -1", "maxBatchSize: -1"} {
		invalid := raw
		if strings.HasPrefix(field, "batchWindow") {
			invalid = strings.Replace(invalid, "batchWindowMs: 125", field, 1)
		} else {
			invalid = strings.Replace(invalid, "maxBatchSize: 4", field, 1)
		}
		if _, err := Parse([]byte(invalid), f.platform); err == nil || !strings.Contains(err.Error(), "must not be negative") {
			t.Fatalf("invalid %s: %v", field, err)
		}
	}
}
