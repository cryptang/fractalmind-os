package localruntime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const thread = "01a15669-badd-7c31-b094-660961b49af7"

func request(prompt string) Request {
	return Request{Envelope: Envelope{ID: NewEnvelopeID(), Channel: "feishu", SelectedAgent: "xiaoyi", Text: "hi"}, Prompt: prompt}
}

func TestInboxRoundTripAndCoalescing(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox", "xiaoyi")
	path, err := WriteInbox(inbox, request("hello").Envelope, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Fatalf("envelope mode %v", info.Mode().Perm())
		}
	}
	env, prompt, err := ReadInboxFile(path)
	if err != nil || prompt != "hello" || env.SelectedAgent != "xiaoyi" {
		t.Fatalf("read back: %+v %q %v", env, prompt, err)
	}

	hb := Envelope{ID: "a", Source: "heartbeat", CoalesceKey: "heartbeat:job-1"}
	first, _ := WriteInbox(inbox, hb, "first wakeup")
	hb.ID = "b"
	second, _ := WriteInbox(inbox, hb, "second wakeup")
	if first != second {
		t.Fatalf("coalesced wakeups use one file: %s %s", first, second)
	}
	if _, prompt, _ := ReadInboxFile(second); prompt != "second wakeup" {
		t.Fatalf("newer wakeup must replace the waiting one, got %q", prompt)
	}

	legacy := filepath.Join(inbox, "legacy.json")
	os.WriteFile(legacy, []byte(`{"envelope":{"id":"x"},"prompt":"from an older writer"}`), 0o600)
	if _, prompt, err := ReadInboxFile(legacy); err != nil || prompt != "from an older writer" {
		t.Fatalf("versionless envelope: %q %v", prompt, err)
	}
	future := filepath.Join(inbox, "future.json")
	os.WriteFile(future, []byte(`{"version":9,"envelope":{"id":"x"},"prompt":"p"}`), 0o600)
	if _, _, err := ReadInboxFile(future); err == nil {
		t.Fatal("newer envelope version accepted")
	}
}

func writeInboxEnvelope(t *testing.T, inbox string, env Envelope, prompt string) string {
	t.Helper()
	path, err := WriteInbox(inbox, env, prompt)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func regularJSONCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" && !strings.HasPrefix(entry.Name(), ".") {
			count++
		}
	}
	return count
}

func TestInboxDeduplicatesDeliveredEnvelopeAcrossRestart(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	first := Envelope{ID: "envelope-1", MessageID: "message-1", ReceivedAt: at.Format(time.RFC3339Nano), Channel: "feishu", ChatID: "chat", UserID: "user"}
	writeInboxEnvelope(t, inbox, first, "first prompt")

	var delivered []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{Disabled: true}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 1 || len(delivered) != 1 {
		t.Fatalf("first drain n=%d delivered=%q err=%v", n, delivered, err)
	}
	if _, err := os.Stat(filepath.Join(inbox, relayDedupeFile)); err != nil {
		t.Fatalf("dedupe index was not persisted: %v", err)
	}

	// This is a new envelope file after a relay restart but carries the same
	// channel message ID. It must be archived without another session write.
	duplicate := first
	duplicate.ID = "envelope-2"
	duplicate.ReceivedAt = at.Add(time.Second).Format(time.RFC3339Nano)
	writeInboxEnvelope(t, inbox, duplicate, "duplicate prompt")
	n, err = drainInboxWithOptions(inbox, BatchOptions{Disabled: true}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 1 {
		t.Fatalf("duplicate drain n=%d err=%v", n, err)
	}
	if len(delivered) != 1 {
		t.Fatalf("duplicate was delivered again: %q", delivered)
	}
	if regularJSONCount(t, filepath.Join(inbox, relayDoneDir)) != 2 {
		t.Fatal("both the original and skipped duplicate must be retained in done/")
	}
}

func TestInboxMessageDedupeIsScopedToChatAcrossDrainAndRestart(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for _, item := range []struct {
		id, chat, prompt string
	}{
		{"chat-a-first", "chat-a", "first chat A"},
		{"chat-b-first", "chat-b", "first chat B"},
	} {
		writeInboxEnvelope(t, inbox, Envelope{
			ID: item.id, MessageID: "15", ReceivedAt: at.Format(time.RFC3339Nano),
			Channel: "telegram", ChatID: item.chat, SelectedAgent: "xiaoyi",
		}, item.prompt)
	}

	var delivered []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{Disabled: true}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 2 || strings.Join(delivered, ",") != "first chat A,first chat B" {
		t.Fatalf("same-drain distinct chats: n=%d delivered=%q err=%v", n, delivered, err)
	}

	// A new relay process must still suppress the same chat/message identity,
	// while the earlier same-number message in a different chat remains valid.
	writeInboxEnvelope(t, inbox, Envelope{
		ID: "chat-a-duplicate", MessageID: "15", ReceivedAt: at.Add(time.Second).Format(time.RFC3339Nano),
		Channel: "telegram", ChatID: "chat-a", SelectedAgent: "xiaoyi",
	}, "duplicate chat A")
	n, err = drainInboxWithOptions(inbox, BatchOptions{Disabled: true}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 1 || len(delivered) != 2 {
		t.Fatalf("restart duplicate: n=%d delivered=%q err=%v", n, delivered, err)
	}
}

func TestDedupeIndexMissDoesNotRescanDoneBeforeEviction(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	archived := Envelope{ID: "archived", MessageID: "1", Channel: "telegram", ChatID: "chat-a"}
	path := writeInboxEnvelope(t, inbox, archived, "archived")
	if err := os.Rename(path, filepath.Join(inbox, relayDoneDir, filepath.Base(path))); err != nil {
		t.Fatal(err)
	}
	index, err := loadDedupeIndex(inbox)
	if err != nil {
		t.Fatal(err)
	}
	if index.evicted {
		t.Fatal("small preheated index unexpectedly evicted entries")
	}
	reads := 0
	readDir := index.readDir
	index.readDir = func(path string) ([]os.DirEntry, error) {
		reads++
		return readDir(path)
	}
	for i := 0; i < 4; i++ {
		delivered, err := index.delivered(Envelope{ID: fmt.Sprintf("new-%d", i), MessageID: fmt.Sprintf("%d", i+20), Channel: "telegram", ChatID: "chat-b"})
		if err != nil || delivered {
			t.Fatalf("new key %d delivered=%t err=%v", i, delivered, err)
		}
	}
	if reads != 0 {
		t.Fatalf("hot-index miss scanned done/ %d times", reads)
	}
}

func TestInboxBatchesSameConversationWithoutMixingSessions(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	base := func(id, messageID, chatID, userID, prompt string, received time.Time) {
		writeInboxEnvelope(t, inbox, Envelope{
			ID: id, MessageID: messageID, ReceivedAt: received.Format(time.RFC3339Nano),
			Channel: "telegram", ChatID: chatID, UserID: userID, SelectedAgent: "xiaoyi",
		}, prompt)
	}
	base("a1", "message-a1", "chat-a", "user-a", "prompt-a1", at)
	base("b1", "message-b1", "chat-b", "user-b", "prompt-b1", at.Add(50*time.Millisecond))
	base("a2", "message-a2", "chat-a", "user-a", "prompt-a2", at.Add(100*time.Millisecond))

	var delivered []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{BatchWindow: 250 * time.Millisecond, MaxBatchSize: 8}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 3 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	if len(delivered) != 2 {
		t.Fatalf("deliveries=%d, want one batch plus one separate session", len(delivered))
	}
	batch := delivered[0]
	if !strings.Contains(batch, "# FractalBot Inbound Message Batch") || !strings.Contains(batch, "message_id: message-a1") || !strings.Contains(batch, "user_id: user-a") {
		t.Fatalf("batch does not retain message routing metadata: %q", batch)
	}
	first, second := strings.Index(batch, "prompt-a1"), strings.Index(batch, "prompt-a2")
	if first < 0 || second < 0 || first >= second {
		t.Fatalf("batch is not in timestamp order: %q", batch)
	}
	if strings.Contains(batch, "prompt-b1") || delivered[1] != "prompt-b1" {
		t.Fatalf("different chat mixed into batch: batch=%q separate=%q", batch, delivered[1])
	}
	if regularJSONCount(t, filepath.Join(inbox, relayDoneDir)) != 3 {
		t.Fatal("all batch members and the separate message must be archived")
	}
}

func TestInboxBatchingSeparatesThreadIDs(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for _, item := range []struct {
		id, threadID, prompt string
		offset               time.Duration
	}{
		{"topic-a-1", "topic-a", "topic A first", 0},
		{"topic-b-1", "topic-b", "topic B", 50 * time.Millisecond},
		{"topic-a-2", "topic-a", "topic A second", 100 * time.Millisecond},
	} {
		writeInboxEnvelope(t, inbox, Envelope{
			ID: item.id, MessageID: item.id, ReceivedAt: at.Add(item.offset).Format(time.RFC3339Nano),
			Channel: "telegram", ChatID: "shared-chat", ThreadID: item.threadID, SelectedAgent: "xiaoyi",
		}, item.prompt)
	}
	var delivered []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{BatchWindow: 250 * time.Millisecond, MaxBatchSize: 8}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 3 || len(delivered) != 2 {
		t.Fatalf("thread batching n=%d delivered=%q err=%v", n, delivered, err)
	}
	var topicABatch string
	for _, prompt := range delivered {
		if strings.Contains(prompt, "topic A first") {
			topicABatch = prompt
		}
	}
	if !strings.Contains(topicABatch, "topic A first") || !strings.Contains(topicABatch, "topic A second") || strings.Contains(topicABatch, "topic B") {
		t.Fatalf("topics mixed or same topic not batched: %q", topicABatch)
	}
}

func TestInboxBatchFailureLeavesEveryMemberQueued(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for i, prompt := range []string{"first", "second"} {
		writeInboxEnvelope(t, inbox, Envelope{
			ID: fmt.Sprintf("failed-%d", i), MessageID: fmt.Sprintf("failed-message-%d", i),
			ReceivedAt: at.Add(time.Duration(i) * time.Millisecond).Format(time.RFC3339Nano),
			Channel:    "feishu", ChatID: "chat", SelectedAgent: "xiaoyi",
		}, prompt)
	}
	n, err := drainInboxWithOptions(inbox, BatchOptions{}, func(string) error { return errors.New("session unavailable") }, nil)
	if err == nil || n != 0 {
		t.Fatalf("failed batch n=%d err=%v", n, err)
	}
	if regularJSONCount(t, inbox) != 2 || regularJSONCount(t, filepath.Join(inbox, relayDoneDir)) != 0 {
		t.Fatal("a failed batch must not archive any of its pending envelopes")
	}
}

func TestInboxBatchingCanBeDisabled(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for i, prompt := range []string{"first", "second"} {
		writeInboxEnvelope(t, inbox, Envelope{
			ID: fmt.Sprintf("separate-%d", i), MessageID: fmt.Sprintf("separate-message-%d", i),
			ReceivedAt: at.Add(time.Duration(i) * time.Millisecond).Format(time.RFC3339Nano),
			Channel:    "feishu", ChatID: "chat", SelectedAgent: "xiaoyi",
		}, prompt)
	}
	var delivered []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{Disabled: true}, func(prompt string) error {
		delivered = append(delivered, prompt)
		return nil
	}, nil)
	if err != nil || n != 2 || strings.Join(delivered, ",") != "first,second" {
		t.Fatalf("disabled batch n=%d delivered=%q err=%v", n, delivered, err)
	}
}

func TestInboxRecoversCommittedBatchWithoutRedelivery(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	env := Envelope{ID: "committed", MessageID: "committed-message", ReceivedAt: time.Now().UTC().Format(time.RFC3339Nano), Channel: "feishu", ChatID: "chat"}
	path := writeInboxEnvelope(t, inbox, env, "already accepted")
	commit := batchCommit{Version: 1, Files: []committedEnvelope{{QueueName: filepath.Base(path), DoneName: "committed.json", Envelope: env}}}
	if err := writeRelayJSON(filepath.Join(inbox, relayDoneDir), relayBatchCommitPrefix+"test.json", commit); err != nil {
		t.Fatal(err)
	}
	called := false
	n, err := drainInboxWithOptions(inbox, BatchOptions{}, func(string) error {
		called = true
		return nil
	}, nil)
	if err != nil || n != 1 || called {
		t.Fatalf("recovery n=%d called=%t err=%v", n, called, err)
	}
	if regularJSONCount(t, inbox) != 0 || regularJSONCount(t, filepath.Join(inbox, relayDoneDir)) != 1 {
		t.Fatal("committed batch was not fully archived")
	}
}

func TestInboxRecoveryDiscardsCommittedReceiptWithMissingQueueFile(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	if err := prepareRelayInbox(inbox); err != nil {
		t.Fatal(err)
	}
	env := Envelope{ID: "missing-committed", MessageID: "missing-message", Channel: "telegram", ChatID: "chat"}
	commit := batchCommit{Version: 1, Files: []committedEnvelope{{QueueName: "already-gone.json", DoneName: "missing-committed.json", Envelope: env}}}
	commitName := relayBatchCommitPrefix + "missing.json"
	if err := writeRelayJSON(filepath.Join(inbox, relayDoneDir), commitName, commit); err != nil {
		t.Fatal(err)
	}
	var logs []string
	n, err := drainInboxWithOptions(inbox, BatchOptions{}, func(string) error {
		t.Fatal("missing committed receipt must not redeliver")
		return nil
	}, func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) })
	if err != nil || n != 0 {
		t.Fatalf("recovery n=%d err=%v", n, err)
	}
	if _, err := os.Stat(filepath.Join(inbox, relayDoneDir, commitName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale receipt remains: %v", err)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "missing queue file") {
		t.Fatalf("missing-file recovery was not logged: %q", logs)
	}
}

// fakeSession is a Claude Desktop messaging socket that records prompts.
func fakeSession(t *testing.T) (string, <-chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "lrt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	os.Chmod(sock, 0o600)
	prompts := make(chan string, 10)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				sc.Buffer(make([]byte, 1<<20), 1<<20)
				for sc.Scan() {
					var frame struct {
						Type    string `json:"type"`
						Token   string `json:"token"`
						Message struct {
							Content string `json:"content"`
						} `json:"message"`
					}
					if json.Unmarshal(sc.Bytes(), &frame) == nil && frame.Type == "user" {
						prompts <- frame.Message.Content
					}
				}
			}(conn)
		}
	}()
	return sock, prompts
}

func TestClaudeDesktopDeliverAndRelay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the relay uses a Unix socket")
	}
	inbox := filepath.Join(t.TempDir(), "xiaoyi-desktop")
	target := Target{Agent: "xiaoyi-desktop", Inbox: inbox}
	cd := ClaudeDesktop{}
	res := cd.Deliver(context.Background(), target, request("wake up"))
	if res.Status != Queued || res.Err != nil || !strings.HasPrefix(res.Location, inbox) {
		t.Fatalf("deliver: %+v", res)
	}
	if cd.Presence(context.Background(), target) != Offline {
		t.Fatal("no relay yet: expected offline")
	}
	os.WriteFile(filepath.Join(inbox, "bad.json"), []byte("{"), 0o600)

	sock, prompts := fakeSession(t)
	if err := RunRelay(context.Background(), RelayOptions{Inbox: inbox, SocketPath: sock, Token: "t", Once: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-prompts:
		if got != "wake up" {
			t.Fatalf("relayed %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("prompt not relayed")
	}
	if done, _ := os.ReadDir(filepath.Join(inbox, "done")); len(done) != 1 {
		t.Fatalf("done: %d entries", len(done))
	}
	if bad, _ := os.ReadDir(filepath.Join(inbox, "failed")); len(bad) != 1 {
		t.Fatalf("failed: %d entries", len(bad))
	}

	// A running relay holds the inbox: presence is online and a second relay
	// stops.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		stopped <- RunRelay(ctx, RelayOptions{Inbox: inbox, SocketPath: sock, Token: "t", PollInterval: 10 * time.Millisecond})
	}()
	deadline := time.Now().Add(3 * time.Second)
	for cd.Presence(context.Background(), target) != Online {
		if time.Now().After(deadline) {
			t.Fatal("relay never came online")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := RunRelay(context.Background(), RelayOptions{Inbox: inbox, SocketPath: sock, Token: "t", Once: true}); !errors.Is(err, ErrRelayRunning) {
		t.Fatalf("second relay: %v", err)
	}
	cd.Deliver(context.Background(), target, request("while online"))
	select {
	case got := <-prompts:
		if got != "while online" {
			t.Fatalf("relayed %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("running relay did not deliver")
	}
	cancel()
	<-stopped
	if cd.Presence(context.Background(), target) != Offline {
		t.Fatal("stopped relay must release the inbox")
	}
}

func writeScript(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodexAppQueue(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell script")
	}
	codex := writeScript(t, "codex", `#!/bin/sh
[ "$1" = queue ] && [ "$2" = --thread ] && [ "$4" = --message ] || exit 2
case "$5" in
  reject*) echo "message text leaked" >&2; exit 1 ;;
  silent*) echo "ok" ; exit 0 ;;
esac
echo "Queued message for thread $3"
`)
	c := CodexApp{Codex: codex}
	target := Target{Agent: "xiaoyi", Workspace: t.TempDir(), Session: thread}
	if res := c.Deliver(context.Background(), target, request("hello")); res.Status != Queued || res.Err != nil {
		t.Fatalf("queue: %+v", res)
	}
	res := c.Deliver(context.Background(), target, request("reject this"))
	if res.Status != Failed || !strings.Contains(res.Err.Error(), "exit code 1") || strings.Contains(res.Err.Error(), "leaked") {
		t.Fatalf("rejected: %+v", res)
	}
	if res := c.Deliver(context.Background(), target, request("silent")); res.Status != Failed || !strings.Contains(res.Err.Error(), "did not confirm") {
		t.Fatalf("unconfirmed: %+v", res)
	}
	target.Session = "main"
	if res := c.Deliver(context.Background(), target, request("hello")); res.Status != Failed {
		t.Fatalf("bad session: %+v", res)
	}
	if c.Presence(context.Background(), target) != Unknown {
		t.Fatal("codex presence is unknown")
	}
}

func TestAgentManager(t *testing.T) {
	workspace := t.TempDir()
	script := writeScript(t, "am.py", `import pathlib, sys
args = sys.argv[1:]
state = pathlib.Path("running")
if args[0] == "status":
    print("   Running: yes" if state.exists() else "   Running: no")
elif args[0] == "start":
    state.write_text("1")
elif args[0] == "assign":
    pathlib.Path("assigned.txt").write_text(sys.stdin.read())
elif args[0] == "heartbeat":
    print("HB_ID: hb-42")
    if args[2] == "broken":
        sys.exit("heartbeat failed")
`)
	am := AgentManager{Script: func(Target) string { return script }}
	target := Target{Agent: "burry", Workspace: workspace, Session: "main"}
	ctx := context.Background()
	if am.Presence(ctx, target) != Offline {
		t.Fatal("expected offline")
	}
	if err := am.Start(ctx, target); err != nil || am.Presence(ctx, target) != Online {
		t.Fatalf("start: %v", err)
	}
	if res := am.Deliver(ctx, target, request("do it")); res.Status != Delivered || res.Err != nil {
		t.Fatalf("assign: %+v", res)
	}
	if got, _ := os.ReadFile(filepath.Join(workspace, "assigned.txt")); string(got) != "do it" {
		t.Fatalf("assigned prompt %q", got)
	}
	req := request("")
	req.Mode = HeartbeatRun
	if res := am.Deliver(ctx, target, req); res.Status != Completed || res.Location != "heartbeat hb-42" {
		t.Fatalf("heartbeat run: %+v", res)
	}
	target.Session = "broken"
	if res := am.Deliver(ctx, target, req); res.Status != Failed || res.Location != "heartbeat hb-42" {
		t.Fatalf("failed heartbeat run: %+v", res)
	}
}

func TestAntigravityDeliverAndRelay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell script")
	}
	inbox := filepath.Join(t.TempDir(), "burry")
	target := Target{Agent: "burry", Inbox: inbox, Session: thread}
	ag := Antigravity{}

	badTarget := target
	badTarget.Session = "main"
	if res := ag.Deliver(context.Background(), badTarget, request("hi")); res.Status != Failed {
		t.Fatalf("bad session accepted: %+v", res)
	}
	badMode := request("hi")
	badMode.Mode = HeartbeatRun
	if res := ag.Deliver(context.Background(), target, badMode); res.Status != Failed {
		t.Fatalf("non-assign mode accepted: %+v", res)
	}

	res := ag.Deliver(context.Background(), target, request("wake up"))
	if res.Status != Queued || res.Err != nil || !strings.HasPrefix(res.Location, inbox) {
		t.Fatalf("deliver: %+v", res)
	}
	if ag.Presence(context.Background(), target) != Offline {
		t.Fatal("no relay yet: expected offline")
	}
	os.WriteFile(filepath.Join(inbox, "bad.json"), []byte("{"), 0o600)

	outDir := t.TempDir()
	logFile := filepath.Join(outDir, "sent.log")
	agentapi := writeScript(t, "agentapi", `#!/bin/sh
[ "$1" = send-message ] || exit 2
case "$3" in
  reject*) echo "secret-prompt-text" >&2; exit 3 ;;
  slow*) sleep 2; exit 0 ;;
esac
printf '%s|%s\n' "$2" "$3" >> "`+logFile+`"
`)

	if err := RunAntigravityRelay(context.Background(), AntigravityRelayOptions{
		Inbox: inbox, Session: thread, AgentAPI: agentapi, Once: true,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(logFile)
	if err != nil || strings.TrimSpace(string(got)) != thread+"|wake up" {
		t.Fatalf("relayed: %q err=%v", string(got), err)
	}
	if done, _ := os.ReadDir(filepath.Join(inbox, "done")); len(done) != 1 {
		t.Fatalf("done: %d entries", len(done))
	}
	if bad, _ := os.ReadDir(filepath.Join(inbox, "failed")); len(bad) != 1 {
		t.Fatalf("failed: %d entries", len(bad))
	}

	// Failed send leaves the envelope queued and never echoes stderr/prompt.
	ag.Deliver(context.Background(), target, request("reject this"))
	err = RunAntigravityRelay(context.Background(), AntigravityRelayOptions{
		Inbox: inbox, Session: thread, AgentAPI: agentapi, Once: true,
	})
	if err == nil || !strings.Contains(err.Error(), "exit code 3") || strings.Contains(err.Error(), "secret-prompt-text") {
		t.Fatalf("rejected send error: %v", err)
	}
	// Remove the rejected envelope so we can test timeout and online relay cleanly.
	entries, _ := os.ReadDir(inbox)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			os.Remove(filepath.Join(inbox, e.Name()))
		}
	}

	ag.Deliver(context.Background(), target, request("slow turn"))
	err = RunAntigravityRelay(context.Background(), AntigravityRelayOptions{
		Inbox: inbox, Session: thread, AgentAPI: agentapi, DeliveryTimeout: 50 * time.Millisecond, Once: true,
	})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout error: %v", err)
	}
	entries, _ = os.ReadDir(inbox)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			os.Remove(filepath.Join(inbox, e.Name()))
		}
	}

	// A running relay holds the inbox: presence is online and a second relay stops.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		stopped <- RunAntigravityRelay(ctx, AntigravityRelayOptions{
			Inbox: inbox, Session: thread, AgentAPI: agentapi, PollInterval: 10 * time.Millisecond,
		})
	}()
	deadline := time.Now().Add(3 * time.Second)
	for ag.Presence(context.Background(), target) != Online {
		if time.Now().After(deadline) {
			t.Fatal("antigravity relay never came online")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := RunAntigravityRelay(context.Background(), AntigravityRelayOptions{
		Inbox: inbox, Session: thread, AgentAPI: agentapi, Once: true,
	}); !errors.Is(err, ErrRelayRunning) {
		t.Fatalf("second relay: %v", err)
	}
	ag.Deliver(context.Background(), target, request("while online"))
	deadline = time.Now().Add(3 * time.Second)
	for {
		data, _ := os.ReadFile(logFile)
		if strings.Contains(string(data), thread+"|while online") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("running relay did not deliver, log=%q", string(data))
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-stopped
	if ag.Presence(context.Background(), target) != Offline {
		t.Fatal("stopped relay must release the inbox")
	}
}
